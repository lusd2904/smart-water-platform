package pppavail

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

func newTestRouter(db *gorm.DB, scopeFn func() *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := scopeFn(); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/biz/t85-ppp-avail"), db)
	return r
}

func seedProject(t *testing.T, db *gorm.DB, plantID uint, code string, year int, capYuan, minScore float64) PppProjectCap {
	t.Helper()
	p := PppProjectCap{
		PlantID:       plantID,
		ProjCode:      code,
		SpvName:       "清源水务特许经营公司-" + code,
		Year:          year,
		AnnualCapYuan: capYuan,
		MinPassScore:  minScore,
		Creator:       "项目登记员甲",
		CreatorUserID: 101,
	}
	if err := CreateProject(db, &p, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return p
}

func doReq(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewReader(b)
	} else {
		buf = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func assertStatusCode(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with code %d, got nil", want)
	}
	var re requestError
	if !errors.As(err, &re) || re.code != want {
		t.Fatalf("expected requestError(%d), got %T %v", want, err, err)
	}
}

func TestEmptyScopeWrites403AndEmptyListsReturnJSONArray(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "经办人甲"}).Error

	p1 := seedProject(t, db, 1, "PPP-P1", 2026, 1000000, 80)
	_ = seedProject(t, db, 2, "PPP-P2", 2026, 2000000, 80)

	// 1. 非 admin 空 PlantIDs：GET 返回 200 且 list 为 JSON [] 而非 null
	rEmpty := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil}
	})
	for _, ep := range []string{"/projects", "/evals", "/rectifies", "/payments"} {
		w := doReq(rEmpty, http.MethodGet, "/biz/t85-ppp-avail"+ep, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s empty scope want 200, got %d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s empty scope must return [] not null, body=%s", ep, w.Body.String())
		}
	}

	// 2. 空 PlantIDs：所有 POST 与 PUT 写入口必须优先返回 403（即便 actor 未解析或 id 无效）
	rEmptyNoUser := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}
	})
	writeChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/biz/t85-ppp-avail/projects", map[string]any{"plantId": 1, "projCode": "X", "spvName": "S", "year": 2026, "annualCapYuan": 1000}},
		{http.MethodPost, "/biz/t85-ppp-avail/evals", map[string]any{"plantId": 1, "projId": p1.ID, "evalNo": "E1", "quarter": "2026-Q1", "baseFeeYuan": 100, "kpiScore": 90}},
		{http.MethodPut, "/biz/t85-ppp-avail/evals/1/review", map[string]any{"note": "ok"}},
		{http.MethodPost, "/biz/t85-ppp-avail/rectifies", map[string]any{"plantId": 1, "projId": p1.ID, "rectifyNo": "R1", "rectifyDesc": "desc"}},
		{http.MethodPut, "/biz/t85-ppp-avail/rectifies/1/approve", map[string]any{"note": "ok"}},
		{http.MethodPut, "/biz/t85-ppp-avail/rectifies/1/reject", map[string]any{"note": "no"}},
		{http.MethodPost, "/biz/t85-ppp-avail/payments", map[string]any{"plantId": 1, "projId": p1.ID, "evalId": 1, "payNo": "PAY1", "bankVoucher": "BV1"}},
		{http.MethodPut, "/biz/t85-ppp-avail/payments/1/approve", map[string]any{"note": "ok"}},
		{http.MethodPut, "/biz/t85-ppp-avail/payments/1/reject", map[string]any{"note": "no"}},
	}
	for _, tc := range writeChecks {
		w := doReq(rEmptyNoUser, tc.method, tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s %s with empty PlantIDs want 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. 跨厂站查询与跨厂站外键引用均拦截
	rP1 := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	})
	w := doReq(rP1, http.MethodGet, "/biz/t85-ppp-avail/projects?plantId=2", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant GET want 403, got %d", w.Code)
	}
	// 同厂站空表也必须返回 []
	w = doReq(rP1, http.MethodGet, "/biz/t85-ppp-avail/evals", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) {
		t.Fatalf("empty evals list want 200 with [], got %d body=%s", w.Code, w.Body.String())
	}
}

func TestPutEndpointsIgnoreMalformedQueryPlantIdAndDTOAntiForge(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "u1", Name: "考评员甲"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 102}, Username: "u2", Name: "复核员乙"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 103}, Username: "u3", Name: "请款员丙"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 104}, Username: "u4", Name: "财政官丁"}).Error

	var curUser uint = 101
	r := newTestRouter(db, func() *mw.Scope {
		return &mw.Scope{UserID: curUser, Role: "operator", PlantIDs: []uint{1}}
	})

	// POST /projects 伪造 id/paidYuan/remainingYuan/status 必须失效
	w := doReq(r, http.MethodPost, "/biz/t85-ppp-avail/projects", map[string]any{
		"id":            9999,
		"plantId":       1,
		"projCode":      "PPP-FORGE-01",
		"spvName":       "城北水务SPV",
		"year":          2026,
		"annualCapYuan": 1000000,
		"paidYuan":      500000,
		"remainingYuan": 9999999,
		"status":        ProjStatusRedPaused,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create project failed: %d %s", w.Code, w.Body.String())
	}
	var projResp struct {
		Data PppProjectCap `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &projResp)
	proj := projResp.Data
	if proj.ID == 9999 || proj.PaidYuan != 0 || proj.RemainingYuan != 1000000 || proj.Status != ProjStatusActive || proj.MinPassScore != 80 {
		t.Fatalf("forged fields leaked on project: %+v", proj)
	}

	// POST /evals 75分扣10%（伪造 deductYuan=0, payableYuan=9999999 必须被覆盖）
	w = doReq(r, http.MethodPost, "/biz/t85-ppp-avail/evals", map[string]any{
		"plantId":     1,
		"projId":      proj.ID,
		"evalNo":      "EV-Q1",
		"quarter":     "2026-Q1",
		"baseFeeYuan": 200000,
		"kpiScore":    75,
		"deductYuan":  0,
		"payableYuan": 9999999,
		"status":      EvalStatusFinalized,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create eval failed: %d %s", w.Code, w.Body.String())
	}
	var evalResp struct {
		Data QuarterKpiEval `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &evalResp)
	ev := evalResp.Data
	if ev.DeductYuan != 20000 || ev.PayableYuan != 180000 || ev.Status != EvalStatusPending {
		t.Fatalf("unexpected eval calc: %+v", ev)
	}

	// PUT /evals/:id/review?plantId=abc 写后回读不解析 URL query，必须 200 返回已定稿实体
	curUser = 102
	w = doReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-ppp-avail/evals/%d/review?plantId=abc", ev.ID), map[string]any{"note": "复核通过"})
	if w.Code != http.StatusOK {
		t.Fatalf("review eval with ?plantId=abc want 200, got %d body=%s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &evalResp)
	if evalResp.Data.Status != EvalStatusFinalized || evalResp.Data.Reviewer != "复核员乙" {
		t.Fatalf("unexpected reviewed eval: %+v", evalResp.Data)
	}

	// POST /payments 伪造 amountYuan=999999 必须被强制设为 eval.PayableYuan (180000)
	curUser = 103
	w = doReq(r, http.MethodPost, "/biz/t85-ppp-avail/payments", map[string]any{
		"plantId":     1,
		"projId":      proj.ID,
		"evalId":      ev.ID,
		"payNo":       "PAY-Q1-1",
		"bankVoucher": "BV-Q1-1",
		"amountYuan":  999999,
		"status":      PayStatusPaid,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create payment failed: %d %s", w.Code, w.Body.String())
	}
	var payResp struct {
		Data FiscalPayOrder `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &payResp)
	pay1 := payResp.Data
	if pay1.AmountYuan != 180000 || pay1.Status != PayStatusPending {
		t.Fatalf("forged payment fields leaked: %+v", pay1)
	}

	// PUT /payments/:id/reject?plantId=abc 写后回读不报错，且允许重提
	curUser = 104
	w = doReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-ppp-avail/payments/%d/reject?plantId=abc", pay1.ID), map[string]any{"note": "账号有误退回"})
	if w.Code != http.StatusOK {
		t.Fatalf("reject payment with ?plantId=abc want 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 驳回后重新提交（使用新凭证号）并通过 PUT /payments/:id/approve?plantId=abc 核销拨付
	curUser = 103
	w = doReq(r, http.MethodPost, "/biz/t85-ppp-avail/payments", map[string]any{
		"plantId":     1,
		"projId":      proj.ID,
		"evalId":      ev.ID,
		"payNo":       "PAY-Q1-2",
		"bankVoucher": "BV-Q1-2",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("re-submit payment after reject failed: %d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &payResp)
	pay2 := payResp.Data

	curUser = 104
	w = doReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-ppp-avail/payments/%d/approve?plantId=abc", pay2.ID), map[string]any{"note": "核销拨付"})
	if w.Code != http.StatusOK {
		t.Fatalf("approve payment with ?plantId=abc want 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 触发 Q2 红牌 (<60) -> 提交整改 -> 驳回(?plantId=abc) -> 再提交 -> 验收解红(?plantId=abc)
	curUser = 101
	w = doReq(r, http.MethodPost, "/biz/t85-ppp-avail/evals", map[string]any{
		"plantId":     1,
		"projId":      proj.ID,
		"evalNo":      "EV-Q2-RED",
		"quarter":     "2026-Q2",
		"baseFeeYuan": 200000,
		"kpiScore":    55,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create red eval failed: %d %s", w.Code, w.Body.String())
	}

	curUser = 103
	w = doReq(r, http.MethodPost, "/biz/t85-ppp-avail/rectifies", map[string]any{
		"plantId":     1,
		"projId":      proj.ID,
		"rectifyNo":   "REC-1",
		"rectifyDesc": "初次整改说明",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create rectify 1 failed: %d %s", w.Code, w.Body.String())
	}
	var recResp struct {
		Data RectifyAppeal `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &recResp)
	rec1 := recResp.Data

	curUser = 104
	w = doReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-ppp-avail/rectifies/%d/reject?plantId=abc", rec1.ID), map[string]any{"note": "缺少监测报告"})
	if w.Code != http.StatusOK {
		t.Fatalf("reject rectify with ?plantId=abc want 200, got %d body=%s", w.Code, w.Body.String())
	}

	curUser = 103
	w = doReq(r, http.MethodPost, "/biz/t85-ppp-avail/rectifies", map[string]any{
		"plantId":     1,
		"projId":      proj.ID,
		"rectifyNo":   "REC-2",
		"rectifyDesc": "补交CMA复测达标报告",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create rectify 2 failed: %d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &recResp)
	rec2 := recResp.Data

	curUser = 104
	w = doReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-ppp-avail/rectifies/%d/approve?plantId=abc", rec2.ID), map[string]any{"note": "验收解红"})
	if w.Code != http.StatusOK {
		t.Fatalf("approve rectify with ?plantId=abc want 200, got %d body=%s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &recResp)
	if recResp.Data.Status != RectifyStatusApproved {
		t.Fatalf("want rectified approved, got %+v", recResp.Data)
	}
}

func TestKpiDeductionRedCardBlockAndTriPartyRectify(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	proj := seedProject(t, db, 1, "PPP-RED-01", 2026, 1000000, 80)

	// 1. Q1 得分 75 分（低于 80 分 5 分，每分扣 2% => 扣 10%）：基准 250000 -> 扣 25000，应付 225000
	evQ1 := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-2026-Q1", Quarter: "2026-Q1",
		BaseFeeYuan: 250000, KpiScore: 75, Creator: "Alice", CreatorUserID: 201,
	}
	if err := CreateEval(db, &evQ1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if evQ1.DeductYuan != 25000 || evQ1.PayableYuan != 225000 || evQ1.Status != EvalStatusPending {
		t.Fatalf("75 score deduction mismatch: deduct=%v payable=%v status=%s", evQ1.DeductYuan, evQ1.PayableYuan, evQ1.Status)
	}
	// 同人复核（ID 同 / trim+大小写同名 / uid==0）均拦截
	if _, err := ReviewEval(db, evQ1.ID, []uint{1}, "Bob", 0, "", now); err == nil {
		t.Fatal("reviewer uid=0 must fail")
	}
	if _, err := ReviewEval(db, evQ1.ID, []uint{1}, "Bob", 201, "", now); err == nil {
		t.Fatal("same reviewer uid must fail")
	}
	if _, err := ReviewEval(db, evQ1.ID, []uint{1}, "  aLiCe  ", 202, "", now); err == nil {
		t.Fatal("same reviewer name (trim+ignore case) must fail")
	}
	if _, err := ReviewEval(db, evQ1.ID, []uint{1}, "Bob", 202, "定稿", now); err != nil {
		t.Fatal(err)
	}

	// 2. Q2 得分 59.99 (<60) 触发红牌拒付，原子将项目置红牌暂停付费并持久化不回滚
	evQ2 := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-2026-Q2", Quarter: "2026-Q2",
		BaseFeeYuan: 250000, KpiScore: 59.99, Creator: "RedJudge", CreatorUserID: 301,
	}
	if err := CreateEval(db, &evQ2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if evQ2.Status != EvalStatusRedRejected || evQ2.DeductYuan != 250000 || evQ2.PayableYuan != 0 {
		t.Fatalf("red card eval unexpected: %+v", evQ2)
	}
	var gotProj PppProjectCap
	if err := db.First(&gotProj, proj.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotProj.Status != ProjStatusRedPaused || gotProj.LastRedEvalID != evQ2.ID ||
		gotProj.LastRedCreator != "RedJudge" || gotProj.LastRedCreatorUID != 301 {
		t.Fatalf("project not paused with red metadata: %+v", gotProj)
	}

	// 红牌考评不可复核定稿
	if _, err := ReviewEval(db, evQ2.ID, []uint{1}, "Other", 999, "", now); err == nil {
		t.Fatal("red rejected eval must not be reviewable")
	}

	// 红牌停付状态必须阻断对已定稿 Q1 发起财政请款！
	blockedPay := FiscalPayOrder{
		PlantID: 1, ProjID: proj.ID, EvalID: evQ1.ID,
		PayNo: "PAY-BLOCKED", BankVoucher: "BV-BLOCKED",
		Creator: "PayClerk", CreatorUserID: 401,
	}
	if err := CreatePayment(db, &blockedPay, []uint{1}); err == nil {
		t.Fatal("payment creation must be blocked while project is red-paused")
	}

	// 3. 提交红牌整改单 + 拦截同项目重复待核验整改单
	rec := RectifyAppeal{
		PlantID: 1, ProjID: proj.ID, RectifyNo: "REC-01",
		RectifyDesc: "已完成管网抢修与水质恢复", Creator: "SpvLead", CreatorUserID: 302,
	}
	if err := CreateRectify(db, &rec, []uint{1}); err != nil {
		t.Fatal(err)
	}
	recDup := RectifyAppeal{
		PlantID: 1, ProjID: proj.ID, RectifyNo: "REC-02",
		RectifyDesc: "重复提交", Creator: "SpvLead", CreatorUserID: 302,
	}
	assertStatusCode(t, CreateRectify(db, &recDup, []uint{1}), http.StatusConflict)

	// 4. 三方异人双签解红校验：uid==0、同申请人、同红牌考评人（ID 与 trim+忽略大小写）均拒绝
	if _, err := ApproveRectify(db, rec.ID, []uint{1}, "Director", 0, "", now); err == nil {
		t.Fatal("approver uid=0 must fail")
	}
	if _, err := ApproveRectify(db, rec.ID, []uint{1}, "Other", 302, "", now); err == nil {
		t.Fatal("rectify creator uid must fail")
	}
	if _, err := ApproveRectify(db, rec.ID, []uint{1}, "  spvlead ", 399, "", now); err == nil {
		t.Fatal("rectify creator name (trim+ignore case) must fail")
	}
	if _, err := ApproveRectify(db, rec.ID, []uint{1}, "Other", 301, "", now); err == nil {
		t.Fatal("red card eval creator uid must fail")
	}
	if _, err := ApproveRectify(db, rec.ID, []uint{1}, "  REDJUDGE  ", 398, "", now); err == nil {
		t.Fatal("red card eval creator name (trim+ignore case) must fail")
	}

	// 第三方审批人解红成功，项目恢复履约考核中
	if _, err := ApproveRectify(db, rec.ID, []uint{1}, "Director", 303, "现场验收合格准予解红", now); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&gotProj, proj.ID).Error
	if gotProj.Status != ProjStatusActive {
		t.Fatalf("project should resume active after rectify approve, got %s", gotProj.Status)
	}

	// 5. 解红后允许对 Q1 发起财政请款并校验三方异人双签拨付（!= 申请人 && != 考评定稿人）
	pay := FiscalPayOrder{
		PlantID: 1, ProjID: proj.ID, EvalID: evQ1.ID,
		PayNo: "PAY-Q1-OK", BankVoucher: "BV-Q1-OK",
		Creator: "PayClerk", CreatorUserID: 401,
	}
	if err := CreatePayment(db, &pay, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// uid == 0 拒绝
	if _, err := ApprovePayment(db, pay.ID, []uint{1}, "Treasurer", 0, "", now); err == nil {
		t.Fatal("payment approver uid=0 must fail")
	}
	// 与请款申请人同 ID / 同名（trim+忽略大小写）拒绝
	if _, err := ApprovePayment(db, pay.ID, []uint{1}, "Treasurer", 401, "", now); err == nil {
		t.Fatal("payment approver == creator uid must fail")
	}
	if _, err := ApprovePayment(db, pay.ID, []uint{1}, "  payclerk ", 499, "", now); err == nil {
		t.Fatal("payment approver == creator name must fail")
	}
	// 与季度考评定稿人（Bob, 202）同 ID / 同名（trim+忽略大小写）拒绝
	if _, err := ApprovePayment(db, pay.ID, []uint{1}, "Treasurer", 202, "", now); err == nil {
		t.Fatal("payment approver == eval reviewer uid must fail")
	}
	if _, err := ApprovePayment(db, pay.ID, []uint{1}, "  bOb  ", 498, "", now); err == nil {
		t.Fatal("payment approver == eval reviewer name must fail")
	}
	// 合法第三人核销拨付成功
	if _, err := ApprovePayment(db, pay.ID, []uint{1}, "Treasurer", 402, "核销拨付通过", now); err != nil {
		t.Fatal(err)
	}
	_ = db.First(&gotProj, proj.ID).Error
	if gotProj.PaidYuan != 225000 || gotProj.RemainingYuan != 775000 || gotProj.Status != ProjStatusActive {
		t.Fatalf("project balance mismatch after pay: %+v", gotProj)
	}
}

func TestConcurrentPaymentCreateAndApproveNoOverpayOrDoublePay(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 场景 A：同一已定稿考评单，10 协程并发发起财政请款，严格仅 1 笔成功（防一季双付）
	projA := seedProject(t, db, 1, "PPP-CONC-A", 2026, 1000.00, 80)
	evA := QuarterKpiEval{
		PlantID: 1, ProjID: projA.ID, EvalNo: "EV-CONC-A-Q1", Quarter: "2026-Q1",
		BaseFeeYuan: 400.00, KpiScore: 90, Creator: "考评员A", CreatorUserID: 501,
	}
	if err := CreateEval(db, &evA, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewEval(db, evA.ID, []uint{1}, "复核员A", 502, "", now); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	createOK := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			pay := FiscalPayOrder{
				PlantID: 1, ProjID: projA.ID, EvalID: evA.ID,
				PayNo: fmt.Sprintf("PAY-DUP-%02d", idx), BankVoucher: fmt.Sprintf("BV-DUP-%02d", idx),
				Creator: "请款员A", CreatorUserID: 503,
			}
			if err := CreatePayment(db, &pay, []uint{1}); err == nil {
				mu.Lock()
				createOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if createOK != 1 {
		t.Fatalf("concurrent create payment for same eval expected exactly 1 success, got %d", createOK)
	}

	// 场景 B：年度上限 1000.00，4 个季度各应付 400.00（合计 1600 > 1000），各先生成待拨付请款单，
	// 再启动 10 个协程混合并发核销这 4 笔请款单（含同单并发重复核销与跨单抢占额度），
	// 最终精确仅 2 笔核销成功（合计 800，剩余 200），绝不超年度上限且绝不重复核销！
	projB := seedProject(t, db, 1, "PPP-CONC-B", 2026, 1000.00, 80)
	quarters := []string{"2026-Q1", "2026-Q2", "2026-Q3", "2026-Q4"}
	payIDs := make([]uint, 0, len(quarters))
	for i, q := range quarters {
		ev := QuarterKpiEval{
			PlantID: 1, ProjID: projB.ID, EvalNo: fmt.Sprintf("EV-CONC-B-%d", i+1), Quarter: q,
			BaseFeeYuan: 400.00, KpiScore: 88, Creator: "考评员B", CreatorUserID: 601,
		}
		if err := CreateEval(db, &ev, []uint{1}, now); err != nil {
			t.Fatal(err)
		}
		if _, err := ReviewEval(db, ev.ID, []uint{1}, "复核员B", 602, "", now); err != nil {
			t.Fatal(err)
		}
		pay := FiscalPayOrder{
			PlantID: 1, ProjID: projB.ID, EvalID: ev.ID,
			PayNo: fmt.Sprintf("PAY-CONC-B-%d", i+1), BankVoucher: fmt.Sprintf("BV-CONC-B-%d", i+1),
			Creator: "请款员B", CreatorUserID: 603,
		}
		if err := CreatePayment(db, &pay, []uint{1}); err != nil {
			t.Fatal(err)
		}
		payIDs = append(payIDs, pay.ID)
	}

	approveOK := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			targetID := payIDs[idx%len(payIDs)]
			if _, err := ApprovePayment(db, targetID, []uint{1}, fmt.Sprintf("财政审批%d", idx+1), uint(701+idx), "并发核销", now); err == nil {
				mu.Lock()
				approveOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if approveOK != 2 {
		t.Fatalf("expected exactly 2 approvals for 1000 / 400, got %d", approveOK)
	}
	var gotB PppProjectCap
	if err := db.First(&gotB, projB.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotB.PaidYuan != 800.00 || gotB.RemainingYuan != 200.00 || gotB.RemainingYuan < 0 {
		t.Fatalf("unexpected project B balance: paid=%v rem=%v", gotB.PaidYuan, gotB.RemainingYuan)
	}

	// 场景 C：恰好付清剩余额度（年度上限 500，Q1 500 拨付后项目自动置为 年度付清）
	projC := seedProject(t, db, 1, "PPP-PAIDOFF", 2026, 500.00, 80)
	evC := QuarterKpiEval{
		PlantID: 1, ProjID: projC.ID, EvalNo: "EV-PAIDOFF", Quarter: "2026-Q1",
		BaseFeeYuan: 500.00, KpiScore: 85, Creator: "考评员C", CreatorUserID: 801,
	}
	if err := CreateEval(db, &evC, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewEval(db, evC.ID, []uint{1}, "复核员C", 802, "", now); err != nil {
		t.Fatal(err)
	}
	payC := FiscalPayOrder{
		PlantID: 1, ProjID: projC.ID, EvalID: evC.ID,
		PayNo: "PAY-PAIDOFF", BankVoucher: "BV-PAIDOFF",
		Creator: "请款员C", CreatorUserID: 803,
	}
	if err := CreatePayment(db, &payC, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApprovePayment(db, payC.ID, []uint{1}, "财政官C", 804, "全额付清", now); err != nil {
		t.Fatal(err)
	}
	var gotC PppProjectCap
	_ = db.First(&gotC, projC.ID).Error
	if gotC.PaidYuan != 500.00 || gotC.RemainingYuan != 0 || gotC.Status != ProjStatusPaidOff {
		t.Fatalf("expected project C paid off, got %+v", gotC)
	}
}

func TestRounding0001FutureTimeAndUniqueConflicts409(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 0.001 舍入后为 0.00 必须拦截
	pSmall := PppProjectCap{
		PlantID: 1, ProjCode: "PPP-SMALL", SpvName: "微额测试", Year: 2026,
		AnnualCapYuan: 0.001, MinPassScore: 80, Creator: "甲", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateProject(db, &pSmall, []uint{1}), http.StatusBadRequest)

	// minPassScore 越界拦截
	pBadScore := PppProjectCap{
		PlantID: 1, ProjCode: "PPP-BAD-SCORE", SpvName: "基准分越界", Year: 2026,
		AnnualCapYuan: 10000, MinPassScore: 59.99, Creator: "甲", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateProject(db, &pBadScore, []uint{1}), http.StatusBadRequest)

	proj := seedProject(t, db, 1, "PPP-UNIQ-01", 2026, 500000, 80)

	// proj_code 唯一键冲突返回 409
	pDup := PppProjectCap{
		PlantID: 1, ProjCode: "PPP-UNIQ-01", SpvName: "重复编码", Year: 2026,
		AnnualCapYuan: 10000, MinPassScore: 80, Creator: "甲", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateProject(db, &pDup, []uint{1}), http.StatusConflict)

	// baseFeeYuan 0.001 舍入后拦截
	evSmall := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-SMALL", Quarter: "2026-Q1",
		BaseFeeYuan: 0.001, KpiScore: 85, Creator: "甲", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateEval(db, &evSmall, []uint{1}, now), http.StatusBadRequest)

	// 未来考评时间 (> now + 1m) 拦截
	future := now.Add(3 * time.Minute)
	evFuture := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-FUT", Quarter: "2026-Q1",
		BaseFeeYuan: 1000, KpiScore: 85, EvaluatedAt: &future, Creator: "甲", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateEval(db, &evFuture, []uint{1}, now), http.StatusBadRequest)

	// 正常创建 Q1 考评，重复 (plant_id, proj_id, quarter) 返回 409，重复 eval_no 返回 409
	ev1 := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-U-1", Quarter: "2026-Q1",
		BaseFeeYuan: 100000, KpiScore: 90, Creator: "考评员", CreatorUserID: 101,
	}
	if err := CreateEval(db, &ev1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	evDupQ := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-U-2", Quarter: "2026-Q1",
		BaseFeeYuan: 100000, KpiScore: 90, Creator: "考评员", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateEval(db, &evDupQ, []uint{1}, now), http.StatusConflict)

	evDupNo := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-U-1", Quarter: "2026-Q2",
		BaseFeeYuan: 100000, KpiScore: 90, Creator: "考评员", CreatorUserID: 101,
	}
	assertStatusCode(t, CreateEval(db, &evDupNo, []uint{1}, now), http.StatusConflict)

	// 银行凭证号唯一键冲突返回 409
	ev2 := QuarterKpiEval{
		PlantID: 1, ProjID: proj.ID, EvalNo: "EV-U-Q2", Quarter: "2026-Q2",
		BaseFeeYuan: 100000, KpiScore: 90, Creator: "考评员", CreatorUserID: 101,
	}
	if err := CreateEval(db, &ev2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewEval(db, ev1.ID, []uint{1}, "复核员", 102, "", now); err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewEval(db, ev2.ID, []uint{1}, "复核员", 102, "", now); err != nil {
		t.Fatal(err)
	}
	pay1 := FiscalPayOrder{
		PlantID: 1, ProjID: proj.ID, EvalID: ev1.ID,
		PayNo: "PAY-U-1", BankVoucher: "BV-UNIQ-SHARED",
		Creator: "请款员", CreatorUserID: 103,
	}
	if err := CreatePayment(db, &pay1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	payDupBV := FiscalPayOrder{
		PlantID: 1, ProjID: proj.ID, EvalID: ev2.ID,
		PayNo: "PAY-U-2", BankVoucher: "BV-UNIQ-SHARED",
		Creator: "请款员", CreatorUserID: 103,
	}
	assertStatusCode(t, CreatePayment(db, &payDupBV, []uint{1}), http.StatusConflict)
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 10}, OrgID: 1, Name: "城北水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 20}, OrgID: 2, Name: "滨江水厂"}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("PolishDemoData round %d failed: %v", i+1, err)
		}
	}

	for _, item := range []struct {
		m any
		n int64
	}{
		{&PppProjectCap{}, 4},
		{&QuarterKpiEval{}, 8},
		{&RectifyAppeal{}, 2},
		{&FiscalPayOrder{}, 4},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 验证多唯一键/联合唯一键已存在不同单号的存量记录时，重复执行 PolishDemoData 仍完全幂等不报 1062
	db2 := testDB(t)
	if err := db2.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db2.Create(&model.Plant{Base: model.Base{ID: 30}, OrgID: 1, Name: "存量水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	existingProj := PppProjectCap{
		PlantID: 30, ProjCode: "PPP-2026-30-A", SpvName: "存量项目公司", Year: 2026,
		AnnualCapYuan: 12000000, PaidYuan: 3000000, RemainingYuan: 9000000, MinPassScore: 80,
		Status: ProjStatusActive, Creator: "存量人", CreatorUserID: 1,
	}
	if err := db2.Create(&existingProj).Error; err != nil {
		t.Fatal(err)
	}
	// 相同 (plant_id, proj_id, quarter) 但不同 eval_no 的存量考评单
	existingEval := QuarterKpiEval{
		PlantID: 30, ProjID: existingProj.ID, Quarter: "2026-Q1", EvalNo: "LEGACY-EVAL-Q1",
		BaseFeeYuan: 3000000, KpiScore: 90, DeductYuan: 0, PayableYuan: 3000000,
		Status: EvalStatusFinalized, Creator: "存量人", CreatorUserID: 1,
	}
	if err := db2.Create(&existingEval).Error; err != nil {
		t.Fatal(err)
	}
	// 相同 active_eval_key / bank_voucher 但不同 pay_no 的存量请款单
	existingPay := FiscalPayOrder{
		PlantID: 30, PayNo: "LEGACY-PAY-Q1", ProjID: existingProj.ID, EvalID: existingEval.ID,
		ActiveEvalKey: activeEvalKey(existingEval.ID), BankVoucher: "CZ-VCH-2026Q1-30-A",
		AmountYuan: 3000000, Status: PayStatusPaid, Creator: "存量人", CreatorUserID: 1,
	}
	if err := db2.Create(&existingPay).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db2); err != nil {
		t.Fatalf("PolishDemoData must be idempotent when composite/multi unique keys already exist: %v", err)
	}
}

func TestAuditRegressionOverflowStaleRectifySameActorAndRunes(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 1. sameActor 双侧/单侧 uid==0 fail-closed
	if !sameActor(0, 0, "A", "B") || !sameActor(0, 1, "A", "B") || !sameActor(1, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either uid == 0")
	}
	if sameActor(1, 2, "A", "B") {
		t.Fatal("different actors must return false")
	}

	// 2. P0-A1：金额上限拦截 + calcKpiSettlement 乘法 +Inf 拦截 + ApprovePayment 加法 +Inf 拦截
	assertStatusCode(t, CreateProject(db, &PppProjectCap{
		PlantID: 1, ProjCode: "PPP-INF-1", SpvName: "溢出测试SPV", Year: 2026,
		AnnualCapYuan: 1e308, MinPassScore: 80, Creator: "甲", CreatorUserID: 101,
	}, []uint{1}), http.StatusBadRequest)
	assertStatusCode(t, CreateProject(db, &PppProjectCap{
		PlantID: 1, ProjCode: "PPP-MAX-1", SpvName: "超限测试SPV", Year: 2026,
		AnnualCapYuan: MaxCapYuan + 1, MinPassScore: 80, Creator: "甲", CreatorUserID: 101,
	}, []uint{1}), http.StatusBadRequest)

	if _, _, _, _, err := calcKpiSettlement(1e308, 70, 100); err == nil {
		t.Fatal("calcKpiSettlement(1e308, 70, 100) must reject overflow instead of returning deduct=0")
	}

	// 构造存量极端余额直接落库，验证 ApprovePayment 在 proj.PaidYuan + amt 溢出为 +Inf 时拒绝拨付且绝不归零
	projInf := PppProjectCap{
		PlantID: 1, ProjCode: "PPP-STORED-INF", SpvName: "存量极值SPV", Year: 2026,
		AnnualCapYuan: 1e308, PaidYuan: 1e308, RemainingYuan: 1e308, MinPassScore: 80,
		Status: ProjStatusActive, Creator: "甲", CreatorUserID: 101,
	}
	if err := db.Create(&projInf).Error; err != nil {
		t.Fatal(err)
	}
	evInf := QuarterKpiEval{
		PlantID: 1, ProjID: projInf.ID, Quarter: "2026-Q1", EvalNo: "EV-STORED-INF",
		BaseFeeYuan: 1e308, KpiScore: 95, DeductYuan: 0, PayableYuan: 1e308,
		Status: EvalStatusFinalized, Creator: "考评员", CreatorUserID: 101, Reviewer: "复核员", ReviewerUserID: 102,
	}
	if err := db.Create(&evInf).Error; err != nil {
		t.Fatal(err)
	}
	payInf := FiscalPayOrder{
		PlantID: 1, PayNo: "PAY-STORED-INF", ProjID: projInf.ID, EvalID: evInf.ID,
		ActiveEvalKey: activeEvalKey(evInf.ID), BankVoucher: "BV-STORED-INF",
		AmountYuan: 1e308, Status: PayStatusPending, Creator: "请款员", CreatorUserID: 103,
	}
	if err := db.Create(&payInf).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApprovePayment(db, payInf.ID, []uint{1}, "财政官", 104, "测试拦截", now); err == nil {
		t.Fatal("ApprovePayment with overflowing PaidYuan + amt must be rejected")
	}

	// 3. P1-A2：旧整改单无法绕过新红牌解红
	projRed := seedProject(t, db, 1, "PPP-STALE-REC", 2026, 2000000, 80)
	evRed1 := QuarterKpiEval{
		PlantID: 1, ProjID: projRed.ID, EvalNo: "EV-STALE-Q1", Quarter: "2026-Q1",
		BaseFeeYuan: 500000, KpiScore: 55, Creator: "红牌员甲", CreatorUserID: 201,
	}
	if err := CreateEval(db, &evRed1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	rec1 := RectifyAppeal{
		PlantID: 1, ProjID: projRed.ID, EvalID: evRed1.ID, RectifyNo: "REC-STALE-1",
		RectifyDesc: "针对Q1红牌整改", Creator: "整改员", CreatorUserID: 202,
	}
	if err := CreateRectify(db, &rec1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// Q2 再次触发新红牌 E2，项目 LastRedEvalID 推进至 evRed2.ID
	evRed2 := QuarterKpiEval{
		PlantID: 1, ProjID: projRed.ID, EvalNo: "EV-STALE-Q2", Quarter: "2026-Q2",
		BaseFeeYuan: 500000, KpiScore: 50, Creator: "红牌员乙", CreatorUserID: 203,
	}
	if err := CreateEval(db, &evRed2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	// 尝试核准旧整改单 rec1 -> 必须被拦截，项目维持红牌暂停付费
	assertStatusCode(t, func() error {
		_, err := ApproveRectify(db, rec1.ID, []uint{1}, "解红审批人", 204, "误核准旧单", now)
		return err
	}(), http.StatusBadRequest)
	var gotProj PppProjectCap
	if err := db.First(&gotProj, projRed.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotProj.Status != ProjStatusRedPaused || gotProj.LastRedEvalID != evRed2.ID {
		t.Fatalf("stale rectify must not clear newer red card: %+v", gotProj)
	}
	// 驳回旧单并针对最新红牌 E2 提交新整改单后核准，方可恢复履约考核中
	if _, err := RejectRectify(db, rec1.ID, []uint{1}, "解红审批人", 204, "旧单失效", now); err != nil {
		t.Fatal(err)
	}
	rec2 := RectifyAppeal{
		PlantID: 1, ProjID: projRed.ID, EvalID: evRed2.ID, RectifyNo: "REC-STALE-2",
		RectifyDesc: "针对Q2新红牌完成彻底整改", Creator: "整改员", CreatorUserID: 202,
	}
	if err := CreateRectify(db, &rec2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveRectify(db, rec2.ID, []uint{1}, "解红审批人", 204, "核准新单", now); err != nil {
		t.Fatalf("new rectify matching LastRedEvalID should pass: %v", err)
	}

	// 4. 中文满字长放行与超长返 400
	cn64 := strings.Repeat("水", 64)
	cn65 := strings.Repeat("水", 65)
	cn128 := strings.Repeat("企", 128)
	cn129 := strings.Repeat("企", 129)

	projCN := PppProjectCap{
		PlantID: 1, ProjCode: cn64, SpvName: cn128, Year: 2026,
		AnnualCapYuan: 1000000, MinPassScore: 80, Creator: cn64, CreatorUserID: 301,
	}
	if err := CreateProject(db, &projCN, []uint{1}); err != nil {
		t.Fatalf("64/128-rune Chinese project should pass: %v", err)
	}
	assertStatusCode(t, CreateProject(db, &PppProjectCap{
		PlantID: 1, ProjCode: cn65, SpvName: "名", Year: 2026,
		AnnualCapYuan: 1000, MinPassScore: 80, Creator: "甲", CreatorUserID: 301,
	}, []uint{1}), http.StatusBadRequest)
	assertStatusCode(t, CreateProject(db, &PppProjectCap{
		PlantID: 1, ProjCode: "PPP-129", SpvName: cn129, Year: 2026,
		AnnualCapYuan: 1000, MinPassScore: 80, Creator: "甲", CreatorUserID: 301,
	}, []uint{1}), http.StatusBadRequest)

	evCN := QuarterKpiEval{
		PlantID: 1, ProjID: projCN.ID, EvalNo: cn64, Quarter: "2026-Q1",
		BaseFeeYuan: 200000, KpiScore: 90, Creator: cn64, CreatorUserID: 301,
	}
	if err := CreateEval(db, &evCN, []uint{1}, now); err != nil {
		t.Fatalf("64-rune eval should pass: %v", err)
	}
	if _, err := ReviewEval(db, evCN.ID, []uint{1}, cn65, 302, "", now); err == nil {
		t.Fatal("65-rune reviewer must fail")
	}
	if _, err := ReviewEval(db, evCN.ID, []uint{1}, strings.Repeat("复", 64), 302, "", now); err != nil {
		t.Fatalf("64-rune reviewer should pass: %v", err)
	}
	assertStatusCode(t, CreatePayment(db, &FiscalPayOrder{
		PlantID: 1, ProjID: projCN.ID, EvalID: evCN.ID, PayNo: cn65, BankVoucher: "BV-1",
		Creator: "请款人", CreatorUserID: 303,
	}, []uint{1}), http.StatusBadRequest)
	payCN := FiscalPayOrder{
		PlantID: 1, ProjID: projCN.ID, EvalID: evCN.ID, PayNo: cn64, BankVoucher: cn64,
		Creator: strings.Repeat("请", 64), CreatorUserID: 303,
	}
	if err := CreatePayment(db, &payCN, []uint{1}); err != nil {
		t.Fatalf("64-rune payment should pass: %v", err)
	}
	if _, err := ApprovePayment(db, payCN.ID, []uint{1}, cn65, 304, "", now); err == nil {
		t.Fatal("65-rune payment approver must fail")
	}
	if _, err := ApprovePayment(db, payCN.ID, []uint{1}, strings.Repeat("审", 64), 304, "", now); err != nil {
		t.Fatalf("64-rune payment approver should pass: %v", err)
	}
}
