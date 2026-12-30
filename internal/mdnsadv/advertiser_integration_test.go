package mdnsadv

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

// TestAdvertiserRealMulticastQuery 是真实组播集成测试：绑定 netinfo 首选 LAN
// IP 所在网卡启动 Advertiser，从同机向 224.0.0.251:5353 发送 mDNS A 查询，断言
// 应答包含 netinfo.LANIPv4s 的首选 IP；Stop 后（已发 goodbye 并关闭监听）同一
// 查询不再得到应答。本机无局域网 IP、找不到网卡、网卡不支持组播、5353 无法
// 绑定或组播发送失败的环境（如无组播的 CI 容器）会 skip 并说明原因。
func TestAdvertiserRealMulticastQuery(t *testing.T) {
	ips, err := netinfo.LANIPv4s()
	if err != nil {
		t.Skipf("无局域网 IPv4（%v），跳过真实组播集成测试", err)
	}
	preferred := ips[0]
	iface, err := netinfo.LANInterfaceFor(preferred)
	if err != nil {
		t.Skipf("找不到首选 IP %s 所在网卡（%v），跳过真实组播集成测试", preferred, err)
	}
	if iface.Flags&net.FlagMulticast == 0 {
		t.Skipf("网卡 %s 不支持组播，跳过真实组播集成测试", iface.Name)
	}

	a := New(netinfo.MDNSHostname, nil)
	if err := a.Start(); err != nil {
		t.Skipf("本机无法启动真实 mDNS 广播（%v），跳过真实组播集成测试（CI 无组播环境）", err)
	}
	defer a.Stop()
	if !a.Running() {
		t.Fatal("Start 成功后 Running 应为 true")
	}

	got := queryATimes(t, iface, 2*time.Second)
	if !containsIP(got, preferred) {
		t.Fatalf("A 查询应答 %v 未包含首选 IP %s", got, preferred)
	}

	a.Stop()
	if got := queryATimes(t, iface, 500*time.Millisecond); len(got) != 0 {
		t.Fatalf("Stop 后仍应答 A 记录：%v", got)
	}
}

// queryATimes 在 iface 上向 mDNS 组播组发送一次 zhan-tie-dan.local 的 A 查询，
// 返回 wait 时间内收到的全部 A 记录地址。
func queryATimes(t *testing.T, iface *net.Interface, wait time.Duration) []string {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	defer conn.Close()
	pc := ipv4.NewPacketConn(conn)
	if err := pc.SetMulticastInterface(iface); err != nil {
		t.Skipf("无法设置组播出口网卡 %s（%v），跳过真实组播集成测试", iface.Name, err)
	}
	if err := pc.SetMulticastLoopback(true); err != nil {
		t.Skipf("无法开启组播回环（%v），跳过真实组播集成测试", err)
	}

	q := new(dns.Msg)
	q.Id = dns.Id()
	q.RecursionDesired = false
	q.Question = []dns.Question{{
		Name:   dns.Fqdn(netinfo.MDNSHostname),
		Qtype:  dns.TypeA,
		Qclass: dns.ClassINET,
	}}
	buf, err := q.Pack()
	if err != nil {
		t.Fatalf("pack dns query: %v", err)
	}
	if _, err := pc.WriteTo(buf, nil, &net.UDPAddr{IP: net.ParseIP(mdnsGroupIPv4), Port: mdnsPort}); err != nil {
		t.Skipf("发送组播查询失败（%v），跳过真实组播集成测试（CI 无组播环境）", err)
	}

	var got []string
	deadline := time.Now().Add(wait)
	for {
		_ = conn.SetReadDeadline(deadline)
		resp := make([]byte, 1500)
		n, _, err := conn.ReadFromUDP(resp)
		if err != nil {
			return got
		}
		var msg dns.Msg
		if err := msg.Unpack(resp[:n]); err != nil {
			continue
		}
		for _, rr := range msg.Answer {
			a, ok := rr.(*dns.A)
			if !ok || !strings.EqualFold(a.Hdr.Name, dns.Fqdn(netinfo.MDNSHostname)) {
				continue
			}
			got = append(got, a.A.String())
		}
		if len(got) > 0 {
			return got
		}
	}
}

func containsIP(ips []string, want net.IP) bool {
	for _, s := range ips {
		if net.ParseIP(s).Equal(want) {
			return true
		}
	}
	return false
}
