package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralmeter"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t76-rural-meter", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "cis", "report"))
		ruralmeter.Register(g, h.DB)
	})
}
