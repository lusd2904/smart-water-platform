package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/supplydeep"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t61-supply-deep", h.bizAudit(), h.bizLoad(), bizMenuGuard("supply"))
		supplydeep.RegisterRoutes(g, h.DB)
	})
}
