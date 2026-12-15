package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/appicon"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed data_dir_setup.html
var dataDirSetupHTML []byte

const (
	// dataDirSetupUniqueID 是引导窗口的固定 SingleInstance uniqueID：只允许一个引导窗口。
	dataDirSetupUniqueID = "com.lusrackhall.zhantiedan.setup"
	dataDirSetupTitle    = "凭证助手 · 绑定数据目录"
)

// dataDirSetupDeps 是引导 HTTP 服务的可替换依赖（测试用）。
type dataDirSetupDeps struct {
	validateChangeDir   func(string) (string, error)
	writeDataDirPointer func(string) error
	addDataDirBinding   func(string, string) error
	setDefaultDataDir   func(string) error
	pickDirectory       func(string) (string, bool, error)
	onBound             func(string)
}

// newDataDirSetupHandler 构造引导窗口页面的 HTTP 处理器：
//
//	GET  /                            内嵌引导页（.data-dir-setup）
//	POST /api/setup/pick-directory    调 desktop.Actions.PickDirectory 原生选择框
//	POST /api/setup/bind              {"path"} → ValidateChangeDir → WriteDataDirPointer → {"bound":true}
func newDataDirSetupHandler(deps dataDirSetupDeps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(dataDirSetupHTML)
	})

	mux.HandleFunc("POST /api/setup/pick-directory", func(w http.ResponseWriter, r *http.Request) {
		if deps.pickDirectory == nil {
			writeSetupError(w, http.StatusServiceUnavailable, "desktop_unavailable", "选择目录仅在桌面应用内可用")
			return
		}
		title := "选择数据目录"
		var req struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		if strings.TrimSpace(req.Title) != "" {
			title = strings.TrimSpace(req.Title)
		}
		path, ok, err := deps.pickDirectory(title)
		if err != nil {
			writeSetupError(w, http.StatusInternalServerError, "pick_failed", "打开目录选择对话框失败")
			return
		}
		writeSetupJSON(w, http.StatusOK, map[string]any{"path": path, "ok": ok})
	})

	mux.HandleFunc("POST /api/setup/bind", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path        string `json:"path"`
			Name        string `json:"name"`
			MakeDefault bool   `json:"make_default"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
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
			switch {
			case errors.Is(err, datafs.ErrDatabaseTooNew):
				writeSetupError(w, http.StatusBadRequest, "database_too_new", err.Error())
			case errors.Is(err, datafs.ErrInvalidDatabase):
				writeSetupError(w, http.StatusBadRequest, "invalid_database", err.Error())
			case errors.Is(err, datafs.ErrInvalidConfig):
				writeSetupError(w, http.StatusBadRequest, "invalid_config", err.Error())
			case errors.Is(err, datafs.ErrNotWritable):
				writeSetupError(w, http.StatusBadRequest, "not_writable", err.Error())
			default:
				writeSetupError(w, http.StatusBadRequest, "invalid_path", err.Error())
			}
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
		if err := deps.writeDataDirPointer(abs); err != nil {
			writeSetupError(w, http.StatusInternalServerError, "pointer_write_failed", "写入数据目录设置失败")
			return
		}
		writeSetupJSON(w, http.StatusOK, map[string]any{"bound": true})
		if deps.onBound != nil {
			deps.onBound(abs)
		}
	})
	return mux
}

func writeSetupJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeSetupError(w http.ResponseWriter, status int, code, detail string) {
	writeSetupJSON(w, status, map[string]string{"error": code, "detail": detail})
}

// runDataDirSetup 显示「凭证助手 · 绑定数据目录」引导窗口并等待用户绑定。
// 引导窗口是独立轻量 Wails 窗口（640×480），配 127.0.0.1:0 临时 HTTP 服务，
// 只服务一个内嵌 HTML 页。绑定成功（POST /api/setup/bind）后返回所选目录；
// 用户关闭窗口未绑定则返回错误（未绑定前无主界面可用）。
func runDataDirSetup() (string, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("启动数据目录绑定服务失败：%w", err)
	}
	defer ln.Close()

	boundCh := make(chan string, 1)
	handler := newDataDirSetupHandler(dataDirSetupDeps{
		validateChangeDir:   datafs.ValidateChangeDir,
		writeDataDirPointer: config.WriteDataDirPointer,
		addDataDirBinding:   func(path, name string) error { return config.AddDataDirBinding(path, name) },
		setDefaultDataDir:   config.SetDefaultDataDir,
		pickDirectory:       (&desktop.Actions{}).PickDirectory,
		onBound: func(dir string) {
			select {
			case boundCh <- dir:
			default:
			}
		},
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	wailsApp := application.New(application.Options{
		Name:        "凭证助手",
		Description: "原始凭证粘贴单生成与打印工具",
		Icon:        appicon.PNG,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: dataDirSetupUniqueID,
			ExitCode: 0,
		},
	})
	_ = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  dataDirSetupTitle,
		Width:  640,
		Height: 480,
		URL:    "http://" + ln.Addr().String() + "/",
	})

	chosen := make(chan string, 1)
	go func() {
		dir := <-boundCh
		chosen <- dir
		wailsApp.Quit()
	}()
	if err := wailsApp.Run(); err != nil {
		return "", err
	}
	select {
	case dir := <-chosen:
		return dir, nil
	default:
		return "", errors.New("尚未绑定数据目录就关闭了引导窗口")
	}
}
