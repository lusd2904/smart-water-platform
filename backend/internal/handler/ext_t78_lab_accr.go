package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/labaccr"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t78-lab-accr", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("report", "wwtp", "supply"))
		labaccr.Register(g, h.DB)
	})
}
