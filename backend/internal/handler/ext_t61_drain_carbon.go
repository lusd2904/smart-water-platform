package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/draincarbon"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t61-drain-carbon", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "wwtp"))
		draincarbon.Register(g, h.DB)
	})
}
