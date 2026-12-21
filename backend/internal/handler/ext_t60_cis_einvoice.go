package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/cisfin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t60-cis-fin", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "finance"))
		cisfin.NewHandler(h.DB).Register(g)
	})
}
