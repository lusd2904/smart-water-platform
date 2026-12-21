package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/cisinvoice"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t84-cis-invoice", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "finance", "work"))
		cisinvoice.Register(g, h.DB)
	})
}
