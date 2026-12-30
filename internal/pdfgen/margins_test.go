package pdfgen

import (
	"math"
	"reflect"
	"testing"
	"unicode/utf8"

	"github.com/tdewolff/canvas"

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

// TestSimpleExtremeMarginsSignaturesAdaptive 简明版在允许的最窄表格宽
// （left+right=97 上限 → form.W=200）下：签字栏宽按可用宽自适应缩小
// （min(84, (form.W − 附件预留 − sigGap)/2)），带 witness 时第二栏右缘不碰右侧
// 「附单据 N 张」附件数块（默认标签与最长 8 字标签覆盖都留出间距），rb 单栏
// 同样不重叠，3 字姓名完整显示（不被截断）。
func TestSimpleExtremeMarginsSignaturesAdaptive(t *testing.T) {
	g := testGenerator(t)
	m := template.Margins{Left: 60, Right: 37, Top: 22, Bottom: 26} // left+right=97：简明上限
	if err := template.ValidateMargins(template.SimpleA4HW, m); err != nil {
		t.Fatalf("边距 %+v 应通过校验：%v", m, err)
	}
	lay := newSimpleLayoutWithMargins(m)
	if !near(lay.Form.W, 200) {
		t.Fatalf("Form.W = %.2f，期望 200（最窄合法表格宽）", lay.Form.W)
	}
	wantSigW := (lay.Form.W - simpleAttachmentReserve - simpleSigGapX) / 2
	if wantSigW >= simpleSigW {
		t.Fatalf("最窄表格宽下应触发签字栏宽缩减：wantSigW=%.2f", wantSigW)
	}
	if !near(lay.HandlerSig.W, wantSigW) || !near(lay.WitnessSig.W, wantSigW) {
		t.Errorf("签字栏宽应自适应为 %.3fmm：handler=%+v witness=%+v", wantSigW, lay.HandlerSig, lay.WitnessSig)
	}
	if !near(lay.HandlerSig.X, lay.Form.X) || !near(lay.WitnessSig.X, lay.HandlerSig.Right()+simpleSigGapX) {
		t.Errorf("两栏应从表格左缘起依次紧邻：handler=%+v witness=%+v", lay.HandlerSig, lay.WitnessSig)
	}

	// 附件数块：默认「附单据」标签与最长合法 8 字标签覆盖。
	labelFace := g.pre(labelPt, canvas.FontRegular).FontFace
	unit := attachmentUnit(template.SimpleA4HW)
	defaultAttW := attachmentCountWidth(labelFace, "附单据", unit, nil)
	longLabel := "附单据张数统计表"
	if utf8.RuneCountInString(longLabel) != template.MaxLabelRunes {
		t.Fatalf("测试标签应为 %d 字：%q", template.MaxLabelRunes, longLabel)
	}
	longAttW := attachmentCountWidth(labelFace, longLabel, unit, nil)
	if lay.WitnessSig.Right() > lay.Form.Right()-defaultAttW {
		t.Errorf("默认标签下第二签字栏与附件数块重叠：witness.Right=%.2f 附件块左缘=%.2f", lay.WitnessSig.Right(), lay.Form.Right()-defaultAttW)
	}
	if lay.WitnessSig.Right() > lay.Form.Right()-longAttW-sigGap {
		t.Errorf("最长 8 字标签覆盖下第二签字栏与附件数块间距不足：witness.Right=%.2f 附件块左缘=%.2f", lay.WitnessSig.Right(), lay.Form.Right()-longAttW)
	}
	// rb 单栏（无 witness）：经办人栏同样不碰附件数块。
	if lay.HandlerSig.Right() > lay.Form.Right()-defaultAttW {
		t.Errorf("rb 单栏与附件数块重叠：handler.Right=%.2f 附件块左缘=%.2f", lay.HandlerSig.Right(), lay.Form.Right()-defaultAttW)
	}

	// 3 字姓名完整显示（hw 两栏都填「张三丰」），且签字线/姓名都留在各自栏内。
	sl := fullSlip(template.SimpleA4HW)
	sl.Margins = m
	sl.Handler = sigMinName
	sl.Extra[template.FieldWitness] = sigMinName
	r := record(t, g, sl)
	var names []recordedText
	for _, tx := range r.texts {
		if tx.Text == sigMinName {
			names = append(names, tx)
		}
	}
	if len(names) != 2 {
		t.Fatalf("经办人/证明人 3 字姓名 %q 应完整渲染 2 次，实际 %d 次；画出的文字：%q", sigMinName, len(names), r.allTexts())
	}
	sigLines := r.signatureLines()
	if len(sigLines) != 2 {
		t.Fatalf("应有两条签字线，实际 %d 条：%+v", len(sigLines), sigLines)
	}
	for i, sig := range []Rect{lay.HandlerSig, lay.WitnessSig} {
		if names[i].Ink != InkSignatureName {
			t.Errorf("第 %d 栏姓名墨色 = %#v，期望 InkSignatureName", i, names[i].Ink)
		}
		if names[i].Box.X0 < sig.X-tol || names[i].Box.X1 > sig.Right()+tol {
			t.Errorf("第 %d 栏 3 字姓名越出栏位：name=%+v sig=%+v", i, names[i].Box, sig)
		}
		if sigLines[i].X1 < sig.X-tol || sigLines[i].X2 > sig.Right()+tol {
			t.Errorf("第 %d 栏签字线越出栏位：line=%+v sig=%+v", i, sigLines[i], sig)
		}
	}
	// 默认「附单据」标签块与第二栏不相叠（渲染坐标核对）。
	labelTx := r.mustText(t, "附单据")
	if labelTx.Box.X0 <= lay.WitnessSig.Right() {
		t.Errorf("附件数标签与第二签字栏重叠：label.X0=%.2f witness.Right=%.2f", labelTx.Box.X0, lay.WitnessSig.Right())
	}

	// 最长 8 字附件标签覆盖：标签完整印出且与第二栏留出间距。
	sl.Labels = map[string]string{template.FieldAttachments: longLabel}
	rLong := record(t, g, sl)
	longTx := rLong.mustText(t, longLabel)
	if longTx.Box.X0 < lay.WitnessSig.Right()+sigGap-tol {
		t.Errorf("最长 8 字附件标签与第二签字栏间距不足：label.X0=%.2f witness.Right=%.2f", longTx.Box.X0, lay.WitnessSig.Right())
	}
}

// TestStandardHWNarrowSignaturesFit3CharNames 标准版 hw 四栏在允许最窄表格宽
// （left+right=77 下限 → form.W=220，每栏 55mm）下：手写区按栏宽自适应缩减
// （不低于 sigHandAreaMin），四栏的姓名区都能完整放下 3 字姓名（不被截断），
// 签字线/姓名都在各自栏位内；rb 三栏手写区不受影响。
func TestStandardHWNarrowSignaturesFit3CharNames(t *testing.T) {
	g := testGenerator(t)
	m := template.Margins{Left: 50, Right: 27, Top: 36, Bottom: 26} // left+right=77：标准下限
	if err := template.ValidateMargins(template.StandardA4HW, m); err != nil {
		t.Fatalf("边距 %+v 应通过校验：%v", m, err)
	}
	lay := newStandardLayoutWithMargins(4, m)
	if !near(lay.Form.W, 220) || len(lay.Sigs) != 4 {
		t.Fatalf("Form.W=%.2f Sigs=%d，期望 220 与 4 栏", lay.Form.W, len(lay.Sigs))
	}

	// 四栏都能完整放下 3 字姓名：姓名可用宽 ≥ 3 字姓名宽，手写区在 [下限, sigHandArea]。
	labelFace := g.pre(labelPt, canvas.FontRegular).FontFace
	nameFace := g.sig(labelPt, canvas.FontRegular).FontFace
	threeCharW := textWidth(nameFace, sigMinName, 0)
	labels := []string{"经办人：", "证明人：", "复核：", "批准："}
	for i, label := range labels {
		sig := lay.Sigs[i]
		avail := sig.Right() - (sig.X + textWidth(labelFace, label, 0) + sigGap)
		handArea := signatureHandArea(nameFace, avail)
		if handArea < sigHandAreaMin-tol || handArea > sigHandArea+tol {
			t.Errorf("第 %d 栏手写区 = %.3fmm，应在 [%g, %g] 内", i, handArea, sigHandAreaMin, sigHandArea)
		}
		if maxNameW := avail - handArea - sigNamePadR; maxNameW < threeCharW-tol {
			t.Errorf("第 %d 栏姓名可用宽 %.3fmm 放不下 3 字姓名 %.3fmm（label=%q）", i, maxNameW, threeCharW, label)
		}
		if i < 2 && handArea >= sigHandArea-tol {
			t.Errorf("第 %d 栏（%s）手写区应随窄栏缩减到 %g 以下，实际 %.3fmm", i, label, sigHandArea, handArea)
		}
	}

	// 渲染核对：经办人/证明人都填 3 字姓名，四栏签字线都在各自栏内、姓名完整。
	sl := fullSlip(template.StandardA4HW)
	sl.Margins = m
	sl.Handler = sigMinName
	sl.Extra[template.FieldWitness] = sigMinName
	r := record(t, g, sl)
	var names []recordedText
	for _, tx := range r.texts {
		if tx.Text == sigMinName {
			names = append(names, tx)
		}
	}
	if len(names) != 2 {
		t.Fatalf("经办人/证明人 3 字姓名 %q 应完整渲染 2 次（不被截断），实际 %d 次；画出的文字：%q", sigMinName, len(names), r.allTexts())
	}
	for i, name := range names {
		sig := lay.Sigs[i]
		if name.Ink != InkSignatureName {
			t.Errorf("第 %d 栏姓名墨色 = %#v，期望 InkSignatureName", i, name.Ink)
		}
		if name.Box.X0 < sig.X-tol || name.Box.X1 > sig.Right()+tol {
			t.Errorf("第 %d 栏 3 字姓名越出栏位：name=%+v sig=%+v", i, name.Box, sig)
		}
	}
	sigLines := r.signatureLines()
	if len(sigLines) != 4 {
		t.Fatalf("hw 变体应有四条签字线，实际 %d 条：%+v", len(sigLines), sigLines)
	}
	for i, ln := range sigLines {
		sig := lay.Sigs[i]
		if ln.X1 < sig.X-tol || ln.X2 > sig.Right()+tol {
			t.Errorf("第 %d 栏签字线越出栏位：line=%+v sig=%+v", i, ln, sig)
		}
	}

	// rb 3 栏不受影响：手写区仍为 sigHandArea。
	rb := newStandardLayoutWithMargins(3, m)
	for i, label := range []string{"报销人：", "复核：", "批准："} {
		sig := rb.Sigs[i]
		avail := sig.Right() - (sig.X + textWidth(labelFace, label, 0) + sigGap)
		if got := signatureHandArea(nameFace, avail); !near(got, sigHandArea) {
			t.Errorf("rb 第 %d 栏（%s）手写区 = %.3fmm，期望仍为 %g", i, label, got, sigHandArea)
		}
	}
}

// TestSignatureAdaptiveDefaultsUnchanged 默认边距下签字几何零变化：简明签字
// 栏宽仍为 simpleSigW=84，简明/标准各栏手写区仍为 sigHandArea=25。
func TestSignatureAdaptiveDefaultsUnchanged(t *testing.T) {
	g := testGenerator(t)
	labelFace := g.pre(labelPt, canvas.FontRegular).FontFace
	nameFace := g.sig(labelPt, canvas.FontRegular).FontFace

	simple := newSimpleLayout()
	if !near(simple.HandlerSig.W, simpleSigW) || !near(simple.WitnessSig.W, simpleSigW) {
		t.Errorf("默认边距简明签字栏宽 = %.3f / %.3f，期望 %.1f", simple.HandlerSig.W, simple.WitnessSig.W, simpleSigW)
	}
	for _, c := range []struct {
		sig   Rect
		label string
	}{
		{simple.HandlerSig, "经办人："}, {simple.WitnessSig, "证明人："},
	} {
		avail := c.sig.Right() - (c.sig.X + textWidth(labelFace, c.label, 0) + sigGap)
		if got := signatureHandArea(nameFace, avail); !near(got, sigHandArea) {
			t.Errorf("默认边距简明 %s 手写区 = %.3fmm，期望 %.1fmm", c.label, got, sigHandArea)
		}
	}

	for _, tc := range []struct {
		sigCount int
		labels   []string
	}{
		{4, []string{"经办人：", "证明人：", "复核：", "批准："}},
		{3, []string{"报销人：", "复核：", "批准："}},
	} {
		lay := newStandardLayout(tc.sigCount)
		for i, label := range tc.labels {
			sig := lay.Sigs[i]
			avail := sig.Right() - (sig.X + textWidth(labelFace, label, 0) + sigGap)
			if got := signatureHandArea(nameFace, avail); !near(got, sigHandArea) {
				t.Errorf("默认边距标准 %d 栏第 %d 栏（%s）手写区 = %.3fmm，期望 %.1fmm", tc.sigCount, i, label, got, sigHandArea)
			}
		}
	}
}
