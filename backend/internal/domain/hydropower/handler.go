package hydropower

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

// Register 注册生态水电与上网电费核销领域接口。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/units", h.listUnits)
	g.POST("/units", h.createUnit)
	g.GET("/eco-checks", h.listEcoChecks)
	g.POST("/eco-checks", h.createEcoCheck)
	g.GET("/generations", h.listGenerations)
	g.POST("/generations", h.createGeneration)
	g.PUT("/generations/:id/verify", h.verifyGeneration)
	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
}

// 专用输入 DTO：忽略客户端伪造的 ID/Status/Passed/SettleYuan/CheckedAt/Reviewer/Approver 等权威字段。
type createUnitReq struct {
	PlantID       uint    `json:"plantId"`
	UnitCode      string  `json:"unitCode"`
	UnitName      string  `json:"unitName"`
	RatedKw       float64 `json:"ratedKw"`
	MinEcoFlowM3s float64 `json:"minEcoFlowM3s"`
}

type createEcoCheckReq struct {
	PlantID       uint    `json:"plantId"`
	UnitID        uint    `json:"unitId"`
	CheckNo       string  `json:"checkNo"`
	ActualFlowM3s float64 `json:"actualFlowM3s"`
}

type createGenerationReq struct {
	PlantID     uint    `json:"plantId"`
	UnitID      uint    `json:"unitId"`
	PeriodMonth string  `json:"periodMonth"`
	BillNo      string  `json:"billNo"`
	GenKwh      float64 `json:"genKwh"`
	TariffYuan  float64 `json:"tariffYuan"`
}

type createResumeReq struct {
	PlantID     uint   `json:"plantId"`
	UnitID      uint   `json:"unitId"`
	ResumeNo    string `json:"resumeNo"`
	RectifyNote string `json:"rectifyNote"`
}

func bizScope(c *gin.Context) *mw.Scope {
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
		code, msg = http.StatusConflict, "数据已存在，请勿重复提交"
	}
	resp.Fail(c, code, msg)
}

func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		var re requestError
		if errors.As(err, &re) {
			fail(c, re)
			return false
		}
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

func (h *Handler) query(c *gin.Context, m any, allowUnit, allowMonth bool) (*gorm.DB, error) {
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
	if allowUnit {
		if raw := strings.TrimSpace(c.Query("unitId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("机组编号无效")
			}
			q = q.Where("unit_id = ?", uint(n))
		}
	}
	if allowMonth {
		if pm := strings.TrimSpace(c.Query("periodMonth")); pm != "" {
			if !validPeriodMonth(pm) {
				return nil, invalid("结算月份格式无效，应为 YYYY-MM")
			}
			q = q.Where("period_month = ?", pm)
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, allowUnit, allowMonth bool) {
	q, err := h.query(c, m, allowUnit, allowMonth)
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

func (h *Handler) listUnits(c *gin.Context) {
	listRows[HydroUnit](h, c, &HydroUnit{}, false, false)
}

func (h *Handler) listEcoChecks(c *gin.Context) {
	listRows[EcoFlowCheck](h, c, &EcoFlowCheck{}, true, false)
}

func (h *Handler) listGenerations(c *gin.Context) {
	listRows[PowerGenBill](h, c, &PowerGenBill{}, true, true)
}

func (h *Handler) listResumes(c *gin.Context) {
	listRows[UnitResumeReq](h, c, &UnitResumeReq{}, true, false)
}

func (h *Handler) createUnit(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createUnitReq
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
	row := HydroUnit{
		PlantID:       in.PlantID,
		UnitCode:      in.UnitCode,
		UnitName:      in.UnitName,
		RatedKw:       in.RatedKw,
		MinEcoFlowM3s: in.MinEcoFlowM3s,
	}
	if err := CreateUnit(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createEcoCheck(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createEcoCheckReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前检测人"))
		return
	}
	now := time.Now().UTC()
	row := EcoFlowCheck{
		PlantID:       in.PlantID,
		UnitID:        in.UnitID,
		CheckNo:       in.CheckNo,
		ActualFlowM3s: in.ActualFlowM3s,
		CheckedAt:     &now,
		Checker:       name,
		CheckerUserID: uid,
	}
	if err := CreateEcoCheck(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createGeneration(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createGenerationReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前结算经办人"))
		return
	}
	row := PowerGenBill{
		PlantID:        in.PlantID,
		UnitID:         in.UnitID,
		PeriodMonth:    in.PeriodMonth,
		BillNo:         in.BillNo,
		GenKwh:         in.GenKwh,
		TariffYuan:     in.TariffYuan,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateGeneration(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyGeneration(c *gin.Context) {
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
		fail(c, invalid("无法识别当前核销复核人"))
		return
	}
	if err = VerifyGeneration(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row PowerGenBill
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&PowerGenBill{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createResume(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createResumeReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前复机申请人"))
		return
	}
	row := UnitResumeReq{
		PlantID:         in.PlantID,
		UnitID:          in.UnitID,
		ResumeNo:        in.ResumeNo,
		RectifyNote:     in.RectifyNote,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateResume(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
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
		fail(c, invalid("无法识别当前复机审批人"))
		return
	}
	if err = ApproveResume(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row UnitResumeReq
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&UnitResumeReq{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
