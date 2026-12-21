package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/pipelineops"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		pipelineops.Register(a.Group("/biz/t64-pipeline-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("project", "supply", "drainage")), h.DB)
	})
}
