package ruralwq

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&RuralWaterWorks{}, &DisinfectSample{}, &EmergencyTruckOrder{}, &WorksRestoreReview{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/works", h.works)
	g.POST("/works", h.createWorks)
	g.GET("/samples", h.samples)
	g.POST("/samples", h.createSample)
	g.GET("/trucks", h.trucks)
	g.POST("/trucks", h.createTruck)
	g.PUT("/trucks/:id/receive", h.receiveTruck)
	g.GET("/restores", h.restores)
	g.POST("/restores", h.createRestore)
	g.PUT("/restores/:id/approve", h.approveRestore)
}
func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		_ = db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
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
func (h *Handler) query(c *gin.Context, model any) (*gorm.DB, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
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
func (h *Handler) works(c *gin.Context)   { var x []RuralWaterWorks; h.list(c, &RuralWaterWorks{}, &x) }
func (h *Handler) samples(c *gin.Context) { var x []DisinfectSample; h.list(c, &DisinfectSample{}, &x) }
func (h *Handler) trucks(c *gin.Context) {
	var x []EmergencyTruckOrder
	h.list(c, &EmergencyTruckOrder{}, &x)
}
func (h *Handler) restores(c *gin.Context) {
	var x []WorksRestoreReview
	h.list(c, &WorksRestoreReview{}, &x)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(scopePlantIDs(h.DB, c), id)
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := a.Name
	if name == "" {
		name = a.Username
	}
	return a.UserID, strings.TrimSpace(name)
}
func (h *Handler) related(c *gin.Context, worksID, plantID uint) error {
	var w RuralWaterWorks
	q, _ := h.query(c, &RuralWaterWorks{})
	if q == nil {
		return requestError{403, "无权访问该厂站数据"}
	}
	return q.First(&w, "id = ? AND plant_id = ?", worksID, plantID).Error
}
func (h *Handler) createWorks(c *gin.Context) {
	var r RuralWaterWorks
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if !finite(r.DesignM3Day) || r.DesignM3Day < 0 || r.CoveredPop < 0 || strings.TrimSpace(r.WorksCode) == "" || (r.ScaleType != "千吨万人" && r.ScaleType != "千人以上" && r.ScaleType != "千人以下") {
		fail(c, invalid("水厂基础信息无效"))
		return
	}
	r.ID = 0
	r.Status = "正常供水"
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error { return tx.Create(&r).Error }); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createSample(c *gin.Context) {
	var r DisinfectSample
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.WorksID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	now := time.Now()
	r.SampledAt = &now
	r.AnalystUserID, r.Analyst = h.actor(c)
	if r.Analyst == "" {
		fail(c, invalid("无法识别当前化验员"))
		return
	}
	if e := createSample(h.DB.WithContext(c.Request.Context()), &r); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createTruck(c *gin.Context) {
	var r EmergencyTruckOrder
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.WorksID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.DispatcherUserID, r.Dispatcher = h.actor(c)
	r.Receiver = ""
	r.ReceiverUserID = 0
	r.ReceivedAt = nil
	if r.Dispatcher == "" {
		fail(c, invalid("无法识别当前调度人"))
		return
	}
	if e := createTruck(h.DB.WithContext(c.Request.Context()), &r); e != nil {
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
func (h *Handler) receiveTruck(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	name = strings.TrimSpace(name)
	if name == "" {
		fail(c, invalid("无法识别当前签收人"))
		return
	}
	e = receiveTruck(h.DB.WithContext(c.Request.Context()), id, scopePlantIDs(h.DB, c), name, uid)
	if e != nil {
		fail(c, e)
		return
	}
	var row EmergencyTruckOrder
	q, _ := h.query(c, &EmergencyTruckOrder{})
	if q != nil {
		e = q.First(&row, id).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createRestore(c *gin.Context) {
	var r WorksRestoreReview
	if !bind(c, &r) {
		return
	}
	if !h.authorized(c, r.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	if e := h.related(c, r.WorksID, r.PlantID); e != nil {
		fail(c, e)
		return
	}
	r.ID = 0
	r.ApplicantUserID, r.Applicant = h.actor(c)
	r.Approver = ""
	r.ApproverUserID = 0
	r.ApprovedAt = nil
	r.Status = "待复核"
	if r.Applicant == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	var w RuralWaterWorks
	if e := httputil.ApplyPlantScope(h.DB.Model(&RuralWaterWorks{}), "plant_id", scopePlantIDs(h.DB, c)).First(&w, "id = ? AND plant_id = ?", r.WorksID, r.PlantID).Error; e != nil {
		fail(c, e)
		return
	}
	if w.Status != "超标停供" && w.Status != "应急保障中" {
		fail(c, invalid("正常供水水厂无需申请复供"))
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var current RuralWaterWorks
		if e := httputil.ApplyPlantScope(tx.Model(&RuralWaterWorks{}), "plant_id", scopePlantIDs(h.DB, c)).Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ? AND plant_id = ?", r.WorksID, r.PlantID).Error; e != nil {
			return e
		}
		if current.Status != "超标停供" && current.Status != "应急保障中" {
			return invalid("正常供水水厂无需申请复供")
		}
		return tx.Create(&r).Error
	}); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) approveRestore(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前批准人"))
		return
	}
	e = approveRestore(h.DB.WithContext(c.Request.Context()), id, scopePlantIDs(h.DB, c), name, uid)
	if e != nil {
		fail(c, e)
		return
	}
	var row WorksRestoreReview
	q, _ := h.query(c, &WorksRestoreReview{})
	if q != nil {
		e = q.First(&row, id).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, row)
}
