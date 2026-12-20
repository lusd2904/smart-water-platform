package handler

// T17 业务办理端 —— 基础配置：表单设计（字段配置 + 前端预览）、流程配置（节点/时限）、报表模板（指标组合 + 数据预览）
//
// 流程配置的节点 key 与业务状态绑定（工单节点对应 woFlow 的 pending/processing/review），页面只允许改名称、处理角色和时限；
// 工单建单默认时限 = h.bizFlowHours("workorder", prio)，即节点时限之和按优先级缩放（1 紧急 ×0.5、2 重要 ×1、3 一般 ×1.5）。
// 写接口统一要求 config.edit（集团层级按钮）。

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------- 表

// BizFormField 表单字段
type BizFormField struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // text|number|select|date|textarea
	Required    bool     `json:"required"`
	Unit        string   `json:"unit,omitempty"`
	Options     []string `json:"options,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
}

// BizFormDef 表单定义
type BizFormDef struct {
	model.Base
	Code       string         `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string         `gorm:"size:64" json:"name"`
	Category   string         `gorm:"size:16" json:"category"` // 运行填报|工单任务|物资采购|运维考核
	FieldsJSON string         `gorm:"column:fields;type:text" json:"-"`
	Fields     []BizFormField `gorm:"-" json:"fields"`
	Enabled    bool           `json:"enabled"`
	Version    int            `json:"version"`
	Updater    string         `gorm:"size:64" json:"updater"`
	Remark     string         `gorm:"type:text" json:"remark"`
}

func (BizFormDef) TableName() string { return "biz_form_defs" }

// BizFlowNode 流程节点
type BizFlowNode struct {
	Key   string  `json:"key"`
	Name  string  `json:"name"`
	Role  string  `json:"role"`  // 处理角色说明
	Hours float64 `json:"hours"` // 节点时限（小时）
}

// BizFlowDef 流程定义
type BizFlowDef struct {
	model.Base
	Code      string        `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string        `gorm:"size:64" json:"name"`
	Biz       string        `gorm:"size:128" json:"biz"` // 适用业务说明
	NodesJSON string        `gorm:"column:nodes;type:text" json:"-"`
	Nodes     []BizFlowNode `gorm:"-" json:"nodes"`
	Version   int           `json:"version"`
	Updater   string        `gorm:"size:64" json:"updater"`
	Remark    string        `gorm:"type:text" json:"remark"`
	Total     float64       `gorm:"-" json:"total"`
}

func (BizFlowDef) TableName() string { return "biz_flow_defs" }

// BizReportTpl 报表模板（业务端自用，不复用系统 report_templates）
type BizReportTpl struct {
	model.Base
	Name     string `gorm:"size:64" json:"name"`
	Category string `gorm:"size:16" json:"category"`  // 日报|周报|月报|专题
	Period   string `gorm:"size:16" json:"period"`    // daily|weekly|monthly
	Metrics  string `gorm:"type:text" json:"metrics"` // 指标编码，逗号分隔
	Chart    string `gorm:"size:16" json:"chart"`     // line|bar|table
	Enabled  bool   `json:"enabled"`
	Updater  string `gorm:"size:64" json:"updater"`
	Remark   string `gorm:"type:text" json:"remark"`
}

func (BizReportTpl) TableName() string { return "biz_report_tpls" }

var bizFormTypes = map[string]bool{"text": true, "number": true, "select": true, "date": true, "textarea": true}
var bizPeriodDays = map[string]int{"daily": 7, "weekly": 14, "monthly": 30}
var bizPrioFactor = map[int]float64{1: 0.5, 2: 1, 3: 1.5}

// 默认流程（库中无记录时兜底，也是演示数据来源）
var bizFlowDefaults = []BizFlowDef{
	{Code: "workorder", Name: "工单流程", Biz: "工单办理：派发接单 → 现场处理 → 审核结案", Nodes: []BizFlowNode{
		{"pending", "派发接单", "厂长 / 运行班组", 2}, {"processing", "现场处理", "运行班组", 20}, {"review", "审核结案", "厂长", 2}}},
	{Code: "purchase", Name: "采购审批流程", Biz: "采购申请：区域审批 →（≥5 万元）集团审批 → 到货入库", Nodes: []BizFlowNode{
		{"pending_region", "区域审批", "区域负责人", 24}, {"pending_group", "集团审批", "集团负责人", 48}, {"approved", "到货入库", "厂站物资员", 168}}},
	{Code: "daily", Name: "运行日报流程", Biz: "运行日报：班组填报 → 厂长审核", Nodes: []BizFlowNode{
		{"draft", "班组填报", "运行班组", 9}, {"submitted", "厂长审核", "厂长", 24}}},
	{Code: "task", Name: "周期任务流程", Biz: "周期任务：生成 → 完成，超时进入督办", Nodes: []BizFlowNode{
		{"todo", "执行任务", "运行班组", 24}, {"supervise", "超时督办", "区域负责人", 24}}},
}

func (f *BizFlowDef) decode() {
	f.Nodes = nil
	if f.NodesJSON != "" {
		_ = json.Unmarshal([]byte(f.NodesJSON), &f.Nodes)
	}
	f.Total = 0
	for _, n := range f.Nodes {
		f.Total += n.Hours
	}
}

func (f *BizFormDef) decode() {
	f.Fields = nil
	if f.FieldsJSON != "" {
		_ = json.Unmarshal([]byte(f.FieldsJSON), &f.Fields)
	}
	if f.Fields == nil {
		f.Fields = []BizFormField{}
	}
}

// bizFlowDef 取流程定义：库中有效记录优先，否则用默认值
func (h *H) bizFlowDef(code string) BizFlowDef {
	var f BizFlowDef
	h.DB.Where("code = ?", code).Limit(1).Find(&f)
	if f.ID > 0 {
		if f.decode(); len(f.Nodes) > 0 {
			return f
		}
	}
	for _, d := range bizFlowDefaults {
		if d.Code == code {
			d.Nodes = append([]BizFlowNode(nil), d.Nodes...)
			for _, n := range d.Nodes {
				d.Total += n.Hours
			}
			return d
		}
	}
	return BizFlowDef{Code: code, Nodes: []BizFlowNode{}}
}

// bizFlowHours 流程总时限（小时），按优先级缩放；至少 1 小时
func (h *H) bizFlowHours(code string, prio int) float64 {
	f := h.bizFlowDef(code)
	k, ok := bizPrioFactor[prio]
	if !ok {
		k = 1
	}
	return math.Max(1, f.Total*k)
}

// ---------------------------------------------------------------- 注册

func (h *H) bizRegConfig(g *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&BizFormDef{}, &BizFlowDef{}, &BizReportTpl{}); err != nil {
		fmt.Println("biz config automigrate:", err)
	}
	bizR(g, "GET", "/forms", "表单列表", h.bizFormList)
	bizR(g, "GET", "/forms/:id", "表单详情", h.bizFormDetail)
	bizR(g, "POST", "/forms", "新增表单", bizNeed("config.edit"), h.bizFormSave)
	bizR(g, "PUT", "/forms/:id", "修改表单", bizNeed("config.edit"), h.bizFormSave)
	bizR(g, "GET", "/flows", "流程列表", h.bizFlowList)
	bizR(g, "PUT", "/flows/:id", "修改流程节点时限", bizNeed("config.edit"), h.bizFlowSave)
	bizR(g, "GET", "/metrics", "报表可选指标", h.bizMetricList)
	bizR(g, "GET", "/report-tpls", "报表模板列表", h.bizReportTplList)
	bizR(g, "POST", "/report-tpls", "新增报表模板", bizNeed("config.edit"), h.bizReportTplSave)
	bizR(g, "PUT", "/report-tpls/:id", "修改报表模板", bizNeed("config.edit"), h.bizReportTplSave)
	bizR(g, "GET", "/report-tpls/:id/preview", "报表模板预览", h.bizReportTplPreview)
	if h.DemoSeedEnabled() {
		h.bizSeedConfig()
	}
}

// ---------------------------------------------------------------- 表单设计

func (h *H) bizFormList(c *gin.Context) {
	var list []BizFormDef
	q := h.DB.Order("category, id")
	if cat := c.Query("category"); cat != "" {
		q = q.Where("category = ?", cat)
	}
	q.Find(&list)
	for i := range list {
		list[i].decode()
	}
	resp.OK(c, list)
}

func (h *H) bizFormDetail(c *gin.Context) {
	var f BizFormDef
	if h.DB.Limit(1).Find(&f, c.Param("id")); f.ID == 0 {
		resp.Fail(c, 404, "表单不存在")
		return
	}
	f.decode()
	resp.OK(c, f)
}

func bizCheckFields(fs []BizFormField) error {
	if len(fs) == 0 {
		return fmt.Errorf("请至少配置一个字段")
	}
	seen := map[string]bool{}
	for i := range fs {
		f := &fs[i]
		f.Key, f.Label, f.Unit = strings.TrimSpace(f.Key), strings.TrimSpace(f.Label), strings.TrimSpace(f.Unit)
		if f.Key == "" || f.Label == "" {
			return fmt.Errorf("第 %d 个字段的标识和名称必填", i+1)
		}
		if seen[f.Key] {
			return fmt.Errorf("字段标识「%s」重复", f.Key)
		}
		seen[f.Key] = true
		if !bizFormTypes[f.Type] {
			return fmt.Errorf("字段「%s」类型无效", f.Label)
		}
		if f.Type == "select" {
			opts := []string{}
			for _, o := range f.Options {
				if o = strings.TrimSpace(o); o != "" {
					opts = append(opts, o)
				}
			}
			if len(opts) == 0 {
				return fmt.Errorf("下拉字段「%s」至少需要一个选项", f.Label)
			}
			f.Options = opts
		} else {
			f.Options = nil
		}
		if f.Type != "number" {
			f.Min, f.Max = nil, nil
		} else if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
			return fmt.Errorf("字段「%s」最小值大于最大值", f.Label)
		}
	}
	return nil
}

func (h *H) bizFormSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Code     string         `json:"code"`
		Name     string         `json:"name"`
		Category string         `json:"category"`
		Fields   []BizFormField `json:"fields"`
		Enabled  *bool          `json:"enabled"`
		Remark   string         `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "表单名称必填")
		return
	}
	if err := bizCheckFields(in.Fields); err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	var f BizFormDef
	if id := c.Param("id"); id != "" {
		if h.DB.Limit(1).Find(&f, id); f.ID == 0 {
			resp.Fail(c, 404, "表单不存在")
			return
		}
	} else {
		f.Code, f.Enabled = strings.TrimSpace(in.Code), true
		if f.Code == "" {
			f.Code = "form_" + bizNow().Format("060102150405")
		}
		var n int64
		if h.DB.Model(&BizFormDef{}).Where("code = ?", f.Code).Count(&n); n > 0 {
			resp.Fail(c, 400, "表单编码已存在")
			return
		}
	}
	if in.Enabled != nil {
		f.Enabled = *in.Enabled
	}
	f.Name, f.Category, f.Remark, f.Updater = strings.TrimSpace(in.Name), strings.TrimSpace(in.Category), in.Remark, b.User.Name
	f.FieldsJSON, f.Version = bizJSON(in.Fields), f.Version+1
	if err := h.DB.Save(&f).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	f.decode()
	resp.OK(c, f)
}

// ---------------------------------------------------------------- 流程配置

func (h *H) bizFlowList(c *gin.Context) {
	var list []BizFlowDef
	h.DB.Order("id").Find(&list)
	have := map[string]bool{}
	for i := range list {
		list[i].decode()
		have[list[i].Code] = true
	}
	for _, d := range bizFlowDefaults { // 未落库的默认流程只读展示
		if !have[d.Code] {
			list = append(list, h.bizFlowDef(d.Code))
		}
	}
	resp.OK(c, list)
}

func (h *H) bizFlowSave(c *gin.Context) {
	b := bizGet(c)
	var f BizFlowDef
	if h.DB.Limit(1).Find(&f, c.Param("id")); f.ID == 0 {
		resp.Fail(c, 404, "流程不存在")
		return
	}
	f.decode()
	var in struct {
		Name   string        `json:"name"`
		Remark *string       `json:"remark"`
		Nodes  []BizFlowNode `json:"nodes"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Nodes) != len(f.Nodes) {
		resp.Fail(c, 400, "节点与业务状态绑定，不能增删节点")
		return
	}
	for i, n := range in.Nodes {
		if n.Key != f.Nodes[i].Key {
			resp.Fail(c, 400, "节点顺序或标识不能修改")
			return
		}
		if strings.TrimSpace(n.Name) == "" || n.Hours < 0 || n.Hours > 720 {
			resp.Fail(c, 400, fmt.Sprintf("节点「%s」名称必填，时限需在 0~720 小时之间", f.Nodes[i].Name))
			return
		}
		in.Nodes[i].Name, in.Nodes[i].Role = strings.TrimSpace(n.Name), strings.TrimSpace(n.Role)
	}
	if s := strings.TrimSpace(in.Name); s != "" {
		f.Name = s
	}
	if in.Remark != nil {
		f.Remark = *in.Remark
	}
	f.NodesJSON, f.Version, f.Updater = bizJSON(in.Nodes), f.Version+1, b.User.Name
	if err := h.DB.Save(&f).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	f.decode()
	resp.OK(c, f)
}

// ---------------------------------------------------------------- 报表模板

type bizMetricItem struct {
	Code  string  `json:"code"`
	Name  string  `json:"name"`
	Unit  string  `json:"unit"`
	Group string  `json:"group"` // 化验|运行
	Limit float64 `json:"limit,omitempty"`
}

func (h *H) bizMetricCatalog() []bizMetricItem {
	out := []bizMetricItem{
		{"inflow", "处理水量", "m³", "运行", 0}, {"power", "电耗", "kWh", "运行", 0}, {"power_per", "吨水电耗", "kWh/m³", "运行", 0},
		{"pac", "PAC 投加量", "kg", "运行", 0}, {"carbon", "碳源投加量", "kg", "运行", 0}, {"sludge", "脱水污泥", "t", "运行", 0},
	}
	for _, d := range h.bizLabDefs() {
		out = append(out, bizMetricItem{d.Code, d.Name, d.Unit, "化验", d.Limit})
	}
	return out
}

func (h *H) bizMetricList(c *gin.Context) { resp.OK(c, h.bizMetricCatalog()) }

func (h *H) bizReportTplList(c *gin.Context) {
	var list []BizReportTpl
	h.DB.Order("id").Find(&list)
	resp.OK(c, list)
}

func (h *H) bizReportTplSave(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Name     string   `json:"name"`
		Category string   `json:"category"`
		Period   string   `json:"period"`
		Metrics  []string `json:"metrics"`
		Chart    string   `json:"chart"`
		Enabled  *bool    `json:"enabled"`
		Remark   string   `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "模板名称必填")
		return
	}
	valid := map[string]bool{}
	for _, m := range h.bizMetricCatalog() {
		valid[m.Code] = true
	}
	ms := []string{}
	for _, m := range in.Metrics {
		if valid[m] {
			ms = append(ms, m)
		}
	}
	if len(ms) == 0 {
		resp.Fail(c, 400, "请至少选择一个有效指标")
		return
	}
	if _, ok := bizPeriodDays[in.Period]; !ok {
		in.Period = "daily"
	}
	if in.Chart != "bar" && in.Chart != "table" {
		in.Chart = "line"
	}
	var t BizReportTpl
	if id := c.Param("id"); id != "" {
		if h.DB.Limit(1).Find(&t, id); t.ID == 0 {
			resp.Fail(c, 404, "模板不存在")
			return
		}
	} else {
		t.Enabled = true
	}
	if in.Enabled != nil {
		t.Enabled = *in.Enabled
	}
	t.Name, t.Category, t.Period, t.Metrics, t.Chart = strings.TrimSpace(in.Name), strings.TrimSpace(in.Category), in.Period, strings.Join(ms, ","), in.Chart
	t.Remark, t.Updater = in.Remark, b.User.Name
	if err := h.DB.Save(&t).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, t)
}

// bizReportTplPreview 用所选厂站最近 N 天的化验与日报数据渲染模板
func (h *H) bizReportTplPreview(c *gin.Context) {
	var t BizReportTpl
	if h.DB.Limit(1).Find(&t, c.Param("id")); t.ID == 0 {
		resp.Fail(c, 404, "模板不存在")
		return
	}
	pid, ok := bizPlantIDArg(c, c.Query("plantId"))
	if !ok {
		if !c.IsAborted() {
			resp.Fail(c, 403, "无权查看该厂站")
		}
		return
	}
	n := bizPeriodDays[t.Period]
	if n == 0 {
		n = 7
	}
	now := bizNow()
	days := make([]string, n)
	idx := map[string]int{}
	for i := 0; i < n; i++ {
		days[i] = now.AddDate(0, 0, i-n+1).Format("2006-01-02")
		idx[days[i]] = i
	}
	codes := bizSplit(t.Metrics)
	cat := map[string]bizMetricItem{}
	for _, m := range h.bizMetricCatalog() {
		cat[m.Code] = m
	}
	vals := map[string][]*float64{}
	for _, code := range codes {
		vals[code] = make([]*float64, n)
	}
	set := func(code, day string, v float64) {
		if arr, ok := vals[code]; ok {
			if i, ok := idx[day]; ok {
				x := math.Round(v*1000) / 1000
				arr[i] = &x
			}
		}
	}
	var labs []BizLabRecord
	h.DB.Where("plant_id = ? AND day >= ? AND day <= ? AND code IN ?", pid, days[0], days[n-1], codes).Find(&labs)
	for _, r := range labs {
		set(r.Code, r.Day, r.Value)
	}
	var ds []BizDailyReport
	h.DB.Where("plant_id = ? AND day >= ? AND day <= ?", pid, days[0], days[n-1]).Find(&ds)
	for _, d := range ds {
		set("inflow", d.Day, d.Inflow)
		set("power", d.Day, d.Power)
		set("pac", d.Day, d.Pac)
		set("carbon", d.Day, d.Carbon)
		set("sludge", d.Day, d.Sludge)
		if d.Inflow > 0 {
			set("power_per", d.Day, d.Power/d.Inflow)
		}
	}
	type serie struct {
		bizMetricItem
		Values []*float64 `json:"values"`
		Avg    *float64   `json:"avg"`
		Max    *float64   `json:"max"`
		Min    *float64   `json:"min"`
		Over   int        `json:"over"` // 超限天数
	}
	series := []serie{}
	for _, code := range codes {
		m, ok := cat[code]
		if !ok {
			continue
		}
		s := serie{bizMetricItem: m, Values: vals[code]}
		sum, cnt := 0.0, 0
		for _, v := range s.Values {
			if v == nil {
				continue
			}
			sum, cnt = sum+*v, cnt+1
			if s.Max == nil || *v > *s.Max {
				s.Max = v
			}
			if s.Min == nil || *v < *s.Min {
				s.Min = v
			}
			if m.Limit > 0 && *v > m.Limit {
				s.Over++
			}
		}
		if cnt > 0 {
			avg := math.Round(sum/float64(cnt)*1000) / 1000
			s.Avg = &avg
		}
		series = append(series, s)
	}
	resp.OK(c, gin.H{"tpl": t, "plantId": pid, "plantName": h.plantNames([]uint{pid})[pid], "days": days, "series": series,
		"generatedAt": now.Format(time.DateTime)})
}

// ---------------------------------------------------------------- 演示数据

func bizF(v float64) *float64 { return &v }

func (h *H) bizSeedConfig() {
	db := h.DB
	var n int64
	if db.Model(&BizFlowDef{}).Count(&n); n == 0 {
		for _, d := range bizFlowDefaults {
			f := BizFlowDef{Code: d.Code, Name: d.Name, Biz: d.Biz, NodesJSON: bizJSON(d.Nodes), Version: 1, Updater: "系统初始化"}
			db.Create(&f)
		}
	}
	if db.Model(&BizFormDef{}).Count(&n); n == 0 {
		forms := []struct {
			code, name, cat string
			fields          []BizFormField
		}{
			{"lab", "化验录入单", "运行填报", []BizFormField{
				{Key: "day", Label: "化验日期", Type: "date", Required: true},
				{Key: "cod_out", Label: "出水 COD", Type: "number", Required: true, Unit: "mg/L", Min: bizF(0), Max: bizF(500)},
				{Key: "nh3_out", Label: "出水氨氮", Type: "number", Required: true, Unit: "mg/L", Min: bizF(0), Max: bizF(100)},
				{Key: "tn_out", Label: "出水总氮", Type: "number", Required: true, Unit: "mg/L", Min: bizF(0)},
				{Key: "tp_out", Label: "出水总磷", Type: "number", Required: true, Unit: "mg/L", Min: bizF(0)},
				{Key: "remark", Label: "备注", Type: "textarea"}}},
			{"daily", "运行日报", "运行填报", []BizFormField{
				{Key: "inflow", Label: "处理水量", Type: "number", Required: true, Unit: "m³", Min: bizF(0)},
				{Key: "power", Label: "电耗", Type: "number", Required: true, Unit: "kWh", Min: bizF(0)},
				{Key: "pac", Label: "PAC 投加量", Type: "number", Unit: "kg", Min: bizF(0)},
				{Key: "carbon", Label: "碳源投加量", Type: "number", Unit: "kg", Min: bizF(0)},
				{Key: "sludge", Label: "脱水污泥", Type: "number", Unit: "t", Min: bizF(0)},
				{Key: "runNote", Label: "运行情况", Type: "textarea", Required: true},
				{Key: "equipNote", Label: "设备情况", Type: "textarea"}}},
			{"inspect", "巡检记录", "运行填报", []BizFormField{
				{Key: "shift", Label: "班次", Type: "select", Required: true, Options: []string{"白班", "夜班"}},
				{Key: "route", Label: "巡检路线", Type: "text", Required: true, Placeholder: "如：全厂工艺巡检"},
				{Key: "result", Label: "巡检结论", Type: "select", Required: true, Options: []string{"正常", "存在异常"}},
				{Key: "detail", Label: "异常描述", Type: "textarea"}}},
			{"defect", "设备缺陷登记", "工单任务", []BizFormField{
				{Key: "equip", Label: "设备名称", Type: "text", Required: true},
				{Key: "level", Label: "缺陷等级", Type: "select", Required: true, Options: []string{"紧急", "重要", "一般"}},
				{Key: "found", Label: "发现日期", Type: "date", Required: true},
				{Key: "desc", Label: "缺陷描述", Type: "textarea", Required: true}}},
			{"purchase", "采购申请单", "物资采购", []BizFormField{
				{Key: "title", Label: "采购事由", Type: "text", Required: true},
				{Key: "category", Label: "物资类别", Type: "select", Required: true, Options: bizMaterialCats},
				{Key: "amount", Label: "预估金额", Type: "number", Required: true, Unit: "元", Min: bizF(0)},
				{Key: "reason", Label: "申请理由", Type: "textarea", Required: true}}},
		}
		for _, x := range forms {
			db.Create(&BizFormDef{Code: x.code, Name: x.name, Category: x.cat, FieldsJSON: bizJSON(x.fields), Enabled: true, Version: 1, Updater: "系统初始化"})
		}
	}
	if db.Model(&BizReportTpl{}).Count(&n); n == 0 {
		tpls := []BizReportTpl{
			{Name: "出水水质周报", Category: "周报", Period: "weekly", Metrics: "cod_out,nh3_out,tn_out,tp_out", Chart: "line", Remark: "一级 A 关键指标，超限天数单列"},
			{Name: "运行能耗日报", Category: "日报", Period: "daily", Metrics: "inflow,power,power_per", Chart: "bar", Remark: "处理水量与吨水电耗"},
			{Name: "药耗月报", Category: "月报", Period: "monthly", Metrics: "pac,carbon,sludge", Chart: "table", Remark: "PAC、碳源投加与污泥产量"},
		}
		for i := range tpls {
			tpls[i].Enabled, tpls[i].Updater = true, "系统初始化"
		}
		db.Create(&tpls)
	}
}
