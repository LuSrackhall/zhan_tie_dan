package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// marginsOf 在模板数组里按 ID 找模板 JSON。
func marginsOf(t *testing.T, templates []templateJSON, id string) templateJSON {
	t.Helper()
	for _, tmpl := range templates {
		if tmpl.ID == id {
			return tmpl
		}
	}
	t.Fatalf("templates 缺少 %s：%+v", id, templates)
	return templateJSON{}
}

// TestTemplateSettingsMarginsDefaults GET /api/settings/template 的每个模板带
// margins（= default_margins = 默认值）与顶层 margin_limits。
func TestTemplateSettingsMarginsDefaults(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings status = %d: %s", rec.Code, rec.Body.String())
	}
	setting := decodeTemplateSetting(t, rec.Body.Bytes())
	if len(setting.Templates) != len(template.All()) {
		t.Fatalf("templates 数 = %d，期望 %d", len(setting.Templates), len(template.All()))
	}
	for _, tmpl := range setting.Templates {
		want := template.DefaultMargins(tmpl.ID)
		if tmpl.Margins != want || tmpl.DefaultMargins != want {
			t.Errorf("%s margins=%+v default_margins=%+v，期望 %+v", tmpl.ID, tmpl.Margins, tmpl.DefaultMargins, want)
		}
	}
	if got := marginsOf(t, setting.Templates, template.SimpleA4HW).Margins; got != (template.Margins{Left: 12, Right: 12, Top: 30, Bottom: 26}) {
		t.Errorf("simple-a4-hw 默认边距 = %+v", got)
	}
	if got := marginsOf(t, setting.Templates, template.StandardA4HW).Margins; got != (template.Margins{Left: 12, Right: 12, Top: 36, Bottom: 26}) {
		t.Errorf("standard-a4-hw 默认边距 = %+v", got)
	}

	if len(setting.MarginLimits) != 2 {
		t.Fatalf("margin_limits = %+v，期望 simple/standard 两项", setting.MarginLimits)
	}
	simple := setting.MarginLimits["simple"]
	if simple.Min != (template.Margins{Left: 0, Right: 0, Top: 22, Bottom: 12}) ||
		simple.Max != (template.Margins{Left: 60, Right: 60, Top: 120, Bottom: 120}) ||
		simple.MinFormWidth != 200 || simple.MinFormHeight != 60 {
		t.Errorf("margin_limits.simple = %+v", simple)
	}
	standard := setting.MarginLimits["standard"]
	if standard.Min != (template.Margins{Left: 0, Right: 0, Top: 30, Bottom: 12}) ||
		standard.Max != (template.Margins{Left: 50, Right: 50, Top: 120, Bottom: 120}) ||
		standard.MinFormWidth != 220 || standard.MinFormHeight != 60 {
		t.Errorf("margin_limits.standard = %+v", standard)
	}
}

// TestSetTemplateMargins 合法保存：200 返回该模板 JSON、GET 生效、写入
// config.json 的 print.margins；等于默认时删除该条；每模板独立。
func TestSetTemplateMargins(t *testing.T) {
	env := newTestEnv(t)
	custom := `{"template":"simple-a4-hw","margins":{"left":20,"right":16,"top":34,"bottom":30}}`
	rec := env.do(newJSONPut("/api/settings/template-margins", custom, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT margins status = %d: %s", rec.Code, rec.Body.String())
	}
	got := decodeTemplate(t, rec.Body.Bytes())
	wantMargins := template.Margins{Left: 20, Right: 16, Top: 34, Bottom: 30}
	if got.ID != template.SimpleA4HW || got.Margins != wantMargins {
		t.Fatalf("PUT 响应 = %+v，期望 margins=%+v", got, wantMargins)
	}
	if got.DefaultMargins != template.DefaultMargins(template.SimpleA4HW) {
		t.Errorf("default_margins = %+v", got.DefaultMargins)
	}
	if len(got.Fields) == 0 {
		t.Errorf("响应的 fields 为空")
	}

	// GET 生效，且其它模板不受影响。
	rec = env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	setting := decodeTemplateSetting(t, rec.Body.Bytes())
	if m := marginsOf(t, setting.Templates, template.SimpleA4HW).Margins; m != wantMargins {
		t.Errorf("GET simple-a4-hw margins = %+v，期望 %+v", m, wantMargins)
	}
	if m := marginsOf(t, setting.Templates, template.SimpleA4RB).Margins; m != template.DefaultMargins(template.SimpleA4RB) {
		t.Errorf("同版式另一模板不应受影响：%+v", m)
	}
	if m := marginsOf(t, setting.Templates, template.StandardA4HW).Margins; m != template.DefaultMargins(template.StandardA4HW) {
		t.Errorf("标准版不应受影响：%+v", m)
	}

	// config.json 写入 print.margins.simple-a4-hw。
	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config 非法 JSON: %v\n%s", err, data)
	}
	printDoc, _ := doc["print"].(map[string]any)
	marginsDoc, _ := printDoc["margins"].(map[string]any)
	entry, _ := marginsDoc[template.SimpleA4HW].(map[string]any)
	wantDoc := map[string]any{"left": float64(20), "right": float64(16), "top": float64(34), "bottom": float64(30)}
	if entry["left"] != wantDoc["left"] || entry["right"] != wantDoc["right"] || entry["top"] != wantDoc["top"] || entry["bottom"] != wantDoc["bottom"] {
		t.Errorf("print.margins.%s = %v，期望 %v", template.SimpleA4HW, entry, wantDoc)
	}
	if _, exists := marginsDoc[template.StandardA4HW]; exists {
		t.Errorf("未改的模板不应写入 print.margins：%v", marginsDoc)
	}

	// 保存其它设置（如标签覆盖）不会丢掉 print.margins。
	rec = env.do(newJSONPut("/api/settings/template-labels", `{"template":"simple-a4-rb","labels":{"handler":"报销人"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels status = %d: %s", rec.Code, rec.Body.String())
	}
	data, _ = os.ReadFile(env.configPath)
	if !strings.Contains(string(data), `"margins"`) {
		t.Errorf("保存标签覆盖后 print.margins 丢失：%s", data)
	}

	// 保存默认值：该条被删除。
	rec = env.do(newJSONPut("/api/settings/template-margins", `{"template":"simple-a4-hw","margins":{"left":12,"right":12,"top":30,"bottom":26}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT default margins status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeTemplate(t, rec.Body.Bytes()); got.Margins != template.DefaultMargins(template.SimpleA4HW) {
		t.Errorf("恢复默认后 margins = %+v", got.Margins)
	}
	data, _ = os.ReadFile(env.configPath)
	doc = nil
	_ = json.Unmarshal(data, &doc)
	printDoc, _ = doc["print"].(map[string]any)
	if _, exists := printDoc["margins"]; exists {
		t.Errorf("恢复默认后 print.margins 应删除：%v", printDoc["margins"])
	}
}

// TestSetTemplateMarginsErrors 越界/组合超限 → 400 invalid_margins（中文原因）；
// 未知模板 → 400 invalid_template；JSON 防护照旧；管理守卫拒绝局域网。
func TestSetTemplateMarginsErrors(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name    string
		body    string
		wantSub string
	}{
		{"上边距过小", `{"template":"simple-a4-hw","margins":{"left":12,"right":12,"top":10,"bottom":26}}`, "上边距"},
		{"左右组合超限", `{"template":"simple-a4-hw","margins":{"left":60,"right":60,"top":30,"bottom":26}}`, "97"},
		{"上下组合超限", `{"template":"standard-a4-hw","margins":{"left":12,"right":12,"top":80,"bottom":80}}`, "150"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := env.do(newJSONPut("/api/settings/template-margins", c.body, loopbackAddr))
			wantError(t, rec, http.StatusBadRequest, "invalid_margins")
			body := decodeError(t, rec)
			if !strings.Contains(body.Detail, c.wantSub) {
				t.Errorf("detail = %q，期望包含 %q", body.Detail, c.wantSub)
			}
		})
	}

	rec := env.do(newJSONPut("/api/settings/template-margins", `{"template":"no-such-template","margins":{"left":12,"right":12,"top":30,"bottom":26}}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_template")

	req := newRequest(http.MethodPut, "/api/settings/template-margins", `{"template":"simple-a4-hw","margins":{"left":12,"right":12,"top":30,"bottom":26}}`, loopbackAddr)
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")
	rec = env.do(newJSONPut("/api/settings/template-margins", `{`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_json")

	// 管理类接口：局域网来源拒绝。
	rec = env.do(newJSONPut("/api/settings/template-margins", `{"template":"simple-a4-hw","margins":{"left":12,"right":12,"top":30,"bottom":26}}`, lanAddr))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("局域网访问 status = %d，期望 403", rec.Code)
	}

	// 失败请求没有写出 print.margins。
	data, err := os.ReadFile(env.configPath)
	if err == nil && strings.Contains(string(data), `"margins"`) {
		t.Errorf("非法保存写出了 print.margins：%s", data)
	}
}

// TestTemplateMarginsAffectPDF 改边距后 PDF 渲染按新边距；其它模板仍用默认；
// 恢复默认后回到默认。
func TestTemplateMarginsAffectPDF(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)

	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PDF status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.pdf.last.Margins; got != template.DefaultMargins(template.SimpleA4HW) {
		t.Fatalf("默认渲染边距 = %+v，期望默认值", got)
	}

	custom := template.Margins{Left: 20, Right: 16, Top: 34, Bottom: 30}
	rec = env.do(newJSONPut("/api/settings/template-margins", `{"template":"simple-a4-hw","margins":{"left":20,"right":16,"top":34,"bottom":30}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT margins status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PDF status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.pdf.last.Margins; got != custom {
		t.Fatalf("改边距后渲染边距 = %+v，期望 %+v", got, custom)
	}

	// 同版式不同模板仍用默认边距。
	rb := env.createSlipBody(`{"template_id":"simple-a4-rb","summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":123456,"attachments":2}`, loopbackAddr)
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+rb.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PDF status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.pdf.last.Margins; got != template.DefaultMargins(template.SimpleA4RB) {
		t.Fatalf("simple-a4-rb 渲染边距 = %+v，期望默认值", got)
	}
}
