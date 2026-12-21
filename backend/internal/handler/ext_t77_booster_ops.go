package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/boosterops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t77-booster-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "equip", "report"))
		boosterops.Register(g, h.DB)
	})
}
