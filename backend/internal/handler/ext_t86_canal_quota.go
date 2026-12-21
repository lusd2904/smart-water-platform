package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/canalquota"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t86-canal-quota", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "rural", "report"))
		canalquota.Register(g, h.DB)
	})
}
