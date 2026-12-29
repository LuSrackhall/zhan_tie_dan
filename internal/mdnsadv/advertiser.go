// Package mdnsadv 提供纯 Go 的 mDNS 应答器：在局域网广播固定主机名到本机
// LAN IPv4，供手机扫码时把 zhan-tie-dan.local 解析到当前 IP。
package mdnsadv

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/miekg/dns"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

// refreshInterval 是运行中重探局域网 IPv4 的间隔。
const refreshInterval = 30 * time.Second

// server 是 mdns.Server 的最小接口，测试可注入假实现。
type server interface {
	Shutdown() error
}

// newServer 在测试中可替换，避免真实绑定 5353 端口。
var newServer = func(zone mdns.Zone) (server, error) {
	srv, err := mdns.NewServer(&mdns.Config{Zone: zone})
	if err != nil {
		return nil, err
	}
	return srv, nil
}

// zone 是可变 IP 集的 mdns.Zone：每次 Records 都按当前 MDNSService 应答。
type zone struct {
	mu       sync.RWMutex
	hostname string
	service  *mdns.MDNSService
}

func newZone(hostname string, ips []net.IP) (*zone, error) {
	svc, err := buildService(hostname, ips)
	if err != nil {
		return nil, err
	}
	return &zone{hostname: hostname, service: svc}, nil
}

func buildService(hostname string, ips []net.IP) (*mdns.MDNSService, error) {
	fqdn := hostname
	if !strings.HasSuffix(fqdn, ".") {
		fqdn += "."
	}
	svc, err := mdns.NewMDNSService(hostname, "_http._tcp", "local.", fqdn, 80, ips, nil)
	if err != nil {
		return nil, fmt.Errorf("mDNS 服务创建失败：%w", err)
	}
	return svc, nil
}

func (z *zone) setIPs(ips []net.IP) error {
	svc, err := buildService(z.hostname, ips)
	if err != nil {
		return err
	}
	z.mu.Lock()
	z.service = svc
	z.mu.Unlock()
	return nil
}

func (z *zone) Records(q dns.Question) []dns.RR {
	z.mu.RLock()
	svc := z.service
	z.mu.RUnlock()
	if svc == nil {
		return nil
	}
	return svc.Records(q)
}

// Advertiser 是一个 mDNS 主机名应答器：Start 后对 hostname 的 A 查询返回
// 当前 LAN IPv4 列表，并每 ~30s 重探一次；IP 集变化时更新记录。
type Advertiser struct {
	hostname string
	ips      func() ([]net.IP, error)
	interval time.Duration

	mu      sync.Mutex
	zone    *zone
	server  server
	stopCh  chan struct{}
	doneCh  chan struct{}
	running bool
	lastIPs []net.IP
}

// New 构造应答器；ips 为 nil 时使用 netinfo.LANIPv4s。
func New(hostname string, ips func() ([]net.IP, error)) *Advertiser {
	if ips == nil {
		ips = netinfo.LANIPv4s
	}
	return &Advertiser{
		hostname: strings.TrimSuffix(strings.TrimSpace(hostname), "."),
		ips:      ips,
		interval: refreshInterval,
	}
}

// Start 开始应答 hostname 的 A 查询。bind 5353 失败或同名冲突时返回错误
// 给调用方，不 panic。
func (a *Advertiser) Start() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return nil
	}
	if a.hostname == "" {
		return fmt.Errorf("mDNS 主机名不能为空")
	}
	ips, err := a.ips()
	if err != nil {
		return fmt.Errorf("mDNS 广播启动失败：%w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("mDNS 广播启动失败：%w", netinfo.ErrNoLAN)
	}
	z, err := newZone(a.hostname, ips)
	if err != nil {
		return err
	}
	srv, err := newServer(z)
	if err != nil {
		return fmt.Errorf("mDNS 广播启动失败：%w", err)
	}
	a.zone = z
	a.server = srv
	a.lastIPs = cloneIPs(ips)
	a.stopCh = make(chan struct{})
	a.doneCh = make(chan struct{})
	a.running = true
	go a.refreshLoop(a.stopCh, a.doneCh)
	return nil
}

// Stop 停止应答并关闭监听。未运行时是 no-op。
func (a *Advertiser) Stop() {
	a.mu.Lock()
	if !a.running {
		a.mu.Unlock()
		return
	}
	a.running = false
	stopCh, doneCh, srv := a.stopCh, a.doneCh, a.server
	a.server = nil
	a.zone = nil
	close(stopCh)
	a.mu.Unlock()

	if srv != nil {
		_ = srv.Shutdown()
	}
	<-doneCh
}

// Running 报告应答器是否在运行。
func (a *Advertiser) Running() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

func (a *Advertiser) refreshLoop(stopCh chan struct{}, doneCh chan struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(a.interval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			a.refresh()
		}
	}
}

// refresh 重探 LAN IPv4，IP 集变化时更新应答记录（DHCP 续租后无需重启）。
func (a *Advertiser) refresh() {
	ips, err := a.ips()
	if err != nil || len(ips) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.running || a.zone == nil || sameIPs(a.lastIPs, ips) {
		return
	}
	if err := a.zone.setIPs(ips); err != nil {
		return
	}
	a.lastIPs = cloneIPs(ips)
}

func cloneIPs(ips []net.IP) []net.IP {
	out := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		out = append(out, append(net.IP(nil), ip...))
	}
	return out
}

func sameIPs(a, b []net.IP) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, ip := range a {
		seen[ip.String()]++
	}
	for _, ip := range b {
		key := ip.String()
		if seen[key] == 0 {
			return false
		}
		seen[key]--
	}
	return true
}
