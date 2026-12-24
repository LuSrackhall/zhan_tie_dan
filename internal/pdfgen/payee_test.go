package pdfgen

import (
	"math"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// TestPayeeOnDateLine 新增的 4 个收款方模板：收款方标签与值都印在顶部日期行
// （与日期同基线），标签是预印色、值是动态黑；不是签字栏，签字栏数与原对应
// 模板一致。
func TestPayeeOnDateLine(t *testing.T) {
	g := testGenerator(t)
	cases := []struct {
		id      string
		simple  bool
		sigRows int
	}{
		{template.SimpleA4HWPayee, true, 2},
		{template.SimpleA4RBPayee, true, 1},
		{template.StandardA4HWPayee, false, 4},
		{template.StandardA4RBPayee, false, 3},
	}
	for _, c := range cases {
		r := record(t, g, fullSlip(c.id))
		label := r.mustText(t, "收款方：")
		value := r.mustText(t, "赵六")
		date := r.mustText(t, "2026")
		if label.Ink != InkPreprinted {
			t.Errorf("%s：收款方标签墨色 = %#v，期望 InkPreprinted", c.id, label.Ink)
		}
		if value.Ink != InkTyped {
			t.Errorf("%s：收款方值墨色 = %#v，期望 InkTyped", c.id, value.Ink)
		}
		if !near(label.Baseline, date.Baseline) || !near(value.Baseline, date.Baseline) {
			t.Errorf("%s：收款方基线 = %.3f/%.3f，期望与日期同基线 %.3f", c.id, label.Baseline, value.Baseline, date.Baseline)
		}
		if c.simple {
			lay := newSimpleLayout()
			if math.Abs(label.Box.X0-lay.Form.X) > 1e-6 {
				t.Errorf("%s：简明版收款方标签应从 Form.X 起：%.3f / %.3f", c.id, label.Box.X0, lay.Form.X)
			}
		} else {
			day := r.mustText(t, "日")
			if gap := label.Box.X0 - day.Box.X1; gap < 10.0 {
				t.Errorf("%s：标准版收款方应离开日期至少 10mm：%.3fmm", c.id, gap)
			}
			att := r.mustText(t, "单据及附件共")
			if label.Box.X1 > att.Box.X0-sigGap {
				t.Errorf("%s：标准版收款方标签与右侧附件数重叠：%.3f >= %.3f", c.id, label.Box.X1, att.Box.X0-sigGap)
			}
			val := r.mustText(t, "赵六")
			if val.Box.X1 > att.Box.X0-sigGap {
				t.Errorf("%s：标准版收款方值与右侧附件数重叠：%.3f >= %.3f", c.id, val.Box.X1, att.Box.X0-sigGap)
			}
		}
		if got := len(r.signatureLines()); got != c.sigRows {
			t.Errorf("%s：签字线 %d 条，期望 %d 条（收款方不是签字栏）", c.id, got, c.sigRows)
		}
		if value.Baseline < 150 {
			t.Errorf("%s：收款方值不应印在底部签字区：baseline %.3f", c.id, value.Baseline)
		}
	}
}

// TestPayeeNotDrawnForOldTemplates 原 4 个模板不画收款方（即使 Extra 带了 payee）。
func TestPayeeNotDrawnForOldTemplates(t *testing.T) {
	g := testGenerator(t)
	for _, id := range []string{template.SimpleA4HW, template.SimpleA4RB, template.StandardA4HW, template.StandardA4RB} {
		r := record(t, g, fullSlip(id))
		if r.findText("收款方：") != nil || r.findText("赵六") != nil {
			t.Errorf("%s：原模板不应画收款方：%q", id, r.allTexts())
		}
	}
}

// TestPayeeLabelOverrideAndEmptyValue 标签覆盖生效（走 labels[FieldPayee]）；值
// 为空只印标签。
func TestPayeeLabelOverrideAndEmptyValue(t *testing.T) {
	g := testGenerator(t)
	slip := fullSlip(template.SimpleA4HWPayee)
	slip.Labels = map[string]string{template.FieldPayee: "交款人"}
	r := record(t, g, slip)
	if r.findText("交款人：") == nil {
		t.Errorf("收款方标签覆盖未生效：%q", r.allTexts())
	}
	if r.findText("收款方：") != nil {
		t.Errorf("覆盖后不应再画默认「收款方：」：%q", r.allTexts())
	}

	empty := fullSlip(template.StandardA4RBPayee)
	delete(empty.Extra, template.FieldPayee)
	r2 := record(t, g, empty)
	if r2.findText("收款方：") == nil {
		t.Errorf("值为空时也应印收款方标签：%q", r2.allTexts())
	}
	if r2.findText("赵六") != nil {
		t.Errorf("值为空时不应印收款方值")
	}
}
