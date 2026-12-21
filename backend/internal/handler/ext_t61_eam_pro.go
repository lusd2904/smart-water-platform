package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/eampro"
)

func init() { AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT61EamPro(a) }) }
func (h *H) registerT61EamPro(a *gin.RouterGroup) {
	g := a.Group("/biz/t61-eam-pro", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "material"))
	eampro.RegisterRoutes(g, h.DB)
}
