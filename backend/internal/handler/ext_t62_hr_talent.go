package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hrtalent"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t62-hr-talent", h.bizAudit(), h.bizLoad(), bizMenuGuard("assess"))
		hrtalent.Register(g, h.DB, h.DemoSeedEnabled())
	})
}
