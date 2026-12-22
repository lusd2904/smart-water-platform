package rainoutfall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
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
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedOutfall(t *testing.T, db *gorm.DB, plantID uint, no, oType string, maxCod, maxNh3n float64) RiverOutfall {
	t.Helper()
	row := RiverOutfall{
		PlantID:       plantID,
		OutfallNo:     no,
		RiverName:     "清溪河-" + no,
		OutfallType:   oType,
		MaxCodMgL:     maxCod,
		MaxNh3nMgL:    maxNh3n,
		Creator:       "建档员甲",
		CreatorUserID: 101,
	}
	if err := CreateOutfall(db, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestRounding001AndNumericValidation(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 限值 0.001 经 Round2 舍入为 0，必须拒绝
	if err := CreateOutfall(db, &RiverOutfall{
		PlantID: 1, OutfallNo: "OF-RND-COD", RiverName: "清溪河", OutfallType: OutfallTypeRain,
		MaxCodMgL: 0.001, MaxNh3nMgL: 2, Creator: "甲", CreatorUserID: 101,
	}); err == nil {
		t.Fatal("MaxCodMgL=0.001 rounding to 0 must be rejected")
	}
	if err := CreateOutfall(db, &RiverOutfall{
		PlantID: 1, OutfallNo: "OF-RND-NH3", RiverName: "清溪河", OutfallType: OutfallTypeRain,
		MaxCodMgL: 40, MaxNh3nMgL: 0.001, Creator: "甲", CreatorUserID: 101,
	}); err == nil {
		t.Fatal("MaxNh3nMgL=0.001 rounding to 0 must be rejected")
	}
	if err := CreateOutfall(db, &RiverOutfall{
		PlantID: 1, OutfallNo: "OF-NAN", RiverName: "清溪河", OutfallType: OutfallTypeRain,
		MaxCodMgL: math.NaN(), MaxNh3nMgL: 2, Creator: "甲", CreatorUserID: 101,
	}); err == nil {
		t.Fatal("NaN MaxCodMgL must be rejected")
	}
	if err := CreateOutfall(db, &RiverOutfall{
		PlantID: 1, OutfallNo: "OF-INF", RiverName: "清溪河", OutfallType: OutfallTypeRain,
		MaxCodMgL: 40, MaxNh3nMgL: math.Inf(1), Creator: "甲", CreatorUserID: 101,
	}); err == nil {
		t.Fatal("Inf MaxNh3nMgL must be rejected")
	}

	of := seedOutfall(t, db, 1, "OF-RND-OK", OutfallTypeRain, 40.006, 2.004)
	if of.MaxCodMgL != 40.01 || of.MaxNh3nMgL != 2.0 {
		t.Fatalf("expected rounded limits 40.01/2.0, got %.4f/%.4f", of.MaxCodMgL, of.MaxNh3nMgL)
	}

	// 实测值负数（含 -0.001）必须拒绝
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-NEG-COD", Weather: WeatherDry, IsFlowing: false,
		CodMgL: -0.001, Nh3nMgL: 0.5, PatrolledAt: &now, Inspector: "巡测员", InspectorUserID: 102,
	}, now); err == nil {
		t.Fatal("negative CodMgL=-0.001 must be rejected")
	}
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-NEG-NH3", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 10, Nh3nMgL: -0.001, PatrolledAt: &now, Inspector: "巡测员", InspectorUserID: 102,
	}, now); err == nil {
		t.Fatal("negative Nh3nMgL=-0.001 must be rejected")
	}

	// 0.001 实测浓度舍入为 0，合法落库
	pZero := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-001", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 0.001, Nh3nMgL: 0.001, PatrolledAt: &now, Inspector: "巡测员", InspectorUserID: 102,
	}
	if err := CreatePatrol(db, &pZero, now); err != nil {
		t.Fatal(err)
	}
	if pZero.CodMgL != 0 || pZero.Nh3nMgL != 0 || pZero.Abnormal {
		t.Fatalf("expected 0.001 rounded to 0 and normal, got %+v", pZero)
	}

	// 触发红牌后测试封堵工单费用 -0.001 拒绝、0.001 舍入为 0 允许
	pRed := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-RED-COST", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 10, Nh3nMgL: 0.5, PatrolledAt: &now, Inspector: "巡测员", InspectorUserID: 102,
	}
	if err := CreatePatrol(db, &pRed, now); err != nil {
		t.Fatal(err)
	}
	if err := CreateBlock(db, &OutfallBlockOrder{
		PlantID: 1, OutfallID: of.ID, BlockNo: "BK-NEG", SourceUnit: "某工厂",
		BlockMethod: BlockMethodWall, CostYuan: -0.001, Creator: "派发员", CreatorUserID: 103,
	}); err == nil {
		t.Fatal("negative CostYuan=-0.001 must be rejected")
	}
	bk := OutfallBlockOrder{
		PlantID: 1, OutfallID: of.ID, BlockNo: "BK-001", SourceUnit: "某工厂",
		BlockMethod: BlockMethodWall, CostYuan: 0.001, Creator: "派发员", CreatorUserID: 103,
	}
	if err := CreateBlock(db, &bk); err != nil {
		t.Fatal(err)
	}
	if bk.CostYuan != 0 {
		t.Fatalf("expected CostYuan 0.001 rounded to 0, got %v", bk.CostYuan)
	}
}

func TestPatrolAutoRedCardAndMonotonicBaseline(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)

	ofRain := seedOutfall(t, db, 1, "OF-RAIN-1", OutfallTypeRain, 40, 2)
	ofCSO := seedOutfall(t, db, 1, "OF-CSO-1", OutfallTypeCSO, 50, 5)

	// 1. 雨水排口雨天有流水且不超限 -> 正常
	pRainFlow := OutfallPatrol{
		PlantID: 1, OutfallID: ofRain.ID, PatrolNo: "PT-RAIN-OK", Weather: WeatherRain, IsFlowing: true,
		CodMgL: 40, Nh3nMgL: 2, PatrolledAt: &t0, Inspector: "巡测甲", InspectorUserID: 201,
	}
	if err := CreatePatrol(db, &pRainFlow, t0); err != nil {
		t.Fatal(err)
	}
	if pRainFlow.Abnormal {
		t.Fatal("rainy flowing rainwater outfall within limits must be normal")
	}

	// 2. 合流溢流口晴天流水且不超限 -> 正常
	pCSODry := OutfallPatrol{
		PlantID: 1, OutfallID: ofCSO.ID, PatrolNo: "PT-CSO-OK", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 50, Nh3nMgL: 5, PatrolledAt: &t0, Inspector: "巡测甲", InspectorUserID: 201,
	}
	if err := CreatePatrol(db, &pCSODry, t0); err != nil {
		t.Fatal(err)
	}
	if pCSODry.Abnormal {
		t.Fatal("dry flowing CSO within limits must be normal")
	}

	// 3. 未来时间 > now + 1m 拒绝
	future := t0.Add(2 * time.Minute)
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: ofRain.ID, PatrolNo: "PT-FUTURE", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 10, Nh3nMgL: 0.5, PatrolledAt: &future, Inspector: "巡测甲", InspectorUserID: 201,
	}, t0); err == nil {
		t.Fatal("patrolled_at > now + 1m must be rejected")
	}

	// 4. 雨水排口晴天流水（即使 COD/氨氮不超限）-> 自动判定异常落库 + 排口置晴天异常红牌
	t1 := t0.Add(2 * time.Minute)
	pDryFlow := OutfallPatrol{
		PlantID: 1, OutfallID: ofRain.ID, PatrolNo: "PT-DRY-FLOW", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 15, Nh3nMgL: 0.8, PatrolledAt: &t1, Inspector: "红牌员甲", InspectorUserID: 202,
	}
	if err := CreatePatrol(db, &pDryFlow, t1); err != nil {
		t.Fatal(err)
	}
	if !pDryFlow.Abnormal {
		t.Fatal("dry flowing rainwater outfall must be abnormal")
	}
	var cur RiverOutfall
	if err := db.First(&cur, ofRain.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cur.Status != StatusOutfallRed || cur.LastLockID != pDryFlow.ID || cur.LastLockAt == nil || !cur.LastLockAt.Equal(t1) || cur.LastLockerUserID != 202 || cur.LastLocker != "红牌员甲" {
		t.Fatalf("unexpected red-card state after dry flow: %+v", cur)
	}

	// 5. 补录更早时间的 COD 超限异常巡测 -> last_lock_id 推进但 last_lock_at 单调不倒退
	tBack := t0.Add(time.Minute)
	pCodBack := OutfallPatrol{
		PlantID: 1, OutfallID: ofRain.ID, PatrolNo: "PT-COD-BACK", Weather: WeatherRain, IsFlowing: false,
		CodMgL: 85.5, Nh3nMgL: 1.0, PatrolledAt: &tBack, Inspector: "红牌员乙", InspectorUserID: 203,
	}
	if err := CreatePatrol(db, &pCodBack, t1.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !pCodBack.Abnormal {
		t.Fatal("COD > MaxCodMgL must be abnormal")
	}
	if err := db.First(&cur, ofRain.ID).Error; err != nil {
		t.Fatal(err)
	}
	if cur.LastLockID != pCodBack.ID || cur.LastLockAt == nil || !cur.LastLockAt.Equal(t1) || cur.LastLockerUserID != 203 {
		t.Fatalf("expected monotonic LastLockAt=%v with LastLockID=%d, got %+v", t1, pCodBack.ID, cur)
	}

	// 6. 合流溢流口氨氮超限 -> 自动红牌
	pNh3Over := OutfallPatrol{
		PlantID: 1, OutfallID: ofCSO.ID, PatrolNo: "PT-NH3-OVER", Weather: WeatherRain, IsFlowing: false,
		CodMgL: 30, Nh3nMgL: 5.01, PatrolledAt: &t1, Inspector: "红牌员丙", InspectorUserID: 204,
	}
	if err := CreatePatrol(db, &pNh3Over, t1); err != nil {
		t.Fatal(err)
	}
	if !pNh3Over.Abnormal {
		t.Fatal("NH3-N > MaxNh3nMgL must be abnormal")
	}
	var curCSO RiverOutfall
	if err := db.First(&curCSO, ofCSO.ID).Error; err != nil {
		t.Fatal(err)
	}
	if curCSO.Status != StatusOutfallRed || curCSO.LastLockID != pNh3Over.ID {
		t.Fatalf("expected CSO red-card on NH3-N exceed, got %+v", curCSO)
	}
}

func TestClearGatesBlocksRetestTriPartyAndConcurrency(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Second)

	of := seedOutfall(t, db, 1, "OF-GATE-1", OutfallTypeRain, 40, 2)

	// 正常受控排口禁止派发封堵工单及提交销号申请
	if err := CreateBlock(db, &OutfallBlockOrder{
		PlantID: 1, OutfallID: of.ID, BlockNo: "BK-NORM-ERR", SourceUnit: "单位", BlockMethod: BlockMethodWall, CostYuan: 100, Creator: "派发甲", CreatorUserID: 301,
	}); err == nil {
		t.Fatal("normal outfall must not allow block order")
	}
	if err := CreateClear(db, &OutfallClearReq{
		PlantID: 1, OutfallID: of.ID, ReqNo: "CLR-NORM-ERR", Creator: "申请甲", CreatorUserID: 302,
	}); err == nil {
		t.Fatal("normal outfall must not allow clear req")
	}

	// 1. 触发红牌（t1，红牌巡测人 LockerA / 401）
	t1 := t0.Add(2 * time.Minute)
	pLock := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-LOCK-1", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 95, Nh3nMgL: 4.5, PatrolledAt: &t1, Inspector: "LockerA", InspectorUserID: 401,
	}
	if err := CreatePatrol(db, &pLock, t1); err != nil {
		t.Fatal(err)
	}

	// 2. 提交待审批销号单（申请人 ApplicantB / 402），并验证重复待审批销号单拦截
	clr := OutfallClearReq{
		PlantID: 1, OutfallID: of.ID, ReqNo: "CLR-001", Creator: "ApplicantB", CreatorUserID: 402,
	}
	if err := CreateClear(db, &clr); err != nil {
		t.Fatal(err)
	}
	if err := CreateClear(db, &OutfallClearReq{
		PlantID: 1, OutfallID: of.ID, ReqNo: "CLR-001-DUP", Creator: "ApplicantB2", CreatorUserID: 499,
	}); err == nil {
		t.Fatal("duplicate pending clear req for same outfall must be rejected")
	}

	// 3. 尚无封堵工单 -> 核准拦截
	if _, err := ApproveClear(db, clr.ID, []uint{1}, "ApproverD", 404, t1.Add(5*time.Minute)); err == nil {
		t.Fatal("approve clear without verified block order must fail")
	}

	// 4. 派发封堵工单 -> 排口推进为封堵整治中且保留红牌基线；未验收闭环拦截销号
	bk := OutfallBlockOrder{
		PlantID: 1, OutfallID: of.ID, BlockNo: "BK-001", SourceUnit: "餐饮街区",
		BlockMethod: BlockMethodRewire, CostYuan: 12000, Creator: "BlockCreator", CreatorUserID: 410,
	}
	if err := CreateBlock(db, &bk); err != nil {
		t.Fatal(err)
	}
	var gotOf RiverOutfall
	if err := db.First(&gotOf, of.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotOf.Status != StatusOutfallBlocking || gotOf.LastLockID != pLock.ID || gotOf.LastLocker != "LockerA" {
		t.Fatalf("expected blocking status keeping lock baseline, got %+v", gotOf)
	}

	// 封堵验收异人双签：同 ID / 同名大小写 / uid==0 均拒绝
	t2 := t1.Add(3 * time.Minute)
	if _, err := VerifyBlock(db, bk.ID, []uint{1}, "BlockVerifier", 0, t2); err == nil {
		t.Fatal("VerifyBlock uid==0 must fail")
	}
	if _, err := VerifyBlock(db, bk.ID, []uint{1}, "Other", 410, t2); err == nil {
		t.Fatal("VerifyBlock same uid must fail")
	}
	if _, err := VerifyBlock(db, bk.ID, []uint{1}, "  blockcreator ", 411, t2); err == nil {
		t.Fatal("VerifyBlock same name case-insensitive must fail")
	}

	// 未验收封堵工单时即使已有晴天达标复测，也必须拦截销号
	t3 := t1.Add(4 * time.Minute)
	pRetest1 := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-RETEST-1", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 18, Nh3nMgL: 0.7, PatrolledAt: &t3, Inspector: "RetesterC", InspectorUserID: 403,
	}
	if err := CreatePatrol(db, &pRetest1, t3); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveClear(db, clr.ID, []uint{1}, "ApproverD", 404, t3.Add(time.Minute)); err == nil {
		t.Fatal("in-progress block order must block clear approval")
	}

	// 验收闭环该封堵工单
	verifiedBk, err := VerifyBlock(db, bk.ID, []uint{1}, "BlockVerifier", 411, t2)
	if err != nil {
		t.Fatal(err)
	}
	if verifiedBk.Status != StatusBlockVerified || verifiedBk.VerifierUserID != 411 || verifiedBk.VerifiedAt == nil {
		t.Fatalf("unexpected verified block: %+v", verifiedBk)
	}

	// 5. 复测合格后若最新一条是雨天巡测 -> 必须拦截销号
	t4 := t1.Add(5 * time.Minute)
	pRainLatest := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-RAIN-LATEST", Weather: WeatherRain, IsFlowing: true,
		CodMgL: 20, Nh3nMgL: 0.9, PatrolledAt: &t4, Inspector: "RetesterC", InspectorUserID: 403,
	}
	if err := CreatePatrol(db, &pRainLatest, t4); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveClear(db, clr.ID, []uint{1}, "ApproverD", 404, t4.Add(time.Minute)); err == nil {
		t.Fatal("latest patrol in rainy weather must block clear approval")
	}

	// 6. 再次晴天偷排异常 -> 推进红牌基线，导致旧封堵验收单和旧复测全部失效！
	t5 := t1.Add(6 * time.Minute)
	pRelock := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-RELOCK", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 80, Nh3nMgL: 3.2, PatrolledAt: &t5, Inspector: "LockerA", InspectorUserID: 401,
	}
	if err := CreatePatrol(db, &pRelock, t5); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveClear(db, clr.ID, []uint{1}, "ApproverD", 404, t5.Add(time.Minute)); err == nil {
		t.Fatal("re-abnormal patrol after retest must block clear approval")
	}

	// 仅补一条晴天达标复测但无新红牌后已验收封堵工单 -> 仍拦截（旧封堵验收 t2 < t5）
	t6 := t1.Add(7 * time.Minute)
	pRetest2 := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-RETEST-2", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 16, Nh3nMgL: 0.6, PatrolledAt: &t6, Inspector: "RetesterC", InspectorUserID: 403,
	}
	if err := CreatePatrol(db, &pRetest2, t6); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveClear(db, clr.ID, []uint{1}, "ApproverD", 404, t6.Add(time.Minute)); err == nil {
		t.Fatal("block verified before latest red-card lock must not satisfy gate")
	}

	// 补派新封堵工单并验收闭环（t7 > t5）
	bk2 := OutfallBlockOrder{
		PlantID: 1, OutfallID: of.ID, BlockNo: "BK-002", SourceUnit: "汽修园支管",
		BlockMethod: BlockMethodAirbag, CostYuan: 5500, Creator: "BlockCreator", CreatorUserID: 410,
	}
	if err := CreateBlock(db, &bk2); err != nil {
		t.Fatal(err)
	}
	t7 := t1.Add(8 * time.Minute)
	if _, err := VerifyBlock(db, bk2.ID, []uint{1}, "BlockVerifier", 411, t7); err != nil {
		t.Fatal(err)
	}

	// 7. 严格三方异人双签校验（uid==0、同申请人、同红牌人、同最新达标复测人，含 trim+忽略大小写）
	tApprove := t1.Add(9 * time.Minute)
	for _, tc := range []struct {
		name string
		uid  uint
		desc string
	}{
		{"ApproverD", 0, "uid==0"},
		{"Other", 402, "same uid as applicant"},
		{"  applicantb ", 404, "same name as applicant"},
		{"Other", 401, "same uid as last locker"},
		{" LOCKERA ", 404, "same name as last locker"},
		{"Other", 403, "same uid as latest retester"},
		{" retesterc ", 404, "same name as latest retester"},
	} {
		if _, err := ApproveClear(db, clr.ID, []uint{1}, tc.name, tc.uid, tApprove); err == nil {
			t.Fatalf("tri-party dual-sign must reject %s", tc.desc)
		}
	}

	// 8. 并发核准销号仅成功一次
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ApproveClear(db, clr.ID, []uint{1}, "ApproverD", 404, tApprove); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent approve clear success, got %d", okCount)
	}

	if err := db.First(&gotOf, of.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotOf.Status != StatusOutfallNormal {
		t.Fatalf("expected outfall restored to normal, got %+v", gotOf)
	}
	var gotClr OutfallClearReq
	if err := db.First(&gotClr, clr.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotClr.Status != StatusClearApproved || gotClr.RetestPatrolID != pRetest2.ID || gotClr.ApproverUserID != 404 || gotClr.ApprovedAt == nil {
		t.Fatalf("unexpected approved clear req: %+v", gotClr)
	}
}

func TestRejectClearAndResubmit(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	of := seedOutfall(t, db, 1, "OF-REJ-1", OutfallTypeRain, 40, 2)
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-REJ-LOCK", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 10, Nh3nMgL: 0.5, PatrolledAt: &now, Inspector: "巡测员", InspectorUserID: 501,
	}, now); err != nil {
		t.Fatal(err)
	}
	clr := OutfallClearReq{
		PlantID: 1, OutfallID: of.ID, ReqNo: "CLR-REJ-1", Creator: "ApplicantX", CreatorUserID: 502,
	}
	if err := CreateClear(db, &clr); err != nil {
		t.Fatal(err)
	}

	// 同人驳回拒绝（ID 及 trim+大小写）
	if _, err := RejectClear(db, clr.ID, []uint{1}, "Other", 502, now); err == nil {
		t.Fatal("same uid reject must fail")
	}
	if _, err := RejectClear(db, clr.ID, []uint{1}, "  applicantx ", 503, now); err == nil {
		t.Fatal("same name reject must fail")
	}
	if _, err := RejectClear(db, clr.ID, []uint{1}, "ReviewerY", 0, now); err == nil {
		t.Fatal("uid==0 reject must fail")
	}

	// 异人驳回成功
	rej, err := RejectClear(db, clr.ID, []uint{1}, "ReviewerY", 503, now)
	if err != nil {
		t.Fatal(err)
	}
	if rej.Status != StatusClearRejected || rej.ApproverUserID != 503 || rej.ApprovedAt == nil {
		t.Fatalf("unexpected rejected clear: %+v", rej)
	}

	// 驳回后允许重新提交新的待审批销号单
	clr2 := OutfallClearReq{
		PlantID: 1, OutfallID: of.ID, ReqNo: "CLR-REJ-2", Creator: "ApplicantX", CreatorUserID: 502,
	}
	if err := CreateClear(db, &clr2); err != nil {
		t.Fatalf("expected resubmit after reject to succeed, got %v", err)
	}
}

func TestHTTPScopeEmptyWrite403BadQueryReadbackEmptySliceAnd409(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "排水一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "排水二厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, u := range []model.User{
		{Base: model.Base{ID: 601}, Username: "u_lock", Name: "巡测红牌员"},
		{Base: model.Base{ID: 602}, Username: "u_app", Name: "整治申请人"},
		{Base: model.Base{ID: 603}, Username: "u_retest", Name: "快检复测员"},
		{Base: model.Base{ID: 604}, Username: "u_approve", Name: "双签审批长"},
		{Base: model.Base{ID: 605}, Username: "u_verify", Name: "封堵验收员"},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}

	var activeScope *mw.Scope
	r := gin.New()
	g := r.Group("/api/biz/t85-rain-outfall", func(ctx *gin.Context) {
		if activeScope != nil {
			ctx.Set("sw.scope", activeScope)
		}
		ctx.Next()
	})
	Register(g, db)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		var buf *bytes.Buffer
		if body != "" {
			buf = bytes.NewBufferString(body)
		} else {
			buf = bytes.NewBuffer(nil)
		}
		req := httptest.NewRequest(method, path, buf)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		r.ServeHTTP(rec, req)
		return rec
	}

	// 1. 列表空切片 []（严禁返回 null）
	activeScope = &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{1}}
	for _, ep := range []string{"/outfalls", "/patrols", "/blocks", "/clears"} {
		rec := doReq(http.MethodGet, "/api/biz/t85-rain-outfall"+ep, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d: %s", ep, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"list":[]`) {
			t.Fatalf("GET %s must return empty array [], got %s", ep, rec.Body.String())
		}
	}

	// 2. 空 PlantIDs（nil & []uint{}）写操作（POST 与 PUT）一律优先返回 403（即使 actor 无效或 ID 无效）
	for _, emptyIDs := range [][]uint{nil, {}} {
		activeScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: emptyIDs}
		if rec := doReq(http.MethodPost, "/api/biz/t85-rain-outfall/outfalls", `{"plantId":1,"outfallNo":"E1","riverName":"河","outfallType":"雨水排口","maxCodMgL":40,"maxNh3nMgL":2}`); rec.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs POST /outfalls expected 403, got %d", rec.Code)
		}
		if rec := doReq(http.MethodPut, "/api/biz/t85-rain-outfall/blocks/1/verify", `{}`); rec.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs PUT /blocks/1/verify expected 403, got %d", rec.Code)
		}
		if rec := doReq(http.MethodPut, "/api/biz/t85-rain-outfall/clears/1/approve", `{}`); rec.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs PUT /clears/1/approve expected 403, got %d", rec.Code)
		}
		if rec := doReq(http.MethodPut, "/api/biz/t85-rain-outfall/clears/1/reject", `{}`); rec.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs PUT /clears/1/reject expected 403, got %d", rec.Code)
		}
	}

	// 3. 完整 HTTP 流程 + 唯一键 409 + ?plantId=abc 写后回读不报错
	activeScope = &mw.Scope{UserID: 601, Role: "operator", PlantIDs: []uint{1}}
	ofBody := `{"id":999,"plantId":1,"outfallNo":"HTTP-OF-1","riverName":"清溪河","outfallType":"雨水排口","maxCodMgL":40,"maxNh3nMgL":2,"status":"晴天异常红牌","lastLockId":88}`
	rec := doReq(http.MethodPost, "/api/biz/t85-rain-outfall/outfalls", ofBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /outfalls expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ofResp struct {
		Data RiverOutfall `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ofResp); err != nil {
		t.Fatal(err)
	}
	if ofResp.Data.ID == 999 || ofResp.Data.Status != StatusOutfallNormal || ofResp.Data.LastLockID != 0 {
		t.Fatalf("outfall DTO forgery not blocked: %+v", ofResp.Data)
	}
	// 唯一键冲突返回 409
	if rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/outfalls", ofBody); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate outfallNo expected 409, got %d: %s", rec.Code, rec.Body.String())
	}

	// 录入晴天异常巡测（t1 = now - 5m）
	t1 := time.Now().UTC().Add(-5 * time.Minute).Truncate(time.Second)
	pt1Body := fmt.Sprintf(`{"plantId":1,"outfallId":%d,"patrolNo":"HTTP-PT-1","weather":"晴天","isFlowing":true,"codMgL":90,"nh3nMgL":3.5,"patrolledAt":"%s","abnormal":false}`, ofResp.Data.ID, t1.Format(time.RFC3339))
	rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/patrols", pt1Body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /patrols expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/patrols", pt1Body); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate patrolNo expected 409, got %d", rec.Code)
	}

	// 派发封堵工单 -> 使用 ?plantId=abc 执行 PUT /blocks/:id/verify 写后回读必须返回 200！
	activeScope = &mw.Scope{UserID: 602, Role: "operator", PlantIDs: []uint{1}}
	bkBody := fmt.Sprintf(`{"plantId":1,"outfallId":%d,"blockNo":"HTTP-BK-1","sourceUnit":"城东汽修厂","blockMethod":"错接改管","costYuan":8800}`, ofResp.Data.ID)
	rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/blocks", bkBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /blocks expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var bkResp struct {
		Data OutfallBlockOrder `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bkResp); err != nil {
		t.Fatal(err)
	}
	if rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/blocks", bkBody); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate blockNo expected 409, got %d", rec.Code)
	}

	activeScope = &mw.Scope{UserID: 605, Role: "operator", PlantIDs: []uint{1}}
	rec = doReq(http.MethodPut, fmt.Sprintf("/api/biz/t85-rain-outfall/blocks/%d/verify?plantId=abc", bkResp.Data.ID), `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /blocks/:id/verify?plantId=abc expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var bkVerified struct {
		Data OutfallBlockOrder `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bkVerified); err != nil {
		t.Fatal(err)
	}
	if bkVerified.Data.Status != StatusBlockVerified || bkVerified.Data.VerifierUserID != 605 {
		t.Fatalf("unexpected verified block response: %+v", bkVerified.Data)
	}

	// 录入锁定后晴天达标复测（t2 = now - 1m，复测人 603）
	activeScope = &mw.Scope{UserID: 603, Role: "operator", PlantIDs: []uint{1}}
	t2 := time.Now().UTC().Add(-1 * time.Minute).Truncate(time.Second)
	pt2Body := fmt.Sprintf(`{"plantId":1,"outfallId":%d,"patrolNo":"HTTP-PT-2","weather":"晴天","isFlowing":false,"codMgL":15,"nh3nMgL":0.5,"patrolledAt":"%s"}`, ofResp.Data.ID, t2.Format(time.RFC3339))
	rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/patrols", pt2Body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST retest patrol expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 提交销号单 1 并使用 ?plantId=abc 驳回（驳回人 604）
	activeScope = &mw.Scope{UserID: 602, Role: "operator", PlantIDs: []uint{1}}
	clr1Body := fmt.Sprintf(`{"plantId":1,"outfallId":%d,"reqNo":"HTTP-CLR-1"}`, ofResp.Data.ID)
	rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/clears", clr1Body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /clears expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var clr1Resp struct {
		Data OutfallClearReq `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &clr1Resp); err != nil {
		t.Fatal(err)
	}
	activeScope = &mw.Scope{UserID: 604, Role: "operator", PlantIDs: []uint{1}}
	rec = doReq(http.MethodPut, fmt.Sprintf("/api/biz/t85-rain-outfall/clears/%d/reject?plantId=abc", clr1Resp.Data.ID), `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /clears/:id/reject?plantId=abc expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 验证 reqNo 唯一键冲突返回 409
	activeScope = &mw.Scope{UserID: 602, Role: "operator", PlantIDs: []uint{1}}
	if rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/clears", clr1Body); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate reqNo expected 409, got %d: %s", rec.Code, rec.Body.String())
	}

	// 提交销号单 2 并使用 ?plantId=abc 核准销号（第四人 604，不同于申请人 602、红牌人 601、复测人 603）
	clr2Body := fmt.Sprintf(`{"plantId":1,"outfallId":%d,"reqNo":"HTTP-CLR-2"}`, ofResp.Data.ID)
	rec = doReq(http.MethodPost, "/api/biz/t85-rain-outfall/clears", clr2Body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /clears #2 expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var clr2Resp struct {
		Data OutfallClearReq `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &clr2Resp); err != nil {
		t.Fatal(err)
	}
	activeScope = &mw.Scope{UserID: 604, Role: "operator", PlantIDs: []uint{1}}
	rec = doReq(http.MethodPut, fmt.Sprintf("/api/biz/t85-rain-outfall/clears/%d/approve?plantId=abc", clr2Resp.Data.ID), `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /clears/:id/approve?plantId=abc expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var clrApproved struct {
		Data OutfallClearReq `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &clrApproved); err != nil {
		t.Fatal(err)
	}
	if clrApproved.Data.Status != StatusClearApproved || clrApproved.Data.ApproverUserID != 604 {
		t.Fatalf("unexpected approved clear response: %+v", clrApproved.Data)
	}

	// 跨厂站外键校验：plant 1 不能关联 plant 2 的排口
	ofP2 := seedOutfall(t, db, 2, "OF-P2-ONLY", OutfallTypeRain, 40, 2)
	now := time.Now().UTC()
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: ofP2.ID, PatrolNo: "PT-XPLANT", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 10, Nh3nMgL: 0.5, PatrolledAt: &now, Inspector: "甲", InspectorUserID: 601,
	}, now); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-plant patrol expected ErrRecordNotFound, got %v", err)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 10}, OrgID: 101, Name: "城东排水管网管理所"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 20}, OrgID: 102, Name: "城南排水管网管理所"}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&RiverOutfall{}, 6},
		{&OutfallPatrol{}, 8},
		{&OutfallBlockOrder{}, 4},
		{&OutfallClearReq{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	// 验证演示数据的全局唯一编号包含 p.ID
	var p10Outfall RiverOutfall
	if err := db.Where("outfall_no = ?", "RO-OF-P10-02").First(&p10Outfall).Error; err != nil {
		t.Fatalf("expected demo outfall encoded with plant ID 10: %v", err)
	}
	if p10Outfall.LastLockID == 0 || p10Outfall.LastLockAt == nil || p10Outfall.LastLockerUserID == 0 {
		t.Fatalf("demo locked outfall missing baseline: %+v", p10Outfall)
	}

	// 验证演示数据中待审批销号单可由第三人直接核准销号恢复正常受控
	var demoClear OutfallClearReq
	if err := db.Where("req_no = ?", "RO-CLR-P10-01").First(&demoClear).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveClear(db, demoClear.ID, []uint{10}, "系统管理员", 1, time.Now().UTC()); err != nil {
		t.Fatalf("expected demo pending clear to be approvable by admin, got %v", err)
	}
}

func TestAuditRegressionMissingPtrFieldsSameActorLimitsAndRunes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 1. sameActor 对左侧/右侧/双侧 uid==0 严格 fail-closed
	if !sameActor(0, 0, "Alice", "Bob") {
		t.Fatal("sameActor(0, 0, Alice, Bob) must fail-closed (return true)")
	}
	if !sameActor(0, 10, "Alice", "Bob") {
		t.Fatal("sameActor(0, 10, Alice, Bob) must fail-closed")
	}
	if !sameActor(10, 0, "Alice", "Bob") {
		t.Fatal("sameActor(10, 0, Alice, Bob) must fail-closed")
	}
	if sameActor(10, 11, "Alice", "Bob") {
		t.Fatal("different actors must return false")
	}

	// 2. 数值业务上限校验（防 1e308 聚合溢出）
	if err := CreateOutfall(db, &RiverOutfall{
		PlantID: 1, OutfallNo: "OF-MAX-COD", RiverName: "清溪河", OutfallType: OutfallTypeRain,
		MaxCodMgL: MaxConcentrationMgL + 1, MaxNh3nMgL: 2, Creator: "建档员", CreatorUserID: 101,
	}); err == nil {
		t.Fatal("MaxCodMgL exceeding upper bound must fail")
	}
	of := seedOutfall(t, db, 1, "OF-AUD-1", OutfallTypeRain, 40, 2)
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-MAX", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 1e308, Nh3nMgL: 0.5, PatrolledAt: &now, Inspector: "巡测员", InspectorUserID: 102,
	}, now); err == nil {
		t.Fatal("CodMgL=1e308 must fail upper bound check")
	}

	// 3. HTTP 缺省 *float64 / *bool 返回 400，显式传 0/false 正常返回 200
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "排水一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 701}, Username: "u701", Name: "审计员甲"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 701, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api"), db)

	post := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		return rec
	}

	// 缺少 isFlowing / codMgL / nh3nMgL 均必须返回 400
	for _, tc := range []struct {
		desc string
		body string
	}{
		{"missing isFlowing", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"patrolNo":"PT-MISS-1","weather":"晴天","codMgL":0,"nh3nMgL":0}`, of.ID)},
		{"missing codMgL", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"patrolNo":"PT-MISS-2","weather":"晴天","isFlowing":false,"nh3nMgL":0}`, of.ID)},
		{"missing nh3nMgL", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"patrolNo":"PT-MISS-3","weather":"晴天","isFlowing":false,"codMgL":0}`, of.ID)},
	} {
		if rec := post("/patrols", tc.body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s expected 400, got %d body=%s", tc.desc, rec.Code, rec.Body.String())
		}
	}
	// 显式传 false / 0 / 0 允许 200（使用早于后续红牌的时间戳，避免抢占最新巡测）
	tEarly := now.Add(-10 * time.Minute)
	if rec := post("/patrols", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"patrolNo":"PT-ZERO-OK","weather":"晴天","isFlowing":false,"codMgL":0,"nh3nMgL":0,"patrolledAt":"%s"}`, of.ID, tEarly.Format(time.RFC3339))); rec.Code != http.StatusOK {
		t.Fatalf("explicit zero patrol expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 触发红牌后测试 POST /blocks 缺省 costYuan 返回 400，极大费用返 400，显式 0 返回 200
	tLock := now.Add(-5 * time.Minute)
	if err := CreatePatrol(db, &OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-AUD-LOCK", Weather: WeatherDry, IsFlowing: true,
		CodMgL: 120, Nh3nMgL: 5, PatrolledAt: &tLock, Inspector: "锁排人", InspectorUserID: 702,
	}, now); err != nil {
		t.Fatal(err)
	}
	if rec := post("/blocks", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"blockNo":"BK-MISS-COST","sourceUnit":"某厂","blockMethod":"砌墙封堵"}`, of.ID)); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing costYuan expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := post("/blocks", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"blockNo":"BK-MAX-COST","sourceUnit":"某厂","blockMethod":"砌墙封堵","costYuan":1e15}`, of.ID)); rec.Code != http.StatusBadRequest {
		t.Fatalf("costYuan exceeding limit expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := post("/blocks", fmt.Sprintf(`{"plantId":1,"outfallId":%d,"blockNo":"BK-ZERO-OK","sourceUnit":"某厂","blockMethod":"砌墙封堵","costYuan":0}`, of.ID)); rec.Code != http.StatusOK {
		t.Fatalf("explicit zero costYuan expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 4. 中文满 64 字符放行，65 字符拒绝（含审批人姓名）
	name64 := strings.Repeat("水", 64)
	name65 := strings.Repeat("水", 65)
	ofCn := RiverOutfall{
		PlantID: 1, OutfallNo: name64, RiverName: strings.Repeat("河", 128), OutfallType: OutfallTypeRain,
		MaxCodMgL: 40, MaxNh3nMgL: 2, Creator: name64, CreatorUserID: 710,
	}
	if err := CreateOutfall(db, &ofCn); err != nil {
		t.Fatalf("64-rune Chinese outfall fields should pass: %v", err)
	}
	var bk OutfallBlockOrder
	if err := db.Where("block_no = ?", "BK-ZERO-OK").First(&bk).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBlock(db, bk.ID, []uint{1}, name65, 703, now); err == nil {
		t.Fatal("65-rune verifier name must be rejected")
	}
	if _, err := VerifyBlock(db, bk.ID, []uint{1}, name64, 703, now); err != nil {
		t.Fatalf("64-rune verifier name should pass: %v", err)
	}

	// 复测 + 销号审批人 65 字拒 / 64 字放行
	tRetest := now.Add(-1 * time.Minute)
	pRetest := OutfallPatrol{
		PlantID: 1, OutfallID: of.ID, PatrolNo: "PT-AUD-RETEST", Weather: WeatherDry, IsFlowing: false,
		CodMgL: 10, Nh3nMgL: 0.4, PatrolledAt: &tRetest, Inspector: "复测员", InspectorUserID: 704,
	}
	if err := CreatePatrol(db, &pRetest, now); err != nil {
		t.Fatal(err)
	}
	clr := OutfallClearReq{
		PlantID: 1, OutfallID: of.ID, ReqNo: "CLR-AUD-1", RetestPatrolID: pRetest.ID,
		Creator: "申请员", CreatorUserID: 705,
	}
	if err := CreateClear(db, &clr); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveClear(db, clr.ID, []uint{1}, name65, 706, now); err == nil {
		t.Fatal("65-rune approver name must be rejected")
	}
	if _, err := RejectClear(db, clr.ID, []uint{1}, name65, 706, now); err == nil {
		t.Fatal("65-rune rejecter name must be rejected")
	}
	if _, err := ApproveClear(db, clr.ID, []uint{1}, name64, 706, now); err != nil {
		t.Fatalf("64-rune approver name should pass: %v", err)
	}
}
