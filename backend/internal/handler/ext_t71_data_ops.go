package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/dataops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		dataops.Register(a.Group("/biz/t71-data-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("data", "system")), h.DB)
	})
}
