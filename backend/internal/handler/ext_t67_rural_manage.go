package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralrevital"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t67-rural-manage", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "assess", "finance"))
		ruralrevital.Register(g, h.DB)
	})
}
