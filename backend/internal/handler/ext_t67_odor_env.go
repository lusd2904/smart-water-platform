package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/odorcontrol"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t67-odor-env", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "safety", "report"))
		odorcontrol.Register(g, h.DB)
	})
}
