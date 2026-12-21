package directdrink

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
	return db.AutoMigrate(&DrinkStation{}, &QualityTest{}, &FilterChange{}, &WaterCard{})
}
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := Handler{DB: db}
	g.GET("/stations", h.listStations)
	g.GET("/quality-tests", h.listTests)
	g.GET("/filter-changes", h.listFilters)
	g.GET("/water-cards", h.listCards)
	g.POST("/quality-tests", h.createTest)
	g.PUT("/stations/:id/unlock", h.unlock)
	g.POST("/filter-changes", h.createFilter)
	g.POST("/water-cards", h.createCard)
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
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) == nil {
		return true
	}
	resp.Fail(c, 400, "请求参数格式错误")
	return false
}
func (h Handler) plant(c *gin.Context, id uint) bool {
	if id > 0 && httputil.ContainsPlant(h.scope(c), id) {
		return true
	}
	resp.Fail(c, 403, "无权访问该厂站数据")
	return false
}
func (h Handler) list(c *gin.Context, model, out any) {
	ids := h.scope(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(model), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			resp.Fail(c, 400, "厂站编号无效")
			return
		}
		if !httputil.ContainsPlant(ids, uint(id)) {
			resp.Fail(c, 403, "无权访问该厂站数据")
			return
		}
		q = q.Where("plant_id = ?", uint(id))
	}
	if err := q.Order("id DESC").Limit(300).Find(out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h Handler) listStations(c *gin.Context) {
	rows := []DrinkStation{}
	h.list(c, &DrinkStation{}, &rows)
}
func (h Handler) listTests(c *gin.Context) { rows := []QualityTest{}; h.list(c, &QualityTest{}, &rows) }
func (h Handler) listFilters(c *gin.Context) {
	rows := []FilterChange{}
	h.list(c, &FilterChange{}, &rows)
}
func (h Handler) listCards(c *gin.Context) { rows := []WaterCard{}; h.list(c, &WaterCard{}, &rows) }
func (h Handler) createTest(c *gin.Context) {
	var q QualityTest
	if !bind(c, &q) {
		return
	}
	if !h.plant(c, q.PlantID) {
		return
	}
	if strings.TrimSpace(q.TestNo) == "" {
		fail(c, invalid("日检编号不能为空"))
		return
	}
	if err := recordQuality(h.DB.WithContext(c.Request.Context()), &q); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, q)
}
func (h Handler) unlock(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		fail(c, invalid("机房编号无效"))
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if !bind(c, &in) {
		return
	}
	var station DrinkStation
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&DrinkStation{}), "plant_id", h.scope(c))
	if err = q.First(&station, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	if !h.plant(c, station.PlantID) {
		return
	}
	if err = unlockStation(h.DB.WithContext(c.Request.Context()), uint(id), in.Approver); err != nil {
		fail(c, err)
		return
	}
	if err = h.DB.WithContext(c.Request.Context()).First(&station, uint(id)).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, station)
}
func (h Handler) createFilter(c *gin.Context) {
	var f FilterChange
	if !bind(c, &f) {
		return
	}
	if !h.plant(c, f.PlantID) {
		return
	}
	if strings.TrimSpace(f.ChangeNo) == "" {
		fail(c, invalid("换芯单号不能为空"))
		return
	}
	if err := recordFilterChange(h.DB.WithContext(c.Request.Context()), &f); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, f)
}
func (h Handler) createCard(c *gin.Context) {
	var card WaterCard
	if !bind(c, &card) {
		return
	}
	if !h.plant(c, card.PlantID) {
		return
	}
	if err := prepareCard(&card); err != nil {
		fail(c, err)
		return
	}
	var station DrinkStation
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&DrinkStation{}), "plant_id", h.scope(c)).Where("plant_id = ?", card.PlantID).First(&station, card.StationID).Error; err != nil {
		fail(c, err)
		return
	}
	if err := h.DB.WithContext(c.Request.Context()).Create(&card).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, card)
}
