package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/reclaimnet"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t65-reclaim-net", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "supply", "cis"))
		reclaimnet.Register(g, h.DB)
	})
}
