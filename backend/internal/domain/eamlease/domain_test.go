package eamlease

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

var testDBSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := fmt.Sprintf("%s_%d", strings.ReplaceAll(t.Name(), "/", "_"), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open("file:eamlease_"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, e := db.DB(); e == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedGear(t *testing.T, db *gorm.DB, plantID uint, code, cat string, due time.Time) SharedGear {
	t.Helper()
	g := SharedGear{
		PlantID:      plantID,
		GearCode:     code,
		GearName:     "专用装备-" + code,
		Category:     cat,
		InspectDueAt: &due,
	}
	if err := CreateGear(db, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestPlantScopeEmptyListAndWriteForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "厂站运维甲"})

	future := time.Now().UTC().Add(30 * 24 * time.Hour)
	g1 := seedGear(t, db, 1, "GR-P1", "大流量泵车", future)
	_ = seedGear(t, db, 2, "GR-P2", "气测仪", future)

	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope should deny")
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

	// 1. 非 admin 空范围：查询返回 200 空集，写入一律返回 403
	for _, emptyScope := range []*mw.Scope{
		{UserID: 11, Role: "operator", PlantIDs: []uint{}},
		{UserID: 11, Role: "operator", PlantIDs: nil},
	} {
		currentScope = emptyScope
		for _, path := range []string{"/gears", "/loans", "/returns", "/claims"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("empty scope GET %s status=%d body=%s", path, w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), `"list":[]`) {
				t.Fatalf("empty scope GET %s expected empty list, body=%s", path, w.Body.String())
			}
		}

		// 带越权 plantId 查询参数也必须 403
		wQ := httptest.NewRecorder()
		r.ServeHTTP(wQ, httptest.NewRequest(http.MethodGet, "/gears?plantId=1", nil))
		if wQ.Code != http.StatusForbidden {
			t.Fatalf("empty scope GET with plantId status=%d want=403", wQ.Code)
		}

		// 所有写入接口一律 403
		writeReqs := []struct {
			method string
			url    string
			body   string
		}{
			{http.MethodPost, "/gears", fmt.Sprintf(`{"plantId":1,"gearCode":"GR-E","gearName":"测试","category":"气测仪","inspectDueAt":%q}`, future.Format(time.RFC3339))},
			{http.MethodPost, "/loans", fmt.Sprintf(`{"plantId":1,"gearId":%d,"loanNo":"LN-E","borrowerPlantId":2,"purpose":"应急","dueReturnAt":%q}`, g1.ID, future.Format(time.RFC3339))},
			{http.MethodPut, "/loans/1/approve", `{}`},
			{http.MethodPost, "/returns", `{"plantId":1,"loanId":1,"checkNo":"RT-E","intact":true}`},
			{http.MethodPut, "/returns/1/verify", `{}`},
			{http.MethodPost, "/claims", `{"plantId":1,"returnCheckId":1,"claimNo":"CL-E","repairYuan":100,"liableUnit":"二厂"}`},
			{http.MethodPut, "/claims/1/approve", `{}`},
		}
		for _, wr := range writeReqs {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(wr.method, wr.url, strings.NewReader(wr.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("empty scope %s %s status=%d want=403 body=%s", wr.method, wr.url, w.Code, w.Body.String())
			}
		}
	}

	// 2. 缺失 scope 返回 403
	currentScope = nil
	wNoScope := httptest.NewRecorder()
	r.ServeHTTP(wNoScope, httptest.NewRequest(http.MethodGet, "/gears", nil))
	if wNoScope.Code != http.StatusForbidden {
		t.Fatalf("missing scope status=%d want=403", wNoScope.Code)
	}

	// 3. 厂站 1 用户仅可见厂站 1 数据，跨厂读写全部 403
	currentScope = &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/gears", nil))
	if wList.Code != http.StatusOK || !strings.Contains(wList.Body.String(), "GR-P1") || strings.Contains(wList.Body.String(), "GR-P2") {
		t.Fatalf("plant scope isolation failed: code=%d body=%s", wList.Code, wList.Body.String())
	}

	wCrossQ := httptest.NewRecorder()
	r.ServeHTTP(wCrossQ, httptest.NewRequest(http.MethodGet, "/gears?plantId=2", nil))
	if wCrossQ.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query status=%d want=403", wCrossQ.Code)
	}

	wCrossW := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/gears", strings.NewReader(
		fmt.Sprintf(`{"plantId":2,"gearCode":"GR-CROSS","gearName":"越权","category":"气测仪","inspectDueAt":%q}`, future.Format(time.RFC3339)),
	))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wCrossW, req)
	if wCrossW.Code != http.StatusForbidden {
		t.Fatalf("cross-plant create status=%d want=403", wCrossW.Code)
	}

	// 4. 引擎层跨厂关联装备拦截
	dueRet := time.Now().UTC().Add(24 * time.Hour)
	err := CreateLoan(db, &GearLoanOrder{
		PlantID:         2,
		GearID:          g1.ID,
		LoanNo:          "LN-CROSS",
		BorrowerPlantID: 1,
		Purpose:         "跨厂篡改归属测试",
		DueReturnAt:     &dueRet,
		Borrower:        "张工",
		BorrowerUserID:  11,
	})
	if err == nil {
		t.Fatal("cross-plant gear loan should fail")
	}
}

func TestInspectDueExpiredAutoLockPersistsWithoutRollback(t *testing.T) {
	db := testDB(t)

	// 1. 入库时 InspectDueAt 不能为空
	if err := CreateGear(db, &SharedGear{
		PlantID:  1,
		GearCode: "GR-NODUE",
		GearName: "无检定效期装备",
		Category: "气测仪",
	}); err == nil {
		t.Fatal("nil InspectDueAt should be rejected")
	}

	// 2. 入库即已超期：自动置为检定超期锁借
	past := time.Now().UTC().Add(-2 * time.Hour)
	expiredAtCreate := seedGear(t, db, 1, "GR-INIT-EXP", "漏点相关仪", past)
	if expiredAtCreate.Status != GearStatusInspectLocked {
		t.Fatalf("expected %s, got %s", GearStatusInspectLocked, expiredAtCreate.Status)
	}

	// 3. 在库可借装备检定超期后发起出借申请：落库检定超期锁借不回滚，且返回业务错误
	gCreateLock := SharedGear{
		PlantID:      1,
		GearCode:     "GR-LOAN-EXP",
		GearName:     "超期未更新泵车",
		Category:     "大流量泵车",
		InspectDueAt: &past,
		Status:       GearStatusAvailable,
	}
	if err := db.Create(&gCreateLock).Error; err != nil {
		t.Fatal(err)
	}
	dueRet := time.Now().UTC().Add(24 * time.Hour)
	loan1 := GearLoanOrder{
		PlantID:         1,
		GearID:          gCreateLock.ID,
		LoanNo:          "LN-EXP-01",
		BorrowerPlantID: 2,
		Purpose:         "应急排水",
		DueReturnAt:     &dueRet,
		Borrower:        "申请人甲",
		BorrowerUserID:  21,
	}
	if err := CreateLoan(db, &loan1); err == nil {
		t.Fatal("expired gear loan creation should return error")
	}
	var gotGear SharedGear
	if err := db.First(&gotGear, gCreateLock.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotGear.Status != GearStatusInspectLocked {
		t.Fatalf("expected persisted %s without rollback, got %s", GearStatusInspectLocked, gotGear.Status)
	}
	var loanCount int64
	db.Model(&GearLoanOrder{}).Where("loan_no = ?", "LN-EXP-01").Count(&loanCount)
	if loanCount != 0 {
		t.Fatalf("loan order should not be created for expired gear, got count=%d", loanCount)
	}

	// 4. 借用单已提交后装备检定超期，审批出库时同样落库检定超期锁借且不回滚
	validFuture := time.Now().UTC().Add(48 * time.Hour)
	gApproveLock := seedGear(t, db, 1, "GR-APPR-EXP", "吊装工器具", validFuture)
	loan2 := GearLoanOrder{
		PlantID:         1,
		GearID:          gApproveLock.ID,
		LoanNo:          "LN-EXP-02",
		BorrowerPlantID: 2,
		Purpose:         "泵组吊装",
		DueReturnAt:     &dueRet,
		Borrower:        "申请人乙",
		BorrowerUserID:  22,
	}
	if err := CreateLoan(db, &loan2); err != nil {
		t.Fatal(err)
	}
	// 模拟时间推进导致检定到期
	if err := db.Model(&SharedGear{}).Where("id = ?", gApproveLock.ID).Update("inspect_due_at", past).Error; err != nil {
		t.Fatal(err)
	}
	if err := ApproveLoan(db, loan2.ID, []uint{1}, "审批人丙", 23, time.Now().UTC()); err == nil {
		t.Fatal("approve on expired gear should fail")
	}
	var gotGear2 SharedGear
	var gotLoan2 GearLoanOrder
	db.First(&gotGear2, gApproveLock.ID)
	db.First(&gotLoan2, loan2.ID)
	if gotGear2.Status != GearStatusInspectLocked {
		t.Fatalf("approve should persist %s without rollback, got %s", GearStatusInspectLocked, gotGear2.Status)
	}
	if gotLoan2.Status != LoanStatusPending {
		t.Fatalf("loan should stay pending when gear locked, got %s", gotLoan2.Status)
	}
}

func TestConcurrentApprove10LoansSameGearOnlyOneSucceeds(t *testing.T) {
	db := testDB(t)
	future := time.Now().UTC().Add(30 * 24 * time.Hour)
	gear := seedGear(t, db, 1, "GR-RACE-01", "大流量泵车", future)

	dueRet := time.Now().UTC().Add(48 * time.Hour)
	loanIDs := make([]uint, 0, 10)
	for i := 0; i < 10; i++ {
		loan := GearLoanOrder{
			PlantID:         1,
			GearID:          gear.ID,
			LoanNo:          fmt.Sprintf("LN-RACE-%02d", i+1),
			BorrowerPlantID: uint(2 + i%3),
			Purpose:         fmt.Sprintf("并发抢险调拨 #%d", i+1),
			DueReturnAt:     &dueRet,
			Borrower:        fmt.Sprintf("申请人-%d", i+1),
			BorrowerUserID:  uint(100 + i),
		}
		if err := CreateLoan(db, &loan); err != nil {
			t.Fatalf("create loan %d failed: %v", i, err)
		}
		loanIDs = append(loanIDs, loan.ID)
	}

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i, lid := range loanIDs {
		wg.Add(1)
		go func(idx int, id uint) {
			defer wg.Done()
			if err := ApproveLoan(db, id, []uint{1}, fmt.Sprintf("审批主管-%d", idx+1), uint(200+idx), time.Now().UTC()); err == nil {
				okCount.Add(1)
			}
		}(i, lid)
	}
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 loan approved for same gear, got %d", okCount.Load())
	}

	var gotGear SharedGear
	db.First(&gotGear, gear.ID)
	if gotGear.Status != GearStatusLoaned {
		t.Fatalf("expected gear status %s, got %s", GearStatusLoaned, gotGear.Status)
	}

	var activeCnt, pendingCnt int64
	db.Model(&GearLoanOrder{}).Where("gear_id = ? AND status = ?", gear.ID, LoanStatusActive).Count(&activeCnt)
	db.Model(&GearLoanOrder{}).Where("gear_id = ? AND status = ?", gear.ID, LoanStatusPending).Count(&pendingCnt)
	if activeCnt != 1 || pendingCnt != 9 {
		t.Fatalf("expected 1 active & 9 pending loans, got active=%d pending=%d", activeCnt, pendingCnt)
	}
}

func TestReturnDamageRepairDisableIntactRestoreAndClaims(t *testing.T) {
	db := testDB(t)
	future := time.Now().UTC().Add(30 * 24 * time.Hour)
	dueRet := time.Now().UTC().Add(24 * time.Hour)

	// 场景 A：损坏归还 -> 装备置待修停用 -> 提交损坏定责 -> 异人双签核销
	gearA := seedGear(t, db, 1, "GR-DMG-01", "吊装工器具", future)
	loanA := GearLoanOrder{
		PlantID:         1,
		GearID:          gearA.ID,
		LoanNo:          "LN-DMG-01",
		BorrowerPlantID: 2,
		Purpose:         "减速箱吊装",
		DueReturnAt:     &dueRet,
		Borrower:        "BorrowerA",
		BorrowerUserID:  301,
	}
	if err := CreateLoan(db, &loanA); err != nil {
		t.Fatal(err)
	}
	if err := ApproveLoan(db, loanA.ID, []uint{1}, "ApproverA", 302, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// !Intact 且缺少 DamageNote 必须拦截
	if err := CreateReturn(db, &GearReturnCheck{
		PlantID:         1,
		LoanID:          loanA.ID,
		CheckNo:         "RT-DMG-BAD",
		Intact:          false,
		DamageNote:      "   ",
		Inspector:       "InspectorA",
		InspectorUserID: 303,
	}); err == nil {
		t.Fatal("damaged return without damageNote should fail")
	}

	retA := GearReturnCheck{
		PlantID:         1,
		LoanID:          loanA.ID,
		CheckNo:         "RT-DMG-01",
		Intact:          false,
		DamageNote:      "吊钩防脱舌片断裂变形",
		Inspector:       "InspectorA",
		InspectorUserID: 303,
	}
	if err := CreateReturn(db, &retA); err != nil {
		t.Fatal(err)
	}
	// 未办结前禁止提交定责单
	if err := CreateClaim(db, &GearDamageClaim{
		PlantID:        1,
		ReturnCheckID:  retA.ID,
		ClaimNo:        "CL-PREMATURE",
		RepairYuan:     800,
		LiableUnit:     "二厂运维队",
		Proposer:       "ProposerA",
		ProposerUserID: 305,
	}); err == nil {
		t.Fatal("claim on unverified return should fail")
	}

	if err := VerifyReturn(db, retA.ID, []uint{1}, "ReviewerA", 304, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotGearA SharedGear
	var gotLoanA GearLoanOrder
	db.First(&gotGearA, gearA.ID)
	db.First(&gotLoanA, loanA.ID)
	if gotGearA.Status != GearStatusRepairDisabled || gotLoanA.Status != LoanStatusReturned || gotLoanA.ReturnedAt == nil {
		t.Fatalf("unexpected damaged return final state: gear=%+v loan=%+v", gotGearA, gotLoanA)
	}

	// RepairYuan <= 0 拦截
	if err := CreateClaim(db, &GearDamageClaim{
		PlantID:        1,
		ReturnCheckID:  retA.ID,
		ClaimNo:        "CL-ZERO",
		RepairYuan:     0,
		LiableUnit:     "二厂运维队",
		Proposer:       "ProposerA",
		ProposerUserID: 305,
	}); err == nil {
		t.Fatal("repairYuan <= 0 should fail")
	}

	claimA := GearDamageClaim{
		PlantID:        1,
		ReturnCheckID:  retA.ID,
		ClaimNo:        "CL-DMG-01",
		RepairYuan:     1280.5,
		LiableUnit:     "二厂运维队",
		Proposer:       "ProposerA",
		ProposerUserID: 305,
	}
	if err := CreateClaim(db, &claimA); err != nil {
		t.Fatal(err)
	}
	if err := ApproveClaim(db, claimA.ID, []uint{1}, "ClaimApproverA", 306, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotClaimA GearDamageClaim
	db.First(&gotClaimA, claimA.ID)
	if gotClaimA.Status != ClaimStatusApproved || gotClaimA.ApprovedAt == nil {
		t.Fatalf("expected approved claim, got %+v", gotClaimA)
	}

	// 场景 B：完好归还（未超期）-> 装备恢复在库可借，且禁止发起损坏定责
	gearB := seedGear(t, db, 1, "GR-OK-01", "气测仪", future)
	loanB := GearLoanOrder{
		PlantID:         1,
		GearID:          gearB.ID,
		LoanNo:          "LN-OK-01",
		BorrowerPlantID: 2,
		Purpose:         "泵井入井检测",
		DueReturnAt:     &dueRet,
		Borrower:        "BorrowerB",
		BorrowerUserID:  311,
	}
	if err := CreateLoan(db, &loanB); err != nil {
		t.Fatal(err)
	}
	if err := ApproveLoan(db, loanB.ID, []uint{1}, "ApproverB", 312, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	retB := GearReturnCheck{
		PlantID:         1,
		LoanID:          loanB.ID,
		CheckNo:         "RT-OK-01",
		Intact:          true,
		Inspector:       "InspectorB",
		InspectorUserID: 313,
	}
	if err := CreateReturn(db, &retB); err != nil {
		t.Fatal(err)
	}
	if err := VerifyReturn(db, retB.ID, []uint{1}, "ReviewerB", 314, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotGearB SharedGear
	db.First(&gotGearB, gearB.ID)
	if gotGearB.Status != GearStatusAvailable {
		t.Fatalf("expected intact gear restored to %s, got %s", GearStatusAvailable, gotGearB.Status)
	}
	if err := CreateClaim(db, &GearDamageClaim{
		PlantID:        1,
		ReturnCheckID:  retB.ID,
		ClaimNo:        "CL-INTACT-NO",
		RepairYuan:     200,
		LiableUnit:     "二厂运维队",
		Proposer:       "ProposerB",
		ProposerUserID: 315,
	}); err == nil {
		t.Fatal("claim on intact return should fail")
	}

	// 场景 C：完好归还但期间检定已超期 -> 自动置检定超期锁借
	gearC := seedGear(t, db, 1, "GR-OK-EXP", "漏点相关仪", future)
	loanC := GearLoanOrder{
		PlantID:         1,
		GearID:          gearC.ID,
		LoanNo:          "LN-OK-EXP",
		BorrowerPlantID: 2,
		Purpose:         "管网漏点定位",
		DueReturnAt:     &dueRet,
		Borrower:        "BorrowerC",
		BorrowerUserID:  321,
	}
	if err := CreateLoan(db, &loanC); err != nil {
		t.Fatal(err)
	}
	if err := ApproveLoan(db, loanC.ID, []uint{1}, "ApproverC", 322, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-1 * time.Hour)
	if err := db.Model(&SharedGear{}).Where("id = ?", gearC.ID).Update("inspect_due_at", past).Error; err != nil {
		t.Fatal(err)
	}
	retC := GearReturnCheck{
		PlantID:         1,
		LoanID:          loanC.ID,
		CheckNo:         "RT-OK-EXP",
		Intact:          true,
		Inspector:       "InspectorC",
		InspectorUserID: 323,
	}
	if err := CreateReturn(db, &retC); err != nil {
		t.Fatal(err)
	}
	if err := VerifyReturn(db, retC.ID, []uint{1}, "ReviewerC", 324, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotGearC SharedGear
	db.First(&gotGearC, gearC.ID)
	if gotGearC.Status != GearStatusInspectLocked {
		t.Fatalf("expected intact but expired gear set to %s, got %s", GearStatusInspectLocked, gotGearC.Status)
	}
}

func TestDualSignBlocksSameIDAndCaseInsensitiveName(t *testing.T) {
	db := testDB(t)
	future := time.Now().UTC().Add(30 * 24 * time.Hour)
	dueRet := time.Now().UTC().Add(24 * time.Hour)
	gear := seedGear(t, db, 1, "GR-DUAL-01", "气测仪", future)

	loan := GearLoanOrder{
		PlantID:         1,
		GearID:          gear.ID,
		LoanNo:          "LN-DUAL-01",
		BorrowerPlantID: 2,
		Purpose:         "双签防自批测试",
		DueReturnAt:     &dueRet,
		Borrower:        "AliceZhang",
		BorrowerUserID:  401,
	}
	if err := CreateLoan(db, &loan); err != nil {
		t.Fatal(err)
	}
	// 审批人 ID 为 0、同 ID、同名大小写/前后空格均必须拦截
	if err := ApproveLoan(db, loan.ID, []uint{1}, "Other", 0, time.Now().UTC()); err == nil {
		t.Fatal("zero approver userID should fail")
	}
	if err := ApproveLoan(db, loan.ID, []uint{1}, "Other", 401, time.Now().UTC()); err == nil {
		t.Fatal("same borrower userID should fail")
	}
	if err := ApproveLoan(db, loan.ID, []uint{1}, "  alicezhang ", 499, time.Now().UTC()); err == nil {
		t.Fatal("same borrower name (case/space) should fail")
	}
	if err := ApproveLoan(db, loan.ID, []uint{1}, "BobLi", 402, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	ret := GearReturnCheck{
		PlantID:         1,
		LoanID:          loan.ID,
		CheckNo:         "RT-DUAL-01",
		Intact:          false,
		DamageNote:      "传感器进水故障",
		Inspector:       "InspectorCarl",
		InspectorUserID: 403,
	}
	if err := CreateReturn(db, &ret); err != nil {
		t.Fatal(err)
	}
	if err := VerifyReturn(db, ret.ID, []uint{1}, "Other", 0, time.Now().UTC()); err == nil {
		t.Fatal("zero reviewer userID should fail")
	}
	if err := VerifyReturn(db, ret.ID, []uint{1}, "Other", 403, time.Now().UTC()); err == nil {
		t.Fatal("same inspector userID should fail")
	}
	if err := VerifyReturn(db, ret.ID, []uint{1}, "  INSPECTORCARL ", 498, time.Now().UTC()); err == nil {
		t.Fatal("same inspector name (case/space) should fail")
	}
	if err := VerifyReturn(db, ret.ID, []uint{1}, "ReviewerDave", 404, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	claim := GearDamageClaim{
		PlantID:        1,
		ReturnCheckID:  ret.ID,
		ClaimNo:        "CL-DUAL-01",
		RepairYuan:     650,
		LiableUnit:     "城西抢修班",
		Proposer:       "ProposerEva",
		ProposerUserID: 405,
	}
	if err := CreateClaim(db, &claim); err != nil {
		t.Fatal(err)
	}
	if err := ApproveClaim(db, claim.ID, []uint{1}, "Other", 0, time.Now().UTC()); err == nil {
		t.Fatal("zero claim approver userID should fail")
	}
	if err := ApproveClaim(db, claim.ID, []uint{1}, "Other", 405, time.Now().UTC()); err == nil {
		t.Fatal("same proposer userID should fail")
	}
	if err := ApproveClaim(db, claim.ID, []uint{1}, " proposereva ", 497, time.Now().UTC()); err == nil {
		t.Fatal("same proposer name (case/space) should fail")
	}
	if err := ApproveClaim(db, claim.ID, []uint{1}, "FinanceFrank", 406, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

func TestFutureCheckedAtRejectedAndHTTPDTOPreventsForgery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 501}, Username: "u501", Name: "真实借用人"})
	db.Create(&model.User{Base: model.Base{ID: 502}, Username: "u502", Name: "真实审批人"})
	db.Create(&model.User{Base: model.Base{ID: 503}, Username: "u503", Name: "真实检验人"})

	future := time.Now().UTC().Add(30 * 24 * time.Hour)
	dueRet := time.Now().UTC().Add(24 * time.Hour)
	gear := seedGear(t, db, 1, "GR-DTO-01", "大流量泵车", future)

	loan := GearLoanOrder{
		PlantID:         1,
		GearID:          gear.ID,
		LoanNo:          "LN-DTO-01",
		BorrowerPlantID: 2,
		Purpose:         "DTO防伪造测试",
		DueReturnAt:     &dueRet,
		Borrower:        "真实借用人",
		BorrowerUserID:  501,
	}
	if err := CreateLoan(db, &loan); err != nil {
		t.Fatal(err)
	}
	if err := ApproveLoan(db, loan.ID, []uint{1}, "真实审批人", 502, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 1. Engine 层拒绝未来 CheckedAt (> now + 1m)
	futureCheck := time.Now().UTC().Add(5 * time.Minute)
	if err := CreateReturn(db, &GearReturnCheck{
		PlantID:         1,
		LoanID:          loan.ID,
		CheckNo:         "RT-FUTURE",
		Intact:          true,
		CheckedAt:       &futureCheck,
		Inspector:       "真实检验人",
		InspectorUserID: 503,
	}); err == nil {
		t.Fatal("engine should reject future checkedAt")
	}

	// 2. HTTP 层 DTO 屏蔽伪造字段并强制覆写 CheckedAt = time.Now().UTC()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 503, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group(""), db)

	// 伪造装备状态为已出借，服务端仍按检定效期置为在库可借
	gearPayload, _ := json.Marshal(map[string]any{
		"id":           9999,
		"plantId":      1,
		"gearCode":     "GR-DTO-FORGE",
		"gearName":     "防伪造气测仪",
		"category":     "气测仪",
		"inspectDueAt": future.Format(time.RFC3339),
		"status":       GearStatusLoaned,
	})
	wGear := httptest.NewRecorder()
	reqGear := httptest.NewRequest(http.MethodPost, "/gears", bytes.NewReader(gearPayload))
	reqGear.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wGear, reqGear)
	if wGear.Code != http.StatusOK {
		t.Fatalf("create gear via http failed: %d %s", wGear.Code, wGear.Body.String())
	}
	var savedGear SharedGear
	db.Where("gear_code = ?", "GR-DTO-FORGE").First(&savedGear)
	if savedGear.ID == 9999 || savedGear.Status != GearStatusAvailable {
		t.Fatalf("forged gear fields not ignored: %+v", savedGear)
	}

	// 伪造归还检验的 checkedAt / inspector / status / reviewer，服务端强制覆写
	retPayload, _ := json.Marshal(map[string]any{
		"id":              8888,
		"plantId":         1,
		"loanId":          loan.ID,
		"checkNo":         "RT-DTO-FORGE",
		"intact":          true,
		"checkedAt":       time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"inspector":       "伪造检验人",
		"inspectorUserId": 999,
		"reviewer":        "伪造复核人",
		"reviewerUserId":  998,
		"status":          ReturnStatusDone,
	})
	wRet := httptest.NewRecorder()
	reqRet := httptest.NewRequest(http.MethodPost, "/returns", bytes.NewReader(retPayload))
	reqRet.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRet, reqRet)
	if wRet.Code != http.StatusOK {
		t.Fatalf("create return via http failed: %d %s", wRet.Code, wRet.Body.String())
	}
	var savedRet GearReturnCheck
	db.Where("check_no = ?", "RT-DTO-FORGE").First(&savedRet)
	if savedRet.ID == 8888 ||
		savedRet.Status != ReturnStatusPending ||
		savedRet.Inspector != "真实检验人" ||
		savedRet.InspectorUserID != 503 ||
		savedRet.Reviewer != "" ||
		savedRet.ReviewerUserID != 0 ||
		savedRet.CheckedAt == nil ||
		savedRet.CheckedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("forged return fields not ignored/overwritten: %+v", savedRet)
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
	models := []any{&SharedGear{}, &GearLoanOrder{}, &GearReturnCheck{}, &GearDamageClaim{}}
	counts1 := make([]int64, len(models))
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
	// 验证厂站主键漂移后重跑 PolishDemoData 不撞键
	if err := db.Exec("DELETE FROM plants WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (3)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("demo data failed after plant id drift: %v", err)
	}
}

func TestPutReadbackIgnoresQueryPlantIDAndUniqueClaimAndAuthGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 601}, Username: "u601", Name: "借用人甲"})
	db.Create(&model.User{Base: model.Base{ID: 602}, Username: "u602", Name: "审批人乙"})
	db.Create(&model.User{Base: model.Base{ID: 603}, Username: "u603", Name: "检验人丙"})
	db.Create(&model.User{Base: model.Base{ID: 604}, Username: "u604", Name: "复核人丁"})
	db.Create(&model.User{Base: model.Base{ID: 605}, Username: "u605", Name: "定责人戊"})
	db.Create(&model.User{Base: model.Base{ID: 606}, Username: "u606", Name: "核销人己"})

	future := time.Now().UTC().Add(30 * 24 * time.Hour)
	dueRet := time.Now().UTC().Add(24 * time.Hour)
	gear := seedGear(t, db, 1, "GR-PUT-Q", "大流量泵车", future)

	loan := GearLoanOrder{
		PlantID: 1, GearID: gear.ID, LoanNo: "LN-PUT-Q", BorrowerPlantID: 2,
		Purpose: "带脏查询参数回读回归测试", DueReturnAt: &dueRet,
		Borrower: "借用人甲", BorrowerUserID: 601,
	}
	if err := CreateLoan(db, &loan); err != nil {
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

	// 1. P0-1: 全部 3 个 PUT 接口携带 ?plantId=abc 写后回读不得误返 400/403/404，必须成功返回最新实体
	curScope = &mw.Scope{UserID: 602, Role: "operator", PlantIDs: []uint{1}}
	wLoan := httptest.NewRecorder()
	r.ServeHTTP(wLoan, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/loans/%d/approve?plantId=abc", loan.ID), strings.NewReader(`{}`)))
	if wLoan.Code != http.StatusOK || !strings.Contains(wLoan.Body.String(), LoanStatusActive) {
		t.Fatalf("PUT approveLoan with ?plantId=abc expected 200 active, got %d body=%s", wLoan.Code, wLoan.Body.String())
	}

	ret := GearReturnCheck{
		PlantID: 1, LoanID: loan.ID, CheckNo: "RT-PUT-Q",
		Intact: false, DamageNote: "泵体密封圈渗漏",
		Inspector: "检验人丙", InspectorUserID: 603,
	}
	if err := CreateReturn(db, &ret); err != nil {
		t.Fatal(err)
	}
	curScope = &mw.Scope{UserID: 604, Role: "operator", PlantIDs: []uint{1}}
	wRet := httptest.NewRecorder()
	r.ServeHTTP(wRet, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/returns/%d/verify?plantId=abc", ret.ID), strings.NewReader(`{}`)))
	if wRet.Code != http.StatusOK || !strings.Contains(wRet.Body.String(), ReturnStatusDone) {
		t.Fatalf("PUT verifyReturn with ?plantId=abc expected 200 done, got %d body=%s", wRet.Code, wRet.Body.String())
	}

	// 2. P2-3: 同一损坏归还单仅允许创建 1 份索赔单，重复发起必须被拦截并返回 409 Conflict
	claim1 := GearDamageClaim{
		PlantID: 1, ReturnCheckID: ret.ID, ClaimNo: "CL-UNIQ-1",
		RepairYuan: 1500, LiableUnit: "二厂运维队", Proposer: "定责人戊", ProposerUserID: 605,
	}
	if err := CreateClaim(db, &claim1); err != nil {
		t.Fatal(err)
	}
	claimDup := GearDamageClaim{
		PlantID: 1, ReturnCheckID: ret.ID, ClaimNo: "CL-UNIQ-2",
		RepairYuan: 1600, LiableUnit: "二厂运维队", Proposer: "定责人戊", ProposerUserID: 605,
	}
	errDup := CreateClaim(db, &claimDup)
	var re requestError
	if !errors.As(errDup, &re) || re.code != http.StatusConflict {
		t.Fatalf("duplicate claim for same returnCheckId expected 409, got %v", errDup)
	}
	// DB 唯一约束防线校验
	if err := db.Create(&GearDamageClaim{
		PlantID: 1, GearID: gear.ID, ReturnCheckID: ret.ID, ClaimNo: "CL-UNIQ-RAW",
		RepairYuan: 500, LiableUnit: "二厂", Proposer: "定责人戊", ProposerUserID: 605, Status: ClaimStatusPending,
	}).Error; !isDuplicateErr(err) {
		t.Fatalf("DB uniqueIndex on return_check_id must reject duplicate claim, got %v", err)
	}

	curScope = &mw.Scope{UserID: 606, Role: "operator", PlantIDs: []uint{1}}
	wClaim := httptest.NewRecorder()
	r.ServeHTTP(wClaim, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/claims/%d/approve?plantId=abc", claim1.ID), strings.NewReader(`{}`)))
	if wClaim.Code != http.StatusOK || !strings.Contains(wClaim.Body.String(), ClaimStatusApproved) {
		t.Fatalf("PUT approveClaim with ?plantId=abc expected 200 approved, got %d body=%s", wClaim.Code, wClaim.Body.String())
	}

	// 3. P2-1: sameActor 任一 id == 0 返回 true (fail-closed) + Handler uid == 0 拒绝 + 空范围写优先 403
	if !sameActor(0, 601, "A", "B") || !sameActor(601, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either ID is 0")
	}
	curScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{1}}
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/gears", fmt.Sprintf(`{"plantId":1,"gearCode":"G-U0","gearName":"泵","category":"气测仪","inspectDueAt":%q}`, future.Format(time.RFC3339))},
		{http.MethodPost, "/loans", fmt.Sprintf(`{"plantId":1,"gearId":%d,"loanNo":"L-U0","borrowerPlantId":2,"purpose":"用","dueReturnAt":%q}`, gear.ID, future.Format(time.RFC3339))},
		{http.MethodPut, "/loans/1/approve", `{}`},
		{http.MethodPost, "/returns", `{"plantId":1,"loanId":1,"checkNo":"R-U0","intact":true}`},
		{http.MethodPut, "/returns/1/verify", `{}`},
		{http.MethodPost, "/claims", `{"plantId":1,"returnCheckId":1,"claimNo":"C-U0","repairYuan":100,"liableUnit":"一厂"}`},
		{http.MethodPut, "/claims/1/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("uid==0 %s %s expected 400, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	curScope = &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{}}
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/gears", `{bad-json`},
		{http.MethodPost, "/loans", `{bad-json`},
		{http.MethodPost, "/returns", `{bad-json`},
		{http.MethodPost, "/claims", `{bad-json`},
		{http.MethodPut, "/loans/abc/approve", `{}`},
		{http.MethodPut, "/returns/abc/verify", `{}`},
		{http.MethodPut, "/claims/abc/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope priority %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
