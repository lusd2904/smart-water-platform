package esgcarbon

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	g.GET("/factors", list[EmissionFactor](db))
	g.POST("/factors", saveFactor(db))
	g.PUT("/factors/:id", saveFactor(db))
	g.GET("/inventories", list[CarbonInventory](db))
	g.POST("/inventories", createInventory(db))
	g.GET("/vouchers", list[OffsetVoucher](db))
	g.POST("/vouchers", createVoucher(db))
	g.PUT("/vouchers/:id/retire", retire(db))
	g.GET("/report-locks", list[ReportLock](db))
	g.POST("/report-locks", createReport(db))
	g.PUT("/report-locks/:id/lock", lockReport(db))
}
func permitted(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(mw.Get(c).PlantIDs, id)
}
func fail(c *gin.Context, err error) { resp.Fail(c, 400, err.Error()) }
func list[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Model(new(T))
		raw := strings.TrimSpace(c.Query("plantId"))
		scope := mw.Get(c).PlantIDs
		if raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || !permitted(c, uint(n)) {
				resp.Fail(c, 403, "无权访问该厂站数据")
				return
			}
			q = q.Where("plant_id = ?", n)
		} else {
			q = httputil.ApplyPlantScope(q, "plant_id", scope)
		}
		rows := []T{}
		if err := q.Order("id DESC").Find(&rows).Error; err != nil {
			resp.Fail(c, 500, "查询失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func saveFactor(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v EmissionFactor
		if err := c.ShouldBindJSON(&v); err != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !permitted(c, v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if strings.TrimSpace(v.FactorCode) == "" || strings.TrimSpace(v.Name) == "" || strings.TrimSpace(v.Unit) == "" || strings.TrimSpace(v.SourceDoc) == "" || math.IsNaN(v.ValueKgCO2e) || math.IsInf(v.ValueKgCO2e, 0) || v.ValueKgCO2e < 0 {
			fail(c, errors.New("排放因子信息不正确"))
			return
		}
		if v.Scope != "范围一" && v.Scope != "范围二" && v.Scope != "范围三" {
			fail(c, errors.New("排放范围不正确"))
			return
		}
		if v.Status == "" {
			v.Status = "启用"
		}
		if v.Status != "启用" && v.Status != "停用" {
			fail(c, errors.New("因子状态不正确"))
			return
		}
		if c.Param("id") == "" {
			v.ID = 0
			if err := db.Create(&v).Error; err != nil {
				fail(c, err)
				return
			}
		} else {
			id, err := strconv.ParseUint(c.Param("id"), 10, 32)
			var old EmissionFactor
			if err != nil || db.First(&old, id).Error != nil {
				resp.Fail(c, 404, "记录不存在")
				return
			}
			if !permitted(c, old.PlantID) || old.PlantID != v.PlantID {
				resp.Fail(c, 403, "无权访问该厂站数据")
				return
			}
			v.ID = old.ID
			v.CreatedAt = old.CreatedAt
			if err = db.Save(&v).Error; err != nil {
				fail(c, err)
				return
			}
		}
		resp.OK(c, v)
	}
}
func createInventory(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v CarbonInventory
		if err := c.ShouldBindJSON(&v); err != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !permitted(c, v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if err := CreateInventory(db, &v, true); err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, v)
	}
}
func createVoucher(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v OffsetVoucher
		if err := c.ShouldBindJSON(&v); err != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !permitted(c, v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if v.ReportYear < 2020 || v.ReportYear > 2100 || !validNumbers(v.OffsetTCO2e) || strings.TrimSpace(v.VoucherNo) == "" || strings.TrimSpace(v.RegistryOrg) == "" || (v.VoucherType != "绿证" && v.VoucherType != "CCER") {
			fail(c, errors.New("凭证信息不正确"))
			return
		}
		if v.Status == "" {
			v.Status = "可用"
		}
		if v.Status != "可用" && v.Status != "已核销" {
			fail(c, errors.New("凭证状态不正确"))
			return
		}
		v.ID = 0
		if err := db.Create(&v).Error; err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, v)
	}
}
func createReport(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v ReportLock
		if err := c.ShouldBindJSON(&v); err != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !permitted(c, v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if v.ReportYear < 2020 || v.ReportYear > 2100 || strings.TrimSpace(v.ReportNo) == "" {
			fail(c, errors.New("年报信息不正确"))
			return
		}
		v.ID = 0
		v.Status = "草稿"
		if err := db.Create(&v).Error; err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, v)
	}
}
func retire(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 32)
		var in struct {
			RetiredBy string `json:"retiredBy"`
		}
		if err != nil || c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		var v OffsetVoucher
		if db.First(&v, id).Error != nil {
			resp.Fail(c, 404, "凭证不存在")
			return
		}
		if !permitted(c, v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if err = RetireVoucher(db, uint(id), in.RetiredBy, true); err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, gin.H{"id": id, "status": "已核销"})
	}
}
func lockReport(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 32)
		var in struct {
			VerifierOrg string `json:"verifierOrg"`
			CertNo      string `json:"certNo"`
			Approver    string `json:"approver"`
		}
		if err != nil || c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		var v ReportLock
		if db.First(&v, id).Error != nil {
			resp.Fail(c, 404, "年报不存在")
			return
		}
		if !permitted(c, v.PlantID) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		if err = LockReport(db, uint(id), in.VerifierOrg, in.CertNo, in.Approver, true); err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, gin.H{"id": id, "status": "已锁定"})
	}
}
