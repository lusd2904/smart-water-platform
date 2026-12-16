package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoadConfigDemoDefaults(t *testing.T) {
	t.Setenv("SW_IOT_SIM_MIN_INTERVAL_SEC", "")
	t.Setenv("SW_IOT_SIM_MAX_DEVICES", "")
	cfg := LoadConfig()
	if cfg.MinIntervalSec != 60 {
		t.Fatalf("演示档最小间隔期望 60，实际 %d", cfg.MinIntervalSec)
	}
	if cfg.MaxDevices != 300 {
		t.Fatalf("演示档设备上限期望 300，实际 %d", cfg.MaxDevices)
	}

	t.Setenv("SW_IOT_SIM_MAX_DEVICES", "0")
	if got := LoadConfig().MaxDevices; got != 0 {
		t.Fatalf("显式 0 仍表示不限制设备数，实际 %d", got)
	}
	t.Setenv("SW_IOT_SIM_MIN_INTERVAL_SEC", "5")
	if got := LoadConfig().MinIntervalSec; got != 5 {
		t.Fatalf("显式间隔应保留，实际 %d", got)
	}
}

func TestBuildTopic(t *testing.T) {
	if got := BuildTelemetryTopic("sw/v1", "P-JH", "pump_rtu", "pump_rtu-0001"); got != "sw/v1/P-JH/pump_rtu/pump_rtu-0001/telemetry" {
		t.Fatalf("unexpected telemetry topic: %s", got)
	}
	if got := BuildTelemetryTopic("/custom/v2/", "", "rain+gauge#1", "RG / 01"); got != "custom/v2/GROUP/rain-gauge-1/RG---01/telemetry" {
		t.Fatalf("unexpected sanitized topic: %s", got)
	}
	if got := BuildAdapterHeartbeatTopic("sw/v1", "", "gw-opcua-wwtp"); got != "sw/v1/GROUP/adapter/gw-opcua-wwtp/heartbeat" {
		t.Fatalf("unexpected adapter topic: %s", got)
	}
}

func TestPayloadFormatAndSeq(t *testing.T) {
	cfg := LoadConfig()
	cfg.RainMode = "dry"
	sig := NewSignalEngine(cfg)
	snap := BuildFallbackSnapshot(DefaultPlants, 0.1, 0, rand.New(rand.NewSource(1)))
	fm := NewFaultManager(snap.Devices, 0, 0, 1, time.Now())

	var dev SimDevice
	for _, d := range snap.Devices {
		if d.ProductKey == "wwtp_inout" {
			dev = d
			break
		}
	}
	props := snap.PropsByProduct[dev.ProductKey]
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, cstZone)
	pts := sig.GeneratePoints(dev, props, now, rand.New(rand.NewSource(2)))
	payloads, buffered := fm.Apply(dev, props, pts, now, 1024, 1.0)
	if buffered || len(payloads) != 1 {
		t.Fatalf("expected 1 unbuffered payload, got buffered=%v len=%d", buffered, len(payloads))
	}

	raw, err := json.Marshal(payloads[0])
	if err != nil {
		t.Fatalf("marshal payload failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal payload failed: %v", err)
	}
	tsStr, _ := doc["ts"].(string)
	if !strings.HasSuffix(tsStr, "+08:00") {
		t.Fatalf("expected +08:00 timestamp, got %q", tsStr)
	}
	if _, err := time.Parse(time.RFC3339, tsStr); err != nil {
		t.Fatalf("invalid RFC3339 timestamp %q: %v", tsStr, err)
	}
	if seqVal, ok := doc["seq"].(float64); !ok || uint64(seqVal) != 1024 {
		t.Fatalf("expected seq=1024, got %v", doc["seq"])
	}
	if _, hasBackfill := doc["backfill"]; hasBackfill {
		t.Fatalf("normal payload should omit backfill field")
	}
	rawPts, ok := doc["points"].([]any)
	if !ok || len(rawPts) != len(props) {
		t.Fatalf("expected %d points, got %v", len(props), doc["points"])
	}
	firstPt := rawPts[0].(map[string]any)
	if _, hasFlag := firstPt["flag"]; hasFlag {
		t.Fatalf("normal point should omit flag field")
	}
}

func TestCatalogCoverage(t *testing.T) {
	snap := BuildFallbackSnapshot(DefaultPlants, 1.0, 0, rand.New(rand.NewSource(7)))

	// 验证计划 3.3 全部 30 个产品类均存在且包含核心新增点（含 X08–X21）
	requiredProps := map[string][]string{
		"wwtp_inout":       {"inflow", "outflow", "cod_in", "cod_out", "nh3_in", "nh3_out", "tn_out", "tp_out", "ss_out", "ph_out", "bod_in"},
		"wwtp_unit":        {"do_aerobic", "orp_anoxic", "mlss", "no3_n", "anoxic_ph", "po4_p", "air_branch_flow", "air_branch_pressure", "air_valve_open", "sec_eff_ss", "sec_sludge_level", "sludge_tank_level", "waste_sludge_valve", "disinfect_residual_cl", "uv_intensity", "naclo_flow", "odor_h2s", "odor_nh3", "reclaimed_flow", "mbr_tmp", "mbr_flux", "mbbr_screen_dp", "ags_cycle_phase", "svi"},
		"wwtp_meter":       {"power_blower", "power_lift", "power_dewater", "power_dose", "pac_flow", "carbon_flow", "pam_flow", "naclo_flow", "blower_air_flow", "blower_out_pressure"},
		"pump_rtu":         {"forebay_level", "pump_run_count", "pump_current", "pump_freq", "out_flow", "gate_open", "run_mode", "room_temp", "room_humidity", "smoke_alarm", "flood_alarm", "fan_status"},
		"storage_tank":     {"level", "in_flow", "out_flow", "flush_status", "drain_status"},
		"cso_well":         {"level", "intercept_gate_open", "overflow_status", "overflow_flow"},
		"manhole_level":    {"level", "fullness"},
		"manhole_flow":     {"level", "velocity", "radar_velocity", "flow"},
		"manhole_quality":  {"cod", "nh3", "conductivity", "ph", "do", "turbidity", "orp", "tss", "tn", "tp"},
		"manhole_cover":    {"displacement", "overflow_alarm"},
		"pipe_gas":         {"h2s", "ch4", "co", "o2", "tvoc"},
		"outfall_monitor":  {"flow", "cod", "nh3", "tp", "do", "level"},
		"river_section":    {"do", "cod", "nh3", "tp", "transparency", "orp", "level"},
		"rain_gauge":       {"rain_5m", "rain_1h", "rain_24h"},
		"waterlog":         {"depth", "rising_rate"},
		"household_outlet": {"cod", "nh3", "flow"},
		"rural_station":    {"heartbeat", "daily_power", "cod_out", "nh3_out", "tp_out"},
		"supply_source":    {"turbidity", "residual_cl", "ph", "water_temp"},
		"supply_dma":       {"in_flow", "pressure", "main_flow", "main_pressure", "noise_db"},
		"supply_quality":   {"residual_cl", "turbidity"},
		"supply_secondary": {"tank_level", "residual_cl", "turbidity"},
		"supply_plant":     {"sediment_turbidity", "filter_head_loss", "contact_time", "clear_tank_level", "delivery_pump_freq", "power_intake", "power_delivery", "power_secondary"},
		"hydro_reservoir":  {"water_level", "in_flow", "out_flow", "eco_flow"},
		"hydro_gate":       {"gate_open", "discharge_flow"},
		"hydro_levee":      {"water_level", "seepage_pressure", "displacement", "uplift_pressure"},
		"video_status":     {"channel_online", "heartbeat"},
		"device_selfcheck": {"batt_v", "tilt", "water_in", "case_temp", "case_hum"},
		"wq_chem":          {"cod", "nh3", "tn", "tp", "drift_pct", "maint_flag"},
		"wq_electrode":     {"ph", "do", "conductivity", "turbidity", "orp", "drift_pct", "maint_flag"},
		"device_vib":       {"vib_drive_x", "vib_drive_y", "temp_bearing_de", "temp_winding", "current"},
	}

	if len(snap.Products) != len(requiredProps) {
		t.Fatalf("expected %d products, got %d", len(requiredProps), len(snap.Products))
	}

	for prodKey, codes := range requiredProps {
		props, ok := snap.PropsByProduct[prodKey]
		if !ok {
			t.Fatalf("missing product %s in PropsByProduct", prodKey)
		}
		codeSet := make(map[string]PropertySpec, len(props))
		for _, pr := range props {
			codeSet[pr.Code] = pr
		}
		for _, code := range codes {
			if _, exists := codeSet[code]; !exists {
				t.Fatalf("product %s missing required property %s", prodKey, code)
			}
		}
		// 电池供电终端必须合入 device_selfcheck 公共属性组（X15）
		if IsBatteryProduct(prodKey) && prodKey != "device_selfcheck" {
			for _, scCode := range []string{"batt_v", "tilt", "water_in", "case_temp", "case_hum"} {
				if _, exists := codeSet[scCode]; !exists {
					t.Fatalf("battery product %s missing merged selfcheck property %s", prodKey, scCode)
				}
			}
		}
	}

	// 验证第 0 批明确排除对象不得进入产品目录
	for _, excluded := range []string{"dam_stress", "usv_adcp", "satellite_rs", "led_board", "sludge_truck"} {
		if _, ok := snap.Products[excluded]; ok {
			t.Fatalf("excluded product %s must not be in batch 0 catalog", excluded)
		}
	}

	// 验证 wwtp_unit 按 plants.process 过滤专用点
	unitProps := snap.PropsByProduct["wwtp_unit"]
	hasCode := func(list []PropertySpec, target string) bool {
		for _, item := range list {
			if item.Code == target {
				return true
			}
		}
		return false
	}
	mbrProps := FilterPropertiesForDevice(unitProps, "MBR")
	if !hasCode(mbrProps, "mbr_tmp") || hasCode(mbrProps, "ags_cycle_phase") {
		t.Fatalf("MBR plant filter failed")
	}
	agsProps := FilterPropertiesForDevice(unitProps, "AGS")
	if !hasCode(agsProps, "ags_cycle_phase") || hasCode(agsProps, "mbr_tmp") {
		t.Fatalf("AGS plant filter failed")
	}
	aaoProps := FilterPropertiesForDevice(unitProps, "AAO_DEEP")
	if hasCode(aaoProps, "mbr_tmp") || hasCode(aaoProps, "mbbr_screen_dp") || hasCode(aaoProps, "ags_cycle_phase") {
		t.Fatalf("AAO_DEEP should not contain MBR/MBBR/AGS dedicated props")
	}

	// 验证周期要求：电量 300s、雨量 300s、水质 60s
	for _, pr := range snap.PropsByProduct["wwtp_meter"] {
		if strings.HasPrefix(pr.Code, "power_") && pr.SampleSec != 300 {
			t.Fatalf("expected wwtp_meter %s sample_sec=300, got %d", pr.Code, pr.SampleSec)
		}
	}
	for _, pr := range snap.PropsByProduct["rain_gauge"] {
		if pr.SampleSec != 300 {
			t.Fatalf("expected rain_gauge %s sample_sec=300, got %d", pr.Code, pr.SampleSec)
		}
	}
}

func TestSignalPhysicsAndRainResponse(t *testing.T) {
	dryCfg := LoadConfig()
	dryCfg.RainMode = "dry"
	drySig := NewSignalEngine(dryCfg)

	stormCfg := LoadConfig()
	stormCfg.RainMode = "storm"
	stormSig := NewSignalEngine(stormCfg)

	tDry := time.Date(2026, 12, 10, 10, 0, 0, 0, cstZone)
	tPeak := time.Date(2026, 12, 10, 10, 0, 0, 0, cstZone)

	rainOutfall := SimDevice{
		IOTCode: "outfall_monitor-0150", ProductKey: "outfall_monitor", PlantCode: "P-JH",
		TargetType: "outfall_rain", Meta: map[string]string{"outfall_kind": "rain"},
	}
	flowProp := PropertySpec{ProductKey: "outfall_monitor", Code: "flow", RangeLo: 0, RangeHi: 8000, Kind: "flow"}
	if v := drySig.GenerateValue(rainOutfall, flowProp, tDry, rand.New(rand.NewSource(1))); v != 0 {
		t.Fatalf("rain outfall in dry weather must be 0, got %v", v)
	}
	if v := stormSig.GenerateValue(rainOutfall, flowProp, tPeak, rand.New(rand.NewSource(1))); v <= 0 {
		t.Fatalf("rain outfall in storm must be >0, got %v", v)
	}

	// 验证雨天进厂流量升高、进水 COD 稀释下降、易涝点与 CSO 响应
	wwtpDev := SimDevice{IOTCode: "wwtp_inout-P-JH-001", ProductKey: "wwtp_inout", PlantCode: "P-JH", PlantCapacity: 20}
	inflowProp := PropertySpec{ProductKey: "wwtp_inout", Code: "inflow", RangeLo: 0, RangeHi: 20000, Kind: "flow"}
	codInProp := PropertySpec{ProductKey: "wwtp_inout", Code: "cod_in", RangeLo: 0, RangeHi: 1000, Kind: "quality"}
	dryInflow := drySig.GenerateValue(wwtpDev, inflowProp, tDry, rand.New(rand.NewSource(9)))
	stormInflow := stormSig.GenerateValue(wwtpDev, inflowProp, tDry, rand.New(rand.NewSource(9)))
	if stormInflow <= dryInflow {
		t.Fatalf("expected storm inflow (%v) > dry inflow (%v)", stormInflow, dryInflow)
	}
	dryCOD := drySig.GenerateValue(wwtpDev, codInProp, tDry, rand.New(rand.NewSource(9)))
	stormCOD := stormSig.GenerateValue(wwtpDev, codInProp, tDry, rand.New(rand.NewSource(9)))
	if stormCOD >= dryCOD {
		t.Fatalf("expected storm cod_in (%v) diluted < dry cod_in (%v)", stormCOD, dryCOD)
	}

	// 验证泵站 run_mode 晴雨切换与易涝点积水深度
	pumpDev := SimDevice{IOTCode: "pump_rtu-0001", ProductKey: "pump_rtu", PlantCode: "P-PJ"}
	modeProp := PropertySpec{ProductKey: "pump_rtu", Code: "run_mode", RangeLo: 1, RangeHi: 5, Kind: "state"}
	if m := drySig.GenerateValue(pumpDev, modeProp, tDry, rand.New(rand.NewSource(3))); m != 1 {
		t.Fatalf("expected dry pump run_mode=1, got %v", m)
	}
	if m := stormSig.GenerateValue(pumpDev, modeProp, tDry, rand.New(rand.NewSource(3))); m != 2 {
		t.Fatalf("expected storm pump run_mode=2, got %v", m)
	}

	wlDev := SimDevice{IOTCode: "waterlog-0001", ProductKey: "waterlog", PlantCode: "P-PJ"}
	depthProp := PropertySpec{ProductKey: "waterlog", Code: "depth", RangeLo: 0, RangeHi: 300, Kind: "level"}
	if d := drySig.GenerateValue(wlDev, depthProp, tDry, rand.New(rand.NewSource(3))); d != 0 {
		t.Fatalf("expected dry waterlog depth=0, got %v", d)
	}
	if d := stormSig.GenerateValue(wlDev, depthProp, tDry, rand.New(rand.NewSource(3))); d <= 0 {
		t.Fatalf("expected storm waterlog depth>0, got %v", d)
	}

	// 验证未知自定义属性兜底落在 [RangeLo, RangeHi]
	customDev := SimDevice{IOTCode: "custom-01", ProductKey: "custom_prod"}
	customProp := PropertySpec{ProductKey: "custom_prod", Code: "custom_metric", RangeLo: 10, RangeHi: 20, Kind: "quality"}
	cv := drySig.GenerateValue(customDev, customProp, tDry, rand.New(rand.NewSource(4)))
	if cv < 10 || cv > 20 {
		t.Fatalf("custom prop out of range [10,20]: %v", cv)
	}
}

func TestOfflineBackfillAndFaultInjection(t *testing.T) {
	dev := SimDevice{IOTCode: "manhole_level-0001", ProductKey: "manhole_level", PlantCode: "P-PJ", BatteryPowered: true}
	props := []PropertySpec{
		{ProductKey: "manhole_level", Code: "level", RangeLo: 0, RangeHi: 5, SampleSec: 60, Kind: "level"},
		{ProductKey: "manhole_level", Code: "batt_v", RangeLo: 2.5, RangeHi: 4.2, SampleSec: 300, Kind: "selfcheck"},
		{ProductKey: "manhole_level", Code: "water_in", RangeLo: 0, RangeHi: 1, SampleSec: 300, Kind: "selfcheck"},
	}

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, cstZone)
	fm := NewFaultManager([]SimDevice{dev}, 0, 0, 1, t0)

	// 1. 断线期缓存与恢复补传顺序验证
	fm.ForceOffline(dev.IOTCode, 3*time.Minute, t0)
	for i := 1; i <= 2; i++ {
		ts := t0.Add(time.Duration(i) * time.Minute)
		pts := []TelemetryPoint{{Code: "level", Value: 1.1 + float64(i)*0.1}}
		out, buffered := fm.Apply(dev, props, pts, ts, uint64(i), 1.0)
		if !buffered || len(out) != 0 {
			t.Fatalf("expected buffered during offline at step %d", i)
		}
	}
	if fm.BufferedCount(dev.IOTCode) != 2 {
		t.Fatalf("expected 2 buffered messages, got %d", fm.BufferedCount(dev.IOTCode))
	}

	// 第 4 分钟自动恢复上线，应一次输出 2 条 backfill:true（保留旧 seq=1,2）+ 1 条实时（seq=3, backfill=false）
	tRecover := t0.Add(4 * time.Minute)
	out, buffered := fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 1.4}}, tRecover, 3, 1.0)
	if buffered || len(out) != 3 {
		t.Fatalf("expected 3 payloads on recovery, got buffered=%v len=%d", buffered, len(out))
	}
	if !out[0].Backfill || out[0].Seq != 1 || !out[1].Backfill || out[1].Seq != 2 || out[2].Backfill || out[2].Seq != 3 {
		t.Fatalf("unexpected backfill order/flags: %+v", out)
	}

	// 2. 质量故障注入：超量程、恒值、突变、维护、设备故障(含自检电压异常)
	fm.ForceFault(dev.IOTCode, FaultOutOfRange, 5*time.Minute, tRecover)
	outOOR, _ := fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 1.5}}, tRecover.Add(time.Second), 4, 1.0)
	if outOOR[0].Points[0].Value <= 5.0 {
		t.Fatalf("expected out-of-range value > 5.0, got %v", outOOR[0].Points[0].Value)
	}

	fm.ForceFault(dev.IOTCode, FaultStuck, 5*time.Minute, tRecover)
	s1, _ := fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 1.6}}, tRecover.Add(2*time.Second), 5, 1.0)
	s2, _ := fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 2.3}}, tRecover.Add(3*time.Second), 6, 1.0)
	if s1[0].Points[0].Value != s2[0].Points[0].Value {
		t.Fatalf("expected stuck constant value, got %v vs %v", s1[0].Points[0].Value, s2[0].Points[0].Value)
	}

	fm.ForceFault(dev.IOTCode, FaultNone, 0, tRecover)
	_, _ = fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 1.2}}, tRecover.Add(3500*time.Millisecond), 60, 1.0)
	fm.ForceFault(dev.IOTCode, FaultSpike, 5*time.Minute, tRecover)
	sp, _ := fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 1.2}}, tRecover.Add(3800*time.Millisecond), 61, 1.0)
	if sp[0].Points[0].Value <= 2.4 {
		t.Fatalf("expected spike jump > 2.4, got %v", sp[0].Points[0].Value)
	}

	fm.ForceFault(dev.IOTCode, FaultMaint, 5*time.Minute, tRecover)
	m1, _ := fm.Apply(dev, props, []TelemetryPoint{{Code: "level", Value: 1.6}}, tRecover.Add(4*time.Second), 7, 1.0)
	if m1[0].Points[0].Flag != "M" {
		t.Fatalf("expected flag M, got %q", m1[0].Points[0].Flag)
	}

	fm.ForceFault(dev.IOTCode, FaultDevice, 5*time.Minute, tRecover)
	d1, _ := fm.Apply(dev, props, []TelemetryPoint{
		{Code: "level", Value: 1.6},
		{Code: "batt_v", Value: 3.7},
		{Code: "water_in", Value: 0},
	}, tRecover.Add(5*time.Second), 8, 1.0)
	if d1[0].Points[1].Flag != "F" || d1[0].Points[1].Value >= 3.0 || d1[0].Points[2].Value != 1 {
		t.Fatalf("expected device fault selfcheck anomaly, got %+v", d1[0].Points)
	}
}

func TestLoaderFromDBAndFallback(t *testing.T) {
	db, err := OpenReadOnlyDB("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite memory failed: %v", err)
	}

	cfg := LoadConfig()
	cfg.DBDriver = "sqlite"
	cfg.DeviceScale = 1.0

	// 1. 空库时应降级到内置物模型目录
	snapFallback, err := LoadSnapshot(db, cfg, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("fallback load failed: %v", err)
	}
	if snapFallback.Source != "fallback" || len(snapFallback.Products) != 30 {
		t.Fatalf("expected fallback with 30 products, got source=%s products=%d", snapFallback.Source, len(snapFallback.Products))
	}

	// 2. 建表并写入 DB 点表（模拟 0-B 建表结果），验证 100% 从数据库加载且识别雨水口与电池自检合入
	stmts := []string{
		`CREATE TABLE orgs (id INTEGER PRIMARY KEY, code TEXT, name TEXT);`,
		`CREATE TABLE plants (id INTEGER PRIMARY KEY, org_id INTEGER, name TEXT, process TEXT, capacity REAL);`,
		`CREATE TABLE outfalls (id INTEGER PRIMARY KEY, kind TEXT);`,
		`CREATE TABLE iot_product (id INTEGER PRIMARY KEY, key TEXT, name TEXT, protocol TEXT, category TEXT);`,
		`CREATE TABLE iot_property (id INTEGER PRIMARY KEY, product_key TEXT, code TEXT, name TEXT, unit TEXT, range_lo REAL, range_hi REAL, sample_sec INTEGER, kind TEXT);`,
		`CREATE TABLE iot_device (id INTEGER PRIMARY KEY, iot_code TEXT, product_key TEXT, plant_id INTEGER, target_type TEXT, target_id INTEGER, lng REAL, lat REAL);`,
		`CREATE TABLE iot_adapter (id INTEGER PRIMARY KEY, name TEXT, protocol TEXT, plant_id INTEGER, point_count INTEGER, sample_sec INTEGER, status TEXT);`,
		`INSERT INTO orgs VALUES (1, 'P-CUSTOM', '定制厂');`,
		`INSERT INTO plants VALUES (1, 1, '定制厂', 'MBR', 15);`,
		`INSERT INTO outfalls VALUES (10, 'rain');`,
		`INSERT INTO iot_product VALUES (1, 'custom_sensor', '扩展传感器', 'mqtt', 'drainage'), (2, 'manhole_level', '井液位', 'mqtt', 'drainage'), (3, 'outfall_monitor', '排口监测', 'mqtt', 'drainage'), (4, 'device_selfcheck', '终端自检', 'mqtt', 'common');`,
		`INSERT INTO iot_property VALUES (1, 'custom_sensor', 'custom_val', '自定义测点', 'mg/L', 5, 25, 30, 'quality'), (2, 'manhole_level', 'level', '液位', 'm', 0, 5, 60, 'level'), (3, 'outfall_monitor', 'flow', '流量', 'm3/h', 0, 5000, 60, 'flow'), (4, 'device_selfcheck', 'batt_v', '电压', 'V', 2.5, 4.2, 300, 'selfcheck');`,
		`INSERT INTO iot_device VALUES (1, 'CS-001', 'custom_sensor', 1, 'manhole', 1, 120.6, 31.3), (2, 'MH-001', 'manhole_level', 1, 'manhole', 2, 120.61, 31.31), (3, 'OF-RAIN-01', 'outfall_monitor', 1, 'outfall', 10, 120.62, 31.32);`,
		`INSERT INTO iot_adapter VALUES (1, 'gw-db-mqtt', 'mqtt', 0, 3, 60, 'online');`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("exec ddl/seed failed: %v", err)
		}
	}

	snapDB, err := LoadSnapshot(db, cfg, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("db load failed: %v", err)
	}
	if snapDB.Source != "db" || len(snapDB.Devices) != 3 {
		t.Fatalf("expected db source with 3 devices, got source=%s devices=%d", snapDB.Source, len(snapDB.Devices))
	}
	if snapDB.Devices[0].PlantCode != "P01" {
		t.Fatalf("expected plantCode=P01 (P%%02d of plant_id), got %s", snapDB.Devices[0].PlantCode)
	}
	if snapDB.Devices[2].Meta["outfall_kind"] != "rain" {
		t.Fatalf("expected outfall_monitor target_id=10 resolved as rain outfall, got %+v", snapDB.Devices[2].Meta)
	}
	if len(snapDB.PropsByProduct["manhole_level"]) != 2 {
		t.Fatalf("expected batt_v merged into manhole_level, got %+v", snapDB.PropsByProduct["manhole_level"])
	}
	if len(snapDB.Adapters) != 1 || snapDB.Adapters[0].Name != "gw-db-mqtt" {
		t.Fatalf("expected adapter from db, got %+v", snapDB.Adapters)
	}
}

func TestDeviceScalePreservesAllProducts(t *testing.T) {
	snapSmall := BuildFallbackSnapshot(DefaultPlants, 0.05, 40, rand.New(rand.NewSource(11)))
	seen := make(map[string]bool)
	for _, d := range snapSmall.Devices {
		seen[d.ProductKey] = true
	}
	if len(seen) != 30 {
		t.Fatalf("expected all 30 product classes preserved after scaling, got %d", len(seen))
	}
}

type mockPubMsg struct {
	topic   string
	qos     byte
	payload []byte
}

type mockPublisher struct {
	mu   sync.Mutex
	msgs []mockPubMsg
}

func (m *mockPublisher) Publish(topic string, qos byte, payload []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(payload))
	copy(cp, payload)
	m.msgs = append(m.msgs, mockPubMsg{topic: topic, qos: qos, payload: cp})
	return nil
}

func (m *mockPublisher) Close() error { return nil }

func TestRunnerStepAndReload(t *testing.T) {
	db, err := OpenReadOnlyDB("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite memory failed: %v", err)
	}

	cfg := LoadConfig()
	cfg.DBDriver = "sqlite"
	cfg.DeviceScale = 0.05
	cfg.MaxDevices = 35
	cfg.MinIntervalSec = 5
	cfg.ReloadSec = 5
	cfg.OfflineRate = 0
	cfg.FaultRate = 0

	pub := &mockPublisher{}
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, cstZone)
	runner, err := NewRunner(cfg, db, pub, t0)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}
	if runner.Snapshot().Source != "fallback" {
		t.Fatalf("expected initial fallback source, got %s", runner.Snapshot().Source)
	}

	// 推进 310 秒，覆盖 30s / 60s / 300s 全部周期桶与适配器心跳
	for sec := 0; sec <= 310; sec++ {
		runner.Step(t0.Add(time.Duration(sec) * time.Second))
	}
	stats := runner.Stats()
	if stats.PublishedCount < 40 || stats.AdapterCount < 7 || stats.ErrorCount != 0 {
		t.Fatalf("unexpected runner stats: %+v", stats)
	}

	// 模拟 0-B 启动后建表写入 iot_*，触发热重载自动切换为 db
	for _, s := range []string{
		`CREATE TABLE iot_property (id INTEGER PRIMARY KEY, product_key TEXT, code TEXT, name TEXT, unit TEXT, range_lo REAL, range_hi REAL, sample_sec INTEGER, kind TEXT);`,
		`CREATE TABLE iot_device (id INTEGER PRIMARY KEY, iot_code TEXT, product_key TEXT, plant_id INTEGER, target_type TEXT, target_id INTEGER, lng REAL, lat REAL);`,
		`INSERT INTO iot_property VALUES (1, 'pump_rtu', 'forebay_level', '前池液位', 'm', 0, 8, 30, 'level');`,
		`INSERT INTO iot_device VALUES (1, 'DB-PUMP-01', 'pump_rtu', 1, 'pump', 1, 120.6, 31.3);`,
	} {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("seed db failed: %v", err)
		}
	}
	runner.MaybeReload(t0.Add(10 * time.Second))
	if runner.Snapshot().Source != "db" || len(runner.Snapshot().Devices) != 1 {
		t.Fatalf("expected hot reload to db source, got source=%s devices=%d", runner.Snapshot().Source, len(runner.Snapshot().Devices))
	}
}

func TestMQTTClientWithLocalMockBroker(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()

	type brokerMsg struct {
		topic   string
		qos     byte
		payload string
	}
	var mu sync.Mutex
	var received []brokerMsg
	var seenDisconnect bool
	var seenPing bool

	const wantUser = "sim-test"
	const wantPass = "sim-pass"

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				for {
					ptype, _, body, err := readPacket(br)
					if err != nil {
						return
					}
					switch ptype & 0xF0 {
					case 0x10: // CONNECT
						user, pass := parseMockConnectCredentials(body)
						if user != wantUser || pass != wantPass {
							_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x05}) // Not authorized
							return
						}
						_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x00}) // Accepted
					case 0x30: // PUBLISH
						qos := (ptype >> 1) & 0x03
						tlen := int(binary.BigEndian.Uint16(body[:2]))
						topic := string(body[2 : 2+tlen])
						pos := 2 + tlen
						if qos == 1 {
							pid := body[pos : pos+2]
							pos += 2
							_, _ = c.Write([]byte{0x40, 0x02, pid[0], pid[1]})
						}
						mu.Lock()
						received = append(received, brokerMsg{topic: topic, qos: qos, payload: string(body[pos:])})
						mu.Unlock()
					case 0xC0: // PINGREQ
						mu.Lock()
						seenPing = true
						mu.Unlock()
						_, _ = c.Write([]byte{0xD0, 0x00})
					case 0xE0: // DISCONNECT
						mu.Lock()
						seenDisconnect = true
						mu.Unlock()
						return
					}
				}
			}(conn)
		}
	}()

	brokerURL := fmt.Sprintf("mqtt://%s", ln.Addr().String())

	// 1. 错误账号/匿名连接必须被拒绝并报错
	badClient, err := NewMQTTClient(brokerURL, "bad-client", "", "")
	if err != nil {
		t.Fatalf("NewMQTTClient bad failed: %v", err)
	}
	if err := badClient.Connect(); err == nil {
		t.Fatalf("expected anonymous connect rejected, but succeeded")
	}
	_ = badClient.Close()

	// 2. 正确账号 CONNECT + 大于 256 字节 QoS 1 PUBLISH + PUBACK + DISCONNECT
	keyDir := filepath.Join(t.TempDir(), "devkeys")
	if err := os.Mkdir(keyDir, 0700); err != nil {
		t.Fatalf("mkdir keyDir failed: %v", err)
	}
	keyName := sha256.Sum256([]byte("sw/iot/device-key/v1\x00pump_rtu-0001"))
	keyHex := strings.Repeat("a1", 32)
	if err := os.WriteFile(filepath.Join(keyDir, hex.EncodeToString(keyName[:])+".key"), []byte(keyHex), 0600); err != nil {
		t.Fatalf("write device key failed: %v", err)
	}
	t.Setenv("SW_IOT_DEVICE_KEY_DIR", keyDir)

	client, err := NewMQTTClient(brokerURL, "good-client", wantUser, wantPass)
	if err != nil {
		t.Fatalf("NewMQTTClient failed: %v", err)
	}
	if err := client.Connect(); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	largePayload := fmt.Sprintf(`{"ts":"2026-12-10T08:00:00+08:00","seq":1,"pad":%q,"points":[{"code":"level","value":2.31}]}`, strings.Repeat("x", 320))
	if err := client.Publish("sw/v1/P-JH/pump_rtu/pump_rtu-0001/telemetry", 1, []byte(largePayload)); err != nil {
		t.Fatalf("QoS 1 Publish failed: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// 稍等 mock broker 协程处理 DISCONNECT
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := seenDisconnect && len(received) == 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 || received[0].qos != 1 {
		t.Fatalf("unexpected received broker messages: %+v (ping=%v disconnect=%v)", received, seenPing, seenDisconnect)
	}
	var gotBody map[string]any
	if err := json.Unmarshal([]byte(received[0].payload), &gotBody); err != nil {
		t.Fatalf("received payload is not valid JSON: %v", err)
	}
	if gotBody["pad"] != strings.Repeat("x", 320) {
		t.Fatalf("expected pad preserved, got len=%d", len(fmt.Sprint(gotBody["pad"])))
	}
	authObj, ok := gotBody["auth"].(map[string]any)
	if !ok || fmt.Sprint(authObj["sig"]) == "" || fmt.Sprint(authObj["nonce"]) == "" {
		t.Fatalf("expected signed auth block in telemetry payload, got=%v", gotBody["auth"])
	}
	if !seenDisconnect {
		t.Fatalf("expected broker to observe DISCONNECT packet")
	}
}

func parseMockConnectCredentials(body []byte) (string, string) {
	// Variable Header: ProtoName(2+4) + Level(1) + Flags(1) + KeepAlive(2)
	if len(body) < 10 {
		return "", ""
	}
	protoLen := int(binary.BigEndian.Uint16(body[:2]))
	pos := 2 + protoLen
	if len(body) < pos+4 {
		return "", ""
	}
	flags := body[pos+1]
	pos += 4 // level(1) + flags(1) + keepAlive(2)

	readStr := func() (string, bool) {
		if pos+2 > len(body) {
			return "", false
		}
		n := int(binary.BigEndian.Uint16(body[pos : pos+2]))
		pos += 2
		if pos+n > len(body) {
			return "", false
		}
		s := string(body[pos : pos+n])
		pos += n
		return s, true
	}

	if _, ok := readStr(); !ok { // ClientID
		return "", ""
	}
	var user, pass string
	if flags&0x80 != 0 {
		u, ok := readStr()
		if !ok {
			return "", ""
		}
		user = u
	}
	if flags&0x40 != 0 {
		p, ok := readStr()
		if !ok {
			return "", ""
		}
		pass = p
	}
	return user, pass
}

// 确保未使用的 io 包不会残留报错（通过引用 io.EOF 验证）
var _ = io.EOF
