package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/seawaterdesal"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t66-desalination", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("supply", "wwtp", "equip"))
		seawaterdesal.Register(g, h.DB)
	})
}
