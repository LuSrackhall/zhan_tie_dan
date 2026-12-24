package template

import (
	"errors"
	"reflect"
	"testing"
)

func TestRegistryContainsEightTemplates(t *testing.T) {
	all := All()
	want := []string{SimpleA4HW, SimpleA4RB, StandardA4HW, StandardA4RB, SimpleA4HWPayee, SimpleA4RBPayee, StandardA4HWPayee, StandardA4RBPayee}
	if len(all) != len(want) {
		t.Fatalf("All() 返回 %d 个模板，期望 %d 个", len(all), len(want))
	}
	for i, id := range want {
		if all[i].ID != id {
			t.Fatalf("All() 第 %d 个 = %s，期望 %s", i, all[i].ID, id)
		}
		if !Valid(id) {
			t.Errorf("Valid(%q) = false，期望 true", id)
		}
		got, ok := Get(id)
		if !ok || got.ID != id {
			t.Errorf("Get(%q) = %+v, %v", id, got, ok)
		}
	}
	for _, id := range []string{"", "photo-a4", "scan1601-a4", "green-a4", "classic-a4", "PHOTO-A4", "simple-a4"} {
		if Valid(id) {
			t.Errorf("Valid(%q) = true，期望 false", id)
		}
		if _, ok := Get(id); ok {
			t.Errorf("Get(%q) 应未注册", id)
		}
	}
	if got := Default(); got.ID != SimpleA4HW {
		t.Fatalf("Default() = %q，期望 %q", got.ID, SimpleA4HW)
	}
}

// TestRegistryIsImmutable 确认注册表返回的是副本：调用方改字段不会污染
// 其他调用方看到的模板。
func TestRegistryIsImmutable(t *testing.T) {
	got, _ := Get(SimpleA4HW)
	got.Fields[0].Label = "被篡改"
	got.Fields = append(got.Fields, FieldDef{Key: "x"})
	again, _ := Get(SimpleA4HW)
	if again.Fields[0].Label == "被篡改" || len(again.Fields) != 6 {
		t.Fatalf("注册表被调用方改动：%+v", again.Fields)
	}
	all := All()
	all[0].Fields[1].Label = "也被篡改"
	if fresh := Default(); fresh.Fields[1].Label == "也被篡改" {
		t.Fatalf("All() 返回的模板污染了注册表：%+v", fresh.Fields)
	}
}

func TestTemplateFields(t *testing.T) {
	simpleHW, _ := Get(SimpleA4HW)
	simpleRB, _ := Get(SimpleA4RB)
	standardHW, _ := Get(StandardA4HW)
	standardRB, _ := Get(StandardA4RB)
	simpleHWPayee, _ := Get(SimpleA4HWPayee)
	simpleRBPayee, _ := Get(SimpleA4RBPayee)
	standardHWPayee, _ := Get(StandardA4HWPayee)
	standardRBPayee, _ := Get(StandardA4RBPayee)
	all := []Template{simpleHW, simpleRB, standardHW, standardRB, simpleHWPayee, simpleRBPayee, standardHWPayee, standardRBPayee}

	names := map[string]string{
		SimpleA4HW:        "简明粘贴单（经办人+证明人）",
		SimpleA4RB:        "简明粘贴单（报销人）",
		StandardA4HW:      "标准粘贴单（经办人+证明人）",
		StandardA4RB:      "标准粘贴单（报销人）",
		SimpleA4HWPayee:   "简明粘贴单（经办人+证明人+收款方）",
		SimpleA4RBPayee:   "简明粘贴单（报销人+收款方）",
		StandardA4HWPayee: "标准粘贴单（经办人+证明人+收款方）",
		StandardA4RBPayee: "标准粘贴单（报销人+收款方）",
	}
	for id, want := range names {
		tmpl, _ := Get(id)
		if tmpl.Name != want {
			t.Errorf("%s 显示名 = %q，期望 %q", id, tmpl.Name, want)
		}
	}

	// 公共字段：八模板都有、都是 Core、全部必填。
	coreKeys := []string{FieldDate, FieldSummary, FieldAmount, FieldHandler, FieldAttachments}
	for _, tmpl := range all {
		for _, key := range coreKeys {
			f, ok := Field(tmpl, key)
			if !ok {
				t.Fatalf("%s 缺少公共字段 %s", tmpl.ID, key)
			}
			if !f.Core || !f.Required {
				t.Errorf("%s.%s Core=%v Required=%v，期望均为 true", tmpl.ID, key, f.Core, f.Required)
			}
		}
		var extras []string
		for _, f := range tmpl.Fields {
			if !f.Core {
				extras = append(extras, f.Key)
			}
		}
		switch tmpl.ID {
		case SimpleA4HW, StandardA4HW:
			if !reflect.DeepEqual(extras, []string{FieldWitness}) {
				t.Errorf("%s 专有字段 = %v，期望 [witness]", tmpl.ID, extras)
			}
		case SimpleA4HWPayee, StandardA4HWPayee:
			if !reflect.DeepEqual(extras, []string{FieldWitness, FieldPayee}) {
				t.Errorf("%s 专有字段 = %v，期望 [witness payee]", tmpl.ID, extras)
			}
		case SimpleA4RBPayee, StandardA4RBPayee:
			if !reflect.DeepEqual(extras, []string{FieldPayee}) {
				t.Errorf("%s 专有字段 = %v，期望 [payee]", tmpl.ID, extras)
			}
		default:
			if len(extras) != 0 {
				t.Errorf("%s 不应有专有字段，实际 %v", tmpl.ID, extras)
			}
		}
	}

	// 字段类型。
	wantKinds := map[string]FieldKind{
		FieldDate: KindDate, FieldSummary: KindSummary, FieldAmount: KindAmount,
		FieldHandler: KindText, FieldAttachments: KindCount, FieldWitness: KindText,
		FieldPayee: KindText,
	}
	for _, tmpl := range all {
		for _, f := range tmpl.Fields {
			if wantKinds[f.Key] != f.Kind {
				t.Errorf("%s.%s 的类型 = %q，期望 %q", tmpl.ID, f.Key, f.Kind, wantKinds[f.Key])
			}
		}
	}

	// 摘要标签与 handler 默认标签随版式/变体。
	for _, c := range []struct {
		id         string
		summary    string
		handler    string
		attLabel   string
		attUnit    string
		hasWitness bool
		hasPayee   bool
	}{
		{SimpleA4HW, "费用名称", "经办人", "附单据", "张", true, false},
		{SimpleA4RB, "费用名称", "报销人", "附单据", "张", false, false},
		{StandardA4HW, "事由", "经办人", "单据及附件共", "页", true, false},
		{StandardA4RB, "事由", "报销人", "单据及附件共", "页", false, false},
		{SimpleA4HWPayee, "费用名称", "经办人", "附单据", "张", true, true},
		{SimpleA4RBPayee, "费用名称", "报销人", "附单据", "张", false, true},
		{StandardA4HWPayee, "事由", "经办人", "单据及附件共", "页", true, true},
		{StandardA4RBPayee, "事由", "报销人", "单据及附件共", "页", false, true},
	} {
		tmpl, _ := Get(c.id)
		if f, _ := Field(tmpl, FieldSummary); f.Label != c.summary {
			t.Errorf("%s summary 标签 = %q，期望 %q", c.id, f.Label, c.summary)
		}
		if f, _ := Field(tmpl, FieldHandler); f.Label != c.handler {
			t.Errorf("%s handler 标签 = %q，期望 %q", c.id, f.Label, c.handler)
		}
		att, _ := Field(tmpl, FieldAttachments)
		if att.Label != c.attLabel || att.Unit != c.attUnit {
			t.Errorf("%s attachments = %q/%q，期望 %q/%q", c.id, att.Label, att.Unit, c.attLabel, c.attUnit)
		}
		witness, ok := Field(tmpl, FieldWitness)
		if c.hasWitness {
			if !ok || !witness.Required || witness.Core || witness.Label != "证明人" {
				t.Errorf("%s witness = %+v, %v", c.id, witness, ok)
			}
		} else if ok {
			t.Errorf("%s 不应声明 witness", c.id)
		}
		payee, ok := Field(tmpl, FieldPayee)
		if c.hasPayee {
			if !ok || !payee.Required || payee.Core || payee.Label != "收款方" {
				t.Errorf("%s payee = %+v, %v", c.id, payee, ok)
			}
		} else if ok {
			t.Errorf("%s 不应声明 payee", c.id)
		}
	}
}

func TestLabelUsesOverrideOrDefault(t *testing.T) {
	simple := Default()
	if got := Label(simple, nil, FieldHandler); got != "经办人" {
		t.Errorf("无覆盖时标签 = %q，期望 经办人", got)
	}
	if got := Label(simple, map[string]string{FieldHandler: "报销人"}, FieldHandler); got != "报销人" {
		t.Errorf("覆盖标签 = %q，期望 报销人", got)
	}
	// 覆盖只影响被覆盖的字段。
	if got := Label(simple, map[string]string{FieldHandler: "报销人"}, FieldWitness); got != "证明人" {
		t.Errorf("未覆盖字段标签 = %q，期望 证明人", got)
	}
	// 覆盖值去除首尾空白。
	if got := Label(simple, map[string]string{FieldHandler: "  经办  "}, FieldHandler); got != "经办" {
		t.Errorf("覆盖值未修剪：%q", got)
	}
	// 未知字段返回空串。
	if got := Label(simple, nil, "nope"); got != "" {
		t.Errorf("未知字段标签 = %q，期望空串", got)
	}
	// 不合法覆盖（空、超长、含换行）回退默认标签。
	for _, bad := range []string{"", "   ", "一二三四五六七八九", "经\n办人", "经办\x00人"} {
		if got := Label(simple, map[string]string{FieldHandler: bad}, FieldHandler); got != "经办人" {
			t.Errorf("不合法覆盖 %q 未回退默认标签：%q", bad, got)
		}
	}
}

func TestResolvedLabels(t *testing.T) {
	standard, _ := Get(StandardA4RB)
	got := ResolvedLabels(standard, map[string]string{FieldSummary: "事项", "unknown": "忽略"})
	want := map[string]string{
		FieldDate: "日期", FieldSummary: "事项", FieldAmount: "合计金额",
		FieldHandler: "报销人", FieldAttachments: "单据及附件共",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ResolvedLabels() = %v，期望 %v", got, want)
	}
}

func TestValidateLabel(t *testing.T) {
	valid := []string{"经办人", " 经办人 ", "一二三四五六七八", "A-1"}
	for _, label := range valid {
		if err := ValidateLabel(label); err != nil {
			t.Errorf("ValidateLabel(%q) = %v，期望通过", label, err)
		}
	}
	invalid := []string{"", "   ", "\t", "一二三四五六七八九", "经\n办人", "经\r办人", "经办\x1b人"}
	for _, label := range invalid {
		err := ValidateLabel(label)
		if err == nil {
			t.Errorf("ValidateLabel(%q) 应报错", label)
			continue
		}
		if !errors.Is(err, ErrInvalidLabel) {
			t.Errorf("ValidateLabel(%q) 应命中 ErrInvalidLabel：%v", label, err)
		}
	}
}
