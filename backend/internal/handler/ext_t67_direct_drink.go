package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/directdrink"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t67-direct-drink", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "report", "public"))
		directdrink.Register(g, h.DB)
	})
}
