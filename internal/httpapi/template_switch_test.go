package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// switchSlipTemplate 以 JSON PUT 切换模板并返回响应记录。
func (e *testEnv) switchSlipTemplate(id, templateID, remote string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(newJSONPut("/api/slips/"+id+"/template", `{"template_id":"`+templateID+`"}`, remote))
}

// TestSlipJSONSwitchableTemplates 有效单带同字段搭档（恰 1 项），作废单为空数组。
func TestSlipJSONSwitchableTemplates(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)

	want := []switchableTemplateJSON{{ID: "standard-a4-hw", Name: "标准粘贴单（经办人+证明人）"}}
	if len(created.SwitchableTemplates) != 1 || created.SwitchableTemplates[0] != want[0] {
		t.Fatalf("建单响应 switchable_templates = %+v，期望 %+v", created.SwitchableTemplates, want)
	}

	// GET /api/slips/{id} 与 GET /api/slips 同样带 switchable_templates。
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET slip status = %d: %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode slip: %v", err)
	}
	if len(got.SwitchableTemplates) != 1 || got.SwitchableTemplates[0].ID != "standard-a4-hw" {
		t.Fatalf("GET slip switchable_templates = %+v", got.SwitchableTemplates)
	}

	// 作废后：JSON 里是空数组（不是 null）。
	rec = env.do(newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("void status = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"switchable_templates":null`) {
		t.Fatalf("作废单 switchable_templates 不应该是 null：%s", rec.Body.String())
	}
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", loopbackAddr))
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode voided slip: %v", err)
	}
	if got.SwitchableTemplates == nil || len(got.SwitchableTemplates) != 0 {
		t.Fatalf("作废单 switchable_templates = %+v，期望空数组", got.SwitchableTemplates)
	}

	listRec := env.do(newRequest(http.MethodGet, "/api/slips?status=voided", "", loopbackAddr))
	var list struct {
		Slips []slipJSON `json:"slips"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Slips) != 1 || list.Slips[0].SwitchableTemplates == nil || len(list.Slips[0].SwitchableTemplates) != 0 {
		t.Fatalf("列表作废单 switchable_templates = %+v，期望空数组", list.Slips)
	}
}

// TestSwitchSlipTemplateSuccess 有效单切换到同字段模板：template_id/name/fields
// 换新，字段值与 extra 不变，updated_at 前进；可再切回。
func TestSwitchSlipTemplateSuccess(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	time.Sleep(3 * time.Millisecond)

	rec := env.switchSlipTemplate(created.ID, "standard-a4-hw", loopbackAddr)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT template status = %d: %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode switched slip: %v", err)
	}
	if got.ID != created.ID || got.TemplateID != "standard-a4-hw" {
		t.Fatalf("切换结果 = %+v，期望 template_id=standard-a4-hw", got)
	}
	if got.TemplateName != "标准粘贴单（经办人+证明人）" {
		t.Fatalf("template_name = %q", got.TemplateName)
	}
	// 新模板的字段标签生效（summary → 事由、amount → 合计金额、attachments → 单据及附件共）。
	if l := fieldByKey(t, got.Fields, "summary").Label; l != "事由" {
		t.Errorf("summary 标签 = %q，期望 事由", l)
	}
	if l := fieldByKey(t, got.Fields, "amount").Label; l != "合计金额" {
		t.Errorf("amount 标签 = %q，期望 合计金额", l)
	}
	if l := fieldByKey(t, got.Fields, "attachments").Label; l != "单据及附件共" {
		t.Errorf("attachments 标签 = %q，期望 单据及附件共", l)
	}
	// 字段值与 extra 逐项不变。
	if got.Summary != created.Summary || got.Handler != created.Handler || got.Source != created.Source {
		t.Errorf("文本字段变了：%+v", got)
	}
	if got.AmountCents == nil || created.AmountCents == nil || *got.AmountCents != *created.AmountCents {
		t.Errorf("amount_cents 变了：%v → %v", created.AmountCents, got.AmountCents)
	}
	if got.AmountUpper != created.AmountUpper {
		t.Errorf("amount_upper 变了：%q → %q", created.AmountUpper, got.AmountUpper)
	}
	if got.SlipDate != created.SlipDate {
		t.Errorf("slip_date 变了：%q → %q", created.SlipDate, got.SlipDate)
	}
	if got.Attachments == nil || created.Attachments == nil || *got.Attachments != *created.Attachments {
		t.Errorf("attachments 变了：%v → %v", created.Attachments, got.Attachments)
	}
	if got.Extra["witness"] != "李四" {
		t.Errorf("extra.witness 变了：%v", got.Extra)
	}
	if !got.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("created_at 变了：%v → %v", created.CreatedAt, got.CreatedAt)
	}
	if !got.UpdatedAt.After(created.UpdatedAt) {
		t.Errorf("updated_at 应前进：%v → %v", created.UpdatedAt, got.UpdatedAt)
	}
	// 切换后 switchable_templates 指向旧模板。
	if len(got.SwitchableTemplates) != 1 || got.SwitchableTemplates[0].ID != "simple-a4-hw" {
		t.Errorf("切换后 switchable_templates = %+v", got.SwitchableTemplates)
	}

	// 再切回原模板同样成功。
	rec = env.switchSlipTemplate(created.ID, "simple-a4-hw", loopbackAddr)
	if rec.Code != http.StatusOK {
		t.Fatalf("切回 status = %d: %s", rec.Code, rec.Body.String())
	}
	var back slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if back.TemplateID != "simple-a4-hw" || fieldByKey(t, back.Fields, "summary").Label != "费用名称" {
		t.Errorf("切回结果 = %+v", back)
	}
	if back.Extra["witness"] != "李四" || back.Summary != created.Summary {
		t.Errorf("切回后字段值被改动：%+v", back)
	}
}

// TestSwitchSlipTemplateIdempotent 同模板切换 200 幂等，不改 updated_at 与字段。
func TestSwitchSlipTemplateIdempotent(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	time.Sleep(3 * time.Millisecond)

	rec := env.switchSlipTemplate(created.ID, "simple-a4-hw", loopbackAddr)
	if rec.Code != http.StatusOK {
		t.Fatalf("同模板切换 status = %d: %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.UpdatedAt.Equal(created.UpdatedAt) {
		t.Errorf("同模板切换改动了 updated_at：%v → %v", created.UpdatedAt, got.UpdatedAt)
	}
	if got.TemplateID != "simple-a4-hw" || got.Summary != created.Summary || got.Extra["witness"] != "李四" {
		t.Errorf("同模板切换改动了字段：%+v", got)
	}
}

// TestSwitchSlipTemplateErrors 覆盖 409 incompatible_template、409 not_active、
// 400 invalid_template、404 not_found、415/400 JSON 防护。
func TestSwitchSlipTemplateErrors(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	voided := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if rec := env.do(newAdminPost("/api/slips/"+voided.ID+"/void", loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("void status = %d", rec.Code)
	}

	// 字段集合不同（hw ↔ rb）。
	rec := env.switchSlipTemplate(created.ID, "standard-a4-rb", loopbackAddr)
	wantError(t, rec, http.StatusConflict, "incompatible_template")
	if !strings.Contains(rec.Body.String(), "字段不一致") {
		t.Errorf("detail 应以中文说明字段不一致：%s", rec.Body.String())
	}
	// hw ↔ payee 同样不兼容。
	rec = env.switchSlipTemplate(created.ID, "simple-a4-hw-payee", loopbackAddr)
	wantError(t, rec, http.StatusConflict, "incompatible_template")

	// 作废单不可切换。
	rec = env.switchSlipTemplate(voided.ID, "standard-a4-hw", loopbackAddr)
	wantError(t, rec, http.StatusConflict, "not_active")

	// 未注册模板与空模板 ID。
	rec = env.switchSlipTemplate(created.ID, "no-such-template", loopbackAddr)
	wantError(t, rec, http.StatusBadRequest, "invalid_template")
	rec = env.do(newJSONPut("/api/slips/"+created.ID+"/template", `{"template_id":"  "}`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_template")

	// 单据不存在。
	rec = env.switchSlipTemplate("PS-20261204-9999", "standard-a4-hw", loopbackAddr)
	wantError(t, rec, http.StatusNotFound, "not_found")

	// 缺 Content-Type → 415；非法 JSON → 400。
	req := newRequest(http.MethodPut, "/api/slips/"+created.ID+"/template", `{"template_id":"standard-a4-hw"}`, loopbackAddr)
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")
	rec = env.do(newJSONPut("/api/slips/"+created.ID+"/template", `{`, loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_json")

	// 失败请求没有改动原单。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", loopbackAddr))
	var stored slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.TemplateID != "simple-a4-hw" || stored.Status != "active" {
		t.Fatalf("失败请求改动了单据：%+v", stored)
	}

	// 管理类接口：局域网来源一律拒绝。
	rec = env.switchSlipTemplate(created.ID, "standard-a4-hw", lanAddr)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("局域网访问 status = %d，期望 403", rec.Code)
	}
}

// TestSwitchSlipTemplatePublishesEvent 切换成功发布 template_changed 事件。
func TestSwitchSlipTemplatePublishesEvent(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	events, unsubscribe := env.srv.slipEvents.subscribe()
	defer unsubscribe()

	rec := env.switchSlipTemplate(created.ID, "standard-a4-hw", loopbackAddr)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case ev := <-events:
		if ev.Action != slipEventTemplateChanged || ev.ID != created.ID {
			t.Fatalf("事件 = %+v，期望 {%s %s}", ev, created.ID, slipEventTemplateChanged)
		}
	default:
		t.Fatal("切换成功未发布 template_changed 事件")
	}
}

// TestSwitchSlipTemplatePDFUsesMargins 改边距后 PDF 渲染注入新边距。
func TestSwitchSlipTemplatePDFUsesMargins(t *testing.T) {
	env := newTestEnv(t)
	custom := `{"template":"standard-a4-hw","margins":{"left":8,"right":20,"top":40,"bottom":36}}`
	if rec := env.do(newJSONPut("/api/settings/template-margins", custom, loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("PUT margins status = %d: %s", rec.Code, rec.Body.String())
	}
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if rec := env.switchSlipTemplate(created.ID, "standard-a4-hw", loopbackAddr); rec.Code != http.StatusOK {
		t.Fatalf("switch status = %d: %s", rec.Code, rec.Body.String())
	}
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PDF status = %d: %s", rec.Code, rec.Body.String())
	}
	got := env.pdf.last.Margins
	if got.Left != 8 || got.Right != 20 || got.Top != 40 || got.Bottom != 36 {
		t.Fatalf("PDF 渲染边距 = %+v，期望 {8 20 40 36}", got)
	}
}
