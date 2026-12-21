package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralpipe"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		ruralpipe.Register(a.Group("/biz/t74-rural-pipe", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "report", "hydro")), h.DB)
	})
}
