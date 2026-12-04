// Package pdfgen 用 tdewolff/canvas 矢量绘制 A4 横版粘贴单 PDF，
// 是本项目版式的唯一事实来源。支持两种打印样式：绿印横版（默认）与
// 白底黑框横版（经典「原始单据粘贴单」样式，见 classic.go）。
package pdfgen

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/tdewolff/canvas"
	"github.com/tdewolff/canvas/renderers/pdf"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
)

// Slip 是一张粘贴单上由工具打印的内容：摘要进「费用名称」格，经办人进
// 「报销人」格，金额（小写）进右侧「金额」格，大写进底部「合计人民币
// （大写）」格，日期进头部「年 月 日」处。AmountCents 与 Date 为 nil 时
// 对应位置留空（旧数据/旧客户端），其余栏目留空手写。
type Slip struct {
	Summary     string     // 事项摘要
	Handler     string     // 经办人
	AmountCents *int64     // 金额（分）；nil 表示未填
	Date        *time.Time // 日期；nil 表示未填
}

// Options 控制字体解析。
type Options struct {
	// FontPath 是显式指定的字体文件；留空自动探测（也可用 ZTD_PDF_FONT 环境变量）。
	FontPath string
	// FontIndex 选择 .ttc/.otc 字体集合中的字体面。
	FontIndex int
	// DataFontsDir 是用户字体目录，其中的字体优先于系统字体。
	DataFontsDir string
}

// Generator 用解析好的中文字体渲染粘贴单 PDF，可复用。
type Generator struct {
	family *canvas.FontFamily
	spec   FontSpec
	// latinOnce 延迟解析英文标签用的拉丁字体族：白底黑框样式首次需要
	// 绘制或探测英文时才做系统字体查找，绿印样式的启动/渲染不承担该开销。
	latinOnce   sync.Once
	latinFamily *canvas.FontFamily
}

// New 解析中文字体并返回生成器。字体解析顺序：
// 显式路径（Options.FontPath 或 ZTD_PDF_FONT）> 用户字体目录 > 系统字体（宋体优先）。
func New(opts Options) (*Generator, error) {
	family, spec, err := LoadFont(opts)
	if err != nil {
		return nil, err
	}
	return &Generator{family: family, spec: spec}, nil
}

// FontSpec 返回本次实例解析到的字体文件信息。
func (g *Generator) FontSpec() FontSpec { return g.spec }

// MissingGlyphs 返回 slip 的文本与版式固定文字中，当前字体缺字的字符。
// 探测串覆盖：版式固定文字（含白底黑框样式的英文标签）、摘要、经办人、
// 大写金额字符集，以及本次实际要绘制的金额/大写/日期文本，保证缺字日志
// 对两种样式与新增栏目仍然有效。
func (g *Generator) MissingGlyphs(slip Slip, style Style) []rune {
	text := cjkProbe + slip.Summary + slip.Handler + rmbGlyphProbe
	if style == StyleClassicA4 {
		text += classicCJKProbe + strings.Join(rmb.CellUnits[:], "")
	}
	if slip.AmountCents != nil {
		text += formatAmount(*slip.AmountCents) + rmb.Upper(*slip.AmountCents)
	}
	if slip.Date != nil {
		text += formatDate(*slip.Date)
	}
	face := g.family.Face(typedFontPt)
	missing := MissingGlyphs(face, text)
	if style == StyleClassicA4 {
		// 英文标签实际用拉丁字体族绘制（主字体缺拉丁时自动回退），
		// 缺字检查跟随实际绘制所用的字体。
		missing = append(missing, MissingGlyphs(g.latin().Face(typedFontPt), classicLatinText)...)
	}
	return dedupeRunes(missing)
}

// dedupeRunes 按首次出现顺序去重，保持缺字日志简洁。
func dedupeRunes(runes []rune) []rune {
	if len(runes) < 2 {
		return runes
	}
	seen := make(map[rune]bool, len(runes))
	out := runes[:0]
	for _, r := range runes {
		if seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

// RenderPDF 以指定样式渲染一张单页 A4 横版粘贴单 PDF。
func (g *Generator) RenderPDF(slip Slip, style Style) ([]byte, error) {
	var buf bytes.Buffer
	if err := g.Write(&buf, slip, style); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Write 以指定样式渲染 PDF 到 w。缺字（字体不覆盖的字符）只记日志，不中断
// 渲染——财务现场宁可打出缺字单据，也不能因一个生僻字整单失败。
func (g *Generator) Write(w io.Writer, slip Slip, style Style) error {
	if !ValidStyle(style) {
		return fmt.Errorf("pdfgen: 未知的打印样式 %q", string(style))
	}
	if missing := g.MissingGlyphs(slip, style); 0 < len(missing) {
		log.Printf("pdfgen: 字体 %s 缺少字形 %q，PDF 中将以缺字呈现", g.spec.Path, string(missing))
	}

	var page *canvas.Canvas
	pageW, pageH := PageW, PageH
	switch style {
	case StyleGreenA4:
		page = g.drawPage(DefaultLayout(), slip)
	case StyleClassicA4:
		page = g.drawClassicPage(DefaultClassicLayout(), slip)
	}

	doc := pdf.New(w, pageW, pageH, &pdf.Options{Compress: true, SubsetFonts: true})
	doc.SetLang("zh-CN")
	doc.SetInfo("原始凭证粘贴单", "", "", "", "")
	page.RenderTo(doc)
	if err := doc.Close(); err != nil {
		return fmt.Errorf("pdfgen: 写出 PDF 失败: %w", err)
	}
	return nil
}
