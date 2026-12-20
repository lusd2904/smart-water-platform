package httputil

import (
	"math"
	"net/http/httptest"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openHttputilTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:httputil_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试 SQLite 失败: %v", err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}, &model.Alarm{}); err != nil {
		t.Fatalf("迁移测试表失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func TestMathHelpers(t *testing.T) {
	if got := Round(3.14159, 2); got != 3.14 {
		t.Fatalf("Round(3.14159, 2) = %v, want 3.14", got)
	}
	if got := Round(3.6, 0); got != 4 {
		t.Fatalf("Round(3.6, 0) = %v, want 4", got)
	}
	if got := Round(3.6, -2); got != 4 {
		t.Fatalf("Round(3.6, -2) = %v, want 4", got)
	}
	if got := Round(-0.001, 2); got != 0 || math.Signbit(got) {
		t.Fatalf("Round(-0.001, 2) = %v (signbit=%v), want +0", got, math.Signbit(got))
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := Round(bad, 2); got != 0 {
			t.Fatalf("Round(%v, 2) = %v, want 0", bad, got)
		}
		if got := Round(bad, 0); got != 0 {
			t.Fatalf("Round(%v, 0) = %v, want 0", bad, got)
		}
	}
	if got := Round(12.34567, 400); got != 12.34567 {
		t.Fatalf("Round overflow places = %v, want 12.34567", got)
	}
	if got := Round1(1.26); got != 1.3 {
		t.Fatalf("Round1 = %v, want 1.3", got)
	}
	if got := Round2(1.234); got != 1.23 {
		t.Fatalf("Round2 = %v, want 1.23", got)
	}
	if got := Round3(1.2346); got != 1.235 {
		t.Fatalf("Round3 = %v, want 1.235", got)
	}
	if got := Round4(1.23456); got != 1.2346 {
		t.Fatalf("Round4 = %v, want 1.2346", got)
	}

	if got := Clamp(5, 1, 10); got != 5 {
		t.Fatalf("Clamp inside = %v", got)
	}
	if got := Clamp(-2, 1, 10); got != 1 {
		t.Fatalf("Clamp below = %v", got)
	}
	if got := Clamp(20, 1, 10); got != 10 {
		t.Fatalf("Clamp above = %v", got)
	}
	if got := Clamp(math.NaN(), 1, 10); got != 1 {
		t.Fatalf("Clamp NaN = %v, want 1", got)
	}
	if got := Clamp(5, 10, 1); got != 5 {
		t.Fatalf("Clamp reversed bounds = %v, want 5", got)
	}

	if got := SafeDiv(10, 4); got != 2.5 {
		t.Fatalf("SafeDiv(10,4) = %v", got)
	}
	if got := SafeDiv(10, 0); got != 0 {
		t.Fatalf("SafeDiv by zero = %v", got)
	}
	if got := SafeDiv(math.NaN(), 2); got != 0 {
		t.Fatalf("SafeDiv NaN num = %v", got)
	}
	if got := SafeDiv(2, math.Inf(1)); got != 0 {
		t.Fatalf("SafeDiv Inf den = %v", got)
	}
	if got := SafeDiv(math.Inf(1), 2); got != 0 {
		t.Fatalf("SafeDiv Inf num = %v", got)
	}
	if got := Pct(1, 3); got != 33.33 {
		t.Fatalf("Pct(1,3) = %v, want 33.33", got)
	}
	if got := Pct(1, 0); got != 0 {
		t.Fatalf("Pct(1,0) = %v, want 0", got)
	}
}

func TestPlantScopeAndOrgPrefix(t *testing.T) {
	db := openHttputilTestDB(t)
	db.Create(&model.Alarm{PlantID: 1, OrgPath: "/1/2/", Title: "a1"})
	db.Create(&model.Alarm{PlantID: 2, OrgPath: "/1/3/", Title: "a2"})

	if ApplyPlantScope(nil, "plant_id", []uint{1}) != nil {
		t.Fatal("nil db 应返回 nil")
	}
	if ApplyOrgPrefix(nil, "org_path", "/1/") != nil {
		t.Fatal("nil db 应返回 nil")
	}

	var cnt int64
	// 空 plantIDs 必须返回 0 条
	ApplyPlantScope(db.Model(&model.Alarm{}), "", nil).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("空 plantIDs 应命中 0 条，实际 %d", cnt)
	}
	// 非法列名必须 fail-closed 返回 0 条，防止 SQL 注入
	for _, badCol := range []string{"plant_id = 1 OR 1=1 --", "plant_id;DROP TABLE alarms", "1abc", "a.b.c", "plant id"} {
		cnt = -1
		ApplyPlantScope(db.Model(&model.Alarm{}), badCol, []uint{1, 2}).Count(&cnt)
		if cnt != 0 {
			t.Fatalf("非法列名 %q 应返回 0 条，实际 %d", badCol, cnt)
		}
		cnt = -1
		ApplyOrgPrefix(db.Model(&model.Alarm{}), badCol, "/1/").Count(&cnt)
		if cnt != 0 {
			t.Fatalf("非法列名 %q (org) 应返回 0 条，实际 %d", badCol, cnt)
		}
	}
	// 默认列名及正常筛选
	ApplyPlantScope(db.Model(&model.Alarm{}), "", []uint{1}).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("plant_id=1 应命中 1 条，实际 %d", cnt)
	}
	// 表别名.列名合法
	ApplyPlantScope(db.Table("alarms a"), "a.plant_id", []uint{1, 2}).Count(&cnt)
	if cnt != 2 {
		t.Fatalf("a.plant_id in [1,2] 应命中 2 条，实际 %d", cnt)
	}
	// 空 orgPath 必须返回 0 条
	ApplyOrgPrefix(db.Model(&model.Alarm{}), "", "  ").Count(&cnt)
	if cnt != 0 {
		t.Fatalf("空 orgPath 应命中 0 条，实际 %d", cnt)
	}
	ApplyOrgPrefix(db.Model(&model.Alarm{}), "", "/1/2/").Count(&cnt)
	if cnt != 1 {
		t.Fatalf("org_path=/1/2/ 应命中 1 条，实际 %d", cnt)
	}
	ApplyOrgPrefix(db.Model(&model.Alarm{}), "org_path", "/1/").Count(&cnt)
	if cnt != 2 {
		t.Fatalf("org_path=/1/ 应命中 2 条，实际 %d", cnt)
	}
}

func TestContainsPlantAndSortedPlantKey(t *testing.T) {
	if ContainsPlant(nil, 1) || ContainsPlant([]uint{2, 3}, 1) {
		t.Fatal("不应包含厂站 1")
	}
	if !ContainsPlant([]uint{3, 1, 2}, 1) {
		t.Fatal("应包含厂站 1")
	}
	if got := SortedPlantKey(nil); got != "none" {
		t.Fatalf("空切片 SortedPlantKey = %q, want none", got)
	}
	if got := SortedPlantKey([]uint{}); got != "none" {
		t.Fatalf("零长度切片 SortedPlantKey = %q, want none", got)
	}
	src := []uint{5, 2, 5, 1, 2, 9}
	if got := SortedPlantKey(src); got != "1,2,5,9" {
		t.Fatalf("SortedPlantKey = %q, want 1,2,5,9", got)
	}
	if src[0] != 5 {
		t.Fatalf("SortedPlantKey 不应修改原切片: %v", src)
	}
}

func TestParsePageParams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	makeCtx := func(rawQuery string) *gin.Context {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/items?"+rawQuery, nil)
		return c
	}

	if p, s, o := ParsePageParams(nil, 20, 100); p != 1 || s != 20 || o != 0 {
		t.Fatalf("nil ctx: got (%d,%d,%d)", p, s, o)
	}
	if p, s, o := ParsePageParams(makeCtx(""), 0, 0); p != 1 || s != 20 || o != 0 {
		t.Fatalf("default bounds: got (%d,%d,%d)", p, s, o)
	}
	if p, s, o := ParsePageParams(makeCtx("page=-3&pageSize=abc"), 15, 50); p != 1 || s != 15 || o != 0 {
		t.Fatalf("invalid params: got (%d,%d,%d)", p, s, o)
	}
	if p, s, o := ParsePageParams(makeCtx("page=3&pageSize=200"), 10, 50); p != 3 || s != 50 || o != 100 {
		t.Fatalf("clamp max: got (%d,%d,%d)", p, s, o)
	}
	if p, s, o := ParsePageParams(makeCtx("page=2&size=25"), 10, 50); p != 2 || s != 25 || o != 25 {
		t.Fatalf("size fallback: got (%d,%d,%d)", p, s, o)
	}
}

func TestResolveActor(t *testing.T) {
	db := openHttputilTestDB(t)
	user := model.User{Username: "alice", Name: "爱丽丝", OrgID: 9}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}

	if got := ResolveActor(nil, nil); got != (Actor{}) {
		t.Fatalf("nil/nil 应返回零值 Actor，实际 %+v", got)
	}
	sc := &mw.Scope{
		UserID:   user.ID,
		Role:     "admin",
		RootPath: "/1/9/",
		Org:      model.Org{Base: model.Base{ID: 9}, Path: "/1/9/"},
	}
	noDB := ResolveActor(nil, sc)
	if noDB.UserID != user.ID || noDB.Role != "admin" || noDB.OrgPath != "/1/9/" || noDB.Username != "" {
		t.Fatalf("nil db 解析异常: %+v", noDB)
	}
	full := ResolveActor(db, sc)
	if full.Username != "alice" || full.Name != "爱丽丝" || full.OrgID != 9 || full.OrgPath != "/1/9/" {
		t.Fatalf("完整解析异常: %+v", full)
	}
	scFallbackOrg := &mw.Scope{UserID: user.ID, Org: model.Org{Path: "/1/"}}
	fb := ResolveActor(db, scFallbackOrg)
	if fb.OrgID != 9 || !strings.HasPrefix(fb.OrgPath, "/1/") {
		t.Fatalf("OrgPath/OrgID 兜底异常: %+v", fb)
	}
}
