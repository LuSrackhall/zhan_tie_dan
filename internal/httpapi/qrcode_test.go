package httpapi

import (
	"bytes"
	"net"
	"net/http"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/cloudredir"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

// pngMagic 是 PNG 文件头。
var pngMagic = []byte("\x89PNG\r\n\x1a\n")

func TestQRCode(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if got, want := rec.Header().Get("X-Mobile-URL"), "http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("X-Mobile-URL = %q, want %q", got, want)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if got, want := rec.Header().Get("X-Effective-Port"), "6680"; got != want {
		t.Fatalf("X-Effective-Port = %q, want %q", got, want)
	}
	if body := rec.Body.Bytes(); !bytes.HasPrefix(body, pngMagic) {
		t.Fatalf("body is not a PNG (prefix %q)", body[:min(len(body), 8)])
	}
	// 只有一个候选地址时不额外携带候选列表头。
	if got := rec.Header().Get("X-Mobile-URLs"); got != "" {
		t.Fatalf("X-Mobile-URLs = %q, want empty with single candidate", got)
	}
}

func TestQRCodeListsCandidatesForMultiNIC(t *testing.T) {
	// 多网卡机器：二维码用首选地址，X-Mobile-URLs 列出全部候选（首选在前），
	// 桌面页据此提示用户核对网段。
	env := newTestEnv(t, func(o *Options) {
		o.LANIPs = func() ([]net.IP, error) {
			return []net.IP{net.ParseIP("192.168.1.5"), net.ParseIP("10.8.0.2")}, nil
		}
	})
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("X-Mobile-URL"), "http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("X-Mobile-URL = %q, want %q", got, want)
	}
	want := "http://192.168.1.5:6680/m,http://10.8.0.2:6680/m"
	if got := rec.Header().Get("X-Mobile-URLs"); got != want {
		t.Fatalf("X-Mobile-URLs = %q, want %q", got, want)
	}
}

func TestQRCodeNoLAN(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.LANIP = func() (net.IP, error) { return nil, netinfo.ErrNoLAN }
	})
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	wantError(t, rec, http.StatusServiceUnavailable, "lan_unavailable")
}

func TestQRCodeLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

// TestQRCodeLegacyV0712MDNSConfig 锁定向后兼容：v0.7.12 开启过 mDNS 的用户
// 升级后二维码自动回到 IP 地址（http://<lan-ip>:<port>/m），不再用
// zhan-tie-dan.local 主机名。
func TestQRCodeLegacyV0712MDNSConfig(t *testing.T) {
	env := newTestEnv(t, withLegacyV0712MDNSConfig(t))
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("X-Mobile-URL"), "http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("X-Mobile-URL = %q, want %q（升级后应回到 IP 地址）", got, want)
	}
}

// TestQRCodePortConflict 覆盖端口冲突状态：503 port_conflict + 中文 detail，
// 不再生成二维码。
func TestQRCodePortConflict(t *testing.T) {
	for _, tc := range []struct {
		name     string
		conflict string
	}{
		{"端口被其它程序占用", "port_in_use"},
		{"程序已在运行", "already_running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, func(o *Options) {
				o.PortConflict = tc.conflict
			})
			rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
			wantError(t, rec, http.StatusServiceUnavailable, "port_conflict")
			body := decodeError(t, rec)
			if body.Detail == "" {
				t.Fatalf("port_conflict detail 为空，want 中文说明（body %s）", rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Fatalf("Content-Type = %q, want JSON error", ct)
			}
		})
	}
}

// TestQRCodeCloudRedirect 覆盖开启云端跳转二维码：X-Mobile-URL 为固定链接
// https://<worker>/r/<token>，X-Mobile-URLs 首位该 URL 且后面仍列 IP 候选；
// 关闭后与原 IP URL 完全一致。
func TestQRCodeCloudRedirect(t *testing.T) {
	env := newTestEnv(t)
	if err := env.srv.settings.SetCloudRedirectBaseURL("https://ztd.example.com"); err != nil {
		t.Fatalf("SetCloudRedirectBaseURL: %v", err)
	}
	if err := env.srv.settings.SetCloudRedirect(true); err != nil {
		t.Fatalf("SetCloudRedirect(true): %v", err)
	}
	want := cloudredir.URL("https://ztd.example.com", env.srv.settings.CloudToken())
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Mobile-URL"); got != want {
		t.Fatalf("X-Mobile-URL = %q, want %q", got, want)
	}
	if got, wantURLs := rec.Header().Get("X-Mobile-URLs"), want+",http://192.168.1.5:6680/m"; got != wantURLs {
		t.Fatalf("X-Mobile-URLs = %q, want %q", got, wantURLs)
	}

	if err := env.srv.settings.SetCloudRedirect(false); err != nil {
		t.Fatalf("SetCloudRedirect(false): %v", err)
	}
	rec = env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if got := rec.Header().Get("X-Mobile-URL"); got != "http://192.168.1.5:6680/m" {
		t.Fatalf("关闭后 X-Mobile-URL = %q, want 原 IP URL", got)
	}
	if got := rec.Header().Get("X-Mobile-URLs"); got != "" {
		t.Fatalf("关闭后 X-Mobile-URLs = %q, want empty", got)
	}
}

// TestQRCodeCloudRedirectNoLAN 覆盖云端跳转开启时无 LAN IP 仍返回 200
// （二维码内容仍是固定云端链接，不因本机无局域网地址而失败）。
func TestQRCodeCloudRedirectNoLAN(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.LANIP = func() (net.IP, error) { return nil, netinfo.ErrNoLAN }
		o.LANIPs = func() ([]net.IP, error) { return nil, netinfo.ErrNoLAN }
	})
	if err := env.srv.settings.SetCloudRedirectBaseURL("https://ztd.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := env.srv.settings.SetCloudRedirect(true); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Mobile-URL"); got != cloudredir.URL("https://ztd.example.com", env.srv.settings.CloudToken()) {
		t.Fatalf("X-Mobile-URL = %q", got)
	}
}
