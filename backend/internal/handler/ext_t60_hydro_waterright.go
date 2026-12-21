package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/hydromodel"
	mw "swplatform/internal/middleware"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		d := &hydromodel.Handler{DB: h.DB}
		plants := func(c *gin.Context) { c.Set("hydromodel.plant_ids", mw.Get(c).PlantIDs); c.Next() }
		hydro := a.Group("/biz/t60-hydro-model", h.bizAudit(), h.bizLoad(), bizMenuGuard("hydro"), plants)
		d.RegisterHydro(hydro)
		rural := a.Group("/biz/t60-rural-county", h.bizAudit(), h.bizLoad(), bizMenuGuard("rural"), plants)
		d.RegisterRural(rural)
	})
}
