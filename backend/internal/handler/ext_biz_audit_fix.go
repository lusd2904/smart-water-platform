package handler

// ============================================================================
// T29-B1 /biz 安全加固：防涝出动、AI 签收、AI 配置审计与数据隔离闭环
//
// 目的：消除前端直调非 /api/biz 接口导致的按钮权限失效、越权查询与 biz_audit_logs 断链。
// 路由全部通过 AddRoutes 挂载在 /api/biz 下（自动经过 h.bizAudit() 与 h.bizLoad()）：
//   1. /api/biz/safety/flood/launches*  -> 菜单 safety，写接口校验 safety.flood.edit
//   2. /api/biz/work/agent/*            -> 菜单 work，签发校验 work.alarm
//   3. /api/biz/config/ai/*             -> 菜单 config，写接口校验 config.edit；报表列表/执行补 PlantIDs + 组织归属隔离
// ============================================================================

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"swplatform/internal/ai"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	t29b1BtnFloodEdit  = "safety.flood.edit"
	t29b1PresetCreator = "系统预置"
)

var t29b1FloodBtnGrants = map[string][]string{
	"group_mgr": {t29b1BtnFloodEdit},
	"plant_mgr": {t29b1BtnFloodEdit},
}

func init() {
	t29b1RegisterBtnDef()
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.t29b1Register(a)
	})
}

func t29b1RegisterBtnDef() {
	hasBtn := false
	for _, b := range bizButtons {
		if b.Code == t29b1BtnFloodEdit {
			hasBtn = true
			break
		}
	}
	if !hasBtn {
		bizButtons = append(bizButtons, bizBtnDef{
			Code:  t29b1BtnFloodEdit,
			Name:  "防汛启动单确认/撤销/解除",
			Menu:  "safety",
			Level: "",
		})
	}
	for role, btns := range t29b1FloodBtnGrants {
		d, ok := bizDefaultPerms[role]
		if !ok {
			continue
		}
		have := make(map[string]bool, len(d.buttons))
		for _, x := range d.buttons {
			have[x] = true
		}
		next := append([]string{}, d.buttons...)
		for _, x := range btns {
			if !have[x] {
				next = append(next, x)
				have[x] = true
			}
		}
		d.buttons = next
		bizDefaultPerms[role] = d
	}
}

func (h *H) t29b1MigrateBtns() {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable(&BizRolePerm{}) {
		return
	}
	if ok, err := h.migrateOnce("t29b1_safety_flood_btn", func(tx *gorm.DB) error {
		return bizAppendDefaultButtons(tx, []string{t29b1BtnFloodEdit})
	}); err != nil {
		fmt.Println("t29b1 migrate btns:", err)
	} else if ok {
		fmt.Println("t29b1 migrate: safety.flood.edit applied")
	}
}

func (h *H) t29b1Register(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(&aiReportTemplate{}, &AIGenPage{}, &AIAgentReport{}, &DrFloodLaunch{}); err != nil {
			fmt.Println("t29b1 automigrate:", err)
		}
		h.t29b1MigrateBtns()
	}
	if a == nil {
		return
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())

	sf := b.Group("/safety", bizMenuGuard("safety"))
	bizR(sf, http.MethodGet, "/flood/launches", "防汛启动单列表", h.drFloodLaunches)
	bizR(sf, http.MethodPost, "/flood/launches/:batch/status", "防汛启动单办理", bizNeed(t29b1BtnFloodEdit), h.drFloodLaunchUpdate)

	wk := b.Group("/work", bizMenuGuard("work"))
	bizR(wk, http.MethodGet, "/agent/alarms/:id", "AI 预警研判结果", h.aiAgentAnalyze)
	bizR(wk, http.MethodGet, "/agent/reports", "AI 研判签发记录", h.aiAgentReports)
	bizR(wk, http.MethodPost, "/agent/alarms/:id/sign", "AI 研判报告复核签发", bizNeed("work.alarm"), h.aiAgentSign)

	cf := b.Group("/config", bizMenuGuard("config"))
	bizR(cf, http.MethodGet, "/ai/reports", "AI 报表模板列表", h.t29b1ReportList)
	bizR(cf, http.MethodPost, "/ai/reports/init", "初始化 AI 报表示例模板", bizNeed("config.edit"), h.aiReportInit)
	bizR(cf, http.MethodPost, "/ai/reports", "保存 AI 报表模板", bizNeed("config.edit"), h.t29b1ReportSave)
	bizR(cf, http.MethodPost, "/ai/reports/:id/exec", "运行 AI 报表模板", h.t29b1ReportExec)
	bizR(cf, http.MethodDelete, "/ai/reports/:id", "删除 AI 报表模板", bizNeed("config.edit"), h.aiReportDelete)
	bizR(cf, http.MethodPost, "/ai/reports/:id/delete", "删除 AI 报表模板", bizNeed("config.edit"), h.aiReportDelete)

	bizR(cf, http.MethodPost, "/ai/page/gen", "AI 生成页面预览", h.aiPageGen)
	bizR(cf, http.MethodGet, "/ai/pages", "AI 生成页面列表", h.aiPageList)
	bizR(cf, http.MethodPost, "/ai/pages", "保存 AI 生成页面", bizNeed("config.edit"), h.aiPageSave)
	bizR(cf, http.MethodPut, "/ai/pages/:id", "修改 AI 生成页面", bizNeed("config.edit"), h.t29b1PageUpdate)
	bizR(cf, http.MethodDelete, "/ai/pages/:id", "删除 AI 生成页面", bizNeed("config.edit"), h.aiPageDelete)
	bizR(cf, http.MethodPost, "/ai/pages/:id/delete", "删除 AI 生成页面", bizNeed("config.edit"), h.aiPageDelete)
}

func (h *H) t29b1OrgPaths(orgIDs []uint) map[uint]string {
	paths := map[uint]string{}
	if len(orgIDs) == 0 {
		return paths
	}
	var orgs []model.Org
	h.DB.Select("id, path").Where("id IN ?", orgIDs).Find(&orgs)
	for _, o := range orgs {
		paths[o.ID] = o.Path
	}
	return paths
}

func (h *H) t29b1UserName(userID uint) string {
	if userID == 0 {
		return ""
	}
	var u model.User
	h.DB.Select("id, name").Limit(1).Find(&u, userID)
	return u.Name
}

// t29b1ReportVisible 判断报表模板在当前组织视角与 PlantIDs 下是否可见。
func t29b1ReportVisible(t aiReportTemplate, orgPath, userName string, sc *mw.Scope) bool {
	if sc == nil || len(sc.PlantIDs) == 0 {
		return false
	}
	allowed := make(map[uint]bool, len(sc.PlantIDs))
	for _, id := range sc.PlantIDs {
		allowed[id] = true
	}
	var q dsl.Query
	if strings.TrimSpace(t.DSL) != "" && json.Unmarshal([]byte(t.DSL), &q) == nil {
		for _, pid := range q.PlantIDs {
			if !allowed[pid] {
				return false
			}
		}
	}
	if t.Creator == t29b1PresetCreator {
		return true
	}
	if t.OrgID != 0 {
		return orgPath != "" && sc.Org.Path != "" && strings.HasPrefix(orgPath, sc.Org.Path)
	}
	// 兼容旧版 /api/ai/reports 保存的未写 OrgID 模板：带厂站列表的已按 PlantIDs 校验；未带厂站的仅对创建人或全局管理员可见
	if len(q.PlantIDs) > 0 {
		return true
	}
	if sc.Role == "admin" && (sc.Org.Type == "group" || sc.Org.Path == "" || sc.Org.Path == "/1/") {
		return true
	}
	if t.CreatorID != 0 && t.CreatorID == sc.UserID {
		return true
	}
	return t.Creator != "" && userName != "" && t.Creator == userName
}

func (h *H) t29b1ReportList(c *gin.Context) {
	sc := mw.Get(c)
	var list []aiReportTemplate
	h.DB.Order("id desc").Find(&list)
	orgIDs := make([]uint, 0, len(list))
	for _, t := range list {
		if t.OrgID != 0 {
			orgIDs = append(orgIDs, t.OrgID)
		}
	}
	paths := h.t29b1OrgPaths(orgIDs)
	userName := h.t29b1UserName(sc.UserID)
	out := []aiReportTemplate{}
	for _, t := range list {
		if t29b1ReportVisible(t, paths[t.OrgID], userName, sc) {
			out = append(out, t)
		}
	}
	resp.OK(c, out)
}

func (h *H) t29b1ReportSave(c *gin.Context) {
	var in struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
		DSL    string `json:"dsl"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, http.StatusBadRequest, "报表名称与口径必填")
		return
	}
	var q dsl.Query
	if json.Unmarshal([]byte(in.DSL), &q) != nil {
		resp.Fail(c, http.StatusBadRequest, "DSL 非法")
		return
	}
	sc := mw.Get(c)
	qCheck := q
	if err := qCheck.Validate(h.metricMap(), sc.PlantIDs); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	t := aiReportTemplate{
		ReportTemplate: model.ReportTemplate{
			Name:    strings.TrimSpace(in.Name),
			Prompt:  strings.TrimSpace(in.Prompt),
			DSL:     in.DSL,
			Creator: h.t29b1UserName(sc.UserID),
		},
		CreatorID: sc.UserID,
		OrgID:     sc.Org.ID,
	}
	if err := h.DB.Create(&t).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, t)
}

func (h *H) t29b1ReportExec(c *gin.Context) {
	var t aiReportTemplate
	if h.DB.First(&t, c.Param("id")).Error != nil {
		resp.Fail(c, http.StatusNotFound, "模板不存在")
		return
	}
	sc := mw.Get(c)
	var orgPath string
	if t.OrgID != 0 {
		orgPath = h.t29b1OrgPaths([]uint{t.OrgID})[t.OrgID]
	}
	if !t29b1ReportVisible(t, orgPath, h.t29b1UserName(sc.UserID), sc) {
		resp.Fail(c, http.StatusForbidden, "当前视角下无权查看该报表模板")
		return
	}
	h.aiReportExec(c)
}

func (h *H) t29b1PageUpdate(c *gin.Context) {
	var p AIGenPage
	if h.DB.First(&p, c.Param("id")).Error != nil {
		resp.Fail(c, http.StatusNotFound, "页面不存在")
		return
	}
	sc := mw.Get(c)
	if !aiCanDeleteOwned(p.CreatorID, p.OrgID, sc) {
		resp.Fail(c, http.StatusForbidden, "无权修改其他组织或其他用户的页面")
		return
	}
	var in struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
		Spec   string `json:"spec"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	if strings.TrimSpace(in.Spec) != "" {
		var sp ai.PageSpec
		if json.Unmarshal([]byte(in.Spec), &sp) != nil || ai.NormalizePage(&sp) != nil {
			resp.Fail(c, http.StatusBadRequest, "页面配置非法")
			return
		}
		for _, ck := range h.aiCheckSpec(&sp, sc.PlantIDs) {
			if ck["ok"] != true {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("组件「%v」校验未通过：%v", ck["title"], ck["msg"]))
				return
			}
		}
		if name := strings.TrimSpace(in.Name); name != "" {
			sp.Title = name
			p.Name = name
		} else {
			p.Name = sp.Title
		}
		b, _ := json.Marshal(sp)
		p.Spec = string(b)
		p.Comps = len(sp.Components)
	} else if name := strings.TrimSpace(in.Name); name != "" {
		p.Name = name
		var sp ai.PageSpec
		if json.Unmarshal([]byte(p.Spec), &sp) == nil {
			sp.Title = name
			b, _ := json.Marshal(sp)
			p.Spec = string(b)
		}
	}
	if strings.TrimSpace(in.Prompt) != "" {
		p.Prompt = strings.TrimSpace(in.Prompt)
	}
	if err := h.DB.Save(&p).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, p)
}
