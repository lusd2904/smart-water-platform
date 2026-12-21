package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/rainstorage"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t73-rain-storage", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "safety"))
		rainstorage.Register(g, h.DB)
	})
}
