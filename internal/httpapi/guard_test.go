package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
)

func TestIsLoopbackRemote(t *testing.T) {
	cases := []struct {
		remote string
		want   bool
	}{
		{"", true},
		{"@", true},
		{"wails", true},
		{"127.0.0.1:5000", true},
		{"[::1]:8080", true},
		{"192.168.1.20:40000", false},
		{"203.0.113.9:80", false},
		// Wails 对进程内 webview 请求伪造 TEST-NET 地址；它只出现在进程内
		// 通道（由 DesktopAssetHandler 规范化），真实 TCP 客户端不可能是本机。
		{"192.0.2.1:1234", false},
		// 真实 TCP 来源总是数字 IP，主机名一律按非本机处理。
		{"localhost:6680", false},
	}
	for _, tc := range cases {
		if got := isLoopbackRemote(tc.remote); got != tc.want {
			t.Errorf("isLoopbackRemote(%q) = %v, want %v", tc.remote, got, tc.want)
		}
	}
}

// TestIsAllowedAdminHost 覆盖 Host 白名单：回环、localhost、Wails 进程内
// 主机名与本机 LAN IP 放行，其余域名/IP 一律拒绝（DNS rebinding 防线）。
func TestIsAllowedAdminHost(t *testing.T) {
	env := newTestEnv(t) // lanIPs 替身返回 192.168.1.5
	cases := []struct {
		host string
		want bool
	}{
		{"", true}, // 只有进程内通道会缺 Host，浏览器请求总带 Host
		{"localhost", true},
		{"localhost:6680", true},
		{"LOCALHOST:6680", true},
		{"localhost.", true}, // 末尾根域名点
		{"wails", true},
		{"wails.localhost", true},
		{"wails.localhost:6680", true},
		{"127.0.0.1", true},
		{"127.0.0.1:6680", true},
		{"[::1]:6680", true},
		{"192.168.1.5:6680", true}, // 本机 LAN IP
		{"evil.example.com", false},
		{"evil.example.com:6680", false},
		{"10.9.9.9:6680", false}, // 非本机局域网 IP
		{"192.0.2.9:6680", false},
	}
	for _, tc := range cases {
		if got := env.srv.isAllowedAdminHost(tc.host); got != tc.want {
			t.Errorf("isAllowedAdminHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

// TestAdminRoutesRejectForeignHost 模拟 DNS rebinding：恶意域名解析到
// 127.0.0.1，RemoteAddr 是回环地址，但浏览器携带的 Host 仍是攻击者域名；
// 管理接口必须 403，且不产生状态变化。
func TestAdminRoutesRejectForeignHost(t *testing.T) {
	fake := &fakeDesktop{canSave: true}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	created := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	reqs := map[string]*http.Request{
		"list":          newRequest(http.MethodGet, "/api/slips", "", loopbackAddr),
		"slip-events":   newRequest(http.MethodGet, "/api/slips/events", "", loopbackAddr),
		"qrcode":        newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr),
		"mobile-status": newRequest(http.MethodGet, "/api/mobile-status", "", loopbackAddr),
		"void":          newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr),
	}
	for name, req := range reqs {
		t.Run(name, func(t *testing.T) {
			req.Host = "evil.example.com:6680"
			wantError(t, env.do(req), http.StatusForbidden, "invalid_host")
		})
	}

	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
}

// TestIsCrossSiteRequest 覆盖跨站判定：Sec-Fetch-Site 仅允许 same-origin/
// none，Origin 必须是本机主机；两者缺失时放行非浏览器客户端。
func TestIsCrossSiteRequest(t *testing.T) {
	env := newTestEnv(t)
	cases := []struct {
		name   string
		site   string
		origin string
		want   bool
	}{
		{"无浏览器头", "", "", false},
		{"same-origin", "same-origin", "", false},
		{"none", "none", "", false},
		{"cross-site", "cross-site", "", true},
		{"same-site", "same-site", "", true},
		{"回环 Origin", "", "http://127.0.0.1:6680", false},
		{"localhost Origin", "", "http://localhost:5173", false},
		{"Wails Origin", "", "wails://wails", false},
		{"跨站 Origin", "", "https://evil.example", true},
		{"null Origin", "", "null", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newRequest(http.MethodPost, "/api/data/info", "", loopbackAddr)
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := env.srv.isCrossSiteRequest(req); got != tc.want {
				t.Errorf("isCrossSiteRequest(site=%q, origin=%q) = %v, want %v", tc.site, tc.origin, got, tc.want)
			}
		})
	}
}

// TestAdminRoutesRejectCrossSite 模拟恶意网页对管理接口发起的跨站请求：
// 即使 Content-Type 合法，也必须 403 且不产生状态变化。
func TestAdminRoutesRejectCrossSite(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "甲", "desktop", loopbackAddr)

	req := newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr)
	req.Header.Set("Origin", "https://evil.example")
	wantError(t, env.do(req), http.StatusForbidden, "cross_site_forbidden")

	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
}

// TestAdminRoutesAllowLocalHosts 确认白名单 Host 在回环来源下可正常访问
// 管理接口（桌面 Wails 通道与浏览器直连本机两种形态）。
func TestAdminRoutesAllowLocalHosts(t *testing.T) {
	env := newTestEnv(t)
	for _, host := range []string{"127.0.0.1:6680", "localhost:6680", "wails", "wails.localhost", "192.168.1.5:6680"} {
		req := newRequest(http.MethodGet, "/api/slips", "", loopbackAddr)
		req.Host = host
		if rec := env.do(req); rec.Code != http.StatusOK {
			t.Fatalf("host %q status = %d, body = %s", host, rec.Code, rec.Body.String())
		}
	}
}
