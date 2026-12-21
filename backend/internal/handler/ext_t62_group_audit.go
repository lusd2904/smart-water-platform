package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/grpaudit"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t62-group-audit", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "system"))
		grpaudit.RegisterRoutes(g, h.DB)
	})
}
