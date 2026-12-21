package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/openapigov"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t80-open-api", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("data", "config", "system"))
		openapigov.Register(g, h.DB)
	})
}
