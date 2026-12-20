package handler

// T17 业务办理端 —— 人员考核（T22 前名「运维考核」）：外委合同、考核指标（集团统一维护）、月度考核评分
//
// 合同按厂站归属（plant_id IN sc.PlantIDs）；指标挂集团节点，按 bizOrgScope 共享给下级只读；
// 评分按「合同 + 月份」唯一，重复提交即覆盖重评（明细整体替换），扣分项必须填写扣分说明。
// 按钮：assess.contract.edit（区域及以上）、assess.indicator.edit（集团）、assess.score（区域及以上）。

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- 表

// BizContract 外委运维合同
type BizContract struct {
	model.Base
	Code       string   `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string   `gorm:"size:128" json:"name"`
	PlantID    uint     `gorm:"index" json:"plantId"`
	OrgPath    string   `gorm:"size:255;index" json:"-"`
	Vendor     string   `gorm:"size:128" json:"vendor"` // 外委单位
	Contact    string   `gorm:"size:64" json:"contact"`
	Phone      string   `gorm:"size:32" json:"phone"`
	Scope      string   `gorm:"type:text" json:"scope"` // 服务范围
	StartDay   string   `gorm:"size:10" json:"startDay"`
	EndDay     string   `gorm:"size:10" json:"endDay"`
	Amount     float64  `json:"amount"`                      // 合同金额 万元
	Status     string   `gorm:"size:16;index" json:"status"` // active|terminated
	Remark     string   `gorm:"type:text" json:"remark"`
	Creator    string   `gorm:"size:64" json:"creator"`
	PlantName  string   `gorm:"-" json:"plantName,omitempty"`
	StatusName string   `gorm:"-" json:"statusName"`
	Days       int      `gorm:"-" json:"days"` // 距到期天数（负数为已过期）
	LastMonth  string   `gorm:"-" json:"lastMonth"`
	LastTotal  *float64 `gorm:"-" json:"lastTotal"`
	LastGrade  string   `gorm:"-" json:"lastGrade"`
}

func (BizContract) TableName() string { return "biz_contracts" }

// BizAssessIndicator 考核指标
type BizAssessIndicator struct {
	model.Base
	OrgPath  string  `gorm:"size:255;index" json:"-"`
	OrgName  string  `gorm:"size:128" json:"orgName"`
	Category string  `gorm:"size:32" json:"category"`
	Name     string  `gorm:"size:128" json:"name"`
	Weight   float64 `json:"weight"`                  // 分值
	Method   string  `gorm:"type:text" json:"method"` // 评分办法
	Sort     int     `json:"sort"`
	Enabled  bool    `json:"enabled"`
	Writable bool    `gorm:"-" json:"writable"`
}

func (BizAssessIndicator) TableName() string { return "biz_assess_indicators" }

// BizAssessScore 月度考核评分（合同 + 月份唯一）
type BizAssessScore struct {
	model.Base
	ContractID   uint    `gorm:"uniqueIndex:idx_biz_assess_once,priority:1" json:"contractId"`
	Month        string  `gorm:"size:7;uniqueIndex:idx_biz_assess_once,priority:2;index" json:"month"`
	PlantID      uint    `gorm:"index" json:"plantId"`
	OrgPath      string  `gorm:"size:255;index" json:"-"`
	Vendor       string  `gorm:"size:128" json:"vendor"`
	Total        float64 `json:"total"`
	FullScore    float64 `json:"fullScore"`
	Grade        string  `gorm:"size:8" json:"grade"` // 优秀|良好|合格|不合格
	ScorerID     uint    `gorm:"index" json:"scorerId"`
	Scorer       string  `gorm:"size:64" json:"scorer"`
	Remark       string  `gorm:"type:text" json:"remark"`
	PlantName    string  `gorm:"-" json:"plantName,omitempty"`
	ContractName string  `gorm:"-" json:"contractName,omitempty"`
}

func (BizAssessScore) TableName() string { return "biz_assess_scores" }

// BizAssessItem 评分明细（指标快照）
type BizAssessItem struct {
	model.Base
	ScoreID     uint    `gorm:"index" json:"scoreId"`
	IndicatorID uint    `json:"indicatorId"`
	Category    string  `gorm:"size:32" json:"category"`
	Name        string  `gorm:"size:128" json:"name"`
	Weight      float64 `json:"weight"`
	Score       float64 `json:"score"`
	Remark      string  `gorm:"type:text" json:"remark"`
}

func (BizAssessItem) TableName() string { return "biz_assess_items" }

func bizGrade(total, full float64) string {
	if full <= 0 {
		return "-"
	}
	switch p := total / full * 100; {
	case p >= 90:
		return "优秀"
	case p >= 80:
		return "良好"
	case p >= 60:
		return "合格"
	}
	return "不合格"
}

// bizMonthArg 解析 YYYY-MM，空串取本月，不允许晚于本月
func bizMonthArg(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return bizNow().Format("2006-01"), true
	}
	t, err := time.ParseInLocation("2006-01", s, bizLoc)
	if err != nil || t.After(bizNow()) {
		return "", false
	}
	return t.Format("2006-01"), true
}

func (ct *BizContract) fill(today time.Time) {
	ct.Days = 0
	if end, err := time.ParseInLocation("2006-01-02", ct.EndDay, bizLoc); err == nil {
		d := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, bizLoc)
		ct.Days = int(math.Round(end.Sub(d).Hours() / 24))
	}
	switch {
	case ct.Status == "terminated":
		ct.StatusName = "已终止"
	case ct.EndDay != "" && ct.Days < 0:
		ct.StatusName = "已到期"
	case ct.EndDay != "" && ct.Days <= 30:
		ct.StatusName = "即将到期"
	default:
		ct.StatusName = "履约中"
	}
}

// ---------------------------------------------------------------- 注册

func (h *H) bizRegAssess(g *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&BizContract{}, &BizAssessIndicator{}, &BizAssessScore{}, &BizAssessItem{}); err != nil {
		fmt.Println("biz assess automigrate:", err)
	}
	bizR(g, "GET", "/contracts", "外委合同列表", h.bizContractList)
	bizR(g, "POST", "/contracts", "新增外委合同", bizNeed("assess.contract.edit"), h.bizContractSave)
	bizR(g, "PUT", "/contracts/:id", "修改外委合同", bizNeed("assess.contract.edit"), h.bizContractSave)
	bizR(g, "GET", "/indicators", "考核指标列表", h.bizIndicatorList)
	bizR(g, "POST", "/indicators", "新增考核指标", bizNeed("assess.indicator.edit"), h.bizIndicatorSave)
	bizR(g, "PUT", "/indicators/:id", "修改考核指标", bizNeed("assess.indicator.edit"), h.bizIndicatorSave)
	bizR(g, "GET", "/scores", "考核评分列表", h.bizScoreList)
	bizR(g, "GET", "/scores/form", "考核评分表单", h.bizScoreForm)
	bizR(g, "GET", "/scores/trend", "考核得分趋势", h.bizScoreTrend)
	bizR(g, "GET", "/scores/:id", "考核评分详情", h.bizScoreDetail)
	bizR(g, "POST", "/scores", "月度考核评分", bizNeed("assess.score"), h.bizScoreSave)
	h.bizRegAssessStaff(g) // T22-2 人员档案 / 班组排班 / 证书管理（ext_biz_assess_staff.go）
	if h.DemoSeedEnabled() {
		h.bizSeedAssess()
	}
}

// ---------------------------------------------------------------- 外委合同

func (h *H) bizContractGet(c *gin.Context, b *bizCtx, id any) (BizContract, bool) {
	var ct BizContract
	h.DB.Where("id = ? AND plant_id IN ?", id, b.sc.PlantIDs).Limit(1).Find(&ct)
	if ct.ID == 0 {
		resp.Fail(c, 404, "合同不存在或无权查看")
		return ct, false
	}
	ct.PlantName = h.plantNames([]uint{ct.PlantID})[ct.PlantID]
	ct.fill(bizNow())
	return ct, true
}

func (h *H) bizContractList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&BizContract{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if st := c.Query("status"); st == "active" || st == "terminated" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(name LIKE ? OR vendor LIKE ? OR code LIKE ?)", lk, lk, lk)
	}
	var list []BizContract
	q.Order("status, end_day, id").Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	ids := make([]uint, 0, len(list))
	for _, x := range list {
		ids = append(ids, x.ID)
	}
	last := map[uint]BizAssessScore{}
	if len(ids) > 0 {
		var scs []BizAssessScore
		h.DB.Select("contract_id, month, total, grade").Where("contract_id IN ?", ids).Order("month").Find(&scs)
		for _, s := range scs { // 升序遍历，后者覆盖即最新月份
			last[s.ContractID] = s
		}
	}
	now := bizNow()
	var active, expiring int
	amount := 0.0
	for i := range list {
		ct := &list[i]
		ct.PlantName = names[ct.PlantID]
		ct.fill(now)
		if s, ok := last[ct.ID]; ok {
			t := s.Total
			ct.LastMonth, ct.LastTotal, ct.LastGrade = s.Month, &t, s.Grade
		}
		if ct.Status == "active" {
			active++
			amount += ct.Amount
			if ct.StatusName == "即将到期" || ct.StatusName == "已到期" {
				expiring++
			}
		}
	}
	resp.OK(c, gin.H{"list": list, "stats": gin.H{"active": active, "expiring": expiring, "amount": bizR2(amount)}})
}

var bizHtSeq uint32

func (h *H) bizContractSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		PlantID  uint    `json:"plantId"`
		Name     string  `json:"name"`
		Vendor   string  `json:"vendor"`
		Contact  string  `json:"contact"`
		Phone    string  `json:"phone"`
		Scope    string  `json:"scope"`
		StartDay string  `json:"startDay"`
		EndDay   string  `json:"endDay"`
		Amount   float64 `json:"amount"`
		Status   string  `json:"status"`
		Remark   string  `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Vendor) == "" {
		resp.Fail(c, 400, "合同名称和外委单位必填")
		return
	}
	sd, e1 := time.ParseInLocation("2006-01-02", in.StartDay, bizLoc)
	ed, e2 := time.ParseInLocation("2006-01-02", in.EndDay, bizLoc)
	if e1 != nil || e2 != nil || ed.Before(sd) {
		resp.Fail(c, 400, "请填写有效的合同起止日期（结束不早于开始）")
		return
	}
	if in.Amount < 0 {
		resp.Fail(c, 400, "合同金额不能为负")
		return
	}
	var ct BizContract
	if id := c.Param("id"); id != "" {
		h.DB.Where("id = ? AND plant_id IN ?", id, b.sc.PlantIDs).Limit(1).Find(&ct)
		if ct.ID == 0 {
			resp.Fail(c, 404, "合同不存在或无权修改")
			return
		}
	} else {
		if !bizHasPlant(b.sc, in.PlantID) {
			resp.Fail(c, 403, "无权为该厂站登记合同")
			return
		}
		ct.PlantID, ct.OrgPath, ct.Creator = in.PlantID, h.bizPlantOrgPath(in.PlantID), b.User.Name
		ct.Code = fmt.Sprintf("HT%s%02d", bizNow().Format("060102150405"), atomic.AddUint32(&bizHtSeq, 1)%100)
	}
	if in.Status != "terminated" {
		in.Status = "active"
	}
	ct.Name, ct.Vendor, ct.Contact, ct.Phone = strings.TrimSpace(in.Name), strings.TrimSpace(in.Vendor), strings.TrimSpace(in.Contact), strings.TrimSpace(in.Phone)
	ct.Scope, ct.StartDay, ct.EndDay, ct.Amount, ct.Status, ct.Remark = strings.TrimSpace(in.Scope), sd.Format("2006-01-02"), ed.Format("2006-01-02"), bizR2(in.Amount), in.Status, in.Remark
	if err := h.DB.Save(&ct).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	ct.PlantName = h.plantNames([]uint{ct.PlantID})[ct.PlantID]
	ct.fill(bizNow())
	resp.OK(c, ct)
}

// ---------------------------------------------------------------- 考核指标

func (h *H) bizIndicators(root string, enabledOnly bool) []BizAssessIndicator {
	q := bizOrgScope(h.DB.Model(&BizAssessIndicator{}), root)
	if enabledOnly {
		q = q.Where("enabled = ?", true)
	}
	var list []BizAssessIndicator
	q.Order("sort, id").Find(&list)
	for i := range list {
		list[i].Writable = bizOrgWritable(root, list[i].OrgPath)
	}
	return list
}

func (h *H) bizIndicatorList(c *gin.Context) {
	list := h.bizIndicators(bizGet(c).sc.RootPath, c.Query("enabled") == "1")
	full := 0.0
	for _, x := range list {
		if x.Enabled {
			full += x.Weight
		}
	}
	resp.OK(c, gin.H{"list": list, "fullScore": full})
}

func (h *H) bizIndicatorSave(c *gin.Context) {
	sc := bizGet(c).sc
	var in struct {
		Category string  `json:"category"`
		Name     string  `json:"name"`
		Weight   float64 `json:"weight"`
		Method   string  `json:"method"`
		Sort     int     `json:"sort"`
		Enabled  *bool   `json:"enabled"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "指标名称必填")
		return
	}
	if in.Weight <= 0 || in.Weight > 100 {
		resp.Fail(c, 400, "分值需在 0~100 之间")
		return
	}
	var x BizAssessIndicator
	if id := c.Param("id"); id != "" {
		if h.DB.Limit(1).Find(&x, id); x.ID == 0 {
			resp.Fail(c, 404, "指标不存在")
			return
		}
		if !bizOrgWritable(sc.RootPath, x.OrgPath) {
			resp.Fail(c, 403, "上级维护的指标不可修改")
			return
		}
	} else {
		x.OrgPath, x.OrgName, x.Enabled = sc.Org.Path, sc.Org.Name, true
		if !strings.HasPrefix(x.OrgPath, sc.RootPath) {
			x.OrgPath = sc.RootPath
		}
	}
	if in.Enabled != nil {
		x.Enabled = *in.Enabled
	}
	x.Category, x.Name, x.Weight, x.Method, x.Sort = strings.TrimSpace(in.Category), strings.TrimSpace(in.Name), bizR2(in.Weight), strings.TrimSpace(in.Method), in.Sort
	if err := h.DB.Save(&x).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	x.Writable = true
	resp.OK(c, x)
}

// ---------------------------------------------------------------- 月度考核评分

func (h *H) bizScoreList(c *gin.Context) {
	b := bizGet(c)
	q := h.DB.Model(&BizAssessScore{}).Where("plant_id IN ?", b.sc.PlantIDs)
	if m := strings.TrimSpace(c.Query("month")); m != "" {
		q = q.Where("month = ?", m)
	}
	if cid := c.Query("contractId"); cid != "" {
		q = q.Where("contract_id = ?", cid)
	}
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	q = q.Session(&gorm.Session{})
	var total int64
	q.Count(&total)
	var avg float64
	q.Where("full_score > 0").Select("COALESCE(AVG(total * 100 / full_score), 0)").Scan(&avg)
	p, s := bizPageArgs(c)
	var list []BizAssessScore
	q.Order("month desc, total desc, id").Offset((p - 1) * s).Limit(s).Find(&list)
	names := h.plantNames(b.sc.PlantIDs)
	cids := []uint{}
	for _, x := range list {
		cids = append(cids, x.ContractID)
	}
	cn := map[uint]string{}
	if len(cids) > 0 {
		var cts []BizContract
		h.DB.Select("id, name").Where("id IN ?", cids).Find(&cts)
		for _, ct := range cts {
			cn[ct.ID] = ct.Name
		}
	}
	for i := range list {
		list[i].PlantName, list[i].ContractName = names[list[i].PlantID], cn[list[i].ContractID]
	}
	resp.OK(c, gin.H{"list": list, "total": total, "stats": gin.H{"avgPct": bizR2(avg)}})
}

func (h *H) bizScoreDetail(c *gin.Context) {
	b := bizGet(c)
	var sc BizAssessScore
	h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&sc)
	if sc.ID == 0 {
		resp.Fail(c, 404, "评分记录不存在或无权查看")
		return
	}
	var items []BizAssessItem
	h.DB.Where("score_id = ?", sc.ID).Order("id").Find(&items)
	var ct BizContract
	h.DB.Limit(1).Find(&ct, sc.ContractID)
	sc.PlantName, sc.ContractName = h.plantNames([]uint{sc.PlantID})[sc.PlantID], ct.Name
	resp.OK(c, gin.H{"score": sc, "items": items, "contract": ct})
}

// bizScoreForm 评分表单：当前启用指标 + 该合同该月已有评分（用于重评回填）
func (h *H) bizScoreForm(c *gin.Context) {
	b := bizGet(c)
	ct, ok := h.bizContractGet(c, b, c.Query("contractId"))
	if !ok {
		return
	}
	month, ok := bizMonthArg(c.Query("month"))
	if !ok {
		resp.Fail(c, 400, "月份格式应为 YYYY-MM，且不能晚于本月")
		return
	}
	inds := h.bizIndicators(b.sc.RootPath, true)
	var sc BizAssessScore
	h.DB.Where("contract_id = ? AND month = ?", ct.ID, month).Limit(1).Find(&sc)
	var score any
	items := []BizAssessItem{}
	if sc.ID > 0 {
		score = sc
		h.DB.Where("score_id = ?", sc.ID).Order("id").Find(&items)
	}
	resp.OK(c, gin.H{"contract": ct, "month": month, "indicators": inds, "score": score, "items": items,
		"canScore": b.can("assess.score") && ct.Status == "active"})
}

func (h *H) bizScoreSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		ContractID uint   `json:"contractId"`
		Month      string `json:"month"`
		Remark     string `json:"remark"`
		Items      []struct {
			IndicatorID uint    `json:"indicatorId"`
			Score       float64 `json:"score"`
			Remark      string  `json:"remark"`
		} `json:"items"`
	}
	if c.ShouldBindJSON(&in) != nil || in.ContractID == 0 {
		resp.Fail(c, 400, "请选择考核合同")
		return
	}
	ct, ok := h.bizContractGet(c, b, in.ContractID)
	if !ok {
		return
	}
	if ct.Status != "active" {
		resp.Fail(c, 400, "合同已终止，不能评分")
		return
	}
	month, ok := bizMonthArg(in.Month)
	if !ok {
		resp.Fail(c, 400, "月份格式应为 YYYY-MM，且不能晚于本月")
		return
	}
	if len(ct.StartDay) >= 7 && month < ct.StartDay[:7] {
		resp.Fail(c, 400, "考核月份早于合同开始日期")
		return
	}
	inds := h.bizIndicators(b.sc.RootPath, true)
	if len(inds) == 0 {
		resp.Fail(c, 400, "尚未配置启用的考核指标")
		return
	}
	type inItem = struct {
		IndicatorID uint    `json:"indicatorId"`
		Score       float64 `json:"score"`
		Remark      string  `json:"remark"`
	}
	got := map[uint]inItem{}
	for _, x := range in.Items {
		got[x.IndicatorID] = x
	}
	items, total, full := []BizAssessItem{}, 0.0, 0.0
	for _, ind := range inds {
		x, ok := got[ind.ID]
		if !ok {
			resp.Fail(c, 400, fmt.Sprintf("请为指标「%s」评分", ind.Name))
			return
		}
		if x.Score < 0 || x.Score > ind.Weight {
			resp.Fail(c, 400, fmt.Sprintf("「%s」得分需在 0~%g 之间", ind.Name, ind.Weight))
			return
		}
		rm := strings.TrimSpace(x.Remark)
		if x.Score < ind.Weight && rm == "" {
			resp.Fail(c, 400, fmt.Sprintf("「%s」有扣分，请填写扣分说明", ind.Name))
			return
		}
		v := bizR2(x.Score)
		items = append(items, BizAssessItem{IndicatorID: ind.ID, Category: ind.Category, Name: ind.Name, Weight: ind.Weight, Score: v, Remark: rm})
		total, full = total+v, full+ind.Weight
	}
	var sc BizAssessScore
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("contract_id = ? AND month = ?", ct.ID, month).Limit(1).Find(&sc)
		sc.ContractID, sc.Month, sc.PlantID, sc.OrgPath, sc.Vendor = ct.ID, month, ct.PlantID, ct.OrgPath, ct.Vendor
		sc.Total, sc.FullScore, sc.Grade = bizR2(total), full, bizGrade(total, full)
		sc.ScorerID, sc.Scorer, sc.Remark = b.User.ID, b.User.Name, strings.TrimSpace(in.Remark)
		if err := tx.Save(&sc).Error; err != nil {
			return err
		}
		if err := tx.Where("score_id = ?", sc.ID).Delete(&BizAssessItem{}).Error; err != nil {
			return err
		}
		for i := range items {
			items[i].ScoreID = sc.ID
		}
		return tx.Create(&items).Error
	})
	if err != nil {
		resp.Fail(c, 409, "保存失败，请刷新后重试："+err.Error())
		return
	}
	sc.PlantName, sc.ContractName = ct.PlantName, ct.Name
	h.bizNotify(ct.OrgPath, b.User.ID, "system", fmt.Sprintf("%s %s 月度考核：%g 分（%s）", ct.PlantName, month, sc.Total, sc.Grade),
		fmt.Sprintf("合同「%s」（%s）由 %s 完成评分。", ct.Name, ct.Vendor, b.User.Name), fmt.Sprintf("/biz/assess/score?id=%d", sc.ID), b.User.Name)
	resp.OK(c, gin.H{"score": sc, "items": items})
}

// bizScoreTrend 近 6 个月得分率均值（%）
func (h *H) bizScoreTrend(c *gin.Context) {
	b := bizGet(c)
	now := bizNow()
	months := make([]string, 6)
	for i := range months {
		months[i] = time.Date(now.Year(), now.Month()-time.Month(5-i), 1, 0, 0, 0, 0, bizLoc).Format("2006-01")
	}
	q := h.DB.Model(&BizAssessScore{}).Where("plant_id IN ? AND month >= ? AND full_score > 0", b.sc.PlantIDs, months[0])
	if pid := c.Query("plantId"); pid != "" {
		q = q.Where("plant_id = ?", pid)
	}
	if cid := c.Query("contractId"); cid != "" {
		q = q.Where("contract_id = ?", cid)
	}
	var rows []struct {
		Month string
		Avg   float64
		N     int64
	}
	q.Select("month, AVG(total * 100 / full_score) AS avg, COUNT(*) AS n").Group("month").Scan(&rows)
	m := map[string]float64{}
	cnt := map[string]int64{}
	for _, r := range rows {
		m[r.Month], cnt[r.Month] = r.Avg, r.N
	}
	avg := make([]*float64, len(months))
	ns := make([]int64, len(months))
	for i, mo := range months {
		if v, ok := m[mo]; ok {
			x := bizR2(v)
			avg[i] = &x
		}
		ns[i] = cnt[mo]
	}
	resp.OK(c, gin.H{"months": months, "avgPct": avg, "count": ns})
}

// ---------------------------------------------------------------- 演示数据

func (h *H) bizSeedAssess() {
	db := h.DB
	var grp model.Org
	db.Where("type = ?", "group").Order("id").Limit(1).Find(&grp)
	var n int64
	if db.Model(&BizAssessIndicator{}).Count(&n); n == 0 && grp.ID > 0 {
		inds := []BizAssessIndicator{
			{Category: "水质达标", Name: "出水水质达标率", Weight: 30, Method: "出水 COD、氨氮、总氮、总磷日均值按一级 A 考核，每超标 1 天扣 3 分，扣完为止"},
			{Category: "设备管理", Name: "主要设备完好率", Weight: 20, Method: "完好率 ≥98% 满分，每降低 1 个百分点扣 2 分；重大设备故障停机每次扣 5 分"},
			{Category: "运行管理", Name: "吨水电耗与药耗控制", Weight: 15, Method: "对照年度目标值，超出 5% 以内扣 3 分，超出 5%~10% 扣 8 分，超出 10% 不得分"},
			{Category: "安全生产", Name: "安全生产与文明施工", Weight: 15, Method: "发生一般安全事故不得分；安全检查发现隐患未按期整改每项扣 2 分"},
			{Category: "台账填报", Name: "台账与填报及时准确", Weight: 10, Method: "化验、日报、巡检记录缺报每次扣 1 分，数据失实每次扣 3 分"},
			{Category: "响应处置", Name: "工单与巡检处置时效", Weight: 10, Method: "工单超时每单扣 1 分，督办后仍未处理每单扣 2 分"},
		}
		for i := range inds {
			inds[i].OrgPath, inds[i].OrgName, inds[i].Sort, inds[i].Enabled = grp.Path, grp.Name, i+1, true
		}
		db.Create(&inds)
	}

	var plants []model.Plant
	if db.Order("id").Find(&plants); len(plants) == 0 {
		return
	}
	if db.Model(&BizContract{}).Count(&n); n > 0 {
		return
	}
	var orgs []model.Org
	db.Find(&orgs)
	om := map[uint]model.Org{}
	for _, o := range orgs {
		om[o.ID] = o
	}
	var role model.Role
	db.Where("code = ?", "group_mgr").Limit(1).Find(&role)
	var mgrs []model.User
	if role.ID > 0 {
		db.Where("role_id = ?", role.ID).Find(&mgrs)
	}
	var inds []BizAssessIndicator
	db.Where("enabled = ?", true).Order("sort, id").Find(&inds)
	deduct := map[string][]string{
		"水质达标": {"出水总氮超标 1 天", "出水氨氮日均值超标 1 天"},
		"设备管理": {"2# 鼓风机故障停机 6 小时", "潜污泵检修超期"},
		"运行管理": {"吨水电耗超出目标值约 4%", "PAC 投加量偏高"},
		"安全生产": {"有限空间作业审批记录不全", "配电间灭火器过期未更换"},
		"台账填报": {"运行日报迟报 2 次", "巡检记录缺报 1 次"},
		"响应处置": {"工单超时 2 单", "督办工单处理滞后"},
	}
	vendors := []string{"江苏清源环境运营有限公司", "苏州碧水水务运营服务有限公司", "无锡澄波环境工程有限公司", "上海申江水务运营有限公司"}
	r := rand.New(rand.NewSource(20261208))
	now := bizNow()
	for i, p := range plants {
		po := om[p.OrgID]
		var region model.User
		for _, u := range mgrs {
			if o := om[u.OrgID]; o.Type == "region" && strings.HasPrefix(po.Path, o.Path) {
				region = u
			}
		}
		if region.ID == 0 {
			region.Name = "区域负责人"
		}
		name := p.ShortName
		if name == "" {
			name = p.Name
		}
		start := time.Date(now.Year()-1, time.Month(1+i%6), 1, 0, 0, 0, 0, bizLoc)
		cts := []BizContract{{Name: name + "运营维护外委合同", Vendor: vendors[i%len(vendors)], Contact: []string{"周经理", "陈经理", "吴经理", "刘经理"}[i%4],
			Phone: "0512-6" + fmt.Sprintf("%03d", 100+i) + "xxxx", Scope: "全厂工艺运行、设备日常维护保养、化验检测及台账填报",
			StartDay: start.Format("2006-01-02"), EndDay: start.AddDate(3, 0, -1).Format("2006-01-02"), Amount: math.Round(80 + r.Float64()*120), Status: "active"}}
		if i%2 == 0 {
			s2 := start.AddDate(0, 3, 0)
			end := s2.AddDate(1, 0, -1) // 一年期，部分临近到期
			if end.Before(now) {
				end = now.AddDate(0, 0, 10+r.Intn(15))
			}
			cts = append(cts, BizContract{Name: name + "在线监测仪表运维合同", Vendor: "上海科仪分析仪器有限公司", Contact: "孙工", Phone: "021-5466xxxx",
				Scope: "进出水在线监测仪表巡检、校准、比对及故障维修", StartDay: s2.Format("2006-01-02"), EndDay: end.Format("2006-01-02"),
				Amount: math.Round(12 + r.Float64()*18), Status: "active"})
		}
		if i%4 == 3 {
			cts = append(cts, BizContract{Name: name + "污泥外运处置合同", Vendor: "昆山恒通环境服务有限公司", Contact: "王经理", Phone: "0512-5737xxxx",
				Scope: "脱水污泥外运及无害化处置", StartDay: start.Format("2006-01-02"), EndDay: start.AddDate(1, 0, -1).Format("2006-01-02"),
				Amount: math.Round(20 + r.Float64()*20), Status: "terminated", Remark: "处置资质到期，提前终止"})
		}
		for j := range cts {
			ct := &cts[j]
			ct.Code = fmt.Sprintf("HTB%s%03d%d", now.Format("06"), i, j)
			ct.PlantID, ct.OrgPath, ct.Creator = p.ID, po.Path, region.Name
			if db.Create(ct).Error != nil || ct.Status != "active" || len(inds) == 0 {
				continue
			}
			for k := 1; k <= 3; k++ {
				mt := time.Date(now.Year(), now.Month()-time.Month(k), 1, 0, 0, 0, 0, bizLoc)
				month := mt.Format("2006-01")
				if month < ct.StartDay[:7] {
					continue
				}
				items, total, full := []BizAssessItem{}, 0.0, 0.0
				for _, ind := range inds {
					it := BizAssessItem{IndicatorID: ind.ID, Category: ind.Category, Name: ind.Name, Weight: ind.Weight, Score: ind.Weight}
					if r.Float64() < 0.35 {
						it.Score = math.Max(0, ind.Weight-math.Round(ind.Weight*(0.05+r.Float64()*0.25)*2)/2)
						ds := deduct[ind.Category]
						if len(ds) == 0 {
							ds = []string{"存在扣分项"}
						}
						it.Remark = ds[r.Intn(len(ds))]
					}
					items = append(items, it)
					total, full = total+it.Score, full+ind.Weight
				}
				at := mt.AddDate(0, 1, 2+r.Intn(5)).Add(time.Duration(9+r.Intn(8)) * time.Hour)
				sc := BizAssessScore{ContractID: ct.ID, Month: month, PlantID: p.ID, OrgPath: po.Path, Vendor: ct.Vendor, Total: bizR2(total), FullScore: full,
					Grade: bizGrade(total, full), ScorerID: region.ID, Scorer: region.Name, Remark: "按月度考核细则评分"}
				sc.CreatedAt, sc.UpdatedAt = at, at
				if db.Create(&sc).Error != nil {
					continue
				}
				for x := range items {
					items[x].ScoreID = sc.ID
					items[x].CreatedAt, items[x].UpdatedAt = at, at
				}
				db.Create(&items)
			}
		}
	}
}
