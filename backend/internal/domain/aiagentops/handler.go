package aiagentops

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

// Handler 提供水务 AI 智能体档案、工具白名单双签、调用令牌审计与熔断解封 HTTP 接口。
type Handler struct {
	DB *gorm.DB
}

// Register 注册 T82-02 水务 AI 智能体安全管控领域路由。
func Register(g *gin.RouterGroup, db *gorm.DB) {
	_ = EnsureSchema(db)
	h := &Handler{DB: db}
	g.GET("/profiles", h.listProfiles)
	g.POST("/profiles", h.createProfile)
	g.GET("/tool-grants", h.listToolGrants)
	g.POST("/tool-grants", h.createToolGrant)
	g.PUT("/tool-grants/:id/approve", h.approveToolGrant)
	g.PUT("/tool-grants/:id/revoke", h.revokeToolGrant)
	g.GET("/invokes", h.listInvokes)
	g.POST("/invokes", h.createInvoke)
	g.GET("/incidents", h.listIncidents)
	g.POST("/incidents", h.reportIncident)
	g.PUT("/incidents/:id/unfreeze", h.unfreezeIncident)
}

// 专用输入 DTO：忽略客户端伪造的 ID/Status/RemainingTokens/Approver/InvokedAt/DetectedAt/Unfreezer 等服务端受控字段。
type createProfileReq struct {
	PlantID         uint   `json:"plantId"`
	AgentCode       string `json:"agentCode"`
	AgentName       string `json:"agentName"`
	DomainRole      string `json:"domainRole"`
	DailyTokenLimit int    `json:"dailyTokenLimit"`
}

type createToolGrantReq struct {
	PlantID   uint   `json:"plantId"`
	AgentID   uint   `json:"agentId"`
	ToolCode  string `json:"toolCode"`
	GrantNo   string `json:"grantNo"`
	ToolName  string `json:"toolName"`
	RiskLevel string `json:"riskLevel"`
}

type createInvokeReq struct {
	PlantID       uint   `json:"plantId"`
	AgentID       uint   `json:"agentId"`
	GrantID       uint   `json:"grantId"`
	InvokeNo      string `json:"invokeNo"`
	TokenCost     int    `json:"tokenCost"`
	PromptSummary string `json:"promptSummary"`
}

type reportIncidentReq struct {
	PlantID    uint   `json:"plantId"`
	AgentID    uint   `json:"agentId"`
	IncidentNo string `json:"incidentNo"`
	AttackType string `json:"attackType"`
	Evidence   string `json:"evidence"`
}

type unfreezeIncidentReq struct {
	FixSummary string `json:"fixSummary"`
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

func (h *Handler) requireWriteScope(c *gin.Context) ([]uint, bool) {
	ids, ok := h.plantIDs(c)
	if !ok || len(ids) == 0 {
		fail(c, forbidden("无权访问该厂站数据"))
		return nil, false
	}
	return ids, true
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
	} else if isDuplicateErr(err) {
		code, msg = http.StatusConflict, "编码、单号或同智能体工具授权已存在，请勿重复提交"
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

func (h *Handler) scopedQuery(c *gin.Context, m any) (*gorm.DB, error) {
	ids, ok := h.plantIDs(c)
	if !ok {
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
	return q, nil
}

func listRows[T any](h *Handler, c *gin.Context, m any, extra func(*gorm.DB) (*gorm.DB, error)) {
	q, err := h.scopedQuery(c, m)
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

func filterByAgentID(c *gin.Context) func(*gorm.DB) (*gorm.DB, error) {
	return func(q *gorm.DB) (*gorm.DB, error) {
		if raw := strings.TrimSpace(c.Query("agentId")); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n == 0 {
				return nil, invalid("智能体编号无效")
			}
			q = q.Where("agent_id = ?", uint(n))
		}
		return q, nil
	}
}

func (h *Handler) listProfiles(c *gin.Context) {
	listRows[AgentProfile](h, c, &AgentProfile{}, func(q *gorm.DB) (*gorm.DB, error) {
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if role := strings.TrimSpace(c.Query("domainRole")); role != "" {
			q = q.Where("domain_role = ?", role)
		}
		return q, nil
	})
}

func (h *Handler) createProfile(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createProfileReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	row := AgentProfile{
		PlantID:         in.PlantID,
		AgentCode:       in.AgentCode,
		AgentName:       in.AgentName,
		DomainRole:      in.DomainRole,
		DailyTokenLimit: in.DailyTokenLimit,
	}
	if err := CreateProfile(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) listToolGrants(c *gin.Context) {
	listRows[AgentToolGrant](h, c, &AgentToolGrant{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterByAgentID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if risk := strings.TrimSpace(c.Query("riskLevel")); risk != "" {
			q = q.Where("risk_level = ?", risk)
		}
		return q, nil
	})
}

func (h *Handler) createToolGrant(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createToolGrantReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前工具授权申请人"))
		return
	}
	row := AgentToolGrant{
		PlantID:        in.PlantID,
		AgentID:        in.AgentID,
		ToolCode:       in.ToolCode,
		GrantNo:        in.GrantNo,
		ToolName:       in.ToolName,
		RiskLevel:      in.RiskLevel,
		Proposer:       name,
		ProposerUserID: uid,
	}
	if err := CreateToolGrant(h.DB.WithContext(c.Request.Context()), &row); err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *Handler) approveToolGrant(c *gin.Context) {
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
		fail(c, invalid("无法识别当前工具双签审批人"))
		return
	}
	updated, err := ApproveToolGrant(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) revokeToolGrant(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	updated, err := RevokeToolGrant(h.DB.WithContext(c.Request.Context()), id, ids)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}

func (h *Handler) listInvokes(c *gin.Context) {
	listRows[AgentInvokeAudit](h, c, &AgentInvokeAudit{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterByAgentID(c)(q)
		if err != nil {
			return nil, err
		}
		if raw := strings.TrimSpace(c.Query("grantId")); raw != "" {
			n, parseErr := strconv.ParseUint(raw, 10, 32)
			if parseErr != nil || n == 0 {
				return nil, invalid("工具授权编号无效")
			}
			q = q.Where("grant_id = ?", uint(n))
		}
		return q, nil
	})
}

func (h *Handler) createInvoke(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in createInvokeReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前调用操作人"))
		return
	}
	now := time.Now().UTC()
	row := AgentInvokeAudit{
		PlantID:        in.PlantID,
		AgentID:        in.AgentID,
		GrantID:        in.GrantID,
		InvokeNo:       in.InvokeNo,
		TokenCost:      in.TokenCost,
		PromptSummary:  in.PromptSummary,
		InvokedAt:      &now,
		Operator:       name,
		OperatorUserID: uid,
	}
	created, err := CreateInvoke(h.DB.WithContext(c.Request.Context()), &row, now)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, created)
}

func (h *Handler) listIncidents(c *gin.Context) {
	listRows[PromptIncident](h, c, &PromptIncident{}, func(q *gorm.DB) (*gorm.DB, error) {
		var err error
		q, err = filterByAgentID(c)(q)
		if err != nil {
			return nil, err
		}
		if st := strings.TrimSpace(c.Query("status")); st != "" {
			q = q.Where("status = ?", st)
		}
		if atk := strings.TrimSpace(c.Query("attackType")); atk != "" {
			q = q.Where("attack_type = ?", atk)
		}
		return q, nil
	})
}

func (h *Handler) reportIncident(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	var in reportIncidentReq
	if !bindJSON(c, &in) {
		return
	}
	if in.PlantID == 0 || !httputil.ContainsPlant(ids, in.PlantID) {
		fail(c, forbidden("无权访问该厂站数据"))
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前安全事件上报人"))
		return
	}
	now := time.Now().UTC()
	row := PromptIncident{
		PlantID:        in.PlantID,
		AgentID:        in.AgentID,
		IncidentNo:     in.IncidentNo,
		AttackType:     in.AttackType,
		Evidence:       in.Evidence,
		DetectedAt:     &now,
		Reporter:       name,
		ReporterUserID: uid,
	}
	created, _, err := ReportIncident(h.DB.WithContext(c.Request.Context()), &row, now)
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, created)
}

func (h *Handler) unfreezeIncident(c *gin.Context) {
	ids, ok := h.requireWriteScope(c)
	if !ok {
		return
	}
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in unfreezeIncidentReq
	if !bindJSON(c, &in) {
		return
	}
	uid, name := h.actor(c)
	if uid == 0 || name == "" {
		fail(c, invalid("无法识别当前复核解封人"))
		return
	}
	updated, err := UnfreezeIncident(h.DB.WithContext(c.Request.Context()), id, ids, name, uid, in.FixSummary, time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	resp.OK(c, updated)
}
