package aigovern

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"swplatform/internal/httputil"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	s, _ := db.DB()
	s.SetMaxOpenConns(1)
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func seedModel(t *testing.T, db *gorm.DB, status string) (AiModelRegistry, ModelEvalReport) {
	t.Helper()
	m := AiModelRegistry{PlantID: 1, ModelCode: "SW-AI-1", ModelName: "曝气优化", Scenario: "精准曝气", VersionNo: "2.0", FilingNo: "水智备20260001", Status: status}
	if e := db.Create(&m).Error; e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	ev := ModelEvalReport{PlantID: 1, ModelID: m.ID, EvalNo: "回测20260001", MapePct: 5, RecallPct: 90, RedTeamPassed: true, Passed: true, Evaluator: "评测人", EvaluatorUserID: 30, EvaluatedAt: &now}
	if e := db.Create(&ev).Error; e != nil {
		t.Fatal(e)
	}
	return m, ev
}
func TestEvalGateAndIdentitySeparation(t *testing.T) {
	if evalPassed(0, 85, true) != true || evalPassed(10, 100, true) != true || evalPassed(10.01, 99, true) || evalPassed(2, 84.99, true) || evalPassed(2, 90, false) || evalPassed(math.NaN(), 90, true) {
		t.Fatal("evaluation boundary calculation mismatch")
	}
	db := testDB(t)
	m, _ := seedModel(t, db, "研发中")
	r := RolloutDecision{PlantID: 1, ModelID: m.ID, DecisionNo: "发布20260001", TrafficPct: 10, Applicant: "算法申请人", ApplicantUserID: 11, Status: "待审批"}
	if err := db.Create(&r).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		var rr RolloutDecision
		var mm AiModelRegistry
		if x := lock(tx).First(&rr, r.ID).Error; x != nil {
			return x
		}
		if x := lock(tx).First(&mm, m.ID).Error; x != nil {
			return x
		}
		return approveRollout(tx, &rr, &mm, "评测人", 30, time.Now())
	}); err == nil {
		t.Fatal("evaluation author approved own report")
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		var rr RolloutDecision
		var mm AiModelRegistry
		_ = lock(tx).First(&rr, r.ID).Error
		_ = lock(tx).First(&mm, m.ID).Error
		return approveRollout(tx, &rr, &mm, "独立审批人", 11, time.Now())
	}); err == nil {
		t.Fatal("applicant identity approved rollout")
	}
}
func TestRolloutGateConcurrencyAndCircuitRollback(t *testing.T) {
	db := testDB(t)
	m, _ := seedModel(t, db, "待评测")
	r := RolloutDecision{PlantID: 1, ModelID: m.ID, DecisionNo: "发布20260002", TrafficPct: 21, Applicant: "申请人", ApplicantUserID: 11, Status: "待审批"}
	db.Create(&r)
	if err := db.Transaction(func(tx *gorm.DB) error {
		var rr RolloutDecision
		var mm AiModelRegistry
		_ = lock(tx).First(&rr, r.ID).Error
		_ = lock(tx).First(&mm, m.ID).Error
		return approveRollout(tx, &rr, &mm, "独立审批人", 22, time.Now())
	}); err == nil {
		t.Fatal("ungray model allowed >20 percent")
	}
	if err := db.Model(&AiModelRegistry{}).Where("id = ?", m.ID).Update("status", "已灰度").Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := db.Transaction(func(tx *gorm.DB) error {
				var rr RolloutDecision
				var mm AiModelRegistry
				if x := lock(tx).First(&rr, r.ID).Error; x != nil {
					return x
				}
				if x := lock(tx).First(&mm, m.ID).Error; x != nil {
					return x
				}
				return approveRollout(tx, &rr, &mm, "独立审批人", 22, time.Now())
			})
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("expected exactly one approval, got %d", success)
	}
	var active int64
	db.Model(&RolloutDecision{}).Where("model_id = ? AND status = ?", m.ID, "已生效").Count(&active)
	if active != 1 {
		t.Fatal("rollout was not activated")
	}
	ev := CircuitBreakEvent{PlantID: 1, ModelID: m.ID, EventNo: "熔断20260001", DriftMetric: .7, Reason: "漂移超阈值", Status: "已恢复"}
	if err := db.Transaction(func(tx *gorm.DB) error {
		var mm AiModelRegistry
		if x := lock(tx).First(&mm, m.ID).Error; x != nil {
			return x
		}
		return tripCircuit(tx, &mm, &ev)
	}); err != nil {
		t.Fatal(err)
	}
	var rr RolloutDecision
	var mm AiModelRegistry
	db.First(&rr, r.ID)
	db.First(&mm, m.ID)
	if rr.Status != "已回滚" || mm.Status != "已熔断" {
		t.Fatalf("atomic breaker rollback failed: %s %s", rr.Status, mm.Status)
	}
}
func TestPlantScopeAndDemoIdempotence(t *testing.T) {
	db := testDB(t)
	if len(scopePlantIDs(db, nil)) != 0 {
		t.Fatal("nil scope must fail closed")
	}
	p1 := model.Plant{OrgID: 1, Name: "一厂"}
	p2 := model.Plant{OrgID: 2, Name: "二厂"}
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&p1).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&p2).Error; e != nil {
		t.Fatal(e)
	}
	if len(scopePlantIDs(db, &middleware.Scope{})) != 0 {
		t.Fatal("empty plant scope must fail closed")
	}
	if !httputil.ContainsPlant([]uint{p1.ID}, p1.ID) || httputil.ContainsPlant([]uint{p1.ID}, p2.ID) {
		t.Fatal("plant boundary check failed")
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	db.Model(&AiModelRegistry{}).Count(&n)
	if n != 2 {
		t.Fatalf("expected two idempotent model records, got %d", n)
	}
}

func TestPlantScopeRejectsCrossPlantAndEmptyScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	post := func(scope *middleware.Scope, plant uint) int {
		body := fmt.Sprintf("{\"plantId\":%d,\"modelCode\":\"SWA-01\",\"modelName\":\"曝气模型\",\"scenario\":\"精准曝气\",\"versionNo\":\"1.0\",\"filingNo\":\"水智备01\"}", plant)
		req := httptest.NewRequest(http.MethodPost, "/models", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r := gin.New()
		r.POST("/models", func(c *gin.Context) { c.Set("sw.scope", scope); c.Next() }, (&Handler{DB: db}).createModel)
		r.ServeHTTP(w, req)
		return w.Code
	}
	if got := post(&middleware.Scope{PlantIDs: []uint{1}}, 2); got != http.StatusForbidden {
		t.Fatalf("cross-plant write got %d", got)
	}
	if got := post(&middleware.Scope{PlantIDs: []uint{}}, 1); got != http.StatusForbidden {
		t.Fatalf("empty-scope write got %d", got)
	}
}
