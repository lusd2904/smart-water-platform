package budgetcap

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

var testDBSeq uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := atomic.AddUint64(&testDBSeq, 1)
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), seq)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedLine(t *testing.T, db *gorm.DB, plantID uint, year int, code string, capYuan float64) BudgetLine {
	t.Helper()
	ln := BudgetLine{
		PlantID:     plantID,
		FiscalYear:  year,
		SubjectCode: code,
		SubjectName: "预算科目-" + code,
		CapYuan:     capYuan,
	}
	if err := CreateLine(db, &ln, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return ln
}

func newTestRouter(db *gorm.DB, scopeFn func() *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := scopeFn(); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/biz/t82-budget-cap"), db)
	return r
}

func TestScopeIsolationAndEmptyScope(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "经办人甲"}).Error

	ln1 := seedLine(t, db, 1, 2026, "SUB-P1", 100000)
	ln2 := seedLine(t, db, 2, 2026, "SUB-P2", 200000)

	// 1. 非 admin 空范围：读返回空集 (200)，写返回 403
	rEmpty := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil}
	})
	w := httptest.NewRecorder()
	rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t82-budget-cap/lines", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("empty non-admin read expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data struct {
			List []BudgetLine `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("empty non-admin read expected empty list, got %d", len(listResp.Data.List))
	}

	rawLine, _ := json.Marshal(map[string]any{
		"plantId": 1, "fiscalYear": 2026, "subjectCode": "SUB-EMPTY", "subjectName": "空范围科目", "capYuan": 1000,
	})
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/biz/t82-budget-cap/lines", bytes.NewReader(rawLine))
	req.Header.Set("Content-Type", "application/json")
	rEmpty.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("empty non-admin write expected 403, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 厂站 1 用户不可查询或操作厂站 2 数据
	rP1 := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	})
	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t82-budget-cap/lines?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant query expected 403, got %d", w.Code)
	}

	// 跨厂站关联 LineID 提交支付单必须拦截
	crossSpend := BudgetSpendReq{
		PlantID: 1, LineID: ln2.ID, SpendNo: "SP-CROSS", PayeeName: "外部单位",
		AmountYuan: 100, Purpose: "跨厂越权", Applicant: "经办人甲", ApplicantUserID: 101,
	}
	if err := CreateSpend(db, &crossSpend, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross plant line spend must fail")
	}
	// 同厂站合法范围仅读出厂站 1
	w = httptest.NewRecorder()
	rP1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t82-budget-cap/lines", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 read expected 200, got %d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].ID != ln1.ID {
		t.Fatalf("plant 1 scope leaked other plants: %+v", listResp.Data.List)
	}
}

func TestConcurrentSpendApproveNoOverdraft(t *testing.T) {
	db := testDB(t)
	ln := seedLine(t, db, 1, 2026, "SUB-CONC", 1000.00)

	// 创建 10 笔各 150 元待双签支付单（总额 1500 > 封顶 1000）
	spends := make([]BudgetSpendReq, 10)
	for i := 0; i < 10; i++ {
		sp := BudgetSpendReq{
			PlantID:         1,
			LineID:          ln.ID,
			SpendNo:         fmt.Sprintf("SP-CONC-%02d", i+1),
			PayeeName:       "供应商单位",
			AmountYuan:      150.00,
			Purpose:         "并发扣减测试",
			Applicant:       "申请经办人",
			ApplicantUserID: 201,
		}
		if err := CreateSpend(db, &sp, []uint{1}, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		spends[i] = sp
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := ApproveSpend(db, spends[idx].ID, []uint{1}, fmt.Sprintf("审批人%d", idx+1), uint(301+idx), time.Now().UTC())
			if err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if okCount != 6 {
		t.Fatalf("expected exactly 6 approvals for 1000 / 150, got %d", okCount)
	}
	var gotLine BudgetLine
	if err := db.First(&gotLine, ln.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotLine.RemainingYuan < 0 || gotLine.RemainingYuan != 100.00 {
		t.Fatalf("unexpected remainingYuan=%v, want 100.00 (never negative)", gotLine.RemainingYuan)
	}

	var paidCnt, pendingCnt int64
	_ = db.Model(&BudgetSpendReq{}).Where("line_id = ? AND status = ?", ln.ID, SpendStatusPaid).Count(&paidCnt).Error
	_ = db.Model(&BudgetSpendReq{}).Where("line_id = ? AND status = ?", ln.ID, SpendStatusPending).Count(&pendingCnt).Error
	if paidCnt != 6 || pendingCnt != 4 {
		t.Fatalf("paid=%d pending=%d, want 6/4", paidCnt, pendingCnt)
	}

	// 单笔支付单 10 并发重复审批仅 1 次成功
	spOne := BudgetSpendReq{
		PlantID: 1, LineID: ln.ID, SpendNo: "SP-ONCE", PayeeName: "单笔测试",
		AmountYuan: 80.00, Purpose: "单笔并发防重", Applicant: "申请经办人", ApplicantUserID: 201,
	}
	if err := CreateSpend(db, &spOne, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	onceOK := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := ApproveSpend(db, spOne.ID, []uint{1}, fmt.Sprintf("复核员%d", idx+1), uint(401+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				onceOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if onceOK != 1 {
		t.Fatalf("same spend concurrent approve ok=%d, want 1", onceOK)
	}
	_ = db.First(&gotLine, ln.ID).Error
	if gotLine.RemainingYuan != 20.00 {
		t.Fatalf("remaining after single spend=%v, want 20.00", gotLine.RemainingYuan)
	}
}

func TestAddendumTenPercentRuleAndAtomicIncrement(t *testing.T) {
	db := testDB(t)
	ln := seedLine(t, db, 1, 2026, "SUB-ADD", 100000.00)

	// 超 10%（10000.01）缺三重一大决议号必须硬拦截
	bad := BudgetAddendum{
		PlantID: 1, LineID: ln.ID, AddNo: "ADD-NO-RES", AddYuan: 10000.01,
		MeetingResNo: "", Reason: "超红线未上会", Proposer: "部门经理甲", ProposerUserID: 501,
	}
	if err := CreateAddendum(db, &bad, []uint{1}); err == nil {
		t.Fatal("addendum > 10% without meetingResNo must be blocked")
	}

	// 恰好 10%（10000.00）允许不填决议号
	okTen := BudgetAddendum{
		PlantID: 1, LineID: ln.ID, AddNo: "ADD-EQ-10", AddYuan: 10000.00,
		MeetingResNo: "", Reason: "红线以内常规调剂", Proposer: "部门经理甲", ProposerUserID: 501,
	}
	if err := CreateAddendum(db, &okTen, []uint{1}); err != nil {
		t.Fatalf("addendum == 10%% should succeed, got %v", err)
	}

	// 超 10% 填写三重一大决议号允许提交并原子递增额度
	major := BudgetAddendum{
		PlantID: 1, LineID: ln.ID, AddNo: "ADD-MAJOR", AddYuan: 25000.00,
		MeetingResNo: "SWJT-SYD-2026-099", Reason: "党委会三重一大审议追加", Proposer: "Alice", ProposerUserID: 501,
	}
	if err := CreateAddendum(db, &major, []uint{1}); err != nil {
		t.Fatalf("major addendum with meetingResNo should succeed, got %v", err)
	}

	// 异人双签校验：审批人 ID=0、同 ID、同名大小写均被阻断
	if err := ApproveAddendum(db, major.ID, []uint{1}, "Bob", 0, time.Now().UTC()); err == nil {
		t.Fatal("approver userId=0 must fail")
	}
	if err := ApproveAddendum(db, major.ID, []uint{1}, "Bob", 501, time.Now().UTC()); err == nil {
		t.Fatal("same userId approval must fail")
	}
	if err := ApproveAddendum(db, major.ID, []uint{1}, "  aLiCe ", 502, time.Now().UTC()); err == nil {
		t.Fatal("case-insensitive same name approval must fail")
	}
	if err := ApproveAddendum(db, major.ID, []uint{1}, "Bob", 502, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	var gotLine BudgetLine
	_ = db.First(&gotLine, ln.ID).Error
	if gotLine.CapYuan != 125000.00 || gotLine.RemainingYuan != 125000.00 {
		t.Fatalf("after addendum cap=%v rem=%v, want 125000/125000", gotLine.CapYuan, gotLine.RemainingYuan)
	}
}

func TestCloseLockGatesAndPostLockFreeze(t *testing.T) {
	db := testDB(t)
	ln := seedLine(t, db, 1, 2026, "SUB-LOCK", 200000.00)

	// 重复同厂站同年度同科目编码返回 409
	dupLine := BudgetLine{PlantID: 1, FiscalYear: 2026, SubjectCode: "SUB-LOCK", SubjectName: "重复科目", CapYuan: 1000}
	if err := CreateLine(db, &dupLine, []uint{1}); err == nil {
		t.Fatal("duplicate line must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusConflict {
			t.Fatalf("duplicate line expected 409, got %v", err)
		}
	}

	// 提交一笔待双签支付单 + 一笔待三重一大追加单
	sp := BudgetSpendReq{
		PlantID: 1, LineID: ln.ID, SpendNo: "SP-LK-1", PayeeName: "施工单位",
		AmountYuan: 50000.00, Purpose: "工程进度款", Applicant: "经办人A", ApplicantUserID: 601,
	}
	if err := CreateSpend(db, &sp, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	ad := BudgetAddendum{
		PlantID: 1, LineID: ln.ID, AddNo: "AD-LK-1", AddYuan: 10000.00,
		Reason: "小额调剂", Proposer: "提请人A", ProposerUserID: 601,
	}
	if err := CreateAddendum(db, &ad, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 创建年度封账单，重复创建同厂站同年度返回 409
	lk := BudgetCloseLock{PlantID: 1, FiscalYear: 2026, LockNo: "LOCK-2026-01", Creator: "封账发起人", CreatorUserID: 701}
	if err := CreateLock(db, &lk, []uint{1}); err != nil {
		t.Fatal(err)
	}
	lkDup := BudgetCloseLock{PlantID: 1, FiscalYear: 2026, LockNo: "LOCK-2026-02", Creator: "封账发起人", CreatorUserID: 701}
	if err := CreateLock(db, &lkDup, []uint{1}); err == nil {
		t.Fatal("duplicate plant+year lock must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusConflict {
			t.Fatalf("duplicate lock expected 409, got %v", err)
		}
	}

	// 存在待审支付单时禁止封账
	if err := ApproveLock(db, lk.ID, []uint{1}, "总会计师", 702, time.Now().UTC()); err == nil {
		t.Fatal("lock must be blocked when pending spend exists")
	}
	// 审批支付单后，仍存在待审追加单，继续禁止封账
	if err := ApproveSpend(db, sp.ID, []uint{1}, "财务审批人B", 602, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := ApproveLock(db, lk.ID, []uint{1}, "总会计师", 702, time.Now().UTC()); err == nil {
		t.Fatal("lock must be blocked when pending addendum exists")
	}
	// 审批追加单后，同人封账仍被阻断
	if err := ApproveAddendum(db, ad.ID, []uint{1}, "财务审批人B", 602, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := ApproveLock(db, lk.ID, []uint{1}, "封账发起人", 702, time.Now().UTC()); err == nil {
		t.Fatal("same name lock approval must fail")
	}
	if err := ApproveLock(db, lk.ID, []uint{1}, "总会计师", 701, time.Now().UTC()); err == nil {
		t.Fatal("same userId lock approval must fail")
	}

	// 异人双签正式封账
	if err := ApproveLock(db, lk.ID, []uint{1}, "总会计师", 702, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotLock BudgetCloseLock
	_ = db.First(&gotLock, lk.ID).Error
	wantExec := httputil.Pct(50000.00, 210000.00)
	if gotLock.Status != LockStatusLocked || gotLock.TotalCapYuan != 210000.00 || gotLock.TotalSpentYuan != 50000.00 || gotLock.ExecRatePct != wantExec {
		t.Fatalf("unexpected lock summary: %+v", gotLock)
	}
	var gotLine BudgetLine
	_ = db.First(&gotLine, ln.ID).Error
	if gotLine.Status != LineStatusLocked {
		t.Fatalf("line should be locked after annual lock, got %s", gotLine.Status)
	}

	// 年度封账后禁止新增同年度预算科目与发起支付
	newLine := BudgetLine{PlantID: 1, FiscalYear: 2026, SubjectCode: "SUB-AFTER-LOCK", SubjectName: "封账后新增", CapYuan: 5000}
	if err := CreateLine(db, &newLine, []uint{1}); err == nil {
		t.Fatal("creating line in locked fiscal year must fail")
	}
	newSpend := BudgetSpendReq{
		PlantID: 1, LineID: ln.ID, SpendNo: "SP-AFTER-LOCK", PayeeName: "测试单位",
		AmountYuan: 100, Purpose: "封账后支付", Applicant: "经办人A", ApplicantUserID: 601,
	}
	if err := CreateSpend(db, &newSpend, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("creating spend after lock must fail")
	}

	// 空年度创建封账单验证防除零
	zeroLk := BudgetCloseLock{PlantID: 1, FiscalYear: 2023, LockNo: "LOCK-2023-ZERO", Creator: "封账发起人", CreatorUserID: 701}
	if err := CreateLock(db, &zeroLk, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if zeroLk.ExecRatePct != 0 {
		t.Fatalf("zero cap execRatePct=%v, want 0", zeroLk.ExecRatePct)
	}
}

func TestFutureRequestedAtAndHTTPDTOAntiForge(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "第一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 801}, Username: "budgeter", Name: "预算员小红"}).Error

	ln := seedLine(t, db, 1, 2026, "SUB-DTO", 50000)

	// Engine 层直接拒绝未来时间 (> now + 1m)
	future := time.Now().UTC().Add(3 * time.Minute)
	badSpend := BudgetSpendReq{
		PlantID: 1, LineID: ln.ID, SpendNo: "SP-FUT", PayeeName: "未来收款方",
		AmountYuan: 100, Purpose: "未来时间拦截", RequestedAt: &future,
		Applicant: "预算员小红", ApplicantUserID: 801,
	}
	if err := CreateSpend(db, &badSpend, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("future requestedAt should be rejected by engine")
	}

	r := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 801, Role: "operator", PlantIDs: []uint{1}}
	})

	// 1. POST /lines 伪造 id / remainingYuan / status
	lineBody, _ := json.Marshal(map[string]any{
		"id":            8888,
		"plantId":       1,
		"fiscalYear":    2026,
		"subjectCode":   "SUB-FORGE",
		"subjectName":   "防伪造测试科目",
		"capYuan":       12000,
		"remainingYuan": 999999,
		"status":        LineStatusLocked,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/biz/t82-budget-cap/lines", bytes.NewReader(lineBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create line HTTP status=%d body=%s", w.Code, w.Body.String())
	}
	var gotLine BudgetLine
	if err := db.Where("subject_code = ?", "SUB-FORGE").First(&gotLine).Error; err != nil {
		t.Fatal(err)
	}
	if gotLine.ID == 8888 || gotLine.RemainingYuan != 12000 || gotLine.Status != LineStatusActive {
		t.Fatalf("forged line fields leaked: %+v", gotLine)
	}

	// 2. POST /spends 伪造 id / status / requestedAt / applicant / approver
	spendBody, _ := json.Marshal(map[string]any{
		"id":              7777,
		"plantId":         1,
		"lineId":          gotLine.ID,
		"spendNo":         "SP-HTTP-FORGE",
		"payeeName":       "正常收款方",
		"amountYuan":      500,
		"purpose":         "防伪造校验",
		"requestedAt":     time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
		"applicant":       "伪造申请人",
		"applicantUserId": 99999,
		"approver":        "伪造审批人",
		"approverUserId":  99998,
		"status":          SpendStatusPaid,
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/biz/t82-budget-cap/spends", bytes.NewReader(spendBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create spend HTTP status=%d body=%s", w.Code, w.Body.String())
	}
	var gotSpend BudgetSpendReq
	if err := db.Where("spend_no = ?", "SP-HTTP-FORGE").First(&gotSpend).Error; err != nil {
		t.Fatal(err)
	}
	if gotSpend.ID == 7777 || gotSpend.Status != SpendStatusPending || gotSpend.Applicant != "预算员小红" ||
		gotSpend.ApplicantUserID != 801 || gotSpend.Approver != "" || gotSpend.ApproverUserID != 0 {
		t.Fatalf("forged spend fields leaked: %+v", gotSpend)
	}
	if gotSpend.RequestedAt == nil || gotSpend.RequestedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("requestedAt was not overridden by server UTC time: %v", gotSpend.RequestedAt)
	}
}

func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		m any
		n int64
	}{
		{&BudgetLine{}, 8},
		{&BudgetSpendReq{}, 4},
		{&BudgetAddendum{}, 2},
		{&BudgetCloseLock{}, 4},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 删除首厂并新增厂站 3 后重跑 PolishDemoData，应幂等成功不撞 1062
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 3, Name: "北区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after deleting first plant failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData after deleting first plant failed: %v", err)
	}
}

func TestAuditRegressionsP0P1P2(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 901}, Username: "u901", Name: "发起人甲"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 902}, Username: "u902", Name: "审批人乙"}).Error
	now := time.Now().UTC()

	// 1. 空 PlantIDs 传坏 JSON / 非法 ID 必须优先返回 403（全部 7 个写入口）
	rEmpty := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 901, Role: "operator", PlantIDs: []uint{}}
	})
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/biz/t82-budget-cap/lines", `{bad-json`},
		{http.MethodPost, "/biz/t82-budget-cap/spends", `{bad-json`},
		{http.MethodPut, "/biz/t82-budget-cap/spends/abc/approve", `{}`},
		{http.MethodPost, "/biz/t82-budget-cap/addenda", `{bad-json`},
		{http.MethodPut, "/biz/t82-budget-cap/addenda/abc/approve", `{}`},
		{http.MethodPost, "/biz/t82-budget-cap/locks", `{bad-json`},
		{http.MethodPut, "/biz/t82-budget-cap/locks/abc/lock", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope priority %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. validateDualSign 双侧 uid == 0 fail-closed
	if err := validateDualSign(0, 10, "A", "B"); err == nil {
		t.Fatal("approverID==0 must fail-closed")
	}
	if err := validateDualSign(10, 0, "A", "B"); err == nil {
		t.Fatal("actorID==0 must fail-closed")
	}

	// 3. 0.001 舍入归零拦截与超大金额拦截
	if err := CreateLine(db, &BudgetLine{
		PlantID: 1, FiscalYear: 2026, SubjectCode: "SUB-ZERO", SubjectName: "零额度科目", CapYuan: 0.001,
	}, []uint{1}); err == nil {
		t.Fatal("CapYuan=0.001 rounding to 0 must be rejected")
	}
	if err := CreateLine(db, &BudgetLine{
		PlantID: 1, FiscalYear: 2026, SubjectCode: "SUB-OVER", SubjectName: "超大额科目", CapYuan: 1e308,
	}, []uint{1}); err == nil {
		t.Fatal("CapYuan=1e308 must be rejected")
	}

	ln := seedLine(t, db, 1, 2026, "SUB-QRY-OK", 50000)
	if err := CreateSpend(db, &BudgetSpendReq{
		PlantID: 1, LineID: ln.ID, SpendNo: "SP-ZERO", PayeeName: "供应商", AmountYuan: 0.001,
		Applicant: "发起人甲", ApplicantUserID: 901,
	}, []uint{1}, now); err == nil {
		t.Fatal("AmountYuan=0.001 rounding to 0 must be rejected")
	}
	if err := CreateAddendum(db, &BudgetAddendum{
		PlantID: 1, LineID: ln.ID, AddNo: "AD-ZERO", AddYuan: 0.001, Reason: "微小追加",
		Proposer: "发起人甲", ProposerUserID: 901,
	}, []uint{1}); err == nil {
		t.Fatal("AddYuan=0.001 rounding to 0 must be rejected")
	}

	// 4. PUT approveSpend / approveAddendum / approveLock 携带 ?plantId=abc 仍返回 200（无写后 scopedQuery 陷阱）
	sp := BudgetSpendReq{
		PlantID: 1, LineID: ln.ID, SpendNo: "SP-QRY-1", PayeeName: "合规供应商", AmountYuan: 1000,
		Purpose: "正常采购", Applicant: "发起人甲", ApplicantUserID: 901,
	}
	if err := CreateSpend(db, &sp, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	ad := BudgetAddendum{
		PlantID: 1, LineID: ln.ID, AddNo: "AD-QRY-1", AddYuan: 2000, Reason: "常规追加",
		Proposer: "发起人甲", ProposerUserID: 901,
	}
	if err := CreateAddendum(db, &ad, []uint{1}); err != nil {
		t.Fatal(err)
	}
	lk := BudgetCloseLock{
		PlantID: 1, FiscalYear: 2026, LockNo: "LK-QRY-1", Creator: "发起人甲", CreatorUserID: 901,
	}
	if err := CreateLock(db, &lk, []uint{1}); err != nil {
		t.Fatal(err)
	}

	rP1 := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 902, Role: "operator", PlantIDs: []uint{1}}
	})
	for _, url := range []string{
		fmt.Sprintf("/biz/t82-budget-cap/spends/%d/approve?plantId=abc&lineId=bad", sp.ID),
		fmt.Sprintf("/biz/t82-budget-cap/addenda/%d/approve?plantId=abc&lineId=bad", ad.ID),
		fmt.Sprintf("/biz/t82-budget-cap/locks/%d/lock?plantId=abc&fiscalYear=bad", lk.ID),
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, url, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rP1.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("PUT %s expected 200, got %d: %s", url, w.Code, w.Body.String())
		}
	}

	// 5. 中文满字长放行（64 汉字编码、128 汉字名称）与超长 400 拦截
	if err := CreateLine(db, &BudgetLine{
		PlantID: 1, FiscalYear: 2027, SubjectCode: strings.Repeat("科", 64), SubjectName: strings.Repeat("目", 128),
		CapYuan: 10000,
	}, []uint{1}); err != nil {
		t.Fatalf("max rune Chinese BudgetLine should pass, got: %v", err)
	}
	if err := CreateLine(db, &BudgetLine{
		PlantID: 1, FiscalYear: 2027, SubjectCode: strings.Repeat("科", 65), SubjectName: "超长科目编码",
		CapYuan: 10000,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune SubjectCode must be rejected")
	}
	if err := CreateLine(db, &BudgetLine{
		PlantID: 1, FiscalYear: 2027, SubjectCode: "SUB-LONG-NAME", SubjectName: strings.Repeat("目", 129),
		CapYuan: 10000,
	}, []uint{1}); err == nil {
		t.Fatal("129-rune SubjectName must be rejected")
	}
}
