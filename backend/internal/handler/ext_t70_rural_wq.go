package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralwq"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		ruralwq.Register(a.Group("/biz/t70-rural-wq", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "report", "hydro")), h.DB)
	})
}
