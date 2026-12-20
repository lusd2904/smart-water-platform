package handler

// T25 第 4 批 F4：时序库状态、设备影子回执、告警联动。
// 只有 iot_f4_alarm_rules 落库。其余接口读已有表，读时计算。

import (
	"encoding/json"
	"log"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	iotF4AckTimeoutMin = 15
	iotF4CodeMax       = 200
	iotF4Note          = "演示口径，非考核。影子、时序状态和告警联动按已有表读时计算；只有告警联动规则是一次性种子。iot-sim 未订阅配置下发主题，设备未上报 cfgVersion 时回执保持待回执。"
	iotF4Caliber       = "演示口径，非考核"
	iotF4MigKey        = "t25_iot_f4_seed"
	iotF4SeriesWindow  = 24 * time.Hour
)

// IotF4AlarmRule 告警联动规则。阈值、变化率、持续时长都写在同一行，0 表示该条不参与判定。
type IotF4AlarmRule struct {
	ID         uint    `gorm:"primaryKey" json:"id"`
	Code       string  `gorm:"size:64;index" json:"code"`
	Kind       string  `gorm:"size:16" json:"kind"`
	Name       string  `gorm:"size:64" json:"name"`
	Dir        string  `gorm:"size:8" json:"dir"`
	Threshold  float64 `json:"threshold"`
	RateLimit  float64 `json:"rateLimit"`
	SustainMin int     `json:"sustainMin"`
	Level      int     `json:"level"`
	Preset     int     `json:"preset"`
	Team       string  `gorm:"size:32" json:"team"`
	Suggest    string  `gorm:"size:255" json:"suggest"`
	Keywords   string  `gorm:"size:64" json:"keywords"`
}

func (IotF4AlarmRule) TableName() string { return "iot_f4_alarm_rules" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if err := h.iotF4Install(); err != nil {
			log.Printf("[iot-f4] 建表或规则种子: %v", err)
		}
		g := a.Group("/iot")
		g.GET("/ts/status", h.iotF4TSStatus)
		g.GET("/devices/:code/shadow", h.iotF4Shadow)
		g.GET("/shadows/latest", h.iotF4ShadowsLatest)
		g.GET("/alarms/linkage-stats", h.iotF4LinkageStats)
		g.GET("/alarms/:id/linkage", h.iotF4AlarmLinkage)
	})
}

func (h *H) iotF4Install() error {
	if h == nil || h.DB == nil {
		return nil
	}
	if err := h.DB.AutoMigrate(&IotF4AlarmRule{}, &SwMigration{}); err != nil {
		return err
	}
	// 关闭演示数据开关时跳过告警联动演示规则播种，且不写入 sw_migrations 键。
	if !h.DemoSeedEnabled() {
		return nil
	}
	_, err := h.migrateOnce(iotF4MigKey, iotF4SeedRules)
	return err
}

type iotF4RuleDef struct {
	code, kind, name, dir, team, suggest, match string
	threshold, rate                             float64
	sustain, level, preset                      int
}

func iotF4Catalog() []iotF4RuleDef {
	return []iotF4RuleDef{
		{"cod_out", "metric", "出水COD", "high", "运行班组", "核对在线 COD 与许可证限值，必要时调整曝气或投药，并通知化验复核。", "", 30, 0.30, 60, 2, 1},
		{"nh3_out", "metric", "出水氨氮", "high", "运行班组", "核对出水氨氮，检查硝化效果和曝气，超限时提高回流或减负荷。", "", 1.5, 0.25, 60, 1, 2},
		{"tn_out", "metric", "出水总氮", "high", "运行班组", "核对出水总氮，评估碳源投加，避免只看瞬时值。", "", 10, 0.20, 60, 2, 3},
		{"tp_out", "metric", "出水总磷", "high", "运行班组", "核对出水总磷和除磷药剂，确认沉淀池出水。", "", 0.3, 0.20, 60, 2, 4},
		{"nh3_in", "metric", "进水氨氮", "high", "运行班组", "进水氨氮冲击时提前补碳源并关注出水氨氮。", "氨氮", 35, 0.40, 60, 2, 5},
		{"cod_in", "metric", "进水COD", "high", "运行班组", "进水 COD 升高时核对来水并准备应急投药。", "", 400, 0.40, 60, 3, 6},
		{"tn_in", "metric", "进水总氮", "high", "运行班组", "进水总氮偏高时评估碳源和回流。", "", 50, 0.30, 60, 3, 1},
		{"tp_in", "metric", "进水总磷", "high", "运行班组", "进水总磷偏高时检查化学除磷储备。", "", 6, 0.30, 60, 3, 2},
		{"do_avg", "metric", "生物池DO", "low", "运行班组", "好氧段 DO 偏低时检查风机和曝气阀，避免长时间低于设定。", "DO", 1.5, 0.25, 40, 2, 7},
		{"mlss", "metric", "MLSS", "high", "运行班组", "污泥浓度偏高时安排排泥，避免只看一次化验。", "", 6000, 0.20, 120, 3, 8},
		{"level", "prop", "前池液位", "high", "泵站运维班", "前池液位越限时确认泵组开启和下游畅通。", "液位", 4.2, 0.15, 10, 2, 3},
		{"h2s", "prop", "硫化氢", "high", "安全员", "立即通风检测，无关人员撤离，浓度回落后再进入。", "H2S,硫化氢", 10, 0.30, 5, 1, 4},
		{"vib_de", "prop", "驱动端振动", "high", "设备维修班", "安排轴承和对中检查，必要时停机检修。", "振动", 4.5, 0.30, 15, 1, 5},
		{"cod", "prop", "排水户COD", "high", "运行班组", "夜间 COD 突升时先复核在线仪，再安排溯源，不直接定性偷排。", "偷排", 500, 0.50, 20, 2, 6},
		{"opening", "prop", "闸门开度", "high", "运行班组", "开度异常时只读核对现场，本页不下发控制。", "开度", 90, 0.20, 10, 3, 1},
		{"seep", "prop", "渗压", "high", "运行班组", "渗压升高时对照堤防警戒，安排巡查。", "渗压", 300, 0.20, 30, 2, 2},
		{"turb", "prop", "浊度", "high", "运行班组", "浊度越限时核对仪表并查看滤池或沉淀。", "浊度", 20, 0.30, 30, 3, 3},
		{"noise", "prop", "噪声", "high", "设备维修班", "噪声升高时检查机泵，夜间优先复核是否为施工。", "噪声", 85, 0.20, 10, 3, 1},
		{"cl", "prop", "余氯", "high", "运行班组", "余氯偏高时核对加氯量，避免长时间超上限。", "余氯", 2, 0.30, 30, 2, 2},
		{"ph", "prop", "pH", "high", "运行班组", "pH 偏高时核对进出水，必要时取样复测。", "pH", 9, 0.10, 30, 3, 3},
		{"temp_de", "prop", "驱动端温度", "high", "设备维修班", "轴承温度升高时检查冷却和润滑。", "温度", 80, 0.20, 15, 2, 5},
	}
}

func iotF4Jitter(rng *rand.Rand, v float64) float64 {
	f := rng.Float64()
	if v == 0 {
		return 0
	}
	return math.Round(v*(0.97+f*0.06)*1000) / 1000
}

func iotF4SeedRules(tx *gorm.DB) error {
	var n int64
	if err := tx.Model(&IotF4AlarmRule{}).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	rng := rand.New(rand.NewSource(20261214))
	catalog := iotF4Catalog()
	if len(catalog) > 300 {
		return errF4("规则种子超过 300 行")
	}
	rows := make([]IotF4AlarmRule, 0, len(catalog))
	for _, d := range catalog {
		dir := d.dir
		if dir == "" {
			dir = "high"
		}
		rows = append(rows, IotF4AlarmRule{
			Code: d.code, Kind: d.kind, Name: d.name, Dir: dir,
			Threshold: iotF4Jitter(rng, d.threshold), RateLimit: iotF4Jitter(rng, d.rate),
			SustainMin: d.sustain, Level: d.level, Preset: d.preset,
			Team: d.team, Suggest: d.suggest, Keywords: d.match,
		})
	}
	return tx.Create(&rows).Error
}

type errF4 string

func (e errF4) Error() string { return string(e) }

type f4Sample struct {
	TS time.Time
	V  float64
}

type f4Basis struct {
	Dir              string
	HasSamples       bool
	ThresholdHit     bool
	ThresholdArmed   bool
	ThresholdActual  *float64
	ThresholdLimit   float64
	RateHit          bool
	RateArmed        bool
	RateActual       *float64
	RateLimit        float64
	SustainHit       bool
	SustainArmed     bool
	SustainActualMin int
	SustainNeedMin   int
}

func f4Judge(samples []f4Sample, threshold, rate float64, sustainMin int, dir string) f4Basis {
	b := f4Basis{ThresholdLimit: threshold, RateLimit: rate, SustainNeedMin: sustainMin}
	if dir != "low" {
		dir = "high"
	}
	b.Dir = dir
	cp := append([]f4Sample(nil), samples...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].TS.Before(cp[j].TS) })
	b.HasSamples = len(cp) > 0
	b.ThresholdArmed = threshold > 0
	b.RateArmed = rate > 0
	b.SustainArmed = threshold > 0 && sustainMin > 0
	if len(cp) == 0 {
		return b
	}
	last := cp[len(cp)-1].V
	if b.ThresholdArmed {
		b.ThresholdActual = f4Ptr(last)
		if dir == "low" {
			b.ThresholdHit = last < threshold
		} else {
			b.ThresholdHit = last > threshold
		}
	}
	if b.RateArmed && len(cp) >= 2 {
		prev := cp[len(cp)-2].V
		if prev != 0 {
			r := math.Abs(last-prev) / math.Abs(prev)
			b.RateActual = f4Ptr(math.Round(r*1000) / 1000)
			b.RateHit = r+1e-9 >= rate
		}
	}
	if b.SustainArmed {
		over := func(v float64) bool {
			if dir == "low" {
				return v < threshold
			}
			return v > threshold
		}
		end := cp[len(cp)-1]
		if over(end.V) {
			i := len(cp) - 1
			for i > 0 && over(cp[i-1].V) {
				i--
			}
			min := int(end.TS.Sub(cp[i].TS) / time.Minute)
			if min < 0 {
				min = 0
			}
			b.SustainActualMin = min
			b.SustainHit = min >= sustainMin
		}
	}
	return b
}

func f4Ptr(v float64) *float64 { return &v }

func f4EvidenceCodes(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var arr []struct {
		Type string `json:"type"`
		Ref  string `json:"ref"`
	}
	if json.Unmarshal([]byte(raw), &arr) == nil {
		var out []string
		for _, e := range arr {
			if e.Type == "metric" && strings.TrimSpace(e.Ref) != "" {
				out = append(out, e.Ref)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	var one struct {
		Type string `json:"type"`
		Ref  string `json:"ref"`
	}
	if json.Unmarshal([]byte(raw), &one) == nil && one.Type == "metric" && one.Ref != "" {
		return []string{one.Ref}
	}
	return nil
}

func f4PickRule(rules []IotF4AlarmRule, alarm model.Alarm) *IotF4AlarmRule {
	text := alarm.Title + "\n" + alarm.Content
	codes := f4EvidenceCodes(alarm.Evidence)
	bestScore := 0
	var best *IotF4AlarmRule
	for i := range rules {
		r := &rules[i]
		score := 0
		for _, c := range codes {
			if c == r.Code {
				score = 100
			}
		}
		if r.Code != "" && strings.Contains(text, r.Code) {
			if score < 80 {
				score = 80
			}
		}
		if r.Name != "" && strings.Contains(text, r.Name) {
			s := 60 + len([]rune(r.Name))
			if s > score {
				score = s
			}
		}
		for _, kw := range strings.Split(r.Keywords, ",") {
			kw = strings.TrimSpace(kw)
			if kw != "" && strings.Contains(text, kw) {
				s := 50 + len([]rune(kw))
				if s > score {
					score = s
				}
			}
		}
		if score > bestScore {
			bestScore = score
			cp := *r
			best = &cp
		}
	}
	return best
}

func f4Ack(hasCfg bool, cfg, desired int, updated, now time.Time, timeout time.Duration) string {
	if desired > 0 && hasCfg && cfg >= desired {
		return "acked"
	}
	if desired > 0 && !updated.IsZero() && now.Sub(updated) > timeout {
		return "timeout"
	}
	return "pending"
}

func f4AckText(s string) string {
	switch s {
	case "acked":
		return "已回执"
	case "timeout":
		return "回执超时"
	default:
		return "待回执"
	}
}

func f4JSONMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}
	}
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return map[string]any{}
	}
	v = iotScrub(v)
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return map[string]any{}
	}
	return m
}

type f4Prop struct {
	Code  string
	Value any
	At    *time.Time
}

func f4Reported(raw string) ([]f4Prop, map[string]any) {
	root := f4JSONMap(raw)
	var at *time.Time
	if t := f4TimeAny(root["ts"]); t != nil && !t.IsZero() {
		at = t
	}
	if p, ok := root["props"].(map[string]any); ok {
		keys := make([]string, 0, len(p))
		for k := range p {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		props := make([]f4Prop, 0, len(keys))
		for _, k := range keys {
			props = append(props, f4Prop{Code: k, Value: p[k], At: at})
		}
		return props, root
	}
	var keys []string
	for k := range root {
		switch k {
		case "ts", "seq", "maint", "fault", "backfill":
			continue
		default:
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	props := make([]f4Prop, 0, len(keys))
	for _, k := range keys {
		props = append(props, f4Prop{Code: k, Value: root[k], At: at})
	}
	return props, root
}

func f4TimeAny(v any) *time.Time {
	switch n := v.(type) {
	case float64:
		t := f4Unix(n)
		if t.IsZero() {
			return nil
		}
		return &t
	case string:
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00"} {
			if t, err := time.Parse(layout, n); err == nil {
				return &t
			}
		}
	}
	return nil
}

func f4Unix(n float64) time.Time {
	if n > 1e12 {
		return time.UnixMilli(int64(n))
	}
	if n > 1e9 {
		return time.Unix(int64(n), 0)
	}
	return time.Time{}
}

func f4AsInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(math.Round(n)), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		if err != nil {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func f4Float(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func f4Same(a, b any) bool {
	af, aok := f4Float(a)
	bf, bok := f4Float(b)
	if aok && bok {
		return math.Abs(af-bf) < 1e-6
	}
	return fmtSprint(a) == fmtSprint(b)
}

func fmtSprint(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func f4ReportedCfg(m map[string]any) (int, bool) {
	if m == nil {
		return 0, false
	}
	if v, ok := f4AsInt(m["cfgVersion"]); ok {
		return v, true
	}
	if props, ok := m["props"].(map[string]any); ok {
		if v, ok := f4AsInt(props["cfgVersion"]); ok {
			return v, true
		}
	}
	return 0, false
}

func f4DesiredVer(col int, desired map[string]any) int {
	if v, ok := f4AsInt(desired["cfgVersion"]); ok {
		return v
	}
	if col > 0 {
		return col
	}
	return 0
}

func f4Differs(hasDes bool, des, rep any, hasRep bool) bool {
	if !hasDes {
		return false
	}
	if !hasRep {
		return true
	}
	return !f4Same(des, rep)
}

func f4ShadowTable(desired map[string]any, props []f4Prop) []gin.H {
	type cell struct {
		rep, des       any
		hasRep, hasDes bool
		at             *time.Time
	}
	cells := map[string]*cell{}
	var order []string
	cellOf := func(k string) *cell {
		if c, ok := cells[k]; ok {
			return c
		}
		c := &cell{}
		cells[k] = c
		order = append(order, k)
		return c
	}
	for _, p := range props {
		if p.Code == "" {
			continue
		}
		c := cellOf(p.Code)
		c.rep = p.Value
		c.hasRep = true
		c.at = p.At
	}
	if desired == nil {
		desired = map[string]any{}
	}
	if limits, ok := desired["alarmLimit"].(map[string]any); ok {
		for k, v := range limits {
			c := cellOf(k)
			c.des = v
			c.hasDes = true
		}
	}
	for k, v := range desired {
		if k == "alarmLimit" {
			continue
		}
		c := cellOf(k)
		if !c.hasDes {
			c.des = v
			c.hasDes = true
		}
	}
	sort.Strings(order)
	out := make([]gin.H, 0, len(order))
	for _, k := range order {
		c := cells[k]
		row := gin.H{
			"key":      k,
			"reported": nil,
			"desired":  nil,
			"diff":     f4Differs(c.hasDes, c.des, c.rep, c.hasRep),
		}
		if c.hasRep {
			row["reported"] = c.rep
		}
		if c.hasDes {
			row["desired"] = c.des
		}
		if c.at != nil {
			row["at"] = *c.at
		}
		out = append(out, row)
	}
	return out
}

func f4SplitCodes(raw string, max int) (out []string, truncated bool) {
	if max <= 0 {
		max = iotF4CodeMax
	}
	seen := map[string]bool{}
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		if len(out) >= max {
			truncated = true
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out, truncated
}

func f4ValueMap(props []f4Prop) map[string]any {
	out := map[string]any{}
	for _, p := range props {
		if p.Code == "" || p.Code == "cfgVersion" || p.Code == "cfg_version" {
			continue
		}
		out[p.Code] = p.Value
	}
	if len(out) == 0 {
		return map[string]any{}
	}
	return out
}

func f4ArmWord(armed, hit bool) string {
	if !armed {
		return "未设"
	}
	if hit {
		return "命中"
	}
	return "未命中"
}

func f4FmtPtr(p *float64) string {
	if p == nil {
		return "无"
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

func f4BasisText(b f4Basis) string {
	if !b.HasSamples {
		return " 当前没有可用曲线，阈值、变化率和持续时长的实际值空缺。"
	}
	return " 阈值实际 " + f4FmtPtr(b.ThresholdActual) + "（限值 " + strconv.FormatFloat(b.ThresholdLimit, 'f', -1, 64) + "，" + f4ArmWord(b.ThresholdArmed, b.ThresholdHit) +
		"）；变化率实际 " + f4FmtPtr(b.RateActual) + "（限值 " + strconv.FormatFloat(b.RateLimit, 'f', -1, 64) + "，" + f4ArmWord(b.RateArmed, b.RateHit) +
		"）；持续 " + strconv.Itoa(b.SustainActualMin) + " 分钟（要求 " + strconv.Itoa(b.SustainNeedMin) + " 分钟，" + f4ArmWord(b.SustainArmed, b.SustainHit) + "）。"
}

func f4LevelName(level int) string {
	switch level {
	case 1:
		return "紧急"
	case 2:
		return "重要"
	case 3:
		return "一般"
	default:
		return "重要"
	}
}

func f4Team(cat string, rule *IotF4AlarmRule) string {
	if rule != nil && rule.Team != "" {
		return rule.Team
	}
	switch cat {
	case "设备":
		return "设备维修班"
	case "安全":
		return "安全员"
	case "管网":
		return "管网养护一班"
	default:
		return "运行班组"
	}
}
