// Package netinfo 探测当前局域网 IPv4 地址，用于生成手机扫码入口地址。
package netinfo

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
)

// ErrNoLAN 表示当前没有可用的局域网 IPv4 地址。
var ErrNoLAN = errors.New("未找到局域网 IPv4 地址，请确认电脑已连接网络并与手机处于同一局域网")

// defaultRouteDialAddr 是默认路由探测的目标地址：向公网 UDP 地址发起
// connect 只让内核按当前路由表选出出口地址，不会真正发送报文（UDP 无
// 握手）。223.5.5.5 是公共 DNS，仅作为取路由决策的锚点。
const defaultRouteDialAddr = "223.5.5.5:53"

// ifaceIPv4 描述一个网络接口上的 IPv4 地址。由 OS 采集层填充；过滤/排序
// 等纯函数只消费该结构，测试可注入任意数据而不依赖真实网卡。
type ifaceIPv4 struct {
	// Iface 是接口名（如 en1、bridge100、"vEthernet (WSL)"）。
	Iface string
	// IP 是接口上的 IPv4 地址（可能是 IPv6，由过滤函数剔除）。
	IP net.IP
	// Mask 是接口自身的子网掩码；nil 表示未知（跳过网络/广播地址校验）。
	Mask net.IPMask
}

// 采集与默认路由探测保留为包级变量，便于测试注入替身；
// 生产路径始终使用下面的默认实现。
var (
	collectIPv4s      = collectInterfaceIPv4s
	defaultRouteProbe = probeDefaultRouteIP
	interfaceByName   = net.InterfaceByName
)

// LANIPv4Candidate 是一个局域网 IPv4 候选地址及其所在网卡名。
type LANIPv4Candidate struct {
	IP    net.IP
	Iface string
}

// LANIPv4 返回首选的局域网 IPv4 地址（LANIPv4s 的第一个）。
func LANIPv4() (net.IP, error) {
	ranked, err := LANIPv4s()
	if err != nil {
		return nil, err
	}
	return ranked[0], nil
}

// LANIPv4s 返回全部可用的局域网 IPv4 候选，已去重并按推荐优先级排序，
// 首个即 LANIPv4 的选择。候选只来自物理接口：虚拟/隧道接口（虚拟机网桥、
// VPN 等）的地址对手机不可达，一律排除。默认路由出口地址永远排在最前，
// 其余按 rank 档位排序。多网卡机器上供界面展示全部候选地址。
func LANIPv4s() ([]net.IP, error) {
	ranked := selectLANIPv4s(collectIPv4s(), defaultRouteProbe())
	if len(ranked) == 0 {
		return nil, ErrNoLAN
	}
	return ranked, nil
}

// LANIPv4sWithIface 与 LANIPv4s 返回同一套已排序候选地址，但保留每个地址
// 所属的网卡名（mDNS 广播需要绑定首选 IP 所在网卡）。
func LANIPv4sWithIface() ([]LANIPv4Candidate, error) {
	ranked := selectLANIPv4Candidates(collectIPv4s(), defaultRouteProbe())
	if len(ranked) == 0 {
		return nil, ErrNoLAN
	}
	return ranked, nil
}

// LANInterfaceFor 返回承载指定局域网 IPv4 的网卡。每次调用都重新采集接口
// 地址：首选 IP 找不到网卡或 DHCP/网络切换导致地址变化后，重新调用即可拿到
// 最新结果。
func LANInterfaceFor(ip net.IP) (*net.Interface, error) {
	candidates, err := LANIPv4sWithIface()
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		if c.IP.Equal(ip) {
			iface, err := interfaceByName(c.Iface)
			if err != nil {
				return nil, fmt.Errorf("找不到地址 %s 所在网卡 %s：%w", ip, c.Iface, err)
			}
			return iface, nil
		}
	}
	return nil, fmt.Errorf("地址 %s 不是当前局域网 IPv4 候选", ip)
}

// MobileURL 返回手机入口地址 http://<lan-ip>:<port>/m；
// port 为 HTTP 服务实际监听的端口。
func MobileURL(port int) (string, error) {
	ip, err := LANIPv4()
	if err != nil {
		return "", err
	}
	return URLFor(ip, port), nil
}

// MDNSHostname 是 mDNS 手机入口的固定主机名。
const MDNSHostname = "zhan-tie-dan.local"

// URLFor 按给定 IP 与端口组装手机入口地址。
func URLFor(ip net.IP, port int) string {
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)) + "/m"
}

// URLForHost 按给定主机名与端口组装手机入口地址（mDNS 模式用）。
func URLForHost(host string, port int) string {
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/m"
}

// collectInterfaceIPv4s 是 OS 采集薄层：返回所有已启用接口上的 IPv4 地址。
// 虚拟接口、回环、链路本地、网络/广播地址等过滤全部由 selectLANIPv4s
// 完成，这里不做判断。
func collectInterfaceIPv4s() []ifaceIPv4 {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []ifaceIPv4
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			switch v := addr.(type) {
			case *net.IPNet:
				out = append(out, ifaceIPv4{Iface: iface.Name, IP: v.IP, Mask: v.Mask})
			case *net.IPAddr:
				out = append(out, ifaceIPv4{Iface: iface.Name, IP: v.IP})
			}
		}
	}
	return out
}

// probeDefaultRouteIP 探测承载默认路由的出口 IPv4；探测失败返回 nil。
func probeDefaultRouteIP() net.IP {
	conn, err := net.Dial("udp4", defaultRouteDialAddr)
	if err != nil {
		return nil
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil {
		return nil
	}
	return addr.IP.To4()
}

// selectLANIPv4s 是地址选择的纯函数核心：从注入的接口地址中过滤出物理
// 局域网候选，按 rank 排序；若默认路由出口地址在候选集中，将其置顶。
// 无候选时返回 nil。
func selectLANIPv4s(addrs []ifaceIPv4, routeIP net.IP) []net.IP {
	candidates := selectLANIPv4Candidates(addrs, routeIP)
	out := make([]net.IP, len(candidates))
	for i, c := range candidates {
		out[i] = c.IP
	}
	return out
}

// selectLANIPv4Candidates 与 selectLANIPv4s 相同的过滤、排序与默认路由置顶
// 规则，同时保留每个地址的网卡名。
func selectLANIPv4Candidates(addrs []ifaceIPv4, routeIP net.IP) []LANIPv4Candidate {
	physical := make([]ifaceIPv4, 0, len(addrs))
	for _, addr := range addrs {
		if !isPhysicalLANIPv4(addr) {
			continue
		}
		physical = append(physical, ifaceIPv4{Iface: addr.Iface, IP: addr.IP.To4(), Mask: addr.Mask})
	}
	ranked := rankCandidates(physical)
	if route4 := routeIP.To4(); route4 != nil {
		for i, c := range ranked {
			if c.IP.Equal(route4) && i > 0 {
				copy(ranked[1:i+1], ranked[:i])
				ranked[0] = c
				break
			}
		}
	}
	return ranked
}

// isPhysicalLANIPv4 判断接口地址是否可作手机入口候选：
//   - 排除虚拟/隧道接口（名单见 isVirtualInterface）；
//   - 排除非 IPv4、回环、链路本地与未指派地址；
//   - 排除接口掩码下的网络地址与广播地址（如 192.168.107.0/24 的 .0）。
func isPhysicalLANIPv4(addr ifaceIPv4) bool {
	if isVirtualInterface(addr.Iface) {
		return false
	}
	ip4 := addr.IP.To4()
	if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
		return false
	}
	return !isNetworkOrBroadcast(ip4, addr.Mask)
}

// isNetworkOrBroadcast 判断 ip 是否是该掩码下的网络地址或广播地址。
// 掩码未知或为 /31、/32（点对点/单主机，无网络与广播地址语义）时返回 false。
func isNetworkOrBroadcast(ip net.IP, mask net.IPMask) bool {
	if mask == nil {
		return false
	}
	ones, bits := mask.Size()
	if bits != 32 || ones >= 31 {
		return false
	}
	network := ip.Mask(mask)
	if ip.Equal(network) {
		return true
	}
	broadcast := make(net.IP, net.IPv4len)
	for i := range broadcast {
		broadcast[i] = network[i] | ^mask[i]
	}
	return ip.Equal(broadcast)
}

// 各平台虚拟/隧道接口名单。手机只能访问真实局域网内的物理接口地址；
// 虚拟机网桥、VPN、热点等接口的地址要么不可达、要么不属于手机所在网段，
// 不能作为扫码入口（真实故障：bridge100/101 的 192.168.* 压过 Wi-Fi 的
// 10.8.*，二维码指向了手机不可达的虚拟机网桥地址）。
var (
	// darwinVirtualPrefixes 是 macOS 虚拟/隧道接口前缀（接口名全小写）。
	darwinVirtualPrefixes = []string{
		"bridge", "utun", "vmenet", "awdl", "llw", "ap", "anpi", "gif", "stf", "nan",
	}
	// linuxVirtualPrefixes 是 Linux 常见虚拟接口前缀（docker0、br-xxxx、vethxxx 等）。
	linuxVirtualPrefixes = []string{
		"docker", "br-", "veth", "virbr", "tun", "tap",
	}
	// windowsVirtualKeywords 是 Windows 虚拟适配器名称关键字（不区分大小写的子串）。
	windowsVirtualKeywords = []string{
		"vEthernet", "Hyper-V", "VMware", "VirtualBox", "TAP", "Tailscale",
		"ZeroTier", "WSL", "Docker", "Loopback", "Bluetooth",
	}
)

// isVirtualInterface 按跨平台名单判断接口是否为虚拟/隧道接口。三份名单
// 合并应用：各平台接口命名规则互不冲突（如 macOS 物理接口为 en*，不会
// 命中其它平台的前缀），合并判断在任意平台上都更稳妥。
func isVirtualInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range darwinVirtualPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	for _, prefix := range linuxVirtualPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	for _, keyword := range windowsVirtualKeywords {
		if strings.Contains(lower, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}

// rank 对候选地址去重并按推荐优先级排序：
//  1. 192.168/16 —— 常见家庭/单位局域网；
//  2. 172.16/12；
//  3. 10/8 —— 常见企业网；排在 192.168 之后是因为历史上 VPN/虚拟网卡
//     多落此段（v0.1.1 起虚拟接口已按接口名整类排除，档位保留以兼容
//     既有语义：无默认路由时仍优先疑似的家庭/单位网段）；
//  4. 其余非私网地址兜底。
//
// 同档按字符串序决出稳定顺序，与接口枚举顺序无关。默认路由出口地址的
// 置顶在 selectLANIPv4s 中完成，本函数只负责档位内排序。
func rank(addrs []net.IP) []net.IP {
	seen := make(map[string]bool, len(addrs))
	out := make([]net.IP, 0, len(addrs))
	for _, ip := range addrs {
		key := ip.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ip)
	}
	sort.Slice(out, func(i, j int) bool {
		ci, cj := classOf(out[i]), classOf(out[j])
		if ci != cj {
			return ci < cj
		}
		return out[i].String() < out[j].String()
	})
	return out
}

// rankCandidates 与 rank 相同的去重/档位排序规则，保留网卡名；同一 IP 出现
// 多次时保留首次出现的网卡。
func rankCandidates(addrs []ifaceIPv4) []LANIPv4Candidate {
	seen := make(map[string]bool, len(addrs))
	out := make([]LANIPv4Candidate, 0, len(addrs))
	for _, addr := range addrs {
		key := addr.IP.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, LANIPv4Candidate{IP: addr.IP, Iface: addr.Iface})
	}
	sort.Slice(out, func(i, j int) bool {
		ci, cj := classOf(out[i].IP), classOf(out[j].IP)
		if ci != cj {
			return ci < cj
		}
		return out[i].IP.String() < out[j].IP.String()
	})
	return out
}

// classOf 返回地址的推荐档位，数字越小越优先。
func classOf(ip net.IP) int {
	ip4 := ip.To4()
	if ip4 == nil {
		return 3
	}
	switch {
	case ip4[0] == 192 && ip4[1] == 168:
		return 0
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		return 1
	case ip4[0] == 10:
		return 2
	default:
		return 3
	}
}
