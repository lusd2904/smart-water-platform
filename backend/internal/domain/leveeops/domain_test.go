package leveeops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:leveeops_%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}

func newSection(t *testing.T, db *gorm.DB, plant uint, code string) LeveeSection {
	t.Helper()
	s := LeveeSection{PlantID: plant, SectionCode: code, RiverName: "淮河", StakeRange: "K1+000~K2+000", RiskLevel: "重点", CrestElevM: 30, WarnLevelM: 27}
	if e := createSection(db, &s); e != nil {
		t.Fatal(e)
	}
	return s
}

func patrol(t *testing.T, db *gorm.DB, s LeveeSection, no, defect string, level float64) *LeveeHazard {
	t.Helper()
	hz, e := createPatrol(db, &LeveePatrol{PlantID: s.PlantID, SectionID: s.ID, PatrolNo: no, WaterLevelM: level, DefectType: defect, Patroller: "甲", PatrollerUserID: 1})
	if e != nil {
		t.Fatal(e)
	}
	return hz
}

func sectionStatus(db *gorm.DB, id uint) string {
	var s LeveeSection
	db.First(&s, id)
	return s.Status
}

func TestConcurrentDispatchNeverOversells(t *testing.T) {
	db := testDB(t)
	m := FloodMaterial{PlantID: 1, ItemCode: "M-1", ItemName: "土袋", Unit: "条", StockQty: 100, MinReserveQty: 40}
	if e := createMaterial(db, &m, "仓库员"); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if dispatchMaterial(db, m.ID, []uint{1}, 20, "DP-"+string(rune('A'+i)), "调度员") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	var got FloodMaterial
	db.First(&got, m.ID)
	if ok != 5 || got.StockQty != 0 || got.Status != "告急" {
		t.Fatalf("成功次数=%d 库存=%v 状态=%s", ok, got.StockQty, got.Status)
	}
	if e := dispatchMaterial(db, m.ID, []uint{1}, 1, "DP-X", "调度员"); e == nil {
		t.Fatal("库存为 0 不得继续调运")
	}
	if e := dispatchMaterial(db, m.ID, []uint{2}, 1, "DP-Y", "调度员"); e == nil {
		t.Fatal("跨厂站范围不得调运")
	}
	if e := restockMaterial(db, m.ID, []uint{1}, 100, "仓库员"); e != nil {
		t.Fatal(e)
	}
	db.First(&got, m.ID)
	if got.StockQty != 100 || got.Status != "充足" {
		t.Fatalf("补库后状态异常：%+v", got)
	}
}

func TestRedAlertAndDoubleSignClose(t *testing.T) {
	db := testDB(t)
	s := newSection(t, db, 1, "SEC-1")
	hz := patrol(t, db, s, "P-1", "渗漏", 20)
	if hz == nil || hz.Status != "处置中" || sectionStatus(db, s.ID) != "红色预警" {
		t.Fatalf("渗漏应触发红警：%+v 堤段=%s", hz, sectionStatus(db, s.ID))
	}
	var p LeveePatrol
	db.Where("patrol_no = ?", "P-1").First(&p)
	if !p.AlertTriggered {
		t.Fatal("巡查记录应标记告警")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "乙", 2); e == nil {
		t.Fatal("未提交的险情不得销警")
	}
	if e := submitHazard(db, hz.ID, []uint{1}, "处置员丙", 3, "已完成坡脚压重"); e != nil {
		t.Fatal(e)
	}
	if e := submitHazard(db, hz.ID, []uint{1}, "处置员丙", 3, ""); e == nil {
		t.Fatal("重复提交应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "  甲 ", 9); e == nil {
		t.Fatal("同名（trim+忽略大小写）复核应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "丙", 1); e == nil {
		t.Fatal("同 UserID 复核应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "处置员丙", 9); e == nil {
		t.Fatal("与处置提交人同名复核应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "丁", 3); e == nil {
		t.Fatal("与处置提交人同 UserID 复核应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{2}, "乙", 2); e == nil {
		t.Fatal("跨厂站范围不得销警")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "乙", 2); e != nil {
		t.Fatal(e)
	}
	if sectionStatus(db, s.ID) != "正常" {
		t.Fatalf("无其他未销警险情应恢复正常：%s", sectionStatus(db, s.ID))
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "丁", 4); e == nil {
		t.Fatal("已销警不得重复销警")
	}
	// 仅水位超警戒同样触发
	hz2 := patrol(t, db, s, "P-2", "无异常", 27)
	if hz2 == nil || hz2.Severity != "橙警" || sectionStatus(db, s.ID) != "红色预警" {
		t.Fatalf("水位达警戒应触发：%+v", hz2)
	}
	if hz3 := patrol(t, db, newSection(t, db, 1, "SEC-2"), "P-3", "无异常", 10); hz3 != nil {
		t.Fatal("正常巡查不应生成险情")
	}
}

func TestOtherOpenHazardKeepsRedAlert(t *testing.T) {
	db := testDB(t)
	s := newSection(t, db, 1, "SEC-1")
	h1 := patrol(t, db, s, "P-1", "渗漏", 20)
	h2 := patrol(t, db, s, "P-2", "管涌", 20)
	for _, h := range []*LeveeHazard{h1, h2} {
		if e := submitHazard(db, h.ID, []uint{1}, "处置员丙", 3, ""); e != nil {
			t.Fatal(e)
		}
	}
	if e := closeHazard(db, h1.ID, []uint{1}, "乙", 2); e != nil {
		t.Fatal(e)
	}
	if sectionStatus(db, s.ID) != "红色预警" {
		t.Fatal("仍有未销警险情不得误解红警")
	}
	if e := closeHazard(db, h2.ID, []uint{1}, "乙", 2); e != nil {
		t.Fatal(e)
	}
	if sectionStatus(db, s.ID) != "正常" {
		t.Fatal("全部销警后应恢复正常")
	}
}

func TestFuturePatrolledAtAndCrossPlantSection(t *testing.T) {
	db := testDB(t)
	s := newSection(t, db, 1, "SEC-1")
	future := time.Now().Add(2 * time.Hour)
	_, e := createPatrol(db, &LeveePatrol{PlantID: 1, SectionID: s.ID, PatrolNo: "P-F", DefectType: "无异常", Patroller: "甲", PatrollerUserID: 1, PatrolledAt: &future})
	if e == nil {
		t.Fatal("未来巡查时间应拒绝")
	}
	_, e = createPatrol(db, &LeveePatrol{PlantID: 2, SectionID: s.ID, PatrolNo: "P-X", DefectType: "渗漏", Patroller: "甲", PatrollerUserID: 1})
	if e == nil {
		t.Fatal("堤段与厂站不一致应拒绝")
	}
	var n int64
	db.Model(&LeveePatrol{}).Count(&n)
	if n != 0 {
		t.Fatalf("被拒绝的巡查不得落库：%d", n)
	}
}

func TestScopeEmptyAndCrossPlantForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&LeveeSection{PlantID: 2, SectionCode: "SEC-X"})
	for _, sc := range []*mw.Scope{{Role: "operator", PlantIDs: []uint{1}}, {Role: "operator", PlantIDs: nil}, nil} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/sections?plantId=2", nil)
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		h := Handler{DB: db}
		_, e := h.query(c, &LeveeSection{})
		var re requestError
		if e == nil || !errors.As(e, &re) || re.code != 403 {
			t.Fatalf("越权或空权限必须返回 403：%v", e)
		}
	}
}

func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "水厂甲", ShortName: "甲"})
	db.Create(&model.Plant{OrgID: 2, Name: "水厂乙", ShortName: "乙"})
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	want := map[any]int64{&LeveeSection{}: 4, &LeveePatrol{}: 4, &LeveeHazard{}: 2, &FloodMaterial{}: 4}
	for m, w := range want {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != w {
			t.Fatalf("%T records=%d want=%d", m, n, w)
		}
	}
}

func TestHTTPForgedFieldsIgnored(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.User{Base: model.Base{ID: 601}, Username: "patroller", Name: "巡堤员"})
	s := newSection(t, db, 1, "SEC-H")
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t77-levee-ops"), db)
	post := func(path string, v map[string]any) int {
		body, _ := json.Marshal(v)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/biz/t77-levee-ops"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	future := time.Now().Add(48 * time.Hour)
	if c := post("/patrols", map[string]any{"plantId": 1, "sectionId": s.ID, "patrolNo": "HTTP-1", "waterLevelM": 10, "defectType": "无异常", "patrolledAt": future, "alertTriggered": true, "status": "已销警", "patroller": "伪造人", "patrollerUserId": 9}); c != 200 {
		t.Fatalf("HTTP status %d", c)
	}
	var got LeveePatrol
	if e := db.Where("patrol_no = ?", "HTTP-1").First(&got).Error; e != nil {
		t.Fatal(e)
	}
	if got.AlertTriggered || got.Patroller != "巡堤员" || got.PatrollerUserID != 601 || got.PatrolledAt == nil || got.PatrolledAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("伪造字段未被忽略：%+v", got)
	}
	if c := post("/patrols", map[string]any{"plantId": 2, "sectionId": s.ID, "patrolNo": "HTTP-2", "defectType": "无异常"}); c != 403 {
		t.Fatalf("跨厂站应 403，实际 %d", c)
	}
	if c := post("/sections", map[string]any{"plantId": 1, "sectionCode": "SEC-N", "riverName": "颍河", "stakeRange": "K0", "riskLevel": "一般", "crestElevM": 20, "warnLevelM": 18, "status": "抢险中"}); c != 200 {
		t.Fatalf("创建堤段 %d", c)
	}
	var sec LeveeSection
	db.Where("section_code = ?", "SEC-N").First(&sec)
	if sec.Status != "正常" {
		t.Fatalf("状态不得被伪造：%s", sec.Status)
	}
}

func TestT77AuditRegressions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.User{Base: model.Base{ID: 701}, Username: "u701", Name: "巡堤甲"})
	db.Create(&model.User{Base: model.Base{ID: 702}, Username: "u702", Name: "处置乙"})
	db.Create(&model.User{Base: model.Base{ID: 703}, Username: "u703", Name: "复核丙"})

	newRouter := func(sc *mw.Scope) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if sc != nil {
				c.Set("sw.scope", sc)
			}
			c.Next()
		})
		Register(r.Group("/api/biz/t77-levee-ops"), db)
		return r
	}
	reqJSON := func(r *gin.Engine, method, path, raw string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/biz/t77-levee-ops"+path, bytes.NewBufferString(raw))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		return rec
	}

	r1 := newRouter(&mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{1}})
	r2 := newRouter(&mw.Scope{UserID: 702, Role: "operator", PlantIDs: []uint{1}})
	r3 := newRouter(&mw.Scope{UserID: 703, Role: "manager", PlantIDs: []uint{1}})
	rEmpty := newRouter(&mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})

	// 1. 列表接口空结果返回 [] 而非 null
	for _, p := range []string{"/sections", "/patrols", "/hazards", "/materials"} {
		rec := reqJSON(r1, "GET", p, "")
		if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"list":[]`)) {
			t.Fatalf("GET %s 空结果期望 list:[], code=%d body=%s", p, rec.Code, rec.Body.String())
		}
	}

	// 2. 唯一键冲突返回 409
	s := newSection(t, db, 1, "SEC-DUP")
	if rec := reqJSON(r1, "POST", "/sections", `{"plantId":1,"sectionCode":"SEC-DUP","riverName":"淮河","stakeRange":"K1","riskLevel":"一般","crestElevM":30,"warnLevelM":27}`); rec.Code != 409 {
		t.Fatalf("重复堤段号期望 409，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 3. 4 个 PUT 空权限在 engine 与 handler 均优先返回 403（严禁误返 404/400）
	hz := patrol(t, db, s, "PT-PUT-1", "渗漏", 28)
	mat := FloodMaterial{PlantID: 1, ItemCode: "MAT-FLT", ItemName: "砂石", Unit: "吨", StockQty: 0.3, MinReserveQty: 0.1}
	if e := createMaterial(db, &mat, "仓管"); e != nil {
		t.Fatal(e)
	}
	for name, err := range map[string]error{
		"submitHazard":     submitHazard(db, hz.ID, nil, "", 0, ""),
		"closeHazard":      closeHazard(db, hz.ID, nil, "", 0),
		"dispatchMaterial": dispatchMaterial(db, mat.ID, []uint{}, 0.1, "DP-0", ""),
		"restockMaterial":  restockMaterial(db, mat.ID, []uint{}, 0.1, ""),
	} {
		var re requestError
		if !errors.As(err, &re) || re.code != 403 {
			t.Fatalf("engine %s 空权限期望 403，实际 %v", name, err)
		}
	}
	for _, tc := range []struct{ path, body string }{
		{fmt.Sprintf("/hazards/%d/submit", hz.ID), `{"measureDesc":"处置"}`},
		{fmt.Sprintf("/hazards/%d/close", hz.ID), `{}`},
		{fmt.Sprintf("/materials/%d/dispatch", mat.ID), `{"qty":0.1,"dispatchNo":"DP-E"}`},
		{fmt.Sprintf("/materials/%d/restock", mat.ID), `{"qty":0.1}`},
	} {
		if rec := reqJSON(rEmpty, "PUT", tc.path, tc.body); rec.Code != 403 {
			t.Fatalf("handler PUT %s 空权限期望 403，实际 %d %s", tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. submitHazard 非 EOF 非法 JSON 返回 400；附带 ?plantId=abc 时写后回读成功 200
	if rec := reqJSON(r2, "PUT", fmt.Sprintf("/hazards/%d/submit", hz.ID), `{bad-json`); rec.Code != 400 {
		t.Fatalf("非法 JSON 期望 400，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := reqJSON(r2, "PUT", fmt.Sprintf("/hazards/%d/submit?plantId=abc", hz.ID), `{"measureDesc":"完成导渗"}`); rec.Code != 200 {
		t.Fatalf("submitHazard 带 ?plantId=abc 期望 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	// 处置提交人 r2 不可自批销警，独立第三人 r3 带 ?plantId=abc 销警成功 200
	if rec := reqJSON(r2, "PUT", fmt.Sprintf("/hazards/%d/close", hz.ID), `{}`); rec.Code != 400 {
		t.Fatalf("处置提交人自批销警期望 400，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := reqJSON(r3, "PUT", fmt.Sprintf("/hazards/%d/close?plantId=abc", hz.ID), `{}`); rec.Code != 200 {
		t.Fatalf("closeHazard 带 ?plantId=abc 期望 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 5. 浮点扣库存无 1e-14 残留：0.3 连续三次扣 0.1 精确归 0 并置为告急，且 ?plantId=abc 回读成功
	for i := 1; i <= 3; i++ {
		rec := reqJSON(r1, "PUT", fmt.Sprintf("/materials/%d/dispatch?plantId=abc", mat.ID), fmt.Sprintf(`{"qty":0.1,"dispatchNo":"DP-F%d"}`, i))
		if rec.Code != 200 {
			t.Fatalf("第 %d 次调运失败: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	var gotMat FloodMaterial
	db.First(&gotMat, mat.ID)
	if gotMat.StockQty != 0 || gotMat.Status != "告急" {
		t.Fatalf("浮点扣减后期望 stock=0 状态=告急，实际 stock=%v status=%s", gotMat.StockQty, gotMat.Status)
	}
	if rec := reqJSON(r1, "PUT", fmt.Sprintf("/materials/%d/restock?plantId=abc", mat.ID), `{"qty":0.5}`); rec.Code != 200 {
		t.Fatalf("restockMaterial 带 ?plantId=abc 期望 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}
