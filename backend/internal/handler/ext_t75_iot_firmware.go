package handler

import (
	"github.com/gin-gonic/gin"
	"swplatform/internal/domain/iotfirmware"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		iotfirmware.Register(a.Group("/biz/t75-iot-firmware", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("iot", "equip", "data")), h.DB)
	})
}
