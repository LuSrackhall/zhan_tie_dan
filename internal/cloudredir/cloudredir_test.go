package cloudredir

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewToken(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 50; i++ {
		token, err := NewToken()
		if err != nil {
			t.Fatalf("NewToken: %v", err)
		}
		if len(token) != 26 {
			t.Fatalf("token length = %d, want 26: %q", len(token), token)
		}
		if !ValidToken(token) {
			t.Fatalf("token = %q 不是合法 26 位小写 base32", token)
		}
		if seen[token] {
			t.Fatalf("token 重复：%q", token)
		}
		seen[token] = true
	}
	for _, bad := range []string{"", "ABC", strings.Repeat("A", 26), strings.Repeat("1", 26), strings.Repeat("a", 25)} {
		if ValidToken(bad) {
			t.Fatalf("ValidToken(%q) = true, want false", bad)
		}
	}
}

func TestURL(t *testing.T) {
	token := strings.Repeat("a", 26)
	if got, want := URL(token), BaseURL+"/r/"+token; got != want {
		t.Fatalf("URL = %q, want %q", got, want)
	}
}

// useBaseURL 把包级 baseURL 临时指向测试服务器。
func useBaseURL(t *testing.T, url string) {
	t.Helper()
	old := baseURL
	baseURL = url
	t.Cleanup(func() { baseURL = old })
}

func TestReporterReport(t *testing.T) {
	token, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	useBaseURL(t, srv.URL)

	r := NewReporter(token)
	if err := r.Report("192.168.1.5", 6680); err != nil {
		t.Fatalf("Report: %v", err)
	}
	if gotPath != "/report/"+token {
		t.Fatalf("path = %q, want /report/<token>", gotPath)
	}
	if gotBody["ip"] != "192.168.1.5" || gotBody["port"] != float64(6680) {
		t.Fatalf("body = %v", gotBody)
	}
	if r.LastError() != "" {
		t.Fatalf("LastError = %q, want empty after success", r.LastError())
	}
	if r.LastSuccess().IsZero() {
		t.Fatal("LastSuccess 应记录成功时间")
	}
}

func TestReporterErrorThenRecover(t *testing.T) {
	token, _ := NewToken()
	fail := atomic.Bool{}
	fail.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	useBaseURL(t, srv.URL)

	r := NewReporter(token)
	if err := r.Report("192.168.1.5", 6680); err == nil {
		t.Fatal("HTTP 500 应返回错误")
	}
	if !strings.Contains(r.LastError(), "HTTP 500") {
		t.Fatalf("LastError = %q, want 包含 HTTP 500", r.LastError())
	}
	fail.Store(false)
	if err := r.Report("192.168.1.5", 6680); err != nil {
		t.Fatalf("恢复后 Report: %v", err)
	}
	if r.LastError() != "" {
		t.Fatalf("成功后 LastError 应清空：%q", r.LastError())
	}
}

func TestLoopReportsOnStartAndChange(t *testing.T) {
	token, _ := NewToken()
	var calls atomic.Int32
	var lastBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		lastBody.Store(string(data))
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	useBaseURL(t, srv.URL)

	var ip atomic.Value
	ip.Store("192.168.1.5")
	port := atomic.Int32{}
	port.Store(6680)

	loop := NewLoop(NewReporter(token), func() int { return int(port.Load()) })
	loop.interval = 5 * time.Millisecond
	loop.heartbeat = time.Hour
	loop.lanIPv4s = func() ([]net.IP, error) { return []net.IP{net.ParseIP(ip.Load().(string))}, nil }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go loop.Run(ctx)

	waitFor := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if calls.Load() >= want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("calls = %d, want >= %d", calls.Load(), want)
	}
	waitFor(1)
	if body := lastBody.Load().(string); !strings.Contains(body, "192.168.1.5") {
		t.Fatalf("首次上报 body = %q", body)
	}

	ip.Store("192.168.1.6")
	waitFor(2)
	if body := lastBody.Load().(string); !strings.Contains(body, "192.168.1.6") {
		t.Fatalf("IP 变化后 body = %q", body)
	}

	port.Store(6700)
	waitFor(3)
	if body := lastBody.Load().(string); !strings.Contains(body, "6700") {
		t.Fatalf("端口变化后 body = %q", body)
	}
}

type stubCloudSettings struct {
	on    bool
	token string
}

func (s *stubCloudSettings) CloudRedirect() bool { return s.on }
func (s *stubCloudSettings) CloudToken() string  { return s.token }

func TestServiceApplyStartsAndStops(t *testing.T) {
	token, _ := NewToken()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	useBaseURL(t, srv.URL)

	settings := &stubCloudSettings{on: true, token: token}
	svc := NewService(settings, func() int { return 6680 })
	svc.Apply()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && calls.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() == 0 {
		t.Fatal("Apply 后应启动上报循环")
	}
	svc.Stop()
	if svc.LastError() != "" {
		t.Fatalf("LastError = %q", svc.LastError())
	}
}
