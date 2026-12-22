package ruralsource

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

// Handler 提供农村集中供水水源地巡查、停取切备与复检恢复取水双签 HTTP 处理器。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t85-rural-source 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/sources", h.listSources)
	g.POST("/sources", h.createSource)
	g.GET("/patrols", h.listPatrols)
	g.POST("/patrols", h.createPatrol)
	g.GET("/switches", h.listSwitches)
	g.POST("/switches", h.createSwitch)
	g.PUT("/switches/:id/approve", h.approveSwitch)
	g.PUT("/switches/:id/reject", h.rejectSwitch)
	g.PUT("/switches/:id/finish", h.finishSwitch)
	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
	g.PUT("/resumes/:id/reject", h.rejectResume)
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

func bindOptionalJSON(c *gin.Context, dst any) bool {
	if c == nil || c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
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

// query 构建带厂站隔离的读查询（仅供 GET 列表接口使用，严禁在 PUT 写后回读中调用）。
func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	if h.bizScope(c) == nil {
		return nil, denied("无权访问该厂站数据")
	}
	ids := h.plantIDs(c)
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(m), "plant_id", ids)
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("厂站编号无效")
		}
		if !httputil.ContainsPlant(ids, uint(n)) {
			return nil, denied("无权访问该厂站数据")
		}
		q = q.Where("plant_id = ?", uint(n))
	}
	return q, nil
}

func listRecords[T any](h *Handler, c *gin.Context, m any, allowSourceFilter bool, allowStatusFilter bool) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if allowSourceFilter {
		if raw := strings.TrimSpace(c.Query("sourceId")); raw != "" {
			n, parseErr := strconv.ParseUint(raw, 10, 32)
			if parseErr != nil || n == 0 {
				fail(c, invalid("水源地编号无效"))
				return
			}
			q = q.Where("source_id = ?", uint(n))
		}
	}
	if allowStatusFilter {
		if status := strings.TrimSpace(c.Query("status")); status != "" {
			q = q.Where("status = ?", status)
		}
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listSources(c *gin.Context) {
	q, err := h.query(c, &RuralSource{})
	if err != nil {
		fail(c, err)
		return
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if sourceType := strings.TrimSpace(c.Query("sourceType")); sourceType != "" {
		q = q.Where("source_type = ?", sourceType)
	}
	out := make([]RuralSource, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listPatrols(c *gin.Context) {
	listRecords[SourcePatrol](h, c, &SourcePatrol{}, true, false)
}

func (h *Handler) listSwitches(c *gin.Context) {
	listRecords[BackupSwitchOrder](h, c, &BackupSwitchOrder{}, true, true)
}

func (h *Handler) listResumes(c *gin.Context) {
	listRecords[SourceResumeReq](h, c, &SourceResumeReq{}, true, true)
}

type createSourceInput struct {
	PlantID          uint    `json:"plantId"`
	SourceCode       string  `json:"sourceCode"`
	SourceName       string  `json:"sourceName"`
	SourceType       string  `json:"sourceType"`
	DesignM3Day      float64 `json:"designM3Day"`
	BackupSourceName string  `json:"backupSourceName"`
}

func (h *Handler) createSource(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createSourceInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档人员身份"))
		return
	}
	row := RuralSource{
		PlantID:          in.PlantID,
		SourceCode:       in.SourceCode,
		SourceName:       in.SourceName,
		SourceType:       in.SourceType,
		DesignM3Day:      in.DesignM3Day,
		BackupSourceName: in.BackupSourceName,
		Creator:          name,
		CreatorUserID:    uid,
	}
	if err := CreateSource(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createPatrolInput struct {
	PlantID      uint       `json:"plantId"`
	SourceID     uint       `json:"sourceId"`
	PatrolNo     string     `json:"patrolNo"`
	FenceIntact  bool       `json:"fenceIntact"`
	TurbidityNtu *float64   `json:"turbidityNtu"`
	Nh3nMgL      *float64   `json:"nh3nMgL"`
	Remark       string     `json:"remark"`
	PatrolledAt  *time.Time `json:"patrolledAt"`
}

func (h *Handler) createPatrol(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createPatrolInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前巡查人员身份"))
		return
	}
	if in.TurbidityNtu == nil {
		fail(c, invalid("原水浊度不能为空"))
		return
	}
	if in.Nh3nMgL == nil {
		fail(c, invalid("原水氨氮浓度不能为空"))
		return
	}
	now := time.Now().UTC()
	row := SourcePatrol{
		PlantID:         in.PlantID,
		SourceID:        in.SourceID,
		PatrolNo:        in.PatrolNo,
		FenceIntact:     in.FenceIntact,
		TurbidityNtu:    *in.TurbidityNtu,
		Nh3nMgL:         *in.Nh3nMgL,
		Remark:          in.Remark,
		PatrolledAt:     in.PatrolledAt,
		Inspector:       name,
		InspectorUserID: uid,
	}
	if err := CreatePatrol(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createSwitchInput struct {
	PlantID     uint    `json:"plantId"`
	SourceID    uint    `json:"sourceId"`
	SwitchNo    string  `json:"switchNo"`
	BackupMode  string  `json:"backupMode"`
	SupplyM3Day float64 `json:"supplyM3Day"`
	Remark      string  `json:"remark"`
}

func (h *Handler) createSwitch(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createSwitchInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前切备申请人身份"))
		return
	}
	row := BackupSwitchOrder{
		PlantID:       in.PlantID,
		SourceID:      in.SourceID,
		SwitchNo:      in.SwitchNo,
		BackupMode:    in.BackupMode,
		SupplyM3Day:   in.SupplyM3Day,
		Remark:        in.Remark,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateSwitchOrder(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type actionNoteInput struct {
	Reason string `json:"reason"`
	Remark string `json:"remark"`
}

func (i actionNoteInput) note() string {
	if s := strings.TrimSpace(i.Reason); s != "" {
		return s
	}
	return strings.TrimSpace(i.Remark)
}

func (h *Handler) requirePutActor(c *gin.Context) ([]uint, uint, string, bool) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return nil, 0, "", false
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效操作人身份"))
		return nil, 0, "", false
	}
	return ids, uid, name, true
}

func (h *Handler) approveSwitch(c *gin.Context) {
	ids, uid, name, ok := h.requirePutActor(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := ApproveSwitchOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectSwitch(c *gin.Context) {
	ids, uid, name, ok := h.requirePutActor(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in actionNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectSwitchOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.note(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) finishSwitch(c *gin.Context) {
	ids, uid, name, ok := h.requirePutActor(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in actionNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := FinishSwitchOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.note(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createResumeInput struct {
	PlantID        uint   `json:"plantId"`
	SourceID       uint   `json:"sourceId"`
	ReqNo          string `json:"reqNo"`
	RetestPatrolID uint   `json:"retestPatrolId"`
	Remark         string `json:"remark"`
}

func (h *Handler) createResume(c *gin.Context) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createResumeInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属水厂不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前复取申请人身份"))
		return
	}
	row := SourceResumeReq{
		PlantID:        in.PlantID,
		SourceID:       in.SourceID,
		ReqNo:          in.ReqNo,
		RetestPatrolID: in.RetestPatrolID,
		Remark:         in.Remark,
		Creator:        name,
		CreatorUserID:  uid,
	}
	if err := CreateResumeReq(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
	ids, uid, name, ok := h.requirePutActor(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	row, err := ApproveResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectResume(c *gin.Context) {
	ids, uid, name, ok := h.requirePutActor(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in actionNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.note(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
