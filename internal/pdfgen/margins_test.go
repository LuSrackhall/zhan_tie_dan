package pdfgen

import (
	"math"
	"reflect"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// TestSimpleLayoutWithMarginsGeometry 自定义四边边距时表格外框 = 纸张四边
// 内缩边距，标题/日期/签字基线与表格边线联动；零值 Margins 与默认边距等价。
func TestSimpleLayoutWithMarginsGeometry(t *testing.T) {
	m := template.Margins{Left: 20, Right: 16, Top: 34, Bottom: 30}
	lay := newSimpleLayoutWithMargins(m)

	wantForm := Rect{X: 20, Y: 30, W: 261, H: 146}
	if lay.Form != wantForm {
		t.Fatalf("Form = %+v，期望 %+v", lay.Form, wantForm)
	}
	if !near(lay.Form.Top(), 176) {
		t.Fatalf("Form.Top() = %.2f，期望 176", lay.Form.Top())
	}
	if !near(lay.TitleBaseline, lay.Form.Top()+12) || !near(lay.TitleBaseline, 188) {
		t.Errorf("TitleBaseline = %.2f，期望 188（表格上边线 + 12）", lay.TitleBaseline)
	}
	if !near(lay.DateBaseline, lay.Form.Top()+5.5) || !near(lay.DateBaseline, 181.5) {
		t.Errorf("DateBaseline = %.2f，期望 181.5", lay.DateBaseline)
	}
	if !near(lay.SignBaseline, lay.Form.Y-9) || !near(lay.SignBaseline, 21) {
		t.Errorf("SignBaseline = %.2f，期望 21（表格下边线 − 9）", lay.SignBaseline)
	}
	if lay.Paste.X != lay.Form.X || lay.Paste.Top() != lay.Form.Top() || lay.Paste.Right() != lay.Fee.X {
		t.Errorf("粘贴区未随表格边线联动：%+v", lay.Paste)
	}
	if lay.Upper.Y != lay.Form.Y || lay.Upper.X != lay.Form.X {
		t.Errorf("底栏未随表格边线联动：%+v", lay.Upper)
	}
	if lay.Amount.Right() != lay.Form.Right() || lay.FeeHead.X != lay.Form.Right()-simpleSideW {
		t.Errorf("竖栏未贴表格右缘：amount=%+v feeHead=%+v", lay.Amount, lay.FeeHead)
	}
	if lay.HandlerSig.X != lay.Form.X {
		t.Errorf("签字栏应自表格左缘起：%+v", lay.HandlerSig)
	}

	// 零值 = 默认边距 = 既有 newSimpleLayout 的几何。
	defaults := template.DefaultMargins(template.SimpleA4HW)
	if got := newSimpleLayoutWithMargins(template.Margins{}); !reflect.DeepEqual(got, newSimpleLayout()) {
		t.Errorf("零值 Margins 的几何与 newSimpleLayout 不一致：%+v vs %+v", got, newSimpleLayout())
	}
	if got := newSimpleLayoutWithMargins(defaults); !reflect.DeepEqual(got, newSimpleLayout()) {
		t.Errorf("显式默认边距的几何与 newSimpleLayout 不一致")
	}
}

// TestStandardLayoutWithMarginsGeometry 标准版自定义边距下的外框与各基线；
// 单位格与签字栏等宽随表格宽度缩放；零值/显式默认与 newStandardLayout 等价。
func TestStandardLayoutWithMarginsGeometry(t *testing.T) {
	m := template.Margins{Left: 8, Right: 20, Top: 40, Bottom: 36}
	lay := newStandardLayoutWithMargins(3, m)

	wantForm := Rect{X: 8, Y: 36, W: 269, H: 134}
	if lay.Form != wantForm {
		t.Fatalf("Form = %+v，期望 %+v", lay.Form, wantForm)
	}
	if !near(lay.Form.Top(), 170) {
		t.Fatalf("Form.Top() = %.2f，期望 170", lay.Form.Top())
	}
	if !near(lay.TitleBaseline, lay.Form.Top()+20.5) || !near(lay.TitleBaseline, 190.5) {
		t.Errorf("TitleBaseline = %.2f，期望 190.5", lay.TitleBaseline)
	}
	if !near(lay.SubBaseline, lay.Form.Top()+13.5) || !near(lay.SubBaseline, 183.5) {
		t.Errorf("SubBaseline = %.2f，期望 183.5", lay.SubBaseline)
	}
	if !near(lay.DateBaseline, lay.Form.Top()+6.5) || !near(lay.DateBaseline, 176.5) {
		t.Errorf("DateBaseline = %.2f，期望 176.5", lay.DateBaseline)
	}
	if !near(lay.SignBaseline, lay.Form.Y-9) || !near(lay.SignBaseline, 27) {
		t.Errorf("SignBaseline = %.2f，期望 27", lay.SignBaseline)
	}
	if lay.Paste.W != lay.Form.W || lay.Paste.Top() != lay.Form.Top() || lay.Reason.W != lay.Form.W {
		t.Errorf("粘贴区/事由行未随表格宽度联动：%+v / %+v", lay.Paste, lay.Reason)
	}
	if lay.AmountLabel.X != lay.Form.X || lay.Total.Right() != lay.Form.Right() {
		t.Errorf("金额行两端未贴表格左右缘：%+v / %+v", lay.AmountLabel, lay.Total)
	}
	cellsX, totalX := lay.Form.X+30, lay.Form.Right()-62
	cellW := (totalX - cellsX) / float64(len(lay.Cells))
	for i, cell := range lay.Cells {
		if !near(cell.W, cellW) || !near(cell.X, cellsX+float64(i)*cellW) {
			t.Errorf("第 %d 个单位格 = %+v，期望宽 %.4f", i, cell, cellW)
		}
	}
	if len(lay.Sigs) != 3 {
		t.Fatalf("Sigs 数 = %d，期望 3", len(lay.Sigs))
	}
	for i, sig := range lay.Sigs {
		if !near(sig.W, lay.Form.W/3) || !near(sig.X, lay.Form.X+float64(i)*lay.Form.W/3) {
			t.Errorf("第 %d 个签字栏 = %+v", i, sig)
		}
	}
	hw := newStandardLayoutWithMargins(4, m)
	if len(hw.Sigs) != 4 || !near(hw.Sigs[0].W, lay.Form.W/4) {
		t.Errorf("hw 四栏宽度 = %+v", hw.Sigs)
	}

	if got := newStandardLayoutWithMargins(3, template.Margins{}); !reflect.DeepEqual(got, newStandardLayout(3)) {
		t.Errorf("零值 Margins 的几何与 newStandardLayout(3) 不一致")
	}
	if got := newStandardLayoutWithMargins(4, template.DefaultMargins(template.StandardA4HW)); !reflect.DeepEqual(got, newStandardLayout(4)) {
		t.Errorf("显式默认边距的几何与 newStandardLayout(4) 不一致")
	}
}

// TestDrawWithCustomMargins 绘制产物（框线/标题/日期/签字）随自定义边距联动，
// 标题居中于表格；渲染不产生非直线路径。
func TestDrawWithCustomMargins(t *testing.T) {
	g := testGenerator(t)
	hasH := func(r *recorder, y, x1, x2 float64) bool {
		for _, ln := range r.lines {
			if ln.horizontal() && near(ln.Y1, y) && near(math.Min(ln.X1, ln.X2), x1) && near(math.Max(ln.X1, ln.X2), x2) {
				return true
			}
		}
		return false
	}
	hasV := func(r *recorder, x, y1, y2 float64) bool {
		for _, ln := range r.lines {
			if ln.vertical() && near(ln.X1, x) && near(math.Min(ln.Y1, ln.Y2), y1) && near(math.Max(ln.Y1, ln.Y2), y2) {
				return true
			}
		}
		return false
	}

	t.Run("simple", func(t *testing.T) {
		m := template.Margins{Left: 20, Right: 16, Top: 34, Bottom: 30}
		sl := fullSlip(template.SimpleA4HW)
		sl.Margins = m
		lay := newSimpleLayoutWithMargins(m)
		r := record(t, g, sl)
		for _, ln := range r.lines {
			if math.IsNaN(ln.Width) {
				t.Fatal("出现了非直线路径")
			}
		}
		if !hasH(r, lay.Form.Y, lay.Form.X, lay.Form.Right()) || !hasH(r, lay.Form.Top(), lay.Form.X, lay.Form.Right()) ||
			!hasV(r, lay.Form.X, lay.Form.Y, lay.Form.Top()) || !hasV(r, lay.Form.Right(), lay.Form.Y, lay.Form.Top()) {
			t.Error("外框未按新边距绘制")
		}
		title := r.mustText(t, "原始凭证粘贴单")
		if !near(centerX(title.Box), lay.Form.CenterX()) {
			t.Errorf("标题中心 x=%.3f，期望表格中心 %.3f", centerX(title.Box), lay.Form.CenterX())
		}
		if !near(title.Baseline, lay.TitleBaseline) {
			t.Errorf("标题基线 = %.3f，期望 %.3f", title.Baseline, lay.TitleBaseline)
		}
		if dateLabel := r.mustText(t, "日期："); !near(dateLabel.Baseline, lay.DateBaseline) {
			t.Errorf("日期基线 = %.3f，期望 %.3f", dateLabel.Baseline, lay.DateBaseline)
		}
		if sig := r.mustText(t, "经办人："); !near(sig.Baseline, lay.SignBaseline) {
			t.Errorf("签字基线 = %.3f，期望 %.3f", sig.Baseline, lay.SignBaseline)
		}
	})

	t.Run("standard", func(t *testing.T) {
		m := template.Margins{Left: 8, Right: 20, Top: 40, Bottom: 36}
		sl := fullSlip(template.StandardA4HW)
		sl.Margins = m
		lay := newStandardLayoutWithMargins(4, m)
		r := record(t, g, sl)
		for _, ln := range r.lines {
			if math.IsNaN(ln.Width) {
				t.Fatal("出现了非直线路径")
			}
		}
		if !hasH(r, lay.Form.Y, lay.Form.X, lay.Form.Right()) || !hasH(r, lay.Form.Top(), lay.Form.X, lay.Form.Right()) ||
			!hasV(r, lay.Form.X, lay.Form.Y, lay.Form.Top()) || !hasV(r, lay.Form.Right(), lay.Form.Y, lay.Form.Top()) {
			t.Error("外框未按新边距绘制")
		}
		title := r.mustText(t, "原始凭证粘贴单")
		if !near(centerX(title.Box), lay.Form.CenterX()) {
			t.Errorf("标题中心 x=%.3f，期望表格中心 %.3f", centerX(title.Box), lay.Form.CenterX())
		}
		if !near(title.Baseline, lay.TitleBaseline) {
			t.Errorf("标题基线 = %.3f，期望 %.3f", title.Baseline, lay.TitleBaseline)
		}
		sub := r.mustText(t, "PASTE THE ORIGINAL RECEIPT")
		if !near(centerX(sub.Box), lay.Form.CenterX()) {
			t.Errorf("副标题中心 x=%.3f，期望表格中心 %.3f", centerX(sub.Box), lay.Form.CenterX())
		}
		if !near(sub.Baseline, lay.SubBaseline) {
			t.Errorf("副标题基线 = %.3f，期望 %.3f", sub.Baseline, lay.SubBaseline)
		}
		if dateLabel := r.mustText(t, "日期："); !near(dateLabel.Baseline, lay.DateBaseline) {
			t.Errorf("日期基线 = %.3f，期望 %.3f", dateLabel.Baseline, lay.DateBaseline)
		}
		if sig := r.mustText(t, "经办人："); !near(sig.Baseline, lay.SignBaseline) {
			t.Errorf("签字基线 = %.3f，期望 %.3f", sig.Baseline, lay.SignBaseline)
		}
	})
}
