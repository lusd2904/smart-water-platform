package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/mbrmaint"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t86-mbr-maint", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "equip", "report"))
		mbrmaint.Register(g, h.DB)
	})
}
