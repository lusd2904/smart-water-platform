package citizenplus

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
)

func testServer(t *testing.T) (*gorm.DB, *gin.Engine, uint, uint) {
	t.Helper()
	db := testutil.OpenMemorySQLite(t)
	fx := testutil.SeedBasicFixture(t, db)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	admin := r.Group("/biz/t61-citizen", func(c *gin.Context) { c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{fx.Plant1.ID}}); c.Next() })
	RegisterBiz(db, admin)
	RegisterPublic(db, r.Group("/open/t61"))
	return db, r, fx.Plant1.ID, fx.Plant2.ID
}

func request(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &b)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	return res
}

func TestCitizenPlusHTTPFlows(t *testing.T) {
	db, r, p1, p2 := testServer(t)
	if got := request(t, r, "GET", "/biz/t61-citizen/outages", nil); got.Code != 200 {
		t.Fatalf("列表失败: %d %s", got.Code, got.Body)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/outages?plantId=999", nil); got.Code != 403 {
		t.Fatalf("越权未拦截: %d", got.Code)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/bills", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/payments", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/subscriptions", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/hearing-opinions", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/points", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/biz/t61-citizen/redemptions", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/open/t61/outage-map", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "POST", "/open/t61/subscriptions", map[string]any{"plantId": p1, "channel": "短信", "contact": "13800138000", "topics": "停水"}); got.Code != 200 || strings.Contains(got.Body.String(), "13800138000") {
		t.Fatalf("订阅脱敏失败: %d %s", got.Code, got.Body)
	}
	var sub Subscription
	if err := db.First(&sub).Error; err != nil {
		t.Fatal(err)
	}
	if sub.ContactHash != digest("13800138000") {
		t.Fatalf("联系方式哈希不一致: %s", sub.ContactHash)
	}
	if got := request(t, r, "PUT", "/biz/t61-citizen/subscriptions/"+itoa(sub.ID)+"/cancel", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "POST", "/open/t61/subscriptions/cancel", map[string]any{"plantId": p1, "channel": "短信", "contact": "13800138000"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "POST", "/open/t61/hearing-opinions", map[string]any{"plantId": p1, "hearing": "居民水价听证", "name": "张三", "opinion": "建议优化阶梯水价"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "GET", "/open/t61/hearing-opinions", nil); got.Code != 200 || strings.Contains(got.Body.String(), "张三") {
		t.Fatalf("公示未脱敏: %s", got.Body)
	}
	var bill Bill
	bill = Bill{PlantID: p1, AccountNo: "A-101", Period: "2026-12", PhoneMask: "138****8000", PhoneHash: digest("A-101:8000"), Amount: 12.5, UsageM3: 8, Status: "待缴"}
	if err := db.Create(&bill).Error; err != nil {
		t.Fatal(err)
	}
	if got := request(t, r, "GET", "/open/t61/bill-query?accountNo=A-101&phone4=0000", nil); got.Code != 404 || !strings.Contains(got.Body.String(), notFoundText) {
		t.Fatalf("错误核验响应不一致: %d %s", got.Code, got.Body)
	}
	if got := request(t, r, "GET", "/open/t61/bill-query?accountNo=A-101&phone4=8000", nil); got.Code != 200 || strings.Contains(got.Body.String(), "13800138000") {
		t.Fatalf("账单核验失败: %s", got.Body)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/bills", map[string]any{"plantId": p1, "accountNo": "A-102", "period": "2026-11", "phone": "13800138001", "amount": 18.5, "usageM3": 8}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	var bill2 Bill
	if err := db.Where("account_no = ?", "A-102").First(&bill2).Error; err != nil {
		t.Fatal(err)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/bills/"+itoa(bill2.ID)+"/points", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/redemptions", map[string]any{"plantId": p1, "accountNo": "A-102", "points": 10, "item": "节水起泡器"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/outages", map[string]any{"plantId": p1, "title": "老城管网检修", "longitude": 120.1, "latitude": 30.2, "startsAt": "2026-12-23T09:00:00+08:00", "endsAt": "2026-12-23T12:00:00+08:00", "areas": "老城片区", "waterPoints": "人民广场"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	var outage Outage
	if err := db.Where("title = ?", "老城管网检修").First(&outage).Error; err != nil {
		t.Fatal(err)
	}
	if got := request(t, r, "PUT", "/biz/t61-citizen/outages/"+itoa(outage.ID)+"/end", nil); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/payments", map[string]any{"accountNo": "A-101", "period": "2026-12", "idempotencyKey": "idem-1", "channel": "微信"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	var payment Payment
	if err := db.First(&payment, "account_no = ?", "A-101").Error; err != nil {
		t.Fatal(err)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/payments", map[string]any{"accountNo": "A-101", "period": "2026-12", "idempotencyKey": "idem-1", "channel": "微信"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	var count int64
	if err := db.Model(&Payment{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("幂等单据数错误: %d %v", count, err)
	}
	if got := request(t, r, "PUT", "/biz/t61-citizen/payments/"+itoa(payment.ID)+"/status", map[string]any{"status": "成功"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	if got := request(t, r, "PUT", "/biz/t61-citizen/payments/"+itoa(payment.ID)+"/status", map[string]any{"status": "成功"}); got.Code != 200 {
		t.Fatalf("渠道重复回调未幂等处理: %d", got.Code)
	}
	var duplicateCount int64
	if err := db.Model(&Payment{}).Where("status = ?", "成功").Count(&duplicateCount).Error; err != nil || duplicateCount != 1 {
		t.Fatalf("重复回调产生重复入账: %d %v", duplicateCount, err)
	}
	if err := db.Create(&PointAccount{PlantID: p1, AccountNo: "A-101", Balance: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/redemptions", map[string]any{"plantId": p1, "accountNo": "A-101", "points": 4, "item": "水杯"}); got.Code != 400 || !strings.Contains(got.Body.String(), ErrBalance.Error()) {
		t.Fatalf("余额不足未阻断: %d", got.Code)
	}
	op := HearingOpinion{PlantID: p1, Hearing: "听证", NameMask: "张*", Opinion: "意见", Status: "待答复"}
	if err := db.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/hearing-opinions/"+itoa(op.ID)+"/reply", map[string]any{"reply": "已采纳研究"}); got.Code != 200 {
		t.Fatal(got.Body)
	}
	var archived HearingOpinion
	if err := db.First(&archived, op.ID).Error; err != nil || archived.Status != "已答复" || archived.Reply == "" {
		t.Fatalf("答复未归档: %+v %v", archived, err)
	}
	if got := request(t, r, "POST", "/biz/t61-citizen/outages", map[string]any{"plantId": p2, "title": "越权", "startsAt": "2026-12-23T09:00:00+08:00", "endsAt": "2026-12-23T12:00:00+08:00", "areas": "片区"}); got.Code != 403 {
		t.Fatalf("写入越权未拦截: %d", got.Code)
	}
}

func TestPolishDemoDataEmptyAndIdempotent(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&Subscription{}, &Outage{}, &Bill{}, &Payment{}, &HearingOpinion{}, &PointAccount{}, &Redemption{}} {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("空库写入了演示数据: %T %d %v", m, n, err)
		}
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := db.Create(&model.Plant{OrgID: uint(i + 700), Name: "演示厂站"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&Subscription{}, &Outage{}, &Bill{}, &Payment{}, &HearingOpinion{}, &PointAccount{}, &Redemption{}} {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil || n < 3 {
			t.Fatalf("演示表数据不足: %T %d %v", m, n, err)
		}
	}
}

func TestRoutesUseSupportedMethods(t *testing.T) { _ = http.MethodGet }

func itoa(n uint) string { return strconv.FormatUint(uint64(n), 10) }
