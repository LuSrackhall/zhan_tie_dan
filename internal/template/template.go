// Package template 定义粘贴单模板的注册表与字段模型。
//
// 模板 = 版式 + 字段清单 + 可改标签。本包只负责字段清单与标签解析；
// 版式绘制在 internal/pdfgen。用户不能新增或删除模板，只能按模板覆盖
// 字段的显示标签（覆盖只改文字，不改字段标识）。
package template

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FieldKind 是字段的数据类型。
type FieldKind string

// 全部字段类型。
const (
	KindDate    FieldKind = "date"    // 日期（YYYY-MM-DD）
	KindText    FieldKind = "text"    // 单行文本（经办人、证明人等）
	KindSummary FieldKind = "summary" // 多行摘要
	KindAmount  FieldKind = "amount"  // 金额（分），大写由服务端派生
	KindCount   FieldKind = "count"   // 附件数（非负整数）
)

// 字段的稳定标识。公共字段（Core）每张单都有、单独存列；其余为模板专有
// 字段，按模板声明，值存放在粘贴单的 extra 里。
const (
	FieldDate        = "date"
	FieldSummary     = "summary"
	FieldAmount      = "amount"
	FieldHandler     = "handler"
	FieldAttachments = "attachments"
	FieldWitness     = "witness"
	FieldPayee       = "payee"
)

// 内置模板 ID。八个模板 = 两种版式（简明 / 标准）× 两种签名人组合
// （经办人+证明人 / 报销人）× 是否带收款方。
const (
	// SimpleA4HW 是简明粘贴单（经办人+证明人），也是默认模板。
	SimpleA4HW = "simple-a4-hw"
	// SimpleA4RB 是简明粘贴单（报销人）。
	SimpleA4RB = "simple-a4-rb"
	// StandardA4HW 是标准粘贴单（经办人+证明人）。
	StandardA4HW = "standard-a4-hw"
	// StandardA4RB 是标准粘贴单（报销人）。
	StandardA4RB = "standard-a4-rb"
	// SimpleA4HWPayee 是简明粘贴单（经办人+证明人+收款方）。
	SimpleA4HWPayee = "simple-a4-hw-payee"
	// SimpleA4RBPayee 是简明粘贴单（报销人+收款方）。
	SimpleA4RBPayee = "simple-a4-rb-payee"
	// StandardA4HWPayee 是标准粘贴单（经办人+证明人+收款方）。
	StandardA4HWPayee = "standard-a4-hw-payee"
	// StandardA4RBPayee 是标准粘贴单（报销人+收款方）。
	StandardA4RBPayee = "standard-a4-rb-payee"
	// DefaultID 是未配置当前模板时使用的模板。
	DefaultID = SimpleA4HW
)

// MaxLabelRunes 是标签覆盖的长度上限（去除首尾空白后的字符数）。
// 标签印在纸上的固定栏位里，过长会撑破版式。
const MaxLabelRunes = 8

// ErrInvalidLabel 表示标签覆盖不合法（为空、超长或含换行/控制字符）。
var ErrInvalidLabel = errors.New("标签不合法")

// FieldDef 声明模板的一个字段。
type FieldDef struct {
	// Key 是稳定标识；公共字段用 Field* 常量，专有字段在模板内唯一。
	Key string
	// Kind 是数据类型。
	Kind FieldKind
	// Label 是默认显示标签，用户可按模板覆盖。
	Label string
	// Required 表示建单时必须填写。
	Required bool
	// Core 为 true 表示公共字段（每张单都有）。
	Core bool
	// Unit 是 count 类字段的单位（张 / 页），随模板而定，不可覆盖。
	Unit string
}

// Template 是一个内置模板。
type Template struct {
	// ID 是稳定标识。
	ID string
	// Name 是显示名。
	Name string
	// Fields 是字段清单，顺序即表单与纸面的推荐顺序。
	Fields []FieldDef
}

// registry 是内置模板表；模板不可由用户增删。顺序即 UI 顺序：
// 简明（经办人+证明人）→ 简明（报销人）→ 标准（经办人+证明人）→ 标准（报销人）
// → 简明（经办人+证明人+收款方）→ 简明（报销人+收款方）→ 标准（经办人+证明人+收款方）
// → 标准（报销人+收款方）。
var registry = []Template{
	{
		ID:   SimpleA4HW,
		Name: "简明粘贴单（经办人+证明人）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "费用名称", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "经办人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "附单据", Required: true, Core: true, Unit: "张"},
			{Key: FieldWitness, Kind: KindText, Label: "证明人", Required: true},
		},
	},
	{
		ID:   SimpleA4RB,
		Name: "简明粘贴单（报销人）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "费用名称", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "报销人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "附单据", Required: true, Core: true, Unit: "张"},
		},
	},
	{
		ID:   StandardA4HW,
		Name: "标准粘贴单（经办人+证明人）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "事由", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "合计金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "经办人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "单据及附件共", Required: true, Core: true, Unit: "页"},
			{Key: FieldWitness, Kind: KindText, Label: "证明人", Required: true},
		},
	},
	{
		ID:   StandardA4RB,
		Name: "标准粘贴单（报销人）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "事由", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "合计金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "报销人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "单据及附件共", Required: true, Core: true, Unit: "页"},
		},
	},
	{
		ID:   SimpleA4HWPayee,
		Name: "简明粘贴单（经办人+证明人+收款方）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "费用名称", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "经办人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "附单据", Required: true, Core: true, Unit: "张"},
			{Key: FieldWitness, Kind: KindText, Label: "证明人", Required: true},
			{Key: FieldPayee, Kind: KindText, Label: "收款方", Required: true},
		},
	},
	{
		ID:   SimpleA4RBPayee,
		Name: "简明粘贴单（报销人+收款方）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "费用名称", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "报销人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "附单据", Required: true, Core: true, Unit: "张"},
			{Key: FieldPayee, Kind: KindText, Label: "收款方", Required: true},
		},
	},
	{
		ID:   StandardA4HWPayee,
		Name: "标准粘贴单（经办人+证明人+收款方）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "事由", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "合计金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "经办人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "单据及附件共", Required: true, Core: true, Unit: "页"},
			{Key: FieldWitness, Kind: KindText, Label: "证明人", Required: true},
			{Key: FieldPayee, Kind: KindText, Label: "收款方", Required: true},
		},
	},
	{
		ID:   StandardA4RBPayee,
		Name: "标准粘贴单（报销人+收款方）",
		Fields: []FieldDef{
			{Key: FieldDate, Kind: KindDate, Label: "日期", Required: true, Core: true},
			{Key: FieldSummary, Kind: KindSummary, Label: "事由", Required: true, Core: true},
			{Key: FieldAmount, Kind: KindAmount, Label: "合计金额", Required: true, Core: true},
			{Key: FieldHandler, Kind: KindText, Label: "报销人", Required: true, Core: true},
			{Key: FieldAttachments, Kind: KindCount, Label: "单据及附件共", Required: true, Core: true, Unit: "页"},
			{Key: FieldPayee, Kind: KindText, Label: "收款方", Required: true},
		},
	},
}

// Get 按 ID 返回模板副本；未注册时返回零值与 false。
func Get(id string) (Template, bool) {
	for _, t := range registry {
		if t.ID == id {
			return clone(t), true
		}
	}
	return Template{}, false
}

// All 按注册顺序返回全部内置模板的副本。
func All() []Template {
	out := make([]Template, 0, len(registry))
	for _, t := range registry {
		out = append(out, clone(t))
	}
	return out
}

// Default 返回默认模板（simple-a4-hw）。
func Default() Template {
	t, _ := Get(DefaultID)
	return t
}

// Valid 报告 id 是否为已注册模板。
func Valid(id string) bool {
	_, ok := Get(id)
	return ok
}

// Field 在模板中查找字段定义。
func Field(t Template, key string) (FieldDef, bool) {
	for _, f := range t.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return FieldDef{}, false
}

// Label 返回字段 key 的显示标签：有合法覆盖用覆盖（去除首尾空白），
// 否则用模板默认标签。覆盖不合法（为空、超长、含换行或控制字符）时回退
// 默认标签，保证任何来源的覆盖表都不会把版式撑破。字段不存在时返回空串。
func Label(t Template, overrides map[string]string, key string) string {
	f, ok := Field(t, key)
	if !ok {
		return ""
	}
	if raw, ok := overrides[key]; ok && ValidateLabel(raw) == nil {
		return strings.TrimSpace(raw)
	}
	return f.Label
}

// ResolvedLabels 返回模板全部字段的最终标签（覆盖已应用）。
func ResolvedLabels(t Template, overrides map[string]string) map[string]string {
	out := make(map[string]string, len(t.Fields))
	for _, f := range t.Fields {
		out[f.Key] = Label(t, overrides, f.Key)
	}
	return out
}

// ValidateLabel 校验一个标签覆盖值：非空、去除首尾空白后不超过
// MaxLabelRunes 个字符、不含换行与控制字符。
func ValidateLabel(label string) error {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return fmt.Errorf("%w：标签不能为空", ErrInvalidLabel)
	}
	if n := utf8.RuneCountInString(trimmed); n > MaxLabelRunes {
		return fmt.Errorf("%w：标签「%s」有 %d 个字，最多 %d 个", ErrInvalidLabel, trimmed, n, MaxLabelRunes)
	}
	for _, r := range label {
		if r == '\n' || r == '\r' || unicode.IsControl(r) {
			return fmt.Errorf("%w：标签不能包含换行或控制字符", ErrInvalidLabel)
		}
	}
	return nil
}

// clone 深拷贝模板，避免调用方改动注册表。
func clone(t Template) Template {
	out := t
	out.Fields = append([]FieldDef(nil), t.Fields...)
	return out
}
