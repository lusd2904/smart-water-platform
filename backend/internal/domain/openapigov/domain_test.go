package openapigov

import (
	"bytes"
	"encoding/json"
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
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:openapigov_%s_%d?mode=memory&cache=shared", name, testDBSeq.Add(1))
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

func seedApp(t *testing.T, db *gorm.DB, plantID uint, code string, dailyQuota int) OpenApiApp {
	t.Helper()
	app := OpenApiApp{
		PlantID:    plantID,
		AppCode:    code,
		AppName:    "政务共享应用-" + code,
		OrgName:    "市水务数据中心",
		DailyQuota: dailyQuota,
	}
	if err := CreateApp(db, &app); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestPlantScopeIsolationAndEmptyScopeBehavior(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "厂站专员甲"})

	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope must deny")
	}

	app1 := seedApp(t, db, 1, "APP-P1", 1000)
	_ = seedApp(t, db, 2, "APP-P2", 1000)

	r := gin.New()
	var currentScope *mw.Scope
	r.Use(func(c *gin.Context) {
		if currentScope != nil {
			c.Set("sw.scope", currentScope)
		}
		c.Next()
	})
	Register(r.Group(""), db)

	// 1. 缺失 scope 查写均 403；非 admin 空范围查询返回空集，显式跨厂查/写入一律 403
	cases := []struct {
		name   string
		method string
		url    string
		body   string
		scope  *mw.Scope
		want   int
	}{
		{"缺失scope拒查", http.MethodGet, "/apps", "", nil, http.StatusForbidden},
		{"缺失scope拒写", http.MethodPost, "/apps", `{"plantId":1,"appCode":"APP-NO","appName":"无权","orgName":"部门","dailyQuota":100}`, nil, http.StatusForbidden},
		{"非admin空范围写入403", http.MethodPost, "/apps", `{"plantId":1,"appCode":"APP-E1","appName":"空范围写","orgName":"部门","dailyQuota":100}`, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"非admin nil范围写入403", http.MethodPost, "/apps", `{"plantId":1,"appCode":"APP-E2","appName":"空范围写2","orgName":"部门","dailyQuota":100}`, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: nil}, http.StatusForbidden},
		{"非admin空范围审批轮换403", http.MethodPut, "/key-rotations/1/approve", `{}`, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"非admin空范围解封403", http.MethodPut, "/breaches/1/unfreeze", `{"rectifyNote":"已整改"}`, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"非admin空范围显式查plantId403", http.MethodGet, "/apps?plantId=1", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"跨厂查询拒绝403", http.MethodGet, "/apps?plantId=2", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
		{"跨厂创建拒绝403", http.MethodPost, "/apps", `{"plantId":2,"appCode":"APP-X","appName":"越权","orgName":"部门","dailyQuota":100}`, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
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

	// 2. 非 admin 空范围查询返回空集（200 且 list 为空，绝不泄露任何厂站数据）
	for _, emptyScope := range []*mw.Scope{
		{UserID: 11, Role: "operator", PlantIDs: []uint{}},
		{UserID: 11, Role: "operator", PlantIDs: nil},
	} {
		currentScope = emptyScope
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/apps", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope query should return 200 empty list, got status=%d body=%s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "APP-P1") || strings.Contains(w.Body.String(), "APP-P2") || !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("empty scope query leaked or invalid list: %s", w.Body.String())
		}
	}

	// 3. 厂站 1 用户仅可见本厂记录
	currentScope = &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/apps", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "APP-P2") || !strings.Contains(w.Body.String(), "APP-P1") {
		t.Fatalf("plant isolation leaked: %s", w.Body.String())
	}

	// 4. 引擎层跨厂 AppID 扣减/轮换/上报必须拦截
	if err := ConsumeQuotaCall(db, &ApiQuotaCall{
		PlantID:        2,
		AppID:          app1.ID,
		CallNo:         "CALL-CROSS-1",
		ApiPath:        "/api/open/v1/flow",
		CallCount:      10,
		Operator:       "张工",
		OperatorUserID: 11,
	}); err == nil {
		t.Fatal("cross-plant quota consume should fail")
	}
	if err := CreateKeyRotation(db, &ApiKeyRotation{
		PlantID:        2,
		AppID:          app1.ID,
		RotateNo:       "ROT-CROSS-1",
		Reason:         "越权轮换",
		Proposer:       "张工",
		ProposerUserID: 11,
	}); err == nil {
		t.Fatal("cross-plant key rotation should fail")
	}
	if err := CreateBreachEvent(db, &ApiBreachEvent{
		PlantID:        2,
		AppID:          app1.ID,
		BreachNo:       "BRC-CROSS-1",
		BreachType:     BreachRateBurst,
		Detail:         "越权异常",
		Reporter:       "张工",
		ReporterUserID: 11,
	}); err == nil {
		t.Fatal("cross-plant breach event should fail")
	}
}

func TestConcurrentQuotaConsumeNoOverdraftOrNegative(t *testing.T) {
	db := testDB(t)
	app := seedApp(t, db, 1, "APP-RACE-01", 100)

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := ConsumeQuotaCall(db, &ApiQuotaCall{
				PlantID:        1,
				AppID:          app.ID,
				CallNo:         fmt.Sprintf("CALL-RACE-%02d", i),
				ApiPath:        "/api/open/v1/water-quality",
				CallCount:      20,
				Operator:       "并发调用方",
				OperatorUserID: uint(200 + i),
			})
			if err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if okCount.Load() != 5 {
		t.Fatalf("expected exactly 5 successful deductions, got %d", okCount.Load())
	}
	var got OpenApiApp
	if err := db.First(&got, app.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.RemainingQuota != 0 {
		t.Fatalf("expected remainingQuota=0, got %d", got.RemainingQuota)
	}
	var callRows int64
	db.Model(&ApiQuotaCall{}).Where("app_id = ?", app.ID).Count(&callRows)
	if callRows != 5 {
		t.Fatalf("expected 5 quota call rows, got %d", callRows)
	}
	// 归零后再次扣减必须拒绝
	if err := ConsumeQuotaCall(db, &ApiQuotaCall{
		PlantID:        1,
		AppID:          app.ID,
		CallNo:         "CALL-RACE-OVER",
		ApiPath:        "/api/open/v1/water-quality",
		CallCount:      1,
		Operator:       "超扣测试",
		OperatorUserID: 299,
	}); err == nil {
		t.Fatal("deduction after zero remaining quota should fail")
	}
}

func TestFrozenAppBlocksQuotaConsume(t *testing.T) {
	db := testDB(t)
	app := seedApp(t, db, 1, "APP-FREEZE-01", 500)

	tOccur := time.Now().UTC().Add(-5 * time.Minute)
	ev := ApiBreachEvent{
		PlantID:        1,
		AppID:          app.ID,
		BreachNo:       "BRC-FRZ-01",
		BreachType:     BreachUnauthorized,
		Detail:         "越权探测非授权接口",
		OccurredAt:     &tOccur,
		Reporter:       "监控员甲",
		ReporterUserID: 301,
	}
	if err := CreateBreachEvent(db, &ev); err != nil {
		t.Fatal(err)
	}

	var got OpenApiApp
	db.First(&got, app.ID)
	if got.Status != StatusAppFrozen || got.LastBreachID != ev.ID || got.LastBreachAt == nil {
		t.Fatalf("app should be frozen with breach info, got=%+v", got)
	}

	if err := ConsumeQuotaCall(db, &ApiQuotaCall{
		PlantID:        1,
		AppID:          app.ID,
		CallNo:         "CALL-WHILE-FROZEN",
		ApiPath:        "/api/open/v1/pump",
		CallCount:      10,
		Operator:       "调用员",
		OperatorUserID: 302,
	}); err == nil {
		t.Fatal("frozen app must reject quota consumption")
	}

	db.First(&got, app.ID)
	if got.RemainingQuota != 500 {
		t.Fatalf("frozen app remainingQuota should remain 500, got %d", got.RemainingQuota)
	}
}

func TestKeyLeakRequiresPostBreachRotationBeforeUnfreeze(t *testing.T) {
	db := testDB(t)
	app := seedApp(t, db, 1, "APP-LEAK-01", 1000)

	// 1. 泄露发生前已完成的旧密钥轮换，不能用于放行泄露后的解封
	oldRot := ApiKeyRotation{
		PlantID:        1,
		AppID:          app.ID,
		RotateNo:       "ROT-PRE-LEAK",
		Reason:         "例行轮换",
		Proposer:       "申请人甲",
		ProposerUserID: 401,
	}
	if err := CreateKeyRotation(db, &oldRot); err != nil {
		t.Fatal(err)
	}
	tOldApprove := time.Now().UTC().Add(-20 * time.Minute)
	if err := ApproveKeyRotation(db, oldRot.ID, []uint{1}, "审批人乙", 402, tOldApprove); err != nil {
		t.Fatal(err)
	}

	// 2. 上报密钥泄露异常（发生在旧轮换之后）
	tLeak := time.Now().UTC().Add(-10 * time.Minute)
	leakEv := ApiBreachEvent{
		PlantID:        1,
		AppID:          app.ID,
		BreachNo:       "BRC-LEAK-01",
		BreachType:     BreachKeyLeak,
		Detail:         "第三方日志中检测到应用签名泄露",
		OccurredAt:     &tLeak,
		Reporter:       "安全监控员丙",
		ReporterUserID: 403,
	}
	if err := CreateBreachEvent(db, &leakEv); err != nil {
		t.Fatal(err)
	}

	// 3. 未完成泄露后密钥轮换，解封必须被阻断
	if err := UnfreezeBreachEvent(db, leakEv.ID, []uint{1}, "已清理日志", "安全主管丁", 404, time.Now().UTC()); err == nil {
		t.Fatal("key leak unfreeze must fail before post-breach key rotation")
	}

	// 4. 仅发起未审批的轮换单，仍然不能解封
	newRot := ApiKeyRotation{
		PlantID:        1,
		AppID:          app.ID,
		RotateNo:       "ROT-POST-LEAK",
		Reason:         "密钥泄露应急双签轮换",
		Proposer:       "申请人甲",
		ProposerUserID: 401,
	}
	if err := CreateKeyRotation(db, &newRot); err != nil {
		t.Fatalf("frozen app should allow creating key rotation, got err=%v", err)
	}
	if err := UnfreezeBreachEvent(db, leakEv.ID, []uint{1}, "已发起轮换", "安全主管丁", 404, time.Now().UTC()); err == nil {
		t.Fatal("pending key rotation must not allow unfreeze")
	}

	// 5. 完成泄露后双签密钥轮换（版本 2 -> 3）
	tNewApprove := time.Now().UTC().Add(-2 * time.Minute)
	if err := ApproveKeyRotation(db, newRot.ID, []uint{1}, "审批人乙", 402, tNewApprove); err != nil {
		t.Fatal(err)
	}
	var appAfterRot OpenApiApp
	db.First(&appAfterRot, app.ID)
	if appAfterRot.KeyVersion != 3 {
		t.Fatalf("expected keyVersion=3 after two rotations, got %d", appAfterRot.KeyVersion)
	}

	// 6. 此时异人解封成功，应用恢复启用中
	if err := UnfreezeBreachEvent(db, leakEv.ID, []uint{1}, "已完成密钥双签轮换并吊销旧凭据", "安全主管丁", 404, time.Now().UTC()); err != nil {
		t.Fatalf("expected unfreeze success after post-breach key rotation, got %v", err)
	}

	var gotApp OpenApiApp
	var gotEv ApiBreachEvent
	db.First(&gotApp, app.ID)
	db.First(&gotEv, leakEv.ID)
	if gotApp.Status != StatusAppActive || gotEv.Status != StatusBreachUnfrozen || gotEv.UnfrozenAt == nil {
		t.Fatalf("unexpected state after unfreeze: app=%+v ev=%+v", gotApp, gotEv)
	}
}

func TestMultiplePendingBreachesPreventPrematureAppRecovery(t *testing.T) {
	db := testDB(t)
	app := seedApp(t, db, 1, "APP-MULTI-01", 800)

	t1 := time.Now().UTC().Add(-15 * time.Minute)
	ev1 := ApiBreachEvent{
		PlantID:        1,
		AppID:          app.ID,
		BreachNo:       "BRC-M-01",
		BreachType:     BreachRateBurst,
		Detail:         "突发超频暴冲",
		OccurredAt:     &t1,
		Reporter:       "上报人甲",
		ReporterUserID: 501,
	}
	if err := CreateBreachEvent(db, &ev1); err != nil {
		t.Fatal(err)
	}

	t2 := time.Now().UTC().Add(-10 * time.Minute)
	ev2 := ApiBreachEvent{
		PlantID:        1,
		AppID:          app.ID,
		BreachNo:       "BRC-M-02",
		BreachType:     BreachUnauthorized,
		Detail:         "越权扫描未授权端点",
		OccurredAt:     &t2,
		Reporter:       "上报人甲",
		ReporterUserID: 501,
	}
	if err := CreateBreachEvent(db, &ev2); err != nil {
		t.Fatal(err)
	}

	// 解封第 1 条异常：仍有第 2 条熔断待整改，应用必须维持熔断冻结
	if err := UnfreezeBreachEvent(db, ev1.ID, []uint{1}, "已限流整改", "解封人乙", 502, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var gotApp OpenApiApp
	db.First(&gotApp, app.ID)
	if gotApp.Status != StatusAppFrozen {
		t.Fatalf("app must stay frozen while another pending breach exists, got=%s", gotApp.Status)
	}

	// 解封第 2 条异常：所有异常已解封，应用恢复启用中
	if err := UnfreezeBreachEvent(db, ev2.ID, []uint{1}, "已收敛白名单", "解封人乙", 502, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	db.First(&gotApp, app.ID)
	if gotApp.Status != StatusAppActive {
		t.Fatalf("app should recover to active after all pending breaches unfrozen, got=%s", gotApp.Status)
	}
}

func TestDualSignActorChecksAndConcurrentApprovalSafety(t *testing.T) {
	db := testDB(t)
	app := seedApp(t, db, 1, "APP-DUAL-01", 600)

	rot := ApiKeyRotation{
		PlantID:        1,
		AppID:          app.ID,
		RotateNo:       "ROT-DUAL-01",
		Reason:         "双签异人测试",
		Proposer:       "AliceWang",
		ProposerUserID: 601,
	}
	if err := CreateKeyRotation(db, &rot); err != nil {
		t.Fatal(err)
	}

	// 轮换审批：阻断 userID==0、同 ID、同名大小写与前后空格
	if err := ApproveKeyRotation(db, rot.ID, []uint{1}, "Other", 0, time.Now().UTC()); err == nil {
		t.Fatal("approverUserID=0 must fail")
	}
	if err := ApproveKeyRotation(db, rot.ID, []uint{1}, "OtherName", 601, time.Now().UTC()); err == nil {
		t.Fatal("same proposer userID must fail")
	}
	if err := ApproveKeyRotation(db, rot.ID, []uint{1}, "  alicewang ", 602, time.Now().UTC()); err == nil {
		t.Fatal("same proposer name (case-insensitive trimmed) must fail")
	}

	// 8 并发异人审批轮换：仅允许成功 1 次，且版本号精确 +1
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := ApproveKeyRotation(db, rot.ID, []uint{1}, fmt.Sprintf("审批人-%d", i), uint(700+i), time.Now().UTC()); err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 rotation approval success, got %d", okCount.Load())
	}
	var gotApp OpenApiApp
	var gotRot ApiKeyRotation
	db.First(&gotApp, app.ID)
	db.First(&gotRot, rot.ID)
	if gotApp.KeyVersion != 2 || gotRot.OldKeyVersion != 1 || gotRot.NewKeyVersion != 2 || gotRot.Status != StatusRotateDone {
		t.Fatalf("unexpected rotation final state: app=%+v rot=%+v", gotApp, gotRot)
	}

	// 异常解封：阻断空整改说明、userID==0、同上报人 ID 及同名大小写/空格
	ev := ApiBreachEvent{
		PlantID:        1,
		AppID:          app.ID,
		BreachNo:       "BRC-DUAL-01",
		BreachType:     BreachRateBurst,
		Detail:         "接口突刺",
		Reporter:       "BobLi",
		ReporterUserID: 611,
	}
	if err := CreateBreachEvent(db, &ev); err != nil {
		t.Fatal(err)
	}
	if err := UnfreezeBreachEvent(db, ev.ID, []uint{1}, "   ", "审批人丙", 612, time.Now().UTC()); err == nil {
		t.Fatal("blank rectifyNote must fail")
	}
	if err := UnfreezeBreachEvent(db, ev.ID, []uint{1}, "已整改", "审批人丙", 0, time.Now().UTC()); err == nil {
		t.Fatal("unfreezerUserID=0 must fail")
	}
	if err := UnfreezeBreachEvent(db, ev.ID, []uint{1}, "已整改", "Other", 611, time.Now().UTC()); err == nil {
		t.Fatal("same reporter userID must fail")
	}
	if err := UnfreezeBreachEvent(db, ev.ID, []uint{1}, "已整改", " bobli  ", 612, time.Now().UTC()); err == nil {
		t.Fatal("same reporter name (case-insensitive trimmed) must fail")
	}
}

func TestFutureTimeRejectedAndHTTPDTOPreventsForgery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 88}, Username: "op88", Name: "真实运维员"})
	app := seedApp(t, db, 1, "APP-FORGE-01", 500)

	// 1. Engine 层拒绝未来 CalledAt 与未来 OccurredAt (> now + 1m)
	future := time.Now().UTC().Add(5 * time.Minute)
	if err := ConsumeQuotaCall(db, &ApiQuotaCall{
		PlantID:        1,
		AppID:          app.ID,
		CallNo:         "CALL-FUTURE",
		ApiPath:        "/api/open/v1/test",
		CallCount:      10,
		CalledAt:       &future,
		Operator:       "操作员",
		OperatorUserID: 88,
	}); err == nil {
		t.Fatal("engine must reject future calledAt")
	}
	if err := CreateBreachEvent(db, &ApiBreachEvent{
		PlantID:        1,
		AppID:          app.ID,
		BreachNo:       "BRC-FUTURE",
		BreachType:     BreachRateBurst,
		Detail:         "未来异常",
		OccurredAt:     &future,
		Reporter:       "操作员",
		ReporterUserID: 88,
	}); err == nil {
		t.Fatal("engine must reject future occurredAt")
	}

	// 2. HTTP 层 DTO 防伪造并强制覆写时间与身份
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 88, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group(""), db)

	// 伪造应用字段（remainingQuota/keyVersion/status）
	appBody, _ := json.Marshal(map[string]any{
		"plantId":        1,
		"appCode":        "APP-DTO-01",
		"appName":        "防伪造测试应用",
		"orgName":        "政务中心",
		"dailyQuota":     300,
		"remainingQuota": 99999,
		"keyVersion":     99,
		"status":         StatusAppFrozen,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/apps", bytes.NewReader(appBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create app failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var savedApp OpenApiApp
	db.Where("app_code = ?", "APP-DTO-01").First(&savedApp)
	if savedApp.RemainingQuota != 300 || savedApp.KeyVersion != 1 || savedApp.Status != StatusAppActive {
		t.Fatalf("app forged fields were not ignored: %+v", savedApp)
	}

	// 伪造配额调用时间与操作人
	quotaBody, _ := json.Marshal(map[string]any{
		"plantId":        1,
		"appId":          savedApp.ID,
		"callNo":         "CALL-DTO-01",
		"apiPath":        "/api/open/v1/supply",
		"callCount":      50,
		"calledAt":       time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"operator":       "伪造操作员",
		"operatorUserId": 999,
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/quotas", bytes.NewReader(quotaBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create quota failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var savedCall ApiQuotaCall
	db.Where("call_no = ?", "CALL-DTO-01").First(&savedCall)
	if savedCall.Operator != "真实运维员" || savedCall.OperatorUserID != 88 || savedCall.CalledAt == nil || savedCall.CalledAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("quota forged fields were not overwritten: %+v", savedCall)
	}

	// 伪造异常时间、状态与上报人
	breachBody, _ := json.Marshal(map[string]any{
		"plantId":        1,
		"appId":          savedApp.ID,
		"breachNo":       "BRC-DTO-01",
		"breachType":     BreachUnauthorized,
		"detail":         "疑似扫描探测",
		"occurredAt":     time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"reporter":       "伪造上报人",
		"reporterUserId": 777,
		"status":         StatusBreachUnfrozen,
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/breaches", bytes.NewReader(breachBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create breach failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var savedBreach ApiBreachEvent
	db.Where("breach_no = ?", "BRC-DTO-01").First(&savedBreach)
	if savedBreach.Reporter != "真实运维员" || savedBreach.ReporterUserID != 88 || savedBreach.Status != StatusBreachPending || savedBreach.OccurredAt == nil || savedBreach.OccurredAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("breach forged fields were not overwritten: %+v", savedBreach)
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
	models := []any{&OpenApiApp{}, &ApiQuotaCall{}, &ApiKeyRotation{}, &ApiBreachEvent{}}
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

	// 删厂替换后按真实厂站主键造单号，避免循环下标漂移撞 1062
	if err := db.Exec("DELETE FROM plants WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants(id) VALUES (3)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after plant switch should succeed: %v", err)
	}
	var cntP3 int64
	db.Model(&OpenApiApp{}).Where("app_code = ?", "OA-APP-P03A").Count(&cntP3)
	if cntP3 != 1 {
		t.Fatalf("expected OA-APP-P03A seeded, got %d", cntP3)
	}
}

func TestPutReadbackIgnoresQueryPlantIdAuthOrderAndZeroUID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 81}, Username: "op81", Name: "申请上报员甲"})
	db.Create(&model.User{Base: model.Base{ID: 82}, Username: "op82", Name: "双签审批员乙"})

	app := seedApp(t, db, 1, "APP-PUT-Q", 500)
	rot := ApiKeyRotation{
		PlantID: 1, AppID: app.ID, RotateNo: "ROT-PUT-Q",
		Reason: "应急轮换", Proposer: "申请上报员甲", ProposerUserID: 81,
	}
	if err := CreateKeyRotation(db, &rot); err != nil {
		t.Fatal(err)
	}
	ev := ApiBreachEvent{
		PlantID: 1, AppID: app.ID, BreachNo: "BRC-PUT-Q",
		BreachType: BreachRateBurst, Detail: "突发超频",
		Reporter: "申请上报员甲", ReporterUserID: 81,
	}
	if err := CreateBreachEvent(db, &ev); err != nil {
		t.Fatal(err)
	}

	currentScope := &mw.Scope{UserID: 82, Role: "operator", PlantIDs: []uint{1}}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if currentScope != nil {
			c.Set("sw.scope", currentScope)
		}
		c.Next()
	})
	Register(r.Group(""), db)

	// 1. PUT 带非法 ?plantId=abc 时写后回读不得误返 400/403/404
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/key-rotations/%d/approve?plantId=abc", rot.ID), strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/breaches/%d/unfreeze?plantId=abc", ev.ID), strings.NewReader(`{"rectifyNote":"已限流整改完毕"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT unfreeze with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 空范围写入即使路径参数非法或 JSON 损坏，也必须优先返回 403
	currentScope = &mw.Scope{UserID: 82, Role: "operator", PlantIDs: []uint{}}
	for _, tc := range []struct {
		method string
		url    string
		body   string
	}{
		{http.MethodPost, "/apps", `{bad`},
		{http.MethodPost, "/quotas", `{bad`},
		{http.MethodPost, "/key-rotations", `{bad`},
		{http.MethodPut, "/key-rotations/abc/approve", `{bad`},
		{http.MethodPost, "/breaches", `{bad`},
		{http.MethodPut, "/breaches/abc/unfreeze", `{bad`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403 first, got %d body=%s", tc.method, tc.url, w.Code, w.Body.String())
		}
	}

	// 3. Engine 拒绝 uid == 0 且 sameActor 遇 0 fail-closed
	if !sameActor(0, 82, "甲", "乙") || !sameActor(82, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed when either id is 0")
	}
	if err := ConsumeQuotaCall(db, &ApiQuotaCall{
		PlantID: 1, AppID: app.ID, CallNo: "CALL-Z0", ApiPath: "/api/v1/x", CallCount: 1,
		Operator: "操作员", OperatorUserID: 0,
	}); err == nil {
		t.Fatal("ConsumeQuotaCall with OperatorUserID=0 must fail")
	}
	if err := CreateKeyRotation(db, &ApiKeyRotation{
		PlantID: 1, AppID: app.ID, RotateNo: "ROT-Z0", Reason: "原因",
		Proposer: "申请人", ProposerUserID: 0,
	}); err == nil {
		t.Fatal("CreateKeyRotation with ProposerUserID=0 must fail")
	}
	if err := CreateBreachEvent(db, &ApiBreachEvent{
		PlantID: 1, AppID: app.ID, BreachNo: "BRC-Z0", BreachType: BreachRateBurst, Detail: "详情",
		Reporter: "上报人", ReporterUserID: 0,
	}); err == nil {
		t.Fatal("CreateBreachEvent with ReporterUserID=0 must fail")
	}
}
