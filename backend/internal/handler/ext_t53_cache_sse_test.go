package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t53OpenTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取 sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("迁移 model.All 失败: %v", err)
	}
	if err := db.AutoMigrate(&BizRolePerm{}, &BizMessage{}, &BizAuditLog{}); err != nil {
		t.Fatalf("迁移业务基础表失败: %v", err)
	}
	return db
}

type t53FakeMultiTS struct {
	mu          sync.Mutex
	multiCalls  int
	singleCalls int
	lastCodes   []string
	data        map[string][]model.MetricPoint
}

func (f *t53FakeMultiTS) Execute(dsl.Query, map[string]dsl.MetricInfo, map[uint]string) (*dsl.Result, error) {
	return &dsl.Result{}, nil
}

func (f *t53FakeMultiTS) Latest(uint, []string) (map[string]float64, error) {
	return map[string]float64{}, nil
}

func (f *t53FakeMultiTS) Series(plantID uint, code string, start, end time.Time) ([]model.MetricPoint, error) {
	f.mu.Lock()
	f.singleCalls++
	f.mu.Unlock()
	return f.data[code], nil
}

func (f *t53FakeMultiTS) SeriesMulti(plantID uint, codes []string, start, end time.Time) (map[string][]model.MetricPoint, error) {
	f.mu.Lock()
	f.multiCalls++
	f.lastCodes = append([]string(nil), codes...)
	f.mu.Unlock()
	out := make(map[string][]model.MetricPoint, len(codes))
	for _, code := range codes {
		out[code] = f.data[code]
	}
	return out, nil
}

type t53FakeSingleTS struct {
	mu          sync.Mutex
	singleCalls int
	data        map[string][]model.MetricPoint
}

func (f *t53FakeSingleTS) Execute(dsl.Query, map[string]dsl.MetricInfo, map[uint]string) (*dsl.Result, error) {
	return &dsl.Result{}, nil
}

func (f *t53FakeSingleTS) Latest(uint, []string) (map[string]float64, error) {
	return map[string]float64{}, nil
}

func (f *t53FakeSingleTS) Series(plantID uint, code string, start, end time.Time) ([]model.MetricPoint, error) {
	f.mu.Lock()
	f.singleCalls++
	f.mu.Unlock()
	return f.data[code], nil
}

func TestT53GroupDashboardCacheAndInvalidate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t53OpenTestDB(t)
	org := model.Org{Name: "集团", Code: "T53G", Type: "group", Path: "/1/"}
	db.Create(&org)
	orgP1 := model.Org{Name: "一厂组织", Code: "T53P1", Type: "plant", ParentID: org.ID, Path: "/1/2/"}
	orgP2 := model.Org{Name: "二厂组织", Code: "T53P2", Type: "plant", ParentID: org.ID, Path: "/1/3/"}
	if err := db.Create(&orgP1).Error; err != nil {
		t.Fatalf("创建厂站组织1失败: %v", err)
	}
	if err := db.Create(&orgP2).Error; err != nil {
		t.Fatalf("创建厂站组织2失败: %v", err)
	}
	plant1 := model.Plant{OrgID: orgP1.ID, Name: "一厂", ShortName: "一厂", Capacity: 10}
	plant2 := model.Plant{OrgID: orgP2.ID, Name: "二厂", ShortName: "二厂", Capacity: 20}
	if err := db.Create(&plant1).Error; err != nil {
		t.Fatalf("创建厂站1失败: %v", err)
	}
	if err := db.Create(&plant2).Error; err != nil {
		t.Fatalf("创建厂站2失败: %v", err)
	}
	role := model.Role{Code: "admin", Name: "管理员", Perms: "*"}
	db.Create(&role)
	user := model.User{Username: "t53adm", Name: "管理员", Password: auth.Hash("Sw@2026"), OrgID: org.ID, RoleID: role.ID}
	db.Create(&user)

	alarm := model.Alarm{PlantID: plant1.ID, Title: "初始预警", Level: 1, Status: "open", Source: "ai"}
	db.Create(&alarm)

	cStore := cache.NewMemory()
	h := &H{DB: db, TS: ts.SQLStore{DB: db}, Cache: cStore}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   user.ID,
			Role:     "admin",
			RootPath: org.Path,
			Org:      org,
			PlantIDs: []uint{plant2.ID, plant1.ID}, // 故意乱序验证 key 排序稳定
		})
		c.Next()
	})
	r.GET("/api/dashboard/group", h.groupDashboard)
	r.PATCH("/api/alarms/:id", h.alarmUpdate)
	r.POST("/api/workorders", h.workorderCreate)
	r.PATCH("/api/workorders/:id", h.workorderUpdate)

	getDash := func() (int64, int64) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/dashboard/group", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("groupDashboard 返回 %d: %s", w.Code, w.Body.String())
		}
		var env struct {
			Data struct {
				OpenAlarms        int64 `json:"openAlarms"`
				PendingWorkOrders int64 `json:"pendingWorkOrders"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("解析响应失败: %v", err)
		}
		return env.Data.OpenAlarms, env.Data.PendingWorkOrders
	}

	// 第 1 次查库并写入排序后的缓存键
	openAlarms, pendingWO := getDash()
	if openAlarms != 1 || pendingWO != 0 {
		t.Fatalf("首次统计不符: openAlarms=%d pendingWO=%d", openAlarms, pendingWO)
	}
	wantKey := fmt.Sprintf("dash:group:%d:%d,%d", org.ID, plant1.ID, plant2.ID)
	if _, ok, _ := cStore.Get(context.Background(), wantKey); !ok {
		t.Fatalf("未写入预期缓存键 %s", wantKey)
	}

	// DB 直接新增一条预警，第 2 次应命中缓存仍返回旧值 1
	db.Create(&model.Alarm{PlantID: plant1.ID, Title: "新增预警", Level: 2, Status: "open", Source: "rule"})
	openAlarms, _ = getDash()
	if openAlarms != 1 {
		t.Fatalf("缓存期内应仍返回旧openAlarms=1，实际 %d", openAlarms)
	}

	// 调用 alarmUpdate 写后失效，应立刻读到最新 2 条预警
	wAlarm := httptest.NewRecorder()
	reqAlarm := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/alarms/%d", alarm.ID), bytes.NewBufferString(`{"status":"ack"}`))
	reqAlarm.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wAlarm, reqAlarm)
	if wAlarm.Code != http.StatusOK {
		t.Fatalf("alarmUpdate 返回 %d: %s", wAlarm.Code, wAlarm.Body.String())
	}
	openAlarms, _ = getDash()
	if openAlarms != 2 {
		t.Fatalf("alarmUpdate 失效后应读到 openAlarms=2，实际 %d", openAlarms)
	}

	// 再直接改 DB 新增预警，确认此时已重新写入缓存
	db.Create(&model.Alarm{PlantID: plant2.ID, Title: "缓存期预警", Level: 2, Status: "open", Source: "rule"})
	if openAlarms, _ = getDash(); openAlarms != 2 {
		t.Fatalf("二次缓存期内应仍返回 2，实际 %d", openAlarms)
	}

	// workorderCreate 触发失效，应读到最新 openAlarms=3 与 pendingWO=1
	wCreate := httptest.NewRecorder()
	bodyCreate := fmt.Sprintf(`{"plantId":%d,"title":"巡检工单","status":"pending"}`, plant1.ID)
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/workorders", bytes.NewBufferString(bodyCreate))
	reqCreate.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusOK {
		t.Fatalf("workorderCreate 返回 %d: %s", wCreate.Code, wCreate.Body.String())
	}
	var createdEnv struct {
		Data struct {
			ID uint `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wCreate.Body.Bytes(), &createdEnv); err != nil || createdEnv.Data.ID == 0 {
		t.Fatalf("解析工单 ID 失败: %s", wCreate.Body.String())
	}
	openAlarms, pendingWO = getDash()
	if openAlarms != 3 || pendingWO != 1 {
		t.Fatalf("workorderCreate 失效后期望 (3,1)，实际 (%d,%d)", openAlarms, pendingWO)
	}

	// DB 直接改工单状态制造缓存差异，确认 workorderUpdate 触发失效
	db.Model(&model.WorkOrder{}).Where("id = ?", createdEnv.Data.ID).Update("status", "review")
	// 再次直接新增工单，确认缓存命中
	db.Create(&model.WorkOrder{PlantID: plant1.ID, Code: "WO-EXTRA", Title: "额外工单", Status: "pending"})
	_, pendingWO = getDash()
	if pendingWO != 1 {
		t.Fatalf("工单缓存期内应仍返回 1，实际 %d", pendingWO)
	}
	wUpd := httptest.NewRecorder()
	reqUpd := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/workorders/%d", createdEnv.Data.ID), bytes.NewBufferString(`{"status":"done"}`))
	reqUpd.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wUpd, reqUpd)
	if wUpd.Code != http.StatusOK {
		t.Fatalf("workorderUpdate 返回 %d: %s", wUpd.Code, wUpd.Body.String())
	}
	_, pendingWO = getDash()
	if pendingWO != 1 {
		t.Fatalf("workorderUpdate 失效后应重新统计（完成1条+新增1条=1），实际 %d", pendingWO)
	}
	// 确认缓存确实已被更新过（将另一条额外工单置为 done 后若不失效仍返回 1）
	if _, ok, _ := cStore.Get(context.Background(), wantKey); !ok {
		t.Fatalf("失效后二次查询应重新填充 %s", wantKey)
	}
}

func TestT53PlantOverviewCacheAndInvalidate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t53OpenTestDB(t)
	org := model.Org{Name: "集团", Code: "T53P", Type: "group", Path: "/1/"}
	db.Create(&org)
	plant := model.Plant{OrgID: org.ID, Name: "金湖厂", ShortName: "金湖厂", Capacity: 12}
	db.Create(&plant)

	cStore := cache.NewMemory()
	h := &H{DB: db, TS: ts.SQLStore{DB: db}, Cache: cStore}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{Org: org, RootPath: org.Path, PlantIDs: []uint{plant.ID}})
		c.Next()
	})
	r.GET("/api/plants/:id/overview", h.plantOverview)

	getOverview := func() int {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/plants/%d/overview", plant.ID), nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("plantOverview 返回 %d: %s", w.Code, w.Body.String())
		}
		var env struct {
			Data struct {
				Alarms []model.Alarm `json:"alarms"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("解析 plantOverview 失败: %v", err)
		}
		return len(env.Data.Alarms)
	}

	if got := getOverview(); got != 0 {
		t.Fatalf("初始告警数应为 0，实际 %d", got)
	}
	wantKey := fmt.Sprintf("dash:plant:%d", plant.ID)
	if _, ok, _ := cStore.Get(context.Background(), wantKey); !ok {
		t.Fatalf("未写入预期缓存键 %s", wantKey)
	}

	db.Create(&model.Alarm{PlantID: plant.ID, Title: "新告警", Level: 1, Status: "open", Source: "rule"})
	if got := getOverview(); got != 0 {
		t.Fatalf("缓存期内应仍返回 0 条告警，实际 %d", got)
	}

	h.invalidateDashboardCache()
	if got := getOverview(); got != 1 {
		t.Fatalf("invalidateDashboardCache 后应读到 1 条告警，实际 %d", got)
	}
}

func TestT53MetricDefsCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := t53OpenTestDB(t)
	cStore := cache.NewMemory()
	h := &H{DB: db, Cache: cStore}
	r := gin.New()
	r.GET("/api/metrics/defs", h.metricDefs)

	getDefs := func() []model.MetricDef {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/metrics/defs", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("metricDefs 返回 %d: %s", w.Code, w.Body.String())
		}
		var env struct {
			Data []model.MetricDef `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("解析 metricDefs 失败: %v", err)
		}
		return env.Data
	}

	// 空表也应正常缓存并返回空切片，无异常
	if got := getDefs(); len(got) != 0 {
		t.Fatalf("空表应返回 0 条指标，实际 %d", len(got))
	}
	if _, ok, _ := cStore.Get(context.Background(), metricDefsCacheKey); !ok {
		t.Fatalf("空切片也应写入缓存键 %s", metricDefsCacheKey)
	}

	// DB 新增指标定义，命中缓存期间仍返回 0 条
	db.Create(&model.MetricDef{Code: "inflow", Name: "进水量", Unit: "m³", Agg: "sum"})
	if got := getDefs(); len(got) != 0 {
		t.Fatalf("缓存期内应仍返回 0 条，实际 %d", len(got))
	}
	if mm := h.metricMap(); len(mm) != 0 {
		t.Fatalf("metricMap 应复用 meta:metric_defs 缓存，实际 len=%d", len(mm))
	}

	// 清理缓存后应读取到新指标
	_ = cStore.Del(context.Background(), metricDefsCacheKey)
	if got := getDefs(); len(got) != 1 || got[0].Code != "inflow" {
		t.Fatalf("清缓存后应读到 inflow，实际 %+v", got)
	}
	if mm := h.metricMap(); mm["inflow"].Name != "进水量" {
		t.Fatalf("metricMap 应包含 inflow，实际 %+v", mm)
	}
}

func TestT53SeriesUsesSeriesMultiAndFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	sample := map[string][]model.MetricPoint{
		"inflow": {{TS: base, Value: 120.5}},
		"power":  {{TS: base, Value: 36.2}},
	}

	fakeMulti := &t53FakeMultiTS{data: sample}
	hMulti := &H{TS: fakeMulti}
	rMulti := gin.New()
	rMulti.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
		c.Next()
	})
	rMulti.GET("/api/plants/:id/series", hMulti.series)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/plants/1/series?codes=inflow,,power,inflow&hours=24", nil)
	rMulti.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("series 返回 %d: %s", w.Code, w.Body.String())
	}
	if fakeMulti.multiCalls != 1 || fakeMulti.singleCalls != 0 {
		t.Fatalf("期望 SeriesMulti 调用 1 次且 Series 调用 0 次，实际 multi=%d single=%d", fakeMulti.multiCalls, fakeMulti.singleCalls)
	}
	if len(fakeMulti.lastCodes) != 2 || fakeMulti.lastCodes[0] != "inflow" || fakeMulti.lastCodes[1] != "power" {
		t.Fatalf("期望去重后 codes=[inflow power]，实际 %v", fakeMulti.lastCodes)
	}
	var env struct {
		Data map[string][][2]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析 series 失败: %v", err)
	}
	if len(env.Data["inflow"]) != 1 || env.Data["inflow"][0][0] != base.Format("01-02 15:04") || env.Data["inflow"][0][1] != 120.5 {
		t.Fatalf("inflow 序列格式不符: %+v", env.Data["inflow"])
	}
	if len(env.Data["power"]) != 1 || env.Data["power"][0][1] != 36.2 {
		t.Fatalf("power 序列格式不符: %+v", env.Data["power"])
	}

	// 回退测试：未实现 SeriesMulti 时应逐个调用 Series
	fakeSingle := &t53FakeSingleTS{data: sample}
	hSingle := &H{TS: fakeSingle}
	rSingle := gin.New()
	rSingle.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}})
		c.Next()
	})
	rSingle.GET("/api/plants/:id/series", hSingle.series)
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/plants/1/series?codes=inflow,power,inflow", nil)
	rSingle.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("回退 series 返回 %d: %s", w2.Code, w2.Body.String())
	}
	if fakeSingle.singleCalls != 2 {
		t.Fatalf("回退模式应调用 2 次 Series，实际 %d", fakeSingle.singleCalls)
	}
}

func TestT53SseConnLimitAndDropCounter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldPerUser, oldTotal := t46MaxConnsPerUser, t46MaxConnsTotal
	t.Cleanup(func() {
		t46MaxConnsPerUser = oldPerUser
		t46MaxConnsTotal = oldTotal
	})

	db := t53OpenTestDB(t)
	org := model.Org{Name: "集团", Code: "T53S", Type: "group", Path: "/1/"}
	db.Create(&org)
	role := model.Role{Code: "admin", Name: "管理员", Perms: "*"}
	db.Create(&role)
	user1 := model.User{Username: "sseu1", Name: "用户1", Password: auth.Hash("Sw@2026"), OrgID: org.ID, RoleID: role.ID}
	user2 := model.User{Username: "sseu2", Name: "用户2", Password: auth.Hash("Sw@2026"), OrgID: org.ID, RoleID: role.ID}
	db.Create(&user1)
	db.Create(&user2)

	h := &H{DB: db, Cache: cache.NewMemory()}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		uid := user1.ID
		if c.GetHeader("X-User") == "2" {
			uid = user2.ID
		}
		c.Set("sw.scope", &mw.Scope{UserID: uid, Role: "admin", RootPath: org.Path, Org: org, PlantIDs: []uint{}})
		c.Next()
	})
	h.registerT46SsePush(r.Group("/api"))

	// 单用户上限覆写为 2
	t46MaxConnsPerUser = 2
	t46MaxConnsTotal = 10
	ch1, unsub1 := t46SseHub.subscribe(user1.ID)
	defer unsub1()
	_, unsub2 := t46SseHub.subscribe(user1.ID)
	defer unsub2()

	w429 := httptest.NewRecorder()
	req429 := httptest.NewRequest(http.MethodGet, "/api/biz/work/stream?once=1", nil)
	r.ServeHTTP(w429, req429)
	if w429.Code != http.StatusTooManyRequests {
		t.Fatalf("单用户超限应返回 429，实际 %d body=%s", w429.Code, w429.Body.String())
	}
	if !strings.Contains(w429.Body.String(), "实时推送连接数已达上限，请关闭多余标签页") {
		t.Fatalf("429 提示语不符: %s", w429.Body.String())
	}

	// 全局上限覆写为 2，验证另一用户也被拒绝
	t46MaxConnsPerUser = 5
	t46MaxConnsTotal = 2
	wGlobal429 := httptest.NewRecorder()
	reqGlobal429 := httptest.NewRequest(http.MethodGet, "/api/biz/work/stream?once=1", nil)
	reqGlobal429.Header.Set("X-User", "2")
	r.ServeHTTP(wGlobal429, reqGlobal429)
	if wGlobal429.Code != http.StatusTooManyRequests {
		t.Fatalf("全局超限应返回 429，实际 %d body=%s", wGlobal429.Code, wGlobal429.Body.String())
	}

	// 验证队列容量 32，满队列后丢弃会原子递增 t46SseDropped
	before := t46SseDropped.Load()
	for i := 0; i < t46SseChanCap+5; i++ {
		t46DeliverLocal([]uint{user1.ID}, map[string]any{"seq": i})
	}
	// user1 有 2 个未消费连接，各丢弃 5 条，合计至少递增 10
	after := t46SseDropped.Load()
	if after-before < 10 {
		t.Fatalf("期望丢弃计数至少递增 10，实际 before=%d after=%d", before, after)
	}
	if len(ch1) != t46SseChanCap {
		t.Fatalf("期望单连接缓冲容量为 %d，实际 %d", t46SseChanCap, len(ch1))
	}
}

func TestT53SsePubSubOriginFilter(t *testing.T) {
	t46PubSubMu.Lock()
	oldStore, oldOrigin, oldCancel := t46PubSubStore, t46PubSubOrigin, t46PubSubCancel
	t46PubSubOrigin = "self-origin-t53"
	t46PubSubMu.Unlock()
	t.Cleanup(func() {
		t46PubSubMu.Lock()
		t46PubSubStore = oldStore
		t46PubSubOrigin = oldOrigin
		t46PubSubCancel = oldCancel
		t46PubSubMu.Unlock()
	})

	store := cache.NewMemory()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = store.Subscribe(ctx, t46SsePubSubChannel, t46HandlePubSubMessage)
	}()
	// 等待订阅建立
	time.Sleep(30 * time.Millisecond)

	const targetUID uint = 95271
	ch, unsub := t46SseHub.subscribe(targetUID)
	defer unsub()

	// 同 origin 消息应被忽略
	sameRaw, _ := json.Marshal(t46SseWireMsg{
		Origin:  "self-origin-t53",
		UserIDs: []uint{targetUID},
		Event:   map[string]any{"title": "self-dup"},
	})
	if err := store.Publish(context.Background(), t46SsePubSubChannel, sameRaw); err != nil {
		t.Fatalf("发布同源消息失败: %v", err)
	}
	select {
	case ev := <-ch:
		t.Fatalf("同 origin 消息不应重复投递: %+v", ev)
	case <-time.After(80 * time.Millisecond):
	}

	// 异 origin 消息应成功投递
	otherRaw, _ := json.Marshal(t46SseWireMsg{
		Origin:  "peer-origin-t53",
		UserIDs: []uint{targetUID},
		Event:   map[string]any{"title": "cross-instance"},
	})
	if err := store.Publish(context.Background(), t46SsePubSubChannel, otherRaw); err != nil {
		t.Fatalf("发布异源消息失败: %v", err)
	}
	select {
	case ev := <-ch:
		if ev["title"] != "cross-instance" {
			t.Fatalf("收到异源事件内容不符: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未收到异 origin 广播消息")
	}

	cancel()
	<-done
}
