package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/stormsponge"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t66-sponge-flood", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "project", "safety"))
		stormsponge.Register(g, h.DB)
	})
}
