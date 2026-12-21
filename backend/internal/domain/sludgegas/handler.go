package sludgegas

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

// Register 注册厌氧消化沼气与 CHP 热电领域接口。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/digesters", h.listDigesters)
	g.POST("/digesters", h.createDigester)
	g.GET("/gas-checks", h.listGasChecks)
	g.POST("/gas-checks", h.createGasCheck)
	g.GET("/chp-runs", h.listChpRuns)
	g.POST("/chp-runs", h.createChpRun)
	g.PUT("/chp-runs/:id/verify", h.verifyChpRun)
	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
}

// 专用输入 DTO：严禁接收客户端伪造的 ID/Status/Passed/CheckedAt/Reviewer/Approver/服务端时间戳。
type createDigesterReq struct {
	PlantID      uint    `json:"plantId"`
	DigesterCode string  `json:"digesterCode"`
	DigesterName string  `json:"digesterName"`
	MaxH2sPpm    float64 `json:"maxH2sPpm"`
	MinCh4Pct    float64 `json:"minCh4Pct"`
}

type createGasCheckReq struct {
	PlantID    uint    `json:"plantId"`
	DigesterID uint    `json:"digesterId"`
	CheckNo    string  `json:"checkNo"`
	H2sPpm     float64 `json:"h2sPpm"`
	Ch4Pct     float64 `json:"ch4Pct"`
}

type createChpRunReq struct {
	PlantID     uint    `json:"plantId"`
	DigesterID  uint    `json:"digesterId"`
	RunNo       string  `json:"runNo"`
	PeriodMonth string  `json:"periodMonth"`
	BiogasNm3   float64 `json:"biogasNm3"`
	PowerKwh    float64 `json:"powerKwh"`
	HeatGj      float64 `json:"heatGj"`
}

type createResumeReq struct {
	PlantID     uint   `json:"plantId"`
	DigesterID  uint   `json:"digesterId"`
	ResumeNo    string `json:"resumeNo"`
	RectifyNote string `json:"rectifyNote"`
}

func bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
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
		if err := h.DB.WithContext(c.Request.Context()).Model(&model.Plant{}).Order("id").Pluck("id", &ids).Error; err != nil {
			return nil
		}
		return ids
	}
	return sc.PlantIDs
}

func (h *Handler) authorized(c *gin.Context, plantID uint) bool {
	return plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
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

func (h *Handler) query(c *gin.Context, m any, withDigester, withPeriod bool) (*gorm.DB, error) {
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
	if withDigester {
		if raw := strings.TrimSpace(c.Query("digesterId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("消化池编号无效")
			}
			q = q.Where("digester_id = ?", uint(n))
		}
	}
	if withPeriod {
		if raw := strings.TrimSpace(c.Query("periodMonth")); raw != "" {
			if !validPeriodMonth(raw) {
				return nil, invalid("账期月份格式无效")
			}
			q = q.Where("period_month = ?", raw)
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, withDigester, withPeriod bool, out *[]T) {
	q, err := h.query(c, m, withDigester, withPeriod)
	if err == nil {
		err = q.Order("id DESC").Find(out).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listDigesters(c *gin.Context) {
	var rows []BiogasDigester
	listRows(h, c, &BiogasDigester{}, false, false, &rows)
}

func (h *Handler) listGasChecks(c *gin.Context) {
	var rows []GasQualityCheck
	listRows(h, c, &GasQualityCheck{}, true, false, &rows)
}

func (h *Handler) listChpRuns(c *gin.Context) {
	var rows []ChpRunLog
	listRows(h, c, &ChpRunLog{}, true, true, &rows)
}

func (h *Handler) listResumes(c *gin.Context) {
	var rows []GasResumeReq
	listRows(h, c, &GasResumeReq{}, true, false, &rows)
}

func (h *Handler) createDigester(c *gin.Context) {
	var in createDigesterReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := BiogasDigester{
		PlantID:      in.PlantID,
		DigesterCode: in.DigesterCode,
		DigesterName: in.DigesterName,
		MaxH2sPpm:    in.MaxH2sPpm,
		MinCh4Pct:    in.MinCh4Pct,
	}
	if err := CreateDigester(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createGasCheck(c *gin.Context) {
	var in createGasCheckReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前检测人"))
		return
	}
	now := time.Now()
	row := GasQualityCheck{
		PlantID:       in.PlantID,
		DigesterID:    in.DigesterID,
		CheckNo:       in.CheckNo,
		H2sPpm:        in.H2sPpm,
		Ch4Pct:        in.Ch4Pct,
		CheckedAt:     &now,
		Checker:       name,
		CheckerUserID: uid,
	}
	if err := CreateGasCheck(h.DB.WithContext(c.Request.Context()), &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createChpRun(c *gin.Context) {
	var in createChpRunReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前运行填报人"))
		return
	}
	row := ChpRunLog{
		PlantID:        in.PlantID,
		DigesterID:     in.DigesterID,
		RunNo:          in.RunNo,
		PeriodMonth:    in.PeriodMonth,
		BiogasNm3:      in.BiogasNm3,
		PowerKwh:       in.PowerKwh,
		HeatGj:         in.HeatGj,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateChpRun(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyChpRun(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前核销复核人"))
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if err = VerifyChpRun(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row ChpRunLog
	q, err := h.query(c, &ChpRunLog{}, false, false)
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createResume(c *gin.Context) {
	var in createResumeReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.authorized(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前整改申请人"))
		return
	}
	row := GasResumeReq{
		PlantID:         in.PlantID,
		DigesterID:      in.DigesterID,
		ResumeNo:        in.ResumeNo,
		RectifyNote:     in.RectifyNote,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateResumeReq(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if name == "" {
		fail(c, invalid("无法识别当前双签审批人"))
		return
	}
	ids := h.plantIDs(c)
	if len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if err = ApproveResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now()); err != nil {
		fail(c, err)
		return
	}
	var row GasResumeReq
	q, err := h.query(c, &GasResumeReq{}, false, false)
	if err == nil {
		err = q.First(&row, id).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
