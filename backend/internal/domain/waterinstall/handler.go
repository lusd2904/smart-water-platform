package waterinstall

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	return db.AutoMigrate(&InstallApplication{}, &SiteSurvey{}, &ConnectAcceptance{}, &FeeExemption{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/applications", h.applications)
	g.POST("/applications", h.createApplication)
	g.GET("/surveys", h.surveys)
	g.POST("/surveys", h.createSurvey)
	g.PUT("/surveys/:id/approve", h.approveSurvey)
	g.GET("/acceptances", h.acceptances)
	g.POST("/acceptances", h.createAcceptance)
	g.PUT("/acceptances/:id/accept", h.acceptConnection)
	g.GET("/fee-exempts", h.exemptions)
	g.POST("/fee-exempts", h.createExemption)
	g.PUT("/fee-exempts/:id/review", h.reviewExemption)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if db == nil || !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil || len(ids) == 0 {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}
func fail(c *gin.Context, err error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(scopePlantIDs(h.DB, c), id)
}
func (h *Handler) list(c *gin.Context, m, out any) {
	q, e := h.query(c, m)
	if e == nil {
		e = q.Order("id DESC").Find(out).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) applications(c *gin.Context) {
	var x []InstallApplication
	h.list(c, &InstallApplication{}, &x)
}
func (h *Handler) surveys(c *gin.Context) { var x []SiteSurvey; h.list(c, &SiteSurvey{}, &x) }
func (h *Handler) acceptances(c *gin.Context) {
	var x []ConnectAcceptance
	h.list(c, &ConnectAcceptance{}, &x)
}
func (h *Handler) exemptions(c *gin.Context) { var x []FeeExemption; h.list(c, &FeeExemption{}, &x) }
func (h *Handler) related(c *gin.Context, m any, id, plant uint) error {
	q, e := h.query(c, m)
	if e != nil {
		return e
	}
	return q.Clauses(clause.Locking{Strength: "UPDATE"}).First(m, "id = ? AND plant_id = ?", id, plant).Error
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := a.Name
	if name == "" {
		name = a.Username
	}
	return a.UserID, strings.TrimSpace(name)
}
func (h *Handler) deny(c *gin.Context) { fail(c, requestError{403, "无权访问该厂站数据"}) }
func (h *Handler) createApplication(c *gin.Context) {
	var r InstallApplication
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		h.deny(c)
		return
	}
	if strings.TrimSpace(r.AppNo) == "" || strings.TrimSpace(r.ApplicantName) == "" || (r.UserType != "居民" && r.UserType != "非居民" && r.UserType != "小微企业") || !finite(r.CaliberDN) || r.CaliberDN <= 0 {
		fail(c, invalid("报装申请信息无效"))
		return
	}
	r.ID = 0
	r.Status = "待勘察"
	r.MeterNo = ""
	r.ConnectedAt = nil
	r.CreatorUserID, r.Creator = h.actor(c)
	if r.Creator == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&r).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createSurvey(c *gin.Context) {
	var r SiteSurvey
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		h.deny(c)
		return
	}
	if e := h.related(c, &InstallApplication{}, r.AppID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.SurveyorUserID, r.Surveyor = h.actor(c)
	if r.Surveyor == "" {
		fail(c, invalid("无法识别当前踏勘人"))
		return
	}
	now := time.Now()
	r.SurveyedAt = &now
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.ReviewedAt = nil
	if e := createSurvey(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func (h *Handler) approveSurvey(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	plants := scopePlantIDs(h.DB, c)
	if len(plants) == 0 {
		h.deny(c)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审核人"))
		return
	}
	if e = approveSurvey(h.DB.WithContext(c.Request.Context()), id, plants, name, uid); e != nil {
		fail(c, e)
		return
	}
	var r SiteSurvey
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&SiteSurvey{}), "plant_id", plants).First(&r, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createAcceptance(c *gin.Context) {
	var r ConnectAcceptance
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		h.deny(c)
		return
	}
	if e := h.related(c, &InstallApplication{}, r.AppID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.SubmitterUserID, r.Submitter = h.actor(c)
	if r.Submitter == "" {
		fail(c, invalid("无法识别当前填报人"))
		return
	}
	now := time.Now()
	r.SubmittedAt = &now
	r.Acceptor = ""
	r.AcceptorUserID = 0
	r.AcceptedAt = nil
	if e := createAcceptance(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) acceptConnection(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	plants := scopePlantIDs(h.DB, c)
	if len(plants) == 0 {
		h.deny(c)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前验收人"))
		return
	}
	if e = acceptConnection(h.DB.WithContext(c.Request.Context()), id, plants, name, uid); e != nil {
		fail(c, e)
		return
	}
	var r ConnectAcceptance
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ConnectAcceptance{}), "plant_id", plants).First(&r, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createExemption(c *gin.Context) {
	var r FeeExemption
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		h.deny(c)
		return
	}
	if e := h.related(c, &InstallApplication{}, r.AppID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.ApplicantUserID, r.Applicant = h.actor(c)
	if r.Applicant == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	r.Reviewer = ""
	r.ReviewerUserID = 0
	r.ReviewedAt = nil
	if e := createExemption(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) reviewExemption(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	plants := scopePlantIDs(h.DB, c)
	if len(plants) == 0 {
		h.deny(c)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核销人"))
		return
	}
	if e = reviewExemption(h.DB.WithContext(c.Request.Context()), id, plants, name, uid); e != nil {
		fail(c, e)
		return
	}
	var r FeeExemption
	if e = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&FeeExemption{}), "plant_id", plants).First(&r, id).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
