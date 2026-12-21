package ruraltank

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
	dsn := fmt.Sprintf("file:ruraltank_%s_%d?mode=memory&cache=shared", name, testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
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

func seedTank(t *testing.T, db *gorm.DB, plantID uint, code string) HighTank {
	t.Helper()
	row := HighTank{
		PlantID:     plantID,
		TankCode:    code,
		TankName:    "高位水池-" + code,
		VillageName: "青山村",
		CapacityM3:  200,
		MinLevelM:   0.8,
		MaxLevelM:   3.5,
	}
	if err := CreateTank(db, []uint{plantID}, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestPlantScopeEmptyScopeAndCrossPlantIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)

	if httputil.ContainsPlant(nil, 1) {
		t.Fatal("empty plant scope should deny")
	}

	t1 := seedTank(t, db, 1, "TK-P1")
	_ = seedTank(t, db, 2, "TK-P2")

	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "op11", Name: "运行员甲"})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "op12", Name: "审批员乙"})

	// 准备一条厂站 1 的洗消单与锁池复供单用于校验 PUT 空范围 403
	cln := TankCleanOrder{
		PlantID:       1,
		TankID:        t1.ID,
		OrderNo:       "CLN-P1-1",
		Disinfectant:  "次氯酸钠",
		CleanTeam:     "一班",
		Creator:       "运行员甲",
		CreatorUserID: 11,
	}
	if err := CreateCleanOrder(db, []uint{1}, &cln); err != nil {
		t.Fatal(err)
	}
	rst := TankRestoreReq{
		PlantID:         1,
		TankID:          t1.ID,
		RestoreNo:       "RST-P1-1",
		RectifyNote:     "清洗完毕待复供",
		Applicant:       "运行员甲",
		ApplicantUserID: 11,
	}
	if err := CreateRestoreReq(db, []uint{1}, &rst); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	var currentScope *mw.Scope
	r.Use(func(c *gin.Context) {
		if currentScope != nil {
			c.Set("sw.scope", currentScope)
		}
		c.Next()
	})
	Register(r.Group(""), db)

	// 1. 缺失 scope 一律 403
	currentScope = nil
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tanks", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing scope expected 403, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 非 admin 空范围（[]uint{} 和 nil）查询返回 200 空集
	for _, emptyScope := range []*mw.Scope{
		{UserID: 12, Role: "operator", PlantIDs: []uint{}},
		{UserID: 12, Role: "operator", PlantIDs: nil},
	} {
		currentScope = emptyScope
		for _, path := range []string{"/tanks", "/chlor-logs", "/cleanings", "/restores"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("empty scope GET %s expected 200 empty list, got %d body=%s", path, w.Code, w.Body.String())
			}
			var payload struct {
				Code int `json:"code"`
				Data struct {
					List []json.RawMessage `json:"list"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatalf("unmarshal %s: %v", path, err)
			}
			if len(payload.Data.List) != 0 {
				t.Fatalf("empty scope GET %s leaked %d rows", path, len(payload.Data.List))
			}
		}

		// 非 admin 空范围写入（全部 POST/PUT）一律返回 403
		writeCases := []struct {
			method string
			url    string
			body   string
		}{
			{http.MethodPost, "/tanks", `{"plantId":1,"tankCode":"TK-NO","tankName":"无权池","villageName":"村","capacityM3":100,"minLevelM":0.5,"maxLevelM":3}`},
			{http.MethodPost, "/chlor-logs", fmt.Sprintf(`{"plantId":1,"tankId":%d,"logNo":"CL-NO","levelM":2,"residualClMgL":0.5,"turbidityNtu":0.3}`, t1.ID)},
			{http.MethodPost, "/cleanings", fmt.Sprintf(`{"plantId":1,"tankId":%d,"orderNo":"CLN-NO","disinfectant":"次氯酸钠","cleanTeam":"班"}`, t1.ID)},
			{http.MethodPut, fmt.Sprintf("/cleanings/%d/verify", cln.ID), `{}`},
			{http.MethodPost, "/restores", fmt.Sprintf(`{"plantId":1,"tankId":%d,"restoreNo":"RST-NO","rectifyNote":"说明"}`, t1.ID)},
			{http.MethodPut, fmt.Sprintf("/restores/%d/approve", rst.ID), `{}`},
		}
		for _, wc := range writeCases {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(wc.method, wc.url, strings.NewReader(wc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("empty scope %s %s expected 403, got %d body=%s", wc.method, wc.url, w.Code, w.Body.String())
			}
		}
	}

	// 3. 跨厂查询与跨厂写入拒绝，本厂仅见本厂记录
	currentScope = &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tanks?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant query expected 403, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tanks", strings.NewReader(`{"plantId":2,"tankCode":"TK-X","tankName":"越权池","villageName":"村","capacityM3":100,"minLevelM":0.5,"maxLevelM":3}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant write expected 403, got %d", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tanks", nil))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "TK-P2") || !strings.Contains(w.Body.String(), "TK-P1") {
		t.Fatalf("plant isolation leaked: code=%d body=%s", w.Code, w.Body.String())
	}

	// 4. 关联 TankID 跨 PlantID 在 engine 层必须拦截
	if err := CreateChlorineLog(db, []uint{2}, &ChlorineLog{
		PlantID:        2,
		TankID:         t1.ID,
		LogNo:          "CL-CROSS",
		LevelM:         2.0,
		ResidualClMgL:  0.5,
		TurbidityNtu:   0.3,
		Operator:       "张工",
		OperatorUserID: 11,
	}); err == nil {
		t.Fatal("cross-plant tank chlorine log should fail")
	}
}

func TestTankValidationAndAutoLockOnDryRunOverflowChlorineTurbidity(t *testing.T) {
	db := testDB(t)

	// 参数非法拦截
	badTanks := []HighTank{
		{PlantID: 1, TankCode: "BAD-1", TankName: "池1", VillageName: "村", CapacityM3: 0, MinLevelM: 0.5, MaxLevelM: 3.0},
		{PlantID: 1, TankCode: "BAD-2", TankName: "池2", VillageName: "村", CapacityM3: 100, MinLevelM: 0, MaxLevelM: 3.0},
		{PlantID: 1, TankCode: "BAD-3", TankName: "池3", VillageName: "村", CapacityM3: 100, MinLevelM: 3.0, MaxLevelM: 3.0},
		{PlantID: 1, TankCode: "BAD-4", TankName: "池4", VillageName: "村", CapacityM3: 100, MinLevelM: 3.5, MaxLevelM: 2.0},
	}
	for _, bt := range badTanks {
		row := bt
		if err := CreateTank(db, []uint{1}, &row); err == nil {
			t.Fatalf("invalid tank should fail: %+v", bt)
		}
	}

	// 伪造状态在创建时强制覆写为正常蓄水
	tank := HighTank{
		PlantID:     1,
		TankCode:    "TK-AUTO-01",
		TankName:    "东山高位水池",
		VillageName: "东山村",
		CapacityM3:  250,
		MinLevelM:   0.8,
		MaxLevelM:   3.2,
		LastLockID:  999,
		Status:      StatusTankLocked,
	}
	if err := CreateTank(db, []uint{1}, &tank); err != nil {
		t.Fatal(err)
	}
	if tank.Status != StatusTankNormal || tank.LastLockID != 0 || tank.LastLockAt != nil {
		t.Fatalf("tank initial fields not sanitized: %+v", tank)
	}

	// 合格巡测不锁池
	okLog := ChlorineLog{
		PlantID:        1,
		TankID:         tank.ID,
		LogNo:          "CL-OK-1",
		LevelM:         2.0,
		ResidualClMgL:  0.5,
		TurbidityNtu:   0.4,
		Operator:       "巡检员A",
		OperatorUserID: 21,
	}
	if err := CreateChlorineLog(db, []uint{1}, &okLog); err != nil {
		t.Fatal(err)
	}
	if !okLog.Passed || okLog.FailReason != "" {
		t.Fatalf("expected passed log, got %+v", okLog)
	}
	var got HighTank
	db.First(&got, tank.ID)
	if got.Status != StatusTankNormal || got.LastLockID != 0 {
		t.Fatalf("passed log should not lock tank: %+v", got)
	}

	// 低液位防干烧自动停泵锁池
	tLow := time.Now().UTC().Add(-10 * time.Minute)
	lowLog := ChlorineLog{
		PlantID:        1,
		TankID:         tank.ID,
		LogNo:          "CL-LOW-1",
		LevelM:         0.45,
		ResidualClMgL:  0.5,
		TurbidityNtu:   0.4,
		SampledAt:      &tLow,
		Operator:       "巡检员A",
		OperatorUserID: 21,
	}
	if err := CreateChlorineLog(db, []uint{1}, &lowLog); err != nil {
		t.Fatal(err)
	}
	if lowLog.Passed || !strings.Contains(lowLog.FailReason, "防干烧") {
		t.Fatalf("expected dry-run failure, got %+v", lowLog)
	}
	db.First(&got, tank.ID)
	if got.Status != StatusTankLocked || got.LastLockID != lowLog.ID || got.LastLockAt == nil {
		t.Fatalf("tank should be locked by dry-run: %+v", got)
	}

	// 余氯超标(>2.0) + 浊度超标(>1.0) + 高液位溢流均触发锁池并推进 LastLockID/LastLockAt
	tHigh := time.Now().UTC().Add(-5 * time.Minute)
	badLog2 := ChlorineLog{
		PlantID:        1,
		TankID:         tank.ID,
		LogNo:          "CL-OVER-2",
		LevelM:         3.6,
		ResidualClMgL:  2.4,
		TurbidityNtu:   1.5,
		SampledAt:      &tHigh,
		Operator:       "巡检员A",
		OperatorUserID: 21,
	}
	if err := CreateChlorineLog(db, []uint{1}, &badLog2); err != nil {
		t.Fatal(err)
	}
	if badLog2.Passed ||
		!strings.Contains(badLog2.FailReason, "防溢流") ||
		!strings.Contains(badLog2.FailReason, "高于2.0mg/L") ||
		!strings.Contains(badLog2.FailReason, "高于1.0NTU") {
		t.Fatalf("unexpected fail reason: %+v", badLog2)
	}
	db.First(&got, tank.ID)
	if got.LastLockID != badLog2.ID || !got.LastLockAt.UTC().Equal(tHigh) {
		t.Fatalf("expected monotonic lock advancement, got=%+v", got)
	}

	// 已停用水池禁录入巡测与洗消
	db.Model(&HighTank{}).Where("id = ?", tank.ID).Update("status", StatusTankDisabled)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-DISABLED", LevelM: 2, ResidualClMgL: 0.5, TurbidityNtu: 0.3, Operator: "巡检员A", OperatorUserID: 21,
	}); err == nil {
		t.Fatal("disabled tank should reject chlorine log")
	}
	if err := CreateCleanOrder(db, []uint{1}, &TankCleanOrder{
		PlantID: 1, TankID: tank.ID, OrderNo: "CLN-DISABLED", Disinfectant: "次氯酸钠", CleanTeam: "一班", Creator: "甲", CreatorUserID: 21,
	}); err == nil {
		t.Fatal("disabled tank should reject clean order")
	}
}

func TestCleaningBlocksRestoreAndVerifyDoesNotAutoUnlock(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 1, "TK-CLN-01")

	// 先低余氯触发锁池
	tLock := time.Now().UTC().Add(-20 * time.Minute)
	lockLog := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-CLN-LOCK",
		LevelM: 2.0, ResidualClMgL: 0.01, TurbidityNtu: 0.3,
		SampledAt: &tLock, Operator: "巡检员甲", OperatorUserID: 31,
	}
	if err := CreateChlorineLog(db, []uint{1}, &lockLog); err != nil {
		t.Fatal(err)
	}

	// 发起洗消工单，水池转为清洗消毒中
	order := TankCleanOrder{
		PlantID: 1, TankID: tank.ID, OrderNo: "CLN-GATE-01",
		Disinfectant: "次氯酸钠溶液", CleanTeam: "运维一班",
		Creator: "CleanMaker", CreatorUserID: 32,
	}
	if err := CreateCleanOrder(db, []uint{1}, &order); err != nil {
		t.Fatal(err)
	}
	var gotTank HighTank
	db.First(&gotTank, tank.ID)
	if gotTank.Status != StatusTankCleaning {
		t.Fatalf("expected tank status 清洗消毒中, got %s", gotTank.Status)
	}

	// 录入锁池后合格复检，并发起复供申请
	tPass := time.Now().UTC().Add(-5 * time.Minute)
	passLog := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-CLN-PASS",
		LevelM: 2.1, ResidualClMgL: 0.55, TurbidityNtu: 0.25,
		SampledAt: &tPass, Operator: "复检员丙", OperatorUserID: 33,
	}
	if err := CreateChlorineLog(db, []uint{1}, &passLog); err != nil {
		t.Fatal(err)
	}
	req := TankRestoreReq{
		PlantID: 1, TankID: tank.ID, RestoreNo: "RST-CLN-01",
		RectifyNote: "已补氯并完成洗消", Applicant: "申请人丁", ApplicantUserID: 34,
	}
	if err := CreateRestoreReq(db, []uint{1}, &req); err != nil {
		t.Fatal(err)
	}

	// 存在未完成的洗消中工单时必须拦截复供审批
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "审批人戊", 35, time.Now().UTC()); err == nil {
		t.Fatal("pending cleaning order must block restore approval")
	}

	// 洗消异人验收：阻断 UserID=0、同 ID、同名大小写空格
	if err := VerifyCleanOrder(db, order.ID, []uint{1}, "验收人", 0, time.Now().UTC()); err == nil {
		t.Fatal("zero verifier userID should be rejected")
	}
	if err := VerifyCleanOrder(db, order.ID, []uint{1}, "其他姓名", 32, time.Now().UTC()); err == nil {
		t.Fatal("same creator userID should be rejected")
	}
	if err := VerifyCleanOrder(db, order.ID, []uint{1}, "  cleanmaker ", 39, time.Now().UTC()); err == nil {
		t.Fatal("same creator name case-insensitive should be rejected")
	}

	// 异人验收通过，但不得直接恢复水池为正常蓄水
	if err := VerifyCleanOrder(db, order.ID, []uint{1}, "验收员己", 36, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	db.First(&gotTank, tank.ID)
	if gotTank.Status == StatusTankNormal {
		t.Fatal("verifying clean order must not auto-unlock tank")
	}

	// 洗消验收前录入的旧合格巡测记录，洗消验收后不得直接用于复供解锁
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "审批人戊", 35, time.Now().UTC()); err == nil {
		t.Fatal("pre-clean passed log must not unlock tank after clean verification")
	}

	// 洗消验收完成后补录最新合格复检记录，异人双签审批复供成功并恢复正常蓄水
	tPostClean := time.Now().UTC().Add(2 * time.Second)
	postCleanLog := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-CLN-PASS-POST",
		LevelM: 2.15, ResidualClMgL: 0.58, TurbidityNtu: 0.22,
		SampledAt: &tPostClean, Operator: "复检员丙", OperatorUserID: 33,
	}
	if err := CreateChlorineLog(db, []uint{1}, &postCleanLog); err != nil {
		t.Fatal(err)
	}
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "审批人戊", 35, time.Now().UTC()); err != nil {
		t.Fatalf("restore approval should succeed after post-clean retest: %v", err)
	}
	db.First(&gotTank, tank.ID)
	if gotTank.Status != StatusTankNormal {
		t.Fatalf("expected tank restored to 正常蓄水, got %s", gotTank.Status)
	}
}

func TestPreLockLogAndSecondLockInvalidatesOldPassedLog(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 1, "TK-RELOCK-01")

	// 1. 未来采样时间 > now + 1m 拦截
	future := time.Now().UTC().Add(5 * time.Minute)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-FUTURE",
		LevelM: 2.0, ResidualClMgL: 0.5, TurbidityNtu: 0.3,
		SampledAt: &future, Operator: "巡检员A", OperatorUserID: 41,
	}); err == nil {
		t.Fatal("future sampledAt must be rejected")
	}

	// 2. 锁池前录入一条旧合格日志（含时间早于锁池）
	tPrior := time.Now().UTC().Add(-30 * time.Minute)
	priorOK := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-PRIOR-OK",
		LevelM: 2.0, ResidualClMgL: 0.5, TurbidityNtu: 0.3,
		SampledAt: &tPrior, Operator: "复检员B", OperatorUserID: 42,
	}
	if err := CreateChlorineLog(db, []uint{1}, &priorOK); err != nil {
		t.Fatal(err)
	}

	// 3. 即使一条先入库记录时间戳晚于首次锁池时间，但 ID < LastLockID，仍不得解锁
	tNewerTimeOldID := time.Now().UTC().Add(-15 * time.Minute)
	oldIDNewTime := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-OLDID-NEWTIME",
		LevelM: 2.0, ResidualClMgL: 0.5, TurbidityNtu: 0.3,
		SampledAt: &tNewerTimeOldID, Operator: "复检员B", OperatorUserID: 42,
	}
	if err := CreateChlorineLog(db, []uint{1}, &oldIDNewTime); err != nil {
		t.Fatal(err)
	}

	// 4. 第一次锁池
	tLock1 := time.Now().UTC().Add(-20 * time.Minute)
	lock1 := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-LOCK-1",
		LevelM: 0.4, ResidualClMgL: 0.5, TurbidityNtu: 0.3,
		SampledAt: &tLock1, Operator: "巡检员A", OperatorUserID: 41,
	}
	if err := CreateChlorineLog(db, []uint{1}, &lock1); err != nil {
		t.Fatal(err)
	}

	rst1 := TankRestoreReq{
		PlantID: 1, TankID: tank.ID, RestoreNo: "RST-RELOCK-1",
		RectifyNote: "首次整改", Applicant: "申请人C", ApplicantUserID: 43,
	}
	if err := CreateRestoreReq(db, []uint{1}, &rst1); err != nil {
		t.Fatal(err)
	}
	// 无锁池后新合格日志，必须拦截
	if err := ApproveRestoreReq(db, rst1.ID, []uint{1}, "审批人D", 44, time.Now().UTC()); err == nil {
		t.Fatal("pre-lock passed log must not approve restore")
	}

	// 5. 第一次锁池后录入合格复检日志
	tPass1 := time.Now().UTC().Add(-10 * time.Minute)
	pass1 := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-PASS-1",
		LevelM: 2.0, ResidualClMgL: 0.5, TurbidityNtu: 0.3,
		SampledAt: &tPass1, Operator: "复检员B", OperatorUserID: 42,
	}
	if err := CreateChlorineLog(db, []uint{1}, &pass1); err != nil {
		t.Fatal(err)
	}

	// 6. 尚未审批复供前发生第二次锁池（余氯超标），应推进 LastLockID/LastLockAt 并使 pass1 失效
	tLock2 := time.Now().UTC().Add(-5 * time.Minute)
	lock2 := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-LOCK-2",
		LevelM: 2.0, ResidualClMgL: 2.8, TurbidityNtu: 0.3,
		SampledAt: &tLock2, Operator: "巡检员A", OperatorUserID: 41,
	}
	if err := CreateChlorineLog(db, []uint{1}, &lock2); err != nil {
		t.Fatal(err)
	}
	if err := ApproveRestoreReq(db, rst1.ID, []uint{1}, "审批人D", 44, time.Now().UTC()); err == nil {
		t.Fatal("second lock must invalidate first post-lock passed log")
	}

	// 7. 二次锁池后重新录入合格复检，复供双签通过
	tPass2 := time.Now().UTC().Add(-1 * time.Minute)
	pass2 := ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-PASS-2",
		LevelM: 2.2, ResidualClMgL: 0.6, TurbidityNtu: 0.2,
		SampledAt: &tPass2, Operator: "复检员B", OperatorUserID: 42,
	}
	if err := CreateChlorineLog(db, []uint{1}, &pass2); err != nil {
		t.Fatal(err)
	}
	if err := ApproveRestoreReq(db, rst1.ID, []uint{1}, "审批人D", 44, time.Now().UTC()); err != nil {
		t.Fatalf("restore should succeed after fresh post-second-lock passed log: %v", err)
	}
}

func TestHTTPDTOAntiForgeryAndSampledAtForcedUTC(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	tank := seedTank(t, db, 1, "TK-HTTP-01")
	db.Create(&model.User{Base: model.Base{ID: 61}, Username: "op61", Name: "真实巡检员"})

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 61, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group(""), db)

	// 伪造 passed=true、failReason=""、operator、operatorUserId、未来 sampledAt，但实际液位低于下限
	payload, _ := json.Marshal(map[string]any{
		"plantId":        1,
		"tankId":         tank.ID,
		"logNo":          "CL-FORGE-01",
		"levelM":         0.3,
		"residualClMgL":  0.5,
		"turbidityNtu":   0.2,
		"passed":         true,
		"failReason":     "伪造通过",
		"sampledAt":      time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"operator":       "伪造操作人",
		"operatorUserId": 999,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/chlor-logs", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("http chlor-log failed: status=%d body=%s", w.Code, w.Body.String())
	}

	var saved ChlorineLog
	if err := db.Where("log_no = ?", "CL-FORGE-01").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Passed || !strings.Contains(saved.FailReason, "防干烧") ||
		saved.Operator != "真实巡检员" || saved.OperatorUserID != 61 ||
		saved.SampledAt == nil || saved.SampledAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("forged fields were not ignored/overwritten: %+v", saved)
	}
}

func TestDualSignGuardsAndConcurrentRaceSafety(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 1, "TK-RACE-01")

	tLock := time.Now().UTC().Add(-10 * time.Minute)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-RACE-LOCK",
		LevelM: 0.3, ResidualClMgL: 0.5, TurbidityNtu: 0.2,
		SampledAt: &tLock, Operator: "LockerA", OperatorUserID: 101,
	}); err != nil {
		t.Fatal(err)
	}

	order := TankCleanOrder{
		PlantID: 1, TankID: tank.ID, OrderNo: "CLN-RACE-01",
		Disinfectant: "二氧化氯", CleanTeam: "消杀组",
		Creator: "CreatorBob", CreatorUserID: 102,
	}
	if err := CreateCleanOrder(db, []uint{1}, &order); err != nil {
		t.Fatal(err)
	}

	// 8 协程并发洗消异人验收：仅成功 1 次
	var wgClean sync.WaitGroup
	var cleanOK atomic.Int32
	for i := 0; i < 8; i++ {
		wgClean.Add(1)
		go func(i int) {
			defer wgClean.Done()
			if err := VerifyCleanOrder(db, order.ID, []uint{1}, fmt.Sprintf("验收员-%d", i), uint(200+i), time.Now().UTC()); err == nil {
				cleanOK.Add(1)
			}
		}(i)
	}
	wgClean.Wait()
	if cleanOK.Load() != 1 {
		t.Fatalf("expected exactly 1 clean verify success under race, got %d", cleanOK.Load())
	}

	tPass := time.Now().UTC().Add(2 * time.Second)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-RACE-PASS",
		LevelM: 2.0, ResidualClMgL: 0.6, TurbidityNtu: 0.3,
		SampledAt: &tPass, Operator: "SamplerCarl", OperatorUserID: 103,
	}); err != nil {
		t.Fatal(err)
	}

	req := TankRestoreReq{
		PlantID: 1, TankID: tank.ID, RestoreNo: "RST-RACE-01",
		RectifyNote: "已完成洗消与复检", Applicant: "ApplicantDave", ApplicantUserID: 104,
	}
	if err := CreateRestoreReq(db, []uint{1}, &req); err != nil {
		t.Fatal(err)
	}

	// 异人双签阻断：ApproverUserID=0、同申请人 ID/姓名、同最新合格复检操作人 ID/姓名
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "ApproverZero", 0, time.Now().UTC()); err == nil {
		t.Fatal("zero approver userID should be rejected")
	}
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "OtherName", 104, time.Now().UTC()); err == nil {
		t.Fatal("same applicant userID should be rejected")
	}
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "  applicantdave ", 299, time.Now().UTC()); err == nil {
		t.Fatal("same applicant name should be rejected")
	}
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, "OtherName", 103, time.Now().UTC()); err == nil {
		t.Fatal("same latest passed log operator userID should be rejected")
	}
	if err := ApproveRestoreReq(db, req.ID, []uint{1}, " samplercarl ", 298, time.Now().UTC()); err == nil {
		t.Fatal("same latest passed log operator name should be rejected")
	}

	// 8 协程并发复供审批：仅成功 1 次
	var wgRestore sync.WaitGroup
	var restoreOK atomic.Int32
	for i := 0; i < 8; i++ {
		wgRestore.Add(1)
		go func(i int) {
			defer wgRestore.Done()
			if err := ApproveRestoreReq(db, req.ID, []uint{1}, fmt.Sprintf("双签主管-%d", i), uint(300+i), time.Now().UTC()); err == nil {
				restoreOK.Add(1)
			}
		}(i)
	}
	wgRestore.Wait()
	if restoreOK.Load() != 1 {
		t.Fatalf("expected exactly 1 restore approval success under race, got %d", restoreOK.Load())
	}

	var gotReq TankRestoreReq
	var gotTank HighTank
	db.First(&gotReq, req.ID)
	db.First(&gotTank, tank.ID)
	if gotReq.Status != StatusRestoreApproved || gotReq.ApprovedAt == nil || gotTank.Status != StatusTankNormal {
		t.Fatalf("unexpected final states req=%+v tank=%+v", gotReq, gotTank)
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
	counts1 := make([]int64, 4)
	models := []any{&HighTank{}, &ChlorineLog{}, &TankCleanOrder{}, &TankRestoreReq{}}
	for i, m := range models {
		db.Model(m).Count(&counts1[i])
		if counts1[i] == 0 {
			t.Fatalf("expected demo rows for %T", m)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range models {
		var c int64
		db.Model(m).Count(&c)
		if c != counts1[i] {
			t.Fatalf("non-idempotent %T: first=%d second=%d", m, counts1[i], c)
		}
	}

	// 验证演示数据的待双签复供单可直接由异人双签审批通过
	var pending TankRestoreReq
	if err := db.Where("status = ?", StatusRestorePending).First(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if err := ApproveRestoreReq(db, pending.ID, []uint{pending.PlantID}, "农村水务总工", 999, time.Now().UTC()); err != nil {
		t.Fatalf("demo pending restore should be approvable: %v", err)
	}

	// 删厂替换后再次执行 PolishDemoData 不因循环下标漂移撞 1062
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
	db.Model(&HighTank{}).Where("tank_code = ?", "RT-TK-P03A").Count(&cntP3)
	if cntP3 != 1 {
		t.Fatalf("expected RT-TK-P03A seeded, got %d", cntP3)
	}
}

func TestPutReadbackIgnoresQueryPlantIdAndDuplicate409(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&model.User{Base: model.Base{ID: 71}, Username: "op71", Name: "发起员甲"})
	db.Create(&model.User{Base: model.Base{ID: 72}, Username: "op72", Name: "验收审批员乙"})
	db.Create(&model.User{Base: model.Base{ID: 73}, Username: "op73", Name: "巡测复检员丙"})

	tank := seedTank(t, db, 1, "TK-QUERY-01")
	tLock := time.Now().UTC().Add(-10 * time.Minute)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-Q-LOCK",
		LevelM: 0.3, ResidualClMgL: 0.5, TurbidityNtu: 0.2,
		SampledAt: &tLock, Operator: "巡测复检员丙", OperatorUserID: 73,
	}); err != nil {
		t.Fatal(err)
	}
	clean := TankCleanOrder{
		PlantID: 1, TankID: tank.ID, OrderNo: "CLN-Q-01",
		Disinfectant: "次氯酸钠", CleanTeam: "运维班",
		Creator: "发起员甲", CreatorUserID: 71,
	}
	if err := CreateCleanOrder(db, []uint{1}, &clean); err != nil {
		t.Fatal(err)
	}
	rst := TankRestoreReq{
		PlantID: 1, TankID: tank.ID, RestoreNo: "RST-Q-01",
		RectifyNote: "洗消后复检", Applicant: "发起员甲", ApplicantUserID: 71,
	}
	if err := CreateRestoreReq(db, []uint{1}, &rst); err != nil {
		t.Fatal(err)
	}

	currentScope := &mw.Scope{UserID: 72, Role: "operator", PlantIDs: []uint{1}}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if currentScope != nil {
			c.Set("sw.scope", currentScope)
		}
		c.Next()
	})
	Register(r.Group(""), db)

	// 1. PUT 携带非法 ?plantId=abc 时写后回读不得误返 400/403/404
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/cleanings/%d/verify?plantId=abc", clean.ID), strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT verify with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 洗消验收后补录合规复检
	tPass := time.Now().UTC().Add(2 * time.Second)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-Q-PASS",
		LevelM: 2.0, ResidualClMgL: 0.6, TurbidityNtu: 0.2,
		SampledAt: &tPass, Operator: "巡测复检员丙", OperatorUserID: 73,
	}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/restores/%d/approve?plantId=abc", rst.ID), strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 重复编号返回 HTTP 409，并校验 isDuplicateErr 识别全量 MySQL/SQLite/GORM 冲突模式
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tanks", strings.NewReader(`{"plantId":1,"tankCode":"TK-QUERY-01","tankName":"重复池","villageName":"村","capacityM3":100,"minLevelM":0.5,"maxLevelM":3}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate tankCode expected 409, got %d body=%s", w.Code, w.Body.String())
	}
	for _, sampleErr := range []error{
		gorm.ErrDuplicatedKey,
		fmt.Errorf("Error 1062 (23000): Duplicate entry 'X' for key 'idx'"),
		fmt.Errorf("pq: duplicate key value violates unique constraint"),
		fmt.Errorf("UNIQUE constraint failed: t80_rt_tanks.tank_code"),
	} {
		if !isDuplicateErr(sampleErr) {
			t.Fatalf("isDuplicateErr should match: %v", sampleErr)
		}
	}

	// 3. 空范围写入即使路径参数非法或 JSON 损坏，也必须优先返回 403
	currentScope = &mw.Scope{UserID: 72, Role: "operator", PlantIDs: []uint{}}
	for _, tc := range []struct {
		method string
		url    string
		body   string
	}{
		{http.MethodPost, "/tanks", `{bad`},
		{http.MethodPost, "/chlor-logs", `{bad`},
		{http.MethodPost, "/cleanings", `{bad`},
		{http.MethodPut, "/cleanings/abc/verify", `{bad`},
		{http.MethodPost, "/restores", `{bad`},
		{http.MethodPut, "/restores/abc/approve", `{bad`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s expected 403 first, got %d body=%s", tc.method, tc.url, w.Code, w.Body.String())
		}
	}
}

func TestLatestFailedLogBlocksRestoreAndZeroUIDFailClosed(t *testing.T) {
	db := testDB(t)
	tank := seedTank(t, db, 1, "TK-LATEST-FAIL")

	// 锁池 -> 发起洗消 -> 验收 -> 合格复检 -> 再次超标（最新一条不合格）
	tLock := time.Now().UTC().Add(-20 * time.Minute)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-LF-1",
		LevelM: 0.4, ResidualClMgL: 0.5, TurbidityNtu: 0.2,
		SampledAt: &tLock, Operator: "巡测甲", OperatorUserID: 81,
	}); err != nil {
		t.Fatal(err)
	}
	clean := TankCleanOrder{
		PlantID: 1, TankID: tank.ID, OrderNo: "CLN-LF-1",
		Disinfectant: "次氯酸钠", CleanTeam: "一班",
		Creator: "创建甲", CreatorUserID: 82,
	}
	if err := CreateCleanOrder(db, []uint{1}, &clean); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCleanOrder(db, clean.ID, []uint{1}, "验收乙", 83, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	tPass := time.Now().UTC().Add(2 * time.Second)
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-LF-PASS",
		LevelM: 2.0, ResidualClMgL: 0.6, TurbidityNtu: 0.2,
		SampledAt: &tPass, Operator: "复检丙", OperatorUserID: 84,
	}); err != nil {
		t.Fatal(err)
	}
	// 直接写入一条最新的不合格记录（模拟合格后再次超标）
	tFail := time.Now().UTC().Add(3 * time.Second)
	if err := db.Create(&ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-LF-FAIL-LATEST",
		LevelM: 2.0, ResidualClMgL: 0.01, TurbidityNtu: 1.8,
		Passed: false, FailReason: "游离余氯低于0.05mg/L；出水浊度高于1.0NTU",
		SampledAt: &tFail, Operator: "巡测甲", OperatorUserID: 81,
	}).Error; err != nil {
		t.Fatal(err)
	}
	rst := TankRestoreReq{
		PlantID: 1, TankID: tank.ID, RestoreNo: "RST-LF-1",
		RectifyNote: "尝试凭旧合格单复供", Applicant: "申请丁", ApplicantUserID: 85,
	}
	if err := CreateRestoreReq(db, []uint{1}, &rst); err != nil {
		t.Fatal(err)
	}
	if err := ApproveRestoreReq(db, rst.ID, []uint{1}, "审批戊", 86, time.Now().UTC()); err == nil {
		t.Fatal("latest failed chlorine log must block restore even when earlier passed log exists")
	}

	// Engine 建单拒绝 uid == 0，sameActor 遇 0 fail-closed
	if !sameActor(0, 86, "甲", "乙") || !sameActor(86, 0, "甲", "乙") {
		t.Fatal("sameActor must fail-closed when either userID is 0")
	}
	if err := CreateChlorineLog(db, []uint{1}, &ChlorineLog{
		PlantID: 1, TankID: tank.ID, LogNo: "CL-Z0", LevelM: 2, ResidualClMgL: 0.5, TurbidityNtu: 0.2,
		Operator: "操作人", OperatorUserID: 0,
	}); err == nil {
		t.Fatal("CreateChlorineLog with OperatorUserID=0 must fail")
	}
	if err := CreateCleanOrder(db, []uint{1}, &TankCleanOrder{
		PlantID: 1, TankID: tank.ID, OrderNo: "CLN-Z0", Disinfectant: "氯", CleanTeam: "班",
		Creator: "创建人", CreatorUserID: 0,
	}); err == nil {
		t.Fatal("CreateCleanOrder with CreatorUserID=0 must fail")
	}
	if err := CreateRestoreReq(db, []uint{1}, &TankRestoreReq{
		PlantID: 1, TankID: tank.ID, RestoreNo: "RST-Z0", RectifyNote: "说明",
		Applicant: "申请人", ApplicantUserID: 0,
	}); err == nil {
		t.Fatal("CreateRestoreReq with ApplicantUserID=0 must fail")
	}
}
