package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
	"github.com/LuSrackhall/zhan_tie_dan/internal/rmb"
	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/template"
)

// maxRequestBody 限制 JSON 请求体大小；粘贴单字段远小于此。
const maxRequestBody = 1 << 20 // 1 MiB

// slipDateLayout 是 API 中 slip_date 的日期格式。
const slipDateLayout = "2006-01-02"

// fieldJSON 是一个字段定义的 API 表示；Label 已应用该模板的标签覆盖。
type fieldJSON struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Core     bool   `json:"core"`
	Unit     string `json:"unit,omitempty"`
}

// switchableTemplateJSON 是一个可切换目标模板（同字段集合的搭档）。
type switchableTemplateJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// slipJSON 是粘贴单的 API 表示。金额未填（旧数据）时 amount_cents 与
// amount_upper 省略；日期未填时 slip_date 省略；附件数未填时 attachments
// 为 null。fields 是该单绑定模板的字段定义（标签已应用覆盖）。
// switchable_templates 是有效单可切换的同字段模板（作废单恒为空数组）。
type slipJSON struct {
	ID                  string                   `json:"id"`
	TemplateID          string                   `json:"template_id"`
	TemplateName        string                   `json:"template_name"`
	Summary             string                   `json:"summary"`
	Handler             string                   `json:"handler"`
	Source              string                   `json:"source"`
	Status              string                   `json:"status"`
	CreatedAt           time.Time                `json:"created_at"`
	UpdatedAt           time.Time                `json:"updated_at"`
	VoidedAt            *time.Time               `json:"voided_at"`
	AmountCents         *int64                   `json:"amount_cents,omitempty"`
	AmountUpper         string                   `json:"amount_upper,omitempty"`
	SlipDate            string                   `json:"slip_date,omitempty"`
	Attachments         *int                     `json:"attachments"`
	Extra               map[string]string        `json:"extra"`
	Fields              []fieldJSON              `json:"fields"`
	SwitchableTemplates []switchableTemplateJSON `json:"switchable_templates"`
	PDFURL              string                   `json:"pdf_url"`
}

// fieldsJSON 把模板字段定义转成 API 表示，并应用标签覆盖。
func fieldsJSON(tmpl template.Template, overrides map[string]string) []fieldJSON {
	out := make([]fieldJSON, 0, len(tmpl.Fields))
	for _, f := range tmpl.Fields {
		out = append(out, fieldJSON{
			Key:      f.Key,
			Kind:     string(f.Kind),
			Label:    template.Label(tmpl, overrides, f.Key),
			Required: f.Required,
			Core:     f.Core,
			Unit:     f.Unit,
		})
	}
	return out
}

// newSlipJSON 把粘贴单转成 API 表示。模板名与字段定义按该单绑定的模板
// 解析（不是当前模板）；模板未注册时（不应发生）名称留空、字段为空数组。
func (s *Server) newSlipJSON(sl slip.Slip) slipJSON {
	tmpl, known := template.Get(sl.TemplateID)
	overrides := s.settings.Labels(sl.TemplateID)

	// 统一 UTC + 毫秒精度：create 直接返回内存时间，读路径经库内 Unix 毫秒
	// 往返，不归一化会导致同一记录在不同接口出现不同的时区/精度表示。
	out := slipJSON{
		ID:                  sl.ID,
		TemplateID:          sl.TemplateID,
		Summary:             sl.Summary,
		Handler:             sl.Handler,
		Source:              string(sl.Source),
		Status:              string(sl.Status),
		CreatedAt:           sl.CreatedAt.UTC().Truncate(time.Millisecond),
		UpdatedAt:           sl.UpdatedAt.UTC().Truncate(time.Millisecond),
		Attachments:         sl.Attachments,
		Extra:               sl.Extra,
		Fields:              []fieldJSON{},
		SwitchableTemplates: []switchableTemplateJSON{},
		PDFURL:              "/api/slips/" + sl.ID + "/pdf",
	}
	if known {
		out.TemplateName = tmpl.Name
		out.Fields = fieldsJSON(tmpl, overrides)
		if sl.Status == slip.StatusActive {
			for _, t := range template.Switchable(sl.TemplateID) {
				out.SwitchableTemplates = append(out.SwitchableTemplates, switchableTemplateJSON{ID: t.ID, Name: t.Name})
			}
		}
	}
	if out.Extra == nil {
		out.Extra = map[string]string{}
	}
	if sl.VoidedAt != nil {
		voided := sl.VoidedAt.UTC().Truncate(time.Millisecond)
		out.VoidedAt = &voided
	}
	if sl.AmountCents != nil {
		amount := *sl.AmountCents
		out.AmountCents = &amount
		out.AmountUpper = rmb.Upper(amount)
	}
	if sl.SlipDate != nil {
		out.SlipDate = sl.SlipDate.Format(slipDateLayout)
	}
	return out
}

// createSlipRequest 是 POST /api/slips 的请求体（桌面与手机共用）。
// TemplateID 可选：手机端携带也会被忽略；桌面端省略时用当前模板。
// SlipDate 可省略（取服务器当天）。
// Extra 里该模板未声明的 key 会被丢弃（见 slip.Draft.Normalize），不落库。
type createSlipRequest struct {
	Summary     string            `json:"summary"`
	Handler     string            `json:"handler"`
	Source      string            `json:"source"`
	TemplateID  string            `json:"template_id"`
	AmountCents *int64            `json:"amount_cents"`
	SlipDate    string            `json:"slip_date"`
	Attachments *int              `json:"attachments"`
	Extra       map[string]string `json:"extra"`
}

// handleCreateSlip 新建粘贴单并返回其 API 表示（含 pdf_url）。
//
// 模板归属：source=mobile 忽略请求里的 template_id，强制使用当前模板
// （扫码端不能选模板）；source=desktop 省略 template_id 时用当前模板，
// 给了则必须是已注册模板。
func (s *Server) handleCreateSlip(w http.ResponseWriter, r *http.Request) {
	if !requireJSONContent(w, r) {
		return
	}
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)

	var req createSlipRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "请求体过大")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
		return
	}

	var slipDate *time.Time
	if req.SlipDate != "" {
		parsed, err := time.Parse(slipDateLayout, req.SlipDate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD 且为合法日期")
			return
		}
		slipDate = &parsed
	}

	source := slip.Source(strings.ToLower(strings.TrimSpace(req.Source)))
	templateID := s.settings.Template()
	switch source {
	case slip.SourceMobile:
		// 扫码端跟随桌面设定的当前模板，忽略请求里的任何模板字段。
	case slip.SourceDesktop:
		if id := strings.TrimSpace(req.TemplateID); id != "" {
			if !template.Valid(id) {
				writeError(w, http.StatusBadRequest, "invalid_template", "未知的模板："+req.TemplateID)
				return
			}
			templateID = id
		}
	}

	created, err := s.store.CreateSlip(r.Context(), slip.Draft{
		TemplateID:  templateID,
		Summary:     req.Summary,
		Handler:     req.Handler,
		Source:      source,
		AmountCents: req.AmountCents,
		SlipDate:    slipDate,
		Attachments: req.Attachments,
		Extra:       req.Extra,
	})
	if err != nil {
		s.writeSlipError(w, err)
		return
	}
	s.slipEvents.publish(slipEventCreated, created.ID)
	w.Header().Set("Location", "/api/slips/"+created.ID)
	writeJSON(w, http.StatusCreated, s.newSlipJSON(created))
}

// handleListSlips 列出粘贴单；status 查询参数可选（active|voided），
// 为空表示全部。管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleListSlips(w http.ResponseWriter, r *http.Request) {
	status := slip.Status(strings.TrimSpace(r.URL.Query().Get("status")))
	list, err := s.store.ListSlips(r.Context(), status)
	if err != nil {
		s.writeSlipError(w, err)
		return
	}
	out := make([]slipJSON, 0, len(list))
	for _, sl := range list {
		out = append(out, s.newSlipJSON(sl))
	}
	writeJSON(w, http.StatusOK, map[string]any{"slips": out})
}

// handleGetSlip 按 ID 读取一张粘贴单。
func (s *Server) handleGetSlip(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sl, err := s.store.GetSlip(r.Context(), id)
	if err != nil {
		s.writeSlipError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.newSlipJSON(sl))
}

// handleSlipPDF 按 ID 渲染并返回粘贴单 PDF（application/pdf）。
// 带 ?download=1 时以附件形式下载，否则内联预览。
func (s *Server) handleSlipPDF(w http.ResponseWriter, r *http.Request) {
	sl, pdf, ok := s.loadSlipPDF(w, r)
	if !ok {
		return
	}

	disposition := "inline"
	switch strings.ToLower(r.URL.Query().Get("download")) {
	case "1", "true":
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, sl.ID+".pdf"))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf)
}

// loadSlipPDF 读取路径中的粘贴单并按它绑定的模板渲染 PDF（注入该模板的
// 标签覆盖）；出错时已写好响应并返回 ok=false。
func (s *Server) loadSlipPDF(w http.ResponseWriter, r *http.Request) (sl slip.Slip, pdf []byte, ok bool) {
	id, ok := pathID(w, r)
	if !ok {
		return slip.Slip{}, nil, false
	}
	sl, err := s.store.GetSlip(r.Context(), id)
	if err != nil {
		s.writeSlipError(w, err)
		return slip.Slip{}, nil, false
	}
	pdf, err = s.pdf.RenderPDF(pdfgen.Slip{
		TemplateID:  sl.TemplateID,
		Summary:     sl.Summary,
		Handler:     sl.Handler,
		AmountCents: sl.AmountCents,
		Date:        sl.SlipDate,
		Attachments: sl.Attachments,
		Extra:       sl.Extra,
		Labels:      s.settings.Labels(sl.TemplateID),
		Margins:     s.settings.Margins(sl.TemplateID),
	})
	if err != nil {
		s.logger.Error("渲染粘贴单 PDF 失败", "id", sl.ID, "template", sl.TemplateID, "error", err)
		writeError(w, http.StatusInternalServerError, "pdf_render_failed", "PDF 生成失败")
		return slip.Slip{}, nil, false
	}
	return sl, pdf, true
}

// handleVoidSlip 作废粘贴单。管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleVoidSlip(w http.ResponseWriter, r *http.Request) {
	if !requireJSONHeader(w, r) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sl, err := s.store.VoidSlip(r.Context(), id)
	if err != nil {
		s.writeSlipError(w, err)
		return
	}
	s.slipEvents.publish(slipEventVoided, sl.ID)
	writeJSON(w, http.StatusOK, s.newSlipJSON(sl))
}

// switchSlipTemplateRequest 是 PUT /api/slips/{id}/template 的请求体。
type switchSlipTemplateRequest struct {
	TemplateID string `json:"template_id"`
}

// handleSwitchSlipTemplate 把有效粘贴单切换到同字段集合的另一模板：
// 只改版式，字段值（含 extra）原样保留。成功返回更新后的粘贴单 JSON
// 并发布 template_changed 事件。管理类接口：仅本机可访问。
func (s *Server) handleSwitchSlipTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req switchSlipTemplateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	newTemplateID := strings.TrimSpace(req.TemplateID)
	if newTemplateID == "" {
		writeError(w, http.StatusBadRequest, "invalid_template", "模板必须是 "+validTemplatesText())
		return
	}
	updated, err := s.store.SwitchSlipTemplate(r.Context(), id, newTemplateID)
	if err != nil {
		s.writeSlipError(w, err)
		return
	}
	s.slipEvents.publish(slipEventTemplateChanged, updated.ID)
	writeJSON(w, http.StatusOK, s.newSlipJSON(updated))
}

// pathID 提取并校验路径中的粘贴单 ID；不合法时写好 400 响应并返回 false。
func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !slip.ValidID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "粘贴单编号格式不正确（应为 PS-YYYYMMDD-NNNN）")
		return "", false
	}
	return id, true
}

// requireJSONContent 要求请求体类型为 application/json。空 Content-Type 也
// 拒绝：浏览器跨站 no-cors fetch 可用无类型的 Blob 构造 POST，不触发预检就
// 能到达这里，放行空类型会让 CSRF 防线出现缺口。其余类型返回 415，严格的
// 类型校验挡住跨站表单伪造——HTML 表单无法携带 application/json。
func requireJSONContent(w http.ResponseWriter, r *http.Request) bool {
	return checkJSONContent(w, r)
}

// requireJSONHeader 用于没有请求体的管理类 POST（作废/打印/另存）：
// 缺失 Content-Type 一律 415。浏览器跨站 no-cors POST 恰好是「无 body、
// 无 Content-Type」的简单请求，不触发预检就能命中这些端点；强制声明
// application/json 后，跨站调用必须携带该类型、触发预检，而本服务不响应
// CORS，预检失败，请求被浏览器拦下。
func requireJSONHeader(w http.ResponseWriter, r *http.Request) bool {
	return checkJSONContent(w, r)
}

func checkJSONContent(w http.ResponseWriter, r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required", "请求必须携带 Content-Type: application/json")
		return false
	}
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required", "请求体必须是 application/json")
		return false
	}
	return true
}

// writeSlipError 把 slip/store 层的错误映射为统一的 API 错误响应。
// 400 的 detail 是可直接展示的中文。
func (s *Server) writeSlipError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, slip.ErrSummaryTooShort):
		writeError(w, http.StatusBadRequest, "summary_too_short", err.Error())
	case errors.Is(err, slip.ErrInvalidTemplate):
		writeError(w, http.StatusBadRequest, "invalid_template", err.Error())
	case errors.Is(err, slip.ErrAttachmentsRequired),
		errors.Is(err, slip.ErrInvalidAttachments):
		writeError(w, http.StatusBadRequest, "attachments_required", err.Error())
	case errors.Is(err, slip.ErrFieldRequired):
		writeError(w, http.StatusBadRequest, "field_required", err.Error())
	case errors.Is(err, slip.ErrFieldTooLong):
		writeError(w, http.StatusBadRequest, "field_too_long", err.Error())
	case errors.Is(err, slip.ErrSummaryTooLong):
		writeError(w, http.StatusBadRequest, "field_too_long", err.Error())
	case errors.Is(err, slip.ErrSummaryRequired),
		errors.Is(err, slip.ErrHandlerRequired),
		errors.Is(err, slip.ErrInvalidSource),
		errors.Is(err, slip.ErrInvalidStatus):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, slip.ErrInvalidAmount):
		writeError(w, http.StatusBadRequest, "invalid_amount", err.Error())
	case errors.Is(err, slip.ErrInvalidDate):
		writeError(w, http.StatusBadRequest, "invalid_date", err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, slip.ErrNotActive):
		writeError(w, http.StatusConflict, "not_active", err.Error())
	case errors.Is(err, slip.ErrSwitchNotActive):
		writeError(w, http.StatusConflict, "not_active", err.Error())
	case errors.Is(err, slip.ErrIncompatibleTemplate):
		writeError(w, http.StatusConflict, "incompatible_template", err.Error())
	default:
		s.logger.Error("粘贴单接口失败", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
	}
}
