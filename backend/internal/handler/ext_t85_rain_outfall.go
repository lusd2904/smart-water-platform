package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/rainoutfall"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t85-rain-outfall", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "safety", "report"))
		rainoutfall.Register(g, h.DB)
	})
}
