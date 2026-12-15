package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

func TestWorkDirChooserPage(t *testing.T) {
	h := newWorkDirChooserHandler(workDirChooserDeps{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"workdir-chooser", "workdir-item", "workdir-running", "workdir-default", "workdir-enter-default", "workdir-open", "workdir-new", "进入默认工作目录", "新建工作目录…"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
	if strings.Contains(body, "重启") {
		t.Fatal("chooser page must not mention 重启")
	}
}

func TestWorkDirChooserListAndChoose(t *testing.T) {
	bindings := []config.DataDirBinding{
		{Path: "/tmp/work-a", Name: "甲", IsDefault: true},
		{Path: "/tmp/work-b", Name: "乙"},
	}
	var chosen string
	h := newWorkDirChooserHandler(workDirChooserDeps{
		listBindings: func() ([]config.DataDirBinding, error) { return bindings, nil },
		inUse:        func(p string) bool { return p == "/tmp/work-b" },
		onChoose:     func(p string) { chosen = p },
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workdir/list", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Dirs []workDirChooserItem `json:"dirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Dirs) != 2 || body.Dirs[0].Name != "甲" || !body.Dirs[0].IsDefault || !body.Dirs[1].InUse {
		t.Fatalf("list = %+v", body.Dirs)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workdir/choose", strings.NewReader(`{"path":"/tmp/work-b"}`)))
	if rec.Code != http.StatusOK || chosen != "/tmp/work-b" {
		t.Fatalf("choose = %d, chosen=%q, body=%s", rec.Code, chosen, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workdir/choose", strings.NewReader(`{"path":"/tmp/unknown"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown choose = %d", rec.Code)
	}
}

func TestShouldRunWorkDirChooser(t *testing.T) {
	t.Setenv("ZTD_DATA_DIR", "")
	if !shouldRunWorkDirChooser(false, "") {
		t.Fatal("bound non-env non-flag startup should show chooser")
	}
	if shouldRunWorkDirChooser(true, "") {
		t.Fatal("headless should not show chooser")
	}
	if shouldRunWorkDirChooser(false, "/tmp/work-a") {
		t.Fatal("--data-dir should skip chooser")
	}
	t.Setenv("ZTD_DATA_DIR", "/tmp/work-env")
	if shouldRunWorkDirChooser(false, "") {
		t.Fatal("ZTD_DATA_DIR should skip chooser")
	}
}
