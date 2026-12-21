package dataprivacy

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

func Register(g *gin.RouterGroup, db *gorm.DB) {
	if err := EnsureSchema(db); err != nil {
		panic(err)
	}
	g.GET("/catalogs", list[DataCatalog](db))
	g.POST("/catalogs", createCatalog(db))
	g.GET("/share-reqs", list[ShareRequest](db))
	g.POST("/share-reqs", createRequest(db))
	g.PUT("/share-reqs/:id/approve", approveRequest(db))
	g.GET("/tokens", list[ShareToken](db))
	g.POST("/tokens/:id/consume", consumeToken(db))
	g.PUT("/tokens/:id/revoke", revokeToken(db))
	g.GET("/audit-logs", list[ShareAuditLog](db))
}
func idsFor(c *gin.Context, db *gorm.DB) ([]uint, bool) {
	return resolvePlantIDs(mw.Get(c), db)
}
func resolvePlantIDs(sc *mw.Scope, db *gorm.DB) ([]uint, bool) {
	ids := sc.PlantIDs
	if ids == nil && strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && db.Migrator().HasTable("plants") {
		var ps []struct{ ID uint }
		if db.Table("plants").Select("id").Find(&ps).Error == nil {
			ids = make([]uint, 0, len(ps))
			for _, p := range ps {
				ids = append(ids, p.ID)
			}
		}
	}
	if ids == nil || len(ids) == 0 {
		return nil, false
	}
	return ids, true
}
func parseID(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	return uint(n), e == nil && n > 0
}
func fail(c *gin.Context, code int, msg string) { resp.Fail(c, code, msg) }
func list[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids, ok := idsFor(c, db)
		if !ok {
			fail(c, 403, "无权访问厂站数据")
			return
		}
		var rows []T
		q := httputil.ApplyPlantScope(db.Model(new(T)), "plant_id", ids)
		if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
			n, e := strconv.ParseUint(raw, 10, 32)
			if e != nil || !hasID(ids, uint(n)) {
				fail(c, 403, "无权访问该厂站数据")
				return
			}
			q = q.Where("plant_id = ?", uint(n))
		}
		if e := q.Order("id desc").Find(&rows).Error; e != nil {
			fail(c, 500, "查询失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func hasID(ids []uint, id uint) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
func createCatalog(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids, ok := idsFor(c, db)
		if !ok {
			fail(c, 403, "无权访问厂站数据")
			return
		}
		var in DataCatalog
		if c.ShouldBindJSON(&in) != nil {
			fail(c, 400, "提交数据格式不正确")
			return
		}
		if !hasID(ids, in.PlantID) {
			fail(c, 403, "无权写入该厂站数据")
			return
		}
		in.ID = 0
		if e := validateCatalog(in); e != nil {
			fail(c, 400, e.Error())
			return
		}
		if e := db.Create(&in).Error; e != nil {
			fail(c, 500, "保存目录失败")
			return
		}
		resp.OK(c, in)
	}
}
func createRequest(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids, ok := idsFor(c, db)
		if !ok {
			fail(c, 403, "无权访问厂站数据")
			return
		}
		var in ShareRequest
		if c.ShouldBindJSON(&in) != nil {
			fail(c, 400, "提交数据格式不正确")
			return
		}
		if !hasID(ids, in.PlantID) {
			fail(c, 403, "无权写入该厂站数据")
			return
		}
		var cat DataCatalog
		if e := db.Where("id = ? AND plant_id = ?", in.CatalogID, in.PlantID).First(&cat).Error; e != nil {
			fail(c, 400, "同厂站数据目录不存在")
			return
		}
		if e := validateRequest(in, cat); e != nil {
			fail(c, 400, e.Error())
			return
		}
		in.ID = 0
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), mw.Get(c))
		in.ApplicantUserID = actor.UserID
		if actor.Name != "" {
			in.Applicant = actor.Name
		} else {
			in.Applicant = strings.TrimSpace(in.Applicant)
		}
		in.ConsumerName = strings.TrimSpace(in.ConsumerName)
		if in.ConsumerName == "" || in.Applicant == "" {
			fail(c, 400, "使用方和申请人不能为空")
			return
		}
		in.Approver = ""
		in.ApproverUserID = 0
		in.Status = "待审批"
		in.ApprovedAt = nil
		if e := db.Create(&in).Error; e != nil {
			fail(c, 500, "提交共享申请失败")
			return
		}
		resp.OK(c, in)
	}
}
func approveRequest(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids, ok := idsFor(c, db)
		if !ok {
			fail(c, 403, "无权访问厂站数据")
			return
		}
		id, ok := parseID(c)
		if !ok {
			fail(c, 400, "编号无效")
			return
		}
		var in struct {
			Approver string `json:"approver"`
		}
		if c.ShouldBindJSON(&in) != nil {
			fail(c, 400, "提交数据格式不正确")
			return
		}
		actor := httputil.ResolveActor(db.WithContext(c.Request.Context()), mw.Get(c))
		approver := in.Approver
		if actor.Name != "" {
			approver = actor.Name
		}
		if e := approveByActor(db, id, approver, actor.UserID, ids); e != nil {
			fail(c, 400, e.Error())
			return
		}
		resp.OK(c, gin.H{"approved": true})
	}
}
func consumeToken(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids, ok := idsFor(c, db)
		if !ok {
			fail(c, 403, "无权访问厂站数据")
			return
		}
		id, ok := parseID(c)
		if !ok {
			fail(c, 400, "编号无效")
			return
		}
		var in struct {
			CalledBy string `json:"calledBy"`
		}
		if c.ShouldBindJSON(&in) != nil {
			fail(c, 400, "提交数据格式不正确")
			return
		}
		if e := consume(db, id, in.CalledBy, ids); e != nil {
			fail(c, 400, e.Error())
			return
		}
		resp.OK(c, gin.H{"consumed": true})
	}
}
func revokeToken(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids, ok := idsFor(c, db)
		if !ok {
			fail(c, 403, "无权访问厂站数据")
			return
		}
		id, ok := parseID(c)
		if !ok {
			fail(c, 400, "编号无效")
			return
		}
		var in struct {
			Reason string `json:"reason"`
		}
		if c.ShouldBindJSON(&in) != nil {
			fail(c, 400, "提交数据格式不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		txErr := db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
			var tok ShareToken
			if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}), "plant_id", ids).Where("id = ?", id).First(&tok).Error; e != nil {
				return gorm.ErrRecordNotFound
			}
			res := tx.Model(&ShareToken{}).Where("id = ? AND plant_id = ? AND status = ?", tok.ID, tok.PlantID, "生效中").Update("status", "已吊销")
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return gorm.ErrInvalidTransaction
			}
			return nil
		})
		if txErr != nil {
			if txErr == gorm.ErrRecordNotFound || txErr == gorm.ErrInvalidTransaction {
				fail(c, http.StatusBadRequest, "令牌不存在、无权访问或已失效")
				return
			}
			fail(c, 500, "吊销令牌失败")
			return
		}
		resp.OK(c, gin.H{"revoked": true})
	}
}
