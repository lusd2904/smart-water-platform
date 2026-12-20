package handler

// T17 业务办理端 —— 运行填报：
//   化验录入：单厂单日多指标，超过排放限值标红，并自动生成水质预警（写 alarms）
//   运行日报：填报（草稿）→ 提交 → 厂长审核（通过/退回），退回后可修改重提
//   巡检记录：巡检单 + 巡检点结果，异常项可一键转工单（复用 bizCreateWO，走 woFlow 流转）

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BizLabRecord 化验数据（厂 + 日 + 指标唯一）
type BizLabRecord struct {
	model.Base
	PlantID    uint    `gorm:"uniqueIndex:idx_biz_lab_once,priority:1" json:"plantId"`
	Day        string  `gorm:"size:10;uniqueIndex:idx_biz_lab_once,priority:2;index" json:"day"`
	Code       string  `gorm:"size:32;uniqueIndex:idx_biz_lab_once,priority:3" json:"code"`
	Value      float64 `json:"value"`
	OperatorID uint    `json:"operatorId"`
	Operator   string  `gorm:"size:64" json:"operator"`
}

func (BizLabRecord) TableName() string { return "biz_lab_records" }

// BizDailyReport 运行日报（厂 + 日唯一）
type BizDailyReport struct {
	model.Base
	PlantID     uint       `gorm:"uniqueIndex:idx_biz_daily_once,priority:1" json:"plantId"`
	Day         string     `gorm:"size:10;uniqueIndex:idx_biz_daily_once,priority:2;index" json:"day"`
	Inflow      float64    `json:"inflow"` // 处理水量 m³
	Power       float64    `json:"power"`  // 电耗 kWh
	Pac         float64    `json:"pac"`    // PAC 投加量 kg
	Carbon      float64    `json:"carbon"` // 碳源投加量 kg
	Sludge      float64    `json:"sludge"` // 脱水污泥 t
	RunNote     string     `gorm:"type:text" json:"runNote"`
	EquipNote   string     `gorm:"type:text" json:"equipNote"`
	Remark      string     `gorm:"type:text" json:"remark"`
	Status      string     `gorm:"size:16;index" json:"status"` // draft|submitted|approved|rejected
	Submitter   string     `gorm:"size:64" json:"submitter"`
	SubmitterID uint       `gorm:"index" json:"submitterId"`
	SubmittedAt *time.Time `json:"submittedAt"`
	Approver    string     `gorm:"size:64" json:"approver"`
	ApproverID  uint       `gorm:"index" json:"approverId"`
	ApprovedAt  *time.Time `json:"approvedAt"`
	Opinion     string     `gorm:"type:text" json:"opinion"`
	PlantName   string     `gorm:"-" json:"plantName,omitempty"`
	StatusName  string     `gorm:"-" json:"statusName"`
}

func (BizDailyReport) TableName() string { return "biz_daily_reports" }

var bizDailyStatusName = map[string]string{"draft": "草稿", "submitted": "待审核", "approved": "已审核", "rejected": "已退回"}

// BizInspection 巡检单
type BizInspection struct {
	model.Base
	PlantID     uint   `gorm:"index" json:"plantId"`
	Day         string `gorm:"size:10;index" json:"day"`
	Shift       string `gorm:"size:8" json:"shift"` // 白班|夜班
	Route       string `gorm:"size:64" json:"route"`
	InspectorID uint   `gorm:"index" json:"inspectorId"`
	Inspector   string `gorm:"size:64" json:"inspector"`
	Total       int    `json:"total"`
	Abnormal    int    `json:"abnormal"`
	Remark      string `gorm:"type:text" json:"remark"`
	PlantName   string `gorm:"-" json:"plantName,omitempty"`
}

func (BizInspection) TableName() string { return "biz_inspections" }

// BizInspectItem 巡检点结果（异常项可转工单）
type BizInspectItem struct {
	model.Base
	InspectionID uint   `gorm:"index" json:"inspectionId"`
	PlantID      uint   `gorm:"index" json:"plantId"`
	Area         string `gorm:"size:32" json:"area"`
	Point        string `gorm:"size:128" json:"point"`
	Result       string `gorm:"size:16;index" json:"result"` // normal|abnormal
	Detail       string `gorm:"type:text" json:"detail"`
	WorkOrderID  uint   `gorm:"index" json:"workOrderId"`
}

func (BizInspectItem) TableName() string { return "biz_inspect_items" }

// 化验指标（名称/单位/限值优先取 metric_defs，限值缺省为一级 A 关键指标）
type bizLabDef struct {
	Code  string  `json:"code"`
	Name  string  `json:"name"`
	Unit  string  `json:"unit"`
	Limit float64 `json:"limit"`
	base  float64
}

var bizLabCodes = []bizLabDef{
	{"cod_in", "进水 COD", "mg/L", 0, 220}, {"cod_out", "出水 COD", "mg/L", 30, 16},
	{"nh3_in", "进水氨氮", "mg/L", 0, 28}, {"nh3_out", "出水氨氮", "mg/L", 1.5, 0.5},
	{"tn_in", "进水总氮", "mg/L", 0, 38}, {"tn_out", "出水总氮", "mg/L", 10, 7.5},
	{"tp_in", "进水总磷", "mg/L", 0, 3.8}, {"tp_out", "出水总磷", "mg/L", 0.3, 0.16},
	{"do_avg", "生物池 DO", "mg/L", 0, 2.2}, {"mlss", "MLSS", "mg/L", 0, 3600},
}

var bizInspectPoints = []struct {
	Area  string `json:"area"`
	Point string `json:"point"`
}{
	{"预处理", "粗格栅及提升泵房"}, {"预处理", "细格栅及旋流沉砂池"}, {"生物处理", "生物池曝气均匀性"},
	{"生物处理", "鼓风机房（振动/温度/噪声）"}, {"生物处理", "内回流泵与搅拌器"}, {"深度处理", "二沉池泥面与出水"},
	{"深度处理", "高效沉淀池与滤池"}, {"消毒", "紫外/次氯酸钠消毒"}, {"污泥", "脱水机房与污泥料仓"},
	{"加药", "PAC/碳源加药间"}, {"在线仪表", "进出水在线仪表"}, {"安全", "配电间、有限空间与消防器材"},
}

func (h *H) bizLabDefs() []bizLabDef {
	codes := []string{}
	for _, d := range bizLabCodes {
		codes = append(codes, d.Code)
	}
	var ms []model.MetricDef
	h.DB.Where("code IN ?", codes).Find(&ms)
	mm := map[string]model.MetricDef{}
	for _, m := range ms {
		mm[m.Code] = m
	}
	out := make([]bizLabDef, 0, len(bizLabCodes))
	for _, d := range bizLabCodes {
		if m, ok := mm[d.Code]; ok {
			if m.Unit != "" {
				d.Unit = m.Unit
			}
			if m.Limit > 0 {
				d.Limit = m.Limit
			}
		}
		out = append(out, d)
	}
	return out
}

// bizDayArg 解析日期参数，空取今天；格式错误或晚于今天返回 false
func bizDayArg(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return bizToday(), true
	}
	t, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	if err != nil || t.After(bizNow()) {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// bizPlantMgrOf 厂站组织 ID → 厂长账号
func (h *H) bizPlantMgrOf() map[uint]model.User {
	var role model.Role
	h.DB.Where("code = ?", "plant_mgr").Limit(1).Find(&role)
	out := map[uint]model.User{}
	if role.ID == 0 {
		return out
	}
	var us []model.User
	h.DB.Where("role_id = ?", role.ID).Order("id").Find(&us)
	for _, u := range us {
		if _, ok := out[u.OrgID]; !ok {
			out[u.OrgID] = u
		}
	}
	return out
}

// ---------------------------------------------------------------- 注册

func (h *H) bizRegReport(g *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&BizLabRecord{}, &BizDailyReport{}, &BizInspection{}, &BizInspectItem{}); err != nil {
		fmt.Println("biz report automigrate:", err)
	}
	bizR(g, "GET", "/lab", "化验数据查询", h.bizLabGet)
	bizR(g, "PUT", "/lab", "化验录入保存", bizNeed("report.lab.edit"), h.bizLabSave)
	bizR(g, "GET", "/daily", "运行日报详情", h.bizDailyGet)
	bizR(g, "GET", "/daily/list", "运行日报列表", h.bizDailyList)
	bizR(g, "POST", "/daily", "日报保存/提交", bizNeed("report.daily.edit"), h.bizDailySave)
	bizR(g, "POST", "/daily/:id/approve", "日报审核", bizNeed("report.daily.approve"), h.bizDailyApprove)
	bizR(g, "GET", "/inspect-points", "巡检点清单", h.bizInspPoints)
	bizR(g, "GET", "/inspections", "巡检记录列表", h.bizInspList)
	bizR(g, "GET", "/inspections/:id", "巡检记录详情", h.bizInspDetail)
	bizR(g, "POST", "/inspections", "巡检登记", bizNeed("report.inspect.edit"), h.bizInspCreate)
	bizR(g, "POST", "/inspections/items/:id/towo", "巡检异常转工单", bizNeed("report.inspect.towo"), h.bizInspToWo)
	h.bizRegReportT223(g) // T22-3：农污抽检、故障登记
	if h.DemoSeedEnabled() {
		h.bizSeedReport()
	}
}

// ---------------------------------------------------------------- 化验录入

func (h *H) bizLabGet(c *gin.Context) {
	pid, ok := bizPlantIDArg(c, c.Query("plantId"))
	if !ok {
		resp.Fail(c, 403, "无权查看该厂站")
		return
	}
	day, ok := bizDayArg(c.Query("day"))
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	defs := h.bizLabDefs()
	var recs []BizLabRecord
	h.DB.Where("plant_id = ? AND day = ?", pid, day).Find(&recs)
	vm := map[string]BizLabRecord{}
	operator, updated := "", time.Time{}
	for _, r := range recs {
		vm[r.Code] = r
		if r.UpdatedAt.After(updated) {
			updated, operator = r.UpdatedAt, r.Operator
		}
	}
	items, over := []gin.H{}, 0
	for _, d := range defs {
		it := gin.H{"code": d.Code, "name": d.Name, "unit": d.Unit, "limit": d.Limit, "value": nil, "over": false}
		if r, has := vm[d.Code]; has {
			it["value"] = r.Value
			if d.Limit > 0 && r.Value > d.Limit {
				it["over"] = true
				over++
			}
		}
		items = append(items, it)
	}
	t, _ := time.ParseInLocation("2006-01-02", day, bizLoc)
	from := t.AddDate(0, 0, -13).Format("2006-01-02")
	var hist []BizLabRecord
	h.DB.Where("plant_id = ? AND day >= ? AND day <= ?", pid, from, day).Order("day").Find(&hist)
	hm, days := map[string]map[string]float64{}, []string{}
	for _, r := range hist {
		if hm[r.Day] == nil {
			hm[r.Day] = map[string]float64{}
			days = append(days, r.Day)
		}
		hm[r.Day][r.Code] = r.Value
	}
	history := []gin.H{}
	for _, d := range days {
		history = append(history, gin.H{"day": d, "values": hm[d]})
	}
	var upd any
	if !updated.IsZero() {
		upd = updated
	}
	resp.OK(c, gin.H{"plantId": pid, "day": day, "items": items, "over": over, "filled": len(recs), "operator": operator, "updatedAt": upd, "history": history})
}

func (h *H) bizLabSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID uint                `json:"plantId"`
		Day     string              `json:"day"`
		Values  map[string]*float64 `json:"values"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Values) == 0 {
		resp.Fail(c, 400, "请填写化验数据")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权录入该厂站数据")
		return
	}
	day, ok := bizDayArg(in.Day)
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	defs := h.bizLabDefs()
	dm := map[string]bizLabDef{}
	for _, d := range defs {
		dm[d.Code] = d
	}
	for code, v := range in.Values {
		d, ok := dm[code]
		if !ok {
			resp.Fail(c, 400, "未知化验指标："+code)
			return
		}
		if v != nil && (*v < 0 || *v > 100000 || math.IsNaN(*v)) {
			resp.Fail(c, 400, d.Name+" 数值不合理")
			return
		}
	}
	saved := 0
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for code, v := range in.Values {
			if v == nil { // 清空该项
				if err := tx.Where("plant_id = ? AND day = ? AND code = ?", in.PlantID, day, code).Delete(&BizLabRecord{}).Error; err != nil {
					return err
				}
				continue
			}
			var r BizLabRecord
			tx.Where("plant_id = ? AND day = ? AND code = ?", in.PlantID, day, code).Limit(1).Find(&r)
			r.PlantID, r.Day, r.Code, r.Value, r.OperatorID, r.Operator = in.PlantID, day, code, math.Round(*v*1000)/1000, b.User.ID, b.User.Name
			if err := tx.Save(&r).Error; err != nil {
				return err
			}
			saved++
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	// 超限：每厂每日每指标生成一条水质预警（幂等），并通知组织链
	overs := []string{}
	orgPath := h.bizPlantOrgPath(in.PlantID)
	pname := h.plantNames([]uint{in.PlantID})[in.PlantID]
	for _, d := range defs {
		v := in.Values[d.Code]
		if v == nil || d.Limit <= 0 || *v <= d.Limit {
			continue
		}
		overs = append(overs, fmt.Sprintf("%s %g%s（限值 %g）", d.Name, *v, d.Unit, d.Limit))
		title := fmt.Sprintf("%s %s 化验%s超限", pname, day, d.Name)
		var n int64
		h.DB.Model(&model.Alarm{}).Where("plant_id = ? AND title = ?", in.PlantID, title).Count(&n)
		if n > 0 {
			continue
		}
		h.DB.Create(&model.Alarm{PlantID: in.PlantID, OrgPath: orgPath, Level: 2, Category: "水质", Source: "rule", Title: title, Status: "open",
			Content: fmt.Sprintf("化验录入%s %g %s，超过排放限值 %g %s。录入人：%s。", d.Name, *v, d.Unit, d.Limit, d.Unit, b.User.Name)})
	}
	if len(overs) > 0 {
		h.bizNotify(orgPath, b.User.ID, "report", pname+" "+day+" 化验数据超限", strings.Join(overs, "；"), "/biz/report/lab", b.User.Name)
	}
	resp.OK(c, gin.H{"saved": saved, "over": overs})
}

// ---------------------------------------------------------------- 运行日报

func (h *H) bizDailyGet(c *gin.Context) {
	b := bizGet(c)
	pid, ok := bizPlantIDArg(c, c.Query("plantId"))
	if !ok {
		resp.Fail(c, 403, "无权查看该厂站")
		return
	}
	day, ok := bizDayArg(c.Query("day"))
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	var d BizDailyReport
	h.DB.Where("plant_id = ? AND day = ?", pid, day).Limit(1).Find(&d)
	names := h.plantNames(b.sc.PlantIDs)
	d.PlantName, d.StatusName = names[pid], bizDailyStatusName[d.Status]
	if d.ID == 0 {
		d.PlantID, d.Day, d.StatusName = pid, day, "未填报"
	}
	editable := b.can("report.daily.edit") && (d.Status == "" || d.Status == "draft" || d.Status == "rejected")
	approvable := b.can("report.daily.approve") && d.Status == "submitted"
	var labs []BizLabRecord
	h.DB.Where("plant_id = ? AND day = ?", pid, day).Find(&labs)
	lab := map[string]float64{}
	for _, l := range labs {
		lab[l.Code] = l.Value
	}
	var recent []BizDailyReport
	h.DB.Where("plant_id = ?", pid).Order("day desc").Limit(14).Find(&recent)
	for i := range recent {
		recent[i].StatusName = bizDailyStatusName[recent[i].Status]
	}
	var p model.Plant
	h.DB.Limit(1).Find(&p, pid)
	resp.OK(c, gin.H{"report": d, "editable": editable, "approvable": approvable, "lab": lab, "recent": recent, "capacity": p.Capacity})
}

func (h *H) bizDailyList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&BizDailyReport{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizDailyReport
	q.Order("day desc, plant_id").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName, list[i].StatusName = names[list[i].PlantID], bizDailyStatusName[list[i].Status]
	}
	var pending int64
	h.DB.Model(&BizDailyReport{}).Where("plant_id IN ? AND status = ?", b.sc.PlantIDs, "submitted").Count(&pending)
	resp.OK(c, gin.H{"list": list, "total": total, "pending": pending})
}

func (h *H) bizDailySave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID   uint    `json:"plantId"`
		Day       string  `json:"day"`
		Action    string  `json:"action"` // save|submit
		Inflow    float64 `json:"inflow"`
		Power     float64 `json:"power"`
		Pac       float64 `json:"pac"`
		Carbon    float64 `json:"carbon"`
		Sludge    float64 `json:"sludge"`
		RunNote   string  `json:"runNote"`
		EquipNote string  `json:"equipNote"`
		Remark    string  `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权填报该厂站日报")
		return
	}
	day, ok := bizDayArg(in.Day)
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	if in.Inflow < 0 || in.Power < 0 || in.Pac < 0 || in.Carbon < 0 || in.Sludge < 0 {
		resp.Fail(c, 400, "填报数值不能为负")
		return
	}
	submit := in.Action == "submit"
	if submit && in.Inflow <= 0 {
		resp.Fail(c, 400, "提交前请填写处理水量")
		return
	}
	var d BizDailyReport
	h.DB.Where("plant_id = ? AND day = ?", in.PlantID, day).Limit(1).Find(&d)
	if d.Status == "submitted" || d.Status == "approved" {
		resp.Fail(c, 400, "日报"+bizDailyStatusName[d.Status]+"，不能修改")
		return
	}
	prev := d.Status
	d.PlantID, d.Day = in.PlantID, day
	d.Inflow, d.Power, d.Pac, d.Carbon, d.Sludge = in.Inflow, in.Power, in.Pac, in.Carbon, in.Sludge
	d.RunNote, d.EquipNote, d.Remark = strings.TrimSpace(in.RunNote), strings.TrimSpace(in.EquipNote), strings.TrimSpace(in.Remark)
	d.Submitter, d.SubmitterID = b.User.Name, b.User.ID
	if submit {
		now := time.Now()
		d.Status, d.SubmittedAt = "submitted", &now
		d.Approver, d.ApproverID, d.ApprovedAt = "", 0, nil
	} else {
		d.Status = "draft"
	}
	var err error
	if d.ID == 0 {
		err = h.DB.Create(&d).Error
	} else {
		// 条件更新，防止与审核并发
		r := h.DB.Model(&BizDailyReport{}).Where("id = ? AND status = ?", d.ID, prev).Select("*").Omit("id", "created_at").Updates(&d)
		err = r.Error
		if err == nil && r.RowsAffected == 0 {
			resp.Fail(c, 409, "日报状态已变化，请刷新后重试")
			return
		}
	}
	if err != nil {
		resp.Fail(c, 409, "保存失败："+err.Error())
		return
	}
	if submit {
		pname := h.plantNames([]uint{d.PlantID})[d.PlantID]
		h.bizNotify(h.bizPlantOrgPath(d.PlantID), b.User.ID, "report", pname+" "+day+" 运行日报待审核",
			fmt.Sprintf("%s 已提交日报：处理水量 %.0f m³，电耗 %.0f kWh。", b.User.Name, d.Inflow, d.Power),
			fmt.Sprintf("/biz/report/daily?plantId=%d&day=%s", d.PlantID, day), b.User.Name)
	}
	d.StatusName = bizDailyStatusName[d.Status]
	resp.OK(c, d)
}

func (h *H) bizDailyApprove(c *gin.Context) {
	b := bizGet(c)
	var d BizDailyReport
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&d)
	if d.ID == 0 {
		resp.Fail(c, 404, "日报不存在或无权查看")
		return
	}
	if d.Status != "submitted" {
		resp.Fail(c, 400, "仅待审核的日报可以审核")
		return
	}
	var in struct {
		Pass    bool   `json:"pass"`
		Opinion string `json:"opinion"`
	}
	c.ShouldBindJSON(&in)
	op := strings.TrimSpace(in.Opinion)
	if !in.Pass && op == "" {
		resp.Fail(c, 400, "请填写退回原因")
		return
	}
	if op == "" {
		op = "审核通过"
	}
	st := "approved"
	if !in.Pass {
		st = "rejected"
	}
	r := h.DB.Model(&BizDailyReport{}).Where("id = ? AND status = ?", d.ID, "submitted").
		Updates(map[string]any{"status": st, "approver": b.User.Name, "approver_id": b.User.ID, "approved_at": time.Now(), "opinion": op})
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, 409, "日报状态已变化，请刷新后重试")
		return
	}
	pname := h.plantNames([]uint{d.PlantID})[d.PlantID]
	h.bizNotify(h.bizPlantOrgPath(d.PlantID), b.User.ID, "report", fmt.Sprintf("%s %s 运行日报%s", pname, d.Day, bizDailyStatusName[st]),
		b.User.Name+"："+op, fmt.Sprintf("/biz/report/daily?plantId=%d&day=%s", d.PlantID, d.Day), b.User.Name)
	resp.OK(c, gin.H{"id": d.ID, "status": st, "statusName": bizDailyStatusName[st]})
}

// ---------------------------------------------------------------- 巡检记录

func (h *H) bizInspQuery(b *bizCtx) *gorm.DB {
	q := h.DB.Model(&BizInspection{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if b.self() {
		q = q.Where("inspector_id = ?", b.User.ID)
	}
	return q
}

func (h *H) bizInspPoints(c *gin.Context) { resp.OK(c, bizInspectPoints) }

func (h *H) bizInspList(c *gin.Context) {
	b := bizGet(c)
	q := h.bizInspQuery(b)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if d := c.Query("day"); d != "" {
		q = q.Where("day = ?", d)
	}
	if c.Query("abnormal") == "1" {
		q = q.Where("abnormal > 0")
	}
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []BizInspection
	q.Order("day desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	var today, pendingAbn int64
	h.bizInspQuery(b).Where("day = ?", bizToday()).Count(&today)
	h.DB.Model(&BizInspectItem{}).Where("plant_id IN ? AND result = ? AND work_order_id = 0", b.sc.PlantIDs, "abnormal").
		Where("inspection_id IN (?)", h.bizInspQuery(b).Select("id")).Count(&pendingAbn)
	resp.OK(c, gin.H{"list": list, "total": total, "stats": gin.H{"today": today, "pendingAbnormal": pendingAbn}})
}

func (h *H) bizInspDetail(c *gin.Context) {
	b := bizGet(c)
	var ins BizInspection
	h.bizInspQuery(b).Where("id = ?", c.Param("id")).Limit(1).Find(&ins)
	if ins.ID == 0 {
		resp.Fail(c, 404, "巡检记录不存在或无权查看")
		return
	}
	ins.PlantName = h.plantNames([]uint{ins.PlantID})[ins.PlantID]
	var items []BizInspectItem
	h.DB.Where("inspection_id = ?", ins.ID).Order("id").Find(&items)
	woIDs := []uint{}
	for _, it := range items {
		if it.WorkOrderID > 0 {
			woIDs = append(woIDs, it.WorkOrderID)
		}
	}
	wo := map[uint]model.WorkOrder{}
	if len(woIDs) > 0 {
		var ws []model.WorkOrder
		h.DB.Where("id IN ?", woIDs).Find(&ws)
		for _, w := range ws {
			wo[w.ID] = w
		}
	}
	rows := []gin.H{}
	for _, it := range items {
		r := gin.H{"id": it.ID, "area": it.Area, "point": it.Point, "result": it.Result, "detail": it.Detail, "workOrderId": it.WorkOrderID}
		if w, ok := wo[it.WorkOrderID]; ok {
			r["woCode"], r["woStatus"], r["woStatusName"] = w.Code, w.Status, bizWoStatusName[w.Status]
		}
		rows = append(rows, r)
	}
	resp.OK(c, gin.H{"inspection": ins, "items": rows, "canToWo": b.can("report.inspect.towo")})
}

func (h *H) bizInspCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID uint   `json:"plantId"`
		Day     string `json:"day"`
		Shift   string `json:"shift"`
		Route   string `json:"route"`
		Remark  string `json:"remark"`
		Items   []struct {
			Area   string `json:"area"`
			Point  string `json:"point"`
			Result string `json:"result"`
			Detail string `json:"detail"`
		} `json:"items"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权登记该厂站巡检")
		return
	}
	day, ok := bizDayArg(in.Day)
	if !ok {
		resp.Fail(c, 400, "日期格式错误或晚于今天")
		return
	}
	if len(in.Items) == 0 {
		resp.Fail(c, 400, "请至少登记一个巡检点")
		return
	}
	if in.Shift != "夜班" {
		in.Shift = "白班"
	}
	if strings.TrimSpace(in.Route) == "" {
		in.Route = "全厂巡检路线"
	}
	items := []BizInspectItem{}
	abn := []string{}
	for _, x := range in.Items {
		pt := strings.TrimSpace(x.Point)
		if pt == "" {
			continue
		}
		it := BizInspectItem{PlantID: in.PlantID, Area: strings.TrimSpace(x.Area), Point: pt, Result: "normal", Detail: strings.TrimSpace(x.Detail)}
		if x.Result == "abnormal" {
			if it.Detail == "" {
				resp.Fail(c, 400, fmt.Sprintf("「%s」为异常，请填写情况说明", pt))
				return
			}
			it.Result = "abnormal"
			abn = append(abn, pt+"："+it.Detail)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		resp.Fail(c, 400, "请至少登记一个巡检点")
		return
	}
	ins := BizInspection{PlantID: in.PlantID, Day: day, Shift: in.Shift, Route: strings.TrimSpace(in.Route), InspectorID: b.User.ID, Inspector: b.User.Name,
		Total: len(items), Abnormal: len(abn), Remark: strings.TrimSpace(in.Remark)}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ins).Error; err != nil {
			return err
		}
		for i := range items {
			items[i].InspectionID = ins.ID
		}
		return tx.Create(&items).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if len(abn) > 0 {
		pname := h.plantNames([]uint{in.PlantID})[in.PlantID]
		h.bizNotify(h.bizPlantOrgPath(in.PlantID), b.User.ID, "report", fmt.Sprintf("%s %s%s巡检发现 %d 项异常", pname, day, in.Shift, len(abn)),
			strings.Join(abn, "；"), "/biz/report/inspect", b.User.Name)
	}
	resp.OK(c, gin.H{"id": ins.ID, "abnormal": len(abn)})
}

func (h *H) bizInspToWo(c *gin.Context) {
	b := bizGet(c)
	var it BizInspectItem
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&it)
	if it.ID == 0 {
		resp.Fail(c, 404, "巡检项不存在或无权查看")
		return
	}
	if it.Result != "abnormal" {
		resp.Fail(c, 400, "仅异常项可以转工单")
		return
	}
	if it.WorkOrderID > 0 {
		resp.Fail(c, 400, "该异常项已转过工单")
		return
	}
	var in struct {
		Type     string `json:"type"`
		Priority int    `json:"priority"`
		Assignee string `json:"assignee"`
	}
	c.ShouldBindJSON(&in)
	if in.Type == "" {
		in.Type = "维修"
	}
	// 先占位（无符号列不能写负数，用一个不可能出现的大 ID），防止并发重复转单
	const claim = uint(1) << 62
	if r := h.DB.Model(&BizInspectItem{}).Where("id = ? AND work_order_id = 0", it.ID).Update("work_order_id", claim); r.RowsAffected == 0 {
		resp.Fail(c, 409, "该异常项正在或已经转工单")
		return
	}
	w, err := h.bizCreateWO(b, it.PlantID, in.Type, "巡检异常："+it.Area+" · "+it.Point, it.Detail, in.Priority, strings.TrimSpace(in.Assignee), 0, 0, "towo", "由巡检异常项转工单")
	if err != nil {
		h.DB.Model(&BizInspectItem{}).Where("id = ?", it.ID).Update("work_order_id", 0)
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.Model(&BizInspectItem{}).Where("id = ?", it.ID).Update("work_order_id", w.ID)
	resp.OK(c, w)
}

// ---------------------------------------------------------------- 演示数据

func (h *H) bizSeedReport() {
	db := h.DB
	var plants []model.Plant
	if db.Order("id").Find(&plants); len(plants) == 0 {
		return
	}
	r := rand.New(rand.NewSource(20261211))
	today := bizNow()
	workers := []string{"王工", "李班长", "张工", "陈工", "周师傅"}
	r2 := func(v float64) float64 { return math.Round(v*100) / 100 }

	var n int64
	db.Model(&BizLabRecord{}).Count(&n)
	if n == 0 { // 近 14 天（不含今天，今天留给现场录入），约 3% 出水超限
		defs := h.bizLabDefs()
		var recs []BizLabRecord
		for _, p := range plants {
			for d := 14; d >= 1; d-- {
				day := bizDay(today.AddDate(0, 0, -d))
				for _, df := range defs {
					v := df.base * (0.85 + r.Float64()*0.3)
					if df.Limit > 0 && r.Float64() < 0.03 {
						v = df.Limit * (1.05 + r.Float64()*0.2)
					}
					recs = append(recs, BizLabRecord{PlantID: p.ID, Day: day, Code: df.Code, Value: r2(v), Operator: "化验员"})
				}
			}
		}
		db.CreateInBatches(recs, 500)
	}

	db.Model(&BizDailyReport{}).Count(&n)
	if n == 0 { // 近 7 天：昨天待审核，更早已审核
		mgrOf := h.bizPlantMgrOf()
		var ds []BizDailyReport
		for _, p := range plants {
			cp := p.Capacity
			if cp <= 0 {
				cp = 5
			}
			m := mgrOf[p.OrgID]
			for d := 7; d >= 1; d-- {
				t := today.AddDate(0, 0, -d)
				inflow := math.Round(cp * 1e4 * (0.72 + r.Float64()*0.22))
				x := BizDailyReport{PlantID: p.ID, Day: bizDay(t), Inflow: inflow, Power: math.Round(inflow * (0.26 + r.Float64()*0.08)),
					Pac: math.Round(inflow * 0.018 * (0.8 + r.Float64()*0.4)), Carbon: math.Round(inflow * 0.012 * (0.8 + r.Float64()*0.4)),
					Sludge: math.Round(inflow*0.0007*(0.8+r.Float64()*0.4)*10) / 10, RunNote: "全厂工艺运行平稳，出水水质稳定达标。",
					EquipNote: "主要设备运行正常，无重大故障。", Submitter: "运行班组", Status: "submitted"}
				sub := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, bizLoc).Add(33 * time.Hour) // 次日 09:00 提交
				x.SubmittedAt = &sub
				x.CreatedAt, x.UpdatedAt = sub, sub
				if d >= 2 {
					ap := sub.Add(time.Duration(30+r.Intn(150)) * time.Minute)
					x.Status, x.ApprovedAt, x.Opinion, x.Approver = "approved", &ap, "审核通过", "厂长"
					if m.ID > 0 {
						x.Approver, x.ApproverID = m.Name, m.ID
					}
					x.UpdatedAt = ap
				}
				ds = append(ds, x)
			}
		}
		db.CreateInBatches(ds, 200)
	}

	db.Model(&BizInspection{}).Count(&n)
	if n == 0 { // 近 5 天，每天白班/夜班各一单，约 5% 巡检点异常
		abnText := []string{"设备运行异响，需安排检修", "管道法兰渗漏，需紧固处理", "仪表读数漂移，需校准", "现场积水、卫生较差，需清理", "防护罩缺失，存在安全隐患", "电机温度偏高，需持续观察"}
		for _, p := range plants {
			for d := 5; d >= 1; d-- {
				t := today.AddDate(0, 0, -d)
				d0 := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, bizLoc)
				for si, shift := range []string{"白班", "夜班"} {
					at := d0.Add(time.Duration(10+si*12)*time.Hour + time.Duration(r.Intn(50))*time.Minute)
					ins := BizInspection{PlantID: p.ID, Day: bizDay(t), Shift: shift, Route: "全厂巡检路线", Inspector: workers[r.Intn(len(workers))], Total: len(bizInspectPoints)}
					ins.CreatedAt, ins.UpdatedAt = at, at
					items := []BizInspectItem{}
					for _, pt := range bizInspectPoints {
						it := BizInspectItem{PlantID: p.ID, Area: pt.Area, Point: pt.Point, Result: "normal"}
						if r.Float64() < 0.05 {
							it.Result, it.Detail = "abnormal", abnText[r.Intn(len(abnText))]
							ins.Abnormal++
						}
						it.CreatedAt, it.UpdatedAt = at, at
						items = append(items, it)
					}
					if db.Create(&ins).Error != nil {
						continue
					}
					for i := range items {
						items[i].InspectionID = ins.ID
					}
					db.Create(&items)
				}
			}
		}
	}
}
