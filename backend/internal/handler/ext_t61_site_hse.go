package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/sitehse"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		sitehse.Register(a.Group("/biz/t61-site-hse", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("project", "safety")), h.DB, h.DemoSeedEnabled())
	})
}
