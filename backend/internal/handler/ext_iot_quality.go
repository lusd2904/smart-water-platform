package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// 质量位优先级与口径见 ext_iot.go 文件头。本文件都是纯函数，测试不连库、不连 MQTT。

const (
	iotQOK      int8 = 0
	iotQMissing int8 = 1
	iotQRange   int8 = 2
	iotQFlat    int8 = 3
	iotQSpike   int8 = 4
	iotQMaint   int8 = 5
	iotQFault   int8 = 6
)

const (
	iotFlatRun           = 6   // 连续这么多个相等 analog 才标恒值
	iotSpikeFrac         = 0.3 // 相邻变化超过量程跨度的这个比例才标突变
	iotSkewLimit         = 10 * time.Minute
	iotLateLimit         = 60 * time.Second
	iotAlarmSustain      = 10 * time.Minute
	iotAlarmGap          = 15 * time.Minute
	iotDefaultSampleSec  = 60
	iotOfflinePeriods    = 3
	iotAdapterCheckEvery = 30 * time.Second
)

// t29i7QualityAlarmLevels is the configurable severity table for bad quality values.
// The constants are intentionally centralized so deployments can replace the policy
// without changing the q calculation itself.
var t29i7QualityAlarmLevels = map[int8]int{
	iotQRange: 2,
	iotQFlat:  3,
	iotQSpike: 2,
	iotQFault: 1,
}

// iotPropRule 判定一个属性用的量程和种类。Hi<=Lo 时不判超量程、不判突变。
type iotPropRule struct {
	Kind      string
	Lo, Hi    float64
	SampleSec int
}

type iotQMem struct {
	value float64
	run   int
}

// iotQState 按「设备 + 属性」记住上一个采样，供恒值和突变使用。
type iotQState struct {
	mem map[string]iotQMem
}

func newIotQState() *iotQState { return &iotQState{mem: map[string]iotQMem{}} }

func iotQKey(code, prop string) string { return code + "\x00" + prop }

// iotTelemetry 一条设备报文。Props 里的 nil 表示该属性缺测。
type iotTelemetry struct {
	t29i7Source string
	TS          int64
	Seq         int64
	Props       map[string]*float64
	Maint       bool
	Fault       bool
	Backfill    bool
	PtMaint     map[string]bool // 单点维护标记 points[].flag="M"
	PtFault     map[string]bool // 单点故障标记 points[].flag="F"
}

type iotTelFlags struct {
	Maint bool `json:"maint"`
	Fault bool `json:"fault"`
}

type iotTelPoint struct {
	Code  string   `json:"code"`
	Value *float64 `json:"value"`
	Flag  string   `json:"flag"`
}

// iotParseTelemetry 解析遥测 JSON。约定格式（调研 6.6，iot-sim 按此发布）：
//
//	{"ts":"2026-12-10T08:00:00+08:00","seq":1,"backfill":true,"points":[{"code":"level","value":2.31,"flag":"M"}]}
//
// flag 可选：M 维护、F 故障，只作用于该点。兼容旧格式 {"ts":毫秒,"props":{code:value},"flags":{"maint","fault"}}。
// ts 可为 RFC3339 字符串或毫秒整数；缺少 ts、ts<=0、非法 JSON 返回错误；props/points 都缺时当成没有属性。
func iotParseTelemetry(raw []byte) (iotTelemetry, error) {
	var body struct {
		TS       json.RawMessage     `json:"ts"`
		Seq      int64               `json:"seq"`
		Props    map[string]*float64 `json:"props"`
		Points   []iotTelPoint       `json:"points"`
		Flags    *iotTelFlags        `json:"flags"`
		Backfill bool                `json:"backfill"`
		Source   string              `json:"source"`
		IsDemo   bool                `json:"isDemo"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return iotTelemetry{}, err
	}
	ts, err := iotParseTS(body.TS)
	if err != nil {
		return iotTelemetry{}, err
	}
	out := iotTelemetry{TS: ts, Seq: body.Seq, Props: body.Props, Backfill: body.Backfill, t29i7Source: t29i7TelemetrySource(body.Source, body.IsDemo)}
	if out.Props == nil {
		out.Props = map[string]*float64{}
	}
	for _, p := range body.Points {
		if p.Code == "" {
			continue
		}
		out.Props[p.Code] = p.Value
		switch strings.ToUpper(strings.TrimSpace(p.Flag)) {
		case "M":
			if out.PtMaint == nil {
				out.PtMaint = map[string]bool{}
			}
			out.PtMaint[p.Code] = true
		case "F":
			if out.PtFault == nil {
				out.PtFault = map[string]bool{}
			}
			out.PtFault[p.Code] = true
		}
	}
	if body.Flags != nil {
		out.Maint = body.Flags.Maint
		out.Fault = body.Flags.Fault
	}
	return out, nil
}

// iotParseTS ts 接受 RFC3339 字符串或毫秒整数，返回毫秒。
func iotParseTS(raw json.RawMessage) (int64, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, fmt.Errorf("缺少 ts")
	}
	var ms int64
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return 0, err
		}
		t, err := time.Parse(time.RFC3339, str)
		if err != nil {
			return 0, fmt.Errorf("ts 不是 RFC3339: %w", err)
		}
		ms = t.UnixMilli()
	} else if err := json.Unmarshal(raw, &ms); err != nil {
		return 0, fmt.Errorf("ts 格式不对: %w", err)
	}
	if ms <= 0 {
		return 0, fmt.Errorf("缺少 ts")
	}
	return ms, nil
}

// iotParseTopic 解析 sw/v1/{plantCode}/{productKey}/{deviceCode}/telemetry。
func iotParseTopic(topic string) (plant, product, device string, ok bool) {
	parts := strings.Split(topic, "/")
	if len(parts) != 6 || parts[0] != "sw" || parts[1] != "v1" || parts[5] != "telemetry" {
		return "", "", "", false
	}
	if parts[2] == "" || parts[3] == "" || parts[4] == "" || strings.Contains(parts[4], "+") {
		return "", "", "", false
	}
	return parts[2], parts[3], parts[4], true
}

// iotSelfcheckBad 自检属性是否故障。不认识的属性返回 false（缺测本身不是故障）。
func iotSelfcheckBad(prop string, v float64) bool {
	switch prop {
	case "batt_v":
		return v < 3 || v > 4.3
	case "tilt":
		return v < 0 || v > 30
	case "water_in":
		return v >= 1
	case "case_temp":
		return v < -20 || v > 70
	case "case_hum":
		return v < 0 || v > 95
	default:
		return false
	}
}

// iotAnySelfcheckBad 报文里出现的自检属性有没有故障。没有这些键不算故障。
func iotAnySelfcheckBad(props map[string]*float64) bool {
	for _, p := range []string{"batt_v", "tilt", "water_in", "case_temp", "case_hum"} {
		v := props[p]
		if v == nil {
			continue
		}
		if iotSelfcheckBad(p, *v) {
			return true
		}
	}
	return false
}

// iotSkewFault 设备时间与接收时间偏差超过 10 分钟（早到或迟到都算）。
func iotSkewFault(device, recv time.Time) bool {
	d := recv.Sub(device)
	if d < 0 {
		d = -d
	}
	return d > iotSkewLimit
}

// iotLate 接收时间晚于设备时间 60 秒以上。设备时间在未来不算迟到。
func iotLate(device, recv time.Time) bool {
	return recv.Sub(device) > iotLateLimit
}

// iotJudgeQ 判定一个属性的 q，并更新该键的前值。
// present=false 表示缺测。msgFault / msgMaint 来自整条报文（故障优先于维护）。
// 缺测会清掉前值，避免隔着缺口把恒值或突变连起来。
func iotJudgeQ(st *iotQState, key string, rule iotPropRule, present bool, value float64, msgFault, msgMaint bool) int8 {
	if st.mem == nil {
		st.mem = map[string]iotQMem{}
	}
	prev, hasPrev := st.mem[key]
	q := iotQOK
	switch {
	case msgFault:
		q = iotQFault
	case msgMaint:
		q = iotQMaint
	case !present:
		q = iotQMissing
	case rule.Hi > rule.Lo && (value < rule.Lo || value > rule.Hi):
		q = iotQRange
	case rule.Kind == "analog" && hasPrev && prev.value == value && prev.run+1 >= iotFlatRun:
		q = iotQFlat
	case rule.Kind == "analog" && hasPrev && rule.Hi > rule.Lo && math.Abs(value-prev.value) > iotSpikeFrac*(rule.Hi-rule.Lo):
		q = iotQSpike
	}
	if !present {
		delete(st.mem, key)
		return q
	}
	run := 1
	if hasPrev && prev.value == value {
		run = prev.run + 1
	}
	st.mem[key] = iotQMem{value: value, run: run}
	return q
}

// iotCounts 一条采样对小时统计的增量。口径见文件头。
type iotCounts struct {
	Received int
	Valid    int
	Dup      int
	Late     int
}

// iotTally 把一条（设备，属性，时间）折成统计增量。
// raw 是准备写入读数表的行数（监测点或设备读数，不含厂级指标）。
// raw>0 且全部被唯一键丢弃时只计 dup，不计 received。
// raw==0（只绑了指标，或缺测不落行）计 received。late 与是否重复无关。
func iotTally(raw, dups int, q int8, late bool) iotCounts {
	var c iotCounts
	if late {
		c.Late = 1
	}
	if raw > 0 && dups >= raw {
		c.Dup = 1
		return c
	}
	c.Received = 1
	if q == iotQOK {
		c.Valid = 1
	}
	return c
}

// iotExpected 当前小时已过去 elapsed 时，这些采样周期合计应到点数。超过 1 小时按 1 小时封顶。
func iotExpected(sampleSecs []int, elapsed time.Duration) int {
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > time.Hour {
		elapsed = time.Hour
	}
	n := 0
	for _, sec := range sampleSecs {
		if sec <= 0 {
			continue
		}
		full := 3600 / sec
		if full < 1 {
			full = 1
		}
		n += int(math.Round(float64(full) * float64(elapsed) / float64(time.Hour)))
	}
	return n
}

// iotAggregate 把一整点里的值收成一个数。values 为空时 ok=false，调用方不要补 0。
// integral 把速率按 sampleSec/3600 积成该小时的量（例如 m³/h → m³）。
func iotAggregate(agg string, values []float64, sampleSec int) (float64, bool) {
	if len(values) == 0 {
		return 0, false
	}
	switch agg {
	case "sum":
		s := 0.0
		for _, v := range values {
			s += v
		}
		return s, true
	case "last":
		return values[len(values)-1], true
	case "integral":
		if sampleSec <= 0 {
			sampleSec = 60
		}
		s := 0.0
		for _, v := range values {
			s += v * float64(sampleSec) / 3600
		}
		return s, true
	default:
		s := 0.0
		for _, v := range values {
			s += v
		}
		return s / float64(len(values)), true
	}
}

// iotMetSample 整点汇总前的一个采样。q 非 0 的点不参与计算。
type iotMetSample struct {
	Q     int8
	Value float64
}

// iotAggregateGood 只取 q=0。一个合格点都没有时 ok=false。
func iotAggregateGood(agg string, samples []iotMetSample, sampleSec int) (float64, bool) {
	vals := make([]float64, 0, len(samples))
	for _, s := range samples {
		if s.Q != iotQOK {
			continue
		}
		vals = append(vals, s.Value)
	}
	return iotAggregate(agg, vals, sampleSec)
}

// iotAdapterHeartbeat 适配器心跳报文（sw/v1/GROUP/adapter/{name}/heartbeat）。
type iotAdapterHeartbeat struct {
	TS         int64  `json:"-"`
	Adapter    string `json:"adapter"`
	Protocol   string `json:"protocol"`
	PlantID    uint   `json:"plant_id"`
	PointCount int    `json:"point_count"`
	SampleSec  int    `json:"sample_sec"`
	Status     string `json:"status"`
}

// iotParseAdapterTopic 解析 sw/v1/GROUP/adapter/{name}/heartbeat。
func iotParseAdapterTopic(topic string) (string, bool) {
	parts := strings.Split(topic, "/")
	if len(parts) != 6 || parts[0] != "sw" || parts[1] != "v1" || parts[2] != "GROUP" || parts[3] != "adapter" || parts[5] != "heartbeat" {
		return "", false
	}
	name := strings.TrimSpace(parts[4])
	if name == "" || strings.ContainsAny(name, "+#") {
		return "", false
	}
	return name, true
}

// iotParseAdapterHeartbeat 解析适配器心跳 JSON。ts 必须有效；adapter 缺省时回退主题中的适配器名。
func iotParseAdapterHeartbeat(raw []byte, topicName string) (iotAdapterHeartbeat, error) {
	var body struct {
		TS         json.RawMessage `json:"ts"`
		Adapter    string          `json:"adapter"`
		Protocol   string          `json:"protocol"`
		PlantID    uint            `json:"plant_id"`
		PointCount int             `json:"point_count"`
		SampleSec  int             `json:"sample_sec"`
		Status     string          `json:"status"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return iotAdapterHeartbeat{}, err
	}
	ts, err := iotParseTS(body.TS)
	if err != nil {
		return iotAdapterHeartbeat{}, err
	}
	name := strings.TrimSpace(body.Adapter)
	if name == "" {
		name = strings.TrimSpace(topicName)
	}
	if name == "" {
		return iotAdapterHeartbeat{}, fmt.Errorf("缺少 adapter")
	}
	st := strings.ToLower(strings.TrimSpace(body.Status))
	if st != "online" && st != "offline" && st != "idle" {
		st = "online"
	}
	return iotAdapterHeartbeat{
		TS:         ts,
		Adapter:    name,
		Protocol:   strings.ToLower(strings.TrimSpace(body.Protocol)),
		PlantID:    body.PlantID,
		PointCount: body.PointCount,
		SampleSec:  body.SampleSec,
		Status:     st,
	}, nil
}

// iotTimeoutDuration 超过 3 个采集/心跳周期判离线，周期 <=0 时按默认 60 秒计。
func iotTimeoutDuration(sampleSec int) time.Duration {
	if sampleSec <= 0 {
		sampleSec = iotDefaultSampleSec
	}
	return time.Duration(iotOfflinePeriods*sampleSec) * time.Second
}

func iotAdapterTimeout(sampleSec int) time.Duration { return iotTimeoutDuration(sampleSec) }
func iotDeviceTimeout(sampleSec int) time.Duration  { return iotTimeoutDuration(sampleSec) }

// iotAdapterEffectiveStatus 实时计算适配器状态：超过 3 个周期未收到心跳（或无心跳时未收到报文）判离线。
func iotAdapterEffectiveStatus(adp IotAdapter, now time.Time) string {
	timeout := iotAdapterTimeout(adp.SampleSec)
	if adp.LastHeartbeatAt != nil {
		if now.Sub(*adp.LastHeartbeatAt) > timeout || adp.Status == "offline" {
			return "offline"
		}
		return "online"
	}
	if adp.LastMsgAt != nil {
		if now.Sub(*adp.LastMsgAt) > timeout {
			return "offline"
		}
		return "online"
	}
	if adp.Status == "offline" {
		return "offline"
	}
	return "idle"
}

// iotDeviceOnline 实时判断设备是否在线：标记 online 且距上次上报不超过 3 个采集周期。
func iotDeviceOnline(dev IotDevice, sampleSec int, now time.Time) bool {
	if !dev.Online || dev.LastSeen == nil {
		return false
	}
	return now.Sub(*dev.LastSeen) <= iotDeviceTimeout(sampleSec)
}

// iotRate 计算百分率（保留两位小数），cap100=true 时上限 100。
func iotRate(num, den int64, cap100 bool) float64 {
	if den <= 0 {
		return 0
	}
	v := float64(num) / float64(den) * 100
	if cap100 && v > 100 {
		v = 100
	}
	return math.Round(v*100) / 100
}
