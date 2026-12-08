package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// validBody 返回一份各字段都合法的建单请求体，测试只改关心的字段。
func validBody(extra string) string {
	return `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":123456,` +
		`"slip_date":"2026-12-03","attachments":2,"extra":{"witness":"李四"}` + extra + `}`
}

// postSlip 以原始 JSON 建单并返回响应记录（不断言状态码）。
func (e *testEnv) postSlip(body, remote string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := newRequest(http.MethodPost, "/api/slips", body, remote)
	req.Header.Set("Content-Type", "application/json")
	return e.do(req)
}

func TestCreateSlip(t *testing.T) {
	env := newTestEnv(t)
	// 手机端与桌面共用同一接口；来源由请求体声明。
	got := env.createSlip("购买办公用品", "张三", "mobile", lanAddr)

	if !slip.ValidID(got.ID) {
		t.Fatalf("id = %q, want PS-YYYYMMDD-NNNN", got.ID)
	}
	if got.Summary != "购买办公用品" || got.Handler != "张三" {
		t.Fatalf("unexpected slip: %+v", got)
	}
	if got.Source != "mobile" || got.Status != "active" {
		t.Fatalf("source/status = %q/%q", got.Source, got.Status)
	}
	if got.VoidedAt != nil {
		t.Fatalf("voided_at = %v, want nil", got.VoidedAt)
	}
	if want := "/api/slips/" + got.ID + "/pdf"; got.PDFURL != want {
		t.Fatalf("pdf_url = %q, want %q", got.PDFURL, want)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not set: %+v", got)
	}
	if got.CreatedAt.Location() != time.UTC || got.CreatedAt.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("created_at = %v, want UTC with millisecond precision", got.CreatedAt)
	}
	if got.TemplateID != template.SimpleA4HW || got.TemplateName != "简明粘贴单（经办人+证明人）" {
		t.Fatalf("template = %q/%q，期望 simple-a4-hw", got.TemplateID, got.TemplateName)
	}
	if got.Attachments == nil || *got.Attachments != 2 {
		t.Fatalf("attachments = %v，期望 2", got.Attachments)
	}
	if got.Extra[template.FieldWitness] != "李四" {
		t.Fatalf("extra = %v，期望 witness=李四", got.Extra)
	}

	stored, err := env.store.GetSlip(context.Background(), got.ID)
	if err != nil {
		t.Fatalf("stored slip not found: %v", err)
	}
	if stored.Summary != "购买办公用品" || stored.Source != slip.SourceMobile {
		t.Fatalf("stored slip = %+v", stored)
	}
}

// TestSlipJSONCarriesTemplateFields 响应里的 fields 是该单绑定模板的字段
// 定义，标签已应用覆盖；列表接口同样返回模板信息。
func TestSlipJSONCarriesTemplateFields(t *testing.T) {
	env := newTestEnv(t)
	// 覆盖 simple-a4-hw 的经办人标签。
	rec := env.do(newJSONPut("/api/settings/template-labels", `{"template":"simple-a4-hw","labels":{"handler":"报销人"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels status = %d, body = %s", rec.Code, rec.Body.String())
	}

	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if len(created.Fields) != 6 {
		t.Fatalf("simple-a4-hw fields 数量 = %d，期望 6（公共 5 + witness）", len(created.Fields))
	}
	byKey := map[string]fieldJSON{}
	for _, f := range created.Fields {
		byKey[f.Key] = f
	}
	if got := byKey[template.FieldHandler]; got.Label != "报销人" || !got.Core || !got.Required || got.Kind != "text" {
		t.Fatalf("handler 字段 = %+v，期望标签已覆盖为报销人", got)
	}
	if got := byKey[template.FieldWitness]; got.Label != "证明人" || got.Core || got.Kind != "text" {
		t.Fatalf("witness 字段 = %+v", got)
	}
	if got := byKey[template.FieldAttachments]; got.Label != "附单据" || got.Unit != "张" || got.Kind != "count" {
		t.Fatalf("attachments 字段 = %+v", got)
	}
	if got := byKey[template.FieldSummary]; got.Kind != "summary" || got.Label != "费用名称" {
		t.Fatalf("summary 字段 = %+v", got)
	}

	// 回读与列表：模板信息随单返回，标签仍按当前覆盖解析。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TemplateID != template.SimpleA4HW || got.TemplateName == "" || len(got.Fields) != 6 {
		t.Fatalf("回读缺少模板信息：%+v", got)
	}

	listed := listSlips(t, env, "", loopbackAddr)
	if len(listed) != 1 || listed[0].TemplateID != template.SimpleA4HW || len(listed[0].Fields) != 6 ||
		listed[0].Extra[template.FieldWitness] != "李四" {
		t.Fatalf("列表缺少模板信息：%+v", listed)
	}
}

// TestCreateSlipWithAmountAndDate 覆盖金额/日期的建单、回读与 PDF 透传：
// 服务端按 rmb.Upper 派生 amount_upper，PDF 渲染器拿到金额与日期。
func TestCreateSlipWithAmountAndDate(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlipBody(validBody(""), lanAddr)

	if created.AmountCents == nil || *created.AmountCents != 123456 {
		t.Fatalf("amount_cents = %v，期望 123456", created.AmountCents)
	}
	if got, want := created.AmountUpper, "壹仟贰佰叁拾肆元伍角陆分"; got != want {
		t.Fatalf("amount_upper = %q，期望 %q", got, want)
	}
	if created.SlipDate != "2026-12-03" {
		t.Fatalf("slip_date = %q，期望 2026-12-03", created.SlipDate)
	}

	// 回读一致。
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.AmountCents == nil || *got.AmountCents != 123456 ||
		got.AmountUpper != created.AmountUpper || got.SlipDate != "2026-12-03" {
		t.Fatalf("回读字段不一致：%+v", got)
	}

	// PDF 渲染路径拿到金额与日期。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.last.AmountCents == nil || *env.pdf.last.AmountCents != 123456 {
		t.Fatalf("渲染器 AmountCents = %v，期望 123456", env.pdf.last.AmountCents)
	}
	if env.pdf.last.Date == nil || env.pdf.last.Date.Format("2006-01-02") != "2026-12-03" {
		t.Fatalf("渲染器 Date = %v，期望 2026-12-03", env.pdf.last.Date)
	}
}

// TestCreateSlipDefaultsSlipDate 覆盖可选字段的缺省：日期取服务器当天。
func TestCreateSlipDefaultsSlipDate(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if want := time.Now().Format("2006-01-02"); created.SlipDate != want {
		t.Fatalf("缺省 slip_date = %q，期望服务器当天 %q", created.SlipDate, want)
	}
	if created.Attachments == nil || *created.Attachments != 2 {
		t.Fatalf("attachments = %v，期望 2", created.Attachments)
	}
}

// TestCreateSlipZeroAttachments 附件数 0 是合法值（没有附单据），必须
// 原样落库并在响应里给出 0 而不是 null。
func TestCreateSlipZeroAttachments(t *testing.T) {
	env := newTestEnv(t)
	body := `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"attachments":0,"extra":{"witness":"李四"}}`
	rec := env.postSlip(body, lanAddr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["attachments"]) != "0" {
		t.Fatalf("attachments = %s，期望 0", raw["attachments"])
	}
}

// TestCreateSlipMobileIgnoresTemplateID 扫码端不能选模板：source=mobile 的
// 建单请求携带任意 template_id 时，服务端一律按当前模板落库。
func TestCreateSlipMobileIgnoresTemplateID(t *testing.T) {
	env := newTestEnv(t)
	for _, id := range []string{template.StandardA4RB, template.SimpleA4HW, "green-a4", "classic-a4", "任意值"} {
		body := `{"summary":"购买办公用品","handler":"张三","source":"mobile","amount_cents":100,` +
			`"attachments":1,"extra":{"witness":"李四"},"template_id":"` + id + `"}`
		rec := env.postSlip(body, lanAddr)
		if rec.Code != http.StatusCreated {
			t.Fatalf("template_id=%q status = %d, body = %s", id, rec.Code, rec.Body.String())
		}
		var got slipJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.TemplateID != template.SimpleA4HW {
			t.Fatalf("template_id=%q 落库为 %q，期望当前模板 %q", id, got.TemplateID, template.SimpleA4HW)
		}
		stored, err := env.store.GetSlip(context.Background(), got.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.TemplateID != template.SimpleA4HW {
			t.Fatalf("库内模板 = %q，期望 %q", stored.TemplateID, template.SimpleA4HW)
		}
	}

	// 当前模板切到 standard-a4-rb 后，手机端跟随切换，且不再要求 witness。
	rec := env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT template status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := `{"summary":"购买办公用品","handler":"张三","source":"mobile","amount_cents":100,"attachments":1,"template_id":"simple-a4-hw"}`
	rec = env.postSlip(body, lanAddr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TemplateID != template.StandardA4RB || len(got.Fields) != 5 {
		t.Fatalf("手机端未跟随当前模板：%+v", got)
	}
}

// TestCreateSlipDropsUndeclaredExtraKeys 建单只保留该模板声明的专有字段：
// 手机页按旧模板（simple-a4-hw）提交而桌面已切到 standard-a4-rb 时，多余的 witness
// 被丢弃、不写入 extra；桌面端携带的未知 key 同样不落库。响应与库内一致。
func TestCreateSlipDropsUndeclaredExtraKeys(t *testing.T) {
	env := newTestEnv(t)

	// 当前模板切到 standard-a4-rb；手机端按旧模板提交 witness。
	if rec := env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("PUT template status = %d, body = %s", rec.Code, rec.Body.String())
	}
	stale := `{"summary":"购买办公用品","handler":"张三","source":"mobile","amount_cents":100,` +
		`"attachments":1,"extra":{"witness":"李四","future_field":"x"}}`
	rec := env.postSlip(stale, lanAddr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TemplateID != template.StandardA4RB || len(got.Extra) != 0 {
		t.Fatalf("手机端按旧模板提交：template=%s extra=%v，期望 standard-a4-rb 且 extra 为空", got.TemplateID, got.Extra)
	}
	stored, err := env.store.GetSlip(context.Background(), got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Extra) != 0 {
		t.Fatalf("库内 extra = %v，期望未声明的 key 不落库", stored.Extra)
	}

	// 桌面端显式 simple-a4-hw：保留 witness，丢弃未知 key。
	desktop := `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,` +
		`"attachments":1,"template_id":"simple-a4-hw","extra":{"witness":"李四","future_field":"x"}}`
	rec = env.postSlip(desktop, loopbackAddr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var explicit slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &explicit); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{template.FieldWitness: "李四"}
	if !reflect.DeepEqual(explicit.Extra, want) {
		t.Fatalf("响应 extra = %v，期望 %v", explicit.Extra, want)
	}
	stored, err = env.store.GetSlip(context.Background(), explicit.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored.Extra, want) {
		t.Fatalf("库内 extra = %v，期望 %v", stored.Extra, want)
	}
}

// TestCreateSlipDropsCoreExtraKeys 建单请求的 extra 里带公共字段 key（date /
// summary / amount / handler / attachments）时，这些 key 不进响应也不落库：
// 公共字段各有顶层列，留在 extra 里会绕过顶层的长度校验并让响应随请求体
// 膨胀。顶层值不受 extra 里的同名 key 影响，专有字段照常保留。
func TestCreateSlipDropsCoreExtraKeys(t *testing.T) {
	env := newTestEnv(t)
	// 20 万个字：远超任何顶层上限，一旦漏进 extra 就会把响应撑到几百 KB。
	huge := strings.Repeat("字", 200_000)
	coreKeys := []string{
		template.FieldDate, template.FieldSummary, template.FieldAmount,
		template.FieldHandler, template.FieldAttachments,
	}

	for _, key := range coreKeys {
		t.Run(key, func(t *testing.T) {
			body := `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,` +
				`"attachments":2,"extra":{"witness":"李四","` + key + `":"` + huge + `"}}`
			rec := env.postSlip(body, loopbackAddr)
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if len(rec.Body.Bytes()) > 4096 {
				t.Fatalf("响应体 = %d 字节，extra 里的公共字段 key 不应进响应", len(rec.Body.Bytes()))
			}
			var got slipJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{template.FieldWitness: "李四"}
			if !reflect.DeepEqual(got.Extra, want) {
				t.Fatalf("响应 extra = %v，期望 %v", got.Extra, want)
			}
			if got.Summary != "购买办公用品" || got.Handler != "张三" ||
				got.AmountCents == nil || *got.AmountCents != 100 ||
				got.Attachments == nil || *got.Attachments != 2 {
				t.Fatalf("顶层字段被 extra 里的同名 key 影响：%+v", got)
			}
			stored, err := env.store.GetSlip(context.Background(), got.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(stored.Extra, want) {
				t.Fatalf("库内 extra = %v，期望 %v", stored.Extra, want)
			}
			if stored.Summary != "购买办公用品" || stored.Handler != "张三" {
				t.Fatalf("库内顶层字段被改写：%+v", stored)
			}
		})
	}

	// standard-a4-rb 没有专有字段：五个核心 key 加 witness 全部丢弃，extra 为空。
	// 五个值各 20 万字会超过 1 MiB 的请求体上限（body_too_large），这里用
	// 20 万字的 summary 复现评审里的膨胀场景，其余用短值。
	t.Run("standard-a4-rb 全部丢弃", func(t *testing.T) {
		body := `{"summary":"购买办公用品","handler":"张三","source":"desktop","template_id":"standard-a4-rb",` +
			`"slip_date":"2026-12-03","amount_cents":100,"attachments":2,"extra":{"witness":"李四","date":"2026-01-01",` +
			`"summary":"` + huge + `","amount":"999","handler":"王五","attachments":"9"}}`
		rec := env.postSlip(body, loopbackAddr)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if len(rec.Body.Bytes()) > 4096 {
			t.Fatalf("响应体 = %d 字节，extra 里的公共字段 key 不应进响应", len(rec.Body.Bytes()))
		}
		var got slipJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.TemplateID != template.StandardA4RB || len(got.Extra) != 0 {
			t.Fatalf("template = %s extra = %v，期望 standard-a4-rb 且 extra 为空", got.TemplateID, got.Extra)
		}
		if got.Summary != "购买办公用品" || got.Handler != "张三" ||
			got.AmountCents == nil || *got.AmountCents != 100 ||
			got.Attachments == nil || *got.Attachments != 2 || got.SlipDate != "2026-12-03" {
			t.Fatalf("顶层字段被 extra 里的同名 key 影响：%+v", got)
		}
		stored, err := env.store.GetSlip(context.Background(), got.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(stored.Extra) != 0 {
			t.Fatalf("库内 extra = %v，期望空", stored.Extra)
		}
	})

	// 手机端同样生效（服务端统一处理，与来源无关）。
	t.Run("mobile", func(t *testing.T) {
		body := `{"summary":"购买办公用品","handler":"张三","source":"mobile","amount_cents":100,` +
			`"attachments":2,"extra":{"witness":"李四","summary":"` + huge + `"}}`
		rec := env.postSlip(body, lanAddr)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var got slipJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Extra, map[string]string{template.FieldWitness: "李四"}) {
			t.Fatalf("响应 extra = %v，期望只含 witness", got.Extra)
		}
	})
}

// TestCreateSlipHandlerMaxLength 覆盖经办人的服务端长度上限：slip.NameMaxRunes
// 是唯一来源——恰好 20 个字通过，21 个字以 400 field_too_long 拒绝且不落库。
func TestCreateSlipHandlerMaxLength(t *testing.T) {
	env := newTestEnv(t)
	const prefix = `{"summary":"购买办公用品","source":"desktop","amount_cents":100,` +
		`"attachments":2,"extra":{"witness":"李四"},"handler":"`

	atMax := prefix + strings.Repeat("张", slip.NameMaxRunes) + `"}`
	if rec := env.postSlip(atMax, loopbackAddr); rec.Code != http.StatusCreated {
		t.Fatalf("%d 个字应通过：status = %d, body = %s", slip.NameMaxRunes, rec.Code, rec.Body.String())
	}

	tooLong := prefix + strings.Repeat("张", slip.NameMaxRunes+1) + `"}`
	rec := env.postSlip(tooLong, loopbackAddr)
	wantError(t, rec, http.StatusBadRequest, "field_too_long")
	detail := decodeError(t, rec).Detail
	for _, want := range []string{"经办人最多 20 个字", "当前 21 个字"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("detail = %q，期望包含 %q", detail, want)
		}
	}

	// 手机端共用同一上限。
	mobile := `{"summary":"购买办公用品","source":"mobile","amount_cents":100,` +
		`"attachments":2,"extra":{"witness":"李四"},"handler":"` + strings.Repeat("张", slip.NameMaxRunes+1) + `"}`
	wantError(t, env.postSlip(mobile, lanAddr), http.StatusBadRequest, "field_too_long")

	// 被拒的请求不落库：只有恰好 20 个字的那一张。
	if got := listSlips(t, env, "", loopbackAddr); len(got) != 1 {
		t.Fatalf("只有 20 个字的请求应落库，实际 %d 张", len(got))
	}
}

// TestCreateSlipDesktopTemplate 桌面端：省略 template_id 用当前模板；
// 给了则必须是已注册模板。
func TestCreateSlipDesktopTemplate(t *testing.T) {
	env := newTestEnv(t)

	// 省略 → 当前模板（默认 simple-a4-hw）。
	omitted := env.createSlipBody(validBody(""), loopbackAddr)
	if omitted.TemplateID != template.SimpleA4HW {
		t.Fatalf("省略 template_id 时 = %q，期望当前模板 %q", omitted.TemplateID, template.SimpleA4HW)
	}

	// 显式指定已注册模板 → 按指定落库（桌面允许为历史单补建）。
	body := `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,` +
		`"attachments":1,"template_id":"standard-a4-rb"}`
	rec := env.postSlip(body, loopbackAddr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var explicit slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &explicit); err != nil {
		t.Fatal(err)
	}
	if explicit.TemplateID != template.StandardA4RB || explicit.TemplateName != "标准粘贴单（报销人）" || len(explicit.Fields) != 5 {
		t.Fatalf("桌面端显式模板未生效：%+v", explicit)
	}

	// 未注册模板 → 400 invalid_template，不落库。
	for _, id := range []string{"green-a4", "classic-a4", "fancy", " "} {
		rec := env.postSlip(`{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,`+
			`"attachments":1,"extra":{"witness":"李四"},"template_id":"`+id+`"}`, loopbackAddr)
		if id == " " {
			// 纯空白视为省略，用当前模板。
			if rec.Code != http.StatusCreated {
				t.Fatalf("空白 template_id status = %d, body = %s", rec.Code, rec.Body.String())
			}
			continue
		}
		wantError(t, rec, http.StatusBadRequest, "invalid_template")
	}
	if got := listSlips(t, env, "", loopbackAddr); len(got) != 3 {
		t.Fatalf("落库数量 = %d，期望 3（省略 1 + 显式 1 + 空白 1）", len(got))
	}
}

// TestSlipKeepsItsTemplateAfterSwitch 切换当前模板只影响之后新建的单子：
// 已建的单子永远按自己的模板渲染与返回字段。
func TestSlipKeepsItsTemplateAfterSwitch(t *testing.T) {
	env := newTestEnv(t)
	photo := env.createSlip("购买办公用品", "张三", "desktop", loopbackAddr)
	if rec := env.do(newJSONPut("/api/settings/template", `{"template":"standard-a4-rb"}`, loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("PUT template status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+photo.ID, "", lanAddr))
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TemplateID != template.SimpleA4HW || len(got.Fields) != 6 {
		t.Fatalf("切换后旧单模板被改写：%+v", got)
	}
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+photo.ID+"/pdf", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.last.TemplateID != template.SimpleA4HW {
		t.Fatalf("渲染器模板 = %q，期望旧单自己的 %q", env.pdf.last.TemplateID, template.SimpleA4HW)
	}
}

// TestCreateSlipInvalidAmountAndDate 覆盖金额/日期非法输入的 400 错误码。
func TestCreateSlipInvalidAmountAndDate(t *testing.T) {
	env := newTestEnv(t)
	const prefix = `{"summary":"购买办公用品","handler":"张三","source":"desktop","attachments":2,"extra":{"witness":"李四"}`
	cases := []struct {
		name string
		body string
		code string
	}{
		{"负数金额", prefix + `,"amount_cents":-1}`, "invalid_amount"},
		{"零金额", prefix + `,"amount_cents":0}`, "invalid_amount"},
		{"缺金额", prefix + `}`, "invalid_amount"},
		// 边界由 slip.AmountMaxCents 派生：上限 + 1 分被拒。
		{"超额金额", prefix + fmt.Sprintf(`,"amount_cents":%d}`, slip.AmountMaxCents+1), "invalid_amount"},
		// 旧上限 10 亿元现在已超出校验上限。
		{"旧上限 10 亿元", prefix + `,"amount_cents":100000000000}`, "invalid_amount"},
		{"日期格式错误", prefix + `,"amount_cents":100,"slip_date":"2026/12/03"}`, "invalid_date"},
		{"不存在的日期", prefix + `,"amount_cents":100,"slip_date":"2026-02-31"}`, "invalid_date"},
		{"日期超出范围", prefix + `,"amount_cents":100,"slip_date":"1899-12-31"}`, "invalid_date"},
		{"金额类型错误", prefix + `,"amount_cents":"12.34"}`, "invalid_json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantError(t, env.postSlip(tc.body, lanAddr), http.StatusBadRequest, tc.code)
		})
	}

	// 以上请求都不应落库。
	if rec := env.do(newRequest(http.MethodGet, "/api/slips", "", loopbackAddr)); rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	if got := listSlips(t, env, "", loopbackAddr); len(got) != 0 {
		t.Fatalf("非法输入不应落库，实际 %d 张", len(got))
	}
}

func TestCreateSlipRequiresJSONContentType(t *testing.T) {
	env := newTestEnv(t)
	req := newRequest(http.MethodPost, "/api/slips",
		`{"summary":"购买办公用品","handler":"张三","source":"desktop"}`, lanAddr)
	req.Header.Set("Content-Type", "text/plain")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")
}

// TestCreateSlipRejectsMissingContentType 覆盖 O-1：浏览器跨站 no-cors
// fetch 可用无类型 Blob 发出不带 Content-Type 的简单 POST，必须 415 且不落库。
func TestCreateSlipRejectsMissingContentType(t *testing.T) {
	env := newTestEnv(t)
	req := newRequest(http.MethodPost, "/api/slips",
		`{"summary":"购买办公用品","handler":"张三","source":"desktop"}`, loopbackAddr)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://evil.example")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")

	if got := listSlips(t, env, "", loopbackAddr); len(got) != 0 {
		t.Fatalf("跨站简单请求不应建单，实际 %d 张", len(got))
	}
}

// TestCreateSlipValidationErrorCodes 覆盖建单校验的细化错误码与可直接
// 展示的中文 detail：summary_too_short / attachments_required /
// field_required / invalid_request。
func TestCreateSlipValidationErrorCodes(t *testing.T) {
	env := newTestEnv(t)
	cases := []struct {
		name   string
		body   string
		status int
		code   string
		detail string
	}{
		{
			name:   "摘要 5 个有效字",
			body:   `{"summary":"购买办公用","handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "summary_too_short", detail: "至少要 6 个字",
		},
		{
			name:   "摘要 5 个字加全角空格",
			body:   `{"summary":"购　买　办　公　用","handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "summary_too_short", detail: "至少要 6 个字",
		},
		{
			name:   "摘要 5 个字加换行",
			body:   `{"summary":"购\n买\n办\n公\n用","handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "summary_too_short", detail: "至少要 6 个字",
		},
		{
			name:   "摘要为空",
			body:   `{"handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "invalid_request", detail: "摘要不能为空",
		},
		{
			name:   "缺经办人",
			body:   `{"summary":"购买办公用品","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "invalid_request", detail: "经办人不能为空",
		},
		{
			name:   "非法来源",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"web","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "invalid_request", detail: "来源必须是",
		},
		{
			name:   "缺附件数",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "attachments_required", detail: "附件数不能为空",
		},
		{
			name:   "附件数为负",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"attachments":-1,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "attachments_required", detail: "允许 0–9999",
		},
		{
			name:   "附件数超上限",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"attachments":10000,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "attachments_required", detail: "允许 0–9999",
		},
		{
			name:   "缺证明人",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"attachments":2}`,
			status: http.StatusBadRequest, code: "field_required", detail: "证明人",
		},
		{
			name:   "证明人纯空白",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"　 "}}`,
			status: http.StatusBadRequest, code: "field_required", detail: "证明人",
		},
		{
			name:   "证明人过长",
			body:   `{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"` + strings.Repeat("王", 21) + `"}}`,
			status: http.StatusBadRequest, code: "field_too_long", detail: "最多 20 个",
		},
		{
			name:   "经办人过长",
			body:   `{"summary":"购买办公用品","handler":"` + strings.Repeat("张", 21) + `","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`,
			status: http.StatusBadRequest, code: "field_too_long", detail: "经办人最多 20 个字",
		},
		{
			name:   "坏 JSON",
			body:   `{`,
			status: http.StatusBadRequest, code: "invalid_json",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.postSlip(tc.body, lanAddr)
			wantError(t, rec, tc.status, tc.code)
			if tc.detail != "" {
				if got := decodeError(t, rec).Detail; !strings.Contains(got, tc.detail) {
					t.Fatalf("detail = %q，期望包含 %q", got, tc.detail)
				}
			}
		})
	}

	// 摘要恰好 6 个有效字（加全角空格）通过。
	ok := `{"summary":"购　买　办　公　用　品","handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"}}`
	if rec := env.postSlip(ok, lanAddr); rec.Code != http.StatusCreated {
		t.Fatalf("6 个有效字应通过：status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := listSlips(t, env, "", loopbackAddr); len(got) != 1 {
		t.Fatalf("只有合法请求应落库，实际 %d 张", len(got))
	}
}

// TestCreateSlipSummaryMaxLength 覆盖摘要长度上限的边界：slip.SummaryMaxRunes 是
// 唯一来源——恰好 120 个字通过，121 个字以 400 field_too_long 拒绝且不落库。
func TestCreateSlipSummaryMaxLength(t *testing.T) {
	env := newTestEnv(t)
	const prefix = `{"handler":"张三","source":"desktop","amount_cents":100,"attachments":2,"extra":{"witness":"李四"},"summary":"`

	atMax := prefix + strings.Repeat("摘", slip.SummaryMaxRunes) + `"}`
	if rec := env.postSlip(atMax, lanAddr); rec.Code != http.StatusCreated {
		t.Fatalf("%d 个字应通过：status = %d, body = %s", slip.SummaryMaxRunes, rec.Code, rec.Body.String())
	}

	tooLong := prefix + strings.Repeat("摘", slip.SummaryMaxRunes+1) + `"}`
	rec := env.postSlip(tooLong, lanAddr)
	wantError(t, rec, http.StatusBadRequest, "field_too_long")
	detail := decodeError(t, rec).Detail
	for _, want := range []string{"最多 120 个字", "当前 121 个字"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("detail = %q，期望包含 %q", detail, want)
		}
	}

	// 被拒的请求不落库：只有恰好 120 个字的那一张。
	if got := listSlips(t, env, "", loopbackAddr); len(got) != 1 {
		t.Fatalf("只有 120 个字的请求应落库，实际 %d 张", len(got))
	}
}

func TestCreateSlipBodyTooLarge(t *testing.T) {
	env := newTestEnv(t)
	big := strings.Repeat("a", maxRequestBody+100)
	body := `{"summary":"` + big + `","handler":"y","source":"desktop"}`
	req := newRequest(http.MethodPost, "/api/slips", body, lanAddr)
	req.Header.Set("Content-Type", "application/json")
	wantError(t, env.do(req), http.StatusRequestEntityTooLarge, "body_too_large")
}

// listSlips 调用列表接口并返回解析结果。
func listSlips(t *testing.T, env *testEnv, query, remote string) []slipJSON {
	t.Helper()
	rec := env.do(newRequest(http.MethodGet, "/api/slips"+query, "", remote))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Slips []slipJSON `json:"slips"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Slips
}

func TestListSlips(t *testing.T) {
	env := newTestEnv(t)
	active := env.createSlip("第一条粘贴单", "甲", "desktop", loopbackAddr)
	voided := env.createSlip("第二条粘贴单", "乙", "mobile", lanAddr)

	req := newAdminPost("/api/slips/"+voided.ID+"/void", loopbackAddr)
	if rec := env.do(req); rec.Code != http.StatusOK {
		t.Fatalf("void status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 默认（无 status）返回全部，新→旧。
	all := listSlips(t, env, "", loopbackAddr)
	if len(all) != 2 {
		t.Fatalf("len(all) = %d, want 2", len(all))
	}
	if all[0].ID != voided.ID || all[1].ID != active.ID {
		t.Fatalf("order = %s,%s, want %s,%s", all[0].ID, all[1].ID, voided.ID, active.ID)
	}

	// 按状态筛选。
	if got := listSlips(t, env, "?status=active", loopbackAddr); len(got) != 1 || got[0].ID != active.ID {
		t.Fatalf("active filter = %+v", got)
	}
	if got := listSlips(t, env, "?status=voided", loopbackAddr); len(got) != 1 || got[0].ID != voided.ID {
		t.Fatalf("voided filter = %+v", got)
	}

	// 非法状态 → 400。
	rec := env.do(newRequest(http.MethodGet, "/api/slips?status=weird", "", loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_request")
}

func TestListSlipsLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/slips", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

func TestGetSlip(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "经办", "mobile", lanAddr)

	// 手机端可直接查看自己提交的记录。
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Summary != "购买办公用品" {
		t.Fatalf("got %+v", got)
	}

	// 格式合法但不存在 → 404。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/PS-20261204-9999", "", lanAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")

	// 当日序号超过 9999 后 ID 会有 5 位序号：格式仍须合法，
	// 走到 not_found 而不是 invalid_id。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/PS-20261204-10000", "", lanAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")

	// 非法 ID → 400。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/abc", "", lanAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_id")
}

func TestSlipPDF(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("购买办公用品", "经办人", "mobile", lanAddr)

	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("Content-Type = %q", ct)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "inline") || !strings.Contains(cd, created.ID+".pdf") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if got, want := rec.Body.String(), "%PDF-1.7 stub"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	// 渲染器收到的正是落库的模板、摘要/经办人、附件数与专有字段。
	last := env.pdf.last
	if last.TemplateID != template.SimpleA4HW || last.Summary != "购买办公用品" || last.Handler != "经办人" {
		t.Fatalf("renderer input = %+v", last)
	}
	if last.Attachments == nil || *last.Attachments != 2 || last.Extra[template.FieldWitness] != "李四" {
		t.Fatalf("renderer input 缺少附件数/专有字段：%+v", last)
	}

	// ?download=1 走附件下载。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf?download=1", "", lanAddr))
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatalf("download Content-Disposition = %q", cd)
	}

	// 不存在 → 404；非法 ID → 400。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/PS-20261204-9999/pdf", "", lanAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = env.do(newRequest(http.MethodGet, "/api/slips/abc/pdf", "", lanAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_id")

	// 渲染失败 → 500。
	env.pdf.err = errors.New("boom")
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr))
	wantError(t, rec, http.StatusInternalServerError, "pdf_render_failed")
}

// TestSlipPDFInjectsLabelOverrides PDF 按该单模板注入标签覆盖；未覆盖的
// 字段不出现在覆盖表里（绘制器回退模板默认标签）。两模板都覆盖到，date 与
// 其它字段走同一条注入路径——纸面日期标签要变，渲染器必须先收到 date 覆盖。
func TestSlipPDFInjectsLabelOverrides(t *testing.T) {
	env := newTestEnv(t)

	// 桌面端建单可指定模板：simple-a4-hw 与 standard-a4-rb 各一张。
	photo := env.createSlipBody(
		`{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":123456,"attachments":2,"extra":{"witness":"李四"}}`,
		loopbackAddr)
	scan := env.createSlipBody(
		`{"summary":"购买办公用品","handler":"张三","source":"desktop","template_id":"standard-a4-rb","amount_cents":123456,"attachments":2}`,
		loopbackAddr)
	if photo.TemplateID != template.SimpleA4HW || scan.TemplateID != template.StandardA4RB {
		t.Fatalf("建单模板 = %q / %q，期望 simple-a4-hw / standard-a4-rb", photo.TemplateID, scan.TemplateID)
	}

	// 两模板各写一份含 date 的覆盖表。
	rec := env.do(newJSONPut("/api/settings/template-labels",
		`{"template":"simple-a4-hw","labels":{"handler":"报销人","witness":"核证人","date":"填单日期"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels(simple-a4-hw) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = env.do(newJSONPut("/api/settings/template-labels",
		`{"template":"standard-a4-rb","labels":{"handler":"负责人","date":"填单日期"}}`, loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT labels(standard-a4-rb) status = %d, body = %s", rec.Code, rec.Body.String())
	}

	for _, c := range []struct {
		name  string
		id    string
		want  map[string]string
		bound string
	}{
		{"simple-a4-hw", photo.ID, map[string]string{
			template.FieldHandler: "报销人", template.FieldWitness: "核证人", template.FieldDate: "填单日期",
		}, template.SimpleA4HW},
		{"standard-a4-rb", scan.ID, map[string]string{
			template.FieldHandler: "负责人", template.FieldDate: "填单日期",
		}, template.StandardA4RB},
	} {
		rec = env.do(newRequest(http.MethodGet, "/api/slips/"+c.id+"/pdf", "", lanAddr))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：pdf status = %d, body = %s", c.name, rec.Code, rec.Body.String())
		}
		if env.pdf.last.TemplateID != c.bound {
			t.Fatalf("%s：渲染器模板 = %q，期望 %q", c.name, env.pdf.last.TemplateID, c.bound)
		}
		got := env.pdf.last.Labels
		if len(got) != len(c.want) {
			t.Fatalf("%s：渲染器 Labels = %v，期望 %v", c.name, got, c.want)
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%s：渲染器 Labels[%q] = %q，期望 %q", c.name, k, got[k], v)
			}
		}

		// API 表示里的 fields 也应用了覆盖（含 date）：表单与纸面同源。
		rec = env.do(newRequest(http.MethodGet, "/api/slips/"+c.id, "", lanAddr))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：GET slip status = %d, body = %s", c.name, rec.Code, rec.Body.String())
		}
		var view slipJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatalf("%s：decode slip: %v", c.name, err)
		}
		for _, f := range view.Fields {
			if f.Key == template.FieldDate && f.Label != "填单日期" {
				t.Errorf("%s：fields 里 date 的标签 = %q，期望 填单日期", c.name, f.Label)
			}
		}
	}

	// 清除覆盖后，渲染器不再收到任何覆盖。
	for _, id := range []string{template.SimpleA4HW, template.StandardA4RB} {
		rec = env.do(newJSONPut("/api/settings/template-labels", `{"template":"`+id+`","labels":{}}`, loopbackAddr))
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT labels(空, %s) status = %d, body = %s", id, rec.Code, rec.Body.String())
		}
	}
	for _, c := range []struct{ name, id string }{{"simple-a4-hw", photo.ID}, {"standard-a4-rb", scan.ID}} {
		rec = env.do(newRequest(http.MethodGet, "/api/slips/"+c.id+"/pdf", "", lanAddr))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：pdf status = %d, body = %s", c.name, rec.Code, rec.Body.String())
		}
		if got := env.pdf.last.Labels; len(got) != 0 {
			t.Fatalf("%s：清除覆盖后渲染器 Labels = %v，期望空", c.name, got)
		}
	}
}

func TestVoidSlip(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("待作废粘贴单", "经办", "desktop", loopbackAddr)

	rec := env.do(newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "voided" || got.VoidedAt == nil {
		t.Fatalf("voided slip = %+v", got)
	}

	// 重复作废 → 409。
	rec = env.do(newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr))
	wantError(t, rec, http.StatusConflict, "not_active")

	// 不存在 → 404；非法 ID → 400。
	rec = env.do(newAdminPost("/api/slips/PS-20261204-9999/void", loopbackAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = env.do(newAdminPost("/api/slips/abc/void", loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_id")
}

func TestVoidSlipLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("待作废粘贴单", "经办", "desktop", loopbackAddr)

	rec := env.do(newRequest(http.MethodPost, "/api/slips/"+created.ID+"/void", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")

	// 局域网请求被拒后，记录必须仍是有效状态。
	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
}

func TestVoidSlipRejectsFormContentType(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("待作废粘贴单", "经办", "desktop", loopbackAddr)

	// 跨站 HTML 表单可发出无预检的 POST；表单类型必须被拒绝，避免被伪造作废。
	req := newRequest(http.MethodPost, "/api/slips/"+created.ID+"/void", "x=1", loopbackAddr)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")

	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
}

// TestCreateSlipAtAmountMax 覆盖金额上限本身：恰好等于 slip.AmountMaxCents 的
// 金额被接受，amount_upper 由 rmb.Upper 派生，且 rmb.Cells 的 11 个大写格位
// 全部有字（1601 版格位最高到亿位，整数部分 9 位恰好完整呈现）。
func TestCreateSlipAtAmountMax(t *testing.T) {
	env := newTestEnv(t)
	body := fmt.Sprintf(`{"summary":"购买办公用品","handler":"张三","source":"desktop","amount_cents":%d,`+
		`"attachments":2,"extra":{"witness":"李四"}}`, slip.AmountMaxCents)
	created := env.createSlipBody(body, lanAddr)

	if created.AmountCents == nil || *created.AmountCents != slip.AmountMaxCents {
		t.Fatalf("amount_cents = %v，期望 %d", created.AmountCents, slip.AmountMaxCents)
	}
	const wantUpper = "玖亿玖仟玖佰玖拾玖万玖仟玖佰玖拾玖元玖角玖分"
	if created.AmountUpper != wantUpper {
		t.Fatalf("amount_upper = %q，期望 %q", created.AmountUpper, wantUpper)
	}
	cells := rmb.Cells(*created.AmountCents)
	for i, c := range cells {
		if c == "" {
			t.Fatalf("rmb.Cells(%d) = %#v，格位 %d（%s）不应为空", *created.AmountCents, cells, i, rmb.CellUnits[i])
		}
	}

	// PDF 渲染路径拿到的也是上限金额。
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if env.pdf.last.AmountCents == nil || *env.pdf.last.AmountCents != slip.AmountMaxCents {
		t.Fatalf("渲染器 AmountCents = %v，期望 %d", env.pdf.last.AmountCents, slip.AmountMaxCents)
	}
}

// TestAdminPostRequiresJSONContentType 覆盖 CSRF 加固的核心契约：浏览器
// 跨站 no-cors POST 无 body、无 Content-Type，属于不触发预检的简单请求；
// 作废/打印/另存三个管理 POST 必须直接 415，且不产生任何状态变化。
func TestAdminPostRequiresJSONContentType(t *testing.T) {
	fake := &fakeDesktop{canSave: true}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	created := env.createSlip("待作废粘贴单", "经办", "desktop", loopbackAddr)

	for _, suffix := range []string{"/void", "/print", "/save"} {
		rec := env.do(newRequest(http.MethodPost, "/api/slips/"+created.ID+suffix, "", loopbackAddr))
		wantError(t, rec, http.StatusUnsupportedMediaType, "json_required")
	}

	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
	if fake.printed != nil || fake.savedData != nil {
		t.Fatal("desktop actions must not run without Content-Type: application/json")
	}
}
