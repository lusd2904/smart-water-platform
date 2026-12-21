package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/openplatform"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		api := openplatform.NewHandler(h.DB)
		data := a.Group("/biz/t60-data-asset", h.bizAudit(), h.bizLoad(), bizMenuGuard("data"))
		api.RegisterAssetRoutes(data)
		open := a.Group("/biz/t60-openapi", h.bizAudit(), h.bizLoad(), bizMenuGuard("data"))
		api.RegisterOpenRoutes(open)
		ai := a.Group("/biz/t60-ai-ops", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("config", "iot"))
		api.RegisterAIRoutes(ai)
	})
}
