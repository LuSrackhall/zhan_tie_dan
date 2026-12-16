package netbind

import (
	"net"
	"net/http"
	"testing"
)

// freePort 返回一个当前空闲的端口号（先绑定 0 再释放）。
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("listen ephemeral: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatalf("close ephemeral listener: %v", err)
	}
	return port
}

// TestListenDesktopBindsConfiguredPort 验证桌面模式在端口空闲时直接绑定配置端口。
func TestListenDesktopBindsConfiguredPort(t *testing.T) {
	port := freePort(t)
	ln, conflict, err := Listen(port, true, "")
	if err != nil {
		t.Fatalf("Listen(%d, desktop) = %v", port, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if conflict != "" {
		t.Fatalf("conflict = %q, want empty", conflict)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr = %T, want *net.TCPAddr", ln.Addr())
	}
	if addr.Port != port {
		t.Fatalf("effective port = %d, want %d", addr.Port, port)
	}
	if !addr.IP.IsUnspecified() {
		t.Fatalf("desktop listener IP = %v, want wildcard", addr.IP)
	}
}

// TestListenDesktopPortInUse 验证端口被其它程序占用时回落到回环临时端口，
// 并返回 port_in_use。
func TestListenDesktopPortInUse(t *testing.T) {
	blocker, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("blocker listen: %v", err)
	}
	t.Cleanup(func() { _ = blocker.Close() })
	port := blocker.Addr().(*net.TCPAddr).Port

	ln, conflict, err := Listen(port, true, "")
	if err != nil {
		t.Fatalf("Listen(%d, desktop) = %v", port, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if conflict != ConflictPortInUse {
		t.Fatalf("conflict = %q, want %q", conflict, ConflictPortInUse)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr = %T, want *net.TCPAddr", ln.Addr())
	}
	if !addr.IP.IsLoopback() {
		t.Fatalf("fallback listener IP = %v, want loopback", addr.IP)
	}
	if addr.Port == port {
		t.Fatalf("fallback listener reused occupied port %d", port)
	}
}

// TestListenDesktopAlreadyRunning 验证占用者返回本应用签名且数据目录
// 指纹匹配时判定为 already_running。
func TestListenDesktopAlreadyRunning(t *testing.T) {
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(AppSignatureHeader, AppSignatureValue)
		w.Header().Set(DataDirIDHeader, "fingerprint-current")
		w.WriteHeader(http.StatusOK)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	fallback, conflict, err := Listen(port, true, "fingerprint-current")
	if err != nil {
		t.Fatalf("Listen(%d, desktop) = %v", port, err)
	}
	t.Cleanup(func() { _ = fallback.Close() })
	if conflict != ConflictAlreadyRunning {
		t.Fatalf("conflict = %q, want %q", conflict, ConflictAlreadyRunning)
	}
}

// TestListenDesktopDifferentDataDirIsPortInUse 验证签名匹配但数据目录指纹
// 不同（另一套数据的实例占着端口）时按 port_in_use 报，不能误报 already_running。
func TestListenDesktopDifferentDataDirIsPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(AppSignatureHeader, AppSignatureValue)
		w.Header().Set(DataDirIDHeader, "fingerprint-other")
		w.WriteHeader(http.StatusOK)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	fallback, conflict, err := Listen(port, true, "fingerprint-current")
	if err != nil {
		t.Fatalf("Listen(%d, desktop) = %v", port, err)
	}
	t.Cleanup(func() { _ = fallback.Close() })
	if conflict != ConflictPortInUse {
		t.Fatalf("conflict = %q, want %q", conflict, ConflictPortInUse)
	}
}

// TestListenDesktopSignatureWithoutFingerprintIsPortInUse 验证只有签名、
// 没有 X-Data-Dir-ID 指纹的旧服务按 port_in_use 报。
func TestListenDesktopSignatureWithoutFingerprintIsPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(AppSignatureHeader, AppSignatureValue)
		w.WriteHeader(http.StatusOK)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	fallback, conflict, err := Listen(port, true, "fingerprint-current")
	if err != nil {
		t.Fatalf("Listen(%d, desktop) = %v", port, err)
	}
	t.Cleanup(func() { _ = fallback.Close() })
	if conflict != ConflictPortInUse {
		t.Fatalf("conflict = %q, want %q", conflict, ConflictPortInUse)
	}
}

// TestListenHeadlessFallsBack 验证 headless 模式保留 10 端口顺延行为。
func TestListenHeadlessFallsBack(t *testing.T) {
	var blocker net.Listener
	var port int
	for attempt := 0; attempt < 10; attempt++ {
		ln, err := net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			t.Fatalf("blocker listen: %v", err)
		}
		port = ln.Addr().(*net.TCPAddr).Port
		if port < 65535 {
			blocker = ln
			break
		}
		_ = ln.Close()
	}
	if blocker == nil {
		t.Fatal("could not find a blocker port below 65535")
	}
	t.Cleanup(func() { _ = blocker.Close() })

	ln, conflict, err := Listen(port, false, "")
	if err != nil {
		t.Fatalf("Listen(%d, headless) = %v", port, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if conflict != "" {
		t.Fatalf("conflict = %q, want empty", conflict)
	}
	addr := ln.Addr().(*net.TCPAddr)
	if addr.Port != port+1 {
		t.Fatalf("effective port = %d, want %d", addr.Port, port+1)
	}
}

// TestListenRejectsInvalidPort 验证非法配置端口直接报错。
func TestListenRejectsInvalidPort(t *testing.T) {
	for _, port := range []int{0, -1, 70000} {
		if _, _, err := Listen(port, true, ""); err == nil {
			t.Fatalf("Listen(%d) expected error", port)
		}
	}
}

// TestListenExactSuccess 验证 ListenExact 精确绑定 0.0.0.0:<port>。
func TestListenExactSuccess(t *testing.T) {
	port := freePort(t)
	ln, err := ListenExact(port)
	if err != nil {
		t.Fatalf("ListenExact(%d) = %v", port, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if addr := ln.Addr().(*net.TCPAddr); addr.Port != port || !addr.IP.IsUnspecified() {
		t.Fatalf("addr = %v", addr)
	}
}

// TestListenExactNoFallback 验证 ListenExact 失败时返回错误，不回落临时端口。
func TestListenExactNoFallback(t *testing.T) {
	blocker, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blocker.Close() })
	port := blocker.Addr().(*net.TCPAddr).Port
	ln, err := ListenExact(port)
	if err == nil {
		_ = ln.Close()
		t.Fatalf("ListenExact(%d) should fail while blocked", port)
	}
}
