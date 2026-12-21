package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hsefire"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t81-hse-fire", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "work", "report"))
		hsefire.Register(g, h.DB)
	})
}
