package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/supplychem"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t83-supply-chem", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "equip", "report"))
		supplychem.Register(g, h.DB)
	})
}
