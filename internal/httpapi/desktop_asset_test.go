package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestDesktopAssetHandlerPinsLoopback 模拟 Wails 进程内通道：RemoteAddr 被
// 伪造成 192.0.2.1:1234 的管理接口请求，经包装层后应被当作本机请求放行。
// Wails v3 资产通道的 Host 是 wails.localhost（Windows/Android）或
// localhost（macOS/Linux/iOS），这里取跨平台可用的 wails.localhost。
func TestDesktopAssetHandlerPinsLoopback(t *testing.T) {
	env := newTestEnv(t)
	handler := DesktopAssetHandler(env.srv.Handler())

	req := httptest.NewRequest(http.MethodGet, "/api/qrcode.png", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	req.Host = "wails.localhost"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// TestDesktopAssetHandlerDoesNotMutateOriginal 确认包装层克隆请求而不是
// 就地修改资产服务器持有的对象。
func TestDesktopAssetHandlerDoesNotMutateOriginal(t *testing.T) {
	var seen string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.RemoteAddr
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:1234"

	DesktopAssetHandler(inner).ServeHTTP(httptest.NewRecorder(), req)

	if seen != "127.0.0.1:0" {
		t.Fatalf("downstream RemoteAddr = %q, want loopback", seen)
	}
	if req.RemoteAddr != "192.0.2.1:1234" {
		t.Fatalf("original request mutated: RemoteAddr = %q", req.RemoteAddr)
	}
}
