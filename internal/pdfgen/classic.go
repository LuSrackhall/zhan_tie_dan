package pdfgen

// 白底黑框 A4 横版样式（参照「A4 原始单据粘贴单横版 1601」表单照片）：
// 黑白单色、中英双语小号标签、大幅粘贴区、底带五列与金额大写分格。
// 版式蓝本见 plans/style-ref/style-b-reference.jpg（扫描件需逆时针旋转 90°）。

import (
	"image/color"
	"math"
	"strconv"

	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
)

// 白底黑框样式的版式几何，单位 mm。纸张与页边距沿用绿印样式的 A4 横版
// 内容区（左右各 12mm），表格整体贴合参考图：底部依次为金额大写行、
// 底带五列，其余为大幅粘贴区。
const (
	classicMarginLeft  = MarginLeft
	classicMarginRight = MarginRight
	classicBoxBottom   = 20.0  // 表格外框下边（距页底）
	classicBoxTop      = 166.0 // 表格外框上边
	classicWordsH      = 11.0  // 金额（大写）与合计金额行高度
	classicTrafficH    = 10.0  // 底带五列（部门/事由/报销人/复核/批准）高度
	classicLabelW      = 21.0  // 五列中每列的中英文标签小格宽度
	classicWordsLabelW = 40.0  // 金额大写行左侧标签区宽度
	classicTotalW      = 76.0  // 合计金额区宽度
	classicUnitCount   = 11    // 金额大写单位小格数（亿仟佰拾万仟佰拾元角分）
)

// classicTrafficWidths 是底带五列自左而右的列宽（mm，合计 273）。
var classicTrafficWidths = [5]float64{58, 63, 51, 48, 53}

// classicTrafficLabels 是底带五列的中英文标签。
var classicTrafficLabels = [5]struct{ zh, en string }{
	{"部门", "DEPARTMENT"},
	{"事由", "USE"},
	{"报销人", "PREPARED"},
	{"复核", "CHECKED"},
	{"批准", "APPROVAL"},
}

// 白底黑框样式各元素的字号（pt）与基线位置（mm，距页底）。
const (
	classicTitleFontPt = 24.0
	classicTitleLS     = 5.0 // mm，标题字距（参考图标题为大字疏排）

	classicSubFontPt = 9.5
	classicSubLS     = 0.6 // mm，副标题字距

	classicDateFontPt  = 11.0
	classicSmallFontPt = 7.0
	classicSmallLS     = 0.25 // mm

	classicTitleBaseline = 190.0
	classicSubBaseline   = 184.3
	classicDateBaseline  = 175.0
	classicSmallBaseline = 171.2

	// 日期行：标签右缘与「年 月 日」三个单位字的左缘锚点；
	// 数字右对齐进锚点前的手写空位。
	classicDateLabelRight = 144.0
	classicYearX          = 154.0
	classicMonthX         = 170.0
	classicDayX           = 186.0
	// 单据及附件行：末尾「页」字右对齐到表格右缘，下划线长度（mm）。
	classicAttachLineW = 14.0

	classicTrafficFontPt = 10.0
	classicTrafficEnPt   = 6.5
	classicTrafficEnLS   = 0.3 // mm

	classicValueFontPt = 9.0
	classicValueLineH  = 1.15 // 行高倍数

	classicWordsFontPt = 9.0
	classicWordsEnPt   = 6.5
	classicWordsEnLS   = 0.2  // mm
	classicUnitFontPt  = 7.5  // 预印单位字号
	classicCellCharPt  = 11.0 // 大写逐格字符字号

	classicPadX = 2.0 // 各格文字水平内边距
)

// inkBlack 是白底黑框样式的主墨色（参考图印刷为黑色线条与文字）。
var inkBlack = canvas.Hex("#111111")

// ClassicLayout 是白底黑框样式一次渲染用到的全部版式几何，单位 mm。
type ClassicLayout struct {
	Page          Rect
	Box           Rect
	PasteArea     Rect
	Traffic       [5]Rect  // 底带五列，标签小格在每列左侧
	TrafficLabels [5]Rect  // 每列左侧的中英文标签小格
	WordsRow      Rect     // 金额（大写）与合计金额整行
	WordsLabel    Rect     // 左侧「金额（大写）TOTAL AMOUNT IN WORDS」标签区
	UnitCells     [11]Rect // 11 个单位小格：亿仟佰拾万仟佰拾元角分
	TotalBox      Rect     // 右侧「合计金额 TOTAL AMOUNT ￥ 元」区
}

// DefaultClassicLayout 按参考图推导出整页几何。
func DefaultClassicLayout() ClassicLayout {
	contentW := PageW - classicMarginLeft - classicMarginRight
	box := Rect{X: classicMarginLeft, Y: classicBoxBottom, W: contentW, H: classicBoxTop - classicBoxBottom}
	wordsRow := Rect{X: box.X, Y: box.Y, W: box.W, H: classicWordsH}
	traffic := Rect{X: box.X, Y: wordsRow.Top(), W: box.W, H: classicTrafficH}
	paste := Rect{X: box.X, Y: traffic.Top(), W: box.W, H: box.Top() - traffic.Top()}

	var cols [5]Rect
	var labels [5]Rect
	x := box.X
	for i, w := range classicTrafficWidths {
		cols[i] = Rect{X: x, Y: traffic.Y, W: w, H: traffic.H}
		labels[i] = Rect{X: x, Y: traffic.Y, W: classicLabelW, H: traffic.H}
		x += w
	}

	wordsLabel := Rect{X: box.X, Y: wordsRow.Y, W: classicWordsLabelW, H: wordsRow.H}
	unitW := (box.W - classicWordsLabelW - classicTotalW) / classicUnitCount
	var units [11]Rect
	for i := range units {
		units[i] = Rect{X: wordsLabel.Right() + float64(i)*unitW, Y: wordsRow.Y, W: unitW, H: wordsRow.H}
	}
	total := Rect{X: units[classicUnitCount-1].Right(), Y: wordsRow.Y, W: classicTotalW, H: wordsRow.H}

	return ClassicLayout{
		Page:          Rect{W: PageW, H: PageH},
		Box:           box,
		PasteArea:     paste,
		Traffic:       cols,
		TrafficLabels: labels,
		WordsRow:      wordsRow,
		WordsLabel:    wordsLabel,
		UnitCells:     units,
		TotalBox:      total,
	}
}

// strokeInkPath 以指定颜色描边一个路径，不填充。
func strokeInkPath(ctx *canvas.Context, col color.Color, width, x, y float64, p *canvas.Path) {
	ctx.SetFill(nil)
	ctx.SetStrokeColor(col)
	ctx.SetStrokeWidth(width)
	ctx.DrawPath(x, y, p)
}

// strokeInkLine 以指定颜色在两点之间画一段线。
func strokeInkLine(ctx *canvas.Context, col color.Color, width, x1, y1, x2, y2 float64) {
	var p canvas.Path
	p.MoveTo(0, 0)
	p.LineTo(x2-x1, y2-y1)
	strokeInkPath(ctx, col, width, x1, y1, &p)
}

// classicDrawer 持有白底黑框样式一次渲染所需的全部状态。
type classicDrawer struct {
	g    *Generator
	lay  ClassicLayout
	slip Slip
}

// cjkFace 返回中文文字用字体面（主中文字体）。
func (d *classicDrawer) cjkFace(pt float64, style canvas.FontStyle) *canvas.FontFace {
	return d.g.family.Face(pt, inkBlack, style)
}

// latinFace 返回英文标签用字体面：优先系统拉丁无衬线字体，
// 不可用时回退中文字体（中文字库通常自带拉丁字形）。
func (d *classicDrawer) latinFace(pt float64, style canvas.FontStyle) *canvas.FontFace {
	return d.g.latin().Face(pt, inkBlack, style)
}

// drawClassicPage 绘制整页白底黑框粘贴单并返回画布。
func (g *Generator) drawClassicPage(lay ClassicLayout, slip Slip) *canvas.Canvas {
	c := canvas.New(lay.Page.W, lay.Page.H)
	ctx := canvas.NewContext(c)
	d := &classicDrawer{g: g, lay: lay, slip: slip}
	d.drawFrame(ctx)
	d.drawHeader(ctx)
	d.drawTraffic(ctx)
	d.drawWordsRow(ctx)
	return c
}

// drawFrame 画表格外框、底带五列与金额大写行的分隔线。
func (d *classicDrawer) drawFrame(ctx *canvas.Context) {
	lay := d.lay

	// 外框
	strokeInkPath(ctx, inkBlack, StrokeHeavy, lay.Box.X, lay.Box.Y, canvas.Rectangle(lay.Box.W, lay.Box.H))

	// 粘贴区 / 底带、底带 / 金额大写行之间的横线
	strokeInkLine(ctx, inkBlack, StrokeHeavy, lay.Box.X, lay.PasteArea.Y, lay.Box.Right(), lay.PasteArea.Y)
	strokeInkLine(ctx, inkBlack, StrokeHeavy, lay.Box.X, lay.WordsRow.Top(), lay.Box.Right(), lay.WordsRow.Top())

	// 底带五列：列分隔线与每列标签小格的右缘竖线
	for i := 0; i < len(lay.Traffic)-1; i++ {
		x := lay.Traffic[i].Right()
		strokeInkLine(ctx, inkBlack, StrokeLight, x, lay.Traffic[i].Y, x, lay.Traffic[i].Top())
	}
	for _, label := range lay.TrafficLabels {
		strokeInkLine(ctx, inkBlack, StrokeLight, label.Right(), label.Y, label.Right(), label.Top())
	}

	// 金额大写行：标签区右缘、11 个单位小格分隔线、合计金额区左缘
	strokeInkLine(ctx, inkBlack, StrokeLight, lay.WordsLabel.Right(), lay.WordsRow.Y, lay.WordsLabel.Right(), lay.WordsRow.Top())
	for i := 0; i < classicUnitCount-1; i++ {
		x := lay.UnitCells[i].Right()
		strokeInkLine(ctx, inkBlack, StrokeLight, x, lay.WordsRow.Y, x, lay.WordsRow.Top())
	}
	strokeInkLine(ctx, inkBlack, StrokeLight, lay.TotalBox.X, lay.WordsRow.Y, lay.TotalBox.X, lay.WordsRow.Top())
}

// drawHeader 画标题、副标题、日期行与「单据及附件共…页」。
// 有用户日期时按「2026 年 12 月 4 日」样式印入数字空位；无日期保留空位手写。
func (d *classicDrawer) drawHeader(ctx *canvas.Context) {
	centerX := d.lay.Page.W / 2

	titleFace := d.cjkFace(classicTitleFontPt, canvas.FontRegular)
	drawText(ctx, titleFace, "原始凭证粘贴单", centerX, classicTitleBaseline, classicTitleLS, canvas.Center)

	subFace := d.latinFace(classicSubFontPt, canvas.FontRegular)
	drawText(ctx, subFace, "PASTE THE ORIGINAL RECEIPT", centerX, classicSubBaseline, classicSubLS, canvas.Center)

	// 日期行：日期： 年 月 日（数字右对齐进各空位；有小号 DATE / Y M D 对照）。
	cjk := d.cjkFace(classicDateFontPt, canvas.FontRegular)
	small := d.latinFace(classicSmallFontPt, canvas.FontRegular)

	drawText(ctx, cjk, "日期：", classicDateLabelRight, classicDateBaseline, 0, canvas.Right)
	drawText(ctx, small, "DATE", classicDateLabelRight, classicSmallBaseline, classicSmallLS, canvas.Right)
	drawText(ctx, cjk, "年", classicYearX, classicDateBaseline, 0, canvas.Left)
	drawText(ctx, cjk, "月", classicMonthX, classicDateBaseline, 0, canvas.Left)
	drawText(ctx, cjk, "日", classicDayX, classicDateBaseline, 0, canvas.Left)

	// 小号 Y / M / D 居中在各数字空位下方。
	yCenter := (classicDateLabelRight + classicYearX) / 2
	mCenter := (classicYearX + textWidth(cjk, "年", 0) + classicMonthX) / 2
	dCenter := (classicMonthX + textWidth(cjk, "月", 0) + classicDayX) / 2
	drawText(ctx, small, "Y", yCenter, classicSmallBaseline, 0, canvas.Center)
	drawText(ctx, small, "M", mCenter, classicSmallBaseline, 0, canvas.Center)
	drawText(ctx, small, "D", dCenter, classicSmallBaseline, 0, canvas.Center)

	if t := d.slip.Date; t != nil {
		drawText(ctx, cjk, strconv.Itoa(t.Year()), classicYearX-1.5, classicDateBaseline, 0, canvas.Right)
		drawText(ctx, cjk, strconv.Itoa(int(t.Month())), classicMonthX-1.5, classicDateBaseline, 0, canvas.Right)
		drawText(ctx, cjk, strconv.Itoa(t.Day()), classicDayX-1.5, classicDateBaseline, 0, canvas.Right)
	}

	// 单据及附件共 ____ 页（右对齐表格右缘；横线供手写，不复制厂商信息）。
	pageW := textWidth(cjk, "页", 0)
	drawText(ctx, cjk, "页", d.lay.Box.Right(), classicDateBaseline, 0, canvas.Right)
	lineRight := d.lay.Box.Right() - pageW - 1.5
	lineLeft := lineRight - classicAttachLineW
	strokeInkLine(ctx, inkBlack, StrokeLight, lineLeft, classicDateBaseline-1.2, lineRight, classicDateBaseline-1.2)
	drawText(ctx, cjk, "单据及附件共", lineLeft-1.5, classicDateBaseline, 0, canvas.Right)
	drawText(ctx, small, "NUMBER OF ATTACHMENTS", d.lay.Box.Right(), classicSmallBaseline, classicSmallLS, canvas.Right)
}

// drawTraffic 画底带五列：只印栏名；「事由」格印摘要、「报销人」格印经办人。
func (d *classicDrawer) drawTraffic(ctx *canvas.Context) {
	zhFace := d.cjkFace(classicTrafficFontPt, canvas.FontRegular)
	enFace := d.latinFace(classicTrafficEnPt, canvas.FontRegular)

	for i, label := range classicTrafficLabels {
		box := d.lay.TrafficLabels[i]
		zhBase := box.Top() - 1.4 - ascent(zhFace)
		drawText(ctx, zhFace, label.zh, box.CenterX(), zhBase, 0, canvas.Center)
		enBase := zhBase - descent(zhFace) - 0.8 - ascent(enFace)
		drawText(ctx, enFace, label.en, box.CenterX(), enBase, classicTrafficEnLS, canvas.Center)
	}

	d.drawTrafficValue(ctx, d.lay.Traffic[1], d.slip.Summary) // 事由 ← 事项摘要
	d.drawTrafficValue(ctx, d.lay.Traffic[2], d.slip.Handler) // 报销人 ← 经办人
}

// drawTrafficValue 把文本按字折行印入某一列的书写空白区（标签小格右侧），
// 超出可用行数时由 clipLines 从尾部回退并补省略号。
func (d *classicDrawer) drawTrafficValue(ctx *canvas.Context, col Rect, text string) {
	if text == "" {
		return
	}
	face := d.cjkFace(classicValueFontPt, canvas.FontRegular)
	x := col.X + classicLabelW + classicPadX
	innerW := col.Right() - classicPadX - x
	if innerW <= 0 {
		return
	}
	lineH := classicValueFontPt * classicValueLineH * mmPerPt
	top := col.Top() - 1.2
	maxLines := int(math.Floor((top - (col.Y + 1.0)) / lineH))
	if maxLines < 1 {
		maxLines = 1
	}
	lines := wrapText(face, text, innerW)
	lines = clipLines(face, lines, maxLines, innerW)
	for i, ln := range lines {
		baseline := top - ascent(face) - float64(i)*lineH
		drawText(ctx, face, ln, x, baseline, 0, canvas.Left)
	}
}

// drawWordsRow 画金额（大写）行：左侧双语标签、11 个单位小格（预印单位，
// 有金额时逐格打印大写字符）、右侧合计金额（小写）。
func (d *classicDrawer) drawWordsRow(ctx *canvas.Context) {
	zhFace := d.cjkFace(classicWordsFontPt, canvas.FontRegular)
	enFace := d.latinFace(classicWordsEnPt, canvas.FontRegular)

	// 左侧标签区：金额（大写）/ TOTAL AMOUNT / IN WORDS。
	label := d.lay.WordsLabel
	labelX := label.X + classicPadX
	zhBase := label.Top() - 1.8 - ascent(zhFace)
	enBase1 := zhBase - descent(zhFace) - 0.6 - ascent(enFace)
	enBase2 := enBase1 - descent(enFace) - 0.5 - ascent(enFace)
	drawText(ctx, zhFace, "金额（大写）", labelX, zhBase, 0, canvas.Left)
	drawText(ctx, enFace, "TOTAL AMOUNT", labelX, enBase1, classicWordsEnLS, canvas.Left)
	drawText(ctx, enFace, "IN WORDS", labelX, enBase2, classicWordsEnLS, canvas.Left)

	// 11 个单位小格：预印单位在格底，大写字符逐格印在单位上方。
	unitFace := d.cjkFace(classicUnitFontPt, canvas.FontRegular)
	charFace := d.cjkFace(classicCellCharPt, canvas.FontRegular)
	unitBase := d.lay.WordsRow.Y + 2.8
	charBase := d.lay.WordsRow.Y + 7.4
	var cells [11]string
	if d.slip.AmountCents != nil {
		cells = rmb.Cells(*d.slip.AmountCents)
	}
	for i, cell := range d.lay.UnitCells {
		drawText(ctx, unitFace, rmb.CellUnits[i], cell.CenterX(), unitBase, 0, canvas.Center)
		if cells[i] != "" {
			drawText(ctx, charFace, cells[i], cell.CenterX(), charBase, 0, canvas.Center)
		}
	}

	// 右侧合计金额区：合计金额 / TOTAL AMOUNT / ￥（小写金额）元。
	total := d.lay.TotalBox
	totalX := total.X + classicPadX
	drawText(ctx, zhFace, "合计金额", totalX, zhBase, 0, canvas.Left)
	drawText(ctx, enFace, "TOTAL AMOUNT", totalX, enBase1, classicWordsEnLS, canvas.Left)

	moneyBase := enBase2
	yenFace := d.cjkFace(classicDateFontPt, canvas.FontRegular)
	drawText(ctx, yenFace, "￥", totalX, moneyBase, 0, canvas.Left)
	yenW := textWidth(yenFace, "￥", 0)
	lineLeft := totalX + yenW + 1.0
	lineRight := total.Right() - classicPadX - textWidth(yenFace, "元", 0) - 1.0
	strokeInkLine(ctx, inkBlack, StrokeLight, lineLeft, moneyBase-1.4, lineRight, moneyBase-1.4)
	drawText(ctx, yenFace, "元", total.Right()-classicPadX, moneyBase, 0, canvas.Right)
	if d.slip.AmountCents != nil {
		face := d.cjkFace(classicDateFontPt, canvas.FontRegular)
		innerW := lineRight - lineLeft - 1.0
		text := clipLines(face, []string{formatAmount(*d.slip.AmountCents)}, 1, innerW)[0]
		drawText(ctx, face, text, lineLeft+0.5, moneyBase, 0, canvas.Left)
	}
}
