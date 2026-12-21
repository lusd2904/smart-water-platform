package pipelineops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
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
	raw, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func testRouter(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}); c.Next() })
	Register(r.Group("/api/biz/t64-pipeline-ops"), db)
	return r
}
func request(t *testing.T, r *gin.Engine, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		if e := json.NewEncoder(&b).Encode(body); e != nil {
			t.Fatal(e)
		}
	}
	q := httptest.NewRequest(method, "/api/biz/t64-pipeline-ops/"+path, &b)
	q.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, q)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}
func Test许可试验与GIS移交全流程及厂站范围(t *testing.T) {
	db := testDB(t)
	r := testRouter(db, []uint{7})
	start := time.Now().AddDate(0, 0, -1)
	end := time.Now().AddDate(0, 0, 2)
	code, _ := request(t, r, "POST", "excavations", ExcavationPermit{PlantID: 7, PermitNo: "许可-一", ProjectName: "道路管网改造", RoadSection: "滨河路", PipeBriefed: "完成地下管线交底", Builder: "施工甲", StartDate: start, EndDate: end})
	if code != 200 {
		t.Fatalf("新建许可失败：%d", code)
	}
	var p ExcavationPermit
	if e := db.First(&p).Error; e != nil {
		t.Fatal(e)
	}
	if code, _ = request(t, r, "PUT", fmt.Sprintf("excavations/%d/status", p.ID), map[string]any{"status": "已批准"}); code != 200 {
		t.Fatalf("审批许可失败：%d", code)
	}
	code, _ = request(t, r, "POST", "pressure-tests", PressureTest{PlantID: 7, ExcavationID: p.ID, TestNo: "打压-一", PipeSection: "DN300", DesignPressureMPa: 0.6, TestPressureMPa: 0.9, Drop10MinMPa: 0.05, Passed: false, Tester: "试验员"})
	if code != 200 {
		t.Fatalf("新建打压失败：%d", code)
	}
	var pt PressureTest
	if e := db.Where("test_no = ?", "打压-一").First(&pt).Error; e != nil {
		t.Fatal(e)
	}
	if !pt.Passed {
		t.Fatal("服务端应计算打压通过")
	}
	code, _ = request(t, r, "POST", "watertight-tests", WatertightTest{PlantID: 7, ExcavationID: p.ID, TestNo: "闭水-一", PipeSection: "DN800", AllowedLeakM3: 0.2, MeasuredLeakM3: 0.1, Passed: false, Tester: "试验员"})
	if code != 200 {
		t.Fatalf("新建闭水失败：%d", code)
	}
	var wt WatertightTest
	if e := db.Where("test_no = ?", "闭水-一").First(&wt).Error; e != nil {
		t.Fatal(e)
	}
	if !wt.Passed {
		t.Fatal("服务端应计算闭水通过")
	}
	code, _ = request(t, r, "POST", "gis-intakes", GisIntake{PlantID: 7, TestType: "打压", TestID: pt.ID, SegmentCode: "GIS-001", Builder: "施工甲", Supervisor: " 监理乙 "})
	if code != 200 {
		t.Fatalf("新建移交失败：%d", code)
	}
	var gi GisIntake
	if e := db.First(&gi).Error; e != nil {
		t.Fatal(e)
	}
	if code, _ = request(t, r, "PUT", fmt.Sprintf("gis-intakes/%d/ingest", gi.ID), nil); code != 200 {
		t.Fatalf("合格移交入库失败：%d", code)
	}
	if code, _ = request(t, r, "GET", "gis-intakes?plantId=7", nil); code != 200 {
		t.Fatalf("指定厂站查询失败：%d", code)
	}
	if code, _ = request(t, r, "GET", "gis-intakes?plantId=8", nil); code != 403 {
		t.Fatalf("越权厂站查询应返回403，实际%d", code)
	}
	if code, _ = request(t, r, "POST", "excavations", ExcavationPermit{PlantID: 8}); code != 403 {
		t.Fatalf("越权写入应返回403，实际%d", code)
	}
	if code, _ = request(t, r, "POST", "excavations", ExcavationPermit{PlantID: 0}); code != 403 {
		t.Fatalf("零厂站写入应返回403，实际%d", code)
	}
}
func Test移交门禁并发仅成功一次(t *testing.T) {
	db := testDB(t)
	permit := ExcavationPermit{PlantID: 7, PermitNo: "并发许可", ProjectName: "管网施工", RoadSection: "主路", PipeBriefed: "完成交底", Builder: "施工甲", StartDate: time.Now(), EndDate: time.Now().Add(time.Hour), Status: "已批准"}
	if e := db.Create(&permit).Error; e != nil {
		t.Fatal(e)
	}
	pressure := PressureTest{PlantID: 7, ExcavationID: permit.ID, TestNo: "并发试验", PipeSection: "DN100", Passed: true}
	if e := db.Create(&pressure).Error; e != nil {
		t.Fatal(e)
	}
	row := GisIntake{PlantID: 7, TestType: "打压", TestID: pressure.ID, SegmentCode: "GIS-并发", Builder: "施工甲", Supervisor: "监理乙", Status: "待入库"}
	if e := db.Create(&row).Error; e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := Ingest(db, row.ID, []uint{7})
			if e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("并发入库应仅成功一次，实际%d", ok)
	}
}
func Test演示数据幂等且非空(t *testing.T) {
	db := testDB(t)
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec("INSERT INTO plants(id) VALUES (7),(8)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	tables := []any{&ExcavationPermit{}, &PressureTest{}, &WatertightTest{}, &GisIntake{}}
	counts := make([]int64, len(tables))
	for i, m := range tables {
		if e := db.Model(m).Count(&counts[i]).Error; e != nil {
			t.Fatal(e)
		}
		if counts[i] == 0 {
			t.Fatalf("演示表%d不能为空", i)
		}
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for i, m := range tables {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != counts[i] {
			t.Fatalf("演示数据重复写入：表%d从%d变为%d", i, counts[i], n)
		}
	}
}
func Test空厂站范围不能写入(t *testing.T) {
	db := testDB(t)
	r := testRouter(db, nil)
	if code, _ := request(t, r, "GET", "excavations", nil); code != 200 {
		t.Fatalf("空范围查询应成功返回空列表：%d", code)
	}
	if code, _ := request(t, r, "POST", "excavations", ExcavationPermit{PlantID: 7}); code != 403 {
		t.Fatalf("空范围写入应拒绝：%d", code)
	}
}
