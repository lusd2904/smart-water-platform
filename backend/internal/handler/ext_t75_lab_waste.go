package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/labwaste"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		labwaste.Register(a.Group("/biz/t75-lab-waste", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("wwtp", "report", "safety")), h.DB)
	})
}
