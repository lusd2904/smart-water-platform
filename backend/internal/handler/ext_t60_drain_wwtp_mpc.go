package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/drainmpc"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		d := drainmpc.NewHandler(h.DB)
		d.RegisterDrain(a.Group("/biz/t60-drain-mpc", h.bizAudit(), h.bizLoad(), bizMenuGuard("drainage")))
		d.RegisterWWTP(a.Group("/biz/t60-wwtp-mpc", h.bizAudit(), h.bizLoad(), bizMenuGuard("wwtp")))
	})
}
