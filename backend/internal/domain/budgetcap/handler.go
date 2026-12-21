package budgetcap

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

// Handler 提供集团年度全面预算科目封顶、刚性支付扣减、三重一大预算追加与年度封账审计接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t82-budget-cap 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/lines", h.listLines)
	g.POST("/lines", h.createLine)
	g.GET("/spends", h.listSpends)
	g.POST("/spends", h.createSpend)
	g.PUT("/spends/:id/approve", h.approveSpend)
	g.GET("/addenda", h.listAddenda)
	g.POST("/addenda", h.createAddendum)
	g.PUT("/addenda/:id/approve", h.approveAddendum)
	g.GET("/locks", h.listLocks)
	g.POST("/locks", h.createLock)
	g.PUT("/locks/:id/lock", h.approveLock)
}

// HTTP 专用 DTO：严禁直接绑定数据模型，阻断客户端伪造 ID/Status/RemainingYuan/RequestedAt/Approver/汇总字段。
type createLineReq struct {
	PlantID     uint    `json:"plantId"`
	FiscalYear  int     `json:"fiscalYear"`
	SubjectCode string  `json:"subjectCode"`
	SubjectName string  `json:"subjectName"`
	CapYuan     float64 `json:"capYuan"`
}

type createSpendReq struct {
	PlantID    uint    `json:"plantId"`
	LineID     uint    `json:"lineId"`
	SpendNo    string  `json:"spendNo"`
	PayeeName  string  `json:"payeeName"`
	AmountYuan float64 `json:"amountYuan"`
	Purpose    string  `json:"purpose"`
}

type createAddendumReq struct {
	PlantID      uint    `json:"plantId"`
	LineID       uint    `json:"lineId"`
	AddNo        string  `json:"addNo"`
	AddYuan      float64 `json:"addYuan"`
	MeetingResNo string  `json:"meetingResNo"`
	Reason       string  `json:"reason"`
}

type createLockReq struct {
	PlantID    uint   `json:"plantId"`
	FiscalYear int    `json:"fiscalYear"`
	LockNo     string `json:"lockNo"`
}

func (h *Handler) bizScope(c *gin.Context) *mw.Scope {
	raw, ok := c.Get("sw.scope")
	if !ok || raw == nil {
		return nil
	}
	sc, _ := raw.(*mw.Scope)
	return sc
}

func (h *Handler) plantIDs(c *gin.Context) ([]uint, bool) {
	sc := h.bizScope(c)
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

func (h *Handler) requireWriteScope(c *gin.Context) ([]uint, bool) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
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
		code, msg = http.StatusConflict, "单号或编码已存在，请勿重复提交"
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

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any, allowYear, allowLine bool) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	// 非 admin 空范围时 ApplyPlantScope 自动追加 1 = 0，读接口返回空集
	q := httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(modelPtr), "plant_id", ids)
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
	if allowYear {
		if raw := strings.TrimSpace(c.Query("fiscalYear")); raw != "" {
			y, err := strconv.Atoi(raw)
			if err != nil || !validFiscalYear(y) {
				return nil, invalid("预算年度参数无效")
			}
			q = q.Where("fiscal_year = ?", y)
		}
	}
	if allowLine {
		if raw := strings.TrimSpace(c.Query("lineId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("预算科目编号无效")
			}
			q = q.Where("line_id = ?", uint(n))
		}
	}
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, allowYear, allowLine bool) {
	q, err := h.scopedQuery(c, modelPtr, allowYear, allowLine)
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

func (h *Handler) listLines(c *gin.Context) { listRows[BudgetLine](h, c, &BudgetLine{}, true, false) }
func (h *Handler) listSpends(c *gin.Context) {
	listRows[BudgetSpendReq](h, c, &BudgetSpendReq{}, false, true)
}
func (h *Handler) listAddenda(c *gin.Context) {
	listRows[BudgetAddendum](h, c, &BudgetAddendum{}, false, true)
}
func (h *Handler) listLocks(c *gin.Context) {
	listRows[BudgetCloseLock](h, c, &BudgetCloseLock{}, true, false)
}

func (h *Handler) createLine(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createLineReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := BudgetLine{
		PlantID:     in.PlantID,
		FiscalYear:  in.FiscalYear,
		SubjectCode: in.SubjectCode,
		SubjectName: in.SubjectName,
		CapYuan:     in.CapYuan,
	}
	if err := CreateLine(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createSpend(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createSpendReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前支付申请人"))
		return
	}
	now := time.Now().UTC()
	row := BudgetSpendReq{
		PlantID:         in.PlantID,
		LineID:          in.LineID,
		SpendNo:         in.SpendNo,
		PayeeName:       in.PayeeName,
		AmountYuan:      in.AmountYuan,
		Purpose:         in.Purpose,
		RequestedAt:     &now,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateSpend(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveSpend(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前支付审批人"))
		return
	}
	if err = ApproveSpend(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	// 仅按已鉴权 ids + 主键裸回读，严禁复用解析 ?plantId=/fiscalYear/lineId 的 scopedQuery。
	var row BudgetSpendReq
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&BudgetSpendReq{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createAddendum(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createAddendumReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前追加提请人"))
		return
	}
	row := BudgetAddendum{
		PlantID:        in.PlantID,
		LineID:         in.LineID,
		AddNo:          in.AddNo,
		AddYuan:        in.AddYuan,
		MeetingResNo:   in.MeetingResNo,
		Reason:         in.Reason,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateAddendum(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveAddendum(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前追加审批人"))
		return
	}
	if err = ApproveAddendum(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	// 仅按已鉴权 ids + 主键裸回读，严禁复用解析 ?plantId=/fiscalYear/lineId 的 scopedQuery。
	var row BudgetAddendum
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&BudgetAddendum{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createLock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createLockReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前封账发起人"))
		return
	}
	row := BudgetCloseLock{
		PlantID:       in.PlantID,
		FiscalYear:    in.FiscalYear,
		LockNo:        in.LockNo,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateLock(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveLock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前封账审批人"))
		return
	}
	if err = ApproveLock(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	// 仅按已鉴权 ids + 主键裸回读，严禁复用解析 ?plantId=/fiscalYear/lineId 的 scopedQuery。
	var row BudgetCloseLock
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&BudgetCloseLock{}), "plant_id", ids).
		First(&row, id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
