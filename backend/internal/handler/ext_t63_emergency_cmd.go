package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/emergencycmd"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t63-emergency", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("safety", "hydro", "drainage"))
		emergencycmd.Register(g, h.DB)
	})
}
