package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/authseal"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t81-auth-seal", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("system", "work", "finance"))
		authseal.Register(g, h.DB)
	})
}
