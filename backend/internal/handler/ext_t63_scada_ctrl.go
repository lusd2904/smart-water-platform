package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/scadactrl"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		scadactrl.Register(a.Group("/biz/t63-scada-ctrl", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "wwtp", "iot")), h.DB)
	})
}
