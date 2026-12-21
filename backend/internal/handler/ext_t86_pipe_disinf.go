package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/pipedisinf"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t86-pipe-disinf", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "equip", "report"))
		pipedisinf.Register(g, h.DB)
	})
}
