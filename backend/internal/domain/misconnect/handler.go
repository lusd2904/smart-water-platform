package misconnect

import (
	"errors"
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
	return db.AutoMigrate(&MisconnectPoint{}, &MisconnectRectify{}, &MisconnectRecheck{}, &ThirdPartyProtect{})
}

// Register 注册路由；调用方负责挂载审计、数据加载与菜单门禁中间件。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{db}
	g.GET("/points", h.points)
	g.POST("/points", h.createPoint)
	g.GET("/rectifies", h.rectifies)
	g.POST("/rectifies", h.createRectify)
	g.PUT("/rectifies/:id/finish", h.finishRectify)
	g.GET("/rechecks", h.rechecks)
	g.POST("/rechecks", h.createRecheck)
	g.PUT("/rechecks/:id/close", h.closeRecheck)
	g.GET("/protections", h.protections)
	g.POST("/protections", h.createProtection)
	g.PUT("/protections/:id/brief", h.briefProtection)
	g.PUT("/protections/:id/monitor", h.monitorProtection)
	g.PUT("/protections/:id/resume", h.resumeProtection)
}

// 专用输入 DTO：不含 ID/状态/审批人/业务时间，防止客户端伪造。
type pointIn struct {
	PlantID    uint   `json:"plantId"`
	PointCode  string `json:"pointCode"`
	Location   string `json:"location"`
	MixType    string `json:"mixType"`
	Severity   string `json:"severity"`
	SourceUnit string `json:"sourceUnit"`
}
type rectifyIn struct {
	PlantID    uint   `json:"plantId"`
	PointID    uint   `json:"pointId"`
	OrderNo    string `json:"orderNo"`
	PlanDesc   string `json:"planDesc"`
	Contractor string `json:"contractor"`
}
type recheckIn struct {
	PlantID      uint    `json:"plantId"`
	PointID      uint    `json:"pointId"`
	RectifyID    uint    `json:"rectifyId"`
	RecheckNo    string  `json:"recheckNo"`
	Passed       bool    `json:"passed"`
	TurbidityNtu float64 `json:"turbidityNtu"`
	CodMgL       float64 `json:"codMgL"`
}
type protectionIn struct {
	PlantID     uint    `json:"plantId"`
	ProjectCode string  `json:"projectCode"`
	ProjectName string  `json:"projectName"`
	PipeZone    string  `json:"pipeZone"`
	LimitMm     float64 `json:"limitMm"`
}
type monitorIn struct {
	SettlementMm *float64 `json:"settlementMm"`
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	raw, ok := c.Get("sw.scope")
	if !ok {
		return nil
	}
	sc, ok := raw.(*mw.Scope)
	if !ok || sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		_ = h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error
		return ids
	}
	return sc.PlantIDs
}
func (h *Handler) authorized(c *gin.Context, id uint) bool {
	return id > 0 && httputil.ContainsPlant(h.plantIDs(c), id)
}
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		return nil, forbidden()
	}
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, e := strconv.ParseUint(raw, 10, 32)
		if e != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbidden()
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}
func (h *Handler) actor(c *gin.Context) (uint, string) {
	raw, ok := c.Get("sw.scope")
	if !ok {
		return 0, ""
	}
	sc, ok := raw.(*mw.Scope)
	if !ok || sc == nil {
		return 0, ""
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	n := a.Name
	if strings.TrimSpace(n) == "" {
		n = a.Username
	}
	return a.UserID, strings.TrimSpace(n)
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
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}
func parseID(c *gin.Context) (uint, error) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	if e != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}
func list[T any](h *Handler, c *gin.Context, m any) {
	q, e := h.query(c, m)
	var out []T
	if e == nil {
		e = q.Order("id DESC").Find(&out).Error
	}
	if e != nil {
		fail(c, e)
		return
	}
	if out == nil {
		out = []T{}
	}
	resp.OK(c, gin.H{"list": out})
}
func (h *Handler) points(c *gin.Context)      { list[MisconnectPoint](h, c, &MisconnectPoint{}) }
func (h *Handler) rectifies(c *gin.Context)   { list[MisconnectRectify](h, c, &MisconnectRectify{}) }
func (h *Handler) rechecks(c *gin.Context)    { list[MisconnectRecheck](h, c, &MisconnectRecheck{}) }
func (h *Handler) protections(c *gin.Context) { list[ThirdPartyProtect](h, c, &ThirdPartyProtect{}) }

// reload 直接基于已鉴权厂站范围回读最新记录，不解析 URL query 参数。
func reload[T any](h *Handler, c *gin.Context, m any, id uint, ids []uint) {
	if len(ids) == 0 {
		fail(c, forbidden())
		return
	}
	var out T
	e := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids).First(&out, id).Error
	if e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, out)
}

// guard 校验写入口的厂站范围并识别当前操作人。
func (h *Handler) guard(c *gin.Context, plantID uint) (uint, string, bool) {
	if plantID != 0 && !h.authorized(c, plantID) {
		fail(c, forbidden())
		return 0, "", false
	}
	if len(h.plantIDs(c)) == 0 {
		fail(c, forbidden())
		return 0, "", false
	}
	uid, name := h.actor(c)
	if name == "" || uid == 0 {
		fail(c, invalid("无法识别当前操作人"))
		return 0, "", false
	}
	return uid, name, true
}

func (h *Handler) createPoint(c *gin.Context) {
	var in pointIn
	if !bind(c, &in) {
		return
	}
	uid, name, ok := h.guard(c, in.PlantID)
	if !ok {
		return
	}
	now := time.Now()
	r := MisconnectPoint{PlantID: in.PlantID, PointCode: in.PointCode, Location: in.Location, MixType: in.MixType, Severity: in.Severity, SourceUnit: in.SourceUnit,
		FoundAt: &now, Reporter: name, ReporterUserID: uid}
	if e := createPoint(h.DB.WithContext(c.Request.Context()), &r, h.plantIDs(c)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) createRectify(c *gin.Context) {
	var in rectifyIn
	if !bind(c, &in) {
		return
	}
	uid, name, ok := h.guard(c, in.PlantID)
	if !ok {
		return
	}
	r := MisconnectRectify{PlantID: in.PlantID, PointID: in.PointID, OrderNo: in.OrderNo, PlanDesc: in.PlanDesc, Contractor: in.Contractor, Creator: name, CreatorUserID: uid}
	if e := createRectify(h.DB.WithContext(c.Request.Context()), &r, h.plantIDs(c)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) finishRectify(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	if _, _, ok := h.guard(c, 0); !ok {
		return
	}
	ids := h.plantIDs(c)
	if e = finishRectify(h.DB.WithContext(c.Request.Context()), id, ids, time.Now()); e != nil {
		fail(c, e)
		return
	}
	reload[MisconnectRectify](h, c, &MisconnectRectify{}, id, ids)
}
func (h *Handler) createRecheck(c *gin.Context) {
	var in recheckIn
	if !bind(c, &in) {
		return
	}
	uid, name, ok := h.guard(c, in.PlantID)
	if !ok {
		return
	}
	now := time.Now()
	r := MisconnectRecheck{PlantID: in.PlantID, PointID: in.PointID, RectifyID: in.RectifyID, RecheckNo: in.RecheckNo, Passed: in.Passed,
		TurbidityNtu: in.TurbidityNtu, CodMgL: in.CodMgL, CheckedAt: &now, Checker: name, CheckerUserID: uid}
	if e := createRecheck(h.DB.WithContext(c.Request.Context()), &r, h.plantIDs(c)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) closeRecheck(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name, ok := h.guard(c, 0)
	if !ok {
		return
	}
	ids := h.plantIDs(c)
	if e = closeRecheck(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); e != nil {
		fail(c, e)
		return
	}
	reload[MisconnectRecheck](h, c, &MisconnectRecheck{}, id, ids)
}
func (h *Handler) createProtection(c *gin.Context) {
	var in protectionIn
	if !bind(c, &in) {
		return
	}
	uid, name, ok := h.guard(c, in.PlantID)
	if !ok {
		return
	}
	r := ThirdPartyProtect{PlantID: in.PlantID, ProjectCode: in.ProjectCode, ProjectName: in.ProjectName, PipeZone: in.PipeZone, LimitMm: in.LimitMm, Creator: name, CreatorUserID: uid}
	if e := createProtection(h.DB.WithContext(c.Request.Context()), &r, h.plantIDs(c)); e != nil {
		fail(c, e)
		return
	}
	resp.OK(c, r)
}
func (h *Handler) briefProtection(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	if _, _, ok := h.guard(c, 0); !ok {
		return
	}
	ids := h.plantIDs(c)
	if e = briefProtection(h.DB.WithContext(c.Request.Context()), id, ids); e != nil {
		fail(c, e)
		return
	}
	reload[ThirdPartyProtect](h, c, &ThirdPartyProtect{}, id, ids)
}
func (h *Handler) monitorProtection(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name, ok := h.guard(c, 0)
	if !ok {
		return
	}
	var in monitorIn
	if !bind(c, &in) {
		return
	}
	if in.SettlementMm == nil {
		fail(c, invalid("沉降监测值不能为空"))
		return
	}
	ids := h.plantIDs(c)
	if e = monitorProtection(h.DB.WithContext(c.Request.Context()), id, ids, *in.SettlementMm, name, uid, time.Now()); e != nil {
		fail(c, e)
		return
	}
	reload[ThirdPartyProtect](h, c, &ThirdPartyProtect{}, id, ids)
}
func (h *Handler) resumeProtection(c *gin.Context) {
	id, e := parseID(c)
	if e != nil {
		fail(c, e)
		return
	}
	uid, name, ok := h.guard(c, 0)
	if !ok {
		return
	}
	ids := h.plantIDs(c)
	if e = resumeProtection(h.DB.WithContext(c.Request.Context()), id, ids, name, uid); e != nil {
		fail(c, e)
		return
	}
	reload[ThirdPartyProtect](h, c, &ThirdPartyProtect{}, id, ids)
}
