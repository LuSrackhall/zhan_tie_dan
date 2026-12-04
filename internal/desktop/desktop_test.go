package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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

	path, err := Actions{}.PrintPDF("PS-20261204-0001.pdf", pdf)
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

	path, err := Actions{}.PrintPDF("../../evil", []byte("%PDF-1.7"))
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

	path, err := Actions{}.PrintPDF("PS-20261204-0002.pdf", []byte("%PDF-1.7"))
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
	if (Actions{}).CanSave() {
		t.Fatal("CanSave = true without Wails app")
	}
	path, saved, err := Actions{}.SavePDF("PS-20261204-0003.pdf", []byte("%PDF-1.7"))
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
