package piperehab

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func projectSeed(t *testing.T, db *gorm.DB, status string) (RehabProject, EntryPermit) {
	t.Helper()
	p := RehabProject{PlantID: 1, ProjectNo: "P1", PipeSegmentCode: "S1", DefectLevel: 2, Method: "CIPP紫外光固化", LengthM: 20, Status: status}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	x := EntryPermit{PlantID: 1, ProjectID: p.ID, PermitNo: "E1", Applicant: "申请人", Status: "待签发"}
	if err := db.Create(&x).Error; err != nil {
		t.Fatal(err)
	}
	return p, x
}
func addGas(t *testing.T, db *gorm.DB, p RehabProject, pass bool, at time.Time) {
	t.Helper()
	g := GasCheck{PlantID: p.PlantID, ProjectID: p.ID, CheckNo: fmt.Sprintf("G%v", at.UnixNano()), O2Pct: 20.9, H2SPpm: 1, CH4LelPct: .1, COPpm: 3, Tester: "检测员", Passed: pass, CheckedAt: at}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
}

func TestGasGateAndLatestCheck(t *testing.T) {
	g := GasCheck{O2Pct: 20.9, H2SPpm: 10, CH4LelPct: .49, COPpm: 24}
	evaluateGas(&g)
	if !g.Passed {
		t.Fatalf("safe values rejected: %s", g.FailReason)
	}
	g.H2SPpm = 11
	evaluateGas(&g)
	if g.Passed || g.FailReason == "" {
		t.Fatal("over-limit gas should fail with a reason")
	}
	db := testDB(t)
	p, x := projectSeed(t, db, "待开工")
	if err := issuePermit(db, &x, &p, "审批人", time.Now()); err == nil {
		t.Fatal("permit issued without gas data")
	}
	addGas(t, db, p, true, time.Now().Add(-time.Minute))
	addGas(t, db, p, false, time.Now())
	if err := issuePermit(db, &x, &p, "审批人", time.Now()); err == nil {
		t.Fatal("permit issued with latest failed gas check")
	}
}

func TestIssueAndCloseGates(t *testing.T) {
	db := testDB(t)
	p, x := projectSeed(t, db, "待开工")
	addGas(t, db, p, true, time.Now())
	if err := issuePermit(db, &x, &p, " 申请人 ", time.Now()); err == nil {
		t.Fatal("same person approved permit")
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return issuePermit(tx, &x, &p, "安全负责人", time.Now()) }); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&p, p.ID).Error; err != nil || p.Status != "施工中" {
		t.Fatalf("project not started: %+v %v", p, err)
	}
	a := RehabAcceptance{PlantID: 1, ProjectID: p.ID, AcceptNo: "A1", Operator: "施工员", Status: "待复核", WaterTightPassed: true, CctvPassed: false}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := closeAcceptance(db, &a, &p, "监理", "复核合格", time.Now()); err == nil {
		t.Fatal("closed without both tests passing")
	}
	a.CctvPassed = true
	if err := db.Save(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := closeAcceptance(db, &a, &p, "施工员", "复核合格", time.Now()); err == nil {
		t.Fatal("same person closed acceptance")
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return closeAcceptance(tx, &a, &p, "监理", "闭水与CCTV复检通过", time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&p, p.ID).Error; err != nil || p.Status != "已验收销号" {
		t.Fatalf("project not closed: %+v %v", p, err)
	}
}

func TestConcurrentDuplicateActions(t *testing.T) {
	db := testDB(t)
	p, x := projectSeed(t, db, "待开工")
	addGas(t, db, p, true, time.Now())
	h := &Handler{DB: db}
	var wg sync.WaitGroup
	var successes int
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.mu.Lock()
			defer h.mu.Unlock()
			err := db.Transaction(func(tx *gorm.DB) error {
				var permit EntryPermit
				var project RehabProject
				if e := lock(tx).First(&permit, x.ID).Error; e != nil {
					return e
				}
				if e := lock(tx).First(&project, p.ID).Error; e != nil {
					return e
				}
				return issuePermit(tx, &permit, &project, "安全负责人", time.Now())
			})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected one permit issue, got %d", successes)
	}
	a := RehabAcceptance{PlantID: 1, ProjectID: p.ID, AcceptNo: "A1", Operator: "施工员", WaterTightPassed: true, CctvPassed: true, Status: "待复核"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	successes = 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.mu.Lock()
			defer h.mu.Unlock()
			err := db.Transaction(func(tx *gorm.DB) error {
				var aa RehabAcceptance
				var pp RehabProject
				if e := lock(tx).First(&aa, a.ID).Error; e != nil {
					return e
				}
				if e := lock(tx).First(&pp, p.ID).Error; e != nil {
					return e
				}
				return closeAcceptance(tx, &aa, &pp, "监理", "合格", time.Now())
			})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected one acceptance close, got %d", successes)
	}
}

func TestPlantScopeAndAdminFallback(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1),(2)").Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{DB: db}
	c, _ := gin.CreateTestContext(nil)
	c.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: []uint{1}})
	if h.allowed(c, 2) == nil {
		t.Fatal("cross-plant access allowed")
	}
	c.Set("sw.scope", &middleware.Scope{Role: "operator", PlantIDs: nil})
	if h.allowed(c, 1) == nil {
		t.Fatal("non-admin nil scope allowed")
	}
	c.Set("sw.scope", &middleware.Scope{Role: "admin", PlantIDs: []uint{}})
	if h.allowed(c, 1) == nil {
		t.Fatal("admin empty scope should fail closed")
	}
	c.Set("sw.scope", &middleware.Scope{Role: " Admin ", PlantIDs: nil})
	if err := h.allowed(c, 1); err != nil {
		t.Fatalf("admin fallback failed: %v", err)
	}
	if err := db.Migrator().DropTable("plants"); err != nil {
		t.Fatal(err)
	}
	if h.allowed(c, 1) == nil {
		t.Fatal("admin fallback passed without plants table")
	}
}

func TestDemoIdempotentAndEmptyPlants(t *testing.T) {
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
	if err := db.Model(&RehabProject{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("demo not idempotent: %d projects", n)
	}
	var invalid int64
	if err := db.Model(&GasCheck{}).Where("checked_at IS NULL").Count(&invalid).Error; err != nil {
		t.Fatal(err)
	}
	if invalid > 0 {
		t.Fatalf("gas records have zero date: %d", invalid)
	}
}

func TestSameUserSpoofedNameBlocked(t *testing.T) {
	db := testDB(t)
	p, x := projectSeed(t, db, "待开工")
	addGas(t, db, p, true, time.Now())
	if err := db.Model(&EntryPermit{}).Where("id = ?", x.ID).Update("applicant_user_id", 101).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&x, x.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := issuePermitByActor(db, &x, &p, "其他姓名", 101, time.Now()); err == nil {
		t.Fatal("same user spoofed name issued permit")
	}
	if err := issuePermitByActor(db, &x, &p, "安全负责人", 102, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&p, p.ID).Error; err != nil {
		t.Fatal(err)
	}
	a := RehabAcceptance{PlantID: 1, ProjectID: p.ID, AcceptNo: "A-SPOOF", WaterTightPassed: true, CctvPassed: true, Operator: "操作员甲", OperatorUserID: 201, Status: "待复核"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := closeAcceptanceByActor(db, &a, &p, "复核员乙", 201, "复核", time.Now()); err == nil {
		t.Fatal("same user spoofed name closed acceptance")
	}
	if err := closeAcceptanceByActor(db, &a, &p, "复核员乙", 202, "复核", time.Now()); err != nil {
		t.Fatal(err)
	}
}
