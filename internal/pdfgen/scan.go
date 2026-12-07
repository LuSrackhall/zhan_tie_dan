package pdfgen

import (
	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 模板 B scan1601-a4 的版式常量（mm / pt）。版式按 1601 版扫描件重做：大幅
// 粘贴区之下是「事由」行，再之下是金额行——左侧「金额（大写）」标签格、中间
// 11 个单位小格（绿色单位字在下、黑色大写字符逐格印在单位上方）、右侧
// 「合计金额 ￥ 小写 元」；表格外下方是报销人、复核、批准三个签字栏。
const (
	scanMarginX = 12.0
	scanFormY   = 26.0
	scanFormH   = 148.0

	scanLabelW  = 30.0 // 「事由」「金额（大写）」标签格宽度
	scanTotalW  = 62.0 // 「合计金额」格宽度
	scanReasonH = 16.0 // 事由行（摘要两行）
	scanAmountH = 20.0 // 金额行
	unitPt      = 9.0  // 单位小格里的预印单位字

	scanTitlePt       = 20.0
	scanTitleLS       = 3.0
	scanTitleBaseline = 194.5
	scanSubBaseline   = 187.5 // 英文副标题基线
	scanSubPt         = 8.0
	scanSubLS         = 0.5
	scanDateGap       = 6.5 // 日期行基线在表格上边线之上多少
	scanSignGapY      = 9.0 // 签字区基线在表格下边线之下多少
	scanSigCount      = 3   // 签字栏个数：报销人、复核、批准

	// scanDateLabelMaxW 是日期标签位的宽度（mm）：标签（含冒号）超出时截断为
	// 省略号。labelPt 的全角字宽实测 3.88mm，最长合法覆盖（template.MaxLabelRunes
	// = 8 个字 + 全角冒号）宽 34.93mm，标签位取 36mm 留有余量——合法标签不会被截断。
	scanDateLabelMaxW = 36.0
)

// scanLayout 是模板 B 的全部版式几何（mm）。
type scanLayout struct {
	Form  Rect // 表格外框
	Paste Rect // 粘贴区

	Reason      Rect // 事由整行
	ReasonLabel Rect // 「事由」标签格
	ReasonText  Rect // 摘要格

	AmountLabel Rect                     // 「金额（大写）」标签格
	Cells       [len(rmb.CellUnits)]Rect // 11 个单位小格，与 rmb.CellUnits 对齐
	Total       Rect                     // 「合计金额」格

	DateBaseline float64
	SignBaseline float64
	Sigs         [scanSigCount]Rect // 报销人 / 复核 / 批准 签字栏位（基线见 SignBaseline）
}

// newScanLayout 计算模板 B 的版式几何。
func newScanLayout() scanLayout {
	form := Rect{X: scanMarginX, Y: scanFormY, W: PageW - 2*scanMarginX, H: scanFormH}
	reasonY := form.Y + scanAmountH
	pasteY := reasonY + scanReasonH
	cellsX := form.X + scanLabelW
	totalX := form.Right() - scanTotalW
	cellW := (totalX - cellsX) / float64(len(rmb.CellUnits))
	signBaseline := form.Y - scanSignGapY
	colW := form.W / float64(scanSigCount)

	lay := scanLayout{
		Form:  form,
		Paste: Rect{X: form.X, Y: pasteY, W: form.W, H: form.Top() - pasteY},

		Reason:      Rect{X: form.X, Y: reasonY, W: form.W, H: scanReasonH},
		ReasonLabel: Rect{X: form.X, Y: reasonY, W: scanLabelW, H: scanReasonH},
		ReasonText:  Rect{X: cellsX, Y: reasonY, W: form.Right() - cellsX, H: scanReasonH},

		AmountLabel: Rect{X: form.X, Y: form.Y, W: scanLabelW, H: scanAmountH},
		Total:       Rect{X: totalX, Y: form.Y, W: scanTotalW, H: scanAmountH},

		DateBaseline: form.Top() + scanDateGap,
		SignBaseline: signBaseline,
	}
	for i := range lay.Cells {
		lay.Cells[i] = Rect{X: cellsX + float64(i)*cellW, Y: form.Y, W: cellW, H: scanAmountH}
	}
	for i := range lay.Sigs {
		lay.Sigs[i] = Rect{X: form.X + float64(i)*colW, Y: signBaseline, W: colW}
	}
	return lay
}

func init() {
	drawers[template.Scan1601A4] = drawScan1601A4
}

// drawScan1601A4 绘制模板 B（1601 版粘贴单 · 扫描版）整页。
func drawScan1601A4(g *Generator, slip Slip) *canvas.Canvas {
	c := canvas.New(PageW, PageH)
	ctx := canvas.NewContext(c)
	lay := newScanLayout()
	labels := resolvedLabels(template.Scan1601A4, slip.Labels)

	scanFrame(ctx, lay)
	g.scanHeader(ctx, lay, labels, slip)
	g.scanReason(ctx, lay, labels, slip)
	g.scanAmount(ctx, lay, labels, slip)
	g.scanSignatures(ctx, lay, labels, slip)
	return c
}

// scanFrame 画表格框线：全部是预印绿。
func scanFrame(ctx *canvas.Context, lay scanLayout) {
	preRect(ctx, lay.Form, StrokeHeavy)
	preRule(ctx, StrokeHeavy, lay.Form.X, lay.Paste.Y, lay.Form.Right(), lay.Paste.Y)
	preRule(ctx, StrokeLight, lay.Form.X, lay.Reason.Y, lay.Form.Right(), lay.Reason.Y)

	preRule(ctx, StrokeLight, lay.ReasonLabel.Right(), lay.Reason.Y, lay.ReasonLabel.Right(), lay.Paste.Y)
	preRule(ctx, StrokeLight, lay.AmountLabel.Right(), lay.Form.Y, lay.AmountLabel.Right(), lay.Reason.Y)
	preRule(ctx, StrokeLight, lay.Total.X, lay.Form.Y, lay.Total.X, lay.Reason.Y)
	for i := 0; i < len(lay.Cells)-1; i++ {
		x := lay.Cells[i].Right()
		preRule(ctx, StrokeLight, x, lay.Form.Y, x, lay.Reason.Y)
	}
}

// scanHeader 画居中标题、英文副标题，以及日期行（左「<日期标签>： 年 月 日」、
// 右「单据及附件共 N 页」）。日期标签取 labels（覆盖优先，否则模板默认），
// 与其它栏名同一条解析路径；标签过长时截断为省略号且不越出标签位。
func (g *Generator) scanHeader(ctx *canvas.Context, lay scanLayout, labels map[string]string, slip Slip) {
	g.drawTitle(ctx, "原始凭证粘贴单", PageW/2, scanTitleBaseline, scanTitlePt, scanTitleLS)
	drawPreText(ctx, g.preLatin(scanSubPt), "PASTE THE ORIGINAL RECEIPT", PageW/2, scanSubBaseline, scanSubLS, canvas.Center)

	label := g.pre(labelPt, canvas.FontRegular)
	x := lay.Form.X + drawDateLabel(ctx, label, labels[template.FieldDate], lay.Form.X, lay.DateBaseline, scanDateLabelMaxW, canvas.Left) + sigGap
	g.drawDateSlots(ctx, x, lay.DateBaseline, slip.Date)
	g.drawAttachmentCount(ctx, lay.Form.Right(), lay.DateBaseline, labels[template.FieldAttachments], attachmentUnit(template.Scan1601A4), slip.Attachments)
}

// scanReason 画「事由」行：预印栏名 + 黑色摘要（按字折行，不越格）。
func (g *Generator) scanReason(ctx *canvas.Context, lay scanLayout, labels map[string]string, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	drawCellLabel(ctx, label, labels[template.FieldSummary], lay.ReasonLabel, centerBaseline(label.FontFace, lay.ReasonLabel), 1.0)
	drawTypedBlock(ctx, g.typed(typedPt, canvas.FontRegular), slip.Summary, lay.ReasonText)
}

// scanAmount 画金额行：标签格、11 个单位小格（绿色单位字 + 逐格黑色大写）、
// 右侧合计金额（绿色「￥」「元」夹黑色小写）。
func (g *Generator) scanAmount(ctx *canvas.Context, lay scanLayout, labels map[string]string, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	typed := g.typed(typedPt, canvas.FontRegular)
	unit := g.pre(unitPt, canvas.FontRegular)

	drawCellLabel(ctx, label, "金额（大写）", lay.AmountLabel, centerBaseline(label.FontFace, lay.AmountLabel), 0)

	var chars [len(rmb.CellUnits)]string
	if slip.AmountCents != nil {
		chars = rmb.Cells(*slip.AmountCents)
	}
	for i, cell := range lay.Cells {
		baselines := stackBaselines(cell, typed.FontFace, unit.FontFace)
		drawTypedText(ctx, typed, chars[i], cell.CenterX(), baselines[0], 0, canvas.Center)
		drawPreText(ctx, unit, rmb.CellUnits[i], cell.CenterX(), baselines[1], 0, canvas.Center)
	}

	baselines := stackBaselines(lay.Total, label.FontFace, label.FontFace)
	drawCellLabel(ctx, label, labels[template.FieldAmount], lay.Total, baselines[0], 0.6)
	g.drawAmountLine(ctx, lay.Total.CenterX(), baselines[1], slip.AmountCents)
}

// drawAmountLine 以 centerX 为中心画「￥ 小写 元」：￥ 与元是预印绿，数字是动态黑；
// cents 为 nil 时数字位置留出空位供手写。
func (g *Generator) drawAmountLine(ctx *canvas.Context, centerX, baseline float64, cents *int64) {
	sym := g.pre(labelPt, canvas.FontRegular)
	num := g.typed(labelPt, canvas.FontRegular)

	text := ""
	if cents != nil {
		text = formatAmount(*cents)
	}
	slot := max(countSlot, textWidth(num.FontFace, text, 0))
	yenW, yuanW := textWidth(sym.FontFace, "￥", 0), textWidth(sym.FontFace, "元", 0)
	numX := centerX - (yenW+sigGap+slot+sigGap+yuanW)/2 + yenW + sigGap

	drawPreText(ctx, sym, "￥", numX-sigGap-yenW, baseline, 0, canvas.Left)
	if text != "" {
		drawTypedText(ctx, num, text, numX, baseline, 0, canvas.Left)
	}
	drawPreText(ctx, sym, "元", numX+slot+sigGap, baseline, 0, canvas.Left)
}

// scanSignatures 画表格外下方的三个签字栏：报销人（标签 + 姓名 + 签字线）、
// 复核与批准（只有标签与签字线）。
func (g *Generator) scanSignatures(ctx *canvas.Context, lay scanLayout, labels map[string]string, slip Slip) {
	g.drawSignature(ctx, lay.Sigs[0].X, lay.SignBaseline, lay.Sigs[0].W, labels[template.FieldHandler], slip.Handler)
	g.drawSignature(ctx, lay.Sigs[1].X, lay.SignBaseline, lay.Sigs[1].W, "复核", "")
	g.drawSignature(ctx, lay.Sigs[2].X, lay.SignBaseline, lay.Sigs[2].W, "批准", "")
}
