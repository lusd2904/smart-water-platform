package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/limsqc"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		_ = limsqc.EnsureSchema(h.DB)
		limsqc.Register(a.Group("/biz/t62-lims-qc", h.bizAudit(), h.bizLoad(), bizMenuGuard("report")), h.DB)
	})
}
