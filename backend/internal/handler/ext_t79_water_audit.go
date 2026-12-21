package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/wateraudit"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t79-water-audit", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "cis", "report"))
		wateraudit.Register(g, h.DB)
	})
}
