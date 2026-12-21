package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/privgrant"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t84-priv-grant", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("system", "safety", "work"))
		privgrant.Register(g, h.DB)
	})
}
