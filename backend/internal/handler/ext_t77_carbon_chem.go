package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/carbonchem"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t77-carbon-chem", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "material", "report"))
		carbonchem.Register(g, h.DB)
	})
}
