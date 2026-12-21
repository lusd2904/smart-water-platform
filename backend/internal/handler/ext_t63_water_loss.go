package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/waterloss"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t63-water-loss", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "order", "cis"))
		waterloss.Register(g, h.DB)
	})
}
