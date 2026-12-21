package groupgov

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestPaymentHardGates(t *testing.T) {
	in := PaymentInput{PlantID: 1, OrderNo: "P-1", IdempotencyKey: "I-1", ContractNo: "C-1", PayeeName: "收款方", Amount: 100, BudgetAvailable: 100, Maker: "甲", Approver: "乙"}
	if err := ValidatePayment(in, true, true, true); err != nil {
		t.Fatalf("有效支付应通过：%v", err)
	}
	cases := []struct {
		name                    string
		change                  func(*PaymentInput)
		contract, payee, unique bool
		want                    error
	}{
		{"预算不足", func(v *PaymentInput) { v.Amount = 101 }, true, true, true, ErrBudget},
		{"合同白名单", func(*PaymentInput) {}, false, true, true, ErrWhitelist},
		{"收款方白名单", func(*PaymentInput) {}, true, false, true, ErrWhitelist},
		{"幂等冲突", func(*PaymentInput) {}, true, true, false, ErrDuplicate},
		{"制单审批同人", func(v *PaymentInput) { v.Approver = v.Maker }, true, true, true, ErrApproval},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := in
			tc.change(&v)
			if err := ValidatePayment(v, tc.contract, tc.payee, tc.unique); !errors.Is(err, tc.want) {
				t.Fatalf("期望 %v，得到 %v", tc.want, err)
			}
		})
	}
}

func TestSiteChemAndComplianceGates(t *testing.T) {
	if CanEnterSite(SiteWorker{Verified: true, TrainingLevel: 2}) == nil {
		t.Fatal("三级教育未完成应禁止入场")
	}
	if CanEnterSite(SiteWorker{Verified: true, TrainingLevel: 3}) != nil {
		t.Fatal("核验且三级教育完成应允许入场")
	}
	lot := ChemLot{CASNo: "1", SDSFile: "sds.pdf", SDSExpiresAt: time.Now().Add(time.Hour), OneBookIssued: true, OneLabelIssued: true, Quantity: 50}
	if ValidateChemInbound(lot, time.Now(), false) != ErrIncompatible {
		t.Fatal("禁忌物同区应拦截入库")
	}
	lot.SDSExpiresAt = time.Now().Add(-time.Hour)
	if ValidateChemInbound(lot, time.Now(), true) != ErrSDS {
		t.Fatal("SDS 过期应拦截入库")
	}
	lot.HazardLevel = "剧毒化学品"
	if ValidateChemOutbound(lot, ChemTxn{OperatorOne: "甲", OperatorTwo: "乙", Quantity: 1}) != ErrFiling {
		t.Fatal("无公安备案应拦截领用")
	}
	lot.PoliceFilingNo = "公安备案号"
	if ValidateChemOutbound(lot, ChemTxn{OperatorOne: "甲", OperatorTwo: "甲", Quantity: 1}) != ErrDualSign {
		t.Fatal("同一人双签应拦截领用")
	}
	if ValidateXCResult(XCMatrix{Status: "passed", ReportFile: "验收.pdf"}) != ErrReport {
		t.Fatal("无签章报告不能通过验收")
	}
	if n := BlockingComplianceCount([]ComplianceCheck{{BlockRelease: true, Status: "open"}, {BlockRelease: true, Status: "closed"}}); n != 1 {
		t.Fatalf("阻断项数量错误：%d", n)
	}
}

func TestCollectionAdviceAndDemoEmptyGuard(t *testing.T) {
	rows := CollectionAdvice([]TreasuryAccount{{PlantID: 1, Balance: 123.456, MinimumReserve: 23.456}})
	if rows[0]["collectible"] != 100.0 {
		t.Fatalf("归集金额应舍入为 100.00：%v", rows[0]["collectible"])
	}
}

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestEnsureSchemaAndPolishDemoData(t *testing.T) {
	db := testDB(t)
	if PolishDemoData(nil) != gorm.ErrInvalidDB {
		t.Fatal("空连接应返回无效数据库")
	}
	models := []any{&TreasuryAccount{}, &PaymentOrder{}, &SiteWBS{}, &SiteWorker{}, &ChemLot{}, &ChemTxn{}, &ChemCompatibility{}, &XCMatrix{}, &ComplianceCheck{}}
	assertCounts := func(want int64) {
		t.Helper()
		for _, m := range models {
			var n int64
			if err := db.Model(m).Count(&n).Error; err != nil || n != want {
				t.Fatalf("%T 数量=%d，期望%d，错误=%v", m, n, want, err)
			}
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	assertCounts(0)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	assertCounts(0)
	db.Exec("INSERT INTO plants(id) VALUES (17),(28),(39),(50)")
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	assertCounts(3)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	assertCounts(3)
	for _, m := range models {
		var n int64
		db.Model(m).Where("plant_id NOT IN ?", []uint{17, 28, 39, 50}).Count(&n)
		if n != 0 {
			t.Fatalf("%T 存在虚构厂站", m)
		}
	}
	for _, m := range models {
		if err := db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(m).Error; err != nil {
			t.Fatal(err)
		}
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
		assertCounts(3)
	}
}
func testRouter(db *gorm.DB) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-No-Scope") == "" {
			c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{17}})
		}
		c.Next()
	})
	h := NewHandler(db)
	h.RegisterTreasury(r.Group("/treasury"))
	h.RegisterHazchem(r.Group("/chem"))
	h.RegisterCompliance(r.Group("/compliance"))
	return r
}
func request(t *testing.T, r *gin.Engine, method, path string, body any, want int, message string) string {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != want || (message != "" && !strings.Contains(w.Body.String(), message)) {
		t.Fatalf("%s %s 状态%d 期望%d 消息%s", method, path, w.Code, want, w.Body.String())
	}
	return w.Body.String()
}
func TestHTTPPlantScope(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	db.Create(&TreasuryAccount{PlantID: 17, LegalEntity: "可见厂站"})
	db.Create(&TreasuryAccount{PlantID: 28, LegalEntity: "不可见厂站"})
	for _, path := range []string{"/treasury/accounts", "/treasury/collection", "/treasury/payments", "/treasury/site/wbs", "/treasury/site/workers", "/chem/lots", "/chem/transactions", "/compliance/matrix", "/compliance/checks", "/compliance/summary"} {
		for _, id := range []string{"28", "abc", "0", "-1", ""} {
			request(t, r, "GET", path+"?plantId="+id, nil, 403, "权限不足")
		}
		request(t, r, "GET", path+"?plantId=17", nil, 200, "")
	}
	got := request(t, r, "GET", "/treasury/accounts?plantId=17", nil, 200, "可见厂站")
	if strings.Contains(got, "不可见厂站") {
		t.Fatal("越权泄露")
	}
	req := httptest.NewRequest("GET", "/treasury/accounts", nil)
	req.Header.Set("X-No-Scope", "1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("缺少权限应拒绝")
	}
}
func TestHTTPPaymentGates(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	request(t, r, "POST", "/treasury/payments", "无效请求体", 400, "请求格式无效")
	base := PaymentInput{PlantID: 17, OrderNo: "P-HTTP", IdempotencyKey: "I-HTTP", ContractNo: "C-HTTP", PayeeName: "建设单位", Amount: 100, Maker: "制单甲", Approver: "审批乙"}
	request(t, r, "POST", "/treasury/payments", base, 409, "预算余额不足")
	for _, sql := range []string{
		"CREATE TABLE t50_group_contracts (contract_no text, plant_id integer, counterparty_name text, contract_status text)",
		"CREATE TABLE t50_contract_milestones (contract_no text, plant_id integer, node_status text, plan_amt_wan real, actual_amt_wan real)",
		"INSERT INTO t50_group_contracts VALUES ('C-HTTP',17,'建设单位','executing')",
		"INSERT INTO t50_contract_milestones VALUES ('C-HTTP',17,'pending',1,0)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	in := base
	in.PlantID = 28
	request(t, r, "POST", "/treasury/payments", in, 403, "权限不足")
	in = base
	in.PayeeName = "陌生单位"
	request(t, r, "POST", "/treasury/payments", in, 409, "白名单")
	in = base
	in.Amount = 10001
	request(t, r, "POST", "/treasury/payments", in, 409, "预算余额不足")
	in = base
	in.Approver = in.Maker
	request(t, r, "POST", "/treasury/payments", in, 409, "不得相同")
	request(t, r, "POST", "/treasury/payments", base, 201, "approved")
	request(t, r, "POST", "/treasury/payments", base, 409, "幂等号已使用")
	var count int64
	db.Model(&PaymentOrder{}).Count(&count)
	if count != 1 {
		t.Fatal("重复支付")
	}
}
func TestHTTPWorkerGates(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	for i, w := range []SiteWorker{{PlantID: 17, Verified: false, TrainingLevel: 3}, {PlantID: 17, Verified: true, TrainingLevel: 2}, {PlantID: 17, Verified: true, TrainingLevel: 3}} {
		w.WorkerNo = fmt.Sprintf("工人%d", i)
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
		want := 409
		if i == 2 {
			want = 200
		}
		request(t, r, "PUT", fmt.Sprintf("/treasury/site/workers/%d/entry", w.ID), nil, want, "")
		var saved SiteWorker
		db.First(&saved, w.ID)
		if saved.EntryAllowed != (i == 2) {
			t.Fatal("入场状态错误")
		}
	}
}

func TestConcurrentPaymentsCannotExceedContractBudget(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	for _, sql := range []string{
		"CREATE TABLE t50_group_contracts (contract_no text, plant_id integer, counterparty_name text, contract_status text)",
		"CREATE TABLE t50_contract_milestones (contract_no text, plant_id integer, node_status text, plan_amt_wan real, actual_amt_wan real)",
		"INSERT INTO t50_group_contracts VALUES ('C-RACE',17,'建设单位','executing')",
		"INSERT INTO t50_contract_milestones VALUES ('C-RACE',17,'pending',1,0)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for i := 0; i < 2; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := PaymentInput{PlantID: 17, OrderNo: fmt.Sprintf("P-RACE-%d", i), IdempotencyKey: fmt.Sprintf("I-RACE-%d", i), ContractNo: "C-RACE", PayeeName: "建设单位", PayeeAccount: "账号", Amount: 6000, Maker: "甲", Approver: "乙"}
			body, _ := json.Marshal(in)
			req := httptest.NewRequest(http.MethodPost, "/treasury/payments", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			statuses <- w.Code
		}()
	}
	wg.Wait()
	close(statuses)
	var success, rejected int
	for code := range statuses {
		if code == 201 {
			success++
		} else if code == 409 {
			rejected++
		} else {
			t.Fatalf("并发支付状态异常：%d", code)
		}
	}
	var total float64
	var count int64
	if err := db.Model(&PaymentOrder{}).Select("COALESCE(SUM(amount),0)").Scan(&total).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&PaymentOrder{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if success != 1 || rejected != 1 || count != 1 || total > 10000 {
		t.Fatalf("超预算支付：成功=%d 拒绝=%d 笔数=%d 金额=%v", success, rejected, count, total)
	}
}
func TestHTTPChemGates(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	lot := ChemLot{PlantID: 17, LotNo: "LOT", CASNo: "7681-52-9", SDSFile: "说明书.pdf", SDSExpiresAt: time.Now().Add(time.Hour), OneBookIssued: true, OneLabelIssued: true, Quantity: 50, ZoneCode: "A"}
	if err := db.Create(&lot).Error; err != nil {
		t.Fatal(err)
	}
	txn := ChemTxn{PlantID: 17, LotNo: "LOT", TxnType: "inbound", Quantity: 5, ZoneCode: "A", OperatorOne: "甲", OperatorTwo: "乙"}
	db.Model(&lot).Update("sds_expires_at", time.Now().Add(-time.Hour))
	request(t, r, "POST", "/chem/transactions", txn, 409, "SDS")
	db.Model(&lot).Update("sds_expires_at", time.Now().Add(time.Hour))
	peer := ChemLot{PlantID: 17, LotNo: "PEER", CASNo: "酸", ZoneCode: "A", Quantity: 10}
	db.Create(&peer)
	request(t, r, "POST", "/chem/transactions", txn, 409, "禁忌物")
	rule := ChemCompatibility{PlantID: 17, ZoneCode: "A", CASNoA: lot.CASNo, CASNoB: peer.CASNo, Compatible: false}
	db.Create(&rule)
	request(t, r, "POST", "/chem/transactions", txn, 409, "禁忌物")
	db.Model(&rule).Update("compatible", true)
	request(t, r, "POST", "/chem/transactions", txn, 201, "")
	db.Model(&lot).Updates(map[string]any{"hazard_level": "toxic", "police_filing_no": ""})
	txn.TxnType = "outbound"
	request(t, r, "POST", "/chem/transactions", txn, 409, "公安备案")
	db.Model(&lot).Update("police_filing_no", "备字001")
	txn.OperatorTwo = "甲"
	request(t, r, "POST", "/chem/transactions", txn, 409, "双人双签")
	txn.OperatorTwo = ""
	request(t, r, "POST", "/chem/transactions", txn, 409, "双人双签")
	txn.OperatorTwo = "乙"
	txn.Quantity = 100
	request(t, r, "POST", "/chem/transactions", txn, 409, "库存不足")
	txn.Quantity = 5
	request(t, r, "POST", "/chem/transactions", txn, 201, "")
	db.First(&lot, lot.ID)
	if lot.Quantity != 50 {
		t.Fatalf("库存错误%v", lot.Quantity)
	}
	txn.PlantID = 28
	request(t, r, "POST", "/chem/transactions", txn, 403, "权限不足")
}
func TestHTTPComplianceGates(t *testing.T) {
	db := testDB(t)
	r := testRouter(db)
	matrix := XCMatrix{PlantID: 17, Status: "testing"}
	db.Create(&matrix)
	path := fmt.Sprintf("/compliance/matrix/%d", matrix.ID)
	request(t, r, "PUT", path, XCMatrix{Status: "passed", ReportFile: "报告.pdf"}, 409, "签章")
	request(t, r, "PUT", path, XCMatrix{Status: "passed", ReportSigned: true}, 409, "签章")
	request(t, r, "PUT", path, XCMatrix{Status: "passed", ReportFile: "报告.pdf", ReportSigned: true}, 200, "")
	check := ComplianceCheck{PlantID: 17, BlockRelease: true, Status: "open"}
	db.Create(&check)
	db.Create(&ComplianceCheck{PlantID: 28, BlockRelease: true, Status: "open"})
	db.Create(&ComplianceCheck{PlantID: 17, BlockRelease: true, Status: "closed"})
	request(t, r, "GET", "/compliance/summary", nil, 200, "\"blockers\":1")
	request(t, r, "PUT", fmt.Sprintf("/compliance/checks/%d", check.ID), ComplianceCheck{Status: "closed", Owner: "安全员", Evidence: "整改证据", Remediation: "已修复"}, 200, "")
	request(t, r, "GET", "/compliance/summary", nil, 200, "\"blockers\":0")
}

func TestDemoDoesNotMigrateWithoutPlants(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	tables, err := db.Migrator().GetTables()
	if err != nil || len(tables) != 0 {
		t.Fatalf("无厂站不得建表：%v %v", tables, err)
	}
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	tables, err = db.Migrator().GetTables()
	if err != nil || len(tables) != 1 {
		t.Fatalf("空厂站不得建领域表：%v %v", tables, err)
	}
}
