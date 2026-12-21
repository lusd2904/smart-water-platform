package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/watershedbio"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t66-algae-eco", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "drainage", "report"))
		watershedbio.Register(g, h.DB)
	})
}
