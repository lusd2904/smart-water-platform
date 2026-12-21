package ruralwq

import (
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:ruralwq_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestRaceSingleTruckReceipt(t *testing.T) {
	db := testDB(t)
	db.Create(&EmergencyTruckOrder{PlantID: 1, WorksID: 1, OrderNo: "送水单", Dispatcher: "调度甲", DispatcherUserID: 10, Status: "已派车"})
	var row EmergencyTruckOrder
	db.First(&row)
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if receiveTruck(db, row.ID, []uint{1}, "村干乙", 20) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("签收成功次数=%d，期望 1", ok)
	}
}
func TestApproveRejectsForgedNameAndAnalyst(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	w := RuralWaterWorks{PlantID: 1, WorksCode: "甲", Status: "超标停供"}
	db.Create(&w)
	passed := DisinfectSample{PlantID: 1, WorksID: w.ID, Passed: true, Analyst: "李四", AnalystUserID: 22, SampledAt: &now}
	db.Create(&passed)
	r := WorksRestoreReview{PlantID: 1, WorksID: w.ID, Applicant: "张三", ApplicantUserID: 11, RetestSampleID: passed.ID, Status: "待复核"}
	db.Create(&r)
	if e := approveRestore(db, r.ID, []uint{1}, "张三", 99); e == nil {
		t.Fatal("姓名伪造同名应拦截")
	}
	if e := approveRestore(db, r.ID, []uint{1}, "李四", 99); e == nil {
		t.Fatal("批准人不能是复检分析人")
	}
}
func TestApproveRequiresRetestAfterLatestFailure(t *testing.T) {
	db := testDB(t)
	badAt := time.Now().Add(-time.Hour)
	oldAt := badAt.Add(-time.Hour)
	w := RuralWaterWorks{PlantID: 1, WorksCode: "乙", Status: "应急保障中"}
	db.Create(&w)
	bad := DisinfectSample{PlantID: 1, WorksID: w.ID, Passed: false, SampledAt: &badAt}
	old := DisinfectSample{PlantID: 1, WorksID: w.ID, Passed: true, Analyst: "化验员", AnalystUserID: 3, SampledAt: &oldAt}
	db.Create(&bad)
	db.Create(&old)
	r := WorksRestoreReview{PlantID: 1, WorksID: w.ID, Applicant: "申请人", ApplicantUserID: 2, RetestSampleID: old.ID, Status: "待复核"}
	db.Create(&r)
	if e := approveRestore(db, r.ID, []uint{1}, "批准人", 4); e == nil {
		t.Fatal("早于不合格抽检的复检必须拦截")
	}
	r.RetestSampleID = 0
	db.Model(&r).Update("retest_sample_id", 0)
	if e := approveRestore(db, r.ID, []uint{1}, "批准人", 4); e == nil {
		t.Fatal("没有不合格后合格复检必须拦截")
	}
}
func TestNormalWorksCannotDispatch(t *testing.T) {
	db := testDB(t)
	w := RuralWaterWorks{PlantID: 1, WorksCode: "丙", Status: "正常供水"}
	db.Create(&w)
	e := createTruck(db, &EmergencyTruckOrder{PlantID: 1, WorksID: w.ID, WaterTon: 1})
	var re requestError
	if !errors.As(e, &re) {
		t.Fatalf("应拒绝正常水厂派车，得到 %v", e)
	}
}
func TestPlantScopeCrossPlantAndEmptyRange403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&RuralWaterWorks{PlantID: 2, WorksCode: "跨厂", Status: "正常供水"})
	for _, tc := range []struct {
		name  string
		ids   []uint
		plant string
	}{{"跨厂", []uint{1}, "2"}, {"空范围", nil, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/works?plantId="+tc.plant, nil)
			c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: tc.ids})
			h := &Handler{DB: db}
			q, e := h.query(c, &RuralWaterWorks{})
			if e == nil {
				var rows []RuralWaterWorks
				e = q.Find(&rows).Error
				if e != nil {
					t.Fatal(e)
				}
				if tc.name == "跨厂" {
					t.Fatal("跨厂站查询未返回 403")
				}
				if len(rows) != 0 {
					t.Fatalf("空范围泄露 %d 条", len(rows))
				}
			} else {
				var re requestError
				if !errors.As(e, &re) || re.code != 403 {
					t.Fatalf("期望 403，得到 %v", e)
				}
			}
		})
	}
}
func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "演示厂站一", ShortName: "演示一"})
	db.Create(&model.Plant{OrgID: 2, Name: "演示厂站二", ShortName: "演示二"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&RuralWaterWorks{}, &DisinfectSample{}, &EmergencyTruckOrder{}, &WorksRestoreReview{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n == 0 {
			t.Fatalf("%T 演示数据缺失", m)
		}
	}
	var n int64
	db.Model(&RuralWaterWorks{}).Count(&n)
	if n != 2 {
		t.Fatalf("重复运行后水厂数=%d", n)
	}
}
