package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/smartvalve"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t68-smart-valve", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "equip", "order"))
		smartvalve.Register(g, h.DB)
	})
}
