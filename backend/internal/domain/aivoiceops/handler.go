package aivoiceops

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

// Handler 提供水务 96xxx AI 语音客服话术双签、防扰民外呼配额与投诉熔断复呼 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t85-ai-voice 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}

	g.GET("/scripts", h.listScripts)
	g.POST("/scripts", h.createScript)
	g.PUT("/scripts/:id/approve", h.approveScript)
	g.PUT("/scripts/:id/reject", h.rejectScript)

	g.GET("/tasks", h.listTasks)
	g.POST("/tasks", h.createTask)

	g.GET("/complaints", h.listComplaints)
	g.POST("/complaints", h.createComplaint)
	g.PUT("/complaints/:id/close", h.closeComplaint)

	g.GET("/resumes", h.listResumes)
	g.POST("/resumes", h.createResume)
	g.PUT("/resumes/:id/approve", h.approveResume)
	g.PUT("/resumes/:id/reject", h.rejectResume)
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
	case isDuplicateErr(err):
		code, msg = http.StatusConflict, "数据冲突，唯一编码或单号已存在"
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

func (h *Handler) query(c *gin.Context, m any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, denied("无权访问该厂站数据")
	}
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

func filterByScriptID(c *gin.Context, q *gorm.DB) (*gorm.DB, error) {
	if raw := strings.TrimSpace(c.Query("scriptId")); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n == 0 {
			return nil, invalid("话术编号无效")
		}
		q = q.Where("script_id = ?", uint(n))
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.query(c, m)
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

func (h *Handler) listScripts(c *gin.Context) {
	listRows[VoiceScript](h, c, &VoiceScript{}, func(q *gorm.DB) (*gorm.DB, error) {
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if sc := strings.TrimSpace(c.Query("sceneType")); sc != "" {
			q = q.Where("scene_type = ?", sc)
		}
		return q, nil
	})
}

func (h *Handler) listTasks(c *gin.Context) {
	listRows[OutboundTask](h, c, &OutboundTask{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		if q, err = filterByScriptID(c, q); err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) listComplaints(c *gin.Context) {
	listRows[CallComplaint](h, c, &CallComplaint{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		if q, err = filterByScriptID(c, q); err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if sev := strings.TrimSpace(c.Query("severity")); sev != "" {
			q = q.Where("severity = ?", sev)
		}
		return q, nil
	})
}

func (h *Handler) listResumes(c *gin.Context) {
	listRows[ScriptResumeReq](h, c, &ScriptResumeReq{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		if q, err = filterByScriptID(c, q); err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

// 写接口专用 DTO：严禁接收客户端伪造的 charLen / usedToday / status / lastLock* / creator / approver / reporter / closer 等服务端受控字段。
type createScriptInput struct {
	PlantID    uint   `json:"plantId"`
	ScriptCode string `json:"scriptCode"`
	SceneType  string `json:"sceneType"`
	Content    string `json:"content"`
	DailyCap   int    `json:"dailyCap"`
}

func (h *Handler) createScript(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createScriptInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前话术创建人身份"))
		return
	}
	row := VoiceScript{
		PlantID:       in.PlantID,
		ScriptCode:    in.ScriptCode,
		SceneType:     in.SceneType,
		Content:       in.Content,
		DailyCap:      in.DailyCap,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateScript(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type reviewNoteInput struct {
	ReviewNote string `json:"reviewNote"`
}

func (h *Handler) approveScript(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前话术审签人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ApproveScript(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectScript(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前话术审签人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectScript(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createTaskInput struct {
	PlantID        uint       `json:"plantId"`
	TaskNo         string     `json:"taskNo"`
	ScriptID       uint       `json:"scriptId"`
	TargetCount    int        `json:"targetCount"`
	CallWindowHour *int       `json:"callWindowHour"`
	ScheduledAt    *time.Time `json:"scheduledAt"`
}

func (h *Handler) createTask(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createTaskInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前外呼任务下发人身份"))
		return
	}
	if in.CallWindowHour == nil {
		fail(c, invalid("请指定外呼拨打时段小时（0 至 23）"))
		return
	}
	row := OutboundTask{
		PlantID:        in.PlantID,
		TaskNo:         in.TaskNo,
		ScriptID:       in.ScriptID,
		TargetCount:    in.TargetCount,
		CallWindowHour: *in.CallWindowHour,
		ScheduledAt:    in.ScheduledAt,
		Creator:        name,
		CreatorUserID:  uid,
	}
	if err := CreateOutboundTask(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createComplaintInput struct {
	PlantID     uint       `json:"plantId"`
	ComplaintNo string     `json:"complaintNo"`
	ScriptID    uint       `json:"scriptId"`
	TaskID      uint       `json:"taskId"`
	Severity    string     `json:"severity"`
	Detail      string     `json:"detail"`
	ReportedAt  *time.Time `json:"reportedAt"`
}

func (h *Handler) createComplaint(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createComplaintInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前投诉上报人身份"))
		return
	}
	row := CallComplaint{
		PlantID:        in.PlantID,
		ComplaintNo:    in.ComplaintNo,
		ScriptID:       in.ScriptID,
		TaskID:         in.TaskID,
		Severity:       in.Severity,
		Detail:         in.Detail,
		ReportedAt:     in.ReportedAt,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateComplaint(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type closeComplaintInput struct {
	CloseNote string `json:"closeNote"`
}

func (h *Handler) closeComplaint(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前投诉核销人身份"))
		return
	}
	var in closeComplaintInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := CloseComplaint(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.CloseNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createResumeInput struct {
	PlantID     uint   `json:"plantId"`
	ReqNo       string `json:"reqNo"`
	ScriptID    uint   `json:"scriptId"`
	RectifyNote string `json:"rectifyNote"`
}

func (h *Handler) createResume(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createResumeInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前复呼申请人身份"))
		return
	}
	row := ScriptResumeReq{
		PlantID:       in.PlantID,
		ReqNo:         in.ReqNo,
		ScriptID:      in.ScriptID,
		RectifyNote:   in.RectifyNote,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateResumeReq(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveResume(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前复呼审批人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ApproveResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectResume(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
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
		fail(c, invalid("无法识别当前复呼驳回人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectResumeReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.ReviewNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
