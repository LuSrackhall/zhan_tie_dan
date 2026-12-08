package httpapi

import (
	"net/http"

	"github.com/LuSrackhall/zhan_tie_dan/internal/version"
)

// handleAppInfo 返回程序版本（GET /api/app/info）。管理类接口：仅本机可访问。
func (s *Server) handleAppInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"version": version.Display()})
}
