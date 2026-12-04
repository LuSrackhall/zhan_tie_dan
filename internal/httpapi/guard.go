package httpapi

import (
	"net"
	"net/http"
	"strings"
)

// loopbackOnly 把管理类接口限制在本机来源（回环地址或进程内桌面通道）。
func (s *Server) loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemote(r.RemoteAddr) {
			writeError(w, http.StatusForbidden, "loopback_required", "管理接口只允许在本机访问")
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
