// Package pdfgen 用 tdewolff/canvas 矢量绘制 A4 横版绿印粘贴单 PDF，
// 是本项目版式的唯一事实来源。
package pdfgen

import (
	"bytes"
	"fmt"
	"io"
	"log"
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
// 探测串覆盖：版式固定文字、摘要、经办人、大写金额字符集，以及本次实际
// 要绘制的金额/大写/日期文本，保证缺字日志对新增栏目仍然有效。
func (g *Generator) MissingGlyphs(slip Slip) []rune {
	text := cjkProbe + slip.Summary + slip.Handler + rmbGlyphProbe
	if slip.AmountCents != nil {
		text += formatAmount(*slip.AmountCents) + rmb.Upper(*slip.AmountCents)
	}
	if slip.Date != nil {
		text += formatDate(*slip.Date)
	}
	face := g.family.Face(typedFontPt)
	return MissingGlyphs(face, text)
}

// RenderPDF 渲染一张单页 A4 横版粘贴单 PDF。
func (g *Generator) RenderPDF(slip Slip) ([]byte, error) {
	var buf bytes.Buffer
	if err := g.Write(&buf, slip); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Write 渲染 PDF 到 w。缺字（字体不覆盖的字符）只记日志，不中断渲染——
// 财务现场宁可打出缺字单据，也不能因一个生僻字整单失败。
func (g *Generator) Write(w io.Writer, slip Slip) error {
	if missing := g.MissingGlyphs(slip); 0 < len(missing) {
		log.Printf("pdfgen: 字体 %s 缺少字形 %q，PDF 中将以缺字呈现", g.spec.Path, string(missing))
	}

	lay := DefaultLayout()
	page := g.drawPage(lay, slip)

	doc := pdf.New(w, lay.Page.W, lay.Page.H, &pdf.Options{Compress: true, SubsetFonts: true})
	doc.SetLang("zh-CN")
	doc.SetInfo("原始凭证粘贴单", "", "", "", "")
	page.RenderTo(doc)
	if err := doc.Close(); err != nil {
		return fmt.Errorf("pdfgen: 写出 PDF 失败: %w", err)
	}
	return nil
}
