package labaccr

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

type Handler struct {
	DB *gorm.DB
}

// EnsureSchema 自动迁移实验室认可与盲样考核领域表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&AccrScope{}, &BlindTest{}, &MethodDeviation{}, &ResumeRequest{})
}

// Register 注册 /api/biz/t78-lab-accr 路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/scopes", h.listScopes)
	g.POST("/scopes", h.createScope)
	g.GET("/blind-tests", h.listBlindTests)
	g.POST("/blind-tests", h.createBlindTest)
	g.GET("/deviations", h.listDeviations)
	g.POST("/deviations", h.createDeviation)
	g.PUT("/deviations/:id/approve", h.approveDeviation)
	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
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
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}

func (h *Handler) allowed(c *gin.Context, plantID uint) bool {
	return h.bizScope(c) != nil && plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), h.bizScope(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique") ||
		strings.Contains(s, "duplicate") ||
		strings.Contains(s, "1062")
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "编号已存在，请勿重复提交"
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

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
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
	return q, nil
}

func applyOptionalScopeID(c *gin.Context, q *gorm.DB) (*gorm.DB, error) {
	if raw := strings.TrimSpace(c.Query("scopeId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("认可项目编号无效")
		}
		q = q.Where("scope_id = ?", uint(n))
	}
	return q, nil
}

func (h *Handler) listScopes(c *gin.Context) {
	q, err := h.query(c, &AccrScope{})
	if err != nil {
		fail(c, err)
		return
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	rows := make([]AccrScope, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]AccrScope, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

type createScopeReq struct {
	PlantID   uint   `json:"plantId"`
	ScopeCode string `json:"scopeCode"`
	ItemName  string `json:"itemName"`
	MethodStd string `json:"methodStd"`
}

func (h *Handler) createScope(c *gin.Context) {
	var in createScopeReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := AccrScope{
		PlantID:   in.PlantID,
		ScopeCode: in.ScopeCode,
		ItemName:  in.ItemName,
		MethodStd: in.MethodStd,
	}
	if err := CreateScope(h.DB.WithContext(c.Request.Context()), h.plantIDs(c), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listBlindTests(c *gin.Context) {
	q, err := h.query(c, &BlindTest{})
	if err == nil {
		q, err = applyOptionalScopeID(c, q)
	}
	if err != nil {
		fail(c, err)
		return
	}
	if verdict := strings.TrimSpace(c.Query("verdict")); verdict != "" {
		q = q.Where("verdict = ?", verdict)
	}
	rows := make([]BlindTest, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]BlindTest, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

type createBlindTestReq struct {
	PlantID uint    `json:"plantId"`
	ScopeID uint    `json:"scopeId"`
	TestNo  string  `json:"testNo"`
	ZScore  float64 `json:"zScore"`
}

func (h *Handler) createBlindTest(c *gin.Context) {
	var in createBlindTestReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前检测人"))
		return
	}
	now := time.Now()
	row := BlindTest{
		PlantID:      in.PlantID,
		ScopeID:      in.ScopeID,
		TestNo:       in.TestNo,
		ZScore:       in.ZScore,
		TestedAt:     &now,
		Tester:       name,
		TesterUserID: uid,
	}
	if err := CreateBlindTest(h.DB.WithContext(c.Request.Context()), h.plantIDs(c), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listDeviations(c *gin.Context) {
	q, err := h.query(c, &MethodDeviation{})
	if err == nil {
		q, err = applyOptionalScopeID(c, q)
	}
	if err != nil {
		fail(c, err)
		return
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	rows := make([]MethodDeviation, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]MethodDeviation, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

type createDeviationReq struct {
	PlantID     uint   `json:"plantId"`
	ScopeID     uint   `json:"scopeId"`
	DevNo       string `json:"devNo"`
	Reason      string `json:"reason"`
	TempMeasure string `json:"tempMeasure"`
}

func (h *Handler) createDeviation(c *gin.Context) {
	var in createDeviationReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	row := MethodDeviation{
		PlantID:        in.PlantID,
		ScopeID:        in.ScopeID,
		DevNo:          in.DevNo,
		Reason:         in.Reason,
		TempMeasure:    in.TempMeasure,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateDeviation(h.DB.WithContext(c.Request.Context()), h.plantIDs(c), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type approveDeviationReq struct {
	Reject bool `json:"reject"`
}

func (h *Handler) approveDeviation(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in approveDeviationReq
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
			fail(c, invalid("请求参数格式错误"))
			return
		}
	}
	ids := h.plantIDs(c)
	if h.bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批人"))
		return
	}
	if err := ApproveDeviation(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.Reject, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row MethodDeviation
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&MethodDeviation{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listResumes(c *gin.Context) {
	q, err := h.query(c, &ResumeRequest{})
	if err == nil {
		q, err = applyOptionalScopeID(c, q)
	}
	if err != nil {
		fail(c, err)
		return
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	rows := make([]ResumeRequest, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]ResumeRequest, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

type createResumeReq struct {
	PlantID     uint   `json:"plantId"`
	ScopeID     uint   `json:"scopeId"`
	ResumeNo    string `json:"resumeNo"`
	RectifyDesc string `json:"rectifyDesc"`
}

func (h *Handler) createResume(c *gin.Context) {
	var in createResumeReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	row := ResumeRequest{
		PlantID:         in.PlantID,
		ScopeID:         in.ScopeID,
		ResumeNo:        in.ResumeNo,
		RectifyDesc:     in.RectifyDesc,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateResume(h.DB.WithContext(c.Request.Context()), h.plantIDs(c), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if h.bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批人"))
		return
	}
	if err := ApproveResume(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row ResumeRequest
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ResumeRequest{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
