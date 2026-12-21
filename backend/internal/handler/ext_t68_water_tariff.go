package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/watertariff"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t68-water-tariff", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "finance", "public"))
		watertariff.Register(g, h.DB)
	})
}
