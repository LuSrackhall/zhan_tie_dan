package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
)

// printStyleJSON 是打印样式设置的 API 表示。
type printStyleJSON struct {
	Style string `json:"style"`
}

// handleGetPrintStyle 返回当前打印样式（管理类接口：仅本机可访问）。
func (s *Server) handleGetPrintStyle(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, printStyleJSON{Style: s.settings.PrintStyle()})
}

// handleSetPrintStyle 保存打印样式到 config.json，保存后新的打印/预览请求
// 立即按新样式渲染（管理类接口：仅本机可访问）。
func (s *Server) handleSetPrintStyle(w http.ResponseWriter, r *http.Request) {
	if !requireJSONContent(w, r) {
		return
	}
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)

	var req printStyleJSON
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "请求体过大")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
		return
	}
	if !config.ValidPrintStyle(req.Style) {
		writeError(w, http.StatusBadRequest, "invalid_style",
			"打印样式必须是 green-a4 或 classic-a4")
		return
	}
	if err := s.settings.SetPrintStyle(req.Style); err != nil {
		s.logger.Error("保存打印样式失败", "error", err)
		writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存打印样式失败")
		return
	}
	writeJSON(w, http.StatusOK, printStyleJSON{Style: req.Style})
}

// printStyle 把当前设置映射为 pdfgen 的样式值。配置加载与设置接口都已
// 校验取值，这里的兜底只覆盖手工构造 Config 的测试场景。
func (s *Server) printStyle() pdfgen.Style {
	if s.settings.PrintStyle() == config.PrintStyleClassic {
		return pdfgen.StyleClassicA4
	}
	return pdfgen.StyleGreenA4
}
