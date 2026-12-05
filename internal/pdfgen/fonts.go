package pdfgen

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/tdewolff/canvas"
)

// ErrNoUsableFont 表示自动探测穷尽了全部候选（用户字体目录与平台系统字体）
// 仍未找到可用的中文字体。调用方应使用 errors.Is 判定该状态，不要匹配
// 错误文案——文案会随提示语调整，控制流不能依赖它。
var ErrNoUsableFont = errors.New("未找到可用的中文字体")

// FontSpec identifies the font file used for a document.
type FontSpec struct {
	Path  string
	Index int
	Name  string
}

// fontEnvVar 是显式指定字体的环境变量，便于在目标机上不重建程序即可换字体。
const fontEnvVar = "ZTD_PDF_FONT"

// cjkProbe 覆盖粘贴单版式与典型录入文本用到的汉字，用于在解析字体后
// 确认该字库确实覆盖中文，避免选出仅覆盖西文的字体。
const cjkProbe = "原始凭证粘贴单费用名称金额合计领导审批附单据张负责人复核审核报销人人民币大写年月日粘贴处发票收据等按顺序从左至右，。（）…"

// rmbGlyphProbe 覆盖人民币大写用到的全部字符（零壹贰…拾佰仟万亿），
// 用于缺字探测与字体覆盖检查，保证金额大写的缺字日志有效。
const rmbGlyphProbe = "零壹贰叁肆伍陆柒捌玖元角分整拾佰仟万亿"

// classicCJKProbe 覆盖白底黑框样式的固定中文文字（标题、栏名、日期占位、
// 单位与合计金额等），与绿印样式的探测串合并后做缺字检查。
const classicCJKProbe = "金额（大写）合计原始凭证粘贴单部门事由报销人复核批准单据及附件共页日期年月日￥"

// classicLatinText 是白底黑框样式的全部英文标签；这些文字用拉丁字体族
// 绘制，缺字检查也针对实际绘制所用的字体面。
const classicLatinText = "PASTE THE ORIGINAL RECEIPT DATE Y M D NUMBER OF ATTACHMENTS DEPARTMENT USE PREPARED CHECKED APPROVAL TOTAL AMOUNT IN WORDS"

// latinProbe 是拉丁字体族候选的覆盖检查集（英文标签用到的字母与数字）。
const latinProbe = classicLatinText + " 0123456789"

// Disable typographic substitutions that map CJK runes to alternate glyphs
// without a reverse cmap entry. Without this, PDF ToUnicode tables lose some
// Chinese characters and text extraction/search returns U+FFFD.
const safeFontFeatures = "-ccmp,-locl,-vert,-vrt2,-fwid,-hwid,-pwid,-twid,-jp78,-jp83,-jp90,-jp04"

// LoadFont resolves a CJK-capable font and returns its family and spec.
//
// Resolution order:
//  1. explicit path (Options.FontPath or ZTD_PDF_FONT)
//  2. user font directory (per-installation fonts take precedence)
//  3. platform system fonts, 宋体 style first
//
// 某候选失败不会中断解析：错误汇总后再报告每个候选的失败原因，
// 避免「只报最后一个错误」掩盖真因（例如 CFF-in-TTC 不支持的真正原因）。
func LoadFont(opts Options) (*canvas.FontFamily, FontSpec, error) {
	if opts.FontPath == "" {
		opts.FontPath = os.Getenv(fontEnvVar)
	}
	if opts.FontPath != "" {
		family, spec, err := loadCandidate(opts.FontPath, opts.FontIndex)
		if err != nil {
			// 显式字体失败是「用户指定的字体不可用」，不是「系统无可用字体」：
			// 不包装 ErrNoUsableFont，避免调用方把配置错误误判为环境缺字体。
			return nil, FontSpec{}, fmt.Errorf("加载指定字体失败: %w", err)
		}
		return family, spec, nil
	}
	return loadFirstUsableFont(discoverDataFonts(opts.DataFontsDir), systemFontCandidates())
}

// loadFirstUsableFont 依次尝试用户字体目录与平台系统字体候选，返回第一个
// 可用的中文字体。全部候选失败时返回包装 ErrNoUsableFont 的错误（errors.Is
// 可命中），并保留用户可见的中文提示与各候选的失败原因汇总。
func loadFirstUsableFont(dataFonts, systemCandidates []string) (*canvas.FontFamily, FontSpec, error) {
	var failures []string
	for _, path := range dataFonts {
		family, spec, err := loadCandidate(path, 0)
		if err == nil {
			return family, spec, nil
		}
		failures = append(failures, err.Error())
	}
	for _, path := range systemCandidates {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		family, spec, err := loadCandidate(path, 0)
		if err == nil {
			return family, spec, nil
		}
		failures = append(failures, err.Error())
	}
	msg := fmt.Sprintf(
		"；请安装中文字体或设置 pdf.font_path / %s。检查过的系统字体：%s",
		fontEnvVar, strings.Join(systemCandidates, ", "))
	if len(failures) > 0 {
		msg += fmt.Sprintf("。候选失败原因：%s", summarizeFailures(failures))
	}
	return nil, FontSpec{}, fmt.Errorf("%w%s", ErrNoUsableFont, msg)
}

func discoverDataFonts(dir string) []string {
	if dir == "" {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".ttf", ".ttc", ".otf", ".otc":
			out = append(out, path)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// systemFontCandidates 返回当前平台的中文字体候选，宋体风格优先：
// macOS Songti、Windows SimSun、Linux 思源宋体，其后是黑体类与通用回落字体。
func systemFontCandidates() []string {
	return systemFontCandidatesFor(runtime.GOOS, os.Getenv("WINDIR"))
}

// systemFontCandidatesFor 返回指定平台的候选列表（goos 与 windowsDir 参数化
// 只为单元测试可断言各平台清单；运行路径始终取 runtime.GOOS）。
//
// 已知死候选不从列表里出现：wqy-zenhei 的 cmap 依赖格式 2 子表，
// tdewolff/font 加载时报「cmap: unsupported subtable format 2」，永远
// 无法通过解析；继续尝试只会拖慢解析并产生噪音错误。需要文泉驿时用
// TrueType 的 wqy-microhei（cmap 格式 4，已验证可加载并出单）。
func systemFontCandidatesFor(goos, windowsDir string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/System/Library/Fonts/Supplemental/Songti.ttc",
			"/Library/Fonts/Songti.ttc",
			"/System/Library/Fonts/Supplemental/STSong.ttf",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
			"/System/Library/Fonts/STHeiti Light.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
			"/System/Library/Fonts/PingFang.ttc",
		}
	case "windows":
		if windowsDir == "" {
			windowsDir = `C:\Windows`
		}
		fonts := filepath.Join(windowsDir, "Fonts")
		return []string{
			filepath.Join(fonts, "simsun.ttc"),
			filepath.Join(fonts, "simsunb.ttf"),
			filepath.Join(fonts, "msyh.ttc"),
			filepath.Join(fonts, "msyhbd.ttc"),
			filepath.Join(fonts, "simhei.ttf"),
			filepath.Join(fonts, "Deng.ttf"),
			filepath.Join(fonts, "arialuni.ttf"),
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSerifCJKsc-Regular.otf",
			"/usr/share/fonts/noto-cjk/NotoSerifCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJKsc-Regular.otf",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			// arphic uming（TrueType TTC）是 Debian/Ubuntu 的
			// fonts-arphic-uming 包路径，下面再补 Fedora/Arch 的常见安装位置。
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/arphic-uming/uming.ttc",
			"/usr/share/fonts/TTF/uming.ttc",
			// 文泉驿微米黑（TrueType TTC）：wqy-zenhei 之外的可用文泉驿字体。
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
			"/usr/share/fonts/TTF/wqy-microhei.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		}
	}
}

func loadCandidate(path string, preferredIndex int) (*canvas.FontFamily, FontSpec, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, FontSpec{}, fmt.Errorf("字体 %s: %w", path, err)
	}
	indices := []int{preferredIndex}
	maxIndex := 0
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ttc", ".otc":
		maxIndex = 15
	}
	for i := 0; i <= maxIndex; i++ {
		if i != preferredIndex {
			indices = append(indices, i)
		}
	}
	var failures []string
	for _, index := range indices {
		family := canvas.NewFontFamily("ztd-cjk")
		if err := family.LoadFontCollection(path, index, canvas.FontRegular); err != nil {
			failures = append(failures, fmt.Sprintf("字体面 %d: %v", index, err))
			continue
		}
		family.SetFeatures(safeFontFeatures)
		if !coversCJK(family) {
			failures = append(failures, fmt.Sprintf("字体面 %d: 不覆盖版式所需的中文字形", index))
			continue
		}
		if err := checkPDFEmbeddable(path, family); err != nil {
			failures = append(failures, fmt.Sprintf("字体面 %d: %v", index, err))
			continue
		}
		face := family.Face(12)
		return family, FontSpec{Path: path, Index: index, Name: face.Font.Name()}, nil
	}
	return nil, FontSpec{}, fmt.Errorf("字体 %s: %s", path, summarizeFailures(failures))
}

// maxReportedFailures 限制错误汇总里列出的候选失败条目数：TTC 最多有 16 个
// 字体面，逐个列出会淹没真正有用的原因；超出的折叠为「另有 N 项」。
const maxReportedFailures = 8

// summarizeFailures 汇总候选失败原因：按出现顺序去重（同一原因只列一次），
// 超过上限时折叠剩余条目，保证错误信息完整且可读。
func summarizeFailures(failures []string) string {
	if len(failures) == 0 {
		return "无可用字体面"
	}
	seen := make(map[string]bool, len(failures))
	uniq := make([]string, 0, len(failures))
	for _, failure := range failures {
		if seen[failure] {
			continue
		}
		seen[failure] = true
		uniq = append(uniq, failure)
	}
	if maxReportedFailures < len(uniq) {
		hidden := len(uniq) - maxReportedFailures
		uniq = append(uniq[:maxReportedFailures], fmt.Sprintf("另有 %d 项失败原因未列出", hidden))
	}
	return strings.Join(uniq, "；")
}

// checkPDFEmbeddable 在渲染前排除 tdewolff/canvas PDF 子集化无法处理的
// 轮廓格式，返回可直接展示的中文错误；不在这里拦下的话，RenderPDF 会在
// 子集化阶段 panic（如 "font subsetting failed: only single-font CFFs are supported"）：
//   - CFF-in-TTC：集合字体共用一张多字体 CFF 表，子集化固定失败；
//   - CFF2：子集化明确不支持。
func checkPDFEmbeddable(path string, family *canvas.FontFamily) error {
	face := family.Face(12)
	if face == nil || face.Font == nil || face.Font.SFNT == nil {
		return nil
	}
	sfnt := face.Font.SFNT
	if !sfnt.IsCFF {
		return nil
	}
	if _, ok := sfnt.Tables["CFF2"]; ok {
		return fmt.Errorf("CFF2 轮廓字体不受 PDF 子集化支持，请改用 TrueType 字体（如 uming.ttc / wqy-microhei.ttc）")
	}
	if isFontCollection(path) {
		return fmt.Errorf("CFF 轮廓的集合字体（CFF-in-TTC）不受 PDF 子集化支持（会崩溃），请改用 TrueType 轮廓字体（如 uming.ttc / wqy-microhei.ttc）")
	}
	return nil
}

// isFontCollection 报告文件是否以 TrueType/OpenType 集合（"ttcf" 魔数）封装。
func isFontCollection(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return false
	}
	return string(magic[:]) == "ttcf"
}

func coversCJK(family *canvas.FontFamily) bool {
	face := family.Face(12)
	if face == nil || face.Font == nil {
		return false
	}
	for _, r := range cjkProbe {
		if isSpace(r) {
			continue
		}
		if face.Font.SFNT.GlyphIndex(r) == 0 {
			return false
		}
	}
	return true
}

// latinFontCandidates 返回当前平台的拉丁无衬线字体候选（白底黑框样式的
// 英文标签用）；全部不可用时回退主中文字体（中文字库通常自带拉丁字形）。
func latinFontCandidates() []string {
	return latinFontCandidatesFor(runtime.GOOS, os.Getenv("WINDIR"))
}

// latinFontCandidatesFor 返回指定平台的拉丁字体候选（参数化只为单测断言，
// 与 systemFontCandidatesFor 同一约定）。
func latinFontCandidatesFor(goos, windowsDir string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/System/Library/Fonts/Helvetica.ttc",
			"/System/Library/Fonts/Supplemental/Arial.ttf",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/System/Library/Fonts/Supplemental/Verdana.ttf",
		}
	case "windows":
		if windowsDir == "" {
			windowsDir = `C:\Windows`
		}
		fonts := filepath.Join(windowsDir, "Fonts")
		return []string{
			filepath.Join(fonts, "arial.ttf"),
			filepath.Join(fonts, "segoeui.ttf"),
		}
	default:
		return []string{
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
		}
	}
}

// LoadLatinFamily 解析英文标签用的拉丁字体族：按平台候选逐个尝试，
// 全部不可用时返回 nil（调用方回退中文字体族）。
func LoadLatinFamily() *canvas.FontFamily {
	for _, path := range latinFontCandidates() {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		family := canvas.NewFontFamily("ztd-latin")
		if err := family.LoadFontCollection(path, 0, canvas.FontRegular); err != nil {
			continue
		}
		family.SetFeatures(safeFontFeatures)
		// 与主字体同一道渲染前检查：CFF-in-TTC 等轮廓进 PDF 会 panic。
		if err := checkPDFEmbeddable(path, family); err != nil {
			continue
		}
		if coversLatin(family.Face(12)) {
			return family
		}
	}
	return nil
}

// coversLatin 报告字体面是否覆盖英文标签所需的字母与数字。
func coversLatin(face *canvas.FontFace) bool {
	if face == nil || face.Font == nil {
		return false
	}
	for _, r := range latinProbe {
		if isSpace(r) {
			continue
		}
		if face.Font.SFNT.GlyphIndex(r) == 0 {
			return false
		}
	}
	return true
}

// latin 返回英文标签绘制用的字体族：优先系统拉丁无衬线字体（延迟解析，
// 绿印样式不承担这项开销），解析失败时回退主中文字体族。
func (g *Generator) latin() *canvas.FontFamily {
	g.latinOnce.Do(func() { g.latinFamily = LoadLatinFamily() })
	if g.latinFamily != nil {
		return g.latinFamily
	}
	return g.family
}

// MissingGlyphs returns runes in s that the face cannot render.
func MissingGlyphs(face *canvas.FontFace, s string) []rune {
	missing := []rune{}
	seen := map[rune]bool{}
	for _, r := range s {
		if isSpace(r) || seen[r] {
			continue
		}
		seen[r] = true
		if face.Font.SFNT.GlyphIndex(r) == 0 {
			missing = append(missing, r)
		}
	}
	return missing
}

// isSpace 把全角空格（U+3000）等也视为空白，不算缺字。
func isSpace(r rune) bool {
	return r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == '\u3000'
}
