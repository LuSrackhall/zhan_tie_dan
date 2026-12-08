package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// getMobileStatus 请求 GET /api/mobile-status 并解析响应。
func getMobileStatus(t *testing.T, env *testEnv) mobileStatusJSON {
	t.Helper()
	rec := env.do(newRequest(http.MethodGet, "/api/mobile-status", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("mobile-status status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body mobileStatusJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode mobile-status %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestIsMobilePath(t *testing.T) {
	cases := []struct {
		method string
		path   string
		want   bool
	}{
		{http.MethodGet, "/m/", true},
		{http.MethodGet, "/m/app.js", true},
		{http.MethodGet, "/m", false},
		{http.MethodPost, "/api/slips", true},
		{http.MethodGet, "/api/slips", false}, // 管理列表不属手机端路径
		{http.MethodGet, "/api/slips/PS-20261204-0001", true},
		{http.MethodGet, "/api/slips/PS-20261204-0001/pdf", true},
		{http.MethodGet, "/api/slips/events", false}, // 桌面 SSE 事件流不属手机端路径
		{http.MethodGet, "/api/slips/PS-20261204-0001/void", false},
		{http.MethodPut, "/api/slips/PS-20261204-0001", false},
		{http.MethodPost, "/api/slips/PS-20261204-0001/void", false},
		{http.MethodGet, "/api/slips/", false},
		{http.MethodGet, "/api/slips//pdf", false},
		{http.MethodGet, "/healthz", false},
		{http.MethodGet, "/app/", false},
	}
	for _, tc := range cases {
		if got := isMobilePath(tc.method, tc.path); got != tc.want {
			t.Errorf("isMobilePath(%q, %q) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestNonLoopbackRemoteIP(t *testing.T) {
	cases := []struct {
		remote string
		want   string
	}{
		{"", ""},
		{"@", ""},
		{"wails", ""}, // 进程内通道主机名，非 IP
		{"127.0.0.1:5000", ""},
		{"[::1]:8080", ""},
		{"localhost:6680", ""}, // 真实 TCP 来源总是数字 IP
		{"192.168.1.20:40000", "192.168.1.20"},
		{"203.0.113.9:80", "203.0.113.9"},
		{"[2001:db8::2]:5000", "2001:db8::2"},
	}
	for _, tc := range cases {
		if got := nonLoopbackRemoteIP(tc.remote); got != tc.want {
			t.Errorf("nonLoopbackRemoteIP(%q) = %q, want %q", tc.remote, got, tc.want)
		}
	}
}

// TestMobileStatusInitiallyEmpty 从未有手机访问时两个字段均为 null，
// 且 JSON 形状与契约一致。
func TestMobileStatusInitiallyEmpty(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/mobile-status", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := strings.TrimSpace(rec.Body.String()), `{"last_seen_at":null,"remote_ip":null}`; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
}

// TestMobileStatusRecordsNonLoopback 非回环来源的手机端路径（建档、查看、
// 下载 PDF、/m 入口）都会刷新「最近一次手机访问」。
func TestMobileStatusRecordsNonLoopback(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "甲", "mobile", lanAddr)

	got := getMobileStatus(t, env)
	if got.LastSeenAt == nil || got.RemoteIP == nil {
		t.Fatalf("status = %+v, want recorded", got)
	}
	if *got.RemoteIP != "192.168.1.20" {
		t.Fatalf("remote_ip = %q, want 192.168.1.20", *got.RemoteIP)
	}
	at, err := time.Parse(time.RFC3339, *got.LastSeenAt)
	if err != nil {
		t.Fatalf("last_seen_at = %q 不是 RFC3339: %v", *got.LastSeenAt, err)
	}
	if age := time.Since(at); age < -time.Minute || age > 5*time.Minute {
		t.Fatalf("last_seen_at = %v 偏离当前时间过多", at)
	}

	// 查看粘贴单：来源更新。
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", "192.168.1.21:5555"))
	if rec.Code != http.StatusOK {
		t.Fatalf("get slip status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got = getMobileStatus(t, env)
	if *got.RemoteIP != "192.168.1.21" {
		t.Fatalf("remote_ip = %q, want 192.168.1.21", *got.RemoteIP)
	}

	// 下载 PDF：来源更新。
	env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", "192.168.1.22:5555"))
	got = getMobileStatus(t, env)
	if *got.RemoteIP != "192.168.1.22" {
		t.Fatalf("remote_ip = %q, want 192.168.1.22", *got.RemoteIP)
	}

	// /m/* 静态入口同样算手机端访问。
	env.do(newRequest(http.MethodGet, "/m/", "", lanAddr))
	got = getMobileStatus(t, env)
	if *got.RemoteIP != "192.168.1.20" {
		t.Fatalf("remote_ip = %q, want 192.168.1.20", *got.RemoteIP)
	}
}

// TestMobileStatusIgnoresLoopbackAndNonMobilePaths 回环来源与手机端之外的
// 路径都不产生/刷新记录。
func TestMobileStatusIgnoresLoopbackAndNonMobilePaths(t *testing.T) {
	env := newTestEnv(t)
	env.createSlip("购买办公用品", "甲", "mobile", lanAddr)
	before := getMobileStatus(t, env)
	if before.LastSeenAt == nil {
		t.Fatalf("前置记录缺失: %+v", before)
	}

	env.do(newRequest(http.MethodGet, "/m/", "", loopbackAddr))
	env.createSlip("购买办公用品", "乙", "desktop", loopbackAddr)
	env.do(newRequest(http.MethodGet, "/healthz", "", "192.168.1.21:5555"))
	env.do(newRequest(http.MethodGet, "/app/", "", "192.168.1.22:5555"))

	after := getMobileStatus(t, env)
	if *after.LastSeenAt != *before.LastSeenAt || *after.RemoteIP != *before.RemoteIP {
		t.Fatalf("记录被意外更新: before=%+v after=%+v", before, after)
	}
}

// TestMobileStatusAdminOnly 手机（非回环来源）不能访问状态接口；
// 回环来源但携带非本机 Host（DNS rebinding）同样被拒。
func TestMobileStatusAdminOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/mobile-status", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")

	req := newRequest(http.MethodGet, "/api/mobile-status", "", loopbackAddr)
	req.Host = "evil.example.com:6680"
	wantError(t, env.do(req), http.StatusForbidden, "invalid_host")
}
