package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/knowledgebase"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t76-knowledge-base", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("config", "public", "data"))
		knowledgebase.Register(g, h.DB)
	})
}
