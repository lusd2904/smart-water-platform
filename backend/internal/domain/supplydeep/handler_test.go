package supplydeep

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sql, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { sql.Close() })
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func router(db *gorm.DB, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	g := gin.New()
	g.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids}); c.Next() })
	RegisterRoutes(g.Group("/biz/t61-supply-deep"), db)
	return g
}
func request(t *testing.T, g http.Handler, method, path string, body any, status int) map[string]any {
	t.Helper()
	var b []byte
	if s, ok := body.(string); ok {
		b = []byte(s)
	} else {
		var e error
		b, e = json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
	}
	r := httptest.NewRequest(method, "/biz/t61-supply-deep/"+path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s 期望 %d，实际 %d: %s", method, path, status, w.Code, w.Body.String())
	}
	var result map[string]any
	if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	if status >= 400 && !strings.ContainsAny(result["msg"].(string), "厂站记录请求数据方案通知禁止必须缺测建议编号明细参数分配安全计费时长水源需求拓扑阀门") {
		t.Fatalf("应返回中文门禁原因: %v", result)
	}
	return result
}
func valid(kind string) map[string]any {
	b := map[string]any{"plantId": float64(17)}
	switch kind {
	case "raw":
		b["name"] = "清源调度"
		b["demand"] = 80.
		b["sources"] = encode([]Source{{Name: "河源", Chloride: 200, Ammonia: .2, Odor: 1, Quota: 100, Used: 10}, {Name: "库源", Chloride: 30, Ammonia: .1, Odor: 1, Quota: 90}})
		b["allocate"] = true
	case "residual":
		b["site"] = "东城末梢"
		b["initial"] = .8
		b["decay"] = .1
		b["age"] = 10.
	case "burst":
		b["area"] = "滨河片区"
		b["broken"] = "支管"
		b["roots"] = encode([]string{"水厂"})
		b["closed"] = "[]"
		b["topology"] = encode([]Link{{"水厂", "支管", "阀甲"}, {"支管", "末梢", "阀乙"}, {"水厂", "旁通", "阀丙"}})
		b["customers"] = encode([]Customer{{"末梢", "中心医院", "医院"}, {"支管", "实验学校", "学校"}, {"末梢", "滨江高层", "高层"}, {"旁通", "北城医院", "医院"}})
	case "dma":
		b["zone"] = "第五级独立计量区"
		b["level"] = 5.
		b["input"] = 1000.
		b["billed"] = 850.
		b["nightFlow"] = 20.
		b["nightUse"] = 5.
		b["hours"] = 6.
	case "dosing":
		b["process"] = "混凝加药"
		b["turbidity"] = 100.
		b["approved"] = true
	case "takeover":
		b["site"] = "锦绣花园"
		b["drawing"] = true
		b["quality"] = true
		b["equipment"] = true
		b["agreement"] = true
		b["cost"] = 100000.
		b["life"] = 20.
		b["years"] = 5.
		b["fee"] = 1000.
		b["propertyShare"] = .3
		b["transferred"] = true
	}
	return b
}
func TestHTTPRoutesAndIsolation(t *testing.T) {
	for _, kind := range []string{"raw", "residual", "burst", "dma", "dosing", "takeover"} {
		t.Run(kind, func(t *testing.T) {
			db := testDB(t)
			g := router(db, []uint{17, 29})
			b := valid(kind)
			got := request(t, g, "POST", kind, b, 200)["data"].(map[string]any)
			id := got["id"].(float64)
			path := fmt.Sprintf("%s/%.0f", kind, id)
			request(t, g, "PUT", path, map[string]any{}, 200)
			for _, query := range []string{"", "?plantId=17", "?plantId=29"} {
				r := request(t, g, "GET", kind+query, nil, 200)
				list := r["data"].([]any)
				if query == "?plantId=29" && len(list) != 0 {
					t.Fatal("跨厂站返回数据")
				}
			}
			request(t, router(db, []uint{29}), "GET", kind+"?plantId=17", nil, 403)
			r := request(t, router(db, []uint{29}), "GET", kind, nil, 200)
			if len(r["data"].([]any)) != 0 {
				t.Fatal("未筛选列表泄漏厂站数据")
			}
			request(t, router(db, []uint{29}), "PUT", path, map[string]any{}, 403)
			request(t, g, "GET", kind+"?plantId=bad", nil, 400)
			request(t, g, "POST", kind, "{", 400)
			request(t, g, "POST", kind, map[string]any{}, 400)
			request(t, g, "PUT", kind+"/bad", map[string]any{}, 400)
			request(t, g, "PUT", kind+"/999", map[string]any{}, 404)
			request(t, g, "PUT", path, map[string]any{"plantId": 29}, 400)
			request(t, g, "PUT", path, map[string]any{"id": 99}, 400)
			b["plantId"] = 77
			request(t, g, "POST", kind, b, 403)
			b["plantId"] = 17
			b["id"] = 99
			request(t, g, "POST", kind, b, 400)
			switch kind {
			case "raw":
				if got["allocated"] != 80. {
					t.Fatal(got)
				}
			case "residual":
				if got["residual"] != .294 {
					t.Fatal(got)
				}
			case "burst":
				var users []Customer
				if json.Unmarshal([]byte(got["critical"].(string)), &users) != nil || len(users) != 3 {
					t.Fatal(got)
				}
			case "dma":
				if got["nrw"] != 150. || got["rbl"] != 90. {
					t.Fatal(got)
				}
			case "dosing":
				if got["suggested"] != 25. {
					t.Fatal(got)
				}
			case "takeover":
				if got["value"] != 75000. || got["propertyFee"] != 300. || got["utilityFee"] != 700. {
					t.Fatal(got)
				}
			}
		})
	}
}
func TestHTTPGates(t *testing.T) {
	cases := []struct {
		name, kind string
		patch      map[string]any
	}{
		{"原水缺明细", "raw", map[string]any{"sources": "["}},
		{"原水负许可", "raw", map[string]any{"sources": encode([]Source{{Name: "河源", Quota: -1}})}},
		{"原水零需求", "raw", map[string]any{"demand": 0}},
		{"原水盐度超限", "raw", map[string]any{"sources": encode([]Source{{Name: "河源", Chloride: 251, Quota: 100}})}},
		{"原水氨氮超限", "raw", map[string]any{"sources": encode([]Source{{Name: "河源", Ammonia: .51, Quota: 100}})}},
		{"原水嗅味超限", "raw", map[string]any{"sources": encode([]Source{{Name: "河源", Odor: 4, Quota: 100}})}},
		{"原水许可不足", "raw", map[string]any{"sources": encode([]Source{{Name: "河源", Quota: 100, Used: 99}})}},
		{"余氯负参数", "residual", map[string]any{"decay": -1}},
		{"低余氯禁止达标", "residual", map[string]any{"age": 100, "conclude": true}},
		{"爆管缺拓扑", "burst", map[string]any{"topology": "[]"}},
		{"爆管未知阀门", "burst", map[string]any{"closed": encode([]string{"不存在"})}},
		{"爆管无可隔离阀门", "burst", map[string]any{"topology": encode([]Link{{"水厂", "支管", ""}})}},
		{"爆管新建禁止通知", "burst", map[string]any{"notified": true, "reviewed": true}},
		{"漏损层级无效", "dma", map[string]any{"level": 6}},
		{"漏损负计量", "dma", map[string]any{"input": -1}},
		{"计费超过进水", "dma", map[string]any{"billed": 1100}},
		{"合法夜间量超限", "dma", map[string]any{"nightUse": 21}},
		{"漏损缺测禁派单", "dma", map[string]any{"nightUse": nil, "dispatch": true}},
		{"混凝超限", "dosing", map[string]any{"turbidity": 1000}},
		{"加氯超限", "dosing", map[string]any{"process": "加氯消毒", "ammonia": 1}},
		{"反冲洗超限", "dosing", map[string]any{"process": "滤池反冲洗", "headLoss": 4}},
		{"前馈负参数", "dosing", map[string]any{"ammonia": -1}},
		{"工艺无效", "dosing", map[string]any{"process": "未知"}},
		{"移交估值无效", "takeover", map[string]any{"life": 0}},
		{"移交分摊无效", "takeover", map[string]any{"propertyShare": 1.1}},
	}
	for _, key := range []string{"drawing", "quality", "equipment", "agreement"} {
		cases = append(cases, struct {
			name, kind string
			patch      map[string]any
		}{"移交缺少" + key, "takeover", map[string]any{key: false}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testDB(t)
			g := router(db, []uint{17})
			b := valid(tc.kind)
			for k, v := range tc.patch {
				b[k] = v
			}
			request(t, g, "POST", tc.kind, b, 400)
			b = valid(tc.kind)
			id := request(t, g, "POST", tc.kind, b, 200)["data"].(map[string]any)["id"]
			request(t, g, "PUT", fmt.Sprintf("%s/%.0f", tc.kind, id), tc.patch, 400)
		})
	}
}
func TestHTTPClosureAndMissingData(t *testing.T) {
	db := testDB(t)
	g := router(db, []uint{17})
	raw := valid("raw")
	raw["sources"] = encode([]Source{{Name: "咸潮水源", Chloride: 300, Quota: 500}, {Name: "备用水库", Quota: 100}})
	v := request(t, g, "POST", "raw", raw, 200)["data"].(map[string]any)
	var src []Source
	if e := json.Unmarshal([]byte(v["sources"].(string)), &src); e != nil {
		t.Fatal(e)
	}
	if src[0].Allocation != 0 || src[1].Allocation != 80 {
		t.Fatal(src)
	}
	raw["allocate"] = false
	raw["demand"] = 1000
	request(t, g, "POST", "raw", raw, 200)
	residual := valid("residual")
	residual["age"] = 100
	residual["dispatch"] = true
	v = request(t, g, "POST", "residual", residual, 200)["data"].(map[string]any)
	if v["task"] == "" {
		t.Fatal("未派发冲洗补氯任务")
	}
	dma := valid("dma")
	dma["dispatch"] = true
	v = request(t, g, "POST", "dma", dma, 200)["data"].(map[string]any)
	if v["task"] == "" {
		t.Fatal("未派查漏单")
	}
	for _, key := range []string{"input", "billed", "nightFlow", "nightUse", "hours"} {
		dma = valid("dma")
		dma[key] = nil
		v = request(t, g, "POST", "dma", dma, 200)["data"].(map[string]any)
		if (key == "input" || key == "billed") && v["nrw"] != nil {
			t.Fatal("NRW 缺测补零")
		}
		if (key == "nightFlow" || key == "nightUse" || key == "hours") && v["rbl"] != nil {
			t.Fatal("RBL 缺测补零")
		}
	}
	for level := 1; level <= 5; level++ {
		dma = valid("dma")
		dma["level"] = level
		request(t, g, "POST", "dma", dma, 200)
	}
	for _, p := range []map[string]any{{"process": "加氯消毒", "ammonia": .1}, {"process": "滤池反冲洗", "headLoss": 1}, {"process": "混凝加药", "turbidity": 1000, "approved": false}} {
		b := valid("dosing")
		for k, x := range p {
			b[k] = x
		}
		request(t, g, "POST", "dosing", b, 200)
	}
	b := valid("takeover")
	b["quality"] = false
	b["transferred"] = false
	v = request(t, g, "POST", "takeover", b, 200)["data"].(map[string]any)
	path := fmt.Sprintf("takeover/%.0f", v["id"])
	request(t, g, "PUT", path, map[string]any{"quality": true, "transferred": true}, 200)
	v = request(t, g, "POST", "burst", valid("burst"), 200)["data"].(map[string]any)
	path = fmt.Sprintf("burst/%.0f", v["id"])
	request(t, g, "PUT", path, map[string]any{"notified": true}, 400)
	request(t, g, "PUT", path, map[string]any{"reviewed": true, "notified": true}, 400)
	request(t, g, "PUT", path, map[string]any{"reviewed": true}, 200)
	request(t, g, "PUT", path, map[string]any{"notified": true}, 200)
	request(t, g, "PUT", path, map[string]any{"closed": encode([]string{"阀丙"})}, 400)
	v = request(t, g, "PUT", path, map[string]any{"closed": encode([]string{"阀丙"}), "notified": false}, 200)["data"].(map[string]any)
	if v["reviewed"] != false {
		t.Fatal("拓扑变更未使复核失效")
	}
	request(t, g, "PUT", path, map[string]any{"notified": true}, 400)
	request(t, g, "PUT", path, map[string]any{"reviewed": true}, 200)
	request(t, g, "PUT", path, map[string]any{"notified": true}, 200)
}
func TestPolishDemoData(t *testing.T) {
	if e := EnsureSchema(nil); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(nil); e != nil {
		t.Fatal(e)
	}
	db := testDB(t)
	models := []any{&RawWater{}, &Residual{}, &Burst{}, &DMA{}, &Dosing{}, &Takeover{}}
	check := func(want int64) {
		t.Helper()
		for _, v := range models {
			var n int64
			if e := db.Model(v).Count(&n).Error; e != nil {
				t.Fatal(e)
			}
			if n != want {
				t.Fatalf("%T 行数 %d，期望 %d", v, n, want)
			}
		}
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	check(0)
	if e := db.Exec("CREATE TABLE plants (id integer primary key)").Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	check(0)
	if e := db.Exec("INSERT INTO plants (id) VALUES (17)").Error; e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
		check(4)
	}
	for _, v := range models {
		var n int64
		if e := db.Model(v).Where("plant_id <> ?", 17).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != 0 {
			t.Fatal("演示数据写死厂站")
		}
	}
	if e := db.Where("1=1").Delete(&Dosing{}).Error; e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	check(4)
}
