package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/customerbi"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t63-key-customer", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "supply", "finance"))
		customerbi.Register(g, h.DB, h.DemoSeedEnabled())
	})
}
