package dataarch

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
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:dataarch_%s_%d?mode=memory&cache=shared", name, testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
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

func seedExpiredBatch(t *testing.T, db *gorm.DB, plantID uint, batchNo string) ArchiveBatch {
	t.Helper()
	now := time.Now().UTC()
	arch := now.AddDate(-2, 0, 0)
	ret := arch.Add(time.Duration(MinDaysInternal)*24*time.Hour + 24*time.Hour)
	b := ArchiveBatch{
		PlantID:       plantID,
		BatchNo:       batchNo,
		DatasetName:   "到期测试归档包-" + batchNo,
		DataDomain:    DomainHotline,
		SecLevel:      SecLevelInternal,
		RecordCount:   12000,
		SizeMB:        256.5,
		ArchivedAt:    &arch,
		RetainUntil:   &ret,
		Creator:       "归档员甲",
		CreatorUserID: 101,
	}
	if err := CreateBatch(db, &b, []uint{plantID}, now); err != nil {
		t.Fatalf("seedExpiredBatch failed: %v", err)
	}
	return b
}

func seedActiveBatch(t *testing.T, db *gorm.DB, plantID uint, batchNo string) ArchiveBatch {
	t.Helper()
	now := time.Now().UTC()
	arch := now.Add(-24 * time.Hour)
	ret := arch.Add(time.Duration(MinDaysControlled)*24*time.Hour + 24*time.Hour)
	b := ArchiveBatch{
		PlantID:       plantID,
		BatchNo:       batchNo,
		DatasetName:   "保护期内归档包-" + batchNo,
		DataDomain:    DomainQualityCMA,
		SecLevel:      SecLevelControlled,
		RecordCount:   8500,
		SizeMB:        128.4,
		ArchivedAt:    &arch,
		RetainUntil:   &ret,
		Creator:       "归档员甲",
		CreatorUserID: 101,
	}
	if err := CreateBatch(db, &b, []uint{plantID}, now); err != nil {
		t.Fatalf("seedActiveBatch failed: %v", err)
	}
	return b
}

func newRouter(db *gorm.DB, getScope func() *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := getScope(); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group(""), db)
	return r
}

func TestPlantScopeEmptyListAndEmptyPlantIDsWrite403(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "操作员甲"})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "op12", Name: "审批员乙"})

	var currentScope *mw.Scope
	r := newRouter(db, func() *mw.Scope { return currentScope })

	// 1. 无数据时 4 个列表接口均返回空切片 [] 而非 null
	currentScope = &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}
	for _, ep := range []string{"/batches", "/holds", "/destroys", "/certs"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ep, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) || strings.Contains(w.Body.String(), `"list":null`) {
			t.Fatalf("%s must return empty slice [], got: %s", ep, w.Body.String())
		}
	}

	b1 := seedExpiredBatch(t, db, 1, "BAT-P1")
	_ = seedExpiredBatch(t, db, 2, "BAT-P2")

	// 2. 缺失 scope / 空 PlantIDs 写入一律 403（且 PUT 入口在空 PlantIDs 时即使无 actor 也优先返 403）
	now := time.Now().UTC()
	archStr := now.AddDate(-2, 0, 0).Format(time.RFC3339)
	retStr := now.AddDate(1, 0, 0).Format(time.RFC3339)
	batchPayload := fmt.Sprintf(`{"plantId":1,"batchNo":"BAT-DENY","dataDomain":"供水SCADA","secLevel":"内部","recordCount":10,"sizeMb":1.2,"archivedAt":"%s","retainUntil":"%s"}`, archStr, retStr)

	cases := []struct {
		name   string
		method string
		url    string
		body   string
		scope  *mw.Scope
		want   int
	}{
		{"缺失scope读403", http.MethodGet, "/batches", "", nil, http.StatusForbidden},
		{"缺失scope写批次403", http.MethodPost, "/batches", batchPayload, nil, http.StatusForbidden},
		{"空PlantIDs写批次403", http.MethodPost, "/batches", batchPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"nilPlantIDs写批次403", http.MethodPost, "/batches", batchPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: nil}, http.StatusForbidden},
		{"空PlantIDs写冻结403", http.MethodPost, "/holds", fmt.Sprintf(`{"plantId":1,"batchId":%d,"holdNo":"H-E","caseNo":"C-1","reason":"审计"}`, b1.ID), &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs写销毁403", http.MethodPost, "/destroys", fmt.Sprintf(`{"plantId":1,"batchId":%d,"reqNo":"R-E","method":"密码擦除"}`, b1.ID), &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs解除冻结优先403即使uid为0", http.MethodPut, "/holds/1/release", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs核准销毁优先403即使uid为0", http.MethodPut, "/destroys/1/approve", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs驳回销毁优先403即使uid为0", http.MethodPut, "/destroys/1/reject", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs显式查plantId403", http.MethodGet, "/batches?plantId=1", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"跨厂查询403", http.MethodGet, "/batches?plantId=2", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
		{"跨厂写批次403", http.MethodPost, "/batches", strings.Replace(batchPayload, `"plantId":1`, `"plantId":2`, 1), &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
	}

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

	// 3. 非 admin 空 PlantIDs 列表查询返回 200 空切片且不泄露数据
	for _, sc := range []*mw.Scope{
		{UserID: 11, Role: "operator", PlantIDs: []uint{}},
		{UserID: 11, Role: "operator", PlantIDs: nil},
	} {
		currentScope = sc
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/batches", nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) || strings.Contains(w.Body.String(), "BAT-P1") {
			t.Fatalf("empty scope query failed: status=%d body=%s", w.Code, w.Body.String())
		}
	}

	// 4. 跨厂外键必须拦截（厂站 2 不能引用厂站 1 的 batchId）
	if err := CreateLegalHold(db, &LegalHold{
		PlantID:      2,
		BatchID:      b1.ID,
		HoldNo:       "HOLD-CROSS-1",
		CaseNo:       "CASE-X",
		Reason:       "跨厂越权冻结",
		Issuer:       "法务员",
		IssuerUserID: 11,
	}, []uint{2}, now); err == nil {
		t.Fatal("cross-plant legal hold must fail")
	}
	if err := CreateDestroyRequest(db, &DestroyRequest{
		PlantID:       2,
		BatchID:       b1.ID,
		ReqNo:         "REQ-CROSS-1",
		Method:        MethodOverwrite,
		Creator:       "归档员",
		CreatorUserID: 11,
	}, []uint{2}, now); err == nil {
		t.Fatal("cross-plant destroy request must fail")
	}

	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope must deny")
	}
}

func TestPutWriteReadbackIgnoresInvalidPlantIdQuery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 21}, Username: "u21", Name: "发起人甲"})
	db.Create(&model.User{Base: model.Base{ID: 22}, Username: "u22", Name: "审批人乙"})

	var currentScope *mw.Scope
	r := newRouter(db, func() *mw.Scope { return currentScope })

	now := time.Now().UTC()
	b1 := seedExpiredBatch(t, db, 1, "BAT-RB-1")
	b2 := seedExpiredBatch(t, db, 1, "BAT-RB-2")

	// 准备冻结单，测试 PUT /holds/:id/release?plantId=abc 写后回读不调 h.query
	h1 := LegalHold{
		PlantID:      1,
		BatchID:      b1.ID,
		HoldNo:       "HOLD-RB-1",
		CaseNo:       "CASE-RB-1",
		Reason:       "审计保全",
		Issuer:       "发起人甲",
		IssuerUserID: 21,
	}
	if err := CreateLegalHold(db, &h1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	currentScope = &mw.Scope{UserID: 22, Role: "operator", PlantIDs: []uint{1}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/holds/%d/release?plantId=abc", h1.ID), strings.NewReader(`{"releaseNote":"审计已结案"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), HoldStatusReleased) {
		t.Fatalf("release hold with ?plantId=abc must succeed, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 准备销毁申请 1 -> 驳回 ?plantId=abc
	dr1 := DestroyRequest{
		PlantID:       1,
		BatchID:       b1.ID,
		ReqNo:         "REQ-RB-REJ",
		Method:        MethodCryptoErase,
		Creator:       "发起人甲",
		CreatorUserID: 21,
	}
	if err := CreateDestroyRequest(db, &dr1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/destroys/%d/reject?plantId=abc", dr1.ID), strings.NewReader(`{"reviewNote":"暂缓清理"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), DestroyStatusRejected) {
		t.Fatalf("reject destroy with ?plantId=abc must succeed, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 准备销毁申请 2 -> 核准 ?plantId=abc
	dr2 := DestroyRequest{
		PlantID:       1,
		BatchID:       b2.ID,
		ReqNo:         "REQ-RB-APP",
		Method:        MethodDegauss,
		Creator:       "发起人甲",
		CreatorUserID: 21,
	}
	if err := CreateDestroyRequest(db, &dr2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/destroys/%d/approve?plantId=abc", dr2.ID), strings.NewReader(`{"reviewNote":"同意销毁"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), DestroyStatusApproved) || !strings.Contains(w.Body.String(), "DA-CERT-") {
		t.Fatalf("approve destroy with ?plantId=abc must succeed and return cert, got status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestRetentionMinimumDaysNumericAndFutureTimeGates(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	arch := now.AddDate(-1, 0, 0)

	// 1. 分级最短留存天数门禁（涉密>=1825, 受控>=1095, 内部>=365）
	shortCases := []struct {
		name  string
		level string
		days  int
		ok    bool
	}{
		{"涉密1824天拒绝", SecLevelSecret, 1824, false},
		{"涉密1825天通过", SecLevelSecret, 1825, true},
		{"受控1094天拒绝", SecLevelControlled, 1094, false},
		{"受控1095天通过", SecLevelControlled, 1095, true},
		{"内部364天拒绝", SecLevelInternal, 364, false},
		{"内部365天通过", SecLevelInternal, 365, true},
	}
	for i, tc := range shortCases {
		ret := arch.Add(time.Duration(tc.days) * 24 * time.Hour)
		b := ArchiveBatch{
			PlantID:       1,
			BatchNo:       fmt.Sprintf("BAT-MIN-%d", i),
			DataDomain:    DomainGovReport,
			SecLevel:      tc.level,
			RecordCount:   500,
			SizeMB:        12.345,
			ArchivedAt:    &arch,
			RetainUntil:   &ret,
			Creator:       "归档员",
			CreatorUserID: 301,
		}
		err := CreateBatch(db, &b, []uint{1}, now)
		if tc.ok && err != nil {
			t.Fatalf("%s expected ok, got err=%v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("%s expected failure, got nil", tc.name)
		}
		if tc.ok && b.SizeMB != 12.35 {
			t.Fatalf("expected Round2 sizeMb=12.35, got %v", b.SizeMB)
		}
	}

	// 2. retain_until <= archived_at 拒绝
	retEq := arch
	if err := CreateBatch(db, &ArchiveBatch{
		PlantID: 1, BatchNo: "BAT-EQ", DataDomain: DomainHotline, SecLevel: SecLevelInternal,
		RecordCount: 10, SizeMB: 1.0, ArchivedAt: &arch, RetainUntil: &retEq, Creator: "归档员", CreatorUserID: 301,
	}, []uint{1}, now); err == nil {
		t.Fatal("retain_until <= archived_at must fail")
	}

	// 3. SizeMB 数值安全：NaN / Inf / <=0 / Round2 后 <=0 (如 0.004) 均拒绝
	validRet := arch.Add(time.Duration(MinDaysInternal+1) * 24 * time.Hour)
	for i, badSize := range []float64{0, -5, 0.004, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := CreateBatch(db, &ArchiveBatch{
			PlantID: 1, BatchNo: fmt.Sprintf("BAT-BADSIZE-%d", i), DataDomain: DomainHotline, SecLevel: SecLevelInternal,
			RecordCount: 10, SizeMB: badSize, ArchivedAt: &arch, RetainUntil: &validRet, Creator: "归档员", CreatorUserID: 301,
		}, []uint{1}, now); err == nil {
			t.Fatalf("bad sizeMb=%v must fail", badSize)
		}
	}

	// 4. 未来 archived_at 与 issued_at (> now + 1m) 拒绝
	futureArch := now.Add(5 * time.Minute)
	futureRet := futureArch.Add(time.Duration(MinDaysInternal+10) * 24 * time.Hour)
	if err := CreateBatch(db, &ArchiveBatch{
		PlantID: 1, BatchNo: "BAT-FUT", DataDomain: DomainSupplySCADA, SecLevel: SecLevelInternal,
		RecordCount: 10, SizeMB: 5.5, ArchivedAt: &futureArch, RetainUntil: &futureRet, Creator: "归档员", CreatorUserID: 301,
	}, []uint{1}, now); err == nil {
		t.Fatal("future archived_at must fail")
	}

	bValid := seedActiveBatch(t, db, 1, "BAT-FUT-HOLD")
	futureIssued := now.Add(5 * time.Minute)
	if err := CreateLegalHold(db, &LegalHold{
		PlantID: 1, BatchID: bValid.ID, HoldNo: "HOLD-FUT", CaseNo: "C-FUT", Reason: "未来冻结",
		IssuedAt: &futureIssued, Issuer: "法务员", IssuerUserID: 302,
	}, []uint{1}, now); err == nil {
		t.Fatal("future issued_at must fail")
	}

	// 5. 留存期未满禁止提交销毁申请
	if err := CreateDestroyRequest(db, &DestroyRequest{
		PlantID: 1, BatchID: bValid.ID, ReqNo: "REQ-UNEXPIRED", Method: MethodCryptoErase,
		Creator: "归档员", CreatorUserID: 301,
	}, []uint{1}, now); err == nil {
		t.Fatal("unexpired batch must reject destroy request")
	}
}

func TestLegalHoldBlocksDestroyAndMultiHoldReleaseLogic(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	b := seedExpiredBatch(t, db, 1, "BAT-HOLD-MULTI")

	// 1. 施加第 1 条司法保全冻结单，批次变为 司法保全冻结
	h1 := LegalHold{
		PlantID: 1, BatchID: b.ID, HoldNo: "HOLD-M-1", CaseNo: "CASE-001", Reason: "审计核查一",
		Issuer: "法务甲", IssuerUserID: 401,
	}
	if err := CreateLegalHold(db, &h1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var gotB ArchiveBatch
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusFrozen {
		t.Fatalf("expected batch frozen, got %s", gotB.Status)
	}

	// 2. 司法保全冻结状态拦截销毁申请
	if err := CreateDestroyRequest(db, &DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-WHILE-FROZEN", Method: MethodOverwrite,
		Creator: "归档员", CreatorUserID: 402,
	}, []uint{1}, now); err == nil {
		t.Fatal("frozen batch must block destroy request")
	}

	// 3. 叠加第 2 条冻结单
	h2 := LegalHold{
		PlantID: 1, BatchID: b.ID, HoldNo: "HOLD-M-2", CaseNo: "CASE-002", Reason: "法院保全二",
		Issuer: "法务甲", IssuerUserID: 401,
	}
	if err := CreateLegalHold(db, &h2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 4. 解除第 1 条冻结单后，因仍有第 2 条生效冻结单，批次必须保持 司法保全冻结
	if _, err := ReleaseLegalHold(db, h1.ID, []uint{1}, "法务主管乙", 403, "核查一结案", now); err != nil {
		t.Fatal(err)
	}
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusFrozen {
		t.Fatalf("batch must remain frozen while second hold is active, got %s", gotB.Status)
	}
	// 仍拦截销毁申请
	if err := CreateDestroyRequest(db, &DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-STILL-FROZEN", Method: MethodOverwrite,
		Creator: "归档员", CreatorUserID: 402,
	}, []uint{1}, now); err == nil {
		t.Fatal("batch with remaining active hold must still block destroy request")
	}

	// 5. 解除第 2 条冻结单后，无任何生效冻结单，批次恢复为 留存保护中
	if _, err := ReleaseLegalHold(db, h2.ID, []uint{1}, "法务主管乙", 403, "保全二裁定解除", now); err != nil {
		t.Fatal(err)
	}
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusProtected {
		t.Fatalf("batch should recover to protected after all holds released, got %s", gotB.Status)
	}

	// 6. 此时允许提交销毁申请；若提交后再次冻结，则核准销毁也必须被冻结单拦截
	dr := DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-AFTER-UNFREEZE", Method: MethodDegauss,
		Creator: "归档员", CreatorUserID: 402,
	}
	if err := CreateDestroyRequest(db, &dr, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusPendingDestroy {
		t.Fatalf("expected batch pending destroy, got %s", gotB.Status)
	}

	// 同批次已有待审批销毁单，重复提交必须被拦截
	if err := CreateDestroyRequest(db, &DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-DUP-PENDING", Method: MethodOverwrite,
		Creator: "归档员", CreatorUserID: 402,
	}, []uint{1}, now); err == nil {
		t.Fatal("duplicate pending destroy request for same batch must fail")
	}

	// 待审批期间突降司法保全冻结 -> 批次变为司法保全冻结，审批必须被拦截
	h3 := LegalHold{
		PlantID: 1, BatchID: b.ID, HoldNo: "HOLD-M-3", CaseNo: "CASE-003", Reason: "紧急司法保全",
		Issuer: "法务甲", IssuerUserID: 401,
	}
	if err := CreateLegalHold(db, &h3, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, "安全主管丙", 405, "核准", now); err == nil {
		t.Fatal("approve destroy must fail when active hold exists")
	}
}

func TestDualSignActorChecks(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	b := seedExpiredBatch(t, db, 1, "BAT-DUAL-01")

	// 1. 解除冻结异人双签：拒绝 uid==0、同 uid、trim+忽略大小写同名
	hold := LegalHold{
		PlantID: 1, BatchID: b.ID, HoldNo: "HOLD-DUAL-01", CaseNo: "CASE-D1", Reason: "双签测试",
		Issuer: "AliceChen", IssuerUserID: 501,
	}
	if err := CreateLegalHold(db, &hold, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ReleaseLegalHold(db, hold.ID, []uint{1}, "Other", 0, "解除", now); err == nil {
		t.Fatal("release with uid=0 must fail")
	}
	if _, err := ReleaseLegalHold(db, hold.ID, []uint{1}, "Other", 501, "解除", now); err == nil {
		t.Fatal("release with same userID must fail")
	}
	if _, err := ReleaseLegalHold(db, hold.ID, []uint{1}, "  alicechen ", 502, "解除", now); err == nil {
		t.Fatal("release with case-insensitive trimmed same name must fail")
	}
	if _, err := ReleaseLegalHold(db, hold.ID, []uint{1}, "BobLin", 502, "解除通过", now); err != nil {
		t.Fatalf("different actor release should succeed, got %v", err)
	}

	// 2. 销毁申请核准与驳回异人双签：拒绝 uid==0、同 uid、trim+忽略大小写同名
	dr := DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-DUAL-01", Method: MethodCryptoErase,
		Creator: "DavidWu", CreatorUserID: 511,
	}
	if err := CreateDestroyRequest(db, &dr, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, "Other", 0, "核准", now); err == nil {
		t.Fatal("approve with uid=0 must fail")
	}
	if _, _, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, "Other", 511, "核准", now); err == nil {
		t.Fatal("approve with same userID must fail")
	}
	if _, _, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, " davidwu  ", 512, "核准", now); err == nil {
		t.Fatal("approve with case-insensitive trimmed same name must fail")
	}
	if _, err := RejectDestroyRequest(db, dr.ID, []uint{1}, "Other", 0, "驳回", now); err == nil {
		t.Fatal("reject with uid=0 must fail")
	}
	if _, err := RejectDestroyRequest(db, dr.ID, []uint{1}, "  DAVIDWU ", 512, "驳回", now); err == nil {
		t.Fatal("reject with case-insensitive trimmed same name must fail")
	}
	// 审批前将 retain_until 回调至未来（模拟篡改/时钟回拨），审批二次校验留存期必须拦截
	futureRet := now.Add(48 * time.Hour)
	db.Model(&ArchiveBatch{}).Where("id = ?", b.ID).Update("retain_until", &futureRet)
	if _, _, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, "EvaZhou", 513, "核准", now); err == nil {
		t.Fatal("approve must re-check retain_until expiration under row lock")
	}
}

func TestConcurrentApproveDestroyIssuesSingleCert(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	b := seedExpiredBatch(t, db, 1, "BAT-RACE-CERT")

	dr := DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-RACE-CERT", Method: MethodDegauss,
		Creator: "申请人甲", CreatorUserID: 601,
	}
	if err := CreateDestroyRequest(db, &dr, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, cert, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, fmt.Sprintf("审批人-%d", i), uint(700+i), "核准销毁", now); err == nil && cert != nil {
				okCount.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 approval success, got %d", okCount.Load())
	}

	var gotB ArchiveBatch
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusDestroyed {
		t.Fatalf("expected batch destroyed, got %s", gotB.Status)
	}

	var certs []DestroyCert
	db.Where("batch_id = ?", b.ID).Find(&certs)
	if len(certs) != 1 {
		t.Fatalf("expected exactly 1 DestroyCert, got %d", len(certs))
	}
	if len(certs[0].DigestSHA256) != 64 || certs[0].ReqID != dr.ID || certs[0].BatchID != b.ID {
		t.Fatalf("invalid issued cert: %+v", certs[0])
	}
}

func TestConcurrentHoldAndApproveRaceNoDeadlockAndConsistentState(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	for round := 0; round < 8; round++ {
		b := seedExpiredBatch(t, db, 1, fmt.Sprintf("BAT-CONC-%d", round))
		dr := DestroyRequest{
			PlantID: 1, BatchID: b.ID, ReqNo: fmt.Sprintf("REQ-CONC-%d", round), Method: MethodOverwrite,
			Creator: "申请人甲", CreatorUserID: 801,
		}
		if err := CreateDestroyRequest(db, &dr, []uint{1}, now); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var holdErr, approveErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			holdErr = CreateLegalHold(db, &LegalHold{
				PlantID: 1, BatchID: b.ID, HoldNo: fmt.Sprintf("HOLD-CONC-%d", round),
				CaseNo: fmt.Sprintf("CASE-CONC-%d", round), Reason: "并发司法保全",
				Issuer: "法务员丙", IssuerUserID: 802,
			}, []uint{1}, now)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, _, approveErr = ApproveDestroyRequest(db, dr.ID, []uint{1}, "审批人丁", 803, "并发核准销毁", now)
		}()
		close(start)
		wg.Wait()

		// 两者严禁同时成功，必须严格互斥
		if holdErr == nil && approveErr == nil {
			t.Fatalf("round %d: hold and approve must not both succeed!", round)
		}
		if holdErr != nil && approveErr != nil {
			t.Fatalf("round %d: one of hold/approve should succeed, holdErr=%v approveErr=%v", round, holdErr, approveErr)
		}

		var gotB ArchiveBatch
		var certCount int64
		var holdCount int64
		db.First(&gotB, b.ID)
		db.Model(&DestroyCert{}).Where("batch_id = ?", b.ID).Count(&certCount)
		db.Model(&LegalHold{}).Where("batch_id = ? AND status = ?", b.ID, HoldStatusActive).Count(&holdCount)

		if approveErr == nil {
			if gotB.Status != BatchStatusDestroyed || certCount != 1 || holdCount != 0 {
				t.Fatalf("round %d approve won but inconsistent: status=%s certs=%d holds=%d", round, gotB.Status, certCount, holdCount)
			}
		} else {
			if gotB.Status != BatchStatusFrozen || certCount != 0 || holdCount != 1 {
				t.Fatalf("round %d hold won but inconsistent: status=%s certs=%d holds=%d", round, gotB.Status, certCount, holdCount)
			}
		}
	}
}

func TestUniqueConflict409AndDTOPreventsForgery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 91}, Username: "u91", Name: "真实归档人"})
	sc := &mw.Scope{UserID: 91, Role: "operator", PlantIDs: []uint{1}}
	r := newRouter(db, func() *mw.Scope { return sc })

	now := time.Now().UTC()
	arch := now.AddDate(-2, 0, 0).Format(time.RFC3339)
	ret := now.AddDate(-1, 0, 10).Format(time.RFC3339)

	// 1. 创建批次时伪造 status/creator/creatorUserId，必须被 DTO 忽略并由服务端覆写
	body1, _ := json.Marshal(map[string]any{
		"plantId":       1,
		"batchNo":       "BAT-UNIQ-01",
		"datasetName":   "防伪造测试包",
		"dataDomain":    DomainFinanceBill,
		"secLevel":      SecLevelInternal,
		"recordCount":   100,
		"sizeMb":        20.5,
		"archivedAt":    arch,
		"retainUntil":   ret,
		"status":        BatchStatusDestroyed,
		"creator":       "伪造人",
		"creatorUserId": 999,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/batches", bytes.NewReader(body1))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create batch failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var savedBatch ArchiveBatch
	db.Where("batch_no = ?", "BAT-UNIQ-01").First(&savedBatch)
	if savedBatch.Status != BatchStatusProtected || savedBatch.Creator != "真实归档人" || savedBatch.CreatorUserID != 91 {
		t.Fatalf("forged batch fields were not ignored: %+v", savedBatch)
	}

	// 2. 重复 batchNo 返回 409 Conflict
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/batches", bytes.NewReader(body1))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate batchNo must return 409, got %d body=%s", w.Code, w.Body.String())
	}

	// 3. 重复 holdNo 返回 409 Conflict
	holdBody, _ := json.Marshal(map[string]any{
		"plantId": 1, "batchId": savedBatch.ID, "holdNo": "HOLD-UNIQ-01",
		"caseNo": "C-U1", "reason": "唯一测试", "status": HoldStatusReleased, "issuer": "伪造法务",
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/holds", bytes.NewReader(holdBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create hold failed: status=%d body=%s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/holds", bytes.NewReader(holdBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate holdNo must return 409, got %d body=%s", w.Code, w.Body.String())
	}

	// 4. 解冻后测试重复 reqNo 返回 409 Conflict
	var hSaved LegalHold
	db.Where("hold_no = ?", "HOLD-UNIQ-01").First(&hSaved)
	if hSaved.Status != HoldStatusActive || hSaved.Issuer != "真实归档人" || hSaved.IssuerUserID != 91 {
		t.Fatalf("forged hold fields were not ignored: %+v", hSaved)
	}
	if _, err := ReleaseLegalHold(db, hSaved.ID, []uint{1}, "法务主管", 92, "解除", now); err != nil {
		t.Fatal(err)
	}

	b2 := seedExpiredBatch(t, db, 1, "BAT-UNIQ-02")
	reqBody1, _ := json.Marshal(map[string]any{
		"plantId": 1, "batchId": savedBatch.ID, "reqNo": "REQ-UNIQ-01", "method": MethodCryptoErase,
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/destroys", bytes.NewReader(reqBody1))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create destroy failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 不同批次使用相同 reqNo 必须返 409 Conflict
	reqBody2, _ := json.Marshal(map[string]any{
		"plantId": 1, "batchId": b2.ID, "reqNo": "REQ-UNIQ-01", "method": MethodCryptoErase,
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/destroys", bytes.NewReader(reqBody2))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate reqNo must return 409, got %d body=%s", w.Code, w.Body.String())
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
	models := []any{&ArchiveBatch{}, &LegalHold{}, &DestroyRequest{}, &DestroyCert{}}
	counts1 := make([]int64, len(models))
	for i, m := range models {
		db.Model(m).Count(&counts1[i])
		if counts1[i] == 0 {
			t.Fatalf("expected seeded demo rows for %T", m)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range models {
		var c int64
		db.Model(m).Count(&c)
		if c != counts1[i] {
			t.Fatalf("non-idempotent demo data for %T: first=%d second=%d", m, counts1[i], c)
		}
	}

	// 删除首厂并新增厂站后重跑，验证按真实 p.ID 构造单号且不撞 1062
	if err := db.Exec("DELETE FROM plants WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (3)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after deleting first plant failed: %v", err)
	}
	var batchCnt int64
	db.Model(&ArchiveBatch{}).Count(&batchCnt)
	if batchCnt != 12 {
		t.Fatalf("expected 12 batches (plants 1,2,3), got %d", batchCnt)
	}
}

func TestAuditRegressions_ReleaseRestoresPendingDestroy_FailClosed_RuneLen_Priority403(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. P1-01：空 PlantIDs 传坏 JSON / 非法 ID 仍最优先返 403
	rEmpty := newRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}
	})
	for _, tc := range []struct {
		method string
		url    string
	}{
		{http.MethodPost, "/batches"},
		{http.MethodPost, "/holds"},
		{http.MethodPost, "/destroys"},
		{http.MethodPut, "/holds/bad/release"},
		{http.MethodPut, "/destroys/0/approve"},
		{http.MethodPut, "/destroys/bad/reject"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(`{bad-json`))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs %s %s expected 403, got %d body=%s", tc.method, tc.url, w.Code, w.Body.String())
		}
	}

	// 2. P2-03：存在待审销毁单时施加冻结再解冻，批次必须恢复为「待销毁」而非「留存保护中」
	b := seedExpiredBatch(t, db, 1, "BAT-RESTORE-PD")
	dr := DestroyRequest{
		PlantID: 1, BatchID: b.ID, ReqNo: "REQ-RESTORE-PD", Method: MethodCryptoErase,
		Creator: "申请人甲", CreatorUserID: 901,
	}
	if err := CreateDestroyRequest(db, &dr, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	hold := LegalHold{
		PlantID: 1, BatchID: b.ID, HoldNo: "HOLD-RESTORE-PD", CaseNo: "CASE-R1", Reason: "待审期临时保全",
		Issuer: "法务员甲", IssuerUserID: 902,
	}
	if err := CreateLegalHold(db, &hold, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var gotB ArchiveBatch
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusFrozen {
		t.Fatalf("expected frozen after hold, got %s", gotB.Status)
	}
	if _, err := ReleaseLegalHold(db, hold.ID, []uint{1}, "法务主管乙", 903, "核验无异常解冻", now); err != nil {
		t.Fatalf("release hold failed: %v", err)
	}
	db.First(&gotB, b.ID)
	if gotB.Status != BatchStatusPendingDestroy {
		t.Fatalf("batch with pending destroy request must restore to %s after release, got %s", BatchStatusPendingDestroy, gotB.Status)
	}
	// 解冻恢复待销毁后，原待审销毁单仍可正常被异人审批核准
	if _, cert, err := ApproveDestroyRequest(db, dr.ID, []uint{1}, "安全主管丙", 904, "核准销毁", now); err != nil || cert == nil {
		t.Fatalf("approve pending destroy after unfreeze failed: err=%v cert=%v", err, cert)
	}

	// 3. P1-03：sameActor 双侧 uid==0 fail-closed（包括历史脏数据 IssuerUserID==0 / CreatorUserID==0）
	if !sameActor(0, 903, "甲", "乙") || !sameActor(903, 0, "甲", "乙") || !sameActor(0, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed when either uid == 0")
	}
	bLegacy := seedExpiredBatch(t, db, 1, "BAT-LEGACY-0")
	legacyHold := LegalHold{
		PlantID: 1, BatchID: bLegacy.ID, HoldNo: "HOLD-LEGACY-0", CaseNo: "CASE-L0", Reason: "历史导入冻结",
		Status: HoldStatusActive, Issuer: "历史人", IssuerUserID: 0,
	}
	if err := db.Create(&legacyHold).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ReleaseLegalHold(db, legacyHold.ID, []uint{1}, "合规审批人", 905, "尝试解冻脏数据", now); err == nil {
		t.Fatal("ReleaseLegalHold must fail-closed when IssuerUserID == 0")
	}

	// 4. P1-08：中文满字长（64 / 128 汉字）放行，超长（65 / 129 汉字）返 400
	full64 := strings.Repeat("档", 64)
	full128 := strings.Repeat("案", 128)
	over65 := strings.Repeat("档", 65)
	over129 := strings.Repeat("案", 129)
	arch := now.AddDate(-2, 0, 0)
	ret := arch.Add(time.Duration(MinDaysInternal+10) * 24 * time.Hour)

	cnBatch := ArchiveBatch{
		PlantID: 1, BatchNo: full64, DatasetName: full128,
		DataDomain: DomainGovReport, SecLevel: SecLevelInternal,
		RecordCount: 100, SizeMB: 12.5, ArchivedAt: &arch, RetainUntil: &ret,
		Creator: "归档员", CreatorUserID: 910,
	}
	if err := CreateBatch(db, &cnBatch, []uint{1}, now); err != nil {
		t.Fatalf("64/128 Chinese runes ArchiveBatch should pass, got %v", err)
	}
	if err := CreateBatch(db, &ArchiveBatch{
		PlantID: 1, BatchNo: over65, DatasetName: "正常名",
		DataDomain: DomainGovReport, SecLevel: SecLevelInternal,
		RecordCount: 100, SizeMB: 12.5, ArchivedAt: &arch, RetainUntil: &ret,
		Creator: "归档员", CreatorUserID: 910,
	}, []uint{1}, now); err == nil {
		t.Fatal("65 Chinese runes BatchNo must be rejected")
	}
	if err := CreateBatch(db, &ArchiveBatch{
		PlantID: 1, BatchNo: "BAT-LEN-OK", DatasetName: over129,
		DataDomain: DomainGovReport, SecLevel: SecLevelInternal,
		RecordCount: 100, SizeMB: 12.5, ArchivedAt: &arch, RetainUntil: &ret,
		Creator: "归档员", CreatorUserID: 910,
	}, []uint{1}, now); err == nil {
		t.Fatal("129 Chinese runes DatasetName must be rejected")
	}
	if err := CreateLegalHold(db, &LegalHold{
		PlantID: 1, BatchID: cnBatch.ID, HoldNo: full64, CaseNo: full64,
		Reason: "中文满字长冻结单", Issuer: "法务员", IssuerUserID: 911,
	}, []uint{1}, now); err != nil {
		t.Fatalf("64 Chinese runes HoldNo/CaseNo should pass, got %v", err)
	}
	if err := CreateLegalHold(db, &LegalHold{
		PlantID: 1, BatchID: cnBatch.ID, HoldNo: over65, CaseNo: "C-OK",
		Reason: "超长冻结单", Issuer: "法务员", IssuerUserID: 911,
	}, []uint{1}, now); err == nil {
		t.Fatal("65 Chinese runes HoldNo must be rejected")
	}
}
