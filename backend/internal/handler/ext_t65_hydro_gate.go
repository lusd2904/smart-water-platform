package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hydrogate"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t65-hydro-gate", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "drainage", "iot"))
		hydrogate.Register(g, h.DB)
	})
}
