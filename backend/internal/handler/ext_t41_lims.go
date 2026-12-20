package handler

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type T41LimsSample struct {
	model.Base
	Barcode        string     `gorm:"size:64;uniqueIndex" json:"barcode"`
	PlantID        uint       `gorm:"index" json:"plantId"`
	SampleType     string     `gorm:"size:16;index" json:"sampleType"`
	StdCode        string     `gorm:"size:64" json:"stdCode"`
	PointName      string     `gorm:"size:128" json:"pointName"`
	Collector      string     `gorm:"size:64" json:"collector"`
	SampledAt      *time.Time `json:"sampledAt"`
	RetainLocation string     `gorm:"size:128" json:"retainLocation"`
	RetainUntil    *time.Time `json:"retainUntil"`
	Status         string     `gorm:"size:16;index" json:"status"`
}

func (T41LimsSample) TableName() string { return "t41_lims_samples" }

type T41LimsWorksheet struct {
	model.Base
	SampleID       uint    `gorm:"index" json:"sampleId"`
	PlantID        uint    `gorm:"index" json:"plantId"`
	MethodCode     string  `gorm:"size:64" json:"methodCode"`
	ItemName       string  `gorm:"size:128" json:"itemName"`
	ItemCode       string  `gorm:"size:64" json:"itemCode"`
	Unit           string  `gorm:"size:32" json:"unit"`
	TitrationVol   float64 `json:"titrationVol"`
	BlankVol       float64 `json:"blankVol"`
	Factor         float64 `json:"factor"`
	Absorbance     float64 `json:"absorbance"`
	Dilution       float64 `json:"dilution"`
	ParallelA      float64 `json:"parallelA"`
	ParallelB      float64 `json:"parallelB"`
	CalcResult     float64 `json:"calcResult"`
	RpdPct         float64 `json:"rpdPct"`
	SpikeAdded     float64 `json:"spikeAdded"`
	SpikeRecovered float64 `json:"spikeRecovered"`
	RecoveryPct    float64 `json:"recoveryPct"`
	GbDailyLimit   float64 `json:"gbDailyLimit"`
	GbInstLimit    float64 `json:"gbInstLimit"`
	CorpInnerLimit float64 `json:"corpInnerLimit"`
	TrackVerdict   string  `gorm:"size:32" json:"trackVerdict"`
	Status         string  `gorm:"size:16;index" json:"status"`
	Analyst        string  `gorm:"size:64" json:"analyst"`
	Reviewer       string  `gorm:"size:64" json:"reviewer"`
	Approver       string  `gorm:"size:64" json:"approver"`
	LabRecordID    uint    `gorm:"index" json:"labRecordId"`
	RejectReason   string  `gorm:"size:255" json:"rejectReason"`
}

func (T41LimsWorksheet) TableName() string { return "t41_lims_worksheets" }

type T41LimsCompare struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	InstrumentName string     `gorm:"size:128" json:"instrumentName"`
	ItemName       string     `gorm:"size:128" json:"itemName"`
	OnlineVal      float64    `json:"onlineVal"`
	LabVal         float64    `json:"labVal"`
	RelErrorPct    float64    `json:"relErrorPct"`
	ThresholdPct   float64    `json:"thresholdPct"`
	IsOverDiff     bool       `json:"isOverDiff"`
	CompareAt      *time.Time `json:"compareAt"`
	WorkOrderID    uint       `gorm:"index" json:"workOrderId"`
	WorkOrderCode  string     `gorm:"size:32" json:"workOrderCode"`
	Creator        string     `gorm:"size:64" json:"creator"`
}

func (T41LimsCompare) TableName() string { return "t41_lims_compare" }

type T41LimsHazwaste struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	BatchNo      string     `gorm:"size:64;uniqueIndex" json:"batchNo"`
	WasteCode    string     `gorm:"size:16" json:"wasteCode"`
	ChemicalName string     `gorm:"size:128" json:"chemicalName"`
	WeightKg     float64    `json:"weightKg"`
	StorageZone  string     `gorm:"size:128" json:"storageZone"`
	ManifestNo   string     `gorm:"size:64" json:"manifestNo"`
	DisposalUnit string     `gorm:"size:128" json:"disposalUnit"`
	Status       string     `gorm:"size:16;index" json:"status"`
	Operator     string     `gorm:"size:64" json:"operator"`
	RecordedAt   *time.Time `json:"recordedAt"`
}

func (T41LimsHazwaste) TableName() string { return "t41_lims_hazwastes" }

func init() { AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT41Lims(a) }) }

func (h *H) registerT41Lims(a *gin.RouterGroup) {
	_ = h.DB.AutoMigrate(&T41LimsSample{}, &T41LimsWorksheet{}, &T41LimsCompare{}, &T41LimsHazwaste{})
	g := a.Group("/biz/t41-lims", h.bizAudit(), h.bizLoad(), bizMenuGuard("report"))
	needEdit := bizNeedAny("report.lab.edit", "report.env.approve")
	needApprove := bizNeedAny("report.daily.approve", "report.env.approve")
	g.GET("/samples", h.t41Samples)
	g.POST("/samples", needEdit, h.t41SampleSave)
	g.PUT("/samples/:id", needEdit, h.t41SampleSave)
	g.POST("/samples/:id/collect", needEdit, h.t41SampleCollect)
	g.GET("/worksheets", h.t41Worksheets)
	g.POST("/worksheets", needEdit, h.t41WorksheetSave)
	g.PUT("/worksheets/:id", needEdit, h.t41WorksheetSave)
	g.POST("/worksheets/:id/submit", needEdit, h.t41WorksheetSubmit)
	g.POST("/worksheets/:id/review", needApprove, h.t41WorksheetReview)
	g.POST("/worksheets/:id/publish", needApprove, h.t41WorksheetPublish)
	g.POST("/worksheets/:id/reject", needApprove, h.t41WorksheetReject)
	g.GET("/compare", h.t41Compares)
	g.POST("/compare", needEdit, h.t41CompareSave)
	g.POST("/compare/:id/to-wo", needEdit, h.t41CompareToWO)
	g.GET("/hazwaste", h.t41Hazwastes)
	g.POST("/hazwaste", needEdit, h.t41HazwasteSave)
	g.PUT("/hazwaste/:id", needEdit, h.t41HazwasteSave)
}
func t41LimsID(c *gin.Context) uint                 { n, _ := strconv.ParseUint(c.Param("id"), 10, 64); return uint(n) }
func t41PlantOK(c *gin.Context, pid uint) bool  { return bizHasPlant(mw.Get(c), pid) }
func t41LimsBind(c *gin.Context, v any) bool        { return c.ShouldBindJSON(v) == nil }
func t41Err(c *gin.Context, code int, s string) { resp.Fail(c, code, s) }

func (h *H) t41Samples(c *gin.Context) {
	var rows []T41LimsSample
	q := h.DB.Order("id desc")
	if p := c.Query("plantId"); p != "" {
		id, _ := strconv.Atoi(p)
		if !t41PlantOK(c, uint(id)) {
			t41Err(c, 403, "无权访问该厂站")
			return
		}
		q = q.Where("plant_id = ?", id)
	} else {
		q = q.Where("plant_id IN ?", mw.Get(c).PlantIDs)
	}
	q.Find(&rows)
	resp.OK(c, rows)
}
func (h *H) t41SampleSave(c *gin.Context) {
	var in T41LimsSample
	if !t41LimsBind(c, &in) || in.PlantID == 0 || !t41PlantOK(c, in.PlantID) {
		t41Err(c, 400, "采样单参数错误或厂站无权")
		return
	}
	if id := t41LimsID(c); id > 0 && in.ID == 0 {
		in.ID = id
	}
	if in.Status == "" {
		in.Status = "planned"
	}
	if in.ID == 0 {
		if err := h.DB.Create(&in).Error; err != nil {
			t41Err(c, 400, "条码已存在或保存失败")
			return
		}
	} else {
		var old T41LimsSample
		if h.DB.First(&old, in.ID).Error != nil || !t41PlantOK(c, old.PlantID) {
			t41Err(c, 403, "无权修改该采样单")
			return
		}
		h.DB.Save(&in)
	}
	resp.OK(c, in)
}
func (h *H) t41SampleCollect(c *gin.Context) {
	var s T41LimsSample
	if h.DB.First(&s, t41LimsID(c)).Error != nil {
		t41Err(c, 404, "采样单不存在")
		return
	}
	if !t41PlantOK(c, s.PlantID) {
		t41Err(c, 403, "无权操作该厂站")
		return
	}
	now := time.Now()
	s.SampledAt = &now
	s.Status = "sampled"
	h.DB.Save(&s)
	resp.OK(c, s)
}

func t41Calc(w *T41LimsWorksheet) {
	d := w.Dilution
	if d == 0 {
		d = 1
	}
	base := 0.0
	if w.TitrationVol != 0 || w.BlankVol != 0 || w.Factor != 0 {
		base = (w.TitrationVol - w.BlankVol) * w.Factor * d
	} else if w.Absorbance != 0 {
		base = w.Absorbance * d
	}
	if w.ParallelA != 0 && w.ParallelB != 0 {
		w.CalcResult = (w.ParallelA + w.ParallelB) / 2
		if w.CalcResult != 0 {
			w.RpdPct = math.Abs(w.ParallelA-w.ParallelB) / w.CalcResult * 100
		}
	} else {
		w.CalcResult = base
	}
	if w.SpikeAdded != 0 {
		w.SpikeRecovered = w.CalcResult
		w.RecoveryPct = w.SpikeRecovered / w.SpikeAdded * 100
	}
	lim := []float64{}
	if w.GbDailyLimit > 0 {
		lim = append(lim, w.GbDailyLimit)
	}
	if w.GbInstLimit > 0 {
		lim = append(lim, w.GbInstLimit)
	}
	if w.CorpInnerLimit > 0 {
		lim = append(lim, w.CorpInnerLimit)
	}
	w.TrackVerdict = "合规"
	for _, x := range lim {
		if w.CalcResult > x {
			w.TrackVerdict = "超限"
			break
		}
	}
}
func (h *H) t41Worksheets(c *gin.Context) {
	var rows []T41LimsWorksheet
	q := h.DB.Order("id desc")
	if p := c.Query("plantId"); p != "" {
		id, _ := strconv.Atoi(p)
		if !t41PlantOK(c, uint(id)) {
			t41Err(c, 403, "无权访问该厂站")
			return
		}
		q = q.Where("plant_id = ?", id)
	} else {
		q = q.Where("plant_id IN ?", mw.Get(c).PlantIDs)
	}
	q.Find(&rows)
	resp.OK(c, rows)
}
func (h *H) t41WorksheetSave(c *gin.Context) {
	var in T41LimsWorksheet
	if !t41LimsBind(c, &in) || in.PlantID == 0 || !t41PlantOK(c, in.PlantID) {
		t41Err(c, 400, "化验记录参数错误或厂站无权")
		return
	}
	if id := t41LimsID(c); id > 0 && in.ID == 0 {
		in.ID = id
	}
	t41Calc(&in)
	if in.Analyst == "" {
		in.Analyst = bizGet(c).User.Name
	}
	if in.Status == "" {
		in.Status = "draft"
	}
	var err error
	if in.ID == 0 {
		err = h.DB.Create(&in).Error
	} else {
		var old T41LimsWorksheet
		if h.DB.First(&old, in.ID).Error != nil || !t41PlantOK(c, old.PlantID) {
			t41Err(c, 403, "无权修改该记录")
			return
		}
		err = h.DB.Save(&in).Error
	}
	if err != nil {
		t41Err(c, 400, err.Error())
		return
	}
	resp.OK(c, in)
}
func (h *H) t41Worksheet(c *gin.Context) (*T41LimsWorksheet, bool) {
	var w T41LimsWorksheet
	if h.DB.First(&w, t41LimsID(c)).Error != nil {
		t41Err(c, 404, "化验记录不存在")
		return nil, false
	}
	if !t41PlantOK(c, w.PlantID) {
		t41Err(c, 403, "无权操作该厂站")
		return nil, false
	}
	return &w, true
}
func (h *H) t41WorksheetSubmit(c *gin.Context) {
	w, ok := h.t41Worksheet(c)
	if !ok {
		return
	}
	t41Calc(w)
	if w.RpdPct > 10 {
		t41Err(c, 400, "质控门禁：平行样 RPD 超过 10%，不能提交初审")
		return
	}
	if w.SpikeAdded != 0 && (w.RecoveryPct < 80 || w.RecoveryPct > 120) {
		t41Err(c, 400, "质控门禁：加标回收率必须在 80%~120%")
		return
	}
	w.Status = "reviewed"
	w.Reviewer = ""
	w.RejectReason = ""
	h.DB.Save(w)
	resp.OK(c, w)
}
func (h *H) t41WorksheetReview(c *gin.Context) {
	w, ok := h.t41Worksheet(c)
	if !ok {
		return
	}
	if strings.TrimSpace(w.Analyst) == bizGet(c).User.Name {
		t41Err(c, 400, "复核人不得与录入人相同")
		return
	}
	w.Reviewer = bizGet(c).User.Name
	w.Status = "approved"
	h.DB.Save(w)
	resp.OK(c, w)
}
func (h *H) t41WorksheetPublish(c *gin.Context) {
	w, ok := h.t41Worksheet(c)
	if !ok {
		return
	}
	u := bizGet(c).User.Name
	if u == w.Analyst || u == w.Reviewer {
		t41Err(c, 400, "审签发布人不得与录入人或复核人相同")
		return
	}
	if w.Status != "approved" {
		t41Err(c, 400, "记录尚未完成复核")
		return
	}
	var lab BizLabRecord
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		lab = BizLabRecord{PlantID: w.PlantID, Day: time.Now().Format("2006-01-02"), Code: w.ItemCode, Value: w.CalcResult, OperatorID: bizGet(c).User.ID, Operator: u}
		if err := tx.Create(&lab).Error; err != nil {
			return err
		}
		w.LabRecordID = lab.ID
		w.Approver = u
		w.Status = "published"
		return tx.Save(w).Error
	})
	if err != nil {
		t41Err(c, 400, "发布失败："+err.Error())
		return
	}
	resp.OK(c, w)
}
func (h *H) t41WorksheetReject(c *gin.Context) {
	w, ok := h.t41Worksheet(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	c.ShouldBindJSON(&in)
	w.Status = "rejected"
	w.RejectReason = in.Reason
	h.DB.Save(w)
	resp.OK(c, w)
}

func (h *H) t41Compares(c *gin.Context) {
	var rows []T41LimsCompare
	q := h.DB.Order("id desc")
	if p := c.Query("plantId"); p != "" {
		id, _ := strconv.Atoi(p)
		if !t41PlantOK(c, uint(id)) {
			t41Err(c, 403, "无权访问该厂站")
			return
		}
		q = q.Where("plant_id = ?", id)
	} else {
		q = q.Where("plant_id IN ?", mw.Get(c).PlantIDs)
	}
	q.Find(&rows)
	resp.OK(c, rows)
}
func (h *H) t41CompareSave(c *gin.Context) {
	var in T41LimsCompare
	if !t41LimsBind(c, &in) || !t41PlantOK(c, in.PlantID) {
		t41Err(c, 400, "比对参数错误或厂站无权")
		return
	}
	if in.ThresholdPct == 0 {
		in.ThresholdPct = 10
	}
	if in.LabVal != 0 {
		in.RelErrorPct = math.Abs(in.OnlineVal-in.LabVal) / math.Abs(in.LabVal) * 100
	}
	in.IsOverDiff = in.RelErrorPct > in.ThresholdPct
	if in.CompareAt == nil {
		n := time.Now()
		in.CompareAt = &n
	}
	if in.Creator == "" {
		in.Creator = bizGet(c).User.Name
	}
	var err error
	if in.ID == 0 {
		err = h.DB.Create(&in).Error
	} else {
		err = h.DB.Save(&in).Error
	}
	if err != nil {
		t41Err(c, 400, err.Error())
		return
	}
	resp.OK(c, in)
}
func (h *H) t41CompareToWO(c *gin.Context) {
	var x T41LimsCompare
	if h.DB.First(&x, t41LimsID(c)).Error != nil {
		t41Err(c, 404, "比对记录不存在")
		return
	}
	if !t41PlantOK(c, x.PlantID) {
		t41Err(c, 403, "无权操作该厂站")
		return
	}
	if !x.IsOverDiff {
		t41Err(c, 400, "当前比对未超差")
		return
	}
	if x.WorkOrderID != 0 {
		t41Err(c, 400, "该比对已生成工单")
		return
	}
	b := bizGet(c)
	var w model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		w = model.WorkOrder{Code: fmt.Sprintf("LIMS-%d", time.Now().UnixNano()), PlantID: x.PlantID, Type: "维修", Title: "仪表校准比对超差：" + x.InstrumentName, Content: fmt.Sprintf("%s 相对误差 %.2f%%", x.ItemName, x.RelErrorPct), Priority: 2, Status: "pending", Creator: b.User.Name, OrgPath: h.bizPlantOrgPath(x.PlantID)}
		if err := tx.Create(&w).Error; err != nil {
			return err
		}
		return tx.Model(&x).Updates(map[string]any{"work_order_id": w.ID, "work_order_code": w.Code}).Error
	})
	if err != nil {
		t41Err(c, 400, err.Error())
		return
	}
	x.WorkOrderID = w.ID
	x.WorkOrderCode = w.Code
	resp.OK(c, x)
}

func (h *H) t41Hazwastes(c *gin.Context) {
	var rows []T41LimsHazwaste
	q := h.DB.Order("id desc")
	if p := c.Query("plantId"); p != "" {
		id, _ := strconv.Atoi(p)
		if !t41PlantOK(c, uint(id)) {
			t41Err(c, 403, "无权访问该厂站")
			return
		}
		q = q.Where("plant_id = ?", id)
	} else {
		q = q.Where("plant_id IN ?", mw.Get(c).PlantIDs)
	}
	q.Find(&rows)
	resp.OK(c, rows)
}
func (h *H) t41HazwasteSave(c *gin.Context) {
	var in T41LimsHazwaste
	if !t41LimsBind(c, &in) || in.PlantID == 0 || !t41PlantOK(c, in.PlantID) {
		t41Err(c, 400, "危废台账参数错误或厂站无权")
		return
	}
	if id := t41LimsID(c); id > 0 && in.ID == 0 {
		in.ID = id
	}
	if in.WasteCode == "" {
		in.WasteCode = "HW49"
	}
	if in.Status == "" {
		in.Status = "stored"
	}
	if in.Operator == "" {
		in.Operator = bizGet(c).User.Name
	}
	if in.RecordedAt == nil {
		n := time.Now()
		in.RecordedAt = &n
	}
	var err error
	if in.ID == 0 {
		err = h.DB.Create(&in).Error
	} else {
		var old T41LimsHazwaste
		if h.DB.First(&old, in.ID).Error != nil || !t41PlantOK(c, old.PlantID) {
			t41Err(c, 403, "无权修改该危废台账")
			return
		}
		err = h.DB.Save(&in).Error
	}
	if err != nil {
		t41Err(c, 400, err.Error())
		return
	}
	resp.OK(c, in)
}

func PolishT41LimsDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	var n int64
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if db.Model(&model.Plant{}).Count(&n).Error != nil || n == 0 {
		return nil
	}
	if err := db.AutoMigrate(&T41LimsSample{}, &T41LimsWorksheet{}, &T41LimsCompare{}, &T41LimsHazwaste{}); err != nil {
		return err
	}
	var ps []model.Plant
	db.Order("id asc").Limit(4).Find(&ps)
	now := time.Now()
	retainUntil := now.Add(72 * time.Hour)
	samplePoints := []string{"取水口原水样点", "清水池出厂水样点", "城区末梢监测点", "总排口出水监测点"}
	for i, p := range ps {
		bar := fmt.Sprintf("T41-DEMO-%d", p.ID)
		var s T41LimsSample
		if db.Where("barcode = ?", bar).First(&s).Error != nil {
			st := []string{"raw", "finished", "terminal", "wwtp_out"}[i%4]
			std := "GB5749-2022"
			if st == "wwtp_out" {
				std = "GB18918-2002+2026"
			}
			s = T41LimsSample{
				Barcode: bar, PlantID: p.ID, SampleType: st, StdCode: std,
				PointName: samplePoints[i%len(samplePoints)], Collector: "张化验",
				SampledAt: &now, RetainLocation: fmt.Sprintf("留样柜A-%02d", i+1),
				RetainUntil: &retainUntil, Status: "retained",
			}
			db.Create(&s)
		}
		code := fmt.Sprintf("T41-DEMO-ITEM-%d", p.ID)
		var w T41LimsWorksheet
		if db.Where("item_code = ? AND plant_id = ?", code, p.ID).First(&w).Error != nil {
			w = T41LimsWorksheet{
				SampleID: s.ID, PlantID: p.ID, MethodCode: "GB/T 5750.3-2023",
				ItemName: "浑浊度", ItemCode: code, Unit: "NTU",
				Absorbance: 0.36, Dilution: 1, ParallelA: 0.35, ParallelB: 0.37,
				SpikeAdded: 0.40, GbDailyLimit: 1.0, GbInstLimit: 1.0, CorpInnerLimit: 0.5,
				Status: "approved", Analyst: "李化验", Reviewer: "王复核",
			}
			t41Calc(&w)
			db.Create(&w)
		}
		draftCode := fmt.Sprintf("T41-DEMO-DRAFT-%d", p.ID)
		var wd T41LimsWorksheet
		if db.Where("item_code = ? AND plant_id = ?", draftCode, p.ID).First(&wd).Error != nil {
			wd = T41LimsWorksheet{
				SampleID: s.ID, PlantID: p.ID, MethodCode: "HJ 828-2017",
				ItemName: "化学需氧量(COD)", ItemCode: draftCode, Unit: "mg/L",
				TitrationVol: 24.5, BlankVol: 19.5, Factor: 4.0, Dilution: 1,
				ParallelA: 19.6, ParallelB: 20.4, SpikeAdded: 21.0,
				GbDailyLimit: 50.0, GbInstLimit: 60.0, CorpInnerLimit: 30.0,
				Status: "draft", Analyst: "陈检验",
			}
			t41Calc(&wd)
			db.Create(&wd)
		}
		cb := fmt.Sprintf("T41-DEMO-CMP-%d", p.ID)
		var x T41LimsCompare
		if db.Where("instrument_name = ? AND plant_id = ?", cb, p.ID).First(&x).Error != nil {
			db.Create(&T41LimsCompare{
				PlantID: p.ID, InstrumentName: cb, ItemName: "在线 COD 分析仪",
				OnlineVal: 45, LabVal: 40, RelErrorPct: 12.5, ThresholdPct: 10,
				IsOverDiff: true, CompareAt: &now, Creator: "李化验",
			})
		}
		hb := fmt.Sprintf("T41-DEMO-HW49-%d", p.ID)
		var z T41LimsHazwaste
		if db.Where("batch_no = ?", hb).First(&z).Error != nil {
			db.Create(&T41LimsHazwaste{
				PlantID: p.ID, BatchNo: hb, WasteCode: "HW49", ChemicalName: "重铬酸钾消解废液",
				WeightKg: 12.5, StorageZone: "化验室危废暂存间 A 区", DisposalUnit: "市危废处置中心",
				Status: "stored", Operator: "李化验", RecordedAt: &now,
			})
		}
	}
	return nil
}

var _ = http.StatusOK
