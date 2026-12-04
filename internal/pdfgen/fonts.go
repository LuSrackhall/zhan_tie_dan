package pdfgen

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/tdewolff/canvas"
)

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
func LoadFont(opts Options) (*canvas.FontFamily, FontSpec, error) {
	if opts.FontPath == "" {
		opts.FontPath = os.Getenv(fontEnvVar)
	}
	if opts.FontPath != "" {
		family, spec, err := loadCandidate(opts.FontPath, opts.FontIndex)
		if err != nil {
			return nil, FontSpec{}, fmt.Errorf("load configured font %s: %w", opts.FontPath, err)
		}
		return family, spec, nil
	}
	for _, path := range discoverDataFonts(opts.DataFontsDir) {
		if family, spec, err := loadCandidate(path, 0); err == nil {
			return family, spec, nil
		}
	}
	var tried []string
	for _, path := range systemFontCandidates() {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		tried = append(tried, path)
		if family, spec, err := loadCandidate(path, 0); err == nil {
			return family, spec, nil
		}
	}
	return nil, FontSpec{}, fmt.Errorf(
		"no CJK-capable font found; install a Chinese font or set pdf.font_path / %s (tried: %s)",
		fontEnvVar, strings.Join(tried, ", "))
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

// systemFontCandidates 返回各平台的中文字体候选，宋体风格优先：
// macOS Songti、Windows SimSun、Linux 思源宋体，其后是黑体类与通用回落字体。
func systemFontCandidates() []string {
	switch runtime.GOOS {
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
		windowsDir := os.Getenv("WINDIR")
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
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		}
	}
}

func loadCandidate(path string, preferredIndex int) (*canvas.FontFamily, FontSpec, error) {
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
	var lastErr error
	for _, index := range indices {
		family := canvas.NewFontFamily("ztd-cjk")
		if err := family.LoadFontCollection(path, index, canvas.FontRegular); err != nil {
			lastErr = err
			continue
		}
		family.SetFeatures(safeFontFeatures)
		if !coversCJK(family) {
			lastErr = fmt.Errorf("font face %d does not cover Chinese glyphs", index)
			continue
		}
		face := family.Face(12)
		return family, FontSpec{Path: path, Index: index, Name: face.Font.Name()}, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no usable font face")
	}
	return nil, FontSpec{}, lastErr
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

// latinFontCandidates 返回各平台的拉丁无衬线字体候选（白底黑框样式的
// 英文标签用）；全部不可用时回退主中文字体（中文字库通常自带拉丁字形）。
func latinFontCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/System/Library/Fonts/Helvetica.ttc",
			"/System/Library/Fonts/Supplemental/Arial.ttf",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/System/Library/Fonts/Supplemental/Verdana.ttf",
		}
	case "windows":
		windowsDir := os.Getenv("WINDIR")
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
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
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
