package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/piperehab"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t69-pipe-rehab", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "safety", "project"))
		piperehab.Register(g, h.DB)
	})
}
