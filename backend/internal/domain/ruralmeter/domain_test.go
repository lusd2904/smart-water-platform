package ruralmeter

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
	dsn := fmt.Sprintf("file:ruralmeter_%s_%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"), testDBSeq.Add(1))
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
	return db
}

func TestNrwHighAlertAndDifferentActorReview(t *testing.T) {
	db := testDB(t)
	v := VillageMeter{PlantID: 1, VillageCode: "V-01", TownName: "青山镇", VillageName: "溪口村", MasterMeterNo: "M-01", HouseholdCount: 200}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}

	// 正常产销差（20% <= 25%）
	normalLog := VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-N1", PeriodMonth: "2026-10",
		SupplyM3: 1000, BilledM3: 800, Operator: "张三", OperatorUserID: 10,
	}
	if err := createNrwLog(db, &normalLog); err != nil {
		t.Fatal(err)
	}
	if normalLog.NrwPct != 20 || normalLog.HighAlert || normalLog.Status != "正常" {
		t.Fatalf("unexpected normal nrw log: %+v", normalLog)
	}
	// 非超差待复核不可复核
	if err := reviewNrwLog(db, normalLog.ID, []uint{1}, "李四", 20, "正常记录", time.Now()); err == nil {
		t.Fatal("normal nrw log should not be reviewable")
	}

	// 超差红牌（30% > 25%）
	highLog := VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-H1", PeriodMonth: "2026-11",
		SupplyM3: 1000, BilledM3: 700, Operator: "Alice", OperatorUserID: 11,
	}
	if err := createNrwLog(db, &highLog); err != nil {
		t.Fatal(err)
	}
	if highLog.NrwPct != 30 || !highLog.HighAlert || highLog.Status != "超差待复核" {
		t.Fatalf("expected high alert nrw log, got: %+v", highLog)
	}
	// 同人（同 ID 或同姓名大小写）复核拦截
	if err := reviewNrwLog(db, highLog.ID, []uint{1}, "Bob", 11, "支管暗漏", time.Now()); err == nil {
		t.Fatal("same user id review should fail")
	}
	if err := reviewNrwLog(db, highLog.ID, []uint{1}, "alice", 12, "支管暗漏", time.Now()); err == nil {
		t.Fatal("same actor name review should fail")
	}
	// 缺少归因说明拦截
	if err := reviewNrwLog(db, highLog.ID, []uint{1}, "Bob", 12, "  ", time.Now()); err == nil {
		t.Fatal("empty review note should fail")
	}
	// 异人复核通过
	if err := reviewNrwLog(db, highLog.ID, []uint{1}, "Bob", 12, "排查发现东片区DN63支管暗漏已修", time.Now()); err != nil {
		t.Fatal(err)
	}
	var got VillageNrwLog
	if err := db.First(&got, highLog.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "已复核归因" || got.Reviewer != "Bob" || got.ReviewerUserID != 12 || got.ReviewedAt == nil {
		t.Fatalf("unexpected reviewed log: %+v", got)
	}
	// 重复复核拦截
	if err := reviewNrwLog(db, highLog.ID, []uint{1}, "Charlie", 13, "二次复核", time.Now()); err == nil {
		t.Fatal("duplicate review should fail")
	}
}

func TestNrwCrossPlantVillageRejected(t *testing.T) {
	db := testDB(t)
	v := VillageMeter{PlantID: 2, VillageCode: "V-02", TownName: "绿水镇", VillageName: "南坪村", MasterMeterNo: "M-02", HouseholdCount: 150}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}
	log := VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-CROSS", PeriodMonth: "2026-11",
		SupplyM3: 500, BilledM3: 400, Operator: "张三", OperatorUserID: 10,
	}
	if err := createNrwLog(db, &log); err == nil {
		t.Fatal("cross-plant village reference must be rejected")
	}
}

func TestHardshipReliefDuplicateMonthBlocked(t *testing.T) {
	db := testDB(t)
	r1 := HardshipRelief{
		PlantID: 1, ReliefNo: "RL-001", HouseholdNo: "HH-1001", HouseholdName: "陈德顺",
		PeriodMonth: "2026-11", ReliefType: "低保", AmountYuan: 36, Applicant: "赵明", ApplicantUserID: 21,
	}
	if err := createRelief(db, &r1); err != nil {
		t.Fatal(err)
	}
	// 同厂站同户同月重复登记必须被唯一索引拦截并返回 409
	r2 := HardshipRelief{
		PlantID: 1, ReliefNo: "RL-002", HouseholdNo: "HH-1001", HouseholdName: "陈德顺",
		PeriodMonth: "2026-11", ReliefType: "特困", AmountYuan: 48, Applicant: "赵明", ApplicantUserID: 21,
	}
	err := createRelief(db, &r2)
	if err == nil {
		t.Fatal("duplicate household relief in same month must fail")
	}
	var re requestError
	if !errors.As(err, &re) || re.code != http.StatusConflict {
		t.Fatalf("expected 409 conflict error, got: %v", err)
	}
	// 次月可正常登记
	r3 := HardshipRelief{
		PlantID: 1, ReliefNo: "RL-003", HouseholdNo: "HH-1001", HouseholdName: "陈德顺",
		PeriodMonth: "2026-12", ReliefType: "低保", AmountYuan: 36, Applicant: "赵明", ApplicantUserID: 21,
	}
	if err := createRelief(db, &r3); err != nil {
		t.Fatal(err)
	}
}

func TestPowerSubsidyRequiresMonthlyNrwLog(t *testing.T) {
	db := testDB(t)
	sub := PowerSubsidy{
		PlantID: 1, SubNo: "PS-001", PeriodMonth: "2026-11",
		PowerKwh: 12000, NormalFeeYuan: 9600, SubsidyYuan: 2400, Creator: "吴涛", CreatorUserID: 31,
	}
	if err := createPowerSubsidy(db, &sub); err == nil {
		t.Fatal("power subsidy without monthly nrw log must be rejected")
	}

	v := VillageMeter{PlantID: 1, VillageCode: "V-PS", TownName: "青山镇", VillageName: "河东村", MasterMeterNo: "M-PS", HouseholdCount: 180}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}
	nrw := VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-PS", PeriodMonth: "2026-11",
		SupplyM3: 2000, BilledM3: 1700, Operator: "陈建国", OperatorUserID: 30,
	}
	if err := createNrwLog(db, &nrw); err != nil {
		t.Fatal(err)
	}
	if err := createPowerSubsidy(db, &sub); err != nil {
		t.Fatalf("power subsidy should pass after nrw log exists: %v", err)
	}
	if sub.Status != "待审批" {
		t.Fatalf("expected 待审批, got %s", sub.Status)
	}
}

func TestConcurrentVerifyReliefAndApproveSubsidy(t *testing.T) {
	db := testDB(t)
	rel := HardshipRelief{
		PlantID: 1, ReliefNo: "RL-RACE", HouseholdNo: "HH-RACE", HouseholdName: "周桂芳",
		PeriodMonth: "2026-11", ReliefType: "特困", AmountYuan: 50, Applicant: "申请人甲", ApplicantUserID: 100,
	}
	if err := createRelief(db, &rel); err != nil {
		t.Fatal(err)
	}
	v := VillageMeter{PlantID: 1, VillageCode: "V-RACE", TownName: "绿水镇", VillageName: "石桥村", MasterMeterNo: "M-RACE", HouseholdCount: 120}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}
	nrw := VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-RACE", PeriodMonth: "2026-11",
		SupplyM3: 1500, BilledM3: 1200, Operator: "抄表员", OperatorUserID: 101,
	}
	if err := createNrwLog(db, &nrw); err != nil {
		t.Fatal(err)
	}
	sub := PowerSubsidy{
		PlantID: 1, SubNo: "PS-RACE", PeriodMonth: "2026-11",
		PowerKwh: 10000, NormalFeeYuan: 8000, SubsidyYuan: 2000, Creator: "申报人甲", CreatorUserID: 102,
	}
	if err := createPowerSubsidy(db, &sub); err != nil {
		t.Fatal(err)
	}

	const workers = 12
	var relOK, subOK atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		idx := uint(200 + i)
		name := "复核员" + string(rune('A'+i))
		wg.Add(2)
		go func() {
			defer wg.Done()
			if verifyRelief(db, rel.ID, []uint{1}, name, idx, time.Now()) == nil {
				relOK.Add(1)
			}
		}()
		go func() {
			defer wg.Done()
			if approvePowerSubsidy(db, sub.ID, []uint{1}, name, idx, time.Now()) == nil {
				subOK.Add(1)
			}
		}()
	}
	wg.Wait()
	if relOK.Load() != 1 {
		t.Fatalf("expected exactly 1 relief verify success, got %d", relOK.Load())
	}
	if subOK.Load() != 1 {
		t.Fatalf("expected exactly 1 subsidy approve success, got %d", subOK.Load())
	}
}

func TestFutureTimestampAndForgedInputRejected(t *testing.T) {
	db := testDB(t)
	v := VillageMeter{PlantID: 1, VillageCode: "V-TIME", TownName: "青山镇", VillageName: "柳林村", MasterMeterNo: "M-TIME", HouseholdCount: 90}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}
	// engine 层拒绝未来时间戳
	future := time.Now().Add(10 * time.Minute)
	log := VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-FUT", PeriodMonth: "2026-11",
		SupplyM3: 1000, BilledM3: 600, RecordedAt: &future, Operator: "张三", OperatorUserID: 10,
	}
	if err := createNrwLog(db, &log); err == nil {
		t.Fatal("future recordedAt must be rejected by engine")
	}

	// HTTP 层专用 DTO 忽略伪造字段并强制覆写 RecordedAt
	gin.SetMode(gin.TestMode)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.User{Base: model.Base{ID: 55}, Username: "op55", Name: "操作员55"})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 55, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t76-rural-meter"), db)

	payload := map[string]any{
		"id":             999,
		"plantId":        1,
		"villageId":      v.ID,
		"logNo":          "NRW-HTTP-1",
		"periodMonth":    "2026-11",
		"supplyM3":       1000,
		"billedM3":       600,
		"nrwPct":         1,
		"highAlert":      false,
		"status":         "已复核归因",
		"reviewer":       "伪造审核人",
		"recordedAt":     time.Now().Add(24 * time.Hour).Format(time.RFC3339),
		"reviewedAt":     time.Now().Format(time.RFC3339),
		"operator":       "伪造填报人",
		"operatorUserId": 999,
	}
	body, _ := json.Marshal(payload)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t76-rural-meter/nrw-logs", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var got VillageNrwLog
	if err := db.Where("log_no = ?", "NRW-HTTP-1").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.ID == 999 || got.Status != "超差待复核" || !got.HighAlert || got.NrwPct != 40 || got.Reviewer != "" || got.Operator != "操作员55" || got.OperatorUserID != 55 {
		t.Fatalf("forged fields leaked into persisted record: %+v", got)
	}
	if got.RecordedAt == nil || got.RecordedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("recordedAt was not overwritten by server time: %+v", got.RecordedAt)
	}
}

func TestPlantScopeIsolationAndEmptyScopeBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	h := &Handler{DB: db}

	// 无 scope 返回 403
	r1 := gin.New()
	r1.GET("/villages", h.villages)
	w := httptest.NewRecorder()
	r1.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/villages", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing scope expected 403, got %d", w.Code)
	}

	// 非 admin 空范围返回 403
	r2 := gin.New()
	r2.GET("/villages", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "operator", PlantIDs: nil})
		h.villages(c)
	})
	w = httptest.NewRecorder()
	r2.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/villages", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("empty scope expected 403, got %d", w.Code)
	}

	// 跨厂站查询返回 403
	r3 := gin.New()
	r3.GET("/villages", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 1, Role: "operator", PlantIDs: []uint{1}})
		h.villages(c)
	})
	w = httptest.NewRecorder()
	r3.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/villages?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant query expected 403, got %d", w.Code)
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
	for _, m := range []any{&VillageMeter{}, &VillageNrwLog{}, &HardshipRelief{}, &PowerSubsidy{}} {
		var cnt int64
		if err := db.Model(m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != 2 {
			t.Fatalf("expected 2 rows for %T, got %d", m, cnt)
		}
	}

	// 跨自然月重启执行 PolishDemoData 必须幂等且不撞 relief_no 唯一索引
	nextMonth := time.Now().AddDate(0, 1, 0)
	if err := polishDemoDataAt(db, nextMonth); err != nil {
		t.Fatalf("cross-month polishDemoDataAt failed: %v", err)
	}
	if err := polishDemoDataAt(db, nextMonth); err != nil {
		t.Fatalf("cross-month polishDemoDataAt second run failed: %v", err)
	}
	var relCnt int64
	if err := db.Model(&HardshipRelief{}).Count(&relCnt).Error; err != nil {
		t.Fatal(err)
	}
	if relCnt != 4 {
		t.Fatalf("expected 4 relief rows across two months, got %d", relCnt)
	}
}

func TestPutReadbackIgnoresInvalidPlantQueryAndEmptyListsReturnJSONArray(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.User{Base: model.Base{ID: 61}, Username: "rev61", Name: "复核专员"})

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 61, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t76-rural-meter"), db)

	// 1. 所有空列表接口必须返回 JSON 数组 []，严禁返回 null
	for _, path := range []string{"/villages", "/nrw-logs", "/reliefs", "/power-subs"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t76-rural-meter"+path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d body=%s", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s expected empty JSON array, got body=%s", path, w.Body.String())
		}
	}

	// 2. PUT 接口带 ?plantId=abc 写后回读不得误报 400/403/404
	v := VillageMeter{PlantID: 1, VillageCode: "V-PUT", TownName: "青山镇", VillageName: "测试村", MasterMeterNo: "M-PUT", HouseholdCount: 80}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}
	nrw := VillageNrwLog{PlantID: 1, VillageID: v.ID, LogNo: "NRW-PUT", PeriodMonth: "2026-12", SupplyM3: 1000, BilledM3: 600, Operator: "抄表员甲", OperatorUserID: 60}
	if err := createNrwLog(db, &nrw); err != nil {
		t.Fatal(err)
	}
	rel := HardshipRelief{PlantID: 1, ReliefNo: "RL-PUT", HouseholdNo: "HH-PUT", HouseholdName: "王大爷", PeriodMonth: "2026-12", ReliefType: "低保", AmountYuan: 40, Applicant: "农水员甲", ApplicantUserID: 60}
	if err := createRelief(db, &rel); err != nil {
		t.Fatal(err)
	}
	sub := PowerSubsidy{PlantID: 1, SubNo: "PS-PUT", PeriodMonth: "2026-12", PowerKwh: 5000, NormalFeeYuan: 4000, SubsidyYuan: 1000, Creator: "财务甲", CreatorUserID: 60}
	if err := createPowerSubsidy(db, &sub); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t76-rural-meter/nrw-logs/%d/review?plantId=abc", nrw.ID), bytes.NewBufferString(`{"reviewNote":"支管排查修复"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT review with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t76-rural-meter/reliefs/%d/verify?plantId=abc", rel.ID), bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT verify with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t76-rural-meter/power-subs/%d/approve?plantId=abc", sub.ID), bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestRound2BeforePositiveValidationBlocksSubCentValues(t *testing.T) {
	db := testDB(t)
	v := VillageMeter{PlantID: 1, VillageCode: "V-RND", TownName: "青山镇", VillageName: "舍入村", MasterMeterNo: "M-RND", HouseholdCount: 50}
	if err := createVillage(db, &v); err != nil {
		t.Fatal(err)
	}
	if err := createNrwLog(db, &VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-TINY", PeriodMonth: "2026-12",
		SupplyM3: 0.001, BilledM3: 0, Operator: "张三", OperatorUserID: 10,
	}); err == nil {
		t.Fatal("supplyM3=0.001 rounding to 0.00 must be rejected")
	}
	if err := createRelief(db, &HardshipRelief{
		PlantID: 1, ReliefNo: "RL-TINY", HouseholdNo: "HH-TINY", HouseholdName: "李四",
		PeriodMonth: "2026-12", ReliefType: "低保", AmountYuan: 0.001, Applicant: "赵明", ApplicantUserID: 11,
	}); err == nil {
		t.Fatal("amountYuan=0.001 rounding to 0.00 must be rejected")
	}
	if err := createNrwLog(db, &VillageNrwLog{
		PlantID: 1, VillageID: v.ID, LogNo: "NRW-OK-RND", PeriodMonth: "2026-12",
		SupplyM3: 1000, BilledM3: 800, Operator: "张三", OperatorUserID: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := createPowerSubsidy(db, &PowerSubsidy{
		PlantID: 1, SubNo: "PS-TINY", PeriodMonth: "2026-12",
		PowerKwh: 100, NormalFeeYuan: 100, SubsidyYuan: 0.001, Creator: "吴涛", CreatorUserID: 12,
	}); err == nil {
		t.Fatal("subsidyYuan=0.001 rounding to 0.00 must be rejected")
	}
}
