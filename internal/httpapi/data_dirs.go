package httpapi

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

// dataDirJSON 是 GET /api/data/dirs 的 dirs 数组元素。
type dataDirJSON struct {
	Path           string `json:"path"`
	Name           string `json:"name"`
	IsDefault      bool   `json:"is_default"`
	IsCurrent      bool   `json:"is_current"`
	InUse          bool   `json:"in_use"`
	ConfiguredPort int    `json:"configured_port"`
	EffectivePort  int    `json:"effective_port"`
	State          string `json:"state"`
	ErrorCode      string `json:"error_code"`
	ErrorDetail    string `json:"error_detail"`
	ConflictWith   string `json:"conflict_with"`
}

// dataDirsJSON 是 GET /api/data/dirs 的响应体。
type dataDirsJSON struct {
	Current string        `json:"current"`
	Default string        `json:"default"`
	Dirs    []dataDirJSON `json:"dirs"`
}

// dataDirPathRequest 是 /api/data/dirs* 的 {"path","name"} 请求体。
type dataDirPathRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// sameDataDir 按 DataDirFingerprint 的规范化口径比较两个数据目录。
func sameDataDir(a, b string) bool {
	return config.DataDirFingerprint(a) == config.DataDirFingerprint(b)
}

// handleDataDirsList 返回当前窗口的数据目录、默认数据目录与全部已绑定
// 数据目录（含 is_default / is_current / in_use 标记）。管理类接口：仅本机可访问。
func (s *Server) handleDataDirsList(w http.ResponseWriter, r *http.Request) {
	bindings, err := s.listDataDirBindings()
	if err != nil {
		s.logger.Error("读取数据目录绑定失败", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
		return
	}
	dirs := make([]dataDirJSON, 0, len(bindings)+1)
	defaultPath := ""
	currentListed := false
	for _, b := range bindings {
		if b.IsDefault {
			defaultPath = b.Path
		}
		if sameDataDir(b.Path, s.cfg.DataDir) {
			currentListed = true
		}
		dirs = append(dirs, s.dataDirJSONFor(b.Path, b.Name, b.IsDefault, sameDataDir(b.Path, s.cfg.DataDir)))
	}
	if !currentListed {
		dirs = append(dirs, s.dataDirJSONFor(s.cfg.DataDir, filepath.Base(s.cfg.DataDir), defaultPath != "" && sameDataDir(defaultPath, s.cfg.DataDir), true))
	}
	writeJSON(w, http.StatusOK, dataDirsJSON{Current: s.cfg.DataDir, Default: defaultPath, Dirs: dirs})
}

// dataDirJSONFor 组装一行数据目录（含该目录的业务服务状态字段）。
func (s *Server) dataDirJSONFor(path, name string, isDefault, isCurrent bool) dataDirJSON {
	item := dataDirJSON{Path: path, Name: name, IsDefault: isDefault, IsCurrent: isCurrent}
	if st, ok := s.workdirStateForPath(path); ok {
		item.InUse = st.State == workstate.StateRunning
		item.ConfiguredPort = st.ConfiguredPort
		item.EffectivePort = st.EffectivePort
		item.State = st.State
		item.ErrorCode = st.ErrorCode
		item.ErrorDetail = st.ErrorDetail
		item.ConflictWith = st.ConflictWith
	}
	return item
}

// handleDataDirsAdd 校验并把一个数据目录加入注册表（POST /api/data/dirs）。
// 错误码沿用 change-dir 的 invalid_path / not_writable / invalid_config /
// invalid_database / database_too_new。管理类接口：仅本机可访问。
func (s *Server) handleDataDirsAdd(w http.ResponseWriter, r *http.Request) {
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	target, err := datafs.ValidateChangeDir(req.Path)
	if err != nil {
		writeDataDirValidationError(w, err)
		return
	}
	if err := s.addDataDirBinding(target, req.Name); err != nil {
		if errors.Is(err, config.ErrInvalidDataDirName) {
			writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
			return
		}
		s.logger.Error("添加数据目录绑定失败", "path", target, "error", err)
		writeError(w, http.StatusInternalServerError, "data_dirs_write_failed", "写入数据目录注册表失败")
		return
	}
	if s.workdirs != nil {
		if err := s.workdirs.Start(target); err != nil {
			s.logger.Error("启动新工作目录业务服务失败", "path", target, "error", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": true, "path": target, "name": req.Name})
}

// handleDataDirsRename 修改已绑定数据目录（工作目录）的显示名（POST
// /api/data/dirs/rename）。管理类接口：仅本机可访问。
func (s *Server) handleDataDirsRename(w http.ResponseWriter, r *http.Request) {
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "目录不能为空")
		return
	}
	if err := s.renameDataDirBinding(path, req.Name); err != nil {
		switch {
		case errors.Is(err, config.ErrInvalidDataDirName):
			writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
		case errors.Is(err, config.ErrDataDirBindingNotFound):
			writeError(w, http.StatusBadRequest, "not_bound", "该工作目录未绑定")
		default:
			s.logger.Error("重命名数据目录绑定失败", "path", path, "error", err)
			writeError(w, http.StatusInternalServerError, "data_dirs_write_failed", "写入数据目录注册表失败")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"renamed": true, "path": path, "name": strings.TrimSpace(req.Name)})
}

// handleDataDirsOpen 同义于切换工作目录（POST /api/data/dirs/open）：不再
// exec 新进程，只把 active 切到该已绑定工作目录并返回 desktop_url。
// 管理类接口：仅本机可访问。
func (s *Server) handleDataDirsOpen(w http.ResponseWriter, r *http.Request) {
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	bindings, err := s.listDataDirBindings()
	if err != nil {
		s.logger.Error("读取数据目录绑定失败", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
		return
	}
	boundPath := ""
	for _, b := range bindings {
		if sameDataDir(b.Path, path) {
			boundPath = b.Path
			break
		}
	}
	if boundPath == "" {
		writeError(w, http.StatusBadRequest, "not_bound", "该数据目录未绑定，请先添加数据目录")
		return
	}
	if s.workdirs == nil {
		writeError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
		return
	}
	desktopURL, err := s.workdirs.Switch(boundPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "not_bound", "该数据目录未绑定，请先添加数据目录")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "desktop_url": desktopURL})
}

// handleDataDirsDefault 把已绑定数据目录设为默认数据目录（POST
// /api/data/dirs/default）：写注册表 default 并同步写旧用户级指针文件。
// 管理类接口：仅本机可访问。
func (s *Server) handleDataDirsDefault(w http.ResponseWriter, r *http.Request) {
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	target, err := datafs.ValidateChangeDir(req.Path)
	if err != nil {
		writeDataDirValidationError(w, err)
		return
	}
	if err := s.setDefaultDataDir(target); err != nil {
		s.logger.Error("设置默认数据目录失败", "path", target, "error", err)
		writeError(w, http.StatusInternalServerError, "data_dirs_write_failed", "写入数据目录注册表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"default": target})
}

// handleDataDirsRemove 移除一个数据目录绑定（POST /api/data/dirs/remove）：
// 只删绑定、不删数据文件；当前数据目录不得移除（400 cannot_remove_current）。
// 管理类接口：仅本机可访问。
func (s *Server) handleDataDirsRemove(w http.ResponseWriter, r *http.Request) {
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "目录不能为空")
		return
	}
	if sameDataDir(path, s.cfg.DataDir) {
		writeError(w, http.StatusBadRequest, "cannot_remove_current", "当前数据目录不能移除")
		return
	}
	if s.workdirs != nil {
		if err := s.workdirs.Stop(path); err != nil {
			s.logger.Error("停止工作目录业务服务失败", "path", path, "error", err)
		}
	}
	if err := s.removeDataDirBinding(path); err != nil {
		s.logger.Error("移除数据目录绑定失败", "path", path, "error", err)
		writeError(w, http.StatusInternalServerError, "data_dirs_write_failed", "写入数据目录注册表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

// writeDataDirValidationError 把 datafs.ValidateChangeDir 的错误映射为
// change-dir 系方法的统一错误码。
func writeDataDirValidationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, datafs.ErrDatabaseTooNew):
		writeError(w, http.StatusBadRequest, "database_too_new", err.Error())
	case errors.Is(err, datafs.ErrInvalidDatabase):
		writeError(w, http.StatusBadRequest, "invalid_database", err.Error())
	case errors.Is(err, datafs.ErrInvalidConfig):
		writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
	case errors.Is(err, datafs.ErrNotWritable):
		writeError(w, http.StatusBadRequest, "not_writable", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
	}
}
