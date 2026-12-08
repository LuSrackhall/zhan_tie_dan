package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sseLineReader 把 SSE 响应体按行送入通道，便于给读取设置超时。
type sseLineReader struct {
	lines chan string
	errs  chan error
}

func newSSELineReader(body io.Reader) *sseLineReader {
	r := &sseLineReader{lines: make(chan string), errs: make(chan error, 1)}
	go func() {
		scanner := bufio.NewScanner(body)
		for scanner.Scan() {
			r.lines <- scanner.Text()
		}
		r.errs <- scanner.Err()
	}()
	return r
}

func (r *sseLineReader) next(t *testing.T, timeout time.Duration) string {
	t.Helper()
	select {
	case line := <-r.lines:
		return line
	case err := <-r.errs:
		if err == nil {
			t.Fatal("SSE 流已结束")
		}
		t.Fatalf("读取 SSE 流失败：%v", err)
		return ""
	case <-time.After(timeout):
		t.Fatal("等待 SSE 行超时")
		return ""
	}
}

// waitForSSELine 跳过无关行，直到出现匹配的一行。
func waitForSSELine(t *testing.T, r *sseLineReader, match func(string) bool, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		line := r.next(t, time.Until(deadline))
		if match(line) {
			return line
		}
	}
}

// readSSEEvent 读取一个完整事件（event + data + 空行）；注释行（心跳）
// 会被跳过。返回事件名与 data 内容。
func readSSEEvent(t *testing.T, r *sseLineReader, timeout time.Duration) (string, string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	event, data := "", ""
	for {
		line := r.next(t, time.Until(deadline))
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "" && event != "":
			return event, data
		}
	}
}

func openSlipEvents(t *testing.T, baseURL string) (*http.Response, *sseLineReader, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/slips/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("构造 SSE 请求失败：%v", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("连接 SSE 失败：%v", err)
	}
	return res, newSSELineReader(res.Body), cancel
}

func waitSubscriberCount(t *testing.T, hub *slipEventHub, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.subscriberCount() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("订阅者数量 = %d，期望 %d", hub.subscriberCount(), want)
}

// TestSlipEventsStream 覆盖 SSE 端点契约：响应头、可配置心跳、建单/作废
// 广播 slips-changed 事件，以及客户端断开后自动注销订阅。
func TestSlipEventsStream(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.SSEHeartbeat = 20 * time.Millisecond })
	ts := httptest.NewServer(env.srv.Handler())
	defer ts.Close()

	res, reader, cancel := openSlipEvents(t, ts.URL)
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if got := res.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("Content-Type = %q，期望 text/event-stream", got)
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q，期望 no-store", got)
	}

	waitForSSELine(t, reader, func(line string) bool {
		return strings.HasPrefix(line, ": connected")
	}, 2*time.Second)
	// 心跳间隔可配置：20ms 下应在 2s 内收到 ": ping"。
	waitForSSELine(t, reader, func(line string) bool { return line == ": ping" }, 2*time.Second)

	created := env.createSlip("购买办公用品", "张三", "mobile", lanAddr)
	event, data := readSSEEvent(t, reader, 2*time.Second)
	if event != "slips-changed" {
		t.Fatalf("event = %q，期望 slips-changed", event)
	}
	var payload slipEvent
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatalf("解析事件 data %q 失败：%v", data, err)
	}
	if payload.ID != created.ID || payload.Action != slipEventCreated {
		t.Fatalf("建单事件 = %+v，期望 {%s %s}", payload, created.ID, slipEventCreated)
	}

	rec := env.do(newAdminPost("/api/slips/"+created.ID+"/void", loopbackAddr))
	if rec.Code != http.StatusOK {
		t.Fatalf("作废 status = %d，body = %s", rec.Code, rec.Body.String())
	}
	event, data = readSSEEvent(t, reader, 2*time.Second)
	if event != "slips-changed" {
		t.Fatalf("event = %q，期望 slips-changed", event)
	}
	payload = slipEvent{}
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatalf("解析事件 data %q 失败：%v", data, err)
	}
	if payload.ID != created.ID || payload.Action != slipEventVoided {
		t.Fatalf("作废事件 = %+v，期望 {%s %s}", payload, created.ID, slipEventVoided)
	}

	if got := env.srv.slipEvents.subscriberCount(); got != 1 {
		t.Fatalf("连接期间订阅者数量 = %d，期望 1", got)
	}
	cancel()
	waitSubscriberCount(t, env.srv.slipEvents, 0)
}
