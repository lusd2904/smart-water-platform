package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/damtelemetry"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t79-dam-telemetry", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("data", "hydro", "iot"))
		damtelemetry.Register(g, h.DB)
	})
}
