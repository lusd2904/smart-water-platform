package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/pipeasset"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		pipeasset.RegisterRoutes(a.Group("/biz/t62-pipe-asset", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("material", "equip")), h.DB)
		if h.DemoSeedEnabled() {
			_ = pipeasset.PolishDemoData(h.DB)
		}
	})
}
