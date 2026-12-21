package contractorhse

import (
	"encoding/json"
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

// Register 注册承包商 HSE 门禁领域接口。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/contractors", h.listContractors)
	g.POST("/contractors", h.createContractor)
	g.GET("/trainings", h.listTrainings)
	g.POST("/trainings", h.createTraining)
	g.GET("/violations", h.listViolations)
	g.POST("/violations", h.createViolation)
	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
}

type flexTime struct {
	t *time.Time
}

func (f *flexTime) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		f.t = nil
		return nil
	}
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		f.t = nil
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		var parsed time.Time
		var err error
		if layout == time.RFC3339Nano || layout == time.RFC3339 {
			parsed, err = time.Parse(layout, raw)
		} else {
			parsed, err = time.ParseInLocation(layout, raw, time.Local)
		}
		if err == nil {
			f.t = &parsed
			return nil
		}
	}
	return invalid("时间格式无效")
}

// 专用输入 DTO：严禁接收客户端伪造的 ID/Status/PointsTotal/Passed/PermitStatus/Approver/服务端时间戳。
type createContractorReq struct {
	PlantID      uint     `json:"plantId"`
	UnitCode     string   `json:"unitCode"`
	UnitName     string   `json:"unitName"`
	LicenseNo    string   `json:"licenseNo"`
	LicenseDueAt flexTime `json:"licenseDueAt"`
}

type createTrainingReq struct {
	PlantID      uint     `json:"plantId"`
	ContractorID uint     `json:"contractorId"`
	TrainNo      string   `json:"trainNo"`
	WorkerName   string   `json:"workerName"`
	Score        float64  `json:"score"`
	ValidUntil   flexTime `json:"validUntil"`
}

type createViolationReq struct {
	PlantID      uint   `json:"plantId"`
	ContractorID uint   `json:"contractorId"`
	RecordNo     string `json:"recordNo"`
	Category     string `json:"category"`
	Points       int    `json:"points"`
	Detail       string `json:"detail"`
}

type createResumeReq struct {
	PlantID        uint   `json:"plantId"`
	ContractorID   uint   `json:"contractorId"`
	ResumeNo       string `json:"resumeNo"`
	RectifySummary string `json:"rectifySummary"`
	RectifyPassed  bool   `json:"rectifyPassed"`
}

type approveResumeReq struct {
	Reject bool `json:"reject"`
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
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "单号或编码已存在，请勿重复提交"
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
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, filterContractor bool) {
	q, err := h.query(c, m)
	if err == nil && filterContractor {
		if raw := strings.TrimSpace(c.Query("contractorId")); raw != "" {
			n, parseErr := strconv.ParseUint(raw, 10, 32)
			if parseErr != nil || n == 0 {
				err = invalid("承包商编号无效")
			} else {
				q = q.Where("contractor_id = ?", uint(n))
			}
		}
	}
	rows := make([]T, 0)
	if err == nil {
		err = q.Order("id DESC").Find(&rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) listContractors(c *gin.Context) {
	listRows[ContractorProfile](h, c, &ContractorProfile{}, false)
}

func (h *Handler) listTrainings(c *gin.Context) {
	listRows[SafetyTraining](h, c, &SafetyTraining{}, true)
}

func (h *Handler) listViolations(c *gin.Context) {
	listRows[ViolationRecord](h, c, &ViolationRecord{}, true)
}

func (h *Handler) listResumes(c *gin.Context) {
	listRows[ResumeApproval](h, c, &ResumeApproval{}, true)
}

func (h *Handler) createContractor(c *gin.Context) {
	var in createContractorReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := ContractorProfile{
		PlantID:      in.PlantID,
		UnitCode:     in.UnitCode,
		UnitName:     in.UnitName,
		LicenseNo:    in.LicenseNo,
		LicenseDueAt: in.LicenseDueAt.t,
	}
	if err := CreateContractor(h.DB.WithContext(c.Request.Context()), &row, time.Now()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createTraining(c *gin.Context) {
	var in createTrainingReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前培训登记人"))
		return
	}
	now := time.Now()
	row := SafetyTraining{
		PlantID:       in.PlantID,
		ContractorID:  in.ContractorID,
		TrainNo:       in.TrainNo,
		WorkerName:    in.WorkerName,
		Score:         in.Score,
		ValidUntil:    in.ValidUntil.t,
		TestedAt:      &now,
		Trainer:       name,
		TrainerUserID: uid,
	}
	if err := CreateTraining(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createViolation(c *gin.Context) {
	var in createViolationReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前违章登记人"))
		return
	}
	now := time.Now()
	row := ViolationRecord{
		PlantID:        in.PlantID,
		ContractorID:   in.ContractorID,
		RecordNo:       in.RecordNo,
		Category:       in.Category,
		Points:         in.Points,
		Detail:         in.Detail,
		OccurredAt:     &now,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateViolation(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createResume(c *gin.Context) {
	var in createResumeReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复工申请人"))
		return
	}
	now := time.Now()
	row := ResumeApproval{
		PlantID:         in.PlantID,
		ContractorID:    in.ContractorID,
		ResumeNo:        in.ResumeNo,
		RectifySummary:  in.RectifySummary,
		RectifyPassed:   in.RectifyPassed,
		SubmittedAt:     &now,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateResume(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in approveResumeReq
	if c.Request.Body != nil {
		if bindErr := c.ShouldBindJSON(&in); bindErr != nil && !errors.Is(bindErr, io.EOF) {
			fail(c, invalid("请求参数格式错误"))
			return
		}
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批人"))
		return
	}
	if err = ApproveResume(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.Reject, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row ResumeApproval
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ResumeApproval{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
