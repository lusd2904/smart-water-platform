package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/watertheft"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t78-water-theft", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "supply", "report"))
		watertheft.Register(g, h.DB)
	})
}
