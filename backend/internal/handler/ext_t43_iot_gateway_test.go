package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t43IotTestSeq atomic.Int64

func t43IotTestEnv(t *testing.T) (*H, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	name += "_" + strconv.FormatInt(t43IotTestSeq.Add(1), 10)
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{},
		&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}, &IotShadow{}, &IotAdapter{}, &IotStatsHour{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城东水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "越权外厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城东水厂", ShortName: "城东厂", Capacity: 15},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "越权外厂", ShortName: "外厂", Capacity: 10},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "chengdong", Name: "城东厂长", RoleID: 1, OrgID: 2})

	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   10,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	h.registerT43IotGateway(api)
	return h, r
}

func t43IotDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 非法 JSON 响应 (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestT43IotProtocolDecodeAndCrcGate(t *testing.T) {
	h, r := t43IotTestEnv(t)

	protocols := []struct {
		proto      string
		badFrame   string
		expectKeys []string
	}{
		{
			proto:      t43IotProtoSL651,
			badFrame:   strings.Replace(t43IotSampleFrame(t43IotProtoSL651), "35 80", "35 99", 1),
			expectKeys: []string{"瞬时水位(m)", "当前降水量(mm)", "电源电压(V)"},
		},
		{
			proto:      t43IotProtoSZY206,
			badFrame:   strings.Replace(t43IotSampleFrame(t43IotProtoSZY206), "23 45", "23 99", 1),
			expectKeys: []string{"瞬时流量(m³/s)", "累计水量(m³)"},
		},
		{
			proto:      t43IotProtoModbus,
			badFrame:   "00 01 00 01 00 09 01 03 06 01 81 00 8E 01 6D", // ProtocolID != 0000
			expectKeys: []string{"液位(m)", "浊度(NTU)", "管道压力(MPa)"},
		},
		{
			proto:      t43IotProtoHJ212,
			badFrame:   strings.Replace(t43IotSampleFrame(t43IotProtoHJ212), "w01018-Rtd=26.8", "w01018-Rtd=99.9", 1),
			expectKeys: []string{"COD(mg/L)", "氨氮NH3-N(mg/L)", "总氮TN(mg/L)"},
		},
	}

	for _, tc := range protocols {
		// 1. 新建网关
		code, createRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/gateways", map[string]any{
			"plantId":        1,
			"name":           tc.proto + "测试网关",
			"protocol":       tc.proto,
			"endpointAddr":   "10.10.1.10:5000",
			"stationCode":    "ST-001",
			"heartbeatSec":   60,
			"subDeviceCount": 4,
		})
		if code != http.StatusOK {
			t.Fatalf("%s 创建网关失败: %d %v", tc.proto, code, createRes)
		}
		gwData := createRes["data"].(map[string]any)
		gwID := int(gwData["id"].(float64))

		// 2. 合法帧真解码通过
		sample := t43IotSampleFrame(tc.proto)
		code, okRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/gateways/"+strconv.Itoa(gwID)+"/decode", map[string]any{
			"rawFrame": sample,
		})
		if code != http.StatusOK {
			t.Fatalf("%s 合法帧解码期望 200，实际 %d: %v (frame=%s)", tc.proto, code, okRes, sample)
		}
		decoded := okRes["data"].(map[string]any)["decoded"].(map[string]any)
		if !decoded["checksumOk"].(bool) {
			t.Fatalf("%s checksumOk 应为 true", tc.proto)
		}
		metrics := decoded["metrics"].(map[string]any)
		for _, k := range tc.expectKeys {
			if _, exists := metrics[k]; !exists {
				t.Fatalf("%s 解码缺少预期字段 %s，实际 metrics=%v", tc.proto, k, metrics)
			}
		}

		// 3. 篡改帧/错帧必须触发 HTTP 400 并递增 CrcErrorCount
		code, errRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/gateways/"+strconv.Itoa(gwID)+"/decode", map[string]any{
			"rawFrame": tc.badFrame,
		})
		if code != http.StatusBadRequest {
			t.Fatalf("%s 错帧应返回 400，实际 %d: %v", tc.proto, code, errRes)
		}

		var gwCheck T43IotGateway
		if err := h.DB.First(&gwCheck, gwID).Error; err != nil {
			t.Fatal(err)
		}
		if gwCheck.CrcErrorCount != 1 {
			t.Fatalf("%s CrcErrorCount 期望 1，实际 %d", tc.proto, gwCheck.CrcErrorCount)
		}
		if gwCheck.LastPacketAt == nil || gwCheck.LastDecodeSummary == "" {
			t.Fatalf("%s LastPacketAt 与 LastDecodeSummary 应已刷新", tc.proto)
		}
	}

	// 4. 越权厂站网关不可解码（返回 403）
	otherGW := T43IotGateway{
		GatewayCode: "GW-OTHER-01",
		PlantID:     2,
		Name:        "外厂网关",
		Protocol:    t43IotProtoModbus,
	}
	h.DB.Create(&otherGW)
	code, _ := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/gateways/"+strconv.Itoa(int(otherGW.ID))+"/decode", map[string]any{
		"rawFrame": t43IotSampleFrame(t43IotProtoModbus),
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂站解码应返回 403，实际 %d", code)
	}
}

func TestT43IotMaintWindow72hGateAndStormSuppression(t *testing.T) {
	h, r := t43IotTestEnv(t)

	gw := T43IotGateway{
		GatewayCode:  "GW-STORM-01",
		PlantID:      1,
		Name:         "生物池PLC网关",
		Protocol:     t43IotProtoModbus,
		OnlineStatus: "online",
	}
	if err := h.DB.Create(&gw).Error; err != nil {
		t.Fatal(err)
	}

	now := bizNow()

	// 1. 维护窗 > 72h 必须返回 HTTP 400
	code, res := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/maint-windows", map[string]any{
		"plantId":    1,
		"gatewayId":  gw.ID,
		"deviceCode": "DEV-DO-01",
		"windowType": "仪表校准",
		"startAt":    now.Format(time.RFC3339),
		"endAt":      now.Add(73 * time.Hour).Format(time.RFC3339),
		"reason":     "测试超长屏蔽",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("维护窗超过72h应返回 400，实际 %d: %v", code, res)
	}

	// 2. EndAt <= StartAt 必须返回 HTTP 400
	code, _ = t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/maint-windows", map[string]any{
		"plantId":    1,
		"gatewayId":  gw.ID,
		"windowType": "洗池冲洗",
		"startAt":    now.Add(2 * time.Hour).Format(time.RFC3339),
		"endAt":      now.Add(1 * time.Hour).Format(time.RFC3339),
		"reason":     "时间倒挂",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("EndAt <= StartAt 应返回 400，实际 %d", code)
	}

	// 3. 创建合法维护窗（6小时内）
	code, mwRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/maint-windows", map[string]any{
		"plantId":    1,
		"gatewayId":  gw.ID,
		"deviceCode": "DEV-DO-01",
		"windowType": "仪表校准",
		"startAt":    now.Add(-30 * time.Minute).Format(time.RFC3339),
		"endAt":      now.Add(5 * time.Hour).Format(time.RFC3339),
		"reason":     "好氧池溶氧仪校准",
	})
	if code != http.StatusOK {
		t.Fatalf("创建合法维护窗期望 200，实际 %d: %v", code, mwRes)
	}
	mwID := int(mwRes["data"].(map[string]any)["id"].(float64))

	// 4. 命中维护窗时，storm/ingest 应返回 masked_maint，且向 model.Alarm 写入 0 条
	code, stRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/storm/ingest", map[string]any{
		"plantId":   1,
		"gatewayId": gw.ID,
		"items": []map[string]any{
			{"deviceCode": "DEV-DO-01", "deviceName": "溶氧仪1#", "level": 1, "category": "水质", "title": "溶氧掉零", "valueNote": "0.01 mg/L"},
			{"deviceCode": "DEV-DO-01", "deviceName": "溶氧仪1#", "level": 2, "category": "设备", "title": "探头断线", "valueNote": "ERR"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("维护期ingest失败: %d %v", code, stRes)
	}
	ev1 := stRes["data"].(map[string]any)["event"].(map[string]any)
	if ev1["action"] != "masked_maint" || int(ev1["emittedCount"].(float64)) != 0 || int(ev1["suppressedCount"].(float64)) != 2 {
		t.Fatalf("维护期屏蔽结果异常: %v", ev1)
	}
	var alarmCnt int64
	h.DB.Model(&model.Alarm{}).Count(&alarmCnt)
	if alarmCnt != 0 {
		t.Fatalf("维护期应写 0 条 model.Alarm，实际 %d", alarmCnt)
	}

	// 5. 取消维护窗
	code, cancelRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/maint-windows/"+strconv.Itoa(mwID)+"/cancel", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("取消维护窗失败: %d %v", code, cancelRes)
	}
	if cancelRes["data"].(map[string]any)["status"] != "cancelled" {
		t.Fatalf("取消后状态应为 cancelled: %v", cancelRes)
	}

	// 6. 取消维护窗后，同网关单批 4 条并发告警 -> suppressed_storm，仅写 1 条 model.Alarm
	code, stRes2 := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/storm/ingest", map[string]any{
		"plantId":   1,
		"gatewayId": gw.ID,
		"items": []map[string]any{
			{"deviceCode": "DEV-DO-01", "deviceName": "溶氧仪1#", "level": 2, "category": "设备", "title": "PLC通信超时", "valueNote": "timeout"},
			{"deviceCode": "DEV-PH-01", "deviceName": "pH计1#", "level": 2, "category": "水质", "title": "pH数据中断", "valueNote": "NaN"},
			{"deviceCode": "DEV-MLSS-01", "deviceName": "MLSS仪", "level": 3, "category": "工艺", "title": "污泥浓度无响应", "valueNote": "NaN"},
			{"deviceCode": "DEV-FLOW-01", "deviceName": "流量计", "level": 1, "category": "设备", "title": "RS485总线掉线", "valueNote": "offline"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("风暴归并失败: %d %v", code, stRes2)
	}
	ev2 := stRes2["data"].(map[string]any)["event"].(map[string]any)
	if ev2["action"] != "suppressed_storm" || int(ev2["emittedCount"].(float64)) != 1 || int(ev2["suppressedCount"].(float64)) != 3 {
		t.Fatalf("风暴归并结果异常: %v", ev2)
	}
	if int(ev2["rootAlarmId"].(float64)) == 0 {
		t.Fatalf("风暴归并应回写 RootAlarmID")
	}
	h.DB.Model(&model.Alarm{}).Count(&alarmCnt)
	if alarmCnt != 1 {
		t.Fatalf("风暴归并应仅写入 1 条 model.Alarm，实际 %d", alarmCnt)
	}
	var rootAlarm model.Alarm
	h.DB.First(&rootAlarm)
	if rootAlarm.Source != "rule" || rootAlarm.Status != "open" || rootAlarm.Level != 1 {
		t.Fatalf("根因告警字段不符合预期: %+v", rootAlarm)
	}

	// 7. 常规零星告警（1条且网关在线）-> passed，正常写入 1 条 model.Alarm
	code, stRes3 := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/storm/ingest", map[string]any{
		"plantId":   1,
		"gatewayId": gw.ID,
		"items": []map[string]any{
			{"deviceCode": "DEV-COD-02", "deviceName": "出水COD", "level": 2, "category": "水质", "title": "出水COD偏高", "valueNote": "46.2 mg/L"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("常规放行失败: %d %v", code, stRes3)
	}
	ev3 := stRes3["data"].(map[string]any)["event"].(map[string]any)
	if ev3["action"] != "passed" || int(ev3["emittedCount"].(float64)) != 1 {
		t.Fatalf("常规放行结果异常: %v", ev3)
	}
	h.DB.Model(&model.Alarm{}).Count(&alarmCnt)
	if alarmCnt != 2 {
		t.Fatalf("累计应有 2 条 model.Alarm，实际 %d", alarmCnt)
	}
}

func TestT43IotOfflineScanMaintSkipAndIdempotentWorkOrder(t *testing.T) {
	h, r := t43IotTestEnv(t)
	now := bizNow()
	seen6h := now.Add(-6 * time.Hour)
	seen8h := now.Add(-8 * time.Hour)
	seen1h := now.Add(-1 * time.Hour)

	// 构造 3 台厂内设备 + 1 台跨厂设备
	devs := []IotDevice{
		{IotCode: "IOT-OFF-6H", Name: "格栅液位计", PlantID: 1, TargetType: "monitor", Online: false, LastSeen: &seen6h},
		{IotCode: "IOT-MAINT-8H", Name: "维护期浊度计", PlantID: 1, TargetType: "monitor", Online: false, LastSeen: &seen8h},
		{IotCode: "IOT-OFF-1H", Name: "短时掉线阀位", PlantID: 1, TargetType: "plant_device", Online: false, LastSeen: &seen1h},
		{IotCode: "IOT-OTHER-PLANT", Name: "外厂离线泵", PlantID: 2, TargetType: "pump", Online: false, LastSeen: &seen8h},
	}
	for _, d := range devs {
		if err := h.DB.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 为 IOT-MAINT-8H 设置生效中的维护窗
	win := T43IotMaintWindow{
		WindowCode: "MW-SKIP-SCAN",
		PlantID:    1,
		DeviceCode: "IOT-MAINT-8H",
		WindowType: "仪表校准",
		StartAt:    now.Add(-1 * time.Hour),
		EndAt:      now.Add(4 * time.Hour),
		Status:     "active",
		Reason:     "校表期间屏蔽离线扫描",
	}
	if err := h.DB.Create(&win).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 首次扫描：仅 IOT-OFF-6H 应生成离线任务，IOT-MAINT-8H 被跳过
	code, scanRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/offline/scan", map[string]any{
		"thresholdHours": 4,
	})
	if code != http.StatusOK {
		t.Fatalf("离线扫描失败: %d %v", code, scanRes)
	}
	sData := scanRes["data"].(map[string]any)
	if int(sData["created"].(float64)) != 1 || int(sData["skippedMaint"].(float64)) != 1 {
		t.Fatalf("扫描统计异常，期望 created=1 skippedMaint=1，实际=%v", sData)
	}

	// 2. 再次扫描：幂等刷新，不重复建单
	code, scanRes2 := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/offline/scan", map[string]any{
		"thresholdHours": 4,
	})
	if code != http.StatusOK {
		t.Fatalf("二次扫描失败: %d %v", code, scanRes2)
	}
	sData2 := scanRes2["data"].(map[string]any)
	if int(sData2["created"].(float64)) != 0 || int(sData2["updated"].(float64)) != 1 {
		t.Fatalf("二次扫描应幂等更新而非新建: %v", sData2)
	}

	var task T43IotOfflineTask
	if err := h.DB.Where("iot_code = ?", "IOT-OFF-6H").First(&task).Error; err != nil {
		t.Fatal(err)
	}

	// 3. 一键自动派单 -> 成功生成 WorkOrder 并回写 Task
	code, woRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/offline/"+strconv.Itoa(int(task.ID))+"/to-wo", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("离线自动派单失败: %d %v", code, woRes)
	}
	woMap := woRes["data"].(map[string]any)["workOrder"].(map[string]any)
	if woMap["type"] != "维修" || int(woMap["priority"].(float64)) != 2 || woMap["status"] != "pending" {
		t.Fatalf("派发工单属性不符合预期: %v", woMap)
	}

	// 4. 重复派单 -> 必须返回 HTTP 400
	code, dupRes := t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/offline/"+strconv.Itoa(int(task.ID))+"/to-wo", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("重复派单应返回 400，实际 %d: %v", code, dupRes)
	}

	// 5. 已恢复状态派单 -> 必须返回 HTTP 400
	recTask := T43IotOfflineTask{
		TaskCode:   "OFF-RECOVERED-1",
		PlantID:    1,
		IotCode:    "IOT-REC-01",
		DeviceName: "已恢复设备",
		Status:     "recovered",
	}
	h.DB.Create(&recTask)
	code, _ = t43IotDoJSON(t, r, http.MethodPost, "/api/biz/t43-iot/offline/"+strconv.Itoa(int(recTask.ID))+"/to-wo", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("已恢复任务派单应返回 400，实际 %d", code)
	}
}

func TestT43IotPolishDemoDataGuardAndIdempotency(t *testing.T) {
	// 1. nil DB 守卫
	if err := PolishT43IotDemoData(nil); err != nil {
		t.Fatalf("nil DB 应返回 nil，实际=%v", err)
	}

	// 2. 空库（无 plants 表）守卫：不得建表
	emptyDB, err := gorm.Open(sqlite.Open("file:t43iot_empty_guard?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT43IotDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行 PolishT43IotDemoData 应返回 nil，实际=%v", err)
	}
	if emptyDB.Migrator().HasTable(&T43IotGateway{}) || emptyDB.Migrator().HasTable(&T43IotMaintWindow{}) {
		t.Fatalf("空库守卫失效：无 plants 表时不应创建 t43_iot_* 表")
	}

	// 3. 有 plants 表但 0 行数据时守卫：不得建表
	zeroDB, err := gorm.Open(sqlite.Open("file:t43iot_zero_plant?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Org{}, &model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT43IotDemoData(zeroDB); err != nil {
		t.Fatalf("0行 plants 时应返回 nil，实际=%v", err)
	}
	if zeroDB.Migrator().HasTable(&T43IotGateway{}) || zeroDB.Migrator().HasTable(&T43IotStormEvent{}) {
		t.Fatalf("0行 plants 守卫失效：不应创建 t43_iot_* 表")
	}

	// 4. 有厂站时：幂等初始化 4 协议网关 + 2 维护窗 + 3 风暴日志 + 2 离线样本
	h, _ := t43IotTestEnv(t)
	if err := PolishT43IotDemoData(h.DB); err != nil {
		t.Fatalf("首次 PolishT43IotDemoData 失败: %v", err)
	}
	countAll := func() (int64, int64, int64, int64) {
		var g, m, s, o int64
		h.DB.Model(&T43IotGateway{}).Count(&g)
		h.DB.Model(&T43IotMaintWindow{}).Count(&m)
		h.DB.Model(&T43IotStormEvent{}).Count(&s)
		h.DB.Model(&T43IotOfflineTask{}).Count(&o)
		return g, m, s, o
	}
	g1, m1, s1, o1 := countAll()
	if g1 != 4 || m1 != 2 || s1 != 3 || o1 != 2 {
		t.Fatalf("首次演示数据数量不符，期望 (4,2,3,2)，实际 (%d,%d,%d,%d)", g1, m1, s1, o1)
	}

	// 重复执行必须完全幂等
	if err := PolishT43IotDemoData(h.DB); err != nil {
		t.Fatalf("二次 PolishT43IotDemoData 失败: %v", err)
	}
	g2, m2, s2, o2 := countAll()
	if g1 != g2 || m1 != m2 || s1 != s2 || o1 != o2 {
		t.Fatalf("PolishT43IotDemoData 非幂等：(%d,%d,%d,%d) -> (%d,%d,%d,%d)", g1, m1, s1, o1, g2, m2, s2, o2)
	}
}
