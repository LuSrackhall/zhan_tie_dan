// Package netinfo 探测当前局域网 IPv4 地址，用于生成手机扫码入口地址。
package netinfo

import (
	"errors"
	"net"
	"sort"
	"strconv"
)

// ErrNoLAN 表示当前没有可用的局域网 IPv4 地址。
var ErrNoLAN = errors.New("未找到局域网 IPv4 地址，请确认电脑已连接网络并与手机处于同一局域网")

// LANIPv4 返回首选的局域网 IPv4 地址。优先级见 rank：常见局域网段
// 优先，其余非回环、非链路本地地址兜底。
func LANIPv4() (net.IP, error) {
	return pick(localIPv4s())
}

// LANIPv4s 返回全部可用的局域网 IPv4 候选，已去重并按推荐优先级排序，
// 首个即 LANIPv4 的选择。多网卡机器上供界面展示全部候选地址。
func LANIPv4s() ([]net.IP, error) {
	ranked := rank(localIPv4s())
	if len(ranked) == 0 {
		return nil, ErrNoLAN
	}
	return ranked, nil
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

// URLFor 按给定 IP 与端口组装手机入口地址。
func URLFor(ip net.IP, port int) string {
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)) + "/m"
}

// localIPv4s 收集所有启用接口上的非回环、非链路本地 IPv4 地址。
func localIPv4s() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, ip.To4())
		}
	}
	return out
}

// pick 从候选地址中选出首选局域网 IPv4（rank 排序后的第一个）。
func pick(addrs []net.IP) (net.IP, error) {
	ranked := rank(addrs)
	if len(ranked) == 0 {
		return nil, ErrNoLAN
	}
	return ranked[0], nil
}

// rank 对候选地址去重并按推荐优先级排序：
//  1. 192.168/16 —— 常见家庭/单位局域网；
//  2. 172.16/12；
//  3. 10/8 —— VPN 虚拟网卡多落在此段，排在 192.168 之后可避免把
//     VPN 地址当作手机入口；
//  4. 其余非私网地址兜底。
//
// 同档按字符串序决出稳定顺序，与接口枚举顺序无关。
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
