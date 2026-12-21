package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/contractlaw"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		contractlaw.Register(a.Group("/biz/t72-contract-law", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("project", "finance", "assess")), h.DB)
		if h.DemoSeedEnabled() {
			_ = contractlaw.PolishDemoData(h.DB)
		}
	})
}
