package worksvc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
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

// fakeMDNSAdvertiser 是 mdnsAdvertiser 的测试替身。
type fakeMDNSAdvertiser struct {
	mu       sync.Mutex
	running  bool
	starts   int
	stops    int
	startErr error
}

func (f *fakeMDNSAdvertiser) Start() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	f.starts++
	f.running = true
	return nil
}

func (f *fakeMDNSAdvertiser) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	f.running = false
}

func (f *fakeMDNSAdvertiser) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func writeDirConfigMDNS(t *testing.T, dir string, port int, mdns bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := fmt.Sprintf(`{"http":{"port":%d,"mdns":%t}}`, port, mdns)
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestManagerSyncMDNS 覆盖 syncMDNSLocked：任一 running 目录 mdns=true →
// Start；全关 → Stop；启动时已开也会同步。
func TestManagerSyncMDNS(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	fake := &fakeMDNSAdvertiser{}
	m.mdns = fake
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	if fake.Running() {
		t.Fatal("默认 mdns=false 不应启动广播")
	}
	e := m.entries[key(dir)]
	if e == nil || e.app == nil || e.app.Settings == nil {
		t.Fatal("entry/settings 缺失")
	}
	if err := e.app.Settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	m.SyncMDNS()
	if !fake.Running() || fake.starts != 1 {
		t.Fatalf("开启后应 Start：running=%v starts=%d", fake.Running(), fake.starts)
	}
	if err := e.app.Settings.SetMDNS(false); err != nil {
		t.Fatal(err)
	}
	m.SyncMDNS()
	if fake.Running() || fake.stops != 1 {
		t.Fatalf("全关后应 Stop：running=%v stops=%d", fake.Running(), fake.stops)
	}
}

// TestManagerSyncMDNSOnStartup 覆盖启动时配置已开 mdns：startEntryLocked 后
// 立即同步启动广播。
func TestManagerSyncMDNSOnStartup(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfigMDNS(t, dir, port, true)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	fake := &fakeMDNSAdvertiser{}
	m.mdns = fake
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	if !fake.Running() || fake.starts != 1 {
		t.Fatalf("启动时 mdns=true 应启动广播：running=%v starts=%d", fake.Running(), fake.starts)
	}
}

// TestManagerNetworkSettingCallbackSyncsMDNS 覆盖 HTTP 保存 mdns 后的回调
// 立即生效（无需重启服务）。
func TestManagerNetworkSettingCallbackSyncsMDNS(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	fake := &fakeMDNSAdvertiser{}
	m.mdns = fake
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	e := m.entries[key(dir)]
	req := httptest.NewRequest(http.MethodPut, "/api/settings/network", strings.NewReader(`{"mdns":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:5000"
	req.Host = "127.0.0.1:6680"
	rec := httptest.NewRecorder()
	e.server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT mdns status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !fake.Running() {
		t.Fatal("PUT mdns:true 后回调应立即启动广播")
	}
}

// TestManagerMDNSStatusStartFailure 覆盖 F-3：Start 失败时 MDNSStatus 返回
// active=false 与失败原因；可启动后重试成功清空错误；全关后也清空。
func TestManagerMDNSStatusStartFailure(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	startErr := errors.New("mDNS 广播启动失败：bind udp4 0.0.0.0:5353: address already in use")
	fake := &fakeMDNSAdvertiser{startErr: startErr}
	m.mdns = fake
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	e := m.entries[key(dir)]
	if err := e.app.Settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	m.SyncMDNS()
	if active, errMsg := m.MDNSStatus(); active || errMsg != startErr.Error() {
		t.Fatalf("Start 失败后 MDNSStatus = (%v, %q), want (false, %q)", active, errMsg, startErr.Error())
	}
	fake.mu.Lock()
	fake.startErr = nil
	fake.mu.Unlock()
	m.SyncMDNS()
	if active, errMsg := m.MDNSStatus(); !active || errMsg != "" {
		t.Fatalf("重试成功后 MDNSStatus = (%v, %q), want (true, \"\")", active, errMsg)
	}
	if err := e.app.Settings.SetMDNS(false); err != nil {
		t.Fatal(err)
	}
	m.SyncMDNS()
	if active, errMsg := m.MDNSStatus(); active || errMsg != "" {
		t.Fatalf("全关后 MDNSStatus = (%v, %q), want (false, \"\")", active, errMsg)
	}
}

// TestManagerNetworkSettingMDNSStartFailureHTTP 覆盖 F-3 的 worksvc/httpapi
// 联动：PUT mdns:true 时广播启动失败 → 响应 mdns=true、mdns_active=false、
// mdns_error 含原因；二维码不得给出 hostname URL（有 LAN 回退 IP，无 LAN 则
// 503 lan_unavailable）。
func TestManagerNetworkSettingMDNSStartFailureHTTP(t *testing.T) {
	withWorksvcUserConfig(t)
	dir := t.TempDir()
	port := freePort(t)
	writeDirConfig(t, dir, port)
	_ = config.AddDataDirBinding(dir, "甲")
	m := NewManager()
	fake := &fakeMDNSAdvertiser{startErr: errors.New("bind udp4 0.0.0.0:5353: address already in use")}
	m.mdns = fake
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	e := m.entries[key(dir)]
	do := func(method, target, body string) *httptest.ResponseRecorder {
		var req *http.Request
		if body == "" {
			req = httptest.NewRequest(method, target, nil)
		} else {
			req = httptest.NewRequest(method, target, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		}
		req.RemoteAddr = "127.0.0.1:5000"
		req.Host = "127.0.0.1:6680"
		rec := httptest.NewRecorder()
		e.server.Handler().ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodPut, "/api/settings/network", `{"mdns":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT mdns status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		MDNS       bool   `json:"mdns"`
		MDNSActive bool   `json:"mdns_active"`
		MDNSError  string `json:"mdns_error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.MDNS || body.MDNSActive || !strings.Contains(body.MDNSError, "address already in use") {
		t.Fatalf("PUT mdns:true 响应 = %+v, want mdns=true mdns_active=false mdns_error 含原因", body)
	}
	rec = do(http.MethodGet, "/api/settings/network", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.MDNS || body.MDNSActive || !strings.Contains(body.MDNSError, "address already in use") {
		t.Fatalf("GET network 响应 = %+v, want mdns_active=false 且 mdns_error 含原因", body)
	}

	rec = do(http.MethodGet, "/api/qrcode.png", "")
	switch rec.Code {
	case http.StatusOK:
		if got := rec.Header().Get("X-Mobile-URL"); strings.Contains(got, "zhan-tie-dan.local") {
			t.Fatalf("广播未运行时二维码仍给 hostname URL：%q", got)
		}
	case http.StatusServiceUnavailable:
		if !strings.Contains(rec.Body.String(), "lan_unavailable") {
			t.Fatalf("二维码 503 应为 lan_unavailable，实际 %s", rec.Body.String())
		}
	default:
		t.Fatalf("qrcode status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// TestManagerSyncMDNSSingleBroadcastForMultipleDirs 覆盖 U-4「同机多目录都开
// 只广播一份」：两个目录都开 mdns 只调用一次 Start；只关一个仍保持运行，
// 全关才 Stop。
func TestManagerSyncMDNSSingleBroadcastForMultipleDirs(t *testing.T) {
	withWorksvcUserConfig(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	portA, portB := freePort(t), freePort(t)
	writeDirConfigMDNS(t, dirA, portA, true)
	writeDirConfigMDNS(t, dirB, portB, true)
	_ = config.AddDataDirBinding(dirA, "甲")
	_ = config.AddDataDirBinding(dirB, "乙")
	m := NewManager()
	fake := &fakeMDNSAdvertiser{}
	m.mdns = fake
	defer m.StopAll()
	if err := m.StartAll(); err != nil {
		t.Fatal(err)
	}
	if fake.starts != 1 || !fake.Running() {
		t.Fatalf("两目录都开应只启动一次广播：starts=%d running=%v", fake.starts, fake.Running())
	}
	eA := m.entries[key(dirA)]
	if err := eA.app.Settings.SetMDNS(false); err != nil {
		t.Fatal(err)
	}
	m.SyncMDNS()
	if !fake.Running() || fake.starts != 1 {
		t.Fatalf("仅关闭一个目录时广播应继续运行：starts=%d running=%v", fake.starts, fake.Running())
	}
	eB := m.entries[key(dirB)]
	if err := eB.app.Settings.SetMDNS(false); err != nil {
		t.Fatal(err)
	}
	m.SyncMDNS()
	if fake.Running() || fake.stops != 1 {
		t.Fatalf("全关后才应停止广播：stops=%d running=%v", fake.stops, fake.Running())
	}
}
