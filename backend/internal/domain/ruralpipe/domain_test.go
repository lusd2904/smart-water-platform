package ruralpipe

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:ruralpipe_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestFreezeWarningAndDifferentReviewerClears(t *testing.T) {
	db := testDB(t)
	seg := RuralPipeSegment{PlantID: 1, SegmentCode: "A-1", FreezeRisk: "中", Status: "正常"}
	if e := createSegment(db, &seg); e != nil {
		t.Fatal(e)
	}
	for i, tc := range []struct {
		depth      float64
		insulation bool
	}{{.4, true}, {.8, false}} {
		row := FreezeCheck{PlantID: 1, SegmentID: seg.ID, CheckNo: string(rune('a' + i)), MeasuredDepthM: tc.depth, InsulationIntact: tc.insulation, Inspector: "排查甲", InspectorUserID: 10}
		if e := createFreezeCheck(db, &row); e != nil {
			t.Fatal(e)
		}
		if row.Passed || row.Status != "待复核" {
			t.Fatalf("不合格排查状态错误：%+v", row)
		}
		var got RuralPipeSegment
		db.First(&got, seg.ID)
		if got.Status != "防冻预警" {
			t.Fatal(got.Status)
		}
		if e := reviewFreeze(db, row.ID, []uint{1}, "排查甲", 99, "补做保温层"); e == nil {
			t.Fatal("同名复核应拒绝")
		}
		if e := reviewFreeze(db, row.ID, []uint{1}, "复核乙", 20, "补做保温层并复测"); e != nil {
			t.Fatal(e)
		}
		db.First(&got, seg.ID)
		if got.Status != "正常" {
			t.Fatal(got.Status)
		}
	}
}
func TestHTTPOverridesForgedFutureCheckTime(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	_ = db.AutoMigrate(&model.User{})
	u := model.User{Base: model.Base{ID: 321}, Username: "inspector321", Name: "排查员"}
	db.Create(&u)
	seg := RuralPipeSegment{PlantID: 1, SegmentCode: "FUTURE", Status: "正常"}
	db.Create(&seg)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 321, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t74-rural-pipe"), db)
	future := time.Now().Add(24 * time.Hour)
	body, _ := json.Marshal(gin.H{"plantId": 1, "segmentId": seg.ID, "checkNo": "FUTURE-1", "measuredDepthM": .7, "insulationIntact": true, "checkedAt": future})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/biz/t74-rural-pipe/checks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("HTTP %d %s", rec.Code, rec.Body.String())
	}
	var got FreezeCheck
	db.Where("check_no = ?", "FUTURE-1").First(&got)
	if got.CheckedAt == nil || got.CheckedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("checkedAt 未由服务端覆盖：%v", got.CheckedAt)
	}
	future = time.Now().Add(2 * time.Hour)
	if e := createFreezeCheck(db, &FreezeCheck{PlantID: 1, SegmentID: seg.ID, CheckNo: "FUTURE-2", MeasuredDepthM: .7, InsulationIntact: true, CheckedAt: &future}); e == nil {
		t.Fatal("引擎应拒绝未来时间")
	}
}
func TestBurstRepairLocksSegmentAndRequiresPressureAndOtherReviewer(t *testing.T) {
	db := testDB(t)
	seg := RuralPipeSegment{PlantID: 1, SegmentCode: "BURST", Status: "正常"}
	db.Create(&seg)
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := createBurstRepair(db, &BurstRepair{PlantID: 1, SegmentID: seg.ID, RepairNo: string(rune('x' + i)), FaultDesc: "冻裂", Operator: "操作甲", OperatorUserID: 10})
			if e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("并发创建成功数=%d", ok)
	}
	var row BurstRepair
	db.First(&row)
	if e := restoreBurstRepair(db, row.ID, []uint{1}, "复核乙", 20, .5); e == nil {
		t.Fatal("低压试压应拒绝")
	}
	if e := restoreBurstRepair(db, row.ID, []uint{1}, "操作甲", 99, .7); e == nil {
		t.Fatal("同名复核应拒绝")
	}
	if e := restoreBurstRepair(db, row.ID, []uint{1}, "复核乙", 20, .7); e != nil {
		t.Fatal(e)
	}
	var got RuralPipeSegment
	db.First(&got, seg.ID)
	if got.Status != "正常" {
		t.Fatal(got.Status)
	}
}
func TestDroughtPlanDoubleSignLifecycle(t *testing.T) {
	db := testDB(t)
	p := DroughtPlan{PlantID: 1, PlanNo: "D-1", VillageName: "青禾村", SupplySource: "联络管", PlannedM3: 100, Applicant: "申请甲", ApplicantUserID: 1}
	if e := createDroughtPlan(db, &p); e != nil {
		t.Fatal(e)
	}
	if e := approveDrought(db, p.ID, []uint{1}, "申请甲", 2); e == nil {
		t.Fatal("同名审批应拒绝")
	}
	if e := approveDrought(db, p.ID, []uint{1}, "审批乙", 2); e != nil {
		t.Fatal(e)
	}
	if e := closeDrought(db, p.ID, []uint{1}, "审批乙", 2, 80); e == nil {
		t.Fatal("核销人与审批人相同应拒绝")
	}
	if e := closeDrought(db, p.ID, []uint{1}, "核销丙", 3, 80); e != nil {
		t.Fatal(e)
	}
	var got DroughtPlan
	db.First(&got, p.ID)
	if got.Status != "已结案" || got.ActualM3 != 80 {
		t.Fatalf("结案数据错误：%+v", got)
	}
}
func TestPlantScopeRejectsCrossPlantAndNilScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	for _, tc := range []struct {
		name  string
		plant string
		scope *mw.Scope
	}{{"cross", "2", &mw.Scope{Role: "operator", PlantIDs: []uint{1}}}, {"nil", "", nil}, {"nil ids", "", &mw.Scope{Role: "operator", PlantIDs: nil}}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/segments?plantId="+tc.plant, nil)
			if tc.scope != nil {
				c.Set("sw.scope", tc.scope)
			}
			_, e := (&Handler{DB: db}).query(c, &RuralPipeSegment{})
			var re requestError
			if !errors.As(e, &re) || re.code != 403 {
				t.Fatalf("expected 403, got %v", e)
			}
		})
	}
}
func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "村镇水厂一", ShortName: "一"})
	db.Create(&model.Plant{OrgID: 2, Name: "村镇水厂二", ShortName: "二"})
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	for _, m := range []any{&RuralPipeSegment{}, &FreezeCheck{}, &BurstRepair{}, &DroughtPlan{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != 2 {
			t.Fatalf("%T count=%d", m, n)
		}
	}
}
