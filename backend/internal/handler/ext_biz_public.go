package handler

import "github.com/gin-gonic/gin"

// ============================================================================
// T22-3 业务系统 · 公众服务（/api/biz/public/...）：诉求受理与转办、信息公开、开放日
//
// 复用 ext_public_admin.go 的 pub* handler：数据范围已在 handler 内按 mw.Scope 过滤
// （诉求 pubAppealScope：plant_id IN PlantIDs，或未分派厂站且在权限子树下；公开/开放日按 PlantIDs 与 org_path），
// 姓名、手机号由后端打码。这里只把写接口的权限从系统权限（workorder.create/approve）换成业务端按钮码。
// 原 /api/public/* 保留不动（驾驶舱、scripts/write_check.py 仍在用）。
// 前端 biz 封装没有 PATCH：场次状态改为 POST /openday/sessions/:id/status（请求体同为 {status}）。
// ============================================================================

func (h *H) bizRegPublic(g *gin.RouterGroup) {
	appeal, visit := bizNeed("public.appeal.handle"), bizNeed("public.appeal.visit")
	disclose, openday := bizNeed("public.disclose.edit"), bizNeed("public.openday.edit")

	bizR(g, "GET", "/meta", "公众服务基础数据", h.pubMeta)
	// 诉求受理与转办
	bizR(g, "GET", "/appeal/stats", "诉求统计", h.pubAppealStats)
	bizR(g, "GET", "/appeals", "诉求列表", h.pubAppealList)
	bizR(g, "GET", "/appeals/:id", "诉求详情", h.pubAppealDetail)
	bizR(g, "POST", "/appeals", "诉求受理登记", appeal, h.pubAppealCreate)
	bizR(g, "POST", "/appeals/:id/dispatch", "诉求转工单", appeal, h.pubAppealDispatch)
	bizR(g, "POST", "/appeals/:id/handle", "诉求处置反馈", appeal, h.pubAppealHandle)
	bizR(g, "POST", "/appeals/:id/visit", "诉求回访", visit, h.pubAppealVisit)
	// 信息公开
	bizR(g, "GET", "/disclose/items", "公开事项", h.pubDiscloseItems)
	bizR(g, "PUT", "/disclose/items", "公开事项配置", disclose, h.pubDiscloseItemSave)
	bizR(g, "GET", "/disclose/records", "公开记录", h.pubDiscloseRecords)
	bizR(g, "POST", "/disclose/records", "信息公开发布", disclose, h.pubDisclosePublish)
	bizR(g, "POST", "/disclose/records/:id/revoke", "信息公开撤回", disclose, h.pubDiscloseRevoke)
	// 开放日
	bizR(g, "GET", "/openday/stats", "开放日统计", h.pubOpendayStats)
	bizR(g, "GET", "/openday/sessions", "开放日场次", h.pubSessionList)
	bizR(g, "POST", "/openday/sessions", "新建开放日场次", openday, h.pubSessionCreate)
	bizR(g, "POST", "/openday/sessions/:id/status", "开放日场次状态", openday, h.pubSessionUpdate)
	bizR(g, "GET", "/openday/bookings", "开放日预约", h.pubBookingList)
	bizR(g, "POST", "/openday/bookings/:id/review", "开放日预约审核", openday, h.pubBookingReview)
	bizR(g, "GET", "/openday/science", "科普内容", h.pubScienceList)
	bizR(g, "POST", "/openday/science", "新建科普内容", openday, h.pubScienceSave)
	bizR(g, "PUT", "/openday/science/:id", "修改科普内容", openday, h.pubScienceSave)
}
