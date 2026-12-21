package pppavail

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

// Handler 提供水务 PPP/特许经营项目可用性付费管控 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t85-ppp-avail 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}

	g.GET("/projects", h.listProjects)
	g.POST("/projects", h.createProject)

	g.GET("/evals", h.listEvals)
	g.POST("/evals", h.createEval)
	g.PUT("/evals/:id/review", h.reviewEval)

	g.GET("/rectifies", h.listRectifies)
	g.POST("/rectifies", h.createRectify)
	g.PUT("/rectifies/:id/approve", h.approveRectify)
	g.PUT("/rectifies/:id/reject", h.rejectRectify)

	g.GET("/payments", h.listPayments)
	g.POST("/payments", h.createPayment)
	g.PUT("/payments/:id/approve", h.approvePayment)
	g.PUT("/payments/:id/reject", h.rejectPayment)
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
		code, msg = http.StatusConflict, "数据冲突，唯一编号或业务键已存在"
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

func (h *Handler) query(c *gin.Context, m any, allowYear, allowProj bool) (*gorm.DB, error) {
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
	if allowYear {
		if raw := strings.TrimSpace(c.Query("year")); raw != "" {
			y, err := strconv.Atoi(raw)
			if err != nil || !validYear(y) {
				return nil, invalid("考核年度参数无效")
			}
			q = q.Where("year = ?", y)
		}
	}
	if allowProj {
		if raw := strings.TrimSpace(c.Query("projId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("PPP 项目编号无效")
			}
			q = q.Where("proj_id = ?", uint(n))
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, allowYear, allowProj bool) {
	q, err := h.query(c, m, allowYear, allowProj)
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

func (h *Handler) listProjects(c *gin.Context) {
	listRows[PppProjectCap](h, c, &PppProjectCap{}, true, false)
}
func (h *Handler) listEvals(c *gin.Context) {
	listRows[QuarterKpiEval](h, c, &QuarterKpiEval{}, false, true)
}
func (h *Handler) listRectifies(c *gin.Context) {
	listRows[RectifyAppeal](h, c, &RectifyAppeal{}, false, true)
}
func (h *Handler) listPayments(c *gin.Context) {
	listRows[FiscalPayOrder](h, c, &FiscalPayOrder{}, false, true)
}

// 写接口专用 DTO：严禁直接绑定数据库模型，阻断客户端伪造 ID/Status/PaidYuan/RemainingYuan/DeductYuan/PayableYuan/AmountYuan/Approver 等受控字段。
type createProjectInput struct {
	PlantID       uint     `json:"plantId"`
	ProjCode      string   `json:"projCode"`
	SpvName       string   `json:"spvName"`
	Year          int      `json:"year"`
	AnnualCapYuan float64  `json:"annualCapYuan"`
	MinPassScore  *float64 `json:"minPassScore"`
}

func (h *Handler) createProject(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createProjectInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前登记人身份"))
		return
	}
	minScore := DefaultMinPassScore
	if in.MinPassScore != nil {
		if !isFinite(*in.MinPassScore) {
			fail(c, invalid("达标基准分必须为有效数字"))
			return
		}
		minScore = httputil.Round2(*in.MinPassScore)
		if minScore < MinPassScoreFloor || minScore > MaxScore {
			fail(c, invalid("达标基准分必须在 60 至 100 之间"))
			return
		}
	}
	row := PppProjectCap{
		PlantID:       in.PlantID,
		ProjCode:      in.ProjCode,
		SpvName:       in.SpvName,
		Year:          in.Year,
		AnnualCapYuan: in.AnnualCapYuan,
		MinPassScore:  minScore,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateProject(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createEvalInput struct {
	PlantID     uint       `json:"plantId"`
	ProjID      uint       `json:"projId"`
	EvalNo      string     `json:"evalNo"`
	Quarter     string     `json:"quarter"`
	BaseFeeYuan float64    `json:"baseFeeYuan"`
	KpiScore    *float64   `json:"kpiScore"`
	EvaluatedAt *time.Time `json:"evaluatedAt"`
	Note        string     `json:"note"`
}

func (h *Handler) createEval(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createEvalInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前考评人身份"))
		return
	}
	if in.KpiScore == nil {
		fail(c, invalid("请填写季度绩效得分"))
		return
	}
	row := QuarterKpiEval{
		PlantID:       in.PlantID,
		ProjID:        in.ProjID,
		EvalNo:        in.EvalNo,
		Quarter:       in.Quarter,
		BaseFeeYuan:   in.BaseFeeYuan,
		KpiScore:      *in.KpiScore,
		EvaluatedAt:   in.EvaluatedAt,
		Note:          in.Note,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateEval(h.DB.WithContext(c.Request.Context()), &row, ids, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type reviewNoteInput struct {
	Note       string `json:"note"`
	ReviewNote string `json:"reviewNote"`
}

func (in reviewNoteInput) text() string {
	if s := strings.TrimSpace(in.ReviewNote); s != "" {
		return s
	}
	return strings.TrimSpace(in.Note)
}

func (h *Handler) reviewEval(c *gin.Context) {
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
		fail(c, invalid("无法识别当前复核人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ReviewEval(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createRectifyInput struct {
	PlantID     uint   `json:"plantId"`
	ProjID      uint   `json:"projId"`
	EvalID      uint   `json:"evalId"`
	RectifyNo   string `json:"rectifyNo"`
	RectifyDesc string `json:"rectifyDesc"`
}

func (h *Handler) createRectify(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createRectifyInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前整改申请人身份"))
		return
	}
	row := RectifyAppeal{
		PlantID:       in.PlantID,
		ProjID:        in.ProjID,
		EvalID:        in.EvalID,
		RectifyNo:     in.RectifyNo,
		RectifyDesc:   in.RectifyDesc,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateRectify(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRectify(c *gin.Context) {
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
		fail(c, invalid("无法识别当前解红审批人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ApproveRectify(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectRectify(c *gin.Context) {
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
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectRectify(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createPaymentInput struct {
	PlantID     uint   `json:"plantId"`
	ProjID      uint   `json:"projId"`
	EvalID      uint   `json:"evalId"`
	PayNo       string `json:"payNo"`
	BankVoucher string `json:"bankVoucher"`
}

func (h *Handler) createPayment(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	var in createPaymentInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前请款申请人身份"))
		return
	}
	row := FiscalPayOrder{
		PlantID:       in.PlantID,
		ProjID:        in.ProjID,
		EvalID:        in.EvalID,
		PayNo:         in.PayNo,
		BankVoucher:   in.BankVoucher,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreatePayment(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approvePayment(c *gin.Context) {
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
		fail(c, invalid("无法识别当前拨付审批人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := ApprovePayment(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectPayment(c *gin.Context) {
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
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	var in reviewNoteInput
	if !bindOptionalJSON(c, &in) {
		return
	}
	row, err := RejectPayment(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
