package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/waterinsure"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t76-water-insure", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "equip", "project"))
		waterinsure.Register(g, h.DB)
	})
}
