package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/citizenplus"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		citizenplus.RegisterBiz(h.DB, a.Group("/biz/t61-citizen", h.bizAudit(), h.bizLoad(), bizMenuGuard("public")))
	})
	AddPublicRoutes(func(h *H, p *gin.RouterGroup) { citizenplus.RegisterPublic(h.DB, p.Group("/t61")) })
}
