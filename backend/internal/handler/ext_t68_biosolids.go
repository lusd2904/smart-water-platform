package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/biosolids"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t68-biosolids", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "safety", "report"))
		biosolids.Register(g, h.DB)
	})
}
