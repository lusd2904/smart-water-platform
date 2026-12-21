package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hydrodrought"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t83-hydro-drought", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "supply", "rural"))
		hydrodrought.Register(g, h.DB)
	})
}
