package httpapi

import "net/http"

// DesktopAssetHandler 适配 Wails 的进程内资产通道（application.AssetOptions.Handler）。
// 该通道只对桌面 webview 自身的文档可达，从不绑定 TCP 套接字，因此到达这里的
// 请求按构造即为本机请求。
//
// Wails v3 会丢弃 webview 套接字地址，并把这类请求的 RemoteAddr 伪造成
// 192.0.2.1:1234（RFC 5737 TEST-NET）。若不做处理，桌面窗口里对管理类接口
// （列表、作废、二维码）的调用会被管理守卫以 loopback_required 拒绝。包装层
// 只在这条进程内通道上把 RemoteAddr 规范为回环地址（该通道的 Host 是
// localhost/wails.localhost，已在管理守卫的 Host 白名单内）；真实网络请求
// 仍走 TCP 监听，管理守卫按原始地址校验局域网访问限制，不受影响。
func DesktopAssetHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Clone，避免修改资产服务器持有的请求对象。
		r = r.Clone(r.Context())
		r.RemoteAddr = "127.0.0.1:0"
		next.ServeHTTP(w, r)
	})
}
