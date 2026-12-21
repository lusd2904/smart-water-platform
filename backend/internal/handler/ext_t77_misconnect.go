package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/misconnect"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t77-misconnect", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "safety", "report"))
		misconnect.Register(g, h.DB)
	})
}
