// Package worksvc 管理「每个已绑定工作目录一套独立业务服务」：
// 每个服务拥有自己的 app.App（独立 config.LoadDir、Store、PDF、Settings）、
// httpapi.Server 与监听 listener，监听该目录 config 的 http.port。
package worksvc

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/LuSrackhall/zhan_tie_dan/internal/app"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/httpapi"
	"github.com/LuSrackhall/zhan_tie_dan/internal/mdnsadv"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

// 工作目录业务服务状态值。
const (
	StateRunning             = workstate.StateRunning
	StatePortInUse           = workstate.StatePortInUse
	StatePortConflictWorkdir = workstate.StatePortConflictWorkdir
	StateRestartRequired     = workstate.StateRestartRequired
	StateError               = workstate.StateError
)

// ServiceState 是一个工作目录业务服务的公开状态快照。
type ServiceState = workstate.ServiceState

// mdnsAdvertiser 是 mDNS 应答器的最小接口，测试可注入假实现。
type mdnsAdvertiser interface {
	Start() error
	Stop()
	Running() bool
}

type entry struct {
	path         string
	name         string
	app          *app.App
	server       *httpapi.Server
	ln           net.Listener
	cancel       context.CancelFunc
	configured   int
	effective    int
	state        string
	errorCode    string
	errorDetail  string
	conflictWith string
}

// Manager 是工作目录业务服务管理器。
type Manager struct {
	mu         sync.Mutex
	entries    map[string]*entry
	order      []string
	active     string
	controlURL string
	actions    *desktop.Actions
	mdns       mdnsAdvertiser
	mdnsErr    string
}

// NewManager 构造空的工作目录业务服务管理器；StartAll 读取注册表并启动服务。
func NewManager() *Manager {
	return &Manager{entries: map[string]*entry{}, actions: &desktop.Actions{}, mdns: mdnsadv.New(netinfo.MDNSHostname, nil)}
}

// SyncMDNS 按所有 running 工作目录的 http.mdns 设置同步进程级 mDNS 广播：
// 任一开启 → Start，全关 → Stop。网络设置保存成功后的回调会立即调用它。
func (m *Manager) SyncMDNS() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncMDNSLocked()
}

// syncMDNSLocked 在持有 m.mu 时同步 mDNS 广播的启停（同机多目录共用一份）。
func (m *Manager) syncMDNSLocked() {
	if m.mdns == nil {
		return
	}
	want := false
	for _, k := range m.order {
		e := m.entries[k]
		if e.state == StateRunning && e.app != nil && e.app.Settings != nil && e.app.Settings.MDNS() {
			want = true
			break
		}
	}
	if want {
		if !m.mdns.Running() {
			if err := m.mdns.Start(); err != nil {
				m.mdnsErr = err.Error()
				slog.Error("mDNS 广播启动失败", "hostname", netinfo.MDNSHostname, "error", err)
			} else {
				m.mdnsErr = ""
			}
		}
		return
	}
	if m.mdns.Running() {
		m.mdns.Stop()
	}
	m.mdnsErr = ""
}

// MDNSStatus 返回进程级 mDNS 广播是否正在运行，以及最近一次启动失败的
// 原因（无失败时为空串）。httpapi 用它组装 mdns_active/mdns_error 并决定
// 二维码是否回退 IP 地址。
func (m *Manager) MDNSStatus() (active bool, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	active = m.mdns != nil && m.mdns.Running()
	return active, m.mdnsErr
}

// Actions 返回全进程共享的桌面原生动作（打印临时文件清理用）。
func (m *Manager) Actions() *desktop.Actions { return m.actions }

// SetControlShellURL 记录控制壳页面的基地址（state!=running 时 Switch 返回该
// 目录的状态页 URL）。
func (m *Manager) SetControlShellURL(base string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.controlURL = strings.TrimRight(base, "/")
}

// ChooserURL 返回控制壳页面的基地址（未设置时为空串）。
func (m *Manager) ChooserURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.controlURL
}

func key(path string) string { return config.DataDirFingerprint(path) }

// StartAll 读取全部已绑定工作目录并为每个启动一套业务服务。单个服务失败
// 不影响其它工作目录；失败状态记录在 List() 的结果里。
func (m *Manager) StartAll() error {
	bindings, err := config.ListDataDirBindings()
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = make(map[string]*entry, len(bindings))
	m.order = m.order[:0]
	for _, b := range bindings {
		k := key(b.Path)
		if _, ok := m.entries[k]; ok {
			continue
		}
		e := &entry{path: b.Path, name: b.Name, state: StateError}
		m.entries[k] = e
		m.order = append(m.order, k)
	}
	if m.active == "" {
		for _, b := range bindings {
			if b.IsDefault {
				m.active = b.Path
				break
			}
		}
		if m.active == "" && len(bindings) > 0 {
			m.active = bindings[0].Path
		}
	}
	m.recomputePortConflictsLocked()
	for _, k := range m.order {
		e := m.entries[k]
		if e.state == StatePortConflictWorkdir {
			continue
		}
		m.startEntryLocked(e)
	}
	return nil
}

// Start 为一个（刚添加的）工作目录启动业务服务。
func (m *Manager) Start(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.entries[key(path)]; ok {
		return nil
	}
	bindings, err := config.ListDataDirBindings()
	if err != nil {
		return err
	}
	for _, b := range bindings {
		if key(b.Path) == key(path) {
			e := &entry{path: b.Path, name: b.Name, state: StateError}
			m.entries[key(b.Path)] = e
			m.order = append(m.order, key(b.Path))
			if m.active == "" {
				m.active = b.Path
			}
			if err := m.ensureNewEntryPortLocked(e); err != nil {
				return err
			}
			m.recomputePortConflictsLocked()
			if e.state == StatePortConflictWorkdir {
				return nil
			}
			m.startEntryLocked(e)
			return nil
		}
	}
	return fmt.Errorf("工作目录未绑定：%s", path)
}

// Stop 停止一个工作目录业务服务并把它从管理器状态表移除（移除绑定前调用）。
func (m *Manager) Stop(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(path)
	e, ok := m.entries[k]
	if !ok {
		return nil
	}
	m.stopEntryLocked(e)
	delete(m.entries, k)
	for i, x := range m.order {
		if x == k {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	if key(m.active) == k {
		m.active = ""
	}
	return nil
}

// StopAll 停止全部工作目录业务服务。
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.entries {
		m.stopEntryLocked(e)
	}
}

func (m *Manager) stopEntryLocked(e *entry) {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if e.ln != nil {
		_ = e.ln.Close()
		e.ln = nil
	}
	if e.app != nil {
		_ = e.app.Close()
		e.app = nil
	}
	e.server = nil
	e.effective = 0
	m.syncMDNSLocked()
}

// startEntryLocked 为 e 启动业务服务。调用方持 m.mu。
func (m *Manager) startEntryLocked(e *entry) {
	defer m.syncMDNSLocked()
	cfg, err := config.LoadDir(e.path)
	if err != nil {
		e.state = StateError
		e.errorCode = "error"
		e.errorDetail = err.Error()
		return
	}
	e.configured = cfg.HTTP.Port
	if e.state == StatePortConflictWorkdir {
		return
	}
	a, err := app.OpenDir(e.path)
	if err != nil {
		e.state = StateError
		e.errorCode = "error"
		e.errorDetail = err.Error()
		return
	}
	ln, err := netbind.ListenExact(e.configured)
	if err != nil {
		m.classifyListenFailureLocked(e)
		_ = a.Close()
		return
	}
	server := httpapi.New(httpapi.Options{
		Logger:                  a.Logger,
		Config:                  a.Config,
		Store:                   a.Store,
		PDF:                     a.PDF,
		Settings:                a.Settings,
		Desktop:                 m.actions,
		ConfiguredPort:          e.configured,
		EffectivePort:           e.configured,
		PortSource:              config.PortSourceConfig,
		DataDirID:               config.DataDirFingerprint(e.path),
		Workdirs:                m,
		OnNetworkSettingChanged: m.SyncMDNS,
	})
	ctx, cancel := context.WithCancel(context.Background())
	e.app = a
	e.server = server
	e.ln = ln
	e.cancel = cancel
	e.effective = e.configured
	e.state = StateRunning
	e.errorCode = ""
	e.errorDetail = ""
	e.conflictWith = ""
	go func() { _ = server.Serve(ctx, ln) }()
}

// classifyListenFailureLocked 对 ListenExact 失败做 healthz 探测归类：
// 命中另一已绑定工作目录的 X-Data-Dir-ID → port_conflict_workdir（ConflictWith
// 填名字）；有签名无指纹的旧版 → port_in_use + 旧版提示；其余 → port_in_use。
func (m *Manager) classifyListenFailureLocked(e *entry) {
	e.effective = 0
	e.errorCode = StatePortInUse
	e.errorDetail = fmt.Sprintf("端口 %d 被其它程序占用", e.configured)
	sig, otherID := netbind.ProbeHealth(e.configured)
	if sig == netbind.AppSignatureValue && otherID != "" && otherID != config.DataDirFingerprint(e.path) {
		for _, o := range m.entries {
			if o != e && config.DataDirFingerprint(o.path) == otherID {
				e.state = StatePortConflictWorkdir
				e.errorCode = StatePortConflictWorkdir
				e.errorDetail = fmt.Sprintf("与工作目录「%s」的端口 %d 冲突", o.name, e.configured)
				e.conflictWith = o.name
				return
			}
		}
	}
	if sig == netbind.AppSignatureValue && otherID == "" {
		e.state = StatePortInUse
		e.errorCode = StatePortInUse
		e.errorDetail = fmt.Sprintf("端口 %d 被旧版客户端占用，请先退出旧版客户端", e.configured)
		return
	}
	e.state = StatePortInUse
}

// recomputePortConflictsLocked 重算全部已绑定工作目录的配置端口占用：同端口的
// 目录全部标 port_conflict_workdir（互指），不悄悄让一个赢。原先 running 的
// 目录若新落入冲突会先停掉它的监听；冲突解除的目录清掉冲突标记。
func (m *Manager) recomputePortConflictsLocked() {
	ports := make(map[int][]*entry)
	for _, k := range m.order {
		e := m.entries[k]
		cfg, err := config.LoadDir(e.path)
		if err != nil {
			continue
		}
		e.configured = cfg.HTTP.Port
		ports[e.configured] = append(ports[e.configured], e)
	}
	conflict := make(map[*entry]bool)
	for port, list := range ports {
		if len(list) < 2 {
			continue
		}
		for i, e := range list {
			other := list[(i+1)%len(list)]
			conflict[e] = true
			e.state = StatePortConflictWorkdir
			e.errorCode = StatePortConflictWorkdir
			e.errorDetail = fmt.Sprintf("与工作目录「%s」的端口 %d 冲突", other.name, port)
			e.conflictWith = other.name
		}
	}
	for _, k := range m.order {
		e := m.entries[k]
		if conflict[e] {
			if e.ln != nil || e.app != nil {
				m.stopEntryLocked(e)
			}
			continue
		}
		if e.state == StatePortConflictWorkdir {
			e.state = StateError
			e.errorCode = ""
			e.errorDetail = ""
			e.conflictWith = ""
		}
	}
}

// List 返回全部已绑定工作目录的业务服务状态快照（含派生出的 restart_required）。
func (m *Manager) List() []ServiceState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ServiceState, 0, len(m.order))
	for _, k := range m.order {
		if e, ok := m.entries[k]; ok {
			out = append(out, m.stateLocked(e))
		}
	}
	return out
}

func (m *Manager) stateLocked(e *entry) ServiceState {
	configured := e.configured
	state := e.state
	if e.app != nil && e.app.Settings != nil {
		configured = e.app.Settings.Port()
		if state == StateRunning && configured != e.effective {
			state = StateRestartRequired
		}
	}
	return ServiceState{
		Path:           e.path,
		Name:           e.name,
		ConfiguredPort: configured,
		EffectivePort:  e.effective,
		State:          state,
		ErrorCode:      e.errorCode,
		ErrorDetail:    e.errorDetail,
		ConflictWith:   e.conflictWith,
	}
}

// Active 返回当前激活的工作目录路径。
func (m *Manager) Active() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

// Switch 把 active 设为 path 并返回主窗口应切换到的 desktop_url：
// state==running 时是该目录业务服务的 /app/；否则是控制壳的该目录状态页。
func (m *Manager) Switch(path string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key(path)]
	if !ok {
		return "", fmt.Errorf("工作目录未绑定：%s", path)
	}
	m.active = e.path
	st := m.stateLocked(e)
	if st.State == StateRunning && st.EffectivePort > 0 && st.EffectivePort == st.ConfiguredPort {
		return fmt.Sprintf("http://127.0.0.1:%d/app/", st.EffectivePort), nil
	}
	if m.controlURL == "" {
		return "", fmt.Errorf("控制壳地址未设置")
	}
	return m.controlURL + "/?workdir=" + url.QueryEscape(e.path), nil
}

// Restart 只停/起该工作目录的业务服务：停 listener → app.Close → 重新
// app.OpenDir 读 config → 试新端口 → 成功回 running，失败留错误状态。
func (m *Manager) Restart(path string) (ServiceState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key(path)]
	if !ok {
		return ServiceState{}, fmt.Errorf("工作目录未绑定：%s", path)
	}
	m.stopEntryLocked(e)
	// 重读该目录 config：端口改过时 configured 会变成新值。
	e.state = StateError
	e.errorCode = ""
	e.errorDetail = ""
	e.conflictWith = ""
	m.recomputePortConflictsLocked()
	if e.state == StatePortConflictWorkdir {
		return m.stateLocked(e), nil
	}
	m.startEntryLocked(e)
	return m.stateLocked(e), nil
}
