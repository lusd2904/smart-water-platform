package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/contractorhse"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t76-contractor-hse", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "project", "assess"))
		contractorhse.Register(g, h.DB)
	})
}
