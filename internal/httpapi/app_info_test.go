package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
)

// TestAppInfo 验证 GET /api/app/info 回显注入版本，且仅本机可访问。
func TestAppInfo(t *testing.T) {
	original := version.Version
	version.Version = "v0.7.1-test"
	t.Cleanup(func() { version.Version = original })

	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/app/info", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Version != "v0.7.1-test" {
		t.Fatalf("version = %q, want v0.7.1-test", body.Version)
	}

	// 管理类接口：局域网来源必须拒绝。
	rec = env.do(newRequest(http.MethodGet, "/api/app/info", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}
