package pdfgen

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	ledongthucpdf "github.com/ledongthuc/pdf"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
)

func testGenerator(t *testing.T) *Generator {
	t.Helper()
	g, err := New(Options{})
	if err != nil {
		t.Skipf("跳过：本机无可用中文字体，PDF 生成相关断言未执行（%v）；安装中文字体或设置 ZTD_PDF_FONT 后可运行", err)
	}
	return g
}

// flattenSpace 去掉所有空白（含全角空格与换行），便于对提取文本做包含断言。
func flattenSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// mediaBox 沿 Parent 链查找页面的 MediaBox（ledongthuc/pdf 未导出该方法）。
func mediaBox(p ledongthucpdf.Page) ledongthucpdf.Value {
	for v := p.V; !v.IsNull(); v = v.Key("Parent") {
		if mb := v.Key("MediaBox"); !mb.IsNull() {
			return mb
		}
	}
	return ledongthucpdf.Value{}
}

func TestDefaultLayoutGolden(t *testing.T) {
	got, err := json.MarshalIndent(DefaultLayout(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')

	golden := filepath.Join("testdata", "layout.golden.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v (run go test with UPDATE_GOLDEN=1 to generate)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("layout geometry drifted from the blueprint:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestLayoutKeyFacts 直接对照蓝本 CSS 的关键数字，防止 golden 被整体重新生成时漂移。
func TestLayoutKeyFacts(t *testing.T) {
	lay := DefaultLayout()
	near := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}

	near("page width", lay.Page.W, 297)
	near("page height", lay.Page.H, 210)
	// .paper { padding: 9mm 12mm 11mm }；内容区 273×190
	near("header top", lay.Form.Top(), 184)
	near("form.x", lay.Form.X, 12)
	near("form.y", lay.Form.Y, 11)
	near("form.w", lay.Form.W, 273)
	near("form.h", lay.Form.H, 173)
	// .form { grid-template-columns: 1fr 33mm; grid-template-rows: 1fr 24mm }
	near("paste.x", lay.PasteArea.X, 12)
	near("paste.y", lay.PasteArea.Y, 35)
	near("paste.w", lay.PasteArea.W, 240)
	near("paste.h", lay.PasteArea.H, 149)
	// .side-strip { grid-template-rows: 1.7fr .8fr .7fr 1.3fr .9fr }
	near("fee-name height", lay.SideCells[SideFeeName].H, 149*1.7/5.4)
	near("attach bottom", lay.SideCells[SideAttach].Y, 35)
	// .bottom-band { grid-template-columns: 1fr 27mm 25mm 25mm 30mm }
	near("bottom upper width", lay.BottomCells[BottomUpper].W, 166)
	near("bottom leader width", lay.BottomCells[BottomLeader].W, 27)
	near("bottom handler width", lay.BottomCells[BottomHandler].W, 30)
	near("bottom handler right", lay.BottomCells[BottomHandler].Right(), 285)
}

func TestRenderSlipPDF(t *testing.T) {
	g := testGenerator(t)
	slip := Slip{Summary: "购买办公用品（A4 打印纸、打印机硒鼓）", Handler: "王小明"}
	if missing := g.MissingGlyphs(slip, StyleGreenA4); 0 < len(missing) {
		t.Fatalf("font %+v misses glyphs %q", g.FontSpec(), string(missing))
	}

	raw, err := g.RenderPDF(slip, StyleGreenA4)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatalf("output is not a PDF: %q", raw[:min(16, len(raw))])
	}

	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	if got := r.NumPage(); got != 1 {
		t.Fatalf("page count = %d, want 1", got)
	}

	// A4 横版：841.89 × 595.28 pt
	mb := mediaBox(r.Page(1))
	if mb.Len() != 4 {
		t.Fatalf("unexpected MediaBox: %q", mb.RawString())
	}
	w, h := mb.Index(2).Float64(), mb.Index(3).Float64()
	if math.Abs(w-841.89) > 0.5 || math.Abs(h-595.28) > 0.5 {
		t.Fatalf("page size = %.2f×%.2f pt, want A4 landscape 841.89×595.28", w, h)
	}

	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	if strings.ContainsRune(text, '�') {
		t.Fatalf("extracted text contains U+FFFD: %q", text)
	}
	flat := flattenSpace(text)
	wants := []string{
		"原始凭证粘贴单", "年", "月", "日",
		"原始凭证粘贴处", "发票、收据等按顺序从左至右粘贴",
		"费用名称", "购买办公用品", "打印机硒鼓",
		"金额", "合计", "领导审批", "附单据", "张",
		"合计人民币（大写）", "负责人", "复核", "审核", "报销人", "王小明",
	}
	for _, want := range wants {
		if !strings.Contains(flat, want) {
			t.Errorf("extracted text missing %q (extracted: %q)", want, flat)
		}
	}
}

func TestSummaryWrappingStaysInsideCell(t *testing.T) {
	g := testGenerator(t)
	lay := DefaultLayout()
	fee := lay.SideCells[SideFeeName]
	innerW := fee.W - 2*summaryPadX

	face := g.family.Face(typedFontPt)
	long := strings.Repeat("购买办公用品与打印耗材的详细说明", 40)
	lines := wrapText(face, long, innerW)
	if len(lines) < 2 {
		t.Fatalf("long summary did not wrap: %v", lines)
	}
	for i, ln := range lines {
		if w := face.TextWidth(ln); w > innerW+1e-9 {
			t.Errorf("line %d width %.3fmm exceeds inner width %.3fmm: %q", i, w, innerW, ln)
		}
	}

	// 行数按费用名称格的可用高度裁剪，末行加省略号且不超宽
	labelFace := g.family.Face(labelFontPt)
	labelBaseline := fee.Top() - labelTop - ascent(labelFace)
	typedTop := labelBaseline - descent(labelFace) - summaryPadY
	lineH := typedFontPt * summaryLineHeight * mmPerPt
	maxLines := int(math.Floor((typedTop - (fee.Y + summaryPadY)) / lineH))
	if maxLines < 2 {
		t.Fatalf("fee-name cell should fit at least 2 lines, got %d", maxLines)
	}
	clipped := clipLines(face, lines, maxLines, innerW)
	if len(clipped) != maxLines {
		t.Fatalf("clipped to %d lines, want %d", len(clipped), maxLines)
	}
	last := clipped[len(clipped)-1]
	if !strings.HasSuffix(last, "…") {
		t.Errorf("clipped last line missing ellipsis: %q", last)
	}
	if w := face.TextWidth(last); w > innerW+1e-9 {
		t.Errorf("clipped last line width %.3fmm exceeds %.3fmm: %q", w, innerW, last)
	}

	// 端到端：超长摘要也要能正常出单
	if _, err := g.RenderPDF(Slip{Summary: long, Handler: "李四"}, StyleGreenA4); err != nil {
		t.Fatalf("render long summary: %v", err)
	}
}

// TestHandlerOverflowIsClipped 覆盖报销人格经办人的单行超宽路径：
// clipLines 的早退分支曾在单行输入上原样返回，超宽姓名既不截断也不加
// 省略号，按原宽居中绘制并溢出相邻格。
func TestHandlerOverflowIsClipped(t *testing.T) {
	g := testGenerator(t)
	lay := DefaultLayout()
	handler := lay.BottomCells[BottomHandler]
	innerW := handler.W - 2*2.0
	face := g.family.Face(typedFontPt)

	long := strings.Repeat("王", 20)
	if w := face.TextWidth(long); w <= innerW {
		t.Fatalf("probe handler width %.1fmm does not overflow inner width %.1fmm", w, innerW)
	}

	// 单行超宽也走裁剪分支：末字符为省略号，绘制宽度不超过 innerW。
	clipped := clipLines(face, []string{long}, 1, innerW)
	if len(clipped) != 1 {
		t.Fatalf("clipLines returned %d lines, want 1", len(clipped))
	}
	got := strings.TrimSpace(clipped[0])
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("clipped handler missing ellipsis: %q", got)
	}
	if w := face.TextWidth(got); w > innerW+1e-9 {
		t.Fatalf("clipped handler width %.3fmm exceeds inner width %.3fmm: %q", w, innerW, got)
	}
	if strings.Contains(got, long) {
		t.Fatalf("clipped handler still contains the full name: %q", got)
	}

	// 端到端：渲染后抽取文本不含完整姓名，且以裁剪后的省略号文本结尾
	//（经办人是整页最后绘制的文本）。
	raw, err := g.RenderPDF(Slip{Summary: "购买办公用品", Handler: long}, StyleGreenA4)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	flat := flattenSpace(text)
	if strings.Contains(flat, long) {
		t.Fatalf("extracted text still contains the full handler name: %q", flat)
	}
	if !strings.HasSuffix(flat, "…") {
		t.Fatalf("extracted text does not end with the ellipsized handler: %q", flat)
	}
	if !strings.Contains(flat, got) {
		t.Fatalf("extracted text missing clipped handler %q: %q", got, flat)
	}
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

func TestEmptySummaryRendersOnlyLabels(t *testing.T) {
	g := testGenerator(t)
	raw, err := g.RenderPDF(Slip{}, StyleGreenA4)
	if err != nil {
		t.Fatalf("render empty slip: %v", err)
	}
	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	if flat := flattenSpace(text); !strings.Contains(flat, "费用名称") || !strings.Contains(flat, "报销人") {
		t.Fatalf("labels missing in empty slip: %q", flat)
	}
}

// TestRenderSlipWithAmountAndDate 覆盖金额（小写）与大写、日期三处新绘制的
// 端到端渲染：提取文本应包含 "1234.56"、大写金额与「2026 年 12 月 4 日」。
func TestRenderSlipWithAmountAndDate(t *testing.T) {
	g := testGenerator(t)
	amount := int64(123456) // 1234.56 元
	date := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	slip := Slip{Summary: "购买办公用品", Handler: "王小明", AmountCents: &amount, Date: &date}
	if missing := g.MissingGlyphs(slip, StyleGreenA4); 0 < len(missing) {
		t.Fatalf("font %+v misses glyphs %q", g.FontSpec(), string(missing))
	}

	raw, err := g.RenderPDF(slip, StyleGreenA4)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	flat := flattenSpace(text)
	wants := []string{
		"金额",
		"1234.56",
		"合计人民币（大写）",
		"壹仟贰佰叁拾肆元伍角陆分",
		"2026年12月4日",
	}
	for _, want := range wants {
		if !strings.Contains(flat, want) {
			t.Errorf("extracted text missing %q (extracted: %q)", want, flat)
		}
	}
}

// TestRenderSlipWithoutAmountOrDate 覆盖旧数据（金额/日期均未填）：
// 对应位置留空，不印 0.00 或大写零元，日期处保留「年 月 日」占位。
func TestRenderSlipWithoutAmountOrDate(t *testing.T) {
	g := testGenerator(t)
	raw, err := g.RenderPDF(Slip{Summary: "旧单", Handler: "张三"}, StyleGreenA4)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	flat := flattenSpace(text)
	for _, unwanted := range []string{"0.00", "零元整"} {
		if strings.Contains(flat, unwanted) {
			t.Fatalf("旧单不应出现 %q（extracted: %q）", unwanted, flat)
		}
	}
	if !strings.Contains(flat, "年月日") {
		t.Fatalf("无日期应保留「年 月 日」占位（extracted: %q）", flat)
	}
}

// TestAmountAndUpperFitCells 覆盖金额与大写绘制的几何约束：
// 校验上限（10 亿元）的文本经裁剪后不得超出一格的可用宽度。
func TestAmountAndUpperFitCells(t *testing.T) {
	g := testGenerator(t)
	lay := DefaultLayout()
	amountFace := g.family.Face(typedFontPt)

	// 金额格：内宽为格宽减左右各 2mm。
	amountCell := lay.SideCells[SideAmount]
	amountInnerW := amountCell.W - 2*2.0
	const maxAmount int64 = 100_000_000_000 // 校验上限：10 亿元
	clipped := clipLines(amountFace, []string{formatAmount(maxAmount)}, 1, amountInnerW)
	if w := amountFace.TextWidth(clipped[0]); w > amountInnerW+1e-9 {
		t.Fatalf("金额 %q 宽度 %.3fmm 超出格内宽 %.3fmm", clipped[0], w, amountInnerW)
	}

	// 大写格：栏名占位之后的剩余宽度。
	labelFace := g.family.Face(labelFontPt)
	upper := lay.BottomCells[BottomUpper]
	labelW := textWidth(labelFace, "合计人民币（大写）", px(upperLS))
	x := upper.X + upperLabelX + labelW + upperTypedGap
	upperInnerW := upper.Right() - 2.0 - x
	if upperInnerW <= 0 {
		t.Fatalf("大写金额可用宽度 %.3fmm 应为正", upperInnerW)
	}
	clippedUpper := clipLines(amountFace, []string{rmb.Upper(maxAmount)}, 1, upperInnerW)
	if w := amountFace.TextWidth(clippedUpper[0]); w > upperInnerW+1e-9 {
		t.Fatalf("大写 %q 宽度 %.3fmm 超出可用宽度 %.3fmm", clippedUpper[0], w, upperInnerW)
	}
}

func TestNewWithBadFontPathFails(t *testing.T) {
	if _, err := New(Options{FontPath: filepath.Join(t.TempDir(), "missing.ttf")}); err == nil {
		t.Fatal("expected error for nonexistent font path")
	}
}

// TestSamplePDF 在设置 SAMPLE_PDF_OUT（绿印样式）或 SAMPLE_PDF_STYLE_B_OUT
// （白底黑框样式）时把样张写到对应路径，供人工与实物/参考图比对
// （go test 默认跳过）。样张包含金额、大写与日期，覆盖全部打印内容。
func TestSamplePDF(t *testing.T) {
	outA := os.Getenv("SAMPLE_PDF_OUT")
	outB := os.Getenv("SAMPLE_PDF_STYLE_B_OUT")
	if outA == "" && outB == "" {
		t.Skip("SAMPLE_PDF_OUT / SAMPLE_PDF_STYLE_B_OUT not set")
	}
	g := testGenerator(t)
	amount := int64(123456) // 1234.56 元
	date := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	sample := Slip{
		Summary:     "购买办公用品（A4 打印纸、打印机硒鼓）",
		Handler:     "王小明",
		AmountCents: &amount,
		Date:        &date,
	}
	for _, item := range []struct {
		style Style
		out   string
	}{
		{StyleGreenA4, outA},
		{StyleClassicA4, outB},
	} {
		if item.out == "" {
			continue
		}
		raw, err := g.RenderPDF(sample, item.style)
		if err != nil {
			t.Fatalf("render sample %s: %v", item.style, err)
		}
		if err := os.WriteFile(item.out, raw, 0o644); err != nil {
			t.Fatalf("write sample %s: %v", item.style, err)
		}
		t.Logf("sample PDF (%s) written to %s (font: %+v)", item.style, item.out, g.FontSpec())
	}
}

// TestRenderUnknownStyleFails 拒绝未知打印样式，防止配置/调用方漏传样式时
// 静默按某个样式出单。
func TestRenderUnknownStyleFails(t *testing.T) {
	g := testGenerator(t)
	if _, err := g.RenderPDF(Slip{Summary: "摘要", Handler: "张三"}, Style("unknown")); err == nil {
		t.Fatal("expected error for unknown print style")
	}
}

// TestClassicLayoutKeyFacts 锁定白底黑框样式的关键几何（对照参考图比例），
// 防止版式在重构中整体漂移。
func TestClassicLayoutKeyFacts(t *testing.T) {
	lay := DefaultClassicLayout()
	near := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}

	near("box.x", lay.Box.X, 12)
	near("box.y", lay.Box.Y, 20)
	near("box.w", lay.Box.W, 273)
	near("box.h", lay.Box.H, 146)
	near("words row h", lay.WordsRow.H, 11)
	near("traffic row h", lay.Traffic[0].H, 10)
	near("traffic row y", lay.Traffic[0].Y, 31)
	near("paste area y", lay.PasteArea.Y, 41)
	near("paste area top", lay.PasteArea.Top(), 166)

	// 11 个单位小格自标签区右缘起等宽铺到合计金额区。
	near("unit 0 x", lay.UnitCells[0].X, lay.WordsLabel.Right())
	for i := 1; i < len(lay.UnitCells); i++ {
		near("unit gap", lay.UnitCells[i].X, lay.UnitCells[i-1].Right())
		near("unit width", lay.UnitCells[i].W, lay.UnitCells[0].W)
	}
	near("total x", lay.TotalBox.X, lay.UnitCells[len(lay.UnitCells)-1].Right())
	near("total right", lay.TotalBox.Right(), lay.Box.Right())

	// 底带五列自外框左缘铺到右缘。
	near("traffic 0 x", lay.Traffic[0].X, lay.Box.X)
	sum := 0.0
	for _, col := range lay.Traffic {
		sum += col.W
	}
	near("traffic widths", sum, lay.Box.W)
	near("traffic right", lay.Traffic[len(lay.Traffic)-1].Right(), lay.Box.Right())

	// 标签小格宽度一致且在列内。
	for i, label := range lay.TrafficLabels {
		near("label width", label.W, classicLabelW)
		near("label x", label.X, lay.Traffic[i].X)
	}
}

// TestRenderClassicStyle 渲染白底黑框样式并抽取文本：应包含中英标题、
// 双语栏名、日期、合计金额与逐格大写字符。
func TestRenderClassicStyle(t *testing.T) {
	g := testGenerator(t)
	amount := int64(123456) // 1234.56 元
	date := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	slip := Slip{Summary: "购买办公用品", Handler: "王小明", AmountCents: &amount, Date: &date}
	if missing := g.MissingGlyphs(slip, StyleClassicA4); 0 < len(missing) {
		t.Fatalf("font %+v misses glyphs %q", g.FontSpec(), string(missing))
	}

	raw, err := g.RenderPDF(slip, StyleClassicA4)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatalf("output is not a PDF: %q", raw[:min(16, len(raw))])
	}
	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	mb := mediaBox(r.Page(1))
	w, h := mb.Index(2).Float64(), mb.Index(3).Float64()
	if math.Abs(w-841.89) > 0.5 || math.Abs(h-595.28) > 0.5 {
		t.Fatalf("page size = %.2f×%.2f pt, want A4 landscape 841.89×595.28", w, h)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	if strings.ContainsRune(text, '�') {
		t.Fatalf("extracted text contains U+FFFD: %q", text)
	}
	flat := flattenSpace(text)
	wants := []string{
		"原始凭证粘贴单", "PASTETHEORIGINALRECEIPT",
		"日期", "年", "月", "日", "2026", "12",
		"单据及附件共", "页", "NUMBEROFATTACHMENTS",
		"部门", "DEPARTMENT", "事由", "USE", "报销人", "PREPARED",
		"复核", "CHECKED", "批准", "APPROVAL",
		"金额（大写）", "TOTALAMOUNT", "INWORDS",
		// 预印单位（未印字符的格）与逐格大写 1234.56 → 仟壹 佰贰 拾叁 元肆 角伍 分陆：
		// 每格先印单位后印字符，字符在提取文本中与单位交替出现。
		"亿仟佰拾万仟", "壹佰贰拾叁元肆角伍分陆",
		"合计金额", "1234.56",
		"购买办公用品", "王小明",
	}
	for _, want := range wants {
		if !strings.Contains(flat, want) {
			t.Errorf("extracted text missing %q (extracted: %q)", want, flat)
		}
	}
}

// TestRenderClassicWithoutAmountOrDate 覆盖旧数据（金额/日期均未填）：
// 大写格只留预印单位、日期处留空位手写，不出现 0.00 或大写零元。
func TestRenderClassicWithoutAmountOrDate(t *testing.T) {
	g := testGenerator(t)
	raw, err := g.RenderPDF(Slip{Summary: "旧单", Handler: "张三"}, StyleClassicA4)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	r, err := ledongthucpdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open pdf: %v", err)
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	flat := flattenSpace(text)
	for _, unwanted := range []string{"0.00", "零元整", "2026"} {
		if strings.Contains(flat, unwanted) {
			t.Fatalf("旧单不应出现 %q（extracted: %q）", unwanted, flat)
		}
	}
	if !strings.Contains(flat, "年月日") {
		t.Fatalf("无日期应保留「年 月 日」空位（extracted: %q）", flat)
	}
	if !strings.Contains(flat, "亿仟佰拾万仟佰拾元角分") {
		t.Fatalf("大写行应保留预印单位（extracted: %q）", flat)
	}
}

// TestClassicValuesFitTrafficCells 覆盖「事由」「报销人」印字的几何约束：
// 校验上限长度的文本经折行裁剪后，每行不得超出列的书写空白区宽度。
func TestClassicValuesFitTrafficCells(t *testing.T) {
	g := testGenerator(t)
	lay := DefaultClassicLayout()
	face := g.family.Face(classicValueFontPt)

	for _, col := range []Rect{lay.Traffic[1], lay.Traffic[2]} {
		x := col.X + classicLabelW + classicPadX
		innerW := col.Right() - classicPadX - x
		if innerW <= 0 {
			t.Fatalf("列书写区宽度 %.2fmm 应为正", innerW)
		}
		long := strings.Repeat("购买办公用品与打印耗材的详细说明", 10)
		lines := wrapText(face, long, innerW)
		lineH := classicValueFontPt * classicValueLineH * mmPerPt
		top := col.Top() - 1.2
		maxLines := int(math.Floor((top - (col.Y + 1.0)) / lineH))
		if maxLines < 1 {
			maxLines = 1
		}
		clipped := clipLines(face, lines, maxLines, innerW)
		if len(clipped) != maxLines {
			t.Fatalf("clipped to %d lines, want %d", len(clipped), maxLines)
		}
		last := clipped[len(clipped)-1]
		if !strings.HasSuffix(last, "…") {
			t.Errorf("裁剪末行缺少省略号: %q", last)
		}
		for i, ln := range clipped {
			if w := face.TextWidth(ln); w > innerW+1e-9 {
				t.Errorf("line %d width %.3fmm exceeds %.3fmm: %q", i, w, innerW, ln)
			}
		}
	}
}
