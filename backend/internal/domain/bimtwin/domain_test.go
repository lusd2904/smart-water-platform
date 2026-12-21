package bimtwin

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
	db, e := gorm.Open(sqlite.Open("file:bimtwin_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestWeightedScoreOverridesClientAndGatesRelease(t *testing.T) {
	db := testDB(t)
	m := BimModel{PlantID: 1, ModelCode: "M", VersionTag: "1", Status: "草稿"}
	db.Create(&m)
	check := HandoverCheck{PlantID: 1, ModelID: m.ID, CheckNo: "C1", GeometryScore: 80, AttributeScore: 80, CodingScore: 80, TotalScore: 100, Passed: true}
	if e := createCheck(db, &check); e != nil {
		t.Fatal(e)
	}
	if check.TotalScore != 80 || check.Passed {
		t.Fatalf("客户端分数被信任: %+v", check)
	}
	r := ChangeRelease{PlantID: 1, ModelID: m.ID, ReleaseNo: "R1"}
	if e := createRelease(db, &r); e == nil {
		t.Fatal("不合格模型不得创建发布单")
	}
}
func TestCheckRejectsEngineFutureTime(t *testing.T) {
	db := testDB(t)
	m := BimModel{PlantID: 1, ModelCode: "M", VersionTag: "1"}
	db.Create(&m)
	future := time.Now().Add(2 * time.Minute)
	e := createCheck(db, &HandoverCheck{PlantID: 1, ModelID: m.ID, CheckNo: "CF", GeometryScore: 99, AttributeScore: 99, CodingScore: 99, CheckedAt: &future})
	var re requestError
	if !errors.As(e, &re) || re.code != 400 {
		t.Fatalf("未来时间未拒绝: %v", e)
	}
}
func TestHTTPCheckReplacesForgedFutureAndAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.User{Base: model.Base{ID: 301}, Username: "checker301", Name: "质检员甲"})
	m := BimModel{PlantID: 1, ModelCode: "M", VersionTag: "1"}
	db.Create(&m)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 301, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t74-bim-twin"), db)
	future := time.Now().Add(24 * time.Hour)
	body, _ := json.Marshal(gin.H{"plantId": 1, "modelId": m.ID, "checkNo": "C-HTTP", "geometryScore": 99, "attributeScore": 99, "codingScore": 99, "checkedAt": future})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/biz/t74-bim-twin/checks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	var got HandoverCheck
	db.Where("check_no = ?", "C-HTTP").First(&got)
	if got.CheckedAt == nil || got.CheckedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("时间未覆盖: %v", got.CheckedAt)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/models?plantId=2", nil)
	c.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	if _, e := (&Handler{DB: db}).query(c, &BimModel{}); e == nil {
		t.Fatal("跨厂站应返回 403")
	}
	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Request = httptest.NewRequest("GET", "/models", nil)
	c2.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: nil})
	if _, e := (&Handler{DB: db}).query(c2, &BimModel{}); e == nil {
		t.Fatal("non-admin 空范围应返回 403")
	}
}
func TestAssetLinkDuplicateAndDifferentActorReview(t *testing.T) {
	db := testDB(t)
	m := BimModel{PlantID: 1, ModelCode: "M", VersionTag: "1"}
	db.Create(&m)
	a := AssetLink{PlantID: 1, ModelID: m.ID, ElementCode: "E1", AssetCode: "A1", AssetType: "设备", Creator: "张三", CreatorUserID: 11}
	if e := createAssetLink(db, &a); e != nil {
		t.Fatal(e)
	}
	dup := AssetLink{PlantID: 1, ModelID: m.ID, ElementCode: "E1", AssetCode: "A2", AssetType: "设备"}
	if e := createAssetLink(db, &dup); e == nil {
		t.Fatal("重复构件编码未拦截")
	}
	if e := reviewAssetLink(db, a.ID, []uint{1}, "张三", 99); e == nil {
		t.Fatal("同名复核人未拦截")
	}
	if e := reviewAssetLink(db, a.ID, []uint{1}, "李四", 12); e != nil {
		t.Fatal(e)
	}
	var got AssetLink
	db.First(&got, a.ID)
	if got.Status != "已生效" || got.ReviewerUserID != 12 {
		t.Fatalf("复核失败: %+v", got)
	}
}
func TestConcurrentReleaseArchivesOldVersionAtomically(t *testing.T) {
	db := testDB(t)
	old := BimModel{PlantID: 1, ModelCode: "M", VersionTag: "1", Status: "已发布"}
	next := BimModel{PlantID: 1, ModelCode: "M", VersionTag: "2", Status: "草稿"}
	db.Create(&old)
	db.Create(&next)
	now := time.Now()
	db.Create(&HandoverCheck{PlantID: 1, ModelID: next.ID, CheckNo: "PASS", Passed: true, TotalScore: 95, CheckedAt: &now})
	r := ChangeRelease{PlantID: 1, ModelID: next.ID, ReleaseNo: "R2", Proposer: "甲", ProposerUserID: 10}
	if e := createRelease(db, &r); e != nil {
		t.Fatal(e)
	}
	if e := approveRelease(db, r.ID, []uint{1}, "甲", 99); e == nil {
		t.Fatal("申请人本人不得批准")
	}
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for _, actor := range []struct {
		id   uint
		name string
	}{{20, "乙"}, {30, "丙"}} {
		wg.Add(1)
		go func(id uint, name string) {
			defer wg.Done()
			if approveRelease(db, r.ID, []uint{1}, name, id) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(actor.id, actor.name)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("并发批准成功数=%d", success)
	}
	db.First(&old, old.ID)
	db.First(&next, next.ID)
	if old.Status != "已归档" || next.Status != "已发布" || next.PublishedAt == nil {
		t.Fatalf("升版状态非原子完成: old=%+v next=%+v", old, next)
	}
}
func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "厂站一", ShortName: "一号厂"})
	db.Create(&model.Plant{OrgID: 2, Name: "厂站二", ShortName: "二号厂"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&BimModel{}, &HandoverCheck{}, &AssetLink{}, &ChangeRelease{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil || n != 2 {
			t.Fatalf("%T count=%d err=%v", m, n, e)
		}
	}
}
