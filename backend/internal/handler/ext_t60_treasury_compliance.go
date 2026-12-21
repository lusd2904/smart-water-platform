package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/groupgov"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		base := a.Group("/biz", h.bizAudit(), h.bizLoad())
		group := groupgov.NewHandler(h.DB)
		group.RegisterTreasury(base.Group("/t60-treasury", bizMenuGuardAny("finance", "project")))
		group.RegisterHazchem(base.Group("/t60-hazchem", bizMenuGuard("safety")))
		group.RegisterCompliance(base.Group("/t60-compliance", bizMenuGuard("system")))
	})
}
