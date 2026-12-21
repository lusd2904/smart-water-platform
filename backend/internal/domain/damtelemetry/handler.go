package damtelemetry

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

// Handler 提供水库大坝安全监测测点、读数、红警销警与季度归档 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 T79-04 水库大坝安全监测领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/sensors", h.listSensors)
	g.POST("/sensors", h.createSensor)
	g.GET("/readings", h.listReadings)
	g.POST("/readings", h.createReading)
	g.GET("/alarms", h.listAlarms)
	g.PUT("/alarms/:id/close", h.closeAlarm)
	g.GET("/archives", h.listArchives)
	g.POST("/archives", h.createArchive)
	g.PUT("/archives/:id/lock", h.lockArchive)
}

// 专用输入 DTO：忽略客户端伪造的 ID/Status/Passed/MeasuredAt/Reviewer/Approver 等服务端受控字段。
type createSensorReq struct {
	PlantID       uint    `json:"plantId"`
	SensorCode    string  `json:"sensorCode"`
	SensorName    string  `json:"sensorName"`
	MetricType    string  `json:"metricType"`
	WarnThreshold float64 `json:"warnThreshold"`
	RedThreshold  float64 `json:"redThreshold"`
}

type createReadingReq struct {
	PlantID       uint    `json:"plantId"`
	SensorID      uint    `json:"sensorId"`
	ReadingNo     string  `json:"readingNo"`
	Value         float64 `json:"value"`
	IsManualCheck bool    `json:"isManualCheck"`
}

type closeAlarmReq struct {
	CloseNote string `json:"closeNote"`
}

type createArchiveReq struct {
	PlantID   uint   `json:"plantId"`
	Quarter   string `json:"quarter"`
	ArchiveNo string `json:"archiveNo"`
}

func bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) ([]uint, bool) {
	sc := bizScope(c)
	if sc == nil {
		return nil, false
	}
	if strings.EqualFold(strings.TrimSpace(sc.Role), "admin") && sc.PlantIDs == nil {
		if h.DB == nil || !h.DB.Migrator().HasTable("plants") {
			return []uint{}, true
		}
		var ids []uint
		if err := h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error; err != nil {
			return []uint{}, true
		}
		return ids, true
	}
	if len(sc.PlantIDs) == 0 {
		return []uint{}, true
	}
	return sc.PlantIDs, true
}

func (h *Handler) authorized(c *gin.Context, plantID uint) bool {
	ids, ok := h.plantIDs(c)
	return ok && plantID > 0 && len(ids) > 0 && httputil.ContainsPlant(ids, plantID)
}

func (h *Handler) actor(c *gin.Context) (uint, string) {
	sc := bizScope(c)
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
		code, msg = http.StatusConflict, "编码、单号或季度归档已存在，请勿重复提交"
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
	n, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h *Handler) scopedQuery(c *gin.Context, m any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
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

func listRows[T any](h *Handler, c *gin.Context, m any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedQuery(c, m)
	if err == nil && extra != nil {
		q, err = extra(q)
	}
	rows := make([]T, 0)
	if err == nil {
		err = q.Order("id DESC").Find(&rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": rows})
}

func filterBySensorID(c *gin.Context) func(*gorm.DB) (*gorm.DB, error) {
	return func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("sensorId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("测点编号无效")
			}
			q = q.Where("sensor_id = ?", uint(n))
		}
		return q, nil
	}
}

func (h *Handler) listSensors(c *gin.Context) {
	listRows[DamSensor](h, c, &DamSensor{}, nil)
}

func (h *Handler) listReadings(c *gin.Context) {
	listRows[SensorReading](h, c, &SensorReading{}, filterBySensorID(c))
}

func (h *Handler) listAlarms(c *gin.Context) {
	listRows[DamAlarm](h, c, &DamAlarm{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterBySensorID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) listArchives(c *gin.Context) {
	listRows[QuarterArchive](h, c, &QuarterArchive{}, nil)
}

func (h *Handler) createSensor(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createSensorReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前操作人"))
		return
	}
	row := DamSensor{
		PlantID:       in.PlantID,
		SensorCode:    in.SensorCode,
		SensorName:    in.SensorName,
		MetricType:    in.MetricType,
		WarnThreshold: in.WarnThreshold,
		RedThreshold:  in.RedThreshold,
	}
	if err := CreateSensor(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createReading(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createReadingReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前监测读数操作人"))
		return
	}
	now := time.Now().UTC()
	row := SensorReading{
		PlantID:        in.PlantID,
		SensorID:       in.SensorID,
		ReadingNo:      in.ReadingNo,
		Value:          in.Value,
		IsManualCheck:  in.IsManualCheck,
		MeasuredAt:     &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if _, err := CreateReading(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeAlarm(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in closeAlarmReq
	if c.Request.Body != nil {
		if bindErr := c.ShouldBindJSON(&in); bindErr != nil && !errors.Is(bindErr, io.EOF) {
			fail(c, invalid("请求参数格式错误"))
			return
		}
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前销警复核人"))
		return
	}
	updated, err := CloseAlarm(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.CloseNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) createArchive(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createArchiveReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前归档发起人"))
		return
	}
	row := QuarterArchive{
		PlantID:       in.PlantID,
		Quarter:       in.Quarter,
		ArchiveNo:     in.ArchiveNo,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateArchive(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) lockArchive(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前归档审批人"))
		return
	}
	updated, err := LockArchive(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}
