package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/indsewage"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t71-ind-sewage", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "drainage", "report"))
		indsewage.Register(g, h.DB)
	})
}
