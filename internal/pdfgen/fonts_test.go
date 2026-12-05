package pdfgen

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadFirstUsableFontReturnsErrNoUsableFont 锁定哨兵错误契约：自动探测
// 穷尽全部候选时返回的错误必须可被 errors.Is 命中 ErrNoUsableFont，且用户
// 可见的中文提示与候选失败原因汇总保持不变。用损坏字体制造确定的候选失败，
// 不依赖本机是否安装中文字体。
func TestLoadFirstUsableFontReturnsErrNoUsableFont(t *testing.T) {
	corrupt := filepath.Join(t.TempDir(), "corrupt.ttf")
	if err := os.WriteFile(corrupt, []byte("not a font"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := loadFirstUsableFont([]string{corrupt}, nil)
	if err == nil {
		t.Fatal("全部候选失败时应返回错误")
	}
	if !errors.Is(err, ErrNoUsableFont) {
		t.Fatalf("自动探测穷尽应命中 ErrNoUsableFont：%v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "未找到可用的中文字体") {
		t.Errorf("错误应保留用户可见的中文提示：%s", msg)
	}
	if !strings.Contains(msg, "候选失败原因") {
		t.Errorf("错误应保留候选失败原因汇总：%s", msg)
	}
}

// TestExplicitFontPathFailureIsNotNoUsableFont 锁定负向契约：显式指定字体
// （Options.FontPath / ZTD_PDF_FONT）的失败是配置错误，不得命中
// ErrNoUsableFont——否则测试的 Skip 守卫会掩盖真实故障。
func TestExplicitFontPathFailureIsNotNoUsableFont(t *testing.T) {
	t.Setenv(fontEnvVar, "")
	missing := filepath.Join(t.TempDir(), "missing.ttf")
	_, _, err := LoadFont(Options{FontPath: missing})
	if err == nil {
		t.Fatal("显式指定的缺失字体应加载失败")
	}
	if errors.Is(err, ErrNoUsableFont) {
		t.Fatalf("显式字体路径失败不应命中 ErrNoUsableFont：%v", err)
	}
}

// TestSummarizeFailures 覆盖错误汇总的三条规则：空列表、同因去重、
// 超出上限时折叠剩余条目（TTC 最多 16 个字体面，不能全量倾泻）。
func TestSummarizeFailures(t *testing.T) {
	if got := summarizeFailures(nil); got != "无可用字体面" {
		t.Fatalf("empty failures = %q, want 无可用字体面", got)
	}

	got := summarizeFailures([]string{"原因a", "原因b", "原因a", "原因c", "原因b"})
	if want := "原因a；原因b；原因c"; got != want {
		t.Fatalf("dedupe = %q, want %q", got, want)
	}

	many := make([]string, 0, maxReportedFailures+3)
	for i := 0; i < maxReportedFailures+3; i++ {
		many = append(many, fmt.Sprintf("原因 %d", i))
	}
	got = summarizeFailures(many)
	if !strings.Contains(got, "原因 0") {
		t.Errorf("truncated summary lost first failure: %q", got)
	}
	if strings.Contains(got, fmt.Sprintf("原因 %d", maxReportedFailures)) {
		t.Errorf("summary listed item beyond limit %d: %q", maxReportedFailures, got)
	}
	if !strings.Contains(got, "另有 3 项失败原因未列出") {
		t.Errorf("summary missing hidden-count note: %q", got)
	}
}

// TestIsFontCollection 覆盖集合魔数探测："ttcf" 判真，单体字体与缺失文件判假。
func TestIsFontCollection(t *testing.T) {
	dir := t.TempDir()
	collection := filepath.Join(dir, "fake.ttc")
	if err := os.WriteFile(collection, append([]byte("ttcf"), make([]byte, 60)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isFontCollection(collection) {
		t.Error("ttcf 魔数应判为集合文件")
	}

	single := filepath.Join(dir, "fake.otf")
	if err := os.WriteFile(single, append([]byte("OTTO"), make([]byte, 60)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if isFontCollection(single) {
		t.Error("OTTO 单体字体不应判为集合文件")
	}

	if isFontCollection(filepath.Join(dir, "missing.ttc")) {
		t.Error("缺失文件不应判为集合文件")
	}
}

// TestLoadCandidateAggregatesFaceFailures 覆盖 loadCandidate 的错误聚合：
// 损坏的 .ttc 会逐个字体面失败，错误必须汇总全部原因（含第 0 个字体面），
// 而不是只报最后一个字体面的错误。
func TestLoadCandidateAggregatesFaceFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.ttc")
	if err := os.WriteFile(path, make([]byte, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := loadCandidate(path, 0)
	if err == nil {
		t.Fatal("损坏字体应加载失败")
	}
	msg := err.Error()
	if !strings.Contains(msg, path) {
		t.Errorf("错误缺少字体路径 %q：%s", path, msg)
	}
	if !strings.Contains(msg, "字体面 0") {
		t.Errorf("错误未汇总第 0 个字体面的失败原因（只报最后一个错误的回归）：%s", msg)
	}
	if !strings.Contains(msg, "另有") {
		t.Errorf("16 个字体面的失败原因应折叠为「另有 N 项」：%s", msg)
	}
	if _, err := New(Options{FontPath: path}); err == nil {
		t.Fatal("New 对损坏字体应返回错误")
	}
}

// TestLoadCandidateRejectsCFFInTTC 覆盖 CFF-in-TTC 的渲染前拦截：
// Noto CJK 等 CFF 轮廓的集合字体在 tdewolff/canvas PDF 子集化时会 panic，
// loadCandidate 必须把它当作候选失败返回清晰的中文错误。
// 本机没有此类字体（macOS 常见环境）时跳过；可用 ZTD_TEST_CFF_TTC 指定。
func TestLoadCandidateRejectsCFFInTTC(t *testing.T) {
	candidates := []string{
		os.Getenv("ZTD_TEST_CFF_TTC"),
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc",
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/noto-cjk/NotoSerifCJK-Regular.ttc",
	}
	var fontPath string
	for _, path := range candidates {
		if path != "" {
			if _, err := os.Stat(path); err == nil {
				fontPath = path
				break
			}
		}
	}
	if fontPath == "" {
		t.Skip("本机无 CFF-in-TTC 字体（可设置 ZTD_TEST_CFF_TTC 指定），跳过")
	}

	_, _, err := loadCandidate(fontPath, 0)
	if err == nil {
		t.Fatalf("CFF-in-TTC 字体应被拒绝：%s", fontPath)
	}
	if !strings.Contains(err.Error(), "CFF-in-TTC") {
		t.Fatalf("错误应说明 CFF-in-TTC 不受支持（而非只报最后一个字面错误）：%v", err)
	}

	// RenderPDF 前（New 阶段）就返回中文错误，渲染阶段不再 panic。
	_, err = New(Options{FontPath: fontPath})
	if err == nil {
		t.Fatalf("New 应拒绝 CFF-in-TTC 字体：%s", fontPath)
	}
	if !strings.Contains(err.Error(), "CFF-in-TTC") {
		t.Fatalf("New 的错误应说明 CFF-in-TTC：%v", err)
	}
}

// TestSystemFontCandidateLists 锁定各平台候选清单的关键事实：Linux 补充
// uming/microhei 常见路径、移除永远加载失败的 wqy-zenhei 死候选；
// Windows 以 WINDIR 定位 SimSun；macOS 保持宋体优先。
func TestSystemFontCandidateLists(t *testing.T) {
	linux := systemFontCandidatesFor("linux", "")
	hasSuffix := func(list []string, suffix string) bool {
		for _, path := range list {
			if strings.HasSuffix(path, suffix) {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"uming.ttc", "wqy-microhei.ttc"} {
		if !hasSuffix(linux, want) {
			t.Errorf("Linux 候选缺少常见路径 *%s：%v", want, linux)
		}
	}
	for _, path := range linux {
		if strings.Contains(path, "wqy-zenhei") {
			t.Errorf("Linux 候选不应包含 wqy-zenhei（cmap 格式 2 无法解析的死候选）：%s", path)
		}
	}
	if !hasSuffix(systemFontCandidatesFor("darwin", ""), "Songti.ttc") {
		t.Error("macOS 候选应包含 Songti.ttc（宋体优先）")
	}
	win := systemFontCandidatesFor("windows", `D:\WinDir`)
	if len(win) == 0 || !strings.HasSuffix(win[0], "simsun.ttc") {
		t.Errorf("Windows 候选首位应为 SimSun：%v", win)
	}
	if want := filepath.Join(`D:\WinDir`, "Fonts", "simsun.ttc"); win[0] != want {
		t.Errorf("Windows 候选应跟随 WINDIR：got %q, want %q", win[0], want)
	}

	linuxLatin := latinFontCandidatesFor("linux", "")
	if !hasSuffix(linuxLatin, "wqy-microhei.ttc") {
		t.Errorf("Linux 拉丁候选应包含 wqy-microhei.ttc：%v", linuxLatin)
	}
	for _, path := range linuxLatin {
		if strings.Contains(path, "wqy-zenhei") {
			t.Errorf("Linux 拉丁候选不应包含 wqy-zenhei：%s", path)
		}
	}
}
