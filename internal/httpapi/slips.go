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
)

// maxRequestBody 限制 JSON 请求体大小；粘贴单字段远小于此。
const maxRequestBody = 1 << 20 // 1 MiB

// slipDateLayout 是 API 中 slip_date 的日期格式。
const slipDateLayout = "2006-01-02"

// slipJSON 是粘贴单的 API 表示。金额未填（旧数据/旧客户端）时
// amount_cents 与 amount_upper 省略；日期未填时 slip_date 省略。
type slipJSON struct {
	ID          string     `json:"id"`
	Summary     string     `json:"summary"`
	Handler     string     `json:"handler"`
	Source      string     `json:"source"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	VoidedAt    *time.Time `json:"voided_at"`
	AmountCents *int64     `json:"amount_cents,omitempty"`
	AmountUpper string     `json:"amount_upper,omitempty"`
	SlipDate    string     `json:"slip_date,omitempty"`
	PDFURL      string     `json:"pdf_url"`
}

func newSlipJSON(sl slip.Slip) slipJSON {
	// 统一 UTC + 毫秒精度：create 直接返回内存时间，读路径经库内 Unix 毫秒
	// 往返，不归一化会导致同一记录在不同接口出现不同的时区/精度表示。
	out := slipJSON{
		ID:        sl.ID,
		Summary:   sl.Summary,
		Handler:   sl.Handler,
		Source:    string(sl.Source),
		Status:    string(sl.Status),
		CreatedAt: sl.CreatedAt.UTC().Truncate(time.Millisecond),
		UpdatedAt: sl.UpdatedAt.UTC().Truncate(time.Millisecond),
		PDFURL:    "/api/slips/" + sl.ID + "/pdf",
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
// AmountCents 与 SlipDate 可选：金额省略落库为 NULL（兼容旧客户端），
// 日期省略取服务器当天。
type createSlipRequest struct {
	Summary     string `json:"summary"`
	Handler     string `json:"handler"`
	Source      string `json:"source"`
	AmountCents *int64 `json:"amount_cents"`
	SlipDate    string `json:"slip_date"`
}

// handleCreateSlip 新建粘贴单并返回其 API 表示（含 pdf_url）。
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

	created, err := s.store.CreateSlip(r.Context(), slip.Draft{
		Summary:     req.Summary,
		Handler:     req.Handler,
		Source:      slip.Source(req.Source),
		AmountCents: req.AmountCents,
		SlipDate:    slipDate,
	})
	if err != nil {
		s.writeSlipError(w, err)
		return
	}
	w.Header().Set("Location", "/api/slips/"+created.ID)
	writeJSON(w, http.StatusCreated, newSlipJSON(created))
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
		out = append(out, newSlipJSON(sl))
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
	writeJSON(w, http.StatusOK, newSlipJSON(sl))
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

// loadSlipPDF 读取路径中的粘贴单并渲染 PDF；出错时已写好响应并返回 ok=false。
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
		Summary:     sl.Summary,
		Handler:     sl.Handler,
		AmountCents: sl.AmountCents,
		Date:        sl.SlipDate,
	}, s.printStyle())
	if err != nil {
		s.logger.Error("渲染粘贴单 PDF 失败", "id", sl.ID, "error", err)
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
	writeJSON(w, http.StatusOK, newSlipJSON(sl))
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

// requireJSONContent 要求请求体类型为 application/json。空 Content-Type 放行：
// create 端点必须有请求体，缺失类型会在 JSON 解码阶段被拒。其余类型返回 415，
// 严格的类型校验挡住跨站表单伪造——HTML 表单无法携带 application/json。
func requireJSONContent(w http.ResponseWriter, r *http.Request) bool {
	return checkJSONContent(w, r, false)
}

// requireJSONHeader 用于没有请求体的管理类 POST（作废/打印/另存）：
// 缺失 Content-Type 一律 415。浏览器跨站 no-cors POST 恰好是「无 body、
// 无 Content-Type」的简单请求，不触发预检就能命中这些端点；强制声明
// application/json 后，跨站调用必须携带该类型、触发预检，而本服务不响应
// CORS，预检失败，请求被浏览器拦下。
func requireJSONHeader(w http.ResponseWriter, r *http.Request) bool {
	return checkJSONContent(w, r, true)
}

func checkJSONContent(w http.ResponseWriter, r *http.Request, requireHeader bool) bool {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		if !requireHeader {
			return true
		}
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
func (s *Server) writeSlipError(w http.ResponseWriter, err error) {
	switch {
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
	default:
		s.logger.Error("粘贴单接口失败", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
	}
}
