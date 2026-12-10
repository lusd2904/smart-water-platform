package handler

import (
	"math"
	"testing"
	"time"
)

func TestIotAdapterHeartbeatParseAndTimeout(t *testing.T) {
	name, ok := iotParseAdapterTopic("sw/v1/GROUP/adapter/P01-MQTT/heartbeat")
	if !ok || name != "P01-MQTT" {
		t.Fatalf("主题解析 %q %v", name, ok)
	}
	if _, ok := iotParseAdapterTopic("sw/v1/P01/adapter/P01-MQTT/heartbeat"); ok {
		t.Fatal("厂段主题不应当成适配器心跳")
	}
	raw := []byte(`{"ts":"2026-12-10T08:00:00+08:00","adapter":"gw-opcua-wwtp","protocol":"opcua","plant_id":0,"point_count":3,"sample_sec":60,"status":"online"}`)
	hb, err := iotParseAdapterHeartbeat(raw, "gw-opcua-wwtp")
	if err != nil {
		t.Fatal(err)
	}
	wantTS := time.Date(2026, 12, 10, 8, 0, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()
	if hb.TS != wantTS || hb.Adapter != "gw-opcua-wwtp" || hb.Protocol != "opcua" || hb.PlantID != 0 || hb.PointCount != 3 || hb.SampleSec != 60 || hb.Status != "online" {
		t.Fatalf("心跳报文不对 %+v", hb)
	}
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, bizLoc)
	at := now.Add(-180 * time.Second)
	adp := IotAdapter{SampleSec: 60, Status: "online", LastHeartbeatAt: &at}
	if iotAdapterEffectiveStatus(adp, now) != "online" {
		t.Fatal("刚好 3 个周期应在线")
	}
	at = now.Add(-181 * time.Second)
	adp.LastHeartbeatAt = &at
	if iotAdapterEffectiveStatus(adp, now) != "offline" {
		t.Fatal("超过 3 个周期应离线")
	}
	fresh := now.Add(-10 * time.Second)
	adp.LastHeartbeatAt = &fresh
	adp.Status = "offline"
	if iotAdapterEffectiveStatus(adp, now) != "offline" {
		t.Fatal("心跳声明离线时应保持离线")
	}
}

func TestIotParseTelemetry(t *testing.T) {
	got, err := iotParseTelemetry([]byte(`{"ts":1765330800000,"seq":1024,"props":{"level":1.25,"flow":null},"flags":{"maint":true,"fault":false},"backfill":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.TS != 1765330800000 || got.Seq != 1024 || !got.Maint || got.Fault || !got.Backfill {
		t.Fatalf("报文头解析不对: %+v", got)
	}
	if got.Props["level"] == nil || *got.Props["level"] != 1.25 {
		t.Fatalf("level 应为 1.25，实际 %v", got.Props["level"])
	}
	if v, ok := got.Props["flow"]; !ok || v != nil {
		t.Fatalf("flow:null 应保留键且值为空，实际 ok=%v v=%v", ok, v)
	}

	for _, raw := range []string{`{"ts":1,"props":null}`, `{"ts":1}`} {
		got, err = iotParseTelemetry([]byte(raw))
		if err != nil {
			t.Fatal(raw, err)
		}
		if got.Props == nil || len(got.Props) != 0 {
			t.Fatalf("%s 应得到空 props，实际 %#v", raw, got.Props)
		}
	}
	if _, err := iotParseTelemetry([]byte(`{"props":{"a":1}}`)); err == nil {
		t.Fatal("缺少 ts 应失败")
	}
	if _, err := iotParseTelemetry([]byte(`{"ts":0,"props":{}}`)); err == nil {
		t.Fatal("ts=0 应失败")
	}
	if _, err := iotParseTelemetry([]byte(`{`)); err == nil {
		t.Fatal("非法 JSON 应失败")
	}
	if _, err := iotParseTelemetry([]byte(`{"ts":1,"props":{"a":"x"}}`)); err == nil {
		t.Fatal("属性不是数字应失败")
	}

	plant, product, device, ok := iotParseTopic("sw/v1/P01/pump_rtu/P01-PU-7/telemetry")
	if !ok || plant != "P01" || product != "pump_rtu" || device != "P01-PU-7" {
		t.Fatalf("主题解析不对 %s %s %s %v", plant, product, device, ok)
	}
	if _, _, _, ok := iotParseTopic("sw/v1/P01/pump_rtu/P01-PU-7/stat"); ok {
		t.Fatal("非 telemetry 主题应拒绝")
	}
}

func TestIotJudgeQ(t *testing.T) {
	rule := iotPropRule{Kind: "analog", Lo: 0, Hi: 10, SampleSec: 60}
	st := newIotQState()
	key := iotQKey("P01-PU-7", "level")

	if q := iotJudgeQ(st, key, rule, false, 0, false, false); q != iotQMissing {
		t.Fatalf("缺测应为 1，实际 %d", q)
	}
	if q := iotJudgeQ(st, key, rule, true, 11, false, false); q != iotQRange {
		t.Fatalf("超量程应为 2，实际 %d", q)
	}
	if q := iotJudgeQ(st, key, rule, true, -0.1, false, false); q != iotQRange {
		t.Fatalf("低于量程应为 2，实际 %d", q)
	}
	// 边界算正常。上下限分开记，避免从 0 跳到 10 被当成突变。
	if q := iotJudgeQ(st, iotQKey("P01-PU-7", "lo"), rule, true, 0, false, false); q != iotQOK {
		t.Fatalf("贴下限应为 0，实际 %d", q)
	}
	if q := iotJudgeQ(st, iotQKey("P01-PU-7", "hi"), rule, true, 10, false, false); q != iotQOK {
		t.Fatalf("贴上限应为 0，实际 %d", q)
	}

	flat := iotQKey("P01-PU-7", "flat")
	for i := 1; i <= 5; i++ {
		if q := iotJudgeQ(st, flat, rule, true, 1.5, false, false); q != iotQOK {
			t.Fatalf("第 %d 个相同值应为正常，实际 %d", i, q)
		}
	}
	if q := iotJudgeQ(st, flat, rule, true, 1.5, false, false); q != iotQFlat {
		t.Fatalf("第 6 个相同值应为恒值，实际 %d", q)
	}

	// 缺测清掉前值，重新数 6 个才再次恒值。
	if q := iotJudgeQ(st, flat, rule, false, 0, false, false); q != iotQMissing {
		t.Fatalf("恒值中的缺测应为 1，实际 %d", q)
	}
	for i := 1; i <= 5; i++ {
		if q := iotJudgeQ(st, flat, rule, true, 1.5, false, false); q != iotQOK {
			t.Fatalf("缺测后第 %d 个应为正常，实际 %d", i, q)
		}
	}

	spike := iotQKey("P01-PU-7", "spike")
	if q := iotJudgeQ(st, spike, rule, true, 1, false, false); q != iotQOK {
		t.Fatalf("突变基线应为 0，实际 %d", q)
	}
	if q := iotJudgeQ(st, spike, rule, true, 4, false, false); q != iotQOK {
		t.Fatalf("变化等于 30%% 量程不应标突变，实际 %d", q)
	}
	if q := iotJudgeQ(st, spike, rule, true, 7.1, false, false); q != iotQSpike {
		t.Fatalf("变化超过 30%% 量程应为突变，实际 %d", q)
	}

	if q := iotJudgeQ(st, iotQKey("d", "maint"), rule, true, 99, false, true); q != iotQMaint {
		t.Fatalf("维护应为 5，实际 %d", q)
	}
	if q := iotJudgeQ(st, iotQKey("d", "fault"), rule, true, 1, true, true); q != iotQFault {
		t.Fatalf("故障应压过维护，实际 %d", q)
	}
	if q := iotJudgeQ(st, iotQKey("d", "fm"), rule, false, 0, true, false); q != iotQFault {
		t.Fatalf("故障应压过缺测，实际 %d", q)
	}
	if q := iotJudgeQ(st, iotQKey("d", "mm"), rule, false, 0, false, true); q != iotQMaint {
		t.Fatalf("维护应压过缺测，实际 %d", q)
	}

	// 雨量、累计、状态连续 0 不是恒值。量程无效时不判超量程和突变。
	for _, kind := range []string{"rain", "accum", "state"} {
		st := newIotQState()
		r := iotPropRule{Kind: kind, Lo: 0, Hi: 10}
		q := iotQOK
		for i := 0; i < 8; i++ {
			q = iotJudgeQ(st, "k", r, true, 0, false, false)
		}
		if q != iotQOK {
			t.Fatalf("%s 连续 0 不应是恒值，实际 %d", kind, q)
		}
	}
	open := iotPropRule{Kind: "analog", Lo: 5, Hi: 5}
	st = newIotQState()
	if q := iotJudgeQ(st, "open", open, true, 100, false, false); q != iotQOK {
		t.Fatalf("hi<=lo 时 100 不应超量程，实际 %d", q)
	}
	if q := iotJudgeQ(st, "open", open, true, -100, false, false); q != iotQOK {
		t.Fatalf("hi<=lo 时跳变不应标突变，实际 %d", q)
	}
}

func TestIotSelfcheckAndSkew(t *testing.T) {
	ok := []struct {
		prop string
		v    float64
	}{
		{"batt_v", 3}, {"batt_v", 4.3}, {"tilt", 0}, {"tilt", 30},
		{"water_in", 0}, {"water_in", 0.5}, {"case_temp", -20}, {"case_temp", 70},
		{"case_hum", 0}, {"case_hum", 95}, {"level", 0},
	}
	for _, c := range ok {
		if iotSelfcheckBad(c.prop, c.v) {
			t.Fatalf("%s=%.2f 不应算自检故障", c.prop, c.v)
		}
	}
	bad := []struct {
		prop string
		v    float64
	}{
		{"batt_v", 2.99}, {"batt_v", 4.31}, {"tilt", -0.1}, {"tilt", 30.1},
		{"water_in", 1}, {"water_in", 2}, {"case_temp", -20.1}, {"case_temp", 70.1},
		{"case_hum", -0.1}, {"case_hum", 95.1},
	}
	for _, c := range bad {
		if !iotSelfcheckBad(c.prop, c.v) {
			t.Fatalf("%s=%.2f 应算自检故障", c.prop, c.v)
		}
	}
	if iotAnySelfcheckBad(nil) {
		t.Fatal("没有属性不算自检故障")
	}
	one := 1.0
	props := map[string]*float64{"water_in": &one}
	if !iotAnySelfcheckBad(props) {
		t.Fatal("water_in=1 应让整条报文故障")
	}
	props["water_in"] = nil
	if iotAnySelfcheckBad(props) {
		t.Fatal("自检缺测不应算故障")
	}

	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	if iotSkewFault(base, base.Add(iotSkewLimit)) {
		t.Fatal("刚好 10 分钟不应标故障")
	}
	if !iotSkewFault(base, base.Add(iotSkewLimit+time.Second)) {
		t.Fatal("超过 10 分钟应标故障")
	}
	if !iotSkewFault(base, base.Add(-iotSkewLimit-time.Second)) {
		t.Fatal("设备时间超前超过 10 分钟应标故障")
	}
	if iotLate(base, base.Add(iotLateLimit)) {
		t.Fatal("刚好 60 秒不算迟到")
	}
	if !iotLate(base, base.Add(iotLateLimit+time.Second)) {
		t.Fatal("超过 60 秒应算迟到")
	}
	if iotLate(base, base.Add(-time.Minute)) {
		t.Fatal("设备时间在未来不算迟到")
	}
}

func TestIotTally(t *testing.T) {
	// 补传重复：只计 dup；若同时迟到，late 照计。
	c := iotTally(1, 1, iotQOK, true)
	if c.Dup != 1 || c.Late != 1 || c.Received != 0 || c.Valid != 0 {
		t.Fatalf("重复且迟到应为 dup=1 late=1，实际 %+v", c)
	}
	c = iotTally(1, 0, iotQOK, true)
	if c.Received != 1 || c.Valid != 1 || c.Late != 1 || c.Dup != 0 {
		t.Fatalf("新到且迟到应 received=1 valid=1 late=1，实际 %+v", c)
	}
	c = iotTally(1, 0, iotQRange, false)
	if c.Received != 1 || c.Valid != 0 || c.Dup != 0 || c.Late != 0 {
		t.Fatalf("超量程应只计 received，实际 %+v", c)
	}
	c = iotTally(0, 0, iotQMissing, false)
	if c.Received != 1 || c.Valid != 0 {
		t.Fatalf("缺测不落行仍计 received、不计 valid，实际 %+v", c)
	}
	c = iotTally(2, 1, iotQOK, false)
	if c.Received != 1 || c.Valid != 1 || c.Dup != 0 {
		t.Fatalf("部分重复仍算收到，实际 %+v", c)
	}
}

func TestIotAggregateOnlyGood(t *testing.T) {
	samples := []iotMetSample{
		{Q: iotQRange, Value: 100},
		{Q: iotQOK, Value: 5},
		{Q: iotQMissing, Value: 0},
		{Q: iotQOK, Value: 9},
		{Q: iotQSpike, Value: 80},
	}
	got, ok := iotAggregateGood("avg", samples, 60)
	if !ok || math.Abs(got-7) > 1e-9 {
		t.Fatalf("只应平均 q=0 的 5 和 9，得到 %v ok=%v", got, ok)
	}
	got, ok = iotAggregateGood("sum", samples, 60)
	if !ok || got != 14 {
		t.Fatalf("求和应为 14，得到 %v", got)
	}
	got, ok = iotAggregateGood("last", samples, 60)
	if !ok || got != 9 {
		t.Fatalf("last 应为最后一个合格点 9，得到 %v", got)
	}
	got, ok = iotAggregateGood("integral", []iotMetSample{{Q: iotQOK, Value: 1200}, {Q: iotQFault, Value: 9999}, {Q: iotQOK, Value: 2400}}, 60)
	if !ok || math.Abs(got-60) > 1e-9 {
		t.Fatalf("积分应为 (1200+2400)*60/3600=60，得到 %v", got)
	}
	if _, ok := iotAggregateGood("avg", []iotMetSample{{Q: iotQFlat, Value: 1}, {Q: iotQFault, Value: 2}}, 60); ok {
		t.Fatal("没有 q=0 时不应产出 0 值")
	}
	if _, ok := iotAggregateGood("avg", nil, 60); ok {
		t.Fatal("空样本不应产出 0 值")
	}
}

func TestIotExpected(t *testing.T) {
	secs := []int{60, 300, 30}
	if n := iotExpected(secs, 0); n != 0 {
		t.Fatalf("整点开始应为 0，实际 %d", n)
	}
	if n := iotExpected(secs, 30*time.Minute); n != 30+6+60 {
		t.Fatalf("半小时应为 96，实际 %d", n)
	}
	if n := iotExpected(secs, time.Hour); n != 60+12+120 {
		t.Fatalf("整小时应为 192，实际 %d", n)
	}
	if n := iotExpected(secs, 2*time.Hour); n != 192 {
		t.Fatalf("超过一小时应按一小时封顶，实际 %d", n)
	}
	if n := iotExpected([]int{0, -1}, time.Hour); n != 0 {
		t.Fatalf("无效周期应为 0，实际 %d", n)
	}
}

func TestIotPickIndex(t *testing.T) {
	if iotPickIndex(10, 0, nil) != nil || iotPickIndex(0, 3, nil) != nil {
		t.Fatal("want 或 n 为 0 应返回空")
	}
	got := iotPickIndex(10, 5, nil)
	want := []int{0, 2, 4, 6, 8}
	if len(got) != len(want) {
		t.Fatalf("10 取 5 应为 %v，实际 %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("10 取 5 应为 %v，实际 %v", want, got)
		}
	}
	excl := make([]bool, 5)
	excl[0] = true
	got = iotPickIndex(5, 2, excl)
	if len(got) != 2 || got[0] == 0 || got[0] == got[1] {
		t.Fatalf("排除 0 之后应取两个不同下标，实际 %v", got)
	}

	nWS, nAll, nRain := 20540, 32232, 432
	mq := iotPickIndex(nWS, 120, nil)
	if len(mq) != 120 || !uniqueInts(mq) {
		t.Fatalf("水质井应取 120 个不重复下标，实际 %d", len(mq))
	}
	skip := make([]bool, nWS)
	for _, i := range mq {
		skip[i] = true
	}
	gas := iotPickIndex(nWS, 80, skip)
	if len(gas) != 80 || !uniqueInts(gas) {
		t.Fatalf("气体井应取 80 个，实际 %d", len(gas))
	}
	for _, i := range gas {
		if skip[i] {
			t.Fatalf("气体井 %d 与水质井重叠", i)
		}
	}
	if len(iotPickIndex(nAll, 300, nil)) != 300 {
		t.Fatal("井盖应取 300 个")
	}
	if len(iotPickIndex(nRain, 60, nil)) != 60 {
		t.Fatal("雨水口应取 60 个")
	}
}

func uniqueInts(xs []int) bool {
	seen := map[int]bool{}
	for _, x := range xs {
		if seen[x] {
			return false
		}
		seen[x] = true
	}
	return true
}

func TestIotParseTelemetryPoints(t *testing.T) {
	got, err := iotParseTelemetry([]byte(`{"ts":"2026-12-10T08:00:00+08:00","seq":7,"backfill":true,"points":[{"code":"level","value":2.31},{"code":"cod","value":28.4,"flag":"M"},{"code":"batt_v","value":2.85,"flag":"F"},{"code":"flow","value":null}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC).UnixMilli(); got.TS != want || got.Seq != 7 || !got.Backfill {
		t.Fatalf("报文头解析不对: %+v", got)
	}
	if p := got.Props["level"]; p == nil || *p != 2.31 {
		t.Fatalf("level 应为 2.31，实际 %v", p)
	}
	if v, ok := got.Props["flow"]; !ok || v != nil {
		t.Fatalf("flow:null 应保留键且值为空，ok=%v v=%v", ok, v)
	}
	if !got.PtMaint["cod"] || got.PtMaint["level"] || !got.PtFault["batt_v"] || got.Maint || got.Fault {
		t.Fatalf("单点标记不对: maint=%v fault=%v", got.PtMaint, got.PtFault)
	}
	if _, err := iotParseTelemetry([]byte(`{"ts":"2026-12-10 08:00","points":[]}`)); err == nil {
		t.Fatal("ts 非 RFC3339 应失败")
	}
	if _, err := iotParseTelemetry([]byte(`{"ts":"2026-12-10T08:00:00+08:00","points":[{"code":"a","value":"x"}]}`)); err == nil {
		t.Fatal("测点值不是数字应失败")
	}
}

// 分批上报：报文没带的已绑定属性不算缺测、不计 received；显式 null 才算缺测。
func TestIotHandleSkipsAbsentProps(t *testing.T) {
	g := newIotIngest(nil)
	code := "P01-XX-1"
	g.dev = map[string]*iotDevInfo{code: {Code: code, Product: "px", PlantID: 1}}
	rule := iotPropRule{Kind: "analog", Lo: 0, Hi: 100}
	g.binds = map[string][]iotBindInfo{code: {
		{Prop: "a", Target: "metric", TargetCode: "ma", Agg: "avg", Rule: rule},
		{Prop: "b", Target: "metric", TargetCode: "mb", Agg: "avg", Rule: rule},
		{Prop: "c", Target: "metric", TargetCode: "mc", Agg: "avg", Rule: rule},
	}}
	topic := "sw/v1/P01/px/" + code + "/telemetry"
	at := time.Now().Truncate(time.Second)
	send := func(pts string) {
		body := `{"ts":"` + at.Format(time.RFC3339) + `","seq":1,"points":[` + pts + `]}`
		g.handle(iotMsg{topic: topic, body: []byte(body), recv: at})
	}
	sum := func() iotCounts {
		var c iotCounts
		for _, a := range g.stat {
			c.Received += a.Received
			c.Valid += a.Valid
			c.Dup += a.Dup
		}
		return c
	}

	// 1) 只带 a（正常）和 b（显式 null）：c 未出现，不计
	send(`{"code":"a","value":1.5},{"code":"b","value":null}`)
	if c := sum(); c.Received != 2 || c.Valid != 1 || c.Dup != 0 {
		t.Fatalf("应 received=2 valid=1，实际 %+v", c)
	}
	// 2) 下一批只带 c
	send(`{"code":"c","value":2.5}`)
	if c := sum(); c.Received != 3 || c.Valid != 2 || c.Dup != 0 {
		t.Fatalf("应 received=3 valid=2，实际 %+v", c)
	}
	if g.badN != 0 || g.skipN != 0 {
		t.Fatalf("不应有解析失败或设备不匹配，bad=%d skip=%d", g.badN, g.skipN)
	}
	mets := map[string]bool{}
	for _, m := range g.met {
		mets[m.Code] = true
	}
	if !mets["ma"] || mets["mb"] || !mets["mc"] {
		t.Fatalf("只有 q=0 的点进入厂级指标汇总，实际 %v", mets)
	}
}
