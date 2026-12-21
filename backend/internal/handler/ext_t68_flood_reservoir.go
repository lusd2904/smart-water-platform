package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/floodreservoir"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t68-flood-reservoir", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "safety", "order"))
		floodreservoir.Register(g, h.DB)
	})
}
