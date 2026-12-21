package publicnotice

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

var transitionMu sync.Mutex

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	g.GET("/quality-reports", list[QualityReport](db))
	g.POST("/quality-reports", createQuality(db))
	g.PUT("/quality-reports/:id/publish", publishQuality(db))
	g.GET("/outage-notices", list[OutageNotice](db))
	g.POST("/outage-notices", createNotice(db))
	g.PUT("/outage-notices/:id/restore", restoreNotice(db))
	g.GET("/restore-logs", list[RestoreLog](db))
	g.GET("/feedbacks", list[PublicFeedback](db))
	g.POST("/feedbacks", createFeedback(db))
	g.PUT("/feedbacks/:id/close", closeFeedback(db))
}
func scope(c *gin.Context) *mw.Scope { return mw.Get(c) }
func scopePlantIDs(db *gorm.DB, s *mw.Scope) []uint {
	if s == nil {
		return []uint{}
	}
	if s.PlantIDs != nil {
		return s.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(s.Role), "admin") || !db.Migrator().HasTable("plants") {
		return []uint{}
	}
	var ids []uint
	if err := db.Table("plants").Pluck("id", &ids).Error; err != nil {
		return []uint{}
	}
	return ids
}
func plantAllowed(db *gorm.DB, c *gin.Context, id uint) bool {
	if id == 0 {
		return false
	}
	return httputil.ContainsPlant(scopePlantIDs(db, scope(c)), id)
}
func scopedQuery(db *gorm.DB, c *gin.Context, model any) (*gorm.DB, bool) {
	s := scope(c)
	if s == nil {
		resp.Fail(c, 403, "无权访问厂站数据")
		return nil, false
	}
	ids := scopePlantIDs(db, s)
	if len(ids) == 0 {
		resp.Fail(c, 403, "无权访问厂站数据")
		return nil, false
	}
	q := httputil.ApplyPlantScope(db.Model(model), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return nil, false
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, true
}
func list[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []T
		q, ok := scopedQuery(db, c, new(T))
		if !ok {
			return
		}
		if err := q.Order("id desc").Find(&rows).Error; err != nil {
			resp.Fail(c, 500, "查询公开信息失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func bind[T any](c *gin.Context, v *T) bool {
	if c.ShouldBindJSON(v) != nil {
		resp.Fail(c, 400, "提交数据格式不正确")
		return false
	}
	return true
}
func createQuality(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v QualityReport
		if !bind(c, &v) {
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), scope(c))
		v.ID = 0
		v.PreparerUserID = actor.UserID
		if actor.Name != "" {
			v.Preparer = actor.Name
		}
		v.Reviewer = ""
		v.ReviewerUserID = 0
		v.Status = "草稿"
		v.PublishedAt = nil
		if !plantAllowed(db, c, v.PlantID) {
			resp.Fail(c, 403, "无权写入该厂站数据")
			return
		}
		if err := validateQuality(&v); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Create(&v).Error; err != nil {
			resp.Fail(c, 500, "保存水质月报失败")
			return
		}
		resp.OK(c, v)
	}
}
func publishQuality(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, e := strconv.ParseUint(c.Param("id"), 10, 32)
		if e != nil || id == 0 {
			resp.Fail(c, 400, "记录编号不正确")
			return
		}
		var in struct {
			Reviewer string `json:"reviewer"`
		}
		if !bind(c, &in) {
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), scope(c))
		if actor.Name != "" {
			in.Reviewer = actor.Name
		}
		in.Reviewer = strings.TrimSpace(in.Reviewer)
		if in.Reviewer == "" {
			resp.Fail(c, 400, "审签人不能为空")
			return
		}
		transitionMu.Lock()
		defer transitionMu.Unlock()
		err := db.Transaction(func(tx *gorm.DB) error {
			var row QualityReport
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, uint(id)).Error; e != nil {
				return e
			}
			if !plantAllowed(tx, c, row.PlantID) {
				return errForbidden
			}
			if (actor.UserID > 0 && row.PreparerUserID > 0 && actor.UserID == row.PreparerUserID) || strings.EqualFold(in.Reviewer, strings.TrimSpace(row.Preparer)) {
				return errReviewer
			}
			now := time.Now()
			res := tx.Model(&QualityReport{}).Where("id = ? AND status = ?", id, "草稿").Updates(map[string]any{"reviewer": in.Reviewer, "reviewer_user_id": actor.UserID, "status": "已发布", "published_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errConflict
			}
			row.Reviewer = in.Reviewer
			row.Status = "已发布"
			row.PublishedAt = &now
			return nil
		})
		if err != nil {
			transitionError(c, err, "发布水质月报失败")
			return
		}
		resp.OK(c, gin.H{"id": id, "status": "已发布"})
	}
}
func createNotice(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v OutageNotice
		if !bind(c, &v) {
			return
		}
		v.ID = 0
		v.Status = "公示中"
		if !plantAllowed(db, c, v.PlantID) {
			resp.Fail(c, 403, "无权写入该厂站数据")
			return
		}
		if err := validateNotice(&v); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Create(&v).Error; err != nil {
			resp.Fail(c, 500, "保存停水公告失败")
			return
		}
		resp.OK(c, v)
	}
}
func restoreNotice(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, e := strconv.ParseUint(c.Param("id"), 10, 32)
		if e != nil || id == 0 {
			resp.Fail(c, 400, "记录编号不正确")
			return
		}
		var in struct {
			RestoreNo string `json:"restoreNo"`
			Operator  string `json:"operator"`
			Note      string `json:"note"`
		}
		if !bind(c, &in) {
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), scope(c))
		in.RestoreNo = strings.TrimSpace(in.RestoreNo)
		in.Operator = strings.TrimSpace(in.Operator)
		if actor.UserID > 0 {
			actorName := strings.TrimSpace(actor.Name)
			if actorName == "" {
				actorName = strings.TrimSpace(actor.Username)
			}
			if actorName == "" {
				actorName = "用户#" + strconv.FormatUint(uint64(actor.UserID), 10)
			}
			in.Operator = actorName
		}
		if in.RestoreNo == "" || in.Operator == "" {
			resp.Fail(c, 400, "复水编号和操作人不能为空")
			return
		}
		transitionMu.Lock()
		defer transitionMu.Unlock()
		err := db.Transaction(func(tx *gorm.DB) error {
			var row OutageNotice
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, uint(id)).Error; e != nil {
				return e
			}
			if !plantAllowed(tx, c, row.PlantID) {
				return errForbidden
			}
			now := time.Now()
			res := tx.Model(&OutageNotice{}).Where("id = ? AND status = ?", id, "公示中").Update("status", "已复水")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errConflict
			}
			log := RestoreLog{PlantID: row.PlantID, NoticeID: row.ID, RestoreNo: in.RestoreNo, Operator: in.Operator, OperatorUserID: actor.UserID, Note: in.Note, RestoredAt: now}
			return tx.Create(&log).Error
		})
		if err != nil {
			transitionError(c, err, "复水登记失败")
			return
		}
		resp.OK(c, gin.H{"id": id, "status": "已复水"})
	}
}
func createFeedback(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v PublicFeedback
		if !bind(c, &v) {
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), scope(c))
		v.ID = 0
		v.HandlerUserID = actor.UserID
		if actor.Name != "" {
			v.Handler = actor.Name
		}
		v.Reviewer = ""
		v.ReviewerUserID = 0
		v.Status = "待回访"
		v.ClosedAt = nil
		if !plantAllowed(db, c, v.PlantID) {
			resp.Fail(c, 403, "无权写入该厂站数据")
			return
		}
		if err := validateFeedback(&v); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		var notice OutageNotice
		if err := db.Where("id = ? AND plant_id = ?", v.NoticeID, v.PlantID).First(&notice).Error; err != nil {
			resp.Fail(c, 400, "关联公告不存在或不属于该厂站")
			return
		}
		if err := db.Create(&v).Error; err != nil {
			resp.Fail(c, 500, "保存公众回访失败")
			return
		}
		resp.OK(c, v)
	}
}
func closeFeedback(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, e := strconv.ParseUint(c.Param("id"), 10, 32)
		if e != nil || id == 0 {
			resp.Fail(c, 400, "记录编号不正确")
			return
		}
		var in struct {
			Reviewer string `json:"reviewer"`
		}
		if !bind(c, &in) {
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), scope(c))
		if actor.Name != "" {
			in.Reviewer = actor.Name
		}
		in.Reviewer = strings.TrimSpace(in.Reviewer)
		if in.Reviewer == "" {
			resp.Fail(c, 400, "复核人不能为空")
			return
		}
		transitionMu.Lock()
		defer transitionMu.Unlock()
		err := db.Transaction(func(tx *gorm.DB) error {
			var row PublicFeedback
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, uint(id)).Error; e != nil {
				return e
			}
			if !plantAllowed(tx, c, row.PlantID) {
				return errForbidden
			}
			if (actor.UserID > 0 && row.HandlerUserID > 0 && actor.UserID == row.HandlerUserID) || strings.EqualFold(in.Reviewer, strings.TrimSpace(row.Handler)) {
				return errReviewer
			}
			now := time.Now()
			res := tx.Model(&PublicFeedback{}).Where("id = ? AND status = ?", id, "待回访").Updates(map[string]any{"reviewer": in.Reviewer, "reviewer_user_id": actor.UserID, "status": "已闭环", "closed_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errConflict
			}
			return nil
		})
		if err != nil {
			transitionError(c, err, "回访闭环失败")
			return
		}
		resp.OK(c, gin.H{"id": id, "status": "已闭环"})
	}
}

var (
	errForbidden = &httpError{403, "无权访问该厂站数据"}
	errReviewer  = &httpError{400, "必须由不同人员审签"}
	errConflict  = &httpError{409, "记录状态已变化，请刷新后重试"}
)

type httpError struct {
	code    int
	message string
}

func (e *httpError) Error() string { return e.message }
func transitionError(c *gin.Context, err error, fallback string) {
	if e, ok := err.(*httpError); ok {
		resp.Fail(c, e.code, e.message)
		return
	}
	if err == gorm.ErrRecordNotFound {
		resp.Fail(c, 404, "记录不存在")
		return
	}
	resp.Fail(c, http.StatusInternalServerError, fallback)
}
