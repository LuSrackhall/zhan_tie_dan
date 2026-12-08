package slip

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// validDraft 返回一张各字段都合法的草稿，测试只改关心的字段。
func validDraft() Draft {
	amount := int64(123456)
	attachments := 3
	slipDate := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	return Draft{
		TemplateID:  template.SimpleA4HW,
		Summary:     "购买办公用品",
		Handler:     "张三",
		Source:      SourceDesktop,
		AmountCents: &amount,
		SlipDate:    &slipDate,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四"},
	}
}

// withTemplate 把草稿切到指定模板；simple-a4-hw 的专有字段 witness 在其他模板下
// 是未知 key，Normalize 时被丢弃（见 TestNormalizeDropsUndeclaredExtraKeys）。
func withTemplate(d Draft, id string) Draft {
	d.TemplateID = id
	return d
}

// TestNormalizeDropsUndeclaredExtraKeys 锁定建单路径的专有字段过滤：只保留
// 草稿绑定模板声明的字段；别的模板的专有字段与未知 key 一律丢弃，空值条目
// 照旧丢弃。模板未知时原样保留（交由 Validate 报错）。
func TestNormalizeDropsUndeclaredExtraKeys(t *testing.T) {
	cases := []struct {
		name       string
		templateID string
		extra      map[string]string
		want       map[string]string
	}{
		{
			name:       "simple-a4-hw 保留 witness",
			templateID: template.SimpleA4HW,
			extra:      map[string]string{template.FieldWitness: " 李四 "},
			want:       map[string]string{template.FieldWitness: "李四"},
		},
		{
			name:       "simple-a4-hw 丢弃未知 key",
			templateID: template.SimpleA4HW,
			extra:      map[string]string{template.FieldWitness: "李四", "future_field": "x"},
			want:       map[string]string{template.FieldWitness: "李四"},
		},
		{
			name:       "standard-a4-rb 丢弃 witness",
			templateID: template.StandardA4RB,
			extra:      map[string]string{template.FieldWitness: "李四"},
			want:       nil,
		},
		{
			name:       "未知模板原样保留",
			templateID: "green-a4",
			extra:      map[string]string{template.FieldWitness: "李四", "future_field": "x"},
			want:       map[string]string{template.FieldWitness: "李四", "future_field": "x"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validDraft()
			d.TemplateID = tc.templateID
			d.Extra = tc.extra
			n := d.Normalize()
			if !reflect.DeepEqual(n.Extra, tc.want) {
				t.Fatalf("Normalize().Extra = %v，期望 %v", n.Extra, tc.want)
			}
		})
	}
}

// coreKeys 是全部公共字段的 key：它们各有顶层列，不经 extra 存储。
var coreKeys = []string{
	template.FieldDate,
	template.FieldSummary,
	template.FieldAmount,
	template.FieldHandler,
	template.FieldAttachments,
}

// TestNormalizeDropsCoreExtraKeys 锁定公共字段的 key 不进 extra：两个模板都
// 声明了这些字段（Core: true），但值各有顶层列。留在 extra 里会让同一份数据
// 有两个来源、绕过顶层的长度校验，并让单据响应随请求体膨胀。顶层值不受影响。
func TestNormalizeDropsCoreExtraKeys(t *testing.T) {
	huge := strings.Repeat("字", 200_000)
	for _, templateID := range []string{template.SimpleA4HW, template.StandardA4RB} {
		// standard-a4-rb 不声明 witness：专有字段按模板而定，核心 key 的丢弃
		// 规则与模板无关。
		wantExtra := map[string]string{template.FieldWitness: "李四"}
		if templateID == template.StandardA4RB {
			wantExtra = nil
		}
		for _, key := range coreKeys {
			t.Run(templateID+"/"+key, func(t *testing.T) {
				d := validDraft()
				d.TemplateID = templateID
				// 与专有字段同单提交，核心 key 单独被丢弃、专有字段保留。
				d.Extra = map[string]string{template.FieldWitness: "李四", key: huge}
				n := d.Normalize()
				if _, ok := n.Extra[key]; ok {
					t.Fatalf("Normalize() 保留了公共字段 key %q：%v", key, n.Extra)
				}
				if !reflect.DeepEqual(n.Extra, wantExtra) {
					t.Fatalf("Normalize().Extra = %v，期望 %v", n.Extra, wantExtra)
				}
				// 顶层值原样保留，且没被 extra 里的同名 key 覆盖。
				if n.Summary != d.Summary || n.Handler != d.Handler {
					t.Fatalf("Normalize() 改动了顶层字段：%+v", n)
				}
				// 调用方的 map 不被改动。
				if d.Extra[key] != huge {
					t.Fatalf("Normalize() 改动了调用方的 Extra")
				}
			})
		}
	}

	// 只带核心 key 时 Extra 归零（nil），建单照常通过（standard-a4-rb 无必填专有字段）。
	d := validDraft()
	d.TemplateID = template.StandardA4RB
	d.Extra = map[string]string{template.FieldSummary: huge, template.FieldHandler: "王五"}
	n := d.Normalize()
	if n.Extra != nil {
		t.Fatalf("Normalize().Extra = %v，期望 nil", n.Extra)
	}
	if err := n.Validate(); err != nil {
		t.Fatalf("Validate() = %v，期望通过", err)
	}
}

// TestHandlerMaxLength 覆盖经办人的服务端长度上限：按码点计、空白也算字
// （首尾空白已由 Normalize 去除）。恰好 20 个字通过，21 个字以
// ErrFieldTooLong 拒绝；emoji 按码点计。
func TestHandlerMaxLength(t *testing.T) {
	cases := []struct {
		name    string
		handler string
		wantErr bool
	}{
		{"20 个字", strings.Repeat("张", NameMaxRunes), false},
		{"21 个字", strings.Repeat("张", NameMaxRunes+1), true},
		{"20 个字加首尾空白", "  " + strings.Repeat("张", NameMaxRunes) + "　", false},
		{"21 个字加首尾空白", "  " + strings.Repeat("张", NameMaxRunes+1) + "　", true},
		{"20 个表情", strings.Repeat("😀", NameMaxRunes), false},
		{"21 个表情", strings.Repeat("😀", NameMaxRunes+1), true},
		{"20 个字含中间空白", strings.Repeat("张 ", NameMaxRunes/2), false},
		{"21 个字含中间空白", strings.Repeat("张 ", NameMaxRunes/2) + "张", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validDraft()
			d.Handler = tc.handler
			err := d.Normalize().Validate()
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("Validate() = %v，期望通过", err)
				}
				return
			}
			if !errors.Is(err, ErrFieldTooLong) {
				t.Fatalf("Validate() = %v，期望 errors.Is ErrFieldTooLong", err)
			}
			for _, want := range []string{"经办人最多 20 个字", "当前 21 个字"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("错误信息应说明「%s」：%v", want, err)
				}
			}
		})
	}
}

func TestDraftNormalizeAndValidate(t *testing.T) {
	amount := int64(123456)
	attachments := 2
	slipDate := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	d := Draft{
		TemplateID:  "  " + template.SimpleA4HW + "  ",
		Summary:     "  购买办公用品  ",
		Handler:     " 张三 ",
		Source:      " Desktop ",
		AmountCents: &amount,
		SlipDate:    &slipDate,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "  李四  ", template.FieldSummary: "   "},
	}
	n := d.Normalize()
	if n.TemplateID != template.SimpleA4HW || n.Summary != "购买办公用品" || n.Handler != "张三" || n.Source != SourceDesktop {
		t.Fatalf("Normalize() = %+v，期望修剪空白且来源转小写", n)
	}
	if n.AmountCents != d.AmountCents || n.SlipDate != d.SlipDate || n.Attachments != d.Attachments {
		t.Fatalf("Normalize() 丢失金额/日期/附件数：%+v", n)
	}
	if got := n.Extra[template.FieldWitness]; got != "李四" {
		t.Fatalf("Normalize() 未修剪专有字段值：%q", got)
	}
	if _, ok := n.Extra[template.FieldSummary]; ok {
		t.Fatalf("Normalize() 应丢弃公共字段 key：%v", n.Extra)
	}
	if err := n.Validate(); err != nil {
		t.Fatalf("Validate() = %v，期望通过", err)
	}

	// Normalize 不改动调用方的 map。
	if d.Extra[template.FieldWitness] != "  李四  " {
		t.Fatalf("Normalize() 改动了调用方的 Extra：%v", d.Extra)
	}
}

func TestDraftValidateRejects(t *testing.T) {
	neg := int64(-1)
	zero := int64(0)
	tooMuch := AmountMaxCents + 1
	negAttachments := -1
	tooManyAttachments := AttachmentsMax + 1
	tooEarly := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	tooLate := time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		mutate func(*Draft)
		want   error
	}{
		{"未知模板", func(d *Draft) { d.TemplateID = "green-a4" }, ErrInvalidTemplate},
		{"空模板", func(d *Draft) { d.TemplateID = "" }, ErrInvalidTemplate},
		{"空摘要", func(d *Draft) { d.Summary = "  " }, ErrSummaryRequired},
		{"摘要只有空白", func(d *Draft) { d.Summary = "　　 \t\n" }, ErrSummaryRequired},
		{"摘要过长", func(d *Draft) { d.Summary = strings.Repeat("摘", SummaryMaxRunes+1) }, ErrSummaryTooLong},
		{"空经办人", func(d *Draft) { d.Handler = "\t\n" }, ErrHandlerRequired},
		{"经办人过长", func(d *Draft) { d.Handler = strings.Repeat("张", NameMaxRunes+1) }, ErrFieldTooLong},
		{"未知来源", func(d *Draft) { d.Source = "web" }, ErrInvalidSource},
		{"空来源", func(d *Draft) { d.Source = "" }, ErrInvalidSource},
		{"缺金额", func(d *Draft) { d.AmountCents = nil }, ErrInvalidAmount},
		{"零金额", func(d *Draft) { d.AmountCents = &zero }, ErrInvalidAmount},
		{"负数金额", func(d *Draft) { d.AmountCents = &neg }, ErrInvalidAmount},
		{"超额金额", func(d *Draft) { d.AmountCents = &tooMuch }, ErrInvalidAmount},
		{"过早日期", func(d *Draft) { d.SlipDate = &tooEarly }, ErrInvalidDate},
		{"过晚日期", func(d *Draft) { d.SlipDate = &tooLate }, ErrInvalidDate},
		{"缺附件数", func(d *Draft) { d.Attachments = nil }, ErrAttachmentsRequired},
		{"负附件数", func(d *Draft) { d.Attachments = &negAttachments }, ErrInvalidAttachments},
		{"超额附件数", func(d *Draft) { d.Attachments = &tooManyAttachments }, ErrInvalidAttachments},
		{"缺证明人", func(d *Draft) { d.Extra = nil }, ErrFieldRequired},
		{"空白证明人", func(d *Draft) { d.Extra = map[string]string{template.FieldWitness: "　 "} }, ErrFieldRequired},
		{"证明人过长", func(d *Draft) {
			d.Extra = map[string]string{template.FieldWitness: strings.Repeat("王", NameMaxRunes+1)}
		}, ErrFieldTooLong},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validDraft()
			tc.mutate(&d)
			if err := d.Normalize().Validate(); !errors.Is(err, tc.want) {
				t.Fatalf("Validate() = %v，期望 errors.Is %v", err, tc.want)
			}
		})
	}
}

// TestDraftValidateAmountBoundaries 钉死金额上限的边界：恰好等于
// AmountMaxCents（999,999,999.99 元）合法，+1 分即非法；上限 +1 与旧上限
// 10 亿元都落在非法一侧。整数部分最多 9 位是 1601 版 11 个大写格位能完整
// 呈现大写的前提。
func TestDraftValidateAmountBoundaries(t *testing.T) {
	if AmountMaxCents != 99_999_999_999 {
		t.Fatalf("AmountMaxCents = %d，期望 99999999999", AmountMaxCents)
	}
	base := validDraft()
	accept := []int64{1, AmountMaxCents - 1, AmountMaxCents}
	for _, cents := range accept {
		amount := cents
		d := base
		d.AmountCents = &amount
		if err := d.Normalize().Validate(); err != nil {
			t.Fatalf("Validate(amount=%d) = %v，期望通过", cents, err)
		}
	}
	reject := []int64{-1, AmountMaxCents + 1, 100_000_000_000}
	for _, cents := range reject {
		amount := cents
		d := base
		d.AmountCents = &amount
		if err := d.Normalize().Validate(); !errors.Is(err, ErrInvalidAmount) {
			t.Fatalf("Validate(amount=%d) = %v，期望 errors.Is ErrInvalidAmount", cents, err)
		}
	}
}

// TestDraftValidateAcceptsBoundaries 锁定各范围的两端：金额 1 分与上限、
// 附件数 0 与上限、证明人与经办人恰好 20 字、standard-a4-rb 不要求 witness。
func TestDraftValidateAcceptsBoundaries(t *testing.T) {
	minAmount := int64(1)
	maxAmount := AmountMaxCents
	noAttachments := 0
	maxAttachments := AttachmentsMax

	cases := []struct {
		name   string
		mutate func(*Draft)
	}{
		{"最小金额", func(d *Draft) { d.AmountCents = &minAmount }},
		{"最大金额", func(d *Draft) { d.AmountCents = &maxAmount }},
		{"零附件", func(d *Draft) { d.Attachments = &noAttachments }},
		{"最大附件数", func(d *Draft) { d.Attachments = &maxAttachments }},
		{"经办人 20 字", func(d *Draft) { d.Handler = strings.Repeat("张", NameMaxRunes) }},
		{"证明人 20 字", func(d *Draft) {
			d.Extra = map[string]string{template.FieldWitness: strings.Repeat("王", NameMaxRunes)}
		}},
		{"摘要 120 字", func(d *Draft) { d.Summary = strings.Repeat("摘", SummaryMaxRunes) }},
		{"无日期（store 补当天）", func(d *Draft) { d.SlipDate = nil }},
		{"standard-a4-rb 无 witness", func(d *Draft) {
			d.TemplateID = template.StandardA4RB
			d.Extra = nil
		}},
		{"standard-a4-rb 携带 witness（建单时丢弃）", func(d *Draft) {
			d.TemplateID = template.StandardA4RB
			d.Extra = map[string]string{template.FieldWitness: "李四"}
		}},
		{"未知专有 key（建单时丢弃）", func(d *Draft) {
			d.Extra = map[string]string{template.FieldWitness: "李四", "future_field": "x"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validDraft()
			tc.mutate(&d)
			n := d.Normalize()
			if err := n.Validate(); err != nil {
				t.Fatalf("Validate() = %v，期望通过", err)
			}
			for key := range n.Extra {
				f, ok := template.Field(mustTemplate(t, n.TemplateID), key)
				if !ok {
					t.Fatalf("Normalize() 保留了模板 %s 未声明的 key %q：%v", n.TemplateID, key, n.Extra)
				}
				if f.Core {
					t.Fatalf("Normalize() 保留了公共字段 key %q：%v", key, n.Extra)
				}
			}
		})
	}
}

// mustTemplate 按 ID 取模板，测试里用于核对字段声明。
func mustTemplate(t *testing.T, id string) template.Template {
	t.Helper()
	tmpl, ok := template.Get(id)
	if !ok {
		t.Fatalf("template.Get(%q) 不存在", id)
	}
	return tmpl
}

// TestSummaryMinLength 覆盖摘要最短长度：空白、全角空格与换行不计入有效
// 字数；5 个有效字符被拒，6 个通过。
func TestSummaryMinLength(t *testing.T) {
	cases := []struct {
		name    string
		summary string
		wantErr error
	}{
		{"5 个字", "购买办公用", ErrSummaryTooShort},
		{"6 个字", "购买办公用品", nil},
		{"5 个字加半角空格", "购 买 办 公 用", ErrSummaryTooShort},
		{"5 个字加全角空格", "购\u3000买\u3000办\u3000公\u3000用", ErrSummaryTooShort},
		{"5 个字加换行与制表符", "购\n买\t办\r公\n用", ErrSummaryTooShort},
		{"6 个字加全角空格", "购\u3000买\u3000办\u3000公\u3000用\u3000品", nil},
		{"5 个字加不换行空格", "购\u00a0买\u00a0办\u00a0公\u00a0用", ErrSummaryTooShort},
		// 零宽空格（U+200B）在 Unicode 里不是空白，按有效字符计；这条锁定
		// 当前口径，前端计数不应把它算作空白。
		{"4 个字加零宽空格", "购买办公\u200b", ErrSummaryTooShort},
		{"5 个字加零宽空格", "购买办公用\u200b", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validDraft()
			d.Summary = tc.summary
			err := d.Normalize().Validate()
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("Validate() = %v，期望通过", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() = %v，期望 errors.Is %v", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), "至少要 6 个字") {
				t.Fatalf("错误信息应说明「至少要 6 个字」：%v", err)
			}
		})
	}
}

// TestSummaryMaxLength 覆盖摘要长度上限：按码点计、空白也算字（首尾空白已由
// Normalize 去除）。恰好 120 个字通过，121 个字被拒。下限按有效字数、上限按
// 总字数，两条规则各管各的。
func TestSummaryMaxLength(t *testing.T) {
	cases := []struct {
		name    string
		summary string
		wantErr error
	}{
		{"120 个字", strings.Repeat("摘", SummaryMaxRunes), nil},
		{"121 个字", strings.Repeat("摘", SummaryMaxRunes+1), ErrSummaryTooLong},
		{"120 个字含换行", strings.Repeat("摘\n", SummaryMaxRunes/2), nil},
		{"121 个字含换行", strings.Repeat("摘\n", SummaryMaxRunes/2) + "摘", ErrSummaryTooLong},
		{"中间空白计入上限", strings.Repeat("摘 ", SummaryMaxRunes/2) + "摘", ErrSummaryTooLong},
		{"首尾空白不计入", " " + strings.Repeat("摘", SummaryMaxRunes) + "　", nil},
		// 上限按码点计、不按 UTF-16 码元或字素簇：120 个表情算 120 个字。
		{"120 个表情", strings.Repeat("😀", SummaryMaxRunes), nil},
		{"121 个表情", strings.Repeat("😀", SummaryMaxRunes+1), ErrSummaryTooLong},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validDraft()
			d.Summary = tc.summary
			err := d.Normalize().Validate()
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("Validate() = %v，期望通过", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() = %v，期望 errors.Is %v", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), "最多 120 个字") || !strings.Contains(err.Error(), "当前 121 个字") {
				t.Fatalf("错误信息应说明「最多 120 个字，当前 121 个字」：%v", err)
			}
		})
	}
}

func TestEffectiveRunes(t *testing.T) {
	cases := map[string]int{
		"":            0,
		"   ":         0,
		"　　 \t\n\r":   0,
		"购买办公用":       5,
		"购 买　打\n印\t用": 5,
		"购买办公用品":      6,
		"购买打印纸一批":     7,
		"abc 123":     6,
		"购买办公用\u200b": 6,
		"😀😀":          2, // 按字符（rune）计数，不按字素簇
	}
	for in, want := range cases {
		if got := EffectiveRunes(in); got != want {
			t.Errorf("EffectiveRunes(%q) = %d，期望 %d", in, got, want)
		}
	}
}

// TestFieldRequiredErrorCarriesKey 确认专有字段缺失的错误携带字段 key，
// httpapi 据此给出 field_required 与可展示的中文。
func TestFieldRequiredErrorCarriesKey(t *testing.T) {
	d := validDraft()
	d.Extra = nil
	err := d.Normalize().Validate()
	if !errors.Is(err, ErrFieldRequired) {
		t.Fatalf("Validate() = %v，期望 ErrFieldRequired", err)
	}
	if !strings.Contains(err.Error(), template.FieldWitness) || !strings.Contains(err.Error(), "证明人") {
		t.Fatalf("错误信息应携带字段 key 与默认标签：%v", err)
	}
}

func TestVoidStateMachine(t *testing.T) {
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	s := Slip{ID: "PS-20261204-0001", Status: StatusActive, CreatedAt: created, UpdatedAt: created}

	voidAt := created.Add(time.Hour)
	if err := s.Void(voidAt); err != nil {
		t.Fatalf("Void(active) = %v，期望成功", err)
	}
	if s.Status != StatusVoided {
		t.Fatalf("状态 = %q，期望 %q", s.Status, StatusVoided)
	}
	if s.VoidedAt == nil || !s.VoidedAt.Equal(voidAt) {
		t.Fatalf("VoidedAt = %v，期望 %v", s.VoidedAt, voidAt)
	}
	if !s.UpdatedAt.Equal(voidAt) {
		t.Fatalf("UpdatedAt = %v，期望 %v", s.UpdatedAt, voidAt)
	}

	if err := s.Void(voidAt.Add(time.Hour)); !errors.Is(err, ErrNotActive) {
		t.Fatalf("重复 Void = %v，期望 errors.Is ErrNotActive", err)
	}
	if s.Status != StatusVoided {
		t.Fatalf("重复 Void 后状态 = %q，应保持 %q", s.Status, StatusVoided)
	}
}

func TestStatusValid(t *testing.T) {
	for _, st := range []Status{StatusActive, StatusVoided} {
		if !st.Valid() {
			t.Fatalf("%q.Valid() = false，期望 true", st)
		}
	}
	for _, st := range []Status{"", "deleted", "ACTIVE"} {
		if st.Valid() {
			t.Fatalf("%q.Valid() = true，期望 false", st)
		}
	}
}

func TestFormatID(t *testing.T) {
	day := time.Date(2026, 12, 4, 23, 59, 59, 0, time.Local)
	if got, want := FormatID(day, 7), "PS-20261204-0007"; got != want {
		t.Fatalf("FormatID() = %q，期望 %q", got, want)
	}
	if !ValidID("PS-20261204-0042") {
		t.Fatal("ValidID(合法 ID) = false，期望 true")
	}
	for _, id := range []string{"", "PS-20261204-42", "PS-20261204-042", "ps-20261204-0042", "PS-2026-0042", "PS-20261204-0042x"} {
		if ValidID(id) {
			t.Fatalf("ValidID(%q) = true，期望 false", id)
		}
	}
}

// TestFormatIDSequenceBoundary 覆盖当日序号超过 9999 的边界：FormatID 的
// %04d 会产出 5 位序号，ValidID 必须继续接受（此前正则固定 \d{4}，这类
// ID 会被判非法，导致记录无法再通过 API 访问）。
func TestFormatIDSequenceBoundary(t *testing.T) {
	day := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		seq  int
		want string
	}{
		{9999, "PS-20261204-9999"},
		{10000, "PS-20261204-10000"},
	} {
		id := FormatID(day, tc.seq)
		if id != tc.want {
			t.Fatalf("FormatID(seq=%d) = %q，期望 %q", tc.seq, id, tc.want)
		}
		if !ValidID(id) {
			t.Fatalf("ValidID(%q) = false，期望 true", id)
		}
	}
}
