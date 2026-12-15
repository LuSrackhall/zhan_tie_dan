package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
)

// 测试来源地址：回环（桌面）与局域网（手机）。
const (
	loopbackAddr = "127.0.0.1:5000"
	lanAddr      = "192.168.1.20:40000"
)

// stubPDF 是 PDFRenderer 的测试替身，记录最近一次渲染输入与最近设置的墨色。
type stubPDF struct {
	body      []byte
	err       error
	calls     int
	last      pdfgen.Slip
	ink       string
	setInkErr error
}

func (p *stubPDF) RenderPDF(sl pdfgen.Slip) ([]byte, error) {
	p.calls++
	p.last = sl
	if p.err != nil {
		return nil, p.err
	}
	return p.body, nil
}

func (p *stubPDF) SetInk(ink string) error {
	if p.setInkErr != nil {
		return p.setInkErr
	}
	p.ink = ink
	return nil
}

// testEnv 汇总一个装配好的测试服务。
type testEnv struct {
	t          *testing.T
	srv        *Server
	store      *store.Store
	pdf        *stubPDF
	configPath string
}

// newTestEnv 构建使用临时 SQLite 与替身 PDF 渲染器的 Server；
// mutate 可在 New 之前调整 Options（如替换 LANIP）。
func newTestEnv(t *testing.T, mutate ...func(*Options)) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.OpenFile(filepath.Join(dir, store.DBFileName))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.Config{
		HTTP:          config.HTTP{Port: 6680},
		Print:         config.Print{Template: config.TemplateSimpleHW},
		DataDir:       dir,
		DataDirSource: config.DataDirSourceDefault,
		FilePath:      filepath.Join(dir, config.FileName),
	}
	pdf := &stubPDF{body: []byte("%PDF-1.7 stub")}
	opts := Options{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config:   cfg,
		Store:    st,
		PDF:      pdf,
		Settings: config.NewSettings(cfg),
		LANIP:    func() (net.IP, error) { return net.ParseIP("192.168.1.5"), nil },
		LANIPs:   func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil },
	}
	for _, m := range mutate {
		m(&opts)
	}
	return &testEnv{t: t, srv: New(opts), store: st, pdf: pdf, configPath: cfg.FilePath}
}

// do 通过服务的根 Handler 执行请求。
func (e *testEnv) do(req *http.Request) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// newRequest 构造请求并设置来源地址。真实 HTTP 请求总是携带 Host，这里
// 默认填回环主机名；需要验证 Host 白名单的用例可覆盖 req.Host。
func newRequest(method, target, body, remote string) *http.Request {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.RemoteAddr = remote
	req.Host = "127.0.0.1:6680"
	return req
}

// newAdminPost 构造管理类 POST（作废/打印/另存）请求：这些端点没有请求体，
// 但按契约必须携带 JSON Content-Type。
func newAdminPost(target, remote string) *http.Request {
	req := newRequest(http.MethodPost, target, "", remote)
	req.Header.Set("Content-Type", "application/json")
	return req
}

// createSlip 调用 POST /api/slips 建一张各字段都合法的粘贴单并返回解析结果
// （simple-a4-hw 当前模板；摘要至少 6 个有效字符）。
func (e *testEnv) createSlip(summary, handler, source, remote string) slipJSON {
	e.t.Helper()
	body := fmt.Sprintf(
		`{"summary":%q,"handler":%q,"source":%q,"amount_cents":123456,"attachments":2,"extra":{"witness":"李四"}}`,
		summary, handler, source)
	return e.createSlipBody(body, remote)
}

// createSlipBody 以原始 JSON 建单并返回解析后的粘贴单，供携带
// 金额/日期等可选字段的用例使用。
func (e *testEnv) createSlipBody(body, remote string) slipJSON {
	e.t.Helper()
	req := newRequest(http.MethodPost, "/api/slips", body, remote)
	req.Header.Set("Content-Type", "application/json")
	rec := e.do(req)
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("create slip status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got slipJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		e.t.Fatalf("decode created slip: %v", err)
	}
	return got
}

// decodeError 解析错误响应体。
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body
}

// wantError 断言响应状态码与错误码。
func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	if got := decodeError(t, rec).Error; got != code {
		t.Fatalf("error code = %q, want %q (body %s)", got, code, rec.Body.String())
	}
}

func TestHealthz(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/healthz", "", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Fatalf("body = %v", body)
	}
	if got, want := rec.Header().Get("X-App-Signature"), "zhan-tie-dan"; got != want {
		t.Fatalf("X-App-Signature = %q, want %q", got, want)
	}
	if got, want := rec.Header().Get("X-Data-Dir-ID"), config.DataDirFingerprint(env.srv.cfg.DataDir); got != want {
		t.Fatalf("X-Data-Dir-ID = %q, want %q", got, want)
	}
}

// TestHTTPServerTimeouts 确认对局域网开放的服务设置了各项超时，
// 慢速/挂起连接不能无限占用资源。
func TestHTTPServerTimeouts(t *testing.T) {
	env := newTestEnv(t)
	h := env.srv.http
	if h.ReadHeaderTimeout <= 0 || h.ReadTimeout <= 0 || h.WriteTimeout <= 0 || h.IdleTimeout <= 0 {
		t.Fatalf("timeouts not configured: header=%v read=%v write=%v idle=%v",
			h.ReadHeaderTimeout, h.ReadTimeout, h.WriteTimeout, h.IdleTimeout)
	}
}

func TestRootRedirectsToApp(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/", "", loopbackAddr))
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/app/" {
		t.Fatalf("Location = %q, want /app/", loc)
	}
}

func TestUnknownAPIPathReturnsJSON404(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(newRequest(http.MethodGet, "/api/nope", "", loopbackAddr))
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	wantError(t, rec, http.StatusNotFound, "not_found")
}
