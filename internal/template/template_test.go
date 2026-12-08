package template

import (
	"errors"
	"reflect"
	"testing"
)

func TestRegistryContainsBothTemplates(t *testing.T) {
	all := All()
	if len(all) != 2 {
		t.Fatalf("All() 返回 %d 个模板，期望 2 个", len(all))
	}
	if all[0].ID != PhotoA4 || all[1].ID != Scan1601A4 {
		t.Fatalf("All() 顺序 = %s,%s，期望 %s,%s", all[0].ID, all[1].ID, PhotoA4, Scan1601A4)
	}
	for _, id := range []string{PhotoA4, Scan1601A4} {
		if !Valid(id) {
			t.Errorf("Valid(%q) = false，期望 true", id)
		}
		got, ok := Get(id)
		if !ok || got.ID != id {
			t.Errorf("Get(%q) = %+v, %v", id, got, ok)
		}
	}
	for _, id := range []string{"", "green-a4", "classic-a4", "PHOTO-A4"} {
		if Valid(id) {
			t.Errorf("Valid(%q) = true，期望 false", id)
		}
		if _, ok := Get(id); ok {
			t.Errorf("Get(%q) 应未注册", id)
		}
	}
	if got := Default(); got.ID != PhotoA4 {
		t.Fatalf("Default() = %q，期望 %q", got.ID, PhotoA4)
	}
}

// TestRegistryIsImmutable 确认注册表返回的是副本：调用方改字段不会污染
// 其他调用方看到的模板。
func TestRegistryIsImmutable(t *testing.T) {
	got, _ := Get(PhotoA4)
	got.Fields[0].Label = "被篡改"
	got.Fields = append(got.Fields, FieldDef{Key: "x"})
	again, _ := Get(PhotoA4)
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
	photo, _ := Get(PhotoA4)
	if photo.Name != "绿印粘贴单（照片版）" {
		t.Errorf("photo-a4 显示名 = %q", photo.Name)
	}
	scan, _ := Get(Scan1601A4)
	if scan.Name != "1601 版粘贴单（扫描版）" {
		t.Errorf("scan1601-a4 显示名 = %q", scan.Name)
	}

	// 公共字段：两模板都有、都是 Core、全部必填。
	coreKeys := []string{FieldDate, FieldSummary, FieldAmount, FieldHandler, FieldAttachments}
	for _, tmpl := range []Template{photo, scan} {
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
		if tmpl.ID == PhotoA4 && !reflect.DeepEqual(extras, []string{FieldWitness}) {
			t.Errorf("photo-a4 专有字段 = %v，期望 [witness]", extras)
		}
		if tmpl.ID == Scan1601A4 && len(extras) != 0 {
			t.Errorf("scan1601-a4 不应有专有字段，实际 %v", extras)
		}
	}

	// 字段类型。
	wantKinds := map[string]FieldKind{
		FieldDate: KindDate, FieldSummary: KindSummary, FieldAmount: KindAmount,
		FieldHandler: KindText, FieldAttachments: KindCount, FieldWitness: KindText,
	}
	for _, f := range append(append([]FieldDef(nil), photo.Fields...), scan.Fields...) {
		if wantKinds[f.Key] != f.Kind {
			t.Errorf("%s 的类型 = %q，期望 %q", f.Key, f.Kind, wantKinds[f.Key])
		}
	}

	// attachments 的标签与单位随模板。
	photoAttach, _ := Field(photo, FieldAttachments)
	scanAttach, _ := Field(scan, FieldAttachments)
	if photoAttach.Label != "附单据" || photoAttach.Unit != "张" {
		t.Errorf("photo-a4 attachments = %q/%q，期望 附单据/张", photoAttach.Label, photoAttach.Unit)
	}
	if scanAttach.Label != "单据及附件共" || scanAttach.Unit != "页" {
		t.Errorf("scan1601-a4 attachments = %q/%q，期望 单据及附件共/页", scanAttach.Label, scanAttach.Unit)
	}

	// witness 只属于 photo-a4，且必填。
	witness, ok := Field(photo, FieldWitness)
	if !ok || !witness.Required || witness.Core || witness.Label != "证明人" {
		t.Errorf("photo-a4 witness = %+v, %v", witness, ok)
	}
	if _, ok := Field(scan, FieldWitness); ok {
		t.Error("scan1601-a4 不应声明 witness")
	}
}

func TestLabelUsesOverrideOrDefault(t *testing.T) {
	photo := Default()
	if got := Label(photo, nil, FieldHandler); got != "经办人" {
		t.Errorf("无覆盖时标签 = %q，期望 经办人", got)
	}
	if got := Label(photo, map[string]string{FieldHandler: "报销人"}, FieldHandler); got != "报销人" {
		t.Errorf("覆盖标签 = %q，期望 报销人", got)
	}
	// 覆盖只影响被覆盖的字段。
	if got := Label(photo, map[string]string{FieldHandler: "报销人"}, FieldWitness); got != "证明人" {
		t.Errorf("未覆盖字段标签 = %q，期望 证明人", got)
	}
	// 覆盖值去除首尾空白。
	if got := Label(photo, map[string]string{FieldHandler: "  经办  "}, FieldHandler); got != "经办" {
		t.Errorf("覆盖值未修剪：%q", got)
	}
	// 未知字段返回空串。
	if got := Label(photo, nil, "nope"); got != "" {
		t.Errorf("未知字段标签 = %q，期望空串", got)
	}
	// 不合法覆盖（空、超长、含换行）回退默认标签。
	for _, bad := range []string{"", "   ", "一二三四五六七八九", "经\n办人", "经办\x00人"} {
		if got := Label(photo, map[string]string{FieldHandler: bad}, FieldHandler); got != "经办人" {
			t.Errorf("不合法覆盖 %q 未回退默认标签：%q", bad, got)
		}
	}
}

func TestResolvedLabels(t *testing.T) {
	scan, _ := Get(Scan1601A4)
	got := ResolvedLabels(scan, map[string]string{FieldSummary: "事项", "unknown": "忽略"})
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
