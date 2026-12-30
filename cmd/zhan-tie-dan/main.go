// Command zhan-tie-dan 是凭证助手桌面客户端入口。Wails v3 窗口只是壳：
// 全局唯一客户端（单进程单窗口），每个已绑定工作目录各有一套自己的业务
// 服务（各自的数据目录、配置、HTTP 服务与端口）。
// 以 -headless 启动时只运行单目录 HTTP 服务，便于测试与调试。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/app"
	"github.com/LuSrackhall/zhan_tie_dan/internal/appicon"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/httpapi"
	"github.com/LuSrackhall/zhan_tie_dan/internal/mdnsadv"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
	"github.com/LuSrackhall/zhan_tie_dan/internal/worksvc"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// clientSingleInstanceUniqueID 是全局唯一客户端的固定 SingleInstance uniqueID
// （不按数据目录分）。
const clientSingleInstanceUniqueID = "com.lusrackhall.zhantiedan.client"

func main() {
	headless := flag.Bool("headless", false, "只启动本机 HTTP 服务（不开桌面窗口），便于测试与调试")
	dataDir := flag.String("data-dir", "", "指定数据目录（绝对路径）；headless 时优先于 ZTD_DATA_DIR")
	flag.Parse()
	if err := run(*headless, *dataDir); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败："+err.Error())
		os.Exit(1)
	}
}

// resolveDataDirFlag 校验 --data-dir 的取值：必须是绝对路径并通过
// datafs.ValidateChangeDir（与「更换数据目录」同一套校验）。
func resolveDataDirFlag(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !filepath.IsAbs(raw) {
		return "", fmt.Errorf("--data-dir 必须是绝对路径：%q", raw)
	}
	abs, err := datafs.ValidateChangeDir(raw)
	if err != nil {
		return "", fmt.Errorf("--data-dir 无效：%w", err)
	}
	return abs, nil
}

func run(headless bool, dataDir string) error {
	if headless {
		return runHeadless(dataDir)
	}
	return runDesktop(dataDir)
}

// headlessMDNS 在 headless 单服务模式下管理进程级 mDNS 广播的启停与最近一次
// 启动错误（与桌面 worksvc.Manager 的进程级单例语义一致），让 headless 的
// mDNS 开关同样真正生效、失败可见。
type headlessMDNS struct {
	mu     sync.Mutex
	adv    *mdnsadv.Advertiser
	errMsg string
}

func newHeadlessMDNS() *headlessMDNS {
	return &headlessMDNS{adv: mdnsadv.New(netinfo.MDNSHostname, nil)}
}

func (h *headlessMDNS) sync(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if enabled {
		if !h.adv.Running() {
			if err := h.adv.Start(); err != nil {
				h.errMsg = err.Error()
				slog.Error("mDNS 广播启动失败", "hostname", netinfo.MDNSHostname, "error", err)
			} else {
				h.errMsg = ""
			}
		}
		return
	}
	if h.adv.Running() {
		h.adv.Stop()
	}
	h.errMsg = ""
}

func (h *headlessMDNS) status() (bool, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.adv.Running(), h.errMsg
}

func (h *headlessMDNS) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.adv.Stop()
	h.errMsg = ""
}

// runHeadless 保留 -headless 测试路径：ZTD_DATA_DIR 单目录、单服务、无
// SingleInstance（测试可并行）。
func runHeadless(dataDir string) error {
	if dataDir != "" {
		target, err := resolveDataDirFlag(dataDir)
		if err != nil {
			return err
		}
		config.SetDataDirOverride(target)
		defer config.SetDataDirOverride("")
	}

	a, err := app.Open()
	if err != nil {
		return err
	}
	defer a.Close()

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
	dataDirID := config.DataDirFingerprint(a.Config.DataDir)
	ln, portConflict, err := netbind.Listen(configuredPort, false, dataDirID)
	if err != nil {
		return err
	}
	effectivePort := ln.Addr().(*net.TCPAddr).Port
	mdns := newHeadlessMDNS()
	defer mdns.stop()
	mdns.sync(a.Settings.MDNS())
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
		DataDirID:      dataDirID,
		// 保存 mdns 开关后立即同步进程级广播；GET/PUT /api/settings/network
		// 与二维码回退逻辑通过 MDNSStatus 读取广播是否真正在运行。
		OnNetworkSettingChanged: func() { mdns.sync(a.Settings.MDNS()) },
		MDNSStatus:              mdns.status,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := server.Serve(ctx, ln); err != nil && !errors.Is(err, context.Canceled) {
			a.Logger.Error("本机服务异常退出", "error", err)
		}
	}()
	a.Logger.Info("本机服务已启动",
		"configured_port", configuredPort, "effective_port", effectivePort,
		"desktop", fmt.Sprintf("http://127.0.0.1:%d/app/", effectivePort),
		"mobile", fmt.Sprintf("http://127.0.0.1:%d/m/", effectivePort))

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// runDesktop 是桌面主流程：全局唯一客户端（单进程单窗口）+ 每已绑定工作
// 目录一套独立业务服务。主窗口先显示控制壳的选择/状态页，用户选择后同一
// 窗口切到该目录的 /app/。
func runDesktop(dataDirFlag string) error {
	// application.New 内部获取 Wails SingleInstance 锁：必须先于任何工作目录
	// 业务服务启动（app.OpenDir 会做 ApplyPendingImport/store.Open 等 I/O），
	// 保证第二实例在产生任何副作用之前退出。
	var mainWindow *application.WebviewWindow
	wailsApp := application.New(application.Options{
		Name:        "凭证助手",
		Description: "原始凭证粘贴单生成与打印工具",
		Icon:        appicon.PNG,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
		Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: clientSingleInstanceUniqueID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if mainWindow != nil {
					mainWindow.Show()
					mainWindow.Focus()
				}
			},
			ExitCode: 0,
		},
	})

	// v0.7.5 升级：无指针但平台默认目录已有旧库 → 自动写用户级指针认领，
	// 旧数据照常可用（它随后成为唯一的工作目录绑定）。
	if st, err := config.GetDataDirState(); err == nil && !st.Bound && config.DefaultDataDirHasData() {
		if abs, err := filepath.Abs(st.Dir); err == nil {
			_ = config.WriteDataDirPointer(abs)
		}
	}
	manager := worksvc.NewManager()
	if err := manager.StartAll(); err != nil {
		return err
	}
	defer manager.StopAll()

	shell, err := startControlShell(manager)
	if err != nil {
		return err
	}
	defer shell.Close()
	manager.SetControlShellURL(shell.URL)

	// 桌面 --data-dir 不再作为多实例入口：仅作为启动时选择该已绑定工作目录
	// 的提示（可选）。不改变全局唯一客户端。
	if dataDirFlag != "" {
		if path, err := resolveDataDirFlag(dataDirFlag); err == nil {
			_, _ = manager.Switch(path)
		}
	}

	mainWindow = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:      "凭证助手 " + version.Display(),
		Width:      1080,
		Height:     760,
		StartState: application.WindowStateMaximised,
		URL:        shell.URL,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarDefault,
		},
	})
	shell.SetNavigate(func(url string) {
		if mainWindow != nil {
			mainWindow.SetURL(url)
		}
	})
	setupSystemTray(wailsApp, mainWindow)

	if err := wailsApp.Run(); err != nil {
		return err
	}
	if removed, err := manager.Actions().CleanupRunTempFiles(); err != nil {
		fmt.Fprintln(os.Stderr, "清理本次运行的打印临时文件失败："+err.Error())
	} else if removed > 0 {
		fmt.Fprintf(os.Stderr, "已清理本次运行的打印临时文件：%d\n", removed)
	}
	return nil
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
