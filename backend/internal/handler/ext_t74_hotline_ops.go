package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hotlineops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t74-hotline-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("public", "report", "service"))
		if h.DemoSeedEnabled() {
			_ = hotlineops.PolishDemoData(h.DB)
		}
		hotlineops.Register(g, h.DB)
	})
}
