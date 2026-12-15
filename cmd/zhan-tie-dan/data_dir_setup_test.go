package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
)

func TestDataDirSetupPage(t *testing.T) {
	h := newDataDirSetupHandler(dataDirSetupDeps{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"data-dir-setup", "使用前请先绑定数据目录（存放全部单据数据）", "选择数据目录…", "确认", "名称", "设为默认"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
}

func TestDataDirSetupBind(t *testing.T) {
	target := filepath.Join(t.TempDir(), "new-data")
	var wrote string
	var bound string
	h := newDataDirSetupHandler(dataDirSetupDeps{
		validateChangeDir:   datafs.ValidateChangeDir,
		writeDataDirPointer: func(dir string) error { wrote = dir; return nil },
		onBound:             func(dir string) { bound = dir },
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/setup/bind", strings.NewReader(fmt.Sprintf(`{"path":%q}`, target)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"bound":true`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if wrote == "" || wrote != target {
		t.Fatalf("wrote = %q, want %q", wrote, target)
	}
	if bound != target {
		t.Fatalf("bound = %q, want %q", bound, target)
	}
}

func TestDataDirSetupBindRejectsInvalidPath(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	h := newDataDirSetupHandler(dataDirSetupDeps{
		validateChangeDir:   datafs.ValidateChangeDir,
		writeDataDirPointer: func(string) error { called = true; return nil },
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/setup/bind", strings.NewReader(fmt.Sprintf(`{"path":%q}`, filePath))))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_path"`) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("writeDataDirPointer called on invalid path")
	}
}

func TestDataDirSetupBindRejectsInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(`{"print":{"template":"nope"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newDataDirSetupHandler(dataDirSetupDeps{validateChangeDir: datafs.ValidateChangeDir})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/setup/bind", strings.NewReader(fmt.Sprintf(`{"path":%q}`, dir))))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_config"`) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestDataDirSetupPickDirectory(t *testing.T) {
	h := newDataDirSetupHandler(dataDirSetupDeps{
		pickDirectory: func(title string) (string, bool, error) {
			if title != "选择数据目录" {
				t.Fatalf("title = %q", title)
			}
			return "/tmp/picked", true, nil
		},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/setup/pick-directory", strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/tmp/picked") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestDataDirSetupBindWithNameAndDefault(t *testing.T) {
	target := filepath.Join(t.TempDir(), "workdir-a")
	var gotPath, gotName string
	var defaultCalled string
	h := newDataDirSetupHandler(dataDirSetupDeps{
		validateChangeDir:   datafs.ValidateChangeDir,
		writeDataDirPointer: func(string) error { return nil },
		addDataDirBinding: func(path, name string) error {
			gotPath, gotName = path, name
			return nil
		},
		setDefaultDataDir: func(path string) error { defaultCalled = path; return nil },
	})
	rec := httptest.NewRecorder()
	body := fmt.Sprintf(`{"path":%q,"name":"我的工作目录","make_default":true}`, target)
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/setup/bind", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if gotPath != target || gotName != "我的工作目录" {
		t.Fatalf("addDataDirBinding = %q, %q", gotPath, gotName)
	}
	if defaultCalled != target {
		t.Fatalf("setDefaultDataDir = %q, want %q", defaultCalled, target)
	}
}
