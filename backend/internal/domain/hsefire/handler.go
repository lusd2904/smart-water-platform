package hsefire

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

// Handler 提供厂站重点防火区消防巡检、红牌锁动火与整改复检解禁 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t81-hse-fire 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/zones", h.listZones)
	g.POST("/zones", h.createZone)
	g.GET("/checks", h.listChecks)
	g.POST("/checks", h.createCheck)
	g.GET("/hotworks", h.listHotWorks)
	g.POST("/hotworks", h.createHotWork)
	g.PUT("/hotworks/:id/approve", h.approveHotWork)
	g.PUT("/hotworks/:id/close", h.closeHotWork)
	g.GET("/unlocks", h.listUnlocks)
	g.POST("/unlocks", h.createUnlock)
	g.PUT("/unlocks/:id/approve", h.approveUnlock)
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	if c == nil {
		return nil
	}
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) []uint {
	sc := h.bizScope(c)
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

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := h.bizScope(c)
	if sc == nil {
		return 0, ""
	}
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), sc)
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "记录编号已存在"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

// query 构建带厂站隔离的查询。非 admin 空范围时通过 ApplyPlantScope 返回空集；若显式指定无权 plantId 则返回 403。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, denied("无权访问该厂站数据")
		}
		return httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids).
			Where("plant_id = ?", uint(n)), nil
	}
	return httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids), nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listZones(c *gin.Context)    { listRecords[FireZone](h, c, &FireZone{}) }
func (h *Handler) listChecks(c *gin.Context)   { listRecords[FireEquipCheck](h, c, &FireEquipCheck{}) }
func (h *Handler) listHotWorks(c *gin.Context) { listRecords[HotWorkGate](h, c, &HotWorkGate{}) }
func (h *Handler) listUnlocks(c *gin.Context)  { listRecords[FireDefectClose](h, c, &FireDefectClose{}) }

type createZoneInput struct {
	PlantID      uint   `json:"plantId"`
	ZoneCode     string `json:"zoneCode"`
	ZoneName     string `json:"zoneName"`
	RiskLevel    string `json:"riskLevel"`
	HydrantCount int    `json:"hydrantCount"`
}

func (h *Handler) createZone(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createZoneInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前操作人员身份"))
		return
	}
	row := FireZone{
		PlantID:      in.PlantID,
		ZoneCode:     in.ZoneCode,
		ZoneName:     in.ZoneName,
		RiskLevel:    in.RiskLevel,
		HydrantCount: in.HydrantCount,
	}
	if err := CreateZone(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createCheckInput struct {
	PlantID        uint    `json:"plantId"`
	ZoneID         uint    `json:"zoneId"`
	CheckNo        string  `json:"checkNo"`
	PressureMpa    float64 `json:"pressureMpa"`
	ExtinguisherOk bool    `json:"extinguisherOk"`
	AlarmLinked    bool    `json:"alarmLinked"`
	DefectNote     string  `json:"defectNote"`
}

func (h *Handler) createCheck(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createCheckInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前巡检人员"))
		return
	}
	now := time.Now().UTC()
	row := FireEquipCheck{
		PlantID:         in.PlantID,
		ZoneID:          in.ZoneID,
		CheckNo:         in.CheckNo,
		PressureMpa:     in.PressureMpa,
		ExtinguisherOk:  in.ExtinguisherOk,
		AlarmLinked:     in.AlarmLinked,
		DefectNote:      in.DefectNote,
		CheckedAt:       &now,
		Inspector:       name,
		InspectorUserID: uid,
	}
	if err := CreateCheck(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createHotWorkInput struct {
	PlantID       uint   `json:"plantId"`
	ZoneID        uint   `json:"zoneId"`
	PermitNo      string `json:"permitNo"`
	WorkDesc      string `json:"workDesc"`
	GasCleared    bool   `json:"gasCleared"`
	FireWatchName string `json:"fireWatchName"`
}

func (h *Handler) createHotWork(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createHotWorkInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前动火申请人"))
		return
	}
	row := HotWorkGate{
		PlantID:         in.PlantID,
		ZoneID:          in.ZoneID,
		PermitNo:        in.PermitNo,
		WorkDesc:        in.WorkDesc,
		GasCleared:      in.GasCleared,
		FireWatchName:   in.FireWatchName,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateHotWork(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveHotWork(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	if err := ApproveHotWork(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row HotWorkGate
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&HotWorkGate{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeHotWork(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前操作人员身份"))
		return
	}
	if err := CloseHotWork(h.DB.WithContext(c.Request.Context()), id, ids); err != nil {
		fail(c, err)
		return
	}
	var row HotWorkGate
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&HotWorkGate{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createUnlockInput struct {
	PlantID       uint   `json:"plantId"`
	ZoneID        uint   `json:"zoneId"`
	UnlockNo      string `json:"unlockNo"`
	RectifyDetail string `json:"rectifyDetail"`
}

func (h *Handler) createUnlock(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createUnlockInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解禁申请人"))
		return
	}
	row := FireDefectClose{
		PlantID:         in.PlantID,
		ZoneID:          in.ZoneID,
		UnlockNo:        in.UnlockNo,
		RectifyDetail:   in.RectifyDetail,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateUnlock(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveUnlock(c *gin.Context) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效复核审批人身份"))
		return
	}
	if err := ApproveUnlock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row FireDefectClose
	if err := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&FireDefectClose{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
