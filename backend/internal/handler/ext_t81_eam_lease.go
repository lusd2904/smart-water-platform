package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/eamlease"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t81-eam-lease", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("equip", "material", "safety"))
		eamlease.Register(g, h.DB)
	})
}
