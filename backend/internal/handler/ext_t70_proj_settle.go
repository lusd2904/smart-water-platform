package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/projsettle"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t70-proj-settle", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("project", "finance"))
		(&projsettle.Handler{DB: h.DB}).Register(g)
	})
}
