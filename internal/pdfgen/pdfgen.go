// Package pdfgen 用 tdewolff/canvas 矢量绘制 A4 横版粘贴单 PDF，
// 是本项目版式的唯一事实来源。每张粘贴单按它绑定的模板渲染：模板决定
// 画哪些栏目、字段落在纸上的什么位置。本包提供字体解析、绘制原语、模板
// 绘制器的注册表入口，以及内置模板的绘制器（simple.go、standard.go）。
//
// 墨色铁律：预印内容（框线、标题、栏名、单位字、签字线、占位提示、英文
// 副标签）一律用 Generator 的预印墨色（默认 InkPreprinted，可由配置覆盖），
// 动态录入内容（日期数字、摘要、金额小写、大写、附件数）一律 InkTyped，
// 签名姓名一律固定的 InkSignatureName。绘制器通过 pre / typed / sig 三个
// face 工厂取字体面，颜色在工厂里就定了。
package pdfgen

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"io"
	"log"
	"sync"
	"time"

	"github.com/tdewolff/canvas"
	"github.com/tdewolff/canvas/renderers/pdf"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// ErrUnknownTemplate 表示粘贴单绑定的模板没有注册绘制器。渲染绝不静默
// 回退到别的版式——按错的版式出单比报错严重得多。
var ErrUnknownTemplate = errors.New("模板未注册绘制器")

// Slip 是一张粘贴单上由工具打印的内容：模板 ID 决定版式，其余字段是
// 该模板字段清单里的值。AmountCents、Date、Attachments 为 nil 表示未填
// （旧数据），对应位置留空供手写。
type Slip struct {
	// TemplateID 是粘贴单建单时绑定的模板。
	TemplateID string
	// Summary 是事项摘要。
	Summary string
	// Handler 是经办人（报销人）。
	Handler string
	// AmountCents 是金额（分）；nil 表示未填。
	AmountCents *int64
	// Date 是日期；nil 表示未填。
	Date *time.Time
	// Attachments 是附件数；nil 表示未填。
	Attachments *int
	// Extra 是模板专有字段值（key 为字段标识，如 witness）。
	Extra map[string]string
	// Labels 是该模板的标签覆盖（已解析），由调用方从 config 注入；
	// 绘制器取标签时用「覆盖优先，否则模板默认」。
	Labels map[string]string
	// Margins 是该模板的四边边距（版心距纸张四边，mm）；零值表示使用该
	// 模板的默认边距（template.DefaultMargins）。
	Margins template.Margins
}

// Options 控制字体解析与预印墨色。
type Options struct {
	// FontPath 是显式指定的字体文件；留空自动探测（也可用 ZTD_PDF_FONT 环境变量）。
	FontPath string
	// FontIndex 选择 .ttc/.otc 字体集合中的字体面。
	FontIndex int
	// DataFontsDir 是用户字体目录，其中的字体优先于系统字体。
	DataFontsDir string
	// Ink 是预印墨色（#RRGGBB）；留空用 InkPreprinted，非法值让 New 返回错误。
	Ink string
}

// drawerFunc 绘制一个模板的整页并返回画布（单位 mm，A4 横版）。
type drawerFunc func(g *Generator, slip Slip) *canvas.Canvas

// drawers 是模板绘制器注册表：模板 ID → 绘制函数。绘制器本体由各自的
// 模板实现注册；未注册的 ID 在渲染时报 ErrUnknownTemplate，不静默回退。
var drawers = map[string]drawerFunc{}

// Generator 用解析好的中文字体渲染粘贴单 PDF，可复用。
type Generator struct {
	family *canvas.FontFamily
	spec   FontSpec
	// ink 是预印墨色；零值 Generator 不可用于绘制，New 总会填入默认色。
	// 运行时可通过 SetInk 更新，读写由 inkMu 保护（HTTP 设置接口与渲染并发）。
	inkMu sync.RWMutex
	ink   color.RGBA
	// latinOnce 延迟解析英文标签用的拉丁字体族：只有首次需要绘制或探测
	// 英文时才做系统字体查找，其余模板的启动/渲染不承担该开销。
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
	ink := InkPreprinted
	if opts.Ink != "" {
		ink, err = parseInk(opts.Ink)
		if err != nil {
			return nil, err
		}
	}
	return &Generator{family: family, spec: spec, ink: ink}, nil
}

// FontSpec 返回本次实例解析到的字体文件信息。
func (g *Generator) FontSpec() FontSpec { return g.spec }

// SetInk 更新预印墨色（#RRGGBB）。之后的渲染使用新墨色；非法值返回错误
// 且保持原墨色不变。预印色是渲染设置，不改变已生成 PDF 或单据数据。
func (g *Generator) SetInk(hexColor string) error {
	ink, err := parseInk(hexColor)
	if err != nil {
		return err
	}
	g.inkMu.Lock()
	g.ink = ink
	g.inkMu.Unlock()
	return nil
}

// inkColor 返回当前预印墨色（并发安全）。
func (g *Generator) inkColor() color.RGBA {
	g.inkMu.RLock()
	defer g.inkMu.RUnlock()
	return g.ink
}

// MissingGlyphs 返回 slip 的文本与版式固定文字中，当前字体缺字的字符。
// 探测串覆盖：版式固定文字（cjkProbe）、摘要、经办人、专有字段值、标签覆盖值、
// 大写金额字符集，以及本次实际要绘制的金额/大写/日期文本。模板新增固定文字
// 时要同步扩充 cjkProbe，缺字日志才会覆盖到新栏目。
func (g *Generator) MissingGlyphs(slip Slip) []rune {
	text := cjkProbe + slip.Summary + slip.Handler + rmbGlyphProbe
	for _, v := range slip.Extra {
		text += v
	}
	for _, v := range slip.Labels {
		text += v
	}
	if slip.AmountCents != nil {
		text += formatAmount(*slip.AmountCents) + rmb.Upper(*slip.AmountCents)
	}
	if slip.Date != nil {
		text += formatDate(*slip.Date)
	}
	return dedupeRunes(MissingGlyphs(g.family.Face(typedFontPt), text))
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

// RenderPDF 按粘贴单绑定的模板渲染一张单页 A4 横版粘贴单 PDF。
// 模板未注册绘制器时返回包装 ErrUnknownTemplate 的错误。
func (g *Generator) RenderPDF(slip Slip) ([]byte, error) {
	var buf bytes.Buffer
	if err := g.Write(&buf, slip); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Write 按粘贴单绑定的模板渲染 PDF 到 w。缺字（字体不覆盖的字符）只记日志，
// 不中断渲染——财务现场宁可打出缺字单据，也不能因一个生僻字整单失败。
func (g *Generator) Write(w io.Writer, slip Slip) error {
	draw, ok := drawers[slip.TemplateID]
	if !ok {
		return fmt.Errorf("pdfgen: %w：%q", ErrUnknownTemplate, slip.TemplateID)
	}
	if missing := g.MissingGlyphs(slip); 0 < len(missing) {
		log.Printf("pdfgen: 字体 %s 缺少字形 %q，PDF 中将以缺字呈现", g.spec.Path, string(missing))
	}

	page := draw(g, slip)
	if page == nil {
		return fmt.Errorf("pdfgen: 模板 %q 的绘制器没有返回画布", slip.TemplateID)
	}
	doc := pdf.New(w, PageW, PageH, &pdf.Options{Compress: true, SubsetFonts: true})
	doc.SetLang("zh-CN")
	doc.SetInfo("原始凭证粘贴单", "", "", "", "")
	page.RenderTo(doc)
	if err := doc.Close(); err != nil {
		return fmt.Errorf("pdfgen: 写出 PDF 失败: %w", err)
	}
	return nil
}
