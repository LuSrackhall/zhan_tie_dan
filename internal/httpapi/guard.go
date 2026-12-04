package httpapi

import (
	"net"
	"net/http"
	"strings"
)

// adminOnly 把管理类接口限制为本机请求：来源必须是回环地址（含桌面进程内
// 通道），且 Host 头必须属于本机白名单（见 isAllowedAdminHost）。
func (s *Server) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemote(r.RemoteAddr) {
			writeError(w, http.StatusForbidden, "loopback_required", "管理接口只允许在本机访问")
			return
		}
		if !s.isAllowedAdminHost(r.Host) {
			writeError(w, http.StatusForbidden, "invalid_host", "管理接口只接受本机主机名访问")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLoopbackRemote 判断请求来源是否为回环地址。进程内桌面通道（Wails 资产
// 服务）的请求可能没有 RemoteAddr，主机名可能被序列化成 wails/@ 等非 IP
// 形式，这类请求同样视为本机；真实 TCP 客户端总是携带可解析的 IP，不受影响。
func isLoopbackRemote(remote string) bool {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return true
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	host = strings.TrimSpace(host)
	if host == "" || host == "@" || strings.EqualFold(host, "wails") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// isAllowedAdminHost 判断管理类请求的 Host 头是否属于本机白名单，封堵 DNS
// rebinding：恶意域名解析到 127.0.0.1 后，浏览器请求的 RemoteAddr 是回环
// 地址，但 Host 仍是攻击者域名。
//
// 白名单：localhost 与 wails/wails.localhost（Wails 进程内资产通道的主机名，
// 见 Wails assetserver 的 baseURL）、回环 IP、本机局域网 IP（沿用 netinfo
// 探测）。空 Host 放行——只有进程内通道会缺 Host，浏览器发起的请求总是
// 携带 Host。
func (s *Server) isAllowedAdminHost(hostport string) bool {
	host := hostnameOf(hostport)
	if host == "" {
		return true
	}
	if strings.EqualFold(host, "localhost") || strings.EqualFold(host, "wails") || strings.EqualFold(host, "wails.localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	lanIPs, err := s.lanIPs()
	if err != nil {
		return false
	}
	for _, lanIP := range lanIPs {
		if lanIP.Equal(ip) {
			return true
		}
	}
	return false
}

// hostnameOf 从 Host 头提取主机名：去掉端口、IPv6 方括号与末尾的根域名点。
func hostnameOf(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.TrimSuffix(host, ".")
	}
	return strings.TrimSuffix(strings.Trim(hostport, "[]"), ".")
}
