package pdfgen

import (
	"math"

	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 标准版（standard-a4-hw / standard-a4-rb）的版式常量（mm / pt）。版式按
// 1601 版扫描件重做：大幅粘贴区之下是「事由」行，再之下是金额行——左侧
// 「金额（大写）」标签格、中间 11 个单位格（单位字预印在固定锚点，黑色大写
// 字符右对齐紧邻其左、同一基线横向排列，仅「亿」左与「分」右画竖线）、右侧
// 「合计金额 ￥ 小写 元」；表格外下方是签字区（rb 三栏 / hw 四栏）。表格
// 外框（版心）由四边边距决定，默认边距的唯一真源是 template.DefaultMargins
// （现状几何：marginX 12、formY 26、formH 148）。
const (
	standardLabelW  = 30.0 // 「事由」「金额（大写）」标签格宽度
	standardTotalW  = 62.0 // 「合计金额」格宽度
	standardReasonH = 16.0 // 事由行（摘要两行）
	standardAmountH = 20.0 // 金额行
	standardUnitPt  = 12.0 // 单位小格里的预印单位字（与正文字号相当）
	standardDigitPt = 12.0 // 单位小格里的黑色大写数字（与单位同大）

	// standardDigitGap 是数字右缘到单位字左缘的间距。单位字左缘固定在
	// 格中心 + (12pt 全角数字槽宽 + 间距)/2，不随格内有无数字变化。
	standardDigitGap = 1.0

	// standardCircledCrossStroke 是「⊗」的线宽（mm），圆直径取 0.75 字高。
	standardCircledCrossStroke = 0.25

	standardTitlePt     = 20.0
	standardTitleLS     = 3.0
	standardTitleOffset = 20.5 // 标题基线在表格上边线之上多少（旧 194.5 − 174）
	standardSubOffset   = 13.5 // 英文副标题基线在表格上边线之上多少（旧 187.5 − 174）
	standardSubPt       = 8.0
	standardSubLS       = 0.5
	standardDateGap     = 6.5 // 日期行基线在表格上边线之上多少
	standardSignGapY    = 9.0 // 签字区基线在表格下边线之下多少

	// standardDateLabelMaxW 是日期标签位的宽度（mm）：标签（含冒号）超出时截断为
	// 省略号。labelPt 的全角字宽实测 3.88mm，最长合法覆盖（template.MaxLabelRunes
	// = 8 个字 + 全角冒号）宽 34.93mm，标签位取 36mm 留有余量——合法标签不会被截断。
	standardDateLabelMaxW = 36.0

	// standardPayeeGapFromDate 是标准版收款方距日期空位结束的额外留白（mm），
	// 与 sigGap 相加后让收款方离开日期、位于日期行中部（须与 sketch.ts 的
	// STANDARD.payeeGapFromDate 保持一致）。
	standardPayeeGapFromDate = 16.0
)

// standardLayout 是标准版的全部版式几何（mm）。
type standardLayout struct {
	Form  Rect // 表格外框
	Paste Rect // 粘贴区

	Reason      Rect // 事由整行
	ReasonLabel Rect // 「事由」标签格
	ReasonText  Rect // 摘要格

	AmountLabel Rect                     // 「金额（大写）」标签格
	Cells       [len(rmb.CellUnits)]Rect // 11 个单位小格，与 rmb.CellUnits 对齐
	Total       Rect                     // 「合计金额」格

	DateBaseline  float64
	TitleBaseline float64
	SubBaseline   float64
	SignBaseline  float64
	Sigs          []Rect // 签字栏位（基线见 SignBaseline），数量随变体为 3 或 4
}

// newStandardLayout 计算标准版在默认边距下的版式几何（测试与默认路径用）。
// sigCount 是签字栏数：rb 变体 3（报销人、复核、批准），hw 变体 4
// （经办人、证明人、复核、批准），各栏等宽。
func newStandardLayout(sigCount int) standardLayout {
	return newStandardLayoutWithMargins(sigCount, template.Margins{})
}

// newStandardLayoutWithMargins 计算标准版在给定四边边距下的版式几何。
// 零值 Margins 表示使用标准版默认边距。表格外框（版心）距纸张四边
// m.Left/m.Right/m.Top/m.Bottom，标题/副标题/日期基线在表格上边线之上、
// 签字基线在表格下边线之下，随表格边线联动。
func newStandardLayoutWithMargins(sigCount int, m template.Margins) standardLayout {
	if m.IsZero() {
		m = template.DefaultMargins(template.StandardA4HW)
	}
	form := Rect{X: m.Left, Y: m.Bottom, W: PageW - m.Left - m.Right, H: PageH - m.Top - m.Bottom}
	reasonY := form.Y + standardAmountH
	pasteY := reasonY + standardReasonH
	cellsX := form.X + standardLabelW
	totalX := form.Right() - standardTotalW
	cellW := (totalX - cellsX) / float64(len(rmb.CellUnits))
	signBaseline := form.Y - standardSignGapY
	colW := form.W / float64(sigCount)

	lay := standardLayout{
		Form:  form,
		Paste: Rect{X: form.X, Y: pasteY, W: form.W, H: form.Top() - pasteY},

		Reason:      Rect{X: form.X, Y: reasonY, W: form.W, H: standardReasonH},
		ReasonLabel: Rect{X: form.X, Y: reasonY, W: standardLabelW, H: standardReasonH},
		ReasonText:  Rect{X: cellsX, Y: reasonY, W: form.Right() - cellsX, H: standardReasonH},

		AmountLabel: Rect{X: form.X, Y: form.Y, W: standardLabelW, H: standardAmountH},
		Total:       Rect{X: totalX, Y: form.Y, W: standardTotalW, H: standardAmountH},

		TitleBaseline: form.Top() + standardTitleOffset,
		SubBaseline:   form.Top() + standardSubOffset,
		DateBaseline:  form.Top() + standardDateGap,
		SignBaseline:  signBaseline,
	}
	for i := range lay.Cells {
		lay.Cells[i] = Rect{X: cellsX + float64(i)*cellW, Y: form.Y, W: cellW, H: standardAmountH}
	}
	for i := 0; i < sigCount; i++ {
		lay.Sigs = append(lay.Sigs, Rect{X: form.X + float64(i)*colW, Y: signBaseline, W: colW})
	}
	return lay
}

func init() {
	drawers[template.StandardA4HW] = drawStandard
	drawers[template.StandardA4RB] = drawStandard
	drawers[template.StandardA4HWPayee] = drawStandard
	drawers[template.StandardA4RBPayee] = drawStandard
}

// drawStandard 绘制标准版整页。两个模板 ID 共用绘制器：witness 字段是否
// 存在决定签字区是四栏（经办人+证明人+复核+批准）还是三栏（报销人+复核+批准）。
func drawStandard(g *Generator, slip Slip) *canvas.Canvas {
	c := canvas.New(PageW, PageH)
	ctx := canvas.NewContext(c)
	tmpl, _ := template.Get(slip.TemplateID)
	sigCount := 3
	if _, ok := template.Field(tmpl, template.FieldWitness); ok {
		sigCount = 4
	}
	lay := newStandardLayoutWithMargins(sigCount, slip.Margins)
	labels := resolvedLabels(slip.TemplateID, slip.Labels)

	g.standardFrame(ctx, lay)
	g.standardHeader(ctx, lay, tmpl, labels, slip)
	g.standardReason(ctx, lay, labels, slip)
	g.standardAmount(ctx, lay, labels, slip)
	g.standardSignatures(ctx, lay, tmpl, labels, slip)
	return c
}

// standardFrame 画表格框线：全部是预印色。
func (g *Generator) standardFrame(ctx *canvas.Context, lay standardLayout) {
	g.preRect(ctx, lay.Form, StrokeHeavy)
	g.preRule(ctx, StrokeHeavy, lay.Form.X, lay.Paste.Y, lay.Form.Right(), lay.Paste.Y)
	g.preRule(ctx, StrokeLight, lay.Form.X, lay.Reason.Y, lay.Form.Right(), lay.Reason.Y)

	g.preRule(ctx, StrokeLight, lay.ReasonLabel.Right(), lay.Reason.Y, lay.ReasonLabel.Right(), lay.Paste.Y)
	g.preRule(ctx, StrokeLight, lay.AmountLabel.Right(), lay.Form.Y, lay.AmountLabel.Right(), lay.Reason.Y)
	g.preRule(ctx, StrokeLight, lay.Total.X, lay.Form.Y, lay.Total.X, lay.Reason.Y)
}

// standardHeader 画居中标题、英文副标题，以及日期行（左「<日期标签>： 年 月 日」、
// 右「单据及附件共 N 页」）。日期标签取 labels（覆盖优先，否则模板默认），
// 与其它栏名同一条解析路径；标签过长时截断为省略号且不越出标签位。带收款方
// 字段的模板在日期行中部（日期空位结束 + sigGap + standardPayeeGapFromDate）
// 印「<收款方标签>：<值>」，不紧贴日期、不与右侧附件数重叠。
func (g *Generator) standardHeader(ctx *canvas.Context, lay standardLayout, tmpl template.Template, labels map[string]string, slip Slip) {
	g.drawTitle(ctx, "原始凭证粘贴单", lay.Form.CenterX(), lay.TitleBaseline, standardTitlePt, standardTitleLS)
	drawPreText(ctx, g.preLatin(standardSubPt), "PASTE THE ORIGINAL RECEIPT", lay.Form.CenterX(), lay.SubBaseline, standardSubLS, canvas.Center)

	label := g.pre(labelPt, canvas.FontRegular)
	x := lay.Form.X + drawDateLabel(ctx, label, labels[template.FieldDate], lay.Form.X, lay.DateBaseline, standardDateLabelMaxW, canvas.Left) + sigGap
	g.drawDateSlots(ctx, x, lay.DateBaseline, slip.Date)
	g.drawAttachmentCount(ctx, lay.Form.Right(), lay.DateBaseline, labels[template.FieldAttachments], attachmentUnit(slip.TemplateID), slip.Attachments)
	if _, ok := template.Field(tmpl, template.FieldPayee); ok {
		payeeX := x + dateSlotsWidth(label) + sigGap + standardPayeeGapFromDate
		attW := attachmentCountWidth(label.FontFace, labels[template.FieldAttachments], attachmentUnit(slip.TemplateID), slip.Attachments)
		maxW := lay.Form.Right() - attW - sigGap - payeeX
		g.drawPayeeLine(ctx, payeeX, lay.DateBaseline, maxW, labels[template.FieldPayee], slip.Extra[template.FieldPayee])
	}
}

// standardReason 画「事由」行：预印栏名 + 黑色摘要（按字折行，不越格）。
func (g *Generator) standardReason(ctx *canvas.Context, lay standardLayout, labels map[string]string, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	g.drawCellLabel(ctx, labels[template.FieldSummary], lay.ReasonLabel, centerBaseline(label.FontFace, lay.ReasonLabel), 1.0)
	drawTypedBlock(ctx, g.typed(typedPt, canvas.FontRegular), slip.Summary, lay.ReasonText)
}

// standardAmount 画金额行：标签格、11 个单位小格（预印单位字在格内固定锚点、
// 黑色大写数字右对齐紧邻其左、同一基线垂直居中）、右侧合计金额（预印「￥」「元」
// 夹黑色小写）。单位字位置固定。
//
// 大写格按财务规范填写（多所高校财务处报销规范一致）：最高有效位之前的不涉及
// 高位画带圈叉「⊗」，涉及范围内为 0 的位写「零」，范围内不留空；金额为 nil 的
// 旧数据全部格位留空，只印单位。
func (g *Generator) standardAmount(ctx *canvas.Context, lay standardLayout, labels map[string]string, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	unit := g.pre(standardUnitPt, canvas.FontRegular)
	num := g.typed(standardDigitPt, canvas.FontRegular)

	g.drawCellLabel(ctx, "金额（大写）", lay.AmountLabel, centerBaseline(label.FontFace, lay.AmountLabel), 0)

	var chars [len(rmb.CellUnits)]string
	if slip.AmountCents != nil {
		chars = rmb.Cells(*slip.AmountCents)
	}
	// firstIdx 是第一个非空字符的下标（「零」也算非空）：它之前的高位格打 ⊗。
	firstIdx := len(chars)
	for i, ch := range chars {
		if ch != "" {
			firstIdx = i
			break
		}
	}
	ascentMax := math.Max(ascent(num.FontFace), ascent(unit.FontFace))
	descentMax := math.Max(descent(num.FontFace), descent(unit.FontFace))
	digitSlotW := textWidth(num.FontFace, "壹", 0)
	crossRadius := standardDigitPt * mmPerPt * 0.75 / 2
	for i, cell := range lay.Cells {
		baseline := cell.CenterY() - (ascentMax-descentMax)/2
		unitX := cell.CenterX() + (digitSlotW+standardDigitGap)/2
		drawPreText(ctx, unit, rmb.CellUnits[i], unitX, baseline, 0, canvas.Left)
		if slip.AmountCents == nil {
			continue // 旧数据：数字格全部留空，只印单位
		}
		slotCenter := unitX - standardDigitGap - digitSlotW/2
		switch {
		case i < firstIdx:
			drawCircledCross(ctx, slotCenter, cell.CenterY(), crossRadius)
		case chars[i] != "":
			drawTypedText(ctx, num, chars[i], unitX-standardDigitGap, baseline, 0, canvas.Right)
		default:
			// 涉及范围内该写零的位补「零」，不能留空。
			drawTypedText(ctx, num, "零", unitX-standardDigitGap, baseline, 0, canvas.Right)
		}
	}

	baselines := stackBaselines(lay.Total, label.FontFace, label.FontFace)
	g.drawCellLabel(ctx, labels[template.FieldAmount], lay.Total, baselines[0], 0.6)
	g.drawAmountLine(ctx, lay.Total.CenterX(), baselines[1], slip.AmountCents)
}

// drawCircledCross 在中心 (cx, cy) 画一个动态黑色的「⊗」：圆 + 两条对角线。
// 线宽 0.25mm，圆直径约为 0.75 字高；不依赖字体里的字符，避免字体缺字。
func drawCircledCross(ctx *canvas.Context, cx, cy, radius float64) {
	strokePath(ctx, InkTyped, standardCircledCrossStroke, cx, cy, canvas.Circle(radius))
	d := radius / math.Sqrt2
	strokeLine(ctx, InkTyped, standardCircledCrossStroke, cx-d, cy-d, cx+d, cy+d)
	strokeLine(ctx, InkTyped, standardCircledCrossStroke, cx-d, cy+d, cx+d, cy-d)
}

// drawAmountLine 以 centerX 为中心画「￥ 小写 元」：￥ 与元是预印色，数字是动态黑；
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

// standardSignatures 画表格外下方的签字栏：报销人（标签 + 姓名 + 签字线）、
// 复核与批准（只有标签与签字线）；hw 变体在报销人之后插入证明人一栏。
func (g *Generator) standardSignatures(ctx *canvas.Context, lay standardLayout, tmpl template.Template, labels map[string]string, slip Slip) {
	g.drawSignature(ctx, lay.Sigs[0].X, lay.SignBaseline, lay.Sigs[0].W, labels[template.FieldHandler], slip.Handler)
	idx := 1
	if _, ok := template.Field(tmpl, template.FieldWitness); ok {
		g.drawSignature(ctx, lay.Sigs[idx].X, lay.SignBaseline, lay.Sigs[idx].W, labels[template.FieldWitness], slip.Extra[template.FieldWitness])
		idx++
	}
	g.drawSignature(ctx, lay.Sigs[idx].X, lay.SignBaseline, lay.Sigs[idx].W, "复核", "")
	g.drawSignature(ctx, lay.Sigs[idx+1].X, lay.SignBaseline, lay.Sigs[idx+1].W, "批准", "")
}
