// Command zhan-tie-dan 是粘贴单桌面客户端入口。Wails v3 窗口只是壳：
// 界面与业务均由本机 HTTP 服务提供（/app 桌面端、/m 手机端），窗口经
// Wails 的进程内资产通道加载 /app/，手机在局域网内访问同一服务。
// 以 -headless 启动时只运行 HTTP 服务开窗口，便于测试与调试。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/app"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/httpapi"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	headless := flag.Bool("headless", false, "只启动本机 HTTP 服务（不开桌面窗口），便于测试与调试")
	flag.Parse()
	if err := run(*headless); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败："+err.Error())
		os.Exit(1)
	}
}

func run(headless bool) error {
	a, err := app.Open()
	if err != nil {
		return err
	}
	defer a.Close()

	// 打印临时文件生命周期（见 internal/desktop）：
	// 启动时清理 7 天前的崩溃残留；正常退出时删除本次运行产生的文件。
	if removed, err := desktop.CleanupStalePrintTemps(os.TempDir(), time.Now(), desktop.PrintTempMaxAge); err != nil {
		a.Logger.Warn("清理过期打印临时文件失败", "error", err)
	} else if removed > 0 {
		a.Logger.Info("已清理过期打印临时文件", "removed", removed)
	}
	desk := &desktop.Actions{}
	defer func() {
		if removed, err := desk.CleanupRunTempFiles(); err != nil {
			a.Logger.Warn("清理本次运行的打印临时文件失败（残留将由下次启动清理）", "error", err)
		} else if removed > 0 {
			a.Logger.Info("已清理本次运行的打印临时文件", "removed", removed)
		}
	}()

	server, ln, err := listenWithFallback(a, desk)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := server.Serve(ctx, ln); err != nil && !errors.Is(err, context.Canceled) {
			a.Logger.Error("本机服务异常退出", "error", err)
		}
	}()
	addr := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	a.Logger.Info("本机服务已启动", "desktop", addr+"/app/", "mobile", addr+"/m/")

	if headless {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}

	wailsApp := application.New(application.Options{
		Name:        "粘贴单",
		Description: "原始凭证粘贴单生成与打印工具",
		Assets: application.AssetOptions{
			// 窗口走 Wails 的进程内资产通道（不新增 TCP 监听），复用的正是
			// 本机 HTTP 服务的同一套路由；DesktopAssetHandler 只规范化该通道
			// 上被 Wails 伪造成 192.0.2.1:1234 的 RemoteAddr（见其注释）。
			Handler: httpapi.DesktopAssetHandler(server.Handler()),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	windowURL := "/app/"
	if devURL := os.Getenv("FRONTEND_DEVSERVER_URL"); devURL != "" {
		// wails3 dev 会设置该变量并另起 Vite 开发服务器；窗口直接加载它以获得
		// HMR，本机 HTTP 服务仍为 /m 与 /api 所用。
		windowURL = devURL + "/desktop/"
		waitForDevServer(devURL, 15*time.Second, a)
	}

	wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:      "粘贴单 " + version.Display(),
		Width:      1080,
		Height:     760,
		StartState: application.WindowStateMaximised,
		URL:        windowURL,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarDefault,
		},
	})

	if err := wailsApp.Run(); err != nil {
		return err
	}
	stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// listenWithFallback 从配置端口起依次尝试 10 个端口，避开被其他实例或
// 无关服务占用的端口。
func listenWithFallback(a *app.App, desk *desktop.Actions) (*httpapi.Server, net.Listener, error) {
	cfg := a.Config
	const fallbackSpan = 10
	var lastErr error
	for port := cfg.HTTP.Port; port < cfg.HTTP.Port+fallbackSpan && port <= 65535; port++ {
		cfg.HTTP.Port = port
		server := httpapi.New(httpapi.Options{
			Logger:   a.Logger,
			Config:   cfg,
			Store:    a.Store,
			PDF:      a.PDF,
			Settings: a.Settings,
			// 桌面原生动作（打印/另存）。headless 下没有 Wails 应用实例，
			// Actions.CanSave 为 false，另存端点返回 503；打印仍可用。
			Desktop: desk,
		})
		ln, err := server.Listen()
		if err == nil {
			return server, ln, nil
		}
		lastErr = err
	}
	return nil, nil, fmt.Errorf("无法监听本机端口 %d–%d：%w",
		a.Config.HTTP.Port, a.Config.HTTP.Port+fallbackSpan-1, lastErr)
}

// waitForDevServer 轮询 Vite 开发服务器，避免窗口先于 vite 就绪打开而白屏。
func waitForDevServer(baseURL string, timeout time.Duration, a *app.App) {
	target := baseURL + "/desktop/"
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(target)
		if err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	a.Logger.Warn("Vite 开发服务器未在超时内就绪，窗口可能显示错误页", "url", target, "timeout", timeout)
}
