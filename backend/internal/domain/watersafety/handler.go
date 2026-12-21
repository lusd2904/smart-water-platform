package watersafety

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
	"sync"
)

type Handler struct{ DB *gorm.DB }

var handlerMu sync.Mutex

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/overview", h.overview)
	g.GET("/sec-checks", h.listSecurity)
	g.POST("/sec-checks", h.createSecurity)
	g.PUT("/sec-checks/:id/verify", h.verify)
	g.GET("/hazwaste", h.listHazwaste)
	g.POST("/hazwaste", h.createHazwaste)
	g.PUT("/hazwaste/:id/archive", h.archive)
	g.GET("/sentiments", h.listSentiments)
	g.POST("/sentiments", h.createSentiment)
	g.PUT("/sentiments/:id/close", h.close)
	g.GET("/drills", h.listDrills)
	g.POST("/drills", h.createDrill)
}
func fail(c *gin.Context, code int, msg string) { resp.Fail(c, code, msg) }
func (h Handler) plantIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.Role == "admin" && len(sc.PlantIDs) == 0 {
		var ids []uint
		if h.DB.Migrator().HasTable(&model.Plant{}) {
			_ = h.DB.Model(&model.Plant{}).Select("id").Find(&ids).Error
		}
		return ids
	}
	return sc.PlantIDs
}
func (h Handler) scope(c *gin.Context, q *gorm.DB) *gorm.DB {
	ids := h.plantIDs(c)
	q = httputil.ApplyPlantScope(q, "plant_id", ids)
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return q
	}
	id, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || !httputil.ContainsPlant(ids, uint(id)) {
		return q.Where("1 = 0")
	}
	return q.Where("plant_id = ?", uint(id))
}
func (h Handler) validPlant(c *gin.Context, id uint) bool {
	return id != 0 && httputil.ContainsPlant(h.plantIDs(c), id)
}
func (h Handler) list(c *gin.Context, model any, out any) {
	if err := h.scope(c, h.DB.WithContext(c.Request.Context()).Model(model)).Order("id DESC").Limit(500).Find(out).Error; err != nil {
		fail(c, 500, "查询失败")
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) listSecurity(c *gin.Context) {
	rows := []SecurityCheck{}
	h.list(c, &SecurityCheck{}, &rows)
}
func (h Handler) listHazwaste(c *gin.Context) {
	rows := []HazwasteManifest{}
	h.list(c, &HazwasteManifest{}, &rows)
}
func (h Handler) listSentiments(c *gin.Context) {
	rows := []SentimentEvent{}
	h.list(c, &SentimentEvent{}, &rows)
}
func (h Handler) listDrills(c *gin.Context) {
	rows := []AntiTerrorDrill{}
	h.list(c, &AntiTerrorDrill{}, &rows)
}
func (h Handler) overview(c *gin.Context) {
	out := gin.H{}
	models := []struct {
		k string
		m any
	}{{"secChecks", &SecurityCheck{}}, {"hazwaste", &HazwasteManifest{}}, {"sentiments", &SentimentEvent{}}, {"drills", &AntiTerrorDrill{}}}
	for _, x := range models {
		var n int64
		if err := h.scope(c, h.DB.WithContext(c.Request.Context()).Model(x.m)).Count(&n).Error; err != nil {
			fail(c, 500, "统计查询失败")
			return
		}
		out[x.k] = n
	}
	resp.OK(c, out)
}
func (h Handler) createSecurity(c *gin.Context) {
	var v SecurityCheck
	if c.ShouldBindJSON(&v) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	if !h.validPlant(c, v.PlantID) {
		fail(c, 403, "无权写入该厂站数据")
		return
	}
	v.ID = 0
	v.CheckNo = strings.TrimSpace(v.CheckNo)
	v.AreaName = strings.TrimSpace(v.AreaName)
	v.Inspector = strings.TrimSpace(v.Inspector)
	if v.CheckNo == "" || v.AreaName == "" || v.Inspector == "" {
		fail(c, 400, "巡查编号、部位和巡查人不能为空")
		return
	}
	if v.DualLockOK && v.FenceOK && v.CameraOK {
		v.Status = "合格"
	} else {
		v.Status = "待整改"
	}
	if err := h.DB.Create(&v).Error; err != nil {
		fail(c, 400, "保存巡查记录失败")
		return
	}
	resp.OK(c, v)
}
func (h Handler) createHazwaste(c *gin.Context) {
	var v HazwasteManifest
	if c.ShouldBindJSON(&v) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	if !h.validPlant(c, v.PlantID) {
		fail(c, 403, "无权写入该厂站数据")
		return
	}
	if v.SendWeightKg < 0 || v.RecvWeightKg < 0 || math.IsNaN(v.SendWeightKg) || math.IsNaN(v.RecvWeightKg) || math.IsInf(v.SendWeightKg, 0) || math.IsInf(v.RecvWeightKg, 0) {
		fail(c, 400, "转移重量必须为有效非负数")
		return
	}
	v.ID = 0
	v.Status = "待签收"
	v.DiffPct = 0
	v.ArchivedAt = nil
	if err := h.DB.Create(&v).Error; err != nil {
		fail(c, 400, "保存危废联单失败")
		return
	}
	resp.OK(c, v)
}
func (h Handler) createSentiment(c *gin.Context) {
	var v SentimentEvent
	if c.ShouldBindJSON(&v) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	if !h.validPlant(c, v.PlantID) {
		fail(c, 403, "无权写入该厂站数据")
		return
	}
	if v.Level != "蓝色" && v.Level != "黄色" && v.Level != "橙色" && v.Level != "红色" {
		fail(c, 400, "舆情等级不正确")
		return
	}
	v.ID = 0
	v.Status = "处置中"
	v.ClosedAt = nil
	if err := h.DB.Create(&v).Error; err != nil {
		fail(c, 400, "保存舆情事件失败")
		return
	}
	resp.OK(c, v)
}
func (h Handler) createDrill(c *gin.Context) {
	var v AntiTerrorDrill
	if c.ShouldBindJSON(&v) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	if !h.validPlant(c, v.PlantID) {
		fail(c, 403, "无权写入该厂站数据")
		return
	}
	if v.Score < 0 || v.Score > 100 || math.IsNaN(v.Score) || math.IsInf(v.Score, 0) {
		fail(c, 400, "评估分数须在零至一百分之间")
		return
	}
	v.ID = 0
	if v.Status == "" {
		v.Status = "待评估"
	}
	if v.Status != "待评估" && v.Status != "已归档" {
		fail(c, 400, "演练状态不正确")
		return
	}
	if err := h.DB.Create(&v).Error; err != nil {
		fail(c, 400, "保存演练记录失败")
		return
	}
	resp.OK(c, v)
}

type actionInput struct {
	Verifier    string `json:"verifier"`
	Conclusion  string `json:"conclusion"`
	Approver    string `json:"approver"`
	ReviewNote  string `json:"reviewNote"`
	NoticeDocNo string `json:"noticeDocNo"`
	LicenseNo   string `json:"licenseNo"`
}

func (h Handler) action(c *gin.Context, model any) (uint, bool) {
	raw, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || raw == 0 {
		fail(c, 400, "记录编号不正确")
		return 0, false
	}
	q := h.scope(c, h.DB.WithContext(c.Request.Context()).Model(model))
	var row struct{ PlantID uint }
	if err := q.Select("plant_id").First(&row, uint(raw)).Error; err != nil {
		fail(c, 404, "记录不存在或无权访问")
		return 0, false
	}
	if !h.validPlant(c, row.PlantID) {
		fail(c, 403, "无权写入该厂站数据")
		return 0, false
	}
	return uint(raw), true
}
func (h Handler) verify(c *gin.Context) {
	id, ok := h.action(c, &SecurityCheck{})
	if !ok {
		return
	}
	var in actionInput
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	handlerMu.Lock()
	defer handlerMu.Unlock()
	if err := verifySecurity(h.DB, id, in.Verifier, in.Conclusion); err != nil {
		fail(c, 400, err.Error())
		return
	}
	resp.OK(c, gin.H{"message": "复核完成"})
}
func (h Handler) archive(c *gin.Context) {
	id, ok := h.action(c, &HazwasteManifest{})
	if !ok {
		return
	}
	var in actionInput
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	handlerMu.Lock()
	defer handlerMu.Unlock()
	if err := archiveHazwaste(h.DB, id, in.LicenseNo, in.Approver, in.ReviewNote); err != nil {
		fail(c, 400, err.Error())
		return
	}
	resp.OK(c, gin.H{"message": "联单归档完成"})
}
func (h Handler) close(c *gin.Context) {
	id, ok := h.action(c, &SentimentEvent{})
	if !ok {
		return
	}
	var in actionInput
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "提交数据格式不正确")
		return
	}
	handlerMu.Lock()
	defer handlerMu.Unlock()
	if err := closeSentiment(h.DB, id, in.Approver, in.NoticeDocNo); err != nil {
		fail(c, 400, err.Error())
		return
	}
	resp.OK(c, gin.H{"message": "舆情关闭完成"})
}
