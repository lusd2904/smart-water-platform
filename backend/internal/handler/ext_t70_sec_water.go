package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/secwater"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t70-sec-water", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "order"))
		secwater.Register(g, h.DB)
	})
}
