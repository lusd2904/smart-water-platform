package indsewage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func enterprise(t *testing.T, db *gorm.DB) IndEnterprise {
	t.Helper()
	e := IndEnterprise{PlantID: 1, EntCode: "QY-1", EntName: "测试企业", CodLimit: 100, Nh3nLimit: 10, TpLimit: 2, Status: "正常纳管"}
	if err := CreateEnterprise(db, &e); err != nil {
		t.Fatal(err)
	}
	return e
}
func TestExceedSurchargeAndRedLineAutoClose(t *testing.T) {
	db := testDB(t)
	e := enterprise(t, db)
	m := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, CodVal: 160, Nh3nVal: 5, TpVal: 1, FlowM3: 10, ExceedRatio: 99, Passed: true}
	if err := CreateMonitor(db, &m); err != nil {
		t.Fatal(err)
	}
	if m.ExceedRatio != 1.6 || m.Passed || m.SurchargeYuan != 40 || m.RedLineTriggered {
		t.Fatalf("unexpected monitor: %+v", m)
	}
	red := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, CodVal: 250, FlowM3: 10}
	if err := CreateMonitor(db, &red); err != nil {
		t.Fatal(err)
	}
	var got IndEnterprise
	db.First(&got, e.ID)
	var count int64
	db.Model(&SurchargeBill{}).Where("enterprise_id = ?", e.ID).Count(&count)
	var order ValveControlOrder
	db.Where("enterprise_id = ? AND action_type = ?", e.ID, "关阀令").First(&order)
	if !red.RedLineTriggered || red.ExceedRatio != 2.5 || got.Status != "关阀停纳" || count != 2 || order.Status != "已执行" {
		t.Fatalf("red line transition failed %+v %+v", got, order)
	}
}
func TestReopenRequiresSettledBillNewRetestAndDifferentActor(t *testing.T) {
	db := testDB(t)
	e := enterprise(t, db)
	old := time.Now().Add(-time.Hour)
	m := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, CodVal: 210, FlowM3: 10, Analyst: "分析员甲", AnalystUserID: 11, SampledAt: &old}
	if err := CreateMonitor(db, &m); err != nil {
		t.Fatal(err)
	}
	o := ValveControlOrder{PlantID: 1, EnterpriseID: e.ID, Reason: "申请复排"}
	if err := ProposeReopen(db, &o, 22, "申请人乙"); err != nil {
		t.Fatal(err)
	}
	if err := ApproveReopen(db, o.ID, 33, "审批人丙"); err == nil {
		t.Fatal("pending bill must block")
	}
	var b SurchargeBill
	db.Where("monitor_id = ?", m.ID).First(&b)
	if err := SettleBill(db, b.ID, 11, "化验员甲"); err == nil {
		t.Fatal("same analyst identity must block settlement")
	}
	if err := SettleBill(db, b.ID, 44, "财务丁"); err != nil {
		t.Fatal(err)
	}
	if err := ApproveReopen(db, o.ID, 33, "审批人丙"); err == nil {
		t.Fatal("missing retest must block")
	}
	later := time.Now()
	pass := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, CodVal: 50, Nh3nVal: 1, TpVal: 1, Analyst: "复测分析员戊", AnalystUserID: 55, SampledAt: &later}
	if err := CreateMonitor(db, &pass); err != nil {
		t.Fatal(err)
	}
	if err := ApproveReopen(db, o.ID, 55, "复测分析员戊"); err == nil {
		t.Fatal("same as retest analyst must block")
	}
	if err := ApproveReopen(db, o.ID, 33, "审批人丙"); err != nil {
		t.Fatal(err)
	}
	var got IndEnterprise
	db.First(&got, e.ID)
	if got.Status != "正常纳管" {
		t.Fatal(got.Status)
	}
}
func TestConcurrentMonitorRaceAndDemoIdempotence(t *testing.T) {
	db := testDB(t)
	e := enterprise(t, db)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, CodVal: 50, FlowM3: 1}
			errs <- CreateMonitor(db, &m)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	p := model.Plant{Base: model.Base{ID: 999}, Name: "污水厂一"}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&IndEnterprise{}).Where("plant_id = ?", p.ID).Count(&n)
	if n != 1 {
		t.Fatalf("demo data not idempotent: %d", n)
	}
	for _, check := range []struct {
		model  any
		column string
		value  string
	}{{&DischargeMonitor{}, "monitor_no", "排口监测-001"}, {&SurchargeBill{}, "bill_no", "加价核销-001"}, {&ValveControlOrder{}, "order_no", "阀控巡查-001"}} {
		if err := db.Model(check.model).Where("plant_id = ? AND "+check.column+" = ?", p.ID, check.value).Count(&n).Error; err != nil || n != 1 {
			t.Fatalf("demo table %T not seeded idempotently: count=%d err=%v", check.model, n, err)
		}
	}
}

func TestCreateMonitorIgnoresForgedFutureTimestamp(t *testing.T) {
	db := testDB(t)
	e := enterprise(t, db)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &Handler{DB: db}
	r.POST("/monitors", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 55, Role: "operator", PlantIDs: []uint{1}})
		h.createMonitor(c)
	})
	future := time.Now().Add(24 * time.Hour)
	body, _ := json.Marshal(gin.H{
		"plantId":      1,
		"enterpriseId": e.ID,
		"monitorNo":    "MON-FUTURE",
		"codVal":       40,
		"nh3nVal":      2,
		"tpVal":        0.5,
		"flowM3":       10,
		"sampledAt":    future,
	})
	req := httptest.NewRequest(http.MethodPost, "/monitors", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var got DischargeMonitor
	if err := db.Where("monitor_no = ?", "MON-FUTURE").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.SampledAt == nil || got.SampledAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("HTTP createMonitor must overwrite future sampledAt, got %v", got.SampledAt)
	}
	engFuture := time.Now().Add(2 * time.Hour)
	err := CreateMonitor(db, &DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, CodVal: 40, FlowM3: 10, SampledAt: &engFuture})
	var re ruleError
	if !errors.As(err, &re) {
		t.Fatalf("engine must reject future sampledAt with ruleError, got %v", err)
	}
	// 超标前预建且时间晚于超标记录的合格样本不得绕过复排门禁。
	preAt := time.Now().Add(10 * time.Minute)
	prePass := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, MonitorNo: "MON-PRE", CodVal: 30, Passed: true, Analyst: "复测员", AnalystUserID: 55, SampledAt: &preAt}
	if err := db.Create(&prePass).Error; err != nil {
		t.Fatal(err)
	}
	failAt := time.Now()
	bad := DischargeMonitor{PlantID: 1, EnterpriseID: e.ID, MonitorNo: "MON-BAD", CodVal: 220, FlowM3: 10, Analyst: "分析员", AnalystUserID: 11, SampledAt: &failAt}
	if err := CreateMonitor(db, &bad); err != nil {
		t.Fatal(err)
	}
	var bill SurchargeBill
	if err := db.Where("monitor_id = ?", bad.ID).First(&bill).Error; err != nil {
		t.Fatal(err)
	}
	if err := SettleBill(db, bill.ID, 44, "财务"); err != nil {
		t.Fatal(err)
	}
	order := ValveControlOrder{PlantID: 1, EnterpriseID: e.ID, Reason: "验证复测顺序"}
	if err := ProposeReopen(db, &order, 22, "申请人"); err != nil {
		t.Fatal(err)
	}
	if err := ApproveReopen(db, order.ID, 33, "审批人"); err == nil {
		t.Fatal("pre-existing passing sample must not satisfy post-exceed retest gate")
	}
}
