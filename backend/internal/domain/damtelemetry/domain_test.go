package damtelemetry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedSensor(t *testing.T, db *gorm.DB, plantID uint, code string, warn, red float64) DamSensor {
	t.Helper()
	s := DamSensor{
		PlantID:       plantID,
		SensorCode:    code,
		SensorName:    "大坝测点-" + code,
		MetricType:    MetricSeepagePressure,
		WarnThreshold: warn,
		RedThreshold:  red,
	}
	if err := CreateSensor(db, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func newTestRouter(db *gorm.DB, scope *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t79-dam-telemetry", func(c *gin.Context) {
		if scope != nil {
			c.Set("sw.scope", scope)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func TestScopeIsolationAndEmptyScope(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 10}, Username: "op1", Name: "操作员甲"}).Error; err != nil {
		t.Fatal(err)
	}
	s1 := seedSensor(t, db, 1, "P1-S1", 50, 80)
	s2 := seedSensor(t, db, 2, "P2-S1", 50, 80)
	_ = s1

	// 1. 非 admin 空范围（nil 与 []uint{}）：查询走 1 = 0 返回空列表，带 plantId 查询与所有写入严格返回 403
	for idx, emptyScope := range []*mw.Scope{
		{UserID: 10, Role: "operator", PlantIDs: nil},
		{UserID: 10, Role: "operator", PlantIDs: []uint{}},
	} {
		r := newTestRouter(db, emptyScope)

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-dam-telemetry/sensors", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("case %d: empty scope GET sensors expected 200, got %d: %s", idx, w.Code, w.Body.String())
		}
		var listResp struct {
			Data struct {
				List []DamSensor `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
			t.Fatal(err)
		}
		if len(listResp.Data.List) != 0 {
			t.Fatalf("case %d: empty scope GET must return 0 rows (1 = 0), got %d", idx, len(listResp.Data.List))
		}

		// 带 plantId 查询返回 403
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-dam-telemetry/sensors?plantId=1", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope GET ?plantId=1 expected 403, got %d", idx, w.Code)
		}

		// POST /sensors 返回 403
		w = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-dam-telemetry/sensors",
			bytes.NewBufferString(`{"plantId":1,"sensorCode":"NO-PERM","sensorName":"无权测点","metricType":"渗压","warnThreshold":10,"redThreshold":20}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope POST /sensors expected 403, got %d", idx, w.Code)
		}

		// POST /readings 返回 403
		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-dam-telemetry/readings",
			bytes.NewBufferString(fmt.Sprintf(`{"plantId":1,"sensorId":%d,"readingNo":"NP-R1","value":12}`, s1.ID)))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope POST /readings expected 403, got %d", idx, w.Code)
		}

		// POST /archives 返回 403
		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-dam-telemetry/archives",
			bytes.NewBufferString(`{"plantId":1,"quarter":"2026-Q4","archiveNo":"NP-ARC-1"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope POST /archives expected 403, got %d", idx, w.Code)
		}

		// PUT /alarms/1/close 与 PUT /archives/1/lock 返回 403
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/biz/t79-dam-telemetry/alarms/1/close", bytes.NewBufferString(`{}`)))
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope PUT /alarms/1/close expected 403, got %d", idx, w.Code)
		}
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/biz/t79-dam-telemetry/archives/1/lock", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope PUT /archives/1/lock expected 403, got %d", idx, w.Code)
		}
	}

	// 2. 厂站 1 操作员：仅可见厂站 1；跨厂查询/写入/关联厂站 2 SensorID 均拦截
	r1 := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: []uint{1}})
	w := httptest.NewRecorder()
	r1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-dam-telemetry/sensors", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET sensors expected 200, got %d", w.Code)
	}
	var p1List struct {
		Data struct {
			List []DamSensor `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p1List); err != nil {
		t.Fatal(err)
	}
	if len(p1List.Data.List) != 1 || p1List.Data.List[0].PlantID != 1 {
		t.Fatalf("expected only plant 1 sensor, got %+v", p1List.Data.List)
	}

	// 厂站 1 请求关联厂站 2 的 SensorID -> 拦截
	_, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s2.ID, ReadingNo: "XPLANT-R1", Value: 60, Operator: "操作员甲", OperatorUserID: 10,
	}, time.Now())
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant sensorId must fail with ErrRecordNotFound, got %v", err)
	}
}

func TestOverRedThresholdLocksSensorAndCreatesAlarm(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 阈值校验
	if err := CreateSensor(db, &DamSensor{
		PlantID: 1, SensorCode: "BAD-1", SensorName: "错误阈值", MetricType: MetricSettlement, WarnThreshold: 20, RedThreshold: 20,
	}); err == nil {
		t.Fatal("RedThreshold <= WarnThreshold must be rejected")
	}
	if err := CreateSensor(db, &DamSensor{
		PlantID: 1, SensorCode: "BAD-2", SensorName: "NaN阈值", MetricType: MetricSettlement, WarnThreshold: 10, RedThreshold: math.NaN(),
	}); err == nil {
		t.Fatal("NaN threshold must be rejected")
	}
	if err := CreateSensor(db, &DamSensor{
		PlantID: 1, SensorCode: "BAD-3", SensorName: "Inf阈值", MetricType: MetricSettlement, WarnThreshold: 10, RedThreshold: math.Inf(1),
	}); err == nil {
		t.Fatal("Inf threshold must be rejected")
	}

	s := seedSensor(t, db, 1, "S-LOCK-1", 60, 80)

	// 正常读数（等于红警阈值视为合格）
	rOK := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-OK-1", Value: 80, IsManualCheck: false,
		Operator: "值班员甲", OperatorUserID: 101,
	}
	alm, err := CreateReading(db, &rOK, now.Add(-10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !rOK.Passed || alm != nil {
		t.Fatalf("reading <= redThreshold must pass without alarm, passed=%v alm=%v", rOK.Passed, alm)
	}

	// 超红线读数 -> 自动红警锁定 + 记录 LastAlarmID=reading.ID + 生成红警待核告警单
	tAlarm := now.Add(-5 * time.Minute)
	rOver := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-RED-1", Value: 86.5, IsManualCheck: false,
		Passed:   true, // 尝试伪造 passed=true，服务端必须覆盖为 false
		Operator: "值班员甲", OperatorUserID: 101,
	}
	alm, err = CreateReading(db, &rOver, tAlarm)
	if err != nil {
		t.Fatal(err)
	}
	if rOver.Passed {
		t.Fatal("over-red reading must have Passed=false")
	}
	if alm == nil || alm.Status != AlarmStatusOpen || alm.ReadingID != rOver.ID || alm.PeakValue != 86.5 {
		t.Fatalf("unexpected created alarm: %+v", alm)
	}

	var gotS DamSensor
	if err := db.First(&gotS, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotS.Status != SensorStatusRedLocked || gotS.LastAlarmID != rOver.ID || gotS.LastAlarmAt == nil {
		t.Fatalf("sensor not locked properly: %+v", gotS)
	}
}

func TestAlarmCloseGates(t *testing.T) {
	db := testDB(t)
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)
	s := seedSensor(t, db, 1, "S-GATE-1", 10, 20)

	// 1. 锁前人工合格复测（measured_at < LastAlarmAt 且 id < LastAlarmID）
	preManual := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-PRE-MAN", Value: 12, IsManualCheck: true,
		Operator: "巡检员乙", OperatorUserID: 202,
	}
	if _, err := CreateReading(db, &preManual, base); err != nil {
		t.Fatal(err)
	}

	// 2. 触发红警锁定
	tLock := base.Add(2 * time.Minute)
	rRed := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-TRIG-1", Value: 25, IsManualCheck: false,
		Operator: "值班员甲", OperatorUserID: 201,
	}
	alarm1, err := CreateReading(db, &rRed, tLock)
	if err != nil {
		t.Fatal(err)
	}

	// 仅存在锁前人工合格复测 -> 禁销警
	if _, err := CloseAlarm(db, alarm1.ID, []uint{1}, "主管丙", 203, "尝试复用锁前复测", tLock.Add(time.Minute)); err == nil {
		t.Fatal("pre-lock manual check must not close alarm")
	}

	// 3. 锁后非人工自动合格读数 -> 禁销警
	autoOK := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-AUTO-OK", Value: 15, IsManualCheck: false,
		Operator: "自动遥测", OperatorUserID: 209,
	}
	if _, err := CreateReading(db, &autoOK, tLock.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, alarm1.ID, []uint{1}, "主管丙", 203, "尝试用自动读数销警", tLock.Add(2*time.Minute)); err == nil {
		t.Fatal("non-manual passing reading must not close alarm")
	}

	// 4. 锁后人工不合格读数 -> 禁销警（并产生第 2 条红警）
	tLock2 := tLock.Add(3 * time.Minute)
	manFail := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-MAN-FAIL", Value: 22, IsManualCheck: true,
		Operator: "巡检员乙", OperatorUserID: 202,
	}
	alarm2, err := CreateReading(db, &manFail, tLock2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, alarm2.ID, []uint{1}, "主管丙", 203, "人工复测超标", tLock2.Add(time.Minute)); err == nil {
		t.Fatal("failed manual reading must not close alarm")
	}

	// 5. 锁后人工合格复测（但 measured_at == LastAlarmAt，非严格大于）-> 禁销警
	manSameTime := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-MAN-EQ", Value: 14, IsManualCheck: true,
		MeasuredAt: &tLock2, Operator: "巡检员乙", OperatorUserID: 202,
	}
	if _, err := CreateReading(db, &manSameTime, tLock2.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, alarm2.ID, []uint{1}, "主管丙", 203, "同时间复测", tLock2.Add(2*time.Minute)); err == nil {
		t.Fatal("manual check with measured_at == LastAlarmAt must not close alarm")
	}

	// 6. 锁后严格晚于 LastAlarmAt 且 id > LastAlarmID 的人工合格复测
	manOK := SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-MAN-OK", Value: 13.5, IsManualCheck: true,
		Operator: "InspectorB", OperatorUserID: 202,
	}
	if _, err := CreateReading(db, &manOK, tLock2.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 复核人 == 告警创建人（同 UserID 或 同名大小写/空白）-> 禁销警
	if _, err := CloseAlarm(db, alarm1.ID, []uint{1}, "其他人", 201, "同ID创建人", tLock2.Add(3*time.Minute)); err == nil {
		t.Fatal("reviewer matching creator UserID must be rejected")
	}
	if _, err := CloseAlarm(db, alarm1.ID, []uint{1}, " 值班员甲 ", 299, "同名创建人", tLock2.Add(3*time.Minute)); err == nil {
		t.Fatal("reviewer matching creator name must be rejected")
	}

	// 复核人 == 人工合格复测操作人（同 UserID 或 trim+EqualFold）-> 禁销警
	if _, err := CloseAlarm(db, alarm1.ID, []uint{1}, "其他人", 202, "同ID复测人", tLock2.Add(3*time.Minute)); err == nil {
		t.Fatal("reviewer matching manual check operator UserID must be rejected")
	}
	if _, err := CloseAlarm(db, alarm1.ID, []uint{1}, "  inspectorb ", 299, "同名复测人", tLock2.Add(3*time.Minute)); err == nil {
		t.Fatal("reviewer matching manual check operator name (case-insensitive) must be rejected")
	}

	// 7. 异人主管丙先销第 1 条告警：因仍有 alarm2 未销警，测点必须保持红警锁定
	closed1, err := CloseAlarm(db, alarm1.ID, []uint{1}, "主管丙", 203, "已核实人工复测合格", tLock2.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if closed1.Status != AlarmStatusClosed || closed1.ClosedAt == nil {
		t.Fatalf("alarm1 expected closed, got %+v", closed1)
	}
	var gotS DamSensor
	if err := db.First(&gotS, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotS.Status != SensorStatusRedLocked {
		t.Fatalf("sensor should remain %s while alarm2 is open, got %s", SensorStatusRedLocked, gotS.Status)
	}

	// 8. 异人主管丙再销第 2 条告警：无其他红警待核 -> 测点恢复正常监测
	closed2, err := CloseAlarm(db, alarm2.ID, []uint{1}, "主管丙", 203, "全部红警复测销警", tLock2.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if closed2.Status != AlarmStatusClosed {
		t.Fatalf("alarm2 expected closed, got %+v", closed2)
	}
	if err := db.First(&gotS, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotS.Status != SensorStatusNormal {
		t.Fatalf("sensor should recover to %s when all alarms closed, got %s", SensorStatusNormal, gotS.Status)
	}
}

func TestFutureMeasuredAtAndDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	s := seedSensor(t, db, 1, "S-DTO-1", 30, 50)

	// Engine 拒绝 > now + 1m 的未来时间与 NaN/Inf 读数
	future := now.Add(2 * time.Minute)
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-FUT-1", Value: 25,
		MeasuredAt: &future, Operator: "操作员", OperatorUserID: 1,
	}, now); err == nil {
		t.Fatal("future measuredAt (> now + 1m) must be rejected")
	}
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RD-NAN-1", Value: math.NaN(),
		Operator: "操作员", OperatorUserID: 1,
	}, now); err == nil {
		t.Fatal("NaN reading value must be rejected")
	}

	// HTTP 层专用 DTO 防伪造验证
	if err := db.Create(&model.User{Base: model.Base{ID: 55}, Username: "dam_op", Name: "大坝值班员"}).Error; err != nil {
		t.Fatal(err)
	}
	r := newTestRouter(db, &mw.Scope{UserID: 55, Role: "operator", PlantIDs: []uint{1}})

	// 1. 伪造测点 ID/Status/LastAlarmID
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-dam-telemetry/sensors",
		bytes.NewBufferString(`{"id":999,"plantId":1,"sensorCode":"DTO-S1","sensorName":"伪造状态测点","metricType":"沉降","warnThreshold":10,"redThreshold":20,"status":"红警锁定","lastAlarmId":88}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /sensors failed: %d %s", w.Code, w.Body.String())
	}
	var sResp struct {
		Data DamSensor `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sResp); err != nil {
		t.Fatal(err)
	}
	if sResp.Data.ID == 999 || sResp.Data.Status != SensorStatusNormal || sResp.Data.LastAlarmID != 0 {
		t.Fatalf("sensor DTO forgery not blocked: %+v", sResp.Data)
	}

	// 2. 伪造读数 ID/Passed/MeasuredAt/Operator
	w = httptest.NewRecorder()
	rBody := fmt.Sprintf(`{"id":888,"plantId":1,"sensorId":%d,"readingNo":"DTO-R1","value":99,"isManualCheck":false,"passed":true,"measuredAt":"2099-01-01T00:00:00Z","operator":"伪造人"}`, s.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-dam-telemetry/readings", bytes.NewBufferString(rBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /readings failed: %d %s", w.Code, w.Body.String())
	}
	var rResp struct {
		Data SensorReading `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rResp); err != nil {
		t.Fatal(err)
	}
	if rResp.Data.ID == 888 || rResp.Data.Passed || rResp.Data.Operator != "大坝值班员" || rResp.Data.MeasuredAt == nil || rResp.Data.MeasuredAt.Year() >= 2099 {
		t.Fatalf("reading DTO forgery not blocked: %+v", rResp.Data)
	}

	// 3. 伪造归档 Status/Approver/ReadingCount/OpenAlarmCount
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-dam-telemetry/archives",
		bytes.NewBufferString(`{"id":777,"plantId":1,"quarter":"2026-Q4","archiveNo":"DTO-ARC-1","status":"已锁定","approver":"伪造审批人","readingCount":999,"openAlarmCount":0}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /archives failed: %d %s", w.Code, w.Body.String())
	}
	var aResp struct {
		Data QuarterArchive `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &aResp); err != nil {
		t.Fatal(err)
	}
	if aResp.Data.ID == 777 || aResp.Data.Status != ArchiveStatusPending || aResp.Data.Approver != "" || aResp.Data.OpenAlarmCount != 1 {
		t.Fatalf("archive DTO forgery not blocked: %+v", aResp.Data)
	}
}

func TestQuarterArchiveOpenAlarmGate(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	s := seedSensor(t, db, 1, "S-ARC-1", 20, 40)

	// 触发红警
	tRed := now.Add(-10 * time.Minute)
	alarm, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "ARC-RD-1", Value: 55, Operator: "值班员甲", OperatorUserID: 301,
	}, tRed)
	if err != nil {
		t.Fatal(err)
	}

	// 发起季度归档
	arch := QuarterArchive{
		PlantID: 1, Quarter: "2026-Q4", ArchiveNo: "ARC-2026-Q4-P1", Creator: "资料员丁", CreatorUserID: 304,
	}
	if err := CreateArchive(db, &arch); err != nil {
		t.Fatal(err)
	}
	if arch.OpenAlarmCount != 1 || arch.Status != ArchiveStatusPending {
		t.Fatalf("expected OpenAlarmCount=1 & pending, got %+v", arch)
	}

	// 存在未销警红警 -> 禁锁季度归档
	if _, err := LockArchive(db, arch.ID, []uint{1}, "主管戊", 305, now); err == nil {
		t.Fatal("archive lock must be blocked while open red alarm exists")
	}

	// 人工复测并异人销警
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "ARC-RD-2", Value: 25, IsManualCheck: true, Operator: "巡检员乙", OperatorUserID: 302,
	}, tRed.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, alarm.ID, []uint{1}, "主管丙", 303, "复测正常销警", tRed.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 同人审批锁定归档 -> 拦截
	if _, err := LockArchive(db, arch.ID, []uint{1}, "资料员丁", 304, now); err == nil {
		t.Fatal("same actor locking archive must be rejected")
	}
	if _, err := LockArchive(db, arch.ID, []uint{1}, " 资料员丁 ", 399, now); err == nil {
		t.Fatal("same actor name locking archive must be rejected")
	}

	// 异人双签锁定归档成功
	locked, err := LockArchive(db, arch.ID, []uint{1}, "主管戊", 305, now)
	if err != nil {
		t.Fatal(err)
	}
	if locked.Status != ArchiveStatusLocked || locked.OpenAlarmCount != 0 || locked.ApproverUserID != 305 || locked.LockedAt == nil {
		t.Fatalf("archive not locked properly: %+v", locked)
	}
}

func TestConcurrentCloseAlarmAndLockArchiveRace(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	s := seedSensor(t, db, 1, "S-RACE-1", 10, 20)

	tRed := now.Add(-10 * time.Minute)
	alarm, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RACE-RED-1", Value: 28, Operator: "值班员", OperatorUserID: 401,
	}, tRed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "RACE-MAN-1", Value: 15, IsManualCheck: true, Operator: "巡检员", OperatorUserID: 402,
	}, tRed.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 并发异人双签销警：仅 1 次成功
	var wg sync.WaitGroup
	var mu sync.Mutex
	closeOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := CloseAlarm(db, alarm.ID, []uint{1}, fmt.Sprintf("复核主管%d", idx), uint(500+idx), "并发销警", now); err == nil {
				mu.Lock()
				closeOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if closeOK != 1 {
		t.Fatalf("expected exactly 1 concurrent alarm close success, got %d", closeOK)
	}

	var gotS DamSensor
	if err := db.First(&gotS, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotS.Status != SensorStatusNormal {
		t.Fatalf("sensor expected %s after concurrent close, got %s", SensorStatusNormal, gotS.Status)
	}

	// 并发异人双签锁定归档：仅 1 次成功
	arch := QuarterArchive{
		PlantID: 1, Quarter: "2026-Q4", ArchiveNo: "RACE-ARC-1", Creator: "资料员", CreatorUserID: 404,
	}
	if err := CreateArchive(db, &arch); err != nil {
		t.Fatal(err)
	}
	lockOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := LockArchive(db, arch.ID, []uint{1}, fmt.Sprintf("审批主管%d", idx), uint(600+idx), now); err == nil {
				mu.Lock()
				lockOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if lockOK != 1 {
		t.Fatalf("expected exactly 1 concurrent archive lock success, got %d", lockOK)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "青山水库大坝监测站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "明湖水库大坝监测站"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&DamSensor{}, 6},
		{&SensorReading{}, 10},
		{&DamAlarm{}, 4},
		{&QuarterArchive{}, 4},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	// 验证演示数据的父子前置态严格合法：待核红警可直接被第三方主管双签销警，随后当季归档可双签锁定
	var openAlarm DamAlarm
	if err := db.Where("plant_id = ? AND status = ?", 1, AlarmStatusOpen).First(&openAlarm).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, openAlarm.ID, []uint{1}, "值班总工", 8801, "演示数据复核销警", time.Now().UTC()); err != nil {
		t.Fatalf("demo open alarm should be legally closable, got err: %v", err)
	}
	var pendArch QuarterArchive
	if err := db.Where("plant_id = ? AND status = ?", 1, ArchiveStatusPending).First(&pendArch).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := LockArchive(db, pendArch.ID, []uint{1}, "值班总工", 8801, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending archive should be legally lockable after alarm close, got err: %v", err)
	}

	// 删除最小厂站后新增高 ID 厂站再重跑 PolishDemoData，基于 P%02d 主键不撞 1062 且幂等
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 6}, OrgID: 106, Name: "云峰水库大坝监测站"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("PolishDemoData after plant shift failed: %v", err)
		}
	}
}

func TestT79AuditRegressionsDamTelemetry(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	if err := db.Create(&model.User{Base: model.Base{ID: 601}, Username: "dt_u1", Name: "监测甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 602}, Username: "dt_u2", Name: "主管乙"}).Error; err != nil {
		t.Fatal(err)
	}

	s := seedSensor(t, db, 1, "DT-REG-S1", 20, 40)

	// 1. P0-7: sameActor uid==0 fail-closed & 建单/双签拒绝 uid==0
	if !sameActor(0, 1, "A", "B") || !sameActor(1, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when uid == 0")
	}
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "DT-UID0-R1", Value: 15,
		Operator: "匿名", OperatorUserID: 0,
	}, now); err == nil {
		t.Fatal("CreateReading with uid==0 must be rejected")
	}
	if err := CreateArchive(db, &QuarterArchive{
		PlantID: 1, Quarter: "2026-Q3", ArchiveNo: "DT-UID0-ARC",
		Creator: "匿名", CreatorUserID: 0,
	}); err == nil {
		t.Fatal("CreateArchive with uid==0 must be rejected")
	}

	// 2. P1-3: 空范围写操作即使传畸形 JSON 或非法 ID 也必须优先返回 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{}})
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/biz/t79-dam-telemetry/sensors", `{bad-json`},
		{http.MethodPost, "/api/biz/t79-dam-telemetry/readings", `{bad-json`},
		{http.MethodPut, "/api/biz/t79-dam-telemetry/alarms/abc/close", `{bad-json`},
		{http.MethodPost, "/api/biz/t79-dam-telemetry/archives", `{bad-json`},
		{http.MethodPut, "/api/biz/t79-dam-telemetry/archives/abc/lock", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403 first, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. P0-7: 单调锁基线防倒退 & 复检合格后再次超标拦销警
	tLate := now.Add(-5 * time.Minute)
	alm1, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "DT-MONO-LATE", Value: 52,
		MeasuredAt: &tLate, Operator: "监测甲", OperatorUserID: 601,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	tEarly := now.Add(-15 * time.Minute)
	alm2, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "DT-MONO-EARLY", Value: 55,
		MeasuredAt: &tEarly, Operator: "监测甲", OperatorUserID: 601,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	var gotS DamSensor
	if err := db.First(&gotS, s.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotS.LastAlarmAt == nil || !gotS.LastAlarmAt.UTC().Equal(tLate) {
		t.Fatalf("LastAlarmAt must remain monotonic %v, got %v", tLate, gotS.LastAlarmAt)
	}
	if gotS.LastAlarmID != alm2.ReadingID {
		t.Fatalf("LastAlarmID expected %d, got %d", alm2.ReadingID, gotS.LastAlarmID)
	}

	// 锁后人工合格复测 + 更晚再次超标读数 -> 拦截销警
	tManPass1 := tLate.Add(time.Minute)
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "DT-MAN-PASS-1", Value: 25, IsManualCheck: true,
		MeasuredAt: &tManPass1, Operator: "巡检丙", OperatorUserID: 603,
	}, now); err != nil {
		t.Fatal(err)
	}
	tFailAgain := tLate.Add(2 * time.Minute)
	if err := db.Create(&SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "DT-FAIL-AGAIN", Value: 49, IsManualCheck: false,
		Passed: false, MeasuredAt: &tFailAgain, Operator: "自动遥测", OperatorUserID: 609,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, alm1.ID, []uint{1}, "主管乙", 602, "尝试销警", now); err == nil {
		t.Fatal("latest post-lock failed reading must block CloseAlarm")
	}

	// 再次人工合格复测（tLate+3m）-> uid==0 拦截，HTTP 带 ?plantId=abc 销警与锁档成功
	tManPass2 := tLate.Add(3 * time.Minute)
	if _, err := CreateReading(db, &SensorReading{
		PlantID: 1, SensorID: s.ID, ReadingNo: "DT-MAN-PASS-2", Value: 22, IsManualCheck: true,
		MeasuredAt: &tManPass2, Operator: "巡检丙", OperatorUserID: 603,
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := CloseAlarm(db, alm1.ID, []uint{1}, "主管乙", 0, "ok", now); err == nil {
		t.Fatal("CloseAlarm with uid==0 must be rejected")
	}

	r := newTestRouter(db, &mw.Scope{UserID: 602, Role: "operator", PlantIDs: []uint{1}})
	for _, aid := range []uint{alm1.ID, alm2.ID} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-dam-telemetry/alarms/%d/close?plantId=abc", aid), bytes.NewBufferString(`{"closeNote":"复测销警"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("PUT closeAlarm %d with ?plantId=abc expected 200, got %d: %s", aid, w.Code, w.Body.String())
		}
	}

	// 4. P0-6: 并发锁档与超标读数互斥验证（绝不允许出现已锁定归档同时存在活跃红警的不一致状态，或锁定前有红警必被拦截）
	arch := QuarterArchive{
		PlantID: 1, Quarter: "2026-Q3", ArchiveNo: "DT-MUTEX-ARC",
		Creator: "监测甲", CreatorUserID: 601,
	}
	if err := CreateArchive(db, &arch); err != nil {
		t.Fatal(err)
	}
	if _, err := LockArchive(db, arch.ID, []uint{1}, "主管乙", 0, now); err == nil {
		t.Fatal("LockArchive with uid==0 must be rejected")
	}

	var wg sync.WaitGroup
	var lockErr error
	var readErr error
	var createdAlm *DamAlarm
	wg.Add(2)
	go func() {
		defer wg.Done()
		createdAlm, readErr = CreateReading(db, &SensorReading{
			PlantID: 1, SensorID: s.ID, ReadingNo: "DT-MUTEX-RED", Value: 66,
			Operator: "监测甲", OperatorUserID: 601,
		}, now.Add(time.Second))
	}()
	go func() {
		defer wg.Done()
		_, lockErr = LockArchive(db, arch.ID, []uint{1}, "主管乙", 602, now.Add(time.Second))
	}()
	wg.Wait()
	if readErr != nil || createdAlm == nil {
		t.Fatalf("concurrent red reading failed: err=%v alm=%v", readErr, createdAlm)
	}
	// 如果 CreateReading 先拿锁写完红警，LockArchive 必须返回错误；如果 LockArchive 先拿锁完成锁档，则 LockArchive 时无红警（事后红警允许）
	var finalArch QuarterArchive
	if err := db.First(&finalArch, arch.ID).Error; err != nil {
		t.Fatal(err)
	}
	if lockErr == nil {
		if finalArch.Status != ArchiveStatusLocked || finalArch.OpenAlarmCount != 0 {
			t.Fatalf("locked archive unexpected state: %+v", finalArch)
		}
	} else {
		if finalArch.Status != ArchiveStatusPending {
			t.Fatalf("failed lock must leave archive pending, got %+v", finalArch)
		}
	}
}
