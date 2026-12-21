package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ciscredit"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t81-cis-credit", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "finance", "work"))
		ciscredit.Register(g, h.DB)
	})
}
