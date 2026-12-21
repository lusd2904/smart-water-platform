package sitehse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"testing"
)

func database(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	sql, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { sql.Close() })
	return db
}
func TestHTTPIntegration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := database(t)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{7}}); c.Next() })
	Register(r.Group("/biz/t61-site-hse"), db, false)
	call := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/biz/t61-site-hse"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Data
	}
	p := call("POST", "/projects", map[string]any{"plantId": 7, "name": "深基坑", "kind": "深基坑", "displacementLimit": 10, "settlementLimit": 8, "waterLimit": 2, "status": "施工中", "approvalDoc": "伪造"}, 200)
	id := int(p["id"].(float64))
	base := fmt.Sprintf("/projects/%d/", id)
	call("PUT", base+"start", gin.H{}, 400)
	call("PUT", base+"approve", gin.H{"expert": "王工", "opinion": "论证通过", "approvalDoc": "审签001"}, 200)
	call("PUT", base+"start", gin.H{}, 200)
	reading := func(d, s, w float64, retest bool) gin.H {
		return gin.H{"projectId": id, "displacement": d, "settlement": s, "water": w, "retest": retest}
	}
	call("POST", "/readings", reading(11, 1, 1, false), 200)
	call("PUT", base+"resume", gin.H{}, 400)
	call("POST", "/readings", reading(1, 1, 1, true), 400)
	call("PUT", base+"rectify", gin.H{"note": "完成支护加固"}, 200)
	call("PUT", base+"resume", gin.H{}, 400)
	call("POST", "/readings", reading(1, 1, 1, true), 200)
	call("PUT", base+"resume", gin.H{}, 200)
	for _, v := range []gin.H{reading(1, 9, 1, false), reading(1, 1, 3, false)} {
		call("POST", "/readings", v, 200)
	}
	for _, v := range []gin.H{{"plantId": 7, "location": "东门", "pm10": 180, "noise": 60, "pm10Limit": 150, "noiseLimit": 70}, {"plantId": 7, "location": "西门", "pm10": 80, "noise": 75, "pm10Limit": 150, "noiseLimit": 70}} {
		out := call("POST", "/environments", v, 200)
		if out["sprayOrder"] == "" || out["status"] != "已联动" {
			t.Fatal(out)
		}
	}
	a := call("POST", "/assessments", gin.H{"plantId": 7, "year": 2026, "evaluator": "周工", "scoresJson": "[12,12,12,12,12,12,12,12]"}, 200)
	aid := int(a["id"].(float64))
	submit := fmt.Sprintf("/assessments/%d/submit", aid)
	issue := call("POST", "/issues", gin.H{"assessmentId": aid, "element": 0, "description": "否决项", "deduction": 1, "owner": "王工", "veto": true}, 200)
	call("PUT", submit, gin.H{}, 400)
	// 新建自评也不能绕过厂站的未销号否决项。
	a2 := call("POST", "/assessments", gin.H{"plantId": 7, "year": 2027, "evaluator": "周工", "scoresJson": "[12,12,12,12,12,12,12,12]"}, 200)
	call("PUT", fmt.Sprintf("/assessments/%d/submit", int(a2["id"].(float64))), gin.H{}, 400)
	call("PUT", fmt.Sprintf("/issues/%d/close", int(issue["id"].(float64))), gin.H{"note": "证据核验通过", "verifier": "李工"}, 200)
	call("PUT", submit, gin.H{}, 200)
	call("POST", "/reviews", gin.H{"assessmentId": aid, "year": 2026, "reviewer": "李工", "conclusion": "持续达标"}, 200)
	call("POST", "/reviews", gin.H{"assessmentId": aid, "year": 2026, "reviewer": "李工", "conclusion": "重复复评"}, 400)
	for _, path := range []string{"projects", "readings", "environments", "assessments", "issues", "reviews", "elements"} {
		call("GET", "/"+path, nil, 200)
		call("GET", "/"+path+"?plantId=7", nil, 200)
		call("GET", "/"+path+"?plantId=9", nil, 403)
	}
	foreign := Project{PlantID: 9, Name: "隔离工程", Kind: "高支模", Status: "待论证"}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	call("PUT", fmt.Sprintf("/projects/%d/approve", foreign.ID), gin.H{}, 403)
	call("POST", "/readings", gin.H{"projectId": foreign.ID}, 403)
	call("POST", "/projects", gin.H{"plantId": 9}, 403)
	out := call("GET", "/projects", nil, 200)
	if len(out["list"].([]any)) != 1 {
		t.Fatal("厂站列表越权")
	}
}
func TestDemoSchemaAndIdempotence(t *testing.T) {
	if EnsureSchema(nil) == nil || PolishDemoData(nil) == nil {
		t.Fatal("空连接未拒绝")
	}
	db := database(t)
	models := []any{&Project{}, &Reading{}, &Environment{}, &Assessment{}, &Issue{}, &Review{}}
	check := func(want int64) {
		t.Helper()
		for _, m := range models {
			var n int64
			if e := db.Model(m).Count(&n).Error; e != nil {
				t.Fatal(e)
			}
			if n != want {
				t.Fatalf("%T=%d，期望%d", m, n, want)
			}
		}
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	check(0)
	if e := db.Exec("CREATE TABLE plants (id INTEGER PRIMARY KEY)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	check(0)
	if e := db.Exec("INSERT INTO plants (id) VALUES (17),(25),(39)").Error; e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
		check(3)
	}
	// 仅清空一张表，其他表保持原样，验证按表幂等。
	if e := db.Exec("DELETE FROM t61_sh_environments").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	check(3)
	for _, m := range models {
		var n int64
		if e := db.Model(m).Where("plant_id NOT IN ?", []uint{17, 25, 39}).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != 0 {
			t.Fatalf("%T 写入虚构厂站", m)
		}
	}
}
