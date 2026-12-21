package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/pppavail"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t85-ppp-avail", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "project", "work"))
		pppavail.Register(g, h.DB)
	})
}
