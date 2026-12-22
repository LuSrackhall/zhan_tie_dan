package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
	"github.com/LuSrackhall/zhan_tie_dan/internal/worksvc"
)

//go:embed control_shell.html
var controlShellHTML []byte

// controlShellDeps 是控制壳 HTTP 服务的可替换依赖（测试用）。
type controlShellDeps struct {
	listStates        func() []workstate.ServiceState
	active            func() string
	switchWorkdir     func(string) (string, error)
	restartService    func(string) (workstate.ServiceState, error)
	autoAssignPort    func(string) (workstate.ServiceState, error)
	startWorkdir      func(string) error
	listBindings      func() ([]config.DataDirBinding, error)
	validateChangeDir func(string) (string, error)
	pickDirectory     func(string) (string, bool, error)
	addDataDirBinding func(string, string) error
	setDefaultDataDir func(string) error
	onNavigate        func(string)
}

type controlShellWorkdir struct {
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

type controlShellWorkdirs struct {
	Active   string                `json:"active"`
	Workdirs []controlShellWorkdir `json:"workdirs"`
}

type controlShellRestartResponse struct {
	workstate.ServiceState
	DesktopURL string `json:"desktop_url"`
}

func controlShellDesktopURL(st workstate.ServiceState) string {
	if st.State == workstate.StateRunning && st.EffectivePort > 0 && st.EffectivePort == st.ConfiguredPort {
		return fmt.Sprintf("http://127.0.0.1:%d/app/", st.EffectivePort)
	}
	return ""
}

// newControlShellHandler 构造控制壳页面（主窗口初始页/状态与错误页）的 HTTP 处理器：
//
//	GET  /                              内嵌控制壳页（.workdir-chooser / .data-dir-setup）
//	GET  /api/workdirs                  工作目录业务服务状态表
//	POST /api/workdirs/switch           {"path"} → {ok, desktop_url}（同窗口切换）
//	POST /api/workdirs/service/restart  {"path"} → state JSON
//	POST /api/setup/pick-directory      原生目录选择框
//	POST /api/setup/bind                {"path","name","make_default"} → 新建工作目录并起服务
func newControlShellHandler(deps controlShellDeps) http.Handler {
	if deps.listStates == nil {
		deps.listStates = func() []workstate.ServiceState { return nil }
	}
	if deps.active == nil {
		deps.active = func() string { return "" }
	}
	if deps.listBindings == nil {
		deps.listBindings = config.ListDataDirBindings
	}
	if deps.validateChangeDir == nil {
		deps.validateChangeDir = datafs.ValidateChangeDir
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(controlShellHTML)
	})
	mux.HandleFunc("GET /api/workdirs", func(w http.ResponseWriter, r *http.Request) {
		states := deps.listStates()
		bindings, _ := deps.listBindings()
		active := deps.active()
		items := make([]controlShellWorkdir, 0, len(states))
		for _, st := range states {
			item := controlShellWorkdir{
				Path: st.Path, Name: st.Name,
				ConfiguredPort: st.ConfiguredPort, EffectivePort: st.EffectivePort,
				State: st.State, ErrorCode: st.ErrorCode, ErrorDetail: st.ErrorDetail,
				ConflictWith: st.ConflictWith,
			}
			for _, b := range bindings {
				if config.DataDirFingerprint(b.Path) == config.DataDirFingerprint(st.Path) {
					item.Name = b.Name
					item.IsDefault = b.IsDefault
					break
				}
			}
			item.IsCurrent = active != "" && config.DataDirFingerprint(active) == config.DataDirFingerprint(st.Path)
			items = append(items, item)
		}
		writeSetupJSON(w, http.StatusOK, controlShellWorkdirs{Active: active, Workdirs: items})
	})
	mux.HandleFunc("POST /api/workdirs/switch", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
			return
		}
		if deps.switchWorkdir == nil {
			writeSetupError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
			return
		}
		desktopURL, err := deps.switchWorkdir(strings.TrimSpace(req.Path))
		if err != nil {
			writeSetupError(w, http.StatusBadRequest, "not_bound", "该工作目录未绑定")
			return
		}
		writeSetupJSON(w, http.StatusOK, map[string]any{"ok": true, "desktop_url": desktopURL})
		if deps.onNavigate != nil {
			deps.onNavigate(desktopURL)
		}
	})
	mux.HandleFunc("POST /api/workdirs/service/restart", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
			return
		}
		if deps.restartService == nil {
			writeSetupError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
			return
		}
		st, err := deps.restartService(strings.TrimSpace(req.Path))
		if err != nil {
			writeSetupError(w, http.StatusBadRequest, "not_bound", "该工作目录未绑定")
			return
		}
		writeSetupJSON(w, http.StatusOK, controlShellRestartResponse{
			ServiceState: st,
			DesktopURL:   controlShellDesktopURL(st),
		})
	})
	mux.HandleFunc("POST /api/workdirs/auto-port", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
			return
		}
		if deps.autoAssignPort == nil {
			writeSetupError(w, http.StatusServiceUnavailable, "workdirs_unavailable", "工作目录服务管理器不可用")
			return
		}
		st, err := deps.autoAssignPort(strings.TrimSpace(req.Path))
		if err != nil {
			writeSetupError(w, http.StatusBadRequest, "auto_port_failed", err.Error())
			return
		}
		writeSetupJSON(w, http.StatusOK, controlShellRestartResponse{
			ServiceState: st,
			DesktopURL:   controlShellDesktopURL(st),
		})
	})
	pick := func(w http.ResponseWriter, r *http.Request) {
		if deps.pickDirectory == nil {
			writeSetupError(w, http.StatusServiceUnavailable, "desktop_unavailable", "选择目录仅在桌面应用内可用")
			return
		}
		path, ok, err := deps.pickDirectory("选择工作目录")
		if err != nil {
			writeSetupError(w, http.StatusInternalServerError, "pick_failed", "打开目录选择对话框失败")
			return
		}
		writeSetupJSON(w, http.StatusOK, map[string]any{"path": path, "ok": ok})
	}
	mux.HandleFunc("POST /api/setup/pick-directory", pick)
	mux.HandleFunc("POST /api/workdir/pick-directory", pick)

	bind := func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path        string `json:"path"`
			Name        string `json:"name"`
			MakeDefault bool   `json:"make_default"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
			return
		}
		path := strings.TrimSpace(req.Path)
		if path == "" {
			writeSetupError(w, http.StatusBadRequest, "invalid_path", "目录不能为空")
			return
		}
		abs, err := deps.validateChangeDir(path)
		if err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid_path", err.Error())
			return
		}
		if deps.addDataDirBinding != nil {
			if err := deps.addDataDirBinding(abs, req.Name); err != nil {
				if errors.Is(err, config.ErrInvalidDataDirName) {
					writeSetupError(w, http.StatusBadRequest, "invalid_name", err.Error())
					return
				}
				writeSetupError(w, http.StatusInternalServerError, "data_dirs_write_failed", "写入工作目录注册表失败")
				return
			}
		}
		if req.MakeDefault && deps.setDefaultDataDir != nil {
			if err := deps.setDefaultDataDir(abs); err != nil {
				writeSetupError(w, http.StatusInternalServerError, "data_dirs_write_failed", "设置默认工作目录失败")
				return
			}
		}
		if deps.startWorkdir != nil {
			if err := deps.startWorkdir(abs); err != nil {
				writeSetupError(w, http.StatusInternalServerError, "workdir_start_failed", "启动工作目录业务服务失败")
				return
			}
		}
		resp := map[string]any{"bound": true, "path": abs}
		if deps.switchWorkdir != nil {
			if desktopURL, err := deps.switchWorkdir(abs); err == nil && desktopURL != "" {
				resp["desktop_url"] = desktopURL
			}
		}
		writeSetupJSON(w, http.StatusOK, resp)
	}
	mux.HandleFunc("POST /api/setup/bind", bind)
	mux.HandleFunc("POST /api/workdir/create", bind)
	return mux
}

// controlShellServer 是主窗口控制壳 HTTP 服务（127.0.0.1:0）。
type controlShellServer struct {
	ln     net.Listener
	srv    *http.Server
	URL    string
	deps   *controlShellDeps
	cancel context.CancelFunc
}

// startControlShell 启动控制壳服务并返回其 URL（主窗口初始页）。
func startControlShell(manager *worksvc.Manager) (*controlShellServer, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("启动控制壳服务失败：%w", err)
	}
	deps := &controlShellDeps{
		listStates:     manager.List,
		active:         manager.Active,
		switchWorkdir:  manager.Switch,
		restartService: manager.Restart,
		autoAssignPort: manager.AutoAssignPort,
		startWorkdir:   manager.Start,
		listBindings:   config.ListDataDirBindings,
		pickDirectory:  (&desktop.Actions{}).PickDirectory,
		addDataDirBinding: func(path, name string) error {
			return config.AddDataDirBinding(path, name)
		},
		setDefaultDataDir: config.SetDefaultDataDir,
	}
	cs := &controlShellServer{
		ln:   ln,
		srv:  &http.Server{Handler: newControlShellHandler(*deps), ReadHeaderTimeout: 10 * time.Second},
		URL:  "http://" + ln.Addr().String() + "/",
		deps: deps,
	}
	ctx, cancel := context.WithCancel(context.Background())
	cs.cancel = cancel
	go func() { _ = cs.srv.Serve(ln) }()
	_ = ctx
	return cs, nil
}

// SetNavigate 设置同窗口切换的回调（mainWindow.SetURL）。
func (c *controlShellServer) SetNavigate(fn func(string)) {
	c.deps.onNavigate = fn
	// 处理器闭包在构造时拷贝了 deps 值（struct copy），这里把 onNavigate 一并更新。
	h := newControlShellHandler(*c.deps)
	c.srv.Handler = h
}

// Close 关闭控制壳服务。
func (c *controlShellServer) Close() {
	if c.cancel != nil {
		c.cancel()
	}
	_ = c.srv.Close()
	_ = c.ln.Close()
}

func writeSetupJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeSetupError(w http.ResponseWriter, status int, code, detail string) {
	writeSetupJSON(w, status, map[string]string{"error": code, "detail": detail})
}
