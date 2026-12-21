package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/waterlab"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t63-source-protect", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "hydro", "report"))
		waterlab.Register(g, h.DB)
	})
}
