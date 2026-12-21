package supplychem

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

var testDBSeq uint64

func setupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := atomic.AddUint64(&testDBSeq, 1)
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), seq)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedPlantAndUsers(t *testing.T, db *gorm.DB) (model.Plant, model.Plant) {
	t.Helper()
	p1 := model.Plant{OrgID: 101, BizType: "supply", Name: "城东供水厂", ShortName: "城东水厂", Status: "running"}
	p2 := model.Plant{OrgID: 102, BizType: "supply", Name: "城南供水厂", ShortName: "城南水厂", Status: "running"}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{Base: model.Base{ID: 11}, Username: "alice", Name: "Alice"},
		{Base: model.Base{ID: 12}, Username: "bob", Name: "Bob"},
		{Base: model.Base{ID: 13}, Username: "carol", Name: "Carol"},
		{Base: model.Base{ID: 14}, Username: "alice_dup", Name: "  aLiCe  "},
		{Base: model.Base{ID: 15}, Username: "dave", Name: "Dave"},
	}
	for _, u := range users {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	return p1, p2
}

func newTestRouter(db *gorm.DB, scopeFn func() *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t83-supply-chem", func(c *gin.Context) {
		if scopeFn != nil {
			if sc := scopeFn(); sc != nil {
				c.Set("sw.scope", sc)
			}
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

func TestEmptyPlantScopeWrite403AndEmptySliceJSON(t *testing.T) {
	db := setupTestDB(t)
	p1, _ := seedPlantAndUsers(t, db)

	// 1) 空切片 [] 检查（有效 scope 但尚无数据，list 必须为 [] 而非 null）
	rValid := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{p1.ID}}
	})
	for _, ep := range []string{"/lines", "/logs", "/boosts", "/month-locks"} {
		w := doJSON(t, rValid, http.MethodGet, "/api/biz/t83-supply-chem"+ep, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s must return empty JSON array [], got %s", ep, w.Body.String())
		}
	}

	// 2) 空 PlantIDs 全部写操作（含全部 PUT）优先返回 403，即便 uid==0 也不返回 400
	rEmpty := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}
	})
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/biz/t83-supply-chem/lines", map[string]any{"plantId": p1.ID}},
		{http.MethodPost, "/api/biz/t83-supply-chem/logs", map[string]any{"plantId": p1.ID}},
		{http.MethodPost, "/api/biz/t83-supply-chem/boosts", map[string]any{"plantId": p1.ID}},
		{http.MethodPost, "/api/biz/t83-supply-chem/month-locks", map[string]any{"plantId": p1.ID, "periodMonth": "2026-12"}},
		{http.MethodPut, "/api/biz/t83-supply-chem/lines/1/unlock", map[string]any{}},
		{http.MethodPut, "/api/biz/t83-supply-chem/boosts/1/approve", map[string]any{}},
		{http.MethodPut, "/api/biz/t83-supply-chem/boosts/1/reject", map[string]any{"reviewNote": "x"}},
		{http.MethodPut, "/api/biz/t83-supply-chem/boosts/1/close", map[string]any{}},
		{http.MethodPut, "/api/biz/t83-supply-chem/month-locks/1/lock", map[string]any{}},
	}
	for _, tc := range writeCases {
		w := doJSON(t, rEmpty, tc.method, tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs %s %s status=%d, want 403, body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3) nil scope 写接口同样返回 403
	rNil := newTestRouter(db, func() *mw.Scope { return nil })
	w := doJSON(t, rNil, http.MethodPut, "/api/biz/t83-supply-chem/boosts/1/approve", map[string]any{})
	if w.Code != http.StatusForbidden {
		t.Fatalf("nil scope PUT status=%d, want 403", w.Code)
	}
}

func TestRoundingZeroDivisionDefenseAndUnique409(t *testing.T) {
	db := setupTestDB(t)
	p1, p2 := seedPlantAndUsers(t, db)
	now := time.Now().UTC()

	line := DoseLine{
		PlantID: p1.ID, LineCode: "SC-ZERO-01", LineName: "PAC一线",
		ChemType: ChemTypePAC, StdDoseMgL: 20, MaxDoseMgL: 30,
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &line); err != nil {
		t.Fatal(err)
	}

	// 0.001 经 Round2 舍入后为 0，必须拒绝防止除零或入库 0
	badLogs := []DoseLog{
		{PlantID: p1.ID, LineID: line.ID, LogNo: "L-TINY-INFLOW", InflowM3: 0.001, ActualKg: 10, Operator: "Alice", OperatorUserID: 11},
		{PlantID: p1.ID, LineID: line.ID, LogNo: "L-ZERO-INFLOW", InflowM3: 0, ActualKg: 10, Operator: "Alice", OperatorUserID: 11},
		{PlantID: p1.ID, LineID: line.ID, LogNo: "L-TINY-KG", InflowM3: 1000, ActualKg: 0.0001, Operator: "Alice", OperatorUserID: 11},
		{PlantID: p1.ID, LineID: line.ID, LogNo: "L-NAN", InflowM3: math.NaN(), ActualKg: 10, Operator: "Alice", OperatorUserID: 11},
		{PlantID: p1.ID, LineID: line.ID, LogNo: "L-INF", InflowM3: 1000, ActualKg: math.Inf(1), Operator: "Alice", OperatorUserID: 11},
		{PlantID: p1.ID, LineID: line.ID, LogNo: "L-FUTURE", InflowM3: 1000, ActualKg: 20, DosedAt: ptrTime(now.Add(5 * time.Minute)), Operator: "Alice", OperatorUserID: 11},
	}
	for _, b := range badLogs {
		row := b
		if err := CreateDoseLog(db, []uint{p1.ID}, &row, now); err == nil {
			t.Fatalf("expected error for invalid log %s", b.LogNo)
		}
	}

	// 跨厂站外键拒绝（用 p2 厂站引用 p1 的 line）
	crossLog := DoseLog{PlantID: p2.ID, LineID: line.ID, LogNo: "L-CROSS", InflowM3: 1000, ActualKg: 20, Operator: "Alice", OperatorUserID: 11}
	if err := CreateDoseLog(db, []uint{p1.ID, p2.ID}, &crossLog, now); err == nil {
		t.Fatal("cross-plant line reference must fail")
	}

	// HTTP 层唯一键冲突映射为 409 Conflict
	r := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{p1.ID}}
	})
	w := doJSON(t, r, http.MethodPost, "/api/biz/t83-supply-chem/lines", map[string]any{
		"plantId": p1.ID, "lineCode": "SC-ZERO-01", "lineName": "重复编码线",
		"chemType": ChemTypePAC, "stdDoseMgL": 20, "maxDoseMgL": 30,
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate lineCode HTTP status=%d, want 409, body=%s", w.Code, w.Body.String())
	}
}

func TestOverRedlineAutoLockEmergencyBoost150DualSignAndQueryBypass(t *testing.T) {
	db := setupTestDB(t)
	p1, _ := seedPlantAndUsers(t, db)
	now := time.Now().UTC()

	// 1. 创建投加线：基准 20 mg/L，常规红线 30 mg/L（150% 上限为 45 mg/L）
	line := DoseLine{
		PlantID: p1.ID, LineCode: "SC-RL-01", LineName: "PAC主线",
		ChemType: ChemTypePAC, StdDoseMgL: 20, MaxDoseMgL: 30,
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &line); err != nil {
		t.Fatal(err)
	}

	// 2. 超常规红线投加（36 mg/L > 30 mg/L，无提量单）-> 自动锁线
	t1 := now.Add(-10 * time.Minute)
	lockLog1 := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "LOG-OVER-1",
		InflowM3: 1000, ActualKg: 36, DosedAt: &t1,
		Operator: "Alice", OperatorUserID: 11,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &lockLog1, now); err != nil {
		t.Fatal(err)
	}
	if !lockLog1.OverRedline || lockLog1.Status != LogStatusOverRedline || lockLog1.ActualDoseMgL != 36 {
		t.Fatalf("unexpected lockLog1: %+v", lockLog1)
	}
	var gotLine DoseLine
	_ = db.First(&gotLine, line.ID).Error
	if gotLine.Status != LineStatusLocked || gotLine.LastLockID != lockLog1.ID || gotLine.LastLockerUserID != 11 {
		t.Fatalf("expected locked line, got %+v", gotLine)
	}

	// 3. 补录一条更早时间的超限记录，验证 last_lock_at = max(old, new) 单调推进不倒退
	tOlder := now.Add(-20 * time.Minute)
	lockLogOlder := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "LOG-OVER-OLDER",
		InflowM3: 1000, ActualKg: 38, DosedAt: &tOlder,
		Operator: "Alice", OperatorUserID: 11,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &lockLogOlder, now); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&gotLine, line.ID).Error
	if gotLine.LastLockID != lockLogOlder.ID || gotLine.LastLockAt.UTC().Before(t1) {
		t.Fatalf("last_lock_id/last_lock_at must advance monotonically: id=%d at=%v (t1=%v)", gotLine.LastLockID, gotLine.LastLockAt, t1)
	}

	// 4. 高浊应急提量 >150%（45.1 > 45）、<=100%（30）、过期有效期 均被拦截
	over150 := EmergencyBoost{
		PlantID: p1.ID, LineID: line.ID, BoostNo: "BST-OVER150",
		TurbidityNtu: 220, RequestedDoseMgL: 45.1, Reason: "超150%测试",
		ValidUntil: ptrTime(now.Add(4 * time.Hour)), Creator: "Bob", CreatorUserID: 12,
	}
	if err := CreateEmergencyBoost(db, []uint{p1.ID}, &over150, now); err == nil {
		t.Fatal("boost >150% must be rejected")
	}
	expiredBoost := EmergencyBoost{
		PlantID: p1.ID, LineID: line.ID, BoostNo: "BST-EXP",
		TurbidityNtu: 180, RequestedDoseMgL: 42, Reason: "过期测试",
		ValidUntil: ptrTime(now.Add(-time.Minute)), Creator: "Bob", CreatorUserID: 12,
	}
	if err := CreateEmergencyBoost(db, []uint{p1.ID}, &expiredBoost, now); err == nil {
		t.Fatal("expired valid_until must be rejected")
	}

	// 5. 提交合法高浊应急提量单（45 mg/L == 150%，申请人 Bob/12）
	validBoost := EmergencyBoost{
		PlantID: p1.ID, LineID: line.ID, BoostNo: "BST-OK-1",
		TurbidityNtu: 190, RequestedDoseMgL: 45, Reason: "强降雨原水高浊应急提量",
		ValidUntil: ptrTime(now.Add(6 * time.Hour)), Creator: "Bob", CreatorUserID: 12,
	}
	if err := CreateEmergencyBoost(db, []uint{p1.ID}, &validBoost, now); err != nil {
		t.Fatal(err)
	}

	// 6. 严格异人双签测试：
	// - uid == 0 拒绝
	if _, err := ApproveEmergencyBoost(db, validBoost.ID, []uint{p1.ID}, "Carol", 0, "ok", now); err == nil {
		t.Fatal("uid==0 approver must be rejected")
	}
	// - 同申请人 Bob/12 拒绝
	if _, err := ApproveEmergencyBoost(db, validBoost.ID, []uint{p1.ID}, "Bob", 12, "ok", now); err == nil {
		t.Fatal("creator approving own boost must be rejected")
	}
	// - 同锁线人 Alice/11 拒绝
	if _, err := ApproveEmergencyBoost(db, validBoost.ID, []uint{p1.ID}, "Alice", 11, "ok", now); err == nil {
		t.Fatal("locker approving boost on locked line must be rejected")
	}
	// - 不同 ID(14) 但姓名 trim+忽略大小写等同于锁线人 "  aLiCe  " -> 兜底拒绝！
	if _, err := ApproveEmergencyBoost(db, validBoost.ID, []uint{p1.ID}, "  aLiCe  ", 14, "ok", now); err == nil {
		t.Fatal("trim+case-insensitive same actor as locker must be rejected")
	}

	// 7. 第三方 Carol/13 通过 HTTP 带脏参数 ?plantId=abc 审批通过（验证写后回读不调 h.query）
	curScope := &mw.Scope{UserID: 13, Role: "operator", PlantIDs: []uint{p1.ID}}
	r := newTestRouter(db, func() *mw.Scope { return curScope })
	wApprove := doJSON(t, r, http.MethodPut,
		fmt.Sprintf("/api/biz/t83-supply-chem/boosts/%d/approve?plantId=abc", validBoost.ID),
		map[string]any{"reviewNote": "三方双签通过"},
	)
	if wApprove.Code != http.StatusOK {
		t.Fatalf("approve with ?plantId=abc status=%d, want 200, body=%s", wApprove.Code, wApprove.Body.String())
	}

	// 8. 应急提量生效期间，42 mg/L（>30 且 <=45）被容忍运行不锁线；但 46 mg/L（>45）依然锁线
	okBoostLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "LOG-BOOST-OK",
		InflowM3: 1000, ActualKg: 42, DosedAt: ptrTime(now.Add(-5 * time.Minute)),
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &okBoostLog, now); err != nil {
		t.Fatal(err)
	}
	if okBoostLog.OverRedline || okBoostLog.Status != LogStatusBoosted || okBoostLog.BoostID != validBoost.ID {
		t.Fatalf("expected boosted log tolerated, got %+v", okBoostLog)
	}

	// 9. 使用 ?plantId=abc 解锁投加线（Carol/13 异于锁线人 Alice/11 与提量申请人 Bob/12）
	wUnlock := doJSON(t, r, http.MethodPut,
		fmt.Sprintf("/api/biz/t83-supply-chem/lines/%d/unlock?plantId=abc", line.ID),
		map[string]any{},
	)
	if wUnlock.Code != http.StatusOK {
		t.Fatalf("unlock with ?plantId=abc status=%d, want 200, body=%s", wUnlock.Code, wUnlock.Body.String())
	}
	_ = db.First(&gotLine, line.ID).Error
	if gotLine.Status != LineStatusNormal {
		t.Fatalf("expected unlocked line normal, got %s", gotLine.Status)
	}

	// 10. 关闭提量单（带 ?plantId=abc）后，再投加 42 mg/L 恢复按常规红线 30 mg/L 触发锁线
	wClose := doJSON(t, r, http.MethodPut,
		fmt.Sprintf("/api/biz/t83-supply-chem/boosts/%d/close?plantId=abc", validBoost.ID),
		map[string]any{},
	)
	if wClose.Code != http.StatusOK {
		t.Fatalf("close boost with ?plantId=abc status=%d, want 200, body=%s", wClose.Code, wClose.Body.String())
	}
	relockAt := now.Add(-2 * time.Minute)
	relockLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "LOG-RELOCK",
		InflowM3: 1000, ActualKg: 42, DosedAt: &relockAt,
		Operator: "Alice", OperatorUserID: 11,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &relockLog, now); err != nil {
		t.Fatal(err)
	}
	if !relockLog.OverRedline {
		t.Fatal("after boost closed, 42 mg/L must trigger over-redline lock")
	}

	// 无锁后合格正常投加且无生效提量单时禁止解锁
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Carol", 13, now); err == nil {
		t.Fatal("unlock without post-lock normal log or active boost must fail")
	}
	// 补录锁前时间的正常投加也不允许解锁
	preLockNormal := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "LOG-NORM-PRE",
		InflowM3: 1000, ActualKg: 22, DosedAt: ptrTime(relockAt.Add(-time.Minute)),
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &preLockNormal, now); err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Carol", 13, now); err == nil {
		t.Fatal("pre-lock normal log must not satisfy unlock")
	}
	// 补录锁后合格正常投加（dosed_at > last_lock_at && id > last_lock_id），Bob/12 录入
	postLockNormal := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "LOG-NORM-POST",
		InflowM3: 1000, ActualKg: 22, DosedAt: ptrTime(relockAt.Add(time.Minute)),
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &postLockNormal, now); err != nil {
		t.Fatal(err)
	}
	// Bob/12（锁后合格记录操作人）不得自己解锁
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Bob", 12, now); err == nil {
		t.Fatal("post-lock log operator must not self-unlock")
	}
	// Carol/13 解锁成功
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Carol", 13, now); err != nil {
		t.Fatalf("third-party unlock after post-lock normal log failed: %v", err)
	}

	// 11. 驳回提量单（带 ?plantId=abc）
	rejBoost := EmergencyBoost{
		PlantID: p1.ID, LineID: line.ID, BoostNo: "BST-REJ-1",
		TurbidityNtu: 160, RequestedDoseMgL: 40, Reason: "待驳回申请",
		ValidUntil: ptrTime(now.Add(4 * time.Hour)), Creator: "Bob", CreatorUserID: 12,
	}
	if err := CreateEmergencyBoost(db, []uint{p1.ID}, &rejBoost, now); err != nil {
		t.Fatal(err)
	}
	wRej := doJSON(t, r, http.MethodPut,
		fmt.Sprintf("/api/biz/t83-supply-chem/boosts/%d/reject?plantId=abc", rejBoost.ID),
		map[string]any{"reviewNote": "原水浊度已回落，无需提量"},
	)
	if wRej.Code != http.StatusOK {
		t.Fatalf("reject with ?plantId=abc status=%d, want 200, body=%s", wRej.Code, wRej.Body.String())
	}
}

func TestMonthLockNoCreatorOverwriteGatesAndConcurrency(t *testing.T) {
	db := setupTestDB(t)
	p1, _ := seedPlantAndUsers(t, db)
	now := time.Now().UTC()
	pm := now.Format("2006-01")

	line := DoseLine{
		PlantID: p1.ID, LineCode: "SC-ML-01", LineName: "次氯酸钠线",
		ChemType: ChemTypeNaClO, StdDoseMgL: 2.0, MaxDoseMgL: 3.0,
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &line); err != nil {
		t.Fatal(err)
	}

	// 1. Alice/11 创建月度草稿
	draft1, err := CreateOrRefreshMonthLock(db, []uint{p1.ID}, p1.ID, pm, "Alice", 11)
	if err != nil {
		t.Fatal(err)
	}
	if draft1.Creator != "Alice" || draft1.CreatorUserID != 11 {
		t.Fatalf("unexpected draft1 creator: %+v", draft1)
	}

	// 2. 录入一条正常投加后，由 Bob/12 刷新草稿 -> 汇总更新，但 Creator/CreatorUserID 严禁被覆写！
	log1 := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "ML-LOG-1",
		InflowM3: 10000, ActualKg: 22, DosedAt: ptrTime(now.Add(-5 * time.Minute)),
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &log1, now); err != nil {
		t.Fatal(err)
	}
	draft2, err := CreateOrRefreshMonthLock(db, []uint{p1.ID}, p1.ID, pm, "Bob", 12)
	if err != nil {
		t.Fatal(err)
	}
	if draft2.Creator != "Alice" || draft2.CreatorUserID != 11 {
		t.Fatalf("refreshing draft must NOT overwrite creator! got %s/%d", draft2.Creator, draft2.CreatorUserID)
	}
	if draft2.TotalKg != 22 {
		t.Fatalf("expected refreshed totalKg=22, got %v", draft2.TotalKg)
	}
	// 原发起人 Alice/11 试图定稿必须被拒（即使 Bob 刷新过草稿）
	if _, err := LockMonthChemLock(db, draft2.ID, []uint{p1.ID}, "Alice", 11, now); err == nil {
		t.Fatal("original creator Alice must not lock own month draft")
	}

	// 3. 存在待审批应急提量单时，禁止定稿
	pendingBoost := EmergencyBoost{
		PlantID: p1.ID, LineID: line.ID, BoostNo: "ML-BST-PEND",
		TurbidityNtu: 120, RequestedDoseMgL: 4.0, Reason: "高浊应急",
		ValidUntil: ptrTime(now.Add(4 * time.Hour)), Creator: "Alice", CreatorUserID: 11,
	}
	if err := CreateEmergencyBoost(db, []uint{p1.ID}, &pendingBoost, now); err != nil {
		t.Fatal(err)
	}
	if _, err := LockMonthChemLock(db, draft2.ID, []uint{p1.ID}, "Carol", 13, now); err == nil {
		t.Fatal("month lock must fail while pending emergency boost exists")
	}
	// 驳回待审批提量单
	if _, err := RejectEmergencyBoost(db, pendingBoost.ID, []uint{p1.ID}, "Bob", 12, "取消申请", now); err != nil {
		t.Fatal(err)
	}

	// 4. 存在超红线锁线投加线时，禁止定稿
	overAt := now.Add(-3 * time.Minute)
	overLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "ML-LOG-OVER",
		InflowM3: 10000, ActualKg: 40, DosedAt: &overAt,
		Operator: "Alice", OperatorUserID: 11,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &overLog, now); err != nil {
		t.Fatal(err)
	}
	if _, err := LockMonthChemLock(db, draft2.ID, []uint{p1.ID}, "Carol", 13, now); err == nil {
		t.Fatal("month lock must fail while locked dose line exists")
	}
	// 锁后合格投加并解锁
	normAfter := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "ML-LOG-RECOVER",
		InflowM3: 10000, ActualKg: 20, DosedAt: ptrTime(overAt.Add(time.Minute)),
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &normAfter, now); err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Carol", 13, now); err != nil {
		t.Fatal(err)
	}

	// 5. 并发 8 协程抢先定稿（带 ?plantId=abc HTTP 路径），仅成功 1 次
	r := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 13, Role: "operator", PlantIDs: []uint{p1.ID}}
	})
	var wg sync.WaitGroup
	var okCnt int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := doJSON(t, r, http.MethodPut,
				fmt.Sprintf("/api/biz/t83-supply-chem/month-locks/%d/lock?plantId=abc", draft2.ID),
				map[string]any{},
			)
			if w.Code == http.StatusOK {
				atomic.AddInt32(&okCnt, 1)
			}
		}()
	}
	wg.Wait()
	if okCnt != 1 {
		t.Fatalf("concurrent month lock okCnt=%d, want 1", okCnt)
	}

	// 6. 月报已定稿后，禁止新增该月投加，禁止再次刷新草稿
	afterLockLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "ML-LOG-AFTER-LOCK",
		InflowM3: 10000, ActualKg: 20, DosedAt: ptrTime(now),
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &afterLockLog, now); err == nil {
		t.Fatal("creating dose log in locked month must fail")
	}
	if _, err := CreateOrRefreshMonthLock(db, []uint{p1.ID}, p1.ID, pm, "Carol", 13); err == nil {
		t.Fatal("refreshing locked month draft must fail")
	}
}

func TestConcurrentUnlockAndApproveRace(t *testing.T) {
	db := setupTestDB(t)
	p1, _ := seedPlantAndUsers(t, db)
	now := time.Now().UTC()

	line := DoseLine{
		PlantID: p1.ID, LineCode: "SC-RACE-01", LineName: "PAM投加线",
		ChemType: ChemTypePAM, StdDoseMgL: 0.5, MaxDoseMgL: 0.8,
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &line); err != nil {
		t.Fatal(err)
	}
	lockAt := now.Add(-5 * time.Minute)
	lockLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "RACE-LOCK-1",
		InflowM3: 1000, ActualKg: 1.0, DosedAt: &lockAt,
		Operator: "Alice", OperatorUserID: 11,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &lockLog, now); err != nil {
		t.Fatal(err)
	}

	boost := EmergencyBoost{
		PlantID: p1.ID, LineID: line.ID, BoostNo: "RACE-BST-1",
		TurbidityNtu: 210, RequestedDoseMgL: 1.2, Reason: "高浊应急",
		ValidUntil: ptrTime(now.Add(5 * time.Hour)), Creator: "Bob", CreatorUserID: 12,
	}
	if err := CreateEmergencyBoost(db, []uint{p1.ID}, &boost, now); err != nil {
		t.Fatal(err)
	}

	// 并发 6 协程审批同一提量单，仅成功 1 次
	var wg sync.WaitGroup
	var approveOK int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ApproveEmergencyBoost(db, boost.ID, []uint{p1.ID}, "Carol", 13, "并发审批", now); err == nil {
				atomic.AddInt32(&approveOK, 1)
			}
		}()
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("concurrent approve ok=%d, want 1", approveOK)
	}

	// 并发 6 协程解锁同一锁线投加线，仅成功 1 次
	var unlockOK int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Dave", 15, now); err == nil {
				atomic.AddInt32(&unlockOK, 1)
			}
		}()
	}
	wg.Wait()
	if unlockOK != 1 {
		t.Fatalf("concurrent unlock ok=%d, want 1", unlockOK)
	}
}

func TestPolishDemoDataCrossMonthIdempotent(t *testing.T) {
	db := setupTestDB(t)
	seedPlantAndUsers(t, db)

	tNov := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	tDec := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	// 11 月连续执行两次幂等
	if err := polishDemoDataAt(db, tNov); err != nil {
		t.Fatalf("polish Nov #1 failed: %v", err)
	}
	var lineCnt1, logCnt1, boostCnt1, mlockCnt1 int64
	db.Model(&DoseLine{}).Count(&lineCnt1)
	db.Model(&DoseLog{}).Count(&logCnt1)
	db.Model(&EmergencyBoost{}).Count(&boostCnt1)
	db.Model(&MonthChemLock{}).Count(&mlockCnt1)
	if lineCnt1 == 0 || logCnt1 == 0 || boostCnt1 == 0 || mlockCnt1 == 0 {
		t.Fatalf("demo counts should be >0: lines=%d logs=%d boosts=%d mlocks=%d", lineCnt1, logCnt1, boostCnt1, mlockCnt1)
	}

	if err := polishDemoDataAt(db, tNov); err != nil {
		t.Fatalf("polish Nov #2 failed: %v", err)
	}
	var lineCnt2, logCnt2, boostCnt2, mlockCnt2 int64
	db.Model(&DoseLine{}).Count(&lineCnt2)
	db.Model(&DoseLog{}).Count(&logCnt2)
	db.Model(&EmergencyBoost{}).Count(&boostCnt2)
	db.Model(&MonthChemLock{}).Count(&mlockCnt2)
	if lineCnt1 != lineCnt2 || logCnt1 != logCnt2 || boostCnt1 != boostCnt2 || mlockCnt1 != mlockCnt2 {
		t.Fatalf("same-month polish not idempotent: (%d,%d,%d,%d) vs (%d,%d,%d,%d)",
			lineCnt1, logCnt1, boostCnt1, mlockCnt1, lineCnt2, logCnt2, boostCnt2, mlockCnt2)
	}

	// 跨自然月到 12 月连续执行两次：无唯一键冲突、自动补齐新月份、同月幂等
	if err := polishDemoDataAt(db, tDec); err != nil {
		t.Fatalf("polish Dec #1 failed: %v", err)
	}
	var lineCnt3, logCnt3, boostCnt3, mlockCnt3 int64
	db.Model(&DoseLine{}).Count(&lineCnt3)
	db.Model(&DoseLog{}).Count(&logCnt3)
	db.Model(&EmergencyBoost{}).Count(&boostCnt3)
	db.Model(&MonthChemLock{}).Count(&mlockCnt3)
	if lineCnt3 != lineCnt1 {
		t.Fatalf("lines should stay constant across months: got %d want %d", lineCnt3, lineCnt1)
	}
	if logCnt3 <= logCnt1 || boostCnt3 <= boostCnt1 || mlockCnt3 <= mlockCnt1 {
		t.Fatalf("cross-month polish should add new month records: logs %d->%d boosts %d->%d mlocks %d->%d",
			logCnt1, logCnt3, boostCnt1, boostCnt3, mlockCnt1, mlockCnt3)
	}

	if err := polishDemoDataAt(db, tDec); err != nil {
		t.Fatalf("polish Dec #2 failed: %v", err)
	}
	var logCnt4, boostCnt4, mlockCnt4 int64
	db.Model(&DoseLog{}).Count(&logCnt4)
	db.Model(&EmergencyBoost{}).Count(&boostCnt4)
	db.Model(&MonthChemLock{}).Count(&mlockCnt4)
	if logCnt4 != logCnt3 || boostCnt4 != boostCnt3 || mlockCnt4 != mlockCnt3 {
		t.Fatalf("second Dec polish not idempotent")
	}

	// 校验公开入口 PolishDemoData 同样幂等
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData failed: %v", err)
	}

	// 删除首厂并新增厂站后重跑，验证按真实 p.ID 构造单号且不撞 1062
	var plants []model.Plant
	if err := db.Order("id").Find(&plants).Error; err != nil || len(plants) < 2 {
		t.Fatalf("find plants failed: %v", err)
	}
	if err := db.Unscoped().Delete(&model.Plant{}, plants[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	p3 := model.Plant{OrgID: 103, BizType: "supply", Name: "城北供水厂", ShortName: "城北水厂", Status: "running"}
	if err := db.Create(&p3).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after deleting first plant failed: %v", err)
	}
}

func TestAuditRegressions_LatestLogUnlockGate_RuneLen_Priority403(t *testing.T) {
	db := setupTestDB(t)
	p1, _ := seedPlantAndUsers(t, db)
	now := time.Now().UTC()

	// 1. P1-01：空 PlantIDs 传坏 JSON / 非法 ID 仍最优先返 403
	rEmpty := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}
	})
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/biz/t83-supply-chem/lines"},
		{http.MethodPost, "/api/biz/t83-supply-chem/logs"},
		{http.MethodPost, "/api/biz/t83-supply-chem/boosts"},
		{http.MethodPost, "/api/biz/t83-supply-chem/month-locks"},
		{http.MethodPut, "/api/biz/t83-supply-chem/lines/bad/unlock"},
		{http.MethodPut, "/api/biz/t83-supply-chem/boosts/0/approve"},
		{http.MethodPut, "/api/biz/t83-supply-chem/boosts/bad/reject"},
		{http.MethodPut, "/api/biz/t83-supply-chem/boosts/bad/close"},
		{http.MethodPut, "/api/biz/t83-supply-chem/month-locks/bad/lock"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{bad-json`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. P0-06：锁后先有一条合格正常记录，再有一条超标/异常记录，最新一条不合格仍必须拒绝解锁
	line := DoseLine{
		PlantID: p1.ID, LineCode: "SC-LATEST-01", LineName: "PAC复核防绕过线",
		ChemType: ChemTypePAC, StdDoseMgL: 20, MaxDoseMgL: 30,
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &line); err != nil {
		t.Fatal(err)
	}
	tLock := now.Add(-10 * time.Minute)
	lockLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "SC-LT-LOCK",
		InflowM3: 1000, ActualKg: 40, DosedAt: &tLock,
		Operator: "Alice", OperatorUserID: 11,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &lockLog, now); err != nil {
		t.Fatal(err)
	}
	// 锁后第一条：合格正常记录（Bob/12）
	tPass := now.Add(-6 * time.Minute)
	passLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "SC-LT-PASS",
		InflowM3: 1000, ActualKg: 22, DosedAt: &tPass,
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &passLog, now); err != nil {
		t.Fatal(err)
	}
	// 锁后最新一条：再次超标（或非正常状态），哪怕直接落库未推进 last_lock_id，也绝不可凭旧的 passLog 绕过解锁！
	tBad := now.Add(-2 * time.Minute)
	badLatest := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "SC-LT-BAD", PeriodMonth: now.Format("2006-01"),
		InflowM3: 1000, ActualKg: 38, ActualDoseMgL: 38, StdDoseMgL: 20, MaxDoseMgL: 30,
		EffectiveLimitMgL: 30, DeviationPct: 90, OverRedline: true, Status: LogStatusOverRedline,
		DosedAt: &tBad, Operator: "Bob", OperatorUserID: 12,
	}
	if err := db.Create(&badLatest).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Carol", 13, now); err == nil {
		t.Fatal("unlock must be rejected when latest post-lock log is over redline, even if an earlier post-lock log passed")
	}

	// 补录一条更新的合格正常记录（覆盖最新一条）后，方允许第三方 Carol/13 解锁
	tRecover := now.Add(-1 * time.Minute)
	recoverLog := DoseLog{
		PlantID: p1.ID, LineID: line.ID, LogNo: "SC-LT-REC",
		InflowM3: 1000, ActualKg: 21, DosedAt: &tRecover,
		Operator: "Bob", OperatorUserID: 12,
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &recoverLog, now); err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockDoseLine(db, line.ID, []uint{p1.ID}, "Carol", 13, now); err != nil {
		t.Fatalf("unlock should pass once latest post-lock log is normal, got %v", err)
	}

	// 3. P1-08：中文满字长（64 / 128 汉字）放行，超长（65 / 129 汉字）返 400
	full64 := strings.Repeat("药", 64)
	full128 := strings.Repeat("剂", 128)
	over65 := strings.Repeat("药", 65)
	over129 := strings.Repeat("剂", 129)

	cnLine := DoseLine{
		PlantID: p1.ID, LineCode: full64, LineName: full128,
		ChemType: ChemTypePAC, StdDoseMgL: 20, MaxDoseMgL: 30,
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &cnLine); err != nil {
		t.Fatalf("64/128 Chinese runes DoseLine should pass, got %v", err)
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &DoseLine{
		PlantID: p1.ID, LineCode: over65, LineName: "正常名",
		ChemType: ChemTypePAC, StdDoseMgL: 20, MaxDoseMgL: 30,
	}); err == nil {
		t.Fatal("65 Chinese runes LineCode must be rejected")
	}
	if err := CreateDoseLine(db, []uint{p1.ID}, &DoseLine{
		PlantID: p1.ID, LineCode: "SC-LEN-OK", LineName: over129,
		ChemType: ChemTypePAC, StdDoseMgL: 20, MaxDoseMgL: 30,
	}); err == nil {
		t.Fatal("129 Chinese runes LineName must be rejected")
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &DoseLog{
		PlantID: p1.ID, LineID: cnLine.ID, LogNo: full64,
		InflowM3: 1000, ActualKg: 20, DosedAt: ptrTime(now),
		Operator: "Alice", OperatorUserID: 11,
	}, now); err != nil {
		t.Fatalf("64 Chinese runes LogNo should pass, got %v", err)
	}
	if err := CreateDoseLog(db, []uint{p1.ID}, &DoseLog{
		PlantID: p1.ID, LineID: cnLine.ID, LogNo: over65,
		InflowM3: 1000, ActualKg: 20, DosedAt: ptrTime(now),
		Operator: "Alice", OperatorUserID: 11,
	}, now); err == nil {
		t.Fatal("65 Chinese runes LogNo must be rejected")
	}
}
