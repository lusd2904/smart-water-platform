package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/smartmeter"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t64-smart-meter", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "supply", "iot"))
		smartmeter.Register(g, h.DB)
		if h.DemoSeedEnabled() {
			_ = smartmeter.PolishDemoData(h.DB)
		}
	})
}
