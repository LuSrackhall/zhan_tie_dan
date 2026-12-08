package httpapi

import (
	"net/http"
)

// DesktopActions 是桌面窗口提供的原生动作（打印、另存、数据备份与对话框）。
// headless 或浏览器直接访问时可装配 nil 或 CanSave=false 的实现，相应端点为 503。
type DesktopActions interface {
	// PrintPDF 把 PDF 交给系统默认 PDF 程序打开，返回落盘路径。
	PrintPDF(filename string, data []byte) (path string, err error)
	// SavePDF 弹出保存对话框并写入 PDF；saved=false 表示用户取消。
	SavePDF(filename string, data []byte) (path string, saved bool, err error)
	// SaveBackup 弹出保存对话框并写入数据备份 zip；saved=false 表示用户取消。
	SaveBackup(filename string, data []byte) (saved bool, err error)
	// PickDirectory 弹出目录选择对话框；ok=false 表示用户取消。
	PickDirectory(title string) (path string, ok bool, err error)
	// PickImportFile 弹出备份文件选择对话框（*.zip）；ok=false 表示用户取消。
	PickImportFile() (path string, ok bool, err error)
	// CanSave 报告保存对话框在当前环境是否可用（headless 为 false）。
	CanSave() bool
}

// handlePrintSlip 渲染粘贴单 PDF 并用系统默认 PDF 阅读器打开。
// 管理类接口：仅本机可访问（桌面窗口经 Wails 进程内资产通道）。
func (s *Server) handlePrintSlip(w http.ResponseWriter, r *http.Request) {
	if !requireJSONHeader(w, r) {
		return
	}
	if s.desktop == nil {
		writeError(w, http.StatusServiceUnavailable, "desktop_unavailable", "打印仅在桌面应用内可用")
		return
	}
	sl, pdf, ok := s.loadSlipPDF(w, r)
	if !ok {
		return
	}
	path, err := s.desktop.PrintPDF(sl.ID+".pdf", pdf)
	if err != nil {
		s.logger.Error("打开系统 PDF 阅读器失败", "id", sl.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "print_failed", "打开系统 PDF 阅读器失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opened": true, "path": path})
}

// handleSaveSlip 渲染粘贴单 PDF 并弹出系统保存对话框。
// 用户取消返回 saved=false；headless 环境返回 503。
func (s *Server) handleSaveSlip(w http.ResponseWriter, r *http.Request) {
	if !requireJSONHeader(w, r) {
		return
	}
	if s.desktop == nil || !s.desktop.CanSave() {
		writeError(w, http.StatusServiceUnavailable, "desktop_unavailable", "另存仅在桌面应用内可用")
		return
	}
	sl, pdf, ok := s.loadSlipPDF(w, r)
	if !ok {
		return
	}
	path, saved, err := s.desktop.SavePDF(sl.ID+".pdf", pdf)
	if err != nil {
		s.logger.Error("另存 PDF 失败", "id", sl.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "save_failed", "另存 PDF 失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved, "path": path})
}
