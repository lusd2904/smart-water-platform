package pipeasset

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func testRouter(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}); c.Next() })
	RegisterRoutes(r.Group("/api/biz/t62-pipe-asset"), db)
	return r
}
func post(t *testing.T, r *gin.Engine, path string, body any) int {
	t.Helper()
	b, e := json.Marshal(body)
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	q := httptest.NewRequest("POST", "/api/biz/t62-pipe-asset/"+path, bytes.NewReader(b))
	q.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, q)
	return w.Code
}

func TestOrder超限原子回滚(t *testing.T) {
	db := testDB(t)
	c := Contract{PlantID: 1, Code: "协议一", Supplier: "甲供应商", Category: "管材", CapWan: 10, OrderedWan: 8, StartDate: time.Now().AddDate(0, 0, -1).Format("2006-01-02"), EndDate: time.Now().AddDate(0, 0, 1).Format("2006-01-02")}
	if e := db.Create(&c).Error; e != nil {
		t.Fatal(e)
	}
	r := testRouter(db, []uint{1})
	if got := post(t, r, "orders", PurchaseOrder{PlantID: 1, ContractID: c.ID, Code: "订单超额", AmountWan: 3}); got != 400 {
		t.Fatalf("超额订单应返回 400，实际 %d", got)
	}
	var saved Contract
	if e := db.First(&saved, c.ID).Error; e != nil {
		t.Fatal(e)
	}
	if saved.OrderedWan != 8 {
		t.Fatalf("订单失败后累计金额被修改：%v", saved.OrderedWan)
	}
}
func Test涉水验收与废旧资产硬门禁(t *testing.T) {
	if e := ValidateAcceptance(&Acceptance{PlantID: 1, Code: "验收一", Item: "管材", WaterRelated: true, QualityReport: "报告一"}); e == nil {
		t.Fatal("缺少卫生批件时应拒绝验收")
	}
	if e := ValidateDisposal(&Disposal{PlantID: 1, Assets: "旧表", Appraisal: 0, Recycler: "回收商", Applicant: "张三", Approver: "李四", Approved: true}); e == nil {
		t.Fatal("缺少评估价时应拒绝核准")
	}
	if e := ValidateDisposal(&Disposal{PlantID: 1, Assets: "旧表", Appraisal: 1, Recycler: "回收商", Applicant: "张三", Approver: "张三", Approved: true}); e == nil {
		t.Fatal("申请人与审批人相同时应拒绝核准")
	}
}
func Test厂站越权返回403且种子幂等(t *testing.T) {
	db := testDB(t)
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec("INSERT INTO plants(id) VALUES (7),(8)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var before int64
	db.Model(&Contract{}).Count(&before)
	if before != 4 {
		t.Fatalf("协议记录应为四条，实际 %d", before)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var after int64
	db.Model(&Contract{}).Count(&after)
	if after != before {
		t.Fatal("重复补充覆盖了已有协议")
	}
	r := testRouter(db, []uint{7})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/biz/t62-pipe-asset/contracts?plantId=8", nil))
	if w.Code != 403 {
		t.Fatalf("越权厂站应返回 403，实际 %d", w.Code)
	}
}
