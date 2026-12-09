package handler

// 统一工作台扩展接口（T10）
//   GET /workbench/summary   我的待办统计（预警未处理/已确认、工单各状态）
//   GET /workbench/assignees 可指派人员（当前数据范围内工单处理人与维保人员）
// T22-1：驾驶舱「统一工作台」页面已并入业务系统「我的工作」（ext_biz_work.go），这两个接口保留（冒烟脚本覆盖）；
// 预警统计抽成 wbAlarmCounts，供 /api/biz/work/stats、/api/biz/work/alarms 复用。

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

type wbKV struct {
	K string `json:"k"`
	N int64  `json:"n"`
}

// wbAlarmCounts 预警统计（厂站范围 ids）：各状态、未处理按级别、未关闭按来源
func (h *H) wbAlarmCounts(ids []uint) (byStatus, openByLevel, activeBySource []wbKV) {
	byStatus, openByLevel, activeBySource = []wbKV{}, []wbKV{}, []wbKV{}
	h.DB.Model(&model.Alarm{}).Select("status as k, count(*) as n").Where("plant_id IN ?", ids).Group("status").Scan(&byStatus)
	h.DB.Model(&model.Alarm{}).Select("CAST(level AS CHAR) as k, count(*) as n").Where("plant_id IN ? AND status = ?", ids, "open").Group("level").Scan(&openByLevel)
	h.DB.Model(&model.Alarm{}).Select("source as k, count(*) as n").Where("plant_id IN ? AND status <> ?", ids, "closed").Group("source").Scan(&activeBySource)
	return
}

func (h *H) wbSummary(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	al, alLv, alSrc := h.wbAlarmCounts(ids)
	var wo []wbKV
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
