package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralsource"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t85-rural-source", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "supply", "safety"))
		ruralsource.Register(g, h.DB)
	})
}
