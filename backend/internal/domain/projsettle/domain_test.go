package projsettle

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestConcurrentPaymentCannotOverpay(t *testing.T) {
	db := testDB(t)
	p := CapitalProject{PlantID: 1, ProjectCode: "并发项目", ProjectName: "防超付工程", ApprovedBudgetWan: 1000, Status: "已决算归档"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	s := FinalSettlement{PlantID: 1, ProjectID: p.ID, SettleNo: "并发决算", SubmittedWan: 100, AuditedWan: 100, Status: "已审定"}
	if e := db.Create(&s).Error; e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			pay := SettlePayment{PlantID: 1, ProjectID: p.ID, SettlementID: s.ID, IdempotencyKey: string(rune('a' + i)), PayAmountWan: 60, Handler: "经办甲", HandlerUserID: 10, Approver: "审批乙", ApproverUserID: 20}
			results <- CreatePayment(db, &pay, time.Now())
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	success, failed := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else {
			failed++
		}
	}
	if success != 1 || failed != 1 {
		t.Fatalf("并发拨付结果 success=%d failed=%d", success, failed)
	}
	var got CapitalProject
	if e := db.First(&got, p.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.PaidWan != 60 {
		t.Fatalf("累计拨付=%v", got.PaidWan)
	}
}
func TestDuplicateIdempotencyKeyRejected(t *testing.T) {
	db := testDB(t)
	p := CapitalProject{PlantID: 1, ProjectCode: "幂等项目", ProjectName: "工程", ApprovedBudgetWan: 10, Status: "已决算归档"}
	db.Create(&p)
	s := FinalSettlement{PlantID: 1, ProjectID: p.ID, SettleNo: "决算", SubmittedWan: 10, AuditedWan: 10, Status: "已审定"}
	db.Create(&s)
	mk := func() SettlePayment {
		return SettlePayment{PlantID: 1, ProjectID: p.ID, SettlementID: s.ID, IdempotencyKey: "同一幂等键", PayAmountWan: 1, Handler: "甲", HandlerUserID: 1, Approver: "乙", ApproverUserID: 2}
	}
	if e := CreatePayment(db, ptrPay(mk()), time.Now()); e != nil {
		t.Fatal(e)
	}
	if e := CreatePayment(db, ptrPay(mk()), time.Now()); e == nil {
		t.Fatal("重复幂等键未拦截")
	}
}
func ptrPay(v SettlePayment) *SettlePayment { return &v }
func TestChangeOverTenPercentRequiresBoardResolution(t *testing.T) {
	db := testDB(t)
	p := CapitalProject{PlantID: 1, ProjectCode: "红线", ProjectName: "红线项目", ApprovedBudgetWan: 100, Status: "在建"}
	db.Create(&p)
	ch := DesignChangeOrder{PlantID: 1, ProjectID: p.ID, ChangeNo: "变更1", ChangeAmountWan: 10.01, Proposer: "发起甲", ProposerUserID: 1, Status: "待审定"}
	db.Create(&ch)
	if e := ApproveChange(db, ch.ID, "", httputil.Actor{UserID: 2, Name: "审批乙"}, time.Now()); e == nil {
		t.Fatal("超概且无决议号审批通过")
	}
}
func TestSameAuthenticatedUserCannotSelfApproveWithSpoofedName(t *testing.T) {
	db := testDB(t)
	p := CapitalProject{PlantID: 1, ProjectCode: "自审", ProjectName: "项目", ApprovedBudgetWan: 100, Status: "在建"}
	db.Create(&p)
	ch := DesignChangeOrder{PlantID: 1, ProjectID: p.ID, ChangeNo: "变更", ChangeAmountWan: 1, Proposer: "张三", ProposerUserID: 44, Status: "待审定"}
	db.Create(&ch)
	if e := ApproveChange(db, ch.ID, "", httputil.Actor{UserID: 44, Name: "伪造的另一个名字"}, time.Now()); e == nil {
		t.Fatal("同一登录用户伪造姓名自审通过")
	}
}
func request(t *testing.T, h Handler, scope *mw.Scope, method, path string, body any) int {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api", func(c *gin.Context) { c.Set("sw.scope", scope); c.Next() })
	h.Register(g)
	var b bytes.Buffer
	if body != nil {
		if e := json.NewEncoder(&b).Encode(body); e != nil {
			t.Fatal(e)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, &b)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w.Code
}
func TestCrossPlantAndEmptyScopeForbidden(t *testing.T) {
	db := testDB(t)
	h := Handler{DB: db}
	body := map[string]any{"plantId": 2, "projectCode": "跨厂站", "projectName": "工程", "approvedBudgetWan": 20}
	if got := request(t, h, &mw.Scope{Role: "operator", PlantIDs: []uint{1}}, "POST", "/api/projects", body); got != 403 {
		t.Fatalf("cross plant status=%d", got)
	}
	body["plantId"] = 1
	if got := request(t, h, &mw.Scope{Role: "operator", PlantIDs: []uint{}}, "POST", "/api/projects", body); got != 403 {
		t.Fatalf("empty scope status=%d", got)
	}
}
func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec("INSERT INTO plants(id) VALUES (71),(72)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&CapitalProject{}, &DesignChangeOrder{}, &FinalSettlement{}, &SettlePayment{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != 2 {
			t.Fatalf("%T count=%d", m, n)
		}
	}
	var s FinalSettlement
	if e := db.First(&s).Error; e != nil {
		t.Fatal(e)
	}
	if s.ApprovedAt == nil || s.ApprovedAt.IsZero() {
		t.Fatal("演示时间字段为空")
	}
}
