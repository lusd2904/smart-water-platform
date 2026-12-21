package contractorhse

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

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:ch_%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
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
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedContractor(t *testing.T, db *gorm.DB, plantID uint, code string, dueAt time.Time) ContractorProfile {
	t.Helper()
	c := ContractorProfile{
		PlantID:      plantID,
		UnitCode:     code,
		UnitName:     "测试承包商-" + code,
		LicenseNo:    "LIC-" + code,
		LicenseDueAt: &dueAt,
	}
	if err := CreateContractor(db, &c, time.Now()); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLicenseExpiryAndSuspendedBlocksTraining(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	expired := seedContractor(t, db, 1, "EXP-1", now.Add(-24*time.Hour))
	if expired.Status != StatusContractorExpired {
		t.Fatalf("expected %s, got %s", StatusContractorExpired, expired.Status)
	}

	validUntil := now.Add(30 * 24 * time.Hour)
	tr := SafetyTraining{
		PlantID:       1,
		ContractorID:  expired.ID,
		TrainNo:       "TR-EXP-1",
		WorkerName:    "陈师傅",
		Score:         95,
		ValidUntil:    &validUntil,
		Trainer:       "安全员甲",
		TrainerUserID: 10,
	}
	if err := CreateTraining(db, &tr, now); err == nil {
		t.Fatal("expired contractor should not issue training permit")
	}

	// 建档时有效，但办理培训时已过期，应被实时拦截
	soon := seedContractor(t, db, 1, "SOON-1", now.Add(time.Hour))
	if soon.Status != StatusContractorActive {
		t.Fatalf("expected %s, got %s", StatusContractorActive, soon.Status)
	}
	futureNow := now.Add(2 * time.Hour)
	futureValid := futureNow.Add(30 * 24 * time.Hour)
	tr2 := SafetyTraining{
		PlantID:       1,
		ContractorID:  soon.ID,
		TrainNo:       "TR-EXP-2",
		WorkerName:    "李师傅",
		Score:         90,
		ValidUntil:    &futureValid,
		Trainer:       "安全员甲",
		TrainerUserID: 10,
	}
	if err := CreateTraining(db, &tr2, futureNow); err == nil {
		t.Fatal("contractor whose license expired later should be blocked")
	}
	var refreshedSoon ContractorProfile
	if err := db.First(&refreshedSoon, soon.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshedSoon.Status != StatusContractorExpired {
		t.Fatalf("expected expired contractor status persisted as %s, got %s", StatusContractorExpired, refreshedSoon.Status)
	}

	// 熔断停工承包商禁办入场证
	active := seedContractor(t, db, 1, "SUS-1", now.Add(365*24*time.Hour))
	v := ViolationRecord{
		PlantID:        1,
		ContractorID:   active.ID,
		RecordNo:       "VIO-RED-1",
		Category:       ViolationRedline,
		Points:         12,
		Detail:         "无票进入有限空间作业",
		Reporter:       "监察员",
		ReporterUserID: 11,
	}
	if err := CreateViolation(db, &v, now); err != nil {
		t.Fatal(err)
	}
	tr3 := SafetyTraining{
		PlantID:       1,
		ContractorID:  active.ID,
		TrainNo:       "TR-SUS-1",
		WorkerName:    "周师傅",
		Score:         98,
		ValidUntil:    &validUntil,
		Trainer:       "安全员甲",
		TrainerUserID: 10,
	}
	if err := CreateTraining(db, &tr3, now); err == nil {
		t.Fatal("suspended contractor should be blocked from issuing training permit")
	}
}

func TestTrainingScoreAndValidityGate(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	c := seedContractor(t, db, 1, "TRN-OK", now.Add(365*24*time.Hour))
	futureValid := now.Add(90 * 24 * time.Hour)
	pastValid := now.Add(-time.Hour)

	low := SafetyTraining{
		PlantID:       1,
		ContractorID:  c.ID,
		TrainNo:       "T-LOW",
		WorkerName:    "王小二",
		Score:         79.5,
		Passed:        true,
		PermitStatus:  PermitIssued,
		ValidUntil:    &futureValid,
		Trainer:       "培训员",
		TrainerUserID: 21,
	}
	if err := CreateTraining(db, &low, now); err != nil {
		t.Fatal(err)
	}
	if low.Passed || low.PermitStatus != PermitBlocked {
		t.Fatalf("score<80 expected blocked, got passed=%v status=%s", low.Passed, low.PermitStatus)
	}

	expiredPermit := SafetyTraining{
		PlantID:       1,
		ContractorID:  c.ID,
		TrainNo:       "T-EXP",
		WorkerName:    "赵小三",
		Score:         85,
		ValidUntil:    &pastValid,
		Trainer:       "培训员",
		TrainerUserID: 21,
	}
	if err := CreateTraining(db, &expiredPermit, now); err != nil {
		t.Fatal(err)
	}
	if !expiredPermit.Passed || expiredPermit.PermitStatus != PermitExpired {
		t.Fatalf("expired validUntil expected %s, got passed=%v status=%s", PermitExpired, expiredPermit.Passed, expiredPermit.PermitStatus)
	}

	okTrain := SafetyTraining{
		PlantID:       1,
		ContractorID:  c.ID,
		TrainNo:       "T-PASS",
		WorkerName:    "孙小四",
		Score:         80,
		ValidUntil:    &futureValid,
		Trainer:       "培训员",
		TrainerUserID: 21,
	}
	if err := CreateTraining(db, &okTrain, now); err != nil {
		t.Fatal(err)
	}
	if !okTrain.Passed || okTrain.PermitStatus != PermitIssued {
		t.Fatalf("score=80 valid expected %s, got passed=%v status=%s", PermitIssued, okTrain.Passed, okTrain.PermitStatus)
	}
}

func TestConcurrentViolationsAtomicSuspendAt12(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	c := seedContractor(t, db, 1, "CONC-1", now.Add(365*24*time.Hour))

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			v := ViolationRecord{
				PlantID:        1,
				ContractorID:   c.ID,
				RecordNo:       fmt.Sprintf("CONC-V-%d", idx),
				Category:       ViolationGeneral,
				Points:         2,
				Detail:         "高处作业未系双钩安全带",
				Reporter:       "安全巡查员",
				ReporterUserID: 31,
			}
			errs <- CreateViolation(db, &v, time.Now())
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent violation failed: %v", err)
		}
	}

	var got ContractorProfile
	if err := db.First(&got, c.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.PointsTotal != 12 {
		t.Fatalf("expected atomic PointsTotal=12, got %d", got.PointsTotal)
	}
	if got.Status != StatusContractorSuspended {
		t.Fatalf("expected status=%s, got %s", StatusContractorSuspended, got.Status)
	}
	if got.LastSuspendID == 0 || got.LastSuspendAt == nil {
		t.Fatalf("expected LastSuspendID/LastSuspendAt populated, got id=%d at=%v", got.LastSuspendID, got.LastSuspendAt)
	}

	var trig ViolationRecord
	if err := db.First(&trig, got.LastSuspendID).Error; err != nil {
		t.Fatal(err)
	}
	if trig.Status != ViolationSuspended {
		t.Fatalf("trigger violation expected %s, got %s", ViolationSuspended, trig.Status)
	}
}

func TestPreSuspendResumeRejectedAndDualSignReset(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().Add(-10 * time.Minute)
	c := seedContractor(t, db, 1, "RES-1", time.Now().Add(365*24*time.Hour))

	// 1. 熔断前提交的整改单
	preResume := ResumeApproval{
		PlantID:         1,
		ContractorID:    c.ID,
		ResumeNo:        "RES-PRE-1",
		RectifySummary:  "提前提交的整改单",
		RectifyPassed:   true,
		Applicant:       "Alice",
		ApplicantUserID: 101,
	}
	if err := CreateResume(db, &preResume, t0); err != nil {
		t.Fatal(err)
	}

	// 2. 触发 12 分熔断
	tSuspend := t0.Add(time.Minute)
	for i := 1; i <= 4; i++ {
		v := ViolationRecord{
			PlantID:        1,
			ContractorID:   c.ID,
			RecordNo:       fmt.Sprintf("RES-V-%d", i),
			Category:       ViolationGeneral,
			Points:         3,
			Detail:         "施工现场临时用电未落实三级配电",
			Reporter:       "安全巡检员",
			ReporterUserID: 99,
		}
		if err := CreateViolation(db, &v, tSuspend.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	// 熔断前整改单不得复工
	if err := ApproveResume(db, preResume.ID, []uint{1}, "Bob", 102, false, tSuspend.Add(2*time.Minute)); err == nil {
		t.Fatal("pre-suspend resume must be rejected")
	}

	// 3. 熔断后提交但 RectifyPassed=false 不得复工
	unpassed := ResumeApproval{
		PlantID:         1,
		ContractorID:    c.ID,
		ResumeNo:        "RES-UNPASS",
		RectifySummary:  "尚未复验合格",
		RectifyPassed:   false,
		Applicant:       "Alice",
		ApplicantUserID: 101,
	}
	if err := CreateResume(db, &unpassed, tSuspend.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, unpassed.ID, []uint{1}, "Bob", 102, false, tSuspend.Add(3*time.Minute)); err == nil {
		t.Fatal("rectifyPassed=false must be rejected")
	}

	// 4. 熔断后提交合格整改单
	validResume := ResumeApproval{
		PlantID:         1,
		ContractorID:    c.ID,
		ResumeNo:        "RES-OK-1",
		RectifySummary:  "已停工整顿并经监理及安全部联合复验合格",
		RectifyPassed:   true,
		Applicant:       "Alice",
		ApplicantUserID: 101,
	}
	if err := CreateResume(db, &validResume, tSuspend.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 同人 UserID 审批拦截
	if err := ApproveResume(db, validResume.ID, []uint{1}, "DifferentName", 101, false, tSuspend.Add(5*time.Minute)); err == nil {
		t.Fatal("same userID approval must be rejected")
	}
	// 同人姓名大小写与空白兜底拦截
	if err := ApproveResume(db, validResume.ID, []uint{1}, "  ALICE ", 102, false, tSuspend.Add(5*time.Minute)); err == nil {
		t.Fatal("same name case-insensitive approval must be rejected")
	}
	// 跨厂站拦截
	if err := ApproveResume(db, validResume.ID, []uint{2}, "Bob", 102, false, tSuspend.Add(5*time.Minute)); err == nil {
		t.Fatal("cross-plant approval must be rejected")
	}

	// 并发异人双签仅 1 次成功，且复工清零记分
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ApproveResume(db, validResume.ID, []uint{1}, "Bob", 102, false, tSuspend.Add(6*time.Minute)); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent approval success, got %d", okCount)
	}

	var gotC ContractorProfile
	if err := db.First(&gotC, c.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotC.Status != StatusContractorActive || gotC.PointsTotal != 0 {
		t.Fatalf("expected active with 0 points, got status=%s points=%d", gotC.Status, gotC.PointsTotal)
	}
	var gotR ResumeApproval
	if err := db.First(&gotR, validResume.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotR.Status != ResumeApproved || gotR.ApproverUserID != 102 || gotR.ApprovedAt == nil {
		t.Fatalf("expected approved resume, got %+v", gotR)
	}
}

func TestFutureTimestampAndDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now()
	c := seedContractor(t, db, 1, "TIME-1", now.Add(365*24*time.Hour))
	future := now.Add(2 * time.Minute)
	validUntil := now.Add(30 * 24 * time.Hour)

	if err := CreateTraining(db, &SafetyTraining{
		PlantID: 1, ContractorID: c.ID, TrainNo: "FT-1", WorkerName: "甲", Score: 90,
		ValidUntil: &validUntil, TestedAt: &future, Trainer: "培训员", TrainerUserID: 1,
	}, now); err == nil {
		t.Fatal("future testedAt must be rejected")
	}
	if err := CreateViolation(db, &ViolationRecord{
		PlantID: 1, ContractorID: c.ID, RecordNo: "FV-1", Category: ViolationGeneral, Points: 3,
		Detail: "违章测试", OccurredAt: &future, Reporter: "巡查员", ReporterUserID: 1,
	}, now); err == nil {
		t.Fatal("future occurredAt must be rejected")
	}
	if err := CreateResume(db, &ResumeApproval{
		PlantID: 1, ContractorID: c.ID, ResumeNo: "FR-1", RectifySummary: "整改说明",
		RectifyPassed: true, SubmittedAt: &future, Applicant: "申请人", ApplicantUserID: 1,
	}, now); err == nil {
		t.Fatal("future submittedAt must be rejected")
	}

	// HTTP 层专用 DTO 防伪造验证
	gin.SetMode(gin.TestMode)
	if err := db.Create(&model.User{Base: model.Base{ID: 50}, Username: "hse_admin", Name: "安环专员"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	g := r.Group("/api/biz/t76-contractor-hse", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 50, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 1. 伪造过期的承包商状态为正常准入
	body := fmt.Sprintf(`{"id":999,"plantId":1,"unitCode":"DTO-EXP","unitName":"过期单位","licenseNo":"L-1","licenseDueAt":"%s","status":"正常准入","pointsTotal":9}`, now.Add(-time.Hour).Format(time.RFC3339))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t76-contractor-hse/contractors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected http code %d: %s", w.Code, w.Body.String())
	}
	var cResp struct {
		Data ContractorProfile `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cResp); err != nil {
		t.Fatal(err)
	}
	if cResp.Data.ID == 999 || cResp.Data.Status != StatusContractorExpired || cResp.Data.PointsTotal != 0 {
		t.Fatalf("contractor DTO forgery not blocked: %+v", cResp.Data)
	}

	// 2. 伪造培训 passed/permitStatus/testedAt/trainer
	tBody := fmt.Sprintf(`{"plantId":1,"contractorId":%d,"trainNo":"DTO-TRN","workerName":"吴师傅","score":65,"passed":true,"permitStatus":"已签入场证","testedAt":"2099-01-01T00:00:00Z","trainer":"伪造培训员","validUntil":"%s"}`, c.ID, validUntil.Format(time.RFC3339))
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t76-contractor-hse/trainings", bytes.NewBufferString(tBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected training code %d: %s", w.Code, w.Body.String())
	}
	var tResp struct {
		Data SafetyTraining `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &tResp); err != nil {
		t.Fatal(err)
	}
	if tResp.Data.Passed || tResp.Data.PermitStatus != PermitBlocked || tResp.Data.Trainer != "安环专员" || tResp.Data.TestedAt == nil || tResp.Data.TestedAt.Year() >= 2099 {
		t.Fatalf("training DTO forgery not blocked: %+v", tResp.Data)
	}

	// 3. 伪造复工 status/approver/submittedAt
	rBody := fmt.Sprintf(`{"plantId":1,"contractorId":%d,"resumeNo":"DTO-RES","rectifySummary":"整改完毕","rectifyPassed":true,"status":"已复工解锁","approver":"伪造审批人","submittedAt":"2099-01-01T00:00:00Z"}`, c.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t76-contractor-hse/resumes", bytes.NewBufferString(rBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected resume code %d: %s", w.Code, w.Body.String())
	}
	var rResp struct {
		Data ResumeApproval `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rResp); err != nil {
		t.Fatal(err)
	}
	if rResp.Data.Status != ResumePending || rResp.Data.Approver != "" || rResp.Data.Applicant != "安环专员" || rResp.Data.SubmittedAt == nil || rResp.Data.SubmittedAt.Year() >= 2099 {
		t.Fatalf("resume DTO forgery not blocked: %+v", rResp.Data)
	}
}

func TestScopeEmptyAndCrossPlantBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{DB: db}

	// 无 scope
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	if len(h.plantIDs(ctx)) != 0 {
		t.Fatal("missing scope must return empty plantIDs")
	}

	// 非 admin 空范围 nil
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: nil})
	if h.authorized(ctx, 1) {
		t.Fatal("non-admin nil scope must not authorize plant")
	}
	if _, err := h.query(ctx, &ContractorProfile{}); err == nil {
		t.Fatal("non-admin nil scope query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != 403 {
			t.Fatalf("expected 403, got %v", err)
		}
	}

	// 非 admin 空切片 []uint{}
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: []uint{}})
	if _, err := h.query(ctx, &ContractorProfile{}); err == nil {
		t.Fatal("non-admin empty scope query must fail")
	}

	// 跨厂站查询与关联承包商校验
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: []uint{1}})
	ctx.Request = httptest.NewRequest(http.MethodGet, "/?plantId=2", nil)
	if _, err := h.query(ctx, &ContractorProfile{}); err == nil {
		t.Fatal("cross-plant query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != 403 {
			t.Fatalf("expected cross-plant 403, got %v", err)
		}
	}

	// 厂站 1 尝试关联厂站 2 的承包商提交违章 -> 必须拒绝
	cPlant2 := seedContractor(t, db, 2, "P2-ONLY", time.Now().Add(365*24*time.Hour))
	err := CreateViolation(db, &ViolationRecord{
		PlantID:        1,
		ContractorID:   cPlant2.ID,
		RecordNo:       "X-PLANT-V1",
		Category:       ViolationGeneral,
		Points:         3,
		Detail:         "跨厂站关联测试",
		Reporter:       "安全员",
		ReporterUserID: 2,
	}, time.Now())
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant contractor, got %v", err)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "城东净水厂"}).Error; err != nil {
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
		{&ContractorProfile{}, 6},
		{&SafetyTraining{}, 4},
		{&ViolationRecord{}, 4},
		{&ResumeApproval{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}
}

func TestRedlineRequires12PointsAndHTTPAuditRegressions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 81}, Username: "hse81", Name: "安环审批人"}).Error; err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	c := seedContractor(t, db, 1, "RED-CHK", now.Add(365*24*time.Hour))

	// 1. 红线违章必须固定 12 分
	if err := CreateViolation(db, &ViolationRecord{
		PlantID: 1, ContractorID: c.ID, RecordNo: "RED-BAD-PTS",
		Category: ViolationRedline, Points: 6, Detail: "尝试用6分登记红线违章",
		Reporter: "巡查员", ReporterUserID: 80,
	}, now); err == nil {
		t.Fatal("redline violation with points != 12 must be rejected")
	}

	// 2. 空范围调用 PUT /resumes/:id/approve 即使无用户记录也必须优先返回 403
	rEmpty := gin.New()
	gEmpty := rEmpty.Group("/api/biz/t76-contractor-hse", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 9999, Role: "operator", PlantIDs: []uint{}})
		ctx.Next()
	})
	Register(gEmpty, db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/biz/t76-contractor-hse/resumes/1/approve", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rEmpty.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on empty scope PUT approveResume, got %d body=%s", w.Code, w.Body.String())
	}

	// 3. 合法范围路由器
	r := gin.New()
	g := r.Group("/api/biz/t76-contractor-hse", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 81, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 4. GET /contractors?contractorId=1 不得触发 Unknown column 'contractor_id' 500
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-contractor-hse/contractors?contractorId=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /contractors?contractorId=1 expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 5. 空列表接口统一返回 JSON [] 而非 null
	for _, p := range []string{"/trainings", "/violations", "/resumes"} {
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-contractor-hse"+p, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s expected 200 with empty array [], got %d body=%s", p, w.Code, w.Body.String())
		}
	}

	// 6. 唯一键冲突返回 HTTP 409
	dupBody := fmt.Sprintf(`{"plantId":1,"unitCode":"RED-CHK","unitName":"重复编码单位","licenseNo":"L-DUP","licenseDueAt":"%s"}`, now.Add(24*time.Hour).Format(time.RFC3339))
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t76-contractor-hse/contractors", bytes.NewBufferString(dupBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate unitCode, got %d body=%s", w.Code, w.Body.String())
	}

	// 7. PUT /resumes/:id/approve?plantId=abc 写后回读成功返回 200
	tSuspend := now.Add(-5 * time.Minute)
	if err := CreateViolation(db, &ViolationRecord{
		PlantID: 1, ContractorID: c.ID, RecordNo: "RED-OK-12",
		Category: ViolationRedline, Points: 12, Detail: "触发红线12分熔断",
		Reporter: "巡查员", ReporterUserID: 80,
	}, tSuspend); err != nil {
		t.Fatal(err)
	}
	res := ResumeApproval{
		PlantID: 1, ContractorID: c.ID, ResumeNo: "RES-PUT-READBACK",
		RectifySummary: "已整改复验通过", RectifyPassed: true,
		Applicant: "申请人甲", ApplicantUserID: 80,
	}
	if err := CreateResume(db, &res, tSuspend.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t76-contractor-hse/resumes/%d/approve?plantId=abc", res.ID), bytes.NewBufferString(`{"reject":false}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approveResume with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
}
