package supplychem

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

// Handler 提供 T83-03 水厂混凝剂/消毒剂投加红线锁线、高浊应急提量双签与月度药耗定稿 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t83-supply-chem 路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/lines", h.listLines)
	g.POST("/lines", h.createLine)
	g.PUT("/lines/:id/unlock", h.unlockLine)
	g.GET("/logs", h.listLogs)
	g.POST("/logs", h.createLog)
	g.GET("/boosts", h.listBoosts)
	g.POST("/boosts", h.createBoost)
	g.PUT("/boosts/:id/approve", h.approveBoost)
	g.PUT("/boosts/:id/reject", h.rejectBoost)
	g.PUT("/boosts/:id/close", h.closeBoost)
	g.GET("/month-locks", h.listMonthLocks)
	g.POST("/month-locks", h.createMonthLock)
	g.PUT("/month-locks/:id/lock", h.lockMonthLock)
}

// 专用请求 DTO，屏蔽客户端伪造 ID/Status/ActualDoseMgL/OverRedline/LastLock*/Approver*/LockedAt 等敏感字段。
type createLineReq struct {
	PlantID    uint    `json:"plantId"`
	LineCode   string  `json:"lineCode"`
	LineName   string  `json:"lineName"`
	ChemType   string  `json:"chemType"`
	StdDoseMgL float64 `json:"stdDoseMgL"`
	MaxDoseMgL float64 `json:"maxDoseMgL"`
}

type createLogReq struct {
	PlantID     uint       `json:"plantId"`
	LineID      uint       `json:"lineId"`
	LogNo       string     `json:"logNo"`
	PeriodMonth string     `json:"periodMonth"`
	InflowM3    float64    `json:"inflowM3"`
	ActualKg    float64    `json:"actualKg"`
	DosedAt     *time.Time `json:"dosedAt"`
}

type createBoostReq struct {
	PlantID          uint       `json:"plantId"`
	LineID           uint       `json:"lineId"`
	BoostNo          string     `json:"boostNo"`
	TurbidityNtu     float64    `json:"turbidityNtu"`
	RequestedDoseMgL float64    `json:"requestedDoseMgL"`
	Reason           string     `json:"reason"`
	ValidUntil       *time.Time `json:"validUntil"`
}

type reviewBoostReq struct {
	ReviewNote string `json:"reviewNote"`
}

type createMonthLockReq struct {
	PlantID     uint   `json:"plantId"`
	PeriodMonth string `json:"periodMonth"`
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := h.bizScope(c)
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
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := h.bizScope(c)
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
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isUniqueConstraintErr(err) {
		code, msg = http.StatusConflict, "数据冲突，请检查唯一编码或重复记录"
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

func bindOptionalJSON(c *gin.Context, dst any) bool {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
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

func (h *Handler) scopedListQuery(c *gin.Context, m any) (*gorm.DB, bool, error) {
	sc := h.bizScope(c)
	if sc == nil {
		return nil, false, forbidden("无权访问该厂站数据")
	}
	ids := h.plantIDs(c)
	var filterPlant uint
	if rawPlant := strings.TrimSpace(c.Query("plantId")); rawPlant != "" {
		n, err := strconv.ParseUint(rawPlant, 10, 32)
		if err != nil || n == 0 {
			return nil, false, invalid("厂站编号无效")
		}
		filterPlant = uint(n)
	}
	if len(ids) == 0 {
		if filterPlant > 0 {
			return nil, false, forbidden("无权访问该厂站数据")
		}
		return nil, true, nil
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if filterPlant > 0 {
		if !httputil.ContainsPlant(ids, filterPlant) {
			return nil, false, forbidden("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", filterPlant)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	return q, false, nil
}

func (h *Handler) listLines(c *gin.Context) {
	q, empty, err := h.scopedListQuery(c, &DoseLine{})
	if err != nil {
		fail(c, err)
		return
	}
	if empty {
		resp.OK(c, gin.H{"list": make([]DoseLine, 0)})
		return
	}
	if chemType := strings.TrimSpace(c.Query("chemType")); chemType != "" {
		q = q.Where("chem_type = ?", chemType)
	}
	rows := make([]DoseLine, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createLine(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createLineReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := DoseLine{
		PlantID:    in.PlantID,
		LineCode:   in.LineCode,
		LineName:   in.LineName,
		ChemType:   in.ChemType,
		StdDoseMgL: in.StdDoseMgL,
		MaxDoseMgL: in.MaxDoseMgL,
	}
	if err := CreateDoseLine(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) unlockLine(c *gin.Context) {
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
		fail(c, invalid("无法识别当前解锁审批人"))
		return
	}
	row, err := UnlockDoseLine(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listLogs(c *gin.Context) {
	q, empty, err := h.scopedListQuery(c, &DoseLog{})
	if err != nil {
		fail(c, err)
		return
	}
	if empty {
		resp.OK(c, gin.H{"list": make([]DoseLog, 0)})
		return
	}
	if rawLine := strings.TrimSpace(c.Query("lineId")); rawLine != "" {
		n, err := strconv.ParseUint(rawLine, 10, 32)
		if err != nil || n == 0 {
			fail(c, invalid("投加线编号无效"))
			return
		}
		q = q.Where("line_id = ?", uint(n))
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	rows := make([]DoseLog, 0)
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
	var in createLogReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前投加操作人"))
		return
	}
	now := time.Now().UTC()
	dosedAt := in.DosedAt
	if dosedAt == nil || dosedAt.IsZero() {
		ts := now
		dosedAt = &ts
	}
	row := DoseLog{
		PlantID:        in.PlantID,
		LineID:         in.LineID,
		LogNo:          in.LogNo,
		PeriodMonth:    in.PeriodMonth,
		InflowM3:       in.InflowM3,
		ActualKg:       in.ActualKg,
		DosedAt:        dosedAt,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateDoseLog(h.DB.WithContext(c.Request.Context()), ids, &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listBoosts(c *gin.Context) {
	q, empty, err := h.scopedListQuery(c, &EmergencyBoost{})
	if err != nil {
		fail(c, err)
		return
	}
	if empty {
		resp.OK(c, gin.H{"list": make([]EmergencyBoost, 0)})
		return
	}
	if rawLine := strings.TrimSpace(c.Query("lineId")); rawLine != "" {
		n, err := strconv.ParseUint(rawLine, 10, 32)
		if err != nil || n == 0 {
			fail(c, invalid("投加线编号无效"))
			return
		}
		q = q.Where("line_id = ?", uint(n))
	}
	rows := make([]EmergencyBoost, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createBoost(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createBoostReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前应急提量申请人"))
		return
	}
	row := EmergencyBoost{
		PlantID:          in.PlantID,
		LineID:           in.LineID,
		BoostNo:          in.BoostNo,
		TurbidityNtu:     in.TurbidityNtu,
		RequestedDoseMgL: in.RequestedDoseMgL,
		Reason:           in.Reason,
		ValidUntil:       in.ValidUntil,
		Creator:          name,
		CreatorUserID:    uid,
	}
	if err := CreateEmergencyBoost(h.DB.WithContext(c.Request.Context()), ids, &row, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveBoost(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in reviewBoostReq
	if !bindOptionalJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前双签审批人"))
		return
	}
	row, err := ApproveEmergencyBoost(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectBoost(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in reviewBoostReq
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前驳回审批人"))
		return
	}
	row, err := RejectEmergencyBoost(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeBoost(c *gin.Context) {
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
		fail(c, invalid("无法识别当前关闭操作人"))
		return
	}
	row, err := CloseEmergencyBoost(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listMonthLocks(c *gin.Context) {
	q, empty, err := h.scopedListQuery(c, &MonthChemLock{})
	if err != nil {
		fail(c, err)
		return
	}
	if empty {
		resp.OK(c, gin.H{"list": make([]MonthChemLock, 0)})
		return
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	rows := make([]MonthChemLock, 0)
	if err := q.Order("period_month DESC, id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createMonthLock(c *gin.Context) {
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
		fail(c, invalid("无法识别当前月度药耗发起人"))
		return
	}
	row, err := CreateOrRefreshMonthLock(h.DB.WithContext(c.Request.Context()), ids, in.PlantID, in.PeriodMonth, name, uid)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) lockMonthLock(c *gin.Context) {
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
		fail(c, invalid("无法识别当前定稿审批人"))
		return
	}
	row, err := LockMonthChemLock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
