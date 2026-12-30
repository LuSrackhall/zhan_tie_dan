package httpapi

import (
	"bytes"
	"net"
	"net/http"
	"testing"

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

// mdnsActive 返回 mDNS 广播运行中的状态替身。
func mdnsActive() (bool, string) { return true, "" }

// mdnsInactive 返回 mDNS 广播启动失败的状态替身。
func mdnsInactive(reason string) func() (bool, string) {
	return func() (bool, string) { return false, reason }
}

func TestQRCodeMDNSEnabled(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.MDNSStatus = mdnsActive })
	if err := env.srv.settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("X-Mobile-URL"), "http://zhan-tie-dan.local:6680/m"; got != want {
		t.Fatalf("X-Mobile-URL = %q, want %q", got, want)
	}
	if got, want := rec.Header().Get("X-Mobile-URLs"), "http://zhan-tie-dan.local:6680/m,http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("X-Mobile-URLs = %q, want %q", got, want)
	}
}

func TestQRCodeMDNSMultiNIC(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.MDNSStatus = mdnsActive
		o.LANIPs = func() ([]net.IP, error) {
			return []net.IP{net.ParseIP("192.168.1.5"), net.ParseIP("10.8.0.2")}, nil
		}
	})
	if err := env.srv.settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("X-Mobile-URL"), "http://zhan-tie-dan.local:6680/m"; got != want {
		t.Fatalf("X-Mobile-URL = %q, want %q", got, want)
	}
	want := "http://zhan-tie-dan.local:6680/m,http://192.168.1.5:6680/m,http://10.8.0.2:6680/m"
	if got := rec.Header().Get("X-Mobile-URLs"); got != want {
		t.Fatalf("X-Mobile-URLs = %q, want %q", got, want)
	}
}

func TestQRCodeMDNSNoLAN(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.MDNSStatus = mdnsActive
		o.LANIPs = func() ([]net.IP, error) { return nil, netinfo.ErrNoLAN }
	})
	if err := env.srv.settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	wantError(t, rec, http.StatusServiceUnavailable, "lan_unavailable")
}

// TestQRCodeMDNSInactiveFallsBackToIP 覆盖 F-3：mdns 已开启但广播未运行
// （如 Start 失败）时不静默给 hostname URL，而是回退 IP 地址二维码。
func TestQRCodeMDNSInactiveFallsBackToIP(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.MDNSStatus = mdnsInactive("mDNS 广播启动失败：bind udp4 0.0.0.0:5353: address already in use")
	})
	if err := env.srv.settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Header().Get("X-Mobile-URL"), "http://192.168.1.5:6680/m"; got != want {
		t.Fatalf("广播未运行时 X-Mobile-URL = %q, want 回退 %q", got, want)
	}
	if got := rec.Header().Get("X-Mobile-URLs"); got != "" {
		t.Fatalf("单候选回退不应携带 X-Mobile-URLs，实际 %q", got)
	}
}

// TestQRCodeMDNSInactiveNoLAN 覆盖广播未运行且无 LAN IP 时仍返回 lan_unavailable。
func TestQRCodeMDNSInactiveNoLAN(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.MDNSStatus = mdnsInactive("mDNS 广播启动失败：未找到局域网 IPv4 地址")
		o.LANIP = func() (net.IP, error) { return nil, netinfo.ErrNoLAN }
	})
	if err := env.srv.settings.SetMDNS(true); err != nil {
		t.Fatal(err)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", loopbackAddr))
	wantError(t, rec, http.StatusServiceUnavailable, "lan_unavailable")
}

func TestQRCodeLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/qrcode.png", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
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
