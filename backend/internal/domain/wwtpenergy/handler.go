package wwtpenergy

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

// Handler 污水厂高耗能单元台账、吨水电耗红牌审计、错峰曝气优化双签与月度能效定稿 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t83-wwtp-energy 领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/units", h.listUnits)
	g.POST("/units", h.createUnit)
	g.GET("/logs", h.listLogs)
	g.POST("/logs", h.createLog)
	g.PUT("/logs/:id/review", h.reviewLog)
	g.GET("/plans", h.listPlans)
	g.POST("/plans", h.createPlan)
	g.PUT("/plans/:id/approve", h.approvePlan)
	g.GET("/locks", h.listLocks)
	g.POST("/locks", h.createLock)
	g.PUT("/locks/:id/lock", h.finalizeLock)
}

// 专用输入 DTO：彻底阻断客户端伪造 ID/Status/OverAlert/OverPct/UnitKwhPerM3/Approver/Reviewer/服务端时间戳。
type createUnitReq struct {
	PlantID       uint    `json:"plantId"`
	UnitCode      string  `json:"unitCode"`
	UnitName      string  `json:"unitName"`
	ProcessStage  string  `json:"processStage"`
	BenchKwhPerM3 float64 `json:"benchKwhPerM3"`
	Status        string  `json:"status"`
}

type createPowerLogReq struct {
	PlantID     uint    `json:"plantId"`
	UnitID      uint    `json:"unitId"`
	LogNo       string  `json:"logNo"`
	PeriodMonth string  `json:"periodMonth"`
	TreatedM3   float64 `json:"treatedM3"`
	PowerKwh    float64 `json:"powerKwh"`
}

type reviewPowerLogReq struct {
	ReviewNote string `json:"reviewNote"`
}

type createPeakShiftPlanReq struct {
	PlantID         uint    `json:"plantId"`
	UnitID          uint    `json:"unitId"`
	PlanNo          string  `json:"planNo"`
	TargetSavePct   float64 `json:"targetSavePct"`
	DoLowerBoundMgL float64 `json:"doLowerBoundMgL"`
	StrategyDesc    string  `json:"strategyDesc"`
}

type createMonthLockReq struct {
	PlantID     uint   `json:"plantId"`
	PeriodMonth string `json:"periodMonth"`
	LockNo      string `json:"lockNo"`
}

func bizScope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := bizScope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if err := h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error; err != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}

func (h *Handler) requireWriteScope(c *gin.Context) ([]uint, bool) {
	sc := bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := bizScope(c)
	if sc == nil {
		return 0, ""
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	switch {
	case errors.As(err, &re):
		code, msg = re.code, re.message
	case errors.Is(err, gorm.ErrRecordNotFound):
		code, msg = http.StatusNotFound, "记录不存在"
	case isUniqueConstraintErr(err):
		code, msg = http.StatusConflict, "数据已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

// query 构建带厂站隔离的读查询：
// 缺失 scope 返回 403；非 admin 空范围不传 plantId 时由 ApplyPlantScope 返回空集，显式传越权 plantId 返回 403。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	if bizScope(c) == nil {
		return nil, forbidden("无权访问该厂站数据")
	}
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbidden("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	return q, nil
}

func (h *Handler) listUnits(c *gin.Context) {
	q, err := h.query(c, &EnergyUnit{})
	if err != nil {
		fail(c, err)
		return
	}
	if stage := strings.TrimSpace(c.Query("processStage")); stage != "" {
		q = q.Where("process_stage = ?", stage)
	}
	rows := make([]EnergyUnit, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createUnit(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createUnitReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := EnergyUnit{
		PlantID:       in.PlantID,
		UnitCode:      in.UnitCode,
		UnitName:      in.UnitName,
		ProcessStage:  in.ProcessStage,
		BenchKwhPerM3: in.BenchKwhPerM3,
		Status:        in.Status,
	}
	if err := CreateUnit(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listLogs(c *gin.Context) {
	q, err := h.query(c, &UnitPowerLog{})
	if err != nil {
		fail(c, err)
		return
	}
	if raw := strings.TrimSpace(c.Query("unitId")); raw != "" {
		n, parseErr := strconv.ParseUint(raw, 10, 32)
		if parseErr != nil || n == 0 {
			fail(c, invalid("高耗能单元编号无效"))
			return
		}
		q = q.Where("unit_id = ?", uint(n))
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		if !validPeriodMonth(pm) {
			fail(c, invalid("核算月份格式须为 YYYY-MM"))
			return
		}
		q = q.Where("period_month = ?", pm)
	}
	rows := make([]UnitPowerLog, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createLog(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createPowerLogReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前电耗登记操作人"))
		return
	}
	// 服务端强制覆写 LoggedAt = time.Now().UTC()，杜绝伪造记录时间。
	now := time.Now().UTC()
	row := UnitPowerLog{
		PlantID:        in.PlantID,
		UnitID:         in.UnitID,
		LogNo:          in.LogNo,
		PeriodMonth:    in.PeriodMonth,
		TreatedM3:      in.TreatedM3,
		PowerKwh:       in.PowerKwh,
		LoggedAt:       &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreatePowerLog(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) reviewLog(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in reviewPowerLogReq
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前超耗复核人"))
		return
	}
	row, err := ReviewPowerLog(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listPlans(c *gin.Context) {
	q, err := h.query(c, &PeakShiftPlan{})
	if err != nil {
		fail(c, err)
		return
	}
	if raw := strings.TrimSpace(c.Query("unitId")); raw != "" {
		n, parseErr := strconv.ParseUint(raw, 10, 32)
		if parseErr != nil || n == 0 {
			fail(c, invalid("高耗能单元编号无效"))
			return
		}
		q = q.Where("unit_id = ?", uint(n))
	}
	rows := make([]PeakShiftPlan, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createPlan(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createPeakShiftPlanReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前方案提报人"))
		return
	}
	row := PeakShiftPlan{
		PlantID:         in.PlantID,
		UnitID:          in.UnitID,
		PlanNo:          in.PlanNo,
		TargetSavePct:   in.TargetSavePct,
		DoLowerBoundMgL: in.DoLowerBoundMgL,
		StrategyDesc:    in.StrategyDesc,
		Proposer:        name,
		ProposerUserID:  uid,
	}
	if err := CreatePeakShiftPlan(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approvePlan(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前双签审批人"))
		return
	}
	row, err := ApprovePeakShiftPlan(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listLocks(c *gin.Context) {
	q, err := h.query(c, &EnergyMonthLock{})
	if err != nil {
		fail(c, err)
		return
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		if !validPeriodMonth(pm) {
			fail(c, invalid("定稿月份格式须为 YYYY-MM"))
			return
		}
		q = q.Where("period_month = ?", pm)
	}
	rows := make([]EnergyMonthLock, 0)
	if err := q.Order("period_month DESC, id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createLock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createMonthLockReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前月度定稿发起人"))
		return
	}
	row := EnergyMonthLock{
		PlantID:       in.PlantID,
		PeriodMonth:   in.PeriodMonth,
		LockNo:        in.LockNo,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateMonthLock(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) finalizeLock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前双签定稿人"))
		return
	}
	row, err := FinalizeMonthLock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
