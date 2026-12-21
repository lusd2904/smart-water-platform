package pipeasset

import (
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"net/http"
	"strconv"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

// RegisterRoutes 挂载管材、水表框架采购、验收、溯源召回和处置接口。
func RegisterRoutes(g *gin.RouterGroup, db *gorm.DB) {
	if err := EnsureSchema(db); err != nil {
		g.Use(func(c *gin.Context) { resp.Fail(c, 503, "管材水表领域表结构初始化失败"); c.Abort() })
		return
	}
	list[Contract](g, db, "contracts")
	list[PurchaseOrder](g, db, "orders")
	list[Acceptance](g, db, "acceptances")
	list[TraceItem](g, db, "trace")
	list[Recall](g, db, "recalls")
	list[Disposal](g, db, "disposals")
	g.POST("/contracts", func(c *gin.Context) {
		var in Contract
		if !read(c, &in) {
			return
		}
		if !scope(c, in.PlantID) {
			return
		}
		if err := validateContract(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Create(&in).Error; err != nil {
			writeErr(c, err, "框架协议保存失败")
			return
		}
		resp.OK(c, in)
	})
	g.PUT("/contracts/:id", func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}
		var in Contract
		if !read(c, &in) {
			return
		}
		var old Contract
		if err := scoped(db, c).First(&old, id).Error; err != nil {
			resp.Fail(c, 404, "框架协议不存在或无权访问")
			return
		}
		if in.PlantID != old.PlantID || !scope(c, old.PlantID) {
			return
		}
		if in.OrderedWan != old.OrderedWan {
			resp.Fail(c, 400, "累计下单金额由订单事务维护，不可直接修改")
			return
		}
		in.ID = old.ID
		if err := validateContract(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Save(&in).Error; err != nil {
			writeErr(c, err, "框架协议更新失败")
			return
		}
		resp.OK(c, in)
	})
	g.POST("/orders", func(c *gin.Context) {
		var in PurchaseOrder
		if !read(c, &in) {
			return
		}
		if !scope(c, in.PlantID) {
			return
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if e := ValidateOrder(tx, &in); e != nil {
				return bad(e)
			}
			return nil
		})
		if err != nil {
			writeErr(c, err, "采购订单保存失败")
			return
		}
		resp.OK(c, in)
	})
	g.POST("/acceptances", func(c *gin.Context) {
		var in Acceptance
		if !read(c, &in) {
			return
		}
		if !scope(c, in.PlantID) {
			return
		}
		if err := ValidateAcceptance(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Create(&in).Error; err != nil {
			writeErr(c, err, "到货验收保存失败")
			return
		}
		resp.OK(c, in)
	})
	g.POST("/trace", func(c *gin.Context) {
		var in TraceItem
		if !read(c, &in) {
			return
		}
		if !scope(c, in.PlantID) {
			return
		}
		if err := ValidateTrace(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Create(&in).Error; err != nil {
			writeErr(c, err, "物资溯源保存失败")
			return
		}
		resp.OK(c, in)
	})
	g.PUT("/trace/:id", func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}
		var in TraceItem
		if !read(c, &in) {
			return
		}
		var old TraceItem
		if err := scoped(db, c).First(&old, id).Error; err != nil {
			resp.Fail(c, 404, "溯源记录不存在或无权访问")
			return
		}
		if in.PlantID != old.PlantID || !scope(c, old.PlantID) {
			return
		}
		in.ID = old.ID
		if err := ValidateTrace(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		in.RecallStatus = old.RecallStatus
		if err := db.Save(&in).Error; err != nil {
			writeErr(c, err, "物资溯源更新失败")
			return
		}
		resp.OK(c, in)
	})
	g.POST("/recalls", func(c *gin.Context) {
		var in Recall
		if !read(c, &in) {
			return
		}
		if !scope(c, in.PlantID) {
			return
		}
		if in.Batch == "" || in.Defect == "" {
			resp.Fail(c, 400, "召回批次和缺陷说明不能为空")
			return
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			q := httputil.ApplyPlantScope(tx.Model(&TraceItem{}), "plant_id", mw.Get(c).PlantIDs).Where("plant_id = ? AND batch = ?", in.PlantID, in.Batch)
			var items []TraceItem
			if e := q.Find(&items).Error; e != nil {
				return e
			}
			if len(items) == 0 {
				return bad(errors.New("未找到该批次的物资溯源记录"))
			}
			in.LinkedCount = len(items)
			in.ReplacedCount = 0
			in.Status = "整改待更换"
			if e := tx.Create(&in).Error; e != nil {
				return e
			}
			return q.Update("recall_status", "召回整改中").Error
		})
		if err != nil {
			writeErr(c, err, "批次召回登记失败")
			return
		}
		resp.OK(c, in)
	})
	g.PUT("/recalls/:id", func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}
		var in Recall
		if !read(c, &in) {
			return
		}
		var saved Recall
		err := db.Transaction(func(tx *gorm.DB) error {
			q := httputil.ApplyPlantScope(tx.Model(&Recall{}), "plant_id", mw.Get(c).PlantIDs)
			if e := q.First(&saved, id).Error; e != nil {
				return bad(errors.New("召回记录不存在或无权访问"))
			}
			if in.PlantID != saved.PlantID || !httputil.ContainsPlant(mw.Get(c).PlantIDs, saved.PlantID) {
				return bad(errors.New("无权操作该厂站数据"))
			}
			if in.ReplacedCount < 0 || in.ReplacedCount > saved.LinkedCount {
				return bad(errors.New("已更换数量超出关联物资数量"))
			}
			saved.ReplacedCount = in.ReplacedCount
			saved.Status = "整改更换中"
			if saved.LinkedCount > 0 && saved.ReplacedCount == saved.LinkedCount {
				saved.Status = "整改闭环"
			}
			if e := tx.Model(&saved).Updates(map[string]any{"replaced_count": saved.ReplacedCount, "status": saved.Status}).Error; e != nil {
				return e
			}
			traceStatus := "召回整改中"
			if saved.Status == "整改闭环" {
				traceStatus = "已完成更换"
			}
			return httputil.ApplyPlantScope(tx.Model(&TraceItem{}), "plant_id", mw.Get(c).PlantIDs).Where("plant_id = ? AND batch = ?", saved.PlantID, saved.Batch).Update("recall_status", traceStatus).Error
		})
		if err != nil {
			writeErr(c, err, "召回整改进度更新失败")
			return
		}
		resp.OK(c, saved)
	})
	g.POST("/disposals", func(c *gin.Context) {
		var in Disposal
		if !read(c, &in) {
			return
		}
		if !scope(c, in.PlantID) {
			return
		}
		if err := ValidateDisposal(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Create(&in).Error; err != nil {
			writeErr(c, err, "废旧资产处置保存失败")
			return
		}
		resp.OK(c, in)
	})
	g.PUT("/disposals/:id", func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}
		var in Disposal
		if !read(c, &in) {
			return
		}
		var old Disposal
		if err := scoped(db, c).First(&old, id).Error; err != nil {
			resp.Fail(c, 404, "处置记录不存在或无权访问")
			return
		}
		if in.PlantID != old.PlantID || !scope(c, old.PlantID) {
			return
		}
		in.ID = old.ID
		if err := ValidateDisposal(&in); err != nil {
			resp.Fail(c, 400, err.Error())
			return
		}
		if err := db.Save(&in).Error; err != nil {
			writeErr(c, err, "废旧资产处置更新失败")
			return
		}
		resp.OK(c, in)
	})
}

func list[T any](g *gin.RouterGroup, db *gorm.DB, path string) {
	g.GET("/"+path, func(c *gin.Context) {
		q := scoped(db.Model(new(T)), c)
		if raw := c.Query("plantId"); raw != "" {
			id, e := strconv.ParseUint(raw, 10, 32)
			if e != nil || id == 0 {
				resp.Fail(c, 400, "厂站编号无效")
				return
			}
			if !scope(c, uint(id)) {
				return
			}
			q = q.Where("plant_id = ?", id)
		}
		var rows []T
		if e := q.Order("id DESC").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "读取业务记录失败")
			return
		}
		resp.OK(c, rows)
	})
}
func scoped(db *gorm.DB, c *gin.Context) *gorm.DB {
	return httputil.ApplyPlantScope(db, "plant_id", mw.Get(c).PlantIDs)
}
func scope(c *gin.Context, id uint) bool {
	if id == 0 {
		resp.Fail(c, 400, "必须选择厂站")
		return false
	}
	if !httputil.ContainsPlant(mw.Get(c).PlantIDs, id) {
		resp.Fail(c, 403, "无权访问该厂站数据")
		return false
	}
	return true
}
func read(c *gin.Context, dst any) bool {
	d := json.NewDecoder(io.LimitReader(c.Request.Body, 1<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		resp.Fail(c, 400, "请求数据格式不正确")
		return false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		resp.Fail(c, 400, "请求仅允许一个 JSON 对象")
		return false
	}
	return true
}

type httpError struct{ err error }

func (e httpError) Error() string { return e.err.Error() }
func bad(e error) error           { return httpError{e} }
func writeErr(c *gin.Context, err error, fallback string) {
	var h httpError
	if errors.As(err, &h) {
		resp.Fail(c, 400, h.Error())
		return
	}
	resp.Fail(c, http.StatusInternalServerError, fallback)
}
func pathID(c *gin.Context) (uint, bool) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || id == 0 {
		resp.Fail(c, 400, "记录编号无效")
		return 0, false
	}
	return uint(id), true
}
