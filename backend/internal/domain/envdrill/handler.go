package envdrill

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&EnvContingencyPlan{}, &DrillExercise{}, &DrillDefect{}, &PlanRevision{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{db}
	g.GET("/plans", h.plans)
	g.POST("/plans", h.createPlan)
	g.GET("/drills", h.drills)
	g.POST("/drills", h.createDrill)
	g.PUT("/drills/:id/archive", h.archive)
	g.GET("/defects", h.defects)
	g.POST("/defects", h.createDefect)
	g.PUT("/defects/:id/close", h.close)
	g.GET("/revisions", h.revisions)
	g.POST("/revisions", h.createRevision)
	g.PUT("/revisions/:id/approve", h.approve)
}
func (h Handler) scopePlantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil {
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		if len(sc.PlantIDs) == 0 {
			return nil
		}
		return sc.PlantIDs
	}
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if h.DB.WithContext(c.Request.Context()).Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
}
func (h Handler) allowed(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.scopePlantIDs(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func fail(c *gin.Context, e error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(e, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) listing(c *gin.Context, m, out any) {
	ids := h.scopePlantIDs(c)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", n)
	}
	if e := q.Order("id DESC").Limit(500).Find(out).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) plans(c *gin.Context) {
	var x []EnvContingencyPlan
	h.listing(c, &EnvContingencyPlan{}, &x)
}
func (h Handler) drills(c *gin.Context)    { var x []DrillExercise; h.listing(c, &DrillExercise{}, &x) }
func (h Handler) defects(c *gin.Context)   { var x []DrillDefect; h.listing(c, &DrillDefect{}, &x) }
func (h Handler) revisions(c *gin.Context) { var x []PlanRevision; h.listing(c, &PlanRevision{}, &x) }
func (h Handler) createPlan(c *gin.Context) {
	var x EnvContingencyPlan
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	if strings.TrimSpace(x.FilingNo) == "" {
		fail(c, invalid("备案编号必填"))
		return
	}
	x.ID = 0
	x.Status = "有效备案"
	if x.ReviewDueAt == nil || !x.ReviewDueAt.After(time.Now()) {
		x.Status = "逾期需修订"
	}
	if e := h.DB.WithContext(c.Request.Context()).Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) createDrill(c *gin.Context) {
	var x DrillExercise
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.OrganizerUserID = actor.UserID
	if actor.Name != "" {
		x.Organizer = actor.Name
	}
	ids := h.scopePlantIDs(c)
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var p EnvContingencyPlan
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&EnvContingencyPlan{}), "plant_id", ids).Where("plant_id = ?", x.PlantID).First(&p, x.PlanID).Error; e != nil {
			return e
		}
		if p.Status != "有效备案" || p.ReviewDueAt == nil || !p.ReviewDueAt.After(time.Now()) {
			return invalid("预案已逾期或未有效备案，不能发起演练")
		}
		x.ID = 0
		x.Status = "计划中"
		x.Score = 0
		x.ArchivedAt = nil
		return tx.Create(&x).Error
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) getID(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		fail(c, invalid("编号无效"))
		return 0, false
	}
	return uint(n), true
}
func (h Handler) archive(c *gin.Context) {
	id, ok := h.getID(c)
	if !ok {
		return
	}
	var x DrillExercise
	if e := h.DB.First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	var in struct{ Score float64 }
	if !bind(c, &in) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := a.Name
	if strings.TrimSpace(name) == "" {
		name = a.Username
	}
	if e := archive(h.DB.WithContext(c.Request.Context()), id, a, name, in.Score, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已归档"})
}
func (h Handler) createDefect(c *gin.Context) {
	var x DrillDefect
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.OwnerUserID = actor.UserID
	if strings.TrimSpace(x.OwnerName) == "" && actor.Name != "" {
		x.OwnerName = actor.Name
	}
	ids := h.scopePlantIDs(c)
	writeMu.Lock()
	defer writeMu.Unlock()
	e := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var d DrillExercise
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&DrillExercise{}), "plant_id", ids).Where("plant_id = ?", x.PlantID).First(&d, x.DrillID).Error; e != nil {
			return e
		}
		if d.Status == "已归档" {
			return invalid("已归档演练不能登记隐患")
		}
		x.ID = 0
		x.Status = "待整改"
		x.ClosedAt = nil
		x.Verifier = ""
		x.VerifierUserID = 0
		if e := tx.Create(&x).Error; e != nil {
			return e
		}
		if d.Status == "计划中" {
			r := tx.Model(&DrillExercise{}).Where("id = ? AND status = ?", d.ID, "计划中").Update("status", "整改中")
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return invalid("演练状态已变化")
			}
		}
		return nil
	})
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) close(c *gin.Context) {
	id, ok := h.getID(c)
	if !ok {
		return
	}
	var x DrillDefect
	if e := h.DB.First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	var in struct{ RectifyAction string }
	if !bind(c, &in) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := a.Name
	if strings.TrimSpace(name) == "" {
		name = a.Username
	}
	if e := closeDefect(h.DB.WithContext(c.Request.Context()), id, a, name, in.RectifyAction, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已销号"})
}
func (h Handler) createRevision(c *gin.Context) {
	var x PlanRevision
	if !bind(c, &x) {
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	actor := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	x.DrafterUserID = actor.UserID
	if actor.Name != "" {
		x.Drafter = actor.Name
	}
	var p EnvContingencyPlan
	if e := httputil.ApplyPlantScope(h.DB.Model(&EnvContingencyPlan{}), "plant_id", h.scopePlantIDs(c)).Where("plant_id = ?", x.PlantID).First(&p, x.PlanID).Error; e != nil {
		fail(c, e)
		return
	}
	x.ID = 0
	x.Status = "待审批"
	x.Approver = ""
	x.ApproverUserID = 0
	x.ApprovedAt = nil
	if e := h.DB.Create(&x).Error; e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}
func (h Handler) approve(c *gin.Context) {
	id, ok := h.getID(c)
	if !ok {
		return
	}
	var x PlanRevision
	if e := h.DB.First(&x, id).Error; e != nil {
		fail(c, e)
		return
	}
	if !h.allowed(c, x.PlantID) {
		return
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), mw.Get(c))
	name := a.Name
	if strings.TrimSpace(name) == "" {
		name = a.Username
	}
	if e := approve(h.DB.WithContext(c.Request.Context()), id, a, name, time.Now()); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"id": id, "status": "已生效"})
}
