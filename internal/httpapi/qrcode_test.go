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
	if body := rec.Body.Bytes(); !bytes.HasPrefix(body, pngMagic) {
		t.Fatalf("body is not a PNG (prefix %q)", body[:min(len(body), 8)])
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
