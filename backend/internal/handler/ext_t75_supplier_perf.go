package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/supplierperf"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		supplierperf.Register(a.Group("/biz/t75-supplier-perf", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("material", "equip", "supply")), h.DB)
	})
}
