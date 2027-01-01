package worksvc

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

func withWorksvcUserConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	t.Setenv("LOCALAPPDATA", dir)
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func writeDirConfig(t *testing.T, dir string, port int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(fmt.Sprintf(`{"http":{"port":%d}}`, port)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestManagerStartAllAndSwitch(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	if err := config.AddDataDirBinding(dir, "甲"); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	states := m.List()
	if len(states) != 1 || states[0].State != StateRunning || states[0].EffectivePort != port {
		t.Fatalf("states = %+v", states)
	}
	url, err := m.Switch(dir)
	if err != nil || !strings.Contains(url, fmt.Sprintf(":%d/app/", port)) {
		t.Fatalf("switch url = %q err=%v", url, err)
	}
}

func TestManagerChooserURL(t *testing.T) {
	m := NewManager()
	if got := m.ChooserURL(); got != "" {
		t.Fatalf("ChooserURL() = %q, want empty", got)
	}
	m.SetControlShellURL("http://127.0.0.1:43210/")
	if got := m.ChooserURL(); got != "http://127.0.0.1:43210" {
		t.Fatalf("ChooserURL() = %q", got)
	}
}

func TestManagerDuplicatePortsBothConflict(t *testing.T) {
	withWorksvcUserConfig(t)
	port := freePort(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	writeDirConfig(t, dirA, port)
	writeDirConfig(t, dirB, port)
	_ = config.AddDataDirBinding(dirA, "甲")
	_ = config.AddDataDirBinding(dirB, "乙")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	states := m.List()
	if len(states) != 2 {
		t.Fatalf("states = %+v", states)
	}
	for _, st := range states {
		if st.State != StatePortConflictWorkdir || st.ConflictWith == "" || st.ConflictWith == st.Name {
			t.Fatalf("state = %+v", st)
		}
	}
}

func TestManagerPortInUseNoFallback(t *testing.T) {
	withWorksvcUserConfig(t)
	blocker, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	port := blocker.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	states := m.List()
	if len(states) != 1 || states[0].State != StatePortInUse || states[0].EffectivePort != 0 {
		t.Fatalf("state = %+v", states)
	}
}

func TestManagerRestartRequiredAfterPortChange(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	newPort := freePort(t)
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	e := m.entries[key(dir)]
	if e == nil || e.app == nil {
		t.Fatal("service not started")
	}
	if err := e.app.Settings.SetPort(newPort); err != nil {
		t.Fatal(err)
	}
	st := m.List()[0]
	if st.State != StateRestartRequired || st.ConfiguredPort != newPort || st.EffectivePort != port {
		t.Fatalf("state = %+v", st)
	}
	st, err := m.Restart(dir)
	if err != nil || st.State != StateRunning || st.EffectivePort != newPort {
		t.Fatalf("restart state = %+v err=%v", st, err)
	}
}

func TestManagerStartNewDirectory(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	if err := config.AddDataDirBinding(dir, "甲"); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	defer m.StopAll()
	if err := m.Start(dir); err != nil {
		t.Fatal(err)
	}
	states := m.List()
	if len(states) != 1 || states[0].State != StateRunning || states[0].EffectivePort != port {
		t.Fatalf("states = %+v", states)
	}
	if m.Active() != dir {
		t.Fatalf("active = %q, want %q", m.Active(), dir)
	}
}

func TestManagerStartDuplicatePortAutoAssignsNewPort(t *testing.T) {
	withWorksvcUserConfig(t)
	port := freePort(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	writeDirConfig(t, dirA, port)
	writeDirConfig(t, dirB, port)
	_ = config.AddDataDirBinding(dirA, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	if err := config.AddDataDirBinding(dirB, "乙"); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(dirB); err != nil {
		t.Fatal(err)
	}
	states := m.List()
	if len(states) != 2 {
		t.Fatalf("states = %+v", states)
	}
	var stA, stB ServiceState
	for _, st := range states {
		if st.Path == dirA {
			stA = st
		} else if st.Path == dirB {
			stB = st
		}
	}
	if stA.State != StateRunning || stA.EffectivePort != port || stA.ConfiguredPort != port {
		t.Fatalf("original dir state = %+v, want running on %d", stA, port)
	}
	if stB.State != StateRunning || stB.ConfiguredPort == port || stB.EffectivePort != stB.ConfiguredPort {
		t.Fatalf("new dir state = %+v, want running on a new port", stB)
	}
	cfg, err := config.LoadDir(dirB)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != stB.ConfiguredPort {
		t.Fatalf("new dir config port = %d, want %d", cfg.HTTP.Port, stB.ConfiguredPort)
	}
}

func TestManagerStopClearsActive(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	writeDirConfig(t, dir, freePort(t))
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	if _, err := m.Switch(dir); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(dir); err != nil {
		t.Fatal(err)
	}
	if got := m.Active(); got != "" {
		t.Fatalf("active after stop = %q, want empty", got)
	}
	if len(m.List()) != 0 {
		t.Fatalf("list after stop = %+v, want empty", m.List())
	}
}

func TestManagerRestartFailureLeavesError(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	e := m.entries[key(dir)]
	if e == nil || e.app == nil {
		t.Fatal("service not started")
	}
	blocker, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	blockedPort := blocker.Addr().(*net.TCPAddr).Port
	if err := e.app.Settings.SetPort(blockedPort); err != nil {
		t.Fatal(err)
	}
	st, err := m.Restart(dir)
	if err != nil || st.State != StatePortInUse || st.EffectivePort != 0 {
		t.Fatalf("restart state = %+v err=%v", st, err)
	}
}

func TestManagerRestartSamePortConflictDoesNotListen(t *testing.T) {
	withWorksvcUserConfig(t)
	port := freePort(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	writeDirConfig(t, dirA, port)
	writeDirConfig(t, dirB, port)
	_ = config.AddDataDirBinding(dirA, "甲")
	_ = config.AddDataDirBinding(dirB, "乙")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	st, err := m.Restart(dirA)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StatePortConflictWorkdir || st.EffectivePort != 0 {
		t.Fatalf("restart conflict state = %+v", st)
	}
	for _, s := range m.List() {
		if s.State != StatePortConflictWorkdir || s.EffectivePort != 0 || s.ConflictWith == "" {
			t.Fatalf("state after restart = %+v", s)
		}
	}
	if ln, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port)); err != nil {
		t.Fatalf("port %d should not be listened after conflict restart: %v", port, err)
	} else {
		_ = ln.Close()
	}
}

func TestManagerConcurrentAccess(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	writeDirConfig(t, dir, freePort(t))
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				_ = m.List()
				_ = m.Active()
				_, _ = m.Switch(dir)
				if j%5 == 0 {
					_, _ = m.Restart(dir)
				}
			}
		}()
	}
	wg.Wait()
	states := m.List()
	if len(states) != 1 || states[0].State != StateRunning {
		t.Fatalf("states after concurrent access = %+v", states)
	}
}

func setAutoPortStart(t *testing.T, port int) {
	t.Helper()
	old := autoPortStart
	autoPortStart = port
	t.Cleanup(func() { autoPortStart = old })
}

func TestManagerStartNewEmptyDirectoryAutoAssignsPort(t *testing.T) {
	withWorksvcUserConfig(t)
	dirA := t.TempDir()
	portA := freePort(t)
	writeDirConfig(t, dirA, portA)
	_ = config.AddDataDirBinding(dirA, "甲")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()

	dirB := t.TempDir()
	if err := config.AddDataDirBinding(dirB, "乙"); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(dirB); err != nil {
		t.Fatal(err)
	}
	states := m.List()
	if len(states) != 2 {
		t.Fatalf("states = %+v", states)
	}
	var stA, stB ServiceState
	for _, st := range states {
		switch st.Path {
		case dirA:
			stA = st
		case dirB:
			stB = st
		}
	}
	if stA.State != StateRunning || stA.EffectivePort != portA {
		t.Fatalf("original dir state = %+v, want running on %d", stA, portA)
	}
	if stB.State != StateRunning || stB.ConfiguredPort == portA || stB.EffectivePort != stB.ConfiguredPort {
		t.Fatalf("new empty dir state = %+v", stB)
	}
	cfg, err := config.LoadDir(dirB)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != stB.ConfiguredPort {
		t.Fatalf("new dir config port = %d, want %d", cfg.HTTP.Port, stB.ConfiguredPort)
	}
}

func TestManagerStartSkipsExternallyOccupiedPort(t *testing.T) {
	withWorksvcUserConfig(t)
	blocker, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	blocked := blocker.Addr().(*net.TCPAddr).Port
	setAutoPortStart(t, blocked)

	dir := t.TempDir()
	writeDirConfig(t, dir, blocked)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	defer m.StopAll()
	if err := m.Start(dir); err != nil {
		t.Fatal(err)
	}
	st := m.List()[0]
	if st.State != StateRunning || st.ConfiguredPort == blocked || st.EffectivePort != st.ConfiguredPort {
		t.Fatalf("state = %+v, want running on a port other than occupied %d", st, blocked)
	}
}

func TestManagerAutoAssignPort(t *testing.T) {
	withWorksvcUserConfig(t)
	port := freePort(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	writeDirConfig(t, dirA, port)
	writeDirConfig(t, dirB, port)
	_ = config.AddDataDirBinding(dirA, "甲")
	_ = config.AddDataDirBinding(dirB, "乙")
	m := NewManager()
	defer m.StopAll()
	_ = m.StartAll()
	for _, st := range m.List() {
		if st.State != StatePortConflictWorkdir {
			t.Fatalf("precondition state = %+v, want port_conflict_workdir", st)
		}
	}

	st, err := m.AutoAssignPort(dirA)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StateRunning || st.ConfiguredPort == port || st.EffectivePort != st.ConfiguredPort {
		t.Fatalf("auto assigned state = %+v", st)
	}
	cfg, err := config.LoadDir(dirA)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != st.ConfiguredPort {
		t.Fatalf("dirA config port = %d, want %d", cfg.HTTP.Port, st.ConfiguredPort)
	}
	for _, s := range m.List() {
		if s.Path == dirB && s.State == StatePortConflictWorkdir {
			t.Fatalf("other conflict dir should no longer conflict: %+v", s)
		}
	}
	if _, err := m.AutoAssignPort(dirA); err == nil {
		t.Fatalf("AutoAssignPort on a running dir should error")
	}
}

func TestPickFreePortLockedNoFreePort(t *testing.T) {
	used := make(map[int]bool)
	for port := config.MinHTTPPort; port <= config.MaxHTTPPort; port++ {
		used[port] = true
	}
	if _, err := (&Manager{}).pickFreePortLocked(used); err == nil {
		t.Fatal("pickFreePortLocked should error when every port is used")
	}
}

// TestManagerCloudRedirectServiceLifecycle 覆盖每 entry 的云端跳转上报服务随
// 业务服务启停：cloud_redirect 开启时 startEntryLocked 创建 Service，Stop 停掉。
func TestManagerCloudRedirectServiceLifecycle(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	token := strings.Repeat("a", 26)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, config.FileName),
		[]byte(fmt.Sprintf(`{"http":{"port":%d,"cloud_redirect":true,"cloud_token":"%s","cloud_redirect_base_url":"https://ztd.example.com"}}`, port, token)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.AddDataDirBinding(dir, "甲"); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	e := m.entries[key(dir)]
	if e == nil || e.cloud == nil {
		t.Fatal("cloud_redirect 开启时 startEntryLocked 应创建 cloudredir.Service")
	}
	m.StopAll()
	if e.cloud != nil {
		t.Fatal("StopAll 后 e.cloud 应为 nil")
	}
}
