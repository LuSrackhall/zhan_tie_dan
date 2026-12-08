package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stubOpen 把「打开文件」替换为运行测试二进制自身的空用例（退出码 0，
// 不产生副作用），并记录被打开的路径。
func stubOpen(t *testing.T) *string {
	t.Helper()
	orig := openCmd
	var opened string
	openCmd = func(path string) *exec.Cmd {
		opened = path
		return exec.Command(os.Args[0], "-test.run=^$")
	}
	t.Cleanup(func() { openCmd = orig })
	return &opened
}

func TestPrintPDFWritesTempFileAndOpens(t *testing.T) {
	opened := stubOpen(t)
	pdf := []byte("%PDF-1.7 test")

	path, err := (&Actions{}).PrintPDF("PS-20261204-0001.pdf", pdf)
	if err != nil {
		t.Fatalf("PrintPDF: %v", err)
	}
	if *opened != path {
		t.Fatalf("opened = %q, want %q", *opened, path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read printed pdf: %v", err)
	}
	if string(got) != string(pdf) {
		t.Fatalf("printed bytes = %q, want %q", got, pdf)
	}
	if base := filepath.Base(path); base != "PS-20261204-0001.pdf" {
		t.Fatalf("base = %q", base)
	}
	// 清理本次创建的临时目录，避免测试残留。
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(path)) })
}

func TestPrintPDFSanitizesFilename(t *testing.T) {
	opened := stubOpen(t)

	path, err := (&Actions{}).PrintPDF("../../evil", []byte("%PDF-1.7"))
	if err != nil {
		t.Fatalf("PrintPDF: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(path)) })
	if base := filepath.Base(path); base != "evil.pdf" {
		t.Fatalf("base = %q, want evil.pdf", base)
	}
	if !strings.HasPrefix(path, os.TempDir()) {
		t.Fatalf("path %q escapes temp dir %q", path, os.TempDir())
	}
	if *opened != path {
		t.Fatalf("opened = %q, want %q", *opened, path)
	}
}

func TestPrintPDFOpenFailure(t *testing.T) {
	orig := openCmd
	openCmd = func(path string) *exec.Cmd {
		return exec.Command("/nonexistent-open-command-xyz", path)
	}
	t.Cleanup(func() { openCmd = orig })

	path, err := (&Actions{}).PrintPDF("PS-20261204-0002.pdf", []byte("%PDF-1.7"))
	if err == nil {
		t.Fatal("PrintPDF: want error when opener missing")
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(path)) })
	if path == "" {
		t.Fatal("PrintPDF should still report the temp file path on open failure")
	}
}

func TestSavePDFUnavailableWithoutApp(t *testing.T) {
	// 测试进程里没有 Wails 应用实例，等价于 headless 环境。
	if (&Actions{}).CanSave() {
		t.Fatal("CanSave = true without Wails app")
	}
	path, saved, err := (&Actions{}).SavePDF("PS-20261204-0003.pdf", []byte("%PDF-1.7"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if saved || path != "" {
		t.Fatalf("saved = %v, path = %q, want false/empty", saved, path)
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"PS-20261204-0001.pdf": "PS-20261204-0001.pdf",
		"PS-20261204-0001.PDF": "PS-20261204-0001.PDF",
		"../../etc/passwd":     "passwd.pdf",
		"":                     "slip.pdf",
		"..":                   "slip.pdf",
		"  spaced  ":           "spaced.pdf",
	}
	for in, want := range cases {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

// agePath 把 path 的修改时间设为 now-age，模拟指定天龄的临时文件。
func agePath(t *testing.T, path string, now time.Time, age time.Duration) {
	t.Helper()
	mt := now.Add(-age)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatalf("Chtimes(%s): %v", path, err)
	}
}

// TestCleanupStalePrintTemps 覆盖启动清理：只删除本应用前缀且超过 7 天的
// 条目；新条目与无关条目必须保留。目录与时钟均注入，不触碰真实临时目录。
func TestCleanupStalePrintTemps(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	oldSlipDir := filepath.Join(dir, printTempPrefix+"old")
	if err := os.MkdirAll(oldSlipDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldPDF := filepath.Join(oldSlipDir, "PS-20261120-0001.pdf")
	if err := os.WriteFile(oldPDF, []byte("%PDF-1.7 old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 文件与目录都老化，避免目录的 modtime 因子项删除而变化。
	agePath(t, oldPDF, now, 8*24*time.Hour)
	agePath(t, oldSlipDir, now, 8*24*time.Hour)

	freshDir := filepath.Join(dir, printTempPrefix+"fresh")
	if err := os.MkdirAll(freshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	agePath(t, freshDir, now, time.Hour)

	unrelatedDir := filepath.Join(dir, "other-app-keep")
	if err := os.MkdirAll(unrelatedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	agePath(t, unrelatedDir, now, 30*24*time.Hour)

	removed, err := CleanupStalePrintTemps(dir, now, PrintTempMaxAge)
	if err != nil {
		t.Fatalf("CleanupStalePrintTemps: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(oldSlipDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("旧打印目录应被删除，stat err = %v", err)
	}
	for _, keep := range []string{freshDir, unrelatedDir} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("%s 不应被删除：%v", keep, err)
		}
	}
}

// TestCleanupStalePrintTempsBoundary 边界：恰好 7 天的条目保留（<= maxAge），
// 略超 7 天的删除。
func TestCleanupStalePrintTempsBoundary(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	exact := filepath.Join(dir, printTempPrefix+"exact")
	justOver := filepath.Join(dir, printTempPrefix+"over")
	for _, p := range []string{exact, justOver} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	agePath(t, exact, now, PrintTempMaxAge)
	agePath(t, justOver, now, PrintTempMaxAge+time.Minute)

	removed, err := CleanupStalePrintTemps(dir, now, PrintTempMaxAge)
	if err != nil {
		t.Fatalf("CleanupStalePrintTemps: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(exact); err != nil {
		t.Fatalf("恰好 7 天的条目应保留：%v", err)
	}
	if _, err := os.Stat(justOver); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("超过 7 天的条目应删除，stat err = %v", err)
	}
}

// TestCleanupRunTempFiles 覆盖正常退出清理：删除本次运行 PrintPDF 创建的
// 目录，重复调用无副作用。
func TestCleanupRunTempFiles(t *testing.T) {
	stubOpen(t)
	a := &Actions{}

	first, err := a.PrintPDF("PS-20261204-0011.pdf", []byte("%PDF-1.7"))
	if err != nil {
		t.Fatalf("PrintPDF: %v", err)
	}
	second, err := a.PrintPDF("PS-20261204-0012.pdf", []byte("%PDF-1.7"))
	if err != nil {
		t.Fatalf("PrintPDF: %v", err)
	}
	dirs := map[string]bool{filepath.Dir(first): true, filepath.Dir(second): true}
	if len(dirs) != 2 {
		t.Fatalf("两次打印应各自创建临时目录，got %v", dirs)
	}

	removed, err := a.CleanupRunTempFiles()
	if err != nil {
		t.Fatalf("CleanupRunTempFiles: %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	for dir := range dirs {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("本次运行的临时目录 %s 应被删除，stat err = %v", dir, err)
		}
	}

	// 再次清理：没有新目录，删除数为 0，且不应报错。
	removed, err = a.CleanupRunTempFiles()
	if err != nil || removed != 0 {
		t.Fatalf("二次清理 removed = %d, err = %v, want 0/nil", removed, err)
	}
}

func TestSaveBackupUnavailableWithoutApp(t *testing.T) {
	saved, err := (&Actions{}).SaveBackup("zhan-tie-dan-backup.zip", []byte("zip"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if saved {
		t.Fatal("saved = true without Wails app")
	}
}

func TestPickDirectoryUnavailableWithoutApp(t *testing.T) {
	path, ok, err := (&Actions{}).PickDirectory("选择数据目录")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if ok || path != "" {
		t.Fatalf("path = %q, ok = %v, want empty/false", path, ok)
	}
}

func TestPickImportFileUnavailableWithoutApp(t *testing.T) {
	path, ok, err := (&Actions{}).PickImportFile()
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if ok || path != "" {
		t.Fatalf("path = %q, ok = %v, want empty/false", path, ok)
	}
}

func TestSanitizeZipFilename(t *testing.T) {
	cases := map[string]string{
		"":                   "zhan-tie-dan-backup.zip",
		"../../evil":         "evil.zip",
		"backup":             "backup.zip",
		"备份.ZIP":             "备份.ZIP",
		"dir/sub/backup.zip": "backup.zip",
	}
	for input, want := range cases {
		if got := sanitizeZipFilename(input); got != want {
			t.Fatalf("sanitizeZipFilename(%q) = %q, want %q", input, got, want)
		}
	}
}
