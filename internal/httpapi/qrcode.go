package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/skip2/go-qrcode"

	"github.com/LuSrackhall/zhan_tie_dan/internal/netbind"
	"github.com/LuSrackhall/zhan_tie_dan/internal/netinfo"
	"github.com/LuSrackhall/zhan_tie_dan/internal/workstate"
)

// qrBlockedDetail 把工作目录业务服务状态映射为二维码不可用的 detail 文案。
func qrBlockedDetail(st workstate.ServiceState) string {
	switch st.State {
	case workstate.StatePortInUse:
		return fmt.Sprintf("端口 %d 被其它程序占用，手机扫码填单不可用", st.ConfiguredPort)
	case workstate.StatePortConflictWorkdir:
		return fmt.Sprintf("与工作目录「%s」的端口 %d 冲突，手机扫码填单不可用", st.ConflictWith, st.ConfiguredPort)
	case workstate.StateRestartRequired:
		return fmt.Sprintf("端口已改为 %d，当前服务仍用 %d，请重启此工作目录业务服务", st.ConfiguredPort, st.EffectivePort)
	case workstate.StateError:
		if st.ErrorDetail != "" {
			return st.ErrorDetail
		}
	}
	return "工作目录业务服务未运行，手机扫码填单不可用"
}

// handleQRCode 生成指向手机入口 http://<lan-ip>:<port>/m 的二维码 PNG。
// 开启 http.mdns 且 mDNS 广播正在运行时首选 http://zhan-tie-dan.local:<port>/m
// （仍需有 LAN IP 可广播，无候选时同 lan_unavailable）；广播未运行（启动失败
// 或未接线）时回退 IP 地址二维码，不静默给出手机无法解析的 hostname（失败
// 原因由 GET /api/settings/network 的 mdns_error 暴露，前端据此提示）。响应头
// X-Mobile-URL 携带二维码内容，便于桌面页展示地址文本；多网卡机器上
// X-Mobile-URLs 额外携带全部候选入口地址（首选在前，逗号分隔），供桌面页在
// 扫码不通时提示用户核对网段。
// 仅当该工作目录业务服务 state==running 且 effective==configured 时 200；
// 否则 503 port_conflict 并带 service_state/detail。
// 管理类接口：仅本机可访问（管理守卫在路由层）。
func (s *Server) handleQRCode(w http.ResponseWriter, r *http.Request) {
	if s.workdirs != nil {
		st, ok := s.workdirStateForPath(s.cfg.DataDir)
		if !ok || st.State != workstate.StateRunning || st.EffectivePort != st.ConfiguredPort {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error":         "port_conflict",
				"detail":        qrBlockedDetail(st),
				"service_state": st,
			})
			return
		}
	} else if s.portConflict != "" {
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
	var url string
	if s.settings != nil && s.settings.MDNS() {
		if active, _ := s.mdnsStatus(); active {
			ips, err := s.lanIPs()
			if err == nil && len(ips) == 0 {
				err = netinfo.ErrNoLAN
			}
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "lan_unavailable", err.Error())
				return
			}
			url = netinfo.URLForHost(netinfo.MDNSHostname, s.effectivePort)
		} else {
			// mDNS 广播未运行（如 5353 被占用、无组播网卡）：回退 IP 地址二维码。
			ip, err := s.lanIP()
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "lan_unavailable", err.Error())
				return
			}
			url = netinfo.URLFor(ip, s.effectivePort)
		}
	} else {
		ip, err := s.lanIP()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "lan_unavailable", err.Error())
			return
		}
		url = netinfo.URLFor(ip, s.effectivePort)
	}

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
