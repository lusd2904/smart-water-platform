package contractlaw

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:cl_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func mkDraft(t *testing.T, db *gorm.DB, status string) ContractDraft {
	t.Helper()
	d := ContractDraft{PlantID: 1, ContractNo: "HT", ContractName: "运维合同", Category: "运维托管", Counterparty: "供方", AmountWan: 100, Drafter: "起草人", DrafterUserID: 1, Status: status}
	if e := db.Create(&d).Error; e != nil {
		t.Fatal(e)
	}
	return d
}
func TestRedlineReviewPreventsSeal(t *testing.T) {
	db := testDB(t)
	d := mkDraft(t, db, "法务待审")
	if e := CreateReview(db, &LegalReviewRecord{PlantID: 1, ContractID: d.ID, RiskLevel: "红线否决"}, Actor{UserID: 2, Name: "法务"}); e != nil {
		t.Fatal(e)
	}
	var got ContractDraft
	db.First(&got, d.ID)
	if got.Status != "红线退回" {
		t.Fatalf("status=%s", got.Status)
	}
	if e := CreateSeal(db, &SealApproval{PlantID: 1, ContractID: d.ID, SealType: "公章"}, Actor{UserID: 3, Name: "经办"}); e == nil {
		t.Fatal("redline contract accepted seal request")
	}
}
func TestBreachFreezeAndRestoreAfterAllClosed(t *testing.T) {
	db := testDB(t)
	d := mkDraft(t, db, "生效履约")
	a := Actor{UserID: 2, Name: "发起人"}
	for i := 0; i < 2; i++ {
		if e := CreateBreach(db, &BreachClaim{PlantID: 1, ContractID: d.ID, BreachDesc: "逾期交付", PenaltyWan: 2}, a); e != nil {
			t.Fatal(e)
		}
	}
	var got ContractDraft
	db.First(&got, d.ID)
	if got.Status != "违约冻结" {
		t.Fatal(got.Status)
	}
	var claims []BreachClaim
	db.Find(&claims)
	if e := CloseBreach(db, claims[0].ID, Actor{UserID: 3, Name: "核验"}); e != nil {
		t.Fatal(e)
	}
	db.First(&got, d.ID)
	if got.Status != "违约冻结" {
		t.Fatal("restored with outstanding claim")
	}
	if e := CloseBreach(db, claims[1].ID, Actor{UserID: 4, Name: "复核"}); e != nil {
		t.Fatal(e)
	}
	db.First(&got, d.ID)
	if got.Status != "生效履约" {
		t.Fatal(got.Status)
	}
}
func TestUserIDPreventsSelfReviewAfterRename(t *testing.T) {
	db := testDB(t)
	d := mkDraft(t, db, "法务待审")
	if e := CreateReview(db, &LegalReviewRecord{PlantID: 1, ContractID: d.ID, RiskLevel: "低风险"}, Actor{UserID: 1, Name: "另一个姓名"}); e == nil {
		t.Fatal("renamed same user reviewed own contract")
	}
}
func TestConcurrentSealApprovalSingleWinner(t *testing.T) {
	db := testDB(t)
	d := mkDraft(t, db, "待用印")
	at := time.Now()
	if e := db.Create(&LegalReviewRecord{PlantID: 1, ContractID: d.ID, ReviewNo: "FL", RiskLevel: "低风险", Approved: true, ReviewedAt: &at}).Error; e != nil {
		t.Fatal(e)
	}
	s := SealApproval{PlantID: 1, ContractID: d.ID, SealType: "公章", Applicant: "申请人", ApplicantUserID: 2, Status: "待用印审批"}
	db.Create(&s)
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for _, id := range []uint{3, 4} {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			if e := ApproveSeal(db, s.ID, Actor{UserID: id, Name: "审批人"}); e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("successful approvals=%d", ok)
	}
}
func TestPlantScopeAndPolishIdempotency(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	p := model.Plant{Name: "清源水务厂"}
	db.Create(&p)
	h := Handler{DB: db}
	c, _ := gin.CreateTestContext(nil)
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{2}})
	if h.allowed(c, p.ID) {
		t.Fatal("cross plant allowed")
	}
	c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{}})
	if h.allowed(c, p.ID) || httputil.ContainsPlant(h.scopePlantIDs(c), p.ID) {
		t.Fatal("empty scope allowed")
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&ContractDraft{}, &LegalReviewRecord{}, &SealApproval{}, &BreachClaim{}} {
		var n int64
		db.Model(m).Count(&n)
		if n != 1 {
			t.Fatalf("%T count=%d", m, n)
		}
	}
}

func TestListRejectsCrossPlantAndEmptyScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	mkDraft(t, db, "法务待审")
	router := gin.New()
	router.Use(func(c *gin.Context) {
		ids := []uint{2}
		if c.GetHeader("test-scope") == "empty" {
			ids = []uint{}
		}
		c.Set("sw.scope", &mw.Scope{PlantIDs: ids})
		c.Next()
	})
	router.GET("/drafts", func(c *gin.Context) { h := Handler{DB: db}; h.list(func() any { return &ContractDraft{} })(c) })
	for _, tc := range []struct {
		name  string
		ids   []uint
		query string
	}{{"cross plant", []uint{2}, "?plantId=1"}, {"empty scope", []uint{}, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/drafts"+tc.query, nil)
			if len(tc.ids) == 0 {
				req.Header.Set("test-scope", "empty")
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
