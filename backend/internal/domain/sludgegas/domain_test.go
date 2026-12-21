package sludgegas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedDigester(t *testing.T, db *gorm.DB, plantID uint, code string) BiogasDigester {
	t.Helper()
	d := BiogasDigester{
		PlantID:      plantID,
		DigesterCode: code,
		DigesterName: "厌氧消化池-" + code,
		MaxH2sPpm:    200,
		MinCh4Pct:    55,
	}
	if err := CreateDigester(db, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestGasCheckTripOnHighH2sOrLowCh4(t *testing.T) {
	db := testDB(t)
	now := time.Now().Truncate(time.Second)

	// 1. 达标检测保持正常产气
	d1 := seedDigester(t, db, 1, "DIG-OK")
	okChk := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d1.ID,
		CheckNo:       "CHK-OK-1",
		H2sPpm:        200,
		Ch4Pct:        55,
		CheckedAt:     &now,
		Checker:       "化验员甲",
		CheckerUserID: 11,
	}
	if err := CreateGasCheck(db, &okChk, now); err != nil {
		t.Fatal(err)
	}
	if !okChk.Passed {
		t.Fatalf("boundary check expected passed=true")
	}
	var got1 BiogasDigester
	if err := db.First(&got1, d1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got1.Status != StatusDigesterNormal || got1.LastTripID != 0 || got1.LastTripAt != nil {
		t.Fatalf("normal check should not trip digester: %+v", got1)
	}

	// 2. H2S 超标自动联锁切火炬并记录 LastTripID/LastTripAt
	tTrip1 := now.Add(time.Second)
	h2sChk := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d1.ID,
		CheckNo:       "CHK-H2S-HIGH",
		H2sPpm:        200.5,
		Ch4Pct:        62,
		Passed:        true, // 客户端试图伪造 Passed=true
		CheckedAt:     &tTrip1,
		Checker:       "化验员甲",
		CheckerUserID: 11,
	}
	if err := CreateGasCheck(db, &h2sChk, tTrip1); err != nil {
		t.Fatal(err)
	}
	if h2sChk.Passed {
		t.Fatal("H2S above threshold must set Passed=false")
	}
	if err := db.First(&got1, d1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got1.Status != StatusDigesterFlared || got1.LastTripID != h2sChk.ID || got1.LastTripAt == nil {
		t.Fatalf("expected flared digester with lastTripId=%d, got %+v", h2sChk.ID, got1)
	}

	// 3. 甲烷偏低自动联锁切火炬
	d2 := seedDigester(t, db, 1, "DIG-LOWCH4")
	tTrip2 := now.Add(2 * time.Second)
	ch4Chk := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d2.ID,
		CheckNo:       "CHK-CH4-LOW",
		H2sPpm:        80,
		Ch4Pct:        54.9,
		CheckedAt:     &tTrip2,
		Checker:       "化验员乙",
		CheckerUserID: 12,
	}
	if err := CreateGasCheck(db, &ch4Chk, tTrip2); err != nil {
		t.Fatal(err)
	}
	if ch4Chk.Passed {
		t.Fatal("CH4 below threshold must set Passed=false")
	}
	var got2 BiogasDigester
	if err := db.First(&got2, d2.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got2.Status != StatusDigesterFlared || got2.LastTripID != ch4Chk.ID || got2.LastTripAt == nil {
		t.Fatalf("low CH4 should trip digester, got %+v", got2)
	}
}

func TestFlaredAndMaintenanceBlockChpRun(t *testing.T) {
	db := testDB(t)
	now := time.Now().Truncate(time.Second)
	d := seedDigester(t, db, 1, "DIG-CHP")

	// 正常产气允许新增 CHP 运行记录
	run1 := ChpRunLog{
		PlantID:        1,
		DigesterID:     d.ID,
		RunNo:          "CHP-OK-1",
		PeriodMonth:    "2026-12",
		BiogasNm3:      12000,
		PowerKwh:       24000,
		HeatGj:         98.5,
		Operator:       "值班员甲",
		OperatorUserID: 21,
		Status:         StatusChpVerified, // 试图伪造已核销
	}
	if err := CreateChpRun(db, &run1); err != nil {
		t.Fatal(err)
	}
	if run1.Status != StatusChpPending || run1.Reviewer != "" || run1.VerifiedAt != nil {
		t.Fatalf("new CHP run must start pending without reviewer: %+v", run1)
	}

	// 触发切火炬后禁止新增 CHP 运行记录
	tripChk := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d.ID,
		CheckNo:       "CHK-CHP-TRIP",
		H2sPpm:        350,
		Ch4Pct:        60,
		CheckedAt:     &now,
		Checker:       "检测员",
		CheckerUserID: 22,
	}
	if err := CreateGasCheck(db, &tripChk, now); err != nil {
		t.Fatal(err)
	}
	err := CreateChpRun(db, &ChpRunLog{
		PlantID:        1,
		DigesterID:     d.ID,
		RunNo:          "CHP-FLARE-BLOCK",
		PeriodMonth:    "2026-12",
		BiogasNm3:      5000,
		PowerKwh:       10000,
		HeatGj:         40,
		Operator:       "值班员甲",
		OperatorUserID: 21,
	})
	if err == nil {
		t.Fatal("flared digester must block new CHP run")
	}

	// 停机检修状态同样禁止新增 CHP 运行记录
	dMaint := seedDigester(t, db, 1, "DIG-MAINT")
	if err := db.Model(&BiogasDigester{}).Where("id = ?", dMaint.ID).Update("status", StatusDigesterMaint).Error; err != nil {
		t.Fatal(err)
	}
	err = CreateChpRun(db, &ChpRunLog{
		PlantID:        1,
		DigesterID:     dMaint.ID,
		RunNo:          "CHP-MAINT-BLOCK",
		PeriodMonth:    "2026-12",
		BiogasNm3:      5000,
		PowerKwh:       10000,
		HeatGj:         40,
		Operator:       "值班员甲",
		OperatorUserID: 21,
	})
	if err == nil {
		t.Fatal("maintenance digester must block new CHP run")
	}
}

func TestPreTripCheckCannotResumeAndDualSignRace(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	d := seedDigester(t, db, 1, "DIG-RES")

	// 1. 切火炬前录入一条合格检测记录
	prePass := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d.ID,
		CheckNo:       "CHK-PRE-PASS",
		H2sPpm:        60,
		Ch4Pct:        64,
		CheckedAt:     &t0,
		Checker:       "CheckerPre",
		CheckerUserID: 301,
	}
	if err := CreateGasCheck(db, &prePass, t0); err != nil {
		t.Fatal(err)
	}

	// 2. 触发切火炬联锁
	tTrip := t0.Add(time.Minute)
	trip := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d.ID,
		CheckNo:       "CHK-TRIP-1",
		H2sPpm:        420,
		Ch4Pct:        58,
		CheckedAt:     &tTrip,
		Checker:       "CheckerTrip",
		CheckerUserID: 302,
	}
	if err := CreateGasCheck(db, &trip, tTrip); err != nil {
		t.Fatal(err)
	}

	// 3. 提交恢复申请
	resReq := GasResumeReq{
		PlantID:         1,
		DigesterID:      d.ID,
		ResumeNo:        "RES-001",
		RectifyNote:     "已更换脱硫塔氧化铁滤料并排液",
		Applicant:       "Alice",
		ApplicantUserID: 401,
	}
	if err := CreateResumeReq(db, &resReq); err != nil {
		t.Fatal(err)
	}

	// 仅有切火炬前的合格复测，不得恢复产气
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "Charlie", 403, tTrip.Add(time.Minute)); err == nil {
		t.Fatal("pre-trip passed check must not allow resume approval")
	}

	// 4. 切火炬后但时间相同（<= LastTripAt）的合格检测也不得恢复
	sameTimePass := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d.ID,
		CheckNo:       "CHK-SAME-TIME",
		H2sPpm:        55,
		Ch4Pct:        63,
		CheckedAt:     &tTrip,
		Checker:       "Bob",
		CheckerUserID: 402,
	}
	if err := CreateGasCheck(db, &sameTimePass, tTrip); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "Charlie", 403, tTrip.Add(time.Minute)); err == nil {
		t.Fatal("check with checked_at == LastTripAt must not allow resume approval")
	}

	// 5. 切火炬后录入真正晚于 LastTripAt 且 ID > LastTripID 的合格复测
	tPost := tTrip.Add(2 * time.Minute)
	postPass := GasQualityCheck{
		PlantID:       1,
		DigesterID:    d.ID,
		CheckNo:       "CHK-POST-PASS",
		H2sPpm:        50,
		Ch4Pct:        64.5,
		CheckedAt:     &tPost,
		Checker:       "Bob",
		CheckerUserID: 402,
	}
	if err := CreateGasCheck(db, &postPass, tPost); err != nil {
		t.Fatal(err)
	}

	tApprove := tPost.Add(time.Minute)
	// 审批人与申请人 UserID 相同 -> 拒绝
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "Other", 401, tApprove); err == nil {
		t.Fatal("approver same userID as applicant must be rejected")
	}
	// 审批人与申请人姓名大小写+空格兜底相同 -> 拒绝
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "  ALICE ", 403, tApprove); err == nil {
		t.Fatal("approver same name as applicant must be rejected")
	}
	// 审批人与合格复测检测人 UserID 相同 -> 拒绝
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "Other", 402, tApprove); err == nil {
		t.Fatal("approver same userID as recheck checker must be rejected")
	}
	// 审批人与合格复测检测人姓名大小写+空格兜底相同 -> 拒绝
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, " bob ", 403, tApprove); err == nil {
		t.Fatal("approver same name as recheck checker must be rejected")
	}
	// 跨厂站审批 -> 拒绝
	if err := ApproveResumeReq(db, resReq.ID, []uint{2}, "Charlie", 403, tApprove); err == nil {
		t.Fatal("cross-plant resume approval must be rejected")
	}

	// 6. 第三人并发 -race 双签恢复：仅 1 次成功
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "Charlie", 403, tApprove); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent resume approval success, got %d", okCount)
	}

	var gotDig BiogasDigester
	if err := db.First(&gotDig, d.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotDig.Status != StatusDigesterNormal {
		t.Fatalf("expected digester restored to %s, got %s", StatusDigesterNormal, gotDig.Status)
	}
	var gotReq GasResumeReq
	if err := db.First(&gotReq, resReq.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotReq.Status != StatusResumeApproved || gotReq.ApproverUserID != 403 || gotReq.ApprovedAt == nil {
		t.Fatalf("expected approved resume req, got %+v", gotReq)
	}
}

func TestChpVerifyDualSignAndConcurrency(t *testing.T) {
	db := testDB(t)
	d := seedDigester(t, db, 1, "DIG-VER")
	runLog := ChpRunLog{
		PlantID:        1,
		DigesterID:     d.ID,
		RunNo:          "CHP-VER-1",
		PeriodMonth:    "2026-12",
		BiogasNm3:      18000,
		PowerKwh:       35000,
		HeatGj:         145,
		Operator:       "OperatorA",
		OperatorUserID: 501,
	}
	if err := CreateChpRun(db, &runLog); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	// 同 UserID 拦截
	if err := VerifyChpRun(db, runLog.ID, []uint{1}, "SomeoneElse", 501, now); err == nil {
		t.Fatal("same userID verify must be rejected")
	}
	// 同姓名 trim+EqualFold 拦截
	if err := VerifyChpRun(db, runLog.ID, []uint{1}, "  operatora ", 502, now); err == nil {
		t.Fatal("same name case-insensitive verify must be rejected")
	}
	// 跨厂站拦截
	if err := VerifyChpRun(db, runLog.ID, []uint{2}, "ReviewerB", 502, now); err == nil {
		t.Fatal("cross-plant verify must be rejected")
	}

	// 并发 -race 异人核销仅 1 次成功
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := VerifyChpRun(db, runLog.ID, []uint{1}, "ReviewerB", 502, now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent verify success, got %d", okCount)
	}

	var got ChpRunLog
	if err := db.First(&got, runLog.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusChpVerified || got.Reviewer != "ReviewerB" || got.ReviewerUserID != 502 || got.VerifiedAt == nil {
		t.Fatalf("expected verified CHP run, got %+v", got)
	}
}

func TestFutureCheckedAtAndDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	d := seedDigester(t, db, 1, "DIG-TIME")
	future := now.Add(2 * time.Minute)

	// Engine 层拦截未来 checkedAt (> now + 1m)
	if err := CreateGasCheck(db, &GasQualityCheck{
		PlantID:       1,
		DigesterID:    d.ID,
		CheckNo:       "CHK-FUTURE",
		H2sPpm:        50,
		Ch4Pct:        62,
		CheckedAt:     &future,
		Checker:       "检测员",
		CheckerUserID: 601,
	}, now); err == nil {
		t.Fatal("engine must reject checkedAt > now + 1m")
	}

	// HTTP 层专用 DTO 防伪造验证
	gin.SetMode(gin.TestMode)
	if err := db.Create(&model.User{Base: model.Base{ID: 60}, Username: "biogas_op", Name: "沼气运行专员"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	g := r.Group("/api/biz/t79-sludge-gas", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 60, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 1. 伪造消化池 ID/Status/LastTripID
	dBody := `{"id":999,"plantId":1,"digesterCode":"DTO-DIG","digesterName":"防伪造消化池","maxH2sPpm":180,"minCh4Pct":56,"status":"联锁切火炬","lastTripId":888}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-sludge-gas/digesters", bytes.NewBufferString(dBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected digester code %d: %s", w.Code, w.Body.String())
	}
	var dResp struct {
		Data BiogasDigester `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dResp); err != nil {
		t.Fatal(err)
	}
	if dResp.Data.ID == 999 || dResp.Data.Status != StatusDigesterNormal || dResp.Data.LastTripID != 0 {
		t.Fatalf("digester DTO forgery not blocked: %+v", dResp.Data)
	}

	// 2. 伪造检测 passed=true、未来 checkedAt=2099、伪造 checker
	cBody := fmt.Sprintf(`{"plantId":1,"digesterId":%d,"checkNo":"DTO-CHK","h2sPpm":320,"ch4Pct":60,"passed":true,"checkedAt":"2099-01-01T00:00:00Z","checker":"伪造检测人"}`, dResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-sludge-gas/gas-checks", bytes.NewBufferString(cBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected gas check code %d: %s", w.Code, w.Body.String())
	}
	var cResp struct {
		Data GasQualityCheck `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cResp); err != nil {
		t.Fatal(err)
	}
	if cResp.Data.Passed || cResp.Data.Checker != "沼气运行专员" || cResp.Data.CheckedAt == nil || cResp.Data.CheckedAt.Year() >= 2099 {
		t.Fatalf("gas check DTO forgery not blocked: %+v", cResp.Data)
	}

	// 3. 伪造 CHP 运行记录 status=已核销、reviewer
	chpBody := fmt.Sprintf(`{"plantId":1,"digesterId":%d,"runNo":"DTO-CHP","periodMonth":"2026-12","biogasNm3":8000,"powerKwh":16000,"heatGj":70,"status":"已核销","reviewer":"伪造复核人"}`, d.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-sludge-gas/chp-runs", bytes.NewBufferString(chpBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected chp run code %d: %s", w.Code, w.Body.String())
	}
	var chpResp struct {
		Data ChpRunLog `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &chpResp); err != nil {
		t.Fatal(err)
	}
	if chpResp.Data.Status != StatusChpPending || chpResp.Data.Reviewer != "" || chpResp.Data.Operator != "沼气运行专员" {
		t.Fatalf("chp run DTO forgery not blocked: %+v", chpResp.Data)
	}

	// 4. 伪造恢复申请 status=已恢复产气、approver
	rBody := fmt.Sprintf(`{"plantId":1,"digesterId":%d,"resumeNo":"DTO-RES","rectifyNote":"已更换脱硫剂","status":"已恢复产气","approver":"伪造审批人"}`, dResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-sludge-gas/resumes", bytes.NewBufferString(rBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected resume code %d: %s", w.Code, w.Body.String())
	}
	var rResp struct {
		Data GasResumeReq `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rResp); err != nil {
		t.Fatal(err)
	}
	if rResp.Data.Status != StatusResumePending || rResp.Data.Approver != "" || rResp.Data.Applicant != "沼气运行专员" {
		t.Fatalf("resume DTO forgery not blocked: %+v", rResp.Data)
	}
}

func TestScopeEmptyAndCrossPlantBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{DB: db}

	// 无 scope -> plantIDs 返回 false，query 返回 403
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	if ids, ok := h.plantIDs(ctx); ok || len(ids) != 0 {
		t.Fatal("missing scope must return ok=false and empty plantIDs")
	}
	if _, err := h.query(ctx, &BiogasDigester{}, false, false); err == nil {
		t.Fatal("missing scope query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != 403 {
			t.Fatalf("expected 403 for missing scope, got %v", err)
		}
	}

	// 非 admin 空范围 nil 与 []uint{}：GET 列表返回 200 []，带 ?plantId= 返回 403，写操作优先返回 403
	_ = seedDigester(t, db, 1, "SCOPE-EXIST")
	for idx, emptyScope := range []*mw.Scope{
		{UserID: 2, Role: "operator", PlantIDs: nil},
		{UserID: 2, Role: "operator", PlantIDs: []uint{}},
	} {
		rEmpty := gin.New()
		gEmpty := rEmpty.Group("/api/biz/t79-sludge-gas", func(c *gin.Context) {
			c.Set("sw.scope", emptyScope)
			c.Next()
		})
		Register(gEmpty, db)

		w := httptest.NewRecorder()
		rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-sludge-gas/digesters", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("case %d: empty scope GET expected 200, got %d: %s", idx, w.Code, w.Body.String())
		}
		if !bytes.Contains(w.Body.Bytes(), []byte(`"list":[]`)) {
			t.Fatalf("case %d: empty scope GET expected explicit empty array [], got %s", idx, w.Body.String())
		}

		// 带越权 ?plantId=1 返回 403
		w = httptest.NewRecorder()
		rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-sludge-gas/digesters?plantId=1", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope GET ?plantId=1 expected 403, got %d", idx, w.Code)
		}

		// 写操作即使传畸形 JSON 或非法 ID 也必须优先返回 403
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/api/biz/t79-sludge-gas/digesters", `{bad-json`},
			{http.MethodPost, "/api/biz/t79-sludge-gas/gas-checks", `{bad-json`},
			{http.MethodPost, "/api/biz/t79-sludge-gas/chp-runs", `{bad-json`},
			{http.MethodPut, "/api/biz/t79-sludge-gas/chp-runs/abc/verify", `{}`},
			{http.MethodPost, "/api/biz/t79-sludge-gas/resumes", `{bad-json`},
			{http.MethodPut, "/api/biz/t79-sludge-gas/resumes/abc/approve", `{}`},
		} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rEmpty.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("case %d: empty scope %s %s expected 403 first, got %d: %s", idx, tc.method, tc.path, w.Code, w.Body.String())
			}
		}
	}

	// 跨厂站查询拦截
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: []uint{1}})
	ctx.Request = httptest.NewRequest(http.MethodGet, "/?plantId=2", nil)
	if _, err := h.query(ctx, &BiogasDigester{}, false, false); err == nil {
		t.Fatal("cross-plant query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != 403 {
			t.Fatalf("expected cross-plant 403, got %v", err)
		}
	}

	// 厂站 1 尝试关联厂站 2 的消化池提交检测/CHP/恢复单 -> 全部必须拒绝
	dPlant2 := seedDigester(t, db, 2, "P2-ONLY")
	now := time.Now()
	if err := CreateGasCheck(db, &GasQualityCheck{
		PlantID: 1, DigesterID: dPlant2.ID, CheckNo: "X-PLANT-CHK", H2sPpm: 80, Ch4Pct: 60,
		CheckedAt: &now, Checker: "检测员", CheckerUserID: 2,
	}, now); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant gas check, got %v", err)
	}
	if err := CreateChpRun(db, &ChpRunLog{
		PlantID: 1, DigesterID: dPlant2.ID, RunNo: "X-PLANT-CHP", PeriodMonth: "2026-12",
		BiogasNm3: 1000, PowerKwh: 2000, HeatGj: 10, Operator: "操作员", OperatorUserID: 2,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant chp run, got %v", err)
	}
	if err := CreateResumeReq(db, &GasResumeReq{
		PlantID: 1, DigesterID: dPlant2.ID, ResumeNo: "X-PLANT-RES",
		RectifyNote: "跨厂站测试", Applicant: "申请人", ApplicantUserID: 2,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant resume req, got %v", err)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "城东污水处理厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "城南再生水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&BiogasDigester{}, 6},
		{&GasQualityCheck{}, 6},
		{&ChpRunLog{}, 4},
		{&GasResumeReq{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	var flared []BiogasDigester
	if err := db.Where("status = ?", StatusDigesterFlared).Find(&flared).Error; err != nil {
		t.Fatal(err)
	}
	if len(flared) != 2 {
		t.Fatalf("expected 2 flared demo digesters, got %d", len(flared))
	}
	for _, d := range flared {
		if d.LastTripID == 0 || d.LastTripAt == nil {
			t.Fatalf("flared demo digester missing trip baseline: %+v", d)
		}
	}

	// 验证删除最小厂站后新增高 ID 厂站再执行 PolishDemoData，基于主键 P%02d 单号不撞 1062 且幂等
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 7}, OrgID: 107, Name: "西郊污泥处置厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("PolishDemoData after plant shift failed: %v", err)
		}
	}
}

func TestT79AuditRegressionsSludgeGas(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	if err := db.Create(&model.User{Base: model.Base{ID: 801}, Username: "sg_u1", Name: "运行员甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 802}, Username: "sg_u2", Name: "复核员乙"}).Error; err != nil {
		t.Fatal(err)
	}

	d := seedDigester(t, db, 1, "REG-DIG-1")

	// 1. P0-7: sameActor uid==0 fail-closed 与全部写/双签入口拒绝 uid==0
	if !sameActor(0, 10, "A", "B") || !sameActor(10, 0, "A", "B") || !sameActor(0, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either uid == 0")
	}
	if err := CreateGasCheck(db, &GasQualityCheck{
		PlantID: 1, DigesterID: d.ID, CheckNo: "UID0-CHK", H2sPpm: 50, Ch4Pct: 60,
		CheckedAt: &now, Checker: "匿名", CheckerUserID: 0,
	}, now); err == nil {
		t.Fatal("CreateGasCheck with uid==0 must be rejected")
	}
	if err := CreateChpRun(db, &ChpRunLog{
		PlantID: 1, DigesterID: d.ID, RunNo: "UID0-CHP", PeriodMonth: "2026-12",
		BiogasNm3: 1000, PowerKwh: 2000, HeatGj: 10, Operator: "匿名", OperatorUserID: 0,
	}); err == nil {
		t.Fatal("CreateChpRun with uid==0 must be rejected")
	}

	// 2. P0-7: 正常态禁止预填恢复单；停机检修态禁止录入检测覆盖状态且禁止预填恢复单
	if err := CreateResumeReq(db, &GasResumeReq{
		PlantID: 1, DigesterID: d.ID, ResumeNo: "PRE-RES-NORMAL",
		RectifyNote: "正常态预填", Applicant: "申请人", ApplicantUserID: 801,
	}); err == nil {
		t.Fatal("CreateResumeReq on normal digester must be rejected")
	}
	dMaint := seedDigester(t, db, 1, "REG-DIG-MAINT")
	if err := db.Model(&BiogasDigester{}).Where("id = ?", dMaint.ID).Update("status", StatusDigesterMaint).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateGasCheck(db, &GasQualityCheck{
		PlantID: 1, DigesterID: dMaint.ID, CheckNo: "MAINT-CHK", H2sPpm: 400, Ch4Pct: 50,
		CheckedAt: &now, Checker: "化验员", CheckerUserID: 801,
	}, now); err == nil {
		t.Fatal("CreateGasCheck on maintenance digester must be rejected")
	}
	var checkMaint BiogasDigester
	if err := db.First(&checkMaint, dMaint.ID).Error; err != nil {
		t.Fatal(err)
	}
	if checkMaint.Status != StatusDigesterMaint {
		t.Fatalf("maintenance status must not be overwritten, got %s", checkMaint.Status)
	}

	// 3. P0-7: 单调锁基线防倒退 & 复检合格后再次超标拦解锁
	tTripLate := now.Add(-5 * time.Minute)
	tripLate := GasQualityCheck{
		PlantID: 1, DigesterID: d.ID, CheckNo: "MONO-TRIP-LATE", H2sPpm: 350, Ch4Pct: 60,
		CheckedAt: &tTripLate, Checker: "化验员甲", CheckerUserID: 801,
	}
	if err := CreateGasCheck(db, &tripLate, now); err != nil {
		t.Fatal(err)
	}
	// 补录一条时间更早的超标记录，LastTripAt 不得倒退，LastTripID 应单调推进
	tTripEarly := now.Add(-15 * time.Minute)
	tripEarly := GasQualityCheck{
		PlantID: 1, DigesterID: d.ID, CheckNo: "MONO-TRIP-EARLY", H2sPpm: 380, Ch4Pct: 60,
		CheckedAt: &tTripEarly, Checker: "化验员甲", CheckerUserID: 801,
	}
	if err := CreateGasCheck(db, &tripEarly, now); err != nil {
		t.Fatal(err)
	}
	var gotD BiogasDigester
	if err := db.First(&gotD, d.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotD.LastTripAt == nil || !gotD.LastTripAt.Equal(tTripLate) {
		t.Fatalf("LastTripAt must remain monotonic %v, got %v", tTripLate, gotD.LastTripAt)
	}
	if gotD.LastTripID != tripEarly.ID {
		t.Fatalf("LastTripID expected %d, got %d", tripEarly.ID, gotD.LastTripID)
	}

	// 切火炬态提交恢复单，uid==0 被拒绝，正常 uid 成功
	if err := CreateResumeReq(db, &GasResumeReq{
		PlantID: 1, DigesterID: d.ID, ResumeNo: "UID0-RES",
		RectifyNote: "整改说明", Applicant: "匿名", ApplicantUserID: 0,
	}); err == nil {
		t.Fatal("CreateResumeReq with uid==0 must be rejected")
	}
	resReq := GasResumeReq{
		PlantID: 1, DigesterID: d.ID, ResumeNo: "REG-RES-1",
		RectifyNote: "更换脱硫剂", Applicant: "运行员甲", ApplicantUserID: 801,
	}
	if err := CreateResumeReq(db, &resReq); err != nil {
		t.Fatal(err)
	}

	// 锁后先录一次合格复测，再录一次超标复测（直接入库与走引擎均应拦解锁）
	tPass1 := tTripLate.Add(time.Minute)
	pass1 := GasQualityCheck{
		PlantID: 1, DigesterID: d.ID, CheckNo: "REG-PASS-1", H2sPpm: 60, Ch4Pct: 64,
		CheckedAt: &tPass1, Checker: "第三方复测员", CheckerUserID: 803,
	}
	if err := CreateGasCheck(db, &pass1, now); err != nil {
		t.Fatal(err)
	}
	tFailAfter := tTripLate.Add(2 * time.Minute)
	// 即使存在更晚的未达标记录，最新一条复测不合格也必须拦解锁
	failAfter := GasQualityCheck{
		PlantID: 1, DigesterID: d.ID, CheckNo: "REG-FAIL-AFTER", H2sPpm: 260, Ch4Pct: 60,
		Passed: false, CheckedAt: &tFailAfter, Checker: "第三方复测员", CheckerUserID: 803,
	}
	if err := db.Create(&failAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "复核员乙", 802, now); err == nil {
		t.Fatal("latest post-trip failed check must block resume approval even if earlier pass check exists")
	}

	// 再录一次最新合格复测（tTripLate+3m），随后测 uid==0 拒绝 & P0-1 带 ?plantId=abc 写后回读成功
	tPass2 := tTripLate.Add(3 * time.Minute)
	pass2 := GasQualityCheck{
		PlantID: 1, DigesterID: d.ID, CheckNo: "REG-PASS-2", H2sPpm: 50, Ch4Pct: 65,
		CheckedAt: &tPass2, Checker: "第三方复测员", CheckerUserID: 803,
	}
	if err := CreateGasCheck(db, &pass2, now); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResumeReq(db, resReq.ID, []uint{1}, "复核员乙", 0, now); err == nil {
		t.Fatal("ApproveResumeReq with uid==0 must be rejected")
	}

	// 4. P0-1 & P1-3: HTTP 测试 ?plantId=abc 写后回读成功（approveResume + verifyChpRun）与唯一键冲突 409
	r := gin.New()
	g := r.Group("/api/biz/t79-sludge-gas", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 802, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(g, db)

	// 唯一键冲突返回 HTTP 409
	dupBody := `{"plantId":1,"digesterCode":"REG-DIG-1","digesterName":"重复编码","maxH2sPpm":200,"minCh4Pct":55}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-sludge-gas/digesters", bytes.NewBufferString(dupBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate digesterCode expected 409, got %d: %s", w.Code, w.Body.String())
	}

	// PUT /resumes/:id/approve?plantId=abc 写后回读必须返回 200
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-sludge-gas/resumes/%d/approve?plantId=abc", resReq.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approveResume with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// 恢复正常产气后建一条 CHP 运行记录，再测试 uid==0 拒绝 & PUT /chp-runs/:id/verify?plantId=abc 写后回读 200
	runLog := ChpRunLog{
		PlantID: 1, DigesterID: d.ID, RunNo: "REG-CHP-1", PeriodMonth: "2026-12",
		BiogasNm3: 5000, PowerKwh: 9000, HeatGj: 40, Operator: "运行员甲", OperatorUserID: 801,
	}
	if err := CreateChpRun(db, &runLog); err != nil {
		t.Fatal(err)
	}
	if err := VerifyChpRun(db, runLog.ID, []uint{1}, "复核员乙", 0, now); err == nil {
		t.Fatal("VerifyChpRun with uid==0 must be rejected")
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-sludge-gas/chp-runs/%d/verify?plantId=abc", runLog.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT verifyChpRun with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}
}
