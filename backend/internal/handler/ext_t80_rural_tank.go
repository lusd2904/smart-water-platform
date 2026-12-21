package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruraltank"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t80-rural-tank", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "supply", "report"))
		ruraltank.Register(g, h.DB)
	})
}
