// Command zhan-tie-dan 是凭证助手桌面客户端入口。Wails v3 窗口只是壳：
// 界面与业务均由本机 HTTP 服务提供（/app 桌面端、/m 手机端），窗口经
// 本机 TCP 加载 /app/，手机在局域网内访问同一服务。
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
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/app"
	"github.com/LuSrackhall/zhan_tie_dan/internal/appicon"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/httpapi"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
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

	configuredPort := a.Config.HTTP.Port
	ln, portConflict, err := netbind.Listen(configuredPort, !headless)
	if err != nil {
		return err
	}
	effectivePort := ln.Addr().(*net.TCPAddr).Port
	server := httpapi.New(httpapi.Options{
		Logger:         a.Logger,
		Config:         a.Config,
		Store:          a.Store,
		PDF:            a.PDF,
		Settings:       a.Settings,
		Desktop:        desk,
		ConfiguredPort: configuredPort,
		EffectivePort:  effectivePort,
		PortSource:     config.PortSource(),
		PortConflict:   portConflict,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := server.Serve(ctx, ln); err != nil && !errors.Is(err, context.Canceled) {
			a.Logger.Error("本机服务异常退出", "error", err)
		}
	}()
	addr := fmt.Sprintf("http://127.0.0.1:%d", effectivePort)
	a.Logger.Info("本机服务已启动",
		"configured_port", configuredPort, "effective_port", effectivePort,
		"port_conflict", portConflict, "desktop", addr+"/app/", "mobile", addr+"/m/")
	if portConflict != "" {
		a.Logger.Warn("配置端口被占用，服务仅监听本机回环地址，手机入口不可用",
			"configured_port", configuredPort, "port_conflict", portConflict)
	}

	if headless {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}

	wailsApp := application.New(application.Options{
		Name:        "凭证助手",
		Description: "原始凭证粘贴单生成与打印工具",
		Icon:        appicon.PNG,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
		Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
	})

	// 生产窗口直连本机 TCP 服务：Wails v3.0.0 的 Windows 资产通道会整体缓冲
	// 响应且不实现 http.Flusher，SSE 无法流式推送；走回环 TCP 后由标准
	// net/http 直接服务，SSE 在 Windows 上也可用。
	windowURL := fmt.Sprintf("http://127.0.0.1:%d/app/", effectivePort)
	if devURL := os.Getenv("FRONTEND_DEVSERVER_URL"); devURL != "" {
		// wails3 dev 会设置该变量并另起 Vite 开发服务器；窗口直接加载它以获得
		// HMR，本机 HTTP 服务仍为 /m 与 /api 所用。
		windowURL = devURL + "/desktop/"
		waitForDevServer(devURL, 15*time.Second, a)
	}

	mainWindow := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:      "凭证助手 " + version.Display(),
		Width:      1080,
		Height:     760,
		StartState: application.WindowStateMaximised,
		URL:        windowURL,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarDefault,
		},
	})
	setupSystemTray(wailsApp, mainWindow)

	if err := wailsApp.Run(); err != nil {
		return err
	}
	stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// setupSystemTray 创建系统托盘：关窗只隐藏主窗口，托盘菜单可打开主窗口或退出应用。
func setupSystemTray(wailsApp *application.App, mainWindow *application.WebviewWindow) {
	tray := wailsApp.SystemTray.New()
	tray.SetTooltip("凭证助手")
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(appicon.TrayTemplatePNG)
	} else {
		tray.SetIcon(appicon.TrayPNG)
	}

	var quitting atomic.Bool
	menu := wailsApp.NewMenu()
	menu.Add("打开主窗口").OnClick(func(_ *application.Context) {
		mainWindow.Show()
		mainWindow.Focus()
	})
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(_ *application.Context) {
		quitting.Store(true)
		wailsApp.Quit()
	})
	tray.SetMenu(menu)
	tray.AttachWindow(mainWindow).WindowOffset(4)

	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		handleWindowClosing(quitting.Load(), func() { mainWindow.Hide() }, e.Cancel)
	})
}

// shouldCancelWindowClose 判断 WindowClosing 事件是否应被取消：退出流程中（quitting=true）
// 放行窗口关闭；否则隐藏主窗口并取消关闭事件。
func shouldCancelWindowClose(quitting bool) bool {
	return !quitting
}

// handleWindowClosing 执行 WindowClosing 回调的判定。
func handleWindowClosing(quitting bool, hide, cancel func()) {
	if !shouldCancelWindowClose(quitting) {
		return
	}
	hide()
	cancel()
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
