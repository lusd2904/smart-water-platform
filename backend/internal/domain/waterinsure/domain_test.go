package waterinsure

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:wi_%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), testDBSeq.Add(1))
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

func seedPolicy(t *testing.T, db *gorm.DB, plantID uint, policyNo string, cov, ded float64, startAt, endAt time.Time, status string) InsurePolicy {
	t.Helper()
	p := InsurePolicy{
		PlantID:        plantID,
		PolicyNo:       policyNo,
		InsurerName:    "测试承保机构",
		PolicyType:     PolicyTypeProperty,
		CoverageYuan:   cov,
		RemainingYuan:  cov,
		DeductibleYuan: ded,
		StartAt:        &startAt,
		EndAt:          &endAt,
		Status:         status,
	}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

// 1. 到期脱保禁报案（自动落库为已脱保）+ 免赔额门槛校验
func TestExpiredPolicyLocksAndBlocksClaim(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	expired := seedPolicy(t, db, 1, "POL-EXP-01", 500000, 10000, now.AddDate(-1, 0, 0), now.Add(-time.Hour), StatusPolicyActive)

	claim := InsureClaim{
		PlantID:          1,
		PolicyID:         expired.ID,
		ClaimNo:          "CLM-EXP-01",
		IncidentDesc:     "到期保单尝试出险报案",
		AssessedLossYuan: 30000,
		Reporter:         "运维甲",
		ReporterUserID:   101,
	}
	if err := createClaim(db, []uint{1}, &claim, now); err == nil {
		t.Fatal("到期保单应当拒绝报案")
	}

	var got InsurePolicy
	if err := db.First(&got, expired.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusPolicyLapsed {
		t.Fatalf("到期保单状态应已自动更新为已脱保，实际=%s", got.Status)
	}

	var claimCount int64
	_ = db.Model(&InsureClaim{}).Count(&claimCount).Error
	if claimCount != 0 {
		t.Fatalf("被拒绝的报案不应落库，实际条数=%d", claimCount)
	}

	// 定损金额未超过免赔额时也应拒绝
	active := seedPolicy(t, db, 1, "POL-ACT-01", 500000, 10000, now.Add(-time.Hour), now.AddDate(1, 0, 0), StatusPolicyActive)
	smallClaim := InsureClaim{
		PlantID:          1,
		PolicyID:         active.ID,
		ClaimNo:          "CLM-SMALL-01",
		IncidentDesc:     "轻微剐蹭未超免赔额",
		AssessedLossYuan: 10000,
		Reporter:         "运维甲",
		ReporterUserID:   101,
	}
	if err := createClaim(db, []uint{1}, &smallClaim, now); err == nil {
		t.Fatal("定损未超过免赔额应当拒绝报案")
	}
}

// 2. 并发 10 协程核赔绝不超保额 + 同人核赔拦截
func TestConcurrent10ClaimApprovalsNeverOverdraw(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	pol := seedPolicy(t, db, 1, "POL-CONC-01", 100000, 10000, now.Add(-time.Hour), now.AddDate(1, 0, 0), StatusPolicyActive)

	claims := make([]InsureClaim, 0, 10)
	for i := 0; i < 10; i++ {
		c := InsureClaim{
			PlantID:          1,
			PolicyID:         pol.ID,
			ClaimNo:          fmt.Sprintf("CLM-CONC-%02d", i+1),
			IncidentDesc:     "并发核赔压力测试事故",
			AssessedLossYuan: 40000, // 扣免赔 10000 后应赔 30000
			Reporter:         "报案人甲",
			ReporterUserID:   201,
		}
		if err := createClaim(db, []uint{1}, &c, now); err != nil {
			t.Fatalf("创建第 %d 条理赔单失败: %v", i+1, err)
		}
		if c.PayableYuan != 30000 || c.DeductibleApplied != 10000 {
			t.Fatalf("应赔额或免赔额计算错误: payable=%v deductible=%v", c.PayableYuan, c.DeductibleApplied)
		}
		claims = append(claims, c)
	}

	// 同人核赔必须拒绝
	if _, err := approveClaim(db, claims[0].ID, []uint{1}, "报案人甲", 201, now); err == nil {
		t.Fatal("同人核赔应当被拒绝")
	}

	var wg sync.WaitGroup
	var okCount int32
	for i := 0; i < 10; i++ {
		claimID := claims[i].ID
		wg.Add(1)
		go func(idx int, cid uint) {
			defer wg.Done()
			if _, err := approveClaim(db, cid, []uint{1}, fmt.Sprintf("核赔员%d", idx), uint(300+idx), now); err == nil {
				atomic.AddInt32(&okCount, 1)
			}
		}(i, claimID)
	}
	wg.Wait()

	if okCount != 3 {
		t.Fatalf("保额 100000、每笔 30000，并发 10 协程应精确成功 3 笔，实际=%d", okCount)
	}

	var gotPol InsurePolicy
	if err := db.First(&gotPol, pol.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotPol.RemainingYuan != 10000 {
		t.Fatalf("剩余保额应精确为 10000，实际=%v", gotPol.RemainingYuan)
	}

	var approvedCnt, pendingCnt int64
	_ = db.Model(&InsureClaim{}).Where("status = ?", StatusClaimApproved).Count(&approvedCnt).Error
	_ = db.Model(&InsureClaim{}).Where("status = ?", StatusClaimPending).Count(&pendingCnt).Error
	if approvedCnt != 3 || pendingCnt != 7 {
		t.Fatalf("理赔状态分布错误: approved=%d pending=%d", approvedCnt, pendingCnt)
	}
}

// 3. 银行回单号防重 + 异人双签核销原子联动理赔单
func TestPayoutReceiptUniqueAndDualVerify(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	pol := seedPolicy(t, db, 1, "POL-PAY-01", 300000, 5000, now.Add(-time.Hour), now.AddDate(1, 0, 0), StatusPolicyActive)

	claim := InsureClaim{
		PlantID:          1,
		PolicyID:         pol.ID,
		ClaimNo:          "CLM-PAY-01",
		IncidentDesc:     "变电柜雷击损坏",
		AssessedLossYuan: 25000,
		Reporter:         "运维乙",
		ReporterUserID:   401,
	}
	if err := createClaim(db, []uint{1}, &claim, now); err != nil {
		t.Fatal(err)
	}
	if _, err := approveClaim(db, claim.ID, []uint{1}, "核赔丙", 402, now); err != nil {
		t.Fatal(err)
	}

	p1 := InsurePayout{
		PlantID:       1,
		ClaimID:       claim.ID,
		BankReceiptNo: "RCPT-UNIQ-202601",
		AmountYuan:    20000,
		Creator:       "出纳丁",
		CreatorUserID: 403,
	}
	if err := createPayout(db, []uint{1}, &p1); err != nil {
		t.Fatal(err)
	}

	// 重复银行回单号必须拦截
	dup := InsurePayout{
		PlantID:       1,
		ClaimID:       claim.ID,
		BankReceiptNo: "RCPT-UNIQ-202601",
		AmountYuan:    20000,
		Creator:       "出纳戊",
		CreatorUserID: 404,
	}
	if err := createPayout(db, []uint{1}, &dup); err == nil {
		t.Fatal("重复银行回单号应当被唯一索引拦截")
	}

	// 同人核销必须拦截
	if _, err := verifyPayout(db, p1.ID, []uint{1}, "出纳丁", 403, now); err == nil {
		t.Fatal("同人复核核销应当被拦截")
	}

	// 并发 6 协程异人核销仅允许成功 1 次
	var wg sync.WaitGroup
	var verified int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := verifyPayout(db, p1.ID, []uint{1}, fmt.Sprintf("复核员%d", idx), uint(500+idx), now); err == nil {
				atomic.AddInt32(&verified, 1)
			}
		}(i)
	}
	wg.Wait()
	if verified != 1 {
		t.Fatalf("并发核销应仅成功 1 次，实际=%d", verified)
	}

	var gotPayout InsurePayout
	var gotClaim InsureClaim
	_ = db.First(&gotPayout, p1.ID).Error
	_ = db.First(&gotClaim, claim.ID).Error
	if gotPayout.Status != StatusPayoutVerified || gotClaim.Status != StatusClaimPaid {
		t.Fatalf("核销后状态不一致: payout=%s claim=%s", gotPayout.Status, gotClaim.Status)
	}
}

// 4. 续保原子归档旧单启用新单 + 异人双签
func TestRenewalAtomicSwitchPolicy(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	oldPol := seedPolicy(t, db, 1, "POL-OLD-01", 800000, 8000, now.AddDate(-1, 0, 0), now.AddDate(0, 1, 0), StatusPolicyActive)

	newEnd := now.AddDate(1, 1, 0)
	rn := PolicyRenewal{
		PlantID:           1,
		OldPolicyID:       oldPol.ID,
		NewPolicyNo:       "POL-NEW-01",
		NewCoverageYuan:   1000000,
		NewDeductibleYuan: 6000,
		NewEndAt:          &newEnd,
		Proposer:          "资产员甲",
		ProposerUserID:    601,
	}
	if err := createRenewal(db, []uint{1}, &rn, now); err != nil {
		t.Fatal(err)
	}

	// 同人审批拦截
	if _, _, err := approveRenewal(db, rn.ID, []uint{1}, "资产员甲", 601, now); err == nil {
		t.Fatal("同人审批续保应当被拦截")
	}

	// 异人审批原子切换
	approvedRn, newPol, err := approveRenewal(db, rn.ID, []uint{1}, "财务总监乙", 602, now)
	if err != nil {
		t.Fatal(err)
	}
	if approvedRn.Status != StatusRenewalApproved {
		t.Fatalf("续保单状态应为已完成续保，实际=%s", approvedRn.Status)
	}
	if newPol.Status != StatusPolicyActive || newPol.RemainingYuan != 1000000 || newPol.CoverageYuan != 1000000 || newPol.PolicyNo != "POL-NEW-01" {
		t.Fatalf("新保单初始化异常: %+v", newPol)
	}

	var gotOld InsurePolicy
	if err := db.First(&gotOld, oldPol.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotOld.Status != StatusPolicyArchived {
		t.Fatalf("旧保单应原子更新为已续保归档，实际=%s", gotOld.Status)
	}

	// 二次审批必须失败
	if _, _, err := approveRenewal(db, rn.ID, []uint{1}, "财务总监丙", 603, now); err == nil {
		t.Fatal("已完成的续保单不应允许重复审批")
	}
}

// 5. 伪造未来时间戳拦截 + HTTP DTO 防伪造覆写
func TestFutureTimestampBlockedAndHTTPDTOPreventsSpoofing(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 701}, Username: "reporter701", Name: "报案人七号"}).Error; err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	pol := seedPolicy(t, db, 1, "POL-TIME-01", 600000, 10000, now.Add(-time.Hour), now.AddDate(1, 0, 0), StatusPolicyActive)

	futureTime := now.Add(2 * time.Minute)
	badClaim := InsureClaim{
		PlantID:          1,
		PolicyID:         pol.ID,
		ClaimNo:          "CLM-FUTURE-01",
		IncidentDesc:     "伪造未来出险时间",
		AssessedLossYuan: 30000,
		OccurredAt:       &futureTime,
		Reporter:         "报案人七号",
		ReporterUserID:   701,
	}
	if err := createClaim(db, []uint{1}, &badClaim, now); err == nil {
		t.Fatal("engine 必须拒绝超过当前时间 1 分钟的未来出险时间戳")
	}

	// 通过 HTTP 接口传入伪造 id/status/payableYuan/occurredAt，必须全部被忽略或服务端覆写
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t76-water-insure", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(g, db)

	body := map[string]any{
		"id":               9999,
		"plantId":          1,
		"policyId":         pol.ID,
		"claimNo":          "CLM-SPOOF-01",
		"incidentDesc":     "厂区加压泵轴承损坏",
		"assessedLossYuan": 50000,
		"payableYuan":      999999,
		"status":           StatusClaimPaid,
		"occurredAt":       futureTime.Format(time.RFC3339),
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t76-water-insure/claims", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("HTTP 创建理赔失败: code=%d body=%s", w.Code, w.Body.String())
	}

	var saved InsureClaim
	if err := db.Where("claim_no = ?", "CLM-SPOOF-01").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.ID == 9999 || saved.Status != StatusClaimPending || saved.PayableYuan != 40000 || saved.DeductibleApplied != 10000 {
		t.Fatalf("服务端未防御伪造字段: %+v", saved)
	}
	if saved.OccurredAt == nil || saved.OccurredAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("OccurredAt 未被服务端强制覆写: %v", saved.OccurredAt)
	}
}

// 6. 空范围越权拦截 + 跨厂站查询与跨厂站关联拦截
func TestEmptyScopeAndCrossPlantForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{DB: db}

	// 缺失 scope
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/policies", nil)
	if _, err := h.scopedQuery(ctx, &InsurePolicy{}); err == nil {
		t.Fatal("缺失 scope 应当返回 403")
	}

	// 非 admin 空范围（nil 与空切片）
	for _, emptyIDs := range [][]uint{nil, {}} {
		ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: emptyIDs})
		if _, err := h.scopedQuery(ctx, &InsurePolicy{}); err == nil {
			t.Fatal("非 admin 空范围查询应当返回 403")
		} else {
			var re requestError
			if !errors.As(err, &re) || re.code != http.StatusForbidden {
				t.Fatalf("期望 403，实际=%v", err)
			}
		}
		if h.authorized(ctx, 1) {
			t.Fatal("非 admin 空范围不应授权任何厂站")
		}
	}

	// 跨厂站查询
	ctx.Set("sw.scope", &mw.Scope{Role: "operator", PlantIDs: []uint{1}})
	ctx.Request = httptest.NewRequest(http.MethodGet, "/policies?plantId=2", nil)
	if _, err := h.scopedQuery(ctx, &InsurePolicy{}); err == nil {
		t.Fatal("跨厂站查询应当返回 403")
	}

	// 跨厂站关联保单创建理赔单必须失败
	now := time.Now()
	polPlant2 := seedPolicy(t, db, 2, "POL-P2-01", 200000, 5000, now.Add(-time.Hour), now.AddDate(1, 0, 0), StatusPolicyActive)
	crossClaim := InsureClaim{
		PlantID:          1,
		PolicyID:         polPlant2.ID,
		ClaimNo:          "CLM-CROSS-01",
		IncidentDesc:     "尝试在厂站 1 关联厂站 2 保单",
		AssessedLossYuan: 20000,
		Reporter:         "运维甲",
		ReporterUserID:   801,
	}
	if err := createClaim(db, []uint{1, 2}, &crossClaim, now); err == nil {
		t.Fatal("跨厂站关联保单必须拒绝")
	}
}

// 7. 演示数据幂等
func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区第一水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "南区污水处理厂"}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("第 %d 次初始化演示数据失败: %v", i+1, err)
		}
	}

	checks := []struct {
		model any
		want  int64
	}{
		{&InsurePolicy{}, 2},
		{&InsureClaim{}, 4},
		{&InsurePayout{}, 2},
		{&PolicyRenewal{}, 2},
	}
	for _, ck := range checks {
		var cnt int64
		if err := db.Model(ck.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != ck.want {
			t.Fatalf("%T 记录数不符：期望 %d，实际 %d", ck.model, ck.want, cnt)
		}
	}
}

// 8. 未起保保单禁理赔 + 重复待复核回单拦截 + 未结待理赔禁续保归档 + Round2 前置校验
func TestFutureStartPolicyDuplicatePayoutRenewalGuardAndRound2(t *testing.T) {
	db := testDB(t)
	now := time.Now()

	// 8.1 金额 0.001 经 Round2 舍入为 0.00 必须拒绝
	start := now.Add(-time.Hour)
	end := now.AddDate(1, 0, 0)
	if err := createPolicy(db, []uint{1}, &InsurePolicy{
		PlantID: 1, PolicyNo: "POL-TINY", InsurerName: "测试险企", PolicyType: PolicyTypeProperty,
		CoverageYuan: 0.001, DeductibleYuan: 0, StartAt: &start, EndAt: &end,
	}, now); err == nil {
		t.Fatal("coverage=0.001 rounding to 0.00 must be rejected")
	}

	// 8.2 未来起保保单不得标为有效在保，且禁止报案与核赔
	futureStart := now.Add(24 * time.Hour)
	futureEnd := now.AddDate(1, 0, 1)
	futurePol := InsurePolicy{
		PlantID: 1, PolicyNo: "POL-FUT-START", InsurerName: "测试险企", PolicyType: PolicyTypeProperty,
		CoverageYuan: 500000, DeductibleYuan: 5000, StartAt: &futureStart, EndAt: &futureEnd,
	}
	if err := createPolicy(db, []uint{1}, &futurePol, now); err != nil {
		t.Fatalf("create future-start policy failed: %v", err)
	}
	if futurePol.Status != StatusPolicyPending {
		t.Fatalf("expected future-start policy status=%s, got %s", StatusPolicyPending, futurePol.Status)
	}
	if err := createClaim(db, []uint{1}, &InsureClaim{
		PlantID: 1, PolicyID: futurePol.ID, ClaimNo: "CLM-FUT-1", IncidentDesc: "未起保出险",
		AssessedLossYuan: 20000, Reporter: "运维甲", ReporterUserID: 901,
	}, now); err == nil {
		t.Fatal("claim on unstarted policy must be rejected")
	}
	// 即使历史脏数据标了有效在保但 StartAt > now，approveClaim 也必须拒绝
	dirtyPol := seedPolicy(t, db, 1, "POL-DIRTY-FUT", 500000, 5000, futureStart, futureEnd, StatusPolicyActive)
	dirtyClaim := InsureClaim{
		PlantID: 1, PolicyID: dirtyPol.ID, ClaimNo: "CLM-DIRTY-FUT", IncidentDesc: "脏数据报案",
		AssessedLossYuan: 20000, DeductibleApplied: 5000, PayableYuan: 15000,
		OccurredAt: &now, Reporter: "运维甲", ReporterUserID: 901, Status: StatusClaimPending,
	}
	if err := db.Create(&dirtyClaim).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := approveClaim(db, dirtyClaim.ID, []uint{1}, "核赔乙", 902, now); err == nil {
		t.Fatal("approveClaim on policy with StartAt > now must be rejected")
	}

	// 8.3 有效保单：未结待理赔案件禁止续保归档；同 ClaimID 已有待复核回单禁止重复建单
	activePol := seedPolicy(t, db, 1, "POL-GUARD-01", 500000, 5000, now.Add(-time.Hour), now.AddDate(1, 0, 0), StatusPolicyActive)
	c1 := InsureClaim{
		PlantID: 1, PolicyID: activePol.ID, ClaimNo: "CLM-GUARD-01", IncidentDesc: "待理赔案件阻断续保",
		AssessedLossYuan: 25000, Reporter: "运维甲", ReporterUserID: 901,
	}
	if err := createClaim(db, []uint{1}, &c1, now); err != nil {
		t.Fatal(err)
	}
	newEnd := now.AddDate(2, 0, 0)
	rn := PolicyRenewal{
		PlantID: 1, OldPolicyID: activePol.ID, NewPolicyNo: "POL-GUARD-NEW",
		NewCoverageYuan: 600000, NewDeductibleYuan: 5000, NewEndAt: &newEnd,
		Proposer: "资产员甲", ProposerUserID: 903,
	}
	if err := createRenewal(db, []uint{1}, &rn, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := approveRenewal(db, rn.ID, []uint{1}, "财务总监", 904, now); err == nil {
		t.Fatal("approveRenewal must fail while old policy still has pending claims")
	}

	// 核赔 c1 后，创建回单，再尝试给同 c1 创建第二笔待复核回单必须被拦截
	if _, err := approveClaim(db, c1.ID, []uint{1}, "核赔乙", 902, now); err != nil {
		t.Fatal(err)
	}
	p1 := InsurePayout{
		PlantID: 1, ClaimID: c1.ID, BankReceiptNo: "RCPT-GUARD-01",
		AmountYuan: 20000, Creator: "出纳甲", CreatorUserID: 905,
	}
	if err := createPayout(db, []uint{1}, &p1); err != nil {
		t.Fatal(err)
	}
	p2 := InsurePayout{
		PlantID: 1, ClaimID: c1.ID, BankReceiptNo: "RCPT-GUARD-02",
		AmountYuan: 20000, Creator: "出纳乙", CreatorUserID: 906,
	}
	if err := createPayout(db, []uint{1}, &p2); err == nil {
		t.Fatal("duplicate pending payout for same claimId must be rejected")
	}

	// c1 已脱离待理赔态后，续保审批可正常归档旧保单
	if _, _, err := approveRenewal(db, rn.ID, []uint{1}, "财务总监", 904, now); err != nil {
		t.Fatalf("approveRenewal should succeed after pending claim approved, got: %v", err)
	}
}
