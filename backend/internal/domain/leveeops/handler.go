package leveeops

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"
)

type Handler struct{ DB *gorm.DB }

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&LeveeSection{}, &LeveePatrol{}, &LeveeHazard{}, &FloodMaterial{})
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/sections", h.sections)
	g.POST("/sections", h.createSection)
	g.GET("/patrols", h.patrols)
	g.POST("/patrols", h.createPatrol)
	g.GET("/hazards", h.hazards)
	g.PUT("/hazards/:id/submit", h.submitHazard)
	g.PUT("/hazards/:id/close", h.closeHazard)
	g.GET("/materials", h.materials)
	g.POST("/materials", h.createMaterial)
	g.PUT("/materials/:id/dispatch", h.dispatchMaterial)
	g.PUT("/materials/:id/restock", h.restockMaterial)
}

// 专用输入 DTO：不含 ID/Status/AlertTriggered/Reviewer/PatrolledAt 等服务端字段，天然忽略伪造值。
type sectionInput struct {
	PlantID     uint    `json:"plantId"`
	SectionCode string  `json:"sectionCode"`
	RiverName   string  `json:"riverName"`
	StakeRange  string  `json:"stakeRange"`
	RiskLevel   string  `json:"riskLevel"`
	CrestElevM  float64 `json:"crestElevM"`
	WarnLevelM  float64 `json:"warnLevelM"`
}
type patrolInput struct {
	PlantID     uint    `json:"plantId"`
	SectionID   uint    `json:"sectionId"`
	PatrolNo    string  `json:"patrolNo"`
	WaterLevelM float64 `json:"waterLevelM"`
	DefectType  string  `json:"defectType"`
	Note        string  `json:"note"`
}
type materialInput struct {
	PlantID       uint    `json:"plantId"`
	ItemCode      string  `json:"itemCode"`
	ItemName      string  `json:"itemName"`
	Unit          string  `json:"unit"`
	StockQty      float64 `json:"stockQty"`
	MinReserveQty float64 `json:"minReserveQty"`
}

func scopePlantIDs(db *gorm.DB, c *gin.Context) []uint {
	value, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, _ := value.(*mw.Scope)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if db == nil || !db.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		_ = db.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
		return ids
	}
	return sc.PlantIDs
}

func fail(c *gin.Context, e error) {
	var re requestError
	code, msg := 500, "数据库操作失败"
	if errors.As(e, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(e, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isUniqueConstraintErr(e) {
		code, msg = http.StatusConflict, "数据编号已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		return nil, requestError{403, "无权访问该厂站数据"}
	}
	q := plantQuery(h.DB.WithContext(c.Request.Context()), m, ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, requestError{403, "无权访问该厂站数据"}
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func (h *Handler) list(c *gin.Context, m, out any) {
	q, e := h.query(c, m)
	if e == nil {
		e = q.Order("id DESC").Limit(500).Find(out).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) sections(c *gin.Context) {
	x := make([]LeveeSection, 0)
	h.list(c, &LeveeSection{}, &x)
}
func (h *Handler) patrols(c *gin.Context) {
	x := make([]LeveePatrol, 0)
	h.list(c, &LeveePatrol{}, &x)
}
func (h *Handler) hazards(c *gin.Context) {
	x := make([]LeveeHazard, 0)
	h.list(c, &LeveeHazard{}, &x)
}
func (h *Handler) materials(c *gin.Context) {
	x := make([]FloodMaterial, 0)
	h.list(c, &FloodMaterial{}, &x)
}

func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	value, _ := c.Get("sw.scope")
	sc, _ := value.(*mw.Scope)
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(scopePlantIDs(h.DB, c), id)
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h *Handler) createSection(c *gin.Context) {
	var in sectionInput
	if !bind(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x := LeveeSection{PlantID: in.PlantID, SectionCode: in.SectionCode, RiverName: in.RiverName, StakeRange: in.StakeRange, RiskLevel: in.RiskLevel, CrestElevM: in.CrestElevM, WarnLevelM: in.WarnLevelM}
	if e := createSection(h.DB.WithContext(c.Request.Context()), &x); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}

func (h *Handler) createPatrol(c *gin.Context) {
	var in patrolInput
	if !bind(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	now := time.Now()
	x := LeveePatrol{PlantID: in.PlantID, SectionID: in.SectionID, PatrolNo: in.PatrolNo, WaterLevelM: in.WaterLevelM, DefectType: in.DefectType, Note: strings.TrimSpace(in.Note), PatrolledAt: &now}
	x.PatrollerUserID, x.Patroller = h.actor(c)
	hz, e := createPatrol(h.DB.WithContext(c.Request.Context()), &x)
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, gin.H{"patrol": x, "hazard": hz})
}

func (h *Handler) submitHazard(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var body struct {
		MeasureDesc string `json:"measureDesc"`
	}
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
			fail(c, invalid("请求参数格式错误"))
			return
		}
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别处置提交人"))
		return
	}
	if e = submitHazard(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, body.MeasureDesc); e != nil {
		fail(c, e)
		return
	}
	h.respondOne(c, &LeveeHazard{}, id, ids)
}

func (h *Handler) closeHazard(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if e = closeHazard(h.DB.WithContext(c.Request.Context()), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	h.respondOne(c, &LeveeHazard{}, id, ids)
}

func (h *Handler) createMaterial(c *gin.Context) {
	var in materialInput
	if !bind(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, requestError{403, "无权访问该厂站数据"})
		return
	}
	x := FloodMaterial{PlantID: in.PlantID, ItemCode: in.ItemCode, ItemName: in.ItemName, Unit: in.Unit, StockQty: in.StockQty, MinReserveQty: in.MinReserveQty}
	_, name := h.actor(c)
	if e := createMaterial(h.DB.WithContext(c.Request.Context()), &x, name); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, x)
}

func (h *Handler) dispatchMaterial(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var body struct {
		Qty        float64 `json:"qty"`
		DispatchNo string  `json:"dispatchNo"`
	}
	if !bind(c, &body) {
		return
	}
	_, name := h.actor(c)
	if e = dispatchMaterial(h.DB.WithContext(c.Request.Context()), id, ids, body.Qty, body.DispatchNo, name); e != nil {
		fail(c, e)
		return
	}
	h.respondOne(c, &FloodMaterial{}, id, ids)
}

func (h *Handler) restockMaterial(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	ids := scopePlantIDs(h.DB, c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var body struct {
		Qty float64 `json:"qty"`
	}
	if !bind(c, &body) {
		return
	}
	_, name := h.actor(c)
	if e = restockMaterial(h.DB.WithContext(c.Request.Context()), id, ids, body.Qty, name); e != nil {
		fail(c, e)
		return
	}
	h.respondOne(c, &FloodMaterial{}, id, ids)
}

// respondOne 直接基于已鉴权厂站范围回读单条记录，不解析 URL query 参数。
func (h *Handler) respondOne(c *gin.Context, m any, id uint, ids []uint) {
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	q := plantQuery(h.DB.WithContext(c.Request.Context()), m, ids)
	var e error
	switch v := m.(type) {
	case *LeveeHazard:
		var x LeveeHazard
		if e = q.First(&x, id).Error; e == nil {
			resp.OK(c, x)
			return
		}
	case *FloodMaterial:
		var x FloodMaterial
		if e = q.First(&x, id).Error; e == nil {
			resp.OK(c, x)
			return
		}
	default:
		_ = v
		e = errors.New("未知记录类型")
	}
	fail(c, e)
}
