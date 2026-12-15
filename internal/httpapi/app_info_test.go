package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
)

// decodeAppInfo 解析 GET /api/app/info 响应。
func decodeAppInfo(t *testing.T, body []byte) appInfoJSON {
	t.Helper()
	var got appInfoJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode app info body %q: %v", body, err)
	}
	return got
}

// TestAppInfo 验证 GET /api/app/info 回显注入版本与端口运行态，且仅本机可访问。
func TestAppInfo(t *testing.T) {
	original := version.Version
	version.Version = "v0.7.1-test"
	t.Cleanup(func() { version.Version = original })

	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/app/info", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decodeAppInfo(t, rec.Body.Bytes())
	if body.Version != "v0.7.1-test" {
		t.Fatalf("version = %q, want v0.7.1-test", body.Version)
	}
	if body.ConfiguredPort != 6680 || body.EffectivePort != 6680 {
		t.Fatalf("ports = %d/%d, want 6680/6680", body.ConfiguredPort, body.EffectivePort)
	}
	if body.PortSource != "config" {
		t.Fatalf("port_source = %q, want config", body.PortSource)
	}
	if body.PortConflict != "" {
		t.Fatalf("port_conflict = %q, want empty", body.PortConflict)
	}
	if !body.LANAvailable {
		t.Fatal("lan_available = false, want true")
	}
	if body.DataDirBound {
		t.Fatal("data_dir_bound = true, want false for default source")
	}

	// 管理类接口：局域网来源必须拒绝。
	rec = env.do(newRequest(http.MethodGet, "/api/app/info", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

// TestAppInfoPortConflict 验证端口冲突时 lan_available=false 且回显冲突类型。
func TestAppInfoPortConflict(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.ConfiguredPort = 6680
		o.EffectivePort = 49152
		o.PortSource = "config"
		o.PortConflict = "port_in_use"
	})
	rec := env.do(newRequest(http.MethodGet, "/api/app/info", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decodeAppInfo(t, rec.Body.Bytes())
	if body.ConfiguredPort != 6680 || body.EffectivePort != 49152 {
		t.Fatalf("ports = %d/%d, want 6680/49152", body.ConfiguredPort, body.EffectivePort)
	}
	if body.PortConflict != "port_in_use" {
		t.Fatalf("port_conflict = %q, want port_in_use", body.PortConflict)
	}
	if body.LANAvailable {
		t.Fatal("lan_available = true, want false")
	}
}
