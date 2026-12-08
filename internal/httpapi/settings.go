package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// templateJSON 是一个模板的 API 表示：ID、显示名与字段定义（标签已应用覆盖）。
type templateJSON struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Fields []fieldJSON `json:"fields"`
}

// templateSettingJSON 是 GET /api/settings/template 的响应体：
// 当前模板 + 全部内置模板及字段 + 摘要长度上下限 + 姓名类字段长度上限。
// 上下限取自服务端 slip.SummaryMinRunes / slip.SummaryMaxRunes，姓名上限取自
// slip.NameMaxRunes，桌面端表单据此校验与计数，前端不自带常量。
type templateSettingJSON struct {
	Template        string         `json:"template"`
	Templates       []templateJSON `json:"templates"`
	SummaryMinRunes int            `json:"summary_min_runes"`
	SummaryMaxRunes int            `json:"summary_max_runes"`
	// NameMaxRunes 是姓名类字段（经办人、证明人等模板专有字段）的字符数上限：
	// 按码点计、空白也算字（首尾空白不计）。
	NameMaxRunes int `json:"name_max_runes"`
}

// currentTemplateJSON 是 GET /api/template/current 的响应体：
// 当前模板 ID、名称、摘要长度上下限、姓名类字段长度上限与字段定义（含标签），
// 手机端据此渲染表单。上下限与姓名上限的含义与 GET /api/settings/template
// 相同，两端共用同一份服务端定义。
type currentTemplateJSON struct {
	TemplateID      string `json:"template_id"`
	TemplateName    string `json:"template_name"`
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

// setTemplateLabelsRequest 是 PUT /api/settings/template-labels 的请求体：
// labels 整体替换该模板的覆盖表（空对象表示清除全部覆盖）。
type setTemplateLabelsRequest struct {
	Template string            `json:"template"`
	Labels   map[string]string `json:"labels"`
}

// templatesJSON 把全部内置模板转成 API 表示，标签应用各自的覆盖。
func (s *Server) templatesJSON() []templateJSON {
	all := template.All()
	out := make([]templateJSON, 0, len(all))
	for _, tmpl := range all {
		out = append(out, templateJSON{
			ID:     tmpl.ID,
			Name:   tmpl.Name,
			Fields: fieldsJSON(tmpl, s.settings.Labels(tmpl.ID)),
		})
	}
	return out
}

// handleGetTemplateSetting 返回当前模板与全部内置模板及字段。
// 管理类接口：仅本机可访问。
func (s *Server) handleGetTemplateSetting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, templateSettingJSON{
		Template:        s.settings.Template(),
		Templates:       s.templatesJSON(),
		SummaryMinRunes: slip.SummaryMinRunes,
		SummaryMaxRunes: slip.SummaryMaxRunes,
		NameMaxRunes:    slip.NameMaxRunes,
	})
}

// handleSetTemplateSetting 保存当前模板到 config.json：只影响之后新建的
// 粘贴单，已建的单子永远按它自己的模板渲染。管理类接口：仅本机可访问。
func (s *Server) handleSetTemplateSetting(w http.ResponseWriter, r *http.Request) {
	var req setTemplateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !template.Valid(req.Template) {
		writeError(w, http.StatusBadRequest, "invalid_template",
			"模板必须是 "+template.PhotoA4+" 或 "+template.Scan1601A4)
		return
	}
	if err := s.settings.SetTemplate(req.Template); err != nil {
		s.logger.Error("保存当前模板失败", "error", err)
		writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存当前模板失败")
		return
	}
	writeJSON(w, http.StatusOK, templateSettingJSON{
		Template:        s.settings.Template(),
		Templates:       s.templatesJSON(),
		SummaryMinRunes: slip.SummaryMinRunes,
		SummaryMaxRunes: slip.SummaryMaxRunes,
		NameMaxRunes:    slip.NameMaxRunes,
	})
}

// handleSetTemplateLabels 整体替换某模板的标签覆盖表。
// 管理类接口：仅本机可访问。
func (s *Server) handleSetTemplateLabels(w http.ResponseWriter, r *http.Request) {
	var req setTemplateLabelsRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !template.Valid(req.Template) {
		writeError(w, http.StatusBadRequest, "invalid_template",
			"模板必须是 "+template.PhotoA4+" 或 "+template.Scan1601A4)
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
	writeJSON(w, http.StatusOK, templateJSON{
		ID:     tmpl.ID,
		Name:   tmpl.Name,
		Fields: fieldsJSON(tmpl, s.settings.Labels(tmpl.ID)),
	})
}

// handleCurrentTemplate 返回当前模板及其字段定义（含标签）。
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
