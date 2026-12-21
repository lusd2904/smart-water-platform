package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/publicnotice"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t69-water-public", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("public", "supply", "cis"))
		_ = publicnotice.EnsureSchema(h.DB)
		publicnotice.Register(g, h.DB)
	})
}
