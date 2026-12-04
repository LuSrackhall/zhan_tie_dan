// Package httpapi 提供本机 HTTP 服务：/app 桌面页、/m 手机页与 /api 接口，
// 桌面窗口也经 Wails 的进程内资产通道复用同一 Handler。
//
// 脚手架阶段只完成静态资源路由、健康检查与占位 API；slip 接口、回环限制、
// 二维码等业务路由见 ps-httpapi 任务。
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/webassets"
)

// Options 是 Server 的装配参数。
type Options struct {
	Logger *slog.Logger
	Config config.Config
}

// Server 包装 http.Server 与监听生命周期。
type Server struct {
	logger *slog.Logger
	cfg    config.Config
	http   *http.Server
}

// New 构建路由：/app/ 桌面静态页、/m/ 手机静态页、/healthz 健康检查，
// /api/ 暂为占位。
func New(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{logger: logger, cfg: opts.Config}

	mux := http.NewServeMux()
	mux.Handle("GET /app/", newStaticHandler("/app/", "dist/desktop"))
	mux.Handle("GET /m/", newStaticHandler("/m/", "dist/mobile"))
	// 两个入口共用 Vite 输出的 assets/ 包；入口页里的 ../assets/ 相对引用
	// 解析到站点根，所以共享包挂在 /assets/ 下。
	mux.Handle("GET /assets/", newAssetHandler("/assets/", "dist/assets"))
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("/api/", handleAPIPlaceholder)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/app/", http.StatusFound)
	})

	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

// Handler 返回服务的根 Handler，供 TCP 监听与 Wails 资产通道共用。
func (s *Server) Handler() http.Handler {
	return s.http.Handler
}

// Listen 在 0.0.0.0:<port> 上监听（局域网手机需要）。
func (s *Server) Listen() (net.Listener, error) {
	return net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", s.cfg.HTTP.Port))
}

// Serve 启动服务，ctx 取消后优雅关闭。
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.http.Shutdown(shutdownCtx)
	}()

	if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown 优雅关闭服务。
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleAPIPlaceholder 在业务接口（ps-httpapi）落地前给出明确的 501 响应。
func handleAPIPlaceholder(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{
		"error":  "not_implemented",
		"detail": "API 尚未实现（ps-httpapi 任务）",
	})
}

// newStaticHandler 将某个入口的构建产物挂到 URL 前缀下。
// prefix 例如 /app/，root 是 embed FS 内的目录（dist/desktop 或 dist/mobile）。
func newStaticHandler(prefix, root string) http.Handler {
	sub := mustSub(root)
	fileServer := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(sub, "index.html"); err != nil {
			http.Error(w, "前端产物缺失：请先在 frontend/ 运行 npm run build（或用 scripts/dev.sh）", http.StatusServiceUnavailable)
			return
		}
		http.StripPrefix(prefix, fileServer).ServeHTTP(w, r)
	})
}

// newAssetHandler 挂载两个入口共享的 Vite assets/ 产物。
func newAssetHandler(prefix, root string) http.Handler {
	return http.StripPrefix(prefix, http.FileServerFS(mustSub(root)))
}

// mustSub 返回 embed FS 的子树；dist 结构由 //go:embed all:dist 固定在
// 二进制内，失败只可能是代码里的路径拼写错误。
func mustSub(root string) fs.FS {
	sub, err := fs.Sub(webassets.Dist, root)
	if err != nil {
		panic(fmt.Sprintf("webassets 缺少目录 %s: %v", root, err))
	}
	return sub
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
