package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/dataarch"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t83-data-arch", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("data", "config", "system"))
		dataarch.Register(g, h.DB)
	})
}
