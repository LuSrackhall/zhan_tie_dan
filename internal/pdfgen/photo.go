package pdfgen

import (
	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 模板 A photo-a4 的版式常量（mm / pt）。版式按参考照片重做：左侧大幅粘贴区，
// 右侧竖栏自上而下是费用名称/金额、合计、领导审批，粘贴区下方是合计人民币
// （大写）底栏，表格外下方是签字区。
const (
	photoMarginX = 12.0
	photoFormY   = 26.0
	photoFormH   = 154.0

	photoSideW    = 62.0 // 右侧竖栏宽度
	photoFeeW     = 32.0 // 竖栏里费用名称列的宽度，其余是金额列
	photoHeadH    = 9.0  // 费用名称 / 金额 栏名行
	photoDataH    = 28.0 // 摘要与金额的数据格
	photoLabelH   = 13.0 // 合计、领导审批（只有栏名）
	photoUpperH   = 14.0 // 合计人民币（大写）底栏
	photoUpperPad = 3.0

	photoTitlePt       = 20.0
	photoTitleLS       = 3.0
	photoTitleBaseline = 192.0
	photoDateGap       = 5.5 // 日期基线在表格上边线之上多少
	photoHintLS        = 2.0

	// photoDateLabelMaxW 是日期标签位的宽度（mm）：标签（含冒号）超出时截断为
	// 省略号。labelPt 的全角字宽实测 3.88mm，最长合法覆盖（template.MaxLabelRunes
	// = 8 个字 + 全角冒号）宽 34.93mm，标签位取 36mm 留有余量——合法标签不会被截断。
	// 标签右对齐印在日期空位左侧，左缘最远到表格右缘内 79.6mm 处，不碰居中标题。
	photoDateLabelMaxW = 36.0

	photoSignGapY = 9.0  // 签字区基线在表格下边线之下多少
	photoSigW     = 84.0 // 每个签字栏的宽度
	photoSigGapX  = 10.0
)

// photoLayout 是模板 A 的全部版式几何（mm）。
type photoLayout struct {
	Form       Rect // 表格外框
	Paste      Rect // 粘贴区
	Upper      Rect // 合计人民币（大写）底栏
	FeeHead    Rect // 费用名称栏名
	AmountHead Rect // 金额栏名
	Fee        Rect // 摘要格
	Amount     Rect // 金额格
	Total      Rect // 合计
	Approval   Rect // 领导审批
	Blank      Rect // 领导审批下方留白

	DateBaseline float64
	SignBaseline float64
	HandlerSig   Rect // 经办人签字栏位（基线见 SignBaseline）
	WitnessSig   Rect // 证明人签字栏位
}

// newPhotoLayout 计算模板 A 的版式几何。表格在纸面左右留 photoMarginX，
// 竖栏各格自表格上边线向下排。
func newPhotoLayout() photoLayout {
	form := Rect{X: photoMarginX, Y: photoFormY, W: PageW - 2*photoMarginX, H: photoFormH}
	sideX := form.Right() - photoSideW
	amountX := sideX + photoFeeW

	row := func(y, h float64) Rect { return Rect{X: sideX, Y: y, W: photoSideW, H: h} }
	headY := form.Top() - photoHeadH
	dataY := headY - photoDataH
	totalY := dataY - photoLabelH
	approvalY := totalY - photoLabelH

	lay := photoLayout{
		Form:  form,
		Paste: Rect{X: form.X, Y: form.Y + photoUpperH, W: sideX - form.X, H: form.H - photoUpperH},
		Upper: Rect{X: form.X, Y: form.Y, W: sideX - form.X, H: photoUpperH},

		FeeHead:    Rect{X: sideX, Y: headY, W: photoFeeW, H: photoHeadH},
		AmountHead: Rect{X: amountX, Y: headY, W: form.Right() - amountX, H: photoHeadH},
		Fee:        Rect{X: sideX, Y: dataY, W: photoFeeW, H: photoDataH},
		Amount:     Rect{X: amountX, Y: dataY, W: form.Right() - amountX, H: photoDataH},
		Total:      row(totalY, photoLabelH),
		Approval:   row(approvalY, photoLabelH),
		Blank:      Rect{X: sideX, Y: form.Y, W: photoSideW, H: approvalY - form.Y},

		DateBaseline: form.Top() + photoDateGap,
		SignBaseline: form.Y - photoSignGapY,
	}
	lay.HandlerSig = Rect{X: form.X, Y: lay.SignBaseline, W: photoSigW}
	lay.WitnessSig = Rect{X: form.X + photoSigW + photoSigGapX, Y: lay.SignBaseline, W: photoSigW}
	return lay
}

func init() {
	drawers[template.PhotoA4] = drawPhotoA4
}

// drawPhotoA4 绘制模板 A（绿印粘贴单 · 照片版）整页。
func drawPhotoA4(g *Generator, slip Slip) *canvas.Canvas {
	c := canvas.New(PageW, PageH)
	ctx := canvas.NewContext(c)
	lay := newPhotoLayout()
	labels := resolvedLabels(template.PhotoA4, slip.Labels)

	photoFrame(ctx, lay)
	g.photoHeader(ctx, lay, labels, slip)
	g.photoPasteHint(ctx, lay)
	g.photoSide(ctx, lay, labels, slip)
	g.photoUpper(ctx, lay, slip)
	g.photoSignatures(ctx, lay, labels, slip)
	return c
}

// photoFrame 画表格框线：全部是预印绿。
func photoFrame(ctx *canvas.Context, lay photoLayout) {
	preRect(ctx, lay.Form, StrokeHeavy)
	sideX := lay.Fee.X
	preRule(ctx, StrokeHeavy, sideX, lay.Form.Y, sideX, lay.Form.Top())
	preRule(ctx, StrokeHeavy, lay.Form.X, lay.Paste.Y, sideX, lay.Paste.Y)

	preRule(ctx, StrokeLight, sideX, lay.FeeHead.Y, lay.Form.Right(), lay.FeeHead.Y)
	preRule(ctx, StrokeLight, sideX, lay.Fee.Y, lay.Form.Right(), lay.Fee.Y)
	preRule(ctx, StrokeLight, sideX, lay.Total.Y, lay.Form.Right(), lay.Total.Y)
	preRule(ctx, StrokeLight, sideX, lay.Approval.Y, lay.Form.Right(), lay.Approval.Y)
	preRule(ctx, StrokeLight, lay.Amount.X, lay.Fee.Y, lay.Amount.X, lay.Form.Top())
}

// photoHeader 画居中标题与右上角日期行（绿色「<日期标签>：」+ 绿色单位字 +
// 黑色数字）。日期标签取 labels（覆盖优先，否则模板默认），与其它栏名同一条
// 解析路径；标签过长时截断为省略号且不越出标签位。
func (g *Generator) photoHeader(ctx *canvas.Context, lay photoLayout, labels map[string]string, slip Slip) {
	g.drawTitle(ctx, "原始凭证粘贴单", PageW/2, photoTitleBaseline, photoTitlePt, photoTitleLS)
	label := g.pre(labelPt, canvas.FontRegular)
	// 日期空位的位置与改动前一致（右对齐于表格右缘）；标签右对齐印在空位左侧，
	// 两者间距与 scan 版同为 sigGap。
	slotsX := lay.Form.Right() - dateSlotsWidth(label)
	drawDateLabel(ctx, label, labels[template.FieldDate], slotsX-sigGap, lay.DateBaseline, photoDateLabelMaxW, canvas.Right)
	g.drawDateSlots(ctx, slotsX, lay.DateBaseline, slip.Date)
}

// photoPasteHint 画粘贴区中央的预印提示。
func (g *Generator) photoPasteHint(ctx *canvas.Context, lay photoLayout) {
	main := g.pre(hintPt, canvas.FontRegular)
	sub := g.pre(hintSubPt, canvas.FontRegular)
	baselines := stackBaselines(lay.Paste, main.FontFace, sub.FontFace)
	drawPreText(ctx, main, "原始凭证粘贴处", lay.Paste.CenterX(), baselines[0], photoHintLS, canvas.Center)
	drawPreText(ctx, sub, "发票、收据等按顺序从左至右粘贴", lay.Paste.CenterX(), baselines[1], 0, canvas.Center)
}

// photoSide 画右侧竖栏：费用名称（摘要）与金额是动态内容，合计与领导审批
// 只有预印栏名。
func (g *Generator) photoSide(ctx *canvas.Context, lay photoLayout, labels map[string]string, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	typed := g.typed(typedPt, canvas.FontRegular)

	headBaseline := centerBaseline(label.FontFace, lay.FeeHead)
	drawCellLabel(ctx, label, labels[template.FieldSummary], lay.FeeHead, headBaseline, 0.6)
	drawCellLabel(ctx, label, labels[template.FieldAmount], lay.AmountHead, headBaseline, 0.6)

	drawTypedBlock(ctx, typed, slip.Summary, lay.Fee)
	if slip.AmountCents != nil {
		text := fitLine(typed.FontFace, formatAmount(*slip.AmountCents), lay.Amount.W-2*cellPadX, 0)
		drawTypedText(ctx, typed, text, lay.Amount.CenterX(), centerBaseline(typed.FontFace, lay.Amount), 0, canvas.Center)
	}

	drawCellLabel(ctx, label, "合计", lay.Total, centerBaseline(label.FontFace, lay.Total), 1.5)
	drawCellLabel(ctx, label, "领导审批", lay.Approval, centerBaseline(label.FontFace, lay.Approval), 1.0)
}

// photoUpper 画底栏：预印栏名「合计人民币（大写）」后跟黑色大写金额。
func (g *Generator) photoUpper(ctx *canvas.Context, lay photoLayout, slip Slip) {
	label := g.pre(labelPt, canvas.FontRegular)
	typed := g.typed(typedPt, canvas.FontRegular)
	baseline := centerBaseline(label.FontFace, lay.Upper)

	x := lay.Upper.X + photoUpperPad
	x += drawPreText(ctx, label, "合计人民币（大写）", x, baseline, 0.5, canvas.Left)
	if slip.AmountCents == nil {
		return
	}
	x += typedGap
	maxW := lay.Upper.Right() - photoUpperPad - x
	drawTypedText(ctx, typed, fitLine(typed.FontFace, rmb.Upper(*slip.AmountCents), maxW, 0), x, baseline, 0, canvas.Left)
}

// photoSignatures 画表格外下方的签字区：经办人、证明人（标签 + 姓名 + 签字线），
// 右对齐「附单据 N 张」。
func (g *Generator) photoSignatures(ctx *canvas.Context, lay photoLayout, labels map[string]string, slip Slip) {
	g.drawSignature(ctx, lay.HandlerSig.X, lay.SignBaseline, lay.HandlerSig.W, labels[template.FieldHandler], slip.Handler)
	g.drawSignature(ctx, lay.WitnessSig.X, lay.SignBaseline, lay.WitnessSig.W, labels[template.FieldWitness], slip.Extra[template.FieldWitness])
	g.drawAttachmentCount(ctx, lay.Form.Right(), lay.SignBaseline, labels[template.FieldAttachments], attachmentUnit(template.PhotoA4), slip.Attachments)
}
