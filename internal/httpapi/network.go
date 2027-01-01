package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/LuSrackhall/zhan_tie_dan/internal/cloudredir"
	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
)

// networkSettingJSON 是 GET/PUT /api/settings/network 的响应体：
// port 是配置端口（保存后立即反映新值），effective_port 是当前实际监听端口，
// restart_required 表示配置端口与生效端口不一致（需重启应用），cloud_redirect
// 是「云端跳转二维码」开关（每工作目录独立），cloud_redirect_base_url 是
// 用户自建云端跳转 Worker 的基地址（未配置为空），cloud_redirect_url 仅在
// 开启时返回，cloud_redirect_error 是最近一次云端上报的错误文本（空表示正常）。
type networkSettingJSON struct {
	Port                 int    `json:"port"`
	EffectivePort        int    `json:"effective_port"`
	PortSource           string `json:"port_source"`
	RestartRequired      bool   `json:"restart_required"`
	CloudRedirect        bool   `json:"cloud_redirect"`
	CloudRedirectBaseURL string `json:"cloud_redirect_base_url"`
	CloudRedirectURL     string `json:"cloud_redirect_url,omitempty"`
	CloudRedirectError   string `json:"cloud_redirect_error,omitempty"`
}

// setNetworkPortRequest 是 PUT /api/settings/network 的请求体：port、
// cloud_redirect 与 cloud_redirect_base_url 均可选（至少一个），缺省字段不动。
type setNetworkPortRequest struct {
	Port                 *int    `json:"port"`
	CloudRedirect        *bool   `json:"cloud_redirect"`
	CloudRedirectBaseURL *string `json:"cloud_redirect_base_url"`
}

// networkSetting 组装当前网络设置响应。
func (s *Server) networkSetting() networkSettingJSON {
	port := s.settings.Port()
	out := networkSettingJSON{
		Port:                 port,
		EffectivePort:        s.effectivePort,
		PortSource:           s.portSource,
		RestartRequired:      s.portSource == config.PortSourceConfig && port != s.effectivePort,
		CloudRedirect:        s.settings.CloudRedirect(),
		CloudRedirectBaseURL: s.settings.CloudRedirectBaseURL(),
	}
	if out.CloudRedirect {
		if token := s.settings.CloudToken(); token != "" && out.CloudRedirectBaseURL != "" {
			out.CloudRedirectURL = cloudredir.URL(out.CloudRedirectBaseURL, token)
		}
		if s.cloudRedirectError != nil {
			out.CloudRedirectError = s.cloudRedirectError()
		}
	}
	return out
}

// handleGetNetworkSetting 返回配置端口、生效端口、来源、是否需要重启与
// 云端跳转二维码设置。管理类接口：仅本机可访问。
func (s *Server) handleGetNetworkSetting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.networkSetting())
}

// handleSetNetworkSetting 校验并保存 HTTP 端口与云端跳转二维码开关到
// config.json。管理类接口：仅本机可访问；PUT 走既有 Content-Type 守卫。
// 环境变量 ZTD_HTTP_PORT 只覆盖端口：带 port 的请求返回 409 env_override 且
// 不写文件，只改 cloud_redirect 的请求不受影响。保存成功后会调用
// OnNetworkSettingChanged。
func (s *Server) handleSetNetworkSetting(w http.ResponseWriter, r *http.Request) {
	var req setNetworkPortRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Port == nil && req.CloudRedirect == nil && req.CloudRedirectBaseURL == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求需包含 port、cloud_redirect 或 cloud_redirect_base_url")
		return
	}
	// 先对全部字段做无副作用预校验，避免 port 已写盘而后续字段 400 返回。
	if req.Port != nil {
		if *req.Port < config.MinHTTPPort || *req.Port > config.MaxHTTPPort {
			writeError(w, http.StatusBadRequest, "invalid_port",
				fmt.Sprintf("端口不合法：%d（应为 %d–%d）", *req.Port, config.MinHTTPPort, config.MaxHTTPPort))
			return
		}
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
	}
	if req.CloudRedirectBaseURL != nil && strings.TrimSpace(*req.CloudRedirectBaseURL) != "" {
		if _, err := cloudredir.NormalizeBaseURL(*req.CloudRedirectBaseURL); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cloud_redirect_base_url", err.Error())
			return
		}
	}
	if req.CloudRedirect != nil && *req.CloudRedirect {
		effectiveBase := s.settings.CloudRedirectBaseURL()
		if req.CloudRedirectBaseURL != nil {
			effectiveBase = strings.TrimSpace(*req.CloudRedirectBaseURL)
		}
		if effectiveBase == "" {
			writeError(w, http.StatusBadRequest, "cloud_redirect_base_url_required",
				"未配置云端跳转服务地址：请先填写云端跳转服务地址（你的 Cloudflare Worker 域名）")
			return
		}
	}
	if req.Port != nil {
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
	if req.CloudRedirectBaseURL != nil {
		if err := s.settings.SetCloudRedirectBaseURL(*req.CloudRedirectBaseURL); err != nil {
			if errors.Is(err, cloudredir.ErrInvalidBaseURL) {
				writeError(w, http.StatusBadRequest, "invalid_cloud_redirect_base_url", err.Error())
				return
			}
			s.logger.Error("保存云端跳转服务地址失败", "error", err)
			writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存云端跳转服务地址失败")
			return
		}
	}
	if req.CloudRedirect != nil {
		if err := s.settings.SetCloudRedirect(*req.CloudRedirect); err != nil {
			if errors.Is(err, config.ErrCloudRedirectBaseURLRequired) {
				writeError(w, http.StatusBadRequest, "cloud_redirect_base_url_required", err.Error())
				return
			}
			s.logger.Error("保存云端跳转设置失败", "error", err)
			writeError(w, http.StatusInternalServerError, "settings_save_failed", "保存云端跳转设置失败")
			return
		}
	}
	if s.onNetworkSettingChanged != nil {
		s.onNetworkSettingChanged()
	}
	writeJSON(w, http.StatusOK, s.networkSetting())
}
