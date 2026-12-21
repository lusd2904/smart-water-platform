package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hydropower"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t79-hydro-power", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "finance", "report"))
		hydropower.Register(g, h.DB)
	})
}
