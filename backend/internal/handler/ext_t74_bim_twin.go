package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/bimtwin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		bimtwin.Register(a.Group("/biz/t74-bim-twin", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("project", "equip", "data")), h.DB)
	})
}
