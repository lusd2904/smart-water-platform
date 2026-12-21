package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/pumphealth"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t64-pump-health", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "supply", "wwtp"))
		pumphealth.Register(g, h.DB)
	})
}
