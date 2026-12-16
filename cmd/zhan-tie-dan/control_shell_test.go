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
	for _, want := range []string{"workdir-chooser", "workdir-item", "workdir-running", "workdir-default", "workdir-enter-default", "workdir-open", "workdir-new", "进入默认工作目录", "新建工作目录…", "data-dir-setup", "使用前请先绑定数据目录（存放全部单据数据）"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
	if strings.Contains(body, "重启") {
		t.Fatal("control shell page must not mention 重启")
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
