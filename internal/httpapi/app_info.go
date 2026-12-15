package httpapi

import (
	"net/http"

	"github.com/LuSrackhall/zhan_tie_dan/internal/config"
	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
)

// appInfoJSON 是 GET /api/app/info 的响应体：版本与运行态端口信息。
// lan_available 仅在无端口冲突时为 true（冲突时服务只监听本机回环）。
type appInfoJSON struct {
	Version        string `json:"version"`
	ConfiguredPort int    `json:"configured_port"`
	EffectivePort  int    `json:"effective_port"`
	PortSource     string `json:"port_source"`
	PortConflict   string `json:"port_conflict"`
	LANAvailable   bool   `json:"lan_available"`
	DataDirBound   bool   `json:"data_dir_bound"`
}

// handleAppInfo 返回程序版本与端口运行态（GET /api/app/info）。管理类接口：
// 仅本机可访问。
func (s *Server) handleAppInfo(w http.ResponseWriter, r *http.Request) {
	source := s.cfg.DataDirSource
	if source == "" {
		source = config.DataDirSourceDefault
	}
	writeJSON(w, http.StatusOK, appInfoJSON{
		Version:        version.Display(),
		ConfiguredPort: s.configuredPort,
		EffectivePort:  s.effectivePort,
		PortSource:     s.portSource,
		PortConflict:   s.portConflict,
		LANAvailable:   s.portConflict == "",
		DataDirBound:   source != config.DataDirSourceDefault,
	})
}
