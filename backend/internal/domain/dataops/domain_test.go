package dataops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
)

func testDB(t *testing.T) (*gorm.DB, uint) {
	t.Helper()
	db := testutil.OpenMemorySQLite(t)
	if e := EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	p := model.Plant{Name: "测试水厂"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	return db, p.ID
}

func TestFailingRunTripsPipelineAndCreatesIncident(t *testing.T) {
	db, pid := testDB(t)
	p := DataPipelineSla{PlantID: pid, PipelineCode: "ODS-A", PipelineName: "日采集", Layer: "ODS", SlaMinutes: 30, MinScore: 90, Status: "运行正常"}
	if e := createPipeline(db, &p); e != nil {
		t.Fatal(e)
	}
	r := QualityCheckRun{PlantID: pid, PipelineID: p.ID, RunNo: "R-1", NullRatePct: 8, OnTimePct: 99}
	if e := db.Transaction(func(tx *gorm.DB) error { return createRun(tx, &r) }); e != nil {
		t.Fatal(e)
	}
	var got DataPipelineSla
	var incidents []QualityIncident
	db.First(&got, p.ID)
	db.Find(&incidents)
	if got.Status != "质量熔断" || len(incidents) != 1 || incidents[0].RootCause != "空值超标" || incidents[0].Status != "待整改" {
		t.Fatalf("pipeline=%+v incidents=%+v", got, incidents)
	}
	if r.Score != 83 || r.Passed {
		t.Fatalf("server score incorrect: %+v", r)
	}
}

func TestRunRejectsNonFiniteMetrics(t *testing.T) {
	db, pid := testDB(t)
	p := DataPipelineSla{PlantID: pid, PipelineCode: "ODS-A", PipelineName: "日采集", Layer: "ODS", SlaMinutes: 30}
	if e := createPipeline(db, &p); e != nil {
		t.Fatal(e)
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), -1, 101} {
		r := QualityCheckRun{PlantID: pid, PipelineID: p.ID, RunNo: "bad", NullRatePct: v}
		if e := db.Transaction(func(tx *gorm.DB) error { return createRun(tx, &r) }); e == nil {
			t.Fatalf("accepted invalid metric %v", v)
		}
	}
}

func TestConcurrentRunsSerializeAndNoDuplicateIncidentForPassedRuns(t *testing.T) {
	db, pid := testDB(t)
	p := DataPipelineSla{PlantID: pid, PipelineCode: "DWD-A", PipelineName: "明细加工", Layer: "DWD", SlaMinutes: 20}
	if e := createPipeline(db, &p); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			writeMu.Lock()
			defer writeMu.Unlock()
			r := QualityCheckRun{PlantID: pid, PipelineID: p.ID, RunNo: fmt.Sprintf("R-%d", i), OnTimePct: 100}
			errs <- db.Transaction(func(tx *gorm.DB) error { return createRun(tx, &r) })
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var n int64
	if e := db.Model(&QualityCheckRun{}).Count(&n).Error; e != nil || n != 8 {
		t.Fatalf("runs=%d err=%v", n, e)
	}
	if e := db.Model(&QualityIncident{}).Count(&n).Error; e != nil || n != 0 {
		t.Fatalf("incidents=%d err=%v", n, e)
	}
}

func TestReleaseRequiresClosedIncidentsAndFreshPassingRunAndDistinctActor(t *testing.T) {
	db, pid := testDB(t)
	p := DataPipelineSla{PlantID: pid, PipelineCode: "ADS-A", PipelineName: "月报", Layer: "ADS", SlaMinutes: 30, MinScore: 90, Status: "质量熔断"}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	failedAt := time.Now().Add(-time.Hour)
	bad := QualityCheckRun{PlantID: pid, PipelineID: p.ID, RunNo: "R-F", Passed: false, ExecutedAt: &failedAt}
	if e := db.Create(&bad).Error; e != nil {
		t.Fatal(e)
	}
	inc := QualityIncident{PlantID: pid, PipelineID: p.ID, RunID: bad.ID, IncidentNo: "I-1", OwnerName: "甲", OwnerUserID: 11, Status: "待整改"}
	if e := db.Create(&inc).Error; e != nil {
		t.Fatal(e)
	}
	rel := PipelineRelease{PlantID: pid, PipelineID: p.ID, ReleaseNo: "L-1", Reason: "恢复调度", Applicant: "申请人", ApplicantUserID: 21, Status: "待审批"}
	if e := db.Create(&rel).Error; e != nil {
		t.Fatal(e)
	}
	actor := httputil.Actor{UserID: 22, Name: "审批人"}
	if e := db.Transaction(func(tx *gorm.DB) error { return approveRelease(tx, rel.ID, []uint{pid}, actor) }); e == nil {
		t.Fatal("must reject open incident")
	}
	inc.Status = "已闭环"
	db.Save(&inc)
	if e := db.Transaction(func(tx *gorm.DB) error { return approveRelease(tx, rel.ID, []uint{pid}, actor) }); e == nil {
		t.Fatal("must reject absent fresh passing run")
	}
	same := httputil.Actor{UserID: 21, Name: "伪造不同姓名"}
	if e := db.Transaction(func(tx *gorm.DB) error { return approveRelease(tx, rel.ID, []uint{pid}, same) }); e == nil {
		t.Fatal("must reject same applicant ID despite forged name")
	}
	passAt := failedAt.Add(time.Second)
	good := QualityCheckRun{PlantID: pid, PipelineID: p.ID, RunNo: "R-G", Passed: true, ExecutedAt: &passAt}
	if e := db.Create(&good).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Transaction(func(tx *gorm.DB) error { return approveRelease(tx, rel.ID, []uint{pid}, actor) }); e != nil {
		t.Fatal(e)
	}
	db.First(&p, p.ID)
	db.First(&rel, rel.ID)
	if p.Status != "运行正常" || rel.Status != "已解封" {
		t.Fatalf("pipeline=%s release=%s", p.Status, rel.Status)
	}
}

func TestScopeFailsClosedAndDemoIsIdempotent(t *testing.T) {
	db, pid := testDB(t)
	if ids := scopePlantIDs(db, "operator", nil); ids != nil {
		t.Fatalf("non-admin nil must stay empty scope, got %#v", ids)
	}
	if ids := scopePlantIDs(db, "admin", nil); len(ids) != 1 || ids[0] != pid {
		t.Fatalf("admin plants=%v", ids)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&DataPipelineSla{}, &QualityCheckRun{}, &QualityIncident{}, &PipelineRelease{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil || n == 0 {
			t.Fatalf("demo data absent for %T (%d, %v)", m, n, e)
		}
	}
}

func TestCreatePipelineRejectsCrossPlantAndEmptyScope(t *testing.T) {
	db, allowedPlant := testDB(t)
	other := model.Plant{OrgID: 9876, Name: "另一水厂"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name string
		ids  []uint
	}{{name: "cross plant", ids: []uint{allowedPlant}}, {name: "empty scope", ids: nil}} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			h := &Handler{DB: db}
			r.POST("/pipelines", func(c *gin.Context) {
				c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: tc.ids})
				h.createPipeline(c)
			})
			body, _ := json.Marshal(DataPipelineSla{PlantID: other.ID, PipelineCode: "ODS-X", PipelineName: "跨厂站", Layer: "ODS", SlaMinutes: 30})
			req := httptest.NewRequest(http.MethodPost, "/pipelines", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("want 403, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}
