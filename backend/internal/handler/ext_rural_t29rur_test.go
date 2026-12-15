package handler

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29rurCreateIotLatestTable(t *testing.T, db *gorm.DB) {
	t.Helper()
	ddl := `CREATE TABLE IF NOT EXISTS iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code VARCHAR(128),
		value DOUBLE NULL,
		q INTEGER,
		dev_ts DATETIME NULL,
		recv_ts DATETIME,
		source VARCHAR(16)
	)`
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatal(err)
	}
}

func t29rurTestDBNoSamples(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	all := append([]any{
		&model.RuralStation{}, &model.Device{}, &DrRuralSample{}, &DrRuralFault{},
	}, ruralT25Models...)
	if err := db.AutoMigrate(all...); err != nil {
		t.Fatal(err)
	}

	sts := []model.RuralStation{
		{PlantID: 1, Code: "NW-301", Name: "阳澄3站", Town: "阳澄湖镇", Process: "A2O", Capacity: 60, Households: 120, Lng: 120.72, Lat: 31.42, Status: "running", LoadRate: 70, Compliant: true},
		{PlantID: 1, Code: "NW-302", Name: "东山2站", Town: "东山镇", Process: "MBR", Capacity: 30, Households: 80, Lng: 120.42, Lat: 31.12, Status: "running", LoadRate: 60, Compliant: true},
	}
	for i := range sts {
		db.Create(&sts[i])
	}
	if err := ruralT25Seed(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestT29RurUntestedExcludedAndRunRateSource(t *testing.T) {
	db := ruralT25TestDB(t)
	rAll := ruralT25TestRouter(db, []uint{1, 2})

	code, ov := supReqJSON(t, rAll, "GET", "/api/rural/overview", nil)
	if code != http.StatusOK || ov["code"].(float64) != 0 {
		t.Fatalf("overview 失败: http=%d out=%v", code, ov)
	}
	data := ov["data"].(map[string]any)
	kpi := data["kpi"].(map[string]any)
	kpiMeta := data["kpiMeta"].(map[string]any)

	// ruralT25TestDB: 4站，其中 sts[0]/sts[1]/sts[3] 有化验(2合格1超标)，sts[2](东山1站,Compliant=true)无化验
	if data["testedCount"].(float64) != 3 || data["untestedCount"].(float64) != 1 || data["complianceDenominator"].(float64) != 3 {
		t.Fatalf("K11 分母/未测站数错误: tested=%v untested=%v denom=%v", data["testedCount"], data["untestedCount"], data["complianceDenominator"])
	}
	if kpi["testedCount"].(float64) != 3 || kpi["untestedCount"].(float64) != 1 || kpi["compliantCount"].(float64) != 2 {
		t.Fatalf("kpi 达标计数错误: %v", kpi)
	}
	if math.Abs(kpi["compliantRate"].(float64)-66.7) > 0.1 {
		t.Fatalf("未测站不得进入达标率分母，期望 66.7%%，实际 %v", kpi["compliantRate"])
	}
	compMeta := data["complianceMeta"].(map[string]any)
	if compMeta["source"] != "measured" || compMeta["isDemo"] != false {
		t.Fatalf("达标率来源字段异常: %v", compMeta)
	}

	// 运行率来源如实标注为 seed + isDemo=true
	if data["runRateSource"] != "seed" {
		t.Fatalf("期望 runRateSource=seed，实际 %v", data["runRateSource"])
	}
	nrMeta := kpiMeta["normalRunRate"].(map[string]any)
	if nrMeta["source"] != "seed" || nrMeta["isDemo"] != true {
		t.Fatalf("normalRunRate 应如实标为 seed/isDemo=true，实际 %v", nrMeta)
	}

	// byStd 中 DB32-2 (仅东山1站，无化验) 必须为 null + source=missing
	byStd := data["byStd"].([]any)
	foundDB32_2 := false
	for _, raw := range byStd {
		row := raw.(map[string]any)
		if row["level"] == "DB32-2" {
			foundDB32_2 = true
			if row["testedCount"].(float64) != 0 || row["untestedCount"].(float64) != 1 || row["passRate"] != nil {
				t.Fatalf("DB32-2 无化验站不应出达标率: %v", row)
			}
			pm := row["passMeta"].(map[string]any)
			if pm["source"] != "missing" || pm["quality"] != "missing" {
				t.Fatalf("DB32-2 passMeta 应为 missing: %v", pm)
			}
		}
	}
	if !foundDB32_2 {
		t.Fatal("缺少 DB32-2 分档")
	}

	// vendors 中东山镇对应运维单位无化验，passRate 必须为 nil 且 allMet 为 nil
	_, vn := supReqJSON(t, rAll, "GET", "/api/rural/vendors", nil)
	vlist := vn["data"].(map[string]any)["list"].([]any)
	dongshanVendor := drVendorOf("东山镇")
	checkedVendor := false
	for _, raw := range vlist {
		row := raw.(map[string]any)
		mm := row["metricMeta"].(map[string]any)
		rm := mm["runRate"].(map[string]any)
		if rm["source"] != "seed" || rm["isDemo"] != true {
			t.Fatalf("vendors runRate 应标 seed/isDemo=true: %v", rm)
		}
		if row["vendor"] == dongshanVendor {
			checkedVendor = true
			if row["untestedCount"].(float64) < 1 {
				t.Fatalf("东山镇运维单位应包含未测站计数: %v", row)
			}
			if row["testedStations"].(float64) == 0 {
				if row["passRate"] != nil || row["allMet"] != nil {
					t.Fatalf("全未测运维单位不应有达标率或合同达标: %v", row)
				}
				pm := mm["passRate"].(map[string]any)
				if pm["source"] != "missing" || pm["quality"] != "missing" {
					t.Fatalf("全未测运维单位 passRate meta 应为 missing: %v", pm)
				}
			}
		}
	}
	if !checkedVendor {
		t.Fatal("未找到东山镇对应运维单位")
	}
}

func TestT29RurZeroSamplesAndMissingRunStat(t *testing.T) {
	db := t29rurTestDBNoSamples(t)
	r := ruralT25TestRouter(db, []uint{1})

	// 无 iot_point_latest 表且无 DrRuralSample 时不得返回 500，达标率必须为 null + source=missing
	code, ov := supReqJSON(t, r, "GET", "/api/rural/overview", nil)
	if code != http.StatusOK || ov["code"].(float64) != 0 {
		t.Fatalf("无化验无最新值表请求失败: http=%d out=%v", code, ov)
	}
	data := ov["data"].(map[string]any)
	kpi := data["kpi"].(map[string]any)
	kpiMeta := data["kpiMeta"].(map[string]any)
	if data["testedCount"].(float64) != 0 || data["untestedCount"].(float64) != 2 {
		t.Fatalf("期望 tested=0 untested=2，实际 tested=%v untested=%v", data["testedCount"], data["untestedCount"])
	}
	if kpi["compliantRate"] != nil || kpi["compliantCount"] != nil {
		t.Fatalf("无化验站点达标率应为空，实际 rate=%v count=%v", kpi["compliantRate"], kpi["compliantCount"])
	}
	cm := kpiMeta["compliantRate"].(map[string]any)
	if cm["source"] != "missing" || cm["quality"] != "missing" {
		t.Fatalf("无化验时 compliantRate meta 应为 missing: %v", cm)
	}

	// 删除 RuralRunStat 行后，运行率必须为 nil 且 source=missing
	db.Where("1 = 1").Delete(&RuralRunStat{})
	_, ov2 := supReqJSON(t, r, "GET", "/api/rural/overview", nil)
	data2 := ov2["data"].(map[string]any)
	kpi2 := data2["kpi"].(map[string]any)
	kpiMeta2 := data2["kpiMeta"].(map[string]any)
	if data2["runRateSource"] != "missing" || kpi2["normalRunRate"] != nil {
		t.Fatalf("缺少 RuralRunStat 时运行率应为 missing/nil: src=%v val=%v", data2["runRateSource"], kpi2["normalRunRate"])
	}
	if kpiMeta2["normalRunRate"].(map[string]any)["source"] != "missing" {
		t.Fatalf("normalRunRate meta 应为 missing: %v", kpiMeta2["normalRunRate"])
	}
}

func TestT29RurIotPointLatestContract(t *testing.T) {
	db := ruralT25TestDB(t)
	if err := db.AutoMigrate(&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}); err != nil {
		t.Fatal(err)
	}
	t29rurCreateIotLatestTable(t, db)

	var sts []model.RuralStation
	db.Order("id").Find(&sts)
	if len(sts) != 4 {
		t.Fatalf("期望 4 座站，实际 %d", len(sts))
	}

	db.Create(&IotProduct{Key: "rural_station", Name: "农污站", Protocol: "mqtt", Category: "drainage"})
	db.Create(&IotProperty{ProductKey: "rural_station", Code: "heartbeat", Name: "心跳", Kind: "state", SampleSec: 60})
	db.Create(&IotProperty{ProductKey: "rural_station", Code: "energy", Name: "区间电量", Unit: "kWh", Kind: "accum", SampleSec: 300})
	db.Create(&IotProperty{ProductKey: "rural_station", Code: "cod", Name: "出水COD", Unit: "mg/L", Kind: "analog", SampleSec: 600}) // 3*600s = 30m 新鲜度
	db.Create(&IotProperty{ProductKey: "rural_station", Code: "nh3", Name: "出水氨氮", Unit: "mg/L", Kind: "analog", SampleSec: 60})
	db.Create(&IotProperty{ProductKey: "rural_station", Code: "tp", Name: "出水总磷", Unit: "mg/L", Kind: "analog", SampleSec: 60})

	for idx, st := range sts {
		iotCode := fmt.Sprintf("P%02d-RU-%d", st.PlantID, st.ID)
		db.Create(&IotDevice{
			IotCode: iotCode, Name: st.Name, ProductKey: "rural_station",
			PlantID: st.PlantID, TargetType: "rural", TargetID: st.ID, Online: true,
		})
		for _, prop := range []string{"heartbeat", "energy", "cod", "nh3", "tp"} {
			tc := prop
			if prop == "heartbeat" {
				tc = "hb"
			} else if prop == "energy" {
				tc = "kwh"
			}
			db.Create(&IotBind{
				ProductKey: "rural_station",
				PropCode:   prop,
				IotCode:    iotCode,
				Target:     "device",
				TargetID:   uint(100 + idx),
				TargetCode: tc,
			})
		}
	}

	now := time.Now()
	insertLatest := func(pointID int64, plantID uint, pointCode string, val *float64, q int, recvTS time.Time, source string) {
		t.Helper()
		if err := db.Exec(
			`INSERT OR REPLACE INTO iot_point_latest (point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			pointID, plantID, pointCode, val, q, recvTS, recvTS, source,
		).Error; err != nil {
			t.Fatal(err)
		}
	}
	fPtr := func(v float64) *float64 { return &v }

	// 1. sts[0] (Plant 1, DB32-1A cod<=50): 有效 mqtt q=0 超标 cod=65，且有实时 heartbeat=1, energy=18.5
	c0 := fmt.Sprintf("P%02d-RU-%d", sts[0].PlantID, sts[0].ID)
	insertLatest(1, sts[0].PlantID, c0+":heartbeat", fPtr(1), 0, now.Add(-2*time.Minute), "mqtt")
	insertLatest(2, sts[0].PlantID, c0+":energy", fPtr(18.5), 0, now.Add(-2*time.Minute), "mqtt")
	insertLatest(3, sts[0].PlantID, c0+":cod", fPtr(65.0), 0, now.Add(-2*time.Minute), "mqtt")
	insertLatest(4, sts[0].PlantID, c0+":nh3", fPtr(2.1), 0, now.Add(-2*time.Minute), "mqtt")
	insertLatest(5, sts[0].PlantID, c0+":tp", fPtr(0.3), 0, now.Add(-2*time.Minute), "mqtt")

	// 2. sts[1] (Plant 1): 非 mqtt 来源 (seed / demo_feed) 不得算实测，不能把原本超标的站洗成达标
	c1 := fmt.Sprintf("P%02d-RU-%d", sts[1].PlantID, sts[1].ID)
	insertLatest(6, sts[1].PlantID, c1+":cod", fPtr(20.0), 0, now.Add(-1*time.Minute), "seed")
	insertLatest(7, sts[1].PlantID, c1+":nh3", fPtr(1.0), 0, now.Add(-1*time.Minute), "demo_feed")
	insertLatest(8, sts[1].PlantID, c1+":tp", fPtr(0.2), 0, now.Add(-1*time.Minute), "simulated")

	// 3. sts[2] (Plant 1, 无化验): q=2 质量问题 + nh3 过期 20m (>15m) -> 均不得计入达标分母
	c2 := fmt.Sprintf("P%02d-RU-%d", sts[2].PlantID, sts[2].ID)
	insertLatest(9, sts[2].PlantID, c2+":cod", fPtr(35.0), 2, now.Add(-1*time.Minute), "mqtt")
	insertLatest(10, sts[2].PlantID, c2+":nh3", fPtr(2.0), 0, now.Add(-20*time.Minute), "mqtt")

	rAll := ruralT25TestRouter(db, []uint{1, 2})
	_, ov := supReqJSON(t, rAll, "GET", "/api/rural/overview", nil)
	data := ov["data"].(map[string]any)
	kpi := data["kpi"].(map[string]any)

	// 此时：sts[0] 由 IoT mqtt 实测 cod=65 判超标；sts[1] 忽略 seed 仍由化验判超标；sts[2] 坏质量+过期仍未测；sts[3] 化验达标
	// 结果：testedCount=3, untestedCount=1, compliantCount=1, compliantRate=33.3
	if data["testedCount"].(float64) != 3 || data["untestedCount"].(float64) != 1 || kpi["compliantCount"].(float64) != 1 {
		t.Fatalf("IoT 超标覆盖或质量拦截失败: tested=%v untested=%v comp=%v", data["testedCount"], data["untestedCount"], kpi["compliantCount"])
	}
	if math.Abs(kpi["compliantRate"].(float64)-33.3) > 0.1 {
		t.Fatalf("期望 compliantRate=33.3，实际 %v", kpi["compliantRate"])
	}

	// 验证 sts[0] detail 读到 iot_point_latest 的实测值与 source=measured
	_, dt0 := supReqJSON(t, rAll, "GET", "/api/rural/stations/"+uintStr(sts[0].ID)+"/detail", nil)
	d0 := dt0["data"].(map[string]any)
	rs0 := d0["runStat"].(map[string]any)
	if rs0["dailyKwh"].(float64) != 18.5 || rs0["source"] != "measured" || rs0["isDemo"] != false {
		t.Fatalf("sts[0] detail runStat 应反映实测电量: %v", rs0)
	}
	comp0 := d0["compliance"].(map[string]any)
	if comp0["tested"] != true || comp0["compliant"] != false || comp0["source"] != "measured" || comp0["cod"].(float64) != 65 {
		t.Fatalf("sts[0] detail compliance 异常: %v", comp0)
	}

	// 验证 sts[0] series 叠加了实测值
	_, ser0 := supReqJSON(t, rAll, "GET", "/api/rural/stations/"+uintStr(sts[0].ID)+"/series", nil)
	sData0 := ser0["data"].(map[string]any)
	sList0 := sData0["series"].([]any)
	if len(sList0) != 72 {
		t.Fatalf("期望 72 小时序列，实际 %d", len(sList0))
	}
	foundMeasuredPoint := false
	for _, item := range sList0 {
		pt := item.(map[string]any)
		if pt["source"] == "measured" && pt["cod"] != nil && pt["cod"].(float64) == 65 {
			foundMeasuredPoint = true
			if pt["isDemo"] != false {
				t.Fatalf("实测点位 isDemo 必须为 false: %v", pt)
			}
		}
	}
	if !foundMeasuredPoint {
		t.Fatal("sts[0] 过程曲线未叠加 iot_point_latest 实测 cod=65")
	}

	// 验证 sts[1] detail 中非 mqtt 的 iotLatest 值为 nil 且 measured=false
	_, dt1 := supReqJSON(t, rAll, "GET", "/api/rural/stations/"+uintStr(sts[1].ID)+"/detail", nil)
	iot1 := dt1["data"].(map[string]any)["iotLatest"].(map[string]any)
	cod1 := iot1["cod"].(map[string]any)
	if cod1["measured"] != false || cod1["value"] != nil || cod1["source"] != "seed" || cod1["isDemo"] != true {
		t.Fatalf("sts[1] 非 mqtt 行不得返回实测值: %v", cod1)
	}

	// 4. sts[2] cod 采集周期 600s -> 新鲜度 30m；recv_ts=20m前 且 q=0 + nh3/tp 也新鲜 -> sts[2] 变为已测达标!
	insertLatest(9, sts[2].PlantID, c2+":cod", fPtr(35.0), 0, now.Add(-20*time.Minute), "mqtt")
	insertLatest(10, sts[2].PlantID, c2+":nh3", fPtr(2.0), 0, now.Add(-2*time.Minute), "mqtt")
	insertLatest(11, sts[2].PlantID, c2+":tp", fPtr(0.4), 0, now.Add(-2*time.Minute), "mqtt")

	_, ov2 := supReqJSON(t, rAll, "GET", "/api/rural/overview", nil)
	data2 := ov2["data"].(map[string]any)
	kpi2 := data2["kpi"].(map[string]any)
	if data2["testedCount"].(float64) != 4 || data2["untestedCount"].(float64) != 0 || kpi2["compliantCount"].(float64) != 2 {
		t.Fatalf("3*sampleSec(30m) 窗口内且全绑实测通过后应计入分母: tested=%v untested=%v comp=%v", data2["testedCount"], data2["untestedCount"], kpi2["compliantCount"])
	}

	// 5. PlantIDs 权限隔离：PlantID=1 视角不能看到 PlantID=2 的站点与最新值
	rP1 := ruralT25TestRouter(db, []uint{1})
	_, geoP1 := supReqJSON(t, rP1, "GET", "/api/rural/geo", nil)
	for _, raw := range geoP1["data"].([]any) {
		item := raw.(map[string]any)
		if item["name"] == "金庭1站" {
			t.Fatal("PlantID=1 不应看到 PlantID=2 站点")
		}
		if item["id"].(float64) == float64(sts[0].ID) && (item["comp"] != false || item["compSource"] != "measured") {
			t.Fatalf("sts[0] geo 应反映 IoT 超标实测: %v", item)
		}
	}

	// 6. iot_point_latest 缺列或表损坏时按缺测降级，不返回 500
	db.Exec("DROP TABLE iot_point_latest")
	codeDrop, ovDrop := supReqJSON(t, rAll, "GET", "/api/rural/overview", nil)
	if codeDrop != http.StatusOK || ovDrop["code"].(float64) != 0 {
		t.Fatalf("删表后应优雅降级为缺测而不是 500: http=%d out=%v", codeDrop, ovDrop)
	}
}
