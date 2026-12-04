package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

// fakeAssets 构造与前端构建产物同形的内存 FS：静态路由用例不依赖前端是否
// 已构建（干净 clone 的 embed 树只有 dist/.keep），覆盖 /app/、/m/、
// /assets/ 与 /vendor/ 的 200/404 与 SPA 入口行为。
func fakeAssets() fstest.MapFS {
	return fstest.MapFS{
		"dist/desktop/index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>desktop-entry</title>")},
		"dist/mobile/index.html":  &fstest.MapFile{Data: []byte("<!doctype html><title>mobile-entry</title>")},
		"dist/assets/app.js":      &fstest.MapFile{Data: []byte("console.log('shared');")},
		"dist/vendor/lib.js":      &fstest.MapFile{Data: []byte("/* vendor asset */")},
	}
}

// newStaticTestEnv 构建注入内存产物的测试服务。
func newStaticTestEnv(t *testing.T, assets fstest.MapFS) *testEnv {
	t.Helper()
	return newTestEnv(t, func(o *Options) { o.Assets = assets })
}

// TestStaticEntryServesIndex 覆盖 /app/ 与 /m/ 的 SPA 入口：目录路径返回
// 各自的 index.html。
func TestStaticEntryServesIndex(t *testing.T) {
	env := newStaticTestEnv(t, fakeAssets())
	for _, tc := range []struct{ path, want string }{
		{"/app/", "desktop-entry"},
		{"/m/", "mobile-entry"},
	} {
		rec := env.do(newRequest(http.MethodGet, tc.path, "", loopbackAddr))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200 (body %s)", tc.path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET %s body = %q，期望包含 %q", tc.path, rec.Body.String(), tc.want)
		}
	}
}

// TestStaticEntryRedirects 覆盖 SPA 入口行为：无尾斜杠的入口路径由 ServeMux
// 重定向（301/307/308 视 Go 版本）到带斜杠的目录地址，再由静态处理器返回
// index.html。
func TestStaticEntryRedirects(t *testing.T) {
	env := newStaticTestEnv(t, fakeAssets())
	for _, tc := range []struct{ path, location string }{
		{"/app", "/app/"},
		{"/m", "/m/"},
	} {
		rec := env.do(newRequest(http.MethodGet, tc.path, "", loopbackAddr))
		if rec.Code < 300 || rec.Code >= 400 {
			t.Fatalf("GET %s status = %d, want 3xx redirect", tc.path, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != tc.location {
			t.Fatalf("GET %s Location = %q, want %q", tc.path, loc, tc.location)
		}
	}
}

// TestStaticMissingFilesReturn404 覆盖四个静态前缀下缺失文件的 404。
func TestStaticMissingFilesReturn404(t *testing.T) {
	env := newStaticTestEnv(t, fakeAssets())
	for _, path := range []string{
		"/app/missing.js",
		"/m/missing.js",
		"/assets/missing.js",
		"/vendor/missing.js",
	} {
		rec := env.do(newRequest(http.MethodGet, path, "", loopbackAddr))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404 (body %s)", path, rec.Code, rec.Body.String())
		}
	}
}

// TestStaticSharedAssetsAndVendor 覆盖共享资源前缀：/assets/ 与 /vendor/
// 下的已存在文件返回 200。
func TestStaticSharedAssetsAndVendor(t *testing.T) {
	env := newStaticTestEnv(t, fakeAssets())
	for _, tc := range []struct{ path, want string }{
		{"/assets/app.js", "console.log"},
		{"/vendor/lib.js", "vendor asset"},
	} {
		rec := env.do(newRequest(http.MethodGet, tc.path, "", loopbackAddr))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200 (body %s)", tc.path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET %s body = %q，期望包含 %q", tc.path, rec.Body.String(), tc.want)
		}
	}
}

// TestStaticEntryMissingBuildReturns503 覆盖干净 clone（未构建前端）：
// 入口处理器检测不到 index.html 时返回带构建指引的 503。
func TestStaticEntryMissingBuildReturns503(t *testing.T) {
	env := newStaticTestEnv(t, fstest.MapFS{"dist/.keep": &fstest.MapFile{}})
	rec := env.do(newRequest(http.MethodGet, "/app/", "", loopbackAddr))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "npm run build") {
		t.Fatalf("body = %q，期望包含构建指引", rec.Body.String())
	}
}
