package orgtraining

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
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Int64

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	seq := testDBSeq.Add(1)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), seq)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedCourseAndCert(t *testing.T, db *gorm.DB, plantID uint, suffix string) (TrainCourse, PostCert) {
	t.Helper()
	course := TrainCourse{
		PlantID:     plantID,
		CourseCode:  "CS-" + suffix,
		CourseName:  "有限空间实训-" + suffix,
		Category:    "有限空间",
		CreditHours: 8,
		PassScore:   80,
	}
	if err := createCourse(db, []uint{plantID}, &course); err != nil {
		t.Fatal(err)
	}
	valid := time.Now().AddDate(0, 6, 0)
	cert := PostCert{
		PlantID:    plantID,
		CertNo:     "CERT-" + suffix,
		StaffName:  "张工",
		StaffCode:  "EMP-" + suffix,
		CourseID:   course.ID,
		ValidUntil: &valid,
	}
	if err := createCert(db, []uint{plantID}, &cert); err != nil {
		t.Fatal(err)
	}
	return course, cert
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t78-org-training", func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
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

func TestPlantScopeIsolationAndEmptyScope(t *testing.T) {
	db := openTestDB(t)
	c1, cert1 := seedCourseAndCert(t, db, 1, "P1")
	_, _ = seedCourseAndCert(t, db, 2, "P2")

	// ApplyPlantScope 空范围必须强制 1 = 0
	var count int64
	if err := httputil.ApplyPlantScope(db.Model(&TrainCourse{}), "plant_id", nil).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("empty plant scope leaked %d rows", count)
	}

	// 缺失 scope 返回 403
	rNil := newTestRouter(db, nil)
	if w := doJSON(t, rNil, http.MethodGet, "/api/biz/t78-org-training/courses", nil); w.Code != http.StatusForbidden {
		t.Fatalf("nil scope status=%d, want 403", w.Code)
	}

	// 非 admin 空范围返回 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: nil})
	if w := doJSON(t, rEmpty, http.MethodGet, "/api/biz/t78-org-training/certs", nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin empty scope status=%d, want 403", w.Code)
	}

	// 仅授权厂站 1：查询厂站 2 返回 403
	rP1 := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rP1, http.MethodGet, "/api/biz/t78-org-training/courses?plantId=2", nil); w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query status=%d, want 403", w.Code)
	}

	// 跨厂站关联课程（用厂站 2 创建证书但绑定厂站 1 的课程 c1）必须被拦截
	valid := time.Now().AddDate(1, 0, 0)
	badCert := PostCert{
		PlantID:    2,
		CertNo:     "CERT-CROSS-1",
		StaffName:  "跨厂测试员",
		StaffCode:  "EMP-X1",
		CourseID:   c1.ID,
		ValidUntil: &valid,
	}
	if err := createCert(db, []uint{1, 2}, &badCert); err == nil {
		t.Fatal("cross-plant course binding was accepted")
	}

	// 跨厂站提交考核（厂站 2 绑定厂站 1 的 cert1）必须被拦截
	badExam := TrainExam{
		PlantID:        2,
		CertID:         cert1.ID,
		ExamNo:         "EX-CROSS-1",
		Score:          95,
		Examiner:       "考官甲",
		ExaminerUserID: 21,
	}
	if err := createExam(db, []uint{1, 2}, &badExam, time.Now()); err == nil {
		t.Fatal("cross-plant cert exam was accepted")
	}
}

func TestForgedInputAndFutureTestedAtRejected(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 101}, Username: "examiner1", Name: "陈考官"}).Error; err != nil {
		t.Fatal(err)
	}
	_, cert := seedCourseAndCert(t, db, 1, "FORGE")

	// Engine 层直接传入未来时间 (> now + 1m) 必须拒绝
	now := time.Now()
	future := now.Add(2 * time.Minute)
	examFuture := TrainExam{
		PlantID:        1,
		CertID:         cert.ID,
		ExamNo:         "EX-FUTURE-1",
		Score:          95,
		TestedAt:       &future,
		Examiner:       "陈考官",
		ExaminerUserID: 101,
	}
	if err := createExam(db, []uint{1}, &examFuture, now); err == nil {
		t.Fatal("future testedAt was accepted by engine")
	}

	// HTTP 层伪造 id / status / passed / testedAt / examiner，必须被专用 DTO 忽略并由服务端重写
	r := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	forgedPayload := map[string]any{
		"id":             9999,
		"plantId":        1,
		"certId":         cert.ID,
		"examNo":         "EX-FORGE-LOW",
		"score":          72, // 及格线为 80，应被服务端判为不合格
		"passed":         true,
		"status":         "合格",
		"testedAt":       time.Now().Add(24 * time.Hour).Format(time.RFC3339),
		"examiner":       "伪造考官",
		"examinerUserId": 999,
	}
	w := doJSON(t, r, http.MethodPost, "/api/biz/t78-org-training/exams", forgedPayload)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status=%d body=%s", w.Code, w.Body.String())
	}
	var got TrainExam
	if err := db.Where("exam_no = ?", "EX-FORGE-LOW").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.ID == 9999 {
		t.Fatal("forged ID was honored")
	}
	if got.Passed || got.Status != "不合格" {
		t.Fatalf("server failed to compute passed/status: passed=%v status=%s", got.Passed, got.Status)
	}
	if got.ExaminerUserID != 101 || got.Examiner != "陈考官" {
		t.Fatalf("server failed to bind actor: uid=%d name=%s", got.ExaminerUserID, got.Examiner)
	}
	if got.TestedAt == nil || got.TestedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("server failed to overwrite forged testedAt: %v", got.TestedAt)
	}
}

func TestPreLockExamCannotUnlockAndDualSignConcurrentUnlock(t *testing.T) {
	db := openTestDB(t)
	_, cert := seedCourseAndCert(t, db, 1, "LOCK")

	t0 := time.Now().Add(-10 * time.Minute)
	// 锁岗前提交的合格考试
	preExam := TrainExam{
		PlantID:        1,
		CertID:         cert.ID,
		ExamNo:         "EX-PRE-LOCK",
		Score:          95,
		TestedAt:       &t0,
		Examiner:       "考官旧",
		ExaminerUserID: 201,
	}
	if err := createExam(db, []uint{1}, &preExam, t0); err != nil {
		t.Fatal(err)
	}
	if !preExam.Passed || preExam.Status != "合格" {
		t.Fatalf("expected preExam passed, got %v/%s", preExam.Passed, preExam.Status)
	}

	// 锁岗人 A (uid=301, name="Alice") 锁岗
	tLock := t0.Add(2 * time.Minute)
	locked, err := lockCert(db, cert.ID, []uint{1}, "Alice", 301, tLock)
	if err != nil {
		t.Fatal(err)
	}
	if locked.Status != "超期锁岗" || locked.LastLockID < preExam.ID || locked.LastLockAt == nil {
		t.Fatalf("unexpected locked state: %+v", locked)
	}

	// 1. 仅凭锁岗前合格考试，异人 C 解锁必须失败
	if _, err := unlockCert(db, cert.ID, []uint{1}, "Carol", 303, tLock.Add(time.Minute)); err == nil {
		t.Fatal("pre-lock passed exam unlocked cert")
	}

	// 2. 锁岗后提交不合格考试，解锁必须依然失败
	tFail := tLock.Add(2 * time.Minute)
	failExam := TrainExam{
		PlantID:        1,
		CertID:         cert.ID,
		ExamNo:         "EX-POST-FAIL",
		Score:          65,
		TestedAt:       &tFail,
		Examiner:       "Bob",
		ExaminerUserID: 302,
	}
	if err := createExam(db, []uint{1}, &failExam, tFail); err != nil {
		t.Fatal(err)
	}
	if _, err := unlockCert(db, cert.ID, []uint{1}, "Carol", 303, tFail.Add(time.Minute)); err == nil {
		t.Fatal("failed post-lock exam unlocked cert")
	}

	// 3. 锁岗后提交合格复训考试（考官 Bob, uid=302）
	tPass := tFail.Add(2 * time.Minute)
	passExam := TrainExam{
		PlantID:        1,
		CertID:         cert.ID,
		ExamNo:         "EX-POST-PASS",
		Score:          92,
		TestedAt:       &tPass,
		Examiner:       "Bob",
		ExaminerUserID: 302,
	}
	if err := createExam(db, []uint{1}, &passExam, tPass); err != nil {
		t.Fatal(err)
	}

	tUnlock := tPass.Add(time.Minute)
	// 锁岗人同 ID 解锁拦截
	if _, err := unlockCert(db, cert.ID, []uint{1}, "OtherName", 301, tUnlock); err == nil {
		t.Fatal("locker same userID unlocked cert")
	}
	// 锁岗人姓名大小写/空格兜底拦截
	if _, err := unlockCert(db, cert.ID, []uint{1}, "  alice ", 999, tUnlock); err == nil {
		t.Fatal("locker same name (case-insensitive) unlocked cert")
	}
	// 复训考官同 ID 解锁拦截
	if _, err := unlockCert(db, cert.ID, []uint{1}, "OtherName", 302, tUnlock); err == nil {
		t.Fatal("examiner same userID unlocked cert")
	}
	// 复训考官姓名大小写/空格兜底拦截
	if _, err := unlockCert(db, cert.ID, []uint{1}, " BOB ", 998, tUnlock); err == nil {
		t.Fatal("examiner same name (case-insensitive) unlocked cert")
	}

	// 4. 独立复核人 Carol (uid=303) 8 协程并发解锁，仅 1 次成功
	prevValid := *locked.ValidUntil
	var wg sync.WaitGroup
	var okCount int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := unlockCert(db, cert.ID, []uint{1}, "Carol", 303, tUnlock); err == nil {
				atomic.AddInt32(&okCount, 1)
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent unlock ok=%d, want 1", okCount)
	}

	var after PostCert
	if err := db.First(&after, cert.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.Status != "在岗有效" || after.UnlockerUserID != 303 || after.Unlocker != "Carol" {
		t.Fatalf("unexpected unlocked cert: %+v", after)
	}
	expectedMin := prevValid.AddDate(1, 0, 0).Add(-time.Second)
	if after.ValidUntil == nil || after.ValidUntil.Before(expectedMin) {
		t.Fatalf("validUntil was not extended by 1 year: before=%v after=%v", prevValid, after.ValidUntil)
	}
}

func TestTeacherFeeDedupAndConcurrentApprove(t *testing.T) {
	db := openTestDB(t)
	fee1 := TeacherFee{
		PlantID:         1,
		FeeNo:           "FEE-202612-01",
		TeacherCode:     "TCH-001",
		TeacherName:     "王高工",
		PeriodMonth:     "2026-12",
		Hours:           10,
		HourlyRateYuan:  300,
		TotalYuan:       999999, // 客户端伪造金额必须被服务端覆写
		Applicant:       "张三",
		ApplicantUserID: 401,
	}
	if err := createFee(db, []uint{1}, &fee1); err != nil {
		t.Fatal(err)
	}
	if fee1.TotalYuan != 3000 || fee1.Status != "待审批" {
		t.Fatalf("unexpected fee1 total/status: %v/%s", fee1.TotalYuan, fee1.Status)
	}

	// 同厂站同讲师同月重复申报必须返回 409 冲突
	dup := TeacherFee{
		PlantID:         1,
		FeeNo:           "FEE-202612-02",
		TeacherCode:     "TCH-001",
		TeacherName:     "王高工",
		PeriodMonth:     "2026-12",
		Hours:           4,
		HourlyRateYuan:  300,
		Applicant:       "李四",
		ApplicantUserID: 402,
	}
	err := createFee(db, []uint{1}, &dup)
	if err == nil {
		t.Fatal("duplicate teacher fee in same month was accepted")
	}
	var re requestError
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %v", err)
	}

	// 申报人自审拦截
	if _, err := approveFee(db, fee1.ID, []uint{1}, "张三", 409, time.Now()); err == nil {
		t.Fatal("same name self-approval was accepted")
	}
	if _, err := approveFee(db, fee1.ID, []uint{1}, "其他名", 401, time.Now()); err == nil {
		t.Fatal("same userID self-approval was accepted")
	}

	// 异人 8 协程并发审批拨付，仅 1 次成功
	var wg sync.WaitGroup
	var okCount int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := approveFee(db, fee1.ID, []uint{1}, "财务主任", 405, time.Now()); err == nil {
				atomic.AddInt32(&okCount, 1)
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent approve ok=%d, want 1", okCount)
	}

	var got TeacherFee
	if err := db.First(&got, fee1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "已拨付" || got.ApproverUserID != 405 || got.ApprovedAt == nil {
		t.Fatalf("unexpected approved fee: %+v", got)
	}
}

func TestDemoDataIdempotent(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "清源一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "清源二厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	checks := []struct {
		model any
		want  int64
	}{
		{&TrainCourse{}, 4},
		{&PostCert{}, 4},
		{&TrainExam{}, 2},
		{&TeacherFee{}, 2},
	}
	for _, tc := range checks {
		var n int64
		if err := db.Model(tc.model).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != tc.want {
			t.Fatalf("%T count=%d, want %d", tc.model, n, tc.want)
		}
	}
}

func TestRegressionT78AuditOrgTraining(t *testing.T) {
	db := openTestDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "二厂"}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 列表空结果必须返回 [] 而非 null
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}})
	for _, ep := range []string{"/courses", "/certs", "/exams", "/fees"} {
		w := doJSON(t, rEmpty, http.MethodGet, "/api/biz/t78-org-training"+ep, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty list %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		var body struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if string(body.Data["list"]) != "[]" {
			t.Fatalf("empty list %s got %s, want []", ep, string(body.Data["list"]))
		}
	}

	// 2. 复训合格后再次不合格，严禁凭历史合格单解锁
	c1, cert := seedCourseAndCert(t, db, 1, "REEXAM")
	t0 := time.Now().Add(-20 * time.Minute)
	if _, err := lockCert(db, cert.ID, []uint{1}, "安全员甲", 501, t0); err != nil {
		t.Fatal(err)
	}
	tPass := t0.Add(5 * time.Minute)
	passExam := TrainExam{
		PlantID: 1, CertID: cert.ID, ExamNo: "EX-PASS-THEN-FAIL-1",
		Score: 90, TestedAt: &tPass, Examiner: "考官乙", ExaminerUserID: 502,
	}
	if err := createExam(db, []uint{1}, &passExam, tPass); err != nil {
		t.Fatal(err)
	}
	tFail := tPass.Add(5 * time.Minute)
	failExam := TrainExam{
		PlantID: 1, CertID: cert.ID, ExamNo: "EX-PASS-THEN-FAIL-2",
		Score: 55, TestedAt: &tFail, Examiner: "考官乙", ExaminerUserID: 502,
	}
	if err := createExam(db, []uint{1}, &failExam, tFail); err != nil {
		t.Fatal(err)
	}
	if _, err := unlockCert(db, cert.ID, []uint{1}, "复核人丙", 503, tFail.Add(time.Minute)); err == nil {
		t.Fatal("cert unlocked despite latest post-lock exam being failed")
	}

	// 3. uid == 0 或 name == "" 全部写入口拒绝
	if _, err := lockCert(db, cert.ID, []uint{1}, "无ID人员", 0, time.Now()); err == nil {
		t.Fatal("lockCert accepted uid == 0")
	}
	if _, err := unlockCert(db, cert.ID, []uint{1}, "无ID复核", 0, time.Now()); err == nil {
		t.Fatal("unlockCert accepted uid == 0")
	}
	exZero := TrainExam{PlantID: 1, CertID: cert.ID, ExamNo: "EX-UID0", Score: 90, Examiner: "无ID考官", ExaminerUserID: 0}
	if err := createExam(db, []uint{1}, &exZero, time.Now()); err == nil {
		t.Fatal("createExam accepted uid == 0")
	}
	feeZero := TeacherFee{
		PlantID: 1, FeeNo: "FEE-UID0", TeacherCode: "TCH-Z", TeacherName: "张讲师",
		PeriodMonth: "2026-10", Hours: 4, HourlyRateYuan: 200, Applicant: "无ID申报", ApplicantUserID: 0,
	}
	if err := createFee(db, []uint{1}, &feeZero); err == nil {
		t.Fatal("createFee accepted uid == 0")
	}
	feeTiny := TeacherFee{
		PlantID: 1, FeeNo: "FEE-TINY", TeacherCode: "TCH-T", TeacherName: "小额讲师",
		PeriodMonth: "2026-10", Hours: 0.001, HourlyRateYuan: 200, Applicant: "申报甲", ApplicantUserID: 601,
	}
	if err := createFee(db, []uint{1}, &feeTiny); err == nil {
		t.Fatal("createFee accepted hours that round2 to 0")
	}
	feeValid := TeacherFee{
		PlantID: 1, FeeNo: "FEE-OK-UID", TeacherCode: "TCH-OK", TeacherName: "王讲师",
		PeriodMonth: "2026-10", Hours: 4, HourlyRateYuan: 200, Applicant: "申报甲", ApplicantUserID: 601,
	}
	if err := createFee(db, []uint{1}, &feeValid); err != nil {
		t.Fatal(err)
	}
	if _, err := approveFee(db, feeValid.ID, []uint{1}, "无ID审批", 0, time.Now()); err == nil {
		t.Fatal("approveFee accepted uid == 0")
	}

	// 4. 新建已过期证书不得置在岗有效
	past := time.Now().Add(-24 * time.Hour)
	expiredCert := PostCert{
		PlantID: 1, CertNo: "CERT-EXPIRED-NEW", StaffName: "过期员", StaffCode: "EMP-EXP",
		CourseID: c1.ID, ValidUntil: &past,
	}
	if err := createCert(db, []uint{1}, &expiredCert); err != nil {
		t.Fatal(err)
	}
	if expiredCert.Status != "超期锁岗" || expiredCert.LastLockAt == nil {
		t.Fatalf("expired new cert should be locked, got status=%s lastLockAt=%v", expiredCert.Status, expiredCert.LastLockAt)
	}

	// 5. 唯一键冲突返回 409
	wDup := doJSON(t, rEmpty, http.MethodPost, "/api/biz/t78-org-training/courses", map[string]any{
		"plantId": 1, "courseCode": c1.CourseCode, "courseName": "重复课程", "category": "有限空间", "creditHours": 4, "passScore": 80,
	})
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate course status=%d want 409 body=%s", wDup.Code, wDup.Body.String())
	}

	// 6. 跨自然月 PolishDemoData 幂等不撞唯一索引
	m1 := time.Date(2026, 11, 15, 10, 0, 0, 0, time.Local)
	m2 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	if err := polishDemoDataAt(db, m1); err != nil {
		t.Fatalf("month1 polish failed: %v", err)
	}
	if err := polishDemoDataAt(db, m2); err != nil {
		t.Fatalf("month2 polish failed: %v", err)
	}
	if err := polishDemoDataAt(db, m2); err != nil {
		t.Fatalf("month2 repeat polish failed: %v", err)
	}
	var feeCount int64
	if err := db.Model(&TeacherFee{}).Where("fee_no LIKE ?", "OT-FEE-%").Count(&feeCount).Error; err != nil {
		t.Fatal(err)
	}
	if feeCount != 4 {
		t.Fatalf("cross-month demo fee count=%d, want 4", feeCount)
	}
}
