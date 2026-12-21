package eampro

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"sync"
)

func RegisterRoutes(g *gin.RouterGroup, db *gorm.DB) {
	var once sync.Once
	var schemaErr error
	g.Use(func(c *gin.Context) {
		once.Do(func() { schemaErr = EnsureSchema(db) })
		if schemaErr != nil {
			resp.Fail(c, 500, "领域表初始化失败")
			return
		}
		c.Next()
	})

	g.GET("/cbm", func(c *gin.Context) { list[CbmRecord](c, db) })
	g.POST("/cbm", func(c *gin.Context) {
		var x CbmRecord
		if !bind(c, &x) {
			return
		}
		x.Health, x.RULHours, x.Status = CalculateCBM(x.Vibration, x.Temperature, x.IronPpm)
		create(c, db, &x)
	})
	g.PUT("/cbm/:id/work-order", func(c *gin.Context) {
		var in struct {
			WorkOrder string `json:"workOrder"`
		}
		if !bind(c, &in) {
			return
		}
		update[CbmRecord](c, db, func(x *CbmRecord) error {
			if strings.TrimSpace(in.WorkOrder) == "" {
				return errors.New("请填写检修任务单号")
			}
			x.WorkOrder = in.WorkOrder
			x.Status = "已派检修"
			return nil
		})
	})
	g.GET("/stocks", func(c *gin.Context) { list[SpareStock](c, db) })
	g.POST("/stocks", func(c *gin.Context) {
		var x SpareStock
		if !bind(c, &x) {
			return
		}
		x.SafetyStock, x.ReorderPoint, x.Suggested = CalculateStock(x.OnHand, x.DailyUse, x.LeadDays, x.SafetyDays)
		create(c, db, &x)
	})
	g.GET("/vmi", func(c *gin.Context) { list[VMISettlement](c, db) })
	g.POST("/vmi", func(c *gin.Context) {
		var x VMISettlement
		if !bind(c, &x) {
			return
		}
		if x.Settled != 0 {
			fail(c, "请先登记消耗，再通过结算操作发起结算")
			return
		}
		x.Status = "待登记消耗"
		create(c, db, &x)
	})
	g.PUT("/vmi/:id/consume", func(c *gin.Context) {
		var in struct {
			Consumed float64 `json:"consumed"`
		}
		if !bind(c, &in) {
			return
		}
		update[VMISettlement](c, db, func(x *VMISettlement) error {
			if in.Consumed <= 0 {
				return errors.New("真实领用消耗必须大于零")
			}
			x.Consumed += in.Consumed
			x.Status = "待结算"
			return nil
		})
	})
	g.PUT("/vmi/:id/settle", func(c *gin.Context) {
		var in struct{ Quantity float64 }
		if !bind(c, &in) {
			return
		}
		update[VMISettlement](c, db, func(x *VMISettlement) error {
			if in.Quantity <= 0 {
				return errors.New("结算数量必须大于零")
			}
			if e := validateSettlement(x.Consumed, x.Settled+in.Quantity); e != nil {
				return e
			}
			x.Settled = httputil.Round(x.Settled+in.Quantity, 3)
			x.Status = "已结算"
			return nil
		})
	})
	g.GET("/suppliers", func(c *gin.Context) { list[Supplier](c, db) })
	g.POST("/suppliers", func(c *gin.Context) {
		var x Supplier
		if !bind(c, &x) {
			return
		}
		create(c, db, &x)
	})
	g.PUT("/suppliers/:id/blacklist", func(c *gin.Context) {
		var in struct {
			Blacklisted bool `json:"blacklisted"`
		}
		if !bind(c, &in) {
			return
		}
		update[Supplier](c, db, func(x *Supplier) error {
			x.Blacklisted = in.Blacklisted
			if in.Blacklisted {
				x.Status = "黑名单"
			} else {
				x.Status = "待准入"
			}
			return nil
		})
	})
	g.PUT("/suppliers/:id/admission", func(c *gin.Context) {
		var in struct{ Status string }
		if !bind(c, &in) {
			return
		}
		if in.Status != "待准入" && in.Status != "准入有效" && in.Status != "待年审" && in.Status != "已退出" {
			fail(c, "准入阶段无效")
			return
		}
		update[Supplier](c, db, func(x *Supplier) error {
			if x.Blacklisted {
				return errors.New("黑名单供应商不得变更准入")
			}
			x.Status = in.Status
			return nil
		})
	})
	g.GET("/bids", func(c *gin.Context) { list[Bid](c, db) })
	g.POST("/bids", func(c *gin.Context) {
		var x Bid
		if !bind(c, &x) {
			return
		}
		var s Supplier
		if e := db.First(&s, x.SupplierID).Error; e != nil {
			fail(c, "供应商不存在")
			return
		}
		if !allowed(c, s.PlantID) {
			return
		}
		if s.PlantID != x.PlantID {
			fail(c, "供应商与招标项目必须属于同一厂站")
			return
		}
		if s.Blacklisted {
			fail(c, "黑名单供应商禁止投标")
			return
		}
		if x.TechWeight < 0 || x.BizWeight < 0 || x.TechWeight+x.BizWeight != 100 || x.TechScore < 0 || x.TechScore > 100 || x.BizScore < 0 || x.BizScore > 100 {
			fail(c, "技术商务权重之和须为100，评分须在0至100之间")
			return
		}
		x.TotalScore = httputil.Round((x.TechScore*x.TechWeight+x.BizScore*x.BizWeight)/100, 2)
		x.Status = "评标中"
		create(c, db, &x)
	})
	g.PUT("/bids/:id/award", func(c *gin.Context) {
		var in struct {
			Applicant string `json:"applicant"`
			Approver  string `json:"approver"`
		}
		if !bind(c, &in) {
			return
		}
		update[Bid](c, db, func(b *Bid) error {
			if b.Status == "已定标" {
				return errors.New("项目已定标，不得重复审批")
			}
			var s Supplier
			if e := db.First(&s, b.SupplierID).Error; e != nil {
				return errors.New("供应商不存在")
			}
			in.Applicant = strings.TrimSpace(in.Applicant)
			in.Approver = strings.TrimSpace(in.Approver)
			if b.Applicant != "" && b.Applicant != in.Applicant {
				return errors.New("定标申请人与投标登记不一致")
			}
			if e := validateAward(s, in.Applicant, in.Approver); e != nil {
				return e
			}
			b.Applicant = in.Applicant
			b.Approver = in.Approver
			b.Status = "已定标"
			return nil
		})
	})
	g.GET("/lcc", func(c *gin.Context) { list[LCCRecord](c, db) })
	g.POST("/lcc", func(c *gin.Context) {
		var x LCCRecord
		if !bind(c, &x) {
			return
		}
		if x.Stage != "采购" && x.Stage != "转固" && x.Stage != "维保" && x.Stage != "大修" && x.Stage != "报废" {
			fail(c, "生命周期阶段无效")
			return
		}
		create(c, db, &x)
	})
	g.GET("/scrap", func(c *gin.Context) { list[ScrapApproval](c, db) })
	g.POST("/scrap", func(c *gin.Context) {
		var x ScrapApproval
		if !bind(c, &x) {
			return
		}
		if e := validateScrap(x.FinanceSigner, x.EquipmentSigner); e != nil {
			fail(c, e.Error())
			return
		}
		if !allowed(c, x.PlantID) {
			return
		}
		var costs []LCCRecord
		if e := db.Where("plant_id = ? AND asset_code = ?", x.PlantID, x.AssetCode).Find(&costs).Error; e != nil {
			fail(c, "成本归集查询失败")
			return
		}
		x.NetResidual = 0
		for _, v := range costs {
			if v.Stage == "报废" {
				x.NetResidual -= v.Amount
			} else if v.Stage == "采购" || v.Stage == "转固" || v.Stage == "大修" {
				x.NetResidual += v.Amount
			}
		}
		x.NetResidual = httputil.Round(max(0, x.NetResidual-x.AccumulatedDepreciation), 2)
		x.Status = "已审签"
		create(c, db, &x)
	})
}
func fail(c *gin.Context, msg string) { resp.Fail(c, http.StatusBadRequest, msg) }
func bind(c *gin.Context, v any) bool {
	if e := c.ShouldBindJSON(v); e != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func allowed(c *gin.Context, id uint) bool {
	if !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		resp.Fail(c, 403, "无权访问该厂站")
		return false
	}
	return true
}
func create[T any](c *gin.Context, db *gorm.DB, x *T) {
	v := reflect.ValueOf(x).Elem()
	if !allowed(c, uint(v.FieldByName("PlantID").Uint())) {
		return
	}
	v.FieldByName("Base").FieldByName("ID").SetUint(0)
	if e := validateRecord(x); e != nil {
		fail(c, e.Error())
		return
	}

	if e := db.Create(x).Error; e != nil {
		resp.Fail(c, 400, "保存失败")
		return
	}
	resp.OK(c, x)
}
func list[T any](c *gin.Context, db *gorm.DB) {
	q := db.Model(new(T))
	if p := c.Query("plantId"); p != "" {
		id, e := strconv.ParseUint(p, 10, 64)
		if e != nil || !httputil.ContainsPlant(mw.Get(c).PlantIDs, uint(id)) {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
		q = q.Where("plant_id = ?", id)
	} else {
		q = httputil.ApplyPlantScope(q, "plant_id", mw.Get(c).PlantIDs)
	}
	var rows []T
	if e := q.Find(&rows).Error; e != nil {
		resp.Fail(c, 500, "查询失败")
		return
	}
	result := gin.H{"list": rows, "total": len(rows)}
	if costs, ok := any(rows).([]LCCRecord); ok {
		stages := map[string]float64{"采购": 0, "转固": 0, "维保": 0, "大修": 0, "报废": 0}
		total := 0.0
		for _, x := range costs {
			stages[x.Stage] = httputil.Round(stages[x.Stage]+x.Amount, 2)
			total += x.Amount
		}
		result["stages"] = stages
		result["totalCost"] = httputil.Round(total, 2)
	}
	resp.OK(c, result)
}

// 行锁保证消耗结算与审批并发时仍遵循门禁。
func update[T any](c *gin.Context, db *gorm.DB, fn func(*T) error) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 64)
	if e != nil || id == 0 {
		fail(c, "记录编号无效")
		return
	}
	var x T
	e = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&x, id).Error; err != nil {
			return errors.New("记录不存在")
		}
		if !allowed(c, uint(reflect.ValueOf(x).FieldByName("PlantID").Uint())) {
			return errors.New("无权访问该厂站")
		}
		if err := fn(&x); err != nil {
			return err
		}
		return tx.Save(&x).Error
	})
	if e != nil {
		if !c.IsAborted() {
			fail(c, e.Error())
		}
		return
	}
	resp.OK(c, &x)
}
func validateRecord(v any) error {
	switch x := v.(type) {
	case *CbmRecord:
		if strings.TrimSpace(x.AssetCode) == "" {
			return errors.New("请填写设备编号")
		}
		for _, n := range []*float64{x.Vibration, x.IronPpm} {
			if n != nil && *n < 0 {
				return errors.New("振动与铁谱值不得为负")
			}
		}
	case *SpareStock:
		if x.Name == "" || x.OnHand < 0 || x.DailyUse < 0 || x.LeadDays < 0 || x.SafetyDays < 0 {
			return errors.New("请填写备件名称，库存参数不得为负")
		}
	case *VMISettlement:
		if x.Supplier == "" || x.Item == "" || x.Consumed != 0 {
			return errors.New("请填写供应商和物料，消耗须独立登记")
		}
	case *Supplier:
		if x.Name == "" {
			return errors.New("请填写供应商名称")
		}
		if x.Status == "" {
			x.Status = "待准入"
		}
	case *Bid:
		if x.Title == "" || strings.TrimSpace(x.Applicant) == "" {
			return errors.New("请填写招标标题和申请人")
		}
	case *LCCRecord:
		if x.AssetCode == "" || x.Amount < 0 {
			return errors.New("请填写资产编号，成本不得为负")
		}
	case *ScrapApproval:
		if x.AssetCode == "" {
			return errors.New("请填写资产编号")
		}
	}
	return nil
}
