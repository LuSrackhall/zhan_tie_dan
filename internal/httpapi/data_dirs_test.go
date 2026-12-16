package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

// withTestUserConfigDir 把 os.UserConfigDir 指向临时目录，隔离注册表文件。
func withTestUserConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	t.Setenv("LOCALAPPDATA", dir)
	return dir
}

func dataDirsFor(t *testing.T, env *testEnv) dataDirsJSON {
	t.Helper()
	rec := env.do(newRequest(http.MethodGet, "/api/data/dirs", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/data/dirs status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got dataDirsJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestDataDirsList(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t)

	got := dataDirsFor(t, env)
	if got.Current != filepath.Dir(env.configPath) {
		t.Fatalf("current = %q, want %q", got.Current, filepath.Dir(env.configPath))
	}
	if len(got.Dirs) != 1 {
		t.Fatalf("dirs = %+v, want one current row", got.Dirs)
	}
	if got.Dirs[0].Path != got.Current || got.Dirs[0].Name != filepath.Base(got.Current) || !got.Dirs[0].IsCurrent || got.Dirs[0].IsDefault || got.Dirs[0].InUse {
		t.Fatalf("dirs[0] = %+v, want current dir row", got.Dirs[0])
	}

	other := t.TempDir()
	if err := config.AddDataDirBinding(other); err != nil {
		t.Fatal(err)
	}
	got = dataDirsFor(t, env)
	if len(got.Dirs) != 2 || got.Dirs[0].Path != other {
		t.Fatalf("dirs = %+v, want %q", got.Dirs, other)
	}
	if got.Dirs[0].IsCurrent || got.Dirs[0].IsDefault || got.Dirs[0].InUse {
		t.Fatalf("flags = %+v, want all false", got.Dirs[0])
	}

	env.srv.workdirs = &fakeWorkdirs{states: []workstate.ServiceState{{Path: other, Name: "other", State: workstate.StateRunning}}}
	got = dataDirsFor(t, env)
	env.srv.workdirs = nil
	if !got.Dirs[0].InUse {
		t.Fatalf("in_use = false while workdir service running: %+v", got.Dirs[0])
	}

	if err := config.SetDefaultDataDir(other); err != nil {
		t.Fatal(err)
	}
	got = dataDirsFor(t, env)
	if !got.Dirs[0].IsDefault || got.Default != other {
		t.Fatalf("default = %q, dir = %+v, want default %q", got.Default, got.Dirs[0], other)
	}
}

func TestDataDirsAdd(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t)
	target := filepath.Join(t.TempDir(), "new-data")

	rec := env.do(postJSON("/api/data/dirs", `{"path":"`+target+`"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/data/dirs = %d, body = %s", rec.Code, rec.Body.String())
	}
	bindings, err := config.ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Path != target {
		t.Fatalf("bindings = %+v, want %q", bindings, target)
	}

	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = env.do(postJSON("/api/data/dirs", `{"path":"`+file+`"}`, loopbackAddr))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_path"`) {
		t.Fatalf("invalid path = %d, %s", rec.Code, rec.Body.String())
	}

	badConfig := t.TempDir()
	if err := os.WriteFile(filepath.Join(badConfig, config.FileName), []byte(`{"print":{"template":"nope"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = env.do(postJSON("/api/data/dirs", `{"path":"`+badConfig+`"}`, loopbackAddr))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_config"`) {
		t.Fatalf("invalid config = %d, %s", rec.Code, rec.Body.String())
	}
}

func TestDataDirsOpen(t *testing.T) {
	withTestUserConfigDir(t)
	var switched []string
	env := newTestEnv(t, func(opts *Options) {
		opts.Workdirs = &fakeWorkdirs{switchFn: func(path string) (string, error) {
			switched = append(switched, path)
			return "http://127.0.0.1:6680/app/", nil
		}}
	})
	target := t.TempDir()

	rec := env.do(postJSON("/api/data/dirs/open", `{"path":"`+target+`"}`, loopbackAddr))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"not_bound"`) {
		t.Fatalf("unbound open = %d, %s", rec.Code, rec.Body.String())
	}
	if len(switched) != 0 {
		t.Fatal("switch called for unbound path")
	}
	if err := config.AddDataDirBinding(target); err != nil {
		t.Fatal(err)
	}
	rec = env.do(postJSON("/api/data/dirs/open", `{"path":"`+target+`"}`, loopbackAddr))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"desktop_url"`) {
		t.Fatalf("open = %d, %s", rec.Code, rec.Body.String())
	}
	if len(switched) != 1 || switched[0] != target {
		t.Fatalf("switched = %v, want [%s]", switched, target)
	}
}

func TestDataDirsDefault(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t)
	target := t.TempDir()
	if err := config.AddDataDirBinding(target); err != nil {
		t.Fatal(err)
	}
	rec := env.do(postJSON("/api/data/dirs/default", `{"path":"`+target+`"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("default = %d, %s", rec.Code, rec.Body.String())
	}
	got := dataDirsFor(t, env)
	if got.Default != target || !got.Dirs[0].IsDefault {
		t.Fatalf("default response = %+v", got)
	}
}

func TestDataDirsRemove(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t)
	current := filepath.Dir(env.configPath)
	if err := config.AddDataDirBinding(current); err != nil {
		t.Fatal(err)
	}
	if err := config.AddDataDirBinding(t.TempDir()); err != nil {
		t.Fatal(err)
	}

	rec := env.do(postJSON("/api/data/dirs/remove", `{"path":"`+current+`"}`, loopbackAddr))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"cannot_remove_current"`) {
		t.Fatalf("remove current = %d, %s", rec.Code, rec.Body.String())
	}

	other := t.TempDir()
	if err := config.AddDataDirBinding(other); err != nil {
		t.Fatal(err)
	}
	rec = env.do(postJSON("/api/data/dirs/remove", `{"path":"`+other+`"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("remove other = %d, %s", rec.Code, rec.Body.String())
	}
	bindings, err := config.ListDataDirBindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if b.Path == other {
			t.Fatalf("removed path still bound: %+v", bindings)
		}
	}
}

func TestDataDirsAdminOnly(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/data/dirs", "", lanAddr))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("lan GET /api/data/dirs = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, newRequest(http.MethodGet, "/api/data/dirs", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback GET = %d, want 200", rec.Code)
	}
}

func TestDataDirsNameAndRename(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t)
	target := t.TempDir()

	rec := env.do(postJSON("/api/data/dirs", `{"path":"`+target+`","name":"年度报表"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/data/dirs with name = %d, %s", rec.Code, rec.Body.String())
	}
	got := dataDirsFor(t, env)
	if len(got.Dirs) != 2 || got.Dirs[0].Name != "年度报表" {
		t.Fatalf("dirs name = %+v", got.Dirs)
	}

	rec = env.do(postJSON("/api/data/dirs/rename", `{"path":"`+target+`","name":"新名字"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/data/dirs/rename = %d, %s", rec.Code, rec.Body.String())
	}
	got = dataDirsFor(t, env)
	if got.Dirs[0].Name != "新名字" {
		t.Fatalf("renamed dir = %+v", got.Dirs[0])
	}

	rec = env.do(postJSON("/api/data/dirs/rename", `{"path":"`+target+`","name":"   "}`, loopbackAddr))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_name"`) {
		t.Fatalf("blank rename = %d, %s", rec.Code, rec.Body.String())
	}
	rec = env.do(postJSON("/api/data/dirs/rename", `{"path":"/not-bound","name":"x"}`, loopbackAddr))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unbound rename = %d, %s", rec.Code, rec.Body.String())
	}
}
