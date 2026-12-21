package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/esgcarbon"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t65-esg-carbon", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "data", "report"))
		esgcarbon.Register(g, h.DB)
	})
}
