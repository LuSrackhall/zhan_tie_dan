package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// newJSONPut 构造管理类 PUT 请求（JSON 请求体 + application/json 类型）。
func newJSONPut(target, body, remote string) *http.Request {
	req := newRequest(http.MethodPut, target, body, remote)
	req.Header.Set("Content-Type", "application/json")
	return req
}

// decodeTemplateSetting 解析 GET/PUT /api/settings/template 的响应体。
func decodeTemplateSetting(t *testing.T, body []byte) templateSettingJSON {
	t.Helper()
	var got templateSettingJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode template setting body %q: %v", body, err)
	}
	return got
}

// decodeTemplate 解析 PUT /api/settings/template-labels 的响应体。
func decodeTemplate(t *testing.T, body []byte) templateJSON {
	t.Helper()
	var got templateJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode template body %q: %v", body, err)
	}
	return got
}

// decodeCurrentTemplate 解析 GET /api/template/current 的响应体。
func decodeCurrentTemplate(t *testing.T, body []byte) currentTemplateJSON {
	t.Helper()
	var got currentTemplateJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode current template body %q: %v", body, err)
	}
	return got
}

// fieldByKey 在字段数组里按 key 找字段。
func fieldByKey(t *testing.T, fields []fieldJSON, key string) fieldJSON {
	t.Helper()
	for _, f := range fields {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("字段数组缺少 %s：%+v", key, fields)
	return fieldJSON{}
}

// assertSummaryLimits 确认响应下发的摘要长度上下限等于服务端常量
// （slip.SummaryMinRunes / slip.SummaryMaxRunes）。两端表单只认这两个值，
// 前端不自带常量，所以这里与建单校验对照的是同一份定义。
func assertSummaryLimits(t *testing.T, min, max int) {
	t.Helper()
	if min != slip.SummaryMinRunes || max != slip.SummaryMaxRunes {
		t.Fatalf("摘要长度上下限 = %d/%d，期望 %d/%d", min, max, slip.SummaryMinRunes, slip.SummaryMaxRunes)
	}
}

// assertNameLimit 确认响应下发的姓名类字段长度上限等于服务端常量
// （slip.NameMaxRunes）。两端表单只认这个值，前端不自带常量。
func assertNameLimit(t *testing.T, name int) {
	t.Helper()
	if name != slip.NameMaxRunes {
		t.Fatalf("姓名类字段长度上限 = %d，期望 %d", name, slip.NameMaxRunes)
	}
}

// TestSummaryLimitsPublished 覆盖摘要长度上下限的单一来源：桌面端读的
// GET /api/settings/template 与手机端读的 GET /api/template/current 下发同一组值，
// 且接口下发的上限就是建单校验的上限（120 通过、121 拒绝）。
func TestSummaryLimitsPublished(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings/template status = %d, body = %s", rec.Code, rec.Body.String())
	}
	setting := decodeTemplateSetting(t, rec.Body.Bytes())
	assertSummaryLimits(t, setting.SummaryMinRunes, setting.SummaryMaxRunes)
	assertNameLimit(t, setting.NameMaxRunes)

	// 手机端从局域网访问当前模板接口，拿到的上下限相同。
	rec = env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET template/current status = %d, body = %s", rec.Code, rec.Body.String())
	}
	current := decodeCurrentTemplate(t, rec.Body.Bytes())
	assertSummaryLimits(t, current.SummaryMinRunes, current.SummaryMaxRunes)
	assertNameLimit(t, current.NameMaxRunes)

	// 切换模板不改变上下限（它们来自 slip 包，与模板无关）；PUT 响应同样下发。
	if rec := env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("PUT settings/template status = %d", rec.Code)
	} else {
		put := decodeTemplateSetting(t, rec.Body.Bytes())
		assertSummaryLimits(t, put.SummaryMinRunes, put.SummaryMaxRunes)
		assertNameLimit(t, put.NameMaxRunes)
	}
	rec = env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr))
	assertSummaryLimits(t, decodeCurrentTemplate(t, rec.Body.Bytes()).SummaryMinRunes,
		decodeCurrentTemplate(t, rec.Body.Bytes()).SummaryMaxRunes)
	assertNameLimit(t, decodeCurrentTemplate(t, rec.Body.Bytes()).NameMaxRunes)

	// 接口下发的上限与建单校验是同一份：下发值个数的摘要通过，多一个字被拒。
	const prefix = `{"handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{},"summary":"`
	if rec := env.postSlip(prefix+strings.Repeat("摘", current.SummaryMaxRunes)+`"}`, lanAddr); rec.Code != http.StatusCreated {
		t.Fatalf("%d 个字应通过：status = %d, body = %s", current.SummaryMaxRunes, rec.Code, rec.Body.String())
	}
	wantError(t, env.postSlip(prefix+strings.Repeat("摘", current.SummaryMaxRunes+1)+`"}`, lanAddr),
		http.StatusBadRequest, "field_too_long")
}

// TestNameLimitPublished 覆盖姓名类字段上限的单一来源：两个模板接口下发同一个
// slip.NameMaxRunes，且它就是建单校验的上限——经办人与模板专有字段（证明人）
// 各在边界两侧取值。响应体按原始 JSON 读，确认字段名是 name_max_runes。
func TestNameLimitPublished(t *testing.T) {
	env := newTestEnv(t)

	assertPublished := func(label string, body []byte) int {
		t.Helper()
		var raw struct {
			NameMaxRunes *int `json:"name_max_runes"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatalf("%s：解析响应 %q: %v", label, body, err)
		}
		if raw.NameMaxRunes == nil {
			t.Fatalf("%s：响应缺少 name_max_runes：%s", label, body)
		}
		assertNameLimit(t, *raw.NameMaxRunes)
		return *raw.NameMaxRunes
	}

	rec := env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings/template status = %d, body = %s", rec.Code, rec.Body.String())
	}
	settingMax := assertPublished("GET /api/settings/template", rec.Body.Bytes())

	rec = env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET template/current status = %d, body = %s", rec.Code, rec.Body.String())
	}
	currentMax := assertPublished("GET /api/template/current", rec.Body.Bytes())
	if settingMax != currentMax {
		t.Fatalf("两个接口下发的姓名上限不同：settings=%d current=%d", settingMax, currentMax)
	}

	// 下发值就是建单校验的上限：经办人 name_max_runes 字通过、多一个字被拒。
	const prefix = `{"summary":"购买办公用品","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"},"handler":"`
	if rec := env.postSlip(prefix+strings.Repeat("张", currentMax)+`"}`, lanAddr); rec.Code != http.StatusCreated {
		t.Fatalf("经办人 %d 个字应通过：status = %d, body = %s", currentMax, rec.Code, rec.Body.String())
	}
	wantError(t, env.postSlip(prefix+strings.Repeat("张", currentMax+1)+`"}`, lanAddr),
		http.StatusBadRequest, "field_too_long")

	// 模板专有字段（证明人）同一份上限。
	const witnessPrefix = `{"summary":"购买办公用品","source":"desktop","amount_cents":100,"attachments":2,"handler":"张三","extra":{"witness":"`
	if rec := env.postSlip(witnessPrefix+strings.Repeat("王", currentMax)+`"}}`, lanAddr); rec.Code != http.StatusCreated {
		t.Fatalf("证明人 %d 个字应通过：status = %d, body = %s", currentMax, rec.Code, rec.Body.String())
	}
	wantError(t, env.postSlip(witnessPrefix+strings.Repeat("王", currentMax+1)+`"}}`, lanAddr),
		http.StatusBadRequest, "field_too_long")
}

// TestTemplateSwitchAffectsNewSlips 覆盖当前模板的读取、切换与生效链路：
// 默认 simple-a4-hw；PUT 切换为 standard-a4-rb 后，新建的单子立即使用新模板，
// 且设置写回 config.json。
func TestTemplateSwitchAffectsNewSlips(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/template"

	// 默认 simple-a4-hw，templates 列出全部内置模板及字段。
	rec := env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeTemplateSetting(t, rec.Body.Bytes())
	if got.Template != config.TemplateSimpleHW {
		t.Fatalf("default template = %q, want %q", got.Template, config.TemplateSimpleHW)
	}
	if got.Color != config.DefaultPrintColor {
		t.Fatalf("default color = %q, want %q", got.Color, config.DefaultPrintColor)
	}
	wantIDs := []string{template.SimpleA4HW, template.SimpleA4RB, template.StandardA4HW, template.StandardA4RB, template.SimpleA4HWPayee, template.SimpleA4RBPayee, template.StandardA4HWPayee, template.StandardA4RBPayee}
	if len(got.Templates) != len(wantIDs) {
		t.Fatalf("templates = %+v，期望 %d 个内置模板", got.Templates, len(wantIDs))
	}
	for i, id := range wantIDs {
		if got.Templates[i].ID != id {
			t.Fatalf("templates[%d] = %q，期望 %q", i, got.Templates[i].ID, id)
		}
	}
	wantFieldCounts := []int{6, 5, 6, 5, 7, 6, 7, 6}
	for i, want := range wantFieldCounts {
		if len(got.Templates[i].Fields) != want {
			t.Fatalf("%s 字段数量 = %d，期望 %d", wantIDs[i], len(got.Templates[i].Fields), want)
		}
	}
	if f := fieldByKey(t, got.Templates[3].Fields, template.FieldAttachments); f.Unit != "页" || f.Label != "单据及附件共" {
		t.Fatalf("standard-a4-rb attachments = %+v", f)
	}

	// 切换。
	rec = env.do(newJSONPut(target, `{"template":"standard-a4-rb"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeTemplateSetting(t, rec.Body.Bytes()).Template; got != config.TemplateStandardRB {
		t.Fatalf("PUT template = %q, want %q", got, config.TemplateStandardRB)
	}
	rec = env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if got := decodeTemplateSetting(t, rec.Body.Bytes()).Template; got != config.TemplateStandardRB {
		t.Fatalf("GET after PUT template = %q, want %q", got, config.TemplateStandardRB)
	}

	// 之后新建的单子使用新模板（standard-a4-rb 没有 witness）。
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if created.TemplateID != template.StandardA4RB {
		t.Fatalf("新单模板 = %q，期望 %q", created.TemplateID, template.StandardA4RB)
	}
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.last.TemplateID != template.StandardA4RB {
		t.Fatalf("renderer template = %q, want %q", env.pdf.last.TemplateID, template.StandardA4RB)
	}

	// 设置已写回 config.json。
	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	var doc struct {
		Print struct {
			Template string `json:"template"`
			Style    string `json:"style"`
		} `json:"print"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config file is not valid JSON: %v\n%s", err, data)
	}
	if doc.Print.Template != config.TemplateStandardRB {
		t.Fatalf("persisted template = %q, want %q", doc.Print.Template, config.TemplateStandardRB)
	}
}

// TestTemplateSettingSurvivesReload 确认写回的模板能被启动流程重新读回
// （桌面端重启后设置保持）。
func TestTemplateSettingSurvivesReload(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	t.Setenv("ZTD_DATA_DIR", filepath.Dir(env.configPath))
	t.Setenv("ZTD_HTTP_PORT", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if cfg.Print.Template != config.TemplateStandardRB {
		t.Fatalf("reloaded template = %q, want %q", cfg.Print.Template, config.TemplateStandardRB)
	}
}

// TestTemplateSettingRejectsInvalidInput 覆盖非法输入：未知模板 400
// invalid_template、坏 JSON 400 invalid_json、非 JSON 类型 415。
func TestTemplateSettingRejectsInvalidInput(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/template"

	for _, id := range []string{"fancy", "green-a4", "classic-a4", ""} {
		wantError(t, env.do(newJSONPut(target, `{"template":"`+id+`"}`, loopbackAddr)),
			http.StatusBadRequest, "invalid_template")
	}
	wantError(t, env.do(newJSONPut(target, `{`, loopbackAddr)),
		http.StatusBadRequest, "invalid_json")

	req := newRequest(http.MethodPut, target, `{"template":"standard-a4-rb"}`, loopbackAddr)
	req.Header.Set("Content-Type", "text/plain")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")

	// 非法尝试后当前模板保持不变。
	rec := env.do(newRequest(http.MethodGet, target, "", loopbackAddr))
	if got := decodeTemplateSetting(t, rec.Body.Bytes()).Template; got != config.TemplateSimpleHW {
		t.Fatalf("template after invalid input = %q, want %q", got, config.TemplateSimpleHW)
	}
}

// TestTemplateSettingsAdminOnly 覆盖管理守卫：三个设置端点对局域网来源
// 403 loopback_required，恶意 Host（DNS rebinding）403 invalid_host。
func TestTemplateSettingsAdminOnly(t *testing.T) {
	env := newTestEnv(t)
	const (
		templateTarget = "/api/settings/template"
		labelsTarget   = "/api/settings/template-labels"
		colorTarget    = "/api/settings/print-color"
	)

	for name, req := range map[string]*http.Request{
		"GET template":    newRequest(http.MethodGet, templateTarget, "", lanAddr),
		"PUT template":    newJSONPut(templateTarget, `{"template":"standard-a4-rb"}`, lanAddr),
		"PUT labels":      newJSONPut(labelsTarget, `{"template":"simple-a4-hw","labels":{"handler":"报销人"}}`, lanAddr),
		"PUT print-color": newJSONPut(colorTarget, `{"color":"#8A5A2B"}`, lanAddr),
	} {
		t.Run(name, func(t *testing.T) {
			wantError(t, env.do(req), http.StatusForbidden, "loopback_required")
		})
	}

	for name, req := range map[string]*http.Request{
		"GET template":    newRequest(http.MethodGet, templateTarget, "", loopbackAddr),
		"PUT template":    newJSONPut(templateTarget, `{"template":"standard-a4-rb"}`, loopbackAddr),
		"PUT labels":      newJSONPut(labelsTarget, `{"template":"simple-a4-hw","labels":{"handler":"报销人"}}`, loopbackAddr),
		"PUT print-color": newJSONPut(colorTarget, `{"color":"#8A5A2B"}`, loopbackAddr),
	} {
		t.Run("恶意 Host "+name, func(t *testing.T) {
			req.Host = "evil.example.com:6680"
			wantError(t, env.do(req), http.StatusForbidden, "invalid_host")
		})
	}

	// 拒绝后设置不变。
	rec := env.do(newRequest(http.MethodGet, templateTarget, "", loopbackAddr))
	got := decodeTemplateSetting(t, rec.Body.Bytes())
	if got.Template != config.TemplateSimpleHW {
		t.Fatalf("template changed despite guard: %q", got.Template)
	}
	if f := fieldByKey(t, got.Templates[0].Fields, template.FieldHandler); f.Label != "经办人" {
		t.Fatalf("label changed despite guard: %q", f.Label)
	}
}

// TestTemplateSettingPersistFailure 覆盖写回失败：返回 500
// settings_save_failed，内存设置保持不变。
func TestTemplateSettingPersistFailure(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		// 未配置配置文件路径 → 写回必然失败。
		o.Settings = config.NewSettings(config.Config{Print: config.Print{Template: config.TemplateSimpleHW}})
	})
	wantError(t, env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr)),
		http.StatusInternalServerError, "settings_save_failed")
	if got := env.srv.settings.Template(); got != config.TemplateSimpleHW {
		t.Fatalf("template changed despite persist failure: %q", got)
	}
}

// TestTemplateLabelsSetting 覆盖标签覆盖的保存与生效：整体替换覆盖表；
// 设置接口、当前模板接口、单据响应与 PDF 渲染器同步看到新标签。
func TestTemplateLabelsSetting(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/template-labels"

	rec := env.do(newJSONPut(target, `{"template":"simple-a4-hw","labels":{"handler":"报销人","witness":"核证人"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeTemplate(t, rec.Body.Bytes())
	if got.ID != template.SimpleA4HW {
		t.Fatalf("PUT labels 响应模板 = %q", got.ID)
	}
	if f := fieldByKey(t, got.Fields, template.FieldHandler); f.Label != "报销人" {
		t.Fatalf("PUT 响应 handler 标签 = %q，期望 报销人", f.Label)
	}
	if f := fieldByKey(t, got.Fields, template.FieldSummary); f.Label != "费用名称" {
		t.Fatalf("未覆盖字段应保持默认标签：%q", f.Label)
	}

	// 设置接口：只有被覆盖的模板/字段变化。
	rec = env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	setting := decodeTemplateSetting(t, rec.Body.Bytes())
	if f := fieldByKey(t, setting.Templates[0].Fields, template.FieldWitness); f.Label != "核证人" {
		t.Fatalf("设置接口 witness 标签 = %q，期望 核证人", f.Label)
	}
	if f := fieldByKey(t, setting.Templates[1].Fields, template.FieldHandler); f.Label != "报销人" {
		t.Fatalf("另一模板的标签不应受影响：%q", f.Label)
	}

	// 当前模板接口（局域网可访问）同样应用覆盖。
	rec = env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr))
	current := decodeCurrentTemplate(t, rec.Body.Bytes())
	if f := fieldByKey(t, current.Fields, template.FieldHandler); f.Label != "报销人" {
		t.Fatalf("当前模板接口 handler 标签 = %q，期望 报销人", f.Label)
	}

	// 单据响应与 PDF 渲染器。
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if f := fieldByKey(t, created.Fields, template.FieldHandler); f.Label != "报销人" {
		t.Fatalf("单据响应 handler 标签 = %q，期望 报销人", f.Label)
	}
	if rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr)); rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.last.Labels[template.FieldHandler] != "报销人" {
		t.Fatalf("渲染器 Labels = %v", env.pdf.last.Labels)
	}

	// 整体替换：第二次只给 witness，handler 的覆盖被清除。
	rec = env.do(newJSONPut(target, `{"template":"simple-a4-hw","labels":{"witness":"证明人"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels(替换) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got = decodeTemplate(t, rec.Body.Bytes())
	if f := fieldByKey(t, got.Fields, template.FieldHandler); f.Label != "经办人" {
		t.Fatalf("替换后 handler 应回退默认标签：%q", f.Label)
	}

	// 空对象清除全部覆盖。
	rec = env.do(newJSONPut(target, `{"template":"simple-a4-hw","labels":{}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels(空) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got = decodeTemplate(t, rec.Body.Bytes())
	if f := fieldByKey(t, got.Fields, template.FieldWitness); f.Label != "证明人" {
		t.Fatalf("清除后 witness 应回退默认标签：%q", f.Label)
	}

	// 写回 config.json 的覆盖表为空（键被删除）。
	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Print struct {
			Labels map[string]map[string]string `json:"labels"`
		} `json:"print"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config file is not valid JSON: %v\n%s", err, data)
	}
	if len(doc.Print.Labels) != 0 {
		t.Fatalf("清除后配置文件仍有覆盖：%v", doc.Print.Labels)
	}
}

// TestTemplateLabelsRejectsInvalidInput 覆盖标签校验：未知模板 400
// invalid_template、未声明字段 400 unknown_field、空/超长/含换行的标签
// 400 invalid_label；被拒绝后已有覆盖不变。
func TestTemplateLabelsRejectsInvalidInput(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/template-labels"

	rec := env.do(newJSONPut(target, `{"template":"simple-a4-hw","labels":{"handler":"报销人"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels status = %d, body = %s", rec.Code, rec.Body.String())
	}

	cases := []struct {
		name string
		body string
		code string
	}{
		{"未知模板", `{"template":"green-a4","labels":{"handler":"经办人"}}`, "invalid_template"},
		{"未声明字段", `{"template":"simple-a4-hw","labels":{"reviewer":"复核"}}`, "unknown_field"},
		{"另一模板的专有字段", `{"template":"standard-a4-rb","labels":{"witness":"证明人"}}`, "unknown_field"},
		{"空标签", `{"template":"simple-a4-hw","labels":{"handler":""}}`, "invalid_label"},
		{"纯空白标签", `{"template":"simple-a4-hw","labels":{"handler":"   "}}`, "invalid_label"},
		{"超长标签", `{"template":"simple-a4-hw","labels":{"handler":"一二三四五六七八九"}}`, "invalid_label"},
		{"含换行", `{"template":"simple-a4-hw","labels":{"handler":"经\n办人"}}`, "invalid_label"},
		{"坏 JSON", `{`, "invalid_json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantError(t, env.do(newJSONPut(target, tc.body, loopbackAddr)), http.StatusBadRequest, tc.code)
		})
	}
	req := newRequest(http.MethodPut, target, `{"template":"simple-a4-hw","labels":{}}`, loopbackAddr)
	req.Header.Set("Content-Type", "text/plain")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")

	// 被拒绝的写入没有改动已有覆盖。
	rec = env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	setting := decodeTemplateSetting(t, rec.Body.Bytes())
	if f := fieldByKey(t, setting.Templates[0].Fields, template.FieldHandler); f.Label != "报销人" {
		t.Fatalf("被拒绝的写入改动了覆盖：%q", f.Label)
	}
}

// TestTemplateLabelsPersistFailure 写回失败返回 500，内存覆盖不变。
func TestTemplateLabelsPersistFailure(t *testing.T) {
	env := newTestEnv(t, func(o *Options) {
		o.Settings = config.NewSettings(config.Config{Print: config.Print{Template: config.TemplateSimpleHW}})
	})
	wantError(t, env.do(newJSONPut("/api/settings/template-labels", `{"template":"simple-a4-hw","labels":{"handler":"报销人"}}`, loopbackAddr)),
		http.StatusInternalServerError, "settings_save_failed")
	if got := env.srv.settings.Labels(template.SimpleA4HW); len(got) != 0 {
		t.Fatalf("labels changed despite persist failure: %v", got)
	}
}

// TestCurrentTemplateIsLANAccessible GET /api/template/current 不是管理类
// 接口：局域网与回环都能访问，返回当前模板 ID、名称与字段定义（含标签）。
func TestCurrentTemplateIsLANAccessible(t *testing.T) {
	env := newTestEnv(t)
	for _, remote := range []string{lanAddr, loopbackAddr} {
		rec := env.do(newRequest(http.MethodGet, "/api/template/current", "", remote))
		if rec.Code != http.StatusOK {
			t.Fatalf("remote %s status = %d, body = %s", remote, rec.Code, rec.Body.String())
		}
		got := decodeCurrentTemplate(t, rec.Body.Bytes())
		if got.TemplateID != template.SimpleA4HW || got.TemplateName != "简明粘贴单（经办人+证明人）" {
			t.Fatalf("remote %s 当前模板 = %q/%q", remote, got.TemplateID, got.TemplateName)
		}
		if len(got.Fields) != 6 {
			t.Fatalf("remote %s 字段数量 = %d，期望 6", remote, len(got.Fields))
		}
		if f := fieldByKey(t, got.Fields, template.FieldWitness); f.Label != "证明人" || f.Core {
			t.Fatalf("remote %s witness 字段 = %+v", remote, f)
		}
		if f := fieldByKey(t, got.Fields, template.FieldAttachments); f.Unit != "张" {
			t.Fatalf("remote %s attachments 单位 = %q", remote, f.Unit)
		}
	}

	// 切换后跟随当前模板，并应用该模板的标签覆盖。
	if rec := env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("PUT template status = %d", rec.Code)
	}
	if rec := env.do(newJSONPut("/api/settings/template-labels", `{"template":"standard-a4-rb","labels":{"summary":"事项"}}`, loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("PUT labels status = %d", rec.Code)
	}
	rec := env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr))
	got := decodeCurrentTemplate(t, rec.Body.Bytes())
	if got.TemplateID != template.StandardA4RB || len(got.Fields) != 5 {
		t.Fatalf("切换后当前模板 = %+v", got)
	}
	if f := fieldByKey(t, got.Fields, template.FieldSummary); f.Label != "事项" {
		t.Fatalf("当前模板接口未应用覆盖：%q", f.Label)
	}
}

// TestPrintStyleEndpointsRemoved 旧的打印样式端点已删除：任何方法都返回
// JSON 404，不再暴露旧接口。
func TestPrintStyleEndpointsRemoved(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/print-style"
	wantError(t, env.do(newRequest(http.MethodGet, target, "", loopbackAddr)), http.StatusNotFound, "not_found")
	wantError(t, env.do(newJSONPut(target, `{"style":"classic-a4"}`, loopbackAddr)), http.StatusNotFound, "not_found")
	wantError(t, env.do(newRequest(http.MethodGet, target, "", lanAddr)), http.StatusNotFound, "not_found")
}

// TestPrintColorSetting 覆盖预印颜色接口：GET settings 与 current 下发 color；
// PUT /api/settings/print-color 校验、持久化并返回与 GET settings 相同的完整
// 设置 JSON；非法色 400 invalid_color；局域网来源与恶意 Host 被管理守卫拒绝。
func TestPrintColorSetting(t *testing.T) {
	env := newTestEnv(t)
	const target = "/api/settings/print-color"

	// 初始默认色随设置接口与当前模板接口下发。
	rec := env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr))
	if got := decodeTemplateSetting(t, rec.Body.Bytes()).Color; got != config.DefaultPrintColor {
		t.Fatalf("GET settings color = %q，期望 %q", got, config.DefaultPrintColor)
	}
	rec = env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr))
	if got := decodeCurrentTemplate(t, rec.Body.Bytes()).Color; got != config.DefaultPrintColor {
		t.Fatalf("GET current color = %q，期望 %q", got, config.DefaultPrintColor)
	}

	// 保存新颜色：小写输入规范化为大写；响应是完整设置 JSON。
	rec = env.do(newJSONPut(target, `{"color":"#8a5a2b"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT print-color status = %d, body = %s", rec.Code, rec.Body.String())
	}
	setting := decodeTemplateSetting(t, rec.Body.Bytes())
	if setting.Color != "#8A5A2B" || setting.Template != config.TemplateSimpleHW || len(setting.Templates) != 8 {
		t.Fatalf("PUT print-color 响应 = %+v", setting)
	}
	if got := decodeTemplateSetting(t, env.do(newRequest(http.MethodGet, "/api/settings/template", "", loopbackAddr)).Body.Bytes()).Color; got != "#8A5A2B" {
		t.Fatalf("GET settings color = %q，期望 #8A5A2B", got)
	}
	if got := decodeCurrentTemplate(t, env.do(newRequest(http.MethodGet, "/api/template/current", "", lanAddr)).Body.Bytes()).Color; got != "#8A5A2B" {
		t.Fatalf("GET current color = %q，期望 #8A5A2B", got)
	}
	// 渲染器同步收到新墨色：预印色是运行时渲染设置，PUT 后立即生效。
	if env.pdf.ink != "#8A5A2B" {
		t.Fatalf("渲染器墨色 = %q，期望 #8A5A2B", env.pdf.ink)
	}

	// 写回 config.json。
	data, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Print struct {
			Color string `json:"color"`
		} `json:"print"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("config file is not valid JSON: %v\n%s", err, data)
	}
	if doc.Print.Color != "#8A5A2B" {
		t.Fatalf("persisted color = %q，期望 #8A5A2B", doc.Print.Color)
	}

	// 非法颜色 400 invalid_color，且当前颜色不变。
	for _, bad := range []string{"", "#12345", "red", "#GGGGGG", "3F7F6E"} {
		wantError(t, env.do(newJSONPut(target, `{"color":"`+bad+`"}`, loopbackAddr)), http.StatusBadRequest, "invalid_color")
	}
	if got := env.srv.settings.Color(); got != "#8A5A2B" {
		t.Fatalf("非法写入改动了颜色：%q", got)
	}
	if env.pdf.ink != "#8A5A2B" {
		t.Fatalf("非法写入改动了渲染器墨色：%q", env.pdf.ink)
	}

	// 管理守卫：局域网来源与恶意 Host 都拒绝。
	wantError(t, env.do(newJSONPut(target, `{"color":"#8A5A2B"}`, lanAddr)), http.StatusForbidden, "loopback_required")
	req := newJSONPut(target, `{"color":"#8A5A2B"}`, loopbackAddr)
	req.Host = "evil.example.com:6680"
	wantError(t, env.do(req), http.StatusForbidden, "invalid_host")
}
