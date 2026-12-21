package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/meterverify"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t72-meter-verify", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("cis", "supply"))
		meterverify.Register(g, h.DB)
	})
}
