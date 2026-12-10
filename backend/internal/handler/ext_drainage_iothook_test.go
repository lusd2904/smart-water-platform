package handler

import (
	"encoding/json"
	"testing"
	"time"

	"swplatform/internal/model"
)

// 易涝点水深：绑定物联网监测点（IOTW{id}d）且 30 分钟内有读数时优先读物联网，否则回退 dr_waterlog_readings 种子。
func TestDrWaterlogIotFirst(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	var wp DrWaterlogPoint
	if err := h.DB.Where("code = ?", "YL1").First(&wp).Error; err != nil {
		t.Fatal(err)
	}
	snapOf := func() DrWaterlogSnap {
		snaps, _ := h.drWaterlogSnapshot([]uint{p1})
		for _, s := range snaps {
			if s.ID == wp.ID {
				return s
			}
		}
		t.Fatalf("快照里没有易涝点 %d", wp.ID)
		return DrWaterlogSnap{}
	}

	// 1) 未绑定物联网监测点：读种子 12cm
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("无物联网数据时应回退种子 12cm，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}

	// 2) 只有过期读数（2 小时前）：仍回退种子
	mp := model.MonitorPoint{PlantID: p1, Code: iotPtCode("W", wp.ID, "d"), Name: "易涝点积水", Kind: "iot", Target: "waterlog", TargetID: wp.ID, Unit: "cm", Limit: 30}
	if err := h.DB.Create(&mp).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-2 * time.Hour), Value: 45})
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("物联网读数过期时应回退种子，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}

	// 3) 有新鲜读数：读物联网最新值，持续时长从最近一次无积水读数起算，7 日峰值取 MAX
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-40 * time.Minute), Value: 0.2})
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-20 * time.Minute), Value: 18})
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-5 * time.Minute), Value: 20})
	s := snapOf()
	if s.Source != "iot" || s.DepthCm != 20 {
		t.Fatalf("应优先读物联网 20cm，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}
	if s.Max7dCm != 45 {
		t.Fatalf("7 日峰值应为 45，得到 %v", s.Max7dCm)
	}
	if s.DurationMin < 34 || s.DurationMin > 36 {
		t.Fatalf("持续时长应约 35 分钟，得到 %d", s.DurationMin)
	}
	if s.Level != drDepthLevel(20) {
		t.Fatalf("积水等级应按物联网水深计算，得到 %s", s.Level)
	}
}

// 窨井液位/流量：已绑定物联网且 30 分钟内有读数的监测点用最新读数覆盖 Last；没有绑定或读数过期的沿用原值。
func TestDrIotOverlayLast(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	var lv model.MonitorPoint
	if err := h.DB.Where("code = ?", "JWY1").First(&lv).Error; err != nil {
		t.Fatal(err)
	}
	stale := model.MonitorPoint{PlantID: p1, Code: "JWY9", Name: "过期液位", Kind: "level", Target: "manhole", TargetID: lv.TargetID, Unit: "m", Limit: 2.2, Online: true, Last: 1.1}
	if err := h.DB.Create(&stale).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// 夹具按整点写了 24h 种子读数，整点后 2 分钟内运行时种子读数比下面的测试读数更新；先清掉该点读数，避免时间相关的偶发失败
	h.DB.Where("point_id = ?", lv.ID).Delete(&model.MonitorReading{})
	h.DB.Create(&model.MonitorReading{PointID: lv.ID, TS: now.Add(-2 * time.Minute), Value: 3.3})
	h.DB.Create(&model.MonitorReading{PointID: stale.ID, TS: now.Add(-2 * time.Hour), Value: 9.9})
	load := func() []model.MonitorPoint {
		var pts []model.MonitorPoint
		h.DB.Where("id IN ?", []uint{lv.ID, stale.ID}).Order("id").Find(&pts)
		if len(pts) != 2 {
			t.Fatalf("应取到 2 个监测点，得到 %d", len(pts))
		}
		return pts
	}

	// 1) 没有 iot_bind 表：不覆盖
	pts := load()
	if n := h.drIotOverlayLast(pts, now); n != 0 || pts[0].Last != lv.Last {
		t.Fatalf("无 iot_bind 表时不应覆盖，得到 n=%d last=%v", n, pts[0].Last)
	}

	// 2) 有表但没有绑定：不覆盖
	if err := h.DB.AutoMigrate(&IotBind{}); err != nil {
		t.Fatal(err)
	}
	pts = load()
	if n := h.drIotOverlayLast(pts, now); n != 0 || pts[0].Last != lv.Last {
		t.Fatalf("未绑定时不应覆盖，得到 n=%d last=%v", n, pts[0].Last)
	}

	// 3) 两点都绑定：新鲜读数覆盖，过期读数不覆盖
	for _, p := range []model.MonitorPoint{lv, stale} {
		b := IotBind{IotCode: "T" + p.Code, PropCode: "level", Target: "monitor", TargetID: p.ID, TargetCode: p.Code, Agg: "last"}
		if err := h.DB.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
	}
	pts = load()
	n := h.drIotOverlayLast(pts, now)
	if n != 1 || pts[0].Last != 3.3 || pts[1].Last != 1.1 {
		t.Fatalf("应只覆盖有新鲜读数的点，得到 n=%d last=%v/%v", n, pts[0].Last, pts[1].Last)
	}
}

// 管网传感器：同井绑定物联网气体监测点且 30 分钟内有读数时改读实时值并重算告警；读数过期的水质节点沿用种子。
func TestDrPipeSensorIot(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	if err := h.DB.AutoMigrate(&DrPipeSensor{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	gas := DrPipeSensor{PlantID: p1, ManholeID: 901, Code: "QT-T-001", Name: "测试气体", Kind: "gas",
		MetricsJSON: `{"h2s":2,"ch4":3,"co":5,"o2":20.5,"tvoc":1}`, UpdatedAt: now.Add(-time.Hour)}
	qual := DrPipeSensor{PlantID: p1, ManholeID: 902, Code: "SZ-T-001", Name: "测试水质", Kind: "quality", Online: true,
		Alarm: true, AlarmReason: "种子告警", MetricsJSON: `{"cod":560}`, UpdatedAt: now.Add(-time.Hour)}
	for _, r := range []*DrPipeSensor{&gas, &qual} {
		if err := h.DB.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	for code, v := range map[string]float64{"h2s": 15, "o2": 20.8} {
		mp := model.MonitorPoint{PlantID: p1, Code: iotPtCode("G", 901, code), Name: "气体" + code, Kind: "iot", Target: "manhole", TargetID: 901}
		if err := h.DB.Create(&mp).Error; err != nil {
			t.Fatal(err)
		}
		h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-3 * time.Minute), Value: v})
	}
	mpq := model.MonitorPoint{PlantID: p1, Code: iotPtCode("Q", 902, "cod"), Name: "水质cod", Kind: "iot", Target: "manhole", TargetID: 902}
	if err := h.DB.Create(&mpq).Error; err != nil {
		t.Fatal(err)
	}
	h.DB.Create(&model.MonitorReading{PointID: mpq.ID, TS: now.Add(-2 * time.Hour), Value: 100})

	rows := []DrPipeSensor{gas, qual}
	hit := h.drPipeSensorIot(rows, now)
	if !hit[gas.ID] || hit[qual.ID] {
		t.Fatalf("应只有气体传感器改读物联网，得到 %v", hit)
	}
	g := rows[0]
	var m map[string]any
	if err := json.Unmarshal([]byte(g.MetricsJSON), &m); err != nil {
		t.Fatal(err)
	}
	if m["h2s"] != 15.0 || m["o2"] != 20.8 || m["ch4"] != 3.0 {
		t.Fatalf("气体指标应被物联网值覆盖且保留未上报项，得到 %v", m)
	}
	if !g.Online || !g.Alarm || g.AlarmReason == "" {
		t.Fatalf("H2S 15 ppm 应在线且告警，得到 online=%v alarm=%v reason=%q", g.Online, g.Alarm, g.AlarmReason)
	}
	q := rows[1]
	if q.MetricsJSON != `{"cod":560}` || !q.Alarm || q.AlarmReason != "种子告警" {
		t.Fatalf("读数过期的水质节点应沿用种子，得到 %+v", q)
	}
}

// 重点排水户排口：COD 监测点被物联网 cod 属性绑定且 30 分钟内有读数时改读实时值；未绑定或读数过期的沿用种子。
func TestDrHouseholdIot(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	now := time.Now()
	mk := func(hh uint, code string, ago time.Duration, v float64) model.MonitorPoint {
		mp := model.MonitorPoint{PlantID: p1, Code: code, Name: code + "出口COD", Kind: "quality", Target: "household", TargetID: hh, Unit: "mg/L", Limit: 500}
		if err := h.DB.Create(&mp).Error; err != nil {
			t.Fatal(err)
		}
		h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-ago), Value: v})
		return mp
	}
	fresh := mk(701, "HHT1", 3*time.Minute, 620)
	stale := mk(702, "HHT2", 2*time.Hour, 900)
	mk(703, "HHT3", 3*time.Minute, 880)
	tels := func() []DrHouseholdTelemetry {
		return []DrHouseholdTelemetry{
			{HouseholdID: 701, COD: 200, CODLimit: 500},
			{HouseholdID: 702, COD: 300, CODLimit: 500},
			{HouseholdID: 703, COD: 100, CODLimit: 500},
		}
	}

	// 1) 没有 iot_bind 表：不改
	ts := tels()
	if hit := h.drHouseholdIot(ts, now); len(hit) != 0 || ts[0].COD != 200 {
		t.Fatalf("无 iot_bind 表时不应改读，得到 hit=%v cod=%v", hit, ts[0].COD)
	}

	// 2) 绑定 701（新鲜）与 702（过期）；703 有新鲜读数但未绑定
	if err := h.DB.AutoMigrate(&IotBind{}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []model.MonitorPoint{fresh, stale} {
		b := monBind("cod", p.ID, p.Code)
		b.IotCode = "T" + p.Code
		if err := h.DB.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
	}
	ts = tels()
	hit := h.drHouseholdIot(ts, now)
	if !hit[701] || hit[702] || hit[703] {
		t.Fatalf("应只有 701 改读物联网，得到 %v", hit)
	}
	if ts[0].COD != 620 || ts[1].COD != 300 || ts[2].COD != 100 {
		t.Fatalf("COD 应为 620/300/100，得到 %v/%v/%v", ts[0].COD, ts[1].COD, ts[2].COD)
	}
}

// 泵站 RTU：按 (device_id, code) 取最新读数，不再被高频上报的泵挤掉；已绑定物联网的泵只认 30 分钟内读数。
func TestDrPumpRtuLatest(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	now := time.Now()
	mkDev := func(code string) model.Device {
		d := model.Device{PlantID: p1, StationType: "pump", Code: code, Name: code, Category: "水泵", PowerKW: 30, Status: "running"}
		if err := h.DB.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
		return d
	}
	rd := func(id uint, code string, ago time.Duration, v float64) {
		if err := h.DB.Create(&model.DeviceReading{DeviceID: id, Code: code, TS: now.Add(-ago), Value: v}).Error; err != nil {
			t.Fatal(err)
		}
	}
	dA, dB, dC := mkDev("RTU-A"), mkDev("RTU-B"), mkDev("RTU-C")
	rd(dA.ID, "current", 3*time.Hour, 10)
	rd(dA.ID, "current", time.Hour, 20)
	for i := 1; i <= 20; i++ { // dB 高频上报，旧写法 limit 会把 dA 挤掉
		rd(dB.ID, "current", time.Duration(i)*2*time.Minute+time.Minute, 50)
		rd(dB.ID, "freq", time.Duration(i)*2*time.Minute+time.Minute, 45)
	}
	rd(dB.ID, "current", 2*time.Minute, 55.5)
	rd(dB.ID, "freq", 2*time.Minute, 48)
	rd(dC.ID, "current", 2*time.Hour, 40)
	ids := []uint{dA.ID, dB.ID, dC.ID}

	// 1) 没有 iot_bind 表：全部按最新读数，不标物联网
	v, iot := h.drPumpRtuLatest(ids, now)
	if len(iot) != 0 || v[dA.ID]["current"] != 20 || v[dB.ID]["current"] != 55.5 || v[dC.ID]["current"] != 40 {
		t.Fatalf("无绑定时应取各泵最新读数，得到 v=%v iot=%v", v, iot)
	}

	// 2) dB current/freq 与 dC current 绑定物联网：dB 新鲜 → iot；dC 只有 2h 前读数 → 清空待估算
	if err := h.DB.AutoMigrate(&IotBind{}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []IotBind{devBind("current", dB.ID, "current"), devBind("freq", dB.ID, "freq"), devBind("current", dC.ID, "current")} {
		b.IotCode = "T" + b.PropCode
		if err := h.DB.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
	}
	v, iot = h.drPumpRtuLatest(ids, now)
	if !iot[dB.ID] || iot[dA.ID] || iot[dC.ID] {
		t.Fatalf("应只有 dB 读物联网实时值，得到 %v", iot)
	}
	if v[dB.ID]["current"] != 55.5 || v[dB.ID]["freq"] != 48 || v[dA.ID]["current"] != 20 {
		t.Fatalf("取值不对，得到 %v", v)
	}
	if _, ok := v[dC.ID]["current"]; ok {
		t.Fatalf("已绑定但读数过期的泵不应沿用旧值，得到 %v", v[dC.ID])
	}
}
