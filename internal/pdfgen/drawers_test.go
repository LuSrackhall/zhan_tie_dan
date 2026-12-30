package pdfgen

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/tdewolff/canvas"

	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// 本文件是八个模板的「关键事实」测试：用记录型渲染器把绘制器画出的每个文字与
// 线条记下来，再断言版式几何、栏位存在、颜色归属（预印色 / 动态黑 / 签名灰）、
// 折行不越格、金额大写逐格、缺值留空、标签覆盖。颜色断言落在「记录到的每个元素」
// 与「真实 PDF 的内容流」上，而不是落在绘制器内部的字体面变量上。

const tol = 1e-6

// --- 记录型渲染器 ---

// recordedText 是一条被画出的文字：内容、墨色、包围盒（mm）与基线（mm）。带字距
// 的文字在同一基线上逐字绘制，记录器把它们合并成一条。
type recordedText struct {
	Text     string
	Ink      color.RGBA
	Box      canvas.Rect
	Baseline float64
	Pt       float64
}

// recordedLine 是一条被画出的线段：墨色、线宽、端点（mm）。
type recordedLine struct {
	Ink   color.RGBA
	Width float64
	X1    float64
	Y1    float64
	X2    float64
	Y2    float64
}

func (l recordedLine) horizontal() bool { return math.Abs(l.Y1-l.Y2) < 1e-6 }
func (l recordedLine) vertical() bool   { return math.Abs(l.X1-l.X2) < 1e-6 }

// recorder 实现 canvas.Renderer：把画布上的文字与线条原样记下来。
type recorder struct {
	texts []recordedText
	lines []recordedLine
}

func (r *recorder) Size() (float64, float64) { return PageW, PageH }

func (r *recorder) RenderImage(image.Image, canvas.Matrix) {}

func (r *recorder) RenderText(text *canvas.Text, m canvas.Matrix) {
	text.WalkSpans(func(x, y float64, span canvas.TextSpan) {
		if !span.IsText() || span.Text == "" {
			return
		}
		asc, desc := span.Face.Metrics().Ascent, span.Face.Metrics().Descent
		box := canvas.Rect{X0: x, Y0: y - desc, X1: x + span.Width, Y1: y + asc}.Transform(m)
		base := m.Dot(canvas.Point{X: x, Y: y}).Y
		ink, pt := span.Face.Fill.Color, span.Face.Size/mmPerPt

		// 带字距的文字是逐字画在同一基线上的：与上一条同墨色、同字号、基线
		// 相同且首尾相接（或只差一个字距）时合并。字距不超过 3.5mm。
		if n := len(r.texts); 0 < n {
			last := &r.texts[n-1]
			gap := box.X0 - last.Box.X1
			if last.Ink == ink && last.Pt == pt && math.Abs(last.Baseline-base) < 1e-6 && math.Abs(last.Box.Y0-box.Y0) < 1e-6 && -1e-6 <= gap && gap <= 3.5 {
				last.Text += span.Text
				last.Box.X1 = box.X1
				return
			}
		}
		r.texts = append(r.texts, recordedText{Text: span.Text, Ink: ink, Box: box, Baseline: base, Pt: pt})
	})
}

func (r *recorder) RenderPath(path *canvas.Path, style canvas.Style, m canvas.Matrix) {
	if !style.HasStroke() || !style.Stroke.IsColor() {
		return
	}
	// Flatten 把圆弧/贝塞尔展开为折线：绘制器只应画直线与圆（⊗），记录器
	// 统一按线段记录，出现其他曲线命令仍会被下面的 default 分支兜住。
	data := path.Copy().Transform(m).Flatten(0.01).Data()
	// 路径数据里每条命令是「命令值 + 端点坐标」；一条线段的起点是它前一条
	// 命令的端点，终点是它自己的端点。
	for i := 0; i+3 < len(data); {
		switch data[i] {
		case canvas.MoveToCmd:
			i += 4
		case canvas.LineToCmd, canvas.CloseCmd:
			if i-3 < 0 {
				i += 4
				continue
			}
			r.lines = append(r.lines, recordedLine{
				Ink: style.Stroke.Color, Width: style.StrokeWidth,
				X1: data[i-3], Y1: data[i-2], X2: data[i+1], Y2: data[i+2],
			})
			i += 4
		default:
			// 绘制器只画直线；出现曲线命令说明画了意料之外的东西。
			r.lines = append(r.lines, recordedLine{Ink: color.RGBA{A: 1}, Width: math.NaN()})
			return
		}
	}
}

// record 渲染一个模板并返回记录。
func record(t *testing.T, g *Generator, slip Slip) *recorder {
	t.Helper()
	draw, ok := drawers[slip.TemplateID]
	if !ok {
		t.Fatalf("模板 %q 未注册绘制器", slip.TemplateID)
	}
	r := &recorder{}
	draw(g, slip).RenderTo(r)
	return r
}

// findText 返回内容恰为 text 的文字；找不到返回 nil。
func (r *recorder) findText(text string) *recordedText {
	for i := range r.texts {
		if r.texts[i].Text == text {
			return &r.texts[i]
		}
	}
	return nil
}

// mustText 断言内容恰为 text 的文字存在并返回它。
func (r *recorder) mustText(t *testing.T, text string) recordedText {
	t.Helper()
	got := r.findText(text)
	if got == nil {
		t.Fatalf("没有画出文字 %q；画出的文字：%q", text, r.allTexts())
	}
	return *got
}

// textIn 断言内容恰为 text、且中心落在 rect 内的文字存在并返回它（同一文字出现在
// 多个格子里时按格子区分）。
func (r *recorder) textIn(t *testing.T, rect Rect, text string) recordedText {
	t.Helper()
	for _, tx := range r.texts {
		if tx.Text == text && rect.contains(centerX(tx.Box), centerY(tx.Box), tol) {
			return tx
		}
	}
	t.Fatalf("格 %+v 内没有文字 %q；画出的文字：%q", rect, text, r.allTexts())
	return recordedText{}
}

// allTexts 列出画出的全部文字（按出现顺序，重复的合并），便于失败时定位。
func (r *recorder) allTexts() []string {
	seen := map[string]bool{}
	var out []string
	for _, tx := range r.texts {
		if !seen[tx.Text] {
			seen[tx.Text] = true
			out = append(out, tx.Text)
		}
	}
	return out
}

// typedTexts 返回全部动态黑文字；preTexts 返回全部预印色文字。
func (r *recorder) typedTexts() []recordedText { return r.textsOf(InkTyped) }
func (r *recorder) preTexts() []recordedText   { return r.textsOf(InkPreprinted) }

func (r *recorder) textsOf(ink color.RGBA) []recordedText {
	var out []recordedText
	for _, tx := range r.texts {
		if tx.Ink == ink {
			out = append(out, tx)
		}
	}
	return out
}

// typedTextsIn 返回中心落在 rect 内的动态文字，按行自上而下、行内自左而右排序。
func (r *recorder) typedTextsIn(rect Rect) []recordedText {
	var out []recordedText
	for _, tx := range r.typedTexts() {
		if rect.contains(centerX(tx.Box), centerY(tx.Box), tol) {
			out = append(out, tx)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if math.Abs(out[i].Box.Y0-out[j].Box.Y0) > 1e-6 {
			return out[i].Box.Y0 > out[j].Box.Y0
		}
		return out[i].Box.X0 < out[j].Box.X0
	})
	return out
}

// typedLinesIn 返回中点落在 rect 内的动态墨色线条：标准版 ⊗ 的圆与对角线。
func (r *recorder) typedLinesIn(rect Rect) []recordedLine {
	var out []recordedLine
	for _, ln := range r.lines {
		if ln.Ink == InkTyped && rect.contains((ln.X1+ln.X2)/2, (ln.Y1+ln.Y2)/2, tol) {
			out = append(out, ln)
		}
	}
	return out
}

// preLines 返回全部预印色线条。
func (r *recorder) preLines() []recordedLine {
	var out []recordedLine
	for _, ln := range r.lines {
		if ln.Ink == InkPreprinted {
			out = append(out, ln)
		}
	}
	return out
}

// assertCircledCross 断言 cell 的数字槽里画了一个向量 ⊗：动态黑线条、线宽
// 0.25mm、圆直径约 0.75 字高（中心落在数字槽中心与格的垂直中心）。
func assertCircledCross(t *testing.T, r *recorder, cell Rect, slotCenterX, cellCenterY, radius float64) {
	t.Helper()
	lines := r.typedLinesIn(cell)
	if len(lines) < 8 {
		t.Fatalf("格 %+v 内应有 ⊗ 向量笔迹（圆 + 两条对角线），实际只有 %d 段线", cell, len(lines))
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, ln := range lines {
		if !near(ln.Width, standardCircledCrossStroke) {
			t.Errorf("⊗ 线条宽度 = %.3fmm，期望 %.2fmm", ln.Width, standardCircledCrossStroke)
		}
		minX = math.Min(minX, math.Min(ln.X1, ln.X2))
		maxX = math.Max(maxX, math.Max(ln.X1, ln.X2))
		minY = math.Min(minY, math.Min(ln.Y1, ln.Y2))
		maxY = math.Max(maxY, math.Max(ln.Y1, ln.Y2))
	}
	if got := maxX - minX; math.Abs(got-2*radius) > 0.05 {
		t.Errorf("⊗ 圆直径 = %.3fmm，期望约 %.3fmm", got, 2*radius)
	}
	if got := maxY - minY; math.Abs(got-2*radius) > 0.05 {
		t.Errorf("⊗ 圆高度 = %.3fmm，期望约 %.3fmm", got, 2*radius)
	}
	if got := (minX + maxX) / 2; math.Abs(got-slotCenterX) > 0.05 {
		t.Errorf("⊗ 水平中心 = %.3fmm，期望数字槽中心 %.3fmm", got, slotCenterX)
	}
	if got := (minY + maxY) / 2; math.Abs(got-cellCenterY) > 0.05 {
		t.Errorf("⊗ 垂直中心 = %.3fmm，期望格中心 %.3fmm", got, cellCenterY)
	}
}

// signatureLines 返回签字线：页面最下方的水平线，按 x 排序。
func (r *recorder) signatureLines() []recordedLine {
	lowest := math.Inf(1)
	for _, ln := range r.lines {
		if ln.horizontal() && ln.Y1 < lowest {
			lowest = ln.Y1
		}
	}
	var out []recordedLine
	for _, ln := range r.lines {
		if ln.horizontal() && near(ln.Y1, lowest) {
			out = append(out, ln)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].X1 < out[j].X1 })
	return out
}

// --- 小工具 ---

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// centerX、centerY 返回包围盒的中心。
func centerX(box canvas.Rect) float64 { return (box.X0 + box.X1) / 2 }
func centerY(box canvas.Rect) float64 { return (box.Y0 + box.Y1) / 2 }

// contains 报告点 (x, y) 是否落在 r 内（留 tol 容差）。
func (r Rect) contains(x, y, tol float64) bool {
	return r.X-tol <= x && x <= r.Right()+tol && r.Y-tol <= y && y <= r.Top()+tol
}

// inRect 报告 box 是否完全落在 r 内（留 tol 容差）。
func inRect(box canvas.Rect, r Rect, tol float64) bool {
	return r.X-tol <= box.X0 && box.X1 <= r.Right()+tol && r.Y-tol <= box.Y0 && box.Y1 <= r.Top()+tol
}

func textOf(lines []recordedText) []string {
	out := make([]string, 0, len(lines))
	for _, tx := range lines {
		out = append(out, tx.Text)
	}
	return out
}

// fullSlip 是四模板测试共用的完整样张数据；emptySlip 是旧数据形态：金额、日期、
// 附件数、证明人都未填。
func fullSlip(id string) Slip {
	amount := int64(123456) // 1234.56 元
	attachments := 3
	date := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	return Slip{
		TemplateID:  id,
		Summary:     "购买财务室办公用品一批（打印纸、文件夹、硒鼓）",
		Handler:     "王小明",
		AmountCents: &amount,
		Date:        &date,
		Attachments: &attachments,
		Extra:       map[string]string{template.FieldWitness: "李四", template.FieldPayee: "赵六"},
	}
}

func emptySlip(id string) Slip {
	return Slip{
		TemplateID: id,
		Summary:    "购买财务室办公用品一批（打印纸、文件夹、硒鼓）",
		Handler:    "王小明",
	}
}

var templateIDs = []string{
	template.SimpleA4HW, template.SimpleA4RB, template.StandardA4HW, template.StandardA4RB,
	template.SimpleA4HWPayee, template.SimpleA4RBPayee, template.StandardA4HWPayee, template.StandardA4RBPayee,
}

// --- 颜色铁律 ---

// TestInkDiscipline 八个模板画出的每个元素只属于三种墨色：预印色、动态黑、
// 签名姓名灰；线条一律预印色。出现第四种颜色即失败。
func TestInkDiscipline(t *testing.T) {
	g := testGenerator(t)
	for _, id := range templateIDs {
		r := record(t, g, fullSlip(id))
		if len(r.texts) == 0 || len(r.lines) == 0 {
			t.Fatalf("%s：记录为空（文字 %d、线条 %d）", id, len(r.texts), len(r.lines))
		}
		for _, tx := range r.texts {
			switch tx.Ink {
			case InkPreprinted, InkTyped, InkSignatureName:
			default:
				t.Errorf("%s：文字 %q 用了未定义的墨色 %#v", id, tx.Text, tx.Ink)
			}
		}
		for _, ln := range r.lines {
			// 标准版的 ⊗ 是动态墨色的向量笔迹（圆 + 对角线），其余线条一律预印色。
			if ln.Ink == InkTyped && strings.HasPrefix(id, "standard-a4-") {
				continue
			}
			if ln.Ink != InkPreprinted {
				t.Errorf("%s：线条 (%.1f,%.1f)-(%.1f,%.1f) 用了非预印墨色 %#v", id, ln.X1, ln.Y1, ln.X2, ln.Y2, ln.Ink)
			}
		}
	}
}

// TestPreprintedContentIsGreen 预印内容（标题、栏名、粘贴提示、单位字、日期单位、
// 签字标签、英文副标签）一律预印色；标准版 11 个单位字都在。
func TestPreprintedContentIsGreen(t *testing.T) {
	g := testGenerator(t)
	simple := record(t, g, fullSlip(template.SimpleA4HW))
	for _, want := range []string{
		"原始凭证粘贴单", "原始凭证粘贴处", "发票、收据等按顺序从左至右粘贴",
		"费用名称", "金额", "领导审批", "合计人民币（大写）",
		"年", "月", "日", "经办人：", "证明人：", "附单据", "张",
	} {
		if tx := simple.mustText(t, want); tx.Ink != InkPreprinted {
			t.Errorf("simple-a4-hw：预印文字 %q 的墨色是 %#v，期望 InkPreprinted", want, tx.Ink)
		}
	}
	if simple.findText("合计") != nil {
		t.Errorf("简明版不应再画「合计」行：%q", simple.allTexts())
	}

	standard := record(t, g, fullSlip(template.StandardA4RB))
	for _, want := range []string{
		"原始凭证粘贴单", "PASTE THE ORIGINAL RECEIPT", "日期：", "年", "月", "日",
		"单据及附件共", "页", "事由", "金额（大写）", "合计金额", "￥", "元",
		"报销人：", "复核：", "批准：",
	} {
		if tx := standard.mustText(t, want); tx.Ink != InkPreprinted {
			t.Errorf("standard-a4-rb：预印文字 %q 的墨色是 %#v，期望 InkPreprinted", want, tx.Ink)
		}
	}
	for _, unit := range rmb.CellUnits {
		if tx := standard.mustText(t, unit); tx.Ink != InkPreprinted {
			t.Errorf("standard-a4-rb：单位字 %q 的墨色是 %#v，期望 InkPreprinted", unit, tx.Ink)
		}
	}
}

// TestTypedContentIsBlack 动态录入内容（日期数字、摘要、金额小写与大写、附件数）
// 一律动态黑。
func TestTypedContentIsBlack(t *testing.T) {
	g := testGenerator(t)
	for _, id := range templateIDs {
		r := record(t, g, fullSlip(id))
		for _, want := range []string{"2026", "12", "6", "3", "1234.56"} {
			if tx := r.mustText(t, want); tx.Ink != InkTyped {
				t.Errorf("%s：动态文字 %q 的墨色是 %#v，期望 InkTyped", id, want, tx.Ink)
			}
		}
	}
	simple := record(t, g, fullSlip(template.SimpleA4HW))
	if tx := simple.mustText(t, "壹仟贰佰叁拾肆元伍角陆分"); tx.Ink != InkTyped {
		t.Errorf("simple-a4-hw：大写金额的墨色是 %#v，期望 InkTyped", tx.Ink)
	}
	standard := record(t, g, fullSlip(template.StandardA4RB))
	for _, want := range []string{"壹", "贰", "叁", "肆", "伍", "陆"} {
		if tx := standard.mustText(t, want); tx.Ink != InkTyped {
			t.Errorf("standard-a4-rb：动态文字 %q 的墨色是 %#v，期望 InkTyped", want, tx.Ink)
		}
	}
	// 1234.56 的高位格（亿仟佰拾万）是带圈叉 ⊗（向量），不出现黑色「零」文字。
	for _, tx := range standard.typedTexts() {
		if tx.Text == "零" {
			t.Errorf("standard-a4-rb：1234.56 的高位格不应出现「零」：%+v", tx)
		}
	}
}

// TestSignatureNamesAreGray 八个模板的机器姓名都是固定浅灰（InkSignatureName），
// 印在签字线上方、线的左段；hw 变体还应有证明人姓名。
func TestSignatureNamesAreGray(t *testing.T) {
	g := testGenerator(t)
	for _, id := range templateIDs {
		r := record(t, g, fullSlip(id))
		handler := r.mustText(t, "王小明")
		if handler.Ink != InkSignatureName {
			t.Errorf("%s：经办人姓名墨色 = %#v，期望 InkSignatureName", id, handler.Ink)
		}
		sigLines := r.signatureLines()
		if len(sigLines) == 0 {
			t.Fatalf("%s：没有签字线", id)
		}
		if !near(handler.Baseline, sigLines[0].Y1+sigNameRise) {
			t.Errorf("%s：姓名基线 = %.2f，期望在签字线上方 %.1fmm（线 %.2f）", id, handler.Baseline, sigNameRise, sigLines[0].Y1)
		}
		if handler.Box.X0 < sigLines[0].X1+sigNamePadX-tol {
			t.Errorf("%s：姓名应印在线起点右侧 %.1fmm：name=%+v line=%+v", id, sigNamePadX, handler.Box, sigLines[0])
		}

		tmpl, _ := template.Get(id)
		_, hasWitness := template.Field(tmpl, template.FieldWitness)
		if hasWitness {
			witness := r.mustText(t, "李四")
			if witness.Ink != InkSignatureName {
				t.Errorf("%s：证明人姓名墨色 = %#v，期望 InkSignatureName", id, witness.Ink)
			}
		} else if r.findText("李四") != nil {
			t.Errorf("%s：rb 变体不应画证明人姓名", id)
		}
	}
}

// --- 简明版 simple-a4-hw / simple-a4-rb ---

// TestSimpleLayoutGeometry 锁定简明版的版式几何：表格外框、粘贴区、右侧竖栏
// 各格、底栏、签字栏位在纸面上的位置与尺寸；右侧竖栏没有合计行，领导审批
// 紧贴数据格。
func TestSimpleLayoutGeometry(t *testing.T) {
	g := testGenerator(t)
	lay := newSimpleLayout()

	simpleDefaults := template.DefaultMargins(template.SimpleA4HW)
	if lay.Form.W != PageW-simpleDefaults.Left-simpleDefaults.Right || lay.Form.H != PageH-simpleDefaults.Top-simpleDefaults.Bottom {
		t.Errorf("表格外框 = %+v，期望宽 %.1f 高 %.1f", lay.Form, PageW-simpleDefaults.Left-simpleDefaults.Right, PageH-simpleDefaults.Top-simpleDefaults.Bottom)
	}
	if lay.Form.X < 10 || PageW-lay.Form.Right() < 10 {
		t.Errorf("表格左右留白不足：%+v", lay.Form)
	}
	if lay.Form.Y < 15 || PageH-lay.Form.Top() < 20 {
		t.Errorf("表格上下留白不足：%+v", lay.Form)
	}
	if lay.Paste.W < 150 || lay.Paste.H < 100 {
		t.Errorf("粘贴区应占大幅版面：%+v", lay.Paste)
	}
	if lay.Paste.Right() != lay.Fee.X || lay.Paste.X != lay.Form.X || lay.Paste.Top() != lay.Form.Top() {
		t.Errorf("粘贴区应贴住表格左上并与竖栏相邻：paste=%+v fee=%+v", lay.Paste, lay.Fee)
	}
	if lay.Upper.Y != lay.Form.Y || lay.Upper.H != simpleUpperH || lay.Upper.Right() != lay.Fee.X {
		t.Errorf("底栏应位于粘贴区正下方：%+v", lay.Upper)
	}
	// 竖栏自上而下：栏名行 → 数据格 → 领导审批 → 留白；没有合计行。
	if lay.Approval.Top() != lay.Fee.Y {
		t.Errorf("领导审批应紧贴数据格：approval=%+v fee=%+v", lay.Approval, lay.Fee)
	}
	if lay.FeeHead.Top() != lay.Form.Top() || lay.Approval.Y != lay.Blank.Top() || lay.Blank.Y != lay.Form.Y {
		t.Errorf("竖栏未铺满表格高度：head=%+v approval=%+v blank=%+v", lay.FeeHead, lay.Approval, lay.Blank)
	}
	if lay.Fee.W != simpleFeeW || lay.Fee.Right() != lay.Amount.X || lay.Amount.Right() != lay.Form.Right() {
		t.Errorf("费用名称/金额两列宽度不对：fee=%+v amount=%+v", lay.Fee, lay.Amount)
	}
	if lay.Approval.W != simpleSideW {
		t.Errorf("领导审批应跨满竖栏：approval=%+v", lay.Approval)
	}
	// 签字区在表格外下方，两栏等宽、经办人在左、证明人紧随其后；文字完整落在纸面内。
	label := g.pre(labelPt, canvas.FontRegular)
	if lay.SignBaseline >= lay.Form.Y {
		t.Errorf("签字区应在表格下方：baseline=%.2f form.Y=%.2f", lay.SignBaseline, lay.Form.Y)
	}
	if lay.SignBaseline-sigLineDrop < 5 {
		t.Errorf("签字区离纸张下缘过近：签字线 y=%.2f", lay.SignBaseline-sigLineDrop)
	}
	if lay.SignBaseline+ascent(label.FontFace) > lay.Form.Y {
		t.Errorf("签字区文字应完全在表格下方：top=%.2f form.Y=%.2f", lay.SignBaseline+ascent(label.FontFace), lay.Form.Y)
	}
	if lay.HandlerSig.W != lay.WitnessSig.W || lay.HandlerSig.X != lay.Form.X {
		t.Errorf("经办人/证明人签字栏应等宽且自表格左缘起：%+v / %+v", lay.HandlerSig, lay.WitnessSig)
	}
	if lay.WitnessSig.X != lay.HandlerSig.Right()+simpleSigGapX {
		t.Errorf("证明人栏应紧跟经办人栏：%+v / %+v", lay.HandlerSig, lay.WitnessSig)
	}
	if lay.WitnessSig.Right() > lay.Form.Right() {
		t.Errorf("证明人栏越出表格宽度：%+v / %+v", lay.WitnessSig, lay.Form)
	}
}

// TestSimpleFrameLines 简明版画出的框线就是版式几何本身：外框、粘贴区与竖栏
// 的分隔、底栏分隔、竖栏各横线、费用名称/金额列分隔；没有合计行的横线。
func TestSimpleFrameLines(t *testing.T) {
	g := testGenerator(t)
	lay := newSimpleLayout()
	r := record(t, g, fullSlip(template.SimpleA4HW))

	hasH := func(y, x1, x2 float64) bool {
		for _, ln := range r.lines {
			if ln.horizontal() && near(ln.Y1, y) && near(math.Min(ln.X1, ln.X2), x1) && near(math.Max(ln.X1, ln.X2), x2) {
				return true
			}
		}
		return false
	}
	hasV := func(x, y1, y2 float64) bool {
		for _, ln := range r.lines {
			if ln.vertical() && near(ln.X1, x) && near(math.Min(ln.Y1, ln.Y2), y1) && near(math.Max(ln.Y1, ln.Y2), y2) {
				return true
			}
		}
		return false
	}
	for _, ln := range r.lines {
		if math.IsNaN(ln.Width) {
			t.Fatal("出现了非直线路径")
		}
		if ln.Width != StrokeHeavy && ln.Width != StrokeLight {
			t.Errorf("线宽 %.3f 既不是重线也不是轻线", ln.Width)
		}
		if near(ln.Y1, lay.SignBaseline-sigLineDrop) {
			continue // 签字线在表格外，由签字栏断言负责
		}
		if !lay.Form.contains(ln.X1, ln.Y1, tol) || !lay.Form.contains(ln.X2, ln.Y2, tol) {
			t.Errorf("框线越出表格外框：(%.2f,%.2f)-(%.2f,%.2f)", ln.X1, ln.Y1, ln.X2, ln.Y2)
		}
	}
	if !hasH(lay.Form.Y, lay.Form.X, lay.Form.Right()) || !hasH(lay.Form.Top(), lay.Form.X, lay.Form.Right()) ||
		!hasV(lay.Form.X, lay.Form.Y, lay.Form.Top()) || !hasV(lay.Form.Right(), lay.Form.Y, lay.Form.Top()) {
		t.Error("缺少外框边")
	}
	if !hasV(lay.Fee.X, lay.Form.Y, lay.Form.Top()) {
		t.Error("缺少粘贴区与竖栏之间的竖线")
	}
	if !hasH(lay.Paste.Y, lay.Form.X, lay.Fee.X) {
		t.Error("缺少粘贴区与底栏之间的横线")
	}
	for _, y := range []float64{lay.FeeHead.Y, lay.Fee.Y, lay.Approval.Y} {
		if !hasH(y, lay.Fee.X, lay.Form.Right()) {
			t.Errorf("缺少竖栏横分隔线 y=%.2f", y)
		}
	}
	if !hasV(lay.Amount.X, lay.Fee.Y, lay.Form.Top()) {
		t.Error("缺少费用名称/金额列分隔线")
	}
}

// TestSimpleColumnsAndPlacement 简明版的栏位存在且落在各自的格子里：标题居中、
// 日期在表格右上、粘贴提示在粘贴区内、栏名在各自格内、摘要不越格、金额在金额
// 格内、大写在底栏内、签字栏在表格外下方；没有合计行。
func TestSimpleColumnsAndPlacement(t *testing.T) {
	g := testGenerator(t)
	lay := newSimpleLayout()
	r := record(t, g, fullSlip(template.SimpleA4HW))

	// 标题：整页水平居中、在表格上方。
	title := r.mustText(t, "原始凭证粘贴单")
	if !near(centerX(title.Box), PageW/2) {
		t.Errorf("标题中心 x=%.3f，期望 %.1f", centerX(title.Box), PageW/2)
	}
	if title.Box.Y0 <= lay.Form.Top() {
		t.Errorf("标题应在表格上方：title=%+v form=%+v", title.Box, lay.Form)
	}
	if title.Pt != simpleTitlePt {
		t.Errorf("标题字号 = %.1fpt，期望 %.1fpt", title.Pt, simpleTitlePt)
	}

	// 日期：三个单位字都在表格右上角外侧，数字在各自单位字左侧。
	for _, unit := range []string{"年", "月", "日"} {
		tx := r.mustText(t, unit)
		if tx.Box.Y0 < lay.Form.Top() || tx.Box.X0 < lay.Fee.X {
			t.Errorf("日期单位 %q 应在表格右上角外侧：%+v", unit, tx.Box)
		}
	}
	for _, c := range []struct{ num, unit string }{{"2026", "年"}, {"12", "月"}, {"6", "日"}} {
		num, unit := r.mustText(t, c.num), r.mustText(t, c.unit)
		if num.Box.X1 > unit.Box.X0 {
			t.Errorf("日期数字 %q 应在单位字 %q 左侧：num=%+v unit=%+v", c.num, c.unit, num.Box, unit.Box)
		}
	}

	// 粘贴提示：主提示与小字都在粘贴区内、水平居中、小字在主提示下方。
	hint := r.mustText(t, "原始凭证粘贴处")
	sub := r.mustText(t, "发票、收据等按顺序从左至右粘贴")
	for _, tx := range []recordedText{hint, sub} {
		if !inRect(tx.Box, lay.Paste, tol) {
			t.Errorf("粘贴提示 %q 越出粘贴区：%+v / %+v", tx.Text, tx.Box, lay.Paste)
		}
		if !near(centerX(tx.Box), lay.Paste.CenterX()) {
			t.Errorf("粘贴提示 %q 未居中：%.3f vs %.3f", tx.Text, centerX(tx.Box), lay.Paste.CenterX())
		}
	}
	if sub.Box.Y1 > hint.Box.Y0 {
		t.Errorf("小字应在主提示下方：sub=%+v hint=%+v", sub.Box, hint.Box)
	}

	// 栏名在各自格内且水平居中。
	for _, c := range []struct {
		text string
		cell Rect
	}{
		{"费用名称", lay.FeeHead}, {"金额", lay.AmountHead}, {"领导审批", lay.Approval},
	} {
		tx := r.mustText(t, c.text)
		if !inRect(tx.Box, c.cell, tol) {
			t.Errorf("栏名 %q 越出所在格：%+v / %+v", c.text, tx.Box, c.cell)
		}
		if !near(centerX(tx.Box), c.cell.CenterX()) {
			t.Errorf("栏名 %q 未水平居中：%.3f vs %.3f", c.text, centerX(tx.Box), c.cell.CenterX())
		}
	}
	if r.findText("合计") != nil {
		t.Errorf("简明版不应再画「合计」行")
	}

	// 摘要：折行后每行都在费用名称格内，超出格高截断为省略号。
	lines := r.typedTextsIn(lay.Fee)
	if len(lines) < 2 || !strings.HasSuffix(lines[len(lines)-1].Text, "…") {
		t.Fatalf("摘要应折成多行并以省略号截断：%q", textOf(lines))
	}
	for i, tx := range lines {
		if !inRect(tx.Box, lay.Fee, tol) {
			t.Errorf("摘要第 %d 行越出费用名称格：%+v / %+v", i, tx.Box, lay.Fee)
		}
	}

	// 金额小写在金额格内居中；大写在底栏内、栏名右侧。
	amount := r.mustText(t, "1234.56")
	if !inRect(amount.Box, lay.Amount, tol) {
		t.Errorf("金额小写越出金额格：%+v / %+v", amount.Box, lay.Amount)
	}
	if !near(centerX(amount.Box), lay.Amount.CenterX()) {
		t.Errorf("金额小写未居中：%.3f vs %.3f", centerX(amount.Box), lay.Amount.CenterX())
	}
	upperLabel := r.mustText(t, "合计人民币（大写）")
	upper := r.mustText(t, "壹仟贰佰叁拾肆元伍角陆分")
	if !inRect(upperLabel.Box, lay.Upper, tol) || !inRect(upper.Box, lay.Upper, tol) {
		t.Errorf("底栏内容越出底栏：label=%+v upper=%+v / %+v", upperLabel.Box, upper.Box, lay.Upper)
	}
	if upper.Box.X0 < upperLabel.Box.X1 {
		t.Errorf("大写金额应在栏名右侧：upper=%+v label=%+v", upper.Box, upperLabel.Box)
	}

	// 领导审批与留白：只有预印栏名，格内没有动态内容。
	for _, cell := range []Rect{lay.Approval, lay.Blank} {
		for _, tx := range r.typedTextsIn(cell) {
			t.Errorf("只有栏名的格 %+v 里出现了动态内容 %q", cell, tx.Text)
		}
	}

	// 签字区：标签 + 姓名 + 签字线，在表格外下方；姓名灰色印在线上。
	handlerLabel := r.mustText(t, "经办人：")
	witnessLabel := r.mustText(t, "证明人：")
	handler := r.mustText(t, "王小明")
	witness := r.mustText(t, "李四")
	for _, tx := range []recordedText{handlerLabel, witnessLabel, handler, witness} {
		if tx.Box.Y1 >= lay.Form.Y {
			t.Errorf("签字区内容 %q 应在表格下方：%+v", tx.Text, tx.Box)
		}
	}
	sigLines := r.signatureLines()
	if len(sigLines) != 2 {
		t.Fatalf("应有两条签字线，实际 %d 条：%+v", len(sigLines), sigLines)
	}
	assertSignature(t, sigLines[0], lay.HandlerSig, &handlerLabel, &handler, lay.SignBaseline)
	assertSignature(t, sigLines[1], lay.WitnessSig, &witnessLabel, &witness, lay.SignBaseline)

	// 附单据 N 张：右对齐于表格右缘，数字夹在标签与单位之间。
	count := r.mustText(t, "3")
	countLabel := r.mustText(t, "附单据")
	unit := r.mustText(t, "张")
	if !near(unit.Box.X1, lay.Form.Right()) {
		t.Errorf("附件数单位应右对齐于表格右缘：%.3f vs %.3f", unit.Box.X1, lay.Form.Right())
	}
	if !(countLabel.Box.X1 <= count.Box.X0 && count.Box.X1 <= unit.Box.X0) {
		t.Errorf("附件数应夹在标签与单位之间：label=%+v num=%+v unit=%+v", countLabel.Box, count.Box, unit.Box)
	}
}

// assertSignature 断言一条签字线：位于对应栏位内、在基线下方的线上方，
// 起点紧跟标签；name 非 nil 时姓名为签名灰、左对齐线起点 +2mm、基线在线上
// 方 sigNameRise、右侧留足手写区。
func assertSignature(t *testing.T, ln recordedLine, sig Rect, label *recordedText, name *recordedText, baseline float64) {
	t.Helper()
	if !ln.horizontal() {
		t.Fatalf("签字线应为水平线：%+v", ln)
	}
	if ln.Ink != InkPreprinted {
		t.Errorf("签字线应为预印色：%#v", ln.Ink)
	}
	if ln.X1 < sig.X-tol || ln.X2 > sig.Right()+tol || !near(ln.Y1, baseline-sigLineDrop) {
		t.Errorf("签字线越出签字栏位：%+v / %+v baseline=%.2f", ln, sig, baseline)
	}
	if label != nil && !near(ln.X1, label.Box.X1+sigGap) {
		t.Errorf("签字线应紧跟标签（间距 %.1fmm）：line.X1=%.2f label.X1=%.2f", sigGap, ln.X1, label.Box.X1)
	}
	if name != nil {
		if name.Ink != InkSignatureName {
			t.Errorf("签名姓名应为浅灰：%#v", name.Ink)
		}
		if !near(name.Box.X0, ln.X1+sigNamePadX) {
			t.Errorf("姓名左端应在线起点右侧 %.1fmm：name.X0=%.2f line.X1=%.2f", sigNamePadX, name.Box.X0, ln.X1)
		}
		if !near(name.Baseline, ln.Y1+sigNameRise) {
			t.Errorf("姓名基线应在线上面 %.1fmm：%.2f vs %.2f", sigNameRise, name.Baseline, ln.Y1)
		}
		if sig.Right()-name.Box.X1 < sigHandArea-tol {
			t.Errorf("姓名右侧手写区不足：name.X1=%.2f sig.Right=%.2f", name.Box.X1, sig.Right())
		}
	}
}

// --- 标准版 standard-a4-hw / standard-a4-rb ---

// TestStandardLayoutGeometry 锁定标准版的版式几何：粘贴区、事由行、金额行（标签格、
// 11 个单位小格、合计金额格）与签字栏位；rb 三栏、hw 四栏等宽。
func TestStandardLayoutGeometry(t *testing.T) {
	for _, sigCount := range []int{3, 4} {
		lay := newStandardLayout(sigCount)

		standardDefaults := template.DefaultMargins(template.StandardA4HW)
		if lay.Form.W != PageW-standardDefaults.Left-standardDefaults.Right || lay.Form.H != PageH-standardDefaults.Top-standardDefaults.Bottom {
			t.Errorf("%d 栏：表格外框 = %+v", sigCount, lay.Form)
		}
		if lay.Paste.W != lay.Form.W || lay.Paste.H < 90 || lay.Paste.Top() != lay.Form.Top() {
			t.Errorf("%d 栏：粘贴区应横跨整表且占大幅版面：%+v", sigCount, lay.Paste)
		}
		if lay.Reason.Y != lay.Form.Y+standardAmountH || lay.Reason.Top() != lay.Paste.Y || lay.Reason.W != lay.Form.W {
			t.Errorf("%d 栏：事由行应位于粘贴区与金额行之间：%+v", sigCount, lay.Reason)
		}
		if lay.ReasonLabel.W != standardLabelW || lay.ReasonText.X != lay.ReasonLabel.Right() || lay.ReasonText.Right() != lay.Form.Right() {
			t.Errorf("%d 栏：事由标签格/摘要格划分不对：%+v / %+v", sigCount, lay.ReasonLabel, lay.ReasonText)
		}
		if lay.AmountLabel.W != standardLabelW || lay.Total.W != standardTotalW || lay.Total.Right() != lay.Form.Right() {
			t.Errorf("%d 栏：金额标签格/合计金额格划分不对：%+v / %+v", sigCount, lay.AmountLabel, lay.Total)
		}
		if lay.Cells[0].X != lay.AmountLabel.Right() || !near(lay.Cells[len(lay.Cells)-1].Right(), lay.Total.X) {
			t.Errorf("%d 栏：单位小格应夹在金额标签格与合计金额格之间：first=%+v last=%+v", sigCount, lay.Cells[0], lay.Cells[len(lay.Cells)-1])
		}
		for i := 0; i+1 < len(lay.Cells); i++ {
			if !near(lay.Cells[i].W, lay.Cells[i+1].W) || !near(lay.Cells[i].Right(), lay.Cells[i+1].X) {
				t.Errorf("%d 栏：第 %d、%d 个单位小格应等宽相邻：%+v / %+v", sigCount, i, i+1, lay.Cells[i], lay.Cells[i+1])
			}
		}
		// 单位小格放得下横向排列的「数字 + 单位」，且合计宽度不超过格宽 − 1mm。
		g := testGenerator(t)
		digitFace := g.typed(standardDigitPt, canvas.FontRegular).FontFace
		unitFace := g.pre(standardUnitPt, canvas.FontRegular).FontFace
		pairW := textWidth(digitFace, "玖", 0) + standardDigitGap + textWidth(unitFace, "仟", 0)
		needH := ascent(digitFace) + descent(digitFace) + 2*cellPadY
		if pairW > lay.Cells[0].W-1 {
			t.Errorf("%d 栏：数字+单位宽 %.2fmm 超过格宽−1mm（格宽 %.2fmm）", sigCount, pairW, lay.Cells[0].W)
		}
		if lay.Cells[0].H < needH {
			t.Errorf("%d 栏：单位小格过矮（%.2fmm），放不下大写数字（需 %.2fmm）", sigCount, lay.Cells[0].H, needH)
		}
		if lay.SignBaseline >= lay.Form.Y {
			t.Errorf("%d 栏：签字区应在表格下方：baseline=%.2f", sigCount, lay.SignBaseline)
		}
		if lay.SignBaseline-sigLineDrop < 5 {
			t.Errorf("%d 栏：签字区离纸张下缘过近：签字线 y=%.2f", sigCount, lay.SignBaseline-sigLineDrop)
		}
		if len(lay.Sigs) != sigCount {
			t.Fatalf("%d 栏：签字栏数量 = %d", sigCount, len(lay.Sigs))
		}
		for i := range lay.Sigs {
			if lay.Sigs[i].X < lay.Form.X-tol || lay.Sigs[i].Right() > lay.Form.Right()+tol {
				t.Errorf("%d 栏：第 %d 个签字栏越出表格宽度：%+v", sigCount, i, lay.Sigs[i])
			}
			if i > 0 && !near(lay.Sigs[i].X, lay.Sigs[i-1].Right()) {
				t.Errorf("%d 栏：签字栏应等距相邻：%+v / %+v", sigCount, lay.Sigs[i-1], lay.Sigs[i])
			}
		}
		if want := lay.Form.W / float64(sigCount); !near(lay.Sigs[0].W, want) {
			t.Errorf("%d 栏：签字栏宽 = %.2f，期望 %.2f", sigCount, lay.Sigs[0].W, want)
		}
	}
}

// TestStandardFrameLines 标准版画出的框线就是版式几何本身：外框、粘贴区下沿、
// 事由行下沿、事由标签竖线、金额行三条竖线；金额行中间 10 条单位竖线不画。
func TestStandardFrameLines(t *testing.T) {
	g := testGenerator(t)
	lay := newStandardLayout(3)
	r := record(t, g, fullSlip(template.StandardA4RB))

	hasH := func(y, x1, x2 float64) bool {
		for _, ln := range r.lines {
			if ln.horizontal() && near(ln.Y1, y) && near(math.Min(ln.X1, ln.X2), x1) && near(math.Max(ln.X1, ln.X2), x2) {
				return true
			}
		}
		return false
	}
	hasV := func(x, y1, y2 float64) bool {
		for _, ln := range r.lines {
			if ln.vertical() && near(ln.X1, x) && near(math.Min(ln.Y1, ln.Y2), y1) && near(math.Max(ln.Y1, ln.Y2), y2) {
				return true
			}
		}
		return false
	}
	for _, ln := range r.lines {
		if math.IsNaN(ln.Width) {
			t.Fatal("出现了非直线路径")
		}
		if near(ln.Y1, lay.SignBaseline-sigLineDrop) {
			continue // 签字线在表格外，由签字栏断言负责
		}
		if !lay.Form.contains(ln.X1, ln.Y1, tol) || !lay.Form.contains(ln.X2, ln.Y2, tol) {
			t.Errorf("框线越出表格外框：(%.2f,%.2f)-(%.2f,%.2f)", ln.X1, ln.Y1, ln.X2, ln.Y2)
		}
	}
	if !hasH(lay.Form.Y, lay.Form.X, lay.Form.Right()) || !hasH(lay.Form.Top(), lay.Form.X, lay.Form.Right()) ||
		!hasV(lay.Form.X, lay.Form.Y, lay.Form.Top()) || !hasV(lay.Form.Right(), lay.Form.Y, lay.Form.Top()) {
		t.Error("缺少外框边")
	}
	if !hasH(lay.Paste.Y, lay.Form.X, lay.Form.Right()) {
		t.Error("缺少粘贴区下沿横线")
	}
	if !hasH(lay.Reason.Y, lay.Form.X, lay.Form.Right()) {
		t.Error("缺少事由行下沿横线")
	}
	if !hasV(lay.ReasonLabel.Right(), lay.Reason.Y, lay.Paste.Y) {
		t.Error("缺少事由标签格竖线")
	}
	if !hasV(lay.AmountLabel.Right(), lay.Form.Y, lay.Reason.Y) || !hasV(lay.Total.X, lay.Form.Y, lay.Reason.Y) {
		t.Error("缺少金额行标签格/合计金额格竖线")
	}
	for i := 0; i+1 < len(lay.Cells); i++ {
		if hasV(lay.Cells[i].Right(), lay.Form.Y, lay.Reason.Y) {
			t.Errorf("不应画第 %d 条中间单位竖线（只保留「亿」左与「分」右）", i)
		}
	}
}

// TestStandardColumnsAndPlacement 标准版的栏位存在且落在各自的格子里：标题与英文
// 副标题居中、日期行与附件数在表格上方两侧、事由摘要不越格、11 个单位字各在
// 自己的格子里且大写字符横向印在单位左侧、同一基线、合计金额在右侧格内、
// 三个签字栏在表格外下方、不含部门栏。
func TestStandardColumnsAndPlacement(t *testing.T) {
	g := testGenerator(t)
	lay := newStandardLayout(3)
	r := record(t, g, fullSlip(template.StandardA4RB))

	title := r.mustText(t, "原始凭证粘贴单")
	if !near(centerX(title.Box), PageW/2) || title.Box.Y0 <= lay.Form.Top() {
		t.Errorf("标题应居中且在表格上方：%+v", title.Box)
	}
	sub := r.mustText(t, "PASTE THE ORIGINAL RECEIPT")
	if !near(centerX(sub.Box), PageW/2) || sub.Box.Y1 >= title.Box.Y0 || sub.Box.Y0 <= lay.Form.Top() {
		t.Errorf("英文副标题应居中、位于标题与表格之间：sub=%+v title=%+v", sub.Box, title.Box)
	}

	// 日期行：左「日期： 年 月 日」，右「单据及附件共 N 页」，都在表格上方。
	dateLabel := r.mustText(t, "日期：")
	if dateLabel.Box.X0 < lay.Form.X-tol || dateLabel.Box.Y0 < lay.Form.Top() {
		t.Errorf("日期标签应在表格左上方：%+v", dateLabel.Box)
	}
	for _, unit := range []string{"年", "月", "日"} {
		tx := r.mustText(t, unit)
		if tx.Box.X0 <= dateLabel.Box.X1 || tx.Box.Y0 < lay.Form.Top() {
			t.Errorf("日期单位 %q 应在日期标签右侧、表格上方：%+v", unit, tx.Box)
		}
	}
	for _, c := range []struct{ num, unit string }{{"2026", "年"}, {"12", "月"}, {"6", "日"}} {
		num, unit := r.mustText(t, c.num), r.mustText(t, c.unit)
		if num.Box.X1 > unit.Box.X0 {
			t.Errorf("日期数字 %q 应在单位字 %q 左侧：num=%+v unit=%+v", c.num, c.unit, num.Box, unit.Box)
		}
	}
	unit := r.mustText(t, "页")
	count := r.mustText(t, "3")
	countLabel := r.mustText(t, "单据及附件共")
	if !near(unit.Box.X1, lay.Form.Right()) || unit.Box.Y0 < lay.Form.Top() {
		t.Errorf("附件数单位应右对齐于表格右缘上方：%+v", unit.Box)
	}
	if !(countLabel.Box.X1 <= count.Box.X0 && count.Box.X1 <= unit.Box.X0) {
		t.Errorf("附件数应夹在标签与单位之间：label=%+v num=%+v unit=%+v", countLabel.Box, count.Box, unit.Box)
	}

	// 事由：栏名在标签格内，摘要每行都在摘要格内。
	reasonLabel := r.mustText(t, "事由")
	if !inRect(reasonLabel.Box, lay.ReasonLabel, tol) {
		t.Errorf("事由栏名越出标签格：%+v / %+v", reasonLabel.Box, lay.ReasonLabel)
	}
	lines := r.typedTextsIn(lay.ReasonText)
	if len(lines) < 1 || !strings.HasPrefix(lines[0].Text, "购买") {
		t.Fatalf("事由格内应印摘要，实际：%q", textOf(lines))
	}
	for i, tx := range lines {
		if !inRect(tx.Box, lay.ReasonText, tol) {
			t.Errorf("摘要第 %d 行越出事由格：%+v / %+v", i, tx.Box, lay.ReasonText)
		}
	}

	// 金额（大写）：11 个单位字各在自己的格子里、固定在格内锚点；最高有效位
	// 之前的高位格画带圈叉 ⊗（向量），其余大写字符右对齐紧邻单位字左侧、同一基线。
	amountLabel := r.mustText(t, "金额（大写）")
	if !inRect(amountLabel.Box, lay.AmountLabel, tol) {
		t.Errorf("金额（大写）栏名越出标签格：%+v / %+v", amountLabel.Box, lay.AmountLabel)
	}
	digitFace := g.typed(standardDigitPt, canvas.FontRegular).FontFace
	digitSlotW := textWidth(digitFace, "壹", 0)
	for i, want := range rmb.Cells(123456) {
		cell := lay.Cells[i]
		unitTx := r.textIn(t, cell, rmb.CellUnits[i])
		if !inRect(unitTx.Box, cell, tol) {
			t.Errorf("单位字 %q 不在第 %d 格内：%+v / %+v", rmb.CellUnits[i], i, unitTx.Box, cell)
		}
		if wantUnitX := cell.CenterX() + (digitSlotW+standardDigitGap)/2; !near(unitTx.Box.X0, wantUnitX) {
			t.Errorf("第 %d 格单位字 %q 应固定在左缘 %.2fmm：%+v / %+v", i, rmb.CellUnits[i], wantUnitX, unitTx.Box, cell)
		}
		if !near(unitTx.Pt, standardUnitPt) {
			t.Errorf("第 %d 格单位字 %q 字号 = %.2fpt，期望 %.2fpt", i, rmb.CellUnits[i], unitTx.Pt, standardUnitPt)
		}
		got := r.typedTextsIn(cell)
		switch {
		case want == "" && len(got) != 0:
			t.Errorf("第 %d 格（%q）应画带圈叉，却印了文字 %q", i, rmb.CellUnits[i], textOf(got))
		case want == "":
			assertCircledCross(t, r, cell, unitTx.Box.X0-standardDigitGap-digitSlotW/2, cell.CenterY(), standardDigitPt*mmPerPt*0.75/2)
		case len(got) != 1:
			t.Errorf("第 %d 格（%q）应印大写 %q，实际 %q", i, rmb.CellUnits[i], want, textOf(got))
		default:
			if got[0].Text != want {
				t.Errorf("第 %d 格（%q）的大写是 %q，期望 %q", i, rmb.CellUnits[i], got[0].Text, want)
			}
			if !near(got[0].Pt, standardDigitPt) {
				t.Errorf("第 %d 格的大写 %q 字号 = %.2fpt，期望 %.2fpt", i, want, got[0].Pt, standardDigitPt)
			}
			if !inRect(got[0].Box, cell, tol) {
				t.Errorf("第 %d 格的大写 %q 越出格子：%+v / %+v", i, want, got[0].Box, cell)
			}
			if got[0].Box.X1 > unitTx.Box.X0+tol {
				t.Errorf("第 %d 格的大写 %q 应在单位字左侧：char=%+v unit=%+v", i, want, got[0].Box, unitTx.Box)
			}
			if !near(got[0].Baseline, unitTx.Baseline) {
				t.Errorf("第 %d 格的大写 %q 应与单位字同一基线：char=%.2f unit=%.2f", i, want, got[0].Baseline, unitTx.Baseline)
			}
		}
	}

	// 合计金额：栏名 + 「￥ 小写 元」都在右侧格内，￥ 在数字左、元 在数字右。
	totalLabel := r.mustText(t, "合计金额")
	if !inRect(totalLabel.Box, lay.Total, tol) {
		t.Errorf("合计金额栏名越出合计金额格：%+v / %+v", totalLabel.Box, lay.Total)
	}
	amount := r.mustText(t, "1234.56")
	yen := r.mustText(t, "￥")
	yuan := r.textIn(t, lay.Total, "元")
	for _, tx := range []recordedText{amount, yen, yuan} {
		if !inRect(tx.Box, lay.Total, tol) {
			t.Errorf("合计金额行的 %q 越出合计金额格：%+v / %+v", tx.Text, tx.Box, lay.Total)
		}
	}
	if !(yen.Box.X1 <= amount.Box.X0 && amount.Box.X1 <= yuan.Box.X0) {
		t.Errorf("￥ 与元应夹住小写金额：yen=%+v num=%+v yuan=%+v", yen.Box, amount.Box, yuan.Box)
	}

	// 签字区：报销人（标签 + 姓名 + 签字线）、复核、批准（标签 + 签字线）；无部门栏。
	for _, tx := range r.texts {
		if strings.Contains(tx.Text, "部门") {
			t.Errorf("标准版不应含部门栏，却画了 %q", tx.Text)
		}
	}
	handlerLabel := r.mustText(t, "报销人：")
	handler := r.mustText(t, "王小明")
	reviewLabel := r.mustText(t, "复核：")
	approveLabel := r.mustText(t, "批准：")
	for _, tx := range []recordedText{handlerLabel, handler, reviewLabel, approveLabel} {
		if tx.Box.Y1 >= lay.Form.Y {
			t.Errorf("签字区内容 %q 应在表格下方：%+v", tx.Text, tx.Box)
		}
	}
	sigLines := r.signatureLines()
	if len(sigLines) != 3 {
		t.Fatalf("应有三条签字线，实际 %d 条：%+v", len(sigLines), sigLines)
	}
	assertSignature(t, sigLines[0], lay.Sigs[0], &handlerLabel, &handler, lay.SignBaseline)
	for i, label := range []recordedText{reviewLabel, approveLabel} {
		assertSignature(t, sigLines[i+1], lay.Sigs[i+1], &label, nil, lay.SignBaseline)
	}
}

// TestStandardAmountUnitAnchorFixed 锁定金额行大写格的字号与固定单位锚点：
// 数字 12pt、单位 12pt（同大）、间距 1.0mm；单位字左缘固定在格中心 + (12pt
// 全角数字槽宽 + 间距)/2，空格与有数字格的单位横向位置一致；数字右对齐至单位
// 左侧、同一基线、不越格；数字字形高与单位字一致（不再放大）。
func TestStandardAmountUnitAnchorFixed(t *testing.T) {
	g := testGenerator(t)
	lay := newStandardLayout(3)
	r := record(t, g, fullSlip(template.StandardA4RB))

	if standardDigitPt != 12.0 {
		t.Fatalf("standardDigitPt = %v，期望 12pt", standardDigitPt)
	}
	if standardUnitPt != 12.0 {
		t.Fatalf("standardUnitPt = %v，期望 12pt", standardUnitPt)
	}
	if standardDigitGap != 1.0 {
		t.Fatalf("standardDigitGap = %v，期望 1.0mm", standardDigitGap)
	}
	if standardCircledCrossStroke != 0.25 {
		t.Fatalf("standardCircledCrossStroke = %v，期望 0.25mm", standardCircledCrossStroke)
	}
	digitFace := g.typed(standardDigitPt, canvas.FontRegular).FontFace
	digitSlotW := textWidth(digitFace, "壹", 0)

	cells := rmb.Cells(123456)
	if cells[0] != "" || cells[5] == "" {
		t.Fatalf("测试数据应同时包含带圈叉格与有数字格，实际 %#v", cells)
	}
	body := r.typedTextsIn(lay.ReasonText)
	if len(body) == 0 {
		t.Fatal("事由格内应有正文行，用作字号基准")
	}
	bodyH := body[0].Box.Y1 - body[0].Box.Y0

	var firstUnitX float64
	seenCross, seenFilled := false, false
	for i, want := range cells {
		cell := lay.Cells[i]
		unitTx := r.textIn(t, cell, rmb.CellUnits[i])
		if !inRect(unitTx.Box, cell, tol) {
			t.Errorf("单位字 %q 越出第 %d 格：%+v / %+v", rmb.CellUnits[i], i, unitTx.Box, cell)
		}
		if !near(unitTx.Pt, standardUnitPt) {
			t.Errorf("第 %d 格单位字字号 = %.2fpt，期望 %.2fpt", i, unitTx.Pt, standardUnitPt)
		}
		wantUnitX := cell.CenterX() + (digitSlotW+standardDigitGap)/2
		if !near(unitTx.Box.X0, wantUnitX) {
			t.Errorf("第 %d 格单位字 %q 应固定在左缘 %.3fmm：%+v", i, rmb.CellUnits[i], wantUnitX, unitTx.Box)
		}
		if i == 0 {
			firstUnitX = unitTx.Box.X0 - cell.X
		} else if !near(unitTx.Box.X0-cell.X, firstUnitX) {
			t.Errorf("第 %d 格单位字相对格位 %.3fmm 与第 0 格 %.3fmm 不一致", i, unitTx.Box.X0-cell.X, firstUnitX)
		}
		unitH := unitTx.Box.Y1 - unitTx.Box.Y0
		if unitH <= bodyH {
			t.Errorf("第 %d 格单位字字形高 %.3fmm 未大于正文（正文 %.3fmm）", i, unitH, bodyH)
		}

		got := r.typedTextsIn(cell)
		if want == "" {
			seenCross = true
			if len(got) != 0 {
				t.Errorf("第 %d 格（%q）应画带圈叉，却印了 %q", i, rmb.CellUnits[i], textOf(got))
			}
			assertCircledCross(t, r, cell, unitTx.Box.X0-standardDigitGap-digitSlotW/2, cell.CenterY(), standardDigitPt*mmPerPt*0.75/2)
			continue
		}
		seenFilled = true
		if len(got) != 1 || got[0].Text != want {
			t.Errorf("第 %d 格（%q）应印大写 %q，实际 %q", i, rmb.CellUnits[i], want, textOf(got))
			continue
		}
		digit := got[0]
		if !near(digit.Pt, standardDigitPt) {
			t.Errorf("第 %d 格数字字号 = %.2fpt，期望 %.2fpt", i, digit.Pt, standardDigitPt)
		}
		digitH := digit.Box.Y1 - digit.Box.Y0
		if !near(digitH, unitH) {
			t.Errorf("第 %d 格数字字形高 %.3fmm 应与单位字 %.3fmm 同大", i, digitH, unitH)
		}
		if !inRect(digit.Box, cell, tol) {
			t.Errorf("第 %d 格数字 %q 越出格子：%+v / %+v", i, want, digit.Box, cell)
		}
		if !near(digit.Box.X1, unitTx.Box.X0-standardDigitGap) {
			t.Errorf("第 %d 格数字 %q 右缘应距单位字左缘 %.1fmm：digit.X1=%.3f unit.X0=%.3f", i, want, standardDigitGap, digit.Box.X1, unitTx.Box.X0)
		}
		if !near(digit.Baseline, unitTx.Baseline) {
			t.Errorf("第 %d 格数字 %q 应与单位字同一基线：digit=%.3f unit=%.3f", i, want, digit.Baseline, unitTx.Baseline)
		}
	}
	if !seenCross || !seenFilled {
		t.Fatalf("未覆盖带圈叉/有数字两种情形：cross=%v filled=%v", seenCross, seenFilled)
	}
}

// TestStandardAmountCellsFill 锁定标准版 11 格的大写填充规则（财务规范）：
// 最高有效位之前的不涉及高位画带圈叉 ⊗；从第一个非空格（「零」也算）开始，
// 涉及范围内为空的格补「零」，不留空；金额 nil 的旧数据全部格位留空。
func TestStandardAmountCellsFill(t *testing.T) {
	g := testGenerator(t)
	lay := newStandardLayout(3)
	digitFace := g.typed(standardDigitPt, canvas.FontRegular).FontFace
	digitSlotW := textWidth(digitFace, "壹", 0)
	radius := standardDigitPt * mmPerPt * 0.75 / 2

	cases := []struct {
		name   string
		amount *int64
		want   [len(rmb.CellUnits)]string
	}{
		{"1234.56", ptr(123456), [len(rmb.CellUnits)]string{"⊗", "⊗", "⊗", "⊗", "⊗", "壹", "贰", "叁", "肆", "伍", "陆"}},
		{"2034.50", ptr(203450), [len(rmb.CellUnits)]string{"⊗", "⊗", "⊗", "⊗", "⊗", "贰", "零", "叁", "肆", "伍", "零"}},
		{"100.00", ptr(10000), [len(rmb.CellUnits)]string{"⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "壹", "零", "零", "零", "零"}},
		{"0.05", ptr(5), [len(rmb.CellUnits)]string{"⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "零", "零", "伍"}},
		{"0", ptr(0), [len(rmb.CellUnits)]string{"⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "⊗", "零", "零", "零"}},
		{"nil", nil, [len(rmb.CellUnits)]string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slip := fullSlip(template.StandardA4RB)
			slip.AmountCents = tc.amount
			r := record(t, g, slip)
			crossCount := 0
			for i, cell := range lay.Cells {
				unitTx := r.textIn(t, cell, rmb.CellUnits[i])
				slotCenter := unitTx.Box.X0 - standardDigitGap - digitSlotW/2
				got := r.typedTextsIn(cell)
				switch want := tc.want[i]; want {
				case "⊗":
					crossCount++
					if len(got) != 0 {
						t.Errorf("第 %d 格（%q）应为带圈叉，却印了文字 %q", i, rmb.CellUnits[i], textOf(got))
					}
					assertCircledCross(t, r, cell, slotCenter, cell.CenterY(), radius)
				case "":
					if len(got) != 0 {
						t.Errorf("第 %d 格（%q）应留空，却印了 %q", i, rmb.CellUnits[i], textOf(got))
					}
					if lines := r.typedLinesIn(cell); len(lines) != 0 {
						t.Errorf("第 %d 格（%q）应留空，却画了 %d 段动态线条", i, rmb.CellUnits[i], len(lines))
					}
				default:
					if len(got) != 1 || got[0].Text != want {
						t.Errorf("第 %d 格（%q）应印 %q，实际 %q", i, rmb.CellUnits[i], want, textOf(got))
						continue
					}
					if !near(got[0].Pt, standardDigitPt) {
						t.Errorf("第 %d 格数字字号 = %.2fpt，期望 %.2fpt", i, got[0].Pt, standardDigitPt)
					}
					if !inRect(got[0].Box, cell, tol) {
						t.Errorf("第 %d 格数字 %q 越出格子：%+v / %+v", i, want, got[0].Box, cell)
					}
					if !near(got[0].Box.X1, unitTx.Box.X0-standardDigitGap) {
						t.Errorf("第 %d 格数字 %q 应右对齐至单位字左侧 %.1fmm：digit.X1=%.3f unit.X0=%.3f", i, want, standardDigitGap, got[0].Box.X1, unitTx.Box.X0)
					}
					if !near(got[0].Baseline, unitTx.Baseline) {
						t.Errorf("第 %d 格数字 %q 应与单位字同一基线", i, want)
					}
				}
			}
			wantCross := 0
			for _, want := range tc.want {
				if want == "⊗" {
					wantCross++
				}
			}
			if crossCount != wantCross {
				t.Errorf("⊗ 格数 = %d，期望 %d", crossCount, wantCross)
			}
		})
	}
}

// TestStandardHWSignatures 标准版 hw 变体：四栏等宽，签字顺序为
// 经办人、证明人、复核、批准。
func TestStandardHWSignatures(t *testing.T) {
	g := testGenerator(t)
	lay := newStandardLayout(4)
	r := record(t, g, fullSlip(template.StandardA4HW))

	handlerLabel := r.mustText(t, "经办人：")
	witnessLabel := r.mustText(t, "证明人：")
	reviewLabel := r.mustText(t, "复核：")
	approveLabel := r.mustText(t, "批准：")
	handler := r.mustText(t, "王小明")
	witness := r.mustText(t, "李四")
	sigLines := r.signatureLines()
	if len(sigLines) != 4 {
		t.Fatalf("hw 变体应有四条签字线，实际 %d 条：%+v", len(sigLines), sigLines)
	}
	assertSignature(t, sigLines[0], lay.Sigs[0], &handlerLabel, &handler, lay.SignBaseline)
	assertSignature(t, sigLines[1], lay.Sigs[1], &witnessLabel, &witness, lay.SignBaseline)
	assertSignature(t, sigLines[2], lay.Sigs[2], &reviewLabel, nil, lay.SignBaseline)
	assertSignature(t, sigLines[3], lay.Sigs[3], &approveLabel, nil, lay.SignBaseline)
}

// --- 缺值留空 ---

// TestAmountMaxFitsCells 钉死「校验上限（999,999,999.99 元）在两个版式上都不被
// 裁剪」这一几何约束。上限值与 slip.AmountMaxCents 保持一致（pdfgen 不依赖
// slip，故写死数值）。
func TestAmountMaxFitsCells(t *testing.T) {
	g := testGenerator(t)
	const maxAmount int64 = 99_999_999_999

	// simple-a4-hw：金额小写在金额格内居中，大写在底栏内、栏名右侧，都不带省略号。
	simple := fullSlip(template.SimpleA4HW)
	simple.AmountCents = ptr(maxAmount)
	simpleLay := newSimpleLayout()
	r := record(t, g, simple)
	amount := r.mustText(t, "999999999.99")
	if !inRect(amount.Box, simpleLay.Amount, tol) {
		t.Errorf("上限金额小写越出金额格：%+v / %+v", amount.Box, simpleLay.Amount)
	}
	if !near(centerX(amount.Box), simpleLay.Amount.CenterX()) {
		t.Errorf("上限金额小写未居中：%.3f vs %.3f", centerX(amount.Box), simpleLay.Amount.CenterX())
	}
	upper := r.mustText(t, "玖亿玖仟玖佰玖拾玖万玖仟玖佰玖拾玖元玖角玖分")
	upperLabel := r.mustText(t, "合计人民币（大写）")
	if !inRect(upper.Box, simpleLay.Upper, tol) || upper.Box.X0 < upperLabel.Box.X1 {
		t.Errorf("上限金额大写越出底栏或压到栏名：upper=%+v label=%+v / %+v", upper.Box, upperLabel.Box, simpleLay.Upper)
	}

	// standard-a4-rb：11 个大写格全部有字且数字都在单位左侧、同一基线。
	standard := fullSlip(template.StandardA4RB)
	standard.AmountCents = ptr(maxAmount)
	standardLay := newStandardLayout(3)
	r = record(t, g, standard)
	cells := rmb.Cells(maxAmount)
	for i, want := range cells {
		if want == "" {
			t.Fatalf("Cells(%d) 第 %d 格应非空：%#v", maxAmount, i, cells)
		}
		cell := standardLay.Cells[i]
		unitTx := r.textIn(t, cell, rmb.CellUnits[i])
		got := r.typedTextsIn(cell)
		if len(got) != 1 || got[0].Text != want {
			t.Errorf("第 %d 格（%q）应印大写 %q，实际 %q", i, rmb.CellUnits[i], want, textOf(got))
			continue
		}
		if !inRect(got[0].Box, cell, tol) {
			t.Errorf("第 %d 格的大写 %q 越出格子：%+v / %+v", i, want, got[0].Box, cell)
		}
		if got[0].Box.X1 > unitTx.Box.X0+tol {
			t.Errorf("第 %d 格的大写 %q 应在单位字左侧", i, want)
		}
		if !near(got[0].Baseline, unitTx.Baseline) {
			t.Errorf("第 %d 格的大写 %q 应与单位字同一基线", i, want)
		}
	}
	total := r.mustText(t, "999999999.99")
	if !inRect(total.Box, standardLay.Total, tol) {
		t.Errorf("上限金额小写越出合计金额格：%+v / %+v", total.Box, standardLay.Total)
	}

	// 两个版式的金额格位里都没有省略号（摘要格本来就按纸面容量截断，不在此列）。
	for _, c := range []struct {
		id    string
		slip  Slip
		cells []Rect
	}{
		{template.SimpleA4HW, simple, []Rect{simpleLay.Amount, simpleLay.Upper}},
		{template.StandardA4RB, standard, append(standardLay.Cells[:], standardLay.Total)},
	} {
		for _, rect := range c.cells {
			for _, tx := range record(t, g, c.slip).typedTextsIn(rect) {
				if strings.Contains(tx.Text, "…") {
					t.Errorf("%s：上限金额被裁剪：%q", c.id, tx.Text)
				}
			}
		}
	}
}

func ptr(v int64) *int64 { return &v }

// TestMissingValuesLeaveBlanks 无金额/无日期/无附件/无姓名时对应位置留空且不报错：
// 预印的栏名、单位字、签字线照常印出，预印层与完整单据完全一致；只有摘要与
// 经办人的旧数据不印出日期/金额/大写/附件数/证明人，全空的单据一处动态内容
// 都没有。签字线条数随模板变体而定。
func TestMissingValuesLeaveBlanks(t *testing.T) {
	g := testGenerator(t)
	sigCounts := map[string]int{
		template.SimpleA4HW:        2,
		template.SimpleA4RB:        1,
		template.StandardA4HW:      4,
		template.StandardA4RB:      3,
		template.SimpleA4HWPayee:   2,
		template.SimpleA4RBPayee:   1,
		template.StandardA4HWPayee: 4,
		template.StandardA4RBPayee: 3,
	}
	for _, id := range templateIDs {
		full := record(t, g, fullSlip(id))
		summary := fullSlip(id).Summary
		for _, r := range []*recorder{record(t, g, emptySlip(id)), record(t, g, Slip{TemplateID: id})} {
			// 完整单据的标准版多出 ⊗ 动态笔迹；预印层（线条与文字）必须与缺值单据一致。
			if len(r.preLines()) != len(full.preLines()) || len(r.preTexts()) != len(full.preTexts()) {
				t.Errorf("%s：缺值单据的预印层与完整单据不一致：线条 %d/%d、文字 %d/%d",
					id, len(r.preLines()), len(full.preLines()), len(r.preTexts()), len(full.preTexts()))
			}
			if got := r.typedLinesIn(Rect{X: 0, Y: 0, W: PageW, H: PageH}); len(got) != 0 {
				t.Errorf("%s：缺值单据不应画动态线条（⊗），实际 %d 段", id, len(got))
			}
		}
		for _, tx := range record(t, g, emptySlip(id)).typedTexts() {
			// 摘要折行后末行可能带省略号：去掉省略号后必须是原摘要的片段。
			line := strings.TrimSuffix(tx.Text, "…")
			if tx.Text != "王小明" && (line == "" || !strings.Contains(summary, line)) {
				t.Errorf("%s：旧数据单据不应印出动态内容 %q", id, tx.Text)
			}
		}
		if got := record(t, g, Slip{TemplateID: id}).typedTexts(); len(got) != 0 {
			t.Errorf("%s：全空单据不应印出任何动态内容：%q", id, textOf(got))
		}
		if got := len(record(t, g, emptySlip(id)).signatureLines()); got != sigCounts[id] {
			t.Errorf("%s 缺值时签字线 %d 条，期望 %d 条", id, got, sigCounts[id])
		}
	}
}

// --- 标签覆盖 ---

// TestLabelOverrides 标签取自 Slip.Labels：覆盖优先，否则模板默认；覆盖后签字栏
// 仍含姓名与签字线，栏名不越格；非法覆盖回退默认标签。
func TestLabelOverrides(t *testing.T) {
	g := testGenerator(t)
	lay := newSimpleLayout()
	slip := fullSlip(template.SimpleA4HW)
	slip.Labels = map[string]string{
		template.FieldHandler:     "负责人",
		template.FieldWitness:     "审核人",
		template.FieldAttachments: "附原始单据",
		template.FieldSummary:     "事项",
		template.FieldDate:        "填单日期",
	}
	r := record(t, g, slip)
	for _, want := range []string{"负责人：", "审核人：", "附原始单据", "事项", "填单日期："} {
		if tx := r.mustText(t, want); tx.Ink != InkPreprinted {
			t.Errorf("覆盖标签 %q 应为预印色：%#v", want, tx.Ink)
		}
	}
	for _, gone := range []string{"经办人：", "证明人：", "附单据", "费用名称", "日期："} {
		if r.findText(gone) != nil {
			t.Errorf("默认标签 %q 不应再出现", gone)
		}
	}
	if sig := r.signatureLines(); len(sig) != 2 {
		t.Fatalf("覆盖标签后应仍有两条签字线，实际 %d 条", len(sig))
	}
	if head := r.mustText(t, "事项"); !inRect(head.Box, lay.FeeHead, tol) {
		t.Errorf("覆盖后的栏名越出栏名格：%+v / %+v", head.Box, lay.FeeHead)
	}
	r.mustText(t, "王小明")
	r.mustText(t, "李四")

	// 日期标签：印在日期行、在表格上方、右端在日期空位左侧，不与单位字重叠；
	// 覆盖后日期数字与单位字位置不变（空位不被标签挤动）。
	assertDateLabel(t, r, lay.Form, lay.DateBaseline, "填单日期：")

	// 非法覆盖（超长 / 空 / 含换行）回退默认标签，版式不被撑破。
	slip.Labels = map[string]string{
		template.FieldSummary: "这是一个特别特别长的费用名称标签",
		template.FieldHandler: "   ",
		template.FieldWitness: "证明\n人",
		template.FieldDate:    "这是一个特别特别长的日期标签",
	}
	r = record(t, g, slip)
	head := r.mustText(t, "费用名称")
	if !inRect(head.Box, lay.FeeHead, tol) {
		t.Errorf("超长标签撑破了栏名格：%+v / %+v", head.Box, lay.FeeHead)
	}
	r.mustText(t, "经办人：")
	r.mustText(t, "证明人：")
	r.mustText(t, "日期：")
}

// TestStandardLabelOverrides 标准版的标签覆盖：栏名、签字标签、附件标签与日期
// 标签都取自 Slip.Labels；日期标签印在日期行左端、在表格上方、右端在日期空位左侧。
func TestStandardLabelOverrides(t *testing.T) {
	g := testGenerator(t)
	lay := newStandardLayout(3)
	slip := fullSlip(template.StandardA4RB)
	slip.Labels = map[string]string{
		template.FieldHandler:     "负责人",
		template.FieldAttachments: "附原始单据",
		template.FieldSummary:     "事项",
		template.FieldAmount:      "总金额",
		template.FieldDate:        "填单日期",
	}
	r := record(t, g, slip)
	for _, want := range []string{"负责人：", "附原始单据", "事项", "总金额", "填单日期："} {
		if tx := r.mustText(t, want); tx.Ink != InkPreprinted {
			t.Errorf("覆盖标签 %q 应为预印色：%#v", want, tx.Ink)
		}
	}
	for _, gone := range []string{"报销人：", "单据及附件共", "事由", "合计金额", "日期："} {
		if r.findText(gone) != nil {
			t.Errorf("默认标签 %q 不应再出现", gone)
		}
	}
	if head := r.mustText(t, "事项"); !inRect(head.Box, lay.ReasonLabel, tol) {
		t.Errorf("覆盖后的栏名越出标签格：%+v / %+v", head.Box, lay.ReasonLabel)
	}
	if sig := r.signatureLines(); len(sig) != 3 {
		t.Fatalf("覆盖标签后应仍有三条签字线，实际 %d 条", len(sig))
	}
	r.mustText(t, "王小明")

	assertDateLabel(t, r, lay.Form, lay.DateBaseline, "填单日期：")
}

// assertDateLabel 断言日期行的预印标签 text：墨色预印色、基线与日期行一致、
// 整段在表格上方且在表格左右缘之内、右端不越过「年」字左缘（不与日期空位重叠）。
func assertDateLabel(t *testing.T, r *recorder, form Rect, baseline float64, text string) {
	t.Helper()
	label := r.mustText(t, text)
	if label.Ink != InkPreprinted {
		t.Errorf("日期标签 %q 应为预印色：%#v", text, label.Ink)
	}
	if !near(label.Box.Y0, r.mustText(t, "年").Box.Y0) || !near(label.Box.Y1, r.mustText(t, "年").Box.Y1) {
		t.Errorf("日期标签 %q 应与日期单位字同一基线：label=%+v 年=%+v baseline=%.3f",
			text, label.Box, r.mustText(t, "年").Box, baseline)
	}
	if label.Box.Y0 < form.Top() {
		t.Errorf("日期标签 %q 应在表格上方：%+v / %+v", text, label.Box, form)
	}
	if label.Box.X0 < form.X-tol || label.Box.X1 > form.Right()+tol {
		t.Errorf("日期标签 %q 越出表格左右缘：%+v / %+v", text, label.Box, form)
	}
	year := r.mustText(t, "年")
	if label.Box.X1 > year.Box.X0+tol {
		t.Errorf("日期标签 %q 不应压住日期空位：label=%+v 年=%+v", text, label.Box, year.Box)
	}
}

// --- 摘要折行 ---

// TestSummaryWrapsInsideCells 超长摘要在两版式里都折行、截断为省略号，且每一行
// （含省略号）都不越出所在格。
func TestSummaryWrapsInsideCells(t *testing.T) {
	g := testGenerator(t)
	slip := fullSlip(template.SimpleA4HW)
	slip.Summary = strings.Repeat("购买财务室办公用品一批（打印纸、文件夹、硒鼓）", 12)

	layA := newSimpleLayout()
	linesA := record(t, g, slip).typedTextsIn(layA.Fee)
	if len(linesA) < 3 || !strings.HasSuffix(linesA[len(linesA)-1].Text, "…") {
		t.Fatalf("simple-a4-hw：超长摘要应折行并以省略号截断：%q", textOf(linesA))
	}
	for i, tx := range linesA {
		if !inRect(tx.Box, layA.Fee, tol) {
			t.Errorf("simple-a4-hw：摘要第 %d 行越出费用名称格：%+v / %+v", i, tx.Box, layA.Fee)
		}
	}

	slip.TemplateID = template.StandardA4RB
	layB := newStandardLayout(3)
	linesB := record(t, g, slip).typedTextsIn(layB.ReasonText)
	if len(linesB) < 2 || !strings.HasSuffix(linesB[len(linesB)-1].Text, "…") {
		t.Fatalf("standard-a4-rb：超长摘要应折行并以省略号截断：%q", textOf(linesB))
	}
	for i, tx := range linesB {
		if !inRect(tx.Box, layB.ReasonText, tol) {
			t.Errorf("standard-a4-rb：摘要第 %d 行越出事由格：%+v / %+v", i, tx.Box, layB.ReasonText)
		}
	}
}

// --- 端到端：真实 PDF 字节 ---

var (
	reMediaBox = regexp.MustCompile(`/MediaBox\[0 0 ([\d.]+) ([\d.]+)\]`)
	rePage     = regexp.MustCompile(`/Type\s*/Page\b`)
)

// pdfColors 是内容流里出现过的颜色设置：填充色（rg / g）与描边色（RG / G）。
type pdfColors struct {
	fills   map[[3]float64]int
	strokes map[[3]float64]int
}

// colorsIn 扫描 PDF 内容流里的颜色设置运算符及其操作数。字符串字面量里的字形
// 字节先被去掉，避免把二进制数据误读成运算符。
func colorsIn(content string) pdfColors {
	out := pdfColors{fills: map[[3]float64]int{}, strokes: map[[3]float64]int{}}
	fields := strings.Fields(stripPDFStrings(content))
	for i, op := range fields {
		n := 0
		switch op {
		case "rg", "RG":
			n = 3
		case "g", "G":
			n = 1
		default:
			continue
		}
		if i < n {
			continue
		}
		var rgb [3]float64
		for k := 0; k < n; k++ {
			v, err := strconv.ParseFloat(fields[i-1-k], 64)
			if err != nil {
				n = 0
				break
			}
			rgb[n-1-k] = v
		}
		if n == 0 {
			continue
		}
		if n == 1 {
			rgb = [3]float64{rgb[0], rgb[0], rgb[0]}
		}
		if op == "rg" || op == "g" {
			out.fills[rgb]++
		} else {
			out.strokes[rgb]++
		}
	}
	return out
}

// stripPDFStrings 去掉内容流里的字符串字面量 (...) 及其转义，只留运算符与操作数。
func stripPDFStrings(s string) string {
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && depth > 0:
			i++ // 跳过被转义的字节
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// assertColors 断言颜色集合恰好是 want（数值比较，容忍 PDF 写出时的小数舍入）。
func assertColors(t *testing.T, id, kind string, got map[[3]float64]int, want ...[3]float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s：PDF %s色应只有 %d 种，实际 %v", id, kind, len(want), got)
		return
	}
	for _, w := range want {
		found := false
		for c := range got {
			if near(c[0], w[0]) && near(c[1], w[1]) && near(c[2], w[2]) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s：PDF %s色缺少 %v，实际 %v", id, kind, w, got)
		}
	}
}

// pageContentStream 解压 PDF 里的第一个内容流（页面绘制指令）。
func pageContentStream(t *testing.T, raw []byte) []byte {
	t.Helper()
	const marker = "stream\n"
	start := bytes.Index(raw, []byte(marker))
	if start < 0 {
		t.Fatal("PDF 里没有内容流")
	}
	start += len(marker)
	end := bytes.Index(raw[start:], []byte("endstream"))
	if end < 0 {
		t.Fatal("内容流没有结束标记")
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw[start : start+end]))
	if err != nil {
		t.Fatalf("解压内容流: %v", err)
	}
	defer zr.Close()
	content, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("读取内容流: %v", err)
	}
	return content
}

// rgbOf 把 color.RGBA 转成 0..1 的 RGB 三元组。
func rgbOf(c color.RGBA) [3]float64 {
	return [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}
}

// TestAllTemplatesRenderPDF 四模板端到端渲染出单页 A4 横版 PDF，且真实 PDF 的
// 内容流里颜色只有三种：预印绿（填充与描边）、动态黑（填充；标准版 ⊗ 同时是
// 黑色描边）、签名灰（填充）。
func TestAllTemplatesRenderPDF(t *testing.T) {
	g := testGenerator(t)
	for _, id := range templateIDs {
		raw, err := g.RenderPDF(fullSlip(id))
		if err != nil {
			t.Fatalf("%s：RenderPDF: %v", id, err)
		}
		if len(raw) < 1000 || !bytes.HasPrefix(raw, []byte("%PDF-")) {
			t.Fatalf("%s：输出不是像样的 PDF（%d 字节）", id, len(raw))
		}
		m := reMediaBox.FindSubmatch(raw)
		if m == nil {
			t.Fatalf("%s：PDF 里没有 MediaBox", id)
		}
		w, h := parseFloat(t, string(m[1])), parseFloat(t, string(m[2]))
		if math.Abs(w-PageW/mmPerPt) > 0.01 || math.Abs(h-PageH/mmPerPt) > 0.01 {
			t.Errorf("%s：PDF 页面 %.2f×%.2fpt，期望 A4 横版 %.2f×%.2fpt", id, w, h, PageW/mmPerPt, PageH/mmPerPt)
		}
		if pages := len(rePage.FindAll(raw, -1)); pages != 1 {
			t.Errorf("%s：PDF 应恰好一页，实际 %d", id, pages)
		}

		colors := colorsIn(string(pageContentStream(t, raw)))
		assertColors(t, id, "填充", colors.fills, rgbOf(InkPreprinted), rgbOf(InkTyped), rgbOf(InkSignatureName))
		if strings.HasPrefix(id, "standard-a4-") {
			assertColors(t, id, "描边", colors.strokes, rgbOf(InkPreprinted), rgbOf(InkTyped))
		} else {
			assertColors(t, id, "描边", colors.strokes, rgbOf(InkPreprinted))
		}
	}
}

// TestCustomInkColors 自定义预印墨色：框线与预印文字跟随配置色，动态内容仍黑、
// 签名姓名仍灰。
func TestCustomInkColors(t *testing.T) {
	g := testGeneratorWithInk(t, "#8A5A2B")
	custom := canvas.Hex("#8A5A2B")

	r := record(t, g, fullSlip(template.SimpleA4HW))
	if tx := r.mustText(t, "原始凭证粘贴单"); tx.Ink != custom {
		t.Errorf("标题墨色 = %#v，期望自定义色 %#v", tx.Ink, custom)
	}
	if tx := r.mustText(t, "1234.56"); tx.Ink != InkTyped {
		t.Errorf("动态金额墨色 = %#v，期望 InkTyped", tx.Ink)
	}
	if tx := r.mustText(t, "王小明"); tx.Ink != InkSignatureName {
		t.Errorf("签名姓名墨色 = %#v，期望 InkSignatureName", tx.Ink)
	}
	for _, ln := range r.lines {
		if ln.Ink != custom {
			t.Errorf("框线墨色 = %#v，期望自定义色 %#v", ln.Ink, custom)
		}
	}

	raw, err := g.RenderPDF(fullSlip(template.StandardA4RB))
	if err != nil {
		t.Fatalf("RenderPDF: %v", err)
	}
	colors := colorsIn(string(pageContentStream(t, raw)))
	assertColors(t, "custom-ink", "填充", colors.fills, rgbOf(custom), rgbOf(InkTyped), rgbOf(InkSignatureName))
	// 标准版 ⊗ 的描边是动态黑，其余描边跟随自定义预印色。
	assertColors(t, "custom-ink", "描边", colors.strokes, rgbOf(custom), rgbOf(InkTyped))
}

// TestSetInkUpdatesSubsequentRenders 运行时更新预印墨色：之后的渲染立即使用
// 新色；非法值被拒绝且保持原色。
func TestSetInkUpdatesSubsequentRenders(t *testing.T) {
	g := testGenerator(t)
	if err := g.SetInk("#8A5A2B"); err != nil {
		t.Fatalf("SetInk: %v", err)
	}
	custom := canvas.Hex("#8A5A2B")
	r := record(t, g, fullSlip(template.SimpleA4HW))
	if tx := r.mustText(t, "原始凭证粘贴单"); tx.Ink != custom {
		t.Errorf("SetInk 后标题墨色 = %#v，期望 %#v", tx.Ink, custom)
	}

	if err := g.SetInk("red"); err == nil {
		t.Fatal("非法墨色应让 SetInk 返回错误")
	}
	r = record(t, g, fullSlip(template.SimpleA4HW))
	if tx := r.mustText(t, "原始凭证粘贴单"); tx.Ink != custom {
		t.Errorf("非法 SetInk 后标题墨色 = %#v，期望保持 %#v", tx.Ink, custom)
	}
}

func parseFloat(t *testing.T, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatalf("解析 %q: %v", s, err)
	}
	return v
}

// --- 端到端：真实 PDF 的文本层 ---

// pdfTextLayer 返回 PDF 第一页文本层里的全部文字（按行拼接）。
func pdfTextLayer(t *testing.T, raw []byte) string {
	t.Helper()
	r, err := pdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("读取 PDF: %v", err)
	}
	page := r.Page(1)
	if page.V.IsNull() {
		t.Fatal("PDF 没有第一页")
	}
	rows, err := page.GetTextByRow()
	if err != nil {
		t.Fatalf("提取文本层: %v", err)
	}
	var b strings.Builder
	for _, row := range rows {
		for _, tx := range row.Content {
			b.WriteString(tx.S)
		}
	}
	return b.String()
}

// TestDateLabelOverrideReachesPDFTextLayer 端到端：覆盖日期标签后，真实 PDF 的
// 文本层出现新标签（两版式都是）；不覆盖时仍是默认「日期：」。
func TestDateLabelOverrideReachesPDFTextLayer(t *testing.T) {
	g := testGenerator(t)
	for _, id := range templateIDs {
		slip := fullSlip(id)
		slip.Labels = map[string]string{template.FieldDate: "填单日期"}
		raw, err := g.RenderPDF(slip)
		if err != nil {
			t.Fatalf("%s：RenderPDF: %v", id, err)
		}
		text := pdfTextLayer(t, raw)
		if !strings.Contains(text, "填单日期：") {
			t.Errorf("%s：覆盖日期标签后 PDF 文本层没有「填单日期：」：%q", id, text)
		}
		if strings.Contains(strings.ReplaceAll(text, "填单日期：", ""), "日期：") {
			t.Errorf("%s：覆盖后默认「日期：」不应再出现：%q", id, text)
		}

		// 回归：不覆盖时纸面仍是默认「日期：」，且日期数字照常印出。
		plain, err := g.RenderPDF(fullSlip(id))
		if err != nil {
			t.Fatalf("%s：RenderPDF（默认标签）: %v", id, err)
		}
		plainText := pdfTextLayer(t, plain)
		if !strings.Contains(plainText, "日期：") {
			t.Errorf("%s：未覆盖时 PDF 文本层应含默认「日期：」：%q", id, plainText)
		}
		for _, want := range []string{"2026", "12", "6"} {
			if !strings.Contains(plainText, want) {
				t.Errorf("%s：未覆盖时 PDF 文本层应含日期数字 %q：%q", id, want, plainText)
			}
		}
	}
}

// TestDefaultDateRowUnchanged 无日期、无标签覆盖（默认「日期」）时的回归：两版式
// 的日期空位（「年 月 日」单位字及其位置）与改动前完全一致，simple 版仍右对齐于
// 表格右缘、standard 版仍是左端标签 + 空位；默认单据不含任何动态日期数字。
func TestDefaultDateRowUnchanged(t *testing.T) {
	g := testGenerator(t)

	simple := record(t, g, emptySlip(template.SimpleA4HW))
	layA := newSimpleLayout()
	day := simple.mustText(t, "日")
	if !near(day.Box.X1, layA.Form.Right()) {
		t.Errorf("simple-a4-hw：默认日期行应右对齐于表格右缘：日=%+v form.Right=%.3f", day.Box, layA.Form.Right())
	}
	for _, unit := range []string{"年", "月", "日"} {
		tx := simple.mustText(t, unit)
		if tx.Box.Y0 < layA.Form.Top() || tx.Box.X0 < layA.Fee.X {
			t.Errorf("simple-a4-hw：日期单位 %q 应在表格右上角外侧：%+v", unit, tx.Box)
		}
	}
	assertDateLabel(t, simple, layA.Form, layA.DateBaseline, "日期：")

	standard := record(t, g, emptySlip(template.StandardA4RB))
	layB := newStandardLayout(3)
	label := standard.mustText(t, "日期：")
	if !near(label.Box.X0, layB.Form.X) {
		t.Errorf("standard-a4-rb：默认日期标签应左对齐于表格左缘：label=%+v form.X=%.3f", label.Box, layB.Form.X)
	}
	assertDateLabel(t, standard, layB.Form, layB.DateBaseline, "日期：")
	for _, id := range templateIDs {
		for _, tx := range record(t, g, emptySlip(id)).typedTexts() {
			if tx.Text == "2026" || tx.Text == "12" || tx.Text == "6" {
				t.Errorf("%s：无日期单据不应印出日期数字 %q", id, tx.Text)
			}
		}
	}
}

// TestDateLabelMissingGlyphsAreReported 缺字日志对 date 标签有效：标签覆盖值参与
// MissingGlyphs 探测，字体不覆盖的生僻字会被报出（渲染只记日志、不中断）。
func TestDateLabelMissingGlyphsAreReported(t *testing.T) {
	g := testGenerator(t)
	slip := fullSlip(template.SimpleA4HW)

	slip.Labels = map[string]string{template.FieldDate: "填单日期"}
	if missing := g.MissingGlyphs(slip); len(missing) != 0 {
		t.Errorf("常用标签「填单日期」不应缺字：%q", string(missing))
	}

	// CJK 扩展 B 的生僻字：系统字体普遍不覆盖，用来确认标签值确实进了探测串。
	const rare = '\U00020000'
	slip.Labels = map[string]string{template.FieldDate: "日期" + string(rare)}
	missing := g.MissingGlyphs(slip)
	for _, r := range missing {
		if r == rare {
			return
		}
	}
	t.Errorf("date 标签里的生僻字 %q 应被缺字探测报出，实际缺字 = %q", string(rare), string(missing))
}

// --- 窄栏位标签自动缩小字号 ---

// maxLabel 是标签覆盖的长度上限（template.MaxLabelRunes = 8 个字）。
const maxLabel = "甲乙丙丁戊己庚辛"

// narrowCells 返回模板 id 的窄栏位标签格：简明版费用名称栏与金额栏、标准版
// 事由栏。领导审批、合计金额、金额（大写）是宽栏位，不在其中。
func narrowCells(id string) map[string]Rect {
	switch id {
	case template.SimpleA4HW, template.SimpleA4RB, template.SimpleA4HWPayee, template.SimpleA4RBPayee:
		lay := newSimpleLayout()
		return map[string]Rect{
			template.FieldSummary: lay.FeeHead,
			template.FieldAmount:  lay.AmountHead,
		}
	case template.StandardA4HW, template.StandardA4RB, template.StandardA4HWPayee, template.StandardA4RBPayee:
		lay := newStandardLayout(3)
		return map[string]Rect{template.FieldSummary: lay.ReasonLabel}
	}
	return nil
}

// TestNarrowCellLabelsShrinkToFit 窄栏位印 8 字标签：内容完整（不含省略号）、
// 包围盒不越出所在格、字号缩到 labelMinPt 以上；默认标签仍是 11pt。
func TestNarrowCellLabelsShrinkToFit(t *testing.T) {
	g := testGenerator(t)
	for _, id := range templateIDs {
		cells := narrowCells(id)
		if len(cells) == 0 {
			t.Fatalf("模板 %q 没有窄栏位", id)
		}
		labels := map[string]string{}
		for field := range cells {
			labels[field] = maxLabel
		}
		slip := fullSlip(id)
		slip.Labels = labels
		r := record(t, g, slip)
		for field, cell := range cells {
			tx := r.textIn(t, cell, maxLabel)
			if strings.Contains(tx.Text, "…") {
				t.Errorf("%s/%s：8 字标签被截断：%q", id, field, tx.Text)
			}
			if !inRect(tx.Box, cell, tol) {
				t.Errorf("%s/%s：8 字标签越出所在格：%+v / %+v", id, field, tx.Box, cell)
			}
			if tx.Pt >= labelPt {
				t.Errorf("%s/%s：8 字标签应缩小字号，实际 %.2fpt", id, field, tx.Pt)
			}
			if tx.Pt < labelMinPt-tol {
				t.Errorf("%s/%s：字号 %.2fpt 低于下限 %.2fpt", id, field, tx.Pt, labelMinPt)
			}
		}
	}
}

// TestNarrowCellLabelsDoNotAffectDefaults 默认标签与宽栏位的字号、位置不变：
// 窄栏位的默认栏名仍是 labelPt；宽栏位（领导审批、合计金额、金额（大写））
// 的字号仍是 labelPt。
func TestNarrowCellLabelsDoNotAffectDefaults(t *testing.T) {
	g := testGenerator(t)
	simple := newSimpleLayout()
	standard := newStandardLayout(3)
	wide := []struct {
		id   string
		cell Rect
		text string
	}{
		{template.SimpleA4HW, simple.Approval, "领导审批"},
		{template.StandardA4RB, standard.Total, "合计金额"},
		{template.StandardA4RB, standard.AmountLabel, "金额（大写）"},
	}
	for _, id := range templateIDs {
		r := record(t, g, fullSlip(id))
		for field, cell := range narrowCells(id) {
			tx := r.textIn(t, cell, resolvedLabels(id, nil)[field])
			if tx.Pt != labelPt {
				t.Errorf("%s/%s：默认栏名字号 = %.2fpt，期望 %.2fpt", id, field, tx.Pt, labelPt)
			}
		}
		for _, w := range wide {
			if w.id != id {
				continue
			}
			tx := r.textIn(t, w.cell, w.text)
			if tx.Pt != labelPt {
				t.Errorf("%s 宽栏位 %q 字号 = %.2fpt，期望 %.2fpt", id, w.text, tx.Pt, labelPt)
			}
		}
	}
}

// TestOverlongCellLabelStillTruncates 超出 8 字上限的标签：缩到 labelMinPt 仍
// 放不下时截断为省略号，包围盒不越出所在格——缩小字号不牺牲「不越格」。
// 非法覆盖进不了绘制器（template.Label 回退默认标签），所以直接调 drawCellLabel。
func TestOverlongCellLabelStillTruncates(t *testing.T) {
	g := testGenerator(t)
	const overlong = "这是一个特别特别长的费用名称标签"
	for _, id := range templateIDs {
		for field, cell := range narrowCells(id) {
			c := canvas.New(PageW, PageH)
			ctx := canvas.NewContext(c)
			baseline := centerBaseline(g.pre(labelPt, canvas.FontRegular).FontFace, cell)
			g.drawCellLabel(ctx, overlong, cell, baseline, 0.6)
			r := &recorder{}
			c.RenderTo(r)
			if len(r.texts) != 1 {
				t.Fatalf("%s/%s：应画出恰好一条标签，实际 %d 条：%q", id, field, len(r.texts), r.allTexts())
			}
			tx := r.texts[0]
			if !strings.HasSuffix(tx.Text, "…") {
				t.Errorf("%s/%s：超长标签应截断为省略号，实际 %q", id, field, tx.Text)
			}
			if !inRect(tx.Box, cell, tol) {
				t.Errorf("%s/%s：截断后的标签越出所在格：%+v / %+v", id, field, tx.Box, cell)
			}
			if tx.Pt != labelMinPt {
				t.Errorf("%s/%s：截断时应已缩到下限 %.2fpt，实际 %.2fpt", id, field, labelMinPt, tx.Pt)
			}
		}
	}
}
