// Package netbind 按运行模式选择本机 HTTP 服务的监听方式：桌面模式固定
// 使用配置端口，被占用时只回落到本机回环临时端口并报告冲突类型；headless
// 模式保留原有的端口顺延行为。
package netbind

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"
)

// 端口冲突类型（/api/app/info 与 /api/settings/network 的 port_conflict）。
const (
	// ConflictPortInUse 表示配置端口被其它程序占用。
	ConflictPortInUse = "port_in_use"
	// ConflictAlreadyRunning 表示占用者就是本应用的另一实例。
	ConflictAlreadyRunning = "already_running"
	// ConflictPortConflictWorkdir 表示配置端口与另一个已绑定工作目录冲突。
	ConflictPortConflictWorkdir = "port_conflict_workdir"
)

// 应用签名响应头：healthz 携带固定值，用于区分「本应用已在运行」与
// 「端口被其它程序占用」。
const (
	// AppSignatureHeader 是健康检查响应头名称。
	AppSignatureHeader = "X-App-Signature"
	// AppSignatureValue 是本应用的签名值。
	AppSignatureValue = "zhan-tie-dan"
	// DataDirIDHeader 是健康检查响应头里的数据目录指纹。
	DataDirIDHeader = "X-Data-Dir-ID"
)

// probeTimeout 是探测占用者是否为本应用的超时时间。
const probeTimeout = 500 * time.Millisecond

// Listen 按模式决定监听行为。
//
// desktop=true：先绑定 0.0.0.0:<configured>；失败时探测 127.0.0.1:<configured>
// 的 /healthz（500ms 超时，响应头 X-App-Signature 匹配本应用且
// X-Data-Dir-ID 指纹等于当前数据目录 dataDirID），区分 already_running /
// port_in_use；两种情况都改绑 127.0.0.1:0 并返回对应 conflict，仅本机桌面
// 窗口可用。签名匹配但指纹不同（另一套数据的实例占着端口）按 port_in_use 报。
//
// desktop=false：从 configured 起依次尝试 10 个端口（0.0.0.0），全部失败
// 时返回错误。
func Listen(configured int, desktop bool, dataDirID string) (ln net.Listener, conflict string, err error) {
	if configured < 1 || configured > 65535 {
		return nil, "", fmt.Errorf("端口不合法：%d（应为 1–65535）", configured)
	}
	if desktop {
		// 显式 tcp4：macOS 上 net.Listen("tcp", "0.0.0.0:...") 会退化为 IPv6
		// wildcard，与其它程序的 IPv4 监听可共存，导致漏报端口冲突；手机入口
		// 本身只使用 IPv4 局域网地址。
		listener, listenErr := net.Listen("tcp4", bindAddr("0.0.0.0", configured))
		if listenErr == nil {
			return listener, "", nil
		}
		conflict = probeConflict(configured, dataDirID)
		listener, loopbackErr := net.Listen("tcp4", "127.0.0.1:0")
		if loopbackErr != nil {
			return nil, "", fmt.Errorf("配置端口 %d 已被占用（%s），且无法监听本机回环临时端口：%w",
				configured, conflict, loopbackErr)
		}
		return listener, conflict, nil
	}

	const fallbackSpan = 10
	var lastErr error
	for port := configured; port < configured+fallbackSpan && port <= 65535; port++ {
		listener, listenErr := net.Listen("tcp4", bindAddr("0.0.0.0", port))
		if listenErr == nil {
			return listener, "", nil
		}
		lastErr = listenErr
	}
	lastPort := configured + fallbackSpan - 1
	if lastPort > 65535 {
		lastPort = 65535
	}
	return nil, "", fmt.Errorf("无法监听本机端口 %d–%d：%w", configured, lastPort, lastErr)
}

// ListenExact 只尝试绑定 0.0.0.0:<port>（每工作目录业务服务用）：成功返回
// listener；失败原样返回错误，不回落 127.0.0.1:0、不改端口。
func ListenExact(port int) (net.Listener, error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("端口不合法：%d（应为 1–65535）", port)
	}
	return net.Listen("tcp4", bindAddr("0.0.0.0", port))
}

// ProbeHealth 读取 127.0.0.1:<port>/healthz 的 X-App-Signature 与
// X-Data-Dir-ID 响应头；不可达时返回空串。
func ProbeHealth(port int) (signature, dataDirID string) {
	client := http.Client{Timeout: probeTimeout}
	resp, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/healthz")
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	return resp.Header.Get(AppSignatureHeader), resp.Header.Get(DataDirIDHeader)
}

// probeConflict 探测配置端口的占用者是否为本应用的另一实例：
// X-App-Signature 匹配且 X-Data-Dir-ID 指纹等于当前数据目录才是
// already_running；签名匹配但指纹不同（另一套数据的实例）是 port_in_use。
func probeConflict(port int, dataDirID string) string {
	signature, gotDataDirID := ProbeHealth(port)
	if signature != AppSignatureValue {
		return ConflictPortInUse
	}
	if dataDirID != "" && gotDataDirID != dataDirID {
		return ConflictPortInUse
	}
	return ConflictAlreadyRunning
}

// bindAddr 组装监听地址。
func bindAddr(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
