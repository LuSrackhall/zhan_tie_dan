package pdfgen

import (
	"math"

	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 简明版（simple-a4-hw / simple-a4-rb）的版式常量（mm / pt）。版式按参考
// 照片重做：左侧大幅粘贴区，右侧竖栏自上而下是费用名称/金额、领导审批，
// 粘贴区下方是合计人民币（大写）底栏，表格外下方是签字区。两种签名变体
// 共用同一套几何，签字区按模板是否声明 witness 决定栏数。表格外框（版心）
// 由四边边距决定，默认边距的唯一真源是 template.DefaultMargins（现状几何：
// marginX 12、formY 26、formH 154）。
const (
	simpleSideW    = 62.0 // 右侧竖栏宽度
	simpleFeeW     = 32.0 // 竖栏里费用名称列的宽度，其余是金额列
	simpleHeadH    = 9.0  // 费用名称 / 金额 栏名行
	simpleDataH    = 28.0 // 摘要与金额的数据格
	simpleLabelH   = 13.0 // 领导审批（只有栏名）
	simpleUpperH   = 14.0 // 合计人民币（大写）底栏
	simpleUpperPad = 3.0

	simpleTitlePt     = 20.0
	simpleTitleLS     = 3.0
	simpleTitleOffset = 12.0 // 标题基线在表格上边线之上多少（旧 192 − 180）
	simpleDateGap     = 5.5  // 日期基线在表格上边线之上多少
	simpleHintLS      = 2.0

	// simpleDateLabelMaxW 是日期标签位的宽度（mm）：标签（含冒号）超出时截断为
	// 省略号。labelPt 的全角字宽实测 3.88mm，最长合法覆盖（template.MaxLabelRunes
	// = 8 个字 + 全角冒号）宽 34.93mm，标签位取 36mm 留有余量——合法标签不会被截断。
	// 标签右对齐印在日期空位左侧，左缘最远到表格右缘内 79.6mm 处，不碰居中标题。
	simpleDateLabelMaxW = 36.0

	simpleSignGapY = 9.0  // 签字区基线在表格下边线之下多少
	simpleSigW     = 84.0 // 每个签字栏在默认/宽表格下的宽度上限，窄表格按可用宽自适应缩小
	simpleSigGapX  = 10.0

	// simpleAttachmentReserve 是简明版签字区右侧为「附单据 N 张」附件数块预留的
	// 宽度（mm）。默认标签「附单据」+ 数字格位（countSlot=9）+ 单位「张」实测约
	// 27.5mm；最长合法 8 字标签覆盖（template.MaxLabelRunes=8）+ 格位 + 单位约
	// 47mm。预留 50mm：默认标签留约 22mm 间距，最长标签也仍有约 3mm 间距，签字栏
	// 在任何合法表格宽下都不会与附件数块重叠（最窄表格宽 form.W=200 时第二栏右缘
	// 恰为 form.Right() − 50）。
	simpleAttachmentReserve = 50.0
)

// simpleLayout 是简明版的全部版式几何（mm）。
type simpleLayout struct {
	Form       Rect // 表格外框
	Paste      Rect // 粘贴区
	Upper      Rect // 合计人民币（大写）底栏
	FeeHead    Rect // 费用名称栏名
	AmountHead Rect // 金额栏名
	Fee        Rect // 摘要格
	Amount     Rect // 金额格
	Approval   Rect // 领导审批
	Blank      Rect // 领导审批下方留白

	DateBaseline  float64
	TitleBaseline float64
	SignBaseline  float64
	HandlerSig    Rect // 经办人（报销人）签字栏位（基线见 SignBaseline）
	WitnessSig    Rect // 证明人签字栏位
}

// newSimpleLayout 计算简明版在默认边距下的版式几何（测试与默认路径用）。
func newSimpleLayout() simpleLayout {
	return newSimpleLayoutWithMargins(template.Margins{})
}

// newSimpleLayoutWithMargins 计算简明版在给定四边边距下的版式几何。零值
// Margins 表示使用简明版默认边距。表格外框（版心）距纸张四边
// m.Left/m.Right/m.Top/m.Bottom，竖栏各格自表格上边线向下排：栏名行 →
// 数据格 → 领导审批（紧贴数据格）→ 留白。标题/日期基线在表格上边线之上，
// 签字基线在表格下边线之下，随表格边线联动。
func newSimpleLayoutWithMargins(m template.Margins) simpleLayout {
	if m.IsZero() {
		m = template.DefaultMargins(template.SimpleA4HW)
	}
	form := Rect{X: m.Left, Y: m.Bottom, W: PageW - m.Left - m.Right, H: PageH - m.Top - m.Bottom}
	sideX := form.Right() - simpleSideW
	amountX := sideX + simpleFeeW

	row := func(y, h float64) Rect { return Rect{X: sideX, Y: y, W: simpleSideW, H: h} }
	headY := form.Top() - simpleHeadH
	dataY := headY - simpleDataH
	approvalY := dataY - simpleLabelH

	lay := simpleLayout{
		Form:  form,
		Paste: Rect{X: form.X, Y: form.Y + simpleUpperH, W: sideX - form.X, H: form.H - simpleUpperH},
		Upper: Rect{X: form.X, Y: form.Y, W: sideX - form.X, H: simpleUpperH},

		FeeHead:    Rect{X: sideX, Y: headY, W: simpleFeeW, H: simpleHeadH},
		AmountHead: Rect{X: amountX, Y: headY, W: form.Right() - amountX, H: simpleHeadH},
		Fee:        Rect{X: sideX, Y: dataY, W: simpleFeeW, H: simpleDataH},
		Amount:     Rect{X: amountX, Y: dataY, W: form.Right() - amountX, H: simpleDataH},
		Approval:   row(approvalY, simpleLabelH),
		Blank:      Rect{X: sideX, Y: form.Y, W: simpleSideW, H: approvalY - form.Y},

		TitleBaseline: form.Top() + simpleTitleOffset,
		DateBaseline:  form.Top() + simpleDateGap,
		SignBaseline:  form.Y - simpleSignGapY,
	}
	// 签字栏宽随表格宽自适应：默认/宽表格（form.W=273）下为 simpleSigW=84；
	// 窄表格按可用宽缩小，右侧为附件数块预留 simpleAttachmentReserve，两栏之间
	// 留 simpleSigGapX，保证带 witness 时第二栏右缘不超过附件数块左缘、rb 单栏
	// 同样不重叠。
	sigW := math.Min(simpleSigW, math.Max(0, (form.W-simpleAttachmentReserve-simpleSigGapX)/2))
	lay.HandlerSig = Rect{X: form.X, Y: lay.SignBaseline, W: sigW}
	lay.WitnessSig = Rect{X: form.X + sigW + simpleSigGapX, Y: lay.SignBaseline, W: sigW}
	return lay
}

func init() {
	drawers[template.SimpleA4HW] = drawSimple
	drawers[template.SimpleA4RB] = drawSimple
	drawers[template.SimpleA4HWPayee] = drawSimple
	drawers[template.SimpleA4RBPayee] = drawSimple
}

// drawSimple 绘制简明版整页。两个模板 ID 共用绘制器：witness 字段是否存在
// 决定签字区是「经办人+证明人」还是「报销人」一栏。
func drawSimple(g *Generator, slip Slip) *canvas.Canvas {
	c := canvas.New(PageW, PageH)
	ctx := canvas.NewContext(c)
	lay := newSimpleLayoutWithMargins(slip.Margins)
	tmpl, _ := template.Get(slip.TemplateID)
	labels := resolvedLabels(slip.TemplateID, slip.Labels)

	g.simpleFrame(ctx, lay)
	g.simpleHeader(ctx, lay, tmpl, labels, slip)
	g.simplePasteHint(ctx, lay)
	g.simpleSide(ctx, lay, labels, slip)
	g.simpleUpper(ctx, lay, slip)
	g.simpleSignatures(ctx, lay, tmpl, labels, slip)
	return c
}

// simpleFrame 画表格框线：全部是预印色。
func (g *Generator) simpleFrame(ctx *canvas.Context, lay simpleLayout) {
	g.preRect(ctx, lay.Form, StrokeHeavy)
	sideX := lay.Fee.X
	g.preRule(ctx, StrokeHeavy, sideX, lay.Form.Y, sideX, lay.Form.Top())
	g.preRule(ctx, StrokeHeavy, lay.Form.X, lay.Paste.Y, sideX, lay.Paste.Y)

	g.preRule(ctx, StrokeLight, sideX, lay.FeeHead.Y, lay.Form.Right(), lay.FeeHead.Y)
	g.preRule(ctx, StrokeLight, sideX, lay.Fee.Y, lay.Form.Right(), lay.Fee.Y)
	g.preRule(ctx, StrokeLight, sideX, lay.Approval.Y, lay.Form.Right(), lay.Approval.Y)
	g.preRule(ctx, StrokeLight, lay.Amount.X, lay.Fee.Y, lay.Amount.X, lay.Form.Top())
}

// simpleHeader 画居中标题与右上角日期行（预印色「<日期标签>：」+ 预印色单位字 +
// 黑色数字）。日期标签取 labels（覆盖优先，否则模板默认），与其它栏名同一条
// 解析路径；标签过长时截断为省略号且不越出标签位。带收款方字段的模板在日期行
// 左侧空白处印「<收款方标签>：<值>」（与日期同基线）。
func (g *Generator) simpleHeader(ctx *canvas.Context, lay simpleLayout, tmpl template.Template, labels map[string]string, slip Slip) {
	g.drawTitle(ctx, "原始凭证粘贴单", lay.Form.CenterX(), lay.TitleBaseline, simpleTitlePt, simpleTitleLS)
	label := g.pre(labelPt, canvas.FontRegular)
	// 日期空位的位置与改动前一致（右对齐于表格右缘）；标签右对齐印在空位左侧，
	// 两者间距与 standard 版同为 sigGap。
	slotsX := lay.Form.Right() - dateSlotsWidth(label)
	drawDateLabel(ctx, label, labels[template.FieldDate], slotsX-sigGap, lay.DateBaseline, simpleDateLabelMaxW, canvas.Right)
	g.drawDateSlots(ctx, slotsX, lay.DateBaseline, slip.Date)
	if _, ok := template.Field(tmpl, template.FieldPayee); ok {
		titleFace := g.pre(simpleTitlePt, canvas.FontBold).FontFace
		titleW := spacedWidth(titleFace, "原始凭证粘贴单", simpleTitleLS)
		maxW := lay.Form.CenterX() - titleW/2 - sigGap - lay.Form.X
		g.drawPayeeLine(ctx, lay.Form.X, lay.DateBaseline, maxW, labels[template.FieldPayee], slip.Extra[template.FieldPayee])
	}
}

// simplePasteHint 画粘贴区中央的预印提示。
func (g *Generator) simplePasteHint(ctx *canvas.Context, lay simpleLayout) {
	main := g.pre(hintPt, canvas.FontRegular)
	sub := g.pre(hintSubPt, canvas.FontRegular)
	baselines := stackBaselines(lay.Paste, main.FontFace, sub.FontFace)
	drawPreText(ctx, main, "原始凭证粘贴处", lay.Paste.CenterX(), baselines[0], simpleHintLS, canvas.Center)
	drawPreText(ctx, sub, "发票、收据等按顺序从左至右粘贴", lay.Paste.CenterX(), baselines[1], 0, canvas.Center)
}

// simpleSide 画右侧竖栏：费用名称（摘要）与金额是动态内容，领导审批
// 只有预印栏名。合计行已按需求删除，领导审批紧贴数据格。
func (g *Generator) simpleSide(ctx *canvas.Context, lay simpleLayout, labels map[string]string, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	typed := g.typed(typedPt, canvas.FontRegular)

	headBaseline := centerBaseline(label.FontFace, lay.FeeHead)
	g.drawCellLabel(ctx, labels[template.FieldSummary], lay.FeeHead, headBaseline, 0.6)
	g.drawCellLabel(ctx, labels[template.FieldAmount], lay.AmountHead, headBaseline, 0.6)

	drawTypedBlock(ctx, typed, slip.Summary, lay.Fee)
	if slip.AmountCents != nil {
		text := fitLine(typed.FontFace, formatAmount(*slip.AmountCents), lay.Amount.W-2*cellPadX, 0)
		drawTypedText(ctx, typed, text, lay.Amount.CenterX(), centerBaseline(typed.FontFace, lay.Amount), 0, canvas.Center)
	}

	g.drawCellLabel(ctx, "领导审批", lay.Approval, centerBaseline(label.FontFace, lay.Approval), 1.0)
}

// simpleUpper 画底栏：预印栏名「合计人民币（大写）」后跟黑色大写金额。
func (g *Generator) simpleUpper(ctx *canvas.Context, lay simpleLayout, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	typed := g.typed(typedPt, canvas.FontRegular)
	baseline := centerBaseline(label.FontFace, lay.Upper)

	x := lay.Upper.X + simpleUpperPad
	x += drawPreText(ctx, label, "合计人民币（大写）", x, baseline, 0.5, canvas.Left)
	if slip.AmountCents == nil {
		return
	}
	x += typedGap
	maxW := lay.Upper.Right() - simpleUpperPad - x
	drawTypedText(ctx, typed, fitLine(typed.FontFace, rmb.Upper(*slip.AmountCents), maxW, 0), x, baseline, 0, canvas.Left)
}

// simpleSignatures 画表格外下方的签字区：hw 变体为经办人+证明人，rb 变体
// 只有报销人一栏（各 84mm），右侧附单据 N 张不变。
func (g *Generator) simpleSignatures(ctx *canvas.Context, lay simpleLayout, tmpl template.Template, labels map[string]string, slip Slip) {
	g.drawSignature(ctx, lay.HandlerSig.X, lay.SignBaseline, lay.HandlerSig.W, labels[template.FieldHandler], slip.Handler)
	if _, ok := template.Field(tmpl, template.FieldWitness); ok {
		g.drawSignature(ctx, lay.WitnessSig.X, lay.SignBaseline, lay.WitnessSig.W, labels[template.FieldWitness], slip.Extra[template.FieldWitness])
	}
	g.drawAttachmentCount(ctx, lay.Form.Right(), lay.SignBaseline, labels[template.FieldAttachments], attachmentUnit(slip.TemplateID), slip.Attachments)
}
