package dataprivacy

import (
	"fmt"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:dp_%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func setupReq(t *testing.T, db *gorm.DB, pid uint, level string, pii bool, mask string, quota int) ShareRequest {
	t.Helper()
	cat := DataCatalog{PlantID: pid, CatalogCode: fmt.Sprintf("C%d", pid), DatasetName: "数据集", SecLevel: level, HasPII: pii}
	if e := db.Create(&cat).Error; e != nil {
		t.Fatal(e)
	}
	r := ShareRequest{PlantID: pid, CatalogID: cat.ID, ReqNo: fmt.Sprintf("R%d", pid), ConsumerName: "消费者", Purpose: "统计分析", MaskRule: mask, MaxCalls: quota, Applicant: "alice", Status: "待审批"}
	if e := db.Create(&r).Error; e != nil {
		t.Fatal(e)
	}
	return r
}
func TestShareGatesAndApproval(t *testing.T) {
	db := testDB(t)
	var cat DataCatalog
	db.Create(&cat)
	if e := validateRequest(ShareRequest{MaxCalls: 2}, DataCatalog{SecLevel: "核心数据"}); e == nil {
		t.Fatal("核心数据被放行")
	}
	for _, c := range []DataCatalog{{SecLevel: "重要数据"}, {SecLevel: "一般数据", HasPII: true}} {
		if e := validateRequest(ShareRequest{MaxCalls: 1}, c); e == nil {
			t.Fatal("缺少脱敏策略被放行")
		}
	}
	r := setupReq(t, db, 1, "重要数据", false, "字段掩码", 3)
	if e := approve(db, r.ID, "ALICE", []uint{1}); e == nil {
		t.Fatal("同人审批被放行")
	}
	if e := approve(db, r.ID, "bob", []uint{2}); e == nil {
		t.Fatal("跨厂站审批被放行")
	}
	if e := approve(db, r.ID, "bob", []uint{1}); e != nil {
		t.Fatal(e)
	}
	var tok ShareToken
	if e := db.Where("req_id = ?", r.ID).First(&tok).Error; e != nil {
		t.Fatal(e)
	}
	if tok.Status != "生效中" || tok.UsedCalls != 0 || len(tok.TokenCode) > 64 || tok.TokenCode[:4] != "****" {
		t.Fatalf("令牌字段不正确: %+v", tok)
	}
	if err := consume(db, tok.ID, "other-plant", []uint{2}); err == nil {
		t.Fatal("跨厂站令牌调用被放行")
	}
}
func TestConcurrentQuotaAndRevocation(t *testing.T) {
	db := testDB(t)
	r := setupReq(t, db, 1, "一般数据", false, "", 7)
	if e := approve(db, r.ID, "bob", []uint{1}); e != nil {
		t.Fatal(e)
	}
	var tok ShareToken
	db.Where("req_id = ?", r.ID).First(&tok)
	var wg sync.WaitGroup
	var successes int
	var mu sync.Mutex
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if consume(db, tok.ID, "client", []uint{1}) == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 7 {
		t.Fatalf("成功调用=%d, want 7", successes)
	}
	var got ShareToken
	db.First(&got, tok.ID)
	if got.UsedCalls != 7 || got.Status != "已耗尽" {
		t.Fatalf("配额超限或状态错误: %+v", got)
	}
	var logs int64
	db.Model(&ShareAuditLog{}).Count(&logs)
	if logs != 7 {
		t.Fatalf("审计记录=%d, want 7", logs)
	}
	if e := consume(db, tok.ID, "client", []uint{1}); e == nil {
		t.Fatal("耗尽令牌仍可调用")
	}
}
func TestRevokeBlocksConsume(t *testing.T) {
	db := testDB(t)
	r := setupReq(t, db, 1, "一般数据", false, "", 2)
	if e := approve(db, r.ID, "bob", []uint{1}); e != nil {
		t.Fatal(e)
	}
	var tok ShareToken
	db.Where("req_id = ?", r.ID).First(&tok)
	if e := db.Model(&ShareToken{}).Where("id=? AND status=?", tok.ID, "生效中").Update("status", "已吊销").Error; e != nil {
		t.Fatal(e)
	}
	if e := consume(db, tok.ID, "client", []uint{1}); e == nil {
		t.Fatal("吊销后仍可调用")
	}
}
func TestScopeAndDemoFailClosed(t *testing.T) {
	db := testDB(t)
	if _, ok := resolvePlantIDs(&mw.Scope{Role: "user", PlantIDs: nil}, db); ok {
		t.Fatal("non-admin nil scope was allowed")
	}
	if _, ok := resolvePlantIDs(&mw.Scope{Role: "admin", PlantIDs: []uint{}}, db); ok {
		t.Fatal("admin empty scope was allowed")
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&model.Plant{Name: "测试厂站"}).Error; e != nil {
		t.Fatal(e)
	}
	if _, ok := resolvePlantIDs(&mw.Scope{Role: "ADMIN", PlantIDs: nil}, db); !ok {
		t.Fatal("admin nil scope did not fall back")
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	db.Model(&DataCatalog{}).Count(&n)
	if n != 1 {
		t.Fatalf("重复播种: %d", n)
	}
	var req ShareRequest
	db.First(&req)
	if req.ApprovedAt == nil || req.ApprovedAt.IsZero() {
		t.Fatal("审批日期无效")
	}
}
func TestSameUserSpoofedNameAndRevokeHandler(t *testing.T) {
	db := testDB(t)
	r := setupReq(t, db, 1, "一般数据", false, "", 2)
	if err := db.Model(&ShareRequest{}).Where("id = ?", r.ID).Update("applicant_user_id", 101).Error; err != nil {
		t.Fatal(err)
	}
	if err := approveByActor(db, r.ID, "其他姓名", 101, []uint{1}); err == nil {
		t.Fatal("same user spoofed name approved share request")
	}
	if err := approveByActor(db, r.ID, "安全管理员", 102, []uint{1}); err != nil {
		t.Fatal(err)
	}
	var tok ShareToken
	if err := db.Where("req_id = ?", r.ID).First(&tok).Error; err != nil {
		t.Fatal(err)
	}
	if err := consume(db, tok.ID, "client", []uint{}); err == nil {
		t.Fatal("empty plant scope consumed token")
	}
	if err := approveByActor(db, r.ID, "third", 103, []uint{}); err == nil {
		t.Fatal("empty plant scope approved request")
	}
}
