package pdfgen

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
)

// mmPerPt 把 CSS/字号使用的磅值换算成毫米。
const mmPerPt = 25.4 / 72.0

// px 把 CSS 像素换算成毫米（1px = 25.4/96 mm）。
func px(n float64) float64 { return n * 25.4 / 96.0 }

// formatAmount 把分转成两位小数的元字符串，如 123456 → "1234.56"。
func formatAmount(cents int64) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

// formatDate 输出「2026 年 12 月 4 日」样式（头部日期栏用，不补前导零）。
func formatDate(t time.Time) string {
	return fmt.Sprintf("%d 年 %d 月 %d 日", t.Year(), int(t.Month()), t.Day())
}

// 印刷绿 #0f7a58 及其在浅色底上的等效色（蓝本用 opacity .75/.7 表现浅绿）。
var (
	inkGreen   = canvas.Hex("#0f7a58")
	inkHint    = color.RGBA{R: 75, G: 155, B: 130, A: 255} // 绿 75% 叠白
	inkHintSub = color.RGBA{R: 87, G: 162, B: 138, A: 255} // 绿 70% 叠白
)

// 版式内各元素的字号（pt）与间距（mm），逐条对应蓝本 CSS。
const (
	titleFontPt = 21.0
	titleTop    = 2.5
	titleLS     = 9.0 // px

	dateFontPt = 11.0
	dateTop    = 5.0
	dateRight  = 1.0
	dateLS     = 2.0 // px

	labelFontPt = 10.5
	labelTop    = 1.8 // padding: 1.8mm 2mm 0
	labelLS     = 1.0 // px

	hintFontPt    = 13.0
	hintTopLS     = 6.0 // px
	hintSubPt     = 9.0
	hintSubLS     = 1.0 // px
	hintSubGap    = 3.0 // mm, .hint .sub { margin-top: 3mm }
	attachPadB    = 2.0 // mm, .cell.attach { padding-bottom: 2mm }
	upperLabelX   = 3.0 // mm, .cell.upper .label { padding-left: 3mm }
	upperLS       = 2.0 // px
	upperTypedGap = 3.0 // mm，大写金额与「合计人民币（大写）」栏名的间距

	typedFontPt     = 11.0
	handlerTypedGap = 1.5 // mm, .cell.handler .typed { margin-top: 1.5mm }

	summaryLineHeight = 1.7 // .cell.fee-name .typed { line-height: 1.7 }
	summaryPadX       = 2.2
	summaryPadY       = 1.6
)

// face 生成指定字号、字重与颜色的字体面；字号单位是 pt。
func (g *Generator) face(pt float64, style canvas.FontStyle, col color.Color) *canvas.FontFace {
	return g.family.Face(pt, col, style)
}

// ascent 返回字体面基线以上的高度（mm）。
func ascent(face *canvas.FontFace) float64 {
	return face.Metrics().Ascent
}

// descent 返回字体面基线以下的深度（mm，正值）。
func descent(face *canvas.FontFace) float64 {
	m := face.Metrics()
	if m.Descent < 0 {
		return -m.Descent
	}
	return m.Descent
}

// textWidth 返回按 face 排版的字符串宽度；letterSpacing（mm）只计入字符之间。
func textWidth(face *canvas.FontFace, s string, letterSpacing float64) float64 {
	w := face.TextWidth(s)
	if n := utf8.RuneCountInString(s); letterSpacing != 0 && n > 1 {
		w += letterSpacing * float64(n-1)
	}
	return w
}

// drawText 在基线 baseline 处绘制一行文字，返回排版宽度。
// align 解释 x：Left 时 x 是左端，Center/Right 时 x 是中心/右端。
func drawText(ctx *canvas.Context, face *canvas.FontFace, s string, x, baseline float64, letterSpacing float64, align canvas.TextAlign) float64 {
	if s == "" {
		return 0
	}
	w := textWidth(face, s, letterSpacing)
	switch align {
	case canvas.Center:
		x -= w / 2
	case canvas.Right:
		x -= w
	}
	if letterSpacing == 0 {
		ctx.DrawText(x, baseline, canvas.NewTextLine(face, s, canvas.Left))
		return w
	}
	cursor := x
	for _, r := range s {
		rs := string(r)
		ctx.DrawText(cursor, baseline, canvas.NewTextLine(face, rs, canvas.Left))
		cursor += face.TextWidth(rs) + letterSpacing
	}
	return w
}

// strokePath 以印刷绿描边一个路径，不填充。
func strokePath(ctx *canvas.Context, width, x, y float64, p *canvas.Path) {
	ctx.SetFill(nil)
	ctx.SetStrokeColor(inkGreen)
	ctx.SetStrokeWidth(width)
	ctx.DrawPath(x, y, p)
}

// strokeLine 在两点之间画一段线。
func strokeLine(ctx *canvas.Context, width, x1, y1, x2, y2 float64) {
	var p canvas.Path
	p.MoveTo(0, 0)
	p.LineTo(x2-x1, y2-y1)
	strokePath(ctx, width, x1, y1, &p)
}

// drawer 持有一次渲染所需的全部状态。
type drawer struct {
	g    *Generator
	lay  Layout
	slip Slip
}

// drawPage 绘制整页粘贴单并返回画布。
func (g *Generator) drawPage(lay Layout, slip Slip) *canvas.Canvas {
	c := canvas.New(lay.Page.W, lay.Page.H)
	ctx := canvas.NewContext(c)
	d := &drawer{g: g, lay: lay, slip: slip}
	d.drawFrame(ctx)
	d.drawHeader(ctx)
	d.drawPasteArea(ctx)
	d.drawSideStrip(ctx)
	d.drawBottomBand(ctx)
	return c
}

// drawFrame 画表格边框与内部分隔线。
func (d *drawer) drawFrame(ctx *canvas.Context) {
	lay := d.lay

	// 外框
	strokePath(ctx, StrokeHeavy, lay.Form.X, lay.Form.Y, canvas.Rectangle(lay.Form.W, lay.Form.H))

	// 大粘贴区与右侧竖栏之间的竖线（重线）
	x := lay.PasteArea.Right()
	strokeLine(ctx, StrokeHeavy, x, lay.PasteArea.Y, x, lay.Form.Top())

	// 大粘贴区与底部横栏之间的横线（重线，只跨大粘贴区宽度）
	y := lay.PasteArea.Y
	strokeLine(ctx, StrokeHeavy, lay.Form.X, y, lay.PasteArea.Right(), y)

	// 底部横栏内部竖分隔线（重线）
	for i := 0; i < len(lay.BottomCells)-1; i++ {
		x := lay.BottomCells[i].Right()
		strokeLine(ctx, StrokeHeavy, x, lay.BottomCells[i].Y, x, lay.BottomCells[i].Top())
	}

	// 右侧竖栏内部横分隔线（细线）
	for i := 0; i < len(lay.SideCells)-1; i++ {
		y := lay.SideCells[i].Y
		strokeLine(ctx, StrokeLight, lay.SideCells[i].X, y, lay.SideCells[i].Right(), y)
	}
}

// drawHeader 画标题与日期：有日期时印「2026 年 12 月 4 日」样式，
// 无日期维持「年 月 日」占位供手写。
func (d *drawer) drawHeader(ctx *canvas.Context) {
	h := d.lay.Header

	titleFace := d.g.face(titleFontPt, canvas.FontBold, inkGreen)
	titleBaseline := h.Top() - titleTop - ascent(titleFace)
	drawText(ctx, titleFace, "原始凭证粘贴单", h.CenterX(), titleBaseline, px(titleLS), canvas.Center)

	dateFace := d.g.face(dateFontPt, canvas.FontRegular, inkGreen)
	dateBaseline := h.Top() - dateTop - ascent(dateFace)
	dateText := "年　　月　　日"
	if d.slip.Date != nil {
		dateText = formatDate(*d.slip.Date)
	}
	drawText(ctx, dateFace, dateText, h.Right()-dateRight, dateBaseline, px(dateLS), canvas.Right)
}

// drawPasteArea 画大粘贴区的提示文字（垂直居中）。
func (d *drawer) drawPasteArea(ctx *canvas.Context) {
	a := d.lay.PasteArea
	mainFace := d.g.face(hintFontPt, canvas.FontRegular, inkHint)
	subFace := d.g.face(hintSubPt, canvas.FontRegular, inkHintSub)

	mainLH := mainFace.LineHeight()
	subLH := subFace.LineHeight()
	top := a.CenterY() + (mainLH+hintSubGap+subLH)/2

	mainBaseline := top - ascent(mainFace)
	drawText(ctx, mainFace, "原 始 凭 证 粘 贴 处", a.CenterX(), mainBaseline, px(hintTopLS), canvas.Center)

	subBaseline := top - mainLH - hintSubGap - ascent(subFace)
	drawText(ctx, subFace, "发票、收据等按顺序从左至右粘贴", a.CenterX(), subBaseline, px(hintSubLS), canvas.Center)
}

// drawSideStrip 画右侧竖栏：费用名称格印摘要，金额格印小写金额，
// 其余格只印栏名。
func (d *drawer) drawSideStrip(ctx *canvas.Context) {
	labelFace := d.g.face(labelFontPt, canvas.FontRegular, inkGreen)
	labelBaseline := func(r Rect) float64 { return r.Top() - labelTop - ascent(labelFace) }

	fee := d.lay.SideCells[SideFeeName]
	drawText(ctx, labelFace, "费用名称", fee.CenterX(), labelBaseline(fee), px(labelLS), canvas.Center)
	d.drawSummary(ctx, labelFace, fee, labelBaseline(fee))

	for _, item := range []struct {
		cell  int
		label string
	}{
		{SideAmount, "金额"},
		{SideTotal, "合计"},
		{SideApproval, "领导审批"},
	} {
		cell := d.lay.SideCells[item.cell]
		drawText(ctx, labelFace, item.label, cell.CenterX(), labelBaseline(cell), px(labelLS), canvas.Center)
	}

	amount := d.lay.SideCells[SideAmount]
	d.drawAmount(ctx, labelFace, amount, labelBaseline(amount))

	attach := d.lay.SideCells[SideAttach]
	drawText(ctx, labelFace, "附单据", attach.CenterX(), labelBaseline(attach), px(labelLS), canvas.Center)
	drawText(ctx, labelFace, "　　张", attach.CenterX(), attach.Y+attachPadB+descent(labelFace), 0, canvas.Center)
}

// drawAmount 把金额（小写、两位小数）水平居中印入「金额」格栏名下方；
// 超宽时由 clipLines 从尾部回退并补省略号，防止溢出到相邻格。
func (d *drawer) drawAmount(ctx *canvas.Context, labelFace *canvas.FontFace, cell Rect, labelBaselineY float64) {
	if d.slip.AmountCents == nil {
		return
	}
	face := d.g.face(typedFontPt, canvas.FontRegular, inkGreen)
	baseline := labelBaselineY - descent(labelFace) - handlerTypedGap - ascent(face)
	innerW := cell.W - 2*2.0
	text := strings.TrimSpace(clipLines(face, []string{formatAmount(*d.slip.AmountCents)}, 1, innerW)[0])
	drawText(ctx, face, text, cell.CenterX(), baseline, 0, canvas.Center)
}

// drawSummary 把摘要按字折行印入费用名称格，超出格子高度的部分截断为省略号。
func (d *drawer) drawSummary(ctx *canvas.Context, labelFace *canvas.FontFace, cell Rect, labelBaselineY float64) {
	if d.slip.Summary == "" {
		return
	}
	face := d.g.face(typedFontPt, canvas.FontRegular, inkGreen)
	typedTop := labelBaselineY - descent(labelFace) - summaryPadY
	lineH := typedFontPt * summaryLineHeight * mmPerPt
	innerW := cell.W - 2*summaryPadX

	maxLines := int(math.Floor((typedTop - (cell.Y + summaryPadY)) / lineH))
	if maxLines < 1 {
		maxLines = 1
	}
	lines := wrapText(face, d.slip.Summary, innerW)
	lines = clipLines(face, lines, maxLines, innerW)

	x := cell.X + summaryPadX
	for i, ln := range lines {
		baseline := typedTop - ascent(face) - float64(i)*lineH
		drawText(ctx, face, ln, x, baseline, 0, canvas.Left)
	}
}

// drawBottomBand 画底部横栏：报销人格印经办人，合计大写格印大写金额，
// 其余格只印栏名。
func (d *drawer) drawBottomBand(ctx *canvas.Context) {
	labelFace := d.g.face(labelFontPt, canvas.FontRegular, inkGreen)
	labelBaseline := func(r Rect) float64 { return r.Top() - 2.2 - ascent(labelFace) }

	upper := d.lay.BottomCells[BottomUpper]
	const upperLabel = "合计人民币（大写）"
	drawText(ctx, labelFace, upperLabel, upper.X+upperLabelX, labelBaseline(upper), px(upperLS), canvas.Left)
	if d.slip.AmountCents != nil {
		face := d.g.face(typedFontPt, canvas.FontRegular, inkGreen)
		labelW := textWidth(labelFace, upperLabel, px(upperLS))
		x := upper.X + upperLabelX + labelW + upperTypedGap
		innerW := upper.Right() - 2.0 - x
		text := strings.TrimSpace(clipLines(face, []string{rmb.Upper(*d.slip.AmountCents)}, 1, innerW)[0])
		drawText(ctx, face, text, x, labelBaseline(upper), 0, canvas.Left)
	}

	for _, item := range []struct {
		cell  int
		label string
	}{
		{BottomLeader, "负责人"},
		{BottomReview, "复核"},
		{BottomAudit, "审核"},
	} {
		cell := d.lay.BottomCells[item.cell]
		drawText(ctx, labelFace, item.label, cell.CenterX(), labelBaseline(cell), px(labelLS), canvas.Center)
	}

	handler := d.lay.BottomCells[BottomHandler]
	drawText(ctx, labelFace, "报销人", handler.CenterX(), labelBaseline(handler), px(labelLS), canvas.Center)
	if d.slip.Handler != "" {
		face := d.g.face(typedFontPt, canvas.FontRegular, inkGreen)
		baseline := labelBaseline(handler) - descent(labelFace) - handlerTypedGap - ascent(face)
		innerW := handler.W - 2*2.0
		// 单行超宽时由 clipLines 从尾部回退并补省略号，防止溢出到相邻格。
		text := strings.TrimSpace(clipLines(face, []string{d.slip.Handler}, 1, innerW)[0])
		drawText(ctx, face, text, handler.CenterX(), baseline, 0, canvas.Center)
	}
}

// wrapText 按字（rune）贪心折行，保留原文的显式换行；行宽不超过 maxW。
func wrapText(face *canvas.FontFace, s string, maxW float64) []string {
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		var b strings.Builder
		curW := 0.0
		for _, r := range para {
			rw := face.TextWidth(string(r))
			if 0 < b.Len() && maxW < curW+rw {
				lines = append(lines, b.String())
				b.Reset()
				curW = 0
			}
			b.WriteRune(r)
			curW += rw
		}
		lines = append(lines, b.String())
	}
	for 0 < len(lines) && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// clipLines 把折行结果裁剪到 maxLines 行；行数被截断或末行自身超宽时，
// 从被截行尾部逐字回退并追加省略号，保证裁剪后每行宽度不超过 maxW。
// 单行输入（如经办人）未经 wrapText 折行，超宽时同样走裁剪分支。
func clipLines(face *canvas.FontFace, lines []string, maxLines int, maxW float64) []string {
	if maxLines < 1 {
		maxLines = 1
	}
	if len(lines) == 0 {
		return lines
	}
	clipped := append([]string(nil), lines[:min(len(lines), maxLines)]...)
	last := clipped[len(clipped)-1]
	if len(lines) <= maxLines && face.TextWidth(last) <= maxW {
		return clipped
	}
	const ellipsis = "…"
	for last != "" && maxW < face.TextWidth(last)+face.TextWidth(ellipsis) {
		_, size := utf8.DecodeLastRuneInString(last)
		last = last[:len(last)-size]
	}
	clipped[len(clipped)-1] = last + ellipsis
	return clipped
}
