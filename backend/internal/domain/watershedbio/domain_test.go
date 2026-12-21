package watershedbio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"sync"
	"testing"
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
func TestSeverityEdges(t *testing.T) {
	cases := []struct {
		c, d float64
		want string
	}{{4.99, 499, "正常"}, {5, 0, "轻度水华"}, {0, 500, "轻度水华"}, {15, 0, "中度水华"}, {0, 2000, "中度水华"}, {30, 0, "重度水华"}, {0, 5000, "重度水华"}}
	for _, x := range cases {
		got, e := Severity(x.c, x.d)
		if e != nil || got != x.want {
			t.Fatalf("Severity(%v,%v)=%q,%v want %q", x.c, x.d, got, e, x.want)
		}
	}
	if _, e := Severity(-1, 0); e == nil {
		t.Fatal("negative accepted")
	}
}
func TestAlertCreatesTaskAndGates(t *testing.T) {
	db := testDB(t)
	s := BioStation{PlantID: 1, StationCode: "A", Status: "在运"}
	db.Create(&s)
	a := BloomAlert{PlantID: 1, StationID: s.ID, AlertNo: "A1", ChlAUgL: 30}
	if e := CreateBloomAlert(db, &a, 7); e != nil {
		t.Fatal(e)
	}
	var n int64
	db.Model(&SalvageTask{}).Where("alert_id = ? AND status = ? AND operator = ?", a.ID, "待处置", "用户#7").Count(&n)
	if n != 1 {
		t.Fatalf("automatic salvage task count=%d", n)
	}
}
func TestCloseGatesAndConcurrency(t *testing.T) {
	db := testDB(t)
	task := SalvageTask{PlantID: 1, TaskNo: "T", Operator: " Alice ", Status: "待处置"}
	db.Create(&task)
	if CloseSalvage(db, task.ID, []uint{1}, 0, "合规处置", "Bob") == nil {
		t.Fatal("zero weight accepted")
	}
	if CloseSalvage(db, task.ID, []uint{1}, 2, "随意倾倒", "Bob") == nil {
		t.Fatal("bad disposal accepted")
	}
	if CloseSalvage(db, task.ID, []uint{1}, 2, "合规处置", "alice") == nil {
		t.Fatal("same verifier accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if CloseSalvage(db, task.ID, []uint{1}, 2, "合规处置", "Bob") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("close successes=%d", ok)
	}
}
func TestApproveGatesAndConcurrency(t *testing.T) {
	db := testDB(t)
	row := EcoReplenish{PlantID: 1, FlowM3S: 1, TargetLevelM: 2, Issuer: " Alice ", Status: "待审批"}
	db.Create(&row)
	if ApproveReplenish(db, row.ID, []uint{1}, "alice") == nil {
		t.Fatal("same approver accepted")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ApproveReplenish(db, row.ID, []uint{1}, "Bob") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("approval successes=%d", ok)
	}
}
func TestPlantScopeEmptyAndDemoIdempotent(t *testing.T) {
	if httputil.ContainsPlant(nil, 1) || httputil.ContainsPlant([]uint{}, 1) {
		t.Fatal("empty scope allowed plant")
	}
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1)")
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&BioStation{}, &BloomAlert{}, &SalvageTask{}, &EcoReplenish{}} {
		var n int64
		db.Model(m).Count(&n)
		if n == 0 {
			t.Fatalf("demo table %T empty", m)
		}
	}
}
func TestAdminFallbackAndOrdinaryScope(t *testing.T) {
	db := testDB(t)
	db.Exec("CREATE TABLE plants (id integer primary key)")
	db.Exec("INSERT INTO plants(id) VALUES (1),(2)")
	h := &Handler{DB: db}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("sw.scope", &mw.Scope{Role: " AdMiN "})
	if ids := h.ids(c); len(ids) != 2 || !httputil.ContainsPlant(ids, 2) {
		t.Fatalf("admin fallback ids=%v", ids)
	}
	c.Set("sw.scope", &mw.Scope{Role: "user"})
	if ids := h.ids(c); len(ids) != 0 {
		t.Fatalf("ordinary user fell back to all plants: %v", ids)
	}
	q, code := h.scoped(c, &BioStation{})
	if code != 0 {
		t.Fatalf("scope status=%d", code)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("empty scope count=%d err=%v", n, err)
	}
	c.Set("sw.scope", &mw.Scope{Role: "user", PlantIDs: []uint{1}})
	if ids := h.ids(c); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("ordinary allowed ids=%v", ids)
	}
}

func TestReplenishActorSeparationViaHTTP(t *testing.T) {
	db := testDB(t)
	s := BioStation{PlantID: 1, StationCode: "S1", Status: "在运"}
	if e := db.Create(&s).Error; e != nil {
		t.Fatal(e)
	}
	gin.SetMode(gin.TestMode)
	g := gin.New()
	var currentUID uint
	g.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: currentUID, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(g.Group("/"), db)
	currentUID = 10
	body, _ := json.Marshal(map[string]any{"plantId": 1, "stationId": s.ID, "planNo": "BP-1", "flowM3S": 2.5, "targetLevelM": 3.2, "issuer": "张三"})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/eco-replenish", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	g.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("create code=%d body=%s", w.Code, w.Body.String())
	}
	var created struct {
		Data EcoReplenish `json:"data"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &created); e != nil {
		t.Fatal(e)
	}
	appBody, _ := json.Marshal(map[string]any{"approver": "伪造审批人"})
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/eco-replenish/%d/approve", created.Data.ID), bytes.NewReader(appBody))
	req2.Header.Set("Content-Type", "application/json")
	g.ServeHTTP(w2, req2)
	if w2.Code != 400 {
		t.Fatalf("same user spoofed approver code=%d body=%s", w2.Code, w2.Body.String())
	}
	currentUID = 11
	appBody2, _ := json.Marshal(map[string]any{"approver": "李四"})
	w3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/eco-replenish/%d/approve", created.Data.ID), bytes.NewReader(appBody2))
	req3.Header.Set("Content-Type", "application/json")
	g.ServeHTTP(w3, req3)
	if w3.Code != 200 {
		t.Fatalf("different user approve code=%d body=%s", w3.Code, w3.Body.String())
	}
	var got EcoReplenish
	if e := db.First(&got, created.Data.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.ApproverUserID != 11 || got.Status != "已批复" {
		t.Fatalf("unexpected row=%+v", got)
	}
}
