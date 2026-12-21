package drainsilt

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

func seedManhole(t *testing.T, db *gorm.DB, plantID uint, code string, hasNet bool) ManholeAsset {
	t.Helper()
	w := ManholeAsset{
		PlantID:        plantID,
		WellCode:       code,
		RoadName:       "测试道路-" + code,
		PipeDiameterMm: 800,
		MaxSiltPct:     20,
		HasSafetyNet:   hasNet,
	}
	if err := CreateManhole(db, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestManholeCreationAndDefaults(t *testing.T) {
	db := testDB(t)

	// 校验管径与淤积上限
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: "BAD-DIA", RoadName: "人民路", PipeDiameterMm: 0, MaxSiltPct: 20, HasSafetyNet: true,
	}); err == nil {
		t.Fatal("PipeDiameterMm <= 0 must be rejected")
	}
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: "BAD-SILT-0", RoadName: "人民路", PipeDiameterMm: 600, MaxSiltPct: 0, HasSafetyNet: true,
	}); err == nil {
		t.Fatal("MaxSiltPct <= 0 must be rejected")
	}
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: "BAD-SILT-101", RoadName: "人民路", PipeDiameterMm: 600, MaxSiltPct: 101, HasSafetyNet: true,
	}); err == nil {
		t.Fatal("MaxSiltPct > 100 must be rejected")
	}

	// HasSafetyNet == true -> 正常通水
	wOK := seedManhole(t, db, 1, "MH-NET-OK", true)
	if wOK.Status != StatusManholeNormal || !wOK.HasSafetyNet || wOK.LastAlertID != 0 || wOK.LastAlertAt != nil {
		t.Fatalf("expected normal manhole, got %+v", wOK)
	}

	// HasSafetyNet == false -> 防坠缺失红牌
	wNoNet := seedManhole(t, db, 1, "MH-NET-MISS", false)
	if wNoNet.Status != StatusManholeMissingNet || wNoNet.HasSafetyNet {
		t.Fatalf("expected missing-net red-card manhole, got %+v", wNoNet)
	}
}

func TestInspectAutoRedCardAndMonotonicBaseline(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)

	// 1. 边界合格排查保持正常通水
	w := seedManhole(t, db, 1, "MH-INS-1", true)
	passLog := SiltInspectLog{
		PlantID:         1,
		ManholeID:       w.ID,
		InspectNo:       "INS-PASS-1",
		SiltPct:         20,
		NetIntact:       true,
		InspectedAt:     &t0,
		Inspector:       "巡查员甲",
		InspectorUserID: 101,
	}
	if err := CreateInspect(db, &passLog, t0); err != nil {
		t.Fatal(err)
	}
	if !passLog.Passed {
		t.Fatal("boundary SiltPct == MaxSiltPct && NetIntact must pass")
	}
	var got ManholeAsset
	if err := db.First(&got, w.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusManholeNormal || got.LastAlertID != 0 || got.LastAlertAt != nil {
		t.Fatalf("passed inspect should keep normal status, got %+v", got)
	}

	// 2. 淤积超标且防坠网完好 -> 淤积红牌
	t1 := t0.Add(time.Minute)
	siltFail := SiltInspectLog{
		PlantID:         1,
		ManholeID:       w.ID,
		InspectNo:       "INS-SILT-FAIL",
		SiltPct:         28.5,
		NetIntact:       true,
		Passed:          true, // 试图伪造合格
		InspectedAt:     &t1,
		Inspector:       "巡查员甲",
		InspectorUserID: 101,
	}
	if err := CreateInspect(db, &siltFail, t1); err != nil {
		t.Fatal(err)
	}
	if siltFail.Passed {
		t.Fatal("SiltPct > MaxSiltPct must fail")
	}
	if err := db.First(&got, w.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusManholeSiltRed || !got.HasSafetyNet || got.LastAlertID != siltFail.ID || got.LastAlertAt == nil || !got.LastAlertAt.Equal(t1) {
		t.Fatalf("expected silt red card with baseline, got %+v", got)
	}

	// 3. 防坠网破损且同时淤积超标 -> 优先置为防坠缺失红牌，且单调推进 LastAlertAt（即使补录较早时间也不倒退）
	tBack := t0.Add(30 * time.Second)
	netFail := SiltInspectLog{
		PlantID:         1,
		ManholeID:       w.ID,
		InspectNo:       "INS-NET-FAIL",
		SiltPct:         35.0,
		NetIntact:       false,
		InspectedAt:     &tBack,
		Inspector:       "巡查员乙",
		InspectorUserID: 102,
	}
	if err := CreateInspect(db, &netFail, t1.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if netFail.Passed {
		t.Fatal("!NetIntact must fail")
	}
	if err := db.First(&got, w.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusManholeMissingNet || got.HasSafetyNet {
		t.Fatalf("missing safety net must take priority, got %+v", got)
	}
	if got.LastAlertID != netFail.ID {
		t.Fatalf("expected LastAlertID advanced to %d, got %d", netFail.ID, got.LastAlertID)
	}
	if got.LastAlertAt == nil || !got.LastAlertAt.Equal(t1) {
		t.Fatalf("LastAlertAt must remain monotonic at %v, got %v", t1, got.LastAlertAt)
	}
}

func TestManifestVerifyDeviationBlockedPersistsAndConcurrency(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	w := seedManhole(t, db, 1, "MH-MAN-1", true)

	// 校验 DredgeTon > 0
	if err := CreateManifest(db, &SiltDisposalManifest{
		PlantID: 1, ManholeID: w.ID, ManifestNo: "MAN-ZERO", DredgeTon: 0, SiteName: "消纳场", Creator: "甲", CreatorUserID: 201,
	}); err == nil {
		t.Fatal("DredgeTon <= 0 must be rejected")
	}

	// 1. 偏差 > 5%：返回错误但落库「偏差拦截」不回滚
	mBlock := SiltDisposalManifest{
		PlantID:       1,
		ManholeID:     w.ID,
		ManifestNo:    "MAN-BLOCK-1",
		DredgeTon:     10.0,
		SiteName:      "城东淤泥消纳场",
		Creator:       "DriverA",
		CreatorUserID: 201,
	}
	if err := CreateManifest(db, &mBlock); err != nil {
		t.Fatal(err)
	}

	// 异人校验：ReviewerUserID == 0 / 同 ID / 同名大小写空格 均阻断
	if err := VerifyManifest(db, mBlock.ID, []uint{1}, 9.8, "ReviewerB", 0, now); err == nil {
		t.Fatal("ReviewerUserID == 0 must be rejected")
	}
	if err := VerifyManifest(db, mBlock.ID, []uint{1}, 9.8, "ReviewerB", 201, now); err == nil {
		t.Fatal("same userID reviewer must be rejected")
	}
	if err := VerifyManifest(db, mBlock.ID, []uint{1}, 9.8, "  drivera ", 202, now); err == nil {
		t.Fatal("same name case-insensitive reviewer must be rejected")
	}
	if err := VerifyManifest(db, mBlock.ID, []uint{1}, 0, "ReviewerB", 202, now); err == nil {
		t.Fatal("ReceiveTon <= 0 must be rejected")
	}

	// 10.0 -> 9.4 偏差 6.0% > 5.0% -> 返回业务错误且数据库落库「偏差拦截」
	err := VerifyManifest(db, mBlock.ID, []uint{1}, 9.4, "ReviewerB", 202, now)
	if err == nil {
		t.Fatal("deviation > 5% must return business error")
	}
	var gotBlocked SiltDisposalManifest
	if err := db.First(&gotBlocked, mBlock.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotBlocked.Status != StatusManifestBlocked || gotBlocked.DeviationPct != 6.0 || gotBlocked.ReceiveTon != 9.4 || gotBlocked.ReviewerUserID != 202 || gotBlocked.VerifiedAt == nil {
		t.Fatalf("blocked manifest status must be persisted without rollback, got %+v", gotBlocked)
	}
	// 已拦截联单不可再次直接过磅核销
	if err := VerifyManifest(db, mBlock.ID, []uint{1}, 9.9, "ReviewerC", 203, now); err == nil {
		t.Fatal("already blocked manifest cannot be re-verified")
	}

	// 2. 边界 5.0% 正常核销，并发 -race 仅 1 次成功
	mOK := SiltDisposalManifest{
		PlantID:       1,
		ManholeID:     w.ID,
		ManifestNo:    "MAN-OK-5PCT",
		DredgeTon:     10.0,
		SiteName:      "城东淤泥消纳场",
		Creator:       "DriverA",
		CreatorUserID: 201,
	}
	if err := CreateManifest(db, &mOK); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := VerifyManifest(db, mOK.ID, []uint{1}, 9.5, "ReviewerB", 202, now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent manifest verify success, got %d", okCount)
	}

	var gotOK SiltDisposalManifest
	if err := db.First(&gotOK, mOK.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotOK.Status != StatusManifestVerified || gotOK.DeviationPct != 5.0 || gotOK.ReceiveTon != 9.5 {
		t.Fatalf("expected verified manifest at 5%% boundary, got %+v", gotOK)
	}
}

func TestCloseGatesPreAlertAndManifestAndTriPartyDualSignRace(t *testing.T) {
	db := testDB(t)
	t0 := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)

	// 1. 正常通水检查井禁止申请销号
	wNorm := seedManhole(t, db, 1, "MH-CLS-NORM", true)
	if err := CreateClose(db, &WellAcceptClose{
		PlantID: 1, ManholeID: wNorm.ID, CloseNo: "CLS-NORM-ERR", NetInstalled: true, CloseNote: "测试", Applicant: "申请人", ApplicantUserID: 301,
	}); err == nil {
		t.Fatal("normal manhole must not allow close request")
	}

	// 2. 红牌前录入一条合格排查
	prePass := SiltInspectLog{
		PlantID: 1, ManholeID: wNorm.ID, InspectNo: "INS-PRE-PASS", SiltPct: 5, NetIntact: true,
		InspectedAt: &t0, Inspector: "PreInspector", InspectorUserID: 310,
	}
	if err := CreateInspect(db, &prePass, t0); err != nil {
		t.Fatal(err)
	}

	// 3. 触发淤积红牌
	tAlert := t0.Add(time.Minute)
	alertLog := SiltInspectLog{
		PlantID: 1, ManholeID: wNorm.ID, InspectNo: "INS-ALERT-1", SiltPct: 36, NetIntact: false,
		InspectedAt: &tAlert, Inspector: "AlertInspector", InspectorUserID: 311,
	}
	if err := CreateInspect(db, &alertLog, tAlert); err != nil {
		t.Fatal(err)
	}

	// 4. NetInstalled == false 禁止申请销号
	if err := CreateClose(db, &WellAcceptClose{
		PlantID: 1, ManholeID: wNorm.ID, CloseNo: "CLS-NO-NET", NetInstalled: false, CloseNote: "未装防坠网", Applicant: "Alice", ApplicantUserID: 401,
	}); err == nil {
		t.Fatal("NetInstalled == false must be rejected")
	}

	// 5. 合法申请销号
	cls := WellAcceptClose{
		PlantID: 1, ManholeID: wNorm.ID, CloseNo: "CLS-001", NetInstalled: true,
		CloseNote: "已完成清淤并补装高强防坠网", Applicant: "Alice", ApplicantUserID: 401,
	}
	if err := CreateClose(db, &cls); err != nil {
		t.Fatal(err)
	}

	// 仅有红牌前旧复测 -> 拦截销号
	if err := ApproveClose(db, cls.ID, []uint{1}, "Charlie", 403, tAlert.Add(time.Minute)); err == nil {
		t.Fatal("pre-alert passing inspect must not allow close approval")
	}

	// 红牌后但时间 == LastAlertAt 的合格复测 -> 拦截销号
	sameTimePass := SiltInspectLog{
		PlantID: 1, ManholeID: wNorm.ID, InspectNo: "INS-SAME-TIME", SiltPct: 6, NetIntact: true,
		InspectedAt: &tAlert, Inspector: "Bob", InspectorUserID: 402,
	}
	if err := CreateInspect(db, &sameTimePass, tAlert); err != nil {
		t.Fatal(err)
	}
	if err := ApproveClose(db, cls.ID, []uint{1}, "Charlie", 403, tAlert.Add(time.Minute)); err == nil {
		t.Fatal("inspect with inspected_at == LastAlertAt must not allow close approval")
	}

	// 6. 录入红牌后真正合格复测（id > LastAlertID && inspected_at > LastAlertAt）
	tRecheck := tAlert.Add(2 * time.Minute)
	postPass := SiltInspectLog{
		PlantID: 1, ManholeID: wNorm.ID, InspectNo: "INS-POST-PASS", SiltPct: 5.5, NetIntact: true,
		InspectedAt: &tRecheck, Inspector: "Bob", InspectorUserID: 402,
	}
	if err := CreateInspect(db, &postPass, tRecheck); err != nil {
		t.Fatal(err)
	}

	// 7. 存在「待过磅核销」联单 -> 拦截销号
	mPending := SiltDisposalManifest{
		PlantID: 1, ManholeID: wNorm.ID, ManifestNo: "MAN-OPEN-1", DredgeTon: 12, SiteName: "城东消纳场", Creator: "Driver", CreatorUserID: 410,
	}
	if err := CreateManifest(db, &mPending); err != nil {
		t.Fatal(err)
	}
	tApprove := tRecheck.Add(time.Minute)
	if err := ApproveClose(db, cls.ID, []uint{1}, "Charlie", 403, tApprove); err == nil {
		t.Fatal("pending manifest must block close approval")
	}

	// 核销该联单使其偏差超 5% 进入「偏差拦截」-> 依然拦截销号
	if err := VerifyManifest(db, mPending.ID, []uint{1}, 10.0, "Weigher", 411, tApprove); err == nil {
		t.Fatal("expected deviation block error")
	}
	if err := ApproveClose(db, cls.ID, []uint{1}, "Charlie", 403, tApprove); err == nil {
		t.Fatal("deviation-blocked manifest must block close approval")
	}

	// 模拟该偏差拦截联单经稽核处置核销后再校验异人双签门禁
	if err := db.Model(&SiltDisposalManifest{}).Where("id = ?", mPending.ID).Update("status", StatusManifestVerified).Error; err != nil {
		t.Fatal(err)
	}

	// 8. 异人双签校验：ApproverUserID == 0 / 同申请人 ID / 同申请人姓名大小写空格 / 同复测人 ID / 同复测人姓名大小写空格 / 跨厂站
	if err := ApproveClose(db, cls.ID, []uint{1}, "Charlie", 0, tApprove); err == nil {
		t.Fatal("ApproverUserID == 0 must be rejected")
	}
	if err := ApproveClose(db, cls.ID, []uint{1}, "Other", 401, tApprove); err == nil {
		t.Fatal("approver same userID as applicant must be rejected")
	}
	if err := ApproveClose(db, cls.ID, []uint{1}, "  ALICE ", 403, tApprove); err == nil {
		t.Fatal("approver same name as applicant must be rejected")
	}
	if err := ApproveClose(db, cls.ID, []uint{1}, "Other", 402, tApprove); err == nil {
		t.Fatal("approver same userID as latest recheck inspector must be rejected")
	}
	if err := ApproveClose(db, cls.ID, []uint{1}, " bob ", 403, tApprove); err == nil {
		t.Fatal("approver same name as latest recheck inspector must be rejected")
	}
	if err := ApproveClose(db, cls.ID, []uint{2}, "Charlie", 403, tApprove); err == nil {
		t.Fatal("cross-plant close approval must be rejected")
	}

	// 9. 第三人并发 -race 审批：仅 1 次成功，恢复正常通水且 HasSafetyNet = true
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ApproveClose(db, cls.ID, []uint{1}, "Charlie", 403, tApprove); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent close approval success, got %d", okCount)
	}

	var gotWell ManholeAsset
	if err := db.First(&gotWell, wNorm.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotWell.Status != StatusManholeNormal || !gotWell.HasSafetyNet {
		t.Fatalf("expected manhole restored to normal with safety net, got %+v", gotWell)
	}
	var gotCls WellAcceptClose
	if err := db.First(&gotCls, cls.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotCls.Status != StatusCloseApproved || gotCls.ApproverUserID != 403 || gotCls.ApprovedAt == nil {
		t.Fatalf("expected approved close record, got %+v", gotCls)
	}

	// 10. 初始缺失防坠网（LastAlertID == 0）检查井禁止零复测销号，必须录入最新合格复测后方可异人双签销号恢复
	wInitNoNet := seedManhole(t, db, 1, "MH-INIT-NONET", false)
	clsInit := WellAcceptClose{
		PlantID: 1, ManholeID: wInitNoNet.ID, CloseNo: "CLS-INIT-1", NetInstalled: true,
		CloseNote: "新建检查井补装防坠网完毕", Applicant: "InstallerA", ApplicantUserID: 451,
	}
	if err := CreateClose(db, &clsInit); err != nil {
		t.Fatal(err)
	}
	// 无任何复测记录 -> 必须拦截
	if err := ApproveClose(db, clsInit.ID, []uint{1}, "ApproverB", 452, tApprove); err == nil {
		t.Fatal("initial missing-net manhole without recheck inspect must be rejected")
	}
	// 录入最新合格复测记录（由第三人复测）后允许双签销号恢复
	initRecheckAt := tApprove.Add(-30 * time.Second)
	if err := CreateInspect(db, &SiltInspectLog{
		PlantID: 1, ManholeID: wInitNoNet.ID, InspectNo: "INS-INIT-PASS",
		SiltPct: 4.0, NetIntact: true, InspectedAt: &initRecheckAt,
		Inspector: "RecheckC", InspectorUserID: 453,
	}, tApprove); err != nil {
		t.Fatal(err)
	}
	if err := ApproveClose(db, clsInit.ID, []uint{1}, "ApproverB", 452, tApprove); err != nil {
		t.Fatalf("expected initial missing-net manhole approval success after passing recheck, got %v", err)
	}
	var gotInitWell ManholeAsset
	if err := db.First(&gotInitWell, wInitNoNet.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotInitWell.Status != StatusManholeNormal || !gotInitWell.HasSafetyNet {
		t.Fatalf("expected initial missing-net manhole restored, got %+v", gotInitWell)
	}
}

func TestFutureInspectedAtAndHTTPDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	w := seedManhole(t, db, 1, "MH-TIME", true)
	future := now.Add(2 * time.Minute)

	// Engine 拒绝未来 InspectedAt (> now + 1m)
	if err := CreateInspect(db, &SiltInspectLog{
		PlantID: 1, ManholeID: w.ID, InspectNo: "INS-FUTURE", SiltPct: 10, NetIntact: true,
		InspectedAt: &future, Inspector: "巡查员", InspectorUserID: 501,
	}, now); err == nil {
		t.Fatal("engine must reject InspectedAt > now + 1m")
	}

	// HTTP 层专用 DTO 防伪造验证
	gin.SetMode(gin.TestMode)
	if err := db.Create(&model.User{Base: model.Base{ID: 60}, Username: "drain_op", Name: "排水养护专员"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 61}, Username: "drain_rev", Name: "消纳场复核员"}).Error; err != nil {
		t.Fatal(err)
	}
	var currentUID uint = 60
	r := gin.New()
	g := r.Group("/api/biz/t82-drain-silt", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: currentUID, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 1. 伪造检查井 id/status/lastAlertId 且省略 maxSiltPct（默认 20）
	mBody := `{"id":999,"plantId":1,"wellCode":"DTO-MH-1","roadName":"防伪造测试路","pipeDiameterMm":800,"hasSafetyNet":true,"status":"淤积红牌","lastAlertId":777}`
	wRec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/manholes", bytes.NewBufferString(mBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusOK {
		t.Fatalf("unexpected manhole code %d: %s", wRec.Code, wRec.Body.String())
	}
	var mhResp struct {
		Data ManholeAsset `json:"data"`
	}
	if err := json.Unmarshal(wRec.Body.Bytes(), &mhResp); err != nil {
		t.Fatal(err)
	}
	if mhResp.Data.ID == 999 || mhResp.Data.Status != StatusManholeNormal || mhResp.Data.LastAlertID != 0 || mhResp.Data.MaxSiltPct != 20 {
		t.Fatalf("manhole DTO forgery/default check failed: %+v", mhResp.Data)
	}

	// 2. 伪造排查 passed=true、未来 inspectedAt=2099、伪造 inspector
	iBody := fmt.Sprintf(`{"plantId":1,"manholeId":%d,"inspectNo":"DTO-INS-1","siltPct":35,"netIntact":true,"passed":true,"inspectedAt":"2099-01-01T00:00:00Z","inspector":"伪造巡查员"}`, mhResp.Data.ID)
	wRec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/inspects", bytes.NewBufferString(iBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusOK {
		t.Fatalf("unexpected inspect code %d: %s", wRec.Code, wRec.Body.String())
	}
	var insResp struct {
		Data SiltInspectLog `json:"data"`
	}
	if err := json.Unmarshal(wRec.Body.Bytes(), &insResp); err != nil {
		t.Fatal(err)
	}
	if insResp.Data.Passed || insResp.Data.Inspector != "排水养护专员" || insResp.Data.InspectorUserID != 60 || insResp.Data.InspectedAt == nil || insResp.Data.InspectedAt.Year() >= 2099 {
		t.Fatalf("inspect DTO forgery not blocked: %+v", insResp.Data)
	}

	// 3. 伪造联单 status=已核销、receiveTon、deviationPct、reviewer
	manBody := fmt.Sprintf(`{"plantId":1,"manholeId":%d,"manifestNo":"DTO-MAN-1","dredgeTon":20,"siteName":"规范消纳场","receiveTon":20,"deviationPct":0,"status":"已核销","reviewer":"伪造核销员"}`, mhResp.Data.ID)
	wRec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/manifests", bytes.NewBufferString(manBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusOK {
		t.Fatalf("unexpected manifest code %d: %s", wRec.Code, wRec.Body.String())
	}
	var manResp struct {
		Data SiltDisposalManifest `json:"data"`
	}
	if err := json.Unmarshal(wRec.Body.Bytes(), &manResp); err != nil {
		t.Fatal(err)
	}
	if manResp.Data.Status != StatusManifestPending || manResp.Data.ReceiveTon != 0 || manResp.Data.Reviewer != "" || manResp.Data.Creator != "排水养护专员" {
		t.Fatalf("manifest DTO forgery not blocked: %+v", manResp.Data)
	}

	// 切换异人执行 HTTP 过磅核销，偏差 10% (>5%) 应返回 400 且数据库持久化「偏差拦截」
	currentUID = 61
	wRec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t82-drain-silt/manifests/%d/verify", manResp.Data.ID), bytes.NewBufferString(`{"receiveTon":18}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on >5%% deviation, got %d: %s", wRec.Code, wRec.Body.String())
	}
	var persisted SiltDisposalManifest
	if err := db.First(&persisted, manResp.Data.ID).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.Status != StatusManifestBlocked || persisted.DeviationPct != 10.0 {
		t.Fatalf("HTTP deviation block must persist in DB, got %+v", persisted)
	}

	// 4. 伪造销号单 status=已销号恢复、approver
	currentUID = 60
	clsBody := fmt.Sprintf(`{"plantId":1,"manholeId":%d,"closeNo":"DTO-CLS-1","netInstalled":true,"closeNote":"清淤完毕","status":"已销号恢复","approver":"伪造审批人"}`, mhResp.Data.ID)
	wRec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/closes", bytes.NewBufferString(clsBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusOK {
		t.Fatalf("unexpected close code %d: %s", wRec.Code, wRec.Body.String())
	}
	var clsResp struct {
		Data WellAcceptClose `json:"data"`
	}
	if err := json.Unmarshal(wRec.Body.Bytes(), &clsResp); err != nil {
		t.Fatal(err)
	}
	if clsResp.Data.Status != StatusClosePending || clsResp.Data.Approver != "" || clsResp.Data.Applicant != "排水养护专员" {
		t.Fatalf("close DTO forgery not blocked: %+v", clsResp.Data)
	}
}

func TestScopeIsolationNonAdminEmptyReadEmptyWrite403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "排水一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "排水二厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 2}, Username: "op2", Name: "操作员乙"}).Error; err != nil {
		t.Fatal(err)
	}
	seedManhole(t, db, 1, "MH-SCOPE-P1", true)
	w2 := seedManhole(t, db, 2, "MH-SCOPE-P2", true)

	var activeScope *mw.Scope
	r := gin.New()
	g := r.Group("/api/biz/t82-drain-silt", func(ctx *gin.Context) {
		if activeScope != nil {
			ctx.Set("sw.scope", activeScope)
		}
		ctx.Next()
	})
	Register(g, db)

	// 1. 无 scope -> 403
	activeScope = nil
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/biz/t82-drain-silt/manholes", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing scope expected 403, got %d", rec.Code)
	}

	// 2. 非 admin 空范围（nil & []uint{}）：读返回 200 空集，指定 plantId 读返回 403，写返回 403
	for _, emptyIDs := range [][]uint{nil, {}} {
		activeScope = &mw.Scope{UserID: 2, Role: "operator", PlantIDs: emptyIDs}

		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/biz/t82-drain-silt/manholes", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("non-admin empty scope read expected 200 empty list, got %d: %s", rec.Code, rec.Body.String())
		}
		var listResp struct {
			Data struct {
				List []ManholeAsset `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
			t.Fatal(err)
		}
		if len(listResp.Data.List) != 0 {
			t.Fatalf("non-admin empty scope read must return empty list, got %d items", len(listResp.Data.List))
		}

		// 指定 plantId 读取 -> 403
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/biz/t82-drain-silt/manholes?plantId=1", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin empty scope with plantId expected 403, got %d", rec.Code)
		}

		// 写接口 -> 403
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/manholes", bytes.NewBufferString(`{"plantId":1,"wellCode":"EMPTY-W","roadName":"无权路","pipeDiameterMm":600,"hasSafetyNet":true}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin empty scope write expected 403, got %d", rec.Code)
		}
	}

	// 3. 跨厂站读/写拦截
	activeScope = &mw.Scope{UserID: 2, Role: "operator", PlantIDs: []uint{1}}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/biz/t82-drain-silt/manholes?plantId=2", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-plant GET expected 403, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/manholes", bytes.NewBufferString(`{"plantId":2,"wellCode":"X-P2","roadName":"跨厂路","pipeDiameterMm":600,"hasSafetyNet":true}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-plant POST expected 403, got %d", rec.Code)
	}

	// Engine 层跨厂站关联检查井必须返回 ErrRecordNotFound
	now := time.Now().UTC()
	if err := CreateInspect(db, &SiltInspectLog{
		PlantID: 1, ManholeID: w2.ID, InspectNo: "X-INS", SiltPct: 10, NetIntact: true, InspectedAt: &now, Inspector: "甲", InspectorUserID: 2,
	}, now); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant inspect, got %v", err)
	}
	if err := CreateManifest(db, &SiltDisposalManifest{
		PlantID: 1, ManholeID: w2.ID, ManifestNo: "X-MAN", DredgeTon: 5, SiteName: "场", Creator: "甲", CreatorUserID: 2,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant manifest, got %v", err)
	}
	if err := CreateClose(db, &WellAcceptClose{
		PlantID: 1, ManholeID: w2.ID, CloseNo: "X-CLS", NetInstalled: true, CloseNote: "跨厂", Applicant: "甲", ApplicantUserID: 2,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant close, got %v", err)
	}

	// 4. admin nil scope 可见全部厂站
	activeScope = &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/biz/t82-drain-silt/manholes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin nil scope expected 200, got %d", rec.Code)
	}
	var adminResp struct {
		Data struct {
			List []ManholeAsset `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &adminResp); err != nil {
		t.Fatal(err)
	}
	if len(adminResp.Data.List) != 2 {
		t.Fatalf("admin nil scope expected 2 manholes, got %d", len(adminResp.Data.List))
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "城东排水管网管理所"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "城南排水管网管理所"}).Error; err != nil {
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
		{&ManholeAsset{}, 6},
		{&SiltInspectLog{}, 8},
		{&SiltDisposalManifest{}, 8},
		{&WellAcceptClose{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	var redWells []ManholeAsset
	if err := db.Where("status = ? OR status = ?", StatusManholeSiltRed, StatusManholeMissingNet).Find(&redWells).Error; err != nil {
		t.Fatal(err)
	}
	if len(redWells) != 4 {
		t.Fatalf("expected 4 red-card demo manholes, got %d", len(redWells))
	}
	for _, w := range redWells {
		if w.LastAlertID == 0 || w.LastAlertAt == nil {
			t.Fatalf("red-card demo manhole missing alert baseline: %+v", w)
		}
	}

	// 删除首厂并新增厂站 3 后重跑 PolishDemoData，应幂等成功不撞 1062
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 103, Name: "城北排水管网管理所"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("PolishDemoData after deleting first plant failed: %v", err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData after deleting first plant failed: %v", err)
	}
}

func TestAuditRegressionsP0P1P2(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "排水一厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 91}, Username: "u91", Name: "登记人甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 92}, Username: "u92", Name: "复核人乙"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 93}, Username: "u93", Name: "审批人丙"}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 空 PlantIDs 携带坏 JSON / 非法 ID 必须优先返 403（全部 6 个写入口）
	rEmpty := gin.New()
	gEmpty := rEmpty.Group("/api/biz/t82-drain-silt", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 91, Role: "operator", PlantIDs: []uint{}})
		ctx.Next()
	})
	Register(gEmpty, db)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/manholes", `{bad-json`},
		{http.MethodPost, "/inspects", `{bad-json`},
		{http.MethodPost, "/manifests", `{bad-json`},
		{http.MethodPut, "/manifests/abc/verify", `{bad-json`},
		{http.MethodPost, "/closes", `{bad-json`},
		{http.MethodPut, "/closes/abc/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/api/biz/t82-drain-silt"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rEmpty.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope priority %s %s expected 403, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 2. sameActor 双侧 uid == 0 fail-closed
	if !sameActor(0, 10, "A", "B") || !sameActor(10, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either userID is 0")
	}

	// 3. 0.001 舍入归零拦截 & 极端大数 +Inf 拦截（不绕过 5% 红线）
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: "MH-ZERO-MAX", RoadName: "测试路", PipeDiameterMm: 600, MaxSiltPct: 0.001, HasSafetyNet: true,
	}); err == nil {
		t.Fatal("MaxSiltPct=0.001 rounding to 0 must be rejected")
	}
	well := seedManhole(t, db, 1, "MH-AUDIT-1", true)
	if err := CreateManifest(db, &SiltDisposalManifest{
		PlantID: 1, ManholeID: well.ID, ManifestNo: "MAN-ZERO-001", DredgeTon: 0.001,
		SiteName: "消纳场", Creator: "登记人甲", CreatorUserID: 91,
	}); err == nil {
		t.Fatal("DredgeTon=0.001 rounding to 0 must be rejected")
	}
	mTiny := SiltDisposalManifest{
		PlantID: 1, ManholeID: well.ID, ManifestNo: "MAN-INF-TEST", DredgeTon: 0.01,
		SiteName: "消纳场", Creator: "登记人甲", CreatorUserID: 91,
	}
	if err := CreateManifest(db, &mTiny); err != nil {
		t.Fatal(err)
	}
	if err := VerifyManifest(db, mTiny.ID, []uint{1}, 0.001, "复核人乙", 92, now); err == nil {
		t.Fatal("receiveTon=0.001 rounding to 0 must be rejected")
	}
	if err := VerifyManifest(db, mTiny.ID, []uint{1}, 1e306, "复核人乙", 92, now); err == nil {
		t.Fatal("receiveTon=1e306 (+Inf deviation) must be rejected and never bypass 5% redline")
	}
	// 即使脏数据 DredgeTon 极小触发除法 +Inf，也必须在 Round2 之前拦截
	mDirty := SiltDisposalManifest{
		PlantID: 1, ManholeID: well.ID, ManifestNo: "MAN-DIRTY-INF", DredgeTon: 1e-307,
		SiteName: "消纳场", Creator: "登记人甲", CreatorUserID: 91, Status: StatusManifestPending,
	}
	if err := db.Create(&mDirty).Error; err != nil {
		t.Fatal(err)
	}
	if err := VerifyManifest(db, mDirty.ID, []uint{1}, 100, "复核人乙", 92, now); err == nil {
		t.Fatal("dirty DredgeTon causing +Inf deviation must be rejected before Round2")
	}

	// 4. PUT verifyManifest 与 approveClose 带 ?plantId=abc 仍应返回 200（无写后 scopedQuery 陷阱）
	// 且 POST /inspects 缺失 siltPct 返回 400
	var activeUID uint = 91
	r := gin.New()
	g := r.Group("/api/biz/t82-drain-silt", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: activeUID, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 缺失 siltPct -> 400
	wRec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t82-drain-silt/inspects",
		strings.NewReader(fmt.Sprintf(`{"plantId":1,"manholeId":%d,"inspectNo":"INS-NIL-SILT","netIntact":true}`, well.ID)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusBadRequest {
		t.Fatalf("missing siltPct expected 400, got %d: %s", wRec.Code, wRec.Body.String())
	}

	// PUT verifyManifest 带 ?plantId=abc -> 200
	mOK := SiltDisposalManifest{
		PlantID: 1, ManholeID: well.ID, ManifestNo: "MAN-QRY-OK", DredgeTon: 10.0,
		SiteName: "消纳场", Creator: "登记人甲", CreatorUserID: 91,
	}
	if err := CreateManifest(db, &mOK); err != nil {
		t.Fatal(err)
	}
	activeUID = 92
	wRec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t82-drain-silt/manifests/%d/verify?plantId=abc&status=invalid", mOK.ID),
		strings.NewReader(`{"receiveTon":9.8}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusOK {
		t.Fatalf("PUT verifyManifest with ?plantId=abc expected 200, got %d: %s", wRec.Code, wRec.Body.String())
	}

	// 5. 先合格后超标复测拦截销号（去除 passed=true 预过滤）
	wSeq := seedManhole(t, db, 1, "MH-SEQ-CHECK", true)
	tAlert := now.Add(-10 * time.Minute)
	if err := CreateInspect(db, &SiltInspectLog{
		PlantID: 1, ManholeID: wSeq.ID, InspectNo: "INS-SEQ-ALERT", SiltPct: 35, NetIntact: true,
		InspectedAt: &tAlert, Inspector: "登记人甲", InspectorUserID: 91,
	}, now); err != nil {
		t.Fatal(err)
	}
	tPass := now.Add(-5 * time.Minute)
	if err := CreateInspect(db, &SiltInspectLog{
		PlantID: 1, ManholeID: wSeq.ID, InspectNo: "INS-SEQ-PASS1", SiltPct: 8, NetIntact: true,
		InspectedAt: &tPass, Inspector: "复核人乙", InspectorUserID: 92,
	}, now); err != nil {
		t.Fatal(err)
	}
	// 模拟锁后先合格，随后又出现一条最新不合格记录（直接写库模拟未推进 LastAlertID 场景验证去除 passed=true 预过滤）
	tLaterFail := now.Add(-2 * time.Minute)
	if err := db.Create(&SiltInspectLog{
		PlantID: 1, ManholeID: wSeq.ID, InspectNo: "INS-SEQ-FAIL2", SiltPct: 28, NetIntact: true, Passed: false,
		InspectedAt: &tLaterFail, Inspector: "复核人乙", InspectorUserID: 92,
	}).Error; err != nil {
		t.Fatal(err)
	}
	clsSeq := WellAcceptClose{
		PlantID: 1, ManholeID: wSeq.ID, CloseNo: "CLS-SEQ-1", NetInstalled: true,
		CloseNote: "清淤完成", Applicant: "登记人甲", ApplicantUserID: 91,
	}
	if err := CreateClose(db, &clsSeq); err != nil {
		t.Fatal(err)
	}
	if err := ApproveClose(db, clsSeq.ID, []uint{1}, "审批人丙", 93, now); err == nil {
		t.Fatal("latest inspect log failed after an earlier passing log must block ApproveClose")
	}

	// 再录入一条最新合格复测后，带 ?plantId=abc 的 PUT approveClose 应返回 200
	tFinalPass := now.Add(-1 * time.Minute)
	if err := CreateInspect(db, &SiltInspectLog{
		PlantID: 1, ManholeID: wSeq.ID, InspectNo: "INS-SEQ-PASS2", SiltPct: 5, NetIntact: true,
		InspectedAt: &tFinalPass, Inspector: "复核人乙", InspectorUserID: 92,
	}, now); err != nil {
		t.Fatal(err)
	}
	activeUID = 93
	wRec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t82-drain-silt/closes/%d/approve?plantId=abc&status=other", clsSeq.ID),
		strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRec, req)
	if wRec.Code != http.StatusOK {
		t.Fatalf("PUT approveClose with ?plantId=abc expected 200, got %d: %s", wRec.Code, wRec.Body.String())
	}

	// 6. 中文满字长放行与超长 400 拦截
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: strings.Repeat("井", 64), RoadName: strings.Repeat("路", 128),
		PipeDiameterMm: 800, MaxSiltPct: 20, HasSafetyNet: true,
	}); err != nil {
		t.Fatalf("max rune Chinese ManholeAsset should pass, got: %v", err)
	}
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: strings.Repeat("井", 65), RoadName: "超长井编码路",
		PipeDiameterMm: 800, MaxSiltPct: 20, HasSafetyNet: true,
	}); err == nil {
		t.Fatal("65-rune WellCode must be rejected")
	}
	if err := CreateManhole(db, &ManholeAsset{
		PlantID: 1, WellCode: "MH-LONG-ROAD", RoadName: strings.Repeat("路", 129),
		PipeDiameterMm: 800, MaxSiltPct: 20, HasSafetyNet: true,
	}); err == nil {
		t.Fatal("129-rune RoadName must be rejected")
	}
}
