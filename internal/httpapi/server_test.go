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

// stubPDF 是 PDFRenderer 的测试替身，记录最近一次渲染输入。
type stubPDF struct {
	body  []byte
	err   error
	calls int
	last  pdfgen.Slip
}

func (p *stubPDF) RenderPDF(sl pdfgen.Slip) ([]byte, error) {
	p.calls++
	p.last = sl
	if p.err != nil {
		return nil, p.err
	}
	return p.body, nil
}

// testEnv 汇总一个装配好的测试服务。
type testEnv struct {
	t     *testing.T
	srv   *Server
	store *store.Store
	pdf   *stubPDF
}

// newTestEnv 构建使用临时 SQLite 与替身 PDF 渲染器的 Server；
// mutate 可在 New 之前调整 Options（如替换 LANIP）。
func newTestEnv(t *testing.T, mutate ...func(*Options)) *testEnv {
	t.Helper()
	st, err := store.OpenFile(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	pdf := &stubPDF{body: []byte("%PDF-1.7 stub")}
	opts := Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: config.Config{HTTP: config.HTTP{Port: 6680}, DataDir: t.TempDir()},
		Store:  st,
		PDF:    pdf,
		LANIP:  func() (net.IP, error) { return net.ParseIP("192.168.1.5"), nil },
		LANIPs: func() ([]net.IP, error) { return []net.IP{net.ParseIP("192.168.1.5")}, nil },
	}
	for _, m := range mutate {
		m(&opts)
	}
	return &testEnv{t: t, srv: New(opts), store: st, pdf: pdf}
}

// do 通过服务的根 Handler 执行请求。
func (e *testEnv) do(req *http.Request) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// newRequest 构造请求并设置来源地址。
func newRequest(method, target, body, remote string) *http.Request {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.RemoteAddr = remote
	return req
}

// createSlip 调用 POST /api/slips 并返回解析后的粘贴单。
func (e *testEnv) createSlip(summary, handler, source, remote string) slipJSON {
	e.t.Helper()
	body := fmt.Sprintf(`{"summary":%q,"handler":%q,"source":%q}`, summary, handler, source)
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
