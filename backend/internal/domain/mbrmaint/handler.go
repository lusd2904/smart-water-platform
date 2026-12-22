package mbrmaint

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

// Handler 污水厂 MBR/UF 膜组 TMP 超限锁列、离线 CIP 通量恢复核验与复运/报废双签 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t86-mbr-maint 领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/trains", h.listTrains)
	g.POST("/trains", h.createTrain)
	g.GET("/logs", h.listLogs)
	g.POST("/logs", h.createLog)
	g.GET("/cips", h.listCips)
	g.POST("/cips", h.createCip)
	g.PUT("/cips/:id/verify", h.verifyCip)
	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
	g.PUT("/resumes/:id/reject", h.rejectResume)
}

// 专用输入 DTO：彻底阻断客户端伪造 ID/Status/Abnormal/RecoveryPct/Passed/LastLock*/Creator/Verifier/Approver/服务端时间戳。
type createTrainReq struct {
	PlantID            uint       `json:"plantId"`
	TrainCode          string     `json:"trainCode"`
	TrainName          string     `json:"trainName"`
	MembraneType       string     `json:"membraneType"`
	DesignFluxLmh      float64    `json:"designFluxLmh"`
	MaxTmpKpa          float64    `json:"maxTmpKpa"`
	MinFluxRecoveryPct *float64   `json:"minFluxRecoveryPct"`
	InstallAt          *time.Time `json:"installAt"`
}

type createLogReq struct {
	PlantID         uint       `json:"plantId"`
	TrainID         uint       `json:"trainId"`
	LogNo           string     `json:"logNo"`
	TmpKpa          float64    `json:"tmpKpa"`
	FluxLmh         float64    `json:"fluxLmh"`
	PermeateTurbNtu *float64   `json:"permeateTurbNtu"`
	LoggedAt        *time.Time `json:"loggedAt"`
	Remark          string     `json:"remark"`
}

type createCipReq struct {
	PlantID     uint       `json:"plantId"`
	TrainID     uint       `json:"trainId"`
	CipNo       string     `json:"cipNo"`
	ChemFormula string     `json:"chemFormula"`
	PreFluxLmh  *float64   `json:"preFluxLmh"`
	PostFluxLmh float64    `json:"postFluxLmh"`
	CleanedAt   *time.Time `json:"cleanedAt"`
}

type verifyCipReq struct {
	VerifyNote string `json:"verifyNote"`
}

type createResumeReq struct {
	PlantID      uint   `json:"plantId"`
	TrainID      uint   `json:"trainId"`
	ReqNo        string `json:"reqNo"`
	DecisionType string `json:"decisionType"`
	Reason       string `json:"reason"`
}

type decideResumeReq struct {
	ApproveNote string `json:"approveNote"`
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

func (h *Handler) allowed(c *gin.Context, plantID uint) bool {
	return bizScope(c) != nil && plantID > 0 && httputil.ContainsPlant(h.plantIDs(c), plantID)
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
	switch {
	case errors.As(err, &re):
		code, msg = re.code, re.message
	case errors.Is(err, gorm.ErrRecordNotFound):
		code, msg = http.StatusNotFound, "记录不存在"
	case isUniqueConstraintErr(err):
		code, msg = http.StatusConflict, "数据编号已存在，请勿重复提交"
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

func bindOptionalJSON(c *gin.Context, dst any) bool {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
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

func parseUintQuery(c *gin.Context, key, errMsg string) (uint, bool, error) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, false, nil
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 {
		return 0, false, invalid(errMsg)
	}
	return uint(n), true, nil
}

// query 构建带厂站隔离的读查询：
// 缺失 scope 返回 403；非 admin 空范围不传 plantId 时由 ApplyPlantScope 返回空集，显式传越权 plantId 返回 403。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	if bizScope(c) == nil {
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

func (h *Handler) listTrains(c *gin.Context) {
	q, err := h.query(c, &MbrTrain{})
	if err != nil {
		fail(c, err)
		return
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if mt := strings.TrimSpace(c.Query("membraneType")); mt != "" {
		q = q.Where("membrane_type = ?", mt)
	}
	rows := make([]MbrTrain, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]MbrTrain, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createTrain(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createTrainReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档操作人"))
		return
	}
	minRec := defaultMinFluxRecoveryPct
	if in.MinFluxRecoveryPct != nil {
		v := *in.MinFluxRecoveryPct
		if !finite(v) {
			fail(c, invalid("CIP 最低通量恢复率必须为有效数字"))
			return
		}
		v = httputil.Round2(v)
		if v <= 0 || v > 100 {
			fail(c, invalid("CIP 最低通量恢复率舍入后须位于 (0, 100]% 范围内"))
			return
		}
		minRec = v
	}
	row := MbrTrain{
		PlantID:            in.PlantID,
		TrainCode:          in.TrainCode,
		TrainName:          in.TrainName,
		MembraneType:       in.MembraneType,
		DesignFluxLmh:      in.DesignFluxLmh,
		MaxTmpKpa:          in.MaxTmpKpa,
		MinFluxRecoveryPct: minRec,
		InstallAt:          in.InstallAt,
		Creator:            name,
		CreatorUserID:      uid,
	}
	if err := CreateTrain(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listLogs(c *gin.Context) {
	q, err := h.query(c, &TmpFluxLog{})
	if err != nil {
		fail(c, err)
		return
	}
	if tid, ok, err := parseUintQuery(c, "trainId", "膜列编号无效"); err != nil {
		fail(c, err)
		return
	} else if ok {
		q = q.Where("train_id = ?", tid)
	}
	if raw := strings.TrimSpace(c.Query("abnormal")); raw != "" {
		switch strings.ToLower(raw) {
		case "true", "1":
			q = q.Where("abnormal = ?", true)
		case "false", "0":
			q = q.Where("abnormal = ?", false)
		default:
			fail(c, invalid("异常标记筛选参数无效"))
			return
		}
	}
	rows := make([]TmpFluxLog, 0)
	if err := q.Order("logged_at DESC, id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]TmpFluxLog, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createLog(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createLogReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if in.PermeateTurbNtu == nil {
		fail(c, invalid("产水浊度不能为空"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前监测录入操作人"))
		return
	}
	row := TmpFluxLog{
		PlantID:         in.PlantID,
		TrainID:         in.TrainID,
		LogNo:           in.LogNo,
		TmpKpa:          in.TmpKpa,
		FluxLmh:         in.FluxLmh,
		PermeateTurbNtu: *in.PermeateTurbNtu,
		LoggedAt:        in.LoggedAt,
		Operator:        name,
		OperatorUserID:  uid,
		Remark:          in.Remark,
	}
	if err := CreateTmpFluxLog(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listCips(c *gin.Context) {
	q, err := h.query(c, &MbrCipOrder{})
	if err != nil {
		fail(c, err)
		return
	}
	if tid, ok, err := parseUintQuery(c, "trainId", "膜列编号无效"); err != nil {
		fail(c, err)
		return
	} else if ok {
		q = q.Where("train_id = ?", tid)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if cf := strings.TrimSpace(c.Query("chemFormula")); cf != "" {
		q = q.Where("chem_formula = ?", cf)
	}
	rows := make([]MbrCipOrder, 0)
	if err := q.Order("cleaned_at DESC, id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]MbrCipOrder, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createCip(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createCipReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	if in.PreFluxLmh == nil {
		fail(c, invalid("清洗前通量不能为空"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前 CIP 清洗登记人"))
		return
	}
	row := MbrCipOrder{
		PlantID:       in.PlantID,
		TrainID:       in.TrainID,
		CipNo:         in.CipNo,
		ChemFormula:   in.ChemFormula,
		PreFluxLmh:    *in.PreFluxLmh,
		PostFluxLmh:   in.PostFluxLmh,
		CleanedAt:     in.CleanedAt,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateCipOrder(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) verifyCip(c *gin.Context) {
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
		fail(c, invalid("无法识别当前 CIP 核验人"))
		return
	}
	var in verifyCipReq
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := VerifyCipOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.VerifyNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listResumes(c *gin.Context) {
	q, err := h.query(c, &MbrResumeReq{})
	if err != nil {
		fail(c, err)
		return
	}
	if tid, ok, err := parseUintQuery(c, "trainId", "膜列编号无效"); err != nil {
		fail(c, err)
		return
	} else if ok {
		q = q.Where("train_id = ?", tid)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if dt := strings.TrimSpace(c.Query("decisionType")); dt != "" {
		q = q.Where("decision_type = ?", dt)
	}
	rows := make([]MbrResumeReq, 0)
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	if rows == nil {
		rows = make([]MbrResumeReq, 0)
	}
	resp.OK(c, gin.H{"list": rows})
}

func (h *Handler) createResume(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createResumeReq
	if !bindJSON(c, &in) {
		return
	}
	if !h.allowed(c, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前申请提交人"))
		return
	}
	row := MbrResumeReq{
		PlantID:       in.PlantID,
		TrainID:       in.TrainID,
		ReqNo:         in.ReqNo,
		DecisionType:  in.DecisionType,
		Reason:        in.Reason,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateResumeReq(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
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
	var in decideResumeReq
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ApproveResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ApproveNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectResume(c *gin.Context) {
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
		fail(c, invalid("无法识别当前审批驳回人"))
		return
	}
	var in decideResumeReq
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ApproveNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
