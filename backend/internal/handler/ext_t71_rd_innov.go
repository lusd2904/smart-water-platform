package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/rdinnov"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t71-rd-innov", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("assess", "project", "finance"))
		if h.DemoSeedEnabled() {
			_ = rdinnov.PolishDemoData(h.DB)
		}
		rdinnov.Register(g, h.DB)
	})
}
