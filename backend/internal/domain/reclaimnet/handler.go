package reclaimnet

import (
	"errors"
	"fmt"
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

var writeMu sync.Mutex

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	g.GET("/contracts", list[ReclaimContract](db))
	g.POST("/contracts", createContract(db))
	g.GET("/quality-logs", list[QualityLog](db))
	g.POST("/quality-logs", createQuality(db))
	g.GET("/return-events", list[ReturnEvent](db))
	g.PUT("/return-events/:id/resume", resumeReturn(db))
	g.GET("/cooling-stats", list[CoolingStat](db))
	g.POST("/cooling-stats", createCooling(db))
}
func scope(c *gin.Context, db *gorm.DB, model any) (*gorm.DB, bool) {
	ids := mw.Get(c).PlantIDs
	q := httputil.ApplyPlantScope(db.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return nil, false
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return nil, false
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, true
}
func allowed(c *gin.Context, plant uint) bool {
	if plant == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, plant) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return false
	}
	return true
}
func list[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []T
		q, ok := scope(c, db, new(T))
		if !ok {
			return
		}
		if err := q.Order("id DESC").Find(&rows).Error; err != nil {
			resp.Fail(c, 500, "查询记录失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func createContract(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v ReclaimContract
		if c.ShouldBindJSON(&v) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !allowed(c, v.PlantID) {
			return
		}
		v.ContractNo = strings.TrimSpace(v.ContractNo)
		v.EnterpriseName = strings.TrimSpace(v.EnterpriseName)
		if v.ContractNo == "" || v.EnterpriseName == "" || !finiteNonnegative(v.UnitPrice, v.QuotaM3Day) {
			resp.Fail(c, 400, "协议信息或水价水量不正确")
			return
		}
		if v.SupplyStatus == "" {
			v.SupplyStatus = "正常供水"
		}
		if v.Status == "" {
			v.Status = "履约中"
		}
		switch v.UsageType {
		case "循环冷却", "工艺冲洗", "绿化杂用":
		default:
			resp.Fail(c, 400, "用水类型无效")
			return
		}
		if err := db.WithContext(c.Request.Context()).Create(&v).Error; err != nil {
			resp.Fail(c, 500, "保存协议失败")
			return
		}
		resp.OK(c, v)
	}
}
func contractInPlant(db *gorm.DB, plant, id uint) error {
	var v ReclaimContract
	if e := db.Where("id = ? AND plant_id = ?", id, plant).First(&v).Error; e != nil {
		return e
	}
	if v.Status != "履约中" {
		return errors.New("协议已到期")
	}
	return nil
}
func createQuality(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v QualityLog
		if c.ShouldBindJSON(&v) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !allowed(c, v.PlantID) {
			return
		}
		if !finiteNonnegative(v.TurbidityNTU, v.ConductivityUS, v.ResidualClMgL) {
			resp.Fail(c, 400, "水质指标必须为有限非负数")
			return
		}
		if v.SampledAt.IsZero() {
			v.SampledAt = time.Now()
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		err := db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
			if e := contractInPlant(tx, v.PlantID, v.ContractID); e != nil {
				return e
			}
			judgeQuality(&v)
			if e := tx.Create(&v).Error; e != nil {
				return e
			}
			if !v.Passed {
				operator := "在线值守系统"
				if sc := mw.Get(c); sc != nil && sc.UserID > 0 {
					operator = fmt.Sprintf("用户#%d", sc.UserID)
				}
				event := ReturnEvent{PlantID: v.PlantID, ContractID: v.ContractID, QualityLogID: v.ID, EventNo: "退水-" + v.SampleNo, TriggerReason: v.FailReason, Operator: operator, Status: "待退水处置", TriggeredAt: v.SampledAt}
				if e := tx.Create(&event).Error; e != nil {
					return e
				}
				return tx.Model(&ReclaimContract{}).Where("id = ? AND plant_id = ?", v.ContractID, v.PlantID).Update("supply_status", "退水停供").Error
			}
			return nil
		})
		if err != nil {
			resp.Fail(c, 400, "采样失败：协议不存在、已到期或数据写入失败")
			return
		}
		resp.OK(c, v)
	}
}
func resumeReturn(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, e := strconv.ParseUint(c.Param("id"), 10, 32)
		if e != nil || id == 0 {
			resp.Fail(c, 400, "退水事件编号无效")
			return
		}
		var in struct {
			Approver   string `json:"approver"`
			ResumeNote string `json:"resumeNote"`
		}
		if c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		in.Approver = strings.TrimSpace(in.Approver)
		writeMu.Lock()
		defer writeMu.Unlock()
		var event ReturnEvent
		err := db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
			ids := mw.Get(c).PlantIDs
			q := httputil.ApplyPlantScope(tx.Model(&ReturnEvent{}), "plant_id", ids)
			if e := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&event, uint(id)).Error; e != nil {
				return e
			}
			if event.Status != "待退水处置" {
				return errors.New("退水事件已恢复供水")
			}
			var contract ReclaimContract
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", event.ContractID, event.PlantID).First(&contract).Error; e != nil {
				return e
			}
			if in.Approver == "" || strings.EqualFold(in.Approver, strings.TrimSpace(event.Operator)) {
				return errors.New("审批人必须填写且不得与操作人相同")
			}
			var count int64
			if e := tx.Model(&QualityLog{}).Where("plant_id = ? AND contract_id = ? AND sampled_at > ? AND passed = ?", event.PlantID, event.ContractID, event.TriggeredAt, true).Count(&count).Error; e != nil {
				return e
			}
			if count == 0 {
				return errors.New("缺少退水触发后的合格采样记录")
			}
			now := time.Now()
			if e := tx.Model(&event).Updates(map[string]any{"status": "已恢复供水", "approver": in.Approver, "resume_note": in.ResumeNote, "resumed_at": now}).Error; e != nil {
				return e
			}
			if e := tx.Model(&contract).Update("supply_status", "正常供水").Error; e != nil {
				return e
			}
			event.Status = "已恢复供水"
			event.Approver = in.Approver
			event.ResumedAt = &now
			event.ResumeNote = in.ResumeNote
			return nil
		})
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				resp.Fail(c, 404, "退水事件不存在或无权访问")
				return
			}
			resp.Fail(c, 400, err.Error())
			return
		}
		resp.OK(c, event)
	}
}
func createCooling(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var v CoolingStat
		if c.ShouldBindJSON(&v) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		if !allowed(c, v.PlantID) {
			return
		}
		if e := calculateCooling(&v); e != nil {
			resp.Fail(c, 400, e.Error())
			return
		}
		if e := contractInPlant(db, v.PlantID, v.ContractID); e != nil {
			resp.Fail(c, 400, "协议不存在或已到期")
			return
		}
		if e := db.WithContext(c.Request.Context()).Create(&v).Error; e != nil {
			resp.Fail(c, 500, "保存置换考核失败")
			return
		}
		resp.OK(c, v)
	}
}

var _ = http.StatusOK
