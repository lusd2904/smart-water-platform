package handler

// ============================================================================
// T22-2 业务系统 · 人员考核组 · 人员三页（/api/biz/assess/staff*）
//
// 来源：污水厂 › 人员管理（ext_wwtp2.go 的 ww_staff 表与 w2Staff / w2StaffStats / w2Roster）。
//   人员档案  GET /staff、/staff/stats          复用 w2Staff / w2StaffStats（?plantId 须在权限内，默认全部可见厂站）
//   班组排班  GET /staff/roster                  复用 w2Roster（须 ?plantId，四班三运转）
//   证书管理  GET /staff/certs                   新增：持证人员按到期日排序，state 参数取 expired、expiring、valid、all（默认 all）
//             POST /staff/:id/cert               新增：证书复审换证登记（按钮 assess.staff.edit）
// 数据一律按 mw.Get(c).PlantIDs 过滤；原 /api/wwtp/staff* 接口保留不动。
// ============================================================================

import (
	"net/http"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func (h *H) bizRegAssessStaff(g *gin.RouterGroup) {
	bizR(g, "GET", "/staff", "人员档案列表", h.w2Staff)
	bizR(g, "GET", "/staff/stats", "人员档案统计", h.w2StaffStats)
	bizR(g, "GET", "/staff/roster", "班组排班", h.w2Roster)
	bizR(g, "GET", "/staff/certs", "证书管理列表", h.bizStaffCerts)
	bizR(g, "POST", "/staff/:id/cert", "证书复审换证登记", bizNeed("assess.staff.edit"), h.bizStaffCertRenew)
}

// bizCertWarnDays 证书临期提醒天数（与 /wwtp/staff 的 cert=expiring 口径一致）
const bizCertWarnDays = 60

type bizStaffCert struct {
	WwStaff
	PlantName string `json:"plantName"`
	DaysLeft  int    `json:"daysLeft"`
	State     string `json:"state"` // expired|expiring|valid
}

func bizCertState(t *time.Time, now time.Time) (string, int) {
	if t == nil {
		return "", 0
	}
	d := int(t.Sub(now).Hours() / 24)
	if t.Before(now) {
		d = -int(now.Sub(*t).Hours()/24) - 1
		return "expired", d
	}
	if t.Before(now.AddDate(0, 0, bizCertWarnDays)) {
		return "expiring", d
	}
	return "valid", d
}

// bizStaffCerts ?plantId&state(expired|expiring|valid|all，默认 all)&post&keyword；附 stats（不受 state 筛选影响）
func (h *H) bizStaffCerts(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Where("plant_id IN ? AND cert <> '' AND cert_expire IS NOT NULL", ids)
	if v := c.Query("post"); v != "" {
		q = q.Where("post = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		k := "%" + v + "%"
		q = q.Where("name LIKE ? OR code LIKE ? OR cert LIKE ?", k, k, k)
	}
	var rows []WwStaff
	q.Order("cert_expire, plant_id, code").Find(&rows)
	names, now := h.plantNames(ids), time.Now()
	state := c.DefaultQuery("state", "all")
	stats := map[string]int{"expired": 0, "expiring": 0, "valid": 0}
	byCert := map[string]int{}
	list := []bizStaffCert{}
	for _, s := range rows {
		st, d := bizCertState(s.CertExpire, now)
		stats[st]++
		byCert[s.Cert]++
		if state != "all" && state != st {
			continue
		}
		list = append(list, bizStaffCert{s, names[s.PlantID], d, st})
	}
	resp.OK(c, gin.H{"list": list, "total": len(rows), "stats": stats, "byCert": byCert, "warnDays": bizCertWarnDays,
		"rule": "特种作业/上岗证书到期前 60 天提醒复审；已过期人员不得独立上岗，须复审换证后登记新有效期"})
}

// bizStaffCertRenew 复审换证：{cert, expire(YYYY-MM-DD)}；新有效期须晚于今天、不超过 10 年
func (h *H) bizStaffCertRenew(c *gin.Context) {
	var in struct {
		Cert   string `json:"cert"`
		Expire string `json:"expire"`
	}
	if c.ShouldBindJSON(&in) != nil || len([]rune(in.Cert)) > 64 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	t, err := time.ParseInLocation("2006-01-02", in.Expire, bizLoc)
	now := time.Now()
	if err != nil || !t.After(now) || t.After(now.AddDate(10, 0, 0)) {
		resp.Fail(c, 400, "新有效期须为今天之后、10 年以内的日期（YYYY-MM-DD）")
		return
	}
	var s WwStaff
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).Limit(1).Find(&s); s.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "人员不存在或无权访问")
		return
	}
	upd := map[string]any{"cert_expire": t}
	if v := strings.TrimSpace(in.Cert); v != "" {
		upd["cert"] = v
	} else if s.Cert == "" {
		resp.Fail(c, 400, "请填写证书名称")
		return
	}
	if err := h.DB.Model(&WwStaff{}).Where("id = ?", s.ID).Updates(upd).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.First(&s, s.ID)
	st, d := bizCertState(s.CertExpire, now)
	resp.OK(c, bizStaffCert{s, h.plantNames([]uint{s.PlantID})[s.PlantID], d, st})
}
