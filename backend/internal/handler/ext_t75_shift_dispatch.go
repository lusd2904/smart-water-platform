package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/shiftdispatch"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		shiftdispatch.Register(a.Group("/biz/t75-shift-dispatch", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("dispatch", "report", "duty")), h.DB)
	})
}
