package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/sludgegas"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t79-sludge-gas", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "safety", "report"))
		sludgegas.Register(g, h.DB)
	})
}
