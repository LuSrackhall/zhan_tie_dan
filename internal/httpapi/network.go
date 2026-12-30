package httpapi

import (
	"errors"
	"net/http"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

// networkSettingJSON 是 GET/PUT /api/settings/network 的响应体：
// port 是配置端口（保存后立即反映新值），effective_port 是当前实际监听端口，
// restart_required 表示配置端口与生效端口不一致（需重启应用），mdns 是
// 「使用 mDNS 主机名」开关（每工作目录独立，保存即生效），mdns_active 是
// 进程级 mDNS 广播是否正在运行，mdns_error 是最近一次启动失败原因（无错为
// 空串；广播未运行时前端据此提示并回退 IP 地址）。
type networkSettingJSON struct {
	Port            int    `json:"port"`
	EffectivePort   int    `json:"effective_port"`
	PortSource      string `json:"port_source"`
	RestartRequired bool   `json:"restart_required"`
	MDNS            bool   `json:"mdns"`
	MDNSActive      bool   `json:"mdns_active"`
	MDNSError       string `json:"mdns_error"`
}

// setNetworkPortRequest 是 PUT /api/settings/network 的请求体：port 与 mdns
// 均可选（至少一个），缺省字段不动。
type setNetworkPortRequest struct {
	Port *int  `json:"port"`
	MDNS *bool `json:"mdns"`
}

// networkSetting 组装当前网络设置响应。
func (s *Server) networkSetting() networkSettingJSON {
	port := s.settings.Port()
	mdnsActive, mdnsErr := s.mdnsStatus()
	return networkSettingJSON{
		Port:            port,
		EffectivePort:   s.effectivePort,
		PortSource:      s.portSource,
		RestartRequired: s.portSource == config.PortSourceConfig && port != s.effectivePort,
		MDNS:            s.settings.MDNS(),
		MDNSActive:      mdnsActive,
		MDNSError:       mdnsErr,
	}
}

// handleGetNetworkSetting 返回配置端口、生效端口、来源、是否需要重启与
// mDNS 开关。管理类接口：仅本机可访问。
func (s *Server) handleGetNetworkSetting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.networkSetting())
}

// handleSetNetworkSetting 校验并保存 HTTP 端口与 mDNS 开关到 config.json。
// 管理类接口：仅本机可访问；PUT 走既有 Content-Type 守卫。
// 环境变量 ZTD_HTTP_PORT 只覆盖端口：带 port 的请求返回 409 env_override 且
// 不写文件，只改 mdns 的请求不受影响。保存成功后会调用 OnNetworkSettingChanged。
func (s *Server) handleSetNetworkSetting(w http.ResponseWriter, r *http.Request) {
	var req setNetworkPortRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Port == nil && req.MDNS == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求需包含 port 或 mdns")
		return
	}
	if req.Port != nil {
		if s.portSource == config.PortSourceEnv {
			writeError(w, http.StatusConflict, "env_override",
				"端口由环境变量 ZTD_HTTP_PORT 指定，界面不可修改")
			return
		}
		if s.workdirs != nil {
			for _, st := range s.workdirs.List() {
				if !sameDataDir(st.Path, s.cfg.DataDir) && st.ConfiguredPort == *req.Port {
					writeError(w, http.StatusConflict, "port_conflict_workdir",
						"与工作目录「"+st.Name+"」的端口冲突，请改另一个端口")
					return
				}
			}
		}
		if err := s.settings.SetPort(*req.Port); err != nil {
			if errors.Is(err, config.ErrInvalidPort) {
				writeError(w, http.StatusBadRequest, "invalid_port", err.Error())
				return
			}
			s.logger.Error("保存端口失败", "error", err)
			writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存端口失败")
			return
		}
	}
	if req.MDNS != nil {
		if err := s.settings.SetMDNS(*req.MDNS); err != nil {
			s.logger.Error("保存 mDNS 设置失败", "error", err)
			writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存 mDNS 设置失败")
			return
		}
	}
	if s.onNetworkSettingChanged != nil {
		s.onNetworkSettingChanged()
	}
	writeJSON(w, http.StatusOK, s.networkSetting())
}
