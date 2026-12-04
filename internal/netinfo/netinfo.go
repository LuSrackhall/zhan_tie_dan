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

// LANIPv4 返回首选的局域网 IPv4 地址：私网地址优先，其次任意非回环、
// 非链路本地地址。
func LANIPv4() (net.IP, error) {
	return pick(localIPv4s())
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

// pick 从候选地址中选出首选局域网 IPv4：私网优先，同档按字符串序取第一个，
// 让多网卡机器上的选择保持稳定。
func pick(addrs []net.IP) (net.IP, error) {
	if len(addrs) == 0 {
		return nil, ErrNoLAN
	}
	candidates := make([]net.IP, 0, len(addrs))
	for _, ip := range addrs {
		if ip.IsPrivate() {
			candidates = append(candidates, ip)
		}
	}
	if len(candidates) == 0 {
		candidates = addrs
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].String() < candidates[j].String()
	})
	return candidates[0], nil
}
