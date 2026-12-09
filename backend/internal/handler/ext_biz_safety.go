package handler

// ============================================================================
// T22-2 业务系统 · 安全应急组（/api/biz/safety）
//
// 数据来源（表不变，均复用原驾驶舱侧模型）：
//   隐患  src=plant  ww_hazards       厂站隐患：待整改 → 整改中 → 已整改 → 已验收（已整改可退回整改中）
//         src=group  safety_hazards   集团督办：待整改 → 整改中 → 待验收 → 已闭环（待验收可退回整改中）
//   作业票 src=plant  ww_confined_permits  待审批 | 作业中 | 已关闭
//         src=group  safety_permits        待审批 | 作业中 | 已完成 | 已作废
//   危化品 safety_chemicals；应急预案/演练 ww_emergency_plans / ww_drills
//   堤防险情 hyd_hazards（按当前视角 org_path 过滤 supIn，复用 hydHazards/hydHazardCreate/hydHazardUpdate，
//         原有 hydCaps 层级规则保留，再叠加 bizNeed）
// 厂站对象一律按 mw.Get(c).PlantIDs 过滤。写接口按钮码：
//   safety.hazard.handle  隐患整改流转（待整改→整改中→已整改/待验收）
//   safety.hazard.accept  隐患验收/退回整改
//   safety.permit.approve 作业票审批/关闭/作废
//   safety.chemical.edit  危化品盘点
//   safety.levee.report / safety.levee.handle / safety.levee.close  堤防险情上报 / 处置 / 销号
// 原 /api/wwtp/safety*、/api/cockpit/safety*、/api/hydro/* 接口保留不动。
// ============================================================================

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *H) bizRegSafety(g *gin.RouterGroup) {
	bizR(g, "GET", "/hazards", "隐患列表", h.bizSfHazards)
	bizR(g, "GET", "/hazards/stats", "隐患统计", h.bizSfHazardStats)
	bizR(g, "GET", "/hazards/:id", "隐患详情", h.bizSfHazard)
	bizR(g, "POST", "/hazards/:id/handle", "隐患整改流转", bizNeed("safety.hazard.handle"), h.bizSfHazardHandle)
	bizR(g, "POST", "/hazards/:id/accept", "隐患验收", bizNeed("safety.hazard.accept"), h.bizSfHazardAccept)

	bizR(g, "GET", "/permits", "作业票列表", h.bizSfPermits)
	bizR(g, "POST", "/permits/:id/approve", "作业票审批", bizNeed("safety.permit.approve"), h.bizSfPermitApprove)
	bizR(g, "POST", "/permits/:id/close", "作业票关闭/作废", bizNeed("safety.permit.approve"), h.bizSfPermitClose)

	bizR(g, "GET", "/chemicals", "危化品台账", h.bizSfChemicals)
	bizR(g, "POST", "/chemicals/:id/check", "危化品盘点", bizNeed("safety.chemical.edit"), h.bizSfChemicalCheck)

	bizR(g, "GET", "/plans", "应急预案与演练", h.bizSfPlans)

	bizR(g, "GET", "/levee/meta", "堤防险情基础信息", h.bizSfLeveeMeta)
	bizR(g, "GET", "/levee/hazards", "堤防险情列表", h.hydHazards)
	bizR(g, "GET", "/levee/hazards/:id", "堤防险情详情", h.bizSfLeveeHazard)
	bizR(g, "POST", "/levee/hazards", "上报堤防险情", bizNeed("safety.levee.report"), h.hydHazardCreate)
	bizR(g, "POST", "/levee/hazards/:id/handle", "堤防险情处置", bizNeed("safety.levee.handle"), h.bizSfLeveeFlow("handling"))
	bizR(g, "POST", "/levee/hazards/:id/close", "堤防险情销号", bizNeed("safety.levee.close"), h.bizSfLeveeFlow("closed"))
}

func bizSfSrc(s string) string {
	if s == "group" {
		return "group"
	}
	return "plant"
}

// 集团督办数据为空时按原驾驶舱逻辑生成演示数据（与 GET /cockpit/safety 一致）
func (h *H) bizSfEnsure() {
	var n int64
	h.DB.Model(&SafetyHazard{}).Count(&n)
	if n == 0 {
		h.genSafety()
	}
}

// ---------------------------------------------------------------- 隐患

type bizHzFlowDef struct {
	handle map[string]string // 整改流转
	check  string            // 待验收状态
	closed string            // 验收通过状态
	steps  []string
}

var bizHzFlow = map[string]bizHzFlowDef{
	"plant": {map[string]string{"待整改": "整改中", "整改中": "已整改"}, "已整改", "已验收", []string{"待整改", "整改中", "已整改", "已验收"}},
	"group": {map[string]string{"待整改": "整改中", "整改中": "待验收"}, "待验收", "已闭环", []string{"待整改", "整改中", "待验收", "已闭环"}},
}

type bizSfHz struct {
	ID        uint       `json:"id"`
	Src       string     `json:"src"`
	Code      string     `json:"code"`
	PlantID   uint       `json:"plantId"`
	PlantName string     `json:"plantName"`
	Category  string     `json:"category"`
	Level     string     `json:"level"`
	Location  string     `json:"location"`
	Title     string     `json:"title"`
	Finder    string     `json:"finder"`
	Owner     string     `json:"owner"`
	Measure   string     `json:"measure"`
	FoundAt   time.Time  `json:"foundAt"`
	Deadline  time.Time  `json:"deadline"`
	DoneAt    *time.Time `json:"doneAt"`
	Status    string     `json:"status"`
	Overdue   bool       `json:"overdue"`
	Next      string     `json:"next"`   // 可整改流转到的状态
	Check     bool       `json:"check"`  // 处于待验收
	Closed    bool       `json:"closed"` // 已验收/已闭环
	Steps     []string   `json:"steps"`
}

func bizSfHzFill(x *bizSfHz, names map[uint]string, now time.Time) {
	f := bizHzFlow[x.Src]
	x.PlantName, x.Next, x.Steps = names[x.PlantID], f.handle[x.Status], f.steps
	x.Check, x.Closed = x.Status == f.check, x.Status == f.closed
	if x.Src == "plant" { // 与原 /wwtp/safety 口径一致：待整改/整改中超期
		x.Overdue = x.Next != "" && x.Deadline.Before(now)
	} else { // 与原 /cockpit/safety 口径一致：未闭环超期
		x.Overdue = !x.Closed && now.After(x.Deadline)
	}
}

func fromWwHazard(x WwHazard) bizSfHz {
	return bizSfHz{ID: x.ID, Src: "plant", Code: x.Code, PlantID: x.PlantID, Category: x.Category, Level: x.Level, Location: x.Location, Title: x.Desc,
		Finder: x.Finder, Owner: x.Rectifier, FoundAt: x.FoundAt, Deadline: x.Deadline, DoneAt: x.DoneAt, Status: x.Status}
}

func fromSafetyHazard(x SafetyHazard) bizSfHz {
	return bizSfHz{ID: x.ID, Src: "group", Code: x.Code, PlantID: x.PlantID, Category: x.Category, Level: x.Level, Location: x.Location, Title: x.Title,
		Finder: x.Finder, Owner: x.Owner, Measure: x.Measure, FoundAt: x.FoundAt, Deadline: x.Deadline, DoneAt: x.ClosedAt, Status: x.Status}
}

// bizSfHzQuery 隐患查询（两源字段名一致：plant_id/level/category/status/deadline/code/location/finder）
func (h *H) bizSfHzQuery(c *gin.Context, src string, ids []uint) *gorm.DB {
	f := bizHzFlow[src]
	var q *gorm.DB
	titleCol := "title"
	if src == "plant" {
		q, titleCol = h.DB.Model(&WwHazard{}), "`desc`"
	} else {
		q = h.DB.Model(&SafetyHazard{})
	}
	q = q.Where("plant_id IN ?", ids)
	if v := c.Query("level"); v != "" {
		q = q.Where("level = ?", v)
	}
	if v := c.Query("category"); v != "" {
		q = q.Where("category = ?", v)
	}
	now := time.Now()
	open := []string{"待整改", "整改中"}
	switch v := c.Query("status"); v {
	case "":
	case "open":
		q = q.Where("status <> ?", f.closed)
	case "check":
		q = q.Where("status = ?", f.check)
	case "closed":
		q = q.Where("status = ?", f.closed)
	case "overdue":
		if src == "plant" {
			q = q.Where("status IN ? AND deadline < ?", open, now)
		} else {
			q = q.Where("status <> ? AND deadline < ?", f.closed, now)
		}
	default:
		q = q.Where("status = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		k := "%" + v + "%"
		q = q.Where("code LIKE ? OR location LIKE ? OR finder LIKE ? OR "+titleCol+" LIKE ?", k, k, k, k)
	}
	return q
}

// bizSfHazards ?src=plant|group&plantId&status(open|check|closed|overdue|具体状态)&level&category&keyword&page&size
func (h *H) bizSfHazards(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	src := bizSfSrc(c.Query("src"))
	if src == "group" {
		h.bizSfEnsure()
	}
	f := bizHzFlow[src]
	q := h.bizSfHzQuery(c, src, ids)
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	order := fmt.Sprintf("CASE status WHEN '%s' THEN 0 WHEN '%s' THEN 1 WHEN '%s' THEN 2 ELSE 3 END, deadline, id desc", f.steps[0], f.steps[1], f.steps[2])
	q = q.Order(order).Offset((page - 1) * size).Limit(size)
	var list []bizSfHz
	if src == "plant" {
		var rows []WwHazard
		q.Find(&rows)
		for _, x := range rows {
			list = append(list, fromWwHazard(x))
		}
	} else {
		var rows []SafetyHazard
		q.Find(&rows)
		for _, x := range rows {
			list = append(list, fromSafetyHazard(x))
		}
	}
	names, now := h.plantNames(ids), time.Now()
	for i := range list {
		bizSfHzFill(&list[i], names, now)
	}
	if list == nil {
		list = []bizSfHz{}
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// bizSfHazardStats 隐患统计：总数、未闭环、待验收、逾期、闭环率、状态/等级/类别分布
func (h *H) bizSfHazardStats(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	src := bizSfSrc(c.Query("src"))
	if src == "group" {
		h.bizSfEnsure()
	}
	var list []bizSfHz
	if src == "plant" {
		var rows []WwHazard
		h.DB.Where("plant_id IN ?", ids).Find(&rows)
		for _, x := range rows {
			list = append(list, fromWwHazard(x))
		}
	} else {
		var rows []SafetyHazard
		h.DB.Where("plant_id IN ?", ids).Find(&rows)
		for _, x := range rows {
			list = append(list, fromSafetyHazard(x))
		}
	}
	names, now := h.plantNames(ids), time.Now()
	byStatus, byLevel, byCat := map[string]int{}, map[string]int{}, map[string]int{}
	open, check, overdue, closed, major := 0, 0, 0, 0, 0
	for i := range list {
		x := &list[i]
		bizSfHzFill(x, names, now)
		byStatus[x.Status]++
		if x.Closed {
			closed++
			continue
		}
		open++
		byLevel[x.Level]++
		byCat[x.Category]++
		if x.Check {
			check++
		}
		if x.Overdue {
			overdue++
		}
		if x.Level == "重大" {
			major++
		}
	}
	rate := 0.0
	if len(list) > 0 {
		rate = float64(closed) / float64(len(list)) * 100
	}
	resp.OK(c, gin.H{"src": src, "total": len(list), "open": open, "check": check, "overdue": overdue, "closed": closed, "major": major,
		"rate": round(rate, 1), "byStatus": byStatus, "openByLevel": byLevel, "openByCategory": byCat, "steps": bizHzFlow[src].steps})
}

func (h *H) bizSfHzGet(c *gin.Context, src string) (bizSfHz, bool) {
	ids := mw.Get(c).PlantIDs
	var x bizSfHz
	found := false
	if src == "plant" {
		var r WwHazard
		if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&r); r.ID > 0 {
			x, found = fromWwHazard(r), true
		}
	} else {
		var r SafetyHazard
		if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&r); r.ID > 0 {
			x, found = fromSafetyHazard(r), true
		}
	}
	if !found {
		resp.Fail(c, http.StatusNotFound, "隐患不存在或无权访问")
		return x, false
	}
	bizSfHzFill(&x, h.plantNames([]uint{x.PlantID}), time.Now())
	return x, true
}

func (h *H) bizSfHazard(c *gin.Context) {
	if x, ok := h.bizSfHzGet(c, bizSfSrc(c.Query("src"))); ok {
		resp.OK(c, x)
	}
}

// bizSfHzSet 乐观更新隐患状态（WHERE status = 原状态）
func (h *H) bizSfHzSet(c *gin.Context, x bizSfHz, to string, upd map[string]any) {
	upd["status"] = to
	var res *gorm.DB
	if x.Src == "plant" {
		res = h.DB.Model(&WwHazard{}).Where("id = ? AND status = ?", x.ID, x.Status).Updates(upd)
	} else {
		res = h.DB.Model(&SafetyHazard{}).Where("id = ? AND status = ?", x.ID, x.Status).Updates(upd)
	}
	if res.Error != nil {
		resp.Fail(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "隐患状态已变化，请刷新")
		return
	}
	if y, ok := h.bizSfHzGet(c, x.Src); ok {
		resp.OK(c, y)
	}
}

// bizSfHazardHandle 整改流转：{src, measure}；待整改→整改中→已整改（厂站）/待验收（集团督办）
func (h *H) bizSfHazardHandle(c *gin.Context) {
	var in struct {
		Src     string `json:"src"`
		Measure string `json:"measure"`
	}
	if c.ShouldBindJSON(&in) != nil || len([]rune(in.Measure)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	x, ok := h.bizSfHzGet(c, bizSfSrc(in.Src))
	if !ok {
		return
	}
	if x.Next == "" {
		resp.Fail(c, 400, fmt.Sprintf("「%s」状态不能整改流转", x.Status))
		return
	}
	upd := map[string]any{}
	if x.Src == "plant" && x.Next == "已整改" {
		upd["done_at"] = time.Now()
	}
	if x.Src == "group" && strings.TrimSpace(in.Measure) != "" {
		upd["measure"] = strings.TrimSpace(in.Measure)
	}
	h.bizSfHzSet(c, x, x.Next, upd)
}

// bizSfHazardAccept 验收：{src, pass, remark}；通过 → 已验收/已闭环；不通过须填写原因，退回整改中
func (h *H) bizSfHazardAccept(c *gin.Context) {
	var in struct {
		Src    string `json:"src"`
		Pass   bool   `json:"pass"`
		Remark string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	x, ok := h.bizSfHzGet(c, bizSfSrc(in.Src))
	if !ok {
		return
	}
	if !x.Check {
		resp.Fail(c, 400, fmt.Sprintf("「%s」状态不在待验收环节", x.Status))
		return
	}
	upd := map[string]any{}
	if !in.Pass {
		if strings.TrimSpace(in.Remark) == "" {
			resp.Fail(c, 400, "验收不通过须填写原因")
			return
		}
		h.bizSfHzSet(c, x, "整改中", upd)
		return
	}
	if x.Src == "group" {
		upd["closed_at"] = time.Now()
	}
	h.bizSfHzSet(c, x, bizHzFlow[x.Src].closed, upd)
}

// ---------------------------------------------------------------- 作业票

// 有限空间作业气体合格条件（与驾驶舱 GAS_OK 一致）：O₂ 19.5–23.5%、H₂S < 10ppm、CH₄ < 10%LEL
func bizGasOK(o2, h2s, ch4 float64) bool { return o2 >= 19.5 && o2 <= 23.5 && h2s < 10 && ch4 < 10 }

type bizSfPermit struct {
	ID        uint       `json:"id"`
	Src       string     `json:"src"`
	Code      string     `json:"code"`
	PlantID   uint       `json:"plantId"`
	PlantName string     `json:"plantName"`
	Kind      string     `json:"kind"`
	WorkType  string     `json:"workType"`
	Location  string     `json:"location"`
	Leader    string     `json:"leader"`
	Guardian  string     `json:"guardian"`
	Approver  string     `json:"approver"`
	Workers   int        `json:"workers"`
	O2        float64    `json:"o2"`
	H2S       float64    `json:"h2s"`
	CH4       float64    `json:"ch4"`
	CO        float64    `json:"co"`
	StartAt   time.Time  `json:"startAt"`
	EndAt     *time.Time `json:"endAt"`
	Status    string     `json:"status"`
	Confined  bool       `json:"confined"`
	GasOK     bool       `json:"gasOk"`
	Actions   []string   `json:"actions"` // approve|close|void
}

func bizSfPermitFill(p *bizSfPermit, names map[uint]string) {
	p.PlantName = names[p.PlantID]
	p.Confined = p.Kind == "有限空间"
	p.GasOK = !p.Confined || bizGasOK(p.O2, p.H2S, p.CH4)
	switch p.Status {
	case "待审批":
		p.Actions = []string{"approve", "void"}
	case "作业中":
		p.Actions = []string{"close"}
	default:
		p.Actions = []string{}
	}
}

func fromWwPermit(x WwConfinedPermit) bizSfPermit {
	return bizSfPermit{ID: x.ID, Src: "plant", Code: x.Code, PlantID: x.PlantID, Kind: "有限空间", WorkType: x.WorkType, Location: x.Place, Leader: x.Applicant,
		Guardian: x.Guardian, Approver: x.Approver, Workers: x.Workers, O2: x.O2, H2S: x.H2S, CH4: x.CH4, CO: x.CO, StartAt: x.StartAt, EndAt: x.EndAt, Status: x.Status}
}

func fromSafetyPermit(x SafetyPermit) bizSfPermit {
	end := x.EndAt
	return bizSfPermit{ID: x.ID, Src: "group", Code: x.Code, PlantID: x.PlantID, Kind: x.Kind, WorkType: x.Kind, Location: x.Location, Leader: x.Leader,
		Guardian: x.Guardian, Workers: x.Workers, O2: x.GasO2, H2S: x.GasH2S, CH4: x.GasCH4, StartAt: x.StartAt, EndAt: &end, Status: x.Status}
}

// bizSfPermits ?src=plant|group&plantId&status&kind&keyword&page&size；附 stats（按 src+厂站，不受状态筛选影响）
func (h *H) bizSfPermits(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	src := bizSfSrc(c.Query("src"))
	var q *gorm.DB
	locCol, leaderCol := "location", "leader"
	if src == "plant" {
		q, locCol, leaderCol = h.DB.Model(&WwConfinedPermit{}), "place", "applicant"
	} else {
		h.bizSfEnsure()
		q = h.DB.Model(&SafetyPermit{})
	}
	q = q.Where("plant_id IN ?", ids)
	type kv struct {
		K string
		N int64
	}
	var st []kv
	q.Session(&gorm.Session{}).Select("status k, count(*) n").Group("status").Scan(&st)
	byStatus := map[string]int64{}
	for _, x := range st {
		byStatus[x.K] = x.N
	}
	q = h.DB.Model(q.Statement.Model).Where("plant_id IN ?", ids)
	if v := c.Query("status"); v != "" {
		q = q.Where("status = ?", v)
	}
	if v := c.Query("kind"); v != "" && src == "group" {
		q = q.Where("kind = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		k := "%" + v + "%"
		q = q.Where("code LIKE ? OR "+locCol+" LIKE ? OR "+leaderCol+" LIKE ? OR guardian LIKE ?", k, k, k, k)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	q = q.Order("CASE status WHEN '待审批' THEN 0 WHEN '作业中' THEN 1 ELSE 2 END, start_at desc").Offset((page - 1) * size).Limit(size)
	list := []bizSfPermit{}
	if src == "plant" {
		var rows []WwConfinedPermit
		q.Find(&rows)
		for _, x := range rows {
			list = append(list, fromWwPermit(x))
		}
	} else {
		var rows []SafetyPermit
		q.Find(&rows)
		for _, x := range rows {
			list = append(list, fromSafetyPermit(x))
		}
	}
	names := h.plantNames(ids)
	for i := range list {
		bizSfPermitFill(&list[i], names)
	}
	resp.OK(c, gin.H{"list": list, "total": total, "byStatus": byStatus,
		"rule": "有限空间作业须先通风再检测：O₂ 19.5–23.5%、H₂S < 10ppm、CH₄ < 10%LEL，检测不合格不得审批"})
}

func (h *H) bizSfPermitGet(c *gin.Context, src string) (bizSfPermit, bool) {
	ids := mw.Get(c).PlantIDs
	var p bizSfPermit
	found := false
	if src == "plant" {
		var r WwConfinedPermit
		if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&r); r.ID > 0 {
			p, found = fromWwPermit(r), true
		}
	} else {
		var r SafetyPermit
		if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&r); r.ID > 0 {
			p, found = fromSafetyPermit(r), true
		}
	}
	if !found {
		resp.Fail(c, http.StatusNotFound, "作业票不存在或无权访问")
		return p, false
	}
	bizSfPermitFill(&p, h.plantNames([]uint{p.PlantID}))
	return p, true
}

func (h *H) bizSfPermitSet(c *gin.Context, p bizSfPermit, upd map[string]any) {
	var res *gorm.DB
	if p.Src == "plant" {
		res = h.DB.Model(&WwConfinedPermit{}).Where("id = ? AND status = ?", p.ID, p.Status).Updates(upd)
	} else {
		res = h.DB.Model(&SafetyPermit{}).Where("id = ? AND status = ?", p.ID, p.Status).Updates(upd)
	}
	if res.Error != nil {
		resp.Fail(c, 500, res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "作业票状态已变化，请刷新")
		return
	}
	if y, ok := h.bizSfPermitGet(c, p.Src); ok {
		resp.OK(c, y)
	}
}

// bizSfPermitApprove 审批：{src}；待审批 → 作业中；有限空间气体检测不合格不得审批
func (h *H) bizSfPermitApprove(c *gin.Context) {
	var in struct {
		Src string `json:"src"`
	}
	c.ShouldBindJSON(&in)
	p, ok := h.bizSfPermitGet(c, bizSfSrc(in.Src))
	if !ok {
		return
	}
	if p.Status != "待审批" {
		resp.Fail(c, 400, fmt.Sprintf("「%s」状态不能审批", p.Status))
		return
	}
	if !p.GasOK {
		resp.Fail(c, 400, fmt.Sprintf("气体检测不合格（O₂ %.1f%% / H₂S %.1fppm / CH₄ %.1f%%LEL），须通风复测合格后再审批", p.O2, p.H2S, p.CH4))
		return
	}
	upd := map[string]any{"status": "作业中"}
	if p.Src == "plant" {
		upd["approver"] = bizGet(c).User.Name
	}
	h.bizSfPermitSet(c, p, upd)
}

// bizSfPermitClose 关闭/作废：{src}；作业中 → 已关闭（厂站）/已完成（集团）；待审批 → 已关闭（厂站）/已作废（集团）
func (h *H) bizSfPermitClose(c *gin.Context) {
	var in struct {
		Src string `json:"src"`
	}
	c.ShouldBindJSON(&in)
	p, ok := h.bizSfPermitGet(c, bizSfSrc(in.Src))
	if !ok {
		return
	}
	now := time.Now()
	upd := map[string]any{}
	switch {
	case p.Status == "作业中" && p.Src == "plant":
		upd["status"], upd["end_at"] = "已关闭", now
	case p.Status == "作业中":
		upd["status"] = "已完成"
		if p.EndAt != nil && p.EndAt.After(now) {
			upd["end_at"] = now
		}
	case p.Status == "待审批" && p.Src == "plant":
		upd["status"] = "已关闭"
	case p.Status == "待审批":
		upd["status"] = "已作废"
	default:
		resp.Fail(c, 400, fmt.Sprintf("「%s」状态不能关闭", p.Status))
		return
	}
	h.bizSfPermitSet(c, p, upd)
}

// ---------------------------------------------------------------- 危化品

type bizSfChem struct {
	SafetyChemical
	Ratio float64 `json:"ratio"` // 库存/上限 %
	Stale bool    `json:"stale"` // 超 30 天未盘点
}

// bizSfChemicals ?plantId&keyword&flag=high|stale
func (h *H) bizSfChemicals(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	h.bizSfEnsure()
	var rows []SafetyChemical
	q := h.DB.Where("plant_id IN ?", ids)
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		k := "%" + v + "%"
		q = q.Where("name LIKE ? OR hazard LIKE ? OR location LIKE ? OR keeper LIKE ?", k, k, k, k)
	}
	q.Order("plant_id, id").Find(&rows)
	names, now := h.plantNames(ids), time.Now()
	flag := c.Query("flag")
	list := []bizSfChem{}
	high, stale := 0, 0
	for _, x := range rows {
		x.PlantName = names[x.PlantID]
		r := 0.0
		if x.MaxStock > 0 {
			r = x.Stock / x.MaxStock * 100
		}
		y := bizSfChem{x, round(r, 1), now.Sub(x.CheckedAt) > 30*24*time.Hour}
		if y.Ratio > 90 {
			high++
		}
		if y.Stale {
			stale++
		}
		if (flag == "high" && y.Ratio <= 90) || (flag == "stale" && !y.Stale) {
			continue
		}
		list = append(list, y)
	}
	resp.OK(c, gin.H{"list": list, "stats": gin.H{"kinds": len(rows), "high": high, "stale": stale},
		"rule": "库存超过储存上限 90% 预警；超过 30 天未盘点提示盘点"})
}

// bizSfChemicalCheck 盘点：{stock}；更新实存量与盘点时间
func (h *H) bizSfChemicalCheck(c *gin.Context) {
	var in struct {
		Stock  *float64 `json:"stock"`
		Remark string   `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Stock == nil || *in.Stock < 0 || len([]rune(in.Remark)) > 200 {
		resp.Fail(c, 400, "参数错误：盘点数量须 ≥ 0")
		return
	}
	var x SafetyChemical
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).Limit(1).Find(&x); x.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "危化品不存在或无权访问")
		return
	}
	if x.MaxStock > 0 && *in.Stock > x.MaxStock*1.5 {
		resp.Fail(c, 400, fmt.Sprintf("盘点数量 %.1f%s 超出储存上限 %.0f%s 的 1.5 倍，请核对", *in.Stock, x.Unit, x.MaxStock, x.Unit))
		return
	}
	now := time.Now()
	if err := h.DB.Model(&SafetyChemical{}).Where("id = ?", x.ID).Updates(map[string]any{"stock": *in.Stock, "checked_at": now}).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.First(&x, x.ID)
	x.PlantName = h.plantNames([]uint{x.PlantID})[x.PlantID]
	resp.OK(c, x)
}

// ---------------------------------------------------------------- 应急预案与演练

// bizSfPlans ?plantId&kind：预案（含演练次数、最近演练）+ 演练记录 + 统计
func (h *H) bizSfPlans(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	var plans []WwEmergencyPlan
	q := h.DB.Where("plant_id IN ?", ids)
	if v := c.Query("kind"); v != "" {
		q = q.Where("kind = ?", v)
	}
	q.Order("plant_id, id").Find(&plans)
	var drills []WwDrill
	h.DB.Where("plant_id IN ?", ids).Order("date desc").Find(&drills)
	names, now := h.plantNames(ids), time.Now()
	pn := map[uint]string{}
	for _, p := range plans {
		pn[p.ID] = p.Name
	}
	type pst struct {
		n    int
		last *time.Time
	}
	ps := map[uint]*pst{}
	drillOut := []gin.H{}
	done, planned, scoreN := 0, 0, 0
	scoreSum := 0.0
	for i, d := range drills {
		if d.Status == "已完成" {
			if ps[d.PlanID] == nil {
				ps[d.PlanID] = &pst{}
			}
			ps[d.PlanID].n++
			if ps[d.PlanID].last == nil {
				ps[d.PlanID].last = &drills[i].Date
			}
			if d.Date.After(now.AddDate(-1, 0, 0)) {
				done++
			}
			if d.Score > 0 {
				scoreSum += d.Score
				scoreN++
			}
		} else if d.Status == "计划中" {
			planned++
		}
		drillOut = append(drillOut, gin.H{"drill": d, "plantName": names[d.PlantID], "planName": pn[d.PlanID]})
	}
	planOut := []gin.H{}
	stale := 0
	for _, p := range plans {
		n, last := 0, (*time.Time)(nil)
		if s := ps[p.ID]; s != nil {
			n, last = s.n, s.last
		}
		steps := []string{}
		for _, s := range strings.Split(p.Steps, "；") {
			if s = strings.TrimSpace(s); s != "" {
				steps = append(steps, s)
			}
		}
		due := p.RevisedAt.Before(now.AddDate(-3, 0, 0)) // 预案 3 年修订一次
		if due {
			stale++
		}
		planOut = append(planOut, gin.H{"plan": p, "plantName": names[p.PlantID], "steps": steps, "drills": n, "lastDrill": last, "reviseDue": due})
	}
	avg := 0.0
	if scoreN > 0 {
		avg = scoreSum / float64(scoreN)
	}
	resp.OK(c, gin.H{"plans": planOut, "drills": drillOut,
		"stats": gin.H{"plans": len(plans), "drillDone": done, "drillPlan": planned, "avgScore": round(avg, 1), "reviseDue": stale}})
}

// ---------------------------------------------------------------- 堤防险情

// bizSfLeveeMeta 当前视角的堤段、险情类型/等级、状态统计、可用能力（原水利层级规则 ∧ 业务按钮）
func (h *H) bizSfLeveeMeta(c *gin.Context) {
	var ls []HydLevee
	h.DB.Scopes(supIn(c)).Order("id").Find(&ls)
	levees := []gin.H{}
	for _, l := range ls {
		levees = append(levees, gin.H{"id": l.ID, "code": l.Code, "name": l.Name, "river": l.River, "lastPatrol": l.LastPatrol, "riskPoints": l.RiskPoints})
	}
	type kv struct {
		K string
		N int64
	}
	var st []kv
	h.DB.Model(&HydHazard{}).Scopes(supIn(c)).Select("status k, count(*) n").Group("status").Scan(&st)
	byStatus := map[string]int64{}
	for _, x := range st {
		byStatus[x.K] = x.N
	}
	cp, b := hydCaps(h, c), bizGet(c)
	caps := gin.H{"report": cp["hazReport"] && b.can("safety.levee.report"), "handle": cp["hazHandle"] && b.can("safety.levee.handle"),
		"close": cp["hazClose"] && b.can("safety.levee.close")}
	resp.OK(c, gin.H{"levees": levees, "kinds": hydHazKinds, "grades": hydGrades, "byStatus": byStatus, "caps": caps,
		"level": supLevelName[supLevel(c)], "statusNames": gin.H{"reported": "已上报", "handling": "处置中", "closed": "已销号"},
		"rule": "堤防险情：厂站级及以上上报，厂站级处置，区域级及以上销号；数据按当前视角组织路径过滤"})
}

func (h *H) bizSfLeveeHazard(c *gin.Context) {
	var o HydHazard
	if h.DB.Scopes(supIn(c)).Where("id = ?", c.Param("id")).Limit(1).Find(&o); o.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "险情不存在或无权访问")
		return
	}
	resp.OK(c, o)
}

// bizSfLeveeFlow 险情处置/销号：body {remark}，目标状态由路由固定，再交给 hydHazardUpdate（保留其能力与乐观锁校验）
func (h *H) bizSfLeveeFlow(to string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Remark string `json:"remark"`
		}
		c.ShouldBindJSON(&in)
		b, _ := json.Marshal(gin.H{"status": to, "remark": in.Remark})
		c.Request.Body = io.NopCloser(bytes.NewReader(b))
		h.hydHazardUpdate(c)
	}
}
