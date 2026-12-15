package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/appicon"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/instance"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed workdir_chooser.html
var workDirChooserHTML []byte

const (
	// workDirChooserUniqueID 是工作目录选择窗口的固定 SingleInstance uniqueID。
	workDirChooserUniqueID = "com.lusrackhall.zhantiedan.workdir-chooser"
	workDirChooserTitle    = "凭证助手 · 选择工作目录"
)

// workDirChooserDeps 是工作目录选择页 HTTP 服务的可替换依赖（测试用）。
type workDirChooserDeps struct {
	listBindings      func() ([]config.DataDirBinding, error)
	inUse             func(string) bool
	validateChangeDir func(string) (string, error)
	pickDirectory     func(string) (string, bool, error)
	addDataDirBinding func(string, string) error
	setDefaultDataDir func(string) error
	onChoose          func(string)
}

type workDirChooserItem struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
	InUse     bool   `json:"in_use"`
}

// newWorkDirChooserHandler 构造「凭证助手 · 选择工作目录」窗口页面的 HTTP 处理器：
//
//	GET  /                           内嵌选择页（.workdir-chooser）
//	GET  /api/workdir/list           全部工作目录（名称/路径/运行状态/默认）
//	POST /api/workdir/choose         {"path"} → 选中后交给 runWorkDirChooser
//	POST /api/workdir/pick-directory 调用原生目录选择框（新建工作目录…）
//	POST /api/workdir/create         {"path","name","make_default"} → 新建工作目录
func newWorkDirChooserHandler(deps workDirChooserDeps) http.Handler {
	if deps.listBindings == nil {
		deps.listBindings = config.ListDataDirBindings
	}
	if deps.inUse == nil {
		deps.inUse = instance.InUse
	}
	if deps.validateChangeDir == nil {
		deps.validateChangeDir = datafs.ValidateChangeDir
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(workDirChooserHTML)
	})
	mux.HandleFunc("GET /api/workdir/list", func(w http.ResponseWriter, r *http.Request) {
		bindings, err := deps.listBindings()
		if err != nil {
			writeSetupError(w, http.StatusInternalServerError, "internal", "读取工作目录失败")
			return
		}
		items := make([]workDirChooserItem, 0, len(bindings))
		for _, b := range bindings {
			items = append(items, workDirChooserItem{Path: b.Path, Name: b.Name, IsDefault: b.IsDefault, InUse: deps.inUse(b.Path)})
		}
		writeSetupJSON(w, http.StatusOK, map[string]any{"dirs": items})
	})
	mux.HandleFunc("POST /api/workdir/choose", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
			return
		}
		path := strings.TrimSpace(req.Path)
		bindings, err := deps.listBindings()
		if err != nil {
			writeSetupError(w, http.StatusInternalServerError, "internal", "读取工作目录失败")
			return
		}
		found := false
		for _, b := range bindings {
			if config.DataDirFingerprint(b.Path) == config.DataDirFingerprint(path) {
				path = b.Path
				found = true
				break
			}
		}
		if !found {
			writeSetupError(w, http.StatusBadRequest, "not_bound", "该工作目录未绑定")
			return
		}
		writeSetupJSON(w, http.StatusOK, map[string]any{"chosen": true})
		if deps.onChoose != nil {
			deps.onChoose(path)
		}
	})
	mux.HandleFunc("POST /api/workdir/pick-directory", func(w http.ResponseWriter, r *http.Request) {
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
	})
	mux.HandleFunc("POST /api/workdir/create", func(w http.ResponseWriter, r *http.Request) {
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
		writeSetupJSON(w, http.StatusOK, map[string]any{"created": true, "path": abs})
	})
	return mux
}

// runWorkDirChooser 显示「凭证助手 · 选择工作目录」窗口并等待用户选择。
// 选中的目录经 onChoose 返回；调用方用 --data-dir 重新拉起该目录的独立窗口。
func runWorkDirChooser() (string, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("启动工作目录选择服务失败：%w", err)
	}
	defer ln.Close()

	chosenCh := make(chan string, 1)
	handler := newWorkDirChooserHandler(workDirChooserDeps{
		listBindings:      config.ListDataDirBindings,
		inUse:             instance.InUse,
		validateChangeDir: datafs.ValidateChangeDir,
		pickDirectory:     (&desktop.Actions{}).PickDirectory,
		addDataDirBinding: func(path, name string) error { return config.AddDataDirBinding(path, name) },
		setDefaultDataDir: config.SetDefaultDataDir,
		onChoose: func(path string) {
			select {
			case chosenCh <- path:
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
			UniqueID: workDirChooserUniqueID,
			ExitCode: 0,
		},
	})
	_ = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  workDirChooserTitle,
		Width:  720,
		Height: 560,
		URL:    "http://" + ln.Addr().String() + "/",
	})

	chosen := make(chan string, 1)
	go func() {
		dir := <-chosenCh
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
		return "", errors.New("尚未选择工作目录就关闭了选择窗口")
	}
}
