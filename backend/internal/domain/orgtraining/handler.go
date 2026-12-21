package orgtraining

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

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&TrainCourse{}, &PostCert{}, &TrainExam{}, &TeacherFee{})
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/courses", h.courses)
	g.POST("/courses", h.createCourse)
	g.GET("/certs", h.certs)
	g.POST("/certs", h.createCert)
	g.PUT("/certs/:id/lock", h.lockCert)
	g.PUT("/certs/:id/unlock", h.unlockCert)
	g.GET("/exams", h.exams)
	g.POST("/exams", h.createExam)
	g.GET("/fees", h.fees)
	g.POST("/fees", h.createFee)
	g.PUT("/fees/:id/approve", h.approveFee)
}

type createCourseInput struct {
	PlantID     uint    `json:"plantId"`
	CourseCode  string  `json:"courseCode"`
	CourseName  string  `json:"courseName"`
	Category    string  `json:"category"`
	CreditHours float64 `json:"creditHours"`
	PassScore   float64 `json:"passScore"`
}

type createCertInput struct {
	PlantID    uint       `json:"plantId"`
	CertNo     string     `json:"certNo"`
	StaffName  string     `json:"staffName"`
	StaffCode  string     `json:"staffCode"`
	CourseID   uint       `json:"courseId"`
	ValidUntil *time.Time `json:"validUntil"`
}

type createExamInput struct {
	PlantID  uint    `json:"plantId"`
	CertID   uint    `json:"certId"`
	CourseID uint    `json:"courseId"`
	ExamNo   string  `json:"examNo"`
	Score    float64 `json:"score"`
}

type createFeeInput struct {
	PlantID        uint    `json:"plantId"`
	FeeNo          string  `json:"feeNo"`
	TeacherCode    string  `json:"teacherCode"`
	TeacherName    string  `json:"teacherName"`
	PeriodMonth    string  `json:"periodMonth"`
	Hours          float64 `json:"hours"`
	HourlyRateYuan float64 `json:"hourlyRateYuan"`
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, ok := raw.(*mw.Scope)
	if !ok {
		return nil
	}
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
	} else if isUniqueErr(err) {
		code, msg = http.StatusConflict, "数据冲突，请检查唯一编号或重复记录"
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

func (h *Handler) scopedQuery(c *gin.Context, m any) (*gorm.DB, error) {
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

func listRows[T any](h *Handler, c *gin.Context, m any, out *[]T) {
	q, err := h.scopedQuery(c, m)
	if err == nil {
		err = q.Order("id DESC").Find(out).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": *out})
}

func (h *Handler) courses(c *gin.Context) {
	var rows []TrainCourse
	listRows(h, c, &TrainCourse{}, &rows)
}
func (h *Handler) certs(c *gin.Context) { var rows []PostCert; listRows(h, c, &PostCert{}, &rows) }
func (h *Handler) exams(c *gin.Context) { var rows []TrainExam; listRows(h, c, &TrainExam{}, &rows) }
func (h *Handler) fees(c *gin.Context)  { var rows []TeacherFee; listRows(h, c, &TeacherFee{}, &rows) }

func (h *Handler) createCourse(c *gin.Context) {
	var in createCourseInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := TrainCourse{
		PlantID:     in.PlantID,
		CourseCode:  in.CourseCode,
		CourseName:  in.CourseName,
		Category:    in.Category,
		CreditHours: in.CreditHours,
		PassScore:   in.PassScore,
	}
	if err := createCourse(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createCert(c *gin.Context) {
	var in createCertInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := PostCert{
		PlantID:    in.PlantID,
		CertNo:     in.CertNo,
		StaffName:  in.StaffName,
		StaffCode:  in.StaffCode,
		CourseID:   in.CourseID,
		ValidUntil: in.ValidUntil,
	}
	if err := createCert(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) lockCert(c *gin.Context) {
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
	if name == "" && uid == 0 {
		fail(c, invalid("无法识别当前锁岗操作人"))
		return
	}
	row, err := lockCert(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) unlockCert(c *gin.Context) {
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
	if name == "" && uid == 0 {
		fail(c, invalid("无法识别当前解锁复核人"))
		return
	}
	row, err := unlockCert(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createExam(c *gin.Context) {
	var in createExamInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" && uid == 0 {
		fail(c, invalid("无法识别当前考官身份"))
		return
	}
	now := time.Now()
	row := TrainExam{
		PlantID:        in.PlantID,
		CertID:         in.CertID,
		CourseID:       in.CourseID,
		ExamNo:         in.ExamNo,
		Score:          in.Score,
		TestedAt:       &now,
		Examiner:       name,
		ExaminerUserID: uid,
	}
	if err := createExam(h.DB.WithContext(c.Request.Context()), ids, &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createFee(c *gin.Context) {
	var in createFeeInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" && uid == 0 {
		fail(c, invalid("无法识别当前申报人身份"))
		return
	}
	row := TeacherFee{
		PlantID:         in.PlantID,
		FeeNo:           in.FeeNo,
		TeacherCode:     in.TeacherCode,
		TeacherName:     in.TeacherName,
		PeriodMonth:     in.PeriodMonth,
		Hours:           in.Hours,
		HourlyRateYuan:  in.HourlyRateYuan,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := createFee(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveFee(c *gin.Context) {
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
	if name == "" && uid == 0 {
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	row, err := approveFee(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
