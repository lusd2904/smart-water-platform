package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/envdrill"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t70-env-drill", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "report"))
		envdrill.Register(g, h.DB)
	})
}
