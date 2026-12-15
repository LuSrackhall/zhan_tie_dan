package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/instance"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
)

// maxBackupUpload 是 save-backup 桌面桥接允许的备份大小上限。
const maxBackupUpload = 1 << 30 // 1 GiB

// dataInfoJSON 是 GET /api/data/info 的响应体。
type dataInfoJSON struct {
	DataDir       string `json:"data_dir"`
	DataDirSource string `json:"data_dir_source"`
	DataDirBound  bool   `json:"data_dir_bound"`
	DBBytes       int64  `json:"db_bytes"`
	ConfigBytes   int64  `json:"config_bytes"`
	FontsBytes    int64  `json:"fonts_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	SlipCount     int    `json:"slip_count"`
	VoidedCount   int    `json:"voided_count"`
	SchemaVersion int    `json:"schema_version"`
	AppVersion    string `json:"app_version"`
	BackupDir     string `json:"backup_dir"`
	LastBackupAt  string `json:"last_backup_at"`
	PendingImport bool   `json:"pending_import"`
}

// handleDataInfo 返回数据目录占用与单据概况。
// 管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleDataInfo(w http.ResponseWriter, r *http.Request) {
	active, voided, err := s.store.Stats(r.Context())
	if err != nil {
		s.logger.Error("统计粘贴单数量失败", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
		return
	}
	dbBytes := fileSize(filepath.Join(s.cfg.DataDir, store.DBFileName))
	configBytes := fileSize(filepath.Join(s.cfg.DataDir, config.FileName))
	fontsBytes := dirSize(filepath.Join(s.cfg.DataDir, "fonts"))
	lastBackup := ""
	if at, ok := datafs.LastBackupAt(s.cfg.DataDir); ok {
		lastBackup = at.UTC().Format(time.RFC3339)
	}
	dataDirSource := s.cfg.DataDirSource
	if dataDirSource == "" {
		dataDirSource = config.DataDirSourceDefault
	}
	writeJSON(w, http.StatusOK, dataInfoJSON{
		DataDir:       s.cfg.DataDir,
		DataDirSource: dataDirSource,
		DataDirBound:  dataDirSource != config.DataDirSourceDefault,
		DBBytes:       dbBytes,
		ConfigBytes:   configBytes,
		FontsBytes:    fontsBytes,
		TotalBytes:    dbBytes + configBytes + fontsBytes,
		SlipCount:     active,
		VoidedCount:   voided,
		SchemaVersion: store.SchemaVersion(),
		AppVersion:    version.Display(),
		BackupDir:     datafs.BackupDir(s.cfg.DataDir),
		LastBackupAt:  lastBackup,
		PendingImport: datafs.PendingImport(s.cfg.DataDir),
	})
}

// handleDataExport 流式返回备份 zip（manifest.json + 数据库快照 + config.json）。
// 管理类接口：仅本机可访问。
func (s *Server) handleDataExport(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	backup, err := datafs.PrepareBackup(datafs.BackupOptions{
		DataDir:  s.cfg.DataDir,
		Template: s.settings.Template(),
		Now:      now,
	})
	if err != nil {
		s.logger.Error("准备数据备份失败", "error", err)
		writeError(w, http.StatusInternalServerError, "export_failed", "导出备份失败")
		return
	}
	defer backup.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", backupFileName(now)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if err := backup.WriteZip(w); err != nil {
		// 响应头已发出，只能记录错误。
		s.logger.Error("写出数据备份失败", "error", err)
	}
}

// importRequest 是 POST /api/data/import 的请求体。
type importRequest struct {
	Path string `json:"path"`
}

// handleDataImport 校验备份 zip 并写入导入暂存；重启后生效。
// 管理类接口：仅本机可访问。
func (s *Server) handleDataImport(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "备份文件路径不能为空")
		return
	}
	err := datafs.StageImport(s.cfg.DataDir, path)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"staged": true, "restart_required": true})
	case errors.Is(err, datafs.ErrImportStaged):
		writeError(w, http.StatusConflict, "import_staged", "已有待应用的导入，请重启应用后再试")
	case errors.Is(err, datafs.ErrBackupTooNew):
		writeError(w, http.StatusBadRequest, "backup_too_new", err.Error())
	case errors.Is(err, datafs.ErrInvalidBackup):
		writeError(w, http.StatusBadRequest, "invalid_backup", err.Error())
	default:
		s.logger.Error("导入备份失败", "error", err)
		writeError(w, http.StatusInternalServerError, "import_failed", "导入备份失败")
	}
}

// changeDirRequest 是 POST /api/data/change-dir 的请求体。
type changeDirRequest struct {
	Path string `json:"path"`
}

// handleDataChangeDir 校验目标目录并写入数据目录指针（重启后生效）。
// 管理类接口：仅本机可访问；headless 下同样可用（指针机制与窗口无关）。
func (s *Server) handleDataChangeDir(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DataDirSource == config.DataDirSourceEnv || config.DataDirFromEnv() {
		writeError(w, http.StatusBadRequest, "env_override",
			"当前由环境变量 ZTD_DATA_DIR 指定数据目录，更换不会生效")
		return
	}
	var req changeDirRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	target, err := datafs.ValidateChangeDir(req.Path)
	if err != nil {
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
		return
	}
	if instance.InUse(target) {
		writeError(w, http.StatusConflict, "data_dir_in_use", "该数据目录正在被另一实例使用，请换一个目录")
		return
	}
	if err := s.writeDataDirPointer(target); err != nil {
		s.logger.Error("写入数据目录指针失败", "path", target, "error", err)
		writeError(w, http.StatusInternalServerError, "pointer_write_failed", "写入数据目录设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restart_required": true})
}

// handleDataSaveBackup 把前端导出的备份字节交给桌面保存对话框。
// 请求体为 application/zip，filename 查询参数可选。
// 管理类接口：仅本机可访问。
func (s *Server) handleDataSaveBackup(w http.ResponseWriter, r *http.Request) {
	if !requireZipContent(w, r) {
		return
	}
	if s.desktop == nil || !s.desktop.CanSave() {
		writeError(w, http.StatusServiceUnavailable, "desktop_unavailable", "保存备份仅在桌面应用内可用")
		return
	}
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupUpload)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "备份文件过大")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "读取备份内容失败")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "备份内容为空")
		return
	}
	filename := strings.TrimSpace(r.URL.Query().Get("filename"))
	if filename == "" {
		filename = backupFileName(time.Now())
	}
	saved, err := s.desktop.SaveBackup(filename, data)
	if err != nil {
		s.logger.Error("保存备份失败", "error", err)
		writeError(w, http.StatusInternalServerError, "save_failed", "保存备份失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved})
}

// pickDirectoryRequest 是 POST /api/data/pick-directory 的可选请求体。
type pickDirectoryRequest struct {
	Title string `json:"title"`
}

// handleDataPickDirectory 弹出桌面目录选择对话框。管理类接口：仅本机可访问。
func (s *Server) handleDataPickDirectory(w http.ResponseWriter, r *http.Request) {
	var req pickDirectoryRequest
	if !decodeOptionalJSONBody(w, r, &req) {
		return
	}
	if s.desktop == nil || !s.desktop.CanSave() {
		writeError(w, http.StatusServiceUnavailable, "desktop_unavailable", "选择目录仅在桌面应用内可用")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "选择数据目录"
	}
	path, ok, err := s.desktop.PickDirectory(title)
	if err != nil {
		s.logger.Error("目录选择失败", "error", err)
		writeError(w, http.StatusInternalServerError, "pick_failed", "打开目录选择对话框失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "ok": ok})
}

// handleDataPickImportFile 弹出桌面备份文件选择对话框。管理类接口：仅本机可访问。
func (s *Server) handleDataPickImportFile(w http.ResponseWriter, r *http.Request) {
	if !requireJSONHeader(w, r) {
		return
	}
	if s.desktop == nil || !s.desktop.CanSave() {
		writeError(w, http.StatusServiceUnavailable, "desktop_unavailable", "选择备份文件仅在桌面应用内可用")
		return
	}
	path, ok, err := s.desktop.PickImportFile()
	if err != nil {
		s.logger.Error("备份文件选择失败", "error", err)
		writeError(w, http.StatusInternalServerError, "pick_failed", "打开文件选择对话框失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "ok": ok})
}

// backupFileName 返回导出备份的默认文件名。
func backupFileName(now time.Time) string {
	return "zhan-tie-dan-backup-" + now.Format("20060102-150405") + ".zip"
}

// fileSize 返回普通文件大小；不存在或不是普通文件时返回 0。
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return info.Size()
}

// dirSize 递归统计目录内普通文件大小；目录不存在时返回 0。
func dirSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// requireZipContent 要求请求体类型为 application/zip；挡掉跨站表单提交。
func requireZipContent(w http.ResponseWriter, r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		writeError(w, http.StatusUnsupportedMediaType, "zip_required", "请求必须携带 Content-Type: application/zip")
		return false
	}
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/zip" {
		writeError(w, http.StatusUnsupportedMediaType, "zip_required", "请求体必须是 application/zip")
		return false
	}
	return true
}

// decodeOptionalJSONBody 解析可为空的 JSON 请求体。
func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !requireJSONContent(w, r) {
		return false
	}
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "请求体过大")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
		return false
	}
	return true
}
