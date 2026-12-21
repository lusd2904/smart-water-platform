package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/groupfinance"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t66-cap-finance", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "project", "assess"))
		groupfinance.Register(g, h.DB)
	})
}
