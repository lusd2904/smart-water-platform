package handler

// T44-03 公众门户便民进度查询（/api/open/t44/*）：
//   - 免登录供水报装接水 7 步进度查询（受理编号 + 手机号后 4 位核验）
//   - 免登录 96xxx 客服热线工单进度查询（受理编号 + 手机号后 4 位核验）
//   - 免登录便民服务脱敏聚合看板统计
// 安全红线：
//   - 复用 pubRateLimit 按 IP 每分钟 20 次限流；
//   - 编号不存在、预留手机号为空/不足 4 位、后 4 位不匹配或数据表尚未初始化时，统一返回 HTTP 404 与同一文案，严防枚举；
//   - 仅返回专用脱敏 DTO，绝不输出完整手机号、详细地址、合同号、内部经办人、预算金额或组织路径。

import (
	"math"
	"net/http"
	"strings"
	"time"

	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

const t44OpenNotFoundMsg = "未查询到匹配的业务记录，请核对受理编号与预留手机号后4位"

var t44OpenInstallSteps = []string{
	"报装申请",
	"现场踏勘",
	"概算审定",
	"合同签订",
	"工程施工",
	"装表接水",
	"验收通水",
}

var t44OpenInstallStepMap = map[string]int{
	"applied":         0,
	"surveyed":        1,
	"budgeted":        2,
	"contracted":      3,
	"constructed":     4,
	"meter_installed": 5,
	"accepted":        6,
}

var t44OpenHotlineStatusLabel = map[string]string{
	"open":        "已受理",
	"dispatched":  "已派单处置",
	"handled":     "已处置待回访",
	"supervising": "二次督办整改",
	"closed":      "已回访结案",
}

type t44OpenInstallDTO struct {
	AppCode         string     `json:"appCode"`
	ApplicantMasked string     `json:"applicantMasked"`
	CustomerType    string     `json:"customerType"`
	PipeDnMm        int        `json:"pipeDnMm"`
	Status          string     `json:"status"`
	StatusLabel     string     `json:"statusLabel"`
	StepIndex       int        `json:"stepIndex"`
	Steps           []string   `json:"steps"`
	AppliedAt       *time.Time `json:"appliedAt"`
	AcceptedAt      *time.Time `json:"acceptedAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

type t44OpenHotlineDTO struct {
	TicketCode   string     `json:"ticketCode"`
	CallerMasked string     `json:"callerMasked"`
	Category     string     `json:"category"`
	Status       string     `json:"status"`
	StatusLabel  string     `json:"statusLabel"`
	SlaDeadline  *time.Time `json:"slaDeadline"`
	HandleResult string     `json:"handleResult"`
	Satisfaction *int       `json:"satisfaction"`
	CreatedAt    time.Time  `json:"createdAt"`
	ClosedAt     *time.Time `json:"closedAt"`
}

type t44OpenServiceStatsDTO struct {
	InstallTotal         int64    `json:"installTotal"`
	InstallAccepted      int64    `json:"installAccepted"`
	HotlineTotal         int64    `json:"hotlineTotal"`
	HotlineClosedRatePct *float64 `json:"hotlineClosedRatePct"`
	AvgSatisfaction      *float64 `json:"avgSatisfaction"`
}

func init() {
	AddPublicRoutes(func(h *H, p *gin.RouterGroup) { h.registerT44OpenProgress(p) })
}

func (h *H) registerT44OpenProgress(p *gin.RouterGroup) {
	query := pubRateLimit(newPubLimiter(pubQueryPerMin, time.Minute), nil, "查询过于频繁，请稍后再试")
	g := p.Group("/t44")
	g.GET("/install/query", query, h.t44OpenInstallQuery)
	g.GET("/hotline/query", query, h.t44OpenHotlineQuery)
	g.GET("/service-stats", query, h.t44OpenServiceStats)
}

func t44OpenParseQueryArgs(c *gin.Context) (string, string, bool) {
	code := strings.TrimSpace(c.Query("code"))
	phone4 := strings.TrimSpace(c.Query("phone4"))
	if code == "" || len([]rune(code)) > 64 {
		resp.Fail(c, http.StatusBadRequest, "请输入有效的受理编号")
		return "", "", false
	}
	if !pubPhone4Re.MatchString(phone4) {
		resp.Fail(c, http.StatusBadRequest, "请输入预留手机号后4位数字")
		return "", "", false
	}
	return code, phone4, true
}

func t44OpenSanitizeHandleResult(note, creator string) string {
	s := strings.TrimSpace(note)
	if s == "" {
		return ""
	}
	// 剔除历史督办记录前缀（如 "[经办人] ..."），避免泄露内部经办人姓名
	if strings.HasPrefix(s, "[") {
		if end := strings.Index(s, "]"); end > 0 && end <= 48 {
			s = strings.TrimSpace(s[end+1:])
		}
	}
	c := strings.TrimSpace(creator)
	if c != "" {
		s = strings.ReplaceAll(s, c, "客服人员")
	}
	return s
}

func t44OpenCalcSlaDeadline(createdAt time.Time, urgency string) *time.Time {
	if createdAt.IsZero() {
		return nil
	}
	hours := 24 * time.Hour
	if strings.TrimSpace(urgency) == "紧急" {
		hours = 4 * time.Hour
	}
	due := createdAt.Add(hours)
	return &due
}

func (h *H) t44OpenInstallQuery(c *gin.Context) {
	code, phone4, ok := t44OpenParseQueryArgs(c)
	if !ok {
		return
	}
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&T42CisInstallApp{}) {
		resp.Fail(c, http.StatusNotFound, t44OpenNotFoundMsg)
		return
	}

	var app T42CisInstallApp
	if err := h.DB.Where("app_code = ?", code).Limit(1).Find(&app).Error; err != nil || app.ID == 0 {
		resp.Fail(c, http.StatusNotFound, t44OpenNotFoundMsg)
		return
	}
	if !pubPhone4OK(strings.TrimSpace(app.Phone), phone4) {
		resp.Fail(c, http.StatusNotFound, t44OpenNotFoundMsg)
		return
	}

	stepIdx, exists := t44OpenInstallStepMap[app.Status]
	statusLabel := "处理中"
	if exists {
		statusLabel = t44OpenInstallSteps[stepIdx]
	} else {
		stepIdx = 0
	}
	steps := make([]string, len(t44OpenInstallSteps))
	copy(steps, t44OpenInstallSteps)

	resp.OK(c, t44OpenInstallDTO{
		AppCode:         app.AppCode,
		ApplicantMasked: pubMaskName(strings.TrimSpace(app.ApplicantName)),
		CustomerType:    app.CustomerType,
		PipeDnMm:        app.PipeDnMm,
		Status:          app.Status,
		StatusLabel:     statusLabel,
		StepIndex:       stepIdx,
		Steps:           steps,
		AppliedAt:       app.AppliedAt,
		AcceptedAt:      app.AcceptedAt,
		UpdatedAt:       app.UpdatedAt,
	})
}

func (h *H) t44OpenHotlineQuery(c *gin.Context) {
	code, phone4, ok := t44OpenParseQueryArgs(c)
	if !ok {
		return
	}
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&T42HotlineTicket{}) {
		resp.Fail(c, http.StatusNotFound, t44OpenNotFoundMsg)
		return
	}

	var ticket T42HotlineTicket
	if err := h.DB.Where("ticket_code = ?", code).Limit(1).Find(&ticket).Error; err != nil || ticket.ID == 0 {
		resp.Fail(c, http.StatusNotFound, t44OpenNotFoundMsg)
		return
	}
	if !pubPhone4OK(strings.TrimSpace(ticket.CallerPhone), phone4) {
		resp.Fail(c, http.StatusNotFound, t44OpenNotFoundMsg)
		return
	}

	statusLabel := t44OpenHotlineStatusLabel[ticket.Status]
	if statusLabel == "" {
		statusLabel = "处理中"
	}
	var satisfaction *int
	if ticket.SatisfyScore > 0 {
		score := ticket.SatisfyScore
		satisfaction = &score
	}

	resp.OK(c, t44OpenHotlineDTO{
		TicketCode:   ticket.TicketCode,
		CallerMasked: pubMaskName(strings.TrimSpace(ticket.CallerName)),
		Category:     ticket.Category,
		Status:       ticket.Status,
		StatusLabel:  statusLabel,
		SlaDeadline:  t44OpenCalcSlaDeadline(ticket.CreatedAt, ticket.Urgency),
		HandleResult: t44OpenSanitizeHandleResult(ticket.VisitNote, ticket.Creator),
		Satisfaction: satisfaction,
		CreatedAt:    ticket.CreatedAt,
		ClosedAt:     ticket.ClosedAt,
	})
}

func (h *H) t44OpenServiceStats(c *gin.Context) {
	out := t44OpenServiceStatsDTO{}
	if h == nil || h.DB == nil {
		resp.OK(c, out)
		return
	}

	if h.DB.Migrator().HasTable(&T42CisInstallApp{}) {
		_ = h.DB.Model(&T42CisInstallApp{}).Count(&out.InstallTotal).Error
		_ = h.DB.Model(&T42CisInstallApp{}).Where("status = ?", "accepted").Count(&out.InstallAccepted).Error
	}

	if h.DB.Migrator().HasTable(&T42HotlineTicket{}) {
		_ = h.DB.Model(&T42HotlineTicket{}).Count(&out.HotlineTotal).Error
		if out.HotlineTotal > 0 {
			var closedCnt int64
			_ = h.DB.Model(&T42HotlineTicket{}).Where("status = ?", "closed").Count(&closedCnt).Error
			rate := math.Round(float64(closedCnt)/float64(out.HotlineTotal)*1000) / 10
			out.HotlineClosedRatePct = &rate
		}
		var scores []int
		_ = h.DB.Model(&T42HotlineTicket{}).Where("satisfy_score > 0").Pluck("satisfy_score", &scores).Error
		if len(scores) > 0 {
			var sum int
			for _, s := range scores {
				sum += s
			}
			avg := math.Round(float64(sum)/float64(len(scores))*100) / 100
			out.AvgSatisfaction = &avg
		}
	}

	resp.OK(c, out)
}
