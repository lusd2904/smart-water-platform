package drainmpc

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSafetyGatesAndPlans(t *testing.T) {
	if err := ResetGas(GasInterlock{Retested: true, MeasurementValid: true, VentConfirmed: true}); err == nil {
		t.Fatal("缺少撤离清点应拒绝复位")
	}
	if got := GasLevel(GasInterlock{MeasurementValid: true, H2S: 12, O2: 20.9}); got != "emergency" {
		t.Fatalf("气体等级 = %s", got)
	}
	if got := ScheduleCSO(CSOSchedule{RainForecastMM: 40, InfluentWeight: 1, StorageCapacityM3: 800, StorageAvailableM3: 500}); got.Status != "blocked" || got.DiversionM3 != 500 {
		t.Fatalf("CSO 缺测门禁错误：%+v", got)
	}
	if got := SimulateMPC(MPCRun{BaselineAir: 1000, NH3N: 100, TN: 50, TP: 8}); got.WithinBounds || got.TargetAir != 1000 || got.Status != "rejected" {
		t.Fatalf("越界 MPC 未拒绝：%+v", got)
	}
	if got := ShockPlan(InfluentShock{SensorValid: false, ToxicityFactor: 2, FlowM3D: 2400, BufferAvailableM3: 300}); got.AutoBypassAllowed || got.Status != "emergency_dual_approval" {
		t.Fatalf("冲击分流门禁错误：%+v", got)
	}
	blocked := BalanceCHP(CHPBalance{MetersComplete: true, WetSludgeT: 10, MoisturePct: 70, HeatingValueMJkg: 8, BiogasM3: 100, BiogasUsedM3: 100, PowerKWh: 100, HeatMJ: 100, DryingHeatMJ: 100})
	if blocked.Status != "deviation_blocked" || ConfirmCHP(blocked) == nil {
		t.Fatalf("CHP 超偏差未阻断：%+v", blocked)
	}
	balanced := BalanceCHP(CHPBalance{MetersComplete: true, WetSludgeT: 10, MoisturePct: 70, HeatingValueMJkg: 8, BiogasM3: 100, BiogasUsedM3: 100, PowerKWh: 500, HeatMJ: 200, DryingHeatMJ: 150})
	if balanced.Status != "balanced" {
		t.Fatalf("CHP 平衡状态错误：%+v", balanced)
	}
	balanced.Confirmed = true
	if got := BalanceCHP(balanced); got.Status != "confirmed" {
		t.Fatalf("CHP 确认状态错误：%+v", got)
	}
}

func TestPolishDemoDataEmptyWithoutPlants(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&GasInterlock{}, &CSOSchedule{}, &MPCRun{}, &InfluentShock{}, &CHPBalance{}} {
		var count int64
		if err := db.Model(row).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("无 plants 时写入了 %T: %d", row, count)
		}
	}
}

func TestPolishDemoDataUsesPlantsAndSeedsTablesIndependently(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	for i := uint(1); i <= 4; i++ {
		if err := db.Create(&model.Plant{OrgID: i, Name: "演示厂站", ShortName: "演示厂站"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&GasInterlock{PlantID: 1, PointName: "已有气体记录"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	rows := []any{&GasInterlock{}, &CSOSchedule{}, &MPCRun{}, &InfluentShock{}, &CHPBalance{}}
	counts := make([]int64, len(rows))
	for i, row := range rows {
		if err := db.Model(row).Count(&counts[i]).Error; err != nil {
			t.Fatal(err)
		}
		want := int64(3)
		if i == 0 {
			want = 1
		}
		if counts[i] < want {
			t.Fatalf("%T 记录数=%d，期望至少 %d", row, counts[i], want)
		}
	}
	var gas []GasInterlock
	if err := db.Find(&gas).Error; err != nil {
		t.Fatal(err)
	}
	if len(gas) != 1 {
		t.Fatalf("非空表被重复写入：%d", len(gas))
	}
	for _, id := range []uint{1, 2, 3} {
		var count int64
		if err := db.Model(&CSOSchedule{}).Where("plant_id = ?", id).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Fatalf("未轮询使用真实厂站 %d", id)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		var after int64
		if err := db.Model(row).Count(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after != counts[i] {
			t.Fatalf("%T 重复写入：%d -> %d", row, counts[i], after)
		}
	}
}

func TestPolishDemoDataSeedsEveryEmptyTableAndIsIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	for i := uint(1); i <= 4; i++ {
		if err := db.Create(&model.Plant{OrgID: i, Name: "演示厂站"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows := []any{&GasInterlock{}, &CSOSchedule{}, &MPCRun{}, &InfluentShock{}, &CHPBalance{}}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	counts := make([]int64, len(rows))
	for i, row := range rows {
		if err := db.Model(row).Count(&counts[i]).Error; err != nil {
			t.Fatal(err)
		}
		if counts[i] < 3 {
			t.Fatalf("%T 演示记录数=%d，期望至少 3", row, counts[i])
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		var after int64
		if err := db.Model(row).Count(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after != counts[i] {
			t.Fatalf("%T 非幂等：%d -> %d", row, counts[i], after)
		}
	}
}

func TestHandlerSafetyResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "测试厂"}).Error; err != nil {
		t.Fatal(err)
	}
	scope := func(c *gin.Context) { c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}}); c.Next() }
	h := NewHandler(db)
	gas := GasInterlock{PlantID: 1, MeasurementValid: true, H2S: 1, CH4: .1, CO: 2, O2: 20.9}
	if err := db.Create(&gas).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.PUT("/gas/:id/reset", scope, h.resetGas)
	reset := httptest.NewRecorder()
	r.ServeHTTP(reset, httptest.NewRequest(http.MethodPut, "/gas/"+strconv.FormatUint(uint64(gas.ID), 10)+"/reset", bytes.NewBufferString("{broken")))
	if reset.Code != http.StatusBadRequest {
		t.Fatalf("复位参数状态码=%d", reset.Code)
	}
	var body map[string]any
	dec := json.NewDecoder(bytes.NewReader(reset.Body.Bytes()))
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("错误响应不是 JSON：%v", err)
	}
	if body["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("错误响应码错误：%v", body)
	}
	if err := dec.Decode(&body); err != io.EOF {
		t.Fatalf("复位错误产生重复响应或尾随内容：%v", err)
	}

	shock := InfluentShock{PlantID: 1, FlowM3D: 5000, COD: 600, ToxicityFactor: 1.3, BufferAvailableM3: 1000, Status: "emergency_dual_approval"}
	if err := db.Create(&shock).Error; err != nil {
		t.Fatal(err)
	}
	r = gin.New()
	r.PUT("/shock/:id/approve", scope, h.approveShock)
	for _, tc := range []struct {
		body string
		want int
	}{{"{\"approverOne\":\"\",\"approverTwo\":\"乙\"}", 400}, {"{\"approverOne\":\"甲\",\"approverTwo\":\"甲\"}", 400}, {"{\"approverOne\":\"甲\",\"approverTwo\":\"乙\"}", 200}} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/shock/"+strconv.FormatUint(uint64(shock.ID), 10)+"/approve", strings.NewReader(tc.body)))
		if rec.Code != tc.want {
			t.Fatalf("双人审批返回 %d，期望 %d：%s", rec.Code, tc.want, rec.Body.String())
		}
	}

	chp := CHPBalance{PlantID: 1, WetSludgeT: 10, MoisturePct: 70, HeatingValueMJkg: 8, BiogasM3: 1000, BiogasUsedM3: 1000, PowerKWh: 100, HeatMJ: 100, DryingHeatMJ: 100, MetersComplete: true}
	if err := db.Create(&chp).Error; err != nil {
		t.Fatal(err)
	}
	r = gin.New()
	r.PUT("/chp/:id/confirm", scope, h.confirmCHP)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/chp/"+strconv.FormatUint(uint64(chp.ID), 10)+"/confirm", strings.NewReader("{}")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("超偏差 CHP 确认返回 %d，期望 400", rec.Code)
	}
}
