package equipcalib

import (
	"bytes"
	"encoding/json"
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

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	seq := testDBSeq.Add(1)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:equipcalib_%s_%d?mode=memory&cache=shared", name, seq)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedMeter(t *testing.T, db *gorm.DB, plantID uint, code string, maxErr float64) OnlineMeter {
	t.Helper()
	m := OnlineMeter{
		PlantID:   plantID,
		MeterCode: code,
		MeterName: "在线浊度仪-" + code,
		ParamType: "浊度",
		MaxErrPct: maxErr,
	}
	if err := CreateMeter(db, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPlantScopeAndCrossPlantIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{DB: db}

	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope should deny")
	}

	m1 := seedMeter(t, db, 1, "M-P1", 5)
	_ = seedMeter(t, db, 2, "M-P2", 5)

	cases := []struct {
		name   string
		method string
		url    string
		body   string
		scope  *mw.Scope
		want   int
	}{
		{"缺失scope拒查", http.MethodGet, "/meters", "", nil, http.StatusForbidden},
		{"非admin空范围拒查", http.MethodGet, "/meters", "", &mw.Scope{Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"非admin nil范围拒查", http.MethodGet, "/meters", "", &mw.Scope{Role: "operator", PlantIDs: nil}, http.StatusForbidden},
		{"跨厂查询拒绝", http.MethodGet, "/meters?plantId=2", "", &mw.Scope{Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
		{"跨厂创建仪表拒绝", http.MethodPost, "/meters", `{"plantId":2,"meterCode":"M-X","meterName":"越权仪","paramType":"浊度","maxErrPct":5}`, &mw.Scope{Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
	}

	r := gin.New()
	var currentScope *mw.Scope
	r.Use(func(c *gin.Context) {
		if currentScope != nil {
			c.Set("sw.scope", currentScope)
		}
		c.Next()
	})
	Register(r.Group(""), db)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			currentScope = tc.scope
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.want, w.Body.String())
			}
		})
	}

	// 同用户仅可见本厂记录
	currentScope = &mw.Scope{Role: "operator", PlantIDs: []uint{1}}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/meters", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "M-P2") || !strings.Contains(w.Body.String(), "M-P1") {
		t.Fatalf("plant isolation leaked: %s", w.Body.String())
	}

	// 关联 MeterID 跨 PlantID 必须拦截
	err := CreateCompare(db, &CompareRecord{
		PlantID:        2,
		MeterID:        m1.ID,
		CompareNo:      "CMP-CROSS",
		OnlineVal:      1.0,
		LabVal:         1.0,
		Operator:       "张工",
		OperatorUserID: 1,
	})
	if err == nil {
		t.Fatal("cross-plant meter compare should fail")
	}

	_ = h
}

func TestExpiredSolutionFreezesAndDeniesConsume(t *testing.T) {
	db := testDB(t)
	past := time.Now().Add(-10 * time.Minute)
	// 模拟原本状态为“在库”，但当前已超过效期的标液
	sol := CalibSolution{
		PlantID:      1,
		LotNo:        "LOT-EXP-01",
		SolutionName: "过期余氯标液",
		ParamType:    "余氯",
		StockMl:      100,
		ExpiryAt:     &past,
		Status:       StatusSolInStock,
	}
	if err := db.Create(&sol).Error; err != nil {
		t.Fatal(err)
	}
	if err := ConsumeSolution(db, sol.ID, []uint{1}, 10); err == nil {
		t.Fatal("expired solution consume should be rejected")
	}
	var got CalibSolution
	if err := db.First(&got, sol.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusSolExpired || got.StockMl != 100 {
		t.Fatalf("expected persisted expired-frozen without deduction, got=%+v", got)
	}
}

func TestConcurrentSolutionConsumeNoNegativeStock(t *testing.T) {
	db := testDB(t)
	future := time.Now().Add(24 * time.Hour)
	sol := CalibSolution{
		PlantID:      1,
		LotNo:        "LOT-RACE-01",
		SolutionName: "高纯浊度标液",
		ParamType:    "浊度",
		StockMl:      100,
		ExpiryAt:     &future,
	}
	if err := CreateSolution(db, &sol); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ConsumeSolution(db, sol.ID, []uint{1}, 20); err == nil {
				okCount.Add(1)
			}
		}()
	}
	wg.Wait()

	var got CalibSolution
	if err := db.First(&got, sol.ID).Error; err != nil {
		t.Fatal(err)
	}
	if okCount.Load() != 5 {
		t.Fatalf("expected 5 successful consumptions, got %d", okCount.Load())
	}
	if got.StockMl != 0 || got.Status != StatusSolDepleted {
		t.Fatalf("expected zero stock and depleted status, got stock=%v status=%s", got.StockMl, got.Status)
	}
}

func TestCompareOverLimitLocksMeterAndBlocksInvalidLabVal(t *testing.T) {
	db := testDB(t)
	m := seedMeter(t, db, 1, "M-LOCK-01", 5)

	if err := CreateCompare(db, &CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-ZERO-LAB",
		OnlineVal:      1.2,
		LabVal:         0,
		Operator:       "测试员",
		OperatorUserID: 11,
	}); err == nil {
		t.Fatal("labVal <= 0 should fail")
	}

	// 合格比对不锁数
	okRec := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-OK-1",
		OnlineVal:      10.4,
		LabVal:         10.0,
		Operator:       "测试员",
		OperatorUserID: 11,
	}
	if err := CreateCompare(db, &okRec); err != nil {
		t.Fatal(err)
	}
	if !okRec.Passed || okRec.ErrPct != 4 {
		t.Fatalf("unexpected ok compare: %+v", okRec)
	}

	// 超差比对触发锁数并写 LastLockID / LastLockAt
	badRec := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-BAD-1",
		OnlineVal:      11.2,
		LabVal:         10.0,
		Operator:       "测试员",
		OperatorUserID: 11,
	}
	if err := CreateCompare(db, &badRec); err != nil {
		t.Fatal(err)
	}
	if badRec.Passed || badRec.ErrPct != 12 {
		t.Fatalf("unexpected bad compare: %+v", badRec)
	}
	var got OnlineMeter
	if err := db.First(&got, m.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusMeterLocked || got.LastLockID != badRec.ID || got.LastLockAt == nil {
		t.Fatalf("meter not locked properly: %+v", got)
	}
}

func TestPriorPassedCompareCannotUnlockAndFutureComparedAtRejected(t *testing.T) {
	db := testDB(t)
	m := seedMeter(t, db, 1, "M-GATE-01", 5)

	// 1. 伪造未来 comparedAt (> now + 1m) 在 engine 层拦截
	future := time.Now().Add(5 * time.Minute)
	if err := CreateCompare(db, &CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-FUTURE",
		OnlineVal:      10.0,
		LabVal:         10.0,
		ComparedAt:     &future,
		Operator:       "操作员A",
		OperatorUserID: 21,
	}); err == nil {
		t.Fatal("future comparedAt should be rejected by engine")
	}

	// 2. 锁数前的合格比对
	tBefore := time.Now().Add(-20 * time.Minute)
	priorOK := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-PRIOR-OK",
		OnlineVal:      10.1,
		LabVal:         10.0,
		ComparedAt:     &tBefore,
		Operator:       "复测员B",
		OperatorUserID: 22,
	}
	if err := CreateCompare(db, &priorOK); err != nil {
		t.Fatal(err)
	}

	// 3. 即使一条先入库的旧记录时间被篡改晚于锁数时间，因 id < LastLockID 仍不得解锁
	tSlightlyAfterLock := time.Now().Add(-5 * time.Minute)
	oldIDNewTime := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-OLDID-NEWTIME",
		OnlineVal:      10.0,
		LabVal:         10.0,
		ComparedAt:     &tSlightlyAfterLock,
		Operator:       "复测员B",
		OperatorUserID: 22,
	}
	if err := CreateCompare(db, &oldIDNewTime); err != nil {
		t.Fatal(err)
	}

	// 4. 锁数发生（id 严格大于前面两条记录）
	tLock := time.Now().Add(-10 * time.Minute)
	lockRec := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-LOCK-NOW",
		OnlineVal:      12.0,
		LabVal:         10.0,
		ComparedAt:     &tLock,
		Operator:       "操作员A",
		OperatorUserID: 21,
	}
	if err := CreateCompare(db, &lockRec); err != nil {
		t.Fatal(err)
	}

	// 5. 发起解锁申请，在没有锁数后新合格复测时审批必须被拒
	ulk := MeterUnlock{
		PlantID:         1,
		MeterID:         m.ID,
		UnlockNo:        "ULK-BLOCK-1",
		RectifyNote:     "已完成清洗校准",
		Applicant:       "申请人甲",
		ApplicantUserID: 31,
	}
	if err := CreateUnlock(db, &ulk); err != nil {
		t.Fatal(err)
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "审批人丙", 33, time.Now()); err == nil {
		t.Fatal("unlock approved using pre-lock compare record")
	}

	// 6. 校验 HTTP 层防伪造：忽略客户端伪造的 comparedAt/errPct/passed/operator
	gin.SetMode(gin.TestMode)
	db.Create(&model.User{Base: model.Base{ID: 55}, Username: "op55", Name: "真实化验员"})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 55, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group(""), db)

	payload, _ := json.Marshal(map[string]any{
		"plantId":    1,
		"meterId":    m.ID,
		"compareNo":  "CMP-HTTP-FORGE",
		"onlineVal":  10.1,
		"labVal":     10.0,
		"errPct":     99.9,
		"passed":     false,
		"comparedAt": time.Now().Add(48 * time.Hour).Format(time.RFC3339),
		"operator":   "伪造操作人",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/compares", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("http compare failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var saved CompareRecord
	if err := db.Where("compare_no = ?", "CMP-HTTP-FORGE").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if !saved.Passed || saved.ErrPct != 1 || saved.Operator != "真实化验员" || saved.ComparedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("forged fields were not ignored/overwritten: %+v", saved)
	}
}

func TestDualSignActorCheckAndConcurrentUnlockRaceSafe(t *testing.T) {
	db := testDB(t)
	m := seedMeter(t, db, 1, "M-ULK-RACE", 5)

	tLock := time.Now().Add(-5 * time.Minute)
	badRec := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-RACE-BAD",
		OnlineVal:      13.0,
		LabVal:         10.0,
		ComparedAt:     &tLock,
		Operator:       "Alice",
		OperatorUserID: 101,
	}
	if err := CreateCompare(db, &badRec); err != nil {
		t.Fatal(err)
	}

	tPass := time.Now().Add(-1 * time.Minute)
	passRec := CompareRecord{
		PlantID:        1,
		MeterID:        m.ID,
		CompareNo:      "CMP-RACE-PASS",
		OnlineVal:      10.2,
		LabVal:         10.0,
		ComparedAt:     &tPass,
		Operator:       "TesterBob",
		OperatorUserID: 102,
	}
	if err := CreateCompare(db, &passRec); err != nil {
		t.Fatal(err)
	}

	ulk := MeterUnlock{
		PlantID:         1,
		MeterID:         m.ID,
		UnlockNo:        "ULK-RACE-01",
		RectifyNote:     "更换比色皿并两点标定通过",
		Applicant:       "ApplicantCarl",
		ApplicantUserID: 103,
	}
	if err := CreateUnlock(db, &ulk); err != nil {
		t.Fatal(err)
	}

	// 同申请人（同 ID 或 大小写/空格姓名兜底）必须拒绝
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Other", 103, time.Now()); err == nil {
		t.Fatal("same applicant userID approved")
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "  applicantcarl ", 200, time.Now()); err == nil {
		t.Fatal("same applicant name approved")
	}
	// 同合格复测操作人（同 ID 或 大小写/空格姓名兜底）必须拒绝
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Other", 102, time.Now()); err == nil {
		t.Fatal("same compare operator userID approved")
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, " testerbob ", 201, time.Now()); err == nil {
		t.Fatal("same compare operator name approved")
	}

	// 8 协程并发双签解锁：仅允许成功 1 次
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			approver := fmt.Sprintf("审批主管-%d", i)
			if err := ApproveUnlock(db, ulk.ID, []uint{1}, approver, uint(300+i), time.Now()); err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 approval success under race, got %d", okCount.Load())
	}
	var gotUnlock MeterUnlock
	var gotMeter OnlineMeter
	db.First(&gotUnlock, ulk.ID)
	db.First(&gotMeter, m.ID)
	if gotUnlock.Status != StatusUnlockApproved || gotUnlock.ApprovedAt == nil || gotMeter.Status != StatusMeterActive {
		t.Fatalf("unexpected final states unlock=%+v meter=%+v", gotUnlock, gotMeter)
	}
}

func TestPolishDemoDataIsIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Exec("CREATE TABLE plants (id integer primary key autoincrement)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (1),(2)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	counts1 := make([]int64, 4)
	models := []any{&OnlineMeter{}, &CalibSolution{}, &CompareRecord{}, &MeterUnlock{}}
	for i, m := range models {
		db.Model(m).Count(&counts1[i])
		if counts1[i] == 0 {
			t.Fatalf("expected demo rows for %T", m)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range models {
		var c int64
		db.Model(m).Count(&c)
		if c != counts1[i] {
			t.Fatalf("non-idempotent %T: first=%d second=%d", m, counts1[i], c)
		}
	}
}

func TestRegressionT78AuditEquipCalib(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 71}, Username: "u71", Name: "化验员甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 72}, Username: "u72", Name: "主管乙"}).Error; err != nil {
		t.Fatal(err)
	}

	var curScope *mw.Scope
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if curScope != nil {
			c.Set("sw.scope", curScope)
		}
		c.Next()
	})
	Register(r.Group(""), db)
	curScope = &mw.Scope{UserID: 72, Role: "operator", PlantIDs: []uint{1}}

	// 1. 列表空结果返回 [] 而非 null
	for _, ep := range []string{"/meters", "/solutions", "/compares", "/unlocks"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ep, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("empty list %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		var out struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if string(out.Data["list"]) != "[]" {
			t.Fatalf("empty list %s got %s, want []", ep, string(out.Data["list"]))
		}
	}

	// 2. CreateSolution 强制 ExpiryAt != nil
	solNoExp := CalibSolution{
		PlantID: 1, LotNo: "LOT-NO-EXP", SolutionName: "无有效期标液", ParamType: "浊度", StockMl: 100,
	}
	if err := CreateSolution(db, &solNoExp); err == nil {
		t.Fatal("CreateSolution accepted nil ExpiryAt")
	}

	// 3. 标液精确扣减（非归零保持在库，精准归零置耗尽）与 PUT ?plantId=abc 写后回读
	future := time.Now().Add(48 * time.Hour)
	sol := CalibSolution{
		PlantID: 1, LotNo: "LOT-EXACT-01", SolutionName: "精密标液", ParamType: "浊度", StockMl: 10.1, ExpiryAt: &future,
	}
	if err := CreateSolution(db, &sol); err != nil {
		t.Fatal(err)
	}
	// PUT 带脏查询参数 ?plantId=abc，仍必须返回 200 及扣减后实体
	wConsume := httptest.NewRecorder()
	reqConsume := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/solutions/%d/consume?plantId=abc", sol.ID), strings.NewReader(`{"useMl":3.3}`))
	reqConsume.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wConsume, reqConsume)
	if wConsume.Code != http.StatusOK {
		t.Fatalf("consume with ?plantId=abc status=%d body=%s", wConsume.Code, wConsume.Body.String())
	}
	var gotSol CalibSolution
	db.First(&gotSol, sol.ID)
	if gotSol.StockMl != 6.8 || gotSol.Status != StatusSolInStock {
		t.Fatalf("after 10.1-3.3 want stock=6.8 status=在库, got stock=%v status=%s", gotSol.StockMl, gotSol.Status)
	}
	if err := ConsumeSolution(db, sol.ID, []uint{1}, 3.4); err != nil {
		t.Fatal(err)
	}
	db.First(&gotSol, sol.ID)
	if gotSol.StockMl != 3.4 || gotSol.Status != StatusSolInStock {
		t.Fatalf("after 6.8-3.4 want stock=3.4 status=在库, got stock=%v status=%s", gotSol.StockMl, gotSol.Status)
	}
	if err := ConsumeSolution(db, sol.ID, []uint{1}, 3.4); err != nil {
		t.Fatal(err)
	}
	db.First(&gotSol, sol.ID)
	if gotSol.StockMl != 0 || gotSol.Status != StatusSolDepleted {
		t.Fatalf("after 3.4-3.4 want stock=0 status=耗尽, got stock=%v status=%s", gotSol.StockMl, gotSol.Status)
	}

	// 4. CreateCompare 二次锁数时 last_lock_at 单调不减
	m := seedMeter(t, db, 1, "M-MONO-01", 5)
	tLater := time.Now().Add(-5 * time.Minute)
	c1 := CompareRecord{
		PlantID: 1, MeterID: m.ID, CompareNo: "CMP-MONO-1",
		OnlineVal: 12, LabVal: 10, ComparedAt: &tLater, Operator: "操作员A", OperatorUserID: 81,
	}
	if err := CreateCompare(db, &c1); err != nil {
		t.Fatal(err)
	}
	tEarlier := time.Now().Add(-20 * time.Minute)
	c2 := CompareRecord{
		PlantID: 1, MeterID: m.ID, CompareNo: "CMP-MONO-2",
		OnlineVal: 13, LabVal: 10, ComparedAt: &tEarlier, Operator: "操作员A", OperatorUserID: 81,
	}
	if err := CreateCompare(db, &c2); err != nil {
		t.Fatal(err)
	}
	var gotMeter OnlineMeter
	db.First(&gotMeter, m.ID)
	if gotMeter.LastLockAt == nil || gotMeter.LastLockAt.Before(tLater.Add(-time.Second)) {
		t.Fatalf("last_lock_at regressed: got=%v want>=%v", gotMeter.LastLockAt, tLater)
	}

	// 5. approveUnlock 带 ?plantId=abc 写后回读返回 200
	tPass := time.Now().Add(-1 * time.Minute)
	cPass := CompareRecord{
		PlantID: 1, MeterID: m.ID, CompareNo: "CMP-MONO-PASS",
		OnlineVal: 10.1, LabVal: 10, ComparedAt: &tPass, Operator: "化验员甲", OperatorUserID: 71,
	}
	if err := CreateCompare(db, &cPass); err != nil {
		t.Fatal(err)
	}
	ulk := MeterUnlock{
		PlantID: 1, MeterID: m.ID, UnlockNo: "ULK-Q-01", RectifyNote: "复测合格", Applicant: "申请人丁", ApplicantUserID: 73,
	}
	if err := CreateUnlock(db, &ulk); err != nil {
		t.Fatal(err)
	}
	wApprove := httptest.NewRecorder()
	reqApprove := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/unlocks/%d/approve?plantId=abc", ulk.ID), nil)
	r.ServeHTTP(wApprove, reqApprove)
	if wApprove.Code != http.StatusOK {
		t.Fatalf("approveUnlock with ?plantId=abc status=%d body=%s", wApprove.Code, wApprove.Body.String())
	}

	// 6. 唯一键冲突返回 409
	wDup := httptest.NewRecorder()
	reqDup := httptest.NewRequest(http.MethodPost, "/meters", strings.NewReader(`{"plantId":1,"meterCode":"M-MONO-01","meterName":"重复仪","paramType":"浊度","maxErrPct":5}`))
	reqDup.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDup, reqDup)
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate meter status=%d want 409 body=%s", wDup.Code, wDup.Body.String())
	}
}
