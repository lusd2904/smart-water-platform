package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/groundwater"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t67-groundwater", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "supply", "report"))
		groundwater.Register(g, h.DB)
	})
}
