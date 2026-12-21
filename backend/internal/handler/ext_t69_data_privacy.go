package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/dataprivacy"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t69-data-privacy", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("data", "system", "config"))
		dataprivacy.Register(g, h.DB)
	})
}
