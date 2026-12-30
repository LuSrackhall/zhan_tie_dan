package pdfgen

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 两模板共用的字号（pt）与间距（mm）。
const (
	labelPt    = 11.0 // 栏名、签字标签、日期行
	labelMinPt = 7.5  // 窄栏位放不下时栏名可缩到的最小字号；再小就不像标签了
	typedPt    = 11.0 // 动态录入内容：摘要、金额、姓名、日期数字、附件数
	hintPt     = 14.0 // 粘贴区主提示
	hintSubPt  = 9.0  // 粘贴区小字提示

	cellPadX = 2.0 // 单元格左右内边距
	cellPadY = 1.6 // 单元格上下内边距
	typedGap = 1.2 // 栏名与它下方动态内容的间距
	lineMul  = 1.6 // 动态文本行高（字号倍数）

	labelShrinkStep = 0.25 // 栏名缩字号每档的步长（pt）：11pt → 7.5pt 共 14 档

	sigGap      = 1.5  // 签字栏内标签与签字线之间的水平间距
	sigHandArea = 25.0 // 姓名右侧至少留给手写签字的宽度（宽栏/默认）
	// sigHandAreaMin 是窄栏自适应缩减手写区时的下限（mm）：再小就不够落笔签名。
	// 最窄合法表格宽（standard left+right=77 → form.W=220，hw 每栏 55mm）下按
	// 3 字姓名算出的手写区约 22.3mm，仍高于本下限，故该下限只约束更长自定义标签
	// 的极端情形。
	sigHandAreaMin = 10.0
	// sigMinName 是签字姓名区至少要完整放下的姓名（3 字）：窄栏缩减手写区时用
	// 真实字体度量它的排版宽度，保证 3 字姓名不被 fitLine 截断。
	sigMinName = "张三丰"
	// sigNameFitSlack 是姓名区恰好放下 3 字姓名时预留的极小余量（mm），避免浮点
	// 舍入把「恰好等宽」判成超宽而被 fitLine 截断。
	sigNameFitSlack = 0.01
	sigLineDrop     = 1.0 // 签字线在文字基线下方的距离
	sigNameRise     = 0.9 // 签名姓名基线在签字线上方的高度
	sigNamePadX     = 2.0 // 签名姓名左端在线起点右侧的距离
	sigNamePadR     = 4.0 // 姓名可用宽度除手写区外再预留的右侧余量
	dateSlotGap     = 1.0 // 日期数字与它右侧单位字的间距
	countSlot       = 9.0 // 附件数数字格位的固定宽度（放得下 4 位数，也够手写）
	stackGap        = 1.4 // 同一格内上下两行文字之间的间距
)

// preprintedFace、typedFace 与 signatureFace 把三类字体面在类型上分开：
// 预印内容（栏名、标题、单位字、提示、英文副标签）只能拿到 preprintedFace，
// 动态录入内容只能拿到 typedFace，签名姓名只能拿到 signatureFace——颜色在
// 工厂里就定了，绘制器里没有「传错颜色」的写法。
type preprintedFace struct{ *canvas.FontFace }

type typedFace struct{ *canvas.FontFace }

type signatureFace struct{ *canvas.FontFace }

// pre 返回预印内容的字体面（Generator 的预印墨色）。
func (g *Generator) pre(pt float64, style canvas.FontStyle) preprintedFace {
	return preprintedFace{g.family.Face(pt, g.inkColor(), style)}
}

// preLatin 返回英文副标签用的预印字体面（Generator 的预印墨色）。
func (g *Generator) preLatin(pt float64) preprintedFace {
	return preprintedFace{g.latin().Face(pt, g.inkColor(), canvas.FontRegular)}
}

// typed 返回动态录入内容的字体面（InkTyped）。
func (g *Generator) typed(pt float64, style canvas.FontStyle) typedFace {
	return typedFace{g.family.Face(pt, InkTyped, style)}
}

// sig 返回签名姓名的字体面（固定 InkSignatureName）。
func (g *Generator) sig(pt float64, style canvas.FontStyle) signatureFace {
	return signatureFace{g.family.Face(pt, InkSignatureName, style)}
}

// drawPreText 画一行预印文字；drawTypedText 画一行动态文字。
func drawPreText(ctx *canvas.Context, face preprintedFace, s string, x, baseline, letterSpacing float64, align canvas.TextAlign) float64 {
	return drawText(ctx, face.FontFace, s, x, baseline, letterSpacing, align)
}

func drawTypedText(ctx *canvas.Context, face typedFace, s string, x, baseline, letterSpacing float64, align canvas.TextAlign) float64 {
	return drawText(ctx, face.FontFace, s, x, baseline, letterSpacing, align)
}

// preRect、preRule 画预印色框线。绘制器里的线只有这一种颜色。
func (g *Generator) preRect(ctx *canvas.Context, r Rect, width float64) {
	strokePath(ctx, g.inkColor(), width, r.X, r.Y, canvas.Rectangle(r.W, r.H))
}

func (g *Generator) preRule(ctx *canvas.Context, width, x1, y1, x2, y2 float64) {
	strokeLine(ctx, g.inkColor(), width, x1, y1, x2, y2)
}

// attachmentUnit 返回模板的附件数单位（张 / 页）；模板未注册时退回「张」。
func attachmentUnit(tmplID string) string {
	if tmpl, ok := template.Get(tmplID); ok {
		if f, ok := template.Field(tmpl, template.FieldAttachments); ok && f.Unit != "" {
			return f.Unit
		}
	}
	return "张"
}

// centerBaseline 返回让 face 在 r 里垂直居中的基线 y。
func centerBaseline(face *canvas.FontFace, r Rect) float64 {
	return r.CenterY() - (ascent(face)-descent(face))/2
}

// stackBaselines 返回 faces 自上而下在 r 里整体垂直居中时各自的基线。
func stackBaselines(r Rect, faces ...*canvas.FontFace) []float64 {
	h := -stackGap
	for _, face := range faces {
		h += ascent(face) + descent(face) + stackGap
	}
	baseline := r.CenterY() + h/2
	out := make([]float64, 0, len(faces))
	for _, face := range faces {
		baseline -= ascent(face)
		out = append(out, baseline)
		baseline -= descent(face) + stackGap
	}
	return out
}

// fitLine 把单行文本裁到 maxW 以内（含字距）：超宽时从尾部回退并补省略号；
// 连一个字加省略号都放不下时返回空串，绝不让文字越出给定宽度。
func fitLine(face *canvas.FontFace, s string, maxW, letterSpacing float64) string {
	s = strings.TrimSpace(s)
	if s == "" || maxW <= 0 {
		return ""
	}
	out := clipLines(face, []string{s}, 1, maxW)[0]
	if textWidth(face, out, letterSpacing) > maxW+1e-9 {
		return ""
	}
	return out
}

// drawCellLabel 在单元格 r 里水平居中印一个预印栏名，放不下时依次降级：
// 带字距放不下先去字距；labelPt 仍放不下就逐档缩小字号（每档 labelShrinkStep，
// 最小 labelMinPt）；缩到下限仍放不下才截断为省略号——标签再长也不会撑破
// 单元格，窄栏位里的 8 字标签则能完整印出。
//
// 缩小后的字号只影响这一条标签：垂直方向保持传入的 baseline（按原字号算出的
// 基线）不变，字变小后视觉重心比格中心略低零点几毫米，但不会与格内其它行
// 相撞；水平方向仍以 r.CenterX() 居中。
func (g *Generator) drawCellLabel(ctx *canvas.Context, s string, r Rect, baseline, letterSpacing float64) {
	maxW := r.W - 2*cellPadX
	face := g.pre(labelPt, canvas.FontRegular)
	if textWidth(face.FontFace, s, letterSpacing) > maxW {
		letterSpacing = 0
	}
	for pt := labelPt; pt > labelMinPt && textWidth(face.FontFace, s, letterSpacing) > maxW; pt -= labelShrinkStep {
		face = g.pre(pt-labelShrinkStep, canvas.FontRegular)
	}
	drawPreText(ctx, face, fitLine(face.FontFace, s, maxW, letterSpacing), r.CenterX(), baseline, letterSpacing, canvas.Center)
}

// drawTypedBlock 把动态文本按字折行印进 r：左对齐、自上而下，行数按 r 的高度
// 折算，超出的部分截断为省略号。返回实际画出的各行。
func drawTypedBlock(ctx *canvas.Context, face typedFace, s string, r Rect) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	lineH := typedPt * lineMul * mmPerPt
	maxLines := int(math.Floor((r.H-2*cellPadY)/lineH + 1e-9))
	if maxLines < 1 {
		return nil
	}
	inner := r.W - 2*cellPadX
	lines := clipLines(face.FontFace, wrapText(face.FontFace, s, inner), maxLines, inner)
	baseline := r.Top() - cellPadY - ascent(face.FontFace)
	for i, line := range lines {
		if line == "" {
			continue
		}
		drawTypedText(ctx, face, line, r.X+cellPadX, baseline-float64(i)*lineH, 0, canvas.Left)
	}
	return lines
}

// drawTitle 居中印预印绿标题。
func (g *Generator) drawTitle(ctx *canvas.Context, s string, centerX, baseline, pt, letterSpacing float64) {
	drawPreText(ctx, g.pre(pt, canvas.FontBold), s, centerX, baseline, letterSpacing, canvas.Center)
}

// signatureHandArea 返回签字栏里姓名右侧留给手写签字的宽度（avail 是标签后
// 签字线起点的可用宽，即栏位右缘 − 签字线起点）：宽栏（默认 25mm 放得下）用
// sigHandArea；窄栏按可用宽缩减，优先保证姓名区完整放下 sigMinName（3 字姓名，
// 宽度用真实字体度量），但手写区不低于 sigHandAreaMin。默认宽度（standard hw
// 每栏 68.25mm、simple 每栏 84mm）下可用宽足够，返回值仍恰为 sigHandArea。
func signatureHandArea(face *canvas.FontFace, avail float64) float64 {
	minNameW := textWidth(face, sigMinName, 0)
	return math.Min(sigHandArea, math.Max(sigHandAreaMin, avail-sigNamePadR-minNameW-sigNameFitSlack))
}

// drawSignature 在基线 baseline 上、从 x 起宽 w 的栏位里画一个签字栏：
// 预印色「标签：」后紧跟签字线，签字线延伸到栏位右缘；机器姓名用固定的
// 浅灰（InkSignatureName）印在线上方、线的左段，右侧留至少签名手写区
// （顺序自适应，见 signatureHandArea：宽栏至少 sigHandArea，窄栏缩减到
// sigHandAreaMin 以上、优先放得下 3 字姓名）供手写签字；姓名过长时截断为
// 省略号，手写区不被挤掉。没有姓名（复核、批准）时只画标签与线。
// 窄栏（standard-a4-hw 四栏，约 68.25mm）下若自定义标签过长导致姓名可用
// 宽度不足，姓名不印（优先保证标签与签字线）；默认 3 字标签不受影响。
func (g *Generator) drawSignature(ctx *canvas.Context, x, baseline, w float64, label, name string) {
	labelFace := g.pre(labelPt, canvas.FontRegular)
	nameFace := g.sig(labelPt, canvas.FontRegular)
	right := x + w
	lineY := baseline - sigLineDrop

	lineStart := x + drawPreText(ctx, labelFace, label+"：", x, baseline, 0, canvas.Left) + sigGap
	if lineStart > right {
		lineStart = right
	}
	// 姓名可用宽度 = 线宽 − 手写区 − 右侧余量；手写区按栏宽自适应。
	avail := right - lineStart
	handArea := signatureHandArea(nameFace.FontFace, avail)
	maxNameW := avail - handArea - sigNamePadR
	if fitted := fitLine(nameFace.FontFace, name, maxNameW, 0); fitted != "" {
		drawText(ctx, nameFace.FontFace, fitted, lineStart+sigNamePadX, lineY+sigNameRise, 0, canvas.Left)
	}
	g.preRule(ctx, StrokeLight, lineStart, lineY, right, lineY)
}

// attachmentCountWidth 返回 drawAttachmentCount 的整块排版宽度（标签 + 数字格位
// + 单位），用于给同一行左侧的收款方留位。
func attachmentCountWidth(face *canvas.FontFace, label, unit string, n *int) float64 {
	text := ""
	if n != nil {
		text = strconv.Itoa(*n)
	}
	slot := max(countSlot, textWidth(face, text, 0))
	return textWidth(face, label, 0) + sigGap + slot + sigGap + textWidth(face, unit, 0)
}

// drawAttachmentCount 右对齐印「标签 N 单位」：标签与单位是预印绿，数字是动态黑。
// 数字印在固定宽度的格位正中，n 为 nil 时格位留空供手写——预印层的位置不随
// 数字位数变化。数字宽度超出格位（非法数据）时格位按实际宽度撑开，不与标签重叠。
func (g *Generator) drawAttachmentCount(ctx *canvas.Context, rightX, baseline float64, label, unit string, n *int) {
	labelFace := g.pre(labelPt, canvas.FontRegular)
	numFace := g.typed(labelPt, canvas.FontRegular)

	text := ""
	if n != nil {
		text = strconv.Itoa(*n)
	}
	slot := max(countSlot, textWidth(numFace.FontFace, text, 0))
	unitX := rightX - textWidth(labelFace.FontFace, unit, 0)
	numX := unitX - sigGap - slot

	drawPreText(ctx, labelFace, label, numX-sigGap-textWidth(labelFace.FontFace, label, 0), baseline, 0, canvas.Left)
	if text != "" {
		drawTypedText(ctx, numFace, text, numX+slot/2, baseline, 0, canvas.Center)
	}
	drawPreText(ctx, labelFace, unit, unitX, baseline, 0, canvas.Left)
}

// dateSlot 是「年 月 日」日期里的一个单位格：单位字左侧留给数字的宽度（mm）。
type dateSlot struct {
	unit string
	slot float64
}

// dateSlots 是日期的三个单位格，年份位数多所以格位最宽。
var dateSlots = [...]dateSlot{{"年", 13.0}, {"月", 9.0}, {"日", 9.0}}

// dateLabelColon 是日期标签后的全角冒号：冒号随标签同色（预印绿），两者
// 一起裁剪，标签被截断时冒号不会孤零零留在纸上。
const dateLabelColon = "："

// dateLabelText 返回日期行的预印标签文字（标签 + 全角冒号）。
func dateLabelText(label string) string { return label + dateLabelColon }

// drawDateLabel 在日期行上印预印绿的「<标签>：」并返回它的排版宽度：标签过长
// 时由 fitLine 从尾部回退并补省略号，且不越过 maxW（标签位宽度），日期空位
// 不会被挤动。align 解释 x：Left 时 x 是标签左端，Right 时 x 是标签右端
// （标签紧贴它右侧的日期空位）。
func drawDateLabel(ctx *canvas.Context, face preprintedFace, label string, x, baseline, maxW float64, align canvas.TextAlign) float64 {
	return drawPreText(ctx, face, fitLine(face.FontFace, dateLabelText(label), maxW, 0), x, baseline, 0, align)
}

// drawPayeeLine 在日期行上印「<收款方标签>：<值>」：标签预印色、值动态黑，同一
// 基线左对齐。值空只印标签；超出 maxW 用 fitLine 截断防越界。返回实际画出的宽度。
func (g *Generator) drawPayeeLine(ctx *canvas.Context, x, baseline, maxW float64, label, value string) float64 {
	labelFace := g.pre(labelPt, canvas.FontRegular)
	typedFace := g.typed(typedPt, canvas.FontRegular)
	text := fitLine(labelFace.FontFace, dateLabelText(label), maxW, 0)
	w := drawPreText(ctx, labelFace, text, x, baseline, 0, canvas.Left)
	if w >= maxW {
		return w
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return w
	}
	text = fitLine(typedFace.FontFace, value, maxW-w, 0)
	drawTypedText(ctx, typedFace, text, x+w, baseline, 0, canvas.Left)
	return w + textWidth(typedFace.FontFace, text, 0)
}

// dateSlotsWidth 返回「年 月 日」整行的排版宽度（空位 + 单位字）。
func dateSlotsWidth(face preprintedFace) float64 {
	w := 0.0
	for _, s := range dateSlots {
		w += s.slot + face.TextWidth(s.unit)
	}
	return w
}

// drawDateSlots 从 x 起画「年 月 日」式日期：单位字预印绿，数字动态黑、印在各自
// 单位字左侧的格位里（右对齐贴近单位字）；date 为 nil 时格位留空供手写。
func (g *Generator) drawDateSlots(ctx *canvas.Context, x, baseline float64, date *time.Time) {
	pre := g.pre(labelPt, canvas.FontRegular)
	typed := g.typed(labelPt, canvas.FontRegular)
	texts := [len(dateSlots)]string{}
	if date != nil {
		texts[0] = strconv.Itoa(date.Year())
		texts[1] = strconv.Itoa(int(date.Month()))
		texts[2] = strconv.Itoa(date.Day())
	}
	for i, s := range dateSlots {
		if texts[i] != "" {
			drawTypedText(ctx, typed, texts[i], x+s.slot-dateSlotGap, baseline, 0, canvas.Right)
		}
		x += s.slot
		x += drawPreText(ctx, pre, s.unit, x, baseline, 0, canvas.Left)
	}
}

// resolvedLabels 返回模板 tmplID 的最终标签：Slip.Labels 里的覆盖优先，否则用
// 模板默认标签；不合法的覆盖由 template.Label 回退到默认，不会撑破版式。
func resolvedLabels(tmplID string, overrides map[string]string) map[string]string {
	tmpl, ok := template.Get(tmplID)
	if !ok {
		return map[string]string{}
	}
	return template.ResolvedLabels(tmpl, overrides)
}
