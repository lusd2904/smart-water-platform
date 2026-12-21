package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/aivoiceops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t85-ai-voice", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("public", "config", "system"))
		aivoiceops.Register(g, h.DB)
	})
}
