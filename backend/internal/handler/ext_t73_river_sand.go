package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/riversand"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t73-river-sand", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "drainage"))
		riversand.Register(g, h.DB)
	})
}
