package httpapi

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// adminOnly 把管理类接口限制为本机请求：来源必须是回环地址（含桌面进程内
// 通道），Host 头必须属于本机白名单（见 isAllowedAdminHost），且声明了
// 内容类型的浏览器跨站请求一律拒绝（见 isCrossSiteRequest）。缺少
// Content-Type 的请求不在这里判跨站，交给处理器的 415 校验给出针对性错误
// ——这类简单请求本身就无法通过各端点的严格类型校验。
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
		if r.Header.Get("Content-Type") != "" && s.isCrossSiteRequest(r) {
			writeError(w, http.StatusForbidden, "cross_site_forbidden", "管理接口不接受跨站请求")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isCrossSiteRequest 判断浏览器请求是否来自跨站上下文（CSRF 防线）。
// 现代浏览器对跨站表单与脚本发起的请求会带 Origin，对同源/用户直接发起的
// 请求带 Sec-Fetch-Site；任一头部存在且指向非本机来源即判定为跨站。两者
// 都缺失时放行：Wails 进程内通道与 curl/headless 验收脚本等非浏览器客户端
// 不发送这些头，浏览器发起的跨站请求则至少会带其中一个。
func (s *Server) isCrossSiteRequest(r *http.Request) bool {
	if site := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); site != "" {
		switch strings.ToLower(site) {
		case "same-origin", "none":
		default:
			return true
		}
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || !s.isAllowedAdminHost(u.Host) {
			return true
		}
	}
	return false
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
