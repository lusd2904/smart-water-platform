package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/equipcalib"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t78-equip-calib", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "iot", "report"))
		equipcalib.Register(g, h.DB)
	})
}
