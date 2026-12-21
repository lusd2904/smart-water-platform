package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/waterinstall"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		waterinstall.Register(a.Group("/biz/t74-water-install", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("order", "report", "hydro")), h.DB)
	})
}
