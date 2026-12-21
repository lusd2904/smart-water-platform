package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/aiagentops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t82-ai-agent", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("config", "public", "system"))
		aiagentops.Register(g, h.DB)
	})
}
