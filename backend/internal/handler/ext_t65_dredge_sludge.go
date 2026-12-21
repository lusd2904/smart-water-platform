package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/dredgesludge"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t65-dredge", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "hydro", "wwtp"))
		dredgesludge.Register(g, h.DB)
	})
}
