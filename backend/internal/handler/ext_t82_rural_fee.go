package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralfee"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t82-rural-fee", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "finance", "cis"))
		ruralfee.Register(g, h.DB)
	})
}
