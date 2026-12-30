package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

type fakeWorkdirs struct {
	states       []workstate.ServiceState
	active       string
	chooserURL   string
	switchFn     func(string) (string, error)
	restartFn    func(string) (workstate.ServiceState, error)
	autoAssignFn func(string) (workstate.ServiceState, error)
	started      []string
	stopped      []string
	mdnsActive   bool
	mdnsError    string
}

func (f *fakeWorkdirs) List() []workstate.ServiceState { return f.states }
func (f *fakeWorkdirs) Active() string                 { return f.active }
func (f *fakeWorkdirs) Switch(path string) (string, error) {
	if f.switchFn != nil {
		return f.switchFn(path)
	}
	f.active = path
	return "http://127.0.0.1:6680/app/", nil
}
func (f *fakeWorkdirs) Restart(path string) (workstate.ServiceState, error) {
	if f.restartFn != nil {
		return f.restartFn(path)
	}
	return workstate.ServiceState{Path: path, State: workstate.StateRunning, ConfiguredPort: 6680, EffectivePort: 6680}, nil
}
func (f *fakeWorkdirs) AutoAssignPort(path string) (workstate.ServiceState, error) {
	if f.autoAssignFn != nil {
		return f.autoAssignFn(path)
	}
	return workstate.ServiceState{Path: path, State: workstate.StateRunning, ConfiguredPort: 6681, EffectivePort: 6681}, nil
}
func (f *fakeWorkdirs) Start(path string) error { f.started = append(f.started, path); return nil }
func (f *fakeWorkdirs) Stop(path string) error  { f.stopped = append(f.stopped, path); return nil }
func (f *fakeWorkdirs) ChooserURL() string      { return f.chooserURL }
func (f *fakeWorkdirs) MDNSStatus() (bool, string) {
	return f.mdnsActive, f.mdnsError
}

func TestWorkdirsList(t *testing.T) {
	withTestUserConfigDir(t)
	dir := t.TempDir()
	fw := &fakeWorkdirs{
		active:     dir,
		chooserURL: "http://127.0.0.1:54321",
		states:     []workstate.ServiceState{{Path: dir, Name: "当前", ConfiguredPort: 6680, EffectivePort: 6680, State: workstate.StateRunning}},
	}
	env := newTestEnv(t, func(opts *Options) { opts.Workdirs = fw })
	rec := env.do(newRequest(http.MethodGet, "/api/workdirs", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got workdirsJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Active != dir || len(got.Workdirs) != 1 || got.Workdirs[0].State != "running" || !got.Workdirs[0].IsCurrent {
		t.Fatalf("workdirs = %+v", got)
	}
	if want := "http://127.0.0.1:54321/?workdir=" + url.QueryEscape(dir); got.ChooserURL != want {
		t.Fatalf("chooser_url = %q, want %q", got.ChooserURL, want)
	}
}

func TestWorkdirsListChooserURLEmpty(t *testing.T) {
	withTestUserConfigDir(t)
	dir := t.TempDir()
	env := newTestEnv(t, func(opts *Options) {
		opts.Workdirs = &fakeWorkdirs{
			active: dir,
			states: []workstate.ServiceState{{Path: dir, Name: "当前", ConfiguredPort: 6680, EffectivePort: 6680, State: workstate.StateRunning}},
		}
	})
	rec := env.do(newRequest(http.MethodGet, "/api/workdirs", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got workdirsJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ChooserURL != "" {
		t.Fatalf("chooser_url = %q, want empty", got.ChooserURL)
	}
}

func TestWorkdirsSwitchAndRestart(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t, func(opts *Options) { opts.Workdirs = &fakeWorkdirs{} })
	rec := env.do(postJSON("/api/workdirs/switch", `{"path":"/tmp/a"}`, loopbackAddr))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "desktop_url") {
		t.Fatalf("switch = %d, %s", rec.Code, rec.Body.String())
	}
	rec = env.do(postJSON("/api/workdirs/service/restart", `{"path":"/tmp/a"}`, loopbackAddr))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"running"`) || !strings.Contains(rec.Body.String(), `"desktop_url":"http://127.0.0.1:6680/app/"`) {
		t.Fatalf("restart = %d, %s", rec.Code, rec.Body.String())
	}
	// 非回环来源不可访问（adminOnly）。
	rec = env.do(newRequest(http.MethodGet, "/api/workdirs", "", lanAddr))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("lan /api/workdirs = %d, want 403", rec.Code)
	}
}

func TestWorkdirsAutoPort(t *testing.T) {
	withTestUserConfigDir(t)
	var gotPath string
	env := newTestEnv(t, func(opts *Options) {
		opts.Workdirs = &fakeWorkdirs{autoAssignFn: func(path string) (workstate.ServiceState, error) {
			gotPath = path
			return workstate.ServiceState{Path: path, Name: "乙", ConfiguredPort: 6681, EffectivePort: 6681, State: workstate.StateRunning}, nil
		}}
	})
	rec := env.do(postJSON("/api/workdirs/auto-port", `{"path":"/tmp/a"}`, loopbackAddr))
	if rec.Code != http.StatusOK || gotPath != "/tmp/a" {
		t.Fatalf("auto-port = %d, path = %q, body = %s", rec.Code, gotPath, rec.Body.String())
	}
	var body struct {
		State          string `json:"state"`
		ConfiguredPort int    `json:"configured_port"`
		DesktopURL     string `json:"desktop_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.State != workstate.StateRunning || body.ConfiguredPort != 6681 || body.DesktopURL != "http://127.0.0.1:6681/app/" {
		t.Fatalf("auto-port body = %s", rec.Body.String())
	}
}

func TestWorkdirsAutoPortErrors(t *testing.T) {
	withTestUserConfigDir(t)
	env := newTestEnv(t, func(opts *Options) {
		opts.Workdirs = &fakeWorkdirs{autoAssignFn: func(path string) (workstate.ServiceState, error) {
			if path == "/tmp/missing" {
				return workstate.ServiceState{}, fmt.Errorf("工作目录未绑定：%s", path)
			}
			return workstate.ServiceState{}, fmt.Errorf("该工作目录当前不是端口冲突状态")
		}}
	})
	for _, path := range []string{"/tmp/missing", "/tmp/running"} {
		rec := env.do(postJSON("/api/workdirs/auto-port", fmt.Sprintf(`{"path":%q}`, path), loopbackAddr))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("auto-port %s = %d, want 400, body = %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestQRCodeBlockedByWorkdirState(t *testing.T) {
	withTestUserConfigDir(t)
	dir := ""
	env := newTestEnv(t, func(opts *Options) {
		dir = opts.Config.DataDir
		opts.Workdirs = &fakeWorkdirs{states: []workstate.ServiceState{{Path: dir, ConfiguredPort: 6680, EffectivePort: 0, State: workstate.StatePortInUse, ErrorCode: "port_in_use"}}}
	})
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("qrcode while not running = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"port_conflict"`) || !strings.Contains(rec.Body.String(), `"service_state"`) {
		t.Fatalf("qrcode body = %s", rec.Body.String())
	}
	_ = httptest.NewRecorder
}
