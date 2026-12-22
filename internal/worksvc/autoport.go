package worksvc

import (
	"fmt"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
)

// autoPortStart 是自动分配端口的起始候选（默认 config.DefaultHTTPPort）。
// 测试可替换以缩小端口扫描范围。
var autoPortStart = config.DefaultHTTPPort

// usedPortsLocked 收集除 exclude 之外其它工作目录的 configured / effective
// 端口集合。调用方持 m.mu。
func (m *Manager) usedPortsLocked(exclude *entry) map[int]bool {
	used := make(map[int]bool)
	for _, k := range m.order {
		e := m.entries[k]
		if e == nil || e == exclude {
			continue
		}
		st := m.stateLocked(e)
		if st.ConfiguredPort > 0 {
			used[st.ConfiguredPort] = true
		}
		if st.EffectivePort > 0 {
			used[st.EffectivePort] = true
		}
	}
	return used
}

// pickFreePortLocked 从 autoPortStart 向 config.MaxHTTPPort 顺序找第一个不在
// used 且 netbind.ListenExact 试绑成功（随即关闭）的端口；到顶后从
// config.MinHTTPPort 到起点之前再找。找不到返回错误。调用方持 m.mu。
func (m *Manager) pickFreePortLocked(used map[int]bool) (int, error) {
	start := autoPortStart
	if start < config.MinHTTPPort || start > config.MaxHTTPPort {
		start = config.DefaultHTTPPort
	}
	for port := start; port <= config.MaxHTTPPort; port++ {
		if used[port] {
			continue
		}
		if ln, err := netbind.ListenExact(port); err == nil {
			_ = ln.Close()
			return port, nil
		}
	}
	for port := config.MinHTTPPort; port < start; port++ {
		if used[port] {
			continue
		}
		if ln, err := netbind.ListenExact(port); err == nil {
			_ = ln.Close()
			return port, nil
		}
	}
	return 0, fmt.Errorf("找不到可用端口")
}

// ensureNewEntryPortLocked 在 Manager.Start 的端口冲突重算之前为新 entry 确定
// 端口：原 config 端口未被其它工作目录占用且能试绑就保留，否则自动挑一个
// 可用端口并只把该目录 config.json 的 http.port 写回新端口。
func (m *Manager) ensureNewEntryPortLocked(e *entry) error {
	cfg, err := config.LoadDir(e.path)
	if err != nil {
		e.state = StateError
		e.errorCode = "error"
		e.errorDetail = err.Error()
		return err
	}
	used := m.usedPortsLocked(e)
	port := cfg.HTTP.Port
	if !used[port] {
		if ln, err := netbind.ListenExact(port); err == nil {
			_ = ln.Close()
			e.configured = port
			return nil
		}
	}
	p, err := m.pickFreePortLocked(used)
	if err != nil {
		e.state = StateError
		e.errorCode = "no_free_port"
		e.errorDetail = "找不到可用端口，请到 数据安全 → 网络设置 手动指定"
		return err
	}
	if err := config.NewSettings(cfg).SetPort(p); err != nil {
		e.state = StateError
		e.errorCode = "error"
		e.errorDetail = err.Error()
		return err
	}
	e.configured = p
	return nil
}

// AutoAssignPort 为一键修复 port_conflict_workdir 的工作目录：选一个可用
// 端口 → 写该目录 config http.port → 重新计算冲突 → 启动该目录业务服务。
func (m *Manager) AutoAssignPort(path string) (ServiceState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key(path)]
	if !ok {
		return ServiceState{}, fmt.Errorf("工作目录未绑定：%s", path)
	}
	if m.stateLocked(e).State != StatePortConflictWorkdir {
		return m.stateLocked(e), fmt.Errorf("该工作目录当前不是端口冲突状态")
	}
	p, err := m.pickFreePortLocked(m.usedPortsLocked(e))
	if err != nil {
		return m.stateLocked(e), fmt.Errorf("找不到可用端口")
	}
	cfg, err := config.LoadDir(e.path)
	if err != nil {
		return m.stateLocked(e), err
	}
	if err := config.NewSettings(cfg).SetPort(p); err != nil {
		return m.stateLocked(e), err
	}
	e.configured = p
	m.recomputePortConflictsLocked()
	m.startEntryLocked(e)
	return m.stateLocked(e), nil
}
