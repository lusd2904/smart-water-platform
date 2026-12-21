package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/supplymodel"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		_ = supplymodel.EnsureSchema(h.DB)
		g := a.Group("/biz/t60-supply-model", h.bizAudit(), h.bizLoad(), bizMenuGuard("supply"))
		supplymodel.RegisterRoutes(g, h.DB)
	})
}
