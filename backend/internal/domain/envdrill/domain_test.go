package envdrill

import (
	"bytes"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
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
	db, e := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestArchiveRequiresClosedDefects(t *testing.T) {
	db := testDB(t)
	d := DrillExercise{PlantID: 1, Organizer: "A", OrganizerUserID: 1, Status: "整改中"}
	db.Create(&d)
	db.Create(&DrillDefect{PlantID: 1, DrillID: d.ID, Status: "待整改"})
	e := archive(db, d.ID, httputil.Actor{UserID: 2}, "B", 80, time.Now())
	if e == nil {
		t.Fatal("expected pending defect rejection")
	}
}
func TestActorSelfApprovalByNameAndID(t *testing.T) {
	if !sameActor("王敏", 11, "wang", 11) || !sameActor(" 王敏 ", 0, "王敏", 0) {
		t.Fatal("same actor was not detected")
	}
}
func TestRevisionExtendsReviewThreeYears(t *testing.T) {
	db := testDB(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p := EnvContingencyPlan{PlantID: 1, Status: "逾期需修订"}
	db.Create(&p)
	r := PlanRevision{PlantID: 1, PlanID: p.ID, Status: "待审批", Drafter: "甲", DrafterUserID: 1}
	db.Create(&r)
	if e := approve(db, r.ID, httputil.Actor{UserID: 2}, "乙", now); e != nil {
		t.Fatal(e)
	}
	var got EnvContingencyPlan
	db.First(&got, p.ID)
	if got.ReviewDueAt == nil || !got.ReviewDueAt.Equal(now.AddDate(3, 0, 0)) || got.Status != "有效备案" {
		t.Fatalf("unexpected plan %#v", got)
	}
}
func TestConcurrentCloseOnlyOneSucceeds(t *testing.T) {
	db := testDB(t)
	d := DrillDefect{PlantID: 1, Status: "待整改", OwnerName: "甲", OwnerUserID: 1}
	db.Create(&d)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if closeDefect(db, d.ID, httputil.Actor{UserID: 2}, "乙", "已完成整改", time.Now()) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("success=%d", success)
	}
}
func TestScopeEmptyAndCrossPlant(t *testing.T) {
	db := testDB(t)
	for _, ids := range [][]uint{nil, {1}} {
		q := httputil.ApplyPlantScope(db.Model(&EnvContingencyPlan{}), "plant_id", ids)
		var n int64
		q.Count(&n)
		if len(ids) == 0 && n != 0 {
			t.Fatal("empty scope must deny")
		}
	}
}
func TestDemoDataIdempotencySchemaGuard(t *testing.T) {
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
}
func TestExpiredPlanCannotStartDrill(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	past := time.Now().Add(-time.Hour)
	db.Create(&EnvContingencyPlan{PlantID: 1, Status: "逾期需修订", ReviewDueAt: &past})
	r := gin.New()
	r.POST("/drills", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); (Handler{db}).createDrill(c) })
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/drills", bytes.NewBufferString("{\"plantId\":1,\"planId\":1,\"drillNo\":\"D1\"}"))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestSelfApprovalByAuthenticatedID(t *testing.T) {
	db := testDB(t)
	p := EnvContingencyPlan{PlantID: 1}
	db.Create(&p)
	r := PlanRevision{PlantID: 1, PlanID: p.ID, Status: "待审批", Drafter: "假姓名", DrafterUserID: 9}
	db.Create(&r)
	if e := approve(db, r.ID, httputil.Actor{UserID: 9}, "冒用名", time.Now()); e == nil {
		t.Fatal("same actor passed")
	}
}
func TestScopeDeniesCrossPlantAndEmpty(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&EnvContingencyPlan{PlantID: 2})
	for _, tc := range []struct {
		name, query string
		ids         []uint
	}{{"cross", "?plantId=2", []uint{1}}, {"empty", "", nil}} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.GET("/plans", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: tc.ids}); (Handler{db}).plans(c) })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/plans"+tc.query, nil))
			if w.Code != 403 {
				t.Fatalf("status %d", w.Code)
			}
		})
	}
}
func TestDemoIdempotentAllTables(t *testing.T) {
	db := testDB(t)
	db.AutoMigrate(&model.Plant{})
	db.Create(&model.Plant{Name: "示范水厂"})
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	for _, m := range []any{&EnvContingencyPlan{}, &DrillExercise{}, &DrillDefect{}, &PlanRevision{}} {
		var n int64
		db.Model(m).Count(&n)
		if n != 1 {
			t.Fatalf("%T count=%d", m, n)
		}
	}
}
