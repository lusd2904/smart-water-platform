package carbonchem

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

type Handler struct {
	DB *gorm.DB
}

// Register 注册 T77-04 污水厂外加碳源与除磷药剂管控接口。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/batches", h.listBatches)
	g.POST("/batches", h.createBatch)
	g.GET("/dosages", h.listDosages)
	g.POST("/dosages", h.createDosage)
	g.PUT("/dosages/:id/review", h.reviewDosage)
	g.GET("/benchmarks", h.listBenchmarks)
	g.POST("/benchmarks", h.createBenchmark)
	g.GET("/audits", h.listAudits)
	g.POST("/audits", h.createAudit)
	g.PUT("/audits/:id/lock", h.lockAudit)
}

// 专用输入 DTO：彻底屏蔽客户端伪造 ID/Status/OverAlert/DeviationPct/ActualDoseMgL/Approver/TestedAt/DosedAt。
type createBatchReq struct {
	PlantID         uint    `json:"plantId"`
	BatchNo         string  `json:"batchNo"`
	ChemType        string  `json:"chemType"`
	MinPurityPct    float64 `json:"minPurityPct"`
	ActualPurityPct float64 `json:"actualPurityPct"`
	StockTon        float64 `json:"stockTon"`
}

type createDosageReq struct {
	PlantID       uint    `json:"plantId"`
	BatchID       uint    `json:"batchId"`
	DosageNo      string  `json:"dosageNo"`
	PeriodMonth   string  `json:"periodMonth"`
	InflowM3      float64 `json:"inflowM3"`
	TargetDoseMgL float64 `json:"targetDoseMgL"`
	ActualKg      float64 `json:"actualKg"`
}

type reviewDosageReq struct {
	ReviewNote string `json:"reviewNote"`
}

type createBenchmarkReq struct {
	PlantID    uint    `json:"plantId"`
	ChemType   string  `json:"chemType"`
	StdDoseMgL float64 `json:"stdDoseMgL"`
	MaxOverPct float64 `json:"maxOverPct"`
	Status     string  `json:"status"`
}

type createAuditReq struct {
	PlantID     uint   `json:"plantId"`
	PeriodMonth string `json:"periodMonth"`
}

func bizScope(c *gin.Context) *mw.Scope {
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

func (h *Handler) authorized(c *gin.Context, plantID uint) bool {
	return plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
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
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isUniqueConstraintErr(err) {
		code, msg = http.StatusConflict, "数据编号已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		var re requestError
		if errors.As(err, &re) {
			fail(c, re)
			return false
		}
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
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

func (h *Handler) listBatches(c *gin.Context) {
	q, err := h.query(c, &ChemBatch{})
	if err != nil {
		fail(c, err)
		return
	}
	if chemType := strings.TrimSpace(c.Query("chemType")); chemType != "" {
		q = q.Where("chem_type = ?", chemType)
	}
	rows := make([]ChemBatch, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createBatch(c *gin.Context) {
	var in createBatchReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前化验人"))
		return
	}
	now := time.Now()
	row := ChemBatch{
		PlantID:         in.PlantID,
		BatchNo:         in.BatchNo,
		ChemType:        in.ChemType,
		MinPurityPct:    in.MinPurityPct,
		ActualPurityPct: in.ActualPurityPct,
		StockTon:        in.StockTon,
		Inspector:       name,
		InspectorUserID: uid,
		TestedAt:        &now,
	}
	if err := createBatch(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listDosages(c *gin.Context) {
	q, err := h.query(c, &ChemDosage{})
	if err != nil {
		fail(c, err)
		return
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	rows := make([]ChemDosage, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createDosage(c *gin.Context) {
	var in createDosageReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前投加操作人"))
		return
	}
	now := time.Now()
	row := ChemDosage{
		PlantID:        in.PlantID,
		BatchID:        in.BatchID,
		DosageNo:       in.DosageNo,
		PeriodMonth:    in.PeriodMonth,
		InflowM3:       in.InflowM3,
		TargetDoseMgL:  in.TargetDoseMgL,
		ActualKg:       in.ActualKg,
		DosedAt:        &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := createDosage(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) reviewDosage(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in reviewDosageReq
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	row, err := reviewDosage(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listBenchmarks(c *gin.Context) {
	q, err := h.query(c, &ChemBenchmark{})
	if err != nil {
		fail(c, err)
		return
	}
	if chemType := strings.TrimSpace(c.Query("chemType")); chemType != "" {
		q = q.Where("chem_type = ?", chemType)
	}
	rows := make([]ChemBenchmark, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createBenchmark(c *gin.Context) {
	var in createBenchmarkReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	_, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前维护人"))
		return
	}
	row := ChemBenchmark{
		PlantID:    in.PlantID,
		ChemType:   in.ChemType,
		StdDoseMgL: in.StdDoseMgL,
		MaxOverPct: in.MaxOverPct,
		UpdatedBy:  name,
		Status:     in.Status,
	}
	if err := upsertBenchmark(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listAudits(c *gin.Context) {
	q, err := h.query(c, &ChemMonthAudit{})
	if err != nil {
		fail(c, err)
		return
	}
	if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
		q = q.Where("period_month = ?", pm)
	}
	rows := make([]ChemMonthAudit, 0)
	if err := q.Order("period_month DESC, id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createAudit(c *gin.Context) {
	var in createAuditReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前月报创建人"))
		return
	}
	row, err := createOrRefreshAudit(h.DB.WithContext(c.Request.Context()), in.PlantID, in.PeriodMonth, name, uid)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) lockAudit(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前定稿审批人"))
		return
	}
	row, err := lockAudit(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
