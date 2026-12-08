// Package handler HTTP 接口
package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/seed"
	"swplatform/internal/ts"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// extRoutes 各业务模块在自己的 ext_<模块>.go 中通过 init() 追加路由，避免多人同时修改本文件
var extRoutes []func(h *H, a *gin.RouterGroup)

// AddRoutes 供模块文件在 init() 中调用
func AddRoutes(f func(h *H, a *gin.RouterGroup)) { extRoutes = append(extRoutes, f) }

// publicRoutes 免登录接口（挂在 /api/open 下，如公众信息公开、预约与投诉提交），只能返回可公开数据
var publicRoutes []func(h *H, p *gin.RouterGroup)

// AddPublicRoutes 供模块文件在 init() 中注册免登录接口
func AddPublicRoutes(f func(h *H, p *gin.RouterGroup)) { publicRoutes = append(publicRoutes, f) }

type H struct {
	DB     *gorm.DB
	Signer *auth.Signer
	TS     ts.Store
	AI     *ai.Engine
}

func (h *H) Register(r *gin.Engine) {
	api := r.Group("/api")
	api.GET("/health", func(c *gin.Context) { resp.OK(c, gin.H{"status": "up", "model": h.AI.DisplayName()}) })
	api.POST("/auth/login", h.login)
	open := api.Group("/open")
	for _, f := range publicRoutes {
		f(h, open)
	}
	a := api.Group("", mw.Auth(h.Signer, h.DB))
	a.GET("/auth/me", h.me)
	a.GET("/orgs/tree", h.orgTree)
	a.GET("/nav", h.nav)
	a.GET("/dashboard/group", h.groupDashboard)
	a.GET("/plants", h.plants)
	a.GET("/plants/:id/overview", h.plantOverview)
	a.GET("/plants/:id/units", h.plantUnits)
	a.GET("/plants/:id/devices", h.devices)
	a.GET("/plants/:id/series", h.series)
	a.GET("/metrics/defs", h.metricDefs)
	a.POST("/metrics/query", h.metricQuery)
	a.GET("/alarms", h.alarms)
	a.PATCH("/alarms/:id", h.alarmUpdate)
	a.GET("/workorders", h.workorders)
	a.POST("/workorders", mw.RequirePerm(h.DB, "workorder.create"), h.workorderCreate)
	a.PATCH("/workorders/:id", h.workorderUpdate)
	a.GET("/ai/models", h.aiModels)
	a.POST("/ai/ask", h.aiAsk)
	a.GET("/ai/reports", h.reportList)
	a.POST("/ai/reports", mw.RequirePerm(h.DB, "report.save"), h.reportSave)
	a.POST("/ai/reports/:id/run", h.reportRun)
	h.RegisterNetwork(a)
	for _, f := range extRoutes {
		f(h, a)
	}
}

// ---------- 认证 ----------
func (h *H) login(c *gin.Context) {
	var in struct{ Username, Password string }
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	var u model.User
	if h.DB.Where("username = ?", in.Username).First(&u).Error != nil || !auth.Check(u.Password, in.Password) {
		resp.Fail(c, 401, "用户名或密码错误")
		return
	}
	var r model.Role
	h.DB.First(&r, u.RoleID)
	tok, _ := h.Signer.Sign(u.ID, u.OrgID, r.Code)
	u.Role = &r
	resp.OK(c, gin.H{"token": tok, "user": u})
}

func (h *H) me(c *gin.Context) {
	sc := mw.Get(c)
	var u model.User
	h.DB.First(&u, sc.UserID)
	var r model.Role
	h.DB.First(&r, u.RoleID)
	u.Role = &r
	var root model.Org
	h.DB.First(&root, u.OrgID)
	resp.OK(c, gin.H{"user": u, "rootOrg": root, "currentOrg": sc.Org})
}

func (h *H) orgTree(c *gin.Context) {
	sc := mw.Get(c)
	var list []*model.Org
	h.DB.Where("path LIKE ?", sc.RootPath+"%").Order("sort").Find(&list)
	m := map[uint]*model.Org{}
	for _, o := range list {
		m[o.ID] = o
	}
	var roots []*model.Org
	for _, o := range list {
		if p, ok := m[o.ParentID]; ok {
			p.Children = append(p.Children, o)
		} else {
			roots = append(roots, o)
		}
	}
	resp.OK(c, roots)
}

func (h *H) nav(c *gin.Context) {
	var list []*model.NavItem
	h.DB.Order("level, sort").Find(&list)
	m := map[uint]*model.NavItem{}
	var roots []*model.NavItem
	for _, n := range list {
		m[n.ID] = n
		if n.Level == 1 {
			roots = append(roots, n)
		} else if p := m[n.ParentID]; p != nil {
			p.Children = append(p.Children, n)
		}
	}
	resp.OK(c, roots)
}

// ---------- 驾驶舱 ----------
func (h *H) plantNames(ids []uint) map[uint]string {
	var ps []model.Plant
	h.DB.Where("id IN ?", ids).Find(&ps)
	out := map[uint]string{}
	for _, p := range ps {
		out[p.ID] = p.ShortName
	}
	return out
}

func (h *H) metricMap() map[string]dsl.MetricInfo {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	m := map[string]dsl.MetricInfo{}
	for _, d := range defs {
		m[d.Code] = dsl.MetricInfo{Code: d.Code, Name: d.Name, Unit: d.Unit, Agg: d.Agg}
	}
	return m
}

func (h *H) run(q dsl.Query, scope []uint) (*dsl.Result, error) {
	mm := h.metricMap()
	if err := q.Validate(mm, scope); err != nil {
		return nil, err
	}
	r, err := h.TS.Execute(q, mm, h.plantNames(q.PlantIDs))
	if err != nil {
		return nil, err
	}
	derive(r)
	return r, nil
}

// derive 派生指标：吨水电耗 = 用电量 / 处理水量
func derive(r *dsl.Result) {
	has := map[string]bool{}
	for _, m := range r.Query.Metrics {
		has[m] = true
	}
	if has["power"] && has["inflow"] {
		r.Columns = append(r.Columns, dsl.Column{Key: "kwh_t", Name: "吨水电耗", Unit: "kWh/m³"})
		for _, row := range r.Rows {
			p, _ := row["power"].(float64)
			q, _ := row["inflow"].(float64)
			if q > 0 {
				row["kwh_t"] = math.Round(p/q*1000) / 1000
			}
		}
	}
}

func (h *H) groupDashboard(c *gin.Context) {
	sc := mw.Get(c)
	ids := sc.PlantIDs
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Find(&plants)
	var cap float64
	for _, p := range plants {
		cap += p.Capacity
	}
	yd, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power", "pac", "carbon", "sludge"}, TimeRange: dsl.TimeRange{Preset: "yesterday"}}, ids)
	byPlant, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power", "cod_out", "nh3_out", "tn_out", "tp_out"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "yesterday"}}, ids)
	trend, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power"}, GroupBy: "time", Granularity: "day", TimeRange: dsl.TimeRange{Preset: "last_30d"}}, ids)
	var openAlarms, aiAlarms, woPending int64
	h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND status <> 'closed'", ids).Count(&openAlarms)
	h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND status <> 'closed' AND source = 'ai'", ids).Count(&aiAlarms)
	h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ? AND status <> 'done'", ids).Count(&woPending)
	var orgs []model.Org
	h.DB.Where("path LIKE ? AND type = 'plant'", sc.Org.Path+"%").Find(&orgs)
	resp.OK(c, gin.H{"org": sc.Org, "plantCount": len(plants), "capacity": cap, "yesterday": yd, "byPlant": byPlant, "trend": trend,
		"openAlarms": openAlarms, "aiAlarms": aiAlarms, "pendingWorkOrders": woPending, "plants": plants, "plantOrgs": orgs})
}

// ---------- 厂站 ----------
func (h *H) plantID(c *gin.Context) (uint, bool) {
	id, _ := strconv.Atoi(c.Param("id"))
	for _, p := range mw.Get(c).PlantIDs {
		if p == uint(id) {
			return p, true
		}
	}
	resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
	return 0, false
}

func (h *H) plants(c *gin.Context) {
	var ps []model.Plant
	h.DB.Where("id IN ?", mw.Get(c).PlantIDs).Find(&ps)
	for i := range ps {
		ps[i].Process = seed.ProcessName[ps[i].Process]
	}
	resp.OK(c, ps)
}

func (h *H) plantOverview(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var p model.Plant
	h.DB.First(&p, id)
	p.Process = seed.ProcessName[p.Process]
	codes := []string{"inflow", "cod_in", "nh3_in", "tn_in", "tp_in", "cod_out", "nh3_out", "tn_out", "tp_out", "do_avg", "mlss"}
	latest, _ := h.TS.Latest(id, codes)
	today, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power", "pac", "carbon"}, PlantIDs: []uint{id}, TimeRange: dsl.TimeRange{Preset: "today"}}, []uint{id})
	var defs []model.MetricDef
	h.DB.Find(&defs)
	var dc []struct {
		Status string
		N      int64
	}
	h.DB.Model(&model.Device{}).Select("status, count(*) as n").Where("plant_id = ?", id).Group("status").Scan(&dc)
	var alarms []model.Alarm
	h.DB.Where("plant_id = ? AND status <> 'closed'", id).Order("level, created_at desc").Limit(8).Find(&alarms)
	resp.OK(c, gin.H{"plant": p, "latest": latest, "today": today, "metricDefs": defs, "deviceStat": dc, "alarms": alarms})
}

func (h *H) plantUnits(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var us []model.ProcessUnit
	h.DB.Where("plant_id = ?", id).Order("sort").Find(&us)
	resp.OK(c, us)
}

func (h *H) devices(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var ds []model.Device
	q := h.DB.Where("plant_id = ?", id)
	if u := c.Query("unitId"); u != "" {
		q = q.Where("unit_id = ?", u)
	}
	q.Order("health").Find(&ds)
	resp.OK(c, ds)
}

func (h *H) series(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if hours <= 0 || hours > 24*31 {
		hours = 24
	}
	end := time.Now()
	out := gin.H{}
	for _, code := range strings.Split(c.Query("codes"), ",") {
		if code == "" {
			continue
		}
		pts, _ := h.TS.Series(id, code, end.Add(-time.Duration(hours)*time.Hour), end)
		arr := make([][2]any, 0, len(pts))
		for _, p := range pts {
			arr = append(arr, [2]any{p.TS.Format("01-02 15:04"), p.Value})
		}
		out[code] = arr
	}
	resp.OK(c, out)
}

// ---------- 指标 ----------
func (h *H) metricDefs(c *gin.Context) {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	resp.OK(c, defs)
}

func (h *H) metricQuery(c *gin.Context) {
	var q dsl.Query
	if c.ShouldBindJSON(&q) != nil {
		resp.Fail(c, 400, "DSL 格式错误")
		return
	}
	r, err := h.run(q, mw.Get(c).PlantIDs)
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	resp.OK(c, r)
}

// ---------- 预警 / 工单 ----------
func (h *H) alarms(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", sc.PlantIDs)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	if s := c.Query("source"); s != "" {
		q = q.Where("source = ?", s)
	}
	var total int64
	q.Count(&total)
	var list []model.Alarm
	q.Order("created_at desc").Limit(200).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) alarmUpdate(c *gin.Context) {
	var in struct{ Status string }
	c.ShouldBindJSON(&in)
	if in.Status != "ack" && in.Status != "closed" {
		resp.Fail(c, 400, "状态非法")
		return
	}
	sc := mw.Get(c)
	upd := map[string]any{"status": in.Status}
	if in.Status == "closed" {
		upd["closed_at"] = time.Now()
	}
	h.DB.Model(&model.Alarm{}).Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).Updates(upd)
	resp.OK(c, nil)
}

func (h *H) workorders(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ?", sc.PlantIDs)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	var total int64
	q.Count(&total)
	var list []model.WorkOrder
	q.Order("created_at desc").Limit(200).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// workorderCreate AI 生成的工单以 draft 提交，需人工确认后才流转（写操作人工确认原则）
func (h *H) workorderCreate(c *gin.Context) {
	var w model.WorkOrder
	if c.ShouldBindJSON(&w) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	sc := mw.Get(c)
	ok := false
	for _, id := range sc.PlantIDs {
		ok = ok || id == w.PlantID
	}
	if !ok {
		resp.Fail(c, 403, "无权在该厂站创建工单")
		return
	}
	var o model.Org
	h.DB.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", w.PlantID).First(&o)
	var u model.User
	h.DB.First(&u, sc.UserID)
	w.ID, w.OrgPath, w.Creator = 0, o.Path, u.Name
	w.Code = fmt.Sprintf("WO%s", time.Now().Format("060102150405"))
	if w.Status == "" {
		w.Status = "pending"
	}
	h.DB.Create(&w)
	resp.OK(c, w)
}

var woFlow = map[string][]string{"draft": {"pending"}, "pending": {"processing"}, "processing": {"review"}, "review": {"done", "processing"}}

func (h *H) workorderUpdate(c *gin.Context) {
	var in struct{ Status, Assignee string }
	c.ShouldBindJSON(&in)
	var w model.WorkOrder
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&w).Error != nil {
		resp.Fail(c, 404, "工单不存在")
		return
	}
	if in.Status != "" {
		allowed := false
		for _, s := range woFlow[w.Status] {
			allowed = allowed || s == in.Status
		}
		if !allowed {
			resp.Fail(c, 400, fmt.Sprintf("不能从 %s 流转到 %s", w.Status, in.Status))
			return
		}
		w.Status = in.Status
	}
	if in.Assignee != "" {
		w.Assignee = in.Assignee
	}
	h.DB.Save(&w)
	resp.OK(c, w)
}

// ---------- AI ----------
func (h *H) aiModels(c *gin.Context) {
	var list []model.AIModel
	q := h.DB.Order("id")
	if n := c.Query("nav1"); n != "" {
		q = q.Where("nav1 = ?", n)
	}
	q.Find(&list)
	resp.OK(c, list)
}

func (h *H) catalog(scope []uint) ai.Catalog {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	var ps []model.Plant
	h.DB.Where("id IN ?", scope).Find(&ps)
	cat := ai.Catalog{}
	for _, d := range defs {
		cat.Metrics = append(cat.Metrics, ai.MetricDesc{Code: d.Code, Name: d.Name, Unit: d.Unit, Synonyms: d.Synonyms})
	}
	// 长名称优先匹配，避免“进水氨氮”被“氨氮”误吞
	sort.Slice(cat.Metrics, func(i, j int) bool { return len(cat.Metrics[i].Name) > len(cat.Metrics[j].Name) })
	for _, p := range ps {
		cat.Plants = append(cat.Plants, ai.PlantDesc{ID: p.ID, Name: p.Name, Short: p.ShortName})
	}
	return cat
}

func (h *H) aiAsk(c *gin.Context) {
	var in struct{ Question string }
	c.ShouldBindJSON(&in)
	sc := mw.Get(c)
	q, _, err := h.AI.Parse(c, in.Question, h.catalog(sc.PlantIDs))
	if err != nil {
		resp.OK(c, gin.H{"answer": err.Error(), "engine": h.AI.DisplayName()})
		return
	}
	r, err := h.run(q, sc.PlantIDs)
	if err != nil {
		resp.OK(c, gin.H{"answer": "查询未通过校验：" + err.Error(), "dsl": q, "engine": h.AI.DisplayName()})
		return
	}
	resp.OK(c, gin.H{"answer": ai.Narrate(r), "dsl": r.Query, "result": r, "engine": h.AI.DisplayName()})
}

func (h *H) reportList(c *gin.Context) {
	var list []model.ReportTemplate
	h.DB.Order("id desc").Find(&list)
	resp.OK(c, list)
}

func (h *H) reportSave(c *gin.Context) {
	var t model.ReportTemplate
	c.ShouldBindJSON(&t)
	var q dsl.Query
	if json.Unmarshal([]byte(t.DSL), &q) != nil {
		resp.Fail(c, 400, "DSL 非法")
		return
	}
	var u model.User
	h.DB.First(&u, mw.Get(c).UserID)
	t.ID, t.Creator = 0, u.Name
	h.DB.Create(&t)
	resp.OK(c, t)
}

func (h *H) reportRun(c *gin.Context) {
	var t model.ReportTemplate
	if h.DB.First(&t, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "模板不存在")
		return
	}
	var q dsl.Query
	json.Unmarshal([]byte(t.DSL), &q)
	q.PlantIDs = nil // 按当前用户视角重新取数
	r, err := h.run(q, mw.Get(c).PlantIDs)
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	resp.OK(c, gin.H{"template": t, "result": r})
}
