package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/occhealth"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t73-occ-health", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "assess"))
		occhealth.Register(g, h.DB)
	})
}
