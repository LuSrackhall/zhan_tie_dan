package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// templateJSON 是一个模板的 API 表示：ID、显示名、字段定义（标签已应用覆盖）
// 与当前生效/默认的四边边距（mm）。
type templateJSON struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Fields         []fieldJSON      `json:"fields"`
	Margins        template.Margins `json:"margins"`
	DefaultMargins template.Margins `json:"default_margins"`
}

// marginLimitJSON 是一个版式的边距范围与版心最小尺寸（mm）。
type marginLimitJSON struct {
	Min           template.Margins `json:"min"`
	Max           template.Margins `json:"max"`
	MinFormWidth  float64          `json:"min_form_width"`
	MinFormHeight float64          `json:"min_form_height"`
}

// templateSettingJSON 是 GET /api/settings/template 的响应体：
// 当前模板、预印颜色 + 全部内置模板及字段 + 摘要长度上下限 + 姓名类字段长度上限。
// 上下限取自服务端 slip.SummaryMinRunes / slip.SummaryMaxRunes，姓名上限取自
// slip.NameMaxRunes，桌面端表单据此校验与计数，前端不自带常量。
// margin_limits 按版式（simple / standard）下发边距范围，前端据此预校验。
type templateSettingJSON struct {
	Template        string         `json:"template"`
	Color           string         `json:"color"`
	Templates       []templateJSON `json:"templates"`
	SummaryMinRunes int            `json:"summary_min_runes"`
	SummaryMaxRunes int            `json:"summary_max_runes"`
	// NameMaxRunes 是姓名类字段（经办人、证明人等模板专有字段）的字符数上限：
	// 按码点计、空白也算字（首尾空白不计）。
	NameMaxRunes int                        `json:"name_max_runes"`
	MarginLimits map[string]marginLimitJSON `json:"margin_limits"`
}

// currentTemplateJSON 是 GET /api/template/current 的响应体：
// 当前模板 ID、名称、预印颜色、摘要长度上下限、姓名类字段长度上限与字段定义
// （含标签），手机端据此渲染表单。上下限与姓名上限的含义与
// GET /api/settings/template 相同，两端共用同一份服务端定义。
type currentTemplateJSON struct {
	TemplateID      string `json:"template_id"`
	TemplateName    string `json:"template_name"`
	Color           string `json:"color"`
	SummaryMinRunes int    `json:"summary_min_runes"`
	SummaryMaxRunes int    `json:"summary_max_runes"`
	// NameMaxRunes 是姓名类字段（经办人、证明人等模板专有字段）的字符数上限：
	// 按码点计、空白也算字（首尾空白不计）。
	NameMaxRunes int         `json:"name_max_runes"`
	Fields       []fieldJSON `json:"fields"`
}

// setTemplateRequest 是 PUT /api/settings/template 的请求体。
type setTemplateRequest struct {
	Template string `json:"template"`
}

// setPrintColorRequest 是 PUT /api/settings/print-color 的请求体。
type setPrintColorRequest struct {
	Color string `json:"color"`
}

// setTemplateLabelsRequest 是 PUT /api/settings/template-labels 的请求体：
// labels 整体替换该模板的覆盖表（空对象表示清除全部覆盖）。
type setTemplateLabelsRequest struct {
	Template string            `json:"template"`
	Labels   map[string]string `json:"labels"`
}

// setTemplateMarginsRequest 是 PUT /api/settings/template-margins 的请求体。
type setTemplateMarginsRequest struct {
	Template string           `json:"template"`
	Margins  template.Margins `json:"margins"`
}

// validTemplatesText 列举全部内置模板 ID，供错误文案使用。
func validTemplatesText() string {
	ids := make([]string, 0, len(template.All()))
	for _, tmpl := range template.All() {
		ids = append(ids, tmpl.ID)
	}
	return strings.Join(ids, " / ")
}

// templateJSONFor 把一个内置模板转成 API 表示：字段应用标签覆盖，边距取
// 当前生效值与默认值。
func (s *Server) templateJSONFor(tmpl template.Template) templateJSON {
	return templateJSON{
		ID:             tmpl.ID,
		Name:           tmpl.Name,
		Fields:         fieldsJSON(tmpl, s.settings.Labels(tmpl.ID)),
		Margins:        s.settings.Margins(tmpl.ID),
		DefaultMargins: template.DefaultMargins(tmpl.ID),
	}
}

// templatesJSON 把全部内置模板转成 API 表示，标签应用各自的覆盖。
func (s *Server) templatesJSON() []templateJSON {
	all := template.All()
	out := make([]templateJSON, 0, len(all))
	for _, tmpl := range all {
		out = append(out, s.templateJSONFor(tmpl))
	}
	return out
}

// marginLimitsJSON 按版式（simple / standard）组装边距范围。
func marginLimitsJSON() map[string]marginLimitJSON {
	limit := func(id string) marginLimitJSON {
		lim := template.LimitsFor(id)
		return marginLimitJSON{
			Min:           lim.Min,
			Max:           lim.Max,
			MinFormWidth:  lim.MinFormWidth,
			MinFormHeight: lim.MinFormHeight,
		}
	}
	return map[string]marginLimitJSON{
		template.LayoutSimple:   limit(template.SimpleA4HW),
		template.LayoutStandard: limit(template.StandardA4HW),
	}
}

// currentTemplateSetting 组装 GET /api/settings/template 的完整响应。
func (s *Server) currentTemplateSetting() templateSettingJSON {
	return templateSettingJSON{
		Template:        s.settings.Template(),
		Color:           s.settings.Color(),
		Templates:       s.templatesJSON(),
		SummaryMinRunes: slip.SummaryMinRunes,
		SummaryMaxRunes: slip.SummaryMaxRunes,
		NameMaxRunes:    slip.NameMaxRunes,
		MarginLimits:    marginLimitsJSON(),
	}
}

// handleGetTemplateSetting 返回当前模板、预印颜色与全部内置模板及字段。
// 管理类接口：仅本机可访问。
func (s *Server) handleGetTemplateSetting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.currentTemplateSetting())
}

// handleSetTemplateSetting 保存当前模板到 config.json：只影响之后新建的
// 粘贴单，已建的单子永远按它自己的模板渲染。管理类接口：仅本机可访问。
func (s *Server) handleSetTemplateSetting(w http.ResponseWriter, r *http.Request) {
	var req setTemplateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !template.Valid(req.Template) {
		writeError(w, http.StatusBadRequest, "invalid_template", "模板必须是 "+validTemplatesText())
		return
	}
	if err := s.settings.SetTemplate(req.Template); err != nil {
		s.logger.Error("保存当前模板失败", "error", err)
		writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存当前模板失败")
		return
	}
	writeJSON(w, http.StatusOK, s.currentTemplateSetting())
}

// handleSetPrintColor 保存预印颜色到 config.json；成功返回与
// GET /api/settings/template 相同的完整设置 JSON。管理类接口：仅本机可访问。
func (s *Server) handleSetPrintColor(w http.ResponseWriter, r *http.Request) {
	var req setPrintColorRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	normalized, err := config.ParseColor(req.Color)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_color", err.Error())
		return
	}
	if err := s.settings.SetColor(normalized); err != nil {
		s.logger.Error("保存预印颜色失败", "error", err)
		writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存预印颜色失败")
		return
	}
	// 生成器在启动时固定墨色，这里同步更新，让之后的渲染立即使用新色。
	if err := s.pdf.SetInk(normalized); err != nil {
		s.logger.Error("更新预印墨色失败", "error", err)
		writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存预印颜色失败")
		return
	}
	writeJSON(w, http.StatusOK, s.currentTemplateSetting())
}

// handleSetTemplateLabels 整体替换某模板的标签覆盖表。
// 管理类接口：仅本机可访问。
func (s *Server) handleSetTemplateLabels(w http.ResponseWriter, r *http.Request) {
	var req setTemplateLabelsRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !template.Valid(req.Template) {
		writeError(w, http.StatusBadRequest, "invalid_template", "模板必须是 "+validTemplatesText())
		return
	}
	if req.Labels == nil {
		req.Labels = map[string]string{}
	}
	if err := s.settings.SetLabels(req.Template, req.Labels); err != nil {
		switch {
		case errors.Is(err, config.ErrUnknownLabelField):
			writeError(w, http.StatusBadRequest, "unknown_field", err.Error())
		case errors.Is(err, config.ErrInvalidLabel):
			writeError(w, http.StatusBadRequest, "invalid_label", err.Error())
		default:
			s.logger.Error("保存标签覆盖失败", "template", req.Template, "error", err)
			writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存标签覆盖失败")
		}
		return
	}
	tmpl, _ := template.Get(req.Template)
	writeJSON(w, http.StatusOK, s.templateJSONFor(tmpl))
}

// handleSetTemplateMargins 保存某模板的四边边距到 config.json 的
// print.margins（等于默认值时删除该条）。成功返回该模板 JSON。
// 管理类接口：仅本机可访问。
func (s *Server) handleSetTemplateMargins(w http.ResponseWriter, r *http.Request) {
	var req setTemplateMarginsRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !template.Valid(req.Template) {
		writeError(w, http.StatusBadRequest, "invalid_template", "模板必须是 "+validTemplatesText())
		return
	}
	if err := s.settings.SetMargins(req.Template, req.Margins); err != nil {
		switch {
		case errors.Is(err, config.ErrInvalidMargins):
			writeError(w, http.StatusBadRequest, "invalid_margins", err.Error())
		case errors.Is(err, config.ErrInvalidTemplate):
			writeError(w, http.StatusBadRequest, "invalid_template", err.Error())
		default:
			s.logger.Error("保存边距失败", "template", req.Template, "error", err)
			writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存边距失败")
		}
		return
	}
	tmpl, _ := template.Get(req.Template)
	writeJSON(w, http.StatusOK, s.templateJSONFor(tmpl))
}

// handleCurrentTemplate 返回当前模板及其字段定义（含标签）与预印颜色。
// 非管理类接口：局域网可访问，手机端在加载表单时调用。
func (s *Server) handleCurrentTemplate(w http.ResponseWriter, r *http.Request) {
	current := s.settings.Template()
	tmpl, ok := template.Get(current)
	if !ok {
		// Settings 保证只返回已注册模板；这里只防御手工构造的设置。
		s.logger.Error("当前模板未注册", "template", current)
		writeError(w, http.StatusInternalServerError, "internal", "当前模板不可用")
		return
	}
	writeJSON(w, http.StatusOK, currentTemplateJSON{
		TemplateID:      tmpl.ID,
		TemplateName:    tmpl.Name,
		Color:           s.settings.Color(),
		SummaryMinRunes: slip.SummaryMinRunes,
		SummaryMaxRunes: slip.SummaryMaxRunes,
		NameMaxRunes:    slip.NameMaxRunes,
		Fields:          fieldsJSON(tmpl, s.settings.Labels(tmpl.ID)),
	})
}

// decodeJSONBody 解析管理类 PUT 的 JSON 请求体（限制大小与类型）；
// 出错时已写好 400/413/415 响应并返回 false。
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !requireJSONContent(w, r) {
		return false
	}
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "请求体过大")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
		return false
	}
	return true
}
