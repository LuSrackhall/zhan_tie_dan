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
	"golang.org/x/net/ipv4"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

const (
	// refreshInterval 是运行中重探局域网 IPv4 的间隔。
	refreshInterval = 30 * time.Second
	// mdnsGroupIPv4 / mdnsPort 是 IPv4 mDNS 组播组与端口（RFC 6762）。
	mdnsGroupIPv4 = "224.0.0.251"
	mdnsPort      = 5353
	// ttlAnnounce 与 hashicorp/mdns 的默认记录 TTL 一致；ttlGoodbye=0 是
	// RFC 6762 §10.1 的 goodbye（立即失效）。
	ttlAnnounce = 120
	ttlGoodbye  = 0
)

// server 是 mdns.Server 的最小接口，测试可注入假实现。
type server interface {
	Shutdown() error
}

// newServer 在测试中可替换，避免真实绑定 5353 端口。iface 显式指定组播
// 监听网卡，避免 Go 在 Iface=nil 时使用系统默认组播接口造成网段错配。
var newServer = func(zone mdns.Zone, iface *net.Interface) (server, error) {
	srv, err := mdns.NewServer(&mdns.Config{Zone: zone, Iface: iface})
	if err != nil {
		return nil, err
	}
	return srv, nil
}

// sender 向 224.0.0.251:5353 在指定网卡上发送 mDNS 报文（测试可注入）。
type sender interface {
	Send(records []dns.RR) error
	Close() error
}

// newSender 创建绑定到 iface 的组播发送 socket：显式设置组播出口网卡与
// TTL=255（RFC 6762 §11），不依赖系统默认组播接口。hashicorp/mdns 的
// MDNSService 记录 TTL 固定 120 且 Shutdown 不发 goodbye，因此 IP 变化与
// Stop 时的 goodbye/announce 由这里自己组包发送。
var newSender = func(iface *net.Interface) (sender, error) {
	if iface == nil {
		return nil, fmt.Errorf("mDNS 广播网卡未指定")
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}
	pc := ipv4.NewPacketConn(conn)
	if err := pc.SetMulticastInterface(iface); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := pc.SetMulticastTTL(255); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &multicastSender{
		pc:  pc,
		dst: &net.UDPAddr{IP: net.ParseIP(mdnsGroupIPv4), Port: mdnsPort},
	}, nil
}

// multicastSender 通过绑定网卡的 socket 向 mDNS 组播组发送响应报文。
type multicastSender struct {
	pc  *ipv4.PacketConn
	dst *net.UDPAddr
}

func (s *multicastSender) Send(records []dns.RR) error {
	if len(records) == 0 {
		return nil
	}
	msg := &dns.Msg{
		MsgHdr: dns.MsgHdr{Response: true, Authoritative: true},
		Answer: records,
	}
	buf, err := msg.Pack()
	if err != nil {
		return err
	}
	_, err = s.pc.WriteTo(buf, nil, s.dst)
	return err
}

func (s *multicastSender) Close() error {
	return s.pc.Close()
}

// aRecords 构造 hostname 的 A 记录；ttl=0 即 RFC 6762 goodbye 报文。
func aRecords(hostname string, ips []net.IP, ttl uint32) []dns.RR {
	fqdn := hostname
	if !strings.HasSuffix(fqdn, ".") {
		fqdn += "."
	}
	out := make([]dns.RR, 0, len(ips))
	for _, ip := range ips {
		ip4 := ip.To4()
		if ip4 == nil {
			continue
		}
		out = append(out, &dns.A{
			Hdr: dns.RR_Header{Name: fqdn, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ttl},
			A:   ip4,
		})
	}
	return out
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
// 当前 LAN IPv4 列表，并每 ~30s 重探一次；IP 集变化时更新记录。监听与组播
// 发送都显式绑定到首选 LAN IP 所在网卡（netinfo.LANInterfaceFor）；IP 变化
// 或 Stop 时按 RFC 6762 发送 goodbye（TTL=0）与新记录 announce。
type Advertiser struct {
	hostname string
	ips      func() ([]net.IP, error)
	ifaceFor func(net.IP) (*net.Interface, error)
	interval time.Duration

	mu      sync.Mutex
	zone    *zone
	server  server
	sender  sender
	iface   *net.Interface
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
		ifaceFor: netinfo.LANInterfaceFor,
		interval: refreshInterval,
	}
}

// resolveIface 查询首选 IP 所在的可组播网卡；找不到时返回错误（调用方在
// 启动时失败并暴露原因，在刷新时下个周期重查）。
func (a *Advertiser) resolveIface(ip net.IP) (*net.Interface, error) {
	if a.ifaceFor == nil {
		return nil, fmt.Errorf("mDNS 广播缺少网卡解析器")
	}
	iface, err := a.ifaceFor(ip)
	if err != nil {
		return nil, fmt.Errorf("找不到首选地址 %s 所在网卡：%w", ip, err)
	}
	if iface == nil {
		return nil, fmt.Errorf("找不到首选地址 %s 所在网卡", ip)
	}
	if iface.Flags&net.FlagMulticast == 0 {
		return nil, fmt.Errorf("网卡 %s 不支持组播", iface.Name)
	}
	return iface, nil
}

// Start 开始应答 hostname 的 A 查询。bind 5353 失败、找不到首选 IP 所在
// 网卡或同名冲突时返回错误给调用方，不 panic。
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
	iface, err := a.resolveIface(ips[0])
	if err != nil {
		return fmt.Errorf("mDNS 广播启动失败：%w", err)
	}
	z, err := newZone(a.hostname, ips)
	if err != nil {
		return err
	}
	srv, err := newServer(z, iface)
	if err != nil {
		return fmt.Errorf("mDNS 广播启动失败：%w", err)
	}
	snd, err := newSender(iface)
	if err != nil {
		_ = srv.Shutdown()
		return fmt.Errorf("mDNS 广播启动失败：%w", err)
	}
	_ = snd.Send(aRecords(a.hostname, ips, ttlAnnounce))
	a.zone = z
	a.server = srv
	a.sender = snd
	a.iface = iface
	a.lastIPs = cloneIPs(ips)
	a.stopCh = make(chan struct{})
	a.doneCh = make(chan struct{})
	a.running = true
	go a.refreshLoop(a.stopCh, a.doneCh)
	return nil
}

// Stop 停止应答并关闭监听：先在当前网卡上发送 TTL=0 goodbye，再关闭 server。
// 未运行时是 no-op。
func (a *Advertiser) Stop() {
	a.mu.Lock()
	if !a.running {
		a.mu.Unlock()
		return
	}
	a.running = false
	stopCh, doneCh := a.stopCh, a.doneCh
	srv, snd, ips := a.server, a.sender, a.lastIPs
	a.server = nil
	a.zone = nil
	a.sender = nil
	a.iface = nil
	close(stopCh)
	a.mu.Unlock()

	if snd != nil {
		_ = snd.Send(aRecords(a.hostname, ips, ttlGoodbye))
	}
	if srv != nil {
		_ = srv.Shutdown()
	}
	<-doneCh
	if snd != nil {
		_ = snd.Close()
	}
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

// refresh 重探 LAN IPv4，IP 集变化时更新应答记录（DHCP 续租后无需重启），
// 并先发旧地址的 TTL=0 goodbye、再发新地址的 announce。首选 IP 所在网卡
// 随 DHCP/网络切换变化时重查网卡并重建监听；找不到网卡则本次不改动，下个
// 周期重查。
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
	iface, err := a.resolveIface(ips[0])
	if err != nil {
		return
	}
	oldIPs := cloneIPs(a.lastIPs)
	if sameInterface(a.iface, iface) {
		if err := a.zone.setIPs(ips); err != nil {
			return
		}
		if a.sender != nil {
			_ = a.sender.Send(aRecords(a.hostname, oldIPs, ttlGoodbye))
			_ = a.sender.Send(aRecords(a.hostname, ips, ttlAnnounce))
		}
		a.lastIPs = cloneIPs(ips)
		return
	}

	// 网卡变化：先在新网卡上建好新的 zone/server/sender，成功后再切换并清理旧的，
	// 建失败就保持现状等下个周期重试。
	z, err := newZone(a.hostname, ips)
	if err != nil {
		return
	}
	srv, err := newServer(z, iface)
	if err != nil {
		return
	}
	snd, err := newSender(iface)
	if err != nil {
		_ = srv.Shutdown()
		return
	}
	if a.sender != nil {
		_ = a.sender.Send(aRecords(a.hostname, oldIPs, ttlGoodbye))
		_ = a.sender.Close()
	}
	if a.server != nil {
		_ = a.server.Shutdown()
	}
	_ = snd.Send(aRecords(a.hostname, ips, ttlAnnounce))
	a.zone = z
	a.server = srv
	a.sender = snd
	a.iface = iface
	a.lastIPs = cloneIPs(ips)
}

func sameInterface(a, b *net.Interface) bool {
	if a == nil || b == nil {
		return false
	}
	return a.Index == b.Index && a.Name == b.Name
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
