package handler

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"swplatform/internal/model"
)

func t29dr1bBindMonitorPoint(t *testing.T, h *H, point model.MonitorPoint, prop string, sampleSec int) {
	t.Helper()
	if err := h.DB.AutoMigrate(&IotProduct{}, &IotDevice{}, &IotProperty{}, &IotBind{}, &t29i7IotPointLatest{}); err != nil {
		t.Fatal(err)
	}
	productKey := fmt.Sprintf("drb-%d", point.ID)
	iotCode := fmt.Sprintf("drbdev-%d", point.ID)
	if err := h.DB.Create(&IotProduct{Key: productKey, Name: "排水测试设备", Protocol: "mqtt", Category: "drainage"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotProperty{ProductKey: productKey, Code: prop, SampleSec: sampleSec, Kind: "analog"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotDevice{IotCode: iotCode, ProductKey: productKey, PlantID: point.PlantID, TargetType: point.Target, TargetID: point.TargetID, Online: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&IotBind{ProductKey: productKey, PropCode: prop, IotCode: iotCode, Target: "monitor", TargetID: point.ID, TargetCode: point.Code, Agg: "last"}).Error; err != nil {
		t.Fatal(err)
	}
}

// 易涝点水深：只把绑定监测点的有效 MQTT 最新值当实测；缺测时显示种子并标明来源。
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

	// 1) 没有有效 MQTT 最新值：明确回退到种子 12cm
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("无有效 MQTT 最新值时应回退种子 12cm，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}

	mp := model.MonitorPoint{PlantID: p1, Code: iotPtCode("W", wp.ID, "d"), Name: "易涝点积水", Kind: "iot", Target: "waterlog", TargetID: wp.ID, Unit: "cm", Limit: 30}
	if err := h.DB.Create(&mp).Error; err != nil {
		t.Fatal(err)
	}
	t29dr1bBindMonitorPoint(t, h, mp, "d", 60)
	now := time.Now()
	drFloodTestLatest(t, h, mp, 45, iotQOK, now.Add(-2*time.Hour))
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("最新 MQTT 值过期时应回退种子，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}

	// 3) 只有新鲜最新值是实测；旧历史和种子峰值不补入实测历史统计。
	drFloodTestLatest(t, h, mp, 20, iotQOK, now.Add(-5*time.Minute))
	s := snapOf()
	if s.Source != "iot" || s.DepthCm != 20 {
		t.Fatalf("应读取可信 MQTT 最新值 20cm，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}
	if s.Max7dCm != 0 {
		t.Fatalf("最新值不能拼接种子 7 日峰值，得到 %v", s.Max7dCm)
	}
	if s.DurationMin != 0 {
		t.Fatalf("没有可验证实测历史时持续时长应为 0，得到 %d", s.DurationMin)
	}
	if s.Level != drDepthLevel(20) {
		t.Fatalf("积水等级应按物联网水深计算，得到 %s", s.Level)
	}
	drFloodTestLatest(t, h, mp, 99, iotQFault, now.Add(-time.Minute))
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("坏质量最新值不能覆盖种子，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}
	if err := h.DB.Model(&t29i7IotPointLatest{}).Where("point_id = ?", mp.ID).Update("source", "demo_feed").Error; err != nil {
		t.Fatal(err)
	}
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("非 MQTT 最新值不能覆盖种子，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}
}

// 窨井液位/流量：只把有效 MQTT 最新值写入兼容字段，缺测和过期值清空演示 Last。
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

	// 1) 没有可信最新值表：报告无样本，不保留 Last 中的演示值。
	pts := load()
	if n := h.drIotOverlayLast(pts, now); n != 0 || pts[0].Last != 0 {
		t.Fatalf("缺测时应清除演示 Last，得到 n=%d last=%v", n, pts[0].Last)
	}

	// 2) 有绑定表但没有映射或最新值：仍明确保持缺测。
	if err := h.DB.AutoMigrate(&IotBind{}); err != nil {
		t.Fatal(err)
	}
	pts = load()
	if n := h.drIotOverlayLast(pts, now); n != 0 || pts[0].Last != 0 {
		t.Fatalf("没有最新值时应保持缺测，得到 n=%d last=%v", n, pts[0].Last)
	}

	// 3) 两点都完成设备/属性/绑定映射：只有新鲜 MQTT 最新值覆盖。
	for _, p := range []model.MonitorPoint{lv, stale} {
		t29dr1bBindMonitorPoint(t, h, p, "level", 60)
	}
	drFloodTestLatest(t, h, lv, 3.3, iotQOK, now.Add(-2*time.Minute))
	drFloodTestLatest(t, h, stale, 9.9, iotQOK, now.Add(-2*time.Hour))
	pts = load()
	n := h.drIotOverlayLast(pts, now)
	if n != 1 || pts[0].Last != 3.3 || pts[1].Last != 0 {
		t.Fatalf("应只覆盖有新鲜读数的点并清除过期演示值，得到 n=%d last=%v/%v", n, pts[0].Last, pts[1].Last)
	}
}

// 管网传感器：同厂同井的有效 MQTT 因子重算告警；缺测因子清除种子值并单独标记。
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
		t29dr1bBindMonitorPoint(t, h, mp, code, 60)
		drFloodTestLatest(t, h, mp, v, iotQOK, now.Add(-3*time.Minute))
	}
	mpq := model.MonitorPoint{PlantID: p1, Code: iotPtCode("Q", 902, "cod"), Name: "水质cod", Kind: "iot", Target: "manhole", TargetID: 902}
	if err := h.DB.Create(&mpq).Error; err != nil {
		t.Fatal(err)
	}
	t29dr1bBindMonitorPoint(t, h, mpq, "cod", 60)
	drFloodTestLatest(t, h, mpq, 100, iotQOK, now.Add(-2*time.Hour))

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
	if m["h2s"] != 15.0 || m["o2"] != 20.8 || m["ch4"] != nil {
		t.Fatalf("只应保留已实测因子，缺测气体因子应清空，得到 %v", m)
	}
	if !g.Online || !g.Alarm || g.AlarmReason == "" {
		t.Fatalf("H2S 15 ppm 应在线且告警，得到 online=%v alarm=%v reason=%q", g.Online, g.Alarm, g.AlarmReason)
	}
	q := rows[1]
	var qm map[string]any
	if err := json.Unmarshal([]byte(q.MetricsJSON), &qm); err != nil {
		t.Fatal(err)
	}
	if q.Online || q.Alarm || q.AlarmReason != "" || qm["cod"] != nil || qm["dataMeta"].(map[string]any)["cod"].(map[string]any)["source"] != "missing" {
		t.Fatalf("过期 COD 不能沿用种子或告警，且应标记缺测，得到 %+v metrics=%v", q, qm)
	}
}

// 重点排水户排口：只采纳有绑定的有效 MQTT 因子，未绑定或过期因子保持缺测。
func TestDrHouseholdIot(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	now := time.Now()
	mk := func(hh uint, code string) model.MonitorPoint {
		mp := model.MonitorPoint{PlantID: p1, Code: code, Name: code + "出口COD", Kind: "quality", Target: "household", TargetID: hh, Unit: "mg/L", Limit: 500}
		if err := h.DB.Create(&mp).Error; err != nil {
			t.Fatal(err)
		}
		return mp
	}
	fresh := mk(701, "HHT1")
	stale := mk(702, "HHT2")
	unbound := mk(703, "HHT3")
	tels := func() []DrHouseholdTelemetry {
		return []DrHouseholdTelemetry{
			{PlantID: p1, HouseholdID: 701, COD: 200, CODLimit: 500},
			{PlantID: p1, HouseholdID: 702, COD: 300, CODLimit: 500},
			{PlantID: p1, HouseholdID: 703, COD: 100, CODLimit: 500},
		}
	}

	// 1) 没有 iot_bind 表：种子 COD 不应被当作实测。
	ts := tels()
	if hit := h.drHouseholdIot(ts, now); len(hit) != 0 || ts[0].COD != 0 {
		t.Fatalf("无绑定时种子 COD 应保持缺测，得到 hit=%v cod=%v", hit, ts[0].COD)
	}

	// 2) 绑定 701（新鲜）与 702（过期）；703 有新鲜值但未绑定。
	for _, item := range []struct {
		point model.MonitorPoint
		value float64
		age   time.Duration
	}{{fresh, 620, 3 * time.Minute}, {stale, 900, 2 * time.Hour}, {unbound, 880, 3 * time.Minute}} {
		if item.point.ID != unbound.ID {
			t29dr1bBindMonitorPoint(t, h, item.point, "cod", 60)
		}
		drFloodTestLatest(t, h, item.point, item.value, iotQOK, now.Add(-item.age))
	}
	ts = tels()
	hit := h.drHouseholdIot(ts, now)
	if !hit[701] || hit[702] || hit[703] {
		t.Fatalf("应只有 701 改读物联网，得到 %v", hit)
	}
	if ts[0].COD != 620 || ts[1].COD != 0 || ts[2].COD != 0 {
		t.Fatalf("只有已绑定且新鲜的 COD 才能作为实测，得到 %v/%v/%v", ts[0].COD, ts[1].COD, ts[2].COD)
	}
}

// 泵站 RTU：按 (device_id, code) 只保留 15 分钟内最新 MQTT/q=0 行，坏来源会挡住更旧的正常值。
func TestDrPumpRtuLatest(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	if !h.DB.Migrator().HasColumn("device_readings", "source") {
		if err := h.DB.Exec("ALTER TABLE device_readings ADD COLUMN source VARCHAR(16)").Error; err != nil {
			t.Fatal(err)
		}
	}
	if !h.DB.Migrator().HasColumn("device_readings", "q") {
		if err := h.DB.Exec("ALTER TABLE device_readings ADD COLUMN q INTEGER").Error; err != nil {
			t.Fatal(err)
		}
	}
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
	if err := h.DB.Exec("UPDATE device_readings SET source = 'mqtt', q = ?", iotQOK).Error; err != nil {
		t.Fatal(err)
	}
	rd(dA.ID, "current", time.Minute, 99)
	if err := h.DB.Exec("UPDATE device_readings SET source = 'demo_feed' WHERE device_id = ? AND code = 'current' AND ts > ?", dA.ID, now.Add(-2*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}

	// 1) 来源与质量可信的新鲜读数可标为实测，不依赖展示层种子值。
	v, iot := h.drPumpRtuLatest(ids, now)
	if len(iot) != 1 || !iot[dB.ID] || len(v) != 1 || v[dB.ID]["current"] != 55.5 || v[dB.ID]["freq"] != 48 {
		t.Fatalf("只应保留新鲜有效 MQTT 行，得到 v=%v iot=%v", v, iot)
	}

	// 2) 有绑定时保持相同的来源判定；过期的 dC 与新于旧实测的 demo_feed 行都不回退。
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
	if len(v) != 1 || v[dB.ID]["current"] != 55.5 || v[dB.ID]["freq"] != 48 {
		t.Fatalf("取值不对，得到 %v", v)
	}
	if _, ok := v[dC.ID]; ok {
		t.Fatalf("已绑定但读数过期的泵不应沿用旧值，得到 %v", v[dC.ID])
	}
	if _, ok := v[dA.ID]; ok {
		t.Fatalf("较新的非 MQTT 行应屏蔽旧正常值，得到 %v", v[dA.ID])
	}
}
