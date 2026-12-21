package citizenopen

import (
	"bytes"
	"encoding/json"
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

func seedSession(t *testing.T, db *gorm.DB, plantID uint, code string, capacity int) OpenSession {
	t.Helper()
	openAt := time.Now().UTC().Add(48 * time.Hour)
	s := OpenSession{
		PlantID:     plantID,
		SessionCode: code,
		Title:       "透明水厂公众开放日-" + code,
		OpenDate:    &openAt,
		MaxCapacity: capacity,
		LeadGuide:   "讲解员甲",
	}
	if err := CreateSession(db, &s, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConcurrentBookingNoOversellNoNegativeSeats(t *testing.T) {
	db := testDB(t)
	// 容量 12，10 个并发协程各抢约 3 人，最多且恰好成功 4 次，剩余名额为 0 且状态自动变为已满员。
	sess := seedSession(t, db, 1, "SES-CONC-1", 12)

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			now := time.Now().UTC()
			b := OpenBooking{
				PlantID:       1,
				SessionID:     sess.ID,
				BookingNo:     fmt.Sprintf("BK-CONC-%02d", idx),
				GroupName:     fmt.Sprintf("市民研学团-%02d", idx),
				ContactName:   "联系人",
				ContactPhone:  "13800138000",
				VisitorCount:  3,
				HasMinors:     false,
				BookedAt:      &now,
				Creator:       "登记员甲",
				CreatorUserID: 101,
			}
			if err := CreateBooking(db, &b, []uint{1}, now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if okCount != 4 {
		t.Fatalf("concurrent booking okCount=%d, want 4", okCount)
	}
	var got OpenSession
	if err := db.First(&got, sess.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.RemainingSeats != 0 || got.Status != SessionStatusFull {
		t.Fatalf("after concurrent booking: seats=%d status=%s, want 0/%s", got.RemainingSeats, got.Status, SessionStatusFull)
	}
	var sumVisitors int64
	if err := db.Model(&OpenBooking{}).Where("session_id = ? AND status = ?", sess.ID, BookingStatusBooked).
		Select("COALESCE(SUM(visitor_count), 0)").Scan(&sumVisitors).Error; err != nil {
		t.Fatal(err)
	}
	if sumVisitors != 12 {
		t.Fatalf("booked visitor sum=%d, want 12", sumVisitors)
	}

	// 剩余名额不足（余位 2，请求 3）不得超卖且不得变负
	sess2 := seedSession(t, db, 1, "SES-CONC-2", 5)
	now := time.Now().UTC()
	b1 := OpenBooking{
		PlantID: 1, SessionID: sess2.ID, BookingNo: "BK-PART-1", GroupName: "团体A",
		ContactName: "张先生", ContactPhone: "13800000001", VisitorCount: 3, BookedAt: &now,
		Creator: "登记员甲", CreatorUserID: 101,
	}
	if err := CreateBooking(db, &b1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	bOver := OpenBooking{
		PlantID: 1, SessionID: sess2.ID, BookingNo: "BK-PART-OVER", GroupName: "团体B",
		ContactName: "李女士", ContactPhone: "13800000002", VisitorCount: 3, BookedAt: &now,
		Creator: "登记员甲", CreatorUserID: 101,
	}
	if err := CreateBooking(db, &bOver, []uint{1}, now); err == nil {
		t.Fatal("oversell booking must be rejected")
	}
	var got2 OpenSession
	_ = db.First(&got2, sess2.ID).Error
	if got2.RemainingSeats != 2 || got2.Status != SessionStatusOpen {
		t.Fatalf("sess2 seats=%d status=%s, want 2/%s", got2.RemainingSeats, got2.Status, SessionStatusOpen)
	}
}

func TestCancelBookingAtomicRefundAndRestoreStatus(t *testing.T) {
	db := testDB(t)
	sess := seedSession(t, db, 1, "SES-CANCEL", 10)
	now := time.Now().UTC()
	b1 := OpenBooking{
		PlantID: 1, SessionID: sess.ID, BookingNo: "BK-C-1", GroupName: "满员团体",
		ContactName: "王老师", ContactPhone: "13900000001", VisitorCount: 10, BookedAt: &now,
		Creator: "登记员", CreatorUserID: 101,
	}
	if err := CreateBooking(db, &b1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var fullSess OpenSession
	_ = db.First(&fullSess, sess.ID).Error
	if fullSess.Status != SessionStatusFull || fullSess.RemainingSeats != 0 {
		t.Fatalf("expected full session, got %+v", fullSess)
	}

	// 并发 6 协程取消同一预约单，仅成功 1 次且退回名额精准等于 VisitorCount，状态从已满员恢复为报名中
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := CancelBooking(db, b1.ID, []uint{1}, time.Now().UTC()); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent cancel okCount=%d, want 1", okCount)
	}

	var restored OpenSession
	_ = db.First(&restored, sess.ID).Error
	if restored.RemainingSeats != 10 || restored.Status != SessionStatusOpen {
		t.Fatalf("restored session seats=%d status=%s, want 10/%s", restored.RemainingSeats, restored.Status, SessionStatusOpen)
	}
	var gotBooking OpenBooking
	_ = db.First(&gotBooking, b1.ID).Error
	if gotBooking.Status != BookingStatusCancelled {
		t.Fatalf("booking status=%s, want %s", gotBooking.Status, BookingStatusCancelled)
	}

	// 再次取消已取消预约被拒
	if _, err := CancelBooking(db, b1.ID, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("duplicate cancel must fail")
	}
}

func TestMinorEscortGateAndDualSignApproval(t *testing.T) {
	db := testDB(t)
	sess := seedSession(t, db, 1, "SES-MINOR", 30)

	// 无有效预约禁止提交安全放行申请
	emptySign := SafetyBriefSignoff{
		PlantID: 1, SessionID: sess.ID, SignoffNo: "SG-EMPTY",
		SafetyChecklist: "核查完毕", PPEVerified: true, MinorEscortOk: true,
		Proposer: "Alice", ProposerUserID: 201,
	}
	if err := CreateSignoff(db, &emptySign, []uint{1}); err == nil {
		t.Fatal("session without active bookings must reject signoff")
	}

	now := time.Now().UTC()
	bMinor := OpenBooking{
		PlantID: 1, SessionID: sess.ID, BookingNo: "BK-MINOR-1", GroupName: "实验小学研学团",
		ContactName: "赵老师", ContactPhone: "13600000001", VisitorCount: 20, HasMinors: true,
		BookedAt: &now, Creator: "登记员", CreatorUserID: 101,
	}
	if err := CreateBooking(db, &bMinor, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 含未成年人缺少专人护送或缺少防护装备核验均拒签
	noEscort := SafetyBriefSignoff{
		PlantID: 1, SessionID: sess.ID, SignoffNo: "SG-NO-ESCORT",
		SafetyChecklist: "核查完毕", PPEVerified: true, MinorEscortOk: false,
		Proposer: "Alice", ProposerUserID: 201,
	}
	if err := CreateSignoff(db, &noEscort, []uint{1}); err == nil {
		t.Fatal("minor booking without MinorEscortOk must be rejected")
	}
	noPPE := SafetyBriefSignoff{
		PlantID: 1, SessionID: sess.ID, SignoffNo: "SG-NO-PPE",
		SafetyChecklist: "核查完毕", PPEVerified: false, MinorEscortOk: true,
		Proposer: "Alice", ProposerUserID: 201,
	}
	if err := CreateSignoff(db, &noPPE, []uint{1}); err == nil {
		t.Fatal("minor booking without PPEVerified must be rejected")
	}

	// PPE 与未成年人护送均确认后允许提交
	okSign := SafetyBriefSignoff{
		PlantID: 1, SessionID: sess.ID, SignoffNo: "SG-OK-1",
		SafetyChecklist: "临边防护、PPE 与未成年人一对五专人护送全部核验通过",
		PPEVerified:     true, MinorEscortOk: true,
		Proposer: "Alice", ProposerUserID: 201,
	}
	if err := CreateSignoff(db, &okSign, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 异人双签门禁：UserID=0、同 UserID、不同 ID 但同名（含大小写与首尾空格）均阻断
	if _, err := ApproveSignoff(db, okSign.ID, []uint{1}, "Bob", 0, time.Now().UTC()); err == nil {
		t.Fatal("zero approver userID must fail")
	}
	if _, err := ApproveSignoff(db, okSign.ID, []uint{1}, "Bob", 201, time.Now().UTC()); err == nil {
		t.Fatal("same approver userID must fail")
	}
	if _, err := ApproveSignoff(db, okSign.ID, []uint{1}, "  aLiCe ", 202, time.Now().UTC()); err == nil {
		t.Fatal("same approver name case-insensitive must fail")
	}

	// 并发异人双签仅 1 次成功，且场次变为安全放行，所有已预约单变为已入场
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveSignoff(db, okSign.ID, []uint{1}, fmt.Sprintf("安全长-%d", idx), uint(300+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent signoff approvals=%d, want 1", okCount)
	}
	var gotSess OpenSession
	_ = db.First(&gotSess, sess.ID).Error
	if gotSess.Status != SessionStatusReleased {
		t.Fatalf("session status=%s, want %s", gotSess.Status, SessionStatusReleased)
	}
	var gotBk OpenBooking
	_ = db.First(&gotBk, bMinor.ID).Error
	if gotBk.Status != BookingStatusEntered {
		t.Fatalf("booking status=%s, want %s", gotBk.Status, BookingStatusEntered)
	}
	// 已入场预约禁止再取消
	if _, err := CancelBooking(db, bMinor.ID, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("entered booking must not be cancelled")
	}
}

func TestFeedbackGateFutureTimeAndArchive(t *testing.T) {
	db := testDB(t)
	sess := seedSession(t, db, 1, "SES-FB", 20)
	now := time.Now().UTC()

	// Engine 层拦截未来预约时间 (> now + 1m)
	future := now.Add(2 * time.Minute)
	badBk := OpenBooking{
		PlantID: 1, SessionID: sess.ID, BookingNo: "BK-FUT", GroupName: "未来团",
		ContactName: "甲", ContactPhone: "13800000010", VisitorCount: 5, BookedAt: &future,
		Creator: "登记员", CreatorUserID: 101,
	}
	if err := CreateBooking(db, &badBk, []uint{1}, now); err == nil {
		t.Fatal("future bookedAt must be rejected")
	}

	b := OpenBooking{
		PlantID: 1, SessionID: sess.ID, BookingNo: "BK-FB-1", GroupName: "社区科普团",
		ContactName: "周女士", ContactPhone: "13800000011", VisitorCount: 8, BookedAt: &now,
		Creator: "登记员", CreatorUserID: 101,
	}
	if err := CreateBooking(db, &b, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	// 未入场预约禁止提交回访
	fbPre := OpenFeedback{
		PlantID: 1, BookingID: b.ID, FeedbackNo: "FB-PRE", Rating: 5, Comment: "提前回访", SubmittedAt: &now,
	}
	if err := CreateFeedback(db, &fbPre, []uint{1}, now); err == nil {
		t.Fatal("non-entered booking must reject feedback")
	}

	// 双签放行后推进为已入场
	sf := SafetyBriefSignoff{
		PlantID: 1, SessionID: sess.ID, SignoffNo: "SG-FB", SafetyChecklist: "全部核验通过",
		PPEVerified: true, Proposer: "甲", ProposerUserID: 401,
	}
	if err := CreateSignoff(db, &sf, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveSignoff(db, sf.ID, []uint{1}, "乙", 402, now); err != nil {
		t.Fatal(err)
	}

	// 评分越界与未来回访时间均拦截
	fbBadRating := OpenFeedback{
		PlantID: 1, BookingID: b.ID, FeedbackNo: "FB-RATE-6", Rating: 6, SubmittedAt: &now,
	}
	if err := CreateFeedback(db, &fbBadRating, []uint{1}, now); err == nil {
		t.Fatal("rating out of [1,5] must fail")
	}
	fbFuture := OpenFeedback{
		PlantID: 1, BookingID: b.ID, FeedbackNo: "FB-FUT", Rating: 5, SubmittedAt: &future,
	}
	if err := CreateFeedback(db, &fbFuture, []uint{1}, now); err == nil {
		t.Fatal("future submittedAt must fail")
	}

	// 合法提交并并发归档仅成功 1 次
	fb := OpenFeedback{
		PlantID: 1, BookingID: b.ID, FeedbackNo: "FB-OK-1", Rating: 5, Comment: "讲解生动专业", SubmittedAt: &now,
	}
	if err := CreateFeedback(db, &fb, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ArchiveFeedback(db, fb.ID, []uint{1}, "回访复核员", uint(500+idx), time.Now().UTC()); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent archive okCount=%d, want 1", okCount)
	}
	var gotFb OpenFeedback
	_ = db.First(&gotFb, fb.ID).Error
	if gotFb.Status != FeedbackStatusArchived || gotFb.ArchivedAt == nil {
		t.Fatalf("expected archived feedback, got %+v", gotFb)
	}
}

func TestHTTPNonAdminEmptyScopeAndDTOAntiForgery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一净水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二净水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 601}, Username: "op1", Name: "公众服务专员甲"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 602}, Username: "op2", Name: "安全放行主管乙"}).Error

	// 1. 非 admin 空范围：查询返回 200 空集，指定越权 plantId 与所有写入一律 403
	emptyRouter := gin.New()
	emptyRouter.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 601, Role: "operator", PlantIDs: nil})
		c.Next()
	})
	Register(emptyRouter.Group("/biz/t80-citizen-open"), db)

	for _, path := range []string{"/sessions", "/bookings", "/signoffs", "/feedbacks"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/biz/t80-citizen-open"+path, nil)
		emptyRouter.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d, want 200", path, w.Code)
		}
		var body struct {
			Code int `json:"code"`
			Data struct {
				List []any `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Data.List == nil || len(body.Data.List) != 0 {
			t.Fatalf("empty scope GET %s expected empty list, got %s", path, w.Body.String())
		}
		// 指定 plantId 越权查询返回 403
		w2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/biz/t80-citizen-open"+path+"?plantId=1", nil)
		emptyRouter.ServeHTTP(w2, req2)
		if w2.Code != http.StatusForbidden {
			t.Fatalf("empty scope GET %s?plantId=1 status=%d, want 403", path, w2.Code)
		}
	}

	writeCases := []struct {
		method string
		path   string
		body   map[string]any
	}{
		{http.MethodPost, "/sessions", map[string]any{"plantId": 1, "sessionCode": "S1", "title": "T", "openDate": time.Now().UTC().Add(24 * time.Hour), "maxCapacity": 10, "leadGuide": "甲"}},
		{http.MethodPost, "/bookings", map[string]any{"plantId": 1, "sessionId": 1, "bookingNo": "B1", "groupName": "G", "contactName": "C", "contactPhone": "138", "visitorCount": 2}},
		{http.MethodPut, "/bookings/1/cancel", map[string]any{}},
		{http.MethodPost, "/signoffs", map[string]any{"plantId": 1, "sessionId": 1, "signoffNo": "SG1", "safetyChecklist": "OK", "ppeVerified": true}},
		{http.MethodPut, "/signoffs/1/approve", map[string]any{}},
		{http.MethodPost, "/feedbacks", map[string]any{"plantId": 1, "bookingId": 1, "feedbackNo": "FB1", "rating": 5}},
		{http.MethodPut, "/feedbacks/1/archive", map[string]any{}},
	}
	for _, tc := range writeCases {
		raw, _ := json.Marshal(tc.body)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/biz/t80-citizen-open"+tc.path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		emptyRouter.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s status=%d, want 403 body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. DTO 防伪造：伪造 id / status / remainingSeats / bookedAt(未来) / creator / submittedAt(未来) 全部忽略并服务端覆写
	currentUID := uint(601)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: currentUID, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/biz/t80-citizen-open"), db)

	postJSON := func(method, path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/biz/t80-citizen-open"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	wSess := postJSON(http.MethodPost, "/sessions", map[string]any{
		"id":             9999,
		"plantId":        1,
		"sessionCode":    "SES-DTO-1",
		"title":          "DTO防伪造场次",
		"openDate":       time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"maxCapacity":    20,
		"remainingSeats": 999,
		"leadGuide":      "讲解员",
		"status":         SessionStatusClosed,
	})
	if wSess.Code != http.StatusOK {
		t.Fatalf("create session status=%d body=%s", wSess.Code, wSess.Body.String())
	}
	var gotSess OpenSession
	if err := db.Where("session_code = ?", "SES-DTO-1").First(&gotSess).Error; err != nil {
		t.Fatal(err)
	}
	if gotSess.ID == 9999 || gotSess.RemainingSeats != 20 || gotSess.Status != SessionStatusOpen {
		t.Fatalf("session forged fields leaked: %+v", gotSess)
	}

	wBk := postJSON(http.MethodPost, "/bookings", map[string]any{
		"id":           8888,
		"plantId":      1,
		"sessionId":    gotSess.ID,
		"bookingNo":    "BK-DTO-1",
		"groupName":    "市民科普团",
		"contactName":  "刘先生",
		"contactPhone": "13800138011",
		"visitorCount": 5,
		"bookedAt":     time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
		"creator":      "伪造登记人",
		"status":       BookingStatusEntered,
	})
	if wBk.Code != http.StatusOK {
		t.Fatalf("create booking status=%d body=%s", wBk.Code, wBk.Body.String())
	}
	var gotBk OpenBooking
	if err := db.Where("booking_no = ?", "BK-DTO-1").First(&gotBk).Error; err != nil {
		t.Fatal(err)
	}
	if gotBk.ID == 8888 || gotBk.Status != BookingStatusBooked || gotBk.Creator != "公众服务专员甲" || gotBk.CreatorUserID != 601 {
		t.Fatalf("booking forged fields leaked: %+v", gotBk)
	}
	if gotBk.BookedAt == nil || gotBk.BookedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("bookedAt not overridden by server: %v", gotBk.BookedAt)
	}

	// 提交安全双签并异人放行
	wSg := postJSON(http.MethodPost, "/signoffs", map[string]any{
		"plantId":         1,
		"sessionId":       gotSess.ID,
		"signoffNo":       "SG-DTO-1",
		"safetyChecklist": "安全核验完毕",
		"ppeVerified":     true,
		"proposer":        "伪造提请人",
		"approver":        "伪造审批人",
		"status":          SignoffStatusReleased,
	})
	if wSg.Code != http.StatusOK {
		t.Fatalf("create signoff status=%d body=%s", wSg.Code, wSg.Body.String())
	}
	var gotSg SafetyBriefSignoff
	_ = db.Where("signoff_no = ?", "SG-DTO-1").First(&gotSg).Error
	if gotSg.Status != SignoffStatusPending || gotSg.Proposer != "公众服务专员甲" || gotSg.Approver != "" {
		t.Fatalf("signoff forged fields leaked: %+v", gotSg)
	}
	// 切换异人审批放行
	currentUID = 602
	wApp := postJSON(http.MethodPut, fmt.Sprintf("/signoffs/%d/approve", gotSg.ID), map[string]any{})
	if wApp.Code != http.StatusOK {
		t.Fatalf("approve signoff status=%d body=%s", wApp.Code, wApp.Body.String())
	}

	// 提交科普回访，伪造未来时间与已归档状态被覆写
	wFb := postJSON(http.MethodPost, "/feedbacks", map[string]any{
		"id":          7777,
		"plantId":     1,
		"bookingId":   gotBk.ID,
		"feedbackNo":  "FB-DTO-1",
		"rating":      5,
		"comment":     "非常满意",
		"submittedAt": time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
		"reviewer":    "伪造审核人",
		"status":      FeedbackStatusArchived,
	})
	if wFb.Code != http.StatusOK {
		t.Fatalf("create feedback status=%d body=%s", wFb.Code, wFb.Body.String())
	}
	var gotFb OpenFeedback
	_ = db.Where("feedback_no = ?", "FB-DTO-1").First(&gotFb).Error
	if gotFb.ID == 7777 || gotFb.Status != FeedbackStatusPending || gotFb.Reviewer != "" || gotFb.SessionID != gotSess.ID {
		t.Fatalf("feedback forged fields leaked: %+v", gotFb)
	}
	if gotFb.SubmittedAt == nil || gotFb.SubmittedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("submittedAt not overridden by server: %v", gotFb.SubmittedAt)
	}
}

func TestDemoIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区净水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西区净水厂"}).Error; err != nil {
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
		{&OpenSession{}, 6},
		{&OpenBooking{}, 6},
		{&SafetyBriefSignoff{}, 4},
		{&OpenFeedback{}, 2},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 验证样例覆盖：报名中、已满员、含未成年人预约、待双签安全告知单、待回访记录
	var openCnt, fullCnt, minorCnt, pendingSignCnt, pendingFbCnt int64
	_ = db.Model(&OpenSession{}).Where("status = ?", SessionStatusOpen).Count(&openCnt).Error
	_ = db.Model(&OpenSession{}).Where("status = ?", SessionStatusFull).Count(&fullCnt).Error
	_ = db.Model(&OpenBooking{}).Where("has_minors = ?", true).Count(&minorCnt).Error
	_ = db.Model(&SafetyBriefSignoff{}).Where("status = ?", SignoffStatusPending).Count(&pendingSignCnt).Error
	_ = db.Model(&OpenFeedback{}).Where("status = ?", FeedbackStatusPending).Count(&pendingFbCnt).Error
	if openCnt == 0 || fullCnt == 0 || minorCnt == 0 || pendingSignCnt == 0 || pendingFbCnt == 0 {
		t.Fatalf("demo coverage incomplete: open=%d full=%d minor=%d pendingSign=%d pendingFb=%d",
			openCnt, fullCnt, minorCnt, pendingSignCnt, pendingFbCnt)
	}
}

func TestCancelBookingAndApproveSignoffConcurrentRace(t *testing.T) {
	db := testDB(t)
	for round := 0; round < 10; round++ {
		sess := seedSession(t, db, 1, fmt.Sprintf("SES-RACE-%d", round), 20)
		now := time.Now().UTC()
		b1 := OpenBooking{
			PlantID: 1, SessionID: sess.ID, BookingNo: fmt.Sprintf("BK-R1-%d", round), GroupName: "团体一",
			ContactName: "甲", ContactPhone: "13800000101", VisitorCount: 10, BookedAt: &now,
			Creator: "登记员", CreatorUserID: 101,
		}
		b2 := OpenBooking{
			PlantID: 1, SessionID: sess.ID, BookingNo: fmt.Sprintf("BK-R2-%d", round), GroupName: "团体二",
			ContactName: "乙", ContactPhone: "13800000102", VisitorCount: 10, BookedAt: &now,
			Creator: "登记员", CreatorUserID: 101,
		}
		if err := CreateBooking(db, &b1, []uint{1}, now); err != nil {
			t.Fatal(err)
		}
		if err := CreateBooking(db, &b2, []uint{1}, now); err != nil {
			t.Fatal(err)
		}
		sf := SafetyBriefSignoff{
			PlantID: 1, SessionID: sess.ID, SignoffNo: fmt.Sprintf("SG-R-%d", round),
			SafetyChecklist: "核验通过", PPEVerified: true, Proposer: "提请人", ProposerUserID: 201,
		}
		if err := CreateSignoff(db, &sf, []uint{1}); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, _ = CancelBooking(db, b1.ID, []uint{1}, time.Now().UTC())
		}()
		go func() {
			defer wg.Done()
			_, _ = ApproveSignoff(db, sf.ID, []uint{1}, "安全长", 202, time.Now().UTC())
		}()
		go func() {
			defer wg.Done()
			_, _ = CancelBooking(db, b2.ID, []uint{1}, time.Now().UTC())
		}()
		wg.Wait()

		var gotSess OpenSession
		if err := db.First(&gotSess, sess.ID).Error; err != nil {
			t.Fatal(err)
		}
		if gotSess.RemainingSeats < 0 || gotSess.RemainingSeats > gotSess.MaxCapacity {
			t.Fatalf("round %d invalid remaining seats: %d/%d", round, gotSess.RemainingSeats, gotSess.MaxCapacity)
		}
		var activeOrEntered int64
		_ = db.Model(&OpenBooking{}).Where("session_id = ? AND status IN ?", sess.ID, []string{BookingStatusBooked, BookingStatusEntered}).
			Select("COALESCE(SUM(visitor_count), 0)").Scan(&activeOrEntered).Error
		if int(activeOrEntered)+gotSess.RemainingSeats != gotSess.MaxCapacity {
			t.Fatalf("round %d seat conservation violated: used=%d rem=%d max=%d", round, activeOrEntered, gotSess.RemainingSeats, gotSess.MaxCapacity)
		}
	}
}

func TestAuthOrderZeroUIDAndDemoPlantSwitch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西区水厂"}).Error

	// 1. 写接口空范围优先返回 403，早于 parseID / bindJSON 校验
	rEmpty := gin.New()
	rEmpty.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "operator", PlantIDs: []uint{}})
		c.Next()
	})
	Register(rEmpty.Group("/biz/t80-citizen-open"), db)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/sessions", `{bad-json`},
		{http.MethodPost, "/bookings", `{bad-json`},
		{http.MethodPut, "/bookings/abc/cancel", `{bad-json`},
		{http.MethodPost, "/signoffs", `{bad-json`},
		{http.MethodPut, "/signoffs/abc/approve", `{bad-json`},
		{http.MethodPost, "/feedbacks", `{bad-json`},
		{http.MethodPut, "/feedbacks/abc/archive", `{bad-json`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/biz/t80-citizen-open"+tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403 before parse/bind, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. Engine 层拒绝 uid == 0
	sess := seedSession(t, db, 1, "SES-ZERO-UID", 10)
	now := time.Now().UTC()
	if err := CreateBooking(db, &OpenBooking{
		PlantID: 1, SessionID: sess.ID, BookingNo: "BK-Z0", GroupName: "团", ContactName: "甲", ContactPhone: "13800000000",
		VisitorCount: 2, BookedAt: &now, Creator: "登记员", CreatorUserID: 0,
	}, []uint{1}, now); err == nil {
		t.Fatal("CreateBooking with CreatorUserID=0 must fail")
	}
	if _, err := ArchiveFeedback(db, 1, []uint{1}, "复核人", 0, now); err == nil {
		t.Fatal("ArchiveFeedback with reviewerID=0 must fail")
	}

	// 3. 删厂并新增厂站后，demo 按真实厂站主键造单号不撞唯一键
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 3, Name: "南区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after plant replacement should not collide: %v", err)
	}
	var cntP3 int64
	db.Model(&OpenSession{}).Where("session_code = ?", "CO-SES-T80-P03A").Count(&cntP3)
	if cntP3 != 1 {
		t.Fatalf("expected session CO-SES-T80-P03A seeded, got %d", cntP3)
	}
}
