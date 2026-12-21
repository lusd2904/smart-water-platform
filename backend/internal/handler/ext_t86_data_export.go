package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/dataexport"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t86-data-export", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("data", "config", "system"))
		dataexport.Register(g, h.DB)
	})
}
