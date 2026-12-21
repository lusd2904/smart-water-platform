package envdischarge

import (
	"errors"
	"io"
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

// Handler 提供厂站排污许可总量原子核销、超标红牌锁排与复测双签解锁 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t84-env-discharge 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/quotas", h.listQuotas)
	g.POST("/quotas", h.createQuota)
	g.GET("/samples", h.listSamples)
	g.POST("/samples", h.createSample)
	g.GET("/rectifies", h.listRectifies)
	g.POST("/rectifies", h.createRectify)
	g.PUT("/rectifies/:id/verify", h.verifyRectify)
	g.GET("/unlocks", h.listUnlocks)
	g.POST("/unlocks", h.createUnlock)
	g.PUT("/unlocks/:id/approve", h.approveUnlock)
	g.PUT("/unlocks/:id/reject", h.rejectUnlock)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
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
	sc := h.bizScope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}

func (h *Handler) authorized(c *gin.Context, plantID uint) bool {
	return h.bizScope(c) != nil && plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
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
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或编号已存在"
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
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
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

func parseTimeField(raw string, required bool, label string) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		if required {
			return nil, invalid(label + "不能为空")
		}
		return nil, nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, s); err == nil {
			u := ts.UTC()
			return &u, nil
		}
	}
	return nil, invalid(label + "格式无效，请使用 ISO-8601 时间格式")
}

// query 构建带厂站隔离的读查询（仅供 GET 列表接口使用，写接口严禁调用）。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	if h.bizScope(c) == nil {
		return nil, denied("无权访问该厂站数据")
	}
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, denied("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any, filterFn func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if filterFn != nil {
		q, err = filterFn(q)
		if err != nil {
			fail(c, err)
			return
		}
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listQuotas(c *gin.Context) {
	listRecords[PermitQuota](h, c, &PermitQuota{}, func(q *gorm.DB) (*gorm.DB, error) {
		if pol := strings.TrimSpace(c.Query("pollutant")); pol != "" {
			if !validPollutant(pol) {
				return nil, invalid("污染物因子参数无效")
			}
			q = q.Where("pollutant = ?", pol)
		}
		if rawYear := strings.TrimSpace(c.Query("year")); rawYear != "" {
			y, err := strconv.Atoi(rawYear)
			if err != nil || !validYear(y) {
				return nil, invalid("年度参数无效")
			}
			q = q.Where("year = ?", y)
		}
		return q, nil
	})
}

func (h *Handler) listSamples(c *gin.Context) {
	listRecords[DischargeSample](h, c, &DischargeSample{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("quotaId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("配额编号无效")
			}
			q = q.Where("quota_id = ?", uint(n))
		}
		return q, nil
	})
}

func (h *Handler) listRectifies(c *gin.Context) {
	listRecords[RectifyOrder](h, c, &RectifyOrder{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("quotaId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("配额编号无效")
			}
			q = q.Where("quota_id = ?", uint(n))
		}
		return q, nil
	})
}

func (h *Handler) listUnlocks(c *gin.Context) {
	listRecords[UnlockPermitReq](h, c, &UnlockPermitReq{}, func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("quotaId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("配额编号无效")
			}
			q = q.Where("quota_id = ?", uint(n))
		}
		return q, nil
	})
}

type createQuotaInput struct {
	PlantID      uint    `json:"plantId"`
	PermitNo     string  `json:"permitNo"`
	Pollutant    string  `json:"pollutant"`
	Year         int     `json:"year"`
	LimitTon     float64 `json:"limitTon"`
	ConcLimitMgL float64 `json:"concLimitMgL"`
	ValidUntil   string  `json:"validUntil"`
}

func (h *Handler) createQuota(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createQuotaInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	validUntil, err := parseTimeField(in.ValidUntil, true, "许可证有效期截止时间")
	if err != nil {
		fail(c, err)
		return
	}
	row := PermitQuota{
		PlantID:      in.PlantID,
		PermitNo:     in.PermitNo,
		Pollutant:    in.Pollutant,
		Year:         in.Year,
		LimitTon:     in.LimitTon,
		ConcLimitMgL: in.ConcLimitMgL,
		ValidUntil:   validUntil,
	}
	if err := CreateQuota(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createSampleInput struct {
	PlantID   uint    `json:"plantId"`
	QuotaID   uint    `json:"quotaId"`
	SampleNo  string  `json:"sampleNo"`
	FlowM3    float64 `json:"flowM3"`
	ConcMgL   float64 `json:"concMgL"`
	SampledAt string  `json:"sampledAt"`
	Remark    string  `json:"remark"`
}

func (h *Handler) createSample(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createSampleInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效采样人身份"))
		return
	}
	sampledAt, err := parseTimeField(in.SampledAt, false, "监测采样时间")
	if err != nil {
		fail(c, err)
		return
	}
	now := time.Now().UTC()
	row := DischargeSample{
		PlantID:       in.PlantID,
		QuotaID:       in.QuotaID,
		SampleNo:      in.SampleNo,
		FlowM3:        in.FlowM3,
		ConcMgL:       in.ConcMgL,
		SampledAt:     sampledAt,
		Sampler:       name,
		SamplerUserID: uid,
		Remark:        in.Remark,
	}
	if err := CreateSample(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createRectifyInput struct {
	PlantID    uint   `json:"plantId"`
	QuotaID    uint   `json:"quotaId"`
	OrderNo    string `json:"orderNo"`
	RootCause  string `json:"rootCause"`
	ActionPlan string `json:"actionPlan"`
}

func (h *Handler) createRectify(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createRectifyInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效发起人身份"))
		return
	}
	row := RectifyOrder{
		PlantID:       in.PlantID,
		QuotaID:       in.QuotaID,
		OrderNo:       in.OrderNo,
		RootCause:     in.RootCause,
		ActionPlan:    in.ActionPlan,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateRectify(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyRectify(c *gin.Context) {
	// PUT 入口优先校验 scope 与非空厂站范围（否则 403），再校验 actor 与路径参数。
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效验收人身份"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := VerifyRectify(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createUnlockInput struct {
	PlantID        uint   `json:"plantId"`
	QuotaID        uint   `json:"quotaId"`
	ReqNo          string `json:"reqNo"`
	RetestSampleID uint   `json:"retestSampleId"`
	Remark         string `json:"remark"`
}

func (h *Handler) createUnlock(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createUnlockInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效申请人身份"))
		return
	}
	row := UnlockPermitReq{
		PlantID:        in.PlantID,
		QuotaID:        in.QuotaID,
		ReqNo:          in.ReqNo,
		RetestSampleID: in.RetestSampleID,
		Creator:        name,
		CreatorUserID:  uid,
		Remark:         in.Remark,
	}
	if err := CreateUnlock(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveUnlock(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := ApproveUnlock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type rejectUnlockInput struct {
	Remark string `json:"remark"`
}

func (h *Handler) rejectUnlock(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in rejectUnlockInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectUnlock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.Remark, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
