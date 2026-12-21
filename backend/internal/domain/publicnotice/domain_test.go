package publicnotice

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:publicnotice-%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	for _, id := range []uint{41, 42} {
		if e = db.Create(&model.Plant{Base: model.Base{ID: id}, OrgID: id, Name: fmt.Sprint("厂站", id)}).Error; e != nil {
			t.Fatal(e)
		}
	}
	return db
}
func router(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/api/biz/t69-water-public"), db)
	return r
}
func call(r http.Handler, method, path string, body any) int {
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w.Code
}

func TestServerCalculatedRateAndDifferentPublisher(t *testing.T) {
	db := testDB(t)
	r := router(db, &mw.Scope{PlantIDs: []uint{41}})
	if code := call(r, "POST", "/api/biz/t69-water-public/quality-reports", gin.H{"plantId": 41, "reportNo": "Q-1", "periodMonth": "2026-11", "waterType": "出厂水", "totalCount": 3, "passedCount": 2, "passRatePct": 100, "preparer": "Alice", "reviewer": "伪造", "status": "已发布"}); code != 200 {
		t.Fatal(code)
	}
	var row QualityReport
	db.First(&row)
	if row.PassRatePct != 66.67 || row.Status != "草稿" || row.Reviewer != "" || row.PublishedAt != nil {
		t.Fatalf("服务端未强制核算/状态：%+v", row)
	}
	if code := call(r, "PUT", fmt.Sprintf("/api/biz/t69-water-public/quality-reports/%d/publish", row.ID), gin.H{"reviewer": "alice"}); code != 400 {
		t.Fatalf("同人发布返回 %d", code)
	}
	if code := call(r, "PUT", fmt.Sprintf("/api/biz/t69-water-public/quality-reports/%d/publish", row.ID), gin.H{"reviewer": "Bob"}); code != 200 {
		t.Fatalf("异人发布返回 %d", code)
	}
}
func TestNoticeLeadTimeAndEmergencyOrder(t *testing.T) {
	db := testDB(t)
	r := router(db, &mw.Scope{PlantIDs: []uint{41}})
	n := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	body := gin.H{"plantId": 41, "noticeNo": "N1", "noticeType": "计划性停水", "affectedArea": "东区", "publisher": "调度", "notifyAt": n, "startAt": n.Add(24*time.Hour - time.Second), "endAt": n.Add(48 * time.Hour)}
	if c := call(r, "POST", "/api/biz/t69-water-public/outage-notices", body); c != 400 {
		t.Fatalf("不足24小时返回%d", c)
	}
	body["startAt"] = n.Add(24 * time.Hour)
	if c := call(r, "POST", "/api/biz/t69-water-public/outage-notices", body); c != 200 {
		t.Fatalf("满24小时返回%d", c)
	}
	body["noticeType"] = "应急抢修停水"
	delete(body, "repairOrderNo")
	if c := call(r, "POST", "/api/biz/t69-water-public/outage-notices", body); c != 400 {
		t.Fatalf("缺少抢修单返回%d", c)
	}
}
func TestConcurrentTransitionsAndCrossPlant(t *testing.T) {
	db := testDB(t)
	r := router(db, &mw.Scope{PlantIDs: []uint{41}})
	q := QualityReport{PlantID: 41, ReportNo: "Q2", PeriodMonth: "2026-11", WaterType: "出厂水", TotalCount: 1, PassedCount: 1, Preparer: "A", Status: "草稿"}
	if e := db.Create(&q).Error; e != nil {
		t.Fatal(e)
	}
	notice := OutageNotice{PlantID: 41, NoticeNo: "N2", NoticeType: "应急抢修停水", AffectedArea: "北区", RepairOrderNo: "R1", NotifyAt: time.Now(), StartAt: time.Now(), EndAt: time.Now().Add(time.Hour), Publisher: "P", Status: "公示中"}
	if e := db.Create(&notice).Error; e != nil {
		t.Fatal(e)
	}
	f := PublicFeedback{PlantID: 41, NoticeID: notice.ID, FeedbackNo: "F1", Satisfaction: "满意", Handler: "H", Status: "待回访"}
	if e := db.Create(&f).Error; e != nil {
		t.Fatal(e)
	}
	if c := call(r, "GET", "/api/biz/t69-water-public/quality-reports?plantId=42", nil); c != 403 {
		t.Fatalf("越权查询返回%d", c)
	}
	if c := call(r, "POST", "/api/biz/t69-water-public/feedbacks", gin.H{"plantId": 41, "noticeId": notice.ID + 100, "feedbackNo": "F2", "satisfaction": "满意", "handler": "H"}); c != 400 {
		t.Fatalf("跨公告关联返回%d", c)
	}
	checks := []struct {
		path string
		body any
	}{{fmt.Sprintf("/api/biz/t69-water-public/quality-reports/%d/publish", q.ID), gin.H{"reviewer": "B"}}, {fmt.Sprintf("/api/biz/t69-water-public/outage-notices/%d/restore", notice.ID), gin.H{"restoreNo": "RR", "operator": "O", "note": "完成"}}, {fmt.Sprintf("/api/biz/t69-water-public/feedbacks/%d/close", f.ID), gin.H{"reviewer": "R"}}}
	for _, x := range checks {
		var wg sync.WaitGroup
		codes := make(chan int, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); codes <- call(r, "PUT", x.path, x.body) }()
		}
		wg.Wait()
		close(codes)
		success := 0
		for c := range codes {
			if c == 200 {
				success++
			}
		}
		if success != 1 {
			t.Fatalf("%s 成功次数=%d", x.path, success)
		}
	}
	var logs int64
	db.Model(&RestoreLog{}).Count(&logs)
	if logs != 1 {
		t.Fatalf("复水日志数%d", logs)
	}
}
func TestNilPlantScopeFailsClosedAndAdminFallback(t *testing.T) {
	db := testDB(t)
	if c := call(router(db, &mw.Scope{Role: "operator"}), "GET", "/api/biz/t69-water-public/quality-reports", nil); c != 403 {
		t.Fatalf("非管理员nil返回%d", c)
	}
	if c := call(router(db, &mw.Scope{Role: "admin", PlantIDs: nil}), "GET", "/api/biz/t69-water-public/quality-reports?plantId=41", nil); c != 200 {
		t.Fatalf("管理员回退返回%d", c)
	}
	if c := call(router(db, &mw.Scope{Role: "admin", PlantIDs: []uint{}}), "GET", "/api/biz/t69-water-public/quality-reports?plantId=41", nil); c != 403 {
		t.Fatalf("非nil空权限返回%d", c)
	}
}
func TestPolishDemoDataIdempotentAndEmptySafe(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:publicnotice-demo-%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e = db.Create(&model.Plant{Base: model.Base{ID: 91}, OrgID: 91, Name: "供水厂"}).Error; e != nil {
		t.Fatal(e)
	}
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var before [2]int64
	db.Model(&QualityReport{}).Count(&before[0])
	db.Model(&OutageNotice{}).Count(&before[1])
	if e = PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var after [2]int64
	db.Model(&QualityReport{}).Count(&after[0])
	db.Model(&OutageNotice{}).Count(&after[1])
	if before != after {
		t.Fatalf("非幂等：%v %v", before, after)
	}
	var n int64
	db.Model(&OutageNotice{}).Where("notify_at = ? OR start_at = ? OR end_at = ?", time.Time{}, time.Time{}, time.Time{}).Count(&n)
	if n != 0 {
		t.Fatal("存在零值日期")
	}
}
func TestSameUserSpoofedNameBlocked(t *testing.T) {
	db := testDB(t)
	r := router(db, &mw.Scope{UserID: 101, PlantIDs: []uint{41}})
	q := QualityReport{PlantID: 41, ReportNo: "Q-SPOOF", PeriodMonth: "2026-12", WaterType: "出厂水", TotalCount: 10, PassedCount: 10, PassRatePct: 100, Preparer: "张三", PreparerUserID: 101, Status: "草稿"}
	if err := db.Create(&q).Error; err != nil {
		t.Fatal(err)
	}
	if code := call(r, "PUT", fmt.Sprintf("/api/biz/t69-water-public/quality-reports/%d/publish", q.ID), gin.H{"reviewer": "李四"}); code != 400 {
		t.Fatalf("同用户伪造姓名发布返回 %d", code)
	}
	r2 := router(db, &mw.Scope{UserID: 102, PlantIDs: []uint{41}})
	if code := call(r2, "PUT", fmt.Sprintf("/api/biz/t69-water-public/quality-reports/%d/publish", q.ID), gin.H{"reviewer": "李四"}); code != 200 {
		t.Fatalf("异用户发布返回 %d", code)
	}
	notice := OutageNotice{PlantID: 41, NoticeNo: "N-SPOOF", NoticeType: "应急抢修停水", AffectedArea: "南区", RepairOrderNo: "R-S", NotifyAt: time.Now(), StartAt: time.Now(), EndAt: time.Now().Add(time.Hour), Publisher: "P", Status: "公示中"}
	if err := db.Create(&notice).Error; err != nil {
		t.Fatal(err)
	}
	f := PublicFeedback{PlantID: 41, NoticeID: notice.ID, FeedbackNo: "F-SPOOF", Satisfaction: "满意", Handler: "王五", HandlerUserID: 101, Status: "待回访"}
	if err := db.Create(&f).Error; err != nil {
		t.Fatal(err)
	}
	if code := call(r, "PUT", fmt.Sprintf("/api/biz/t69-water-public/feedbacks/%d/close", f.ID), gin.H{"reviewer": "赵六"}); code != 400 {
		t.Fatalf("同用户伪造姓名闭环返回 %d", code)
	}
	if code := call(r2, "PUT", fmt.Sprintf("/api/biz/t69-water-public/feedbacks/%d/close", f.ID), gin.H{"reviewer": "赵六"}); code != 200 {
		t.Fatalf("异用户闭环返回 %d", code)
	}
}
func TestRestoreNoticeBindsAuthenticatedActor(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	u := model.User{Base: model.Base{ID: 201}, Username: "duty201", Name: "真实值班员"}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	notice := OutageNotice{PlantID: 41, NoticeNo: "N-ACTOR", NoticeType: "应急抢修停水", AffectedArea: "西区", RepairOrderNo: "R-A", NotifyAt: time.Now(), StartAt: time.Now(), EndAt: time.Now().Add(time.Hour), Publisher: "调度", Status: "公示中"}
	if err := db.Create(&notice).Error; err != nil {
		t.Fatal(err)
	}
	r := router(db, &mw.Scope{UserID: 201, PlantIDs: []uint{41}})
	if code := call(r, "PUT", fmt.Sprintf("/api/biz/t69-water-public/outage-notices/%d/restore", notice.ID), gin.H{"restoreNo": "RR-ACTOR", "operator": "冒充他人", "note": "已恢复供水"}); code != 200 {
		t.Fatalf("复水登记返回 %d", code)
	}
	var log RestoreLog
	if err := db.Where("restore_no = ?", "RR-ACTOR").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Operator != "真实值班员" || log.OperatorUserID != 201 {
		t.Fatalf("复水日志未绑定真实操作人：%+v", log)
	}
}
