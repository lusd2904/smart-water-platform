// AI 中枢扩展接口（T11）：问数（越权识别）、预置报表、页面生成、智能体研判、视觉算法、预测优化、AI 助手、知识库。
// 原则：大模型只输出结构化 DSL / 页面 JSON / 意图，不写 SQL；所有取数按 mw.Get(c).PlantIDs 过滤；写操作只生成草稿，需人工确认。
package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		h.aiLoadLimits()
		h.DB.AutoMigrate(&AIGenPage{}, &aiReportTemplate{}, &AIKnowledge{}, &AIVisionAlgo{}, &AICamera{}, &AIVisionEvent{}, &AIAgentReport{})
		if h.DemoSeedEnabled() {
			h.aiSeedStatic()
		}
		a.GET("/ai/engine", h.aiEngine)
		a.POST("/ai/query", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiQuery)
		a.POST("/ai/reports/init", mw.RequirePerm(h.DB, "report.save"), h.aiReportInit)
		a.POST("/ai/reports/:id/exec", h.aiReportExec)
		a.DELETE("/ai/reports/:id", mw.RequirePerm(h.DB, "report.save"), h.aiReportDelete)
		a.GET("/ai/agent/alarms/:id", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiAgentAnalyze)
		a.POST("/ai/agent/alarms/:id/sign", mw.RequirePerm(h.DB, "workorder.approve"), h.aiAgentSign)
		a.GET("/ai/agent/reports", h.aiAgentReports)
		a.POST("/ai/page/gen", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiPageGen)
		a.GET("/ai/pages", h.aiPageList)
		a.POST("/ai/pages", mw.RequirePerm(h.DB, "report.save"), h.aiPageSave)
		a.DELETE("/ai/pages/:id", mw.RequirePerm(h.DB, "report.save"), h.aiPageDelete)
		a.GET("/ai/knowledge", h.aiKnowledge)
		a.GET("/ai/vision/overview", h.aiVisionOverview)
		a.GET("/ai/vision/events", h.aiVisionEvents)
		a.PATCH("/ai/vision/events/:id", mw.RequireAnyPerm(h.DB, "workorder.approve", "workorder.handle"), h.aiVisionEventUpdate)
		a.GET("/ai/predict/accuracy", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiPredictAccuracy)
		a.GET("/ai/predict/:plantId", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiPredict)
		a.POST("/ai/assistant/chat", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiAssistant)
	})
}

// aiLoadLimits 把语义层的排放限值交给结论生成，用于“是否达标”判断
func (h *H) aiLoadLimits() {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	lim := map[string]float64{}
	for _, d := range defs {
		if d.Limit > 0 {
			lim[d.Code] = d.Limit
		}
	}
	ai.Limits = lim
}

// ---------- 智能报表 ----------

var aiPresetReports = []struct {
	Name, Prompt string
	Q            dsl.Query
}{
	{"【日报】各厂水量电耗日报", "昨天各厂处理水量、用电量与吨水电耗",
		dsl.Query{Metrics: []string{"inflow", "power"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "yesterday"}, Order: &dsl.Order{By: "inflow", Desc: true}, Chart: "bar", Title: "各厂水量电耗日报"}},
	{"【周报】出水水质达标周报", "近7天各厂出水COD、氨氮、总氮、总磷平均值及达标情况",
		dsl.Query{Metrics: []string{"cod_out", "nh3_out", "tn_out", "tp_out"}, Agg: "avg", GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Chart: "table", Title: "出水水质达标周报"}},
	{"【月报】药剂投加月报", "本月各厂除磷剂与碳源投加量",
		dsl.Query{Metrics: []string{"pac", "carbon"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "this_month"}, Order: &dsl.Order{By: "pac", Desc: true}, Chart: "bar", Title: "药剂投加月报"}},
}

// aiReportInit 幂等：缺哪个预置模板就补哪个
func (h *H) aiReportInit(c *gin.Context) {
	created := 0
	for _, p := range aiPresetReports {
		var n int64
		h.DB.Model(&model.ReportTemplate{}).Where("name = ?", p.Name).Count(&n)
		if n > 0 {
			continue
		}
		b, _ := json.Marshal(p.Q)
		if err := h.DB.Create(&model.ReportTemplate{Name: p.Name, Prompt: p.Prompt, DSL: string(b), Creator: "系统预置"}).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "初始化预置报表失败")
			return
		}
		created++
	}
	h.recordAudit(c, "ai.report.init", c.Request.URL.Path, fmt.Sprintf("初始化预置报表模板（新增 %d 个）", created), http.StatusOK)
	resp.OK(c, gin.H{"created": created})
}

// aiReportTemplate extends the shared report template table with stable ownership.
// Keeping this local avoids changing the shared model API while AutoMigrate adds
// nullable-in-practice zero-value columns for existing records.
type aiReportTemplate struct {
	model.ReportTemplate
	CreatorID uint `json:"creatorId"`
	OrgID     uint `json:"orgId"`
}

func (aiReportTemplate) TableName() string { return "report_templates" }

func aiGroupAdmin(sc *mw.Scope) bool {
	return sc != nil && sc.Role == "admin"
}

func aiCanDeleteOwned(creatorID, orgID uint, sc *mw.Scope) bool {
	if sc == nil {
		return false
	}
	if creatorID == 0 {
		return aiGroupAdmin(sc) && orgID != 0 && orgID == sc.Org.ID
	}
	if aiGroupAdmin(sc) {
		return true
	}
	if orgID == 0 || orgID != sc.Org.ID {
		return false
	}
	return creatorID == sc.UserID
}

func (h *H) aiReportDelete(c *gin.Context) {
	var t aiReportTemplate
	if h.DB.First(&t, c.Param("id")).Error != nil {
		resp.Fail(c, 404, "模板不存在")
		return
	}
	if t.Creator == "系统预置" {
		resp.Fail(c, 400, "系统预置模板不可删除")
		return
	}
	if !aiCanDeleteOwned(t.CreatorID, t.OrgID, mw.Get(c)) {
		resp.Fail(c, 403, "无权删除其他组织或其他用户的报表模板")
		return
	}
	if err := h.DB.Delete(&t).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "删除报表模板失败")
		return
	}
	h.recordAudit(c, "ai.report.delete", c.Request.URL.Path, fmt.Sprintf("删除报表模板 #%d（%s）", t.ID, t.Name), http.StatusOK)
	resp.OK(c, nil)
}

// aiReportExec 运行模板：模板里指定了厂站则取其与当前权限的交集，未指定则按当前视角全部厂站
func (h *H) aiReportExec(c *gin.Context) {
	sc := mw.Get(c)
	var t model.ReportTemplate
	if h.DB.First(&t, c.Param("id")).Error != nil {
		resp.Fail(c, http.StatusNotFound, "模板不存在")
		return
	}
	if !h.canAccessReportTemplate(sc, t) {
		resp.Fail(c, http.StatusForbidden, "无权访问该报表模板")
		return
	}
	var q dsl.Query
	if json.Unmarshal([]byte(t.DSL), &q) != nil {
		resp.Fail(c, http.StatusBadRequest, "模板 DSL 非法")
		return
	}
	scope := sc.PlantIDs
	in := map[uint]bool{}
	for _, id := range scope {
		in[id] = true
	}
	var ids []uint
	for _, id := range q.PlantIDs {
		if in[id] {
			ids = append(ids, id)
		}
	}
	if len(q.PlantIDs) > 0 && len(ids) == 0 {
		resp.Fail(c, 403, "当前视角下无权查看该模板指定的厂站")
		return
	}
	q.PlantIDs = ids
	if q.TimeRange.Preset != "" { // 相对时间：每次运行重新计算
		q.TimeRange.Start, q.TimeRange.End = time.Time{}, time.Time{}
	}
	r, err := h.run(q, scope)
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	resp.OK(c, gin.H{"template": t, "result": r, "answer": ai.Narrate(r)})
}

// ---------- 智能体研判 ----------

type aiEvidence struct {
	Type   string   `json:"type"` // metric|model|doc|rule
	Ref    string   `json:"ref"`
	Desc   string   `json:"desc"`
	Name   string   `json:"name,omitempty"`
	Detail string   `json:"detail,omitempty"`
	Score  *float64 `json:"score,omitempty"`
}

type aiMetricStat struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Unit    string   `json:"unit"`
	Limit   float64  `json:"limit"`
	Latest  float64  `json:"latest"`
	Avg24   float64  `json:"avg24"`
	Base    float64  `json:"base"` // 近30天均值
	Std     float64  `json:"std"`
	Z       float64  `json:"z"`
	Trend   string   `json:"trend"`
	Series  [][2]any `json:"series"` // 近72小时
	Comment string   `json:"comment"`
}

type aiPlaybook struct {
	metrics  []string
	models   []string
	docs     [][2]string
	woType   string
	steps    []string
	reason   string
	assignee string
}

var aiPlaybooks = map[string]aiPlaybook{
	"水质": {[]string{"tn_out", "nh3_in", "do_avg", "carbon"}, []string{"M008", "M016", "M013"},
		[][2]string{{"运行规程4.3.2", "生物池好氧段DO宜控制在1.5～2.5mg/L，缺氧段≤0.5mg/L"}, {"GB18918-2002 / 地标准IV类", "出水总氮限值10mg/L、氨氮1.5mg/L"}},
		"工艺调整", []string{"碳源（乙酸钠）投加量提高约15%，持续观察2小时出水TN", "内回流比由200%调至250%，强化反硝化", "核查进水TN在线仪表与化验值偏差，排除仪表漂移", "如2小时内TN仍上升，启动超标应急预案并上报"},
		"进水负荷上升叠加碳源不足，反硝化能力不够，模型预测出水TN逼近限值", "工艺工程师"},
	"能耗": {[]string{"power", "inflow", "do_avg"}, []string{"M024", "M011"},
		[][2]string{{"节能运行指引2.1", "吨水电耗基准0.25～0.30kWh/m³，超出基准10%需开展节能诊断"}, {"运行规程4.3.2", "好氧段DO宜控制在1.5～2.5mg/L"}},
		"工艺调整", []string{"启用精确曝气模型，按氨氮前馈下调DO设定值至1.8mg/L", "检查鼓风机导叶开度与管网压力，排查曝气头堵塞", "错峰调度提升泵组，避开峰电时段", "一周后复核吨水电耗是否回到基准区间"},
		"处理水量相对平稳而用电量上升，DO长期高于控制区间，判断为曝气过量导致单耗偏高", "运行班组"},
	"设备": {[]string{"power", "do_avg", "inflow"}, []string{"M018", "M019", "M020"},
		[][2]string{{"设备维护规程3.2", "鼓风机轴承振动速度≥7.1mm/s 需停机检查"}, {"维修案例库#B-0312", "同型号鼓风机轴承润滑不良导致振动升高，更换轴承后恢复"}},
		"维修", []string{"切换至备用鼓风机运行，保证供气不中断", "检查2#鼓风机轴承润滑与温升，必要时更换轴承", "复测振动频谱，确认是否存在不对中或叶轮不平衡", "维修完成后更新设备健康档案"},
		"振动特征与历史轴承故障案例相似度高，PHM模型给出剩余寿命下降预警", "设备维修班"},
	"排水户": {[]string{"cod_in", "nh3_in", "inflow"}, []string{"M009", "M006"},
		[][2]string{{"排水许可管理办法第十八条", "排水户应按许可要求排放，不得超标或偷排"}, {"纳管标准GB/T 31962", "COD纳管限值500mg/L"}},
		"巡检", []string{"派排水执法巡查组夜间突击检查该排水户出口", "采集水样留证并送检", "调阅排水户在线监测与视频记录", "核实后依法下达整改通知书"},
		"夜间出口COD显著偏离日常曲线，同时下游厂站进水COD出现同步抬升，存在偷排嫌疑", "排水巡查组"},
	"管网": {[]string{"inflow", "cod_in"}, []string{"M006"},
		[][2]string{{"管网养护规程5.1", "管道淤积深度超过管径1/4需安排疏通"}},
		"巡检", []string{"安排CCTV检测确认淤积段落", "对淤积管段进行高压射流疏通", "雨前复核检查井液位"},
		"液位持续偏高且流速下降，判断为管段淤积导致过流能力下降", "管网养护班"},
	"排口": {[]string{"inflow", "cod_in"}, []string{"M006"},
		[][2]string{{"排口管理办法第七条", "旱天排口不得出流，发现出流需24小时内溯源"}},
		"巡检", []string{"现场核查排口出流情况并取样", "沿上游管网溯源排查混接点", "形成混接整改清单"},
		"旱天出现持续出流，判断上游存在雨污混接或管道渗漏", "管网养护班"},
}

var aiDocs = map[string]string{
	"运行规程4.3.2": "生物池好氧段DO宜控制在1.5～2.5mg/L，缺氧段≤0.5mg/L",
}

func aiStd(xs []float64) (mean, std float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	for _, x := range xs {
		mean += x
	}
	mean /= float64(len(xs))
	for _, x := range xs {
		std += (x - mean) * (x - mean)
	}
	return mean, math.Sqrt(std / float64(len(xs)))
}

func aiR(v float64) float64 { return math.Round(v*1000) / 1000 }

func (h *H) aiAgentAnalyze(c *gin.Context) {
	sc := mw.Get(c)
	tr := &aiTracer{t: time.Now()}
	var al model.Alarm
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&al).Error != nil {
		resp.Fail(c, 404, "预警不存在或无权查看")
		return
	}
	al.PlantName = h.plantNames([]uint{al.PlantID})[al.PlantID]
	pb, ok := aiPlaybooks[al.Category]
	if !ok {
		pb = aiPlaybooks["水质"]
	}
	agentName := aiAgentNames[al.Category]
	if agentName == "" {
		agentName = "运行研判智能体"
	}
	mm := h.metricMap()
	var defs []model.MetricDef
	h.DB.Find(&defs)
	limits := map[string]float64{}
	for _, d := range defs {
		limits[d.Code] = d.Limit
	}

	// 证据 1：预警自带证据引用（Evidence JSON）
	var raw []aiEvidence
	json.Unmarshal([]byte(al.Evidence), &raw)
	metricCodes := append([]string{}, pb.metrics...)
	modelCodes := append([]string{}, pb.models...)
	seenM := map[string]bool{}
	for _, m := range metricCodes {
		seenM[m] = true
	}
	for _, e := range raw {
		if e.Type == "metric" && (al.Category == "水质" || al.Category == "能耗") && !seenM[e.Ref] && mm[e.Ref].Code != "" {
			metricCodes = append(metricCodes, e.Ref)
			seenM[e.Ref] = true
		}
		if e.Type == "model" {
			modelCodes = append(modelCodes, e.Ref)
		}
	}
	if len(metricCodes) > 4 {
		metricCodes = metricCodes[:4]
	}
	tr.step("plan", "任务规划", fmt.Sprintf("识别为「%s」，调度 %s", al.Category+"类预警", agentName),
		fmt.Sprintf("拆解为 取数(%d 项指标) → 模型 → 知识 → 推理 → 建议", len(metricCodes)))

	// 证据 2：相关指标曲线与统计（近72小时 vs 近30天基线）
	end := time.Now()
	var stats []aiMetricStat
	for _, code := range metricCodes {
		mi := mm[code]
		pts, _ := h.TS.Series(al.PlantID, code, end.Add(-30*24*time.Hour), end)
		if len(pts) == 0 {
			continue
		}
		var all, last24 []float64
		ser := [][2]any{}
		daySum, dayN := map[string]float64{}, map[string]int{}
		for _, p := range pts {
			all = append(all, p.Value)
			if p.TS.Before(end.Add(-24 * time.Hour)) {
				k := p.TS.Format("2006-01-02")
				daySum[k] += p.Value
				dayN[k]++
			}
			if p.TS.After(end.Add(-24 * time.Hour)) {
				last24 = append(last24, p.Value)
			}
			if p.TS.After(end.Add(-72 * time.Hour)) {
				ser = append(ser, [2]any{p.TS.Format("01-02 15:04"), aiR(p.Value)})
			}
		}
		// 基线：近30天日均值的均值与标准差（与近24h均值同尺度比较）
		var daily []float64
		for k, v := range daySum {
			if dayN[k] >= 12 {
				daily = append(daily, v/float64(dayN[k]))
			}
		}
		base, std := aiStd(daily)
		if len(daily) < 3 {
			base, std = aiStd(all)
		}
		a24, _ := aiStd(last24)
		if len(last24) == 0 {
			a24 = all[len(all)-1]
		}
		st := aiMetricStat{Code: code, Name: mi.Name, Unit: mi.Unit, Limit: limits[code], Latest: aiR(all[len(all)-1]), Avg24: aiR(a24), Base: aiR(base), Std: aiR(std), Series: ser}
		if std > 0 {
			st.Z = math.Round((a24-base)/std*100) / 100
		}
		switch {
		case st.Z >= 0.8:
			st.Trend = "up"
			st.Comment = fmt.Sprintf("近24h均值 %s%s，高于30天基线 %s（+%.1fσ）", ai.FmtNum(a24), mi.Unit, ai.FmtNum(base), st.Z)
		case st.Z <= -0.8:
			st.Trend = "down"
			st.Comment = fmt.Sprintf("近24h均值 %s%s，低于30天基线 %s（%.1fσ）", ai.FmtNum(a24), mi.Unit, ai.FmtNum(base), st.Z)
		default:
			st.Trend = "flat"
			st.Comment = fmt.Sprintf("近24h均值 %s%s，与30天基线 %s 基本一致", ai.FmtNum(a24), mi.Unit, ai.FmtNum(base))
		}
		if st.Limit > 0 {
			st.Comment += fmt.Sprintf("；最新值为限值的 %.0f%%", st.Latest/st.Limit*100)
		}
		stats = append(stats, st)
	}
	tr.step("tool", "问数工具 metrics.series", fmt.Sprintf("%s 近30天 %s", al.PlantName, strings.Join(metricCodes, ",")),
		fmt.Sprintf("返回 %d 条曲线，计算近24h均值与30天日均基线偏离（σ）", len(stats)))

	// 证据 3：模型与知识
	var evid []aiEvidence
	for _, e := range raw {
		if e.Type == "metric" {
			e.Name = mm[e.Ref].Name
			for _, s := range stats {
				if s.Code == e.Ref {
					e.Detail = s.Comment
				}
			}
			evid = append(evid, e)
		}
	}
	seen := map[string]bool{}
	var confidence float64
	for _, code := range modelCodes {
		if seen[code] {
			continue
		}
		seen[code] = true
		var m model.AIModel
		if h.DB.Where("code = ?", code).First(&m).Error != nil {
			continue
		}
		e := aiEvidence{Type: "model", Ref: m.Code, Name: m.Name, Desc: m.Scene, Detail: fmt.Sprintf("%s · 输出：%s", m.Algorithm, m.Outputs)}
		if m.Accuracy > 0 {
			acc := m.Accuracy
			e.Score = &acc
			confidence = math.Max(confidence, acc)
		}
		evid = append(evid, e)
	}
	tr.step("tool", "模型仓 model.lookup", strings.Join(modelCodes, ","), fmt.Sprintf("关联模型最高准确率 %.0f%%", confidence*100))
	seenDoc := map[string]bool{}
	for _, e := range raw {
		if e.Type == "doc" {
			seenDoc[e.Ref] = true
			e.Detail = aiDocs[e.Ref]
			for _, d := range pb.docs {
				if d[0] == e.Ref {
					e.Detail = d[1]
				}
			}
			evid = append(evid, e)
		}
	}
	for _, d := range pb.docs {
		if !seenDoc[d[0]] {
			evid = append(evid, aiEvidence{Type: "doc", Ref: d[0], Desc: "知识库条款", Detail: d[1]})
		}
	}

	tr.step("tool", "知识库 kb.search", al.Category+" "+al.Title, fmt.Sprintf("命中 %d 条规程/标准条款", len(pb.docs)))
	// 证据 4：设备台账（设备类预警按标题关键词匹配设备）
	if al.Category == "设备" {
		kw := "鼓风机"
		for _, k := range []string{"鼓风机", "水泵", "提升泵", "搅拌器", "加药泵", "离心机", "脱水机"} {
			if strings.Contains(al.Title, k) {
				kw = k
				break
			}
		}
		var devs []model.Device
		h.DB.Where("plant_id = ? AND name LIKE ?", al.PlantID, "%"+kw+"%").Order("health").Limit(3).Find(&devs)
		for _, d := range devs {
			hv := d.Health / 100
			evid = append(evid, aiEvidence{Type: "device", Ref: d.Code, Name: d.Name, Desc: "设备台账",
				Detail: fmt.Sprintf("健康度 %.1f，状态 %s，累计运行 %.0f 小时", d.Health, map[string]string{"running": "运行", "stopped": "备用", "fault": "故障", "maintain": "检修"}[d.Status], d.RunHours), Score: &hv})
		}
	}

	// 证据 5：历史相似事件（同厂同类同标题，已闭环的处置经验）
	var simTotal, simClosed int64
	h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND category = ? AND title = ? AND id <> ?", sc.PlantIDs, al.Category, al.Title, al.ID).Count(&simTotal)
	h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND category = ? AND title = ? AND id <> ? AND status = 'closed'", sc.PlantIDs, al.Category, al.Title, al.ID).Count(&simClosed)
	if simTotal > 0 {
		evid = append(evid, aiEvidence{Type: "case", Ref: "事件库", Name: "历史相似事件", Desc: "案例沉淀",
			Detail: fmt.Sprintf("当前视角近期同类「%s」事件 %d 起，已闭环 %d 起，处置经验已纳入建议", al.Title, simTotal, simClosed)})
	}
	tr.step("tool", "事件库 case.similar", al.Title, fmt.Sprintf("相似事件 %d 起，已闭环 %d 起", simTotal, simClosed))

	// 推理
	var abn []string
	for _, s := range stats {
		if s.Trend != "flat" {
			dir := "偏高"
			if s.Trend == "down" {
				dir = "偏低"
			}
			abn = append(abn, fmt.Sprintf("%s%s（%+.1fσ）", s.Name, dir, s.Z))
		}
	}
	reason := []string{fmt.Sprintf("预警事实：%s", al.Content)}
	if len(abn) > 0 {
		reason = append(reason, "数据佐证："+strings.Join(abn, "、")+"，相对30天日均基线出现偏离，作为关联因素纳入研判。")
	} else {
		reason = append(reason, "数据佐证：关联工艺指标近24小时仍处于历史正常区间（偏离<0.8σ），异常主要来自预警源头信号（模型预测/现场传感），尚未传导至全厂运行指标，属早期预警，建议尽快现场核实。")
	}
	reason = append(reason, "综合判断："+pb.reason+"。")
	if confidence == 0 {
		confidence = 0.8
	}
	// 置信度：模型准确率 × 数据佐证强度
	support := 0.85
	if len(abn) > 0 {
		support = math.Min(1, 0.9+0.03*float64(len(abn)))
	}
	conf := math.Round(confidence*support*100) / 100
	tr.step("reason", "推理与评分", fmt.Sprintf("%d 项指标偏离", len(abn)), fmt.Sprintf("综合置信度 %.0f%%", conf*100))

	// 规则评分（0-100）：数据偏离度、模型置信、知识匹配、证据完整度
	maxZ := 0.0
	for _, s := range stats {
		maxZ = math.Max(maxZ, math.Abs(s.Z))
	}
	types := map[string]bool{}
	for _, e := range evid {
		types[e.Type] = true
	}
	scores := []gin.H{
		{"name": "数据偏离度", "score": math.Round(math.Min(100, 40+maxZ*20)), "desc": fmt.Sprintf("关联指标最大偏离 %.1fσ", maxZ)},
		{"name": "模型置信", "score": math.Round(confidence * 100), "desc": "关联模型评估准确率"},
		{"name": "知识匹配", "score": math.Round(math.Min(100, 60+float64(len(pb.docs))*15)), "desc": fmt.Sprintf("规程/标准条款 %d 条", len(pb.docs))},
		{"name": "证据完整度", "score": math.Round(math.Min(100, float64(len(types))/5*100)), "desc": fmt.Sprintf("证据类型 %d / 5（指标、模型、知识、设备、案例）", len(types))},
	}

	observe := []string{
		fmt.Sprintf("%s · %s · %s", al.PlantName, al.Category, map[int]string{1: "紧急", 2: "重要", 3: "一般"}[al.Level]),
		fmt.Sprintf("触发时间 %s，当前状态：%s", al.CreatedAt.In(time.FixedZone("CST", 8*3600)).Format("01-02 15:04"), map[string]string{"open": "未处理", "ack": "已确认", "closed": "已关闭"}[al.Status]),
		al.Title + "：" + al.Content,
	}
	prio := al.Level
	if prio < 1 || prio > 3 {
		prio = 2
	}
	due := time.Now().Add(map[int]time.Duration{1: 4 * time.Hour, 2: 24 * time.Hour, 3: 72 * time.Hour}[prio])
	content := "【研判结论】" + pb.reason + "。\n【处置建议】\n"
	for i, s := range pb.steps {
		content += fmt.Sprintf("%d. %s\n", i+1, s)
	}
	content += fmt.Sprintf("【依据】预警#%d；置信度 %.0f%%", al.ID, conf*100)
	resp.OK(c, gin.H{
		"alarm":      al,
		"observe":    observe,
		"metrics":    stats,
		"evidence":   evid,
		"reasoning":  reason,
		"conclusion": pb.reason,
		"confidence": conf,
		"advice":     pb.steps,
		"draft": gin.H{"plantId": al.PlantID, "alarmId": al.ID, "type": pb.woType, "title": "[AI研判] " + al.PlantName + " " + al.Title,
			"content": content, "priority": prio, "assignee": pb.assignee, "dueAt": due, "fromAi": true, "status": "draft"},
		"engine":    h.AI.DisplayName(),
		"agent":     agentName,
		"trace":     append(tr.steps, gin.H{"kind": "advice", "name": "生成建议与工单草稿", "args": pb.woType, "summary": fmt.Sprintf("%d 条处置建议，工单草稿待人工确认", len(pb.steps)), "ms": tr.ms()}),
		"scores":    scores,
		"elapsedMs": time.Since(tr.t).Milliseconds(),
	})
}

// =====================================================================
// 通用：执行轨迹、引擎信息、问数（越权识别 + 置信度 + 建议）
// =====================================================================

type aiTracer struct {
	t     time.Time
	last  time.Time
	steps []gin.H
}

func (tr *aiTracer) ms() int64 {
	if tr.last.IsZero() {
		tr.last = tr.t
	}
	d := time.Since(tr.last).Milliseconds()
	tr.last = time.Now()
	return d
}

// step 记录一次工具调用 / 推理步骤（真实耗时）
func (tr *aiTracer) step(kind, name, args, summary string) {
	tr.steps = append(tr.steps, gin.H{"kind": kind, "name": name, "args": args, "summary": summary, "ms": tr.ms()})
}

var aiAgentNames = map[string]string{
	"水质": "出水超标研判智能体", "设备": "设备诊断智能体", "能耗": "节能降耗诊断智能体", "排水户": "偷排研判智能体",
	"管网": "溢流分析智能体", "排口": "排口溯源智能体", "工艺": "运行分析智能体", "安全": "安全事件复盘智能体",
}

var aiCST = time.FixedZone("CST", 8*3600)

func (h *H) aiEngine(c *gin.Context) {
	mode := "规则引擎兜底"
	if h.AI.LLMEnabled() {
		mode = "大模型在线"
	}
	resp.OK(c, gin.H{"name": h.AI.DisplayName(), "llm": h.AI.LLMEnabled(), "mode": mode})
}

// aiFullCatalog 全部厂站目录：只用于识别“问到了哪些厂”，以便对越权厂站给出明确提示；取数仍只在权限内
func (h *H) aiFullCatalog() ai.Catalog {
	var ids []uint
	h.DB.Model(&model.Plant{}).Pluck("id", &ids)
	return h.catalog(ids)
}

func aiScopeNames(h *H, scope []uint) string {
	names := h.plantNames(scope)
	var ns []string
	for _, id := range scope {
		ns = append(ns, names[id])
	}
	if len(ns) > 4 {
		return fmt.Sprintf("%s 等 %d 座厂", strings.Join(ns[:4], "、"), len(ns))
	}
	return strings.Join(ns, "、")
}

// aiAskCore 问数核心：越权识别 → 跨域问数路由 → 解析（大模型/规则）→ 校验取数 → 结论 + 依据 + 置信度 + 建议
func (h *H) aiAskCore(c *gin.Context, question string) gin.H {
	sc := mw.Get(c)
	full := h.aiFullCatalog()
	if out := ai.OutOfScope(ai.MatchPlants(question, full), sc.PlantIDs, full); len(out) > 0 {
		return gin.H{"answer": fmt.Sprintf("当前视角无权查看%s的数据（数据权限范围：%s）。如需查看请切换组织或联系管理员授权。", strings.Join(out, "、"), aiScopeNames(h, sc.PlantIDs)),
			"denied": true, "engine": h.AI.DisplayName()}
	}
	if cross, ok := h.aiTryCrossDomainAsk(c, question); ok {
		return cross
	}
	cat := ai.ScopeCatalog(full, sc.PlantIDs)
	q, mode, err := h.AI.Parse(c, question, cat)
	if err != nil {
		return gin.H{"answer": err.Error(), "engine": h.AI.DisplayName(), "mode": mode}
	}
	r, err := h.run(q, sc.PlantIDs)
	if err != nil {
		return gin.H{"answer": "查询未通过校验：" + err.Error(), "dsl": q, "engine": h.AI.DisplayName(), "mode": mode}
	}
	names := h.plantNames(r.Query.PlantIDs)
	return gin.H{"answer": ai.Narrate(r), "dsl": r.Query, "result": r, "engine": h.AI.DisplayName(), "mode": mode,
		"confidence": ai.ParseConfidence(question, q, mode), "followUps": ai.FollowUps(r.Query, r, names), "advice": ai.AskAdvice(r, ai.Limits)}
}

func (h *H) aiQuery(c *gin.Context) {
	var in struct{ Question string }
	c.ShouldBindJSON(&in)
	if strings.TrimSpace(in.Question) == "" {
		resp.Fail(c, http.StatusBadRequest, "问题不能为空")
		return
	}
	res := h.aiAskWithT47Guards(c, in.Question)
	h.recordAudit(c, "ai.query", c.Request.URL.Path, "AI 指标问数", http.StatusOK)
	resp.OK(c, res)
}

// =====================================================================
// 页面生成（5.4）：一句话 → 页面 JSON（组件绑定 DSL）→ 逐组件校验 → 保存 gen_pages
// =====================================================================

// AIGenPage 生成的页面配置（保存的是页面 JSON + 组件 DSL，不含 SQL）
type AIGenPage struct {
	model.Base
	Name      string `gorm:"size:128" json:"name"`
	Prompt    string `gorm:"type:text" json:"prompt"`
	Spec      string `gorm:"type:text" json:"spec"`
	Creator   string `gorm:"size:64" json:"creator"`
	CreatorID uint   `json:"creatorId"`
	OrgID     uint   `json:"orgId"`
	IsPublic  bool   `json:"isPublic"`
	Comps     int    `json:"comps"`
}

func (AIGenPage) TableName() string { return "gen_pages" }

// aiCheckSpec 逐组件校验 DSL（指标在语义层 + 厂站在权限内 + 时间范围合法）
func (h *H) aiCheckSpec(sp *ai.PageSpec, scope []uint) []gin.H {
	mm := h.metricMap()
	var checks []gin.H
	for _, comp := range sp.Components {
		q := comp.DSL
		err := q.Validate(mm, scope)
		ck := gin.H{"id": comp.ID, "title": comp.Title, "ok": err == nil}
		if err != nil {
			ck["msg"] = err.Error()
		} else {
			var ns []string
			for _, m := range q.Metrics {
				ns = append(ns, mm[m].Name)
			}
			ck["msg"] = fmt.Sprintf("%s · %s · %d 座厂站", strings.Join(ns, "、"), ai.RangeLabel(comp.DSL.TimeRange), len(q.PlantIDs))
		}
		checks = append(checks, ck)
	}
	return checks
}

func (h *H) aiPageGen(c *gin.Context) {
	var in struct{ Prompt string }
	c.ShouldBindJSON(&in)
	sc := mw.Get(c)
	full := h.aiFullCatalog()
	if out := ai.OutOfScope(ai.MatchPlants(in.Prompt, full), sc.PlantIDs, full); len(out) > 0 {
		resp.Fail(c, 403, fmt.Sprintf("当前视角无权查看%s的数据（数据权限范围：%s）", strings.Join(out, "、"), aiScopeNames(h, sc.PlantIDs)))
		return
	}
	t0 := time.Now()
	sp, mode, err := h.AI.GenPage(c, in.Prompt, ai.ScopeCatalog(full, sc.PlantIDs))
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	checks := h.aiCheckSpec(&sp, sc.PlantIDs)
	okN := 0
	for _, ck := range checks {
		if ck["ok"] == true {
			okN++
		}
	}
	h.recordAudit(c, "ai.page.gen", c.Request.URL.Path, fmt.Sprintf("AI 生成页面草稿（方式=%s，组件=%d）", mode, len(sp.Components)), http.StatusOK)
	resp.OK(c, gin.H{"spec": sp, "mode": mode, "checks": checks, "engine": h.AI.DisplayName(), "ms": time.Since(t0).Milliseconds(),
		"confidence": math.Round((0.8+0.15*float64(okN)/math.Max(1, float64(len(checks))))*100) / 100})
}

func aiSpecPlants(spec string) []uint {
	var sp ai.PageSpec
	json.Unmarshal([]byte(spec), &sp)
	var ids []uint
	for _, comp := range sp.Components {
		ids = append(ids, comp.DSL.PlantIDs...)
	}
	return ids
}

func aiPageVisible(p AIGenPage, orgPath string, sc *mw.Scope) bool {
	if sc == nil || len(sc.PlantIDs) == 0 {
		return false
	}
	if !p.IsPublic && (p.OrgID == 0 || orgPath == "" || !strings.HasPrefix(orgPath, sc.Org.Path)) {
		return false
	}
	allowed := make(map[uint]bool, len(sc.PlantIDs))
	for _, id := range sc.PlantIDs {
		allowed[id] = true
	}
	for _, id := range aiSpecPlants(p.Spec) {
		if !allowed[id] {
			return false
		}
	}
	return true
}

// aiPageList requires an owning org or an explicit public marker; plant bindings
// are independently checked against the current user's PlantIDs.
func (h *H) aiPageList(c *gin.Context) {
	sc := mw.Get(c)
	var list []AIGenPage
	h.DB.Order("id desc").Limit(100).Find(&list)
	orgIDs := make([]uint, 0, len(list))
	for _, p := range list {
		if p.OrgID != 0 {
			orgIDs = append(orgIDs, p.OrgID)
		}
	}
	paths := map[uint]string{}
	if len(orgIDs) > 0 {
		var orgs []model.Org
		h.DB.Select("id, path").Where("id IN ?", orgIDs).Find(&orgs)
		for _, org := range orgs {
			paths[org.ID] = org.Path
		}
	}
	out := []AIGenPage{}
	for _, p := range list {
		if aiPageVisible(p, paths[p.OrgID], sc) {
			out = append(out, p)
		}
	}
	resp.OK(c, out)
}

func (h *H) aiPageSave(c *gin.Context) {
	var in struct {
		ID     uint   `json:"id"`
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
		Spec   string `json:"spec"`
	}
	c.ShouldBindJSON(&in)
	var sp ai.PageSpec
	if json.Unmarshal([]byte(in.Spec), &sp) != nil || ai.NormalizePage(&sp) != nil {
		resp.Fail(c, 400, "页面配置非法")
		return
	}
	sc := mw.Get(c)
	for _, ck := range h.aiCheckSpec(&sp, sc.PlantIDs) {
		if ck["ok"] != true {
			resp.Fail(c, 400, fmt.Sprintf("组件「%v」校验未通过：%v", ck["title"], ck["msg"]))
			return
		}
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = sp.Title
	}
	sp.Title = in.Name
	b, _ := json.Marshal(sp)
	var u model.User
	h.DB.First(&u, sc.UserID)
	p := AIGenPage{Name: in.Name, Prompt: in.Prompt, Spec: string(b), Creator: u.Name, CreatorID: sc.UserID, OrgID: sc.Org.ID, Comps: len(sp.Components)}
	if err := h.DB.Create(&p).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存页面失败")
		return
	}
	h.recordAudit(c, "ai.page.save", c.Request.URL.Path, fmt.Sprintf("保存 AI 页面 #%d（%s）", p.ID, p.Name), http.StatusOK)
	resp.OK(c, p)
}

func (h *H) aiPageDelete(c *gin.Context) {
	var p AIGenPage
	if h.DB.First(&p, c.Param("id")).Error != nil {
		resp.Fail(c, http.StatusNotFound, "页面不存在")
		return
	}
	sc := mw.Get(c)
	if !aiCanDeleteOwned(p.CreatorID, p.OrgID, sc) {
		resp.Fail(c, http.StatusForbidden, "无权删除其他组织或其他用户的页面")
		return
	}
	if err := h.DB.Delete(&p).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "删除页面失败")
		return
	}
	h.recordAudit(c, "ai.page.delete", c.Request.URL.Path, fmt.Sprintf("删除 AI 页面 #%d（%s）", p.ID, p.Name), http.StatusOK)
	resp.OK(c, nil)
}

// =====================================================================
// 知识库（5.1 待完善项）：规程 / 手册 / 预案 / 标准 / 案例，关键词检索（RAG 二期接向量库）
// =====================================================================

type AIKnowledge struct {
	model.Base
	Code     string `gorm:"size:32;uniqueIndex" json:"code"`
	Title    string `gorm:"size:128" json:"title"`
	Category string `gorm:"size:16" json:"category"` // 规程|手册|预案|标准|案例
	Content  string `gorm:"type:text" json:"content"`
	Source   string `gorm:"size:128" json:"source"`
	Version  string `gorm:"size:32" json:"version"`
	Tags     string `gorm:"size:128" json:"tags"`
}

func (AIKnowledge) TableName() string { return "ai_knowledge" }

var aiKBSeed = []AIKnowledge{
	{Code: "KB-GC-001", Title: "污水处理厂运行规程·生物池运行控制", Category: "规程", Version: "V3.2", Source: "集团生产技术部《运行规程》4.3", Tags: "DO,曝气,生物池",
		Content: "4.3.2 生物池好氧段DO宜控制在1.5～2.5mg/L，缺氧段≤0.5mg/L，厌氧段≤0.2mg/L；MLSS宜控制在3000～4500mg/L；内回流比100%～300%，外回流比50%～100%。DO长期高于2.5mg/L应下调风量，避免过曝气与碳源浪费。"},
	{Code: "KB-GC-002", Title: "污水处理厂运行规程·化学除磷与碳源投加", Category: "规程", Version: "V3.2", Source: "集团生产技术部《运行规程》4.5", Tags: "PAC,碳源,总氮,总磷",
		Content: "出水TP达到限值70%时应提高除磷剂投加量，按Al/P摩尔比1.5～2.5调整；出水TN达到限值80%时提高碳源（乙酸钠）投加10%～20%，同时将内回流比提高至250%，2小时后复核出水。"},
	{Code: "KB-YA-001", Title: "出水总氮超标应急处置预案", Category: "预案", Version: "2026版", Source: "集团《水质超标应急预案》第3章", Tags: "总氮,超标,应急",
		Content: "触发条件：在线TN连续2小时≥限值90%或化验超标。处置：①立即增加碳源投加15%～30%；②提高内回流比；③核查在线仪表与化验偏差；④控制进水负荷，必要时调度上游泵站降频；⑤2小时内未好转上报生产技术部与环保主管部门。"},
	{Code: "KB-YA-002", Title: "进水水质冲击应急处置预案", Category: "预案", Version: "2026版", Source: "集团《水质超标应急预案》第4章", Tags: "进水,冲击,氨氮,COD",
		Content: "进水氨氮或COD超过设计值20%以上视为冲击负荷。处置：开启调蓄池削峰，提高好氧段DO至2.5mg/L，必要时投加应急碳源与除磷剂；排水执法组同步溯源可疑排水户。"},
	{Code: "KB-YA-003", Title: "有限空间作业与H2S中毒应急预案", Category: "预案", Version: "2025版", Source: "集团《安全生产应急预案》第6章", Tags: "安全,H2S,有限空间",
		Content: "有限空间作业必须先通风、再检测、后作业；H2S≥10ppm禁止进入。发生中毒时禁止盲目施救，佩戴正压式空气呼吸器后救援并立即拨打120。"},
	{Code: "KB-SC-001", Title: "罗茨/磁悬浮鼓风机维护手册", Category: "手册", Version: "2024", Source: "设备厂家维护手册（脱敏）", Tags: "鼓风机,振动,轴承",
		Content: "轴承振动速度有效值≤2.8mm/s为良好，2.8～4.5为注意，≥4.5报警，≥7.1mm/s应立即停机检查。轴承温升≤40K；润滑脂每2000运行小时补充一次。"},
	{Code: "KB-SC-002", Title: "潜污泵与提升泵运行维护手册", Category: "手册", Version: "2024", Source: "设备厂家维护手册（脱敏）", Tags: "水泵,潜污泵,电流",
		Content: "运行电流超过额定电流10%或绝缘电阻低于5MΩ应停机检修；叶轮缠绕导致电流波动时应反转冲洗或吊泵清理；备用泵每周轮换运行。"},
	{Code: "KB-SC-003", Title: "离心脱水机操作手册", Category: "手册", Version: "2023", Source: "设备厂家维护手册（脱敏）", Tags: "离心机,脱水,PAM",
		Content: "泥饼含水率目标≤80%；PAM投加量3～5kg/tDS；差速过高导致泥饼变稀，振动异常时检查螺旋磨损与转鼓平衡。"},
	{Code: "KB-BZ-001", Title: "城镇污水处理厂污染物排放标准 GB 18918-2002", Category: "标准", Version: "2002", Source: "国家标准", Tags: "排放标准,一级A",
		Content: "一级A标准：COD≤50mg/L，氨氮≤5(8)mg/L，TN≤15mg/L，TP≤0.5mg/L。苏州地区执行更严的地方标准（准IV类）。"},
	{Code: "KB-BZ-002", Title: "苏州市城镇污水处理厂主要水污染物排放限值（准IV类）", Category: "标准", Version: "2021", Source: "地方标准（演示口径）", Tags: "排放标准,准IV类,限值",
		Content: "COD≤30mg/L，氨氮≤1.5(3)mg/L，TN≤10mg/L，TP≤0.3mg/L。平台出水限值按此标准配置于指标语义层。"},
	{Code: "KB-BZ-003", Title: "污水排入城镇下水道水质标准 GB/T 31962-2015", Category: "标准", Version: "2015", Source: "国家标准", Tags: "纳管,排水户,COD",
		Content: "B级：COD≤500mg/L，氨氮≤45mg/L，TN≤70mg/L，TP≤8mg/L，pH 6.5～9.5。排水户超标或偷排按《城镇排水与污水处理条例》处罚。"},
	{Code: "KB-GC-003", Title: "排水管网养护技术规程", Category: "规程", Version: "CJJ 68", Source: "行业标准", Tags: "管网,淤积,疏通,CCTV",
		Content: "管道淤积深度超过管径1/4或检查井积泥超过管底以上50mm应安排疏通；结构性缺陷3级以上纳入修复计划；雨季前完成主干管清淤。"},
	{Code: "KB-AL-001", Title: "案例：金湖厂冬季低温总氮逼近限值处置", Category: "案例", Version: "2025-12", Source: "事件库·已闭环", Tags: "总氮,低温,碳源",
		Content: "水温降至12℃，反硝化速率下降，出水TN升至9.1mg/L。处置：碳源投加提高20%、内回流提至260%、延长缺氧段停留时间，36小时后TN回落至7.2mg/L。"},
	{Code: "KB-AL-002", Title: "案例：2#鼓风机轴承润滑不良导致振动升高", Category: "案例", Version: "2025-08", Source: "维修案例库#B-0312", Tags: "鼓风机,振动,轴承",
		Content: "振动由2.1mm/s升至6.8mm/s，频谱显示轴承外圈故障特征频率。切换备用机后更换轴承并补充润滑脂，振动恢复至1.9mm/s。"},
	{Code: "KB-AL-003", Title: "案例：餐饮集中区夜间偷排溯源", Category: "案例", Version: "2026-03", Source: "排水执法案例（脱敏）", Tags: "偷排,排水户,溯源",
		Content: "下游井夜间COD突升至760mg/L，结合管网拓扑反向追踪锁定3家餐饮户，夜间突击检查发现隔油池旁通直排，依法责令整改。"},
}

func (h *H) aiKnowledge(c *gin.Context) {
	var list []AIKnowledge
	q := h.DB.Order("category, code")
	if cat := c.Query("category"); cat != "" {
		q = q.Where("category = ?", cat)
	}
	q.Find(&list)
	kw := strings.TrimSpace(c.Query("q"))
	if kw == "" {
		resp.OK(c, gin.H{"list": list, "total": len(list)})
		return
	}
	type hit struct {
		AIKnowledge
		Score float64 `json:"score"`
	}
	var hits []hit
	for _, k := range list {
		sc := ai.KnowledgeScore(kw, k.Title+" "+k.Tags, k.Content)
		if strings.Contains(k.Title+k.Content+k.Tags, kw) {
			sc += 2
		}
		if sc > 0 {
			hits = append(hits, hit{k, sc})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	resp.OK(c, gin.H{"list": hits, "total": len(hits)})
}

func (h *H) aiKBSearch(q string, n int) []AIKnowledge {
	var list []AIKnowledge
	h.DB.Find(&list)
	type sk struct {
		k AIKnowledge
		s float64
	}
	var arr []sk
	for _, k := range list {
		if s := ai.KnowledgeScore(q, k.Title+" "+k.Tags, k.Content); s > 0.5 {
			arr = append(arr, sk{k, s})
		}
	}
	sort.SliceStable(arr, func(i, j int) bool { return arr[i].s > arr[j].s })
	var out []AIKnowledge
	for i := 0; i < len(arr) && i < n; i++ {
		out = append(out, arr[i].k)
	}
	return out
}

// =====================================================================
// 视觉算法（5.6）：算法仓 + 摄像头 + 识别事件（演示视频流按小时确定性模拟，含基础 alarms.source=video）
// =====================================================================

type AIVisionAlgo struct {
	model.Base
	Code      string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string  `gorm:"size:64" json:"name"`
	Category  string  `gorm:"size:16" json:"category"` // 安全|环境|工艺|管网
	Algorithm string  `gorm:"size:128" json:"algorithm"`
	Scene     string  `gorm:"size:255" json:"scene"`
	Accuracy  float64 `json:"accuracy"`
	Level     int     `json:"level"` // 默认事件等级
	Version   string  `gorm:"size:16" json:"version"`
	Status    string  `gorm:"size:16" json:"status"` // online|training
	Sort      int     `json:"sort"`
}

func (AIVisionAlgo) TableName() string { return "ai_vision_algos" }

type AICamera struct {
	model.Base
	PlantID  uint   `gorm:"index" json:"plantId"`
	Code     string `gorm:"size:32;uniqueIndex" json:"code"`
	Name     string `gorm:"size:96" json:"name"`
	Location string `gorm:"size:32" json:"location"` // 厂区|泵站|管网|排口
	Algos    string `gorm:"size:128" json:"algos"`   // 挂载算法 code，逗号分隔
	Online   bool   `json:"online"`
}

func (AICamera) TableName() string { return "ai_cameras" }

type AIVisionEvent struct {
	model.Base
	GenKey     string  `gorm:"size:48;uniqueIndex" json:"-"`
	PlantID    uint    `gorm:"index" json:"plantId"`
	CameraID   uint    `json:"cameraId"`
	CameraName string  `gorm:"size:96" json:"cameraName"`
	Location   string  `gorm:"size:32" json:"location"`
	Algo       string  `gorm:"size:32;index" json:"algo"`
	AlgoName   string  `gorm:"size:64" json:"algoName"`
	Level      int     `json:"level"`
	Confidence float64 `json:"confidence"`
	BBox       string  `gorm:"size:64" json:"bbox"`         // [x,y,w,h] 0-1
	Status     string  `gorm:"size:16;index" json:"status"` // pending|confirmed|false|workorder
	AlarmID    uint    `json:"alarmId"`
	WoID       uint    `json:"woId"`
	Reviewer   string  `gorm:"size:64" json:"reviewer"`
	PlantName  string  `gorm:"-" json:"plantName,omitempty"`
}

func (AIVisionEvent) TableName() string { return "ai_vision_events" }

var aiVisionSeed = []AIVisionAlgo{
	{Code: "helmet", Name: "安全帽佩戴识别", Category: "安全", Algorithm: "YOLOv8-s 人体+安全帽检测", Scene: "脱水机房、泵房、施工区域作业人员未戴安全帽", Accuracy: 0.962, Level: 3, Version: "v2.3", Status: "online", Sort: 1},
	{Code: "intrusion", Name: "人员闯入识别", Category: "安全", Algorithm: "YOLOv8 + 电子围栏越界判定", Scene: "厂区周界、无人值守泵站、危险区域人员闯入", Accuracy: 0.948, Level: 2, Version: "v2.1", Status: "online", Sort: 2},
	{Code: "fire", Name: "烟火识别", Category: "安全", Algorithm: "烟雾/火焰双分支检测 + 时序确认", Scene: "污泥料仓、除臭系统、配电间烟火早期发现", Accuracy: 0.931, Level: 1, Version: "v1.8", Status: "online", Sort: 3},
	{Code: "float", Name: "漂浮物/浮泥识别", Category: "工艺", Algorithm: "语义分割（水面浮泥/泡沫占比）", Scene: "二沉池、生物池水面浮泥、泡沫异常", Accuracy: 0.907, Level: 3, Version: "v1.5", Status: "online", Sort: 4},
	{Code: "river_four", Name: "河湖“四乱”与水面漂浮物识别", Category: "河湖", Algorithm: "目标检测 + 水面语义分割", Scene: "河湖乱占、乱采、乱堆、乱建及水面漂浮物", Accuracy: 0.918, Level: 2, Version: "v1.0", Status: "online", Sort: 5},
	{Code: "flood_level", Name: "城市内涝积水尺读取", Category: "防汛", Algorithm: "水尺 OCR + 水面边界识别", Scene: "道路、下穿通道及易涝点积水深度识别", Accuracy: 0.936, Level: 2, Version: "v1.0", Status: "online", Sort: 6},
	{Code: "meter_ocr", Name: "仪表OCR与液位读取", Category: "工艺", Algorithm: "仪表盘检测 + OCR/指针读数融合", Scene: "压力表、流量计、液位计与设备状态仪表读数", Accuracy: 0.943, Level: 3, Version: "v1.0", Status: "online", Sort: 7},
	{Code: "cover", Name: "井盖缺失识别", Category: "管网", Algorithm: "目标检测 + 井盖状态分类", Scene: "道路检查井井盖缺失、移位、破损", Accuracy: 0.915, Level: 2, Version: "v1.2", Status: "online", Sort: 5},
	{Code: "overflow", Name: "溢流识别", Category: "管网", Algorithm: "水面区域分割 + 液位标尺读数", Scene: "检查井冒溢、排口溢流、泵站前池漫溢", Accuracy: 0.924, Level: 2, Version: "v1.4", Status: "online", Sort: 6},
}

func aiHash(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// aiEnsureCameras 首次访问时按厂站工艺单元 / 泵站 / 缺陷井 / 排口生成摄像头台账（幂等）
func (h *H) aiEnsureCameras() {
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	var existingCams, cams []AICamera
	h.DB.Find(&existingCams)
	add := func(p model.Plant, name, loc, algos string) {
		code := fmt.Sprintf("CAM-%02d-%03d", p.ID, len(existingCams)+len(cams)+1)
		cams = append(cams, AICamera{PlantID: p.ID, Code: code, Name: name, Location: loc, Algos: algos, Online: aiHash(code)%100 < 93})
	}
	for _, p := range plants {
		hasPlantCamera := false
		for _, cm := range existingCams {
			if cm.PlantID == p.ID {
				hasPlantCamera = true
				break
			}
		}
		for _, scene := range []struct{ code, name, location string }{
			{"river_four", p.ShortName + "·河湖巡查", "河湖"},
			{"flood_level", p.ShortName + "·城市易涝点", "管网"},
			{"meter_ocr", p.ShortName + "·仪表与液位", "厂区"},
		} {
			exists := false
			for _, cm := range append(existingCams, cams...) {
				if cm.PlantID == p.ID && strings.Contains(cm.Algos, scene.code) {
					exists = true
					break
				}
			}
			if !exists {
				add(p, scene.name, scene.location, scene.code)
			}
		}
		if hasPlantCamera {
			continue
		}
		var units []model.ProcessUnit
		h.DB.Where("plant_id = ?", p.ID).Order("sort").Find(&units)
		for _, u := range units {
			al := "helmet"
			switch {
			case strings.Contains(u.Name, "泵房"):
				al = "helmet,intrusion"
			case strings.Contains(u.Name, "污泥") || strings.Contains(u.Name, "脱水"):
				al = "helmet,fire"
			case strings.Contains(u.Name, "除臭"):
				al = "fire"
			case strings.Contains(u.Name, "沉") || strings.Contains(u.Name, "生物池") || strings.Contains(u.Name, "反应池") || strings.Contains(u.Name, "膜池") || strings.Contains(u.Name, "滤池"):
				al = "float,helmet"
			}
			add(p, p.ShortName+"·"+u.Name, "厂区", al)
		}
		add(p, p.ShortName+"·厂区东周界", "厂区", "intrusion,fire")
		add(p, p.ShortName+"·厂区西周界", "厂区", "intrusion,fire")
		var ps []model.PumpStation
		h.DB.Where("plant_id = ?", p.ID).Order("id").Limit(4).Find(&ps)
		for _, s := range ps {
			add(p, s.Name+"·前池", "泵站", "intrusion,overflow,fire")
		}
		var mhs []model.Manhole
		h.DB.Where("plant_id = ? AND status IN ?", p.ID, []string{"missing_cover", "damaged"}).Order("id").Limit(3).Find(&mhs)
		for _, m := range mhs {
			road := m.Road
			if road == "" {
				road = "道路"
			}
			add(p, road+"·检查井"+m.Code, "管网", "cover,overflow")
		}
		var ofs []model.Outfall
		h.DB.Where("plant_id = ?", p.ID).Order("id").Limit(2).Find(&ofs)
		for _, o := range ofs {
			add(p, o.River+"·排口"+o.Code, "排口", "overflow,float")
		}
	}
	if len(cams) > 0 {
		h.DB.CreateInBatches(cams, 200)
	}
}

var (
	aiVisionMu   sync.Mutex
	aiVisionLast time.Time
)

// aiEnsureVisionEvents 补齐近 7 天（按小时）模拟识别事件；同一 (厂, 小时) 结果确定，可重复调用
func (h *H) aiEnsureVisionEvents() {
	aiVisionMu.Lock()
	defer aiVisionMu.Unlock()
	if time.Since(aiVisionLast) < 30*time.Second {
		return
	}
	aiVisionLast = time.Now()
	h.aiEnsureCameras()
	var algos []AIVisionAlgo
	h.DB.Find(&algos)
	am := map[string]AIVisionAlgo{}
	for _, a := range algos {
		am[a.Code] = a
	}
	var cams []AICamera
	h.DB.Find(&cams)
	byPlant := map[uint][]AICamera{}
	for _, cm := range cams {
		byPlant[cm.PlantID] = append(byPlant[cm.PlantID], cm)
	}
	now := time.Now()
	start := now.Add(-167 * time.Hour).Truncate(time.Hour)
	var keys []string
	h.DB.Model(&AIVisionEvent{}).Where("created_at >= ?", start.Add(-time.Hour)).Pluck("gen_key", &keys)
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	var evs []AIVisionEvent
	for pid, pc := range byPlant {
		for t := start; !t.After(now); t = t.Add(time.Hour) {
			key := fmt.Sprintf("%d-%d", pid, t.Unix()/3600)
			if have[key] {
				continue
			}
			r := rand.New(rand.NewSource(int64(pid)*1000003 + t.Unix()/3600))
			if r.Float64() >= 0.38 {
				continue
			}
			cm := pc[r.Intn(len(pc))]
			al := strings.Split(cm.Algos, ",")
			code := al[r.Intn(len(al))]
			// Reserve an hourly slot for each professional water scenario so all
			// scenes produce reviewable events even when legacy cameras were seeded.
			sceneCode := []string{"river_four", "flood_level", "helmet", "intrusion", "meter_ocr"}[int(t.Unix()/3600)%5]
			for _, candidate := range pc {
				if strings.Contains(","+candidate.Algos+",", ","+sceneCode+",") {
					cm, code = candidate, sceneCode
					break
				}
			}
			a, ok := am[code]
			if !ok {
				continue
			}
			ts := t.Add(time.Duration(r.Intn(60)) * time.Minute)
			if ts.After(now) {
				continue // 未来时刻的事件下次再补
			}
			age := now.Sub(ts)
			st := "pending"
			x := r.Float64()
			switch {
			case age > 24*time.Hour && x < 0.78, age > 6*time.Hour && x < 0.45:
				st = "confirmed"
			case age > 24*time.Hour && x < 0.9:
				st = "false"
			}
			bw, bh := 0.12+r.Float64()*0.2, 0.18+r.Float64()*0.3
			bb := fmt.Sprintf("[%.3f,%.3f,%.3f,%.3f]", 0.1+r.Float64()*(0.8-bw), 0.1+r.Float64()*(0.8-bh), bw, bh)
			e := AIVisionEvent{GenKey: key, PlantID: pid, CameraID: cm.ID, CameraName: cm.Name, Location: cm.Location, Algo: code, AlgoName: a.Name,
				Level: a.Level, Confidence: math.Round((0.72+r.Float64()*0.27)*1000) / 1000, BBox: bb, Status: st}
			e.CreatedAt, e.UpdatedAt = ts, ts
			evs = append(evs, e)
		}
	}
	// 基础数据中的视频预警（alarms.source=video）同步为识别事件，状态联动
	var vas []model.Alarm
	h.DB.Where("source = 'video'").Find(&vas)
	for _, va := range vas {
		key := fmt.Sprintf("alarm-%d", va.ID)
		var n int64
		h.DB.Model(&AIVisionEvent{}).Where("gen_key = ?", key).Count(&n)
		if n > 0 {
			continue
		}
		var cm AICamera
		h.DB.Where("plant_id = ? AND algos LIKE ?", va.PlantID, "%helmet%").Order("id desc").First(&cm)
		st := map[string]string{"open": "pending", "ack": "confirmed", "closed": "confirmed"}[va.Status]
		e := AIVisionEvent{GenKey: key, PlantID: va.PlantID, CameraID: cm.ID, CameraName: cm.Name, Location: "厂区", Algo: "helmet", AlgoName: am["helmet"].Name,
			Level: va.Level, Confidence: 0.94, BBox: "[0.42,0.22,0.16,0.42]", Status: st, AlarmID: va.ID}
		e.CreatedAt, e.UpdatedAt = va.CreatedAt, va.CreatedAt
		evs = append(evs, e)
	}
	if len(evs) > 0 {
		h.DB.CreateInBatches(evs, 300)
	}
}

func (h *H) aiVisionOverview(c *gin.Context) {
	sc := mw.Get(c)
	h.aiEnsureVisionEvents()
	var algos []AIVisionAlgo
	h.DB.Order("sort").Find(&algos)
	var cams []AICamera
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Find(&cams)
	now := time.Now().In(aiCST)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, aiCST)
	weekStart := today.AddDate(0, 0, -6)
	var evs []AIVisionEvent
	h.DB.Select("id, plant_id, algo, status, level, created_at").Where("plant_id IN ? AND created_at >= ?", sc.PlantIDs, weekStart).Find(&evs)
	names := h.plantNames(sc.PlantIDs)

	type agg struct{ cams, online, today, week, pending, confirmed, fals int }
	m := map[string]*agg{}
	for _, a := range algos {
		m[a.Code] = &agg{}
	}
	camOnline := 0
	locCnt := map[string]int{}
	for _, cm := range cams {
		if cm.Online {
			camOnline++
		}
		locCnt[cm.Location]++
		for _, code := range strings.Split(cm.Algos, ",") {
			if g := m[code]; g != nil {
				g.cams++
				if cm.Online {
					g.online++
				}
			}
		}
	}
	days := []string{}
	for i := 0; i < 7; i++ {
		days = append(days, weekStart.AddDate(0, 0, i).Format("01-02"))
	}
	trend := map[string][]int{}
	for _, a := range algos {
		trend[a.Code] = make([]int, 7)
	}
	plantCnt := map[uint]int{}
	todayN, pendingN, levelCnt := 0, 0, map[int]int{}
	for _, e := range evs {
		g := m[e.Algo]
		if g == nil {
			continue
		}
		d := int(e.CreatedAt.In(aiCST).Sub(weekStart).Hours() / 24)
		if d >= 0 && d < 7 {
			trend[e.Algo][d]++
		}
		g.week++
		if !e.CreatedAt.Before(today) {
			g.today++
			todayN++
		}
		switch e.Status {
		case "pending":
			g.pending++
			pendingN++
		case "confirmed", "workorder":
			g.confirmed++
		case "false":
			g.fals++
		}
		plantCnt[e.PlantID]++
		levelCnt[e.Level]++
	}
	var list []gin.H
	for _, a := range algos {
		g := m[a.Code]
		fr := 0.0
		if g.confirmed+g.fals > 0 {
			fr = math.Round(float64(g.fals)/float64(g.confirmed+g.fals)*1000) / 1000
		}
		list = append(list, gin.H{"code": a.Code, "name": a.Name, "category": a.Category, "algorithm": a.Algorithm, "scene": a.Scene, "accuracy": a.Accuracy,
			"version": a.Version, "status": a.Status, "level": a.Level, "cameras": g.cams, "online": g.online, "today": g.today, "week": g.week,
			"pending": g.pending, "falseRate": fr, "trend": trend[a.Code]})
	}
	var byPlant []gin.H
	for _, id := range sc.PlantIDs {
		byPlant = append(byPlant, gin.H{"plantId": id, "name": names[id], "count": plantCnt[id]})
	}
	sort.SliceStable(byPlant, func(i, j int) bool { return byPlant[i]["count"].(int) > byPlant[j]["count"].(int) })
	resp.OK(c, gin.H{"algos": list, "days": days, "byPlant": byPlant, "levels": levelCnt, "locations": locCnt,
		"cameras": gin.H{"total": len(cams), "online": camOnline}, "today": todayN, "week": len(evs), "pending": pendingN, "engine": h.AI.DisplayName()})
}

func (h *H) aiVisionEvents(c *gin.Context) {
	sc := mw.Get(c)
	h.aiEnsureVisionEvents()
	q := h.DB.Model(&AIVisionEvent{}).Where("plant_id IN ?", sc.PlantIDs)
	if a := c.Query("algo"); a != "" {
		q = q.Where("algo = ?", a)
	}
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	if p := c.Query("plantId"); p != "" {
		q = q.Where("plant_id = ?", p)
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 20
	}
	var total int64
	q.Count(&total)
	var list []AIVisionEvent
	q.Order("created_at desc").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// aiVisionEventUpdate 人工复核：确认 / 误报；转工单（工单本身以草稿创建，需在工作台人工确认派发）
func (h *H) aiVisionEventUpdate(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
		WoID   uint   `json:"woId"`
	}
	c.ShouldBindJSON(&in)
	if in.Status != "confirmed" && in.Status != "false" && in.Status != "workorder" && in.Status != "pending" {
		resp.Fail(c, http.StatusBadRequest, "状态非法")
		return
	}
	sc := mw.Get(c)
	if (in.Status == "workorder" || in.Status == "false") && !h.hasAnyPerm(sc.Role, "workorder.approve") {
		resp.Fail(c, http.StatusForbidden, "无权关闭或派发视觉事件")
		return
	}
	var e AIVisionEvent
	txStatus := http.StatusOK
	txMsg := ""
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if tx.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&e).Error != nil {
			txStatus, txMsg = http.StatusNotFound, "事件不存在或无权操作"
			return gorm.ErrRecordNotFound
		}
		if in.Status == "workorder" {
			var w model.WorkOrder
			if in.WoID == 0 || tx.Where("id = ? AND plant_id IN ?", in.WoID, sc.PlantIDs).First(&w).Error != nil {
				txStatus, txMsg = http.StatusBadRequest, "关联工单不存在"
				return gorm.ErrInvalidData
			}
			e.WoID = in.WoID
		}
		var u model.User
		tx.First(&u, sc.UserID)
		e.Status, e.Reviewer = in.Status, u.Name
		if err := tx.Save(&e).Error; err != nil {
			txStatus, txMsg = http.StatusInternalServerError, "更新视觉事件失败"
			return err
		}
		return nil
	})
	if err != nil {
		if txStatus == http.StatusOK {
			txStatus, txMsg = http.StatusInternalServerError, "更新视觉事件失败"
		}
		resp.Fail(c, txStatus, txMsg)
		return
	}
	h.recordAudit(c, "ai.vision.update", c.Request.URL.Path, fmt.Sprintf("视觉事件 #%d 状态更新为 %s", e.ID, in.Status), http.StatusOK)
	e.PlantName = h.plantNames([]uint{e.PlantID})[e.PlantID]
	resp.OK(c, e)
}

// =====================================================================
// 预测优化（5.7）：进水水量 / 出水水质 / 电耗，季节性朴素法 + 回测 MAPE
// =====================================================================

var aiPredictTargets = map[string]struct {
	Name, Model string
}{
	"inflow":  {"进水水量预测", "进水水量水质预测模型"},
	"cod_out": {"出水COD预测", "出水水质软测量模型"},
	"tn_out":  {"出水总氮预测", "出水水质软测量模型"},
	"nh3_out": {"出水氨氮预测", "出水水质软测量模型"},
	"power":   {"电耗预测", "能耗基准与节能诊断模型"},
}

func (h *H) aiHist(pid uint, code string, days int) []ai.TSPoint {
	end := time.Now().Add(time.Hour)
	pts, _ := h.TS.Series(pid, code, end.Add(-time.Duration(days)*24*time.Hour), end)
	out := make([]ai.TSPoint, 0, len(pts))
	for _, p := range pts {
		out = append(out, ai.TSPoint{T: p.TS, V: p.Value})
	}
	return out
}

func aiFmtT(t time.Time) string { return t.In(aiCST).Format("01-02 15:04") }

func (h *H) aiPredict(c *gin.Context) {
	sc := mw.Get(c)
	pid64, _ := strconv.Atoi(c.Param("plantId"))
	pid := uint(pid64)
	ok := false
	for _, id := range sc.PlantIDs {
		ok = ok || id == pid
	}
	if !ok {
		resp.Fail(c, 403, "无权访问该厂站")
		return
	}
	target := c.DefaultQuery("target", "inflow")
	meta, ok := aiPredictTargets[target]
	if !ok {
		resp.Fail(c, 400, "不支持的预测目标")
		return
	}
	var p model.Plant
	h.DB.First(&p, pid)
	mm := h.metricMap()
	mi := mm[target]
	hist := h.aiHist(pid, target, 15)
	f := ai.SeasonalForecast(hist, 24, 7, 72)
	if len(f.Points) == 0 {
		resp.Fail(c, 400, "历史数据不足，无法预测")
		return
	}
	var series [][2]any
	for _, x := range hist {
		if x.T.After(f.Last.Add(-72 * time.Hour)) {
			series = append(series, [2]any{aiFmtT(x.T), x.V})
		}
	}
	var fc []gin.H
	sum, peak, peakT, low := 0.0, -math.MaxFloat64, "", math.MaxFloat64
	for _, x := range f.Points {
		fc = append(fc, gin.H{"t": aiFmtT(x.T), "yhat": x.Yhat, "lo": x.Lo, "hi": x.Hi})
		sum += x.Yhat
		if x.Yhat > peak {
			peak, peakT = x.Yhat, aiFmtT(x.T)
		}
		low = math.Min(low, x.Yhat)
	}
	var bt []gin.H
	for _, x := range f.Backtest {
		bt = append(bt, gin.H{"t": aiFmtT(x.T), "actual": x.Actual, "pred": x.Pred})
	}
	limit := ai.Limits[target]
	var conclusion string
	var basis, advice []string
	basis = append(basis, fmt.Sprintf("历史数据：%s 近 15 天逐时 %s（%d 个点），最新数据 %s", p.ShortName, mi.Name, len(hist), aiFmtT(f.Last)))
	basis = append(basis, fmt.Sprintf("算法：%s，取前 %d 天同时段均值；工况系数 %.3f（近24h 实际/同期预测，接入气象预报后叠加降雨系数）", f.Method, f.Window, f.Coef))
	basis = append(basis, fmt.Sprintf("回测：近 72 小时 MAPE %.1f%%，准确率 %.1f%%", f.MAPE*100, f.Accuracy*100))
	switch target {
	case "inflow":
		capH := mdHourlyCap(p.Capacity)
		n := float64(len(f.Points))
		avgH := 0.0
		if n > 0 {
			avgH = sum / n
		}
		load, peakLoad := 0.0, 0.0
		if capH > 0 {
			load = avgH / capH
			peakLoad = peak / capH
		}
		conclusion = fmt.Sprintf("预计未来24小时%s进水 %s m³，负荷率 %.0f%%；小时峰值 %s m³/h 出现在 %s（峰值负荷 %.0f%%），谷值 %s m³/h",
			p.ShortName, ai.FmtNum(sum), load*100, ai.FmtNum(peak), peakT, peakLoad*100, ai.FmtNum(low))
		basis = append(basis, fmt.Sprintf("%s。设计规模 %.1f 万m³/d 折合 %.0f m³/h，24h 平均负荷 %.0f%%，小时峰值负荷 %.0f%%",
			mdLoadBasis, p.Capacity, capH, load*100, peakLoad*100))
		switch {
		case load >= 0.95:
			advice = append(advice, "预计接近满负荷：峰前 2 小时降低进水泵房前池液位，并通过一体化调度让上游中途泵站降频错峰", "调蓄池预留容积，准备削峰")
		case load >= 0.8:
			advice = append(advice, fmt.Sprintf("负荷较高：在 %s 峰值前提高好氧段 DO 设定 0.2mg/L，预防氨氮穿透", peakT))
		default:
			advice = append(advice, "负荷平稳：可按预测曲线优化进水泵组启停，减少频繁启停与峰电时段运行")
		}
		advice = append(advice, "预测曲线可同步至智能控制回路作为曝气/加药前馈（需人工确认后下发）")
	case "power":
		inf := ai.SeasonalForecast(h.aiHist(pid, "inflow", 15), 24, 7, 72)
		isum := 0.0
		for _, x := range inf.Points {
			isum += x.Yhat
		}
		kwh := 0.0
		if isum > 0 {
			kwh = sum / isum
		}
		conclusion = fmt.Sprintf("预计未来24小时%s用电 %s kWh，吨水电耗约 %.3f kWh/m³；小时用电峰值 %s kWh 出现在 %s", p.ShortName, ai.FmtNum(sum), kwh, ai.FmtNum(peak), peakT)
		basis = append(basis, fmt.Sprintf("同步预测进水 %s m³，吨水电耗 = 预测电量 ÷ 预测水量；节能基准 0.25～0.30 kWh/m³", ai.FmtNum(isum)))
		if kwh > 0.30 {
			advice = append(advice, fmt.Sprintf("吨水电耗高于基准上限 %.0f%%：启用精确曝气，按氨氮前馈下调 DO 设定至 1.8mg/L，预计节电 8%%～12%%（约 %s kWh/日）", (kwh/0.30-1)*100, ai.FmtNum(sum*0.1)))
		} else {
			advice = append(advice, "吨水电耗在基准区间内：维持当前曝气策略，峰电时段可适当错峰运行污泥脱水")
		}
		advice = append(advice, "将进水泵组与脱水机运行安排在谷电时段（23:00—7:00），降低电费")
	default:
		ratio := 0.0
		if limit > 0 {
			ratio = peak / limit
		}
		conclusion = fmt.Sprintf("预计未来24小时%s%s 均值 %s mg/L，峰值 %s mg/L（%s），为限值 %s 的 %.0f%%",
			p.ShortName, mi.Name, ai.FmtNum(sum/float64(len(f.Points))), ai.FmtNum(peak), peakT, ai.FmtNum(limit), ratio*100)
		switch {
		case ratio >= 1:
			advice = append(advice, "预测超标：立即启动超标应急预案，提高碳源/除磷剂投加并复核在线仪表", "生成工艺调整工单草稿（需人工确认）")
		case ratio >= 0.8:
			if target == "tn_out" {
				advice = append(advice, fmt.Sprintf("进入预警区间：%s 前将碳源投加提高 10%%～15%%，内回流比调至 250%%", peakT))
			} else if target == "nh3_out" {
				advice = append(advice, fmt.Sprintf("进入预警区间：%s 前将好氧段 DO 提高至 2.2mg/L，检查鼓风机供气", peakT))
			} else {
				advice = append(advice, fmt.Sprintf("进入预警区间：%s 前关注进水 COD 冲击并加强二沉池排泥", peakT))
			}
		default:
			advice = append(advice, "预测达标且有余量：可在保证达标前提下适度下调药剂投加，做“达标+降耗”优化")
		}
		basis = append(basis, fmt.Sprintf("排放限值 %s mg/L（语义层配置），预警线为限值 80%%", ai.FmtNum(limit)))
	}
	var m model.AIModel
	h.DB.Where("name = ?", meta.Model).First(&m)
	out := gin.H{
		"plant":   gin.H{"id": p.ID, "name": p.ShortName, "capacity": p.Capacity},
		"target":  gin.H{"code": target, "name": meta.Name, "metric": mi.Name, "unit": mi.Unit, "limit": limit},
		"history": series, "forecast": fc, "backtest": bt, "mape": f.MAPE, "accuracy": f.Accuracy, "coef": f.Coef, "method": f.Method, "window": f.Window,
		"model":      gin.H{"code": m.Code, "name": meta.Model, "status": m.Status},
		"conclusion": conclusion, "basis": basis, "advice": advice, "confidence": f.Accuracy,
		"sum": math.Round(sum*10) / 10, "peak": peak, "peakAt": peakT, "engine": h.AI.DisplayName(),
	}
	if target == "inflow" {
		capH := mdHourlyCap(p.Capacity)
		n := float64(len(f.Points))
		avgH, load, peakLoad := 0.0, 0.0, 0.0
		if n > 0 {
			avgH = sum / n
		}
		if capH > 0 {
			load = avgH / capH
			peakLoad = peak / capH
		}
		out["hourlyCap"] = math.Round(capH*10) / 10
		out["loadRate"] = math.Round(load*1000) / 10
		out["peakLoadRate"] = math.Round(peakLoad*1000) / 10
		out["loadBasis"] = mdLoadBasis
	}
	resp.OK(c, out)
}

// aiPredictAccuracy 当前视角各厂三类预测的回测准确率
func (h *H) aiPredictAccuracy(c *gin.Context) {
	sc := mw.Get(c)
	names := h.plantNames(sc.PlantIDs)
	targets := []string{"inflow", "cod_out", "power"}
	var rows []gin.H
	for _, id := range sc.PlantIDs {
		row := gin.H{"plantId": id, "name": names[id]}
		for _, t := range targets {
			f := ai.SeasonalForecast(h.aiHist(id, t, 10), 0, 7, 72)
			row[t] = f.Accuracy
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["plantId"].(uint) < rows[j]["plantId"].(uint) })
	resp.OK(c, rows)
}

// =====================================================================
// 智能体研判（5.5 补全）：研判报告人工复核签发
// =====================================================================

type AIAgentReport struct {
	model.Base
	AlarmID    uint    `gorm:"index" json:"alarmId"`
	PlantID    uint    `gorm:"index" json:"plantId"`
	Agent      string  `gorm:"size:64" json:"agent"`
	Title      string  `gorm:"size:255" json:"title"`
	Conclusion string  `gorm:"type:text" json:"conclusion"`
	Confidence float64 `json:"confidence"`
	Opinion    string  `gorm:"type:text" json:"opinion"`
	Verdict    string  `gorm:"size:16" json:"verdict"` // agree|revise|reject
	Reviewer   string  `gorm:"size:64" json:"reviewer"`
	WoCode     string  `gorm:"size:32" json:"woCode"`
	PlantName  string  `gorm:"-" json:"plantName,omitempty"`
}

func (AIAgentReport) TableName() string { return "ai_agent_reports" }

func (h *H) aiAgentSign(c *gin.Context) {
	sc := mw.Get(c)
	var al model.Alarm
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&al).Error != nil {
		resp.Fail(c, 404, "预警不存在或无权查看")
		return
	}
	var in struct {
		Agent      string  `json:"agent"`
		Conclusion string  `json:"conclusion"`
		Confidence float64 `json:"confidence"`
		Opinion    string  `json:"opinion"`
		Verdict    string  `json:"verdict"`
		WoCode     string  `json:"woCode"`
	}
	c.ShouldBindJSON(&in)
	if in.Verdict != "agree" && in.Verdict != "revise" && in.Verdict != "reject" {
		resp.Fail(c, 400, "复核结论非法")
		return
	}
	var u model.User
	h.DB.First(&u, sc.UserID)
	r := AIAgentReport{AlarmID: al.ID, PlantID: al.PlantID, Agent: in.Agent, Title: al.Title, Conclusion: in.Conclusion, Confidence: in.Confidence,
		Opinion: in.Opinion, Verdict: in.Verdict, Reviewer: u.Name, WoCode: in.WoCode}
	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&r).Error; err != nil {
			return err
		}
		// 人工签发后预警进入“已确认”（人工动作，非 AI 自动）
		if al.Status == "open" && in.Verdict != "reject" {
			if err := tx.Model(&al).Update("status", "ack").Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "签发研判报告失败")
		return
	}
	h.recordAudit(c, "ai.agent.sign", c.Request.URL.Path, fmt.Sprintf("签发智能体研判报告 #%d（预警 #%d，结论=%s）", r.ID, al.ID, in.Verdict), http.StatusOK)
	r.PlantName = h.plantNames([]uint{r.PlantID})[r.PlantID]
	resp.OK(c, r)
}

func (h *H) aiAgentReports(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Where("plant_id IN ?", sc.PlantIDs)
	if a := c.Query("alarmId"); a != "" {
		q = q.Where("alarm_id = ?", a)
	}
	var list []AIAgentReport
	q.Order("id desc").Limit(50).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, list)
}

// =====================================================================
// AI 助手（5.8）：意图路由 → 工具调用（问数/设备/预警/工单/知识/导航）→ 回复 + 卡片 + 工具轨迹
// =====================================================================

var aiDevStatus = map[string]string{"running": "运行", "stopped": "备用/停机", "fault": "故障", "maintain": "检修"}

func (h *H) aiAssistant(c *gin.Context) {
	var in struct {
		Message string `json:"message"`
		Page    string `json:"page"`
	}
	c.ShouldBindJSON(&in)
	msg := strings.TrimSpace(in.Message)
	sc := mw.Get(c)
	tr := &aiTracer{t: time.Now()}
	full := h.aiFullCatalog()
	cat := ai.ScopeCatalog(full, sc.PlantIDs)
	names := h.plantNames(sc.PlantIDs)
	it, mode := h.AI.Route(c, msg, cat)
	if aiAssistantShouldCrossDomain(msg, it.Kind) {
		it.Kind = "ask"
	}
	kindName := map[string]string{"ask": "智能问数", "device": "设备查询", "alarm": "预警查询", "workorder_list": "工单查询", "workorder_draft": "工单草稿",
		"knowledge": "知识检索", "nav": "页面导航", "help": "能力介绍"}[it.Kind]
	tr.step("intent", "意图识别", msg, fmt.Sprintf("%s（%s）", kindName, map[string]string{"llm": "大模型", "rule": "规则"}[mode]))
	out := gin.H{"intent": it.Kind, "intentName": kindName, "engine": h.AI.DisplayName(), "mode": mode}
	var cards []gin.H
	reply := ""
	conf := 0.9
	var sugg []string

	// 越权厂站：所有工具统一拦截
	if denied := ai.OutOfScope(ai.MatchPlants(msg, full), sc.PlantIDs, full); len(denied) > 0 && it.Kind != "help" && it.Kind != "nav" && it.Kind != "knowledge" {
		tr.step("guard", "数据权限校验", strings.Join(denied, "、"), "拒绝：超出当前数据权限")
		out["reply"] = fmt.Sprintf("当前视角无权查看%s的数据（数据权限范围：%s）。如需查看请切换组织或联系管理员授权。", strings.Join(denied, "、"), aiScopeNames(h, sc.PlantIDs))
		out["trace"], out["cards"], out["confidence"] = tr.steps, []gin.H{}, 1.0
		resp.OK(c, out)
		return
	}
	plants := it.PlantIDs
	if len(plants) == 0 {
		plants = sc.PlantIDs
	}
	plantWord := "当前视角"
	if len(it.PlantIDs) > 0 {
		var ns []string
		for _, id := range it.PlantIDs {
			ns = append(ns, names[id])
		}
		plantWord = strings.Join(ns, "、")
	}

	switch it.Kind {
	case "help":
		reply = "我是 " + h.AI.DisplayName() + "，可以帮你：①问数——“上周各厂处理水量排名”；②查设备——“金湖厂2号鼓风机状态”；③查预警——“金湖厂有哪些未处理的预警”；④查工单——“我的待办工单”；⑤起草工单——“给金湖厂2#鼓风机生成维修工单”（只生成草稿，需你确认）；⑥查规程——“出水总氮超标怎么处理”；⑦导航——“打开预测优化”。"
		sugg = []string{"金湖厂2号鼓风机状态", "今天有哪些未处理的预警", "出水总氮超标怎么处理"}
		conf = 1
	case "ask":
		r := h.aiAskWithT47Guards(c, msg)
		res, hasRes := r["result"].(*dsl.Result)
		ok := hasRes && res != nil
		sum := "未取到数据"
		if ok {
			sum = fmt.Sprintf("返回 %d 行", len(res.Rows))
		}
		tr.step("tool", "问数工具 ai.ask", msg, sum)
		reply, _ = r["answer"].(string)
		if ok {
			cards = append(cards, gin.H{"type": "ask", "dsl": r["dsl"], "result": res})
			if v, ok := r["confidence"].(float64); ok {
				conf = v
			}
			if f, ok := r["followUps"].([]string); ok {
				sugg = f
			}
			if adv, ok := r["advice"].([]string); ok && len(adv) > 0 {
				out["advice"] = adv
			}
		} else {
			if v, ok := r["confidence"].(float64); ok {
				conf = v
			} else {
				conf = 0.5
			}
			if f, ok := r["followUps"].([]string); ok && len(f) > 0 {
				sugg = f
			} else {
				sugg = []string{"上周各厂处理水量排名", "本月吨水电耗最高的厂", "金湖厂近7天出水总氮趋势"}
			}
		}
	case "device":
		args := plantWord + " " + it.No + it.Keyword
		if it.Status != "" {
			args += " 状态=" + aiDevStatus[it.Status]
		}
		devs, total := h.aiFindDevices(plants, it.Keyword, it.No, it.Status, 6)
		tr.step("tool", "设备台账 devices.search", args, fmt.Sprintf("匹配 %d 台，返回健康度最低 %d 台", total, len(devs)))
		var list []gin.H
		fault, low := 0, 0
		for _, d := range devs {
			list = append(list, gin.H{"id": d.ID, "code": d.Code, "name": d.Name, "plant": names[d.PlantID], "category": d.Category, "status": d.Status,
				"health": d.Health, "runHours": d.RunHours, "model": d.Model, "critical": d.Critical})
			if d.Status == "fault" {
				fault++
			}
			if d.Health < 60 {
				low++
			}
		}
		if total == 0 {
			reply = fmt.Sprintf("在%s没有找到“%s%s”相关设备，可以换个说法，例如“金湖厂2号鼓风机”。", plantWord, it.No, it.Keyword)
			conf = 0.6
		} else {
			d := devs[0]
			if total == 1 {
				reply = fmt.Sprintf("%s · %s：当前%s，健康度 %.1f，累计运行 %s 小时。", names[d.PlantID], d.Name, aiDevStatus[d.Status], d.Health, ai.FmtNum(d.RunHours))
			} else {
				reply = fmt.Sprintf("%s共匹配 %d 台设备，其中健康度最低的是 %s · %s（%.1f，%s）。", plantWord, total, names[d.PlantID], d.Name, d.Health, aiDevStatus[d.Status])
			}
			switch {
			case d.Status == "fault" || d.Health < 60:
				reply += "建议：安排检修并切换备用设备，可让我“生成维修工单”（草稿，需你确认）。"
				sugg = append(sugg, fmt.Sprintf("给%s%s生成维修工单", names[d.PlantID], strings.TrimPrefix(d.Name, "")))
			case d.Health < 75:
				reply += "建议：纳入预测性维护关注清单，跟踪振动与温度趋势。"
			default:
				reply += "运行状况良好。"
			}
			if fault > 0 || low > 0 {
				reply += fmt.Sprintf("（列表中故障 %d 台、健康度<60 的 %d 台）", fault, low)
			}
			conf = 0.95
			if total > 1 && it.No != "" {
				conf = 0.85
			}
		}
		cards = append(cards, gin.H{"type": "devices", "list": list, "total": total})
		sugg = append(sugg, plantWord+"有哪些故障设备")
	case "alarm":
		q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", plants)
		switch it.Status {
		case "active":
			q = q.Where("status <> 'closed'")
		case "":
		default:
			q = q.Where("status = ?", it.Status)
		}
		if it.Category != "" {
			q = q.Where("category = ?", it.Category)
		}
		if strings.Contains(msg, "AI") || strings.Contains(msg, "ai") || strings.Contains(msg, "智能") {
			q = q.Where("source = 'ai'")
		}
		var total int64
		q.Count(&total)
		var lv []struct {
			Level int
			N     int64
		}
		q.Session(&gorm.Session{}).Select("level, count(*) as n").Group("level").Scan(&lv)
		var list []model.Alarm
		h.DB.Model(&model.Alarm{}).Where("id IN (?)", q.Session(&gorm.Session{}).Select("id")).Order("level, created_at desc").Limit(6).Find(&list)
		for i := range list {
			list[i].PlantName = names[list[i].PlantID]
		}
		tr.step("tool", "预警中心 alarms.query", fmt.Sprintf("%s %s %s", plantWord, it.Category, map[string]string{"active": "未关闭", "open": "未处理", "": "全部"}[it.Status]), fmt.Sprintf("命中 %d 条", total))
		lvTxt := []string{}
		for _, x := range lv {
			lvTxt = append(lvTxt, fmt.Sprintf("%s %d 条", map[int]string{1: "紧急", 2: "重要", 3: "一般"}[x.Level], x.N))
		}
		if total == 0 {
			reply = plantWord + "当前没有符合条件的预警。"
		} else {
			reply = fmt.Sprintf("%s%s预警共 %d 条（%s）。最需要关注的是：%s · %s。", plantWord, it.Category, total, strings.Join(lvTxt, "，"), list[0].PlantName, list[0].Title)
			if list[0].Source == "ai" {
				reply += "该条为 AI 预警，可到“智能体研判”查看证据链与处置建议。"
				sugg = append(sugg, "打开智能体研判")
			}
		}
		cards = append(cards, gin.H{"type": "alarms", "list": list, "total": total})
		conf = 0.96
	case "workorder_list":
		q := h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ?", plants)
		if it.Status != "" {
			q = q.Where("status = ?", it.Status)
		} else {
			q = q.Where("status <> 'done'")
		}
		var total int64
		q.Count(&total)
		var list []model.WorkOrder
		q.Order("priority, created_at desc").Limit(6).Find(&list)
		for i := range list {
			list[i].PlantName = names[list[i].PlantID]
		}
		tr.step("tool", "工单中心 workorders.query", plantWord+" "+it.Status, fmt.Sprintf("命中 %d 条", total))
		reply = fmt.Sprintf("%s未完成工单 %d 条", plantWord, total)
		if it.Status != "" {
			reply = fmt.Sprintf("%s%s工单 %d 条", plantWord, map[string]string{"draft": "草稿", "pending": "待派发", "processing": "处理中"}[it.Status], total)
		}
		if total > 0 {
			reply += fmt.Sprintf("，优先级最高的是 %s「%s」。可在统一工作台流转。", list[0].Code, list[0].Title)
		} else {
			reply += "。"
		}
		cards = append(cards, gin.H{"type": "workorders", "list": list, "total": total})
		conf = 0.96
	case "workorder_draft":
		pid := uint(0)
		if len(it.PlantIDs) == 1 {
			pid = it.PlantIDs[0]
		} else if len(sc.PlantIDs) == 1 {
			pid = sc.PlantIDs[0]
		}
		title := strings.TrimSpace(msg)
		var dev *model.Device
		if it.Keyword != "" && pid > 0 {
			ds, _ := h.aiFindDevices([]uint{pid}, it.Keyword, it.No, "", 1)
			sum := "未匹配到具体设备"
			if len(ds) > 0 {
				dev = &ds[0]
				sum = "匹配到 " + dev.Name
			}
			tr.step("tool", "设备台账 devices.search", names[pid]+" "+it.No+it.Keyword, sum)
		}
		content := "【来源】AI 助手对话生成\n【诉求】" + msg + "\n"
		assignee := map[string]string{"维修": "设备维修班", "巡检": "运行班组", "保养": "设备维修班", "安全": "安全员", "工艺调整": "工艺工程师"}[it.WoType]
		if dev != nil {
			title = fmt.Sprintf("[AI助手] %s %s %s", names[pid], dev.Name, it.WoType)
			content += fmt.Sprintf("【设备】%s（%s），当前%s，健康度 %.1f，累计运行 %s 小时\n", dev.Name, dev.Code, aiDevStatus[dev.Status], dev.Health, ai.FmtNum(dev.RunHours))
			if kb := h.aiKBSearch(dev.Category+" "+it.Keyword+" 维护", 1); len(kb) > 0 {
				content += "【参考】" + kb[0].Title + "：" + kb[0].Content + "\n"
				tr.step("tool", "知识库 kb.search", dev.Category, "引用《"+kb[0].Title+"》")
			}
		} else {
			title = "[AI助手] " + strings.TrimPrefix(strings.TrimPrefix(title, "帮我"), "请")
		}
		due := time.Now().Add(map[int]time.Duration{1: 4 * time.Hour, 2: 24 * time.Hour, 3: 72 * time.Hour}[it.Priority])
		var choices []gin.H
		if pid == 0 {
			for _, id := range sc.PlantIDs {
				choices = append(choices, gin.H{"id": id, "name": names[id]})
			}
		}
		draft := gin.H{"plantId": pid, "type": it.WoType, "title": title, "content": content + "【说明】本工单由 AI 生成草稿，需人工确认后派发。",
			"priority": it.Priority, "assignee": assignee, "dueAt": due, "fromAi": true, "status": "draft"}
		cards = append(cards, gin.H{"type": "draft", "draft": draft, "plants": choices})
		tr.step("draft", "生成工单草稿", it.WoType, "未写入数据库，等待人工确认")
		reply = "已按你的描述起草工单，请核对厂站、类型、优先级和内容；点击“确认生成草稿”后才会写入工单系统，再在工作台人工派发。"
		if pid == 0 {
			reply = "已起草工单，但没识别到具体厂站，请先在卡片里选择厂站再确认。"
			conf = 0.7
		} else {
			conf = 0.88
		}
	case "knowledge":
		kb := h.aiKBSearch(msg, 3)
		tr.step("tool", "知识库 kb.search", msg, fmt.Sprintf("命中 %d 篇", len(kb)))
		if len(kb) == 0 {
			reply = "知识库里没有找到相关条款，可以换个关键词，例如“总氮超标”“鼓风机振动”“有限空间”。"
			conf = 0.5
		} else {
			reply = fmt.Sprintf("根据《%s》：%s", kb[0].Title, kb[0].Content)
			conf = math.Min(0.95, 0.7+0.08*float64(len(kb)))
		}
		var list []gin.H
		for _, k := range kb {
			list = append(list, gin.H{"code": k.Code, "title": k.Title, "category": k.Category, "content": k.Content, "source": k.Source, "version": k.Version})
		}
		cards = append(cards, gin.H{"type": "docs", "list": list})
	case "nav":
		var navs []model.NavItem
		h.DB.Where("level = 2").Find(&navs)
		var hit *model.NavItem
		best := 0
		kw := strings.ReplaceAll(it.Keyword, " ", "")
		for i := range navs {
			n := navs[i]
			if strings.Contains(kw, n.Name) || (kw != "" && strings.Contains(n.Name, kw)) {
				if l := len(n.Name); l > best {
					best, hit = l, &navs[i]
				}
			}
		}
		tr.step("tool", "导航 nav.match", kw, map[bool]string{true: "匹配到页面", false: "未匹配"}[hit != nil])
		if hit == nil {
			reply = "没找到“" + it.Keyword + "”对应的页面，可以说“打开智能问数”“进入预测优化”等。"
			conf = 0.5
		} else {
			reply = fmt.Sprintf("好的，为你打开「%s」：%s。", hit.Name, hit.Desc)
			cards = append(cards, gin.H{"type": "nav", "path": hit.Path, "name": hit.Name, "desc": hit.Desc})
			conf = 0.97
		}
	}
	if cards == nil {
		cards = []gin.H{}
	}
	out["reply"], out["cards"], out["trace"], out["confidence"], out["suggestions"] = reply, cards, tr.steps, math.Round(conf*100)/100, sugg
	out["elapsedMs"] = time.Since(tr.t).Milliseconds()
	h.recordAudit(c, "ai.assistant.chat", c.Request.URL.Path, fmt.Sprintf("AI 助手对话（意图=%s）", it.Kind), http.StatusOK)
	resp.OK(c, out)
}

// aiFindDevices 设备检索：类别/名称关键词 + 编号（2# 不误中 12#）+ 状态；名称含关键词者优先，按健康度升序
func (h *H) aiFindDevices(plants []uint, kw, no, status string, n int) ([]model.Device, int64) {
	q := h.DB.Model(&model.Device{}).Where("plant_id IN ?", plants)
	if kw != "" {
		q = q.Where("name LIKE ? OR category = ?", "%"+kw+"%", kw)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if no == "" {
		var total int64
		q.Count(&total)
		var devs []model.Device
		q.Order("health").Limit(n).Find(&devs)
		return devs, total
	}
	var cand []model.Device
	q.Where("name LIKE ?", "%"+no+"%").Order("health").Limit(500).Find(&cand)
	var hit, named []model.Device
	for _, d := range cand {
		i := strings.Index(d.Name, no)
		for i >= 0 {
			if i == 0 || d.Name[i-1] < '0' || d.Name[i-1] > '9' {
				hit = append(hit, d)
				if strings.Contains(d.Name, kw) {
					named = append(named, d)
				}
				break
			}
			j := strings.Index(d.Name[i+1:], no)
			if j < 0 {
				break
			}
			i += 1 + j
		}
	}
	if len(named) > 0 {
		hit = named
	}
	total := int64(len(hit))
	if len(hit) > n {
		hit = hit[:n]
	}
	return hit, total
}

// aiSeedStatic 幂等补齐静态配置：视觉算法仓、知识库
func (h *H) aiSeedStatic() {
	for _, a := range aiVisionSeed {
		var n int64
		h.DB.Model(&AIVisionAlgo{}).Where("code = ?", a.Code).Count(&n)
		if n == 0 {
			x := a
			h.DB.Create(&x)
		}
	}
	for _, k := range aiKBSeed {
		var n int64
		h.DB.Model(&AIKnowledge{}).Where("code = ?", k.Code).Count(&n)
		if n == 0 {
			x := k
			h.DB.Create(&x)
		}
	}
}
