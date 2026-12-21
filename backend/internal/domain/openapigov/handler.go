package openapigov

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

// Handler 政务共享 OpenAPI 配额扣减、密钥轮换与熔断解封 HTTP 处理器。
type Handler struct{ DB *gorm.DB }

// Register 注册 /api/biz/t80-open-api 下全部业务接口。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/apps", h.apps)
	g.POST("/apps", h.createApp)
	g.GET("/quotas", h.quotas)
	g.POST("/quotas", h.createQuota)
	g.GET("/key-rotations", h.keyRotations)
	g.POST("/key-rotations", h.createKeyRotation)
	g.PUT("/key-rotations/:id/approve", h.approveKeyRotation)
	g.GET("/breaches", h.breaches)
	g.POST("/breaches", h.createBreach)
	g.PUT("/breaches/:id/unfreeze", h.unfreezeBreach)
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
		strings.Contains(s, "error 1062")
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
		code, msg = http.StatusBadRequest, "编号已存在"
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

// query 构建带厂站隔离的查询：缺失 scope 返回 403；非 admin 空范围查询由 ApplyPlantScope 返回空集；显式跨厂 plantId 返回 403。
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

func (h *Handler) list(c *gin.Context, m, out any) {
	q, err := h.query(c, m)
	if err == nil {
		err = q.Order("id DESC").Find(out).Error
	}
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, gin.H{"list": out})
}

func (h *Handler) apps(c *gin.Context) {
	rows := make([]OpenApiApp, 0)
	h.list(c, &OpenApiApp{}, &rows)
}

func (h *Handler) quotas(c *gin.Context) {
	rows := make([]ApiQuotaCall, 0)
	h.list(c, &ApiQuotaCall{}, &rows)
}

func (h *Handler) keyRotations(c *gin.Context) {
	rows := make([]ApiKeyRotation, 0)
	h.list(c, &ApiKeyRotation{}, &rows)
}

func (h *Handler) breaches(c *gin.Context) {
	rows := make([]ApiBreachEvent, 0)
	h.list(c, &ApiBreachEvent{}, &rows)
}

type createAppInput struct {
	PlantID    uint   `json:"plantId"`
	AppCode    string `json:"appCode"`
	AppName    string `json:"appName"`
	OrgName    string `json:"orgName"`
	DailyQuota int    `json:"dailyQuota"`
}

func (h *Handler) createApp(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createAppInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := OpenApiApp{
		PlantID:    in.PlantID,
		AppCode:    in.AppCode,
		AppName:    in.AppName,
		OrgName:    in.OrgName,
		DailyQuota: in.DailyQuota,
	}
	if err := CreateApp(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createQuotaInput struct {
	PlantID   uint   `json:"plantId"`
	AppID     uint   `json:"appId"`
	CallNo    string `json:"callNo"`
	ApiPath   string `json:"apiPath"`
	CallCount int    `json:"callCount"`
}

func (h *Handler) createQuota(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createQuotaInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前配额核销操作人"))
		return
	}
	now := time.Now().UTC()
	row := ApiQuotaCall{
		PlantID:        in.PlantID,
		AppID:          in.AppID,
		CallNo:         in.CallNo,
		ApiPath:        in.ApiPath,
		CallCount:      in.CallCount,
		CalledAt:       &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := ConsumeQuotaCall(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createKeyRotationInput struct {
	PlantID  uint   `json:"plantId"`
	AppID    uint   `json:"appId"`
	RotateNo string `json:"rotateNo"`
	Reason   string `json:"reason"`
}

func (h *Handler) createKeyRotation(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createKeyRotationInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前密钥轮换申请人"))
		return
	}
	row := ApiKeyRotation{
		PlantID:        in.PlantID,
		AppID:          in.AppID,
		RotateNo:       in.RotateNo,
		Reason:         in.Reason,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateKeyRotation(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveKeyRotation(c *gin.Context) {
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
	if err = ApproveKeyRotation(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row ApiKeyRotation
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ApiKeyRotation{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type createBreachInput struct {
	PlantID    uint   `json:"plantId"`
	AppID      uint   `json:"appId"`
	BreachNo   string `json:"breachNo"`
	BreachType string `json:"breachType"`
	Detail     string `json:"detail"`
}

func (h *Handler) createBreach(c *gin.Context) {
	ids := h.plantIDs(c)
	if bizScope(c) == nil || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createBreachInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前异常上报人"))
		return
	}
	now := time.Now().UTC()
	row := ApiBreachEvent{
		PlantID:        in.PlantID,
		AppID:          in.AppID,
		BreachNo:       in.BreachNo,
		BreachType:     in.BreachType,
		Detail:         in.Detail,
		OccurredAt:     &now,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateBreachEvent(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

type unfreezeBreachInput struct {
	RectifyNote string `json:"rectifyNote"`
}

func (h *Handler) unfreezeBreach(c *gin.Context) {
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
	var in unfreezeBreachInput
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解封审批人"))
		return
	}
	if err = UnfreezeBreachEvent(h.DB.WithContext(c.Request.Context()), id, ids, in.RectifyNote, name, uid, time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	var row ApiBreachEvent
	if err = httputil.ApplyPlantScope(h.DB.WithContext(c.Request.Context()).Model(&ApiBreachEvent{}), "plant_id", ids).
		First(&row, "id = ?", id).Error; err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
