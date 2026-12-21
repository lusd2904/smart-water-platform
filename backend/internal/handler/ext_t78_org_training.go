package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/orgtraining"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t78-org-training", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("assess", "safety", "work"))
		orgtraining.Register(g, h.DB)
	})
}
