package watertariff

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:watertariff_%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func audit(db *gorm.DB, plant uint, status string) CostAudit {
	v := CostAudit{PlantID: plant, AuditNo: fmt.Sprintf("监审-%d", plant), PeriodYear: 2026, PermittedCostWan: 100, EffectiveAssetWan: 200, ReturnRatePct: 5, Preparer: "编制人", Status: status}
	if status == "" {
		if err := CreateCostAudit(db, &v); err != nil {
			panic(err)
		}
	} else {
		v.PermittedRevWan = 110
		_ = db.Create(&v).Error
	}
	return v
}
func TestCostAuditFormulaAndRateGate(t *testing.T) {
	db := testDB(t)
	v := CostAudit{PlantID: 1, AuditNo: "监审-001", PeriodYear: 2026, PermittedCostWan: 100.111, EffectiveAssetWan: 200, ReturnRatePct: 5, Preparer: "编制人", Reviewer: "伪造", Status: "已审定"}
	if err := CreateCostAudit(db, &v); err != nil {
		t.Fatal(err)
	}
	if v.ID == 0 || v.PermittedRevWan != 110.11 || v.Status != "待审定" || v.Reviewer != "" || v.ReviewedAt != nil {
		t.Fatalf("server values not enforced: %+v", v)
	}
	bad := CostAudit{PlantID: 1, AuditNo: "监审-002", PeriodYear: 2026, PermittedCostWan: 1, ReturnRatePct: 8.01, Preparer: "编制人"}
	if !errors.Is(CreateCostAudit(db, &bad), ErrDenied) {
		t.Fatal("rate above 8 must be denied")
	}
}
func TestReviewAndPlanHearingGates(t *testing.T) {
	db := testDB(t)
	a := audit(db, 1, "")
	if err := ReviewCostAudit(db, a.ID, []uint{1}, "编制人"); !errors.Is(err, ErrDenied) {
		t.Fatal("same-person review must fail")
	}
	if err := ReviewCostAudit(db, a.ID, []uint{1}, "审定人"); err != nil {
		t.Fatal(err)
	}
	p := TariffPlan{PlantID: 1, AuditID: a.ID, PlanNo: "调价-001", CustomerClass: "居民生活", CurrentPriceYuan: 2.8, ProposedPriceYuan: 3.1, Applicant: "申请人", Approver: "冒名", Status: "已批准"}
	if err := CreateTariffPlan(db, &p); err != nil {
		t.Fatal(err)
	}
	if p.Status != "草稿" || p.Approver != "" || p.ID == 0 {
		t.Fatalf("plan state not enforced: %+v", p)
	}
	if err := ApproveTariffPlan(db, p.ID, []uint{1}, "申请人"); !errors.Is(err, ErrDenied) {
		t.Fatal("same-person approval must fail")
	}
	if err := ApproveTariffPlan(db, p.ID, []uint{1}, "审批人"); !errors.Is(err, ErrDenied) {
		t.Fatal("price increase without hearing must fail")
	}
	hr := HearingRecord{PlantID: 1, PlanID: p.ID, HearingNo: "听证-001", Venue: "会议室", AttendeeCount: 2, Summary: "听取意见"}
	if err := CreateHearingRecord(db, &hr); err != nil {
		t.Fatal(err)
	}
	if err := ApproveTariffPlan(db, p.ID, []uint{1}, "审批人"); err != nil {
		t.Fatal(err)
	}
	other := audit(db, 2, "")
	p2 := TariffPlan{PlantID: 2, AuditID: other.ID, PlanNo: "调价-002", CustomerClass: "居民生活", CurrentPriceYuan: 2, ProposedPriceYuan: 3, Applicant: "甲"}
	if err := CreateTariffPlan(db, &p2); err != nil {
		t.Fatal(err)
	}
	if err := ApproveTariffPlan(db, p2.ID, []uint{2}, "乙"); !errors.Is(err, ErrDenied) {
		t.Fatal("unreviewed audit must block approval")
	}
}
func TestConcurrentTransitionsAreSingleUse(t *testing.T) {
	db := testDB(t)
	a := audit(db, 1, "")
	pAudit := audit(db, 2, "已审定")
	plan := TariffPlan{PlantID: 2, AuditID: pAudit.ID, PlanNo: "调价", CustomerClass: "非居民", CurrentPriceYuan: 2, ProposedPriceYuan: 2.5, Applicant: "甲"}
	if err := CreateTariffPlan(db, &plan); err != nil {
		t.Fatal(err)
	}
	if err := CreateHearingRecord(db, &HearingRecord{PlantID: 2, PlanID: plan.ID, HearingNo: "听证", Venue: "会场", AttendeeCount: 1, Summary: "记录"}); err != nil {
		t.Fatal(err)
	}
	claim := SubsidyClaim{PlantID: 1, ClaimNo: "补贴", PolicyBasis: "政策依据", AmountWan: 1, Applicant: "申领人"}
	if err := CreateSubsidyClaim(db, &claim); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		fn   func() error
	}{{"review", func() error { return ReviewCostAudit(db, a.ID, []uint{1}, "审定人") }}, {"approve", func() error { return ApproveTariffPlan(db, plan.ID, []uint{2}, "审批人") }}, {"disburse", func() error { return DisburseSubsidy(db, claim.ID, []uint{1}, "拨付人") }}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var wg sync.WaitGroup
			var mu sync.Mutex
			success := 0
			for i := 0; i < 12; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if tt.fn() == nil {
						mu.Lock()
						success++
						mu.Unlock()
					}
				}()
			}
			wg.Wait()
			if success != 1 {
				t.Fatalf("successful transitions=%d, want 1", success)
			}
		})
	}
}
func TestScopeNilAndCrossPlantFailClosed(t *testing.T) {
	db := testDB(t)
	_ = audit(db, 1, "")
	_ = audit(db, 2, "")
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1)").Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	makeContext := func(role string, ids []uint) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Set("sw.scope", &middleware.Scope{Role: role, PlantIDs: ids})
		return c
	}
	h := &Handler{DB: db}
	for _, tc := range []struct {
		role string
		ids  []uint
		want int64
	}{{"operator", nil, 0}, {"admin", nil, 1}, {"operator", []uint{1}, 1}} {
		c := makeContext(tc.role, tc.ids)
		q, _, code := h.scoped(c, &CostAudit{})
		if code != 0 {
			t.Fatal(code)
		}
		var n int64
		if err := q.Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != tc.want {
			t.Fatalf("role %s ids %v count=%d want %d", tc.role, tc.ids, n, tc.want)
		}
	}
	c := makeContext("operator", []uint{1})
	c.Request = httptest.NewRequest("GET", "/?plantId=2", nil)
	if _, _, code := h.scoped(c, &CostAudit{}); code != 403 {
		t.Fatalf("cross plant code=%d", code)
	}
}
func TestPolishDemoDataIdempotentAndEmptyPlants(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, m := range []any{&CostAudit{}, &TariffPlan{}, &HearingRecord{}, &SubsidyClaim{}} {
		if err := db.Model(m).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("%T count=%d", m, n)
		}
	}
}
