package esgcarbon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var esgTestDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:esg_%s_%d?mode=memory&cache=shared", name, esgTestDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestInventoryIPCCAndGate(t *testing.T) {
	db := testDB(t)
	v := CarbonInventory{PlantID: 1, ReportYear: 2026, CH4Ton: 1.25, N2OTon: .5, Scope2TCO2e: 3.333, Scope3TCO2e: 4.444}
	if err := CreateInventory(db, &v, true); err != nil {
		t.Fatal(err)
	}
	if v.Scope1TCO2e != 171.38 || v.TotalTCO2e != 179.16 {
		t.Fatalf("unexpected AR6 totals: %+v", v)
	}
	r := ReportLock{PlantID: 1, ReportYear: 2026, ReportNo: "R", Status: "已锁定"}
	if err := db.Create(&r).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateInventory(db, &CarbonInventory{PlantID: 1, ReportYear: 2026}, true); err == nil {
		t.Fatal("expected locked year inventory rejection")
	}
	voucher := OffsetVoucher{PlantID: 1, ReportYear: 2026, VoucherNo: "V", VoucherType: "绿证", OffsetTCO2e: 2, Status: "可用"}
	if err := db.Create(&voucher).Error; err != nil {
		t.Fatal(err)
	}
	if err := RetireVoucher(db, voucher.ID, "审核员", true); err == nil {
		t.Fatal("expected locked year retirement rejection")
	}
}
func TestApprovalGuards(t *testing.T) {
	db := testDB(t)
	r := ReportLock{PlantID: 1, ReportYear: 2026, ReportNo: "R", Compiler: "李明", Status: "草稿"}
	if err := db.Create(&r).Error; err != nil {
		t.Fatal(err)
	}
	if LockReport(db, r.ID, "核查机构", "证书", "李明", true) == nil {
		t.Fatal("self approval accepted")
	}
	if LockReport(db, r.ID, "", "证书", "王强", true) == nil {
		t.Fatal("missing verifier accepted")
	}
	if LockReport(db, r.ID, "核查机构", "", "王强", true) == nil {
		t.Fatal("missing cert accepted")
	}
}
func TestParallelRetireAndLock(t *testing.T) {
	db := testDB(t)
	v := OffsetVoucher{PlantID: 1, ReportYear: 2026, VoucherNo: "V", VoucherType: "CCER", OffsetTCO2e: 1, Status: "可用"}
	if err := db.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ok := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); ok <- RetireVoucher(db, v.ID, "审核", true) == nil }()
	}
	wg.Wait()
	close(ok)
	n := 0
	for b := range ok {
		if b {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("retire successes=%d", n)
	}
	r := ReportLock{PlantID: 2, ReportYear: 2026, ReportNo: "R", Compiler: "A", Status: "草稿"}
	if err := db.Create(&r).Error; err != nil {
		t.Fatal(err)
	}
	ok = make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); ok <- LockReport(db, r.ID, "核查机构", "证书号", "B", true) == nil }()
	}
	wg.Wait()
	close(ok)
	n = 0
	for b := range ok {
		if b {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("lock successes=%d", n)
	}
}
func TestPlantScopeFailClosedAndDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty scope allowed plant")
	}
	var n int64
	db.Model(&EmissionFactor{}).Scopes(func(q *gorm.DB) *gorm.DB { return httputil.ApplyPlantScope(q, "plant_id", nil) }).Count(&n)
	if n != 0 {
		t.Fatal("empty query scope exposed rows")
	}
	if err := PolishDemoData(db); err != nil { // 数据库没有 plants 表时安全返回
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Name: "清源水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var first int64
	db.Model(&EmissionFactor{}).Count(&first)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var second int64
	db.Model(&EmissionFactor{}).Count(&second)
	if first != second {
		t.Fatal("demo data is not idempotent")
	}
	if err := CreateInventory(db, &CarbonInventory{PlantID: 2, ReportYear: 2026}, false); err == nil {
		t.Fatal("unauthorized user accepted")
	}
	if err := CreateInventory(db, &CarbonInventory{PlantID: 1, ReportYear: 2026}, true); err != nil {
		t.Fatal(err)
	}
}

func TestCreateVoucherForcesAvailableStatus(t *testing.T) {
	db := testDB(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{Role: "user", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/biz/t65-esg-carbon"), db)
	body, _ := json.Marshal(map[string]any{
		"plantId":     1,
		"reportYear":  2026,
		"voucherNo":   "绿证-防伪造-001",
		"voucherType": "绿证",
		"offsetTCO2e": 12.5,
		"registryOrg": "国家可再生能源信息管理中心",
		"status":      "已核销",
		"retiredBy":   "伪造核销人",
	})
	req := httptest.NewRequest(http.MethodPost, "/biz/t65-esg-carbon/vouchers", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", w.Code, w.Body.String())
	}
	var saved OffsetVoucher
	if err := db.Where("voucher_no = ?", "绿证-防伪造-001").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "可用" || saved.RetiredBy != "" || saved.RetiredAt != nil {
		t.Fatalf("voucher status bypass detected: %+v", saved)
	}
}
