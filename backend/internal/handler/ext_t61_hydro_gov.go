package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hydrogov"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t61-hydro-gov", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("hydro", "rural"))
		hydrogov.Handler{DB: h.DB}.Register(g)
	})
}
