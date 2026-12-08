package handler

// 统一工作台扩展接口（T10）
//   GET /workbench/summary   我的待办统计（预警未处理/已确认、工单各状态）
//   GET /workbench/assignees 可指派人员（当前数据范围内工单处理人与维保人员）

import (
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/workbench/summary", h.wbSummary)
		a.GET("/workbench/assignees", h.wbAssignees)
	})
}

func (h *H) wbSummary(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	type kv struct {
		K string `json:"k"`
		N int64  `json:"n"`
	}
	var al, alLv, alSrc, wo []kv
	h.DB.Model(&model.Alarm{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&al)
	h.DB.Model(&model.Alarm{}).Select("CAST(level AS CHAR) as k, count(*) as n").Where("plant_id IN ? AND status = ?", ids, "open").Group("level").Scan(&alLv)
	h.DB.Model(&model.Alarm{}).Select("source as k, count(*) as n").Where("plant_id IN ? AND status <> ?", ids, "closed").Group("source").Scan(&alSrc)
	h.DB.Model(&model.WorkOrder{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&wo)
	var aiWo int64
	h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ? AND from_ai = ? AND status = ?", ids, true, "draft").Count(&aiWo)
	resp.OK(c, gin.H{"alarmByStatus": al, "openByLevel": alLv, "activeBySource": alSrc, "woByStatus": wo, "aiDraft": aiWo})
}

func (h *H) wbAssignees(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var a, b []string
	h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ? AND assignee <> ''", ids).Distinct().Pluck("assignee", &a)
	h.DB.Model(&model.MaintRecord{}).Where("plant_id IN ? AND operator <> ''", ids).Distinct().Pluck("operator", &b)
	seen, out := map[string]bool{}, []string{}
	for _, s := range append(a, b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	resp.OK(c, out)
}
