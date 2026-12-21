package grpaudit

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
)

// RegisterRoutes 挂载集团审计合规业务接口。
func RegisterRoutes(g *gin.RouterGroup, db *gorm.DB) {
	g.GET("/decisions", list[Decision](db))
	g.POST("/decisions", save[Decision](db, false))
	g.PUT("/decisions/:id", save[Decision](db, true))
	g.GET("/issues", list[AuditIssue](db))
	g.POST("/issues", save[AuditIssue](db, false))
	g.PUT("/issues/:id", save[AuditIssue](db, true))
	g.GET("/bids", list[BidCase](db))
	g.POST("/bids", save[BidCase](db, false))
	g.PUT("/bids/:id", save[BidCase](db, true))
	g.GET("/legal", list[LegalCase](db))
	g.POST("/legal", save[LegalCase](db, false))
	g.PUT("/legal/:id", save[LegalCase](db, true))
}
func allowed(c *gin.Context, id uint) bool { return httputil.ContainsPlant(mw.Get(c).PlantIDs, id) }
func scoped(c *gin.Context, db *gorm.DB) (*gorm.DB, bool) {
	ids := mw.Get(c).PlantIDs
	q := httputil.ApplyPlantScope(db, "plant_id", ids)
	raw, present := c.GetQuery("plantId")
	if !present {
		return q, true
	}
	n, e := strconv.ParseUint(raw, 10, 32)
	if e != nil || n == 0 || !httputil.ContainsPlant(ids, uint(n)) {
		return nil, false
	}
	return q.Where("plant_id = ?", n), true
}
func list[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, ok := scoped(c, db.Model(new(T)))
		if !ok {
			c.JSON(403, gin.H{"code": 403, "msg": "无权访问该厂站数据"})
			return
		}
		var rows []T
		if q.Order("id DESC").Find(&rows).Error != nil {
			c.JSON(500, gin.H{"code": 500, "msg": "查询失败"})
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"list": rows}})
	}
}
func save[T any](db *gorm.DB, update bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in T
		if c.ShouldBindJSON(&in) != nil {
			c.JSON(400, gin.H{"code": 400, "msg": "提交内容格式不正确"})
			return
		}
		plant := uint(0)
		switch v := any(&in).(type) {
		case *Decision:
			plant = v.PlantID
			if e := ValidateDecision(*v); e != nil {
				c.JSON(400, gin.H{"code": 400, "msg": e.Error()})
				return
			}
		case *AuditIssue:
			plant = v.PlantID
			if e := ValidateIssue(*v); e != nil {
				c.JSON(400, gin.H{"code": 400, "msg": e.Error()})
				return
			}
		case *BidCase:
			plant = v.PlantID
			if strings.TrimSpace(v.Lot) == "" || strings.TrimSpace(v.Bidder) == "" || v.QuoteWan <= 0 {
				c.JSON(400, gin.H{"code": 400, "msg": "标段、投标单位及有效报价不能为空"})
				return
			}
			if (v.Status == "已定标" || v.Status == "已废标") && strings.TrimSpace(v.CheckSign) == "" {
				c.JSON(400, gin.H{"code": 400, "msg": "定标解冻或废标闭环须先完成纪检核查签字"})
				return
			}
		case *LegalCase:
			plant = v.PlantID
			if strings.TrimSpace(v.Title) == "" || v.AmountWan < 0 {
				c.JSON(400, gin.H{"code": 400, "msg": "案件名称或涉案金额不正确"})
				return
			}
		}
		if !allowed(c, plant) {
			c.JSON(403, gin.H{"code": 403, "msg": "无权写入该厂站数据"})
			return
		}
		if update {
			id, e := strconv.ParseUint(c.Param("id"), 10, 32)
			if e != nil || id == 0 {
				c.JSON(400, gin.H{"code": 400, "msg": "记录编号不正确"})
				return
			}
			old := new(T)
			q, ok := scoped(c, db.Model(new(T)))
			if !ok {
				c.JSON(403, gin.H{"code": 403, "msg": "无权访问该厂站数据"})
				return
			}
			if q.First(old, id).Error != nil {
				c.JSON(404, gin.H{"code": 404, "msg": "记录不存在"})
				return
			}
			switch v := any(old).(type) {
			case *Decision:
				if !allowed(c, v.PlantID) {
					c.JSON(403, gin.H{"code": 403, "msg": "无权访问该厂站数据"})
					return
				}
			case *AuditIssue:
				if !allowed(c, v.PlantID) {
					c.JSON(403, gin.H{"code": 403, "msg": "无权访问该厂站数据"})
					return
				}
			case *BidCase:
				if !allowed(c, v.PlantID) {
					c.JSON(403, gin.H{"code": 403, "msg": "无权访问该厂站数据"})
					return
				}
			}
			rv := any(&in)
			switch v := rv.(type) {
			case *Decision:
				v.ID = uint(id)
			case *AuditIssue:
				v.ID = uint(id)
			case *BidCase:
				v.ID = uint(id)
			case *LegalCase:
				v.ID = uint(id)
			}
			if db.Save(&in).Error != nil {
				c.JSON(500, gin.H{"code": 500, "msg": "保存失败"})
				return
			}
		} else {
			if db.Create(&in).Error != nil {
				c.JSON(500, gin.H{"code": 500, "msg": "保存失败"})
				return
			}
		}
		if bid, ok := any(&in).(*BidCase); ok {
			var rows []BidCase
			q := httputil.ApplyPlantScope(db.Model(&BidCase{}), "plant_id", mw.Get(c).PlantIDs)
			q.Where("plant_id = ? AND lot = ?", bid.PlantID, bid.Lot).Find(&rows)
			if DetectBidRisk(rows) && !((bid.Status == "已定标" || bid.Status == "已废标") && strings.TrimSpace(bid.CheckSign) != "") {
				httputil.ApplyPlantScope(db.Model(&BidCase{}), "plant_id", mw.Get(c).PlantIDs).Where("id = ?", bid.ID).Update("status", "frozen")
				bid.Status = "frozen"
			}
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": in})
	}
}
