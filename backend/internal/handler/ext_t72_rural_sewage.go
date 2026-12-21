package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/ruralsewage"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		ruralsewage.Register(a.Group("/biz/t72-rural-sewage", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("rural", "drainage", "assess")), h.DB)
	})
}
