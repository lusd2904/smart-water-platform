package limsqc

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"sync"
	"time"
)

var writeMu sync.Mutex

func Register(g *gin.RouterGroup, db *gorm.DB) {
	g.GET("/instruments", listInstruments(db))
	g.POST("/instruments", saveInstrument(db))
	g.PUT("/instruments/:id", saveInstrument(db))
	g.GET("/curves", listCurves(db))
	g.POST("/curves", saveCurve(db))
	g.PUT("/curves/:id", saveCurve(db))
	g.PUT("/curves/:id/activate", activateCurve(db))
	g.GET("/batches", listBatches(db))
	g.POST("/batches", saveBatch(db))
	g.PUT("/batches/:id", saveBatch(db))
	g.PUT("/batches/:id/sign", signBatch(db))
	g.GET("/materials", listMaterials(db))
	g.POST("/materials", saveMaterial(db))
	g.PUT("/materials/:id", saveMaterial(db))
}
func scopeIDs(c *gin.Context) []uint       { return mw.Get(c).PlantIDs }
func allowed(c *gin.Context, id uint) bool { return id != 0 && httputil.ContainsPlant(scopeIDs(c), id) }
func parseID(c *gin.Context) (uint, bool) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	return uint(n), e == nil && n > 0
}
func fail(c *gin.Context, code int, err error) { resp.Fail(c, code, err.Error()) }
func query(c *gin.Context, db *gorm.DB, model any) (*gorm.DB, bool) {
	q := httputil.ApplyPlantScope(db.Model(model), "plant_id", scopeIDs(c))
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || !allowed(c, uint(n)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return nil, false
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, true
}
func listInstruments(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []Instrument
		q, ok := query(c, db, &Instrument{})
		if !ok {
			return
		}
		if e := q.Order("id desc").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "查询仪器台账失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func listCurves(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []CalibrationCurve
		q, ok := query(c, db, &CalibrationCurve{})
		if !ok {
			return
		}
		if e := q.Order("id desc").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "查询标准曲线失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func listBatches(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []AnalysisBatch
		q, ok := query(c, db, &AnalysisBatch{})
		if !ok {
			return
		}
		if e := q.Order("id desc").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "查询分析批次失败")
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func listMaterials(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var rows []MaterialLedger
		q, ok := query(c, db, &MaterialLedger{})
		if !ok {
			return
		}
		if e := q.Order("id desc").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "查询物料台账失败")
			return
		}
		for i := range rows {
			rows[i].Status = materialStatus(rows[i].ExpiresAt, time.Now())
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func saveInstrument(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in Instrument
		if c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if c.Param("id") != "" {
			id, ok := parseID(c)
			if !ok {
				resp.Fail(c, 400, "记录编号不正确")
				return
			}
			var old Instrument
			if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&old, id).Error; e != nil {
				resp.Fail(c, 404, "仪器记录不存在")
				return
			}
			if !allowed(c, old.PlantID) || in.PlantID != old.PlantID {
				resp.Fail(c, 403, "无权修改该厂站仪器")
				return
			}
			in.Base = old.Base
		} else {
			in.ID = 0
			if !allowed(c, in.PlantID) {
				resp.Fail(c, 403, "无权写入该厂站数据")
				return
			}
		}
		if e := validInstrument(&in); e != nil {
			fail(c, 400, e)
			return
		}
		if e := db.Save(&in).Error; e != nil {
			resp.Fail(c, 500, "保存仪器台账失败")
			return
		}
		resp.OK(c, in)
	}
}
func saveCurve(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in CalibrationCurve
		if c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if c.Param("id") != "" {
			id, ok := parseID(c)
			if !ok {
				resp.Fail(c, 400, "记录编号不正确")
				return
			}
			var old CalibrationCurve
			if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&old, id).Error; e != nil {
				resp.Fail(c, 404, "标准曲线不存在")
				return
			}
			if !allowed(c, old.PlantID) || in.PlantID != old.PlantID {
				resp.Fail(c, 403, "无权修改该厂站曲线")
				return
			}
			if old.Active {
				resp.Fail(c, 400, "已激活曲线不可修改，请另建曲线复核")
				return
			}
			in.Base = old.Base
		} else {
			in.ID = 0
			if !allowed(c, in.PlantID) {
				resp.Fail(c, 403, "无权写入该厂站数据")
				return
			}
		}
		points, e := ParsePoints(in.PointsJSON)
		if e != nil {
			fail(c, 400, e)
			return
		}
		slope, intercept, r2, e := FitLeastSquares(points)
		if e != nil {
			fail(c, 400, e)
			return
		}
		in.Slope = slope
		in.Intercept = intercept
		in.R2 = r2
		in.Active = false
		in.ActivatedAt = nil
		in.Status = "待激活"
		if e = db.Save(&in).Error; e != nil {
			resp.Fail(c, 500, "保存标准曲线失败")
			return
		}
		resp.OK(c, in)
	}
}
func activateCurve(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c)
		if !ok {
			resp.Fail(c, 400, "记录编号不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		var row CalibrationCurve
		if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&row, id).Error; e != nil {
			resp.Fail(c, 404, "标准曲线不存在")
			return
		}
		points, e := ParsePoints(row.PointsJSON)
		if e != nil {
			fail(c, 400, e)
			return
		}
		slope, intercept, r2, e := FitLeastSquares(points)
		if e != nil {
			fail(c, 400, e)
			return
		}
		if r2 < .999 {
			resp.Fail(c, 400, "相关系数平方低于0.999，禁止激活")
			return
		}
		now := time.Now()
		row.Slope = slope
		row.Intercept = intercept
		row.R2 = r2
		row.Active = true
		row.Status = "有效"
		row.ActivatedAt = &now
		if e := db.Save(&row).Error; e != nil {
			resp.Fail(c, 500, "激活标准曲线失败")
			return
		}
		resp.OK(c, row)
	}
}
func saveBatch(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in AnalysisBatch
		if c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if c.Param("id") != "" {
			id, ok := parseID(c)
			if !ok {
				resp.Fail(c, 400, "记录编号不正确")
				return
			}
			var old AnalysisBatch
			if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&old, id).Error; e != nil {
				resp.Fail(c, 404, "分析批次不存在")
				return
			}
			if !allowed(c, old.PlantID) || in.PlantID != old.PlantID {
				resp.Fail(c, 403, "无权修改该厂站批次")
				return
			}
			in.Base = old.Base
			in.Status = old.Status
			if old.Status == "已签发" {
				resp.Fail(c, 400, "CMA报告已签发，禁止修改")
				return
			}
		} else {
			in.ID = 0
			in.Status = "待签发"
			in.CMAReportNo = ""
			in.SignedAt = nil
			if !allowed(c, in.PlantID) {
				resp.Fail(c, 403, "无权写入该厂站数据")
				return
			}
		}
		var inst Instrument
		if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&inst, in.InstrumentID).Error; e != nil || inst.PlantID != in.PlantID {
			resp.Fail(c, 400, "引用的仪器不存在")
			return
		}
		if instrumentLocked(inst, time.Now()) {
			resp.Fail(c, 400, "仪器已超期或不是在用状态，禁止绑定分析批次")
			return
		}
		if in.ParallelA < 0 || in.ParallelB < 0 || in.BlankValue < 0 || in.DetectionLimit < 0 {
			resp.Fail(c, 400, "质控数值不正确")
			return
		}
		rpd, e := CalculateRPD(in.ParallelA, in.ParallelB)
		if e != nil {
			fail(c, 400, e)
			return
		}
		rec, e := CalculateRecovery(in.BaseValue, in.SpikedValue, in.AddedValue)
		if e != nil {
			fail(c, 400, e)
			return
		}
		in.RPDPercent = rpd
		in.RecoveryPercent = rec
		if in.Status == "" {
			in.Status = "待签发"
		}
		if e := db.Save(&in).Error; e != nil {
			resp.Fail(c, 500, "保存分析批次失败")
			return
		}
		resp.OK(c, in)
	}
}
func signBatch(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseID(c)
		if !ok {
			resp.Fail(c, 400, "记录编号不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		var row AnalysisBatch
		if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&row, id).Error; e != nil {
			resp.Fail(c, 404, "分析批次不存在")
			return
		}
		if row.Status == "已签发" {
			resp.Fail(c, 400, "CMA报告已签发，禁止重复签发")
			return
		}
		var inst Instrument
		if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&inst, row.InstrumentID).Error; e != nil || inst.PlantID != row.PlantID || instrumentLocked(inst, time.Now()) {
			resp.Fail(c, 400, "仪器已超期或不是在用状态，禁止签发CMA报告")
			return
		}
		var curve CalibrationCurve
		if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&curve, row.CurveID).Error; e != nil || curve.PlantID != row.PlantID || !curve.Active || curve.R2 < .999 {
			resp.Fail(c, 400, "必须引用已激活且合格的标准曲线")
			return
		}
		rpd, e := CalculateRPD(row.ParallelA, row.ParallelB)
		if e != nil {
			fail(c, 400, e)
			return
		}
		rec, e := CalculateRecovery(row.BaseValue, row.SpikedValue, row.AddedValue)
		if e != nil {
			fail(c, 400, e)
			return
		}
		row.RPDPercent = rpd
		row.RecoveryPercent = rec
		if row.BlankValue > row.DetectionLimit {
			resp.Fail(c, 400, "方法空白值超过检出限，禁止签发")
			return
		}
		if rpd > 10 {
			resp.Fail(c, 400, "双样平行测定RPD超过10%，禁止签发")
			return
		}
		if rec < 80 || rec > 120 {
			resp.Fail(c, 400, "基体加标回收率不在80%至120%，禁止签发")
			return
		}
		var req struct {
			ReportNo string `json:"reportNo"`
		}
		if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.ReportNo) == "" {
			resp.Fail(c, 400, "请填写CMA报告编号")
			return
		}
		row.CMAReportNo = strings.TrimSpace(req.ReportNo)
		row.Status = "已签发"
		row.SignedAt = ptrNow()
		if e := db.Save(&row).Error; e != nil {
			resp.Fail(c, 500, "签发CMA报告失败")
			return
		}
		resp.OK(c, row)
	}
}
func saveMaterial(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in MaterialLedger
		if c.ShouldBindJSON(&in) != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if c.Param("id") != "" {
			id, ok := parseID(c)
			if !ok {
				resp.Fail(c, 400, "记录编号不正确")
				return
			}
			var old MaterialLedger
			if e := httputil.ApplyPlantScope(db, "plant_id", scopeIDs(c)).First(&old, id).Error; e != nil {
				resp.Fail(c, 404, "物料台账不存在")
				return
			}
			if !allowed(c, old.PlantID) || in.PlantID != old.PlantID {
				resp.Fail(c, 403, "无权修改该厂站物料")
				return
			}
			in.Base = old.Base
		} else {
			in.ID = 0
			if !allowed(c, in.PlantID) {
				resp.Fail(c, 403, "无权写入该厂站数据")
				return
			}
		}
		if e := validMaterial(&in); e != nil {
			fail(c, 400, e)
			return
		}
		if e := db.Save(&in).Error; e != nil {
			resp.Fail(c, 500, "保存物料台账失败")
			return
		}
		resp.OK(c, in)
	}
}
func ptrNow() *time.Time { t := time.Now(); return &t }
