package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/spareparts"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t72-spare-parts", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "material"))
		spareparts.Register(g, h.DB)
	})
}
