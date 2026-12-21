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
	if e := submitHazard(db, hz.ID, []uint{1}, "已完成坡脚压重"); e != nil {
		t.Fatal(e)
	}
	if e := submitHazard(db, hz.ID, []uint{1}, ""); e == nil {
		t.Fatal("重复提交应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "  甲 ", 9); e == nil {
		t.Fatal("同名（trim+忽略大小写）复核应拦截")
	}
	if e := closeHazard(db, hz.ID, []uint{1}, "丙", 1); e == nil {
		t.Fatal("同 UserID 复核应拦截")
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
		if e := submitHazard(db, h.ID, []uint{1}, ""); e != nil {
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
