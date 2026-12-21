package waterloss

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"time"
)

type Handler struct{ DB *gorm.DB }

func fail(c *gin.Context, err error) {
	code, message := 500, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, message = re.status, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, message = 404, "记录不存在"
	}
	resp.Fail(c, code, message)
}
func allowed(c *gin.Context, plantID uint) error {
	if plantID == 0 || !httputil.ContainsPlant(mw.Get(c).PlantIDs, plantID) {
		return requestError{403, "无权访问该厂站数据"}
	}
	return nil
}
func bind(c *gin.Context, value any) bool {
	if c.ShouldBindJSON(value) != nil {
		resp.Fail(c, 400, "请求参数格式错误")
		return false
	}
	return true
}
func recordID(c *gin.Context) (uint, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(id), nil
}
func plantOf(value any) uint {
	switch row := value.(type) {
	case *PmzZone:
		return row.PlantID
	case *PrvSchedule:
		return row.PlantID
	case *MnfAlert:
		return row.PlantID
	case *LeakRepair:
		return row.PlantID
	}
	return 0
}
func loadOwned(c *gin.Context, db *gorm.DB, id uint, value any) error {
	if id == 0 {
		return invalid("关联记录编号不能为空")
	}
	if err := db.First(value, id).Error; err != nil {
		return err
	}
	return allowed(c, plantOf(value))
}
func (h *Handler) zone(c *gin.Context, db *gorm.DB, zoneID, plantID uint) (PmzZone, error) {
	var z PmzZone
	if err := allowed(c, plantID); err != nil {
		return z, err
	}
	if err := loadOwned(c, db, zoneID, &z); err != nil {
		return z, err
	}
	if z.PlantID != plantID {
		return z, requestError{403, "分区与业务记录必须归属同一厂站"}
	}
	return z, nil
}
func listRows[T any](h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		rows := make([]T, 0)
		q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()), "plant_id", mw.Get(c).PlantIDs)
		if raw := c.Query("plantId"); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 {
				fail(c, invalid("厂站编号无效"))
				return
			}
			if err = allowed(c, uint(id)); err != nil {
				fail(c, err)
				return
			}
			q = q.Where("plant_id = ?", id)
		}
		if err := q.Order("id DESC").Find(&rows).Error; err != nil {
			fail(c, err)
			return
		}
		resp.OK(c, gin.H{"list": rows})
	}
}
func (h *Handler) createZone(c *gin.Context) {
	var in PmzZone
	if !bind(c, &in) {
		return
	}
	if err := allowed(c, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := normalizeZone(&in); err != nil {
		fail(c, err)
		return
	}
	in.ID, in.CreatedAt, in.UpdatedAt = 0, time.Time{}, time.Time{}
	if err := h.DB.WithContext(c.Request.Context()).Create(&in).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, in)
}

type scheduleInput struct {
	PlantID               uint    `json:"plantId"`
	ZoneID                uint    `json:"zoneId"`
	ScheduleNo            string  `json:"scheduleNo"`
	WindowLabel           string  `json:"windowLabel"`
	TargetPressureMPa     float64 `json:"targetPressureMPa"`
	WorstPointPressureMPa float64 `json:"worstPointPressureMPa"`
}

func (h *Handler) createSchedule(c *gin.Context) {
	var in scheduleInput
	if !bind(c, &in) {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	z, err := h.zone(c, db, in.ZoneID, in.PlantID)
	if err != nil {
		fail(c, err)
		return
	}
	row := PrvSchedule{PlantID: in.PlantID, ZoneID: in.ZoneID, ScheduleNo: in.ScheduleNo, WindowLabel: in.WindowLabel, TargetPressureMPa: in.TargetPressureMPa, WorstPointPressureMPa: in.WorstPointPressureMPa, Status: "草稿"}
	if err = normalizeSchedule(&row, z); err != nil {
		fail(c, err)
		return
	}
	if err = db.Create(&row).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) publishSchedule(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in struct {
		TargetPressureMPa     *float64 `json:"targetPressureMPa"`
		WorstPointPressureMPa *float64 `json:"worstPointPressureMPa"`
	}
	if err = c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
		fail(c, invalid("请求参数格式错误"))
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var row PrvSchedule
	err = db.Transaction(func(tx *gorm.DB) error {
		if e := loadOwned(c, tx, id, &row); e != nil {
			return e
		}
		if row.Status != "草稿" {
			return conflict()
		}
		if in.TargetPressureMPa != nil {
			row.TargetPressureMPa = *in.TargetPressureMPa
		}
		if in.WorstPointPressureMPa != nil {
			row.WorstPointPressureMPa = *in.WorstPointPressureMPa
		}
		z, e := h.zone(c, tx, row.ZoneID, row.PlantID)
		if e != nil {
			return e
		}
		if e = normalizeSchedule(&row, z); e != nil {
			return e
		}
		now := time.Now()
		row.Status, row.PublishedAt, row.PublishedBy = "已发布", &now, "用户"+strconv.FormatUint(uint64(mw.Get(c).UserID), 10)
		result := tx.Model(&PrvSchedule{}).Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, "草稿").Updates(map[string]any{"base_pressure_m_pa": row.BasePressureMPa, "base_leak_m3_d": row.BaseLeakM3D, "favad_n1": row.FavadN1, "target_pressure_m_pa": row.TargetPressureMPa, "worst_point_pressure_m_pa": row.WorstPointPressureMPa, "expected_saving_m3_d": row.ExpectedSavingM3D, "status": row.Status, "published_at": now, "published_by": row.PublishedBy})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return conflict()
		}
		return nil
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) createAlert(c *gin.Context) {
	var in MnfAlert
	if !bind(c, &in) {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	if _, err := h.zone(c, db, in.ZoneID, in.PlantID); err != nil {
		fail(c, err)
		return
	}
	if err := normalizeAlert(&in); err != nil {
		fail(c, err)
		return
	}
	in.ID, in.CreatedAt, in.UpdatedAt = 0, time.Time{}, time.Time{}
	if err := db.Create(&in).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, in)
}
func (h *Handler) archiveAlert(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in struct {
		Remark string `json:"remark"`
	}
	if !bind(c, &in) {
		return
	}
	if strings.TrimSpace(in.Remark) == "" {
		fail(c, invalid("误报归档须填写核实说明"))
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var row MnfAlert
	if err = loadOwned(c, db, id, &row); err != nil {
		fail(c, err)
		return
	}
	result := db.Model(&MnfAlert{}).Where("id = ? AND plant_id = ? AND status = ?", id, row.PlantID, "待处置").Updates(map[string]any{"status": "已误报归档", "remark": strings.TrimSpace(in.Remark)})
	if result.Error != nil {
		fail(c, result.Error)
		return
	}
	if result.RowsAffected != 1 {
		fail(c, conflict())
		return
	}
	row.Status, row.Remark = "已误报归档", strings.TrimSpace(in.Remark)
	resp.OK(c, row)
}

type repairInput struct {
	PlantID           uint     `json:"plantId"`
	AlertID           uint     `json:"alertId"`
	RepairNo          string   `json:"repairNo"`
	Location          string   `json:"location"`
	PipeDn            string   `json:"pipeDn"`
	Repairer          string   `json:"repairer"`
	BeforeLeakM3H     *float64 `json:"beforeLeakM3H"`
	BeforePressureMPa *float64 `json:"beforePressureMPa"`
}

func (h *Handler) createRepair(c *gin.Context) {
	var in repairInput
	if !bind(c, &in) {
		return
	}
	if c.Param("id") != "" {
		id, err := recordID(c)
		if err != nil {
			fail(c, err)
			return
		}
		in.AlertID = id
	}
	if in.PlantID != 0 {
		if err := allowed(c, in.PlantID); err != nil {
			fail(c, err)
			return
		}
	}
	in.RepairNo, in.Location, in.PipeDn, in.Repairer = strings.TrimSpace(in.RepairNo), strings.TrimSpace(in.Location), strings.TrimSpace(in.PipeDn), strings.TrimSpace(in.Repairer)
	if in.RepairNo == "" || in.Location == "" || in.PipeDn == "" || in.Repairer == "" {
		fail(c, invalid("请填写修复编号、漏点位置、管径和修复人员"))
		return
	}
	if in.BeforeLeakM3H == nil || !finite(*in.BeforeLeakM3H) || *in.BeforeLeakM3H <= 0 || in.BeforePressureMPa == nil || !finite(*in.BeforePressureMPa) || *in.BeforePressureMPa <= 0 {
		fail(c, invalid("修复前漏失流量和压力须填写且大于零"))
		return
	}
	var row LeakRepair
	err := h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var alert MnfAlert
		if e := loadOwned(c, tx, in.AlertID, &alert); e != nil {
			return e
		}
		if in.PlantID != 0 && in.PlantID != alert.PlantID {
			return requestError{403, "修复记录与告警必须归属同一厂站"}
		}
		if _, e := h.zone(c, tx, alert.ZoneID, alert.PlantID); e != nil {
			return e
		}
		result := tx.Model(&MnfAlert{}).Where("id = ? AND plant_id = ? AND status = ?", alert.ID, alert.PlantID, "待处置").Update("status", "已转修复")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return conflict()
		}
		row = LeakRepair{PlantID: alert.PlantID, ZoneID: alert.ZoneID, AlertID: alert.ID, RepairNo: in.RepairNo, Location: in.Location, PipeDn: in.PipeDn, Repairer: in.Repairer, BeforeLeakM3H: *in.BeforeLeakM3H, BeforePressureMPa: *in.BeforePressureMPa, Status: "修复中"}
		return tx.Create(&row).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
func (h *Handler) verify(c *gin.Context) {
	id, err := recordID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in verifyInput
	if !bind(c, &in) {
		return
	}
	db := h.DB.WithContext(c.Request.Context())
	var row LeakRepair
	if err = loadOwned(c, db, id, &row); err != nil {
		fail(c, err)
		return
	}
	if err = verifyRepair(db, &row, in); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

// Register 仅初始化表结构并挂载路由，不写入业务样例。
func Register(g *gin.RouterGroup, db *gorm.DB, _ ...bool) {
	h := &Handler{DB: db}
	schemaErr := EnsureSchema(db)
	g.Use(func(c *gin.Context) {
		if schemaErr != nil {
			resp.Fail(c, 500, "漏损领域初始化失败")
			return
		}
		c.Next()
	})
	g.GET("/pmz-zones", listRows[PmzZone](h))
	g.POST("/pmz-zones", h.createZone)
	g.GET("/prv-schedules", listRows[PrvSchedule](h))
	g.POST("/prv-schedules", h.createSchedule)
	g.PUT("/prv-schedules/:id/publish", h.publishSchedule)
	g.GET("/mnf-alerts", listRows[MnfAlert](h))
	g.POST("/mnf-alerts", h.createAlert)
	g.PUT("/mnf-alerts/:id/repair", h.createRepair)
	g.PUT("/mnf-alerts/:id/archive", h.archiveAlert)
	g.GET("/leak-repairs", listRows[LeakRepair](h))
	g.POST("/leak-repairs", h.createRepair)
	g.PUT("/leak-repairs/:id/verify", h.verify)
}
