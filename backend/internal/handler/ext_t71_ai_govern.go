package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/aigovern"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t71-ai-govern", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("config", "data", "system"))
		aigovern.Register(g, h.DB)
		if h.DemoSeedEnabled() {
			_ = aigovern.PolishDemoData(h.DB)
		}
	})
}
