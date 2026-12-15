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
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/app"
	"github.com/LuSrackhall/zhan_tie_dan/internal/appicon"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/datafs"
	"github.com/LuSrackhall/zhan_tie_dan/internal/desktop"
	"github.com/LuSrackhall/zhan_tie_dan/internal/httpapi"
	"github.com/LuSrackhall/zhan_tie_dan/internal/instance"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	headless := flag.Bool("headless", false, "只启动本机 HTTP 服务（不开桌面窗口），便于测试与调试")
	dataDir := flag.String("data-dir", "", "指定数据目录（绝对路径）；优先于 ZTD_DATA_DIR，视为已绑定")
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
	if dataDir != "" {
		target, err := resolveDataDirFlag(dataDir)
		if err != nil {
			return err
		}
		config.SetDataDirOverride(target)
		defer config.SetDataDirOverride("")
	}
	if !headless {
		// 数据目录绑定判定必须在 app.Open()/config.Load()/store.Open 之前：
		// 未绑定前不创建任何默认目录文件。
		state, err := config.GetDataDirState()
		if err != nil {
			return err
		}
		if !state.Bound {
			if state.Source == config.DataDirSourceDefault && config.DefaultDataDirHasData() {
				// 老用户：默认目录已有旧库，自动写用户级指针认领，不弹引导。
				absDir, err := filepath.Abs(state.Dir)
				if err != nil {
					return err
				}
				if err := config.WriteDataDirPointer(absDir); err != nil {
					return err
				}
			} else {
				// 全新未绑定：先走数据目录绑定引导，绑定成功后重新进入正常启动。
				boundDir, err := runDataDirSetup()
				if err != nil {
					return err
				}
				return relaunchWithDataDir(boundDir)
			}
		}
		// 启动第一入口 = 工作目录选择页：无 --data-dir 且已绑定（含既有
		// pointer）时先选工作目录；--data-dir 显式指定与 ZTD_DATA_DIR 直接
		// 进入主界面（测试路径）。
		if shouldRunWorkDirChooser(headless, dataDir) {
			chosen, err := runWorkDirChooser()
			if err != nil {
				return err
			}
			return relaunchWithDataDir(chosen)
		}
	}

	// 按数据目录单实例：Wails 的 SingleInstance 锁在 application.New 里抢。
	// 必须放在 app.Open() 之前——第二个实例会在 application.New 内
	// notifyFirstInstance 后 os.Exit(0)，不走 app.Open 的 ApplyPendingImport 等副作用。
	// headless 不设 SingleInstance（测试可并行）。
	var wailsApp *application.App
	var mainWindow *application.WebviewWindow
	if !headless {
		dataDir, err := config.DataDir()
		if err != nil {
			return err
		}
		wailsApp = application.New(application.Options{
			Name:        "凭证助手",
			Description: "原始凭证粘贴单生成与打印工具",
			Icon:        appicon.PNG,
			Mac: application.MacOptions{
				ApplicationShouldTerminateAfterLastWindowClosed: false,
			},
			Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
			Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
			SingleInstance: &application.SingleInstanceOptions{
				UniqueID: instance.UniqueID(dataDir),
				OnSecondInstanceLaunch: func(application.SecondInstanceData) {
					if mainWindow != nil {
						mainWindow.Show()
						mainWindow.Focus()
					}
				},
				ExitCode: 0,
			},
		})
	}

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

	// 数据目录级的实例探针锁（供「更换数据目录」提示另一实例占用，不替代 Wails 锁）。
	if release, err := instance.Acquire(a.Config.DataDir); err == nil {
		defer release()
	}

	configuredPort := a.Config.HTTP.Port
	dataDirID := config.DataDirFingerprint(a.Config.DataDir)
	ln, portConflict, err := netbind.Listen(configuredPort, !headless, dataDirID)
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
		DataDirID:      dataDirID,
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

	mainWindow = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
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

// relaunchWithDataDir 以同一可执行文件加 --data-dir <dir> 重新进入启动流程
// （新进程会跳过工作目录选择页，直接进入该工作目录的主窗口；用户无需手动重启）。
func relaunchWithDataDir(dir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := append([]string{}, os.Args[1:]...)
	args = append(args, "--data-dir", dir)
	cmd := exec.Command(exe, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	return cmd.Run()
}

// shouldRunWorkDirChooser 判断本次启动是否先显示工作目录选择页：无
// --data-dir 且非 ZTD_DATA_DIR（显式环境变量直接进主界面，测试路径）。
func shouldRunWorkDirChooser(headless bool, dataDir string) bool {
	return !headless && strings.TrimSpace(dataDir) == "" && !config.DataDirFromEnv()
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
