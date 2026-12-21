package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/watersafety"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		_ = watersafety.EnsureSchema(h.DB)
		g := a.Group("/biz/t64-water-safety", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "report", "public"))
		watersafety.Register(g, h.DB)
		if h.DemoSeedEnabled() {
			_ = watersafety.PolishDemoData(h.DB)
		}
	})
}
