package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/slip"
)

func TestCreateSlip(t *testing.T) {
	env := newTestEnv(t)
	// 手机端与桌面共用同一接口；来源由请求体声明。
	got := env.createSlip("购买办公用品", "张三", "mobile", lanAddr)

	if !slip.ValidID(got.ID) {
		t.Fatalf("id = %q, want PS-YYYYMMDD-NNNN", got.ID)
	}
	if got.Summary != "购买办公用品" || got.Handler != "张三" {
		t.Fatalf("unexpected slip: %+v", got)
	}
	if got.Source != "mobile" || got.Status != "active" {
		t.Fatalf("source/status = %q/%q", got.Source, got.Status)
	}
	if got.VoidedAt != nil {
		t.Fatalf("voided_at = %v, want nil", got.VoidedAt)
	}
	if want := "/api/slips/" + got.ID + "/pdf"; got.PDFURL != want {
		t.Fatalf("pdf_url = %q, want %q", got.PDFURL, want)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not set: %+v", got)
	}
	if got.CreatedAt.Location() != time.UTC || got.CreatedAt.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("created_at = %v, want UTC with millisecond precision", got.CreatedAt)
	}

	stored, err := env.store.GetSlip(context.Background(), got.ID)
	if err != nil {
		t.Fatalf("stored slip not found: %v", err)
	}
	if stored.Summary != "购买办公用品" || stored.Source != slip.SourceMobile {
		t.Fatalf("stored slip = %+v", stored)
	}
}

func TestCreateSlipRequiresJSONContentType(t *testing.T) {
	env := newTestEnv(t)
	req := newRequest(http.MethodPost, "/api/slips",
		`{"summary":"a","handler":"b","source":"desktop"}`, lanAddr)
	req.Header.Set("Content-Type", "text/plain")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")
}

func TestCreateSlipValidation(t *testing.T) {
	env := newTestEnv(t)
	cases := []struct {
		name string
		body string
		code string
	}{
		{"missing summary", `{"handler":"张三","source":"desktop"}`, "invalid_request"},
		{"missing handler", `{"summary":"事项","source":"desktop"}`, "invalid_request"},
		{"bad source", `{"summary":"事项","handler":"张三","source":"web"}`, "invalid_request"},
		{"broken json", `{`, "invalid_json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newRequest(http.MethodPost, "/api/slips", tc.body, lanAddr)
			req.Header.Set("Content-Type", "application/json")
			wantError(t, env.do(req), http.StatusBadRequest, tc.code)
		})
	}
}

func TestCreateSlipBodyTooLarge(t *testing.T) {
	env := newTestEnv(t)
	big := strings.Repeat("a", maxRequestBody+100)
	body := `{"summary":"` + big + `","handler":"y","source":"desktop"}`
	req := newRequest(http.MethodPost, "/api/slips", body, lanAddr)
	req.Header.Set("Content-Type", "application/json")
	wantError(t, env.do(req), http.StatusRequestEntityTooLarge, "body_too_large")
}

// listSlips 调用列表接口并返回解析结果。
func listSlips(t *testing.T, env *testEnv, query, remote string) []slipJSON {
	t.Helper()
	rec := env.do(newRequest(http.MethodGet, "/api/slips"+query, "", remote))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Slips []slipJSON `json:"slips"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Slips
}

func TestListSlips(t *testing.T) {
	env := newTestEnv(t)
	active := env.createSlip("第一条", "甲", "desktop", loopbackAddr)
	voided := env.createSlip("第二条", "乙", "mobile", lanAddr)

	req := newAdminPost("/api/slips/"+voided.ID+"/void", loopbackAddr)
	if rec := env.do(req); rec.Code != http.StatusOK {
		t.Fatalf("void status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 默认（无 status）返回全部，新→旧。
	all := listSlips(t, env, "", loopbackAddr)
	if len(all) != 2 {
		t.Fatalf("len(all) = %d, want 2", len(all))
	}
	if all[0].ID != voided.ID || all[1].ID != active.ID {
		t.Fatalf("order = %s,%s, want %s,%s", all[0].ID, all[1].ID, voided.ID, active.ID)
	}

	// 按状态筛选。
	if got := listSlips(t, env, "?status=active", loopbackAddr); len(got) != 1 || got[0].ID != active.ID {
		t.Fatalf("active filter = %+v", got)
	}
	if got := listSlips(t, env, "?status=voided", loopbackAddr); len(got) != 1 || got[0].ID != voided.ID {
		t.Fatalf("voided filter = %+v", got)
	}

	// 非法状态 → 400。
	rec := env.do(newRequest(http.MethodGet, "/api/slips?status=weird", "", loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_request")
}

func TestListSlipsLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/slips", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")
}

func TestGetSlip(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("摘要", "经办", "mobile", lanAddr)

	// 手机端可直接查看自己提交的记录。
	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID, "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Summary != "摘要" {
		t.Fatalf("got %+v", got)
	}

	// 格式合法但不存在 → 404。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/PS-20261204-9999", "", lanAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")

	// 当日序号超过 9999 后 ID 会有 5 位序号：格式仍须合法，
	// 走到 not_found 而不是 invalid_id。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/PS-20261204-10000", "", lanAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")

	// 非法 ID → 400。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/abc", "", lanAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_id")
}

func TestSlipPDF(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("摘要文本", "经办人", "mobile", lanAddr)

	rec := env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("Content-Type = %q", ct)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "inline") || !strings.Contains(cd, created.ID+".pdf") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if got, want := rec.Body.String(), "%PDF-1.7 stub"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	// 渲染器收到的正是落库的摘要/经办人。
	if env.pdf.last.Summary != "摘要文本" || env.pdf.last.Handler != "经办人" {
		t.Fatalf("renderer input = %+v", env.pdf.last)
	}

	// ?download=1 走附件下载。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf?download=1", "", lanAddr))
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatalf("download Content-Disposition = %q", cd)
	}

	// 不存在 → 404；非法 ID → 400。
	rec = env.do(newRequest(http.MethodGet, "/api/slips/PS-20261204-9999/pdf", "", lanAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = env.do(newRequest(http.MethodGet, "/api/slips/abc/pdf", "", lanAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_id")

	// 渲染失败 → 500。
	env.pdf.err = errors.New("boom")
	rec = env.do(newRequest(http.MethodGet, "/api/slips/"+created.ID+"/pdf", "", lanAddr))
	wantError(t, rec, http.StatusInternalServerError, "pdf_render_failed")
}

func TestVoidSlip(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("待作废", "经办", "desktop", loopbackAddr)

	rec := env.do(newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "voided" || got.VoidedAt == nil {
		t.Fatalf("voided slip = %+v", got)
	}

	// 重复作废 → 409。
	rec = env.do(newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr))
	wantError(t, rec, http.StatusConflict, "not_active")

	// 不存在 → 404；非法 ID → 400。
	rec = env.do(newAdminPost("/api/slips/PS-20261204-9999/void", loopbackAddr))
	wantError(t, rec, http.StatusNotFound, "not_found")
	rec = env.do(newAdminPost("/api/slips/abc/void", loopbackAddr))
	wantError(t, rec, http.StatusBadRequest, "invalid_id")
}

func TestVoidSlipLoopbackOnly(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("待作废", "经办", "desktop", loopbackAddr)

	rec := env.do(newRequest(http.MethodPost, "/api/slips/"+created.ID+"/void", "", lanAddr))
	wantError(t, rec, http.StatusForbidden, "loopback_required")

	// 局域网请求被拒后，记录必须仍是有效状态。
	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
}

func TestVoidSlipRejectsFormContentType(t *testing.T) {
	env := newTestEnv(t)
	created := env.createSlip("待作废", "经办", "desktop", loopbackAddr)

	// 跨站 HTML 表单可发出无预检的 POST；表单类型必须被拒绝，避免被伪造作废。
	req := newRequest(http.MethodPost, "/api/slips/"+created.ID+"/void", "x=1", loopbackAddr)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wantError(t, env.do(req), http.StatusUnsupportedMediaType, "json_required")

	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
}

// TestAdminPostRequiresJSONContentType 覆盖 CSRF 加固的核心契约：浏览器
// 跨站 no-cors POST 无 body、无 Content-Type，属于不触发预检的简单请求；
// 作废/打印/另存三个管理 POST 必须直接 415，且不产生任何状态变化。
func TestAdminPostRequiresJSONContentType(t *testing.T) {
	fake := &fakeDesktop{canSave: true}
	env := newTestEnv(t, func(o *Options) { o.Desktop = fake })
	created := env.createSlip("待作废", "经办", "desktop", loopbackAddr)

	for _, suffix := range []string{"/void", "/print", "/save"} {
		rec := env.do(newRequest(http.MethodPost, "/api/slips/"+created.ID+suffix, "", loopbackAddr))
		wantError(t, rec, http.StatusUnsupportedMediaType, "json_required")
	}

	stored, err := env.store.GetSlip(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != slip.StatusActive {
		t.Fatalf("status = %q, want active", stored.Status)
	}
	if fake.printed != nil || fake.savedData != nil {
		t.Fatal("desktop actions must not run without Content-Type: application/json")
	}
}
