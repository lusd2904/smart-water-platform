package envdischarge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	"gorm.io/gorm/clause"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func setupRouter(db *gorm.DB, scopeFn func(*gin.Context) *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := scopeFn(c); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/biz/t84-env-discharge"), db)
	return r
}

func seedQuota(t *testing.T, db *gorm.DB, plantID uint, permitNo, pollutant string, limitTon, concLimit float64, validUntil time.Time) PermitQuota {
	t.Helper()
	vu := validUntil.UTC()
	q := PermitQuota{
		PlantID:      plantID,
		PermitNo:     permitNo,
		Pollutant:    pollutant,
		Year:         2026,
		LimitTon:     limitTon,
		ConcLimitMgL: concLimit,
		ValidUntil:   &vu,
	}
	if err := CreateQuota(db, &q, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return q
}

func doJSON(r *gin.Engine, method, url string, payload any) *httptest.ResponseRecorder {
	var body []byte
	if payload != nil {
		body, _ = json.Marshal(payload)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, url, bytes.NewReader(body))
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	r.ServeHTTP(w, req)
	return w
}

func TestEmptyPlantIDsWrite403EmptySliceAndScopeIsolation(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一污水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二污水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "操作员甲"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 102}, Username: "op2", Name: "验收员乙"}).Error

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// 0. 缺失 scope（sc == nil）：全部读列表（含携带非法 query 参数）与写接口必须直接返 HTTP 403
	curScope = nil
	for _, path := range []string{"/quotas", "/samples", "/rectifies", "/unlocks", "/quotas?plantId=abc"} {
		w := doJSON(r, http.MethodGet, "/biz/t84-env-discharge"+path, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("nil scope GET %s expected 403, got %d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 1. 非 admin 空 PlantIDs：所有列表接口返回 200 且 list 为空切片 []（非 null）
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil}
	for _, path := range []string{"/quotas", "/samples", "/rectifies", "/unlocks"} {
		w := doJSON(r, http.MethodGet, "/biz/t84-env-discharge"+path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d body=%s", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s must encode empty slice [], got %s", path, w.Body.String())
		}
	}

	// 2. 空 PlantIDs 所有写接口（POST/PUT）一律返回 403（优先拦截，即使 uid==0）
	curScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: nil}
	vu := time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339)
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/quotas", map[string]any{"plantId": 1, "permitNo": "PM-1", "pollutant": "COD", "year": 2026, "limitTon": 10, "concLimitMgL": 50, "validUntil": vu}},
		{http.MethodPost, "/samples", map[string]any{"plantId": 1, "quotaId": 1, "sampleNo": "SP-1", "flowM3": 1000, "concMgL": 20}},
		{http.MethodPost, "/rectifies", map[string]any{"plantId": 1, "quotaId": 1, "orderNo": "RC-1", "rootCause": "原因", "actionPlan": "方案"}},
		{http.MethodPut, "/rectifies/1/verify", nil},
		{http.MethodPost, "/unlocks", map[string]any{"plantId": 1, "quotaId": 1, "reqNo": "ULK-1"}},
		{http.MethodPut, "/unlocks/1/approve", nil},
		{http.MethodPut, "/unlocks/1/reject", map[string]any{"remark": "退回"}},
	}
	for _, tc := range writeCases {
		w := doJSON(r, tc.method, "/biz/t84-env-discharge"+tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. 厂站隔离：厂站 1 用户不可见厂站 2、显式查 plantId=2 返 403、跨厂外键关联失败
	q1 := seedQuota(t, db, 1, "PM-SCOPE-1", PollutantCOD, 50, 50, time.Now().UTC().Add(30*24*time.Hour))
	q2 := seedQuota(t, db, 2, "PM-SCOPE-2", PollutantCOD, 50, 50, time.Now().UTC().Add(30*24*time.Hour))

	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	w := doJSON(r, http.MethodGet, "/biz/t84-env-discharge/quotas?plantId=2", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant query expected 403, got %d", w.Code)
	}
	w = doJSON(r, http.MethodGet, "/biz/t84-env-discharge/quotas", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET quotas status=%d", w.Code)
	}
	var listResp struct {
		Data struct {
			List []PermitQuota `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].ID != q1.ID {
		t.Fatalf("expected only plant 1 quota, got %+v", listResp.Data.List)
	}

	// 跨厂外键：厂站 1 提交关联 q2 (plant 2) 的监测或整改必须失败
	crossSample := DischargeSample{
		PlantID: 1, QuotaID: q2.ID, SampleNo: "SP-CROSS", FlowM3: 1000, ConcMgL: 20,
		Sampler: "操作员甲", SamplerUserID: 101,
	}
	if err := CreateSample(db, &crossSample, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross plant sample must fail")
	}
	crossRect := RectifyOrder{
		PlantID: 1, QuotaID: q2.ID, OrderNo: "RC-CROSS", RootCause: "r", ActionPlan: "a",
		Creator: "操作员甲", CreatorUserID: 101,
	}
	if err := CreateRectify(db, &crossRect, []uint{1}); err == nil {
		t.Fatal("cross plant rectify must fail")
	}

	// 4. admin 空 PlantIDs 返回全量厂站数据
	curScope = &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil}
	w = doJSON(r, http.MethodGet, "/biz/t84-env-discharge/quotas", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET quotas status=%d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if len(listResp.Data.List) != 2 {
		t.Fatalf("admin expected 2 quotas, got %d", len(listResp.Data.List))
	}
}

func TestWriteReadbackIgnoresBadPlantIdQueryParam(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一污水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 201}, Username: "u_locker", Name: "锁排监测员"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 202}, Username: "u_creator", Name: "整改发起人"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 203}, Username: "u_verifier", Name: "整改验收人"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 204}, Username: "u_sampler", Name: "复测采样人"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 205}, Username: "u_approver", Name: "解锁核准人"}).Error

	now := time.Now().UTC()
	q := seedQuota(t, db, 1, "PM-QUERY-1", PollutantNH3, 20, 5.0, now.Add(30*24*time.Hour))

	// 1. 触发超标红牌锁排
	tLock := now.Add(-10 * time.Minute)
	spEx := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-Q-EX", FlowM3: 10000, ConcMgL: 8.0,
		SampledAt: &tLock, Sampler: "锁排监测员", SamplerUserID: 201,
	}
	if err := CreateSample(db, &spEx, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 2. 创建整改单并通过 PUT ?plantId=abc 验收闭环（严禁受 URL query 干扰！）
	rc := RectifyOrder{
		PlantID: 1, QuotaID: q.ID, OrderNo: "RC-Q-1", RootCause: "加药不足", ActionPlan: "补加碳源",
		Creator: "整改发起人", CreatorUserID: 202,
	}
	if err := CreateRectify(db, &rc, []uint{1}); err != nil {
		t.Fatal(err)
	}

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	curScope = &mw.Scope{UserID: 203, Role: "operator", PlantIDs: []uint{1}}
	w := doJSON(r, http.MethodPut, fmt.Sprintf("/biz/t84-env-discharge/rectifies/%d/verify?plantId=abc", rc.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT verify with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 3. 录入合规复测
	tRetest := now.Add(-2 * time.Minute)
	spPass := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-Q-PASS", FlowM3: 10000, ConcMgL: 2.0,
		SampledAt: &tRetest, Sampler: "复测采样人", SamplerUserID: 204,
	}
	if err := CreateSample(db, &spPass, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 4. 提交解锁申请单并通过 PUT ?plantId=abc 驳回，再提交新单并通过 PUT ?plantId=abc 核准
	u1 := UnlockPermitReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "ULK-Q-REJ", RetestSampleID: spPass.ID,
		Creator: "整改发起人", CreatorUserID: 202,
	}
	if err := CreateUnlock(db, &u1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	curScope = &mw.Scope{UserID: 205, Role: "operator", PlantIDs: []uint{1}}
	w = doJSON(r, http.MethodPut, fmt.Sprintf("/biz/t84-env-discharge/unlocks/%d/reject?plantId=abc", u1.ID), map[string]any{"remark": "补充台账"})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT reject with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	u2 := UnlockPermitReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "ULK-Q-OK", RetestSampleID: spPass.ID,
		Creator: "整改发起人", CreatorUserID: 202,
	}
	if err := CreateUnlock(db, &u2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = doJSON(r, http.MethodPut, fmt.Sprintf("/biz/t84-env-discharge/unlocks/%d/approve?plantId=abc", u2.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestExceedPersistsEvidenceLocksAndMonotonicBaseline(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	q := seedQuota(t, db, 1, "PM-EX-1", PollutantCOD, 1.0, 50.0, now.Add(30*24*time.Hour))

	// 1. 首次超标：conc=80 > 50，flow=10000 -> load=0.8000；必须落库留证不回滚，并红牌锁排
	t1 := now.Add(-10 * time.Minute)
	s1 := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-EX-1", FlowM3: 10000, ConcMgL: 80.0,
		SampledAt: &t1, Sampler: "监测员A", SamplerUserID: 301,
	}
	if err := CreateSample(db, &s1, []uint{1}, now); err != nil {
		t.Fatalf("exceeded sample must persist without rollback, got err=%v", err)
	}
	if !s1.Exceeded || s1.ID == 0 || s1.LoadTon != 0.8 {
		t.Fatalf("unexpected s1: %+v", s1)
	}
	var gotQ PermitQuota
	if err := db.First(&gotQ, q.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotQ.Status != QuotaStatusLocked || gotQ.LastLockID != s1.ID || gotQ.LastLockAt == nil || !gotQ.LastLockAt.UTC().Equal(t1) {
		t.Fatalf("quota lock baseline mismatch: %+v", gotQ)
	}
	if gotQ.LastLocker != "监测员A" || gotQ.LastLockerUserID != 301 {
		t.Fatalf("quota locker mismatch: %+v", gotQ)
	}
	if gotQ.UsedTon != 0.8 || gotQ.RemainingTon != 0.2 {
		t.Fatalf("quota balance mismatch: used=%v rem=%v", gotQ.UsedTon, gotQ.RemainingTon)
	}

	// 2. 倒填时间的二次超标且负荷 0.5 > 剩余 0.2：
	//    - 仍落库留证
	//    - last_lock_id 单调增为 s2.ID，但 last_lock_at 保持 t1（防倒退！）
	//    - 余额不得扣出负数，停在 0
	tEarlier := now.Add(-20 * time.Minute)
	s2 := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-EX-2", FlowM3: 5000, ConcMgL: 100.0,
		SampledAt: &tEarlier, Sampler: "监测员B", SamplerUserID: 302,
	}
	if err := CreateSample(db, &s2, []uint{1}, now); err != nil {
		t.Fatalf("second exceeded sample must persist, got err=%v", err)
	}
	if err := db.First(&gotQ, q.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotQ.LastLockID != s2.ID {
		t.Fatalf("last_lock_id should advance to %d, got %d", s2.ID, gotQ.LastLockID)
	}
	if !gotQ.LastLockAt.UTC().Equal(t1) {
		t.Fatalf("last_lock_at regressed! want %v got %v", t1, gotQ.LastLockAt)
	}
	if gotQ.RemainingTon != 0 || gotQ.UsedTon != 1.0 {
		t.Fatalf("exceeded deduction must never go negative: used=%v rem=%v", gotQ.UsedTon, gotQ.RemainingTon)
	}

	// 验证两条超标记录均完整留存在数据库中
	var sampleCnt int64
	_ = db.Model(&DischargeSample{}).Where("quota_id = ? AND exceeded = ?", q.ID, true).Count(&sampleCnt).Error
	if sampleCnt != 2 {
		t.Fatalf("expected 2 persisted exceeded samples, got %d", sampleCnt)
	}
}

func TestConcurrentQuotaDeductionNoNegativeBalance(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	// 年度总量 1.0000 吨，10 个并发协程各核销 0.1500 吨（flow=5000, conc=30 -> 0.1500 吨），最多 6 个成功，余额精确 0.1000 吨
	q := seedQuota(t, db, 1, "PM-CONC-1", PollutantCOD, 1.0000, 50.0, now.Add(30*24*time.Hour))

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sp := DischargeSample{
				PlantID:       1,
				QuotaID:       q.ID,
				SampleNo:      fmt.Sprintf("SP-CONC-%02d", idx+1),
				FlowM3:        5000,
				ConcMgL:       30,
				Sampler:       fmt.Sprintf("采样员%d", idx+1),
				SamplerUserID: uint(401 + idx),
			}
			if err := CreateSample(db, &sp, []uint{1}, now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if okCount != 6 {
		t.Fatalf("expected exactly 6 concurrent deductions for 1.0 / 0.15, got %d", okCount)
	}
	var gotQ PermitQuota
	if err := db.First(&gotQ, q.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotQ.RemainingTon < 0 || gotQ.RemainingTon != 0.1 || gotQ.UsedTon != 0.9 || gotQ.Status != QuotaStatusNormal {
		t.Fatalf("unexpected quota after concurrency: used=%v rem=%v status=%s", gotQ.UsedTon, gotQ.RemainingTon, gotQ.Status)
	}

	// 再核销恰好剩余的 0.1000 吨 -> 原子转入 总量耗尽
	spFinal := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-CONC-FINAL", FlowM3: 2500, ConcMgL: 40,
		Sampler: "采样员终", SamplerUserID: 499,
	}
	if err := CreateSample(db, &spFinal, []uint{1}, now); err != nil {
		t.Fatalf("final exact deduction failed: %v", err)
	}
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.RemainingTon != 0 || gotQ.UsedTon != 1.0 || gotQ.Status != QuotaStatusExhausted {
		t.Fatalf("expected exhausted quota, got used=%v rem=%v status=%s", gotQ.UsedTon, gotQ.RemainingTon, gotQ.Status)
	}

	// 已耗尽配额禁止常规核销
	spOver := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-CONC-OVER", FlowM3: 1000, ConcMgL: 10,
		Sampler: "采样员终", SamplerUserID: 499,
	}
	if err := CreateSample(db, &spOver, []uint{1}, now); err == nil {
		t.Fatal("exhausted quota must reject normal sample")
	}
}

func TestUnlockGatesRectifyRetestReExceedAndThreePartyDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	q := seedQuota(t, db, 1, "PM-GATE-1", PollutantNH3, 10.0, 5.0, now.Add(30*24*time.Hour))

	// 正常受控状态禁止提交解锁申请
	uEarly := UnlockPermitReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "ULK-EARLY", Creator: "申请人甲", CreatorUserID: 501,
	}
	if err := CreateUnlock(db, &uEarly, []uint{1}); err == nil {
		t.Fatal("normal quota must reject unlock request")
	}

	// 1. 触发超标红牌锁排
	tLock := now.Add(-30 * time.Minute)
	spEx1 := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-G-EX1", FlowM3: 10000, ConcMgL: 8.0,
		SampledAt: &tLock, Sampler: "LockerUser", SamplerUserID: 500,
	}
	if err := CreateSample(db, &spEx1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 2. 创建整改单（未闭环前拦截解锁）
	rc1 := RectifyOrder{
		PlantID: 1, QuotaID: q.ID, OrderNo: "RC-G-1", RootCause: "曝气不足", ActionPlan: "清洗曝气盘",
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	if err := CreateRectify(db, &rc1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// 同人自建自验（按 uid、按 trim+大小写）均必须拦截
	if _, err := VerifyRectify(db, rc1.ID, []uint{1}, "其他名", 501, now.Add(-20*time.Minute)); err == nil {
		t.Fatal("same uid rectify verify must fail")
	}
	if _, err := VerifyRectify(db, rc1.ID, []uint{1}, "  creatoruser  ", 599, now.Add(-20*time.Minute)); err == nil {
		t.Fatal("same name case-insensitive rectify verify must fail")
	}

	// 3. 录入合规复测
	tRetest1 := now.Add(-15 * time.Minute)
	spPass1 := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-G-PASS1", FlowM3: 10000, ConcMgL: 2.0,
		SampledAt: &tRetest1, Sampler: "SamplerUser", SamplerUserID: 502,
	}
	if err := CreateSample(db, &spPass1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 4. 提交解锁申请单；同 quota_id 重复待审批必须拦截 (409)
	u1 := UnlockPermitReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "ULK-G-1", RetestSampleID: spPass1.ID,
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	if err := CreateUnlock(db, &u1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	uDupPending := UnlockPermitReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "ULK-G-DUP", RetestSampleID: spPass1.ID,
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	err := CreateUnlock(db, &uDupPending, []uint{1})
	var re requestError
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("duplicate pending unlock expected 409 conflict, got %v", err)
	}

	// 5. 整改单尚在“整改中”时核准解锁必须拦截
	if _, err := ApproveUnlock(db, u1.ID, []uint{1}, "ApproverUser", 509, now); err == nil {
		t.Fatal("open rectify order must block unlock approval")
	}

	// 验收闭环整改单 rc1
	if _, err := VerifyRectify(db, rc1.ID, []uint{1}, "VerifierUser", 503, now.Add(-18*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 6. 复测合格后再次超标 -> 凭旧解锁申请 u1 核准必须拦截！
	tReExceed := now.Add(-10 * time.Minute)
	spEx2 := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-G-EX2", FlowM3: 10000, ConcMgL: 9.0,
		SampledAt: &tReExceed, Sampler: "LockerUser", SamplerUserID: 500,
	}
	if err := CreateSample(db, &spEx2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnlock(db, u1.ID, []uint{1}, "ApproverUser", 509, now); err == nil {
		t.Fatal("re-exceed after passing retest must block old unlock approval")
	}

	// 驳回旧单 u1，重新整改验收 + 重新复测，并提交新单 u2 测试三方异人双签
	if _, err := RejectUnlock(db, u1.ID, []uint{1}, "ApproverUser", 509, "复测后再次超标退回", now); err != nil {
		t.Fatal(err)
	}
	rc2 := RectifyOrder{
		PlantID: 1, QuotaID: q.ID, OrderNo: "RC-G-2", RootCause: "二轮排查", ActionPlan: "更换在线探头与回流阀",
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	if err := CreateRectify(db, &rc2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRectify(db, rc2.ID, []uint{1}, "VerifierUser", 503, now.Add(-6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	tRetest2 := now.Add(-3 * time.Minute)
	spPass2 := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-G-PASS2", FlowM3: 10000, ConcMgL: 2.2,
		SampledAt: &tRetest2, Sampler: "SamplerUser", SamplerUserID: 502,
	}
	if err := CreateSample(db, &spPass2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	u2 := UnlockPermitReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "ULK-G-2", RetestSampleID: spPass2.ID,
		Creator: "CreatorUser", CreatorUserID: 501,
	}
	if err := CreateUnlock(db, &u2, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 7. 严格三方异人双签校验（含 uid==0 及 trim + 忽略大小写判重）
	badApprovers := []struct {
		name string
		uid  uint
		desc string
	}{
		{"ApproverUser", 0, "uid == 0"},
		{"OtherName", 501, "same uid as creator"},
		{"  creatoruser ", 601, "same trimmed/fold name as creator"},
		{"OtherName", 500, "same uid as last locker"},
		{"  LOCKERUSER  ", 602, "same trimmed/fold name as last locker"},
		{"OtherName", 502, "same uid as latest retest sampler"},
		{"  sampleruser ", 603, "same trimmed/fold name as latest retest sampler"},
	}
	for _, tc := range badApprovers {
		if _, err := ApproveUnlock(db, u2.ID, []uint{1}, tc.name, tc.uid, now); err == nil {
			t.Fatalf("ApproveUnlock should reject %s (name=%q uid=%d)", tc.desc, tc.name, tc.uid)
		}
	}

	// 8. 合法第四方审批人核准成功 -> 恢复正常受控
	approved, err := ApproveUnlock(db, u2.ID, []uint{1}, "ApproverUser", 509, now)
	if err != nil {
		t.Fatalf("valid fourth-party approve failed: %v", err)
	}
	if approved.Status != UnlockStatusApproved || approved.ApproverUserID != 509 {
		t.Fatalf("unexpected approved req: %+v", approved)
	}
	var gotQ PermitQuota
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.Status != QuotaStatusNormal {
		t.Fatalf("quota expected 正常受控 after unlock, got %s", gotQ.Status)
	}

	// 9. 余额归零的锁排配额解锁后应恢复为“总量耗尽”
	qZero := seedQuota(t, db, 1, "PM-GATE-ZERO", PollutantTP, 0.5, 0.5, now.Add(30*24*time.Hour))
	tZLock := now.Add(-15 * time.Minute)
	spZEx := DischargeSample{
		PlantID: 1, QuotaID: qZero.ID, SampleNo: "SP-Z-EX", FlowM3: 1000000, ConcMgL: 1.0,
		SampledAt: &tZLock, Sampler: "LockerZ", SamplerUserID: 510,
	}
	if err := CreateSample(db, &spZEx, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	rcZ := RectifyOrder{
		PlantID: 1, QuotaID: qZero.ID, OrderNo: "RC-Z-1", RootCause: "除磷加药泵故障", ActionPlan: "切换备用加药泵",
		Creator: "CreatorZ", CreatorUserID: 511,
	}
	if err := CreateRectify(db, &rcZ, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRectify(db, rcZ.ID, []uint{1}, "VerifierZ", 512, now.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	tZPass := now.Add(-5 * time.Minute)
	spZPass := DischargeSample{
		PlantID: 1, QuotaID: qZero.ID, SampleNo: "SP-Z-PASS", FlowM3: 10000, ConcMgL: 0.2,
		SampledAt: &tZPass, Sampler: "SamplerZ", SamplerUserID: 513,
	}
	if err := CreateSample(db, &spZPass, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	uZ := UnlockPermitReq{
		PlantID: 1, QuotaID: qZero.ID, ReqNo: "ULK-Z-1", RetestSampleID: spZPass.ID,
		Creator: "CreatorZ", CreatorUserID: 511,
	}
	if err := CreateUnlock(db, &uZ, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnlock(db, uZ.ID, []uint{1}, "ApproverZ", 514, now); err != nil {
		t.Fatalf("approve zero-remaining unlock failed: %v", err)
	}
	var gotQZ PermitQuota
	_ = db.First(&gotQZ, qZero.ID).Error
	if gotQZ.Status != QuotaStatusExhausted || gotQZ.RemainingTon != 0 {
		t.Fatalf("zero-remaining quota after unlock expected 总量耗尽(0), got %s (%v)", gotQZ.Status, gotQZ.RemainingTon)
	}
}

func TestRoundingZeroExpiryFutureAndDuplicate409(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一污水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 701}, Username: "u701", Name: "操作员七"}).Error

	now := time.Now().UTC()
	futureVu := now.Add(30 * 24 * time.Hour)

	// 1. 0.00001 舍入归零与 NaN/Inf 拦截
	qTiny := PermitQuota{PlantID: 1, PermitNo: "PM-TINY", Pollutant: PollutantCOD, Year: 2026, LimitTon: 0.00001, ConcLimitMgL: 50, ValidUntil: &futureVu}
	if err := CreateQuota(db, &qTiny, []uint{1}); err == nil {
		t.Fatal("limitTon=0.00001 rounding to 0 must fail")
	}
	qTinyConc := PermitQuota{PlantID: 1, PermitNo: "PM-TINY-C", Pollutant: PollutantCOD, Year: 2026, LimitTon: 10, ConcLimitMgL: 0.00001, ValidUntil: &futureVu}
	if err := CreateQuota(db, &qTinyConc, []uint{1}); err == nil {
		t.Fatal("concLimitMgL=0.00001 rounding to 0 must fail")
	}
	qNaN := PermitQuota{PlantID: 1, PermitNo: "PM-NAN", Pollutant: PollutantCOD, Year: 2026, LimitTon: math.NaN(), ConcLimitMgL: 50, ValidUntil: &futureVu}
	if err := CreateQuota(db, &qNaN, []uint{1}); err == nil {
		t.Fatal("NaN limitTon must fail")
	}

	q := seedQuota(t, db, 1, "PM-NUM-1", PollutantCOD, 10, 50, futureVu)

	// load_ton = 1 * 10 / 1e6 = 0.00001 -> Round4 == 0 必须拦截
	spTinyLoad := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-TINY-LOAD", FlowM3: 1, ConcMgL: 10,
		Sampler: "操作员七", SamplerUserID: 701,
	}
	if err := CreateSample(db, &spTinyLoad, []uint{1}, now); err == nil {
		t.Fatal("loadTon=0.00001 rounding to 0 must fail")
	}
	// flow = 0.00001 -> Round4 == 0 必须拦截
	spTinyFlow := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-TINY-FLOW", FlowM3: 0.00001, ConcMgL: 10000,
		Sampler: "操作员七", SamplerUserID: 701,
	}
	if err := CreateSample(db, &spTinyFlow, []uint{1}, now); err == nil {
		t.Fatal("flowM3=0.00001 rounding to 0 must fail")
	}

	// 2. 未来采样时间 (> now + 1m) 拦截
	tFuture := now.Add(2 * time.Minute)
	spFut := DischargeSample{
		PlantID: 1, QuotaID: q.ID, SampleNo: "SP-FUT", FlowM3: 1000, ConcMgL: 20,
		SampledAt: &tFuture, Sampler: "操作员七", SamplerUserID: 701,
	}
	if err := CreateSample(db, &spFut, []uint{1}, now); err == nil {
		t.Fatal("future sampledAt > now+1m must fail")
	}

	// 3. 许可证过期拦截常规放行核销
	expiredVu := now.Add(-time.Hour)
	qExp := seedQuota(t, db, 1, "PM-EXP-1", PollutantCOD, 10, 50, expiredVu)
	spExp := DischargeSample{
		PlantID: 1, QuotaID: qExp.ID, SampleNo: "SP-EXP-NORM", FlowM3: 1000, ConcMgL: 20,
		Sampler: "操作员七", SamplerUserID: 701,
	}
	if err := CreateSample(db, &spExp, []uint{1}, now); err == nil {
		t.Fatal("expired permit must reject normal discharge sample")
	}

	// 4. 唯一键冲突返回 HTTP 409
	r := setupRouter(db, func(*gin.Context) *mw.Scope {
		return &mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{1}}
	})
	dupPayload := map[string]any{
		"plantId": 1, "permitNo": "PM-NUM-1", "pollutant": "COD", "year": 2026,
		"limitTon": 10, "concLimitMgL": 50, "validUntil": futureVu.Format(time.RFC3339),
	}
	w := doJSON(r, http.MethodPost, "/biz/t84-env-discharge/quotas", dupPayload)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate permitNo expected HTTP 409, got %d body=%s", w.Code, w.Body.String())
	}

	spPayload := map[string]any{
		"plantId": 1, "quotaId": q.ID, "sampleNo": "SP-HTTP-DUP", "flowM3": 1000, "concMgL": 20,
	}
	w1 := doJSON(r, http.MethodPost, "/biz/t84-env-discharge/samples", spPayload)
	if w1.Code != http.StatusOK {
		t.Fatalf("first sample expected 200, got %d body=%s", w1.Code, w1.Body.String())
	}
	w2 := doJSON(r, http.MethodPost, "/biz/t84-env-discharge/samples", spPayload)
	if w2.Code != http.StatusConflict {
		t.Fatalf("duplicate sampleNo expected HTTP 409, got %d body=%s", w2.Code, w2.Body.String())
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 11}, OrgID: 11, Name: "东区再生水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 22}, OrgID: 22, Name: "西区污水厂"}).Error

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}

	var qCnt, sCnt, rCnt, uCnt int64
	_ = db.Model(&PermitQuota{}).Count(&qCnt).Error
	_ = db.Model(&DischargeSample{}).Count(&sCnt).Error
	_ = db.Model(&RectifyOrder{}).Count(&rCnt).Error
	_ = db.Model(&UnlockPermitReq{}).Count(&uCnt).Error
	if qCnt != 4 || sCnt != 6 || rCnt != 2 || uCnt != 2 {
		t.Fatalf("unexpected demo counts after idempotent run: quotas=%d samples=%d rectifies=%d unlocks=%d", qCnt, sCnt, rCnt, uCnt)
	}

	// 验证演示数据中待审批解锁单具备完整锁排基线，且第四方审批人可直接核准解锁
	var ulk UnlockPermitReq
	if err := db.Order("id").First(&ulk).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnlock(db, ulk.ID, []uint{ulk.PlantID}, "厂长审批人", 8888, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending unlock should be approvable by fourth party, got %v", err)
	}
}

func TestT84AuditUIDZeroFailClosedChineseLengthExpiredPermitAndExplicitRetestSampler(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. sameActor 双侧 uid == 0 fail-closed
	if !sameActor(0, 101, "甲", "乙") || !sameActor(101, 0, "甲", "乙") || !sameActor(0, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed whenever either uid == 0")
	}

	// 2. 中文满字长 VARCHAR(64)/VARCHAR(255) 放行与超长 400
	zh64 := strings.Repeat("证", 64)
	zh65 := strings.Repeat("证", 65)
	zh255 := strings.Repeat("备", 255)
	zh256 := strings.Repeat("备", 256)
	futureVu := now.Add(24 * time.Hour)

	if err := CreateQuota(db, &PermitQuota{
		PlantID: 1, PermitNo: zh65, Pollutant: PollutantCOD, Year: 2026,
		LimitTon: 20, ConcLimitMgL: 50, ValidUntil: &futureVu,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune permitNo should fail with 400")
	}
	qZh := PermitQuota{
		PlantID: 1, PermitNo: zh64, Pollutant: PollutantCOD, Year: 2026,
		LimitTon: 20, ConcLimitMgL: 50, ValidUntil: &futureVu,
	}
	if err := CreateQuota(db, &qZh, []uint{1}); err != nil {
		t.Fatalf("64-rune Chinese permitNo should succeed, got: %v", err)
	}

	tLock := now.Add(-40 * time.Minute)
	if err := CreateSample(db, &DischargeSample{
		PlantID: 1, QuotaID: qZh.ID, SampleNo: zh65, FlowM3: 10000, ConcMgL: 80,
		SampledAt: &tLock, Sampler: "锁排监测甲", SamplerUserID: 801, Remark: "ok",
	}, []uint{1}, now); err == nil {
		t.Fatal("65-rune sampleNo should fail")
	}
	if err := CreateSample(db, &DischargeSample{
		PlantID: 1, QuotaID: qZh.ID, SampleNo: "SP-ZH-BAD-RMK", FlowM3: 10000, ConcMgL: 80,
		SampledAt: &tLock, Sampler: "锁排监测甲", SamplerUserID: 801, Remark: zh256,
	}, []uint{1}, now); err == nil {
		t.Fatal("256-rune sample remark should fail")
	}
	spLock := DischargeSample{
		PlantID: 1, QuotaID: qZh.ID, SampleNo: strings.Repeat("样", 64), FlowM3: 10000, ConcMgL: 80,
		SampledAt: &tLock, Sampler: "锁排监测甲", SamplerUserID: 801, Remark: zh255,
	}
	if err := CreateSample(db, &spLock, []uint{1}, now); err != nil {
		t.Fatalf("64-rune sampleNo + 255-rune remark should succeed, got: %v", err)
	}

	if err := CreateRectify(db, &RectifyOrder{
		PlantID: 1, QuotaID: qZh.ID, OrderNo: zh65, RootCause: "原因", ActionPlan: "方案",
		Creator: "整改发起乙", CreatorUserID: 802,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune orderNo should fail")
	}
	rc := RectifyOrder{
		PlantID: 1, QuotaID: qZh.ID, OrderNo: strings.Repeat("整", 64), RootCause: "曝气故障", ActionPlan: "切换备机",
		Creator: "整改发起乙", CreatorUserID: 802,
	}
	if err := CreateRectify(db, &rc, []uint{1}); err != nil {
		t.Fatalf("64-rune Chinese orderNo should succeed, got: %v", err)
	}

	// 历史整改单 creator_user_id == 0 -> VerifyRectify 必须 fail-closed 拦截
	_ = db.Model(&RectifyOrder{}).Where("id = ?", rc.ID).Update("creator_user_id", 0).Error
	if _, err := VerifyRectify(db, rc.ID, []uint{1}, "验收主管丙", 803, now.Add(-30*time.Minute)); err == nil {
		t.Fatal("VerifyRectify must fail-closed when order.CreatorUserID == 0")
	}
	_ = db.Model(&RectifyOrder{}).Where("id = ?", rc.ID).Update("creator_user_id", 802).Error
	if _, err := VerifyRectify(db, rc.ID, []uint{1}, "验收主管丙", 803, now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 3. 录入两条锁后合规复测：sampleA（采样人丁 804）与最新 sampleB（采样人戊 805）
	tRetestA := now.Add(-20 * time.Minute)
	sampleA := DischargeSample{
		PlantID: 1, QuotaID: qZh.ID, SampleNo: "SP-RETEST-A", FlowM3: 10000, ConcMgL: 20,
		SampledAt: &tRetestA, Sampler: "复测采样丁", SamplerUserID: 804,
	}
	if err := CreateSample(db, &sampleA, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	tRetestB := now.Add(-10 * time.Minute)
	sampleB := DischargeSample{
		PlantID: 1, QuotaID: qZh.ID, SampleNo: "SP-RETEST-B", FlowM3: 10000, ConcMgL: 18,
		SampledAt: &tRetestB, Sampler: "最新采样戊", SamplerUserID: 805,
	}
	if err := CreateSample(db, &sampleB, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 解锁单长度校验（满 64/255 放行，65/256 拒绝）且显式指定 RetestSampleID = sampleA.ID（!= latest sampleB.ID）
	if err := CreateUnlock(db, &UnlockPermitReq{
		PlantID: 1, QuotaID: qZh.ID, ReqNo: zh65, RetestSampleID: sampleA.ID,
		Creator: "解锁申请己", CreatorUserID: 806, Remark: "ok",
	}, []uint{1}); err == nil {
		t.Fatal("65-rune reqNo should fail")
	}
	if err := CreateUnlock(db, &UnlockPermitReq{
		PlantID: 1, QuotaID: qZh.ID, ReqNo: "ULK-BAD-RMK", RetestSampleID: sampleA.ID,
		Creator: "解锁申请己", CreatorUserID: 806, Remark: zh256,
	}, []uint{1}); err == nil {
		t.Fatal("256-rune unlock remark should fail")
	}
	ulk := UnlockPermitReq{
		PlantID: 1, QuotaID: qZh.ID, ReqNo: strings.Repeat("解", 64), RetestSampleID: sampleA.ID,
		Creator: "解锁申请己", CreatorUserID: 806, Remark: zh255,
	}
	if err := CreateUnlock(db, &ulk, []uint{1}); err != nil {
		t.Fatalf("64-rune reqNo + 255-rune remark unlock should succeed, got: %v", err)
	}

	// RejectUnlock 备注超 255 汉字拦截
	if _, err := RejectUnlock(db, ulk.ID, []uint{1}, "环保总监庚", 807, zh256, now); err == nil {
		t.Fatal("256-rune reject remark should fail")
	}

	// 4. 显式指定 RetestSampleID != latest.ID 时：同 sampleA 采样人（按 UID=804 或按姓名、或 sampleA.SamplerUserID==0）一律拦截！
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "改名审批人", 804, now); err == nil {
		t.Fatal("ApproveUnlock must reject approver with same UID as explicit retestSample.Sampler")
	}
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "  复测采样丁  ", 899, now); err == nil {
		t.Fatal("ApproveUnlock must reject approver with same name as explicit retestSample.Sampler")
	}
	_ = db.Model(&DischargeSample{}).Where("id = ?", sampleA.ID).Update("sampler_user_id", 0).Error
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "环保总监庚", 807, now); err == nil {
		t.Fatal("ApproveUnlock must fail-closed when explicit retestSample.SamplerUserID == 0")
	}
	_ = db.Model(&DischargeSample{}).Where("id = ?", sampleA.ID).Update("sampler_user_id", 804).Error

	// 同样验证 quota.LastLockerUserID == 0 与 req.CreatorUserID == 0 fail-closed
	_ = db.Model(&PermitQuota{}).Where("id = ?", qZh.ID).Update("last_locker_user_id", 0).Error
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "环保总监庚", 807, now); err == nil {
		t.Fatal("ApproveUnlock must fail-closed when quota.LastLockerUserID == 0")
	}
	_ = db.Model(&PermitQuota{}).Where("id = ?", qZh.ID).Update("last_locker_user_id", 801).Error

	_ = db.Model(&UnlockPermitReq{}).Where("id = ?", ulk.ID).Update("creator_user_id", 0).Error
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "环保总监庚", 807, now); err == nil {
		t.Fatal("ApproveUnlock must fail-closed when req.CreatorUserID == 0")
	}
	_ = db.Model(&UnlockPermitReq{}).Where("id = ?", ulk.ID).Update("creator_user_id", 806).Error

	// 5. 排污许可证过期拦截解锁（当审批时刻晚于 ValidUntil 时拒绝核准解锁）
	expiredApproveAt := futureVu.Add(time.Second)
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "环保总监庚", 807, expiredApproveAt); err == nil {
		t.Fatal("ApproveUnlock must reject unlocking an expired discharge permit")
	}
	var stillLocked PermitQuota
	_ = db.First(&stillLocked, qZh.ID).Error
	if stillLocked.Status != QuotaStatusLocked {
		t.Fatalf("expired permit must remain locked, got %s", stillLocked.Status)
	}

	// 在许可证有效期内由无利益冲突审批人核准解锁 -> 成功恢复正常受控
	if _, err := ApproveUnlock(db, ulk.ID, []uint{1}, "环保总监庚", 807, now); err != nil {
		t.Fatalf("valid ApproveUnlock within permit validity should succeed, got: %v", err)
	}
	var unlocked PermitQuota
	_ = db.First(&unlocked, qZh.ID).Error
	if unlocked.Status != QuotaStatusNormal {
		t.Fatalf("expected restored status %s, got %s", QuotaStatusNormal, unlocked.Status)
	}

	// 6. 验证 ApproveUnlock / CreateUnlock 事务内无前置无锁 meta，所有写前 SELECT/COUNT 均携带 FOR UPDATE 当前读
	lockDB := testDB(t)
	var mutatingInTx atomic.Bool
	_ = lockDB.Callback().Create().Before("gorm:create").Register("t84:ed_mark_create", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			mutatingInTx.Store(true)
		}
	})
	_ = lockDB.Callback().Update().Before("gorm:update").Register("t84:ed_mark_update", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			mutatingInTx.Store(true)
		}
	})
	_ = lockDB.Callback().Query().Before("gorm:query").Register("t84:ed_check_for_update", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); !inTx || mutatingInTx.Load() {
			return
		}
		c, ok := tx.Statement.Clauses["FOR"]
		if !ok {
			t.Errorf("unlocked SELECT/COUNT inside transaction before mutation on table %s", tx.Statement.Table)
			return
		}
		if lk, ok := c.Expression.(clause.Locking); !ok || lk.Strength != "UPDATE" {
			t.Errorf("expected FOR UPDATE inside transaction on table %s, got %+v", tx.Statement.Table, c.Expression)
		}
	})

	lq := seedQuota(t, lockDB, 1, "PM-AST-LOCK", PollutantCOD, 20, 50, futureVu)
	mutatingInTx.Store(false)
	lspEx := DischargeSample{
		PlantID: 1, QuotaID: lq.ID, SampleNo: "SP-AST-EX", FlowM3: 10000, ConcMgL: 80,
		SampledAt: &tLock, Sampler: "锁排监测甲", SamplerUserID: 801,
	}
	if err := CreateSample(lockDB, &lspEx, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	lrc := RectifyOrder{
		PlantID: 1, QuotaID: lq.ID, OrderNo: "RC-AST-1", RootCause: "原因", ActionPlan: "方案",
		Creator: "整改发起乙", CreatorUserID: 802,
	}
	mutatingInTx.Store(false)
	if err := CreateRectify(lockDB, &lrc, []uint{1}); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := VerifyRectify(lockDB, lrc.ID, []uint{1}, "验收主管丙", 803, now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	lspPass := DischargeSample{
		PlantID: 1, QuotaID: lq.ID, SampleNo: "SP-AST-PASS", FlowM3: 10000, ConcMgL: 20,
		SampledAt: &tRetestA, Sampler: "复测采样丁", SamplerUserID: 804,
	}
	mutatingInTx.Store(false)
	if err := CreateSample(lockDB, &lspPass, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	lulk := UnlockPermitReq{
		PlantID: 1, QuotaID: lq.ID, ReqNo: "ULK-AST-1", RetestSampleID: lspPass.ID,
		Creator: "解锁申请己", CreatorUserID: 806,
	}
	mutatingInTx.Store(false)
	if err := CreateUnlock(lockDB, &lulk, []uint{1}); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := ApproveUnlock(lockDB, lulk.ID, []uint{1}, "环保总监庚", 807, now); err != nil {
		t.Fatal(err)
	}
}
