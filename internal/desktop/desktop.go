// Package desktop 提供桌面窗口里的原生动作：打印（把 PDF 交给系统默认
// PDF 程序打开）与另存（Wails 保存对话框）。HTTP 层经 httpapi.DesktopActions
// 接口调用；headless 模式下没有 Wails 应用实例，另存不可用、打印仍可工作。
package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ErrUnavailable 表示当前环境没有桌面窗口（headless 或浏览器直接访问）。
var ErrUnavailable = errors.New("仅在桌面窗口内可用")

// Actions 提供桌面原生动作；零值即可使用。
type Actions struct{}

// CanSave 报告当前环境能否弹出保存对话框（需要 Wails 应用实例）。
func (Actions) CanSave() bool {
	return application.Get() != nil
}

// PrintPDF 把 PDF 写入临时目录并用系统默认程序（PDF 阅读器）打开，
// 返回临时文件路径。用户在阅读器里完成打印后临时文件由系统清理。
func (Actions) PrintPDF(filename string, data []byte) (string, error) {
	dir, err := os.MkdirTemp("", "zhan-tie-dan-print-*")
	if err != nil {
		return "", fmt.Errorf("创建打印临时目录失败：%w", err)
	}
	path := filepath.Join(dir, sanitizeFilename(filename))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", fmt.Errorf("写入打印临时文件失败：%w", err)
	}
	if err := openWithDefaultApp(path); err != nil {
		return path, fmt.Errorf("打开系统 PDF 阅读器失败：%w", err)
	}
	return path, nil
}

// SavePDF 通过 Wails 保存对话框把 PDF 写到用户选择的位置。
// saved=false 表示用户取消；没有桌面窗口时返回 ErrUnavailable。
func (Actions) SavePDF(filename string, data []byte) (path string, saved bool, err error) {
	app := application.Get()
	if app == nil {
		return "", false, ErrUnavailable
	}
	path, err = app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:                "另存粘贴单 PDF",
		Filename:             sanitizeFilename(filename),
		CanCreateDirectories: true,
		Filters:              []application.FileFilter{{DisplayName: "PDF 文档", Pattern: "*.pdf"}},
	}).PromptForSingleSelection()
	if err != nil {
		return "", false, fmt.Errorf("保存对话框失败：%w", err)
	}
	if path == "" {
		return "", false, nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".pdf") {
		path += ".pdf"
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", false, fmt.Errorf("写入 PDF 失败：%w", err)
	}
	return path, true, nil
}

// sanitizeFilename 只保留基础文件名并确保 .pdf 后缀，避免文件名被拼进
// 临时目录之外。
func sanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		return "slip.pdf"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
		name += ".pdf"
	}
	return name
}
