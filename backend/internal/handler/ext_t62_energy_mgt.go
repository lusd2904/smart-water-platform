package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/energymgt"
	mw "swplatform/internal/middleware"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/t62-energy-mgt", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("finance", "wwtp", "supply"))
		g.Use(func(c *gin.Context) { c.Set("energymgt.plant_ids", mw.Get(c).PlantIDs); c.Next() })
		d := &energymgt.Handler{DB: h.DB}
		d.Register(g)
	})
}
