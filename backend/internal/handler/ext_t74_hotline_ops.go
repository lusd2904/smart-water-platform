package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hotlineops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		hotlineops.Register(a.Group("/biz/t74-hotline-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("public", "report", "cis")), h.DB)
	})
}
