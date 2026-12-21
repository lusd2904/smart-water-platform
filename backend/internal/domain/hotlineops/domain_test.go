package hotlineops

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:hotlineops_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestTicketSLAByType(t *testing.T) {
	db := testDB(t)
	for i, kind := range []string{"爆管漏水", "水质异味", "水压异常", "账单咨询"} {
		r := HotlineTicket{PlantID: 1, TicketNo: "T-" + string(rune('A'+i)), Channel: "96xxx", IssueType: kind}
		if e := createTicket(db, &r); e != nil {
			t.Fatal(e)
		}
		if r.SlaHours != []int{4, 8, 12, 24}[i] || r.Status != "待派单" || r.DueAt == nil {
			t.Fatalf("%s SLA invalid: %+v", kind, r)
		}
	}
}
func TestDispatchFinishDoubleSignAndConcurrentGuard(t *testing.T) {
	db := testDB(t)
	tkt := HotlineTicket{PlantID: 1, TicketNo: "T-1", Channel: "12345", IssueType: "账单咨询"}
	if e := createTicket(db, &tkt); e != nil {
		t.Fatal(e)
	}
	d := TicketDispatch{PlantID: 1, TicketID: tkt.ID, DispatchNo: "D-1", TeamName: "一组", Dispatcher: "甲", DispatcherUserID: 1}
	if e := createDispatch(db, &d); e != nil {
		t.Fatal(e)
	}
	if e := finishDispatch(db, d.ID, []uint{1}, "甲", 1, ""); e == nil {
		t.Fatal("同人结单未拦截")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := createDispatch(db, &TicketDispatch{PlantID: 1, TicketID: tkt.ID, DispatchNo: "D-X-" + time.Now().Format("150405.000000000"), TeamName: "二组", Dispatcher: "乙", DispatcherUserID: 2})
			if e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 0 {
		t.Fatalf("重复活跃派单成功 %d 次", ok)
	}
	if e := finishDispatch(db, d.ID, []uint{1}, "乙", 2, "完成"); e != nil {
		t.Fatal(e)
	}
	var got HotlineTicket
	db.First(&got, tkt.ID)
	if got.Status != "已办结" || got.ResolvedAt == nil {
		t.Fatalf("工单未结办: %+v", got)
	}
}
func TestUnhappyCallbackReworkAndHappyReview(t *testing.T) {
	db := testDB(t)
	for _, s := range []string{"不满意", "满意"} {
		tkt := HotlineTicket{PlantID: 1, TicketNo: "T-" + s, Channel: "12345", IssueType: "爆管漏水", Status: "已办结"}
		now := time.Now()
		tkt.DueAt = &now
		tkt.ResolvedAt = &now
		if e := db.Create(&tkt).Error; e != nil {
			t.Fatal(e)
		}
		cb := CitizenCallback{PlantID: 1, TicketID: tkt.ID, CallbackNo: "CB-" + s, Satisfaction: s, Caller: "甲", CallerUserID: 11}
		if e := createCallback(db, &cb); e != nil {
			t.Fatal(e)
		}
		if s == "不满意" {
			var got HotlineTicket
			db.First(&got, tkt.ID)
			if got.Status != "处理中" || got.ResolvedAt != nil {
				t.Fatal("不满意未打回")
			}
			var n int64
			db.Model(&TicketDispatch{}).Where("ticket_id = ? AND escalated = ?", tkt.ID, true).Count(&n)
			if n != 1 {
				t.Fatal("未生成返工督办")
			}
		} else {
			if e := reviewCallback(db, cb.ID, []uint{1}, "甲", 11); e == nil {
				t.Fatal("同人复核未拦截")
			}
			if e := reviewCallback(db, cb.ID, []uint{1}, "乙", 12); e != nil {
				t.Fatal(e)
			}
			var got HotlineTicket
			db.First(&got, tkt.ID)
			if got.Status != "已归档" {
				t.Fatal("满意回访未归档工单")
			}
		}
	}
}
func TestSLAAggregationIgnoresForgedRates(t *testing.T) {
	db := testDB(t)
	m := time.Now().Format("2006-01")
	start, _, _ := periodBounds(m)
	due := start.Add(4 * time.Hour)
	done := start.Add(3 * time.Hour)
	late := start.Add(6 * time.Hour)
	for i, r := range []struct {
		no       string
		resolved *time.Time
	}{{"A", &done}, {"B", &late}} {
		x := HotlineTicket{Base: model.Base{CreatedAt: start.Add(time.Hour * time.Duration(i+1))}, PlantID: 1, TicketNo: r.no, Channel: "12345", IssueType: "爆管漏水", SlaHours: 4, DueAt: &due, ResolvedAt: r.resolved, Status: "已办结"}
		if e := db.Create(&x).Error; e != nil {
			t.Fatal(e)
		}
	}
	row := SlaEval{PlantID: 1, PeriodMonth: m, Calculator: "甲", CalculatorUserID: 1, OnTimeRatePct: 999, SatisfiedRatePct: 999, ReworkRatePct: 999}
	if e := createSlaEval(db, &row); e != nil {
		t.Fatal(e)
	}
	if row.OnTimeRatePct != 50 || row.SatisfiedRatePct != 0 || row.ReworkRatePct != 0 {
		t.Fatalf("聚合错误: %+v", row)
	}
}
func TestScopeNilAndDemoIdempotent(t *testing.T) {
	db := testDB(t)
	h := &Handler{DB: db}
	if _, e := h.query(nil, &HotlineTicket{}); e == nil {
		t.Fatal("nil scope 未拒绝")
	}
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "一号厂", ShortName: "一号"})
	db.Create(&model.Plant{OrgID: 2, Name: "二号厂", ShortName: "二号"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	db.Model(&HotlineTicket{}).Count(&n)
	if n != 2 {
		t.Fatalf("幂等失败: %d", n)
	}
}
func TestFutureTimestampRejected(t *testing.T) {
	db := testDB(t)
	future := time.Now().Add(2 * time.Hour)
	e := createDispatch(db, &TicketDispatch{PlantID: 1, TicketID: 999, DispatchNo: "F", TeamName: "组", DispatchedAt: &future})
	var re requestError
	if !errors.As(e, &re) {
		t.Fatalf("未来时间未拒绝: %v", e)
	}
}
func TestSLAReworkRateNonZeroFirstCreateIDAndFinalizedImmutable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	_ = db.AutoMigrate(&model.User{})
	db.Create(&model.User{Base: model.Base{ID: 801}, Username: "calc801", Name: "核算甲"})
	m := time.Now().Format("2006-01")
	start, _, _ := periodBounds(m)
	calledAt := start.Add(2 * time.Hour)
	for i, sat := range []string{"满意", "基本满意", "不满意"} {
		cb := CitizenCallback{PlantID: 1, TicketID: uint(i + 1), CallbackNo: "CB-RW-" + string(rune('A'+i)), Satisfaction: sat, Caller: "回访员", CallerUserID: 10, Status: "已归档", CalledAt: &calledAt}
		if e := db.Create(&cb).Error; e != nil {
			t.Fatal(e)
		}
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 801, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t74-hotline-ops"), db)
	body, _ := json.Marshal(gin.H{"plantId": 1, "periodMonth": m})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/biz/t74-hotline-ops/sla-evals", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var respBody struct {
		Data SlaEval `json:"data"`
	}
	if e := json.Unmarshal(rec.Body.Bytes(), &respBody); e != nil {
		t.Fatal(e)
	}
	got := respBody.Data
	if got.ID == 0 {
		t.Fatalf("首次创建 SLA 返回 id=0: %+v", got)
	}
	if got.SatisfiedRatePct != 66.67 || got.ReworkRatePct != 33.33 {
		t.Fatalf("满意率或返工率计算错误: %+v", got)
	}
	if e := finalizeSlaEval(db, got.ID, []uint{1}, "复核乙", 802); e != nil {
		t.Fatal(e)
	}
	if e := createSlaEval(db, &SlaEval{PlantID: 1, PeriodMonth: m, Calculator: "核算丙", CalculatorUserID: 803}); e == nil {
		t.Fatal("已定稿考核不得被覆盖")
	}
	if e := db.Create(&SlaEval{PlantID: 1, PeriodMonth: m, Status: "待复核"}).Error; e == nil {
		t.Fatal("(plant_id, period_month) 联合唯一索引未生效")
	}
}
func TestHTTPForgedCreatedAtReceiverFieldsAndEmptyScopePut403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	_ = db.AutoMigrate(&model.User{})
	db.Create(&model.User{Base: model.Base{ID: 811}, Username: "op811", Name: "受理甲"})
	r := gin.New()
	var sc *mw.Scope = &mw.Scope{UserID: 811, Role: "operator", PlantIDs: []uint{1}}
	r.Use(func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/api/biz/t74-hotline-ops"), db)

	// 1. 伪造 createdAt 与 receiver
	tb, _ := json.Marshal(gin.H{
		"plantId": 1, "ticketNo": "T-FORGE-1", "channel": "12345", "issueType": "爆管漏水",
		"createdAt": "2099-01-01T00:00:00Z", "receiver": "伪造人", "receiverUserId": 9999,
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/biz/t74-hotline-ops/tickets", bytes.NewReader(tb))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("create ticket failed: %d %s", rec.Code, rec.Body.String())
	}
	var tkt HotlineTicket
	db.Where("ticket_no = ?", "T-FORGE-1").First(&tkt)
	if tkt.CreatedAt.Year() >= 2099 {
		t.Fatalf("createdAt 伪造未清零: %v", tkt.CreatedAt)
	}
	if tkt.Receiver != "受理甲" || tkt.ReceiverUserID != 811 {
		t.Fatalf("受理人未绑定登录态: %+v", tkt)
	}

	// 2. POST /dispatches 伪造结单/升级字段清空
	fin := time.Now().Add(-time.Minute)
	dbBody, _ := json.Marshal(gin.H{
		"plantId": 1, "ticketId": tkt.ID, "dispatchNo": "D-FORGE-1", "teamName": "抢修组",
		"resolver": "假结单", "resolverUserId": 888, "finishedAt": fin, "resultNote": "伪造结果", "escalated": true,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/biz/t74-hotline-ops/dispatches", bytes.NewReader(dbBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("create dispatch failed: %d %s", rec.Code, rec.Body.String())
	}
	var disp TicketDispatch
	db.Where("dispatch_no = ?", "D-FORGE-1").First(&disp)
	if disp.Resolver != "" || disp.ResolverUserID != 0 || disp.FinishedAt != nil || disp.ResultNote != "" || disp.Escalated {
		t.Fatalf("派单伪造字段未清空: %+v", disp)
	}

	// 结单以便测试回访伪造字段
	if e := finishDispatch(db, disp.ID, []uint{1}, "结单乙", 812, "已修好"); e != nil {
		t.Fatal(e)
	}
	cbBody, _ := json.Marshal(gin.H{
		"plantId": 1, "ticketId": tkt.ID, "callbackNo": "CB-FORGE-1", "satisfaction": "满意",
		"reviewer": "假复核", "reviewerUserId": 777, "archivedAt": fin,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/biz/t74-hotline-ops/callbacks", bytes.NewReader(cbBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("create callback failed: %d %s", rec.Code, rec.Body.String())
	}
	var cb CitizenCallback
	db.Where("callback_no = ?", "CB-FORGE-1").First(&cb)
	if cb.Reviewer != "" || cb.ReviewerUserID != 0 || cb.ArchivedAt != nil {
		t.Fatalf("回访伪造字段未清空: %+v", cb)
	}

	// 3. 非 admin 空厂站范围 PUT 必须返回 403
	sc = &mw.Scope{UserID: 811, Role: "operator", PlantIDs: nil}
	for _, path := range []string{
		"/api/biz/t74-hotline-ops/dispatches/1/finish",
		"/api/biz/t74-hotline-ops/callbacks/1/review",
		"/api/biz/t74-hotline-ops/sla-evals/1/finalize",
	} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest("PUT", path, bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatalf("PUT %s 空范围期望 403，实际 %d body=%s", path, rec.Code, rec.Body.String())
		}
	}
}
