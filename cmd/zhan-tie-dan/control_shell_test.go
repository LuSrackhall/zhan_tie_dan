package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

func TestControlShellPage(t *testing.T) {
	h := newControlShellHandler(controlShellDeps{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"workdir-chooser", "chooser-head", "chooser-brand", "chooser-sub", "选择工作目录", "选择一个工作目录进入",
		"workdir-default-card", "workdir-default-name", "workdir-default-path", "进入默认工作目录",
		"workdir-section", "workdir-count", "workdir-item", "workdir-running", "workdir-default", "workdir-current",
		"workdir-state", "workdir-open", "workdir-new", "workdir-empty", "还没有工作目录", "选择一个文件夹，作为你的第一个工作目录",
		"data-dir-setup", "新建工作目录", "空文件夹将新建一套数据，已有数据将直接接续",
		"selected-path", "name-input", "default-checkbox", "setup-error", "pick-button", "confirm-button", "setup-cancel",
		"port-error-banner", `role="alert"`, "port-error-title", "port-error-text",
		"port-error-retry", "port-error-change-port", "port-error-restart-service", "port-error-auto-port",
		"自动分配端口",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
	for _, gone := range []string{
		"每个工作目录 = 有一套自己的数据与业务服务",
		"默认项置顶：点「进入默认工作目录」直接进入",
		"使用前请先绑定数据目录（存放全部单据数据）",
		"config.json，修改 http.port 后点",
		"请到「数据安全 → 网络设置」修改其中一个端口",
	} {
		if strings.Contains(body, gone) {
			t.Fatalf("page still contains old copy %q", gone)
		}
	}
}

func TestControlShellListAndSwitch(t *testing.T) {
	states := []workstate.ServiceState{
		{Path: "/tmp/work-a", Name: "甲", ConfiguredPort: 6680, EffectivePort: 6680, State: "running"},
		{Path: "/tmp/work-b", Name: "乙", ConfiguredPort: 6681, State: "port_in_use", ErrorCode: "port_in_use", ErrorDetail: "端口 6681 被占用"},
	}
	var switched string
	h := newControlShellHandler(controlShellDeps{
		listStates: func() []workstate.ServiceState { return states },
		active:     func() string { return "/tmp/work-a" },
		switchWorkdir: func(p string) (string, error) {
			switched = p
			return "http://127.0.0.1:6681/app/", nil
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workdirs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body controlShellWorkdirs
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Workdirs) != 2 || body.Workdirs[0].Name != "甲" || body.Workdirs[1].State != "port_in_use" {
		t.Fatalf("workdirs = %+v", body.Workdirs)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workdirs/switch", strings.NewReader(`{"path":"/tmp/work-b"}`)))
	if rec.Code != http.StatusOK || switched != "/tmp/work-b" {
		t.Fatalf("switch = %d, switched = %q, body = %s", rec.Code, switched, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "desktop_url") {
		t.Fatalf("switch body = %s", rec.Body.String())
	}
}

func TestControlShellRestartReturnsDesktopURL(t *testing.T) {
	var gotPath string
	h := newControlShellHandler(controlShellDeps{
		restartService: func(p string) (workstate.ServiceState, error) {
			gotPath = p
			return workstate.ServiceState{Path: p, Name: "乙", ConfiguredPort: 6681, EffectivePort: 6681, State: workstate.StateRunning}, nil
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workdirs/service/restart", strings.NewReader(`{"path":"/tmp/work-b"}`)))
	if rec.Code != http.StatusOK || gotPath != "/tmp/work-b" {
		t.Fatalf("restart = %d, path = %q, body = %s", rec.Code, gotPath, rec.Body.String())
	}
	var body struct {
		State      string `json:"state"`
		DesktopURL string `json:"desktop_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.State != workstate.StateRunning || body.DesktopURL != "http://127.0.0.1:6681/app/" {
		t.Fatalf("restart body = %+v", body)
	}
}

func TestControlShellRestartFailureHasNoDesktopURL(t *testing.T) {
	h := newControlShellHandler(controlShellDeps{
		restartService: func(p string) (workstate.ServiceState, error) {
			return workstate.ServiceState{Path: p, State: workstate.StatePortInUse, ErrorCode: "port_in_use", ErrorDetail: "端口被占用"}, nil
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workdirs/service/restart", strings.NewReader(`{"path":"/tmp/work-b"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("restart = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["state"] != workstate.StatePortInUse || body["desktop_url"] != "" {
		t.Fatalf("restart body = %s", rec.Body.String())
	}
}

func TestControlShellAutoPortReturnsDesktopURL(t *testing.T) {
	var gotPath string
	h := newControlShellHandler(controlShellDeps{
		autoAssignPort: func(p string) (workstate.ServiceState, error) {
			gotPath = p
			return workstate.ServiceState{Path: p, Name: "乙", ConfiguredPort: 6681, EffectivePort: 6681, State: workstate.StateRunning}, nil
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workdirs/auto-port", strings.NewReader(`{"path":"/tmp/work-b"}`)))
	if rec.Code != http.StatusOK || gotPath != "/tmp/work-b" {
		t.Fatalf("auto-port = %d, path = %q, body = %s", rec.Code, gotPath, rec.Body.String())
	}
	var body struct {
		State      string `json:"state"`
		DesktopURL string `json:"desktop_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.State != workstate.StateRunning || body.DesktopURL != "http://127.0.0.1:6681/app/" {
		t.Fatalf("auto-port body = %+v", body)
	}
}

func TestControlShellBindReturnsDesktopURL(t *testing.T) {
	dir := t.TempDir()
	var switched string
	h := newControlShellHandler(controlShellDeps{
		validateChangeDir: func(p string) (string, error) { return p, nil },
		addDataDirBinding: func(p, n string) error { return nil },
		startWorkdir:      func(p string) error { return nil },
		switchWorkdir: func(p string) (string, error) {
			switched = p
			return "http://127.0.0.1:6681/app/", nil
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/setup/bind", strings.NewReader(`{"path":"`+dir+`","name":"新目录"}`)))
	if rec.Code != http.StatusOK || switched != dir {
		t.Fatalf("bind = %d, switched = %q, body = %s", rec.Code, switched, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["desktop_url"] != "http://127.0.0.1:6681/app/" {
		t.Fatalf("bind body = %s", rec.Body.String())
	}
}
