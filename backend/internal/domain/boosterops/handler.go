package boosterops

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

type Handler struct {
	DB *gorm.DB
}

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&BoosterRoom{}, &BoosterEnergyLog{}, &BackflowTest{}, &FreqSavePlan{})
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/rooms", h.rooms)
	g.POST("/rooms", h.createRoom)
	g.GET("/energy-logs", h.energyLogs)
	g.POST("/energy-logs", h.createEnergyLog)
	g.PUT("/energy-logs/:id/review", h.reviewEnergyLog)
	g.GET("/backflow-tests", h.backflowTests)
	g.POST("/backflow-tests", h.createBackflowTest)
	g.PUT("/backflow-tests/:id/unlock", h.unlockBackflowTest)
	g.GET("/freq-plans", h.freqPlans)
	g.POST("/freq-plans", h.createFreqPlan)
	g.PUT("/freq-plans/:id/approve", h.approveFreqPlan)
}

type createRoomInput struct {
	PlantID           uint       `json:"plantId"`
	RoomCode          string     `json:"roomCode"`
	RoomName          string     `json:"roomName"`
	BoostMode         string     `json:"boostMode"`
	BenchmarkKwh      float64    `json:"benchmarkKwh"`
	DesignPressureMpa float64    `json:"designPressureMpa"`
	BackflowDueAt     *time.Time `json:"backflowDueAt"`
}

type createEnergyLogInput struct {
	PlantID  uint    `json:"plantId"`
	RoomID   uint    `json:"roomId"`
	LogNo    string  `json:"logNo"`
	SupplyM3 float64 `json:"supplyM3"`
	PowerKwh float64 `json:"powerKwh"`
	LiftMpa  float64 `json:"liftMpa"`
}

type reviewEnergyLogInput struct {
	ReviewNote string `json:"reviewNote"`
}

type createBackflowTestInput struct {
	PlantID          uint    `json:"plantId"`
	RoomID           uint    `json:"roomId"`
	TestNo           string  `json:"testNo"`
	CheckPressureMpa float64 `json:"checkPressureMpa"`
	Passed           bool    `json:"passed"`
}

type createFreqPlanInput struct {
	PlantID           uint    `json:"plantId"`
	RoomID            uint    `json:"roomId"`
	PlanNo            string  `json:"planNo"`
	PeakStart         string  `json:"peakStart"`
	PeakEnd           string  `json:"peakEnd"`
	TargetPressureMpa float64 `json:"targetPressureMpa"`
	ExpectedSavePct   float64 `json:"expectedSavePct"`
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	v, ok := c.Get("sw.scope")
	if !ok || v == nil {
		return nil
	}
	sc, _ := v.(*mw.Scope)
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

func (h *Handler) allowed(c *gin.Context, plantID uint) bool {
	return plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
}

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isUniqueConstraintErr(err) {
		code, msg = http.StatusConflict, "数据编号已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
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

func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), h.bizScope(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func (h *Handler) scopedQuery(c *gin.Context, m any) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if len(ids) == 0 {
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

func (h *Handler) list(c *gin.Context, m, out any) {
	q, err := h.scopedQuery(c, m)
	if err == nil {
		err = q.Order("id DESC").Find(out).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) rooms(c *gin.Context) {
	rows := make([]BoosterRoom, 0)
	h.list(c, &BoosterRoom{}, &rows)
}

func (h *Handler) energyLogs(c *gin.Context) {
	rows := make([]BoosterEnergyLog, 0)
	h.list(c, &BoosterEnergyLog{}, &rows)
}

func (h *Handler) backflowTests(c *gin.Context) {
	rows := make([]BackflowTest, 0)
	h.list(c, &BackflowTest{}, &rows)
}

func (h *Handler) freqPlans(c *gin.Context) {
	rows := make([]FreqSavePlan, 0)
	h.list(c, &FreqSavePlan{}, &rows)
}

func (h *Handler) createRoom(c *gin.Context) {
	var in createRoomInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := BoosterRoom{
		PlantID:           in.PlantID,
		RoomCode:          in.RoomCode,
		RoomName:          in.RoomName,
		BoostMode:         in.BoostMode,
		BenchmarkKwh:      in.BenchmarkKwh,
		DesignPressureMpa: in.DesignPressureMpa,
		BackflowDueAt:     in.BackflowDueAt,
	}
	if err := CreateRoom(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createEnergyLog(c *gin.Context) {
	var in createEnergyLogInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前记录人"))
		return
	}
	now := time.Now()
	row := BoosterEnergyLog{
		PlantID:        in.PlantID,
		RoomID:         in.RoomID,
		LogNo:          in.LogNo,
		SupplyM3:       in.SupplyM3,
		PowerKwh:       in.PowerKwh,
		LiftMpa:        in.LiftMpa,
		RecordedAt:     &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateEnergyLog(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) reviewEnergyLog(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in reviewEnergyLogInput
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if err = ReviewEnergyLog(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row BoosterEnergyLog
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&BoosterEnergyLog{}), "plant_id", ids).First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createBackflowTest(c *gin.Context) {
	var in createBackflowTestInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前检测人"))
		return
	}
	now := time.Now()
	row := BackflowTest{
		PlantID:          in.PlantID,
		RoomID:           in.RoomID,
		TestNo:           in.TestNo,
		CheckPressureMpa: in.CheckPressureMpa,
		Passed:           in.Passed,
		TestedAt:         &now,
		Inspector:        name,
		InspectorUserID:  uid,
	}
	if err := CreateBackflowTest(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) unlockBackflowTest(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if err = UnlockBackflowTest(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row BackflowTest
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&BackflowTest{}), "plant_id", ids).First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createFreqPlan(c *gin.Context) {
	var in createFreqPlanInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前提议人"))
		return
	}
	row := FreqSavePlan{
		PlantID:           in.PlantID,
		RoomID:            in.RoomID,
		PlanNo:            in.PlanNo,
		PeakStart:         in.PeakStart,
		PeakEnd:           in.PeakEnd,
		TargetPressureMpa: in.TargetPressureMpa,
		ExpectedSavePct:   in.ExpectedSavePct,
		Proposer:          name,
		ProposerUserID:    uid,
	}
	if err := CreateFreqPlan(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveFreqPlan(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前批准人"))
		return
	}
	if err = ApproveFreqPlan(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row FreqSavePlan
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&FreqSavePlan{}), "plant_id", ids).First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
