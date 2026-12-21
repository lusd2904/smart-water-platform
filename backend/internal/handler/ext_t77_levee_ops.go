package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/leveeops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t77-levee-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "safety", "report"))
		leveeops.Register(g, h.DB)
	})
}
