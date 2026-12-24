package pdfgen

import (
	"bytes"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tdewolff/canvas"
)

func testGenerator(t *testing.T) *Generator {
	t.Helper()
	g, err := New(Options{})
	if err != nil {
		t.Skipf("跳过：本机无可用中文字体，PDF 生成相关断言未执行（%v）；安装中文字体或设置 ZTD_PDF_FONT 后可运行", err)
	}
	return g
}

// testGeneratorWithInk 返回使用指定预印墨色的生成器；字体不可用时跳过。
func testGeneratorWithInk(t *testing.T, ink string) *Generator {
	t.Helper()
	g, err := New(Options{Ink: ink})
	if err != nil {
		t.Skipf("跳过：本机无可用中文字体，PDF 生成相关断言未执行（%v）；安装中文字体或设置 ZTD_PDF_FONT 后可运行", err)
	}
	return g
}

// TestNewRejectsInvalidInk 非法预印墨色让 New 直接返回错误，而不是悄悄回退默认色。
func TestNewRejectsInvalidInk(t *testing.T) {
	if _, err := New(Options{Ink: "not-a-color"}); err == nil {
		t.Fatal("非法墨色应让 New 返回错误")
	}
	if _, err := New(Options{Ink: "#12345"}); err == nil {
		t.Fatal("过短的墨色应让 New 返回错误")
	}
}

// TestTemplatesRegistered 八个内置模板都注册了绘制器，旧模板 ID 不再注册。
func TestTemplatesRegistered(t *testing.T) {
	want := []string{
		"simple-a4-hw", "simple-a4-rb", "standard-a4-hw", "standard-a4-rb",
		"simple-a4-hw-payee", "simple-a4-rb-payee", "standard-a4-hw-payee", "standard-a4-rb-payee",
	}
	for _, id := range want {
		if _, ok := drawers[id]; !ok {
			t.Errorf("模板 %q 未注册绘制器", id)
		}
	}
	for _, id := range []string{"photo-a4", "scan1601-a4", "green-a4", "classic-a4"} {
		if _, ok := drawers[id]; ok {
			t.Errorf("旧模板 %q 不应再注册绘制器", id)
		}
	}
}

// TestRenderUnknownTemplateFails 拒绝未注册绘制器的模板：绝不能静默按
// 别的版式出单。未注册时不触发字体解析，所以不需要本机有中文字体。
func TestRenderUnknownTemplateFails(t *testing.T) {
	g := &Generator{}
	for _, id := range []string{"", "green-a4", "classic-a4", "photo-a4", "scan1601-a4", "simple-a4-hw ", "PHOTO-A4", "test-registered"} {
		_, err := g.RenderPDF(Slip{TemplateID: id, Summary: "摘要", Handler: "张三"})
		if !errors.Is(err, ErrUnknownTemplate) {
			t.Fatalf("RenderPDF(模板 %q) = %v，期望 errors.Is ErrUnknownTemplate", id, err)
		}
	}
	if err := g.Write(&bytes.Buffer{}, Slip{TemplateID: "unknown"}); !errors.Is(err, ErrUnknownTemplate) {
		t.Fatalf("Write = %v，期望 errors.Is ErrUnknownTemplate", err)
	}
}

// TestWriteRejectsNilCanvas 绘制器注册了但返回 nil 画布时报错，而不是
// 写出一份空白 PDF。
func TestWriteRejectsNilCanvas(t *testing.T) {
	const id = "test-nil-canvas"
	drawers[id] = func(*Generator, Slip) *canvas.Canvas { return nil }
	t.Cleanup(func() { delete(drawers, id) })

	g := testGenerator(t)
	err := g.Write(&bytes.Buffer{}, Slip{TemplateID: id})
	if err == nil || !strings.Contains(err.Error(), "没有返回画布") {
		t.Fatalf("Write = %v，期望报告绘制器未返回画布", err)
	}
}

// TestRenderRegisteredTemplate 通过注册表入口端到端渲染一个测试绘制器：
// 输出是单页 A4 横版 PDF，绘制器拿到的是调用方传入的 Slip 原样。
func TestRenderRegisteredTemplate(t *testing.T) {
	g := testGenerator(t)
	const id = "test-registered"
	var got Slip
	drawers[id] = func(g *Generator, slip Slip) *canvas.Canvas {
		got = slip
		c := canvas.New(PageW, PageH)
		ctx := canvas.NewContext(c)
		face := g.face(typedFontPt, canvas.FontRegular, InkTyped)
		drawText(ctx, face, slip.Summary, PageW/2, PageH/2, 0, canvas.Center)
		return c
	}
	t.Cleanup(func() { delete(drawers, id) })

	amount := int64(123456)
	attachments := 3
	date := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	slip := Slip{
		TemplateID:  id,
		Summary:     "购买办公用品",
		Handler:     "王小明",
		AmountCents: &amount,
		Date:        &date,
		Attachments: &attachments,
		Extra:       map[string]string{"witness": "李四"},
		Labels:      map[string]string{"handler": "报销人"},
	}
	raw, err := g.RenderPDF(slip)
	if err != nil {
		t.Fatalf("RenderPDF: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatalf("输出不是 PDF：%q", raw[:min(16, len(raw))])
	}
	if got.TemplateID != id || got.Summary != slip.Summary || got.Handler != slip.Handler ||
		got.AmountCents == nil || *got.AmountCents != amount ||
		got.Attachments == nil || *got.Attachments != attachments ||
		got.Date == nil || !got.Date.Equal(date) ||
		got.Extra["witness"] != "李四" || got.Labels["handler"] != "报销人" {
		t.Fatalf("绘制器收到的 Slip 与传入不一致：%+v", got)
	}
}

// TestMissingGlyphsCoversSlipText 缺字探测覆盖摘要、经办人、专有字段值、
// 金额与大写、日期；常用字在可用字体上不应报缺字。
func TestMissingGlyphsCoversSlipText(t *testing.T) {
	g := testGenerator(t)
	amount := int64(123456)
	date := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	slip := Slip{
		TemplateID:  "simple-a4-hw",
		Summary:     "购买办公用品",
		Handler:     "王小明",
		AmountCents: &amount,
		Date:        &date,
		Extra:       map[string]string{"witness": "李四"},
	}
	if missing := g.MissingGlyphs(slip); 0 < len(missing) {
		t.Fatalf("字体 %+v 缺字 %q", g.FontSpec(), string(missing))
	}
}

// TestDedupeRunes 按首次出现顺序去重。
func TestDedupeRunes(t *testing.T) {
	got := dedupeRunes([]rune("甲乙甲丙乙甲"))
	if want := "甲乙丙"; string(got) != want {
		t.Fatalf("dedupeRunes = %q，期望 %q", string(got), want)
	}
	if got := dedupeRunes(nil); got != nil {
		t.Fatalf("dedupeRunes(nil) = %v，期望 nil", got)
	}
	if got := dedupeRunes([]rune("甲")); string(got) != "甲" {
		t.Fatalf("dedupeRunes(单字符) = %q", string(got))
	}
}

func TestFormatAmountAndDate(t *testing.T) {
	cases := map[int64]string{0: "0.00", 5: "0.05", 100: "1.00", 123456: "1234.56", 99_999_999_999: "999999999.99"}
	for cents, want := range cases {
		if got := formatAmount(cents); got != want {
			t.Errorf("formatAmount(%d) = %q，期望 %q", cents, got, want)
		}
	}
	if got, want := formatDate(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)), "2026 年 12 月 4 日"; got != want {
		t.Errorf("formatDate = %q，期望 %q", got, want)
	}
}

func TestRectHelpers(t *testing.T) {
	r := Rect{X: 10, Y: 20, W: 30, H: 40}
	if r.Top() != 60 || r.Right() != 40 || r.CenterX() != 25 || r.CenterY() != 40 {
		t.Fatalf("Rect 几何计算错误：%+v", r)
	}
}

func TestInkConstants(t *testing.T) {
	if got := hexOf(InkPreprinted); got != "#3f7f6e" {
		t.Errorf("InkPreprinted = %s，期望 #3f7f6e", got)
	}
	if got := hexOf(InkTyped); got != "#000000" {
		t.Errorf("InkTyped = %s，期望 #000000", got)
	}
	if got := hexOf(InkSignatureName); got != "#a6a6a6" {
		t.Errorf("InkSignatureName = %s，期望 #a6a6a6", got)
	}
}

// hexOf 把颜色常量转成 #rrggbb，便于与规格里的取值逐字对照。
func hexOf(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return "#" + hexByte(uint8(r>>8)) + hexByte(uint8(g>>8)) + hexByte(uint8(b>>8))
}

func hexByte(v uint8) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4], digits[v&0x0f]})
}

func TestWrapTextHonorsExplicitNewlines(t *testing.T) {
	g := testGenerator(t)
	face := g.family.Face(typedFontPt)
	lines := wrapText(face, "第一行\n\n第二行", 100)
	want := []string{"第一行", "", "第二行"}
	if len(lines) != len(want) {
		t.Fatalf("lines = %#v, want %#v", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("lines = %#v, want %#v", lines, want)
		}
	}
}

// TestWrapAndClipStayInsideWidth 折行与裁剪后的每一行都不超过给定宽度；
// 被截断的末行以省略号结尾。
func TestWrapAndClipStayInsideWidth(t *testing.T) {
	g := testGenerator(t)
	face := g.family.Face(typedFontPt)
	const maxW = 30.0

	long := strings.Repeat("购买办公用品与打印耗材的详细说明", 20)
	lines := wrapText(face, long, maxW)
	if len(lines) < 2 {
		t.Fatalf("长文本没有折行：%v", lines)
	}
	for i, ln := range lines {
		if w := face.TextWidth(ln); w > maxW+1e-9 {
			t.Errorf("第 %d 行宽 %.3fmm 超出 %.3fmm：%q", i, w, maxW, ln)
		}
	}

	clipped := clipLines(face, lines, 2, maxW)
	if len(clipped) != 2 {
		t.Fatalf("clipLines 返回 %d 行，期望 2 行", len(clipped))
	}
	if !strings.HasSuffix(clipped[1], "…") {
		t.Errorf("被截断的末行缺少省略号：%q", clipped[1])
	}
	for i, ln := range clipped {
		if w := face.TextWidth(ln); w > maxW+1e-9 {
			t.Errorf("裁剪后第 %d 行宽 %.3fmm 超出 %.3fmm：%q", i, w, maxW, ln)
		}
	}

	// 未超宽、未超行数时原样返回。
	short := []string{"经办人"}
	if got := clipLines(face, short, 2, maxW); len(got) != 1 || got[0] != "经办人" {
		t.Errorf("clipLines(短文本) = %#v，期望原样", got)
	}
	// 单行超宽同样走裁剪分支。
	one := strings.Repeat("王", 20)
	got := clipLines(face, []string{one}, 1, maxW)
	if len(got) != 1 || !strings.HasSuffix(got[0], "…") || face.TextWidth(got[0]) > maxW+1e-9 {
		t.Errorf("clipLines(单行超宽) = %#v", got)
	}
}

func TestNewWithBadFontPathFails(t *testing.T) {
	if _, err := New(Options{FontPath: filepath.Join(t.TempDir(), "missing.ttf")}); err == nil {
		t.Fatal("expected error for nonexistent font path")
	}
}

// TestSamplePDF 在设置 SAMPLE_PDF_OUT 时写出八个模板的样张，供人工与参考图比对
// （go test 默认跳过）。输出路径为 SAMPLE_PDF_OUT-<模板 ID>.pdf。
func TestSamplePDF(t *testing.T) {
	out := os.Getenv("SAMPLE_PDF_OUT")
	if out == "" {
		t.Skip("SAMPLE_PDF_OUT not set")
	}
	g := testGenerator(t)
	amount := int64(123456) // 1234.56 元
	attachments := 3
	date := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"simple-a4-hw", "simple-a4-rb", "standard-a4-hw", "standard-a4-rb", "simple-a4-hw-payee", "simple-a4-rb-payee", "standard-a4-hw-payee", "standard-a4-rb-payee"} {
		raw, err := g.RenderPDF(Slip{
			TemplateID:  id,
			Summary:     "购买办公用品（A4 打印纸、打印机硒鼓）",
			Handler:     "王小明",
			AmountCents: &amount,
			Date:        &date,
			Attachments: &attachments,
			Extra:       map[string]string{"witness": "李四", "payee": "赵六"},
		})
		if err != nil {
			t.Fatalf("render sample %s: %v", id, err)
		}
		path := strings.TrimSuffix(out, ".pdf") + "-" + id + ".pdf"
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatalf("write sample %s: %v", id, err)
		}
		t.Logf("sample PDF (%s) written to %s (font: %+v)", id, path, g.FontSpec())
	}
}
