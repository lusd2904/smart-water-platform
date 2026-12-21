package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/projbid"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t80-proj-bid", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "project", "material"))
		projbid.Register(g, h.DB)
	})
}
