package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

// Workdirs 是工作目录业务服务管理器在 API 层的接口（生产为 *worksvc.Manager）。
// 定义在这里避免 httpapi 与 worksvc 的 import 循环（worksvc 会用 httpapi.New）。
type Workdirs interface {
	List() []workstate.ServiceState
	Active() string
	Switch(path string) (desktopURL string, err error)
	Restart(path string) (workstate.ServiceState, error)
	AutoAssignPort(path string) (workstate.ServiceState, error)
	Start(path string) error
	Stop(path string) error
	ChooserURL() string
	// MDNSStatus 返回进程级 mDNS 广播是否正在运行及最近一次启动失败原因。
	MDNSStatus() (active bool, errMsg string)
}

// workdirItemJSON 是 GET /api/workdirs 的 workdirs 数组元素。
type workdirItemJSON struct {
	Path           string `json:"path"`
	Name           string `json:"name"`
	IsDefault      bool   `json:"is_default"`
	IsCurrent      bool   `json:"is_current"`
	ConfiguredPort int    `json:"configured_port"`
	EffectivePort  int    `json:"effective_port"`
	State          string `json:"state"`
	ErrorCode      string `json:"error_code"`
	ErrorDetail    string `json:"error_detail"`
	ConflictWith   string `json:"conflict_with"`
}

// workdirsJSON 是 GET /api/workdirs 的响应体。
type workdirsJSON struct {
	Active     string            `json:"active"`
	Workdirs   []workdirItemJSON `json:"workdirs"`
	ChooserURL string            `json:"chooser_url"`
}

// workdirServiceRestartJSON 是 POST /api/workdirs/service/restart 的响应体：
// 工作目录业务服务状态 + 新端口页的 desktop_url（仅重启成功时非空）。
type workdirServiceRestartJSON struct {
	workdirItemJSON
	DesktopURL string `json:"desktop_url"`
}

// workdirDesktopURL 返回工作目录业务服务的 desktop_url：仅当服务正按配置端口
// 运行时才有可进入的 /app/ 页面（与 Switch 的 running 分支同一规则）。
func workdirDesktopURL(st workstate.ServiceState) string {
	if st.State == workstate.StateRunning && st.EffectivePort > 0 && st.EffectivePort == st.ConfiguredPort {
		return fmt.Sprintf("http://127.0.0.1:%d/app/", st.EffectivePort)
	}
	return ""
}

// workdirItem 把 ServiceState 加上绑定信息转成 API JSON。
func (s *Server) workdirItem(st workstate.ServiceState, bindings []configDataDirBindingView, active string) workdirItemJSON {
	item := workdirItemJSON{
		Path:           st.Path,
		Name:           st.Name,
		ConfiguredPort: st.ConfiguredPort,
		EffectivePort:  st.EffectivePort,
		State:          st.State,
		ErrorCode:      st.ErrorCode,
		ErrorDetail:    st.ErrorDetail,
		ConflictWith:   st.ConflictWith,
	}
	for _, b := range bindings {
		if sameDataDir(b.path, st.Path) {
			item.Name = b.name
			item.IsDefault = b.isDefault
			break
		}
	}
	item.IsCurrent = active != "" && sameDataDir(st.Path, active)
	return item
}

// configDataDirBindingView 是 workdirs 处理器使用的精简绑定视图。
type configDataDirBindingView struct {
	path      string
	name      string
	isDefault bool
}

func (s *Server) listBindingViews() []configDataDirBindingView {
	bindings, err := s.listDataDirBindings()
	if err != nil {
		return nil
	}
	out := make([]configDataDirBindingView, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, configDataDirBindingView{path: b.Path, name: b.Name, isDefault: b.IsDefault})
	}
	return out
}

// workdirStateForPath 从管理器状态表取某个工作目录的当前状态。
func (s *Server) workdirStateForPath(path string) (workstate.ServiceState, bool) {
	if s.workdirs == nil {
		return workstate.ServiceState{}, false
	}
	for _, st := range s.workdirs.List() {
		if sameDataDir(st.Path, path) {
			return st, true
		}
	}
	return workstate.ServiceState{}, false
}

// handleWorkdirsList 返回当前激活工作目录与全部工作目录业务服务状态。
func (s *Server) handleWorkdirsList(w http.ResponseWriter, r *http.Request) {
	active := ""
	var states []workstate.ServiceState
	if s.workdirs != nil {
		active = s.workdirs.Active()
		states = s.workdirs.List()
	} else if st := s.currentServiceState(); st != nil {
		// headless 路径没有 Manager：按单目录单服务合成一条状态。
		active = s.cfg.DataDir
		states = []workstate.ServiceState{*st}
	}
	bindings := s.listBindingViews()
	items := make([]workdirItemJSON, 0, len(states))
	for _, st := range states {
		items = append(items, s.workdirItem(st, bindings, active))
	}
	chooserURL := ""
	if s.workdirs != nil {
		if base := strings.TrimRight(s.workdirs.ChooserURL(), "/"); base != "" {
			chooserURL = base + "/?workdir=" + url.QueryEscape(active)
		}
	}
	writeJSON(w, http.StatusOK, workdirsJSON{Active: active, Workdirs: items, ChooserURL: chooserURL})
}

// handleWorkdirsSwitch 把 active 设为 path 并返回 desktop_url（同一窗口切换）。
func (s *Server) handleWorkdirsSwitch(w http.ResponseWriter, r *http.Request) {
	if s.workdirs == nil {
		writeError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
		return
	}
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "目录不能为空")
		return
	}
	desktopURL, err := s.workdirs.Switch(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "not_bound", "该工作目录未绑定")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "desktop_url": desktopURL})
}

// handleWorkdirsServiceRestart 重启一个工作目录的业务服务（只停/起该目录服务）。
func (s *Server) handleWorkdirsServiceRestart(w http.ResponseWriter, r *http.Request) {
	if s.workdirs == nil {
		writeError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
		return
	}
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "目录不能为空")
		return
	}
	st, err := s.workdirs.Restart(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "not_bound", "该工作目录未绑定")
		return
	}
	writeJSON(w, http.StatusOK, workdirServiceRestartJSON{
		workdirItemJSON: s.workdirItem(st, s.listBindingViews(), s.workdirs.Active()),
		DesktopURL:      workdirDesktopURL(st),
	})
}

// handleWorkdirsAutoPort 为 port_conflict_workdir 的工作目录一键自动分配可用端口并启动服务。
func (s *Server) handleWorkdirsAutoPort(w http.ResponseWriter, r *http.Request) {
	if s.workdirs == nil {
		writeError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
		return
	}
	var req dataDirPathRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "目录不能为空")
		return
	}
	st, err := s.workdirs.AutoAssignPort(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "auto_port_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, workdirServiceRestartJSON{
		workdirItemJSON: s.workdirItem(st, s.listBindingViews(), s.workdirs.Active()),
		DesktopURL:      workdirDesktopURL(st),
	})
}
