package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/chemstock"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t69-chem-stock", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("material", "safety", "equip"))
		chemstock.Register(g, h.DB)
	})
}
