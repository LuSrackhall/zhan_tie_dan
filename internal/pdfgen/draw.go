package pdfgen

import (
	"fmt"
	"image/color"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tdewolff/canvas"
)

// 版式几何的单位一律为毫米（mm），坐标系原点在纸张左下角、y 轴向上。
const (
	// PageW、PageH 是 A4 横版纸张尺寸。
	PageW = 297.0
	PageH = 210.0

	// StrokeHeavy、StrokeLight 是框线宽度：外框与主要分隔用重线，细分隔用轻线。
	StrokeHeavy = 0.35
	StrokeLight = 0.26
)

// mmPerPt 把 CSS/字号使用的磅值换算成毫米。
const mmPerPt = 25.4 / 72.0

// typedFontPt 是缺字探测与动态内容默认使用的字号（pt）。
const typedFontPt = 11.0

// Rect 是左下角为 (X, Y) 的矩形，单位 mm。
type Rect struct {
	X, Y, W, H float64
}

// Top 返回矩形上边线的 y 坐标。
func (r Rect) Top() float64 { return r.Y + r.H }

// Right 返回矩形右边线的 x 坐标。
func (r Rect) Right() float64 { return r.X + r.W }

// CenterX 返回矩形水平中心。
func (r Rect) CenterX() float64 { return r.X + r.W/2 }

// CenterY 返回矩形垂直中心。
func (r Rect) CenterY() float64 { return r.Y + r.H/2 }

// formatAmount 把分转成两位小数的元字符串，如 123456 → "1234.56"。
func formatAmount(cents int64) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

// formatDate 输出「2026 年 12 月 4 日」样式（头部日期栏用，不补前导零）。
func formatDate(t time.Time) string {
	return fmt.Sprintf("%d 年 %d 月 %d 日", t.Year(), int(t.Month()), t.Day())
}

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

// spacedWidth 返回逐字绘制（带字距）时的实际排版宽度：各字宽度之和加字距。
// 整串排版的宽度会因字偶间距（kerning）小于逐字宽度之和，不能用来给逐字
// 绘制的文字对齐。
func spacedWidth(face *canvas.FontFace, s string, letterSpacing float64) float64 {
	w := 0.0
	for _, r := range s {
		w += face.TextWidth(string(r))
	}
	if n := utf8.RuneCountInString(s); n > 1 {
		w += letterSpacing * float64(n-1)
	}
	return w
}

// drawText 在基线 baseline 处绘制一行文字，返回排版宽度（等于实际画出的宽度）。
// align 解释 x：Left 时 x 是左端，Center/Right 时 x 是中心/右端。
func drawText(ctx *canvas.Context, face *canvas.FontFace, s string, x, baseline float64, letterSpacing float64, align canvas.TextAlign) float64 {
	if s == "" {
		return 0
	}
	w := textWidth(face, s, letterSpacing)
	if letterSpacing != 0 {
		w = spacedWidth(face, s, letterSpacing)
	}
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

// strokePath 以指定颜色描边一个路径，不填充。
func strokePath(ctx *canvas.Context, col color.Color, width, x, y float64, p *canvas.Path) {
	ctx.SetFill(nil)
	ctx.SetStrokeColor(col)
	ctx.SetStrokeWidth(width)
	ctx.DrawPath(x, y, p)
}

// strokeLine 以指定颜色在两点之间画一段线。
func strokeLine(ctx *canvas.Context, col color.Color, width, x1, y1, x2, y2 float64) {
	var p canvas.Path
	p.MoveTo(0, 0)
	p.LineTo(x2-x1, y2-y1)
	strokePath(ctx, col, width, x1, y1, &p)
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
// 单行输入（如姓名）未经 wrapText 折行，超宽时同样走裁剪分支。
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
