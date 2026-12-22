package aivoiceops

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
	"unicode/utf8"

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
	dsn := fmt.Sprintf("file:aivoiceops_%s_%d?mode=memory&cache=shared", name, testDBSeq.Add(1))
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

func validContent(prefix string) string {
	return prefix + "：您好，这里是市供水集团96xxx智能客服通知，请您注意及时做好储水准备。"
}

func seedActiveScript(t *testing.T, db *gorm.DB, plantID uint, code, scene string, dailyCap int) VoiceScript {
	t.Helper()
	now := time.Now().UTC()
	s := VoiceScript{
		PlantID:       plantID,
		ScriptCode:    code,
		SceneType:     scene,
		Content:       validContent(code),
		DailyCap:      dailyCap,
		Creator:       "话术创建人甲",
		CreatorUserID: 101,
	}
	if err := CreateScript(db, &s, []uint{plantID}); err != nil {
		t.Fatalf("CreateScript failed: %v", err)
	}
	approved, err := ApproveScript(db, s.ID, []uint{plantID}, "话术审签人乙", 102, "合规通过", now)
	if err != nil {
		t.Fatalf("ApproveScript failed: %v", err)
	}
	return *approved
}

func TestPlantScopeEmptyListAndEmptyPlantIDsWrite403(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "操作员甲"})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "op12", Name: "审签员乙"})

	var currentScope *mw.Scope
	r := newRouter(db, func() *mw.Scope { return currentScope })

	// 1. 无数据时 4 个列表接口均返回空切片 [] 而非 null
	currentScope = &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}
	for _, ep := range []string{"/scripts", "/tasks", "/complaints", "/resumes"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ep, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) || strings.Contains(w.Body.String(), `"list":null`) {
			t.Fatalf("%s must return empty slice [], got: %s", ep, w.Body.String())
		}
	}

	s1 := seedActiveScript(t, db, 1, "SCR-P1", SceneOutageNotice, 500)
	_ = seedActiveScript(t, db, 2, "SCR-P2", SceneOutageNotice, 500)

	// 2. 缺失 scope / 空 PlantIDs 写入一律 403；PUT 入口在空 PlantIDs 且 uid==0 时也优先返 403
	scriptPayload := fmt.Sprintf(`{"plantId":1,"scriptCode":"SCR-DENY","sceneType":"%s","content":"%s","dailyCap":100}`, SceneOutageNotice, validContent("测试"))
	taskPayload := fmt.Sprintf(`{"plantId":1,"taskNo":"TSK-DENY","scriptId":%d,"targetCount":10,"callWindowHour":10}`, s1.ID)
	compPayload := fmt.Sprintf(`{"plantId":1,"complaintNo":"CMP-DENY","scriptId":%d,"severity":"%s","detail":"误呼测试"}`, s1.ID, SeverityMinor)
	resumePayload := fmt.Sprintf(`{"plantId":1,"reqNo":"RES-DENY","scriptId":%d,"rectifyNote":"已整改"}`, s1.ID)

	cases := []struct {
		name   string
		method string
		url    string
		body   string
		scope  *mw.Scope
		want   int
	}{
		{"缺失scope读403", http.MethodGet, "/scripts", "", nil, http.StatusForbidden},
		{"缺失scope写话术403", http.MethodPost, "/scripts", scriptPayload, nil, http.StatusForbidden},
		{"空PlantIDs写话术403", http.MethodPost, "/scripts", scriptPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"nilPlantIDs写话术403", http.MethodPost, "/scripts", scriptPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: nil}, http.StatusForbidden},
		{"空PlantIDs写外呼任务403", http.MethodPost, "/tasks", taskPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs写投诉403", http.MethodPost, "/complaints", compPayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs写复呼单403", http.MethodPost, "/resumes", resumePayload, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs审签话术优先403即使uid为0", http.MethodPut, "/scripts/1/approve", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs驳回话术优先403即使uid为0", http.MethodPut, "/scripts/1/reject", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs核销投诉优先403即使uid为0", http.MethodPut, "/complaints/1/close", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs核准复呼优先403即使uid为0", http.MethodPut, "/resumes/1/approve", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs驳回复呼优先403即使uid为0", http.MethodPut, "/resumes/1/reject", `{}`, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"空PlantIDs显式查plantId403", http.MethodGet, "/scripts?plantId=1", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{}}, http.StatusForbidden},
		{"跨厂查询403", http.MethodGet, "/scripts?plantId=2", "", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
		{"跨厂写话术403", http.MethodPost, "/scripts", strings.Replace(scriptPayload, `"plantId":1`, `"plantId":2`, 1), &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}, http.StatusForbidden},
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
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/scripts", nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list":[]`) || strings.Contains(w.Body.String(), "SCR-P1") {
			t.Fatalf("empty scope query failed: status=%d body=%s", w.Code, w.Body.String())
		}
	}

	// 4. 跨厂外键引用必须拦截（厂站 2 不能引用厂站 1 的 scriptId）
	now := time.Now().UTC()
	if err := CreateOutboundTask(db, &OutboundTask{
		PlantID: 2, TaskNo: "TSK-CROSS", ScriptID: s1.ID, TargetCount: 10, CallWindowHour: 10,
		Creator: "调度员", CreatorUserID: 11,
	}, []uint{2}, now); err == nil {
		t.Fatal("cross-plant outbound task must fail")
	}
	if err := CreateComplaint(db, &CallComplaint{
		PlantID: 2, ComplaintNo: "CMP-CROSS", ScriptID: s1.ID, Severity: SeverityMajor, Detail: "跨厂投诉",
		Reporter: "受理员", ReporterUserID: 11,
	}, []uint{2}, now); err == nil {
		t.Fatal("cross-plant complaint must fail")
	}
	if err := CreateResumeReq(db, &ScriptResumeReq{
		PlantID: 2, ReqNo: "RES-CROSS", ScriptID: s1.ID, RectifyNote: "跨厂复呼",
		Creator: "专员", CreatorUserID: 11,
	}, []uint{2}); err == nil {
		t.Fatal("cross-plant resume req must fail")
	}
	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope must deny")
	}
}

func TestPutWriteReadbackIgnoresInvalidPlantIdQuery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 21}, Username: "u21", Name: "发起人甲"})
	db.Create(&model.User{Base: model.Base{ID: 22}, Username: "u22", Name: "审签人乙"})
	db.Create(&model.User{Base: model.Base{ID: 23}, Username: "u23", Name: "第三方复呼审批人丙"})

	var currentScope *mw.Scope
	r := newRouter(db, func() *mw.Scope { return currentScope })
	now := time.Now().UTC()

	// 1. PUT /scripts/:id/approve?plantId=abc
	sApprove := VoiceScript{
		PlantID: 1, ScriptCode: "SCR-RB-APP", SceneType: SceneOutageNotice, Content: validContent("回读审签"),
		DailyCap: 200, Creator: "发起人甲", CreatorUserID: 21,
	}
	if err := CreateScript(db, &sApprove, []uint{1}); err != nil {
		t.Fatal(err)
	}
	currentScope = &mw.Scope{UserID: 22, Role: "operator", PlantIDs: []uint{1}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/scripts/%d/approve?plantId=abc", sApprove.ID), strings.NewReader(`{"reviewNote":"准予上线"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ScriptStatusActive) {
		t.Fatalf("approve script with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 2. PUT /scripts/:id/reject?plantId=abc
	sReject := VoiceScript{
		PlantID: 1, ScriptCode: "SCR-RB-REJ", SceneType: SceneBillReminder, Content: validContent("回读驳回"),
		DailyCap: 200, Creator: "发起人甲", CreatorUserID: 21,
	}
	if err := CreateScript(db, &sReject, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/scripts/%d/reject?plantId=abc", sReject.ID), strings.NewReader(`{"reviewNote":"口径需完善"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ScriptStatusRejected) {
		t.Fatalf("reject script with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. 上报重大投诉熔断 sApprove -> PUT /complaints/:id/close?plantId=abc
	comp := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-RB-1", ScriptID: sApprove.ID, Severity: SeverityMajor, Detail: "AI幻觉报数",
		Reporter: "发起人甲", ReporterUserID: 21,
	}
	if err := CreateComplaint(db, &comp, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/complaints/%d/close?plantId=abc", comp.ID), strings.NewReader(`{"closeNote":"已闭环"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ComplaintStatusClosed) {
		t.Fatalf("close complaint with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 4. PUT /resumes/:id/reject?plantId=abc
	resRej := ScriptResumeReq{
		PlantID: 1, ReqNo: "RES-RB-REJ", ScriptID: sApprove.ID, RectifyNote: "初次整改",
		Creator: "审签人乙", CreatorUserID: 22,
	}
	if err := CreateResumeReq(db, &resRej, []uint{1}); err != nil {
		t.Fatal(err)
	}
	currentScope = &mw.Scope{UserID: 23, Role: "operator", PlantIDs: []uint{1}}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/resumes/%d/reject?plantId=abc", resRej.ID), strings.NewReader(`{"reviewNote":"补充拨测报告"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ResumeStatusRejected) {
		t.Fatalf("reject resume with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 5. PUT /resumes/:id/approve?plantId=abc（由第三方 23 核准，既不同于申请人 22 也不同于熔断人 21）
	resApp := ScriptResumeReq{
		PlantID: 1, ReqNo: "RES-RB-APP", ScriptID: sApprove.ID, RectifyNote: "已完成50通内测拨测零幻觉",
		Creator: "审签人乙", CreatorUserID: 22,
	}
	if err := CreateResumeReq(db, &resApp, []uint{1}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/resumes/%d/approve?plantId=abc", resApp.ID), strings.NewReader(`{"reviewNote":"核准复呼"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ResumeStatusApproved) {
		t.Fatalf("approve resume with ?plantId=abc failed: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestScriptRuneLengthAndDTOPreventsCharLenForgery(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 31}, Username: "u31", Name: "真实话术专员"})
	sc := &mw.Scope{UserID: 31, Role: "operator", PlantIDs: []uint{1}}
	r := newRouter(db, func() *mw.Scope { return sc })

	// 1. 边界长度校验：19 字拒绝、20 字通过、500 字通过、501 字拒绝
	lenCases := []struct {
		name string
		n    int
		ok   bool
	}{
		{"19个中文字符拒绝", 19, false},
		{"20个中文字符通过", 20, true},
		{"500个中文字符通过", 500, true},
		{"501个中文字符拒绝", 501, false},
	}
	for i, tc := range lenCases {
		content := strings.Repeat("水", tc.n)
		body, _ := json.Marshal(map[string]any{
			"plantId":       1,
			"scriptCode":    fmt.Sprintf("SCR-LEN-%d", i),
			"sceneType":     SceneOutageNotice,
			"content":       content,
			"charLen":       88, // 伪造合法长度，服务端必须彻底忽略！
			"dailyCap":      100,
			"usedToday":     50,
			"status":        ScriptStatusActive,
			"creator":       "伪造人",
			"creatorUserId": 999,
		})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/scripts", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if tc.ok && w.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
		if !tc.ok && w.Code != http.StatusBadRequest {
			t.Fatalf("%s expected 400, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
		if tc.ok {
			var saved VoiceScript
			db.Where("script_code = ?", fmt.Sprintf("SCR-LEN-%d", i)).First(&saved)
			if saved.CharLen != tc.n {
				t.Fatalf("%s expected persisted char_len=%d, got %d", tc.name, tc.n, saved.CharLen)
			}
			if saved.Status != ScriptStatusPending || saved.UsedToday != 0 || saved.Creator != "真实话术专员" || saved.CreatorUserID != 31 {
				t.Fatalf("forged fields were not ignored: %+v", saved)
			}
		}
	}

	// 2. dailyCap < 1 拒绝
	if err := CreateScript(db, &VoiceScript{
		PlantID: 1, ScriptCode: "SCR-CAP-0", SceneType: SceneBillReminder, Content: strings.Repeat("水", 25),
		DailyCap: 0, Creator: "专员", CreatorUserID: 31,
	}, []uint{1}); err == nil {
		t.Fatal("dailyCap=0 must fail")
	}
}

func TestOutboundGatesUnapprovedTrippedAndNightWindow(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 未审签（待审签）话术禁止外呼
	sPending := VoiceScript{
		PlantID: 1, ScriptCode: "SCR-PEND-CALL", SceneType: SceneOutageNotice, Content: validContent("待审"),
		DailyCap: 100, Creator: "甲", CreatorUserID: 401,
	}
	if err := CreateScript(db, &sPending, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := CreateOutboundTask(db, &OutboundTask{
		PlantID: 1, TaskNo: "TSK-PEND", ScriptID: sPending.ID, TargetCount: 10, CallWindowHour: 10,
		Creator: "调度员", CreatorUserID: 402,
	}, []uint{1}, now); err == nil {
		t.Fatal("pending script must reject outbound task")
	}

	// 2. 非防汛场景夜间时段 [0..7, 22..23] 严格拦截，[8..21] 允许
	sNormal := seedActiveScript(t, db, 1, "SCR-NORMAL-WIN", SceneBillReminder, 500)
	for _, h := range []int{-1, 0, 3, 7, 22, 23, 24} {
		if err := CreateOutboundTask(db, &OutboundTask{
			PlantID: 1, TaskNo: fmt.Sprintf("TSK-NIGHT-%d", h), ScriptID: sNormal.ID, TargetCount: 5, CallWindowHour: h,
			Creator: "调度员", CreatorUserID: 402,
		}, []uint{1}, now); err == nil {
			t.Fatalf("non-flood scene must reject callWindowHour=%d", h)
		}
	}
	for _, h := range []int{8, 14, 21} {
		if err := CreateOutboundTask(db, &OutboundTask{
			PlantID: 1, TaskNo: fmt.Sprintf("TSK-DAY-%d", h), ScriptID: sNormal.ID, TargetCount: 5, CallWindowHour: h,
			Creator: "调度员", CreatorUserID: 402,
		}, []uint{1}, now); err != nil {
			t.Fatalf("non-flood scene should allow callWindowHour=%d, got %v", h, err)
		}
	}

	// 3. 应急防汛叫应场景允许夜间 [0..7, 22..23] 紧急拨打，但依然拒绝越界小时与未来时间
	sFlood := seedActiveScript(t, db, 1, "SCR-FLOOD-WIN", SceneFloodAlert, 500)
	for _, h := range []int{0, 3, 23} {
		if err := CreateOutboundTask(db, &OutboundTask{
			PlantID: 1, TaskNo: fmt.Sprintf("TSK-FLOOD-%d", h), ScriptID: sFlood.ID, TargetCount: 10, CallWindowHour: h,
			Creator: "应急员", CreatorUserID: 402,
		}, []uint{1}, now); err != nil {
			t.Fatalf("flood alert scene should allow night hour=%d, got %v", h, err)
		}
	}
	futureAt := now.Add(5 * time.Minute)
	if err := CreateOutboundTask(db, &OutboundTask{
		PlantID: 1, TaskNo: "TSK-FUTURE", ScriptID: sFlood.ID, TargetCount: 10, CallWindowHour: 10,
		ScheduledAt: &futureAt, Creator: "应急员", CreatorUserID: 402,
	}, []uint{1}, now); err == nil {
		t.Fatal("future scheduled_at > now+1m must fail")
	}

	// 4. 重大投诉触发熔断后，该话术立即禁止外呼
	if err := CreateComplaint(db, &CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-TRIP-CALL", ScriptID: sNormal.ID, Severity: SeverityMajor, Detail: "骚扰熔断",
		Reporter: "受理员", ReporterUserID: 403,
	}, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if err := CreateOutboundTask(db, &OutboundTask{
		PlantID: 1, TaskNo: "TSK-AFTER-TRIP", ScriptID: sNormal.ID, TargetCount: 5, CallWindowHour: 10,
		Creator: "调度员", CreatorUserID: 402,
	}, []uint{1}, now); err == nil {
		t.Fatal("tripped script must reject outbound task")
	}
}

func TestConcurrentQuotaDeductionNoOversell(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	// 日配额 100，10 个协程并发抢每次 30 户：至多成功 3 次（90 户），严禁超发！
	s := seedActiveScript(t, db, 1, "SCR-QUOTA-RACE", SceneOutageNotice, 100)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			err := CreateOutboundTask(db, &OutboundTask{
				PlantID:        1,
				TaskNo:         fmt.Sprintf("TSK-RACE-%d", i),
				ScriptID:       s.ID,
				TargetCount:    30,
				CallWindowHour: 10,
				Creator:        fmt.Sprintf("调度员-%d", i),
				CreatorUserID:  uint(500 + i),
			}, []uint{1}, now)
			if err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 3 {
		t.Fatalf("expected exactly 3 tasks succeeded (90/100), got %d", okCount.Load())
	}

	var gotScript VoiceScript
	db.First(&gotScript, s.ID)
	if gotScript.UsedToday != 90 || gotScript.UsedToday > gotScript.DailyCap {
		t.Fatalf("quota oversell or mismatch: usedToday=%d dailyCap=%d", gotScript.UsedToday, gotScript.DailyCap)
	}

	var tasks []OutboundTask
	db.Where("script_id = ?", s.ID).Find(&tasks)
	if len(tasks) != 3 {
		t.Fatalf("expected 3 persisted tasks, got %d", len(tasks))
	}
	total := 0
	for _, tk := range tasks {
		total += tk.TargetCount
	}
	if total != 90 {
		t.Fatalf("expected sum(targetCount)=90, got %d", total)
	}
}

func TestMajorComplaintTripAndMonotonicLockBaseline(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	s := seedActiveScript(t, db, 1, "SCR-LOCK-MONO", SceneQualityVisit, 300)

	// 1. 一般建议投诉不会触发熔断
	t0 := now.Add(-60 * time.Minute)
	cMinor := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-MINOR-1", ScriptID: s.ID, Severity: SeverityMinor, Detail: "建议放慢语速",
		ReportedAt: &t0, Reporter: "受理员A", ReporterUserID: 601,
	}
	if err := CreateComplaint(db, &cMinor, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var got VoiceScript
	db.First(&got, s.ID)
	if got.Status != ScriptStatusActive || got.LastLockID != 0 {
		t.Fatalf("minor complaint must not trip script: %+v", got)
	}

	// 2. 未来 reportedAt (> now + 1m) 拒绝
	futureRep := now.Add(5 * time.Minute)
	if err := CreateComplaint(db, &CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-FUT", ScriptID: s.ID, Severity: SeverityMajor, Detail: "未来投诉",
		ReportedAt: &futureRep, Reporter: "受理员A", ReporterUserID: 601,
	}, []uint{1}, now); err == nil {
		t.Fatal("future reported_at must fail")
	}

	// 3. 第 1 条重大投诉（较晚时间 T2 = now - 10m）：置投诉熔断停呼，记录 LastLockID 和 LastLockAt = T2
	t2 := now.Add(-10 * time.Minute)
	c1 := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-MAJ-1", ScriptID: s.ID, Severity: SeverityMajor, Detail: "AI幻觉报虚假停水",
		ReportedAt: &t2, Reporter: "熔断员甲", ReporterUserID: 611,
	}
	if err := CreateComplaint(db, &c1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	db.First(&got, s.ID)
	if got.Status != ScriptStatusTripped || got.LastLockID != c1.ID || got.LastLockAt == nil || !got.LastLockAt.UTC().Equal(t2) || got.LastLockerUserID != 611 {
		t.Fatalf("major complaint 1 did not set lock baseline properly: %+v", got)
	}

	// 4. 第 2 条补录重大投诉（更早时间 T1 = now - 40m < T2）：投诉持久化不回滚，LastLockID 推进，LastLockAt 严禁倒退（必须保持 T2）
	t1 := now.Add(-40 * time.Minute)
	c2 := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-MAJ-2", ScriptID: s.ID, Severity: SeverityMajor, Detail: "补录更早时段重复骚扰投诉",
		ReportedAt: &t1, Reporter: "熔断员乙", ReporterUserID: 612,
	}
	if err := CreateComplaint(db, &c2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	var savedC2 CallComplaint
	if err := db.First(&savedC2, c2.ID).Error; err != nil {
		t.Fatalf("complaint 2 must persist: %v", err)
	}
	db.First(&got, s.ID)
	if got.Status != ScriptStatusTripped || got.LastLockID != c2.ID {
		t.Fatalf("expected last_lock_id advanced to %d, got %d", c2.ID, got.LastLockID)
	}
	if got.LastLockAt == nil || !got.LastLockAt.UTC().Equal(t2) {
		t.Fatalf("last_lock_at regressed! want %s, got %v", t2, got.LastLockAt)
	}
	if got.LastLockerUserID != 612 || got.LastLocker != "熔断员乙" {
		t.Fatalf("expected last_locker updated to 612, got %+v", got)
	}

	// 5. 第 3 条重大投诉（更新的时间 T3 = now - 2m > T2）：LastLockAt 单调向前推进至 T3
	t3 := now.Add(-2 * time.Minute)
	c3 := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-MAJ-3", ScriptID: s.ID, Severity: SeverityMajor, Detail: "最新重大投诉",
		ReportedAt: &t3, Reporter: "熔断员丙", ReporterUserID: 613,
	}
	if err := CreateComplaint(db, &c3, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	db.First(&got, s.ID)
	if got.LastLockID != c3.ID || got.LastLockAt == nil || !got.LastLockAt.UTC().Equal(t3) {
		t.Fatalf("expected last_lock_at advanced to %s, got %+v", t3, got)
	}
}

func TestResumeBlocksOpenComplaintAndThreePartyDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 话术异人双签校验（uid==0、同 uid、trim+忽略大小写同名）
	s := VoiceScript{
		PlantID: 1, ScriptCode: "SCR-3PARTY", SceneType: SceneBillReminder, Content: validContent("三方双签"),
		DailyCap: 200, Creator: "AliceChen", CreatorUserID: 701,
	}
	if err := CreateScript(db, &s, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveScript(db, s.ID, []uint{1}, "Other", 0, "ok", now); err == nil {
		t.Fatal("approve script with uid=0 must fail")
	}
	if _, err := ApproveScript(db, s.ID, []uint{1}, "Other", 701, "ok", now); err == nil {
		t.Fatal("approve script with same uid must fail")
	}
	if _, err := ApproveScript(db, s.ID, []uint{1}, "  alicechen ", 702, "ok", now); err == nil {
		t.Fatal("approve script with case-insensitive trimmed same name must fail")
	}
	if _, err := RejectScript(db, s.ID, []uint{1}, " ALICECHEN ", 702, "no", now); err == nil {
		t.Fatal("reject script with case-insensitive trimmed same name must fail")
	}
	if _, err := ApproveScript(db, s.ID, []uint{1}, "BobLin", 702, "通过", now); err != nil {
		t.Fatalf("valid approve script failed: %v", err)
	}

	// 非熔断状态禁止提交复呼单
	if err := CreateResumeReq(db, &ScriptResumeReq{
		PlantID: 1, ReqNo: "RES-NOT-TRIP", ScriptID: s.ID, RectifyNote: "未熔断", Creator: "申请人", CreatorUserID: 703,
	}, []uint{1}); err == nil {
		t.Fatal("active script must reject resume request")
	}

	// 2. 上报 2 条投诉（1 条一般建议 + 1 条重大投诉熔断，熔断触发人 LockerUser）
	c1 := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-3P-1", ScriptID: s.ID, Severity: SeverityMinor, Detail: "一般建议待核查",
		Reporter: "ReporterOne", ReporterUserID: 711,
	}
	if err := CreateComplaint(db, &c1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	c2 := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-3P-2", ScriptID: s.ID, Severity: SeverityMajor, Detail: "重大幻觉触发熔断",
		Reporter: "LockerUser", ReporterUserID: 712,
	}
	if err := CreateComplaint(db, &c2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 3. 熔断话术允许提交复呼单，且拦截同 script_id 重复待审批复呼单
	resReq := ScriptResumeReq{
		PlantID: 1, ReqNo: "RES-3P-1", ScriptID: s.ID, RectifyNote: "已完成话术重写与防幻觉规则加固",
		Creator: "ResumeApplicant", CreatorUserID: 721,
	}
	if err := CreateResumeReq(db, &resReq, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if err := CreateResumeReq(db, &ScriptResumeReq{
		PlantID: 1, ReqNo: "RES-3P-DUP", ScriptID: s.ID, RectifyNote: "重复提交",
		Creator: "ResumeApplicant", CreatorUserID: 721,
	}, []uint{1}); err == nil {
		t.Fatal("duplicate pending resume req for same script must fail")
	}

	// 4. 存在待核查投诉时禁止核准复呼
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ThirdApprover", 731, "核准", now); err == nil {
		t.Fatal("approve resume must fail while open complaints exist")
	}

	// 核销投诉异人校验（拒绝 uid==0、同 uid、trim+忽略大小写同名）
	if _, err := CloseComplaint(db, c2.ID, []uint{1}, "Other", 0, "核销", now); err == nil {
		t.Fatal("close complaint with uid=0 must fail")
	}
	if _, err := CloseComplaint(db, c2.ID, []uint{1}, "Other", 712, "核销", now); err == nil {
		t.Fatal("close complaint with same uid must fail")
	}
	if _, err := CloseComplaint(db, c2.ID, []uint{1}, "  lockeruser ", 799, "核销", now); err == nil {
		t.Fatal("close complaint with case-insensitive trimmed same name must fail")
	}
	// 只闭环 c2，仍有 c1 处于待核查 -> 仍必须拦截复呼
	if _, err := CloseComplaint(db, c2.ID, []uint{1}, "CloserA", 741, "c2闭环", now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ThirdApprover", 731, "核准", now); err == nil {
		t.Fatal("approve resume must fail while another complaint c1 is still pending")
	}
	// 闭环 c1 后，全部投诉已核销闭环
	if _, err := CloseComplaint(db, c1.ID, []uint{1}, "CloserA", 741, "c1闭环", now); err != nil {
		t.Fatal(err)
	}

	// 5. 三方异人双签门禁校验：
	// - uid == 0 拒绝
	// - 同申请人（uid=721 或 name=" resumeapplicant "）拒绝
	// - 同熔断触发人（uid=712 或 name=" LOCKERUSER "）拒绝
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ThirdApprover", 0, "核准", now); err == nil {
		t.Fatal("approve resume with uid=0 must fail")
	}
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ThirdApprover", 721, "核准", now); err == nil {
		t.Fatal("approve resume by same creator uid must fail")
	}
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "  resumeapplicant ", 732, "核准", now); err == nil {
		t.Fatal("approve resume by case-insensitive trimmed creator name must fail")
	}
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ThirdApprover", 712, "核准", now); err == nil {
		t.Fatal("approve resume by same last_locker uid must fail")
	}
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "  LOCKERUSER ", 733, "核准", now); err == nil {
		t.Fatal("approve resume by case-insensitive trimmed last_locker name must fail")
	}
	// 驳回复呼也必须异人
	if _, err := RejectResumeReq(db, resReq.ID, []uint{1}, "  RESUMEAPPLICANT ", 734, "驳回", now); err == nil {
		t.Fatal("reject resume by same creator name must fail")
	}

	// 6. 真正第三人核准复呼成功，原子恢复话术为已生效
	approvedReq, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ThirdApprover", 731, "三方复核通过", now)
	if err != nil {
		t.Fatalf("third-party approve resume failed: %v", err)
	}
	if approvedReq.Status != ResumeStatusApproved {
		t.Fatalf("expected resume approved, got %s", approvedReq.Status)
	}
	var gotScript VoiceScript
	db.First(&gotScript, s.ID)
	if gotScript.Status != ScriptStatusActive {
		t.Fatalf("expected script restored to active, got %s", gotScript.Status)
	}
}

func TestConcurrentApproveResumeOnlySucceedsOnce(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	s := seedActiveScript(t, db, 1, "SCR-RES-RACE", SceneOutageNotice, 200)

	c := CallComplaint{
		PlantID: 1, ComplaintNo: "CMP-RES-RACE", ScriptID: s.ID, Severity: SeverityMajor, Detail: "熔断测试",
		Reporter: "熔断人", ReporterUserID: 801,
	}
	if err := CreateComplaint(db, &c, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := CloseComplaint(db, c.ID, []uint{1}, "核销人", 802, "已核销", now); err != nil {
		t.Fatal(err)
	}
	rr := ScriptResumeReq{
		PlantID: 1, ReqNo: "RES-RACE-1", ScriptID: s.ID, RectifyNote: "已整改完毕",
		Creator: "复呼申请人", CreatorUserID: 803,
	}
	if err := CreateResumeReq(db, &rr, []uint{1}); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if _, err := ApproveResumeReq(db, rr.ID, []uint{1}, fmt.Sprintf("第三方审批人-%d", i), uint(900+i), "核准复呼", now); err == nil {
				okCount.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent resume approval success, got %d", okCount.Load())
	}
	var gotReq ScriptResumeReq
	var gotScript VoiceScript
	db.First(&gotReq, rr.ID)
	db.First(&gotScript, s.ID)
	if gotReq.Status != ResumeStatusApproved || gotScript.Status != ScriptStatusActive {
		t.Fatalf("inconsistent state after concurrent resume approve: req=%s script=%s", gotReq.Status, gotScript.Status)
	}
}

func TestUniqueConflict409AcrossAllTables(t *testing.T) {
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 91}, Username: "u91", Name: "操作员A"})
	sc := &mw.Scope{UserID: 91, Role: "operator", PlantIDs: []uint{1}}
	r := newRouter(db, func() *mw.Scope { return sc })

	post := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 重复 scriptCode -> 409
	sp := map[string]any{"plantId": 1, "scriptCode": "UNIQ-SCR-1", "sceneType": SceneOutageNotice, "content": validContent("唯一性"), "dailyCap": 100}
	if w := post("/scripts", sp); w.Code != http.StatusOK {
		t.Fatalf("first script failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/scripts", sp); w.Code != http.StatusConflict {
		t.Fatalf("duplicate scriptCode expected 409, got %d %s", w.Code, w.Body.String())
	}

	// 2. 重复 taskNo -> 409
	sActive := seedActiveScript(t, db, 1, "UNIQ-SCR-ACT", SceneOutageNotice, 500)
	tp := map[string]any{"plantId": 1, "taskNo": "UNIQ-TSK-1", "scriptId": sActive.ID, "targetCount": 10, "callWindowHour": 10}
	if w := post("/tasks", tp); w.Code != http.StatusOK {
		t.Fatalf("first task failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/tasks", tp); w.Code != http.StatusConflict {
		t.Fatalf("duplicate taskNo expected 409, got %d %s", w.Code, w.Body.String())
	}

	// 3. 重复 complaintNo -> 409
	cp := map[string]any{"plantId": 1, "complaintNo": "UNIQ-CMP-1", "scriptId": sActive.ID, "severity": SeverityMajor, "detail": "唯一投诉"}
	if w := post("/complaints", cp); w.Code != http.StatusOK {
		t.Fatalf("first complaint failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/complaints", cp); w.Code != http.StatusConflict {
		t.Fatalf("duplicate complaintNo expected 409, got %d %s", w.Code, w.Body.String())
	}

	// 4. 重复 reqNo（跨不同熔断话术）-> 409
	sActive2 := seedActiveScript(t, db, 1, "UNIQ-SCR-ACT2", SceneBillReminder, 500)
	if err := CreateComplaint(db, &CallComplaint{
		PlantID: 1, ComplaintNo: "UNIQ-CMP-2", ScriptID: sActive2.ID, Severity: SeverityMajor, Detail: "熔断2",
		Reporter: "受理员", ReporterUserID: 92,
	}, []uint{1}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if w := post("/resumes", map[string]any{"plantId": 1, "reqNo": "UNIQ-RES-1", "scriptId": sActive.ID, "rectifyNote": "整改1"}); w.Code != http.StatusOK {
		t.Fatalf("first resume failed: %d %s", w.Code, w.Body.String())
	}
	if w := post("/resumes", map[string]any{"plantId": 1, "reqNo": "UNIQ-RES-1", "scriptId": sActive2.ID, "rectifyNote": "整改2"}); w.Code != http.StatusConflict {
		t.Fatalf("duplicate reqNo expected 409, got %d %s", w.Code, w.Body.String())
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

	var scripts []VoiceScript
	db.Find(&scripts)
	if len(scripts) == 0 {
		t.Fatal("expected seeded voice scripts")
	}
	for _, s := range scripts {
		n := utf8.RuneCountInString(s.Content)
		if n < MinScriptRuneLen || n > MaxScriptRuneLen || s.CharLen != n {
			t.Fatalf("demo script %s invalid char_len: len=%d charLen=%d", s.ScriptCode, n, s.CharLen)
		}
	}

	models := []any{&VoiceScript{}, &OutboundTask{}, &CallComplaint{}, &ScriptResumeReq{}}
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
}

func TestAuditRegressionSameActorChineseRunesAndZeroLastLockID(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 1. sameActor 双侧/单侧 uid==0 fail-closed
	if !sameActor(0, 0, "A", "B") || !sameActor(0, 1, "A", "B") || !sameActor(1, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either uid == 0")
	}
	if sameActor(1, 2, "A", "B") {
		t.Fatal("different actors must return false")
	}

	// 2. 中文满 64 字符编码（192 字节）放行，65 字符编码返 400（修复字节 len() 误拒 22 个汉字缺陷）
	cn64 := strings.Repeat("话", 64)
	cn65 := strings.Repeat("话", 65)
	if err := CreateScript(db, &VoiceScript{
		PlantID: 1, ScriptCode: cn65, SceneType: SceneOutageNotice, Content: validContent("超长编码"),
		DailyCap: 100, Creator: "创建人", CreatorUserID: 901,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune scriptCode must fail")
	}
	if err := CreateScript(db, &VoiceScript{
		PlantID: 1, ScriptCode: "SCR-CREATOR-65", SceneType: SceneOutageNotice, Content: validContent("超长姓名"),
		DailyCap: 100, Creator: cn65, CreatorUserID: 901,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune creator must fail")
	}

	scrCN := VoiceScript{
		PlantID: 1, ScriptCode: cn64, SceneType: SceneOutageNotice, Content: validContent("中文64字编码"),
		DailyCap: 100, Creator: cn64, CreatorUserID: 901,
	}
	if err := CreateScript(db, &scrCN, []uint{1}); err != nil {
		t.Fatalf("64-rune Chinese scriptCode & creator (192 bytes) must pass: %v", err)
	}
	if _, err := ApproveScript(db, scrCN.ID, []uint{1}, cn65, 902, "ok", now); err == nil {
		t.Fatal("65-rune approver must fail")
	}
	if _, err := ApproveScript(db, scrCN.ID, []uint{1}, strings.Repeat("审", 64), 902, "ok", now); err != nil {
		t.Fatalf("64-rune approver must pass: %v", err)
	}

	// 64-rune TaskNo 放行 / 65-rune 拒绝
	if err := CreateOutboundTask(db, &OutboundTask{
		PlantID: 1, TaskNo: cn65, ScriptID: scrCN.ID, TargetCount: 10, CallWindowHour: 10,
		Creator: "调度员", CreatorUserID: 903,
	}, []uint{1}, now); err == nil {
		t.Fatal("65-rune taskNo must fail")
	}
	tkCN := OutboundTask{
		PlantID: 1, TaskNo: strings.Repeat("任", 64), ScriptID: scrCN.ID, TargetCount: 10, CallWindowHour: 10,
		Creator: strings.Repeat("调", 64), CreatorUserID: 903,
	}
	if err := CreateOutboundTask(db, &tkCN, []uint{1}, now); err != nil {
		t.Fatalf("64-rune taskNo & creator must pass: %v", err)
	}

	// 64-rune ComplaintNo 放行 / 65-rune 拒绝
	if err := CreateComplaint(db, &CallComplaint{
		PlantID: 1, ComplaintNo: cn65, ScriptID: scrCN.ID, Severity: SeverityMajor, Detail: "重大投诉",
		Reporter: "受理员", ReporterUserID: 904,
	}, []uint{1}, now); err == nil {
		t.Fatal("65-rune complaintNo must fail")
	}
	cmpCN := CallComplaint{
		PlantID: 1, ComplaintNo: strings.Repeat("投", 64), ScriptID: scrCN.ID, Severity: SeverityMajor, Detail: "重大投诉",
		Reporter: strings.Repeat("受", 64), ReporterUserID: 904,
	}
	if err := CreateComplaint(db, &cmpCN, []uint{1}, now); err != nil {
		t.Fatalf("64-rune complaintNo & reporter must pass: %v", err)
	}
	if _, err := CloseComplaint(db, cmpCN.ID, []uint{1}, cn65, 905, "闭环", now); err == nil {
		t.Fatal("65-rune closer must fail")
	}
	if _, err := CloseComplaint(db, cmpCN.ID, []uint{1}, strings.Repeat("核", 64), 905, "闭环", now); err != nil {
		t.Fatalf("64-rune closer must pass: %v", err)
	}

	// 64-rune ReqNo 放行 / 65-rune 拒绝
	if err := CreateResumeReq(db, &ScriptResumeReq{
		PlantID: 1, ReqNo: cn65, ScriptID: scrCN.ID, RectifyNote: "已整改",
		Creator: "申请人", CreatorUserID: 906,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune reqNo must fail")
	}
	resCN := ScriptResumeReq{
		PlantID: 1, ReqNo: strings.Repeat("复", 64), ScriptID: scrCN.ID, RectifyNote: "已整改",
		Creator: strings.Repeat("申", 64), CreatorUserID: 906,
	}
	if err := CreateResumeReq(db, &resCN, []uint{1}); err != nil {
		t.Fatalf("64-rune reqNo & creator must pass: %v", err)
	}
	if _, err := ApproveResumeReq(db, resCN.ID, []uint{1}, cn65, 907, "核准", now); err == nil {
		t.Fatal("65-rune resume approver must fail")
	}

	// 3. P2-A3：script.LastLockID == 0 必须 fail-closed 拒绝放行
	if err := db.Model(&VoiceScript{}).Where("id = ?", scrCN.ID).Update("last_lock_id", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveResumeReq(db, resCN.ID, []uint{1}, strings.Repeat("准", 64), 907, "核准", now); err == nil {
		t.Fatal("ApproveResumeReq must fail-closed when script.LastLockID == 0")
	}
	// 恢复 LastLockID 后由 64 字符审批人放行
	if err := db.Model(&VoiceScript{}).Where("id = ?", scrCN.ID).Update("last_lock_id", cmpCN.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveResumeReq(db, resCN.ID, []uint{1}, strings.Repeat("准", 64), 907, "核准", now); err != nil {
		t.Fatalf("ApproveResumeReq with valid LastLockID & 64-rune approver must pass: %v", err)
	}
}
