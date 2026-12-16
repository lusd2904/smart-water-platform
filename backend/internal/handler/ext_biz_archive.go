package handler

import (
	"math"
	"net/http"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ============================================================================
// T22-3 业务系统 · 档案台账（/api/biz/archive/...）：排水户档案与排水许可、到期提醒
//
// 来源：驾驶舱 排水 › 排水户（只读列表 + 统计 + AI 研判）。统计与 AI 研判直接复用 drHouseholdStats / drHouseholdAI，
// 新增许可维护写接口（archive.household.edit）。数据一律按 mw.Get(c).PlantIDs 过滤。
// 原 /api/households、/api/drainage/households/* 保留不动。
// ============================================================================

var (
	bizHhPermits = []string{"有效", "临期", "过期", "未办"}
	bizHhLevels  = []string{"重点", "一般"}
	bizHhRisks   = []string{"高", "中", "低"}
)

func (h *H) bizRegArchive(g *gin.RouterGroup) {
	bizR(g, "GET", "/households", "排水户档案列表", h.bizHhList)
	bizR(g, "GET", "/households/stats", "排水户统计", h.drHouseholdStats)
	bizR(g, "GET", "/households/expiring", "排水许可到期提醒", h.bizHhExpiring)
	bizR(g, "GET", "/households/:id", "排水户详情", h.bizHhDetail)
	bizR(g, "GET", "/households/:id/ai", "排水户 AI 研判", h.drHouseholdAI)
	bizR(g, "PUT", "/households/:id/permit", "排水许可维护", bizNeed("archive.household.edit"), h.bizHhPermitSave)
}

type bizHhRow struct {
	ID                uint                  `json:"id"`
	PlantID           uint                  `json:"plantId"`
	ZoneID            uint                  `json:"zoneId"`
	ManholeID         uint                  `json:"manholeId"`
	Code              string                `json:"code"`
	Name              string                `json:"name"`
	Industry          string                `json:"industry"`
	Level             string                `json:"level"`
	Permit            string                `json:"permit"`
	PermitTo          *time.Time            `json:"permitTo"`
	DailyFlow         *float64              `json:"dailyFlow"`
	Lng               *float64              `json:"lng"`
	Lat               *float64              `json:"lat"`
	Risk              string                `json:"risk"`
	PlantName         string                `json:"plantName"`
	DaysLeft          *int                  `json:"daysLeft"` // 距许可到期天数，负数为已过期；无到期日为 null
	ApprovedDailyFlow *float64              `json:"approvedDailyFlow"`
	MeasuredDailyFlow *float64              `json:"measuredDailyFlow"`
	Pretreatment      *t29archbPretreatment `json:"pretreatment"`
	Source            string                `json:"source"`
	IsDemo            bool                  `json:"isDemo"`
	AsOf              *time.Time            `json:"asOf"`
}

func bizDaysLeft(t *time.Time, now time.Time) *int {
	if t == nil {
		return nil
	}
	d := int(math.Floor(t.Sub(pubDayStart(now)).Hours() / 24))
	return &d
}

func (h *H) bizHhRows(list []t29archbHousehold, ids []uint) []bizHhRow {
	names := h.plantNames(ids)
	now := time.Now()
	out := make([]bizHhRow, 0, len(list))
	for _, x := range list {
		out = append(out, bizHhRow{
			ID: x.ID, PlantID: x.PlantID, ZoneID: x.ZoneID, ManholeID: x.ManholeID,
			Code: x.Code, Name: x.Name, Industry: x.Industry, Level: x.Level, Permit: x.Permit,
			PermitTo: x.PermitTo, DailyFlow: x.DailyFlow, Lng: x.Lng, Lat: x.Lat, Risk: x.Risk,
			PlantName: names[x.PlantID], DaysLeft: bizDaysLeft(x.PermitTo, now),
			ApprovedDailyFlow: nil, MeasuredDailyFlow: nil, Pretreatment: nil,
			Source: "missing", IsDemo: false, AsOf: nil,
		})
	}
	return out
}

// bizHhQuery 列表筛选：plantId industry level permit risk kw（编号/名称）expire（expired|30|90）
func bizHhQuery(c *gin.Context, db *gorm.DB) (*gorm.DB, bool) {
	ids := mw.Get(c).PlantIDs
	q := db.Model(&model.Household{}).Where("plant_id IN ?", ids)
	if v := c.Query("plantId"); v != "" {
		pid, ok := bizPlantIDArg(c, v)
		if !ok {
			return nil, false
		}
		q = q.Where("plant_id = ?", pid)
	}
	for _, k := range []string{"industry", "level", "permit", "risk"} {
		if v := c.Query(k); v != "" {
			q = q.Where(k+" = ?", v)
		}
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		q = q.Where("(code LIKE ? OR name LIKE ?)", "%"+kw+"%", "%"+kw+"%")
	}
	today := pubDayStart(time.Now())
	switch c.Query("expire") {
	case "expired":
		q = q.Where("permit_to IS NOT NULL AND permit_to < ?", today)
	case "30":
		q = q.Where("permit_to >= ? AND permit_to < ?", today, today.AddDate(0, 0, 31))
	case "90":
		q = q.Where("permit_to >= ? AND permit_to < ?", today, today.AddDate(0, 0, 91))
	}
	return q, true
}

func (h *H) bizHhList(c *gin.Context) {
	q, ok := bizHhQuery(c, h.DB)
	if !ok {
		resp.Fail(c, http.StatusForbidden, "无权查看该厂站")
		return
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	order := "id"
	if c.Query("sort") == "permitTo" {
		order = "permit_to IS NULL, permit_to, id"
	}
	var list []t29archbHousehold
	q.Select(t29archbHouseholdSelect).Order(order).Offset((p - 1) * s).Limit(s).Scan(&list)
	resp.OK(c, gin.H{"list": h.bizHhRows(list, mw.Get(c).PlantIDs), "total": total})
}

// bizHhExpiring 到期提醒：已过期 / 30 天内 / 90 天内 / 未办证计数，及 90 天内到期与已过期清单（按到期日升序，最多 50 条）
func (h *H) bizHhExpiring(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	today := pubDayStart(time.Now())
	cnt := func(where string, args ...any) int64 {
		var n int64
		h.DB.Model(&model.Household{}).Where("plant_id IN ?", ids).Where(where, args...).Count(&n)
		return n
	}
	expired := cnt("permit_to IS NOT NULL AND permit_to < ?", today)
	d30 := cnt("permit_to >= ? AND permit_to < ?", today, today.AddDate(0, 0, 31))
	d90 := cnt("permit_to >= ? AND permit_to < ?", today, today.AddDate(0, 0, 91))
	none := cnt("permit = ?", "未办")
	var list []t29archbHousehold
	h.DB.Where("plant_id IN ? AND permit_to IS NOT NULL AND permit_to < ?", ids, today.AddDate(0, 0, 91)).
		Select(t29archbHouseholdSelect).Order("level = '重点' desc, permit_to, id").Limit(50).Scan(&list)
	resp.OK(c, gin.H{"expired": expired, "in30": d30, "in90": d90, "none": none, "list": h.bizHhRows(list, ids)})
}

func (h *H) bizHhGet(c *gin.Context) (model.Household, bool) {
	var hh model.Household
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).Limit(1).Find(&hh); hh.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "排水户不存在或无权访问")
		return hh, false
	}
	return hh, true
}

// bizHhDetail 档案详情 + 接入监测点
func (h *H) bizHhDetail(c *gin.Context) {
	hh, ok := h.bizHhGet(c)
	if !ok {
		return
	}
	ids := mw.Get(c).PlantIDs
	rows := h.t29archbHouseholdsByIDs(ids, []uint{hh.ID})
	if len(rows) == 0 {
		resp.Fail(c, http.StatusNotFound, "排水户不存在或无权访问")
		return
	}
	points := h.t29archbPointsForHousehold(ids, hh.ID)
	resp.OK(c, gin.H{"household": h.bizHhRows(rows, ids)[0], "points": points, "permits": bizHhPermits, "levels": bizHhLevels, "risks": bizHhRisks})
}

func bizIn(v string, set []string) bool {
	for _, x := range set {
		if x == v {
			return true
		}
	}
	return false
}

// bizHhPermitSave 排水许可维护：许可状态、有效期至；可同时调整重点/一般与风险等级（空值不改）
func (h *H) bizHhPermitSave(c *gin.Context) {
	hh, ok := h.bizHhGet(c)
	if !ok {
		return
	}
	var in struct {
		Permit   string `json:"permit"`
		PermitTo string `json:"permitTo"` // YYYY-MM-DD，未办时可空
		Level    string `json:"level"`
		Risk     string `json:"risk"`
	}
	if c.ShouldBindJSON(&in) != nil || !bizIn(in.Permit, bizHhPermits) ||
		(in.Level != "" && !bizIn(in.Level, bizHhLevels)) || (in.Risk != "" && !bizIn(in.Risk, bizHhRisks)) {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	upd := map[string]any{"permit": in.Permit}
	if in.PermitTo == "" {
		if in.Permit != "未办" {
			resp.Fail(c, http.StatusBadRequest, "请填写许可有效期")
			return
		}
		upd["permit_to"] = nil
	} else {
		t, err := time.ParseInLocation("2006-01-02", in.PermitTo, time.Local)
		if err != nil || t.Year() < 2000 || t.Year() > 2100 {
			resp.Fail(c, http.StatusBadRequest, "有效期格式错误")
			return
		}
		today := pubDayStart(time.Now())
		if in.Permit == "未办" {
			resp.Fail(c, http.StatusBadRequest, "未办证时不填有效期")
			return
		}
		if t.Before(today) && in.Permit != "过期" {
			resp.Fail(c, http.StatusBadRequest, "有效期早于今天，许可状态应为“过期”")
			return
		}
		if !t.Before(today) && in.Permit == "过期" {
			resp.Fail(c, http.StatusBadRequest, "有效期未到，许可状态不能为“过期”")
			return
		}
		upd["permit_to"] = t
	}
	if in.Level != "" {
		upd["level"] = in.Level
	}
	if in.Risk != "" {
		upd["risk"] = in.Risk
	}
	if err := h.DB.Model(&model.Household{}).Where("id = ?", hh.ID).Updates(upd).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, h.bizHhRows(h.t29archbHouseholdsByIDs(mw.Get(c).PlantIDs, []uint{hh.ID}), mw.Get(c).PlantIDs)[0])
}
