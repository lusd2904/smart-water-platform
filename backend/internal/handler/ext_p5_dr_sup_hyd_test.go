package handler

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"reflect"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
	"time"
)

func p5bTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err = db.AutoMigrate(&model.Plant{}, &HydReservoir{}, &SwMigration{}); err != nil {
		t.Fatal(err)
	}
	for i := uint(1); i <= 2; i++ {
		if err = db.Create(&model.Plant{Base: model.Base{ID: i}, OrgID: i, Name: fmt.Sprintf("厂站%d", i)}).Error; err != nil {
			t.Fatal(err)
		}
		if err = db.Create(&HydReservoir{Base: model.Base{ID: i}, SupOrgRef: SupOrgRef{PlantID: i}, Name: fmt.Sprintf("水库%d", i), Code: fmt.Sprintf("RES%d", i), Lng: 120.5 + float64(i)*.02, Lat: 31.3}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = p5bMigrate(&H{DB: db}); err != nil {
		t.Fatal(err)
	}
	return db
}
func p5bRouter(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}); c.Next() })
	p5bRegister(&H{DB: db}, r.Group("/api"))
	return r
}
func p5bGet(t *testing.T, r *gin.Engine, url string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
	var b map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatalf("%s: %s", url, w.Body.String())
	}
	return w.Code, b
}
func p5bData(t *testing.T, r *gin.Engine, url string) map[string]any {
	t.Helper()
	status, b := p5bGet(t, r, url)
	if status != 200 || b["code"] != float64(0) {
		t.Fatalf("%s: %d %v", url, status, b)
	}
	return b["data"].(map[string]any)
}
func TestP5BScopeAllEndpoints(t *testing.T) {
	db := p5bTestDB(t)
	for domain, topics := range p5bTopics {
		for _, topic := range topics {
			for _, scope := range [][]uint{{1}, {2}, {1, 2}, {}, {999}} {
				t.Run(fmt.Sprintf("%s/%s/%v", domain, topic, scope), func(t *testing.T) {
					d := p5bData(t, p5bRouter(db, scope), "/api/p5/"+domain+"/"+topic+"?at=2026-12-14T00:00:00Z")
					if d["caliber"] != p5bCaliber || d["readOnly"] != true || d["persisted"] != false {
						t.Fatal("missing read-only/demo metadata")
					}
					count := 0
					for _, group := range d["groups"].([]any) {
						for _, row := range group.(map[string]any)["items"].([]any) {
							x := row.(map[string]any)
							id := uint(x["plantId"].(float64))
							allowed := false
							for _, p := range scope {
								allowed = allowed || p == id
							}
							if !allowed {
								t.Fatalf("cross-plant leak %v", x)
							}
							count++
						}
					}
					for _, row := range d["options"].([]any) {
						x := row.(map[string]any)
						allowed := false
						for _, p := range scope {
							allowed = allowed || float64(p) == x["plantId"]
						}
						if !allowed {
							t.Fatal("selector leaks outside scope")
						}
					}
					if len(scope) == 0 || scope[0] == 999 {
						if count != 0 || len(d["options"].([]any)) != 0 || len(d["series"].([]any)) != 0 {
							t.Fatal("empty scope has data")
						}
					} else if count == 0 {
						t.Fatal("expected seeded rows")
					}
				})
			}
		}
	}
}
func TestP5BMigrationIdempotenceAndBudget(t *testing.T) {
	db := p5bTestDB(t)
	counts := map[string]int64{}
	total := int64(0)
	for _, table := range p5bTables {
		var n int64
		db.Table(table).Count(&n)
		counts[table] = n
		total += n
	}
	if total != 92 || total > 500 {
		t.Fatalf("seed rows=%d expected 92 (30 drainage,36 supply,26 hydro)", total)
	}
	// A human edit must survive both the migration marker and the empty-table guard.
	if err := db.Table("p5_dr_catalogs").Where("id = 1").Update("name", "人工维护名称").Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := p5bMigrate(&H{DB: db}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Where("`key` = ?", p5bMigration).Delete(&SwMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := p5bMigrate(&H{DB: db}); err != nil {
		t.Fatal(err)
	}
	for table, n := range counts {
		var after int64
		db.Table(table).Count(&after)
		if n != after {
			t.Fatalf("%s duplicated", table)
		}
	}
	var first P5BCatalog
	db.Table("p5_dr_catalogs").First(&first)
	if first.Name != "人工维护名称" {
		t.Fatal("seed overwrote edited catalog")
	}
	for _, table := range []string{"metric_points", "monitor_readings", "device_readings"} {
		if db.Migrator().HasTable(table) {
			t.Fatal("created forbidden telemetry table")
		}
	}
}
func TestP5BDeterminismScenariosAndDenial(t *testing.T) {
	db := p5bTestDB(t)
	r := p5bRouter(db, []uint{1})
	base := "/api/p5/drainage/network?at=2026-12-14T00:00:00Z"
	a := p5bData(t, r, base)
	b := p5bData(t, r, base)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same timestamp changed output")
	}
	last := -1.0
	for _, period := range []int{1, 3, 5, 10} {
		d := p5bData(t, r, base+fmt.Sprintf("&period=%d", period))
		x := d["groups"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
		depth := x["depthM"].(float64)
		if depth < last {
			t.Fatal("scenario depth not monotonic")
		}
		last = depth
	}
	for _, url := range []string{"/api/p5/drainage/network?period=2", "/api/p5/drainage/network?at=bad", "/api/p5/hydro/reservoir?objectId=-1"} {
		_, d := p5bGet(t, r, url)
		if d["code"] == float64(0) {
			t.Fatalf("accepted invalid %s", url)
		}
	}
	for _, url := range []string{"/api/p5/hydro/reservoir?objectId=2", "/api/p5/drainage/flood?objectId=99999"} {
		_, d := p5bGet(t, r, url)
		if d["code"] == float64(0) {
			t.Fatal("unauthorized object accessible")
		}
	}
	d := p5bData(t, p5bRouter(db, nil), "/api/p5/hydro/reservoir?objectId=2")
	if len(d["options"].([]any)) != 0 {
		t.Fatal("empty scope detail leak")
	}
	ts, _ := time.Parse(time.RFC3339, "2026-12-14T00:00:00Z")
	if p5bWave(1, ts) != p5bWave(1, ts) || p5bWave(1, ts) == p5bWave(2, ts) {
		t.Fatal("unstable object calculation")
	}
}
func TestP5BWaterBalanceAndReadOnly(t *testing.T) {
	db := p5bTestDB(t)
	r := p5bRouter(db, []uint{1, 2})
	d := p5bData(t, r, "/api/p5/hydro/flood?at=2026-12-14T00:00:00Z")
	for _, g := range d["groups"].([]any) {
		group := g.(map[string]any)
		if group["key"] == "irrigation" {
			for _, row := range group["items"].([]any) {
				x := row.(map[string]any)
				a := x["allocated"].(float64)
				if a > x["incoming"].(float64) || a > x["demand"].(float64) {
					t.Fatal("allocation exceeds available water")
				}
			}
		}
	}
	for domain, topics := range p5bTopics {
		for _, topic := range topics {
			url := "/api/p5/" + domain + "/" + topic
			before := []P5BCatalog{}
			db.Table(p5bTables[domain]).Find(&before)
			p5bData(t, r, url)
			after := []P5BCatalog{}
			db.Table(p5bTables[domain]).Find(&after)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("read changed catalog")
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("POST", url, nil))
			if w.Code != 404 {
				t.Fatalf("write route exposed %s", url)
			}
		}
	}
}
func TestP5BEightPlantsBudgetAndScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err = db.AutoMigrate(&model.Plant{}, &HydReservoir{}, &SwMigration{}); err != nil {
		t.Fatal(err)
	}
	for i := uint(1); i <= 8; i++ {
		if err = db.Create(&model.Plant{Base: model.Base{ID: i}, OrgID: i + 4, Name: fmt.Sprintf("厂站%d", i)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := uint(1); i <= 12; i++ {
		pid := ((i - 1) % 8) + 1
		if err = db.Create(&HydReservoir{Base: model.Base{ID: i}, SupOrgRef: SupOrgRef{PlantID: pid}, Name: fmt.Sprintf("水库%d", i), Code: fmt.Sprintf("RES%d", i), Lng: 120.5 + float64(i)*.02, Lat: 31.3}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = p5bMigrate(&H{DB: db}); err != nil {
		t.Fatal(err)
	}
	total := int64(0)
	for _, table := range p5bTables {
		var n int64
		db.Table(table).Count(&n)
		total += n
	}
	if total != 372 || total > 500 {
		t.Fatalf("8-plant seed rows=%d expected 372 (<=500)", total)
	}
	r := p5bRouter(db, []uint{7, 8})
	for domain, topics := range p5bTopics {
		for _, topic := range topics {
			d := p5bData(t, r, "/api/p5/"+domain+"/"+topic+"?at=2026-12-14T00:00:00Z")
			count := 0
			for _, g := range d["groups"].([]any) {
				for _, row := range g.(map[string]any)["items"].([]any) {
					pid := uint(row.(map[string]any)["plantId"].(float64))
					if pid != 7 && pid != 8 {
						t.Fatalf("%s/%s cross-plant leak plantId=%d", domain, topic, pid)
					}
					count++
				}
			}
			for _, opt := range d["options"].([]any) {
				pid := uint(opt.(map[string]any)["plantId"].(float64))
				if pid != 7 && pid != 8 {
					t.Fatalf("%s/%s option leak plantId=%d", domain, topic, pid)
				}
			}
			if count == 0 {
				t.Fatalf("%s/%s expected rows for plants 7/8, got 0", domain, topic)
			}
		}
	}
}
