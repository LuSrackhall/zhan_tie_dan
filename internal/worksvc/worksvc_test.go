package worksvc

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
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
