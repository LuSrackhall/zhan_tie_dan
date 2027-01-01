// Package cloudredir 实现「云端跳转二维码」的客户端侧：token 生成、固定
// 跳转链接拼装，以及向 Cloudflare Worker 上报当前 LAN 地址的 Reporter 与
// 变化检测 Loop。
package cloudredir

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

// ErrInvalidBaseURL 表示云端跳转服务地址不合法。
var ErrInvalidBaseURL = errors.New("云端跳转服务地址不合法")

// NormalizeBaseURL 规范化并校验云端跳转 Worker 的基地址（用户自建 Worker 的
// 域名，如 https://ztd.example.com）。允许省略协议（自动补 https://）；
// 只接受 https://<host>[:port]，不允许带路径、查询或片段。
func NormalizeBaseURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w：不能为空", ErrInvalidBaseURL)
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w：%q（应形如 https://ztd.example.com）", ErrInvalidBaseURL, raw)
	}
	return "https://" + u.Host, nil
}

// token 是 16 字节随机数的 26 位小写 base32 编码。
var tokenPattern = regexp.MustCompile(`^[a-z2-7]{26}$`)

// NewToken 生成 128 位随机 token（26 位小写 base32）。
func NewToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("生成云端跳转 token 失败：%w", err)
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf[:])), nil
}

// ValidToken 报告 token 是否形如 26 位小写 base32。
func ValidToken(token string) bool {
	return tokenPattern.MatchString(token)
}

// URL 返回 token 对应的固定跳转链接 <baseURL>/r/<token>。
func URL(baseURL, token string) string {
	return strings.TrimRight(baseURL, "/") + "/r/" + token
}

// Reporter 向 Worker 上报当前 LAN 地址，并记录最近一次上报的结果。
type Reporter struct {
	token   string
	baseURL string
	client  *http.Client

	mu          sync.Mutex
	lastError   string
	lastSuccess time.Time
}

// NewReporter 构造 baseURL 与 token 对应的 Reporter（5 秒超时）。
func NewReporter(baseURL, token string) *Reporter {
	return &Reporter{
		token:   token,
		baseURL: baseURL,
		client:  &http.Client{Timeout: 5 * time.Second},
	}
}

// Report 上报当前 LAN IP 与端口（POST /report/<token>，JSON {ip, port}）。
// 失败时记录 last error 并返回错误；成功清空错误并记录时间。
func (r *Reporter) Report(ip string, port int) error {
	payload, err := json.Marshal(struct {
		IP   string `json:"ip"`
		Port int    `json:"port"`
	}{IP: ip, Port: port})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(r.baseURL, "/")+"/report/"+r.token, bytes.NewReader(payload))
	if err != nil {
		r.setError(err.Error())
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		r.setError(err.Error())
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("云端上报失败：HTTP %d", resp.StatusCode)
		r.setError(err.Error())
		return err
	}
	r.setSuccess()
	return nil
}

func (r *Reporter) setError(message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastError = message
}

func (r *Reporter) setSuccess() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastError = ""
	r.lastSuccess = time.Now()
}

// LastError 返回最近一次上报失败的错误文本；空串表示最近一次成功（或无记录）。
func (r *Reporter) LastError() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastError
}

// LastSuccess 返回最近一次上报成功的时间（零值表示尚未成功）。
func (r *Reporter) LastSuccess() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastSuccess
}

// Loop 每 30 秒对比 netinfo.LANIPv4s() 首选 IP 与当前端口是否变化 → 变了
// 就上报；心跳每 30 分钟；启动时立即上报。
type Loop struct {
	reporter  *Reporter
	port      func() int
	lanIPv4s  func() ([]net.IP, error)
	interval  time.Duration
	heartbeat time.Duration
}

// NewLoop 构造一个变化检测上报循环。
func NewLoop(reporter *Reporter, port func() int) *Loop {
	return &Loop{
		reporter:  reporter,
		port:      port,
		lanIPv4s:  netinfo.LANIPv4s,
		interval:  30 * time.Second,
		heartbeat: 30 * time.Minute,
	}
}

// Run 阻塞运行循环，ctx 取消后退出。首次调用立即尝试一次上报。
func (l *Loop) Run(ctx context.Context) {
	interval := l.interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	heartbeat := l.heartbeat
	if heartbeat <= 0 {
		heartbeat = 30 * time.Minute
	}
	lanIPv4s := l.lanIPv4s
	if lanIPv4s == nil {
		lanIPv4s = netinfo.LANIPv4s
	}

	var lastIP string
	var lastPort int
	var lastSuccess time.Time

	tick := func() {
		ips, err := lanIPv4s()
		if err != nil || len(ips) == 0 {
			return
		}
		ip := ips[0].String()
		port := l.port()
		changed := ip != lastIP || port != lastPort
		if !changed && !lastSuccess.IsZero() && time.Since(lastSuccess) < heartbeat {
			return
		}
		if err := l.reporter.Report(ip, port); err != nil {
			return
		}
		lastIP, lastPort = ip, port
		lastSuccess = time.Now()
	}

	tick()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick()
		}
	}
}

// SettingsSource 是 Service 需要的设置读取接口（*config.Settings 满足）。
type SettingsSource interface {
	CloudRedirect() bool
	CloudToken() string
	CloudRedirectBaseURL() string
}

// Service 管理一个工作目录的云端跳转上报生命周期：按当前设置启动/停止
// Reporter 的 Loop（网络设置保存成功后调用 Apply）。
type Service struct {
	settings SettingsSource
	port     func() int

	mu       sync.Mutex
	reporter *Reporter
	cancel   context.CancelFunc
}

// NewService 构造一个云端跳转上报服务（不立即启动）。
func NewService(settings SettingsSource, port func() int) *Service {
	return &Service{settings: settings, port: port}
}

// Apply 按当前设置重新启停上报循环：CloudRedirect 开启且有 token 时启动，
// 否则停掉已有循环。
func (s *Service) Apply() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	if s.settings == nil || !s.settings.CloudRedirect() {
		return
	}
	token := s.settings.CloudToken()
	if token == "" {
		return
	}
	baseURL := strings.TrimSpace(s.settings.CloudRedirectBaseURL())
	if baseURL == "" {
		return
	}
	reporter := NewReporter(baseURL, token)
	ctx, cancel := context.WithCancel(context.Background())
	s.reporter = reporter
	s.cancel = cancel
	go NewLoop(reporter, s.port).Run(ctx)
}

// Stop 停止上报循环。
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Service) stopLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.reporter = nil
}

// LastError 返回最近一次上报失败的错误文本（空串表示正常）。
func (s *Service) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reporter == nil {
		return ""
	}
	return s.reporter.LastError()
}
