package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/wwtpenergy"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t83-wwtp-energy", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "finance", "report"))
		wwtpenergy.Register(g, h.DB)
	})
}
