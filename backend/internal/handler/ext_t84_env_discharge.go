package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/envdischarge"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t84-env-discharge", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "report", "wwtp"))
		envdischarge.Register(g, h.DB)
	})
}
