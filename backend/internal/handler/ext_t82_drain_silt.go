package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/drainsilt"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t82-drain-silt", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "safety", "report"))
		drainsilt.Register(g, h.DB)
	})
}
