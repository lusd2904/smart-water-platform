package ruralmeter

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

type createVillageInput struct {
	PlantID        uint   `json:"plantId"`
	VillageCode    string `json:"villageCode"`
	TownName       string `json:"townName"`
	VillageName    string `json:"villageName"`
	MasterMeterNo  string `json:"masterMeterNo"`
	HouseholdCount int    `json:"householdCount"`
}

type createNrwLogInput struct {
	PlantID     uint    `json:"plantId"`
	VillageID   uint    `json:"villageId"`
	LogNo       string  `json:"logNo"`
	PeriodMonth string  `json:"periodMonth"`
	SupplyM3    float64 `json:"supplyM3"`
	BilledM3    float64 `json:"billedM3"`
}

type reviewNrwLogInput struct {
	ReviewNote string `json:"reviewNote"`
}

type createReliefInput struct {
	PlantID       uint    `json:"plantId"`
	ReliefNo      string  `json:"reliefNo"`
	HouseholdNo   string  `json:"householdNo"`
	HouseholdName string  `json:"householdName"`
	PeriodMonth   string  `json:"periodMonth"`
	ReliefType    string  `json:"reliefType"`
	AmountYuan    float64 `json:"amountYuan"`
}

type createPowerSubInput struct {
	PlantID       uint    `json:"plantId"`
	SubNo         string  `json:"subNo"`
	PeriodMonth   string  `json:"periodMonth"`
	PowerKwh      float64 `json:"powerKwh"`
	NormalFeeYuan float64 `json:"normalFeeYuan"`
	SubsidyYuan   float64 `json:"subsidyYuan"`
}

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&VillageMeter{}, &VillageNrwLog{}, &HardshipRelief{}, &PowerSubsidy{})
}

func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/villages", h.villages)
	g.POST("/villages", h.createVillage)
	g.GET("/nrw-logs", h.nrwLogs)
	g.POST("/nrw-logs", h.createNrwLog)
	g.PUT("/nrw-logs/:id/review", h.reviewNrwLog)
	g.GET("/reliefs", h.reliefs)
	g.POST("/reliefs", h.createRelief)
	g.PUT("/reliefs/:id/verify", h.verifyRelief)
	g.GET("/power-subs", h.powerSubs)
	g.POST("/power-subs", h.createPowerSub)
	g.PUT("/power-subs/:id/approve", h.approvePowerSub)
}

func bizScope(c *gin.Context) (sc *mw.Scope) {
	if c == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			sc = nil
		}
	}()
	return mw.Get(c)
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

func fail(c *gin.Context, err error) {
	code, msg := http.StatusInternalServerError, "数据库操作失败"
	var re requestError
	if errors.As(err, &re) {
		code, msg = re.code, re.message
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		code, msg = http.StatusNotFound, "记录不存在"
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "数据已存在，请勿重复提交"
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

func (h *Handler) actor(c *gin.Context) (uint, string) {
	a := httputil.ResolveActor(h.DB.WithContext(c.Request.Context()), bizScope(c))
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Username)
	}
	return a.UserID, name
}

func (h *Handler) query(c *gin.Context, m any, allowMonth bool) (*gorm.DB, error) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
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
	if allowMonth {
		if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
			if !validPeriodMonth(pm) {
				return nil, invalid("核算月份格式无效，应为 YYYY-MM")
			}
			q = q.Where("period_month = ?", pm)
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, allowMonth bool) {
	q, err := h.query(c, m, allowMonth)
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

func (h *Handler) villages(c *gin.Context) {
	listRows[VillageMeter](h, c, &VillageMeter{}, false)
}

func (h *Handler) nrwLogs(c *gin.Context) {
	listRows[VillageNrwLog](h, c, &VillageNrwLog{}, true)
}

func (h *Handler) reliefs(c *gin.Context) {
	listRows[HardshipRelief](h, c, &HardshipRelief{}, true)
}

func (h *Handler) powerSubs(c *gin.Context) {
	listRows[PowerSubsidy](h, c, &PowerSubsidy{}, true)
}

func (h *Handler) createVillage(c *gin.Context) {
	var in createVillageInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := VillageMeter{
		PlantID:        in.PlantID,
		VillageCode:    in.VillageCode,
		TownName:       in.TownName,
		VillageName:    in.VillageName,
		MasterMeterNo:  in.MasterMeterNo,
		HouseholdCount: in.HouseholdCount,
	}
	if err := createVillage(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createNrwLog(c *gin.Context) {
	var in createNrwLogInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核算填报人"))
		return
	}
	now := time.Now()
	row := VillageNrwLog{
		PlantID:        in.PlantID,
		VillageID:      in.VillageID,
		LogNo:          in.LogNo,
		PeriodMonth:    in.PeriodMonth,
		SupplyM3:       in.SupplyM3,
		BilledM3:       in.BilledM3,
		RecordedAt:     &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := createNrwLog(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) reviewNrwLog(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in reviewNrwLogInput
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前复核人"))
		return
	}
	if err = reviewNrwLog(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row VillageNrwLog
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&VillageNrwLog{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createRelief(c *gin.Context) {
	var in createReliefInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前申请人"))
		return
	}
	row := HardshipRelief{
		PlantID:         in.PlantID,
		ReliefNo:        in.ReliefNo,
		HouseholdNo:     in.HouseholdNo,
		HouseholdName:   in.HouseholdName,
		PeriodMonth:     in.PeriodMonth,
		ReliefType:      in.ReliefType,
		AmountYuan:      in.AmountYuan,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := createRelief(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyRelief(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核销复核人"))
		return
	}
	if err = verifyRelief(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row HardshipRelief
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&HardshipRelief{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createPowerSub(c *gin.Context) {
	var in createPowerSubInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前申报人"))
		return
	}
	row := PowerSubsidy{
		PlantID:       in.PlantID,
		SubNo:         in.SubNo,
		PeriodMonth:   in.PeriodMonth,
		PowerKwh:      in.PowerKwh,
		NormalFeeYuan: in.NormalFeeYuan,
		SubsidyYuan:   in.SubsidyYuan,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := createPowerSubsidy(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approvePowerSub(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前审批拨付人"))
		return
	}
	if err = approvePowerSubsidy(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row PowerSubsidy
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&PowerSubsidy{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
