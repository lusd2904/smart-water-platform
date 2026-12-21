package canalquota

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

// Handler 提供数字灌区干支渠用水定额核销、超流红牌锁闸解闸与节水回购补贴双签 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t86-canal-quota 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/quotas", h.listQuotas)
	g.POST("/quotas", h.createQuota)
	g.GET("/releases", h.listReleases)
	g.POST("/releases", h.createRelease)
	g.GET("/unlocks", h.listUnlocks)
	g.POST("/unlocks", h.createUnlock)
	g.PUT("/unlocks/:id/approve", h.approveUnlock)
	g.PUT("/unlocks/:id/reject", h.rejectUnlock)
	g.GET("/rebates", h.listRebates)
	g.POST("/rebates", h.createRebate)
	g.PUT("/rebates/:id/approve", h.approveRebate)
	g.PUT("/rebates/:id/reject", h.rejectRebate)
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
		code, msg = http.StatusConflict, "编码或单号已存在，请勿重复提交"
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

func (h *Handler) listQuotas(c *gin.Context) {
	q, err := h.query(c, &CanalQuota{})
	if err != nil {
		fail(c, err)
		return
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if rawYear := strings.TrimSpace(c.Query("year")); rawYear != "" {
		y, parseErr := strconv.Atoi(rawYear)
		if parseErr != nil || !validYear(y) {
			fail(c, invalid("配水年度参数无效"))
			return
		}
		q = q.Where("year = ?", y)
	}
	out := make([]CanalQuota, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func listByQuota[T any](h *Handler, c *gin.Context, m any, allowStatus bool, allowOverFlow bool) {
	q, err := h.query(c, m)
	if err != nil {
		fail(c, err)
		return
	}
	if raw := strings.TrimSpace(c.Query("quotaId")); raw != "" {
		n, parseErr := strconv.ParseUint(raw, 10, 32)
		if parseErr != nil || n == 0 {
			fail(c, invalid("干支渠定额编号无效"))
			return
		}
		q = q.Where("quota_id = ?", uint(n))
	}
	if allowStatus {
		if status := strings.TrimSpace(c.Query("status")); status != "" {
			q = q.Where("status = ?", status)
		}
	}
	if allowOverFlow {
		if raw := strings.TrimSpace(c.Query("overFlow")); raw != "" {
			switch strings.ToLower(raw) {
			case "true", "1":
				q = q.Where("over_flow = ?", true)
			case "false", "0":
				q = q.Where("over_flow = ?", false)
			default:
				fail(c, invalid("超流筛选参数无效"))
				return
			}
		}
	}
	out := make([]T, 0)
	if err := q.Order("id DESC").Find(&out).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) listReleases(c *gin.Context) {
	listByQuota[GateReleaseLog](h, c, &GateReleaseLog{}, false, true)
}

func (h *Handler) listUnlocks(c *gin.Context) {
	listByQuota[GateUnlockReq](h, c, &GateUnlockReq{}, true, false)
}

func (h *Handler) listRebates(c *gin.Context) {
	listByQuota[SavingRebateOrder](h, c, &SavingRebateOrder{}, true, false)
}

// 专用输入 DTO：严防客户端伪造 ID/UsedWanM3/RemainingWanM3/OverFlow/Status/RebateYuan/Creator/Approver 等受控字段。
type createQuotaInput struct {
	PlantID          uint    `json:"plantId"`
	CanalCode        string  `json:"canalCode"`
	CanalName        string  `json:"canalName"`
	Year             int     `json:"year"`
	AnnualQuotaWanM3 float64 `json:"annualQuotaWanM3"`
	MaxFlowM3s       float64 `json:"maxFlowM3s"`
}

type createReleaseInput struct {
	PlantID     uint       `json:"plantId"`
	QuotaID     uint       `json:"quotaId"`
	ReleaseNo   string     `json:"releaseNo"`
	FlowM3s     float64    `json:"flowM3s"`
	VolumeWanM3 float64    `json:"volumeWanM3"`
	Remark      string     `json:"remark"`
	ReleasedAt  *time.Time `json:"releasedAt"`
}

type createUnlockInput struct {
	PlantID   uint   `json:"plantId"`
	QuotaID   uint   `json:"quotaId"`
	ReqNo     string `json:"reqNo"`
	CheckNote string `json:"checkNote"`
}

type createRebateInput struct {
	PlantID        uint    `json:"plantId"`
	QuotaID        uint    `json:"quotaId"`
	RebateNo       string  `json:"rebateNo"`
	BankVoucher    string  `json:"bankVoucher"`
	SavedWanM3     float64 `json:"savedWanM3"`
	UnitYuanPerWan float64 `json:"unitYuanPerWan"`
	Remark         string  `json:"remark"`
}

type actionNoteInput struct {
	Reason string `json:"reason"`
	Note   string `json:"note"`
	Remark string `json:"remark"`
}

func (in actionNoteInput) text() string {
	if s := strings.TrimSpace(in.Reason); s != "" {
		return s
	}
	if s := strings.TrimSpace(in.Note); s != "" {
		return s
	}
	return strings.TrimSpace(in.Remark)
}

// requireWriteScope 优先校验厂站权限范围（scope != nil && len(ids) > 0），无权写入口统一返回 403。
func (h *Handler) requireWriteScope(c *gin.Context) ([]uint, bool) {
	sc := h.bizScope(c)
	ids := h.plantIDs(c)
	if sc == nil || len(ids) == 0 {
		fail(c, denied("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
}

func (h *Handler) createQuota(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createQuotaInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属厂站/灌区不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档人有效身份"))
		return
	}
	row := CanalQuota{
		PlantID:          in.PlantID,
		CanalCode:        in.CanalCode,
		CanalName:        in.CanalName,
		Year:             in.Year,
		AnnualQuotaWanM3: in.AnnualQuotaWanM3,
		MaxFlowM3s:       in.MaxFlowM3s,
		Creator:          name,
		CreatorUserID:    uid,
	}
	if err := CreateQuota(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createRelease(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createReleaseInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属厂站/灌区不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前开闸放水经办人有效身份"))
		return
	}
	now := time.Now().UTC()
	row := GateReleaseLog{
		PlantID:        in.PlantID,
		QuotaID:        in.QuotaID,
		ReleaseNo:      in.ReleaseNo,
		FlowM3s:        in.FlowM3s,
		VolumeWanM3:    in.VolumeWanM3,
		Remark:         in.Remark,
		ReleasedAt:     in.ReleasedAt,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateRelease(h.DB.WithContext(c.Request.Context()), &row, ids, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createUnlock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createUnlockInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属厂站/灌区不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解闸申请人有效身份"))
		return
	}
	row := GateUnlockReq{
		PlantID:       in.PlantID,
		QuotaID:       in.QuotaID,
		ReqNo:         in.ReqNo,
		CheckNote:     in.CheckNote,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateUnlockReq(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveUnlock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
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
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	row, err := ApproveUnlockReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	// 写后回读严禁调用 h.query，直接返回 engine 提交后的权威实体。
	resp.OK(c, row)
}

func (h *Handler) rejectUnlock(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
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
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效操作人身份"))
		return
	}
	row, err := RejectUnlockReq(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createRebate(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createRebateInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 {
		fail(c, invalid("所属厂站/灌区不能为空"))
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, denied("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前补贴申请人有效身份"))
		return
	}
	row := SavingRebateOrder{
		PlantID:        in.PlantID,
		QuotaID:        in.QuotaID,
		RebateNo:       in.RebateNo,
		BankVoucher:    in.BankVoucher,
		SavedWanM3:     in.SavedWanM3,
		UnitYuanPerWan: in.UnitYuanPerWan,
		Remark:         in.Remark,
		Creator:        name,
		CreatorUserID:  uid,
	}
	if err := CreateRebateOrder(h.DB.WithContext(c.Request.Context()), &row, ids); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveRebate(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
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
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效审批人身份"))
		return
	}
	row, err := ApproveRebateOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) rejectRebate(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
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
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前有效操作人身份"))
		return
	}
	row, err := RejectRebateOrder(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.text(), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
