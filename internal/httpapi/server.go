// Package httpapi 提供本机 HTTP 服务：/app 桌面页、/m 手机页与 /api 接口，
// 桌面窗口经本机 TCP 直连同一服务。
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
	"sync/atomic"
	"time"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
	"github.com/LuSrackhall/zhan_tie_dan/internal/pdfgen"
	"github.com/LuSrackhall/zhan_tie_dan/internal/store"
	"github.com/LuSrackhall/zhan_tie_dan/internal/webassets"
)

// PDFRenderer 按粘贴单绑定的模板渲染 PDF，并支持运行时更新预印墨色。
// 生产装配注入 *pdfgen.Generator，测试可替换。
type PDFRenderer interface {
	RenderPDF(pdfgen.Slip) ([]byte, error)
	SetInk(string) error
}

// LANIPFunc 返回手机入口使用的局域网 IPv4。
type LANIPFunc func() (net.IP, error)

// LANIPsFunc 返回全部局域网 IPv4 候选（按推荐优先级排序）。
type LANIPsFunc func() ([]net.IP, error)

// Options 是 Server 的装配参数。
type Options struct {
	Logger *slog.Logger
	Config config.Config
	// ConfiguredPort 是配置中的 HTTP 端口；0 表示取 Config.HTTP.Port。
	ConfiguredPort int
	// EffectivePort 是实际监听端口；0 表示与 ConfiguredPort 相同。
	EffectivePort int
	// PortSource 是端口来源 config|env；为空表示 config。
	PortSource string
	// PortConflict 是启动时的端口占用情况：""、port_in_use 或 already_running。
	PortConflict string
	// DataDirID 是 healthz 响应头 X-Data-Dir-ID 的数据目录指纹；
	// 空时取 config.DataDirFingerprint(Config.DataDir)。
	DataDirID string
	// Workdirs 是工作目录业务服务管理器（所有工作目录 Server 共享同一张状态表）。
	Workdirs Workdirs
	Store    *store.Store
	PDF      PDFRenderer
	// Settings 是运行时设置（当前模板与标签覆盖）；nil 时按 Config 构建
	// （不回写配置文件的场景只会影响 PUT 设置端点）。
	Settings *config.Settings
	// Desktop 提供打印/另存的原生动作；nil 时相应端点返回 503。
	Desktop DesktopActions
	// DataDirPointer 写入更换后的数据目录指针；nil 时使用 config.WriteDataDirPointer。
	DataDirPointer func(string) error
	// ListDataDirBindings 读取数据目录注册表；nil 时使用 config.ListDataDirBindings。
	ListDataDirBindings func() ([]config.DataDirBinding, error)
	// AddDataDirBinding 添加数据目录绑定（path, name）；nil 时使用 config.AddDataDirBinding。
	AddDataDirBinding func(string, string) error
	// RenameDataDirBinding 重命名数据目录绑定；nil 时使用 config.RenameDataDirBinding。
	RenameDataDirBinding func(string, string) error
	// RemoveDataDirBinding 移除数据目录绑定；nil 时使用 config.RemoveDataDirBinding。
	RemoveDataDirBinding func(string) error
	// SetDefaultDataDir 设置默认数据目录；nil 时使用 config.SetDefaultDataDir。
	SetDefaultDataDir func(string) error
	// LANIP 为空时使用 netinfo.LANIPv4。
	LANIP LANIPFunc
	// LANIPs 为空时使用 netinfo.LANIPv4s；用于向桌面页展示多网卡候选地址。
	LANIPs LANIPsFunc
	// Assets 是前端构建产物根 FS（dist 结构）；nil 时使用嵌入式 webassets.Dist。
	// 测试注入内存 FS，静态路由用例因此不依赖前端是否已构建。
	Assets fs.FS
	// SSEHeartbeat 是粘贴单事件流的心跳间隔；<=0 时使用默认 25s。
	// 测试可缩短以快速断言心跳行为。
	SSEHeartbeat time.Duration
	// OnNetworkSettingChanged 是网络设置保存成功后的回调（worksvc 用它立即
	// 同步 mDNS 广播的启停）；nil 时无操作。
	OnNetworkSettingChanged func()
	// MDNSStatus 返回进程级 mDNS 广播是否正在运行及最近一次启动失败原因；
	// 仅 headless 等没有 Workdirs 的装配需要显式提供，nil 且 Workdirs 非 nil
	// 时使用 Workdirs.MDNSStatus，两者都没有时视为未运行。
	MDNSStatus func() (active bool, errMsg string)
}

// Server 包装 http.Server 与监听生命周期。
type Server struct {
	logger   *slog.Logger
	cfg      config.Config
	store    *store.Store
	pdf      PDFRenderer
	settings *config.Settings
	desktop  DesktopActions
	// 运行态端口信息：配置端口、实际监听端口、来源与启动时的冲突类型。
	configuredPort int
	effectivePort  int
	portSource     string
	portConflict   string
	// dataDirID 是 healthz 的 X-Data-Dir-ID 指纹，netbind 用它区分数据目录。
	dataDirID string
	// workdirs 是工作目录业务服务管理器；nil 表示 headless/旧测试装配。
	workdirs Workdirs
	// writeDataDirPointer 写入数据目录指针（测试可替换）。
	writeDataDirPointer func(string) error
	// 数据目录注册表相关操作（测试可替换）。
	listDataDirBindings  func() ([]config.DataDirBinding, error)
	addDataDirBinding    func(string, string) error
	renameDataDirBinding func(string, string) error
	removeDataDirBinding func(string) error
	setDefaultDataDir    func(string) error
	lanIP                LANIPFunc
	lanIPs               LANIPsFunc
	http                 *http.Server
	// slipEvents 是粘贴单变更事件的进程内广播中心，供桌面列表 SSE 订阅。
	slipEvents *slipEventHub
	// onNetworkSettingChanged 是网络设置保存成功后的回调。
	onNetworkSettingChanged func()
	// mdnsStatus 返回进程级 mDNS 广播运行状态与最近一次启动失败原因。
	mdnsStatus func() (active bool, errMsg string)
	// mobileAccess 是最近一次非回环来源访问手机端路径的快照，
	// 供 GET /api/mobile-status 展示（内存值，无需持久化）。
	mobileAccess atomic.Pointer[mobileAccessRecord]
}

// New 构建路由：静态入口（/app、/m）、健康检查与 /api 业务接口。
// 手机端需要的接口（新建、查看、下载 PDF）面向局域网开放；管理类接口
// （列表、作废、二维码）只接受本机来源，见 adminOnly。
func New(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	lanIP := opts.LANIP
	if lanIP == nil {
		lanIP = netinfo.LANIPv4
	}
	lanIPs := opts.LANIPs
	if lanIPs == nil {
		lanIPs = netinfo.LANIPv4s
	}
	settings := opts.Settings
	if settings == nil {
		settings = config.NewSettings(opts.Config)
	}
	assets := opts.Assets
	if assets == nil {
		assets = webassets.Dist
	}
	writePointer := opts.DataDirPointer
	if writePointer == nil {
		writePointer = config.WriteDataDirPointer
	}
	listBindings := opts.ListDataDirBindings
	if listBindings == nil {
		listBindings = config.ListDataDirBindings
	}
	addBinding := opts.AddDataDirBinding
	if addBinding == nil {
		addBinding = func(path, name string) error { return config.AddDataDirBinding(path, name) }
	}
	renameBinding := opts.RenameDataDirBinding
	if renameBinding == nil {
		renameBinding = config.RenameDataDirBinding
	}
	removeBinding := opts.RemoveDataDirBinding
	if removeBinding == nil {
		removeBinding = config.RemoveDataDirBinding
	}
	setDefault := opts.SetDefaultDataDir
	if setDefault == nil {
		setDefault = config.SetDefaultDataDir
	}
	configuredPort := opts.ConfiguredPort
	if configuredPort == 0 {
		configuredPort = opts.Config.HTTP.Port
	}
	effectivePort := opts.EffectivePort
	if effectivePort == 0 {
		effectivePort = configuredPort
	}
	portSource := opts.PortSource
	if portSource == "" {
		portSource = config.PortSourceConfig
	}
	dataDirID := opts.DataDirID
	if dataDirID == "" {
		dataDirID = config.DataDirFingerprint(opts.Config.DataDir)
	}
	mdnsStatus := opts.MDNSStatus
	if mdnsStatus == nil && opts.Workdirs != nil {
		mdnsStatus = opts.Workdirs.MDNSStatus
	}
	if mdnsStatus == nil {
		mdnsStatus = func() (bool, string) { return false, "" }
	}
	s := &Server{
		logger:                  logger,
		cfg:                     opts.Config,
		store:                   opts.Store,
		pdf:                     opts.PDF,
		settings:                settings,
		desktop:                 opts.Desktop,
		writeDataDirPointer:     writePointer,
		listDataDirBindings:     listBindings,
		addDataDirBinding:       addBinding,
		renameDataDirBinding:    renameBinding,
		removeDataDirBinding:    removeBinding,
		setDefaultDataDir:       setDefault,
		lanIP:                   lanIP,
		lanIPs:                  lanIPs,
		configuredPort:          configuredPort,
		effectivePort:           effectivePort,
		portSource:              portSource,
		portConflict:            opts.PortConflict,
		dataDirID:               dataDirID,
		workdirs:                opts.Workdirs,
		slipEvents:              newSlipEventHub(opts.SSEHeartbeat),
		onNetworkSettingChanged: opts.OnNetworkSettingChanged,
		mdnsStatus:              mdnsStatus,
	}

	mux := http.NewServeMux()
	mux.Handle("GET /app/", newStaticHandler("/app/", assets, "dist/desktop"))
	mux.Handle("GET /m/", newStaticHandler("/m/", assets, "dist/mobile"))
	// 两个入口共用 Vite 输出的 assets/ 包；入口页里的 ../assets/ 相对引用
	// 解析到站点根，所以共享包挂在 /assets/ 下。
	mux.Handle("GET /assets/", newAssetHandler("/assets/", assets, "dist/assets"))
	// Vite public/ 原样复制的第三方浏览器静态文件（如有）。桌面端 pdf.js
	// 已改为走 npm 依赖由 Vite 打包，不再占用该目录；路由保留给后续同类资产。
	mux.Handle("GET /vendor/", newAssetHandler("/vendor/", assets, "dist/vendor"))
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	// 手机端需要的接口，面向局域网开放。
	mux.HandleFunc("POST /api/slips", s.handleCreateSlip)
	mux.HandleFunc("GET /api/slips/{id}", s.handleGetSlip)
	mux.HandleFunc("GET /api/slips/{id}/pdf", s.handleSlipPDF)
	mux.HandleFunc("GET /api/template/current", s.handleCurrentTemplate)
	// 管理类接口，仅本机（桌面窗口）可访问。
	mux.Handle("GET /api/app/info", s.adminOnly(http.HandlerFunc(s.handleAppInfo)))
	mux.Handle("GET /api/slips", s.adminOnly(http.HandlerFunc(s.handleListSlips)))
	// 粘贴单变更事件流（SSE），桌面列表据此实时刷新。
	mux.Handle("GET /api/slips/events", s.adminOnly(http.HandlerFunc(s.handleSlipEvents)))
	mux.Handle("POST /api/slips/{id}/void", s.adminOnly(http.HandlerFunc(s.handleVoidSlip)))
	mux.Handle("PUT /api/slips/{id}/template", s.adminOnly(http.HandlerFunc(s.handleSwitchSlipTemplate)))
	mux.Handle("POST /api/slips/{id}/print", s.adminOnly(http.HandlerFunc(s.handlePrintSlip)))
	mux.Handle("POST /api/slips/{id}/save", s.adminOnly(http.HandlerFunc(s.handleSaveSlip)))
	mux.Handle("GET /api/settings/template", s.adminOnly(http.HandlerFunc(s.handleGetTemplateSetting)))
	mux.Handle("PUT /api/settings/template", s.adminOnly(http.HandlerFunc(s.handleSetTemplateSetting)))
	mux.Handle("PUT /api/settings/template-labels", s.adminOnly(http.HandlerFunc(s.handleSetTemplateLabels)))
	mux.Handle("PUT /api/settings/template-margins", s.adminOnly(http.HandlerFunc(s.handleSetTemplateMargins)))
	mux.Handle("PUT /api/settings/print-color", s.adminOnly(http.HandlerFunc(s.handleSetPrintColor)))
	mux.Handle("GET /api/settings/network", s.adminOnly(http.HandlerFunc(s.handleGetNetworkSetting)))
	mux.Handle("PUT /api/settings/network", s.adminOnly(http.HandlerFunc(s.handleSetNetworkSetting)))
	mux.Handle("GET /api/qrcode.png", s.adminOnly(http.HandlerFunc(s.handleQRCode)))
	mux.Handle("GET /api/mobile-status", s.adminOnly(http.HandlerFunc(s.handleMobileStatus)))
	// 数据安全：占用概况、备份导出导入与数据目录切换（全部仅本机）。
	mux.Handle("GET /api/data/info", s.adminOnly(http.HandlerFunc(s.handleDataInfo)))
	mux.Handle("GET /api/data/export", s.adminOnly(http.HandlerFunc(s.handleDataExport)))
	mux.Handle("POST /api/data/import", s.adminOnly(http.HandlerFunc(s.handleDataImport)))
	mux.Handle("POST /api/data/change-dir", s.adminOnly(http.HandlerFunc(s.handleDataChangeDir)))
	// 数据目录管理：注册表列表、添加、切换、设为默认、移除绑定（全部仅本机）。
	mux.Handle("GET /api/data/dirs", s.adminOnly(http.HandlerFunc(s.handleDataDirsList)))
	mux.Handle("POST /api/data/dirs", s.adminOnly(http.HandlerFunc(s.handleDataDirsAdd)))
	mux.Handle("POST /api/data/dirs/open", s.adminOnly(http.HandlerFunc(s.handleDataDirsOpen)))
	mux.Handle("POST /api/data/dirs/default", s.adminOnly(http.HandlerFunc(s.handleDataDirsDefault)))
	mux.Handle("POST /api/data/dirs/rename", s.adminOnly(http.HandlerFunc(s.handleDataDirsRename)))
	mux.Handle("POST /api/data/dirs/remove", s.adminOnly(http.HandlerFunc(s.handleDataDirsRemove)))
	// 工作目录业务服务：列表、同窗口切换、重启该目录业务服务（全部仅本机）。
	mux.Handle("GET /api/workdirs", s.adminOnly(http.HandlerFunc(s.handleWorkdirsList)))
	mux.Handle("POST /api/workdirs/switch", s.adminOnly(http.HandlerFunc(s.handleWorkdirsSwitch)))
	mux.Handle("POST /api/workdirs/service/restart", s.adminOnly(http.HandlerFunc(s.handleWorkdirsServiceRestart)))
	mux.Handle("POST /api/workdirs/auto-port", s.adminOnly(http.HandlerFunc(s.handleWorkdirsAutoPort)))
	// 桌面动作桥接（保存备份、目录/文件选择对话框）。
	mux.Handle("POST /api/data/save-backup", s.adminOnly(http.HandlerFunc(s.handleDataSaveBackup)))
	mux.Handle("POST /api/data/pick-directory", s.adminOnly(http.HandlerFunc(s.handleDataPickDirectory)))
	mux.Handle("POST /api/data/pick-import-file", s.adminOnly(http.HandlerFunc(s.handleDataPickImportFile)))
	// 其余 /api/ 路径统一返回 JSON 404，便于前端统一处理。
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "接口不存在")
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/app/", http.StatusFound)
	})

	s.http = &http.Server{
		// 外层中间件记录手机端访问，供桌面页展示「最近一次手机访问」。
		Handler:           s.trackMobileAccess(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// 服务对局域网开放，慢速/挂起连接不能无限占用资源。取值宽松：
		// PDF 渲染为毫秒级，正常请求远达不到这些上限。
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 120 * time.Second,
		IdleTimeout:  180 * time.Second,
	}
	return s
}

// Handler 返回服务的根 Handler，供 TCP 监听与测试使用。
func (s *Server) Handler() http.Handler {
	return s.http.Handler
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
	// X-App-Signature 供 netbind 在端口冲突时区分「本应用已在运行」与
	// 「端口被其它程序占用」；X-Data-Dir-ID 指纹再区分是否同一数据目录。
	w.Header().Set(netbind.AppSignatureHeader, netbind.AppSignatureValue)
	w.Header().Set(netbind.DataDirIDHeader, s.dataDirID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// errorBody 是所有 API 错误的统一响应体；error 是机器可读的错误码。
type errorBody struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, errorBody{Error: code, Detail: detail})
}

// newStaticHandler 将某个入口的构建产物挂到 URL 前缀下。
// prefix 例如 /app/，root 是 assets FS 内的目录（dist/desktop 或 dist/mobile）。
func newStaticHandler(prefix string, assets fs.FS, root string) http.Handler {
	sub := mustSub(assets, root)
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
func newAssetHandler(prefix string, assets fs.FS, root string) http.Handler {
	return http.StripPrefix(prefix, http.FileServerFS(mustSub(assets, root)))
}

// mustSub 返回 assets FS 的子树；dist 结构由 //go:embed all:dist 固定，
// 失败只可能是代码里的路径拼写错误。
func mustSub(assets fs.FS, root string) fs.FS {
	sub, err := fs.Sub(assets, root)
	if err != nil {
		panic(fmt.Sprintf("前端产物缺少目录 %s: %v", root, err))
	}
	return sub
}
