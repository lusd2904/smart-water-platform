package authseal

import (
	"errors"
	"fmt"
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

// Handler 提供集团电子签章双人保管、用印异人双签、核定原子扣减与审计冻结解封 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t81-auth-seal 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/seals", h.listSeals)
	g.POST("/seals", h.createSeal)
	g.GET("/grants", h.listGrants)
	g.POST("/grants", h.createGrant)
	g.PUT("/grants/:id/approve", h.approveGrant)
	g.GET("/use-logs", h.listUseLogs)
	g.POST("/use-logs", h.createUseLog)
	g.GET("/freezes", h.listFreezes)
	g.POST("/freezes", h.createFreeze)
	g.PUT("/freezes/:id/unfreeze", h.unfreezeAudit)
}

// 专用输入 DTO：彻底屏蔽客户端伪造 ID/Status/RemainingUses/操作人/审批人/业务时间等服务端受控字段。
type createSealInput struct {
	PlantID    uint   `json:"plantId"`
	SealCode   string `json:"sealCode"`
	SealName   string `json:"sealName"`
	SealType   string `json:"sealType"`
	CustodianA string `json:"custodianA"`
	CustodianB string `json:"custodianB"`
}

type createGrantInput struct {
	PlantID  uint   `json:"plantId"`
	SealID   uint   `json:"sealId"`
	GrantNo  string `json:"grantNo"`
	DocTitle string `json:"docTitle"`
	MaxUses  int    `json:"maxUses"`
}

type createUseLogInput struct {
	PlantID  uint   `json:"plantId"`
	SealID   uint   `json:"sealId"`
	GrantID  uint   `json:"grantId"`
	LogNo    string `json:"logNo"`
	UseCount int    `json:"useCount"`
	DocHash  string `json:"docHash"`
}

type createFreezeInput struct {
	PlantID   uint   `json:"plantId"`
	SealID    uint   `json:"sealId"`
	FreezeNo  string `json:"freezeNo"`
	IssueType string `json:"issueType"`
	Detail    string `json:"detail"`
}

type unfreezeAuditInput struct {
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
	if name == "" && a.UserID > 0 {
		name = fmt.Sprintf("用户#%d", a.UserID)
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
	} else if isUniqueErr(err) {
		code, msg = http.StatusConflict, "单号或编号已存在，请勿重复提交"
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
	n, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 32)
	if err != nil || n == 0 {
		return 0, invalid("记录编号无效")
	}
	return uint(n), nil
}

func (h *Handler) scopedQuery(c *gin.Context, modelPtr any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
		return nil, forbidden("无权访问该厂站数据")
	}
	// 非 admin 空范围时 ApplyPlantScope 自动追加 1 = 0，返回空集；若显式传入越权 plantId 则返回 403。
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
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, modelPtr any) {
	q, err := h.scopedQuery(c, modelPtr)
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

func (h *Handler) listSeals(c *gin.Context)   { listRows[OrgSeal](h, c, &OrgSeal{}) }
func (h *Handler) listGrants(c *gin.Context)  { listRows[SealAuthGrant](h, c, &SealAuthGrant{}) }
func (h *Handler) listUseLogs(c *gin.Context) { listRows[SealUseLog](h, c, &SealUseLog{}) }
func (h *Handler) listFreezes(c *gin.Context) { listRows[SealAuditFreeze](h, c, &SealAuditFreeze{}) }

func (h *Handler) createSeal(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createSealInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档操作人身份"))
		return
	}
	row := OrgSeal{
		PlantID:    in.PlantID,
		SealCode:   in.SealCode,
		SealName:   in.SealName,
		SealType:   in.SealType,
		CustodianA: in.CustodianA,
		CustodianB: in.CustodianB,
	}
	if err := CreateSeal(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createGrant(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createGrantInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前用印申请人身份"))
		return
	}
	row := SealAuthGrant{
		PlantID:         in.PlantID,
		SealID:          in.SealID,
		GrantNo:         in.GrantNo,
		DocTitle:        in.DocTitle,
		MaxUses:         in.MaxUses,
		Applicant:       name,
		ApplicantUserID: uid,
	}
	if err := CreateGrant(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveGrant(c *gin.Context) {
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
		fail(c, invalid("无法识别当前双签审批人身份"))
		return
	}
	row, err := ApproveGrant(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createUseLog(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createUseLogInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前用印操作人身份"))
		return
	}
	now := time.Now().UTC()
	row := SealUseLog{
		PlantID:        in.PlantID,
		SealID:         in.SealID,
		GrantID:        in.GrantID,
		LogNo:          in.LogNo,
		UseCount:       in.UseCount,
		DocHash:        in.DocHash,
		UsedAt:         &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	if err := CreateUseLog(h.DB.WithContext(c.Request.Context()), ids, &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) createFreeze(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createFreezeInput
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前冻结上报人身份"))
		return
	}
	now := time.Now().UTC()
	row := SealAuditFreeze{
		PlantID:        in.PlantID,
		SealID:         in.SealID,
		FreezeNo:       in.FreezeNo,
		IssueType:      in.IssueType,
		Detail:         in.Detail,
		OccurredAt:     &now,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateFreeze(h.DB.WithContext(c.Request.Context()), ids, &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) unfreezeAudit(c *gin.Context) {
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
	var in unfreezeAuditInput
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解封复核人身份"))
		return
	}
	row, err := UnfreezeAudit(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.RectifyNote, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}
