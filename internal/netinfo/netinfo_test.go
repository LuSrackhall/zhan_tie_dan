package netinfo

import (
	"errors"
	"fmt"
	"net"
	"testing"
)

// testAddr 构造一个带掩码的接口地址（cidr 形如 "10.8.8.14/22"）。
func testAddr(iface, cidr string) ifaceIPv4 {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return ifaceIPv4{Iface: iface, IP: ip, Mask: ipnet.Mask}
}

// testAddrNoMask 构造一个掩码未知的接口地址。
func testAddrNoMask(iface, ip string) ifaceIPv4 {
	return ifaceIPv4{Iface: iface, IP: net.ParseIP(ip)}
}

func firstIP(t *testing.T, addrs []net.IP) net.IP {
	t.Helper()
	if len(addrs) == 0 {
		t.Fatal("候选地址为空")
	}
	return addrs[0]
}

func TestSelectPrefersPrivate(t *testing.T) {
	got := selectLANIPv4s([]ifaceIPv4{
		testAddr("en0", "100.64.3.4/24"),  // CGNAT，非私网
		testAddr("en1", "192.168.1.5/24"), // 私网
	}, nil)
	if first := firstIP(t, got); !first.Equal(net.ParseIP("192.168.1.5")) {
		t.Fatalf("首选 = %v, want 192.168.1.5（完整结果 %v）", first, got)
	}
}

func TestSelectStableAmongSameClass(t *testing.T) {
	// 同档地址按字符串序决出唯一结果（保证稳定），与输入顺序无关。
	got := selectLANIPv4s([]ifaceIPv4{
		testAddr("en0", "192.168.1.5/24"),
		testAddr("en1", "192.168.1.20/24"),
	}, nil)
	if first := firstIP(t, got); !first.Equal(net.ParseIP("192.168.1.20")) {
		t.Fatalf("首选 = %v, want 192.168.1.20", first)
	}
}

func TestSelectFallsBackToNonPrivate(t *testing.T) {
	got := selectLANIPv4s([]ifaceIPv4{testAddr("en0", "100.64.3.4/24")}, nil)
	if first := firstIP(t, got); !first.Equal(net.ParseIP("100.64.3.4")) {
		t.Fatalf("首选 = %v, want 100.64.3.4", first)
	}
}

func TestSelectEmpty(t *testing.T) {
	if got := selectLANIPv4s(nil, nil); len(got) != 0 {
		t.Fatalf("空接口列表应无候选，got %v", got)
	}
	// 全部候选都被过滤（虚拟接口 + 回环）时同样为空。
	got := selectLANIPv4s([]ifaceIPv4{
		testAddr("bridge100", "192.168.1.5/24"),
		testAddr("lo0", "127.0.0.1/8"),
	}, nil)
	if len(got) != 0 {
		t.Fatalf("过滤后应无候选，got %v", got)
	}
}

// TestSelectPrefersCommonLANOverVPNScenario 保留既有「VPN 10/8 vs 物理
// 192.168」场景的测试意图，但语义已随 v0.1.1 更新：
//   - VPN 虚拟接口（utun/tun 等）现在按接口名整类排除，不再依赖档位回避；
//   - 档位排序只用于「无默认路由」时物理网卡之间的兜底（192.168 仍优先于
//     10/8）。
func TestSelectPrefersCommonLANOverVPNScenario(t *testing.T) {
	physical := []ifaceIPv4{
		testAddr("en1", "10.8.0.2/24"),    // 物理 Wi-Fi 落在 10/8
		testAddr("en0", "192.168.1.5/24"), // 物理以太网
	}
	got := selectLANIPv4s(physical, nil)
	if first := firstIP(t, got); !first.Equal(net.ParseIP("192.168.1.5")) {
		t.Fatalf("无默认路由时首选 = %v, want 192.168.1.5（档位兜底）", first)
	}

	// 叠加 VPN 虚拟接口（10/8）后：虚拟接口整类排除；默认路由探测若走 VPN，
	// 其出口地址不在物理候选集中，不能被置顶。
	withVPN := append([]ifaceIPv4{testAddr("utun3", "10.9.9.9/32")}, physical...)
	got = selectLANIPv4s(withVPN, net.ParseIP("10.9.9.9"))
	want := []string{"192.168.1.5", "10.8.0.2"}
	if len(got) != len(want) {
		t.Fatalf("候选 = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i].String() != w {
			t.Fatalf("候选[%d] = %v, want %s（完整结果 %v）", i, got[i], w, got)
		}
	}
}

// TestSelectMacOSVirtualBridgeScenario 覆盖本次真机故障画像（2026-12-04）：
// Wi-Fi en1 10.8.8.14/22 承载默认路由；Docker/虚拟机网桥 bridge100
// 192.168.139.3/23、bridge101 192.168.107.0/24（后者恰是网段的网络地址）。
// 期望：首选且唯一候选为 en1，虚拟机网桥地址一律不出现在候选列表。
func TestSelectMacOSVirtualBridgeScenario(t *testing.T) {
	addrs := []ifaceIPv4{
		testAddr("bridge101", "192.168.107.0/24"),
		testAddr("bridge100", "192.168.139.3/23"),
		testAddr("en1", "10.8.8.14/22"),
	}
	got := selectLANIPv4s(addrs, net.ParseIP("10.8.8.14"))
	if len(got) != 1 || !got[0].Equal(net.ParseIP("10.8.8.14")) {
		t.Fatalf("候选 = %v, want [10.8.8.14]", got)
	}
	if url := URLFor(got[0], 6680); url != "http://10.8.8.14:6680/m" {
		t.Fatalf("移动入口 = %q, want http://10.8.8.14:6680/m", url)
	}

	// 即使默认路由探测失败（nil），虚拟机网桥也必须被排除，候选只剩 en1。
	got = selectLANIPv4s(addrs, nil)
	if len(got) != 1 || !got[0].Equal(net.ParseIP("10.8.8.14")) {
		t.Fatalf("无默认路由时候选 = %v, want [10.8.8.14]", got)
	}
}

// TestSelectDefaultRouteFirst 默认路由出口地址永远置顶，其他候选保持档位序。
func TestSelectDefaultRouteFirst(t *testing.T) {
	addrs := []ifaceIPv4{
		testAddr("en0", "192.168.1.5/24"), // 档位 0
		testAddr("en1", "10.8.0.2/24"),    // 档位 2，但承载默认路由
	}
	got := selectLANIPv4s(addrs, net.ParseIP("10.8.0.2"))
	want := []string{"10.8.0.2", "192.168.1.5"}
	if len(got) != len(want) {
		t.Fatalf("候选 = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i].String() != w {
			t.Fatalf("候选[%d] = %v, want %s（完整结果 %v）", i, got[i], w, got)
		}
	}

	// 默认路由地址不在候选集中时不得凭空加入或改变档位序。
	got = selectLANIPv4s(addrs, net.ParseIP("192.168.99.99"))
	if first := firstIP(t, got); !first.Equal(net.ParseIP("192.168.1.5")) {
		t.Fatalf("路由地址不在候选集时首选 = %v, want 192.168.1.5", first)
	}
}

// TestSelectExcludesNetworkAndBroadcast 剔除接口掩码下的网络地址/广播地址。
func TestSelectExcludesNetworkAndBroadcast(t *testing.T) {
	got := selectLANIPv4s([]ifaceIPv4{
		testAddr("en0", "192.168.107.0/24"),    // 网络地址（真机 bridge101 同款）
		testAddr("en1", "192.168.1.255/24"),    // 广播地址
		testAddr("en2", "172.16.5.10/24"),      // 正常主机地址
		testAddr("en3", "10.0.0.1/31"),         // 点对点 /31：无网络/广播语义，保留
		testAddrNoMask("en4", "192.168.200.0"), // 掩码未知：跳过网络/广播校验，保留
	}, nil)
	want := []string{"192.168.200.0", "172.16.5.10", "10.0.0.1"}
	if len(got) != len(want) {
		t.Fatalf("候选 = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i].String() != w {
			t.Fatalf("候选[%d] = %v, want %s（完整结果 %v）", i, got[i], w, got)
		}
	}
}

// TestSelectExcludesVirtualInterfaceNames 跨平台虚拟/隧道接口名单：
// 命中名单的接口地址一律排除，常见物理接口名不被误伤。
func TestSelectExcludesVirtualInterfaceNames(t *testing.T) {
	virtual := []string{
		// macOS 名单取样
		"bridge100", "utun3", "vmenet0", "awdl0", "llw0", "ap1",
		"anpi0", "gif0", "stf0", "nan0",
		// Windows 名单取样（不区分大小写的子串匹配）
		"vEthernet (WSL)", "VMware Network Adapter VMnet1",
		"VirtualBox Host-Only Network", "TAP-Windows Adapter V9",
		"Tailscale", "ZeroTier One", "Docker Desktop",
		"Bluetooth Network Connection", "Loopback Pseudo-Interface 1",
		// Linux 名单取样
		"docker0", "br-1a2b3c", "veth9f8e", "virbr0", "tun0", "tap0",
	}
	for _, name := range virtual {
		t.Run(name, func(t *testing.T) {
			got := selectLANIPv4s([]ifaceIPv4{testAddr(name, "192.168.1.5/24")}, nil)
			if len(got) != 0 {
				t.Fatalf("虚拟接口 %q 的地址不应入选，got %v", name, got)
			}
		})
	}

	for _, name := range []string{"en0", "en1", "eth0", "Ethernet", "Wi-Fi", "WLAN"} {
		got := selectLANIPv4s([]ifaceIPv4{testAddr(name, "192.168.1.5/24")}, nil)
		if len(got) != 1 {
			t.Fatalf("物理接口 %q 应保留，got %v", name, got)
		}
	}
}

// TestSelectExcludesLoopbackLinkLocalUnspecified 回环、链路本地、未指派与
// IPv6 地址都不进入候选集。
func TestSelectExcludesLoopbackLinkLocalUnspecified(t *testing.T) {
	got := selectLANIPv4s([]ifaceIPv4{
		testAddr("en0", "127.0.0.1/8"),
		testAddr("en1", "169.254.10.20/16"),
		testAddr("en2", "0.0.0.0/0"),
		testAddrNoMask("en3", "2001:db8::1"),
	}, nil)
	if len(got) != 0 {
		t.Fatalf("特殊地址不应入选，got %v", got)
	}
}

// TestLANIPv4sWiring 验证包级采集/路由探测替身的装配路径（LANIPv4s /
// LANIPv4 / MobileURL）与 ErrNoLAN 行为。
func TestLANIPv4sWiring(t *testing.T) {
	oldCollect, oldProbe := collectIPv4s, defaultRouteProbe
	t.Cleanup(func() { collectIPv4s, defaultRouteProbe = oldCollect, oldProbe })

	collectIPv4s = func() []ifaceIPv4 {
		return []ifaceIPv4{
			testAddr("bridge101", "192.168.107.0/24"),
			testAddr("bridge100", "192.168.139.3/23"),
			testAddr("en1", "10.8.8.14/22"),
		}
	}
	defaultRouteProbe = func() net.IP { return net.ParseIP("10.8.8.14") }

	ips, err := LANIPv4s()
	if err != nil {
		t.Fatalf("LANIPv4s: %v", err)
	}
	if len(ips) != 1 || !ips[0].Equal(net.ParseIP("10.8.8.14")) {
		t.Fatalf("LANIPv4s = %v, want [10.8.8.14]", ips)
	}
	ip, err := LANIPv4()
	if err != nil || !ip.Equal(net.ParseIP("10.8.8.14")) {
		t.Fatalf("LANIPv4 = %v, %v, want 10.8.8.14", ip, err)
	}
	url, err := MobileURL(6680)
	if err != nil || url != "http://10.8.8.14:6680/m" {
		t.Fatalf("MobileURL = %q, %v, want http://10.8.8.14:6680/m", url, err)
	}

	// 过滤后无候选 → ErrNoLAN（提示连接 Wi-Fi）。
	collectIPv4s = func() []ifaceIPv4 { return nil }
	defaultRouteProbe = func() net.IP { return nil }
	if _, err := LANIPv4s(); !errors.Is(err, ErrNoLAN) {
		t.Fatalf("LANIPv4s 空候选 err = %v, want ErrNoLAN", err)
	}
	if _, err := LANIPv4(); !errors.Is(err, ErrNoLAN) {
		t.Fatalf("LANIPv4 空候选 err = %v, want ErrNoLAN", err)
	}
}

// TestLANIPv4sWithIfaceWiring 验证带网卡的候选列表与 LANInterfaceFor：
// 排序与 LANIPv4s 一致并保留网卡名；非候选地址、网卡不存在时报错。
func TestLANIPv4sWithIfaceWiring(t *testing.T) {
	oldCollect, oldProbe, oldByName := collectIPv4s, defaultRouteProbe, interfaceByName
	t.Cleanup(func() { collectIPv4s, defaultRouteProbe, interfaceByName = oldCollect, oldProbe, oldByName })

	collectIPv4s = func() []ifaceIPv4 {
		return []ifaceIPv4{
			testAddr("en0", "192.168.1.5/24"),
			testAddr("en1", "10.8.8.14/22"),
			testAddr("bridge100", "192.168.139.3/23"),
		}
	}
	defaultRouteProbe = func() net.IP { return net.ParseIP("10.8.8.14") }
	en1 := &net.Interface{Index: 5, Name: "en1", Flags: net.FlagUp | net.FlagMulticast}
	interfaceByName = func(name string) (*net.Interface, error) {
		if name == "en1" {
			return en1, nil
		}
		return nil, fmt.Errorf("no such interface: %s", name)
	}

	cands, err := LANIPv4sWithIface()
	if err != nil {
		t.Fatalf("LANIPv4sWithIface: %v", err)
	}
	want := []LANIPv4Candidate{
		{IP: net.ParseIP("10.8.8.14"), Iface: "en1"},
		{IP: net.ParseIP("192.168.1.5"), Iface: "en0"},
	}
	if len(cands) != len(want) {
		t.Fatalf("候选 = %+v, want %+v", cands, want)
	}
	for i, w := range want {
		if !cands[i].IP.Equal(w.IP) || cands[i].Iface != w.Iface {
			t.Fatalf("候选[%d] = %+v, want %+v", i, cands[i], w)
		}
	}

	iface, err := LANInterfaceFor(net.ParseIP("10.8.8.14"))
	if err != nil || iface != en1 {
		t.Fatalf("LANInterfaceFor(10.8.8.14) = %v, %v, want en1", iface, err)
	}
	if _, err := LANInterfaceFor(net.ParseIP("192.168.99.99")); err == nil {
		t.Fatal("非候选地址应报错")
	}
	if _, err := LANInterfaceFor(net.ParseIP("192.168.1.5")); err == nil {
		t.Fatal("接口查询失败应报错")
	}

	collectIPv4s = func() []ifaceIPv4 { return nil }
	defaultRouteProbe = func() net.IP { return nil }
	if _, err := LANIPv4sWithIface(); !errors.Is(err, ErrNoLAN) {
		t.Fatalf("空候选 err = %v, want ErrNoLAN", err)
	}
}

func TestRankOrderAndDedupe(t *testing.T) {
	got := rank([]net.IP{
		net.ParseIP("100.64.3.4"),  // 非私网，最后
		net.ParseIP("10.8.0.2"),    // 10/8
		net.ParseIP("192.168.1.5"), // 192.168/16
		net.ParseIP("192.168.1.5"), // 重复项
		net.ParseIP("172.20.1.2"),  // 172.16/12
	})
	want := []string{"192.168.1.5", "172.20.1.2", "10.8.0.2", "100.64.3.4"}
	if len(got) != len(want) {
		t.Fatalf("rank len = %d (%v), want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].String() != w {
			t.Fatalf("rank[%d] = %v, want %s（完整结果 %v）", i, got[i], w, got)
		}
	}
}

func TestURLFor(t *testing.T) {
	if got, want := URLFor(net.ParseIP("192.168.1.5"), 6680), "http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("URLFor = %q, want %q", got, want)
	}
	if got, want := URLFor(net.ParseIP("::1"), 6680), "http://[::1]:6680/m"; got != want {
		t.Fatalf("URLFor v6 = %q, want %q", got, want)
	}
}

func TestURLForHost(t *testing.T) {
	if MDNSHostname != "zhan-tie-dan.local" {
		t.Fatalf("MDNSHostname = %q, want zhan-tie-dan.local", MDNSHostname)
	}
	if got, want := URLForHost(MDNSHostname, 6680), "http://zhan-tie-dan.local:6680/m"; got != want {
		t.Fatalf("URLForHost = %q, want %q", got, want)
	}
	if got, want := URLForHost("::1", 6680), "http://[::1]:6680/m"; got != want {
		t.Fatalf("URLForHost v6 = %q, want %q", got, want)
	}
}
