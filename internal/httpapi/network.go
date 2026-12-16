package httpapi

import (
	"errors"
	"net/http"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

// networkSettingJSON 是 GET/PUT /api/settings/network 的响应体：
// port 是配置端口（保存后立即反映新值），effective_port 是当前实际监听端口，
// restart_required 表示配置端口与生效端口不一致（需重启应用）。
type networkSettingJSON struct {
	Port            int    `json:"port"`
	EffectivePort   int    `json:"effective_port"`
	PortSource      string `json:"port_source"`
	RestartRequired bool   `json:"restart_required"`
}

// setNetworkPortRequest 是 PUT /api/settings/network 的请求体。
type setNetworkPortRequest struct {
	Port int `json:"port"`
}

// networkSetting 组装当前网络设置响应。
func (s *Server) networkSetting() networkSettingJSON {
	port := s.settings.Port()
	return networkSettingJSON{
		Port:            port,
		EffectivePort:   s.effectivePort,
		PortSource:      s.portSource,
		RestartRequired: s.portSource == config.PortSourceConfig && port != s.effectivePort,
	}
}

// handleGetNetworkSetting 返回配置端口、生效端口、来源与是否需要重启。
// 管理类接口：仅本机可访问。
func (s *Server) handleGetNetworkSetting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.networkSetting())
}

// handleSetNetworkSetting 校验并保存 HTTP 端口到 config.json（重启后生效）。
// 管理类接口：仅本机可访问；PUT 走既有 Content-Type 守卫。
// 环境变量 ZTD_HTTP_PORT 覆盖时返回 409 env_override 且不写文件。
func (s *Server) handleSetNetworkSetting(w http.ResponseWriter, r *http.Request) {
	var req setNetworkPortRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if s.portSource == config.PortSourceEnv {
		writeError(w, http.StatusConflict, "env_override",
			"端口由环境变量 ZTD_HTTP_PORT 指定，界面不可修改")
		return
	}
	if s.workdirs != nil {
		for _, st := range s.workdirs.List() {
			if !sameDataDir(st.Path, s.cfg.DataDir) && st.ConfiguredPort == req.Port {
				writeError(w, http.StatusConflict, "port_conflict_workdir",
					"与工作目录「"+st.Name+"」的端口冲突，请改另一个端口")
				return
			}
		}
	}
	if err := s.settings.SetPort(req.Port); err != nil {
		if errors.Is(err, config.ErrInvalidPort) {
			writeError(w, http.StatusBadRequest, "invalid_port", err.Error())
			return
		}
		s.logger.Error("保存端口失败", "error", err)
		writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存端口失败")
		return
	}
	writeJSON(w, http.StatusOK, s.networkSetting())
}
