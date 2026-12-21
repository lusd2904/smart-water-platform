package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/budgetcap"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t82-budget-cap", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "project", "work"))
		budgetcap.Register(g, h.DB)
	})
}
