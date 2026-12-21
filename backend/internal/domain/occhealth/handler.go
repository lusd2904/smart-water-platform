package occhealth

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
	return db.AutoMigrate(&HazardPost{}, &EnvMonitor{}, &MedicalExam{}, &PPEIssue{}, &PPEIssueLog{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/posts", h.listPosts)
	g.POST("/posts", h.createPost)
	g.PUT("/posts/:id/unlock", h.unlockPost)
	g.GET("/monitors", h.listMonitors)
	g.POST("/monitors", h.createMonitor)
	g.GET("/exams", h.listExams)
	g.POST("/exams", h.createExam)
	g.PUT("/exams/:id/unlock", h.unlockExam)
	g.GET("/ppe", h.listPPE)
	g.POST("/ppe", h.replenish)
	g.GET("/ppe-logs", h.listLogs)
	g.POST("/ppe-logs", h.issue)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	s := mw.Get(c)
	if s == nil {
		return []uint{}
	}
	if strings.EqualFold(strings.TrimSpace(s.Role), "admin") && s.PlantIDs == nil {
		if !db.Migrator().HasTable("plants") {
			return []uint{}
		}
		var ids []uint
		if db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return []uint{}
		}
		return ids
	}
	return s.PlantIDs
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, []uint, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, ids, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, ids, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, ids, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, ids, nil
}
func fail(c *gin.Context, e error) {
	var r requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(e, &r) {
		code, msg = r.code, r.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h *Handler) list(c *gin.Context, m, out any) {
	q, _, e := h.query(c, m)
	if e == nil {
		e = q.Order("id DESC").Find(out).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) listPosts(c *gin.Context)    { var a []HazardPost; h.list(c, &HazardPost{}, &a) }
func (h *Handler) listMonitors(c *gin.Context) { var a []EnvMonitor; h.list(c, &EnvMonitor{}, &a) }
func (h *Handler) listExams(c *gin.Context)    { var a []MedicalExam; h.list(c, &MedicalExam{}, &a) }
func (h *Handler) listPPE(c *gin.Context)      { var a []PPEIssue; h.list(c, &PPEIssue{}, &a) }
func (h *Handler) listLogs(c *gin.Context)     { var a []PPEIssueLog; h.list(c, &PPEIssueLog{}, &a) }
func (h *Handler) allowed(c *gin.Context, p uint) bool {
	if !httputil.ContainsPlant(scopePlantIDs(h.DB, c), p) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return false
	}
	return true
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	n := strings.TrimSpace(a.Name)
	if n == "" {
		n = strings.TrimSpace(a.Username)
	}
	return a.UserID, n
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) createPost(c *gin.Context) {
	var v HazardPost
	if !bind(c, &v) {
		return
	}
	if !h.allowed(c, v.PlantID) {
		return
	}
	if strings.TrimSpace(v.PostCode) == "" || strings.TrimSpace(v.PostName) == "" || !finite(v.LimitVal) || v.LimitVal < 0 || (v.HazardFactor != "氯气" && v.HazardFactor != "硫化氢" && v.HazardFactor != "噪声" && v.HazardFactor != "粉尘") {
		fail(c, invalid("岗位信息或危害因素无效"))
		return
	}
	v.ID = 0
	v.Status = "正常受控"
	v.LastExceedAt = nil
	v.Unlocker = ""
	v.UnlockerUserID = 0
	v.UnlockedAt = nil
	if e := h.DB.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createMonitor(c *gin.Context) {
	var v EnvMonitor
	if !bind(c, &v) {
		return
	}
	if !h.allowed(c, v.PlantID) {
		return
	}
	v.MonitorUserID, v.Monitor = h.actor(c)
	if v.Monitor == "" {
		fail(c, invalid("无法识别当前监测人"))
		return
	}
	v.SampledAt = nil
	if e := createMonitor(h.DB.WithContext(c.Request.Context()), scopePlantIDs(h.DB, c), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) createExam(c *gin.Context) {
	var v MedicalExam
	if !bind(c, &v) {
		return
	}
	if !h.allowed(c, v.PlantID) {
		return
	}
	if v.ExaminedAt == nil || v.ExaminedAt.IsZero() {
		fail(c, invalid("员工信息和检查日期不能为空"))
		return
	}
	if v.ExaminedAt.After(time.Now().Add(time.Minute)) {
		fail(c, invalid("体检日期不得晚于当前时间"))
		return
	}
	v.RegistrarUserID, v.Registrar = h.actor(c)
	if v.Registrar == "" {
		fail(c, invalid("无法识别当前登记人"))
		return
	}
	if e := createExam(h.DB.WithContext(c.Request.Context()), scopePlantIDs(h.DB, c), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) id(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) unlockPost(c *gin.Context) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := h.id(c)
	uid, name := h.actor(c)
	if e == nil && name == "" {
		e = invalid("无法识别当前审批人")
	}
	if e == nil {
		e = unlockPost(h.DB.WithContext(c.Request.Context()), ids, id, uid, name)
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "正常受控"})
}
func (h *Handler) unlockExam(c *gin.Context) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	id, e := h.id(c)
	uid, name := h.actor(c)
	if e == nil && name == "" {
		e = invalid("无法识别当前审签人")
	}
	if e == nil {
		e = unlockExam(h.DB.WithContext(c.Request.Context()), ids, id, uid, name)
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "qualification": "允许上岗"})
}
func (h *Handler) replenish(c *gin.Context) {
	var v PPEIssue
	if !bind(c, &v) {
		return
	}
	if !h.allowed(c, v.PlantID) {
		return
	}
	if e := replenishPPE(h.DB.WithContext(c.Request.Context()), scopePlantIDs(h.DB, c), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func (h *Handler) issue(c *gin.Context) {
	var v PPEIssueLog
	if !bind(c, &v) {
		return
	}
	if !h.allowed(c, v.PlantID) {
		return
	}
	v.IssuerUserID, v.Issuer = h.actor(c)
	if v.Issuer == "" {
		fail(c, invalid("无法识别当前发放人"))
		return
	}
	if e := issuePPE(h.DB.WithContext(c.Request.Context()), scopePlantIDs(h.DB, c), &v); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, v)
}
func serverNow() *time.Time { n := time.Now(); return &n }
