package httpapi

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// mobileAccessRecord 是最近一次手机端访问的快照。记录一经写入不再修改，
// 以 atomic.Pointer 整值替换，读路径无需加锁。
type mobileAccessRecord struct {
	at time.Time
	ip string
}

// trackMobileAccess 记录非回环来源对手机端路径的最近一次访问，供
// GET /api/mobile-status 在桌面「手机扫码」区展示。只统计手机实际会用
// 的路径（见 isMobilePath）；管理类请求本来就只允许回环来源，不在此列。
// 进程内桌面通道（Wails 资产服务）的 RemoteAddr 已被 DesktopAssetHandler
// 规范为回环地址，不会产生记录。
func (s *Server) trackMobileAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMobilePath(r.Method, r.URL.Path) {
			if ip := nonLoopbackRemoteIP(r.RemoteAddr); ip != "" {
				s.mobileAccess.Store(&mobileAccessRecord{at: time.Now().UTC(), ip: ip})
			}
		}
		next.ServeHTTP(w, r)
	})
}

// isMobilePath 判断请求是否属于手机端路径：
// /m/*、GET /api/template/current、POST /api/slips、GET /api/slips/{id}、
// GET /api/slips/{id}/pdf。
func isMobilePath(method, path string) bool {
	if strings.HasPrefix(path, "/m/") {
		return true
	}
	if method == http.MethodPost && path == "/api/slips" {
		return true
	}
	if method == http.MethodGet && path == "/api/template/current" {
		return true
	}
	if method != http.MethodGet {
		return false
	}
	rest, ok := strings.CutPrefix(path, "/api/slips/")
	if !ok || rest == "" {
		return false
	}
	rest = strings.TrimSuffix(rest, "/pdf")
	// /api/slips/events 是桌面端 SSE 事件流，不是手机端单据路径。
	return rest != "" && rest != "events" && !strings.Contains(rest, "/")
}

// nonLoopbackRemoteIP 提取非回环来源的 IP 字符串；回环、进程内通道
// （RemoteAddr 为空或非 IP 形式）与解析失败返回空串。
func nonLoopbackRemoteIP(remote string) string {
	remote = strings.TrimSpace(remote)
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil || ip.IsLoopback() {
		return ""
	}
	return ip.String()
}

// mobileStatusJSON 是 GET /api/mobile-status 的响应体；
// 从未有手机访问时两个字段均为 null。
type mobileStatusJSON struct {
	LastSeenAt *string `json:"last_seen_at"`
	RemoteIP   *string `json:"remote_ip"`
}

// handleMobileStatus 返回最近一次手机端访问的时间（RFC3339）与来源 IP。
// 管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleMobileStatus(w http.ResponseWriter, r *http.Request) {
	var body mobileStatusJSON
	if rec := s.mobileAccess.Load(); rec != nil {
		at := rec.at.Format(time.RFC3339)
		ip := rec.ip
		body.LastSeenAt = &at
		body.RemoteIP = &ip
	}
	writeJSON(w, http.StatusOK, body)
}
