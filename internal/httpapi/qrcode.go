package httpapi

import (
	"net/http"
	"strconv"

	"github.com/skip2/go-qrcode"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

// handleQRCode 生成指向手机入口 http://<lan-ip>:<port>/m 的二维码 PNG。
// 响应头 X-Mobile-URL 携带二维码内容，便于桌面页展示地址文本。
// 管理类接口：仅本机可访问（回环守卫在路由层）。
func (s *Server) handleQRCode(w http.ResponseWriter, r *http.Request) {
	ip, err := s.lanIP()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "lan_unavailable", err.Error())
		return
	}
	url := netinfo.URLFor(ip, s.cfg.HTTP.Port)

	png, err := qrcode.Encode(url, qrcode.Medium, 512)
	if err != nil {
		s.logger.Error("生成二维码失败", "url", url, "error", err)
		writeError(w, http.StatusInternalServerError, "qrcode_failed", "二维码生成失败")
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Mobile-URL", url)
	w.Header().Set("Content-Length", strconv.Itoa(len(png)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}
