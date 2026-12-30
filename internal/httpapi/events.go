package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// 默认心跳间隔：每 25s 写一行 SSE 注释，避免代理/空闲超时断开长连接。
const defaultSlipEventsHeartbeat = 25 * time.Second

// 粘贴单变更动作，与前端 slips-changed 事件的 data.action 对应。
const (
	slipEventCreated         = "created"
	slipEventVoided          = "voided"
	slipEventTemplateChanged = "template_changed"
)

// slipEvent 是 SSE 推送的粘贴单变更事件。客户端只把它当作“列表需要刷新”
// 的触发信号，真正的数据仍通过 GET /api/slips 拉取。
type slipEvent struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

// slipEventHub 维护 SSE 订阅者并在粘贴单变更时广播事件。
//
// 广播采用非阻塞发送：订阅者缓冲满时丢弃事件。事件本身不携带完整列表，
// 丢弃不会丢数据（下一次事件或前端 focus 兜底刷新仍会拿到最新列表），
// 这样慢客户端也不会阻塞建单/作废请求。
type slipEventHub struct {
	mu          sync.Mutex
	subscribers map[chan slipEvent]struct{}
	heartbeat   time.Duration
}

func newSlipEventHub(heartbeat time.Duration) *slipEventHub {
	if heartbeat <= 0 {
		heartbeat = defaultSlipEventsHeartbeat
	}
	return &slipEventHub{
		subscribers: make(map[chan slipEvent]struct{}),
		heartbeat:   heartbeat,
	}
}

// subscribe 注册一个订阅者，返回事件通道与注销函数。注销由 SSE 处理器在
// 客户端断开时调用；通道不关闭，避免与并发广播产生关闭后发送的竞态。
func (h *slipEventHub) subscribe() (<-chan slipEvent, func()) {
	ch := make(chan slipEvent, 8)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subscribers, ch)
		h.mu.Unlock()
	}
}

// publish 向所有订阅者广播一条粘贴单变更事件。
func (h *slipEventHub) publish(action, id string) {
	event := slipEvent{ID: id, Action: action}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

func (h *slipEventHub) subscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subscribers)
}

// handleSlipEvents 提供 GET /api/slips/events 的 SSE 流：
// 内容为 text/event-stream，粘贴单创建/作废后推送 event: slips-changed，
// 数据形如 {"id":"PS-...","action":"created"}；每 25s 写一行 ": ping" 心跳。
// 管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleSlipEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unsupported", "当前连接不支持事件流")
		return
	}
	// SSE 是长连接：清除 http.Server 的统一写超时，交给心跳维持连接。
	// ResponseRecorder 等不支持 SetWriteDeadline 的 Writer 返回错误可忽略。
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	headers := w.Header()
	headers.Set("Content-Type", "text/event-stream; charset=utf-8")
	headers.Set("Cache-Control", "no-store")
	headers.Set("Connection", "keep-alive")
	headers.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	events, unsubscribe := s.slipEvents.subscribe()
	s.logger.Info("SSE 已连接", "subscribers", s.slipEvents.subscriberCount())
	defer func() {
		unsubscribe()
		s.logger.Info("SSE 已断开", "subscribers", s.slipEvents.subscriberCount())
	}()

	// 立即写一条注释并 flush，让客户端尽快确认连接已建立。
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	ticker := time.NewTicker(s.slipEvents.heartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case event := <-events:
			payload, err := json.Marshal(event)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: slips-changed\ndata: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
