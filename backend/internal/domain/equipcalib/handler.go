package equipcalib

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

// Handler 在线仪表比对校准 HTTP 处理器。
type Handler struct{ DB *gorm.DB }

// Register 注册在线仪表比对偏差锁数、标液效期核销与复测双签解锁接口。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/meters", h.meters)
	g.POST("/meters", h.createMeter)
	g.GET("/solutions", h.solutions)
	g.POST("/solutions", h.createSolution)
	g.PUT("/solutions/:id/consume", h.consumeSolution)
	g.GET("/compares", h.compares)
	g.POST("/compares", h.createCompare)
	g.GET("/unlocks", h.unlocks)
	g.POST("/unlocks", h.createUnlock)
	g.PUT("/unlocks/:id/approve", h.approveUnlock)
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
		strings.Contains(s, "error 1062") ||
		strings.Contains(s, "1062")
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
		code, msg = http.StatusConflict, "编号或批号已存在"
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

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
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
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any) {
	q, err := h.query(c, m)
	rows := make([]T, 0)
	if err == nil {
		err = q.Order("id DESC").Find(&rows).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]T, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) meters(c *gin.Context)    { listRows[OnlineMeter](h, c, &OnlineMeter{}) }
func (h *Handler) solutions(c *gin.Context) { listRows[CalibSolution](h, c, &CalibSolution{}) }
func (h *Handler) compares(c *gin.Context)  { listRows[CompareRecord](h, c, &CompareRecord{}) }
func (h *Handler) unlocks(c *gin.Context)   { listRows[MeterUnlock](h, c, &MeterUnlock{}) }

type createMeterInput struct {
	PlantID    uint       `json:"plantId"`
	MeterCode  string     `json:"meterCode"`
	MeterName  string     `json:"meterName"`
	ParamType  string     `json:"paramType"`
	MaxErrPct  float64    `json:"maxErrPct"`
	CalibDueAt *time.Time `json:"calibDueAt"`
}

func (h *Handler) createMeter(c *gin.Context) {
	var in createMeterInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := OnlineMeter{
		PlantID:    in.PlantID,
		MeterCode:  in.MeterCode,
		MeterName:  in.MeterName,
		ParamType:  in.ParamType,
		MaxErrPct:  in.MaxErrPct,
		CalibDueAt: in.CalibDueAt,
	}
	if err := CreateMeter(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createSolutionInput struct {
	PlantID      uint       `json:"plantId"`
	LotNo        string     `json:"lotNo"`
	SolutionName string     `json:"solutionName"`
	ParamType    string     `json:"paramType"`
	StockMl      float64    `json:"stockMl"`
	ExpiryAt     *time.Time `json:"expiryAt"`
}

func (h *Handler) createSolution(c *gin.Context) {
	var in createSolutionInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := CalibSolution{
		PlantID:      in.PlantID,
		LotNo:        in.LotNo,
		SolutionName: in.SolutionName,
		ParamType:    in.ParamType,
		StockMl:      in.StockMl,
		ExpiryAt:     in.ExpiryAt,
	}
	if err := CreateSolution(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type consumeSolutionInput struct {
	UseMl float64 `json:"useMl"`
}

func (h *Handler) consumeSolution(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in consumeSolutionInput
	if !bindJSON(c, &in) {
		return
	}
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if err = ConsumeSolution(h.DB.WithContext(c.Request.Context()), id, ids, in.UseMl); err != nil {
		fail(c, err)
		return
	}
	var row CalibSolution
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&CalibSolution{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createCompareInput struct {
	PlantID   uint    `json:"plantId"`
	MeterID   uint    `json:"meterId"`
	CompareNo string  `json:"compareNo"`
	OnlineVal float64 `json:"onlineVal"`
	LabVal    float64 `json:"labVal"`
}

func (h *Handler) createCompare(c *gin.Context) {
	var in createCompareInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前比对操作人"))
		return
	}
	now := time.Now()
	row := CompareRecord{
		PlantID:        in.PlantID,
		MeterID:        in.MeterID,
		CompareNo:      in.CompareNo,
		OnlineVal:      in.OnlineVal,
		LabVal:         in.LabVal,
		ComparedAt:     &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateCompare(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createUnlockInput struct {
	PlantID     uint   `json:"plantId"`
	MeterID     uint   `json:"meterId"`
	UnlockNo    string `json:"unlockNo"`
	RectifyNote string `json:"rectifyNote"`
}

func (h *Handler) createUnlock(c *gin.Context) {
	var in createUnlockInput
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前解锁申请人"))
		return
	}
	row := MeterUnlock{
		PlantID:         in.PlantID,
		MeterID:         in.MeterID,
		UnlockNo:        in.UnlockNo,
		RectifyNote:     in.RectifyNote,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateUnlock(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveUnlock(c *gin.Context) {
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
		fail(c, invalid("无法识别当前双签审批人"))
		return
	}
	if err = ApproveUnlock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row MeterUnlock
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&MeterUnlock{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
