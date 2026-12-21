package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/eamwarranty"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t84-eam-warranty", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "material", "finance"))
		eamwarranty.Register(g, h.DB)
	})
}
