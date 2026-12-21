package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/smartfleet"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t63-fleet", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "order", "safety"))
		smartfleet.Register(g, h.DB)
		if h.DemoSeedEnabled() {
			_ = smartfleet.PolishDemoData(h.DB)
		}
	})
}
