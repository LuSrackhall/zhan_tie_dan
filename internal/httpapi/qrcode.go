package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/skip2/go-qrcode"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
)

// handleQRCode 生成指向手机入口 http://<lan-ip>:<port>/m 的二维码 PNG。
// 响应头 X-Mobile-URL 携带二维码内容，便于桌面页展示地址文本；
// 多网卡机器上 X-Mobile-URLs 额外携带全部候选入口地址（首选在前，逗号
// 分隔），供桌面页在扫码不通时提示用户核对网段。
// 启动时存在端口冲突则返回 503 port_conflict：冲突状态下服务只监听本机
// 回环，手机入口不可用。
// 管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleQRCode(w http.ResponseWriter, r *http.Request) {
	if s.portConflict != "" {
		detail := "端口被占用，手机扫码填单不可用"
		switch s.portConflict {
		case netbind.ConflictAlreadyRunning:
			detail = "凭证助手已在运行，手机扫码填单不可用"
		case netbind.ConflictPortInUse:
			detail = fmt.Sprintf("端口 %d 被占用，手机扫码填单不可用", s.configuredPort)
		}
		writeError(w, http.StatusServiceUnavailable, "port_conflict", detail)
		return
	}
	ip, err := s.lanIP()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "lan_unavailable", err.Error())
		return
	}
	url := netinfo.URLFor(ip, s.effectivePort)

	png, err := qrcode.Encode(url, qrcode.Medium, 512)
	if err != nil {
		s.logger.Error("生成二维码失败", "url", url, "error", err)
		writeError(w, http.StatusInternalServerError, "qrcode_failed", "二维码生成失败")
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Mobile-URL", url)
	w.Header().Set("X-Effective-Port", strconv.Itoa(s.effectivePort))
	if urls := s.mobileURLs(url); len(urls) > 1 {
		w.Header().Set("X-Mobile-URLs", strings.Join(urls, ","))
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(png)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

// mobileURLs 返回全部候选手机入口地址，首选地址（即二维码内容）排在最前，
// 其余按 netinfo 的推荐优先级排序。候选探测失败时只返回首选地址。
func (s *Server) mobileURLs(primary string) []string {
	urls := []string{primary}
	ips, err := s.lanIPs()
	if err != nil {
		return urls
	}
	seen := map[string]bool{primary: true}
	for _, ip := range ips {
		u := netinfo.URLFor(ip, s.effectivePort)
		if seen[u] {
			continue
		}
		seen[u] = true
		urls = append(urls, u)
	}
	return urls
}
