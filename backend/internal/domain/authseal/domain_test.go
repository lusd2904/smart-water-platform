package authseal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t81-auth-seal", func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func doJSON(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func seedSeal(t *testing.T, db *gorm.DB, plantID uint, suffix string) OrgSeal {
	t.Helper()
	seal := OrgSeal{
		PlantID:    plantID,
		SealCode:   "SEAL-" + suffix,
		SealName:   "测试印章-" + suffix,
		SealType:   SealTypeContract,
		CustodianA: "保管甲",
		CustodianB: "保管乙",
	}
	if err := CreateSeal(db, []uint{plantID}, &seal); err != nil {
		t.Fatal(err)
	}
	return seal
}

func TestPlantScopeIsolationAndEmptyScope(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 10}, Username: "op10", Name: "空范围用户"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "一厂操作员"}).Error; err != nil {
		t.Fatal(err)
	}

	s1 := seedSeal(t, db, 1, "P1")
	_ = seedSeal(t, db, 2, "P2")

	// ApplyPlantScope 空范围必须强制 1 = 0
	var count int64
	if err := httputil.ApplyPlantScope(db.Model(&OrgSeal{}), "plant_id", nil).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("empty plant scope leaked %d rows", count)
	}

	// 缺失 scope 查询与写入均返回 403
	rNil := newTestRouter(db, nil)
	if w := doJSON(t, rNil, http.MethodGet, "/api/biz/t81-auth-seal/seals", nil); w.Code != http.StatusForbidden {
		t.Fatalf("nil scope GET status=%d, want 403", w.Code)
	}
	if w := doJSON(t, rNil, http.MethodPost, "/api/biz/t81-auth-seal/seals", map[string]any{"plantId": 1}); w.Code != http.StatusForbidden {
		t.Fatalf("nil scope POST status=%d, want 403", w.Code)
	}

	// 非 admin 空范围：查询返回 200 空集，写入一律返回 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: nil})
	wList := doJSON(t, rEmpty, http.MethodGet, "/api/biz/t81-auth-seal/seals", nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("non-admin empty scope GET status=%d, want 200, body=%s", wList.Code, wList.Body.String())
	}
	var listResp struct {
		Data struct {
			List []OrgSeal `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("non-admin empty scope leaked %d rows", len(listResp.Data.List))
	}
	if w := doJSON(t, rEmpty, http.MethodPost, "/api/biz/t81-auth-seal/seals", map[string]any{
		"plantId": 1, "sealCode": "S-NO", "sealName": "无权印章", "sealType": SealTypeOfficial, "custodianA": "甲", "custodianB": "乙",
	}); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope POST seals status=%d, want 403", w.Code)
	}
	if w := doJSON(t, rEmpty, http.MethodPut, "/api/biz/t81-auth-seal/grants/1/approve", nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope PUT approve status=%d, want 403", w.Code)
	}
	if w := doJSON(t, rEmpty, http.MethodPut, "/api/biz/t81-auth-seal/freezes/1/unfreeze", map[string]any{"rectifyNote": "已整改"}); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope PUT unfreeze status=%d, want 403", w.Code)
	}

	// 仅授权厂站 1：查询厂站 2 返回 403，默认查询仅看到厂站 1
	rP1 := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rP1, http.MethodGet, "/api/biz/t81-auth-seal/seals?plantId=2", nil); w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant GET status=%d, want 403", w.Code)
	}
	wP1 := doJSON(t, rP1, http.MethodGet, "/api/biz/t81-auth-seal/seals", nil)
	if wP1.Code != http.StatusOK {
		t.Fatalf("plant 1 GET status=%d", wP1.Code)
	}
	var p1Resp struct {
		Data struct {
			List []OrgSeal `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wP1.Body.Bytes(), &p1Resp); err != nil {
		t.Fatal(err)
	}
	if len(p1Resp.Data.List) != 1 || p1Resp.Data.List[0].PlantID != 1 {
		t.Fatalf("plant 1 list mismatch: %+v", p1Resp.Data.List)
	}

	// 跨厂站关联印章（厂站 2 申请绑定厂站 1 的印章 s1）必须被拦截
	crossGrant := SealAuthGrant{
		PlantID:         2,
		SealID:          s1.ID,
		GrantNo:         "GR-CROSS-01",
		DocTitle:        "跨厂越权合同",
		MaxUses:         2,
		Applicant:       "越权申请人",
		ApplicantUserID: 11,
	}
	if err := CreateGrant(db, []uint{1, 2}, &crossGrant); err == nil {
		t.Fatal("cross-plant seal binding in grant was accepted")
	}

	// 跨厂站冻结（厂站 2 冻结厂站 1 印章 s1）必须被拦截
	crossFreeze := SealAuditFreeze{
		PlantID:        2,
		SealID:         s1.ID,
		FreezeNo:       "FRZ-CROSS-01",
		IssueType:      IssueTypeUnauthorized,
		Detail:         "跨厂站误冻结",
		Reporter:       "审计员",
		ReporterUserID: 12,
	}
	if err := CreateFreeze(db, []uint{1, 2}, &crossFreeze, time.Now().UTC()); err == nil {
		t.Fatal("cross-plant freeze was accepted")
	}

	// Admin 全范围可查看两个厂站
	rAdmin := newTestRouter(db, &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil})
	wAdmin := doJSON(t, rAdmin, http.MethodGet, "/api/biz/t81-auth-seal/seals", nil)
	if wAdmin.Code != http.StatusOK {
		t.Fatalf("admin GET status=%d", wAdmin.Code)
	}
	var adminResp struct {
		Data struct {
			List []OrgSeal `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wAdmin.Body.Bytes(), &adminResp); err != nil {
		t.Fatal(err)
	}
	if len(adminResp.Data.List) != 2 {
		t.Fatalf("admin should see 2 seals, got %d", len(adminResp.Data.List))
	}
}

func TestDualCustodianRejectsSameNameOrEmpty(t *testing.T) {
	db := openTestDB(t)
	cases := []struct {
		name string
		a, b string
	}{
		{"both_same_chinese", "张明", "张明"},
		{"case_and_space", "  Alice ", "aLiCe"},
		{"empty_a", "   ", "李华"},
		{"empty_b", "王强", ""},
	}
	for i, tc := range cases {
		s := OrgSeal{
			PlantID:    1,
			SealCode:   fmt.Sprintf("SEAL-BAD-%d", i),
			SealName:   "违规单人印章",
			SealType:   SealTypeOfficial,
			CustodianA: tc.a,
			CustodianB: tc.b,
		}
		if err := CreateSeal(db, []uint{1}, &s); err == nil {
			t.Fatalf("case %s: expected error for custodianA=%q custodianB=%q", tc.name, tc.a, tc.b)
		}
	}

	// 合法双人保管建档，强制 Status = 在管正常
	okSeal := OrgSeal{
		PlantID:    1,
		SealCode:   "SEAL-DUAL-OK",
		SealName:   "集团双管合同章",
		SealType:   SealTypeContract,
		CustodianA: " Alice ",
		CustodianB: " Bob ",
		Status:     SealStatusFrozen, // 传入伪造状态必须被服务端覆写
	}
	if err := CreateSeal(db, []uint{1}, &okSeal); err != nil {
		t.Fatalf("valid dual custodian failed: %v", err)
	}
	if okSeal.Status != SealStatusActive || okSeal.CustodianA != "Alice" || okSeal.CustodianB != "Bob" {
		t.Fatalf("unexpected created seal: %+v", okSeal)
	}
}

func TestConcurrentAtomicUseCountDeduction(t *testing.T) {
	db := openTestDB(t)
	seal := seedSeal(t, db, 1, "CONC")

	grant := SealAuthGrant{
		PlantID:         1,
		SealID:          seal.ID,
		GrantNo:         "GR-CONC-01",
		DocTitle:        "并发抢扣测试合同",
		MaxUses:         3,
		Applicant:       "申请人甲",
		ApplicantUserID: 201,
	}
	if err := CreateGrant(db, []uint{1}, &grant); err != nil {
		t.Fatal(err)
	}
	if grant.RemainingUses != 3 || grant.Status != GrantStatusPending {
		t.Fatalf("unexpected initial grant: %+v", grant)
	}

	// 未双签前用印必须失败
	preUse := SealUseLog{
		PlantID:        1,
		GrantID:        grant.ID,
		LogNo:          "LOG-PRE-APPROVE",
		UseCount:       1,
		DocHash:        "SHA256:PRE",
		Operator:       "用印员",
		OperatorUserID: 203,
	}
	if err := CreateUseLog(db, []uint{1}, &preUse, time.Now().UTC()); err == nil {
		t.Fatal("pending grant allowed use log")
	}

	// 异人双签生效
	if _, err := ApproveGrant(db, grant.ID, []uint{1}, "审批人乙", 202, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 尝试一次扣减超额次数（4 > 3）必须失败且不扣减
	overUse := SealUseLog{
		PlantID:        1,
		GrantID:        grant.ID,
		LogNo:          "LOG-OVER-4",
		UseCount:       4,
		DocHash:        "SHA256:OVER",
		Operator:       "用印员",
		OperatorUserID: 203,
	}
	if err := CreateUseLog(db, []uint{1}, &overUse, time.Now().UTC()); err == nil {
		t.Fatal("over-quota single use was accepted")
	}

	// 10 并发协程抢扣用印次数（每次扣 1，总限额 3），只能成功 3 次，绝不超次、绝不负值
	var wg sync.WaitGroup
	var okCount int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			logRow := SealUseLog{
				PlantID:        1,
				GrantID:        grant.ID,
				LogNo:          fmt.Sprintf("LOG-CONC-%02d", idx),
				UseCount:       1,
				DocHash:        fmt.Sprintf("SHA256:DOC-%02d", idx),
				Operator:       "监印员",
				OperatorUserID: 205,
			}
			if err := CreateUseLog(db, []uint{1}, &logRow, time.Now().UTC()); err == nil {
				atomic.AddInt32(&okCount, 1)
			}
		}(i)
	}
	wg.Wait()

	if okCount != 3 {
		t.Fatalf("concurrent use ok=%d, want 3", okCount)
	}

	var updated SealAuthGrant
	if err := db.First(&updated, grant.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.RemainingUses != 0 {
		t.Fatalf("remainingUses=%d, want 0 (must never be negative)", updated.RemainingUses)
	}
	if updated.Status != GrantStatusExhausted {
		t.Fatalf("grant status=%s, want %s", updated.Status, GrantStatusExhausted)
	}

	var logCount int64
	if err := db.Model(&SealUseLog{}).Where("grant_id = ?", grant.ID).Count(&logCount).Error; err != nil {
		t.Fatal(err)
	}
	if logCount != 3 {
		t.Fatalf("use log count=%d, want 3", logCount)
	}
}

func TestAuditFreezeBlocksUseAndMultipleFreezesRequireAllUnfrozen(t *testing.T) {
	db := openTestDB(t)
	seal := seedSeal(t, db, 1, "FRZ")

	// 建立并双签通过一份 5 次用印授权
	grant := SealAuthGrant{
		PlantID:         1,
		SealID:          seal.ID,
		GrantNo:         "GR-FRZ-01",
		DocTitle:        "正常授权文件",
		MaxUses:         5,
		Applicant:       "张三",
		ApplicantUserID: 301,
	}
	if err := CreateGrant(db, []uint{1}, &grant); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveGrant(db, grant.ID, []uint{1}, "李四", 302, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 再建一条待双签授权，验证冻结后也无法双签审批
	pendingGrant := SealAuthGrant{
		PlantID:         1,
		SealID:          seal.ID,
		GrantNo:         "GR-FRZ-02",
		DocTitle:        "待双签文件",
		MaxUses:         2,
		Applicant:       "张三",
		ApplicantUserID: 301,
	}
	if err := CreateGrant(db, []uint{1}, &pendingGrant); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	// 登记第 1 条冻结记录
	f1 := SealAuditFreeze{
		PlantID:        1,
		SealID:         seal.ID,
		FreezeNo:       "FRZ-01",
		IssueType:      IssueTypeUnauthorized,
		Detail:         "越权使用合同章",
		Reporter:       "AuditOne",
		ReporterUserID: 310,
	}
	if err := CreateFreeze(db, []uint{1}, &f1, now); err != nil {
		t.Fatal(err)
	}

	// 印章立即变为审计冻结
	var gotSeal OrgSeal
	if err := db.First(&gotSeal, seal.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSeal.Status != SealStatusFrozen {
		t.Fatalf("seal status=%s, want %s", gotSeal.Status, SealStatusFrozen)
	}

	// 审计冻结立刻阻断已授权用印
	blockedUse := SealUseLog{
		PlantID:        1,
		GrantID:        grant.ID,
		LogNo:          "LOG-BLOCKED-1",
		UseCount:       1,
		DocHash:        "SHA256:BLK1",
		Operator:       "用印员",
		OperatorUserID: 305,
	}
	err := CreateUseLog(db, []uint{1}, &blockedUse, now)
	if err == nil {
		t.Fatal("frozen seal allowed authorized use log")
	}
	var re requestError
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("expected 409 conflict on frozen use, got %v", err)
	}

	// 审计冻结阻断待双签审批
	if _, err := ApproveGrant(db, pendingGrant.ID, []uint{1}, "李四", 302, now); err == nil {
		t.Fatal("frozen seal allowed pending grant approval")
	}

	// 同一印章登记第 2 条冻结记录
	f2 := SealAuditFreeze{
		PlantID:        1,
		SealID:         seal.ID,
		FreezeNo:       "FRZ-02",
		IssueType:      IssueTypeBlankPage,
		Detail:         "发现空白页加盖印模",
		Reporter:       "AuditTwo",
		ReporterUserID: 311,
	}
	if err := CreateFreeze(db, []uint{1}, &f2, now); err != nil {
		t.Fatal(err)
	}

	// 仅解封第 1 条冻结记录 -> 印章必须依然保持审计冻结，不能误恢复在管正常
	if _, err := UnfreezeAudit(db, f1.ID, []uint{1}, "复核总监", 320, "已回收越权文件并通报批评", now); err != nil {
		t.Fatalf("unfreeze f1 failed: %v", err)
	}
	if err := db.First(&gotSeal, seal.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSeal.Status != SealStatusFrozen {
		t.Fatalf("seal was prematurely restored while f2 still pending: status=%s", gotSeal.Status)
	}
	// 此时用印仍须被阻断
	if err := CreateUseLog(db, []uint{1}, &blockedUse, now); err == nil {
		t.Fatal("seal with remaining pending freeze allowed use")
	}

	// 解封第 2 条冻结记录 -> 无待整改记录，印章自动恢复在管正常
	if _, err := UnfreezeAudit(db, f2.ID, []uint{1}, "复核总监", 320, "空白页已作废销毁并完成双人台账核验", now); err != nil {
		t.Fatalf("unfreeze f2 failed: %v", err)
	}
	if err := db.First(&gotSeal, seal.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSeal.Status != SealStatusActive {
		t.Fatalf("seal status=%s, want %s after all freezes cleared", gotSeal.Status, SealStatusActive)
	}

	// 恢复在管正常后，原已授权单可正常核定用印
	okUse := SealUseLog{
		PlantID:        1,
		GrantID:        grant.ID,
		LogNo:          "LOG-AFTER-UNFREEZE",
		UseCount:       2,
		DocHash:        "SHA256:OK2",
		Operator:       "用印员",
		OperatorUserID: 305,
	}
	if err := CreateUseLog(db, []uint{1}, &okUse, now); err != nil {
		t.Fatalf("use after full unfreeze failed: %v", err)
	}
	var afterGrant SealAuthGrant
	if err := db.First(&afterGrant, grant.ID).Error; err != nil {
		t.Fatal(err)
	}
	if afterGrant.RemainingUses != 3 || afterGrant.Status != GrantStatusApproved {
		t.Fatalf("unexpected grant after unfreeze use: %+v", afterGrant)
	}
}

func TestDistinctActorDualSignAndUnfreezeGuards(t *testing.T) {
	db := openTestDB(t)
	seal := seedSeal(t, db, 1, "DUAL")

	grant := SealAuthGrant{
		PlantID:         1,
		SealID:          seal.ID,
		GrantNo:         "GR-DUAL-01",
		DocTitle:        "异人双签门禁测试",
		MaxUses:         2,
		Applicant:       "Alice",
		ApplicantUserID: 401,
	}
	if err := CreateGrant(db, []uint{1}, &grant); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()

	// 1. ApproverUserID == 0 拒绝
	if _, err := ApproveGrant(db, grant.ID, []uint{1}, "Bob", 0, now); err == nil {
		t.Fatal("zero approverUserID was accepted")
	}
	// 2. 同 UserID 不同名 拒绝
	if _, err := ApproveGrant(db, grant.ID, []uint{1}, "Bob", 401, now); err == nil {
		t.Fatal("same approverUserID was accepted")
	}
	// 3. 不同 UserID 同名大小写+空格 拒绝
	if _, err := ApproveGrant(db, grant.ID, []uint{1}, "  aLiCe ", 499, now); err == nil {
		t.Fatal("same name case-insensitive was accepted")
	}

	// 4. 合法异人 8 协程并发双签，仅 1 次成功
	var wg sync.WaitGroup
	var okApprove int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ApproveGrant(db, grant.ID, []uint{1}, "Bob", 402, now); err == nil {
				atomic.AddInt32(&okApprove, 1)
			}
		}()
	}
	wg.Wait()
	if okApprove != 1 {
		t.Fatalf("concurrent approve ok=%d, want 1", okApprove)
	}

	// 审计冻结异人解封门禁测试
	frz := SealAuditFreeze{
		PlantID:        1,
		SealID:         seal.ID,
		FreezeNo:       "FRZ-DUAL-01",
		IssueType:      IssueTypeDualMissing,
		Detail:         "缺少B角双管签字",
		Reporter:       "Carol",
		ReporterUserID: 501,
	}
	if err := CreateFreeze(db, []uint{1}, &frz, now); err != nil {
		t.Fatal(err)
	}

	// 空整改说明拒绝
	if _, err := UnfreezeAudit(db, frz.ID, []uint{1}, "Dave", 502, "   ", now); err == nil {
		t.Fatal("empty rectifyNote was accepted")
	}
	// UnfreezerUserID == 0 拒绝
	if _, err := UnfreezeAudit(db, frz.ID, []uint{1}, "Dave", 0, "已整改", now); err == nil {
		t.Fatal("zero unfreezerUserID was accepted")
	}
	// 同 UserID 拒绝
	if _, err := UnfreezeAudit(db, frz.ID, []uint{1}, "Dave", 501, "已整改", now); err == nil {
		t.Fatal("same unfreezerUserID was accepted")
	}
	// 同名大小写/空格 拒绝
	if _, err := UnfreezeAudit(db, frz.ID, []uint{1}, "  CAROL ", 599, "已整改", now); err == nil {
		t.Fatal("same unfreezer name case-insensitive was accepted")
	}
	// 合法异人解封成功
	unfrozen, err := UnfreezeAudit(db, frz.ID, []uint{1}, "Dave", 502, "已补齐双人保管交接台账并复验合格", now)
	if err != nil {
		t.Fatalf("valid unfreeze failed: %v", err)
	}
	if unfrozen.Status != FreezeStatusUnfrozen || unfrozen.UnfreezerUserID != 502 || unfrozen.UnfrozenAt == nil {
		t.Fatalf("unexpected unfrozen record: %+v", unfrozen)
	}
}

func TestFutureTimeAndDTOAntiForgery(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 601}, Username: "u601", Name: "真实申请人"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 602}, Username: "u602", Name: "真实审批人"}).Error; err != nil {
		t.Fatal(err)
	}
	seal := seedSeal(t, db, 1, "FORGE")
	now := time.Now().UTC()
	future := now.Add(2 * time.Minute)

	// Engine 层直接传入未来 UsedAt (> now + 1m) 拒绝
	grant := SealAuthGrant{
		PlantID:         1,
		SealID:          seal.ID,
		GrantNo:         "GR-FUT-01",
		DocTitle:        "测试文件",
		MaxUses:         3,
		Applicant:       "真实申请人",
		ApplicantUserID: 601,
	}
	if err := CreateGrant(db, []uint{1}, &grant); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveGrant(db, grant.ID, []uint{1}, "真实审批人", 602, now); err != nil {
		t.Fatal(err)
	}
	futureUse := SealUseLog{
		PlantID:        1,
		GrantID:        grant.ID,
		LogNo:          "LOG-FUT-01",
		UseCount:       1,
		DocHash:        "SHA256:FUT",
		UsedAt:         &future,
		Operator:       "真实申请人",
		OperatorUserID: 601,
	}
	if err := CreateUseLog(db, []uint{1}, &futureUse, now); err == nil {
		t.Fatal("future usedAt was accepted by engine")
	}

	// Engine 层直接传入未来 OccurredAt (> now + 1m) 拒绝
	futureFreeze := SealAuditFreeze{
		PlantID:        1,
		SealID:         seal.ID,
		FreezeNo:       "FRZ-FUT-01",
		IssueType:      IssueTypeUnauthorized,
		Detail:         "未来时间测试",
		OccurredAt:     &future,
		Reporter:       "真实申请人",
		ReporterUserID: 601,
	}
	if err := CreateFreeze(db, []uint{1}, &futureFreeze, now); err == nil {
		t.Fatal("future occurredAt was accepted by engine")
	}

	// HTTP 层伪造 DTO 字段测试：POST /grants
	rApplicant := newTestRouter(db, &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{1}})
	wGrant := doJSON(t, rApplicant, http.MethodPost, "/api/biz/t81-auth-seal/grants", map[string]any{
		"id":              8888,
		"plantId":         1,
		"sealId":          seal.ID,
		"grantNo":         "GR-DTO-01",
		"docTitle":        "DTO防伪造测试文件",
		"maxUses":         4,
		"remainingUses":   999,
		"status":          GrantStatusApproved,
		"applicant":       "伪造申请人",
		"applicantUserId": 999,
		"approver":        "伪造审批人",
		"approverUserId":  998,
	})
	if wGrant.Code != http.StatusOK {
		t.Fatalf("POST /grants failed: status=%d body=%s", wGrant.Code, wGrant.Body.String())
	}
	var gotGrant SealAuthGrant
	if err := db.Where("grant_no = ?", "GR-DTO-01").First(&gotGrant).Error; err != nil {
		t.Fatal(err)
	}
	if gotGrant.ID == 8888 || gotGrant.RemainingUses != 4 || gotGrant.Status != GrantStatusPending ||
		gotGrant.ApplicantUserID != 601 || gotGrant.Applicant != "真实申请人" || gotGrant.ApproverUserID != 0 {
		t.Fatalf("grant DTO forgery not stripped: %+v", gotGrant)
	}

	// HTTP 层伪造 UsedAt 与 Operator：POST /use-logs（服务端覆写为当前 UTC 与真实操作人）
	wUse := doJSON(t, rApplicant, http.MethodPost, "/api/biz/t81-auth-seal/use-logs", map[string]any{
		"id":             7777,
		"plantId":        1,
		"grantId":        grant.ID,
		"logNo":          "LOG-DTO-01",
		"useCount":       1,
		"docHash":        "SHA256:DTO1",
		"usedAt":         time.Now().Add(48 * time.Hour).Format(time.RFC3339),
		"operator":       "伪造监印员",
		"operatorUserId": 999,
	})
	if wUse.Code != http.StatusOK {
		t.Fatalf("POST /use-logs failed: status=%d body=%s", wUse.Code, wUse.Body.String())
	}
	var gotUse SealUseLog
	if err := db.Where("log_no = ?", "LOG-DTO-01").First(&gotUse).Error; err != nil {
		t.Fatal(err)
	}
	if gotUse.ID == 7777 || gotUse.OperatorUserID != 601 || gotUse.Operator != "真实申请人" ||
		gotUse.UsedAt == nil || gotUse.UsedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("use log DTO forgery not stripped: %+v", gotUse)
	}

	// HTTP 层伪造 OccurredAt / Status / Unfreezer：POST /freezes
	wFrz := doJSON(t, rApplicant, http.MethodPost, "/api/biz/t81-auth-seal/freezes", map[string]any{
		"id":              6666,
		"plantId":         1,
		"sealId":          seal.ID,
		"freezeNo":        "FRZ-DTO-01",
		"issueType":       IssueTypeBlankPage,
		"detail":          "DTO伪造冻结字段测试",
		"occurredAt":      time.Now().Add(48 * time.Hour).Format(time.RFC3339),
		"status":          FreezeStatusUnfrozen,
		"reporter":        "伪造上报人",
		"reporterUserId":  999,
		"unfreezer":       "伪造解封人",
		"unfreezerUserId": 998,
	})
	if wFrz.Code != http.StatusOK {
		t.Fatalf("POST /freezes failed: status=%d body=%s", wFrz.Code, wFrz.Body.String())
	}
	var gotFrz SealAuditFreeze
	if err := db.Where("freeze_no = ?", "FRZ-DTO-01").First(&gotFrz).Error; err != nil {
		t.Fatal(err)
	}
	if gotFrz.ID == 6666 || gotFrz.Status != FreezeStatusPending || gotFrz.ReporterUserID != 601 ||
		gotFrz.Reporter != "真实申请人" || gotFrz.UnfreezerUserID != 0 ||
		gotFrz.OccurredAt == nil || gotFrz.OccurredAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("freeze DTO forgery not stripped: %+v", gotFrz)
	}
}

func TestDemoDataIdempotent(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "清源一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "清源二厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	checks := []struct {
		model any
		want  int64
	}{
		{&OrgSeal{}, 4},
		{&SealAuthGrant{}, 4},
		{&SealUseLog{}, 2},
		{&SealAuditFreeze{}, 2},
	}
	for _, tc := range checks {
		var n int64
		if err := db.Model(tc.model).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != tc.want {
			t.Fatalf("%T count=%d, want %d", tc.model, n, tc.want)
		}
	}
}

func TestUnfreezeCurrentReadConcurrentFreezeUnicodeAndEmptyScopePriority(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 701}, Username: "u701", Name: "审计专员"}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 中文 50 字（150 字节 > 128 字节，但 50 字符 <= 128 字符）建档与建授权单不得被误拦截
	cn50 := strings.Repeat("水", 50)
	longSeal := OrgSeal{
		PlantID:    1,
		SealCode:   "SEAL-UTF8-50",
		SealName:   cn50,
		SealType:   SealTypeOfficial,
		CustodianA: strings.Repeat("甲", 30),
		CustodianB: strings.Repeat("乙", 30),
	}
	if err := CreateSeal(db, []uint{1}, &longSeal); err != nil {
		t.Fatalf("50-rune Chinese SealName should be accepted, got: %v", err)
	}
	longGrant := SealAuthGrant{
		PlantID:         1,
		SealID:          longSeal.ID,
		GrantNo:         "GR-UTF8-50",
		DocTitle:        strings.Repeat("合", 100),
		MaxUses:         2,
		Applicant:       "申请人",
		ApplicantUserID: 701,
	}
	if err := CreateGrant(db, []uint{1}, &longGrant); err != nil {
		t.Fatalf("100-rune Chinese DocTitle should be accepted, got: %v", err)
	}

	// 2. sameActorStrict 遇任一 id == 0 返回 true (fail-closed)
	if !sameActorStrict(0, 701, "Alice", "Bob") || !sameActorStrict(701, 0, "Alice", "Bob") || !sameActorStrict(0, 0, "Alice", "Bob") {
		t.Fatal("sameActorStrict must fail-closed when either actor ID is 0")
	}

	// 3. UnfreezeAudit 事务内当前锁定读防误解封：并发解封与新增冻结后，印章状态必须与实际未解封记录数严格一致
	now := time.Now().UTC()
	f1 := SealAuditFreeze{
		PlantID: 1, SealID: longSeal.ID, FreezeNo: "FRZ-CURR-1",
		IssueType: IssueTypeUnauthorized, Detail: "首次违规",
		Reporter: "审计甲", ReporterUserID: 711,
	}
	if err := CreateFreeze(db, []uint{1}, &f1, now); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = UnfreezeAudit(db, f1.ID, []uint{1}, "复核乙", 712, "整改完毕", now)
	}()
	go func() {
		defer wg.Done()
		f2 := SealAuditFreeze{
			PlantID: 1, SealID: longSeal.ID, FreezeNo: "FRZ-CURR-2",
			IssueType: IssueTypeBlankPage, Detail: "并发新增违规",
			Reporter: "审计丙", ReporterUserID: 713,
		}
		_ = CreateFreeze(db, []uint{1}, &f2, now)
	}()
	wg.Wait()

	var pendingCnt int64
	if err := db.Model(&SealAuditFreeze{}).Where("seal_id = ? AND status = ?", longSeal.ID, FreezeStatusPending).Count(&pendingCnt).Error; err != nil {
		t.Fatal(err)
	}
	var sealAfter OrgSeal
	if err := db.First(&sealAfter, longSeal.ID).Error; err != nil {
		t.Fatal(err)
	}
	if pendingCnt > 0 && sealAfter.Status != SealStatusFrozen {
		t.Fatalf("seal prematurely unfrozen while %d pending freezes exist: status=%s", pendingCnt, sealAfter.Status)
	}
	if pendingCnt == 0 && sealAfter.Status != SealStatusActive {
		t.Fatalf("seal should be active when no pending freeze exists: status=%s", sealAfter.Status)
	}

	// 4. Handler 层：uid == 0 被拒绝；空范围写入口优先返回 403（早于 bindJSON / parseID）
	rZero := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{1}})
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/biz/t81-auth-seal/seals", map[string]any{"plantId": 1, "sealCode": "S0", "sealName": "章", "sealType": SealTypeOfficial, "custodianA": "甲", "custodianB": "乙"}},
		{http.MethodPost, "/api/biz/t81-auth-seal/grants", map[string]any{"plantId": 1, "sealId": longSeal.ID, "grantNo": "G0", "docTitle": "文", "maxUses": 1}},
		{http.MethodPut, "/api/biz/t81-auth-seal/grants/1/approve", map[string]any{}},
		{http.MethodPut, "/api/biz/t81-auth-seal/freezes/1/unfreeze", map[string]any{"rectifyNote": "整改"}},
	} {
		if w := doJSON(t, rZero, tc.method, tc.path, tc.body); w.Code != http.StatusBadRequest {
			t.Fatalf("uid==0 %s %s expected 400, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	rEmpty := newTestRouter(db, &mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{}})
	for _, tc := range []struct {
		method string
		path   string
		raw    string
	}{
		{http.MethodPost, "/api/biz/t81-auth-seal/seals", `{bad-json`},
		{http.MethodPost, "/api/biz/t81-auth-seal/grants", `{bad-json`},
		{http.MethodPost, "/api/biz/t81-auth-seal/use-logs", `{bad-json`},
		{http.MethodPost, "/api/biz/t81-auth-seal/freezes", `{bad-json`},
		{http.MethodPut, "/api/biz/t81-auth-seal/grants/abc/approve", `{}`},
		{http.MethodPut, "/api/biz/t81-auth-seal/freezes/abc/unfreeze", `{bad-json`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope priority %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
