// Package desktop 提供桌面窗口里的原生动作：打印（把 PDF 交给系统默认
// PDF 程序打开）与另存（Wails 保存对话框）。HTTP 层经 httpapi.DesktopActions
// 接口调用；headless 模式下没有 Wails 应用实例，另存不可用、打印仍可工作。
//
// 打印产生的临时 PDF 不长期驻留系统临时目录：正常退出时删除本次运行创建
// 的文件（CleanupRunTempFiles），进程崩溃残留由下次启动的
// CleanupStalePrintTemps 按天龄兜底清理。
package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ErrUnavailable 表示当前环境没有桌面窗口（headless 或浏览器直接访问）。
var ErrUnavailable = errors.New("仅在桌面窗口内可用")

// PrintTempMaxAge 是启动清理的保留上限：超过该天龄（且匹配本应用前缀）
// 的打印临时文件视为崩溃残留并删除。
const PrintTempMaxAge = 7 * 24 * time.Hour

// printTempPrefix 是打印临时目录的命名前缀，用于识别本应用的临时文件。
const printTempPrefix = "zhan-tie-dan-print-"

// Actions 提供桌面原生动作；零值即可使用。它记录本次运行创建的打印临时
// 目录，供正常退出时统一清理。
type Actions struct {
	mu    sync.Mutex
	temps map[string]struct{}
}

// CanSave 报告当前环境能否弹出保存对话框（需要 Wails 应用实例）。
func (*Actions) CanSave() bool {
	return application.Get() != nil
}

// PrintPDF 把 PDF 写入临时目录并用系统默认程序（PDF 阅读器）打开，
// 返回临时文件路径。本次运行产生的临时目录在退出时由
// CleanupRunTempFiles 删除；异常退出的残留由下次启动清理。
func (a *Actions) PrintPDF(filename string, data []byte) (string, error) {
	dir, err := os.MkdirTemp("", printTempPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("创建打印临时目录失败：%w", err)
	}
	a.trackTempDir(dir)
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
func (*Actions) SavePDF(filename string, data []byte) (path string, saved bool, err error) {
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

// SaveBackup 通过 Wails 保存对话框把数据备份 zip 写到用户选择的位置。
// saved=false 表示用户取消；没有桌面窗口时返回 ErrUnavailable。
func (*Actions) SaveBackup(filename string, data []byte) (saved bool, err error) {
	app := application.Get()
	if app == nil {
		return false, ErrUnavailable
	}
	path, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:                "保存数据备份",
		Filename:             sanitizeZipFilename(filename),
		CanCreateDirectories: true,
		Filters:              []application.FileFilter{{DisplayName: "ZIP 备份", Pattern: "*.zip"}},
	}).PromptForSingleSelection()
	if err != nil {
		return false, fmt.Errorf("保存对话框失败：%w", err)
	}
	if path == "" {
		return false, nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".zip") {
		path += ".zip"
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return false, fmt.Errorf("写入备份文件失败：%w", err)
	}
	return true, nil
}

// PickDirectory 通过 Wails 目录选择对话框选择数据目录。
// ok=false 表示用户取消；没有桌面窗口时返回 ErrUnavailable。
func (*Actions) PickDirectory(title string) (path string, ok bool, err error) {
	app := application.Get()
	if app == nil {
		return "", false, ErrUnavailable
	}
	path, err = app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                title,
		CanChooseDirectories: true,
		CanChooseFiles:       false,
		CanCreateDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", false, fmt.Errorf("目录选择对话框失败：%w", err)
	}
	if path == "" {
		return "", false, nil
	}
	return path, true, nil
}

// PickImportFile 通过 Wails 文件选择对话框选择备份 zip。
// ok=false 表示用户取消；没有桌面窗口时返回 ErrUnavailable。
func (*Actions) PickImportFile() (path string, ok bool, err error) {
	app := application.Get()
	if app == nil {
		return "", false, ErrUnavailable
	}
	path, err = app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          "选择备份文件",
		CanChooseFiles: true,
		Filters:        []application.FileFilter{{DisplayName: "ZIP 备份", Pattern: "*.zip"}},
	}).PromptForSingleSelection()
	if err != nil {
		return "", false, fmt.Errorf("文件选择对话框失败：%w", err)
	}
	if path == "" {
		return "", false, nil
	}
	return path, true, nil
}

// sanitizeZipFilename 只保留基础文件名并确保 .zip 后缀。
func sanitizeZipFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		return "zhan-tie-dan-backup.zip"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		name += ".zip"
	}
	return name
}

// trackTempDir 记录本次运行创建的打印临时目录。
func (a *Actions) trackTempDir(dir string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.temps == nil {
		a.temps = make(map[string]struct{})
	}
	a.temps[dir] = struct{}{}
}

// CleanupRunTempFiles 删除本次运行 PrintPDF 创建的全部打印临时目录，
// 返回删除的目录数。供正常退出时调用；单个目录删除失败（例如 Windows
// 上文件仍被 PDF 阅读器占用）不影响其余目录，残留由下次启动的
// CleanupStalePrintTemps 兜底。
func (a *Actions) CleanupRunTempFiles() (int, error) {
	a.mu.Lock()
	dirs := make([]string, 0, len(a.temps))
	for dir := range a.temps {
		dirs = append(dirs, dir)
	}
	a.temps = nil
	a.mu.Unlock()

	removed := 0
	var errs []error
	for _, dir := range dirs {
		if err := os.RemoveAll(dir); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

// CleanupStalePrintTemps 删除 dir 下修改时间早于 now-maxAge 的本应用打印
// 临时文件/目录（按 printTempPrefix 识别），返回删除数量。单个条目删除
// 失败不阻断其余条目，错误合并返回。dir 与 now 由调用方注入，便于测试。
func CleanupStalePrintTemps(dir string, now time.Time, maxAge time.Duration) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("读取临时目录 %s：%w", dir, err)
	}
	removed := 0
	var errs []error
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), printTempPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if now.Sub(info.ModTime()) <= maxAge {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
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
