package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
)

// newJSONPut 构造管理类 PUT 请求（JSON 请求体 + application/json 类型）。
func newJSONPut(target, body, remote string) *http.Request {
	req := newRequest(http.MethodPut, target, body, remote)
	req.Header.Set("Content-Type", "application/json")
	return req
}

// decodePrintStyle 解析打印样式响应体。
func decodePrintStyle(t *testing.T, body []byte) printStyleJSON {
	t.Helper()
	var got printStyleJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode print style body %q: %v", body, err)
	}
	return got
}

// TestPrintStyleSwitchAffectsPDF 覆盖打印样式的读取、切换与生效链路：
// 默认绿印；PUT 切换为白底黑框后，后续 PDF 渲染立即使用新样式，且设置
// 写回 config.json。
func TestPrintStyleSwitchAffectsPDF(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/print-style"

	// 默认绿印。
	rec := env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodePrintStyle(t, rec.Body.Bytes()).Style; got != config.PrintStyleGreen {
		t.Fatalf("default style = %q, want %q", got, config.PrintStyleGreen)
	}

	created := env.createSlip("事项", "甲", "desktop", loopbackAddr)
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.style != pdfgen.StyleGreenA4 {
		t.Fatalf("renderer style = %q, want %q", env.pdf.style, pdfgen.StyleGreenA4)
	}

	// 切换白底黑框。
	rec = env.do(newJSONPut(target, `{"style":"classic-a4"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodePrintStyle(t, rec.Body.Bytes()).Style; got != config.PrintStyleClassic {
		t.Fatalf("PUT style = %q, want %q", got, config.PrintStyleClassic)
	}
	rec = env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if got := decodePrintStyle(t, rec.Body.Bytes()).Style; got != config.PrintStyleClassic {
		t.Fatalf("GET after PUT style = %q, want %q", got, config.PrintStyleClassic)
	}

	// 新的 PDF 渲染立即使用新样式。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.style != pdfgen.StyleClassicA4 {
		t.Fatalf("renderer style after switch = %q, want %q", env.pdf.style, pdfgen.StyleClassicA4)
	}

	// 设置已写回 config.json。
	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	var doc struct {
		Print struct {
			Style string `json:"style"`
		} `json:"print"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config file is not valid JSON: %v\n%s", err, data)
	}
	if doc.Print.Style != config.PrintStyleClassic {
		t.Fatalf("persisted style = %q, want %q", doc.Print.Style, config.PrintStyleClassic)
	}
}

// TestPrintStyleSettingSurvivesReload 确认写回的样式能被启动流程重新读回
// （桌面端重启后设置保持）。
func TestPrintStyleSettingSurvivesReload(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/print-style", `{"style":"classic-a4"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	t.Setenv("ZTD_DATA_DIR", filepath.Dir(env.configPath))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if cfg.Print.Style != config.PrintStyleClassic {
		t.Fatalf("reloaded style = %q, want %q", cfg.Print.Style, config.PrintStyleClassic)
	}
}

// TestPrintStyleRejectsInvalidInput 覆盖非法输入：未知样式 400 invalid_style、
// 坏 JSON 400 invalid_json、非 JSON 类型 415。
func TestPrintStyleRejectsInvalidInput(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/print-style"

	wantError(t, env.do(newJSONPut(target, `{"style":"fancy"}`, loopbackAddr)),
		http.StatusBadRequest, "invalid_style")
	wantError(t, env.do(newJSONPut(target, `{`, loopbackAddr)),
		http.StatusBadRequest, "invalid_json")

	req := newRequest(http.MethodPut, target, `{"style":"classic-a4"}`, loopbackAddr)
	req.Header.Set("Content-Type", "text/plain")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")

	// 非法尝试后样式保持不变。
	rec := env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if got := decodePrintStyle(t, rec.Body.Bytes()).Style; got != config.PrintStyleGreen {
		t.Fatalf("style after invalid input = %q, want %q", got, config.PrintStyleGreen)
	}
}

// TestPrintStyleAdminOnly 覆盖管理守卫：局域网来源 403 loopback_required，
// 恶意 Host（DNS rebinding）403 invalid_host。
func TestPrintStyleAdminOnly(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/print-style"

	wantError(t, env.do(newRequest(http.MethodGet, target, "", lanAddr)),
		http.StatusForbidden, "loopback_required")
	wantError(t, env.do(newJSONPut(target, `{"style":"classic-a4"}`, lanAddr)),
		http.StatusForbidden, "loopback_required")

	req := newJSONPut(target, `{"style":"classic-a4"}`, loopbackAddr)
	req.Host = "evil.example.com:6680"
	wantError(t, env.do(req), http.StatusForbidden, "invalid_host")

	// 拒绝后样式不变。
	rec := env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if got := decodePrintStyle(t, rec.Body.Bytes()).Style; got != config.PrintStyleGreen {
		t.Fatalf("style changed despite guard: %q", got)
	}
}

// TestPrintStylePersistFailure 覆盖写回失败：返回 500 settings_save_failed，
// 内存设置保持不变。
func TestPrintStylePersistFailure(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		// 未配置配置文件路径 → 写回必然失败。
		o.Settings = config.NewSettings(config.Config{Print: config.Print{Style: config.PrintStyleGreen}})
	})
	wantError(t, env.do(newJSONPut("/api/settings/print-style", `{"style":"classic-a4"}`, loopbackAddr)),
		http.StatusInternalServerError, "settings_save_failed")
	if got := env.srv.settings.PrintStyle(); got != config.PrintStyleGreen {
		t.Fatalf("style changed despite persist failure: %q", got)
	}
}
