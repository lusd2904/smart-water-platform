package privgrant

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

// Handler 提供政企水务特权账号限时提权席位原子发放、越权熔断吊销与解封双签 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 /api/biz/t84-priv-grant 下全部业务路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/roles", h.listRoles)
	g.POST("/roles", h.createRole)
	g.GET("/grants", h.listGrants)
	g.POST("/grants", h.createGrant)
	g.PUT("/grants/:id/approve", h.approveGrant)
	g.PUT("/grants/:id/reject", h.rejectGrant)
	g.PUT("/grants/:id/revoke", h.revokeGrant)
	g.GET("/alerts", h.listAlerts)
	g.POST("/alerts", h.createAlert)
	g.PUT("/alerts/:id/close", h.closeAlert)
	g.GET("/unfreezes", h.listUnfreezes)
	g.POST("/unfreezes", h.createUnfreeze)
	g.PUT("/unfreezes/:id/approve", h.approveUnfreeze)
	g.PUT("/unfreezes/:id/reject", h.rejectUnfreeze)
}

// 专用输入 DTO：彻底阻断客户端伪造 ID/Status/ActiveCount/锁基线/操作人/审批人/业务时间等服务端受控字段。
type createRoleInput struct {
	PlantID       uint   `json:"plantId"`
	RoleCode      string `json:"roleCode"`
	RoleName      string `json:"roleName"`
	SysDomain     string `json:"sysDomain"`
	MaxHours      int    `json:"maxHours"`
	MaxConcurrent int    `json:"maxConcurrent"`
}

type createGrantInput struct {
	PlantID       uint   `json:"plantId"`
	RoleID        uint   `json:"roleId"`
	GrantNo       string `json:"grantNo"`
	GranteeName   string `json:"granteeName"`
	GranteeUID    uint   `json:"granteeUid"`
	DurationHours int    `json:"durationHours"`
	Reason        string `json:"reason"`
}

type createAlertInput struct {
	PlantID    uint       `json:"plantId"`
	RoleID     uint       `json:"roleId"`
	GrantID    uint       `json:"grantId"`
	AlertNo    string     `json:"alertNo"`
	Severity   string     `json:"severity"`
	CmdSummary string     `json:"cmdSummary"`
	DetectedAt *time.Time `json:"detectedAt"`
}

type createUnfreezeInput struct {
	PlantID       uint   `json:"plantId"`
	RoleID        uint   `json:"roleId"`
	ReqNo         string `json:"reqNo"`
	AuditReportNo string `json:"auditReportNo"`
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

func listRows[T any](h *Handler, c *gin.Context, modelPtr any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedQuery(c, modelPtr)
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

func filterByRoleID(c *gin.Context) func(*gorm.DB) (*gorm.DB, error) {
	return func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("roleId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("特权岗位编号无效")
			}
			q = q.Where("role_id = ?", uint(n))
		}
		return q, nil
	}
}

func (h *Handler) listRoles(c *gin.Context) {
	listRows[PrivRolePool](h, c, &PrivRolePool{}, func(q *gorm.DB) (*gorm.DB, error) {
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if dom := strings.TrimSpace(c.Query("sysDomain")); dom != "" {
			q = q.Where("sys_domain = ?", dom)
		}
		return q, nil
	})
}

func (h *Handler) createRole(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createRoleInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前建档操作人身份"))
		return
	}
	row := PrivRolePool{
		PlantID:       in.PlantID,
		RoleCode:      in.RoleCode,
		RoleName:      in.RoleName,
		SysDomain:     in.SysDomain,
		MaxHours:      in.MaxHours,
		MaxConcurrent: in.MaxConcurrent,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateRole(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listGrants(c *gin.Context) {
	listRows[PrivGrantReq](h, c, &PrivGrantReq{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterByRoleID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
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
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前提权申请人身份"))
		return
	}
	row := PrivGrantReq{
		PlantID:       in.PlantID,
		RoleID:        in.RoleID,
		GrantNo:       in.GrantNo,
		GranteeName:   in.GranteeName,
		GranteeUID:    in.GranteeUID,
		DurationHours: in.DurationHours,
		Reason:        in.Reason,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateGrant(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveGrant(c *gin.Context) {
	// PUT 入口优先检查厂站权限范围，无权限立刻返回 403，再校验路径 ID 与操作人身份。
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
	updated, err := ApproveGrant(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) rejectGrant(c *gin.Context) {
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
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	updated, err := RejectGrant(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) revokeGrant(c *gin.Context) {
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
		fail(c, invalid("无法识别当前回收操作人身份"))
		return
	}
	updated, err := RevokeGrant(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) listAlerts(c *gin.Context) {
	listRows[PrivAuditAlert](h, c, &PrivAuditAlert{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterByRoleID(c)(q)
		if err != nil {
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

func (h *Handler) createAlert(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createAlertInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前告警上报人身份"))
		return
	}
	now := time.Now().UTC()
	row := PrivAuditAlert{
		PlantID:        in.PlantID,
		RoleID:         in.RoleID,
		GrantID:        in.GrantID,
		AlertNo:        in.AlertNo,
		Severity:       in.Severity,
		CmdSummary:     in.CmdSummary,
		DetectedAt:     in.DetectedAt,
		Reporter:       name,
		ReporterUserID: uid,
	}
	if err := CreateAlert(h.DB.WithContext(c.Request.Context()), ids, &row, now); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) closeAlert(c *gin.Context) {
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
		fail(c, invalid("无法识别当前告警核销人身份"))
		return
	}
	updated, err := CloseAlert(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) listUnfreezes(c *gin.Context) {
	listRows[RoleUnfreezeReq](h, c, &RoleUnfreezeReq{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterByRoleID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		return q, nil
	})
}

func (h *Handler) createUnfreeze(c *gin.Context) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	var in createUnfreezeInput
	if !bindJSON(c, &in) {
		return
	}
	if !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前解封申请人身份"))
		return
	}
	row := RoleUnfreezeReq{
		PlantID:       in.PlantID,
		RoleID:        in.RoleID,
		ReqNo:         in.ReqNo,
		AuditReportNo: in.AuditReportNo,
		Creator:       name,
		CreatorUserID: uid,
	}
	if err := CreateUnfreeze(h.DB.WithContext(c.Request.Context()), ids, &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveUnfreeze(c *gin.Context) {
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
		fail(c, invalid("无法识别当前解封审批人身份"))
		return
	}
	updated, err := ApproveUnfreeze(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) rejectUnfreeze(c *gin.Context) {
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
		fail(c, invalid("无法识别当前审批人身份"))
		return
	}
	updated, err := RejectUnfreeze(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}
