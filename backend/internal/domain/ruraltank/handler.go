package ruraltank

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

// Handler 农村高位水池液位防干烧、投氯余氯校验与洗消复供 HTTP 处理器。
type Handler struct{ DB *gorm.DB }

// Register 注册 /api/biz/t80-rural-tank 路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/tanks", h.tanks)
	g.POST("/tanks", h.createTank)
	g.GET("/chlor-logs", h.chlorLogs)
	g.POST("/chlor-logs", h.createChlorLog)
	g.GET("/cleanings", h.cleanings)
	g.POST("/cleanings", h.createCleaning)
	g.PUT("/cleanings/:id/verify", h.verifyCleaning)
	g.GET("/restores", h.restores)
	g.POST("/restores", h.createRestore)
	g.PUT("/restores/:id/approve", h.approveRestore)
}

func bizScope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
	v, ok := c.Get("sw.scope")
	if !ok || v == nil {
		return nil
	}
	sc, _ := v.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := bizScope(c)
	if sc == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return nil
		}
		var ids []uint
		if h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}

func (h *Handler) allowed(c *gin.Context, plantID uint) bool {
	return bizScope(c) != nil && plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), bizScope(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unique constraint") ||
		strings.Contains(s, "duplicate entry") ||
		strings.Contains(s, "duplicate key") ||
		strings.Contains(s, "duplicated key") ||
		strings.Contains(s, "error 1062")
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	switch {
	case errors.As(err, &re):
		code, msg = re.code, re.message
	case errors.Is(err, gorm.ErrRecordNotFound):
		code, msg = http.StatusNotFound, "记录不存在"
	case isDuplicateErr(err):
		code, msg = http.StatusConflict, "编号已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

// query 构建带厂站隔离的查询：缺失 scope 返回 403；非 admin 空范围不传 plantId 时由 ApplyPlantScope 返回空集，传越权 plantId 返回 403。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	sc := bizScope(c)
	if sc == nil {
		return nil, forbidden("无权访问该厂站数据")
	}
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, forbidden("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any, allowTankFilter bool) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if allowTankFilter {
		if raw := strings.TrimSpace(c.Query("tankId")); raw != "" {
			n, parseErr := strconv.ParseUint(raw, 10, 32)
			if parseErr != nil || n == 0 {
				fail(c, invalid("水池编号无效"))
				return
			}
			q = q.Where("tank_id = ?", uint(n))
		}
	}
	rows := make([]T, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) tanks(c *gin.Context)     { listRecords[HighTank](h, c, &HighTank{}, false) }
func (h *Handler) chlorLogs(c *gin.Context) { listRecords[ChlorineLog](h, c, &ChlorineLog{}, true) }
func (h *Handler) cleanings(c *gin.Context) {
	listRecords[TankCleanOrder](h, c, &TankCleanOrder{}, true)
}
func (h *Handler) restores(c *gin.Context) {
	listRecords[TankRestoreReq](h, c, &TankRestoreReq{}, true)
}

type createTankInput struct {
	PlantID     uint    `json:"plantId"`
	TankCode    string  `json:"tankCode"`
	TankName    string  `json:"tankName"`
	VillageName string  `json:"villageName"`
	CapacityM3  float64 `json:"capacityM3"`
	MinLevelM   float64 `json:"minLevelM"`
	MaxLevelM   float64 `json:"maxLevelM"`
}

func (h *Handler) createTank(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createTankInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := HighTank{
		PlantID:     in.PlantID,
		TankCode:    in.TankCode,
		TankName:    in.TankName,
		VillageName: in.VillageName,
		CapacityM3:  in.CapacityM3,
		MinLevelM:   in.MinLevelM,
		MaxLevelM:   in.MaxLevelM,
	}
	if err := CreateTank(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createChlorLogInput struct {
	PlantID       uint    `json:"plantId"`
	TankID        uint    `json:"tankId"`
	LogNo         string  `json:"logNo"`
	LevelM        float64 `json:"levelM"`
	ResidualClMgL float64 `json:"residualClMgL"`
	TurbidityNtu  float64 `json:"turbidityNtu"`
}

func (h *Handler) createChlorLog(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createChlorLogInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前巡测操作人"))
		return
	}
	now := time.Now().UTC()
	row := ChlorineLog{
		PlantID:        in.PlantID,
		TankID:         in.TankID,
		LogNo:          in.LogNo,
		LevelM:         in.LevelM,
		ResidualClMgL:  in.ResidualClMgL,
		TurbidityNtu:   in.TurbidityNtu,
		SampledAt:      &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateChlorineLog(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createCleanOrderInput struct {
	PlantID      uint   `json:"plantId"`
	TankID       uint   `json:"tankId"`
	OrderNo      string `json:"orderNo"`
	Disinfectant string `json:"disinfectant"`
	CleanTeam    string `json:"cleanTeam"`
}

func (h *Handler) createCleaning(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createCleanOrderInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前洗消创建人"))
		return
	}
	row := TankCleanOrder{
		PlantID:       in.PlantID,
		TankID:        in.TankID,
		OrderNo:       in.OrderNo,
		Disinfectant:  in.Disinfectant,
		CleanTeam:     in.CleanTeam,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateCleanOrder(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyCleaning(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前洗消验收人"))
		return
	}
	if err = VerifyCleanOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row TankCleanOrder
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TankCleanOrder{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createRestoreReqInput struct {
	PlantID     uint   `json:"plantId"`
	TankID      uint   `json:"tankId"`
	RestoreNo   string `json:"restoreNo"`
	RectifyNote string `json:"rectifyNote"`
}

func (h *Handler) createRestore(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createRestoreReqInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前复供申请人"))
		return
	}
	row := TankRestoreReq{
		PlantID:         in.PlantID,
		TankID:          in.TankID,
		RestoreNo:       in.RestoreNo,
		RectifyNote:     in.RectifyNote,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateRestoreReq(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRestore(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前双签审批人"))
		return
	}
	if err = ApproveRestoreReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row TankRestoreReq
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&TankRestoreReq{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
