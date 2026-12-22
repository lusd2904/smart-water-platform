package canalquota

import (
	"bytes"
	"encoding/json"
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
	Register(r.Group("/biz/t86-canal-quota"), db)
	return r
}

func doJSONReq(r *gin.Engine, method, target string, payload any) *httptest.ResponseRecorder {
	var body *bytes.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func seedQuota(t *testing.T, db *gorm.DB, plantID uint, code string, annual, maxFlow float64) CanalQuota {
	t.Helper()
	q := CanalQuota{
		PlantID:          plantID,
		CanalCode:        code,
		CanalName:        "测试干支渠-" + code,
		Year:             2026,
		AnnualQuotaWanM3: annual,
		MaxFlowM3s:       maxFlow,
		Creator:          "建档员甲",
		CreatorUserID:    100,
	}
	if err := CreateQuota(db, &q, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestScopeIsolationEmptyListAndEmptyPlantIDsWrite403(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东灌区管理所"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西灌区管理所"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "操作员甲"}).Error

	q1 := seedQuota(t, db, 1, "CQ-P1-01", 100, 10)
	q2 := seedQuota(t, db, 2, "CQ-P2-01", 120, 12)

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// 1. 非 admin 空 PlantIDs：GET 四张表均返回 200 且 list 为 JSON 空数组 []（绝非 null）
	curScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: nil}
	for _, ep := range []string{"/quotas", "/releases", "/unlocks", "/rebates"} {
		w := doJSONReq(r, http.MethodGet, "/biz/t86-canal-quota"+ep, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("empty scope GET %s expected [] not null, got %s", ep, w.Body.String())
		}
	}

	// 2. 空 PlantIDs（即便 UserID==0 且 id/body 非法）所有 POST / PUT 写入口必须优先返回 403，而非 400
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/quotas", map[string]any{"plantId": 1, "canalCode": "X1"}},
		{http.MethodPost, "/releases", map[string]any{"plantId": 1, "quotaId": q1.ID}},
		{http.MethodPost, "/unlocks", map[string]any{"plantId": 1, "quotaId": q1.ID}},
		{http.MethodPut, "/unlocks/abc/approve", nil},
		{http.MethodPut, "/unlocks/0/reject", nil},
		{http.MethodPost, "/rebates", map[string]any{"plantId": 1, "quotaId": q1.ID}},
		{http.MethodPut, "/rebates/abc/approve", nil},
		{http.MethodPut, "/rebates/0/reject", nil},
	}
	for _, tc := range writeCases {
		w := doJSONReq(r, tc.method, "/biz/t86-canal-quota"+tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. 厂站 1 用户只可见厂站 1，查 plantId=2 返回 403，跨厂站外键关联被拒
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	w := doJSONReq(r, http.MethodGet, "/biz/t86-canal-quota/quotas", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET quotas status=%d", w.Code)
	}
	var listResp struct {
		Data struct {
			List []CanalQuota `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].ID != q1.ID {
		t.Fatalf("expected only plant 1 quota, got %+v", listResp.Data.List)
	}

	w = doJSONReq(r, http.MethodGet, "/biz/t86-canal-quota/quotas?plantId=2", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant GET expected 403, got %d", w.Code)
	}

	// 跨厂站外键：plantId=1 试图操作 plantId=2 的 q2 必须失败
	crossRel := GateReleaseLog{
		PlantID: 1, QuotaID: q2.ID, ReleaseNo: "REL-CROSS",
		FlowM3s: 5, VolumeWanM3: 10, Operator: "操作员甲", OperatorUserID: 101,
	}
	if err := CreateRelease(db, &crossRel, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross-plant release must fail")
	}

	// 4. admin 空 PlantIDs 返回全量厂站数据
	curScope = &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil}
	w = doJSONReq(r, http.MethodGet, "/biz/t86-canal-quota/quotas", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET quotas status=%d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 2 {
		t.Fatalf("admin should see 2 quotas, got %d", len(listResp.Data.List))
	}
}

func TestPutEndpointsIgnoreBadPlantIdQueryParam(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "灌区一所"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 201}, Username: "locker", Name: "闸门员周明"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 202}, Username: "applicant", Name: "巡检长赵磊"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 203}, Username: "approver", Name: "总工孙海涛"}).Error

	now := time.Now().UTC().Truncate(time.Second)
	q := seedQuota(t, db, 1, "CQ-QUERY-01", 80, 8)

	// 超流锁闸后提交两条场景（先测驳回再测核准），并测试 ?plantId=abc 写后回读绝不报错
	over := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-Q-OVER",
		FlowM3s: 9.5, VolumeWanM3: 5, ReleasedAt: &now,
		Operator: "闸门员周明", OperatorUserID: 201,
	}
	if err := CreateRelease(db, &over, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	u1 := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-Q-01",
		CheckNote: "已完成限位标定复检", Creator: "巡检长赵磊", CreatorUserID: 202,
	}
	if err := CreateUnlockReq(db, &u1, []uint{1}); err != nil {
		t.Fatal(err)
	}

	curScope := &mw.Scope{UserID: 203, Role: "operator", PlantIDs: []uint{1}}
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// PUT reject 带 ?plantId=abc 必须成功返回 200
	w := doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t86-canal-quota/unlocks/%d/reject?plantId=abc", u1.ID), map[string]any{"reason": "补充照片"})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT unlock reject with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 再提一单并用 ?plantId=abc 核准解闸
	u2 := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-Q-02",
		CheckNote: "补充复检照片并确认启闭机正常", Creator: "巡检长赵磊", CreatorUserID: 202,
	}
	if err := CreateUnlockReq(db, &u2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t86-canal-quota/unlocks/%d/approve?plantId=abc", u2.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT unlock approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 补贴单驳回与核销同样带 ?plantId=abc 必须返回 200
	rb1 := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-Q-01", BankVoucher: "BV-Q-01",
		SavedWanM3: 10, UnitYuanPerWan: 1200, Creator: "巡检长赵磊", CreatorUserID: 202,
	}
	if err := CreateRebateOrder(db, &rb1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t86-canal-quota/rebates/%d/reject?plantId=abc", rb1.ID), map[string]any{"reason": "单价重核"})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT rebate reject with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	rb2 := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-Q-02", BankVoucher: "BV-Q-02",
		SavedWanM3: 10, UnitYuanPerWan: 1500, Creator: "巡检长赵磊", CreatorUserID: 202,
	}
	if err := CreateRebateOrder(db, &rb2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t86-canal-quota/rebates/%d/approve?plantId=abc", rb2.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT rebate approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestOverFlowRedLockMonotonicBaselineAndFutureTimeReject(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	q := seedQuota(t, db, 1, "CQ-OVER-01", 20.0, 6.5)

	// 未来时间 > now + 1m 必须拒绝
	future := now.Add(2 * time.Minute)
	relFuture := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-FUT",
		FlowM3s: 5.0, VolumeWanM3: 2.0, ReleasedAt: &future,
		Operator: "闸门员甲", OperatorUserID: 301,
	}
	if err := CreateRelease(db, &relFuture, []uint{1}, now); err == nil {
		t.Fatal("future releasedAt > now+1m must fail")
	}

	// 1. 超流触发红牌锁闸（即使本次申报水量大于剩余定额，也不得扣成负数，且异常日志持久化落库不回滚）
	t1 := now.Add(-15 * time.Minute)
	over1 := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-OVER-1",
		FlowM3s: 7.2, VolumeWanM3: 50.0, ReleasedAt: &t1,
		Operator: "红牌触发员甲", OperatorUserID: 301,
	}
	if err := CreateRelease(db, &over1, []uint{1}, now); err != nil {
		t.Fatalf("overflow release must persist without rollback, got err=%v", err)
	}
	if !over1.OverFlow || over1.ID == 0 {
		t.Fatalf("expected persisted overFlow=true, got %+v", over1)
	}
	var gotQ CanalQuota
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.Status != QuotaStatusRedLocked || gotQ.RemainingWanM3 != 20.0 || gotQ.RemainingWanM3 < 0 {
		t.Fatalf("expected red locked with untouched non-negative remaining=20, got %+v", gotQ)
	}
	if gotQ.LastLockID != over1.ID || gotQ.LastLockAt == nil || !gotQ.LastLockAt.UTC().Equal(t1) || gotQ.LastLockerUserID != 301 {
		t.Fatalf("unexpected lock baseline: %+v", gotQ)
	}

	// 2. 超流红牌锁闸状态下禁止正常放水
	normalBlocked := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-NORM-BLOCKED",
		FlowM3s: 4.0, VolumeWanM3: 2.0, ReleasedAt: &now,
		Operator: "闸门员乙", OperatorUserID: 302,
	}
	if err := CreateRelease(db, &normalBlocked, []uint{1}, now); err == nil {
		t.Fatal("normal release must be blocked when canal is red locked")
	}

	// 3. 补录早于 t1 的历史超流日志（t2 < t1）：LastLockID 单调推进至 over2.ID，但 LastLockAt 绝不倒退（仍保持 t1）
	t2 := now.Add(-60 * time.Minute)
	over2 := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-OVER-2",
		FlowM3s: 8.1, VolumeWanM3: 3.0, ReleasedAt: &t2,
		Operator: "红牌补录员乙", OperatorUserID: 302,
	}
	if err := CreateRelease(db, &over2, []uint{1}, now); err != nil {
		t.Fatalf("backfilled overflow must persist, got err=%v", err)
	}
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.LastLockID != over2.ID || gotQ.LastLockID <= over1.ID {
		t.Fatalf("expected monotonic lastLockID=%d > %d, got %d", over2.ID, over1.ID, gotQ.LastLockID)
	}
	if gotQ.LastLockAt == nil || !gotQ.LastLockAt.UTC().Equal(t1) {
		t.Fatalf("lastLockAt must not regress from %v, got %v", t1, gotQ.LastLockAt)
	}
}

func TestConcurrent10ReleasesNeverExceedQuota(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	q := seedQuota(t, db, 1, "CQ-CONC-REL", 10.0, 12.0)

	const workers = 10
	var wg sync.WaitGroup
	var okCnt atomic.Int32
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			rel := GateReleaseLog{
				PlantID: 1, QuotaID: q.ID,
				ReleaseNo:      fmt.Sprintf("REL-CONC-%02d", idx),
				FlowM3s:        6.0,
				VolumeWanM3:    3.0,
				ReleasedAt:     &now,
				Operator:       fmt.Sprintf("放水员%d", idx),
				OperatorUserID: uint(400 + idx),
			}
			if err := CreateRelease(db, &rel, []uint{1}, now); err == nil {
				okCnt.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if okCnt.Load() != 3 {
		t.Fatalf("expected exactly 3 releases succeeded out of 10 (10.0 / 3.0), got %d", okCnt.Load())
	}
	var gotQ CanalQuota
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.UsedWanM3 != 9.0 || gotQ.RemainingWanM3 != 1.0 || gotQ.Status != QuotaStatusNormal {
		t.Fatalf("unexpected quota state after concurrent releases: %+v", gotQ)
	}

	// 核销最后 1.0 万m³ -> 余额归零且置定额耗尽
	finalRel := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-CONC-FINAL",
		FlowM3s: 5.0, VolumeWanM3: 1.0, ReleasedAt: &now,
		Operator: "放水员终", OperatorUserID: 499,
	}
	if err := CreateRelease(db, &finalRel, []uint{1}, now); err != nil {
		t.Fatalf("final exact release should succeed: %v", err)
	}
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.UsedWanM3 != 10.0 || gotQ.RemainingWanM3 != 0 || gotQ.Status != QuotaStatusExhausted {
		t.Fatalf("expected exhausted quota with remaining=0, got %+v", gotQ)
	}

	// 定额耗尽后拦截正常放水
	afterExhaust := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-AFTER-EXHAUST",
		FlowM3s: 3.0, VolumeWanM3: 0.5, ReleasedAt: &now,
		Operator: "放水员超", OperatorUserID: 500,
	}
	if err := CreateRelease(db, &afterExhaust, []uint{1}, now); err == nil {
		t.Fatal("release after quota exhausted must fail")
	}
}

func TestThreePartyUnlockDualSignAndZeroBalanceRestore(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	q := seedQuota(t, db, 1, "CQ-UNL-01", 50.0, 5.0)

	// 正常配水状态禁止提交解闸申请
	uInvalid := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-BAD-NORMAL",
		CheckNote: "正常渠段试探提交", Creator: "Alice", CreatorUserID: 501,
	}
	if err := CreateUnlockReq(db, &uInvalid, []uint{1}); err == nil {
		t.Fatal("normal quota must reject unlock request")
	}

	// 触发超流红牌锁闸（LastLocker = "BobLock", uid = 502）
	over := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-UNL-OVER",
		FlowM3s: 6.2, VolumeWanM3: 2.0, ReleasedAt: &now,
		Operator: "BobLock", OperatorUserID: 502,
	}
	if err := CreateRelease(db, &over, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 提交解闸单（Creator = "AliceApply", uid = 501）
	u1 := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-01",
		CheckNote: "复检闸门限位正常", Creator: "AliceApply", CreatorUserID: 501,
	}
	if err := CreateUnlockReq(db, &u1, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 同 quota_id 禁止重复提交待审批解闸单
	uDupPending := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-02",
		CheckNote: "重复待审", Creator: "Charlie", CreatorUserID: 503,
	}
	if err := CreateUnlockReq(db, &uDupPending, []uint{1}); err == nil {
		t.Fatal("duplicate pending unlock for same quota must fail")
	}

	// uid == 0 拒绝
	if _, err := ApproveUnlockReq(db, u1.ID, []uint{1}, "Charlie", 0, "", now); err == nil {
		t.Fatal("approve unlock with uid==0 must fail")
	}
	// 同申请人 ID 拒绝
	if _, err := ApproveUnlockReq(db, u1.ID, []uint{1}, "OtherName", 501, "", now); err == nil {
		t.Fatal("approve unlock by creator userId must fail")
	}
	// 同申请人姓名（带空格+大小写变化）拒绝
	if _, err := ApproveUnlockReq(db, u1.ID, []uint{1}, "  aliceapply ", 999, "", now); err == nil {
		t.Fatal("approve unlock by creator name (trim+fold) must fail")
	}
	// 同红牌触发人 ID 拒绝
	if _, err := ApproveUnlockReq(db, u1.ID, []uint{1}, "OtherName2", 502, "", now); err == nil {
		t.Fatal("approve unlock by lastLocker userId must fail")
	}
	// 同红牌触发人姓名（带空格+大小写变化）拒绝
	if _, err := ApproveUnlockReq(db, u1.ID, []uint{1}, "  BOBLOCK  ", 998, "", now); err == nil {
		t.Fatal("approve unlock by lastLocker name (trim+fold) must fail")
	}
	// 申请人自驳回拒绝
	if _, err := RejectUnlockReq(db, u1.ID, []uint{1}, "  ALICEAPPLY ", 997, "自驳", now); err == nil {
		t.Fatal("self reject unlock must fail")
	}

	// 第三方异人（Charlie, uid=503）核准解闸 -> 恢复正常配水
	approved, err := ApproveUnlockReq(db, u1.ID, []uint{1}, "Charlie", 503, "三方复核通过", now)
	if err != nil {
		t.Fatalf("third-party approve unlock failed: %v", err)
	}
	if approved.Status != UnlockStatusApproved || approved.ApproverUserID != 503 {
		t.Fatalf("unexpected approved unlock: %+v", approved)
	}
	var gotQ CanalQuota
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.Status != QuotaStatusNormal {
		t.Fatalf("expected restored status 正常配水, got %s", gotQ.Status)
	}

	// 余额归零后再触发超流红牌锁闸，核准解闸应恢复为 定额耗尽
	drain := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-UNL-DRAIN",
		FlowM3s: 4.5, VolumeWanM3: 50.0, ReleasedAt: &now,
		Operator: "闸门员丙", OperatorUserID: 504,
	}
	if err := CreateRelease(db, &drain, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	overZero := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-UNL-OVER-ZERO",
		FlowM3s: 7.5, VolumeWanM3: 1.0, ReleasedAt: &now,
		Operator: "BobLock", OperatorUserID: 502,
	}
	if err := CreateRelease(db, &overZero, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	uZero := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-ZERO-01",
		CheckNote: "归零后解闸", Creator: "AliceApply", CreatorUserID: 501,
	}
	if err := CreateUnlockReq(db, &uZero, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnlockReq(db, uZero.ID, []uint{1}, "Charlie", 503, "", now); err != nil {
		t.Fatalf("approve zero-remaining unlock failed: %v", err)
	}
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.Status != QuotaStatusExhausted {
		t.Fatalf("expected restored status 定额耗尽 when remaining==0, got %s", gotQ.Status)
	}
}

func TestRebateAntiDoubleDipConcurrentApproveAndRedLockBlock(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	q := seedQuota(t, db, 1, "CQ-RBT-01", 30.0, 8.0)

	// 1. 提交首笔 20 万m³ 补贴单
	rb1 := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-01", BankVoucher: "BV-01",
		SavedWanM3: 20.0, UnitYuanPerWan: 1500.0, Creator: "RebateApply", CreatorUserID: 601,
	}
	if err := CreateRebateOrder(db, &rb1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if rb1.RebateYuan != 30000.0 {
		t.Fatalf("expected rebateYuan=30000, got %v", rb1.RebateYuan)
	}

	// 同 quota_id 拦截重复待审批补贴单
	rbDupPending := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-DUP-PEND", BankVoucher: "BV-DUP-PEND",
		SavedWanM3: 5.0, UnitYuanPerWan: 1500.0, Creator: "Other", CreatorUserID: 602,
	}
	if err := CreateRebateOrder(db, &rbDupPending, []uint{1}); err == nil {
		t.Fatal("duplicate pending rebate for same quota must fail")
	}

	// 异人双签校验：同人 ID / trim+大小写 / uid==0 均拒绝
	if _, err := ApproveRebateOrder(db, rb1.ID, []uint{1}, "Approver", 0, "", now); err == nil {
		t.Fatal("approve rebate with uid==0 must fail")
	}
	if _, err := ApproveRebateOrder(db, rb1.ID, []uint{1}, "Other", 601, "", now); err == nil {
		t.Fatal("approve rebate by creator userId must fail")
	}
	if _, err := ApproveRebateOrder(db, rb1.ID, []uint{1}, "  rebateapply ", 699, "", now); err == nil {
		t.Fatal("approve rebate by creator name (trim+fold) must fail")
	}

	// 2. 并发 10 协程抢核销同一待审批补贴单：仅成功 1 次，且只扣减一次 20 万m³
	const workers = 10
	var wg sync.WaitGroup
	var okCnt atomic.Int32
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveRebateOrder(db, rb1.ID, []uint{1}, fmt.Sprintf("审批人%d", idx), uint(700+idx), "", now); err == nil {
				okCnt.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if okCnt.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent rebate approval to succeed, got %d", okCnt.Load())
	}

	var gotQ CanalQuota
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.RemainingWanM3 != 10.0 || gotQ.Status != QuotaStatusNormal {
		t.Fatalf("expected remaining=10.0 after 20.0 rebate deduction, got %+v", gotQ)
	}

	// 3. 防同一节余水量反复套补：再申报 15 万m³（超过剩余 10 万m³）必须被拒！
	rbOver := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-DOUBLE-DIP", BankVoucher: "BV-DOUBLE-DIP",
		SavedWanM3: 15.0, UnitYuanPerWan: 1500.0, Creator: "RebateApply", CreatorUserID: 601,
	}
	if err := CreateRebateOrder(db, &rbOver, []uint{1}); err == nil {
		t.Fatal("rebate exceeding remaining quota must be rejected to prevent double-dipping")
	}

	// 4. 提交 10 万m³ 补贴单后，若渠段触发超流红牌锁闸，则核销发放必须被拦截！
	rb2 := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-02", BankVoucher: "BV-02",
		SavedWanM3: 10.0, UnitYuanPerWan: 1200.0, Creator: "RebateApply", CreatorUserID: 601,
	}
	if err := CreateRebateOrder(db, &rb2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	over := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-RBT-LOCK",
		FlowM3s: 11.0, VolumeWanM3: 1.0, ReleasedAt: &now,
		Operator: "闸门锁员", OperatorUserID: 605,
	}
	if err := CreateRelease(db, &over, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveRebateOrder(db, rb2.ID, []uint{1}, "财务审批人", 606, "", now); err == nil {
		t.Fatal("red-locked canal must block rebate approval")
	}

	// 红牌状态下也禁止新提交补贴单
	rbWhileLocked := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-LOCKED-NEW", BankVoucher: "BV-LOCKED-NEW",
		SavedWanM3: 1.0, UnitYuanPerWan: 1000.0, Creator: "RebateApply", CreatorUserID: 601,
	}
	if err := CreateRebateOrder(db, &rbWhileLocked, []uint{1}); err == nil {
		t.Fatal("red-locked canal must block new rebate creation")
	}

	// 三方解闸后再核销 rb2 -> 剩余 10.0 扣至 0 并自动置 定额耗尽
	u := GateUnlockReq{
		PlantID: 1, QuotaID: q.ID, ReqNo: "UNL-RBT-01",
		CheckNote: "复检解闸", Creator: "复检人", CreatorUserID: 607,
	}
	if err := CreateUnlockReq(db, &u, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveUnlockReq(db, u.ID, []uint{1}, "解闸总工", 608, "", now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveRebateOrder(db, rb2.ID, []uint{1}, "财务审批人", 606, "核销尾额", now); err != nil {
		t.Fatalf("approve rb2 after unlock failed: %v", err)
	}
	_ = db.First(&gotQ, q.ID).Error
	if gotQ.RemainingWanM3 != 0 || gotQ.Status != QuotaStatusExhausted {
		t.Fatalf("expected remaining=0 and 定额耗尽 after full rebate, got %+v", gotQ)
	}
}

func TestRoundingZeroOverflowRuneLimitAndDuplicate409(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "灌区总站"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 801}, Username: "u801", Name: "核算员"}).Error

	// 1. 0.00001 舍入归零拦截 & NaN/Inf/溢出拦截
	badQuotas := []CanalQuota{
		{PlantID: 1, CanalCode: "TINY-Q", CanalName: "极小定额", Year: 2026, AnnualQuotaWanM3: 0.00001, MaxFlowM3s: 5, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, CanalCode: "TINY-F", CanalName: "极小流量", Year: 2026, AnnualQuotaWanM3: 10, MaxFlowM3s: 0.00001, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, CanalCode: "NAN-Q", CanalName: "NaN", Year: 2026, AnnualQuotaWanM3: math.NaN(), MaxFlowM3s: 5, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, CanalCode: "INF-Q", CanalName: "Inf", Year: 2026, AnnualQuotaWanM3: math.Inf(1), MaxFlowM3s: 5, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, CanalCode: "OVER-Q", CanalName: "超上限", Year: 2026, AnnualQuotaWanM3: 1e12, MaxFlowM3s: 5, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, CanalCode: strings.Repeat("渠", 65), CanalName: "超长编码", Year: 2026, AnnualQuotaWanM3: 10, MaxFlowM3s: 5, Creator: "甲", CreatorUserID: 1},
	}
	for _, bq := range badQuotas {
		row := bq
		if err := CreateQuota(db, &row, []uint{1}); err == nil {
			t.Fatalf("expected invalid quota %s to fail", bq.CanalCode)
		}
	}

	q := seedQuota(t, db, 1, "CQ-NUM-01", 10000000, 10)
	now := time.Now().UTC()

	// 放水 0.00001 舍入归零必须拒绝
	tinyRel := GateReleaseLog{
		PlantID: 1, QuotaID: q.ID, ReleaseNo: "REL-TINY",
		FlowM3s: 5, VolumeWanM3: 0.00001, ReleasedAt: &now, Operator: "甲", OperatorUserID: 1,
	}
	if err := CreateRelease(db, &tinyRel, []uint{1}, now); err == nil {
		t.Fatal("release volume 0.00001 must be rejected after Round4")
	}

	// 节水补贴 0.00001 / 0.001 舍入归零与乘法溢出（saved * unit > MaxRebateYuan 或 Inf）必须拒绝
	badRebates := []SavingRebateOrder{
		{PlantID: 1, QuotaID: q.ID, RebateNo: "R-T1", BankVoucher: "V-T1", SavedWanM3: 0.00001, UnitYuanPerWan: 1500, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, QuotaID: q.ID, RebateNo: "R-T2", BankVoucher: "V-T2", SavedWanM3: 10, UnitYuanPerWan: 0.001, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, QuotaID: q.ID, RebateNo: "R-INF", BankVoucher: "V-INF", SavedWanM3: 1e308, UnitYuanPerWan: 1e308, Creator: "甲", CreatorUserID: 1},
		{PlantID: 1, QuotaID: q.ID, RebateNo: "R-CAP", BankVoucher: "V-CAP", SavedWanM3: 1e7, UnitYuanPerWan: 1e7, Creator: "甲", CreatorUserID: 1},
	}
	for _, br := range badRebates {
		row := br
		if err := CreateRebateOrder(db, &row, []uint{1}); err == nil {
			t.Fatalf("expected invalid rebate %s to fail", br.RebateNo)
		}
	}

	// 2. HTTP 层唯一键冲突统一返回 409
	curScope := &mw.Scope{UserID: 801, Role: "operator", PlantIDs: []uint{1}}
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	w := doJSONReq(r, http.MethodPost, "/biz/t86-canal-quota/quotas", map[string]any{
		"plantId": 1, "canalCode": "CQ-NUM-01", "canalName": "重复编码",
		"year": 2026, "annualQuotaWanM3": 50, "maxFlowM3s": 5,
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate canalCode expected 409, got %d body=%s", w.Code, w.Body.String())
	}

	// 首次提交补贴成功，重复 bankVoucher 返回 409
	w = doJSONReq(r, http.MethodPost, "/biz/t86-canal-quota/rebates", map[string]any{
		"plantId": 1, "quotaId": q.ID, "rebateNo": "RBT-HTTP-1", "bankVoucher": "BV-HTTP-DUP",
		"savedWanM3": 5, "unitYuanPerWan": 1000,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("first rebate expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	qOther := seedQuota(t, db, 1, "CQ-NUM-02", 50, 10)
	w = doJSONReq(r, http.MethodPost, "/biz/t86-canal-quota/rebates", map[string]any{
		"plantId": 1, "quotaId": qOther.ID, "rebateNo": "RBT-HTTP-2", "bankVoucher": "BV-HTTP-DUP",
		"savedWanM3": 5, "unitYuanPerWan": 1000,
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate bankVoucher expected 409, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 10}, OrgID: 1, Name: "灌区一厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 20}, OrgID: 2, Name: "灌区二厂"}).Error

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	countAll := func() (q, r, u, b int64) {
		_ = db.Model(&CanalQuota{}).Count(&q).Error
		_ = db.Model(&GateReleaseLog{}).Count(&r).Error
		_ = db.Model(&GateUnlockReq{}).Count(&u).Error
		_ = db.Model(&SavingRebateOrder{}).Count(&b).Error
		return
	}
	q1, r1, u1, b1 := countAll()
	if q1 != 6 || r1 != 8 || u1 != 2 || b1 != 4 {
		t.Fatalf("unexpected demo counts after 1st run: quotas=%d releases=%d unlocks=%d rebates=%d", q1, r1, u1, b1)
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}
	q2, r2, u2, b2 := countAll()
	if q2 != q1 || r2 != r1 || u2 != u1 || b2 != b1 {
		t.Fatalf("PolishDemoData not idempotent: (%d,%d,%d,%d) -> (%d,%d,%d,%d)", q1, r1, u1, b1, q2, r2, u2, b2)
	}

	// 验证超流红牌锁闸演示渠段已正确回填 last_lock_id > 0
	var locked []CanalQuota
	if err := db.Where("status = ?", QuotaStatusRedLocked).Find(&locked).Error; err != nil {
		t.Fatal(err)
	}
	if len(locked) != 2 {
		t.Fatalf("expected 2 red-locked demo quotas, got %d", len(locked))
	}
	for _, lq := range locked {
		if lq.LastLockID == 0 || lq.LastLockAt == nil || lq.LastLockerUserID == 0 {
			t.Fatalf("demo red-locked quota missing lock baseline: %+v", lq)
		}
	}
}

func TestAuditBatchBRegressions(t *testing.T) {
	// 1. P1-B4：sameActor 双侧及单侧 uid == 0 严格 fail-closed
	if !sameActor(0, 0, "Alice", "Bob") || !sameActor(0, 0, "", "") {
		t.Fatal("sameActor(0, 0, ...) must fail-closed (return true)")
	}
	if !sameActor(101, 0, "Alice", "Bob") || !sameActor(0, 102, "Alice", "Bob") {
		t.Fatal("sameActor with either uid == 0 must fail-closed (return true)")
	}
	if sameActor(101, 102, "Alice", "Bob") {
		t.Fatal("distinct valid actors should return false")
	}

	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	q := seedQuota(t, db, 1, "CQ-AUDIT-B", 50.0, 6.0)

	// 业务流验证：若存量补贴单 CreatorUserID == 0，异名审批人调用 ApproveRebateOrder 必须因 fail-closed 被拒
	rbLegacy := SavingRebateOrder{
		PlantID: 1, QuotaID: q.ID, RebateNo: "RBT-LEGACY-UID0", BankVoucher: "BV-LEGACY-UID0",
		SavedWanM3: 5.0, UnitYuanPerWan: 1000.0, RebateYuan: 5000.0,
		Status: RebateStatusPending, Creator: "历史导入员", CreatorUserID: 0,
	}
	if err := db.Create(&rbLegacy).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveRebateOrder(db, rbLegacy.ID, []uint{1}, "财务总工", 901, "审", now); err == nil {
		t.Fatal("ApproveRebateOrder must fail-closed when order.CreatorUserID == 0")
	}

	// 2. P1-B5：demo.go SavingRebateOrder 双唯一键（rebate_no OR bank_voucher）Unscoped 幂等查重
	dbDemo := testDB(t)
	if err := dbDemo.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = dbDemo.Create(&model.Plant{Base: model.Base{ID: 10}, OrgID: 1, Name: "灌区一厂"}).Error
	qPre := seedQuota(t, dbDemo, 10, "CQ-PRE-EXISTING", 100.0, 10.0)

	// 预置一条 rebate_no 不同但已占用 BV-CQ-P10-01 的存量记录，以及一条已软删除但占用 BV-CQ-P10-02 的存量记录
	prePaid := SavingRebateOrder{
		PlantID: 10, QuotaID: qPre.ID,
		RebateNo:       "LEGACY-RBT-CUSTOM-01",
		BankVoucher:    "BV-CQ-P10-01",
		SavedWanM3:     10.0,
		UnitYuanPerWan: 1200.0,
		RebateYuan:     12000.0,
		Status:         RebateStatusPaid,
		Creator:        "存量经办人",
		CreatorUserID:  801,
	}
	if err := dbDemo.Create(&prePaid).Error; err != nil {
		t.Fatal(err)
	}
	preDeleted := SavingRebateOrder{
		PlantID: 10, QuotaID: qPre.ID,
		RebateNo:       "LEGACY-RBT-CUSTOM-02",
		BankVoucher:    "BV-CQ-P10-02",
		SavedWanM3:     8.0,
		UnitYuanPerWan: 1200.0,
		RebateYuan:     9600.0,
		Status:         RebateStatusRejected,
		Creator:        "存量经办人",
		CreatorUserID:  801,
	}
	if err := dbDemo.Create(&preDeleted).Error; err != nil {
		t.Fatal(err)
	}
	if err := dbDemo.Delete(&preDeleted).Error; err != nil {
		t.Fatal(err)
	}

	// 连续两次运行 PolishDemoData 必须零冲突幂等通过
	if err := PolishDemoData(dbDemo); err != nil {
		t.Fatalf("PolishDemoData with pre-existing bank_voucher failed: %v", err)
	}
	if err := PolishDemoData(dbDemo); err != nil {
		t.Fatalf("second PolishDemoData with pre-existing bank_voucher failed: %v", err)
	}
}
