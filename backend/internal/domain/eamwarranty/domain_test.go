package eamwarranty

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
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

var testDBSeq uint64

func testDB(t *testing.T) *gorm.DB {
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
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func assertReqErrCode(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error code %d, got nil", want)
	}
	var re requestError
	if !errors.As(err, &re) || re.code != want {
		t.Fatalf("expected error code %d, got %v", want, err)
	}
}

func seedContract(t *testing.T, db *gorm.DB, plantID uint, code string, contractYuan, retentionYuan float64, startAt, expireAt time.Time) WarrantyContract {
	t.Helper()
	row := WarrantyContract{
		ContractNo:    code,
		PlantID:       plantID,
		EquipName:     "大型变频送水泵组-" + code,
		VendorName:    "机电厂商-" + code,
		ContractYuan:  contractYuan,
		RetentionYuan: retentionYuan,
		StartAt:       &startAt,
		ExpireAt:      &expireAt,
		Creator:       "设备专工甲",
		CreatorUserID: 101,
	}
	if err := CreateContract(db, &row, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return row
}

func seedDefect(t *testing.T, db *gorm.DB, plantID, contractID uint, defectNo string, reportedAt, now time.Time) WarrantyDefect {
	t.Helper()
	row := WarrantyDefect{
		DefectNo:       defectNo,
		ContractID:     contractID,
		PlantID:        plantID,
		Severity:       SeverityMajor,
		FaultDesc:      "泵体机械密封渗漏",
		ReportedAt:     &reportedAt,
		Reporter:       "机电班长甲",
		ReporterUserID: 201,
	}
	if err := CreateDefect(db, &row, []uint{plantID}, now); err != nil {
		t.Fatal(err)
	}
	return row
}

func setupRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if sc != nil {
		r.Use(func(c *gin.Context) {
			c.Set("sw.scope", sc)
			c.Next()
		})
	}
	Register(r.Group("/biz/t84-eam-warranty"), db)
	return r
}

func doJSONReq(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestEmptyPlantScopeWrite403AndEmptyListSlice(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 301}, Username: "op1", Name: "操作员甲"}).Error

	now := time.Now().UTC()
	seedContract(t, db, 1, "CON-P1", 1000000, 50000, now.Add(-48*time.Hour), now.Add(48*time.Hour))

	// 缺失 scope（sc == nil）：所有读列表（含携带非法 query 参数）必须直接返 HTTP 403
	rNil := setupRouter(db, nil)
	for _, path := range []string{"/contracts", "/defects", "/deductions", "/releases", "/contracts?plantId=abc"} {
		w := doJSONReq(rNil, http.MethodGet, "/biz/t84-eam-warranty"+path, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("nil scope GET %s status=%d want 403 body=%s", path, w.Code, w.Body.String())
		}
	}

	// 空 PlantIDs 权限：GET 返回空切片 [] 而非 null；全部 POST/PUT 一律 403
	rEmpty := setupRouter(db, &mw.Scope{UserID: 301, Role: "operator", PlantIDs: nil})
	for _, path := range []string{"/contracts", "/defects", "/deductions", "/releases"} {
		w := doJSONReq(rEmpty, http.MethodGet, "/biz/t84-eam-warranty"+path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d want 200", path, w.Code)
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s must return empty slice [], got body=%s", path, w.Body.String())
		}
		wCross := doJSONReq(rEmpty, http.MethodGet, "/biz/t84-eam-warranty"+path+"?plantId=1", nil)
		if wCross.Code != http.StatusForbidden {
			t.Fatalf("empty scope GET %s?plantId=1 status=%d want 403", path, wCross.Code)
		}
	}

	// 有厂站权限但库内无记录时也必须返回 [] 而非 null
	rP2 := setupRouter(db, &mw.Scope{UserID: 301, Role: "operator", PlantIDs: []uint{2}})
	for _, path := range []string{"/contracts", "/defects", "/deductions", "/releases"} {
		w := doJSONReq(rP2, http.MethodGet, "/biz/t84-eam-warranty"+path, nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("plant 2 empty GET %s status=%d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 空 PlantIDs 下全部写操作（含所有 POST 和 PUT）必须优先返回 403（即使 uid==0）
	rEmptyNoUID := setupRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/biz/t84-eam-warranty/contracts", map[string]any{"plantId": 1}},
		{http.MethodPost, "/biz/t84-eam-warranty/defects", map[string]any{"plantId": 1}},
		{http.MethodPut, "/biz/t84-eam-warranty/defects/1/verify", map[string]any{}},
		{http.MethodPost, "/biz/t84-eam-warranty/deductions", map[string]any{"plantId": 1}},
		{http.MethodPut, "/biz/t84-eam-warranty/deductions/1/approve", map[string]any{}},
		{http.MethodPut, "/biz/t84-eam-warranty/deductions/1/reject", map[string]any{}},
		{http.MethodPost, "/biz/t84-eam-warranty/releases", map[string]any{"plantId": 1}},
		{http.MethodPut, "/biz/t84-eam-warranty/releases/1/approve", map[string]any{}},
		{http.MethodPut, "/biz/t84-eam-warranty/releases/1/reject", map[string]any{}},
	}
	for _, tc := range writeCases {
		for _, r := range []*gin.Engine{rEmpty, rEmptyNoUID, setupRouter(db, nil)} {
			w := doJSONReq(r, tc.method, tc.path, tc.body)
			if w.Code != http.StatusForbidden {
				t.Fatalf("empty/nil scope %s %s status=%d want 403 body=%s", tc.method, tc.path, w.Code, w.Body.String())
			}
		}
	}
}

func TestWriteAfterReadIgnoresBadPlantIdQuery(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.User{Base: model.Base{ID: 401}, Username: "u1", Name: "发起人甲"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 402}, Username: "u2", Name: "审批人乙"}).Error

	now := time.Now().UTC()
	// 已到期合同
	con := seedContract(t, db, 1, "CON-QUERY", 1000000, 50000, now.Add(-72*time.Hour), now.Add(-1*time.Hour))
	def := seedDefect(t, db, 1, con.ID, "DEF-QUERY", now.Add(-24*time.Hour), now)

	ded1 := BondDeduction{
		DeductNo: "DED-QUERY-1", ContractID: con.ID, DefectID: def.ID, PlantID: 1,
		AmountYuan: 5000, Reason: "超时违约", Creator: "发起人甲", CreatorUserID: 401,
	}
	if err := CreateDeduction(db, &ded1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	ded2 := BondDeduction{
		DeductNo: "DED-QUERY-2", ContractID: con.ID, DefectID: def.ID, PlantID: 1,
		AmountYuan: 3000, Reason: "争议扣款", Creator: "发起人甲", CreatorUserID: 401,
	}
	if err := CreateDeduction(db, &ded2, []uint{1}); err != nil {
		t.Fatal(err)
	}

	rApprover := setupRouter(db, &mw.Scope{UserID: 402, Role: "operator", PlantIDs: []uint{1}})

	// 携带 ?plantId=abc 执行所有 PUT 写操作，严禁触发 h.query 解析报错
	w := doJSONReq(rApprover, http.MethodPut, fmt.Sprintf("/biz/t84-eam-warranty/defects/%d/verify?plantId=abc", def.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("verify with ?plantId=abc status=%d want 200 body=%s", w.Code, w.Body.String())
	}

	w = doJSONReq(rApprover, http.MethodPut, fmt.Sprintf("/biz/t84-eam-warranty/deductions/%d/approve?plantId=abc", ded1.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("approve deduction with ?plantId=abc status=%d want 200 body=%s", w.Code, w.Body.String())
	}

	w = doJSONReq(rApprover, http.MethodPut, fmt.Sprintf("/biz/t84-eam-warranty/deductions/%d/reject?plantId=abc", ded2.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("reject deduction with ?plantId=abc status=%d want 200 body=%s", w.Code, w.Body.String())
	}

	// 提交解付单 1 并带 ?plantId=abc 驳回
	rel1 := BondReleaseReq{
		ReleaseNo: "REL-QUERY-1", ContractID: con.ID, PlantID: 1, BankVoucher: "BKV-QUERY-1",
		Creator: "发起人甲", CreatorUserID: 401,
	}
	if err := CreateRelease(db, &rel1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = doJSONReq(rApprover, http.MethodPut, fmt.Sprintf("/biz/t84-eam-warranty/releases/%d/reject?plantId=abc", rel1.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("reject release with ?plantId=abc status=%d want 200 body=%s", w.Code, w.Body.String())
	}

	// 提交解付单 2 并带 ?plantId=abc 核准
	rel2 := BondReleaseReq{
		ReleaseNo: "REL-QUERY-2", ContractID: con.ID, PlantID: 1, BankVoucher: "BKV-QUERY-2",
		Creator: "发起人甲", CreatorUserID: 401,
	}
	if err := CreateRelease(db, &rel2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = doJSONReq(rApprover, http.MethodPut, fmt.Sprintf("/biz/t84-eam-warranty/releases/%d/approve?plantId=abc", rel2.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("approve release with ?plantId=abc status=%d want 200 body=%s", w.Code, w.Body.String())
	}
}

func TestRetention5PctLimitAndRoundingGuard(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	start := now.Add(-24 * time.Hour)
	expire := now.Add(365 * 24 * time.Hour)

	// 超 5% 拦截（100000 * 5% = 5000，5000.01 必须拒绝）
	over := WarrantyContract{
		ContractNo: "CON-OVER", PlantID: 1, EquipName: "泵组", VendorName: "厂商",
		ContractYuan: 100000, RetentionYuan: 5000.01, StartAt: &start, ExpireAt: &expire,
		Creator: "甲", CreatorUserID: 1,
	}
	assertReqErrCode(t, CreateContract(db, &over, []uint{1}), http.StatusBadRequest)

	// 0.001 舍入拦截与非有限数拦截
	for idx, tc := range []struct {
		cYuan float64
		rYuan float64
	}{
		{0.001, 0.001},
		{100000, 0.001},
		{math.NaN(), 100},
		{100000, math.Inf(1)},
		{100000, -10},
	} {
		row := WarrantyContract{
			ContractNo: fmt.Sprintf("CON-BAD-%d", idx), PlantID: 1, EquipName: "泵组", VendorName: "厂商",
			ContractYuan: tc.cYuan, RetentionYuan: tc.rYuan, StartAt: &start, ExpireAt: &expire,
			Creator: "甲", CreatorUserID: 1,
		}
		assertReqErrCode(t, CreateContract(db, &row, []uint{1}), http.StatusBadRequest)
	}

	// 到期时间早于或等于起始时间必须拒绝
	badExp := WarrantyContract{
		ContractNo: "CON-BAD-TIME", PlantID: 1, EquipName: "泵组", VendorName: "厂商",
		ContractYuan: 100000, RetentionYuan: 5000, StartAt: &start, ExpireAt: &start,
		Creator: "甲", CreatorUserID: 1,
	}
	assertReqErrCode(t, CreateContract(db, &badExp, []uint{1}), http.StatusBadRequest)

	// 恰好 5% 合法通过，且服务端强制重置初始状态与余额防伪造
	okCon := WarrantyContract{
		ContractNo: "CON-5PCT-OK", PlantID: 1, EquipName: "离心鼓风机", VendorName: "厂商A",
		ContractYuan: 100000, RetentionYuan: 5000, DeductedYuan: 4000, RemainingYuan: 1000,
		Status: ContractStatusReleased, StartAt: &start, ExpireAt: &expire,
		Creator: "甲", CreatorUserID: 1,
	}
	if err := CreateContract(db, &okCon, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if okCon.Status != ContractStatusActive || okCon.DeductedYuan != 0 || okCon.RemainingYuan != 5000 {
		t.Fatalf("unexpected initial contract state: %+v", okCon)
	}

	// 扣款 0.001 舍入后 <= 0 拦截
	def := seedDefect(t, db, 1, okCon.ID, "DEF-ROUND", now, now)
	smallDed := BondDeduction{
		DeductNo: "DED-001", ContractID: okCon.ID, DefectID: def.ID, PlantID: 1,
		AmountYuan: 0.001, Reason: "测试极小扣款", Creator: "甲", CreatorUserID: 1,
	}
	assertReqErrCode(t, CreateDeduction(db, &smallDed, []uint{1}), http.StatusBadRequest)
}

func TestDefectLockAndDualSignRestore(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	con := seedContract(t, db, 1, "CON-LOCK", 500000, 25000, now.Add(-10*24*time.Hour), now.Add(10*24*time.Hour))

	// 未来上报时间 (> now + 1m) 拒绝
	futureAt := now.Add(5 * time.Minute)
	badFuture := WarrantyDefect{
		DefectNo: "DEF-FUTURE", ContractID: con.ID, PlantID: 1, Severity: SeverityNormal,
		FaultDesc: "未来故障", ReportedAt: &futureAt, Reporter: "报修人A", ReporterUserID: 11,
	}
	assertReqErrCode(t, CreateDefect(db, &badFuture, []uint{1}, now), http.StatusBadRequest)

	// 超出质保期合同拒绝登记故障
	expiredCon := seedContract(t, db, 1, "CON-EXP-DEF", 500000, 25000, now.Add(-60*24*time.Hour), now.Add(-1*24*time.Hour))
	afterExp := WarrantyDefect{
		DefectNo: "DEF-AFTER-EXP", ContractID: expiredCon.ID, PlantID: 1, Severity: SeverityNormal,
		FaultDesc: "过保故障", ReportedAt: &now, Reporter: "报修人A", ReporterUserID: 11,
	}
	assertReqErrCode(t, CreateDefect(db, &afterExp, []uint{1}, now), http.StatusBadRequest)

	// 登记 2 条故障，合同自动置为 故障锁付中
	d1 := seedDefect(t, db, 1, con.ID, "DEF-L1", now.Add(-2*time.Hour), now)
	d2 := seedDefect(t, db, 1, con.ID, "DEF-L2", now.Add(-1*time.Hour), now)

	var gotCon WarrantyContract
	if err := db.First(&gotCon, con.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotCon.Status != ContractStatusLocked {
		t.Fatalf("contract status=%s want %s", gotCon.Status, ContractStatusLocked)
	}

	// 异人双签校验：uid==0 拒绝、同 uid 拒绝、不同 uid 但 trim+忽略大小写同名拒绝
	d1.Reporter = "Alice"
	db.Model(&WarrantyDefect{}).Where("id = ?", d1.ID).Update("reporter", "Alice")
	_, err := VerifyDefect(db, d1.ID, []uint{1}, "Bob", 0, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_, err = VerifyDefect(db, d1.ID, []uint{1}, "Bob", d1.ReporterUserID, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_, err = VerifyDefect(db, d1.ID, []uint{1}, "  aLiCe  ", 999, now)
	assertReqErrCode(t, err, http.StatusBadRequest)

	// 验收第一条故障后，因仍有 d2 未闭环，合同继续保持 故障锁付中
	v1, err := VerifyDefect(db, d1.ID, []uint{1}, "验收人乙", 202, now)
	if err != nil {
		t.Fatal(err)
	}
	if v1.Status != DefectStatusVerified || v1.VerifiedAt == nil {
		t.Fatalf("unexpected verified defect: %+v", v1)
	}
	db.First(&gotCon, con.ID)
	if gotCon.Status != ContractStatusLocked {
		t.Fatalf("contract must stay locked while another defect is open, got %s", gotCon.Status)
	}

	// 验收第二条故障后，自动恢复 质保履约中
	if _, err := VerifyDefect(db, d2.ID, []uint{1}, "验收人乙", 202, now); err != nil {
		t.Fatal(err)
	}
	db.First(&gotCon, con.ID)
	if gotCon.Status != ContractStatusActive {
		t.Fatalf("contract should restore to %s, got %s", ContractStatusActive, gotCon.Status)
	}
}

func TestConcurrent10DeductionsNoNegativeRetention(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	// 质保金 5000 元，创建 10 笔各 1000 元待核定扣款，并发 10 协程审批，最多成功 5 笔
	con := seedContract(t, db, 1, "CON-RACE-DED", 200000, 5000, now.Add(-10*24*time.Hour), now.Add(10*24*time.Hour))
	def := seedDefect(t, db, 1, con.ID, "DEF-RACE", now.Add(-time.Hour), now)

	dedIDs := make([]uint, 0, 10)
	for i := 0; i < 10; i++ {
		d := BondDeduction{
			DeductNo:      fmt.Sprintf("DED-RACE-%02d", i+1),
			ContractID:    con.ID,
			DefectID:      def.ID,
			PlantID:       1,
			AmountYuan:    1000,
			Reason:        "并发违约扣款测试",
			Creator:       "发起人甲",
			CreatorUserID: 501,
		}
		if err := CreateDeduction(db, &d, []uint{1}); err != nil {
			t.Fatal(err)
		}
		dedIDs = append(dedIDs, d.ID)
	}

	var okCnt int64
	var failCnt int64
	var wg sync.WaitGroup
	for i, id := range dedIDs {
		wg.Add(1)
		go func(idx int, dedID uint) {
			defer wg.Done()
			_, err := ApproveDeduction(db, dedID, []uint{1}, fmt.Sprintf("审批人%d", idx+1), uint(600+idx), now)
			if err == nil {
				atomic.AddInt64(&okCnt, 1)
			} else {
				atomic.AddInt64(&failCnt, 1)
			}
		}(i, id)
	}
	wg.Wait()

	if okCnt != 5 || failCnt != 5 {
		t.Fatalf("expected 5 successes and 5 failures, got ok=%d fail=%d", okCnt, failCnt)
	}

	var gotCon WarrantyContract
	if err := db.First(&gotCon, con.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotCon.DeductedYuan != 5000 || gotCon.RemainingYuan != 0 {
		t.Fatalf("expected deducted=5000 remaining=0, got deducted=%.2f remaining=%.2f", gotCon.DeductedYuan, gotCon.RemainingYuan)
	}
	if gotCon.RemainingYuan < 0 {
		t.Fatalf("negative retention balance detected: %.2f", gotCon.RemainingYuan)
	}
}

func TestReleaseGatesZeroSettlementAndConcurrentRelease(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 未到期拦截申请解付
	notExpired := seedContract(t, db, 1, "CON-NOT-EXP", 100000, 5000, now.Add(-10*24*time.Hour), now.Add(24*time.Hour))
	relEarly := BondReleaseReq{
		ReleaseNo: "REL-EARLY", ContractID: notExpired.ID, PlantID: 1, BankVoucher: "BKV-EARLY",
		Creator: "申请人甲", CreatorUserID: 701,
	}
	assertReqErrCode(t, CreateRelease(db, &relEarly, []uint{1}, now), http.StatusBadRequest)

	// 2. 已到期合同：存在未闭环故障拦截解付
	con := seedContract(t, db, 1, "CON-GATES", 100000, 5000, now.Add(-30*24*time.Hour), now.Add(-1*time.Hour))
	def := seedDefect(t, db, 1, con.ID, "DEF-GATE", now.Add(-10*24*time.Hour), now)
	relBlockedByDefect := BondReleaseReq{
		ReleaseNo: "REL-BLK-DEF", ContractID: con.ID, PlantID: 1, BankVoucher: "BKV-BLK-DEF",
		Creator: "申请人甲", CreatorUserID: 701,
	}
	assertReqErrCode(t, CreateRelease(db, &relBlockedByDefect, []uint{1}, now), http.StatusConflict)

	// 建一笔 5000 元全额扣款单（待核定），同时将故障验收闭环
	ded := BondDeduction{
		DeductNo: "DED-FULL", ContractID: con.ID, DefectID: def.ID, PlantID: 1,
		AmountYuan: 5000, Reason: "全额违约代修核扣", Creator: "发起人甲", CreatorUserID: 701,
	}
	if err := CreateDeduction(db, &ded, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyDefect(db, def.ID, []uint{1}, "验收人乙", 702, now); err != nil {
		t.Fatal(err)
	}

	// 3. 故障已闭环但存在待核定扣款单 -> 拦截解付
	relBlockedByDeduct := BondReleaseReq{
		ReleaseNo: "REL-BLK-DED", ContractID: con.ID, PlantID: 1, BankVoucher: "BKV-BLK-DED",
		Creator: "申请人甲", CreatorUserID: 701,
	}
	assertReqErrCode(t, CreateRelease(db, &relBlockedByDeduct, []uint{1}, now), http.StatusConflict)

	// 核定全额扣款后，remaining_yuan 变为 0
	if _, err := ApproveDeduction(db, ded.ID, []uint{1}, "审批人乙", 702, now); err != nil {
		t.Fatal(err)
	}

	// 4. 提交 0 元扣完结清解付单，并验证同合同重复待审批单拦截
	relZero := BondReleaseReq{
		ReleaseNo: "REL-ZERO-1", ContractID: con.ID, PlantID: 1, BankVoucher: "BKV-ZERO-1",
		Creator: "  ChenKai  ", CreatorUserID: 701,
	}
	if err := CreateRelease(db, &relZero, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if relZero.ReleaseYuan != 0 {
		t.Fatalf("expected 0 releaseYuan for fully deducted contract, got %.2f", relZero.ReleaseYuan)
	}
	relDupPending := BondReleaseReq{
		ReleaseNo: "REL-ZERO-2", ContractID: con.ID, PlantID: 1, BankVoucher: "BKV-ZERO-2",
		Creator: "申请人丙", CreatorUserID: 703,
	}
	assertReqErrCode(t, CreateRelease(db, &relDupPending, []uint{1}, now), http.StatusConflict)

	// 异人双签校验（uid==0、同 uid、trim+大小写同名）
	_, err := ApproveRelease(db, relZero.ID, []uint{1}, "审批人乙", 0, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_, err = ApproveRelease(db, relZero.ID, []uint{1}, "审批人乙", 701, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_, err = ApproveRelease(db, relZero.ID, []uint{1}, "chenkai", 799, now)
	assertReqErrCode(t, err, http.StatusBadRequest)

	// 5. 并发 10 协程核准同一解付单，仅允许成功 1 次
	var okCnt int64
	var failCnt int64
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := ApproveRelease(db, relZero.ID, []uint{1}, fmt.Sprintf("财务审批%d", idx+1), uint(800+idx), now)
			if err == nil {
				atomic.AddInt64(&okCnt, 1)
			} else {
				atomic.AddInt64(&failCnt, 1)
			}
		}(i)
	}
	wg.Wait()

	if okCnt != 1 || failCnt != 9 {
		t.Fatalf("concurrent approve release: expected 1 ok / 9 fail, got ok=%d fail=%d", okCnt, failCnt)
	}

	var gotCon WarrantyContract
	db.First(&gotCon, con.ID)
	if gotCon.Status != ContractStatusReleased || gotCon.RemainingYuan != 0 {
		t.Fatalf("contract after release: status=%s remaining=%.2f", gotCon.Status, gotCon.RemainingYuan)
	}
}

func TestUniqueKeyConflicts409(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.User{Base: model.Base{ID: 901}, Username: "u901", Name: "专工甲"}).Error

	r := setupRouter(db, &mw.Scope{UserID: 901, Role: "operator", PlantIDs: []uint{1}})
	now := time.Now().UTC()
	start := now.Add(-60 * 24 * time.Hour)
	expire := now.Add(-24 * time.Hour)
	inWarExpire := now.Add(60 * 24 * time.Hour)

	// 1. 重复合同号 409
	conBody := map[string]any{
		"plantId": 1, "contractNo": "CON-DUP-409", "equipName": "泵", "vendorName": "厂",
		"contractYuan": 100000, "retentionYuan": 5000, "startAt": start, "expireAt": inWarExpire,
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/contracts", conBody); w.Code != http.StatusOK {
		t.Fatalf("first contract status=%d body=%s", w.Code, w.Body.String())
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/contracts", conBody); w.Code != http.StatusConflict {
		t.Fatalf("dup contract status=%d want 409 body=%s", w.Code, w.Body.String())
	}

	var con WarrantyContract
	db.First(&con, "contract_no = ?", "CON-DUP-409")

	// 2. 重复故障单号 409
	defBody := map[string]any{
		"plantId": 1, "contractId": con.ID, "defectNo": "DEF-DUP-409",
		"severity": SeverityNormal, "faultDesc": "渗漏", "reportedAt": now.Add(-time.Hour),
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/defects", defBody); w.Code != http.StatusOK {
		t.Fatalf("first defect status=%d body=%s", w.Code, w.Body.String())
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/defects", defBody); w.Code != http.StatusConflict {
		t.Fatalf("dup defect status=%d want 409 body=%s", w.Code, w.Body.String())
	}

	var def WarrantyDefect
	db.First(&def, "defect_no = ?", "DEF-DUP-409")

	// 3. 重复扣款单号 409
	dedBody := map[string]any{
		"plantId": 1, "contractId": con.ID, "defectId": def.ID,
		"deductNo": "DED-DUP-409", "amountYuan": 1000, "reason": "违约",
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/deductions", dedBody); w.Code != http.StatusOK {
		t.Fatalf("first deduction status=%d body=%s", w.Code, w.Body.String())
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/deductions", dedBody); w.Code != http.StatusConflict {
		t.Fatalf("dup deduction status=%d want 409 body=%s", w.Code, w.Body.String())
	}

	// 4. 重复银行解付凭证号 409（跨两份已到期合同）
	cExp1 := seedContract(t, db, 1, "CON-EXP-U1", 100000, 5000, start, expire)
	cExp2 := seedContract(t, db, 1, "CON-EXP-U2", 100000, 5000, start, expire)
	relBody1 := map[string]any{
		"plantId": 1, "contractId": cExp1.ID, "releaseNo": "REL-U1", "bankVoucher": "BKV-UNIQUE-409",
	}
	relBody2 := map[string]any{
		"plantId": 1, "contractId": cExp2.ID, "releaseNo": "REL-U2", "bankVoucher": "BKV-UNIQUE-409",
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/releases", relBody1); w.Code != http.StatusOK {
		t.Fatalf("first release status=%d body=%s", w.Code, w.Body.String())
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t84-eam-warranty/releases", relBody2); w.Code != http.StatusConflict {
		t.Fatalf("dup bank voucher status=%d want 409 body=%s", w.Code, w.Body.String())
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 10}, OrgID: 1, Name: "东区水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 20}, OrgID: 2, Name: "西区水厂"}).Error

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}

	var conCnt, defCnt, dedCnt, relCnt int64
	db.Model(&WarrantyContract{}).Count(&conCnt)
	db.Model(&WarrantyDefect{}).Count(&defCnt)
	db.Model(&BondDeduction{}).Count(&dedCnt)
	db.Model(&BondReleaseReq{}).Count(&relCnt)
	if conCnt != 4 || defCnt != 4 || dedCnt != 4 || relCnt != 2 {
		t.Fatalf("unexpected demo counts: contracts=%d defects=%d deductions=%d releases=%d", conCnt, defCnt, dedCnt, relCnt)
	}

	// 软删除或移除一条合同后再次执行 PolishDemoData，Unscoped 查重保证不触发唯一键冲突且保持幂等
	if err := db.Where("contract_no = ?", "EW-CON-P10-01").Delete(&WarrantyContract{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after delete must be idempotent, got: %v", err)
	}
}

func TestCrossPlantAndCrossContractIsolation(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	c1 := seedContract(t, db, 1, "CON-ISO-1", 100000, 5000, now.Add(-48*time.Hour), now.Add(48*time.Hour))
	c2 := seedContract(t, db, 2, "CON-ISO-2", 100000, 5000, now.Add(-48*time.Hour), now.Add(48*time.Hour))
	d1 := seedDefect(t, db, 1, c1.ID, "DEF-ISO-1", now.Add(-time.Hour), now)
	c1b := seedContract(t, db, 1, "CON-ISO-1B", 100000, 5000, now.Add(-48*time.Hour), now.Add(48*time.Hour))

	// 厂站 1 权限不能对厂站 2 合同登记故障
	crossDef := WarrantyDefect{
		DefectNo: "DEF-CROSS-P", ContractID: c2.ID, PlantID: 1, Severity: SeverityNormal,
		FaultDesc: "跨厂故障", ReportedAt: &now, Reporter: "甲", ReporterUserID: 11,
	}
	if err := CreateDefect(db, &crossDef, []uint{1}, now); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross plant defect should return not found, got %v", err)
	}

	// 同厂站不同合同的故障单不能挂载到另一份合同发起扣款
	crossConDed := BondDeduction{
		DeductNo: "DED-CROSS-CON", ContractID: c1b.ID, DefectID: d1.ID, PlantID: 1,
		AmountYuan: 500, Reason: "跨合同扣款", Creator: "甲", CreatorUserID: 11,
	}
	assertReqErrCode(t, CreateDeduction(db, &crossConDed, []uint{1}), http.StatusBadRequest)
}

func TestT84AuditUIDZeroFailClosedChineseLengthAndReleaseVsDeductionConcurrency(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	start := now.Add(-30 * 24 * time.Hour)
	inWarExpire := now.Add(30 * 24 * time.Hour)
	expiredAt := now.Add(-time.Hour)

	// 1. sameActor 双侧 uid == 0 fail-closed
	if !sameActor(0, 101, "甲", "乙") || !sameActor(101, 0, "甲", "乙") || !sameActor(0, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed whenever either uid == 0")
	}

	// 2. 中文满字长 VARCHAR(64)/VARCHAR(128) 放行与超长 400
	zh64 := strings.Repeat("合", 64)
	zh65 := strings.Repeat("合", 65)
	zh128 := strings.Repeat("备", 128)
	zh129 := strings.Repeat("备", 129)

	assertReqErrCode(t, CreateContract(db, &WarrantyContract{
		ContractNo: zh65, PlantID: 1, EquipName: "泵组", VendorName: "厂商",
		ContractYuan: 100000, RetentionYuan: 5000, StartAt: &start, ExpireAt: &inWarExpire,
		Creator: "设备专工甲", CreatorUserID: 101,
	}, []uint{1}), http.StatusBadRequest)
	assertReqErrCode(t, CreateContract(db, &WarrantyContract{
		ContractNo: "CON-ZH-E129", PlantID: 1, EquipName: zh129, VendorName: "厂商",
		ContractYuan: 100000, RetentionYuan: 5000, StartAt: &start, ExpireAt: &inWarExpire,
		Creator: "设备专工甲", CreatorUserID: 101,
	}, []uint{1}), http.StatusBadRequest)
	assertReqErrCode(t, CreateContract(db, &WarrantyContract{
		ContractNo: "CON-ZH-V129", PlantID: 1, EquipName: "泵组", VendorName: zh129,
		ContractYuan: 100000, RetentionYuan: 5000, StartAt: &start, ExpireAt: &inWarExpire,
		Creator: "设备专工甲", CreatorUserID: 101,
	}, []uint{1}), http.StatusBadRequest)

	conZh := WarrantyContract{
		ContractNo: zh64, PlantID: 1, EquipName: zh128, VendorName: strings.Repeat("商", 128),
		ContractYuan: 100000, RetentionYuan: 5000, StartAt: &start, ExpireAt: &inWarExpire,
		Creator: "设备专工甲", CreatorUserID: 101,
	}
	if err := CreateContract(db, &conZh, []uint{1}); err != nil {
		t.Fatalf("full Chinese rune length contract should succeed, got: %v", err)
	}

	repAt := now.Add(-2 * 24 * time.Hour)
	assertReqErrCode(t, CreateDefect(db, &WarrantyDefect{
		DefectNo: zh65, ContractID: conZh.ID, PlantID: 1, Severity: SeverityMajor,
		FaultDesc: "密封渗漏", ReportedAt: &repAt, Reporter: "班长乙", ReporterUserID: 201,
	}, []uint{1}, now), http.StatusBadRequest)
	defZh := WarrantyDefect{
		DefectNo: strings.Repeat("障", 64), ContractID: conZh.ID, PlantID: 1, Severity: SeverityMajor,
		FaultDesc: "密封渗漏", ReportedAt: &repAt, Reporter: "班长乙", ReporterUserID: 201,
	}
	if err := CreateDefect(db, &defZh, []uint{1}, now); err != nil {
		t.Fatalf("64-rune Chinese defectNo should succeed, got: %v", err)
	}

	assertReqErrCode(t, CreateDeduction(db, &BondDeduction{
		DeductNo: zh65, ContractID: conZh.ID, DefectID: defZh.ID, PlantID: 1,
		AmountYuan: 1000, Reason: "超时违约", Creator: "班长乙", CreatorUserID: 201,
	}, []uint{1}), http.StatusBadRequest)
	dedZh := BondDeduction{
		DeductNo: strings.Repeat("扣", 64), ContractID: conZh.ID, DefectID: defZh.ID, PlantID: 1,
		AmountYuan: 1000, Reason: "超时违约", Creator: "班长乙", CreatorUserID: 201,
	}
	if err := CreateDeduction(db, &dedZh, []uint{1}); err != nil {
		t.Fatalf("64-rune Chinese deductNo should succeed, got: %v", err)
	}

	// 历史数据 reporter_user_id == 0 / creator_user_id == 0 时，双签验收/审批/驳回全部 fail-closed 拦截
	_ = db.Model(&WarrantyDefect{}).Where("id = ?", defZh.ID).Update("reporter_user_id", 0).Error
	_, err := VerifyDefect(db, defZh.ID, []uint{1}, "科长丙", 301, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_ = db.Model(&WarrantyDefect{}).Where("id = ?", defZh.ID).Update("reporter_user_id", 201).Error
	if _, err := VerifyDefect(db, defZh.ID, []uint{1}, "科长丙", 301, now); err != nil {
		t.Fatal(err)
	}

	_ = db.Model(&BondDeduction{}).Where("id = ?", dedZh.ID).Update("creator_user_id", 0).Error
	_, err = ApproveDeduction(db, dedZh.ID, []uint{1}, "财务丁", 401, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_, err = RejectDeduction(db, dedZh.ID, []uint{1}, "财务丁", 401, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_ = db.Model(&BondDeduction{}).Where("id = ?", dedZh.ID).Update("creator_user_id", 201).Error
	if _, err := ApproveDeduction(db, dedZh.ID, []uint{1}, "财务丁", 401, now); err != nil {
		t.Fatal(err)
	}

	// 已到期合同验证解付单满 64 汉字放行、65 汉字拒绝，以及解付单 creator_user_id == 0 fail-closed
	conExpZh := seedContract(t, db, 1, "CON-EXP-ZH", 100000, 5000, start, expiredAt)
	assertReqErrCode(t, CreateRelease(db, &BondReleaseReq{
		ReleaseNo: zh65, ContractID: conExpZh.ID, PlantID: 1, BankVoucher: "BKV-OK",
		Creator: "专工甲", CreatorUserID: 101,
	}, []uint{1}, now), http.StatusBadRequest)
	assertReqErrCode(t, CreateRelease(db, &BondReleaseReq{
		ReleaseNo: "REL-OK", ContractID: conExpZh.ID, PlantID: 1, BankVoucher: zh65,
		Creator: "专工甲", CreatorUserID: 101,
	}, []uint{1}, now), http.StatusBadRequest)
	relZh := BondReleaseReq{
		ReleaseNo: strings.Repeat("解", 64), ContractID: conExpZh.ID, PlantID: 1,
		BankVoucher: strings.Repeat("凭", 64), Creator: "专工甲", CreatorUserID: 101,
	}
	if err := CreateRelease(db, &relZh, []uint{1}, now); err != nil {
		t.Fatalf("64-rune releaseNo and bankVoucher should succeed, got: %v", err)
	}
	_ = db.Model(&BondReleaseReq{}).Where("id = ?", relZh.ID).Update("creator_user_id", 0).Error
	_, err = ApproveRelease(db, relZh.ID, []uint{1}, "财务丁", 401, now)
	assertReqErrCode(t, err, http.StatusBadRequest)
	_, err = RejectRelease(db, relZh.ID, []uint{1}, "财务丁", 401, now)
	assertReqErrCode(t, err, http.StatusBadRequest)

	// 3. 并发门禁：ApproveRelease 与 CreateDeduction 并发竞争时严禁在存在待核定扣款单的情况下结清解付合同
	for round := 0; round < 8; round++ {
		conRace := seedContract(t, db, 1, fmt.Sprintf("CON-REL-DED-RACE-%d", round), 100000, 5000, start, inWarExpire)
		defRace := seedDefect(t, db, 1, conRace.ID, fmt.Sprintf("DEF-REL-DED-RACE-%d", round), repAt, now)
		if _, err := VerifyDefect(db, defRace.ID, []uint{1}, "科长丙", 301, now); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&WarrantyContract{}).Where("id = ?", conRace.ID).Update("expire_at", expiredAt).Error; err != nil {
			t.Fatal(err)
		}
		relRace := BondReleaseReq{
			ReleaseNo: fmt.Sprintf("REL-RACE-%d", round), ContractID: conRace.ID, PlantID: 1,
			BankVoucher: fmt.Sprintf("BKV-RACE-%d", round), Creator: "专工甲", CreatorUserID: 101,
		}
		if err := CreateRelease(db, &relRace, []uint{1}, now); err != nil {
			t.Fatal(err)
		}

		gate := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func(r int, relID uint) {
			defer wg.Done()
			<-gate
			_, _ = ApproveRelease(db, relID, []uint{1}, "财务丁", 401, now)
		}(round, relRace.ID)
		go func(r int, cID, dID uint) {
			defer wg.Done()
			<-gate
			ded := BondDeduction{
				DeductNo: fmt.Sprintf("DED-RACE-GATE-%d", r), ContractID: cID, DefectID: dID, PlantID: 1,
				AmountYuan: 2000, Reason: "并发追补违约扣款", Creator: "班长乙", CreatorUserID: 201,
			}
			_ = CreateDeduction(db, &ded, []uint{1})
		}(round, conRace.ID, defRace.ID)
		close(gate)
		wg.Wait()

		var finalCon WarrantyContract
		if err := db.First(&finalCon, conRace.ID).Error; err != nil {
			t.Fatal(err)
		}
		var pendingDedCnt int64
		db.Model(&BondDeduction{}).Where("contract_id = ? AND status = ?", conRace.ID, DeductStatusPending).Count(&pendingDedCnt)
		if finalCon.Status == ContractStatusReleased && pendingDedCnt > 0 {
			t.Fatalf("round %d: invariant violated! contract released while %d pending deduction exists", round, pendingDedCnt)
		}
	}

	// 4. 验证事务内无前置无锁 probe，且 openCnt / openDefects / pendingDeducts 均走 FOR UPDATE 当前读
	lockDB := testDB(t)
	var mutatingInTx atomic.Bool
	_ = lockDB.Callback().Create().Before("gorm:create").Register("t84:ew_mark_create", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			mutatingInTx.Store(true)
		}
	})
	_ = lockDB.Callback().Update().Before("gorm:update").Register("t84:ew_mark_update", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			mutatingInTx.Store(true)
		}
	})
	_ = lockDB.Callback().Query().Before("gorm:query").Register("t84:ew_check_for_update", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); !inTx {
			return
		}
		c, ok := tx.Statement.Clauses["FOR"]
		if !ok {
			if mutatingInTx.Load() && tx.Statement.ReflectValue.Kind() == reflect.Struct {
				return
			}
			t.Errorf("unlocked SELECT/COUNT inside transaction on table %s", tx.Statement.Table)
			return
		}
		if lk, ok := c.Expression.(clause.Locking); !ok || lk.Strength != "UPDATE" {
			t.Errorf("expected FOR UPDATE inside transaction on table %s, got %+v", tx.Statement.Table, c.Expression)
		}
	})

	lCon := seedContract(t, lockDB, 1, "CON-AST-LOCK", 200000, 10000, start, inWarExpire)
	mutatingInTx.Store(false)
	lDef := seedDefect(t, lockDB, 1, lCon.ID, "DEF-AST-LOCK", repAt, now)
	lDed1 := BondDeduction{
		DeductNo: "DED-AST-1", ContractID: lCon.ID, DefectID: lDef.ID, PlantID: 1,
		AmountYuan: 1000, Reason: "锁序校验1", Creator: "班长乙", CreatorUserID: 201,
	}
	mutatingInTx.Store(false)
	if err := CreateDeduction(lockDB, &lDed1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	lDed2 := BondDeduction{
		DeductNo: "DED-AST-2", ContractID: lCon.ID, DefectID: lDef.ID, PlantID: 1,
		AmountYuan: 1000, Reason: "锁序校验2", Creator: "班长乙", CreatorUserID: 201,
	}
	mutatingInTx.Store(false)
	if err := CreateDeduction(lockDB, &lDed2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := ApproveDeduction(lockDB, lDed1.ID, []uint{1}, "财务丁", 401, now); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := RejectDeduction(lockDB, lDed2.ID, []uint{1}, "财务丁", 401, now); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := VerifyDefect(lockDB, lDef.ID, []uint{1}, "科长丙", 301, now); err != nil {
		t.Fatal(err)
	}
	_ = lockDB.Model(&WarrantyContract{}).Where("id = ?", lCon.ID).Update("expire_at", expiredAt).Error
	lRel1 := BondReleaseReq{
		ReleaseNo: "REL-AST-1", ContractID: lCon.ID, PlantID: 1, BankVoucher: "BKV-AST-1",
		Creator: "专工甲", CreatorUserID: 101,
	}
	mutatingInTx.Store(false)
	if err := CreateRelease(lockDB, &lRel1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := RejectRelease(lockDB, lRel1.ID, []uint{1}, "财务丁", 401, now); err != nil {
		t.Fatal(err)
	}
	lRel2 := BondReleaseReq{
		ReleaseNo: "REL-AST-2", ContractID: lCon.ID, PlantID: 1, BankVoucher: "BKV-AST-2",
		Creator: "专工甲", CreatorUserID: 101,
	}
	mutatingInTx.Store(false)
	if err := CreateRelease(lockDB, &lRel2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := ApproveRelease(lockDB, lRel2.ID, []uint{1}, "财务丁", 401, now); err != nil {
		t.Fatal(err)
	}
}
