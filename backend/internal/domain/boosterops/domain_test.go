package boosterops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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
	dsn := "file:boosterops_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedUser(t *testing.T, db *gorm.DB, id uint, username, name string) {
	t.Helper()
	u := model.User{Username: username, Name: name}
	u.ID = id
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
}

func TestPlantScopeIsolationAndEmptyScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	seedUser(t, db, 11, "op1", "运维甲")

	r1 := BoosterRoom{PlantID: 1, RoomCode: "RM-P1", RoomName: "一厂泵房", BoostMode: "无负压", BenchmarkKwh: 0.4, DesignPressureMpa: 0.5}
	r2 := BoosterRoom{PlantID: 2, RoomCode: "RM-P2", RoomName: "二厂泵房", BoostMode: "箱式加压", BenchmarkKwh: 0.4, DesignPressureMpa: 0.5}
	if err := CreateRoom(db, &r1); err != nil {
		t.Fatal(err)
	}
	if err := CreateRoom(db, &r2); err != nil {
		t.Fatal(err)
	}

	h := &Handler{DB: db}

	// 1. 缺失 scope -> 403
	routerNoScope := gin.New()
	routerNoScope.GET("/rooms", h.rooms)
	w := httptest.NewRecorder()
	routerNoScope.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rooms", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing scope expected 403, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 非 admin 空/nil 范围 -> 403
	for _, ids := range [][]uint{nil, {}} {
		routerEmpty := gin.New()
		routerEmpty.GET("/rooms", func(c *gin.Context) {
			c.Set("sw.scope", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: ids})
			h.rooms(c)
		})
		w = httptest.NewRecorder()
		routerEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rooms", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope expected 403, got %d body=%s", w.Code, w.Body.String())
		}
	}

	// 3. 跨厂查询 -> 403
	routerScoped := gin.New()
	routerScoped.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(routerScoped.Group("/t77"), db)

	w = httptest.NewRecorder()
	routerScoped.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/t77/rooms?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query expected 403, got %d", w.Code)
	}

	// 4. 仅返回厂站 1 数据
	w = httptest.NewRecorder()
	routerScoped.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/t77/rooms", nil))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "RM-P2") || !strings.Contains(w.Body.String(), "RM-P1") {
		t.Fatalf("unexpected plant isolation response code=%d body=%s", w.Code, w.Body.String())
	}

	// 5. 同厂账号传 plantId=1 但关联厂站 2 的 RoomID -> 拒绝
	body := fmt.Sprintf(`{"plantId":1,"roomId":%d,"logNo":"L-CROSS","supplyM3":100,"powerKwh":20,"liftMpa":0.5}`, r2.ID)
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/t77/energy-logs", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	routerScoped.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-plant roomId expected 404, got %d body=%s", w.Code, w.Body.String())
	}

	// 6. 引擎层空范围保护
	if err := ReviewEnergyLog(db, 1, nil, "复核人", 22, "说明", time.Now()); err == nil {
		t.Fatal("empty plantIDs review should fail")
	}
	if err := UnlockBackflowTest(db, 1, []uint{}, "复核人", 22, time.Now()); err == nil {
		t.Fatal("empty plantIDs unlock should fail")
	}
	if err := ApproveFreqPlan(db, 1, nil, "批准人", 22, time.Now()); err == nil {
		t.Fatal("empty plantIDs approve should fail")
	}
}

func TestFutureTimestampAndForgedInputRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	seedUser(t, db, 21, "op_a", "巡检甲")

	room := BoosterRoom{PlantID: 1, RoomCode: "RM-F1", RoomName: "高区泵房", BoostMode: "叠压调蓄", BenchmarkKwh: 0.35, DesignPressureMpa: 0.5}
	if err := CreateRoom(db, &room); err != nil {
		t.Fatal(err)
	}

	// Engine 层拒绝未来时间戳 (> now + 1m)
	future := time.Now().Add(5 * time.Minute)
	if err := CreateEnergyLog(db, &BoosterEnergyLog{
		PlantID: 1, RoomID: room.ID, LogNo: "EN-FUT", SupplyM3: 100, PowerKwh: 20, LiftMpa: 0.5,
		RecordedAt: &future, Operator: "巡检甲", OperatorUserID: 21,
	}); err == nil {
		t.Fatal("future RecordedAt should be rejected")
	}
	if err := CreateBackflowTest(db, &BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-FUT", CheckPressureMpa: 0.05, Passed: true,
		TestedAt: &future, Inspector: "检定甲", InspectorUserID: 21,
	}); err == nil {
		t.Fatal("future TestedAt should be rejected")
	}

	// HTTP 层专用 DTO 防伪造输入，强制覆写时间戳与登录人并自动计算单位能耗
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 21, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(router.Group("/t77"), db)

	forgedEnergy := map[string]any{
		"id":             999,
		"plantId":        1,
		"roomId":         room.ID,
		"logNo":          "EN-FORGE",
		"supplyM3":       100,
		"powerKwh":       25,
		"liftMpa":        0.5,
		"unitKwh":        0.01,
		"overBenchmark":  false,
		"status":         "已复核归因",
		"operator":       "伪造操作员",
		"operatorUserId": 999,
		"reviewer":       "伪造复核员",
		"recordedAt":     future.Format(time.RFC3339),
	}
	raw, _ := json.Marshal(forgedEnergy)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/t77/energy-logs", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create energy log failed: code=%d body=%s", w.Code, w.Body.String())
	}
	var got BoosterEnergyLog
	if err := db.Where("log_no = ?", "EN-FORGE").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.ID == 999 || got.UnitKwh != 0.5 || !got.OverBenchmark || got.Status != "超基准红牌" || got.Operator != "巡检甲" || got.OperatorUserID != 21 || got.Reviewer != "" {
		t.Fatalf("forged fields were not stripped: %+v", got)
	}
	if got.RecordedAt == nil || got.RecordedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("RecordedAt was not forced to server now: %v", got.RecordedAt)
	}

	// HTTP 层回流检测也强制覆写 TestedAt 且忽略伪造状态
	forgedTest := map[string]any{
		"id":               888,
		"plantId":          1,
		"roomId":           room.ID,
		"testNo":           "BF-FORGE",
		"checkPressureMpa": 0.01,
		"passed":           false,
		"status":           "已复核解锁",
		"inspector":        "伪造检测员",
		"testedAt":         future.Format(time.RFC3339),
	}
	raw, _ = json.Marshal(forgedTest)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/t77/backflow-tests", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create backflow test failed: code=%d body=%s", w.Code, w.Body.String())
	}
	var gotTest BackflowTest
	if err := db.Where("test_no = ?", "BF-FORGE").First(&gotTest).Error; err != nil {
		t.Fatal(err)
	}
	if gotTest.Status != "不合格锁停" || gotTest.Inspector != "巡检甲" || gotTest.InspectorUserID != 21 || gotTest.TestedAt == nil || gotTest.TestedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("forged backflow fields were not stripped: %+v", gotTest)
	}
}

func TestEnergyLogDualSignReview(t *testing.T) {
	db := testDB(t)
	room := BoosterRoom{PlantID: 1, RoomCode: "RM-E1", RoomName: "节能泵房", BoostMode: "无负压", BenchmarkKwh: 0.4, DesignPressureMpa: 0.5}
	if err := CreateRoom(db, &room); err != nil {
		t.Fatal(err)
	}
	logRow := BoosterEnergyLog{
		PlantID: 1, RoomID: room.ID, LogNo: "EN-001",
		SupplyM3: 100, PowerKwh: 30, LiftMpa: 0.5, // unitKwh = 0.6 > 0.4
		Operator: "Alice", OperatorUserID: 31,
	}
	if err := CreateEnergyLog(db, &logRow); err != nil {
		t.Fatal(err)
	}
	if logRow.UnitKwh != 0.6 || !logRow.OverBenchmark || logRow.Status != "超基准红牌" {
		t.Fatalf("unexpected energy calculation: %+v", logRow)
	}
	// 同 UserID 拒绝
	if err := ReviewEnergyLog(db, logRow.ID, []uint{1}, "Bob", 31, "水泵效率衰减", time.Now()); err == nil {
		t.Fatal("same user id review should fail")
	}
	// trim + EqualFold 同名拒绝
	if err := ReviewEnergyLog(db, logRow.ID, []uint{1}, "  alice ", 32, "水泵效率衰减", time.Now()); err == nil {
		t.Fatal("same name review should fail")
	}
	// 空说明拒绝
	if err := ReviewEnergyLog(db, logRow.ID, []uint{1}, "Bob", 32, "   ", time.Now()); err == nil {
		t.Fatal("empty review note should fail")
	}
	// 异人复核成功
	if err := ReviewEnergyLog(db, logRow.ID, []uint{1}, "Bob", 32, "叶轮磨损已安排更换", time.Now()); err != nil {
		t.Fatal(err)
	}
	var updated BoosterEnergyLog
	db.First(&updated, logRow.ID)
	if updated.Status != "已复核归因" || updated.Reviewer != "Bob" || updated.ReviewerUserID != 32 {
		t.Fatalf("unexpected reviewed energy log: %+v", updated)
	}
}

func TestBackflowLockoutCannotUnlockWithPreseededFutureOrEarlierPass(t *testing.T) {
	db := testDB(t)
	room := BoosterRoom{PlantID: 1, RoomCode: "RM-BF1", RoomName: "倒流管控泵房", BoostMode: "箱式加压", BenchmarkKwh: 0.4, DesignPressureMpa: 0.5}
	if err := CreateRoom(db, &room); err != nil {
		t.Fatal(err)
	}

	// 预置一条更早的合格记录（id 小于后续不合格记录）
	past := time.Now().Add(-2 * time.Hour)
	earlierPass := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-EARLY-PASS", CheckPressureMpa: 0.06, Passed: true,
		TestedAt: &past, Inspector: "检定甲", InspectorUserID: 41,
	}
	if err := CreateBackflowTest(db, &earlierPass); err != nil {
		t.Fatal(err)
	}

	// 直接在库中预置一条“未来时间”的合格记录（id 仍小于后续不合格记录），验证无法绕过
	futurePreseed := time.Now().Add(24 * time.Hour)
	preseededFuture := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-PRESEED-FUTURE", CheckPressureMpa: 0.06, Passed: true,
		TestedAt: &futurePreseed, Inspector: "检定乙", InspectorUserID: 42, Status: "合格",
	}
	if err := db.Create(&preseededFuture).Error; err != nil {
		t.Fatal(err)
	}

	// 提交不合格检测，事务内自动锁停泵房
	failAt := time.Now().Add(-30 * time.Minute)
	failTest := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-FAIL-1", CheckPressureMpa: 0.01, Passed: false,
		TestedAt: &failAt, Inspector: "InspectorA", InspectorUserID: 43,
	}
	if err := CreateBackflowTest(db, &failTest); err != nil {
		t.Fatal(err)
	}
	var lockedRoom BoosterRoom
	db.First(&lockedRoom, room.ID)
	if lockedRoom.Status != "已锁停" {
		t.Fatalf("expected room 已锁停, got %s", lockedRoom.Status)
	}

	// 即使存在更早合格记录与预置未来合格记录（id < lastFail.ID），也不能解锁
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "ReviewerC", 45, time.Now()); err == nil {
		t.Fatal("preseeded future pass before fail should not unlock")
	}

	// 即使在 fail 后直接篡改入库一条未来时间戳的合格记录（id > lastFail.ID 但 tested_at > now + 1m），也不能解锁
	postFuture := time.Now().Add(2 * time.Hour)
	postFuturePass := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-POST-FUTURE", CheckPressureMpa: 0.06, Passed: true,
		TestedAt: &postFuture, Inspector: "InspectorB", InspectorUserID: 44, Status: "合格",
	}
	if err := db.Create(&postFuturePass).Error; err != nil {
		t.Fatal(err)
	}
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "ReviewerC", 45, time.Now()); err == nil {
		t.Fatal("future-timestamp pass after fail should not unlock")
	}

	// 新增合法的晚于 lastFail 的合格复检记录
	retestAt := time.Now().Add(-5 * time.Minute)
	validRetest := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-RETEST-OK", CheckPressureMpa: 0.058, Passed: true,
		TestedAt: &retestAt, Inspector: "InspectorB", InspectorUserID: 44,
	}
	if err := CreateBackflowTest(db, &validRetest); err != nil {
		t.Fatal(err)
	}

	// 复核人不能与不合格检测人相同（ID 或大小写同名）
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "ReviewerX", 43, time.Now()); err == nil {
		t.Fatal("same user as fail inspector should fail")
	}
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, " inspectora ", 99, time.Now()); err == nil {
		t.Fatal("same name as fail inspector should fail")
	}
	// 复核人不能与合格复检检测人相同（ID 或大小写同名）
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "ReviewerY", 44, time.Now()); err == nil {
		t.Fatal("same user as retest inspector should fail")
	}
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "INSPECTORB", 98, time.Now()); err == nil {
		t.Fatal("same name as retest inspector should fail")
	}

	// 独立第三人复核解锁成功
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "ReviewerC", 45, time.Now()); err != nil {
		t.Fatalf("expected unlock success, got %v", err)
	}
	db.First(&lockedRoom, room.ID)
	var unlockedTest BackflowTest
	db.First(&unlockedTest, failTest.ID)
	if lockedRoom.Status != "运行中" || unlockedTest.Status != "已复核解锁" || unlockedTest.ReviewerUserID != 45 {
		t.Fatalf("unexpected post-unlock state room=%+v test=%+v", lockedRoom, unlockedTest)
	}
}

func TestLockedRoomForbidsFreqPlanApproval(t *testing.T) {
	db := testDB(t)
	room := BoosterRoom{PlantID: 1, RoomCode: "RM-FQ1", RoomName: "变频泵房", BoostMode: "无负压", BenchmarkKwh: 0.4, DesignPressureMpa: 0.55}
	if err := CreateRoom(db, &room); err != nil {
		t.Fatal(err)
	}
	failAt := time.Now().Add(-10 * time.Minute)
	failTest := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-LOCK-FQ", CheckPressureMpa: 0.01, Passed: false,
		TestedAt: &failAt, Inspector: "检定甲", InspectorUserID: 51,
	}
	if err := CreateBackflowTest(db, &failTest); err != nil {
		t.Fatal(err)
	}

	plan := FreqSavePlan{
		PlantID: 1, RoomID: room.ID, PlanNo: "FQ-001", PeakStart: "08:00", PeakEnd: "20:00",
		TargetPressureMpa: 0.45, ExpectedSavePct: 12, Proposer: "调度甲", ProposerUserID: 52,
	}
	if err := CreateFreqPlan(db, &plan); err != nil {
		t.Fatal(err)
	}

	// 泵房已锁停时禁止启用变频方案
	if err := ApproveFreqPlan(db, plan.ID, []uint{1}, "值长乙", 53, time.Now()); err == nil {
		t.Fatal("locked room must forbid freq plan approval")
	}

	// 复检并解锁后，同人审批仍拒绝，异人双签审批通过
	retestAt := time.Now().Add(-2 * time.Minute)
	if err := CreateBackflowTest(db, &BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-UNLOCK-FQ", CheckPressureMpa: 0.06, Passed: true,
		TestedAt: &retestAt, Inspector: "复检丙", InspectorUserID: 54,
	}); err != nil {
		t.Fatal(err)
	}
	if err := UnlockBackflowTest(db, failTest.ID, []uint{1}, "值长丁", 55, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := ApproveFreqPlan(db, plan.ID, []uint{1}, "调度甲", 56, time.Now()); err == nil {
		t.Fatal("same name proposer/approver should fail")
	}
	if err := ApproveFreqPlan(db, plan.ID, []uint{1}, "值长乙", 53, time.Now()); err != nil {
		t.Fatalf("expected freq plan approval after unlock, got %v", err)
	}
	var got FreqSavePlan
	db.First(&got, plan.ID)
	if got.Status != "已启用" || got.ApproverUserID != 53 {
		t.Fatalf("unexpected approved plan: %+v", got)
	}
}

func TestConcurrentUnlockAndApproveDualSignRaceSafe(t *testing.T) {
	db := testDB(t)
	room := BoosterRoom{PlantID: 1, RoomCode: "RM-RACE", RoomName: "并发测试泵房", BoostMode: "叠压调蓄", BenchmarkKwh: 0.4, DesignPressureMpa: 0.5}
	if err := CreateRoom(db, &room); err != nil {
		t.Fatal(err)
	}
	failAt := time.Now().Add(-10 * time.Minute)
	failTest := BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-RACE-FAIL", CheckPressureMpa: 0.01, Passed: false,
		TestedAt: &failAt, Inspector: "检定甲", InspectorUserID: 61,
	}
	if err := CreateBackflowTest(db, &failTest); err != nil {
		t.Fatal(err)
	}
	retestAt := time.Now().Add(-2 * time.Minute)
	if err := CreateBackflowTest(db, &BackflowTest{
		PlantID: 1, RoomID: room.ID, TestNo: "BF-RACE-PASS", CheckPressureMpa: 0.06, Passed: true,
		TestedAt: &retestAt, Inspector: "复检乙", InspectorUserID: 62,
	}); err != nil {
		t.Fatal(err)
	}

	// 并发异人双签解锁，仅允许 1 次成功
	var wg sync.WaitGroup
	var mu sync.Mutex
	unlockOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if UnlockBackflowTest(db, failTest.ID, []uint{1}, fmt.Sprintf("复核人%d", idx), uint(100+idx), time.Now()) == nil {
				mu.Lock()
				unlockOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if unlockOK != 1 {
		t.Fatalf("expected exactly 1 concurrent unlock success, got %d", unlockOK)
	}

	// 并发异人双签审批变频方案，仅允许 1 次成功
	plan := FreqSavePlan{
		PlantID: 1, RoomID: room.ID, PlanNo: "FQ-RACE", PeakStart: "07:00", PeakEnd: "19:00",
		TargetPressureMpa: 0.44, ExpectedSavePct: 15, Proposer: "调度员甲", ProposerUserID: 71,
	}
	if err := CreateFreqPlan(db, &plan); err != nil {
		t.Fatal(err)
	}
	approveOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if ApproveFreqPlan(db, plan.ID, []uint{1}, fmt.Sprintf("批准人%d", idx), uint(200+idx), time.Now()) == nil {
				mu.Lock()
				approveOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("expected exactly 1 concurrent approve success, got %d", approveOK)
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
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	expectations := []struct {
		model any
		want  int64
	}{
		{&BoosterRoom{}, 2},
		{&BoosterEnergyLog{}, 2},
		{&BackflowTest{}, 3},
		{&FreqSavePlan{}, 2},
	}
	for _, ex := range expectations {
		var count int64
		db.Model(ex.model).Count(&count)
		if count != ex.want {
			t.Fatalf("demo idempotency mismatch for %T: got=%d want=%d", ex.model, count, ex.want)
		}
	}
}
