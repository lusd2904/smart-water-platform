package dredgesludge

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&DredgeProject{}, &DewaterBatch{}, &DisposalSite{}, &HaulManifest{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	for path, fn := range map[string]gin.HandlerFunc{"/projects": h.createProject, "/dewater-batches": h.createBatch, "/disposal-sites": h.createSite, "/haul-manifests": h.createManifest} {
		g.POST(path, fn)
	}
	g.GET("/projects", h.listProjects)
	g.GET("/dewater-batches", h.listBatches)
	g.GET("/disposal-sites", h.listSites)
	g.GET("/haul-manifests", h.listManifests)
	g.PUT("/haul-manifests/:id/settle", h.settleManifest)
}
func (h Handler) scope(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc.PlantIDs != nil || !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") {
		return sc.PlantIDs
	}
	if !h.DB.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if h.DB.Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
}
func fail(c *gin.Context, err error) {
	code, msg := 500, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = 404, "记录不存在"
	}
	resp.Fail(c, code, msg)
}
func (h Handler) plant(c *gin.Context, id uint) bool {
	if id != 0 && httputil.ContainsPlant(h.scope(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(c *gin.Context, model any, out any) {
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", h.scope(c))
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !h.plant(c, uint(id)) {
			return
		}
		q = q.Where("plant_id = ?", id)
	}
	if err := q.Order("id DESC").Limit(300).Find(out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) listProjects(c *gin.Context) {
	rows := []DredgeProject{}
	h.list(c, &DredgeProject{}, &rows)
}
func (h Handler) listBatches(c *gin.Context) {
	rows := []DewaterBatch{}
	h.list(c, &DewaterBatch{}, &rows)
}
func (h Handler) listSites(c *gin.Context) {
	rows := []DisposalSite{}
	h.list(c, &DisposalSite{}, &rows)
}
func (h Handler) listManifests(c *gin.Context) {
	rows := []HaulManifest{}
	h.list(c, &HaulManifest{}, &rows)
}
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) createProject(c *gin.Context) {
	var r DredgeProject
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	r.ID = 0
	if r.Status == "" {
		r.Status = "立项"
	}
	if r.Status != "立项" && r.Status != "清淤中" && r.Status != "已完工" {
		fail(c, invalid("项目状态无效"))
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h Handler) createBatch(c *gin.Context) {
	var r DewaterBatch
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	var p DredgeProject
	if err := httputil.ApplyPlantScope(h.DB, "plant_id", h.scope(c)).Where("plant_id = ?", r.PlantID).First(&p, r.ProjectID).Error; err != nil {
		fail(c, err)
		return
	}
	if err := prepareBatch(&r); err != nil {
		fail(c, err)
		return
	}
	r.ID = 0
	if err := h.DB.WithContext(c.Request.Context()).Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}
func (h Handler) createSite(c *gin.Context) {
	var r DisposalSite
	if !bind(c, &r) {
		return
	}
	if !h.plant(c, r.PlantID) {
		return
	}
	if r.TotalCapT <= 0 || r.UsedCapT < 0 || r.UsedCapT > r.TotalCapT {
		fail(c, invalid("库容数据无效"))
		return
	}
	if r.Status == "" {
		r.Status = "开放"
	}
	if r.UsedCapT >= r.TotalCapT {
		r.Status = "满容停收"
	}
	r.ID = 0
	if err := h.DB.WithContext(c.Request.Context()).Create(&r).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, r)
}

type manifestInput struct {
	PlantID     uint    `json:"plantId"`
	BatchID     uint    `json:"batchId"`
	SiteID      uint    `json:"siteId"`
	ManifestNo  string  `json:"manifestNo"`
	VehicleNo   string  `json:"vehicleNo"`
	SendWeightT float64 `json:"sendWeightT"`
	RecvWeightT float64 `json:"recvWeightT"`
	Operator    string  `json:"operator"`
}

func (h Handler) createManifest(c *gin.Context) {
	var in manifestInput
	if !bind(c, &in) {
		return
	}
	if !h.plant(c, in.PlantID) {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var b DewaterBatch
	var s DisposalSite
	if err := httputil.ApplyPlantScope(db, "plant_id", h.scope(c)).Where("plant_id = ?", in.PlantID).First(&b, in.BatchID).Error; err != nil {
		fail(c, err)
		return
	}
	if err := httputil.ApplyPlantScope(db, "plant_id", h.scope(c)).Where("plant_id = ?", in.PlantID).First(&s, in.SiteID).Error; err != nil {
		fail(c, err)
		return
	}
	m := HaulManifest{PlantID: in.PlantID, BatchID: in.BatchID, SiteID: in.SiteID, ManifestNo: in.ManifestNo, VehicleNo: in.VehicleNo, SendWeightT: in.SendWeightT, RecvWeightT: in.RecvWeightT, Operator: in.Operator}
	if err := prepareManifest(&m, b, s); err != nil {
		fail(c, err)
		return
	}
	if err := db.Create(&m).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, m)
}
func (h Handler) settleManifest(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("联单编号无效"))
		return
	}
	var m HaulManifest
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()), "plant_id", h.scope(c))
	if err = q.First(&m, id).Error; err != nil {
		fail(c, err)
		return
	}
	if !h.plant(c, m.PlantID) {
		return
	}
	var in struct {
		Reviewer string `json:"reviewer"`
		DiffNote string `json:"diffNote"`
	}
	if !bind(c, &in) {
		return
	}
	if err = settle(h.DB.WithContext(c.Request.Context()), uint(id), in.Reviewer, in.DiffNote); err != nil {
		fail(c, err)
		return
	}
	var out HaulManifest
	_ = h.DB.First(&out, uint(id)).Error
	resp.OK(c, out)
}
