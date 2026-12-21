package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/fixedasset"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t73-fixed-asset", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "project", "equip"))
		fixedasset.Register(g, h.DB)
	})
}
