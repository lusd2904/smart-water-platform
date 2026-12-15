package handler

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"swplatform/pkg/resp"
)

// B1 已注册并迁移该业务权限；避免借用隐患整改/验收权限办理防汛启动单。
const t29fluFloodPermission = "safety.flood.edit"

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.t29fluRegisterBizFlood(a)
	})
}

func (h *H) t29fluRegisterBizFlood(a *gin.RouterGroup) {
	g := a.Group("/biz/drainage/flood", h.bizAudit(), h.bizLoad(), bizMenuGuard("safety"))
	bizR(g, "GET", "/grid-result", "防汛启动网格依据", h.t29fluGridResult)
	bizR(g, "GET", "/ops", "防汛布防与事件", h.drFloodOps)
}

func (h *H) t29fluGridResult(c *gin.Context) {
	rain, rainErr := strconv.ParseFloat(c.Query("rainMm"), 64)
	hours, hoursErr := strconv.ParseFloat(c.Query("hours"), 64)
	runID := strings.TrimSpace(c.Query("gridRunId"))
	if rainErr != nil || hoursErr != nil || !t29dr3Finite(rain) || !t29dr3Finite(hours) || rain <= 0 || rain > 300 || hours <= 0 || hours > 24 || len(runID) > 64 {
		resp.Fail(c, 400, "网格场次或降雨情景非法")
		return
	}
	resp.OK(c, h.t29dr3ReadGrid(drScopePlantIDs(c), rain, hours, runID))
}
