package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/citizenopen"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t80-citizen-open", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("public", "work", "report"))
		citizenopen.Register(g, h.DB)
	})
}
