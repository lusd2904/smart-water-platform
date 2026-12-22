package ruralsource

import (
	"bytes"
	"encoding/json"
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

var testDBSeq atomic.Int64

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
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func setupRouter(db *gorm.DB, scopeFn func(*gin.Context) *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc := scopeFn(c); sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(r.Group("/biz/t85-rural-source"), db)
	return r
}

func seedSource(t *testing.T, db *gorm.DB, plantID uint, code string) RuralSource {
	t.Helper()
	src := RuralSource{
		PlantID:          plantID,
		SourceCode:       code,
		SourceName:       "农村水源-" + code,
		SourceType:       SourceTypeStream,
		DesignM3Day:      1000,
		BackupSourceName: "村备井1号",
		Creator:          "建档员甲",
		CreatorUserID:    100,
	}
	if err := CreateSource(db, &src, []uint{plantID}); err != nil {
		t.Fatal(err)
	}
	return src
}

func doJSONReq(r *gin.Engine, method, target string, payload any) *httptest.ResponseRecorder {
	var body *bytes.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestScopeIsolationEmptyListAndEmptyPlantIDsWrite403(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "操作员甲"}).Error

	s1 := seedSource(t, db, 1, "SRC-P1")
	s2 := seedSource(t, db, 2, "SRC-P2")

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// 1. 非 admin 空 PlantIDs：GET 四张表均返回 200 且 list 为 JSON 空数组 []（绝非 null）
	curScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: nil}
	for _, ep := range []string{"/sources", "/patrols", "/switches", "/resumes"} {
		w := doJSONReq(r, http.MethodGet, "/biz/t85-rural-source"+ep, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("empty scope GET %s expected [] not null, got %s", ep, w.Body.String())
		}
	}

	// 2. 空 PlantIDs（即便 UserID==0）所有 POST / PUT 写入口必须优先返回 403，而非 400
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/sources", map[string]any{"plantId": 1, "sourceCode": "X1", "sourceType": SourceTypeStream, "designM3Day": 100, "backupSourceName": "备井"}},
		{http.MethodPost, "/patrols", map[string]any{"plantId": 1, "sourceId": s1.ID, "patrolNo": "P1", "fenceIntact": true, "turbidityNtu": 2, "nh3nMgL": 0.1}},
		{http.MethodPost, "/switches", map[string]any{"plantId": 1, "sourceId": s1.ID, "switchNo": "SW1", "backupMode": BackupModeWell, "supplyM3Day": 80}},
		{http.MethodPut, "/switches/1/approve", nil},
		{http.MethodPut, "/switches/1/reject", nil},
		{http.MethodPut, "/switches/1/finish", nil},
		{http.MethodPost, "/resumes", map[string]any{"plantId": 1, "sourceId": s1.ID, "reqNo": "R1"}},
		{http.MethodPut, "/resumes/1/approve", nil},
		{http.MethodPut, "/resumes/1/reject", nil},
	}
	for _, tc := range writeCases {
		w := doJSONReq(r, tc.method, "/biz/t85-rural-source"+tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty PlantIDs %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 3. 厂站 1 用户只可见厂站 1，查 plantId=2 返回 403，跨厂站外键关联被拒
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	w := doJSONReq(r, http.MethodGet, "/biz/t85-rural-source/sources", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET sources status=%d", w.Code)
	}
	var listResp struct {
		Data struct {
			List []RuralSource `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].ID != s1.ID {
		t.Fatalf("expected only plant 1 source, got %+v", listResp.Data.List)
	}

	w = doJSONReq(r, http.MethodGet, "/biz/t85-rural-source/sources?plantId=2", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant GET expected 403, got %d", w.Code)
	}

	// 跨厂站关联 s2.ID 巡查必须被拒
	crossPat := SourcePatrol{
		PlantID: 1, SourceID: s2.ID, PatrolNo: "PAT-CROSS",
		FenceIntact: true, TurbidityNtu: 2, Nh3nMgL: 0.1,
		Inspector: "操作员甲", InspectorUserID: 101,
	}
	if err := CreatePatrol(db, &crossPat, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross-plant source patrol should fail")
	}

	// 4. admin 空 PlantIDs 返回全量厂站数据
	curScope = &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil}
	w = doJSONReq(r, http.MethodGet, "/biz/t85-rural-source/sources", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET sources status=%d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 2 {
		t.Fatalf("admin should see 2 sources, got %d", len(listResp.Data.List))
	}
}

func TestPatrolAutoRedCardMonotonicBaselineAndRounding(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 0.001 舍入校验：design_m3_day = 0.001 舍入为 0.00 必须拒绝；NaN/Inf 拒绝
	badRound := RuralSource{
		PlantID: 1, SourceCode: "SRC-TINY", SourceType: SourceTypeStream,
		DesignM3Day: 0.001, BackupSourceName: "备井", Creator: "甲", CreatorUserID: 10,
	}
	if err := CreateSource(db, &badRound, []uint{1}); err == nil {
		t.Fatal("designM3Day=0.001 must be rejected after Round2")
	}
	badNaN := RuralSource{
		PlantID: 1, SourceCode: "SRC-NAN", SourceType: SourceTypeStream,
		DesignM3Day: math.NaN(), BackupSourceName: "备井", Creator: "甲", CreatorUserID: 10,
	}
	if err := CreateSource(db, &badNaN, []uint{1}); err == nil {
		t.Fatal("NaN designM3Day must be rejected")
	}

	src := seedSource(t, db, 1, "SRC-PATROL")

	// 负值与未来时间 > now + 1m 必须拒绝
	future := now.Add(2 * time.Minute)
	pFuture := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-FUT",
		FenceIntact: true, TurbidityNtu: 1, Nh3nMgL: 0.1,
		PatrolledAt: &future, Inspector: "巡检员", InspectorUserID: 201,
	}
	if err := CreatePatrol(db, &pFuture, []uint{1}, now); err == nil {
		t.Fatal("future patrolledAt > now+1m must fail")
	}
	pNeg := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-NEG",
		FenceIntact: true, TurbidityNtu: -0.001, Nh3nMgL: 0.1,
		Inspector: "巡检员", InspectorUserID: 201,
	}
	if err := CreatePatrol(db, &pNeg, []uint{1}, now); err == nil {
		t.Fatal("negative turbidity -0.001 must fail")
	}

	// 边界合格：10.004 舍入为 10.00、0.504 舍入为 0.50，围网完好 -> Abnormal=false 且保持正常取水
	t0 := now.Add(-60 * time.Minute)
	pBorderOK := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-BORDER-OK",
		FenceIntact: true, TurbidityNtu: 10.004, Nh3nMgL: 0.504,
		PatrolledAt: &t0, Inspector: "巡检甲", InspectorUserID: 201,
	}
	if err := CreatePatrol(db, &pBorderOK, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if pBorderOK.Abnormal || pBorderOK.TurbidityNtu != 10.0 || pBorderOK.Nh3nMgL != 0.5 {
		t.Fatalf("border check should pass after Round2, got %+v", pBorderOK)
	}

	// 1. 浊度 > 10.0 自动红牌停取并持久化落库
	t1 := now.Add(-40 * time.Minute)
	pTurb := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-TURB-HIGH",
		FenceIntact: true, TurbidityNtu: 10.006, Nh3nMgL: 0.2,
		PatrolledAt: &t1, Inspector: "锁源员甲", InspectorUserID: 201,
	}
	if err := CreatePatrol(db, &pTurb, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if !pTurb.Abnormal || pTurb.ID == 0 {
		t.Fatalf("turbidity 10.01 must persist as abnormal, got %+v", pTurb)
	}
	var gotSrc RuralSource
	_ = db.First(&gotSrc, src.ID).Error
	if gotSrc.Status != StatusSourceStopped || gotSrc.LastLockID != pTurb.ID || gotSrc.LastLockAt == nil || !gotSrc.LastLockAt.UTC().Equal(t1) || gotSrc.LastLockerUserID != 201 {
		t.Fatalf("unexpected source after turbidity lock: %+v", gotSrc)
	}

	// 2. 较早补录的异常巡查（围网破损，t2 < t1）：LastLockID 推进至 pFence.ID，但 LastLockAt 绝不倒退（仍为 t1）
	t2 := now.Add(-50 * time.Minute)
	pFence := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-FENCE-BACKDATE",
		FenceIntact: false, TurbidityNtu: 2.0, Nh3nMgL: 0.1,
		PatrolledAt: &t2, Inspector: "锁源员乙", InspectorUserID: 202,
	}
	if err := CreatePatrol(db, &pFence, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if !pFence.Abnormal {
		t.Fatal("fenceIntact=false must be abnormal")
	}
	_ = db.First(&gotSrc, src.ID).Error
	if gotSrc.LastLockID != pFence.ID {
		t.Fatalf("lastLockId=%d, want %d", gotSrc.LastLockID, pFence.ID)
	}
	if !gotSrc.LastLockAt.UTC().Equal(t1) {
		t.Fatalf("lastLockAt regressed: got %v, want %v", gotSrc.LastLockAt, t1)
	}

	// 3. 氨氮 > 0.5 自动红牌停取（另一水源）
	src2 := seedSource(t, db, 1, "SRC-NH3N")
	t3 := now.Add(-15 * time.Minute)
	pNh3n := SourcePatrol{
		PlantID: 1, SourceID: src2.ID, PatrolNo: "PAT-NH3N-HIGH",
		FenceIntact: true, TurbidityNtu: 2.0, Nh3nMgL: 0.51,
		PatrolledAt: &t3, Inspector: "锁源员丙", InspectorUserID: 203,
	}
	if err := CreatePatrol(db, &pNh3n, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if !pNh3n.Abnormal {
		t.Fatal("nh3n > 0.5 must be abnormal")
	}
	var gotSrc2 RuralSource
	_ = db.First(&gotSrc2, src2.ID).Error
	if gotSrc2.Status != StatusSourceStopped || gotSrc2.LastLockID != pNh3n.ID {
		t.Fatalf("nh3n high should lock src2, got %+v", gotSrc2)
	}
}

func TestBackupSwitchDualSignAndLifecycle(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	src := seedSource(t, db, 1, "SRC-SW")

	// 正常取水水源禁止发起切备
	swNormal := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-NORMAL",
		BackupMode: BackupModeWell, SupplyM3Day: 500,
		Creator: "Alice", CreatorUserID: 301,
	}
	if err := CreateSwitchOrder(db, &swNormal, []uint{1}); err == nil {
		t.Fatal("normal source must reject backup switch")
	}

	// 触发异常停取
	tLock := now.Add(-30 * time.Minute)
	lockPat := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-SW-LOCK",
		FenceIntact: false, TurbidityNtu: 3, Nh3nMgL: 0.2,
		PatrolledAt: &tLock, Inspector: "LockerA", InspectorUserID: 300,
	}
	if err := CreatePatrol(db, &lockPat, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// supply_m3_day = 0.001 舍入为 0 必须拒绝
	swTiny := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-TINY",
		BackupMode: BackupModeWell, SupplyM3Day: 0.001,
		Creator: "Alice", CreatorUserID: 301,
	}
	if err := CreateSwitchOrder(db, &swTiny, []uint{1}); err == nil {
		t.Fatal("supplyM3Day=0.001 must be rejected after Round2")
	}

	// 发起切备保供令
	sw1 := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-01",
		BackupMode: BackupModeWell, SupplyM3Day: 850.5,
		Creator: "Alice", CreatorUserID: 301,
	}
	if err := CreateSwitchOrder(db, &sw1, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 同水源重复待审批切备单必须拦截
	swDup := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-02",
		BackupMode: BackupModeTruck, SupplyM3Day: 300,
		Creator: "Bob", CreatorUserID: 302,
	}
	if err := CreateSwitchOrder(db, &swDup, []uint{1}); err == nil {
		t.Fatal("duplicate pending switch order on same source must fail")
	}

	// 异人双签阻断：uid==0、同UID、忽略大小写+空格同名均拒绝
	if _, err := ApproveSwitchOrder(db, sw1.ID, []uint{1}, "Bob", 0, now); err == nil {
		t.Fatal("uid==0 must fail")
	}
	if _, err := ApproveSwitchOrder(db, sw1.ID, []uint{1}, "Other", 301, now); err == nil {
		t.Fatal("same userID must fail")
	}
	if _, err := ApproveSwitchOrder(db, sw1.ID, []uint{1}, "  ALICE ", 302, now); err == nil {
		t.Fatal("case-insensitive same name must fail")
	}

	// 异人核准切备 -> 切备单保供执行中，水源推进至备源保供中，且保留锁源基线
	gotSW, err := ApproveSwitchOrder(db, sw1.ID, []uint{1}, "Bob", 302, now)
	if err != nil {
		t.Fatal(err)
	}
	if gotSW.Status != StatusSwitchActive {
		t.Fatalf("switch status=%s, want %s", gotSW.Status, StatusSwitchActive)
	}
	var gotSrc RuralSource
	_ = db.First(&gotSrc, src.ID).Error
	if gotSrc.Status != StatusSourceBackup || gotSrc.LastLockID != lockPat.ID || gotSrc.LastLocker != "LockerA" || gotSrc.LastLockAt == nil || !gotSrc.LastLockAt.UTC().Equal(tLock) {
		t.Fatalf("backup switch approval broke source lock baseline: %+v", gotSrc)
	}

	// 终止归档：同人拒绝，异人成功并回退水源至异常停取切备（绝非正常取水）
	if _, err := FinishSwitchOrder(db, sw1.ID, []uint{1}, " alice ", 305, "", now); err == nil {
		t.Fatal("same creator name finish must fail")
	}
	finSW, err := FinishSwitchOrder(db, sw1.ID, []uint{1}, "Charlie", 303, "阶段保供结束", now)
	if err != nil {
		t.Fatal(err)
	}
	if finSW.Status != StatusSwitchFinished {
		t.Fatalf("finished switch status=%s, want %s", finSW.Status, StatusSwitchFinished)
	}
	_ = db.First(&gotSrc, src.ID).Error
	if gotSrc.Status != StatusSourceStopped {
		t.Fatalf("finishing last backup switch should revert source to %s, got %s", StatusSourceStopped, gotSrc.Status)
	}

	// 驳回测试：再发起新切备单并异人驳回
	sw3 := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-03",
		BackupMode: BackupModeTruck, SupplyM3Day: 200,
		Creator: "Alice", CreatorUserID: 301,
	}
	if err := CreateSwitchOrder(db, &sw3, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := RejectSwitchOrder(db, sw3.ID, []uint{1}, "Alice", 301, "自驳", now); err == nil {
		t.Fatal("creator cannot reject own switch")
	}
	rejSW, err := RejectSwitchOrder(db, sw3.ID, []uint{1}, "Bob", 302, "水量不足", now)
	if err != nil {
		t.Fatal(err)
	}
	if rejSW.Status != StatusSwitchRejected {
		t.Fatalf("rejected switch status=%s, want %s", rejSW.Status, StatusSwitchRejected)
	}
}

func TestResumeHardGatesThreePartyDualSignAndAutoFinishSwitch(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	src := seedSource(t, db, 1, "SRC-RESUME")

	// 正常取水禁止提交复取单
	badRes := SourceResumeReq{
		PlantID: 1, SourceID: src.ID, ReqNo: "RES-NORMAL",
		Creator: "ApplicantA", CreatorUserID: 403,
	}
	if err := CreateResumeReq(db, &badRes, []uint{1}); err == nil {
		t.Fatal("normal source must reject resume req")
	}

	// T-50m: 红牌锁源（Locker1）
	tLock1 := now.Add(-50 * time.Minute)
	lock1 := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-L1",
		FenceIntact: true, TurbidityNtu: 15.2, Nh3nMgL: 0.2,
		PatrolledAt: &tLock1, Inspector: "LockerOne", InspectorUserID: 401,
	}
	if err := CreatePatrol(db, &lock1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 核准一张保供执行中的切备单，并再发起一张待审批切备单
	swActive := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-ACT-1",
		BackupMode: BackupModeInterconnect, SupplyM3Day: 900,
		Creator: "Dispatcher", CreatorUserID: 410,
	}
	if err := CreateSwitchOrder(db, &swActive, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveSwitchOrder(db, swActive.ID, []uint{1}, "Boss", 411, now); err != nil {
		t.Fatal(err)
	}
	swPending := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-PEND-1",
		BackupMode: BackupModeTruck, SupplyM3Day: 200,
		Creator: "Dispatcher", CreatorUserID: 410,
	}
	if err := CreateSwitchOrder(db, &swPending, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// T-30m: 第一次合格复检
	tPass1 := now.Add(-30 * time.Minute)
	pass1 := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-P1",
		FenceIntact: true, TurbidityNtu: 4.5, Nh3nMgL: 0.18,
		PatrolledAt: &tPass1, Inspector: "InspectorOne", InspectorUserID: 402,
	}
	if err := CreatePatrol(db, &pass1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 提交复取申请单并验证重复待审批复取单拦截
	resReq := SourceResumeReq{
		PlantID: 1, SourceID: src.ID, ReqNo: "RES-01", RetestPatrolID: pass1.ID,
		Remark: "第一次复检合格申请复取", Creator: "ApplicantA", CreatorUserID: 403,
	}
	if err := CreateResumeReq(db, &resReq, []uint{1}); err != nil {
		t.Fatal(err)
	}
	resDup := SourceResumeReq{
		PlantID: 1, SourceID: src.ID, ReqNo: "RES-02",
		Creator: "OtherUser", CreatorUserID: 404,
	}
	if err := CreateResumeReq(db, &resDup, []uint{1}); err == nil {
		t.Fatal("duplicate pending resume req must fail")
	}

	// 硬门禁 A：存在待审批切备单时拦截复取
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ApproverZ", 499, now); err == nil {
		t.Fatal("pending backup switch order must block resume approval")
	}

	// 驳回待审批切备单，保留保供执行中切备单
	if _, err := RejectSwitchOrder(db, swPending.ID, []uint{1}, "Boss", 411, "取消多余切备", now); err != nil {
		t.Fatal(err)
	}

	// 硬门禁 B：复检合格后再次超标（T-20m），旧复检单 pass1 必须失效，拦截复取！
	tLock2 := now.Add(-20 * time.Minute)
	lock2 := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-L2-REFAIL",
		FenceIntact: true, TurbidityNtu: 12.8, Nh3nMgL: 0.25,
		PatrolledAt: &tLock2, Inspector: "LockerTwo", InspectorUserID: 405,
	}
	if err := CreatePatrol(db, &lock2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ApproverZ", 499, now); err == nil {
		t.Fatal("subsequent abnormal patrol after passing retest must block resume approval")
	}

	// T-10m: 二次锁源后的最新合规复检（InspectorTwo）
	tPass2 := now.Add(-10 * time.Minute)
	pass2 := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-P2-LATEST",
		FenceIntact: true, TurbidityNtu: 3.1, Nh3nMgL: 0.15,
		PatrolledAt: &tPass2, Inspector: "InspectorTwo", InspectorUserID: 406,
	}
	if err := CreatePatrol(db, &pass2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 硬门禁 C：严格三方异人双签校验（uid==0、同申请人、同锁源人、同最新复检人，含 trim+忽略大小写）
	blockedApprovers := []struct {
		name string
		uid  uint
		desc string
	}{
		{"ApproverZ", 0, "uid==0"},
		{"OtherName", 403, "same creator uid"},
		{"  applicanta ", 499, "same creator name case-insensitive"},
		{"OtherName", 405, "same last locker uid"},
		{" LOCKERTWO ", 499, "same last locker name case-insensitive"},
		{"OtherName", 406, "same latest inspector uid"},
		{" inspectortwo ", 499, "same latest inspector name case-insensitive"},
	}
	for _, tc := range blockedApprovers {
		if _, err := ApproveResumeReq(db, resReq.ID, []uint{1}, tc.name, tc.uid, now); err == nil {
			t.Fatalf("three-party dual-sign should block %s", tc.desc)
		}
	}

	// 合法第四方核准复取：复取单置已核准复取并更新 retestPatrolId=pass2.ID，保供执行中切备单原子置已终止归档，水源恢复正常取水
	approved, err := ApproveResumeReq(db, resReq.ID, []uint{1}, "ApproverZ", 499, now)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != StatusResumeApproved || approved.RetestPatrolID != pass2.ID || approved.ApproverUserID != 499 {
		t.Fatalf("unexpected approved resume: %+v", approved)
	}

	var gotSW BackupSwitchOrder
	_ = db.First(&gotSW, swActive.ID).Error
	if gotSW.Status != StatusSwitchFinished {
		t.Fatalf("active backup switch should auto-finish on resume approve, got %s", gotSW.Status)
	}

	var gotSrc RuralSource
	_ = db.First(&gotSrc, src.ID).Error
	if gotSrc.Status != StatusSourceNormal {
		t.Fatalf("source status=%s, want %s", gotSrc.Status, StatusSourceNormal)
	}
}

func TestHTTPWriteAfterReadIgnoresInvalidQueryAndDuplicate409AndDTO(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "中心水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 501}, Username: "u1", Name: "巡查甲"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 502}, Username: "u2", Name: "申请乙"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 503}, Username: "u3", Name: "复检丙"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 504}, Username: "u4", Name: "审批丁"}).Error

	curUID := uint(501)
	r := setupRouter(db, func(*gin.Context) *mw.Scope {
		return &mw.Scope{UserID: curUID, Role: "operator", PlantIDs: []uint{1}}
	})

	// 1. DTO 防伪造 + 唯一键 409
	w := doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/sources", map[string]any{
		"id": 9999, "plantId": 1, "sourceCode": "RS-HTTP-01", "sourceName": "山溪取水口",
		"sourceType": SourceTypeStream, "designM3Day": 600, "backupSourceName": "备井",
		"status": StatusSourceStopped, "lastLockId": 888, "creator": "伪造人",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST sources status=%d body=%s", w.Code, w.Body.String())
	}
	var src RuralSource
	_ = db.Where("source_code = ?", "RS-HTTP-01").First(&src).Error
	if src.ID == 9999 || src.Status != StatusSourceNormal || src.LastLockID != 0 || src.Creator != "巡查甲" {
		t.Fatalf("forged source fields leaked: %+v", src)
	}

	// 重复编码返回 409 Conflict
	w = doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/sources", map[string]any{
		"plantId": 1, "sourceCode": "RS-HTTP-01", "sourceType": SourceTypeStream,
		"designM3Day": 600, "backupSourceName": "备井",
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate sourceCode expected 409, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 巡查伪造 abnormal=false 仍被服务端判为异常并锁源
	tLock := time.Now().UTC().Add(-15 * time.Minute).Format(time.RFC3339)
	w = doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/patrols", map[string]any{
		"plantId": 1, "sourceId": src.ID, "patrolNo": "PAT-HTTP-1",
		"fenceIntact": false, "turbidityNtu": 12.5, "nh3nMgL": 0.2,
		"abnormal": false, "patrolledAt": tLock, "inspector": "伪造人",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST patrols status=%d body=%s", w.Code, w.Body.String())
	}
	var patFail SourcePatrol
	_ = db.Where("patrol_no = ?", "PAT-HTTP-1").First(&patFail).Error
	if !patFail.Abnormal || patFail.Inspector != "巡查甲" || patFail.InspectorUserID != 501 {
		t.Fatalf("forged patrol fields leaked: %+v", patFail)
	}

	// 3. 切备单带 ?plantId=abc 执行 approve / finish 均成功返回 200（写后回读不调 h.query）
	curUID = 502
	w = doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/switches", map[string]any{
		"plantId": 1, "sourceId": src.ID, "switchNo": "SW-HTTP-1",
		"backupMode": BackupModeWell, "supplyM3Day": 450,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST switches status=%d body=%s", w.Code, w.Body.String())
	}
	var sw BackupSwitchOrder
	_ = db.Where("switch_no = ?", "SW-HTTP-1").First(&sw).Error

	curUID = 504
	w = doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-rural-source/switches/%d/approve?plantId=abc", sw.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve switch with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	w = doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-rural-source/switches/%d/finish?plantId=abc", sw.ID), map[string]any{"remark": "完成归档"})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT finish switch with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 4. 合格复检 + 复取申请 + 带 ?plantId=abc 核准复取返回 200
	curUID = 503
	tRetest := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	w = doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/patrols", map[string]any{
		"plantId": 1, "sourceId": src.ID, "patrolNo": "PAT-HTTP-2",
		"fenceIntact": true, "turbidityNtu": 3.0, "nh3nMgL": 0.15,
		"patrolledAt": tRetest,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST retest patrol status=%d body=%s", w.Code, w.Body.String())
	}
	var patPass SourcePatrol
	_ = db.Where("patrol_no = ?", "PAT-HTTP-2").First(&patPass).Error

	curUID = 502
	w = doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/resumes", map[string]any{
		"plantId": 1, "sourceId": src.ID, "reqNo": "RES-HTTP-1", "retestPatrolId": patPass.ID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST resumes status=%d body=%s", w.Code, w.Body.String())
	}
	var resReq SourceResumeReq
	_ = db.Where("req_no = ?", "RES-HTTP-1").First(&resReq).Error

	curUID = 504
	w = doJSONReq(r, http.MethodPut, fmt.Sprintf("/biz/t85-rural-source/resumes/%d/approve?plantId=abc", resReq.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approve resume with ?plantId=abc expected 200, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestConcurrentApproveResumeOnlyOneSucceeds(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	src := seedSource(t, db, 1, "SRC-CONC")

	tLock := now.Add(-20 * time.Minute)
	lockPat := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-CONC-L",
		FenceIntact: true, TurbidityNtu: 16.0, Nh3nMgL: 0.3,
		PatrolledAt: &tLock, Inspector: "锁源甲", InspectorUserID: 601,
	}
	if err := CreatePatrol(db, &lockPat, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	sw := BackupSwitchOrder{
		PlantID: 1, SourceID: src.ID, SwitchNo: "SW-CONC-1",
		BackupMode: BackupModeWell, SupplyM3Day: 700,
		Creator: "调度员", CreatorUserID: 602,
	}
	if err := CreateSwitchOrder(db, &sw, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveSwitchOrder(db, sw.ID, []uint{1}, "值班长", 603, now); err != nil {
		t.Fatal(err)
	}
	tPass := now.Add(-5 * time.Minute)
	passPat := SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "PAT-CONC-P",
		FenceIntact: true, TurbidityNtu: 2.5, Nh3nMgL: 0.12,
		PatrolledAt: &tPass, Inspector: "复检乙", InspectorUserID: 604,
	}
	if err := CreatePatrol(db, &passPat, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	req := SourceResumeReq{
		PlantID: 1, SourceID: src.ID, ReqNo: "RES-CONC-1", RetestPatrolID: passPat.ID,
		Creator: "申请丙", CreatorUserID: 605,
	}
	if err := CreateResumeReq(db, &req, []uint{1}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := ApproveResumeReq(db, req.ID, []uint{1}, fmt.Sprintf("审批员%d", idx), uint(620+idx), now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent resume approvals=%d, want 1", okCount)
	}
	var gotSrc RuralSource
	_ = db.First(&gotSrc, src.ID).Error
	if gotSrc.Status != StatusSourceNormal {
		t.Fatalf("source status=%s, want %s", gotSrc.Status, StatusSourceNormal)
	}
	var gotSW BackupSwitchOrder
	_ = db.First(&gotSW, sw.ID).Error
	if gotSW.Status != StatusSwitchFinished {
		t.Fatalf("switch status=%s, want %s", gotSW.Status, StatusSwitchFinished)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	// 使用非连续水厂 ID 验证唯一单号编入 p.ID 且幂等不冲突
	if err := db.Create(&model.Plant{Base: model.Base{ID: 11}, OrgID: 1, Name: "青山农水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 23}, OrgID: 2, Name: "翠峰农水厂"}).Error; err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("PolishDemoData round %d failed: %v", i+1, err)
		}
	}

	for _, item := range []struct {
		m any
		n int64
	}{
		{&RuralSource{}, 6},
		{&SourcePatrol{}, 8},
		{&BackupSwitchOrder{}, 4},
		{&SourceResumeReq{}, 2},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 验证单号包含 p.ID 且待审批复取单具备完整锁源与复检基线，可被独立审批人直接核准
	var p11Resume SourceResumeReq
	if err := db.Where("req_no = ?", "RS-RES-P11-01").First(&p11Resume).Error; err != nil {
		t.Fatalf("expected RS-RES-P11-01 demo resume: %v", err)
	}
	if _, err := ApproveResumeReq(db, p11Resume.ID, []uint{11}, "县农水中心主任", 9999, time.Now().UTC()); err != nil {
		t.Fatalf("demo resume should be approvable by independent approver: %v", err)
	}

	// 验证 uidBase 按真实 p.ID 派生且两厂站互不相同
	var s11, s23 RuralSource
	if err := db.Where("source_code = ?", "RS-SRC-P11-01").First(&s11).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("source_code = ?", "RS-SRC-P23-01").First(&s23).Error; err != nil {
		t.Fatal(err)
	}
	if s11.CreatorUserID != 10000+11*20+1 || s23.CreatorUserID != 10000+23*20+1 {
		t.Fatalf("expected uidBase derived from real p.ID, got p11=%d p23=%d", s11.CreatorUserID, s23.CreatorUserID)
	}
}

func TestAuditRegressionPtrFieldsLockingRunesLimitsAndSameActor(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 801}, Username: "u801", Name: "审计甲"}).Error
	now := time.Now().UTC().Truncate(time.Second)

	// 1. sameActor 双侧/单侧 uid==0 fail-closed
	if !sameActor(0, 0, "A", "B") || !sameActor(0, 1, "A", "B") || !sameActor(1, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when either uid == 0")
	}
	if sameActor(1, 2, "A", "B") {
		t.Fatal("different actors must return false")
	}

	// 2. HTTP 缺省 turbidityNtu / nh3nMgL 返 400，显式传 0 返 200
	src := seedSource(t, db, 1, "SRC-AUD-PTR")
	r := setupRouter(db, func(*gin.Context) *mw.Scope {
		return &mw.Scope{UserID: 801, Role: "operator", PlantIDs: []uint{1}}
	})
	if w := doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/patrols", map[string]any{
		"plantId": 1, "sourceId": src.ID, "patrolNo": "P-MISS-TURB", "fenceIntact": true, "nh3nMgL": 0,
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("missing turbidityNtu expected 400, got %d body=%s", w.Code, w.Body.String())
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/patrols", map[string]any{
		"plantId": 1, "sourceId": src.ID, "patrolNo": "P-MISS-NH3", "fenceIntact": true, "turbidityNtu": 0,
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("missing nh3nMgL expected 400, got %d body=%s", w.Code, w.Body.String())
	}
	if w := doJSONReq(r, http.MethodPost, "/biz/t85-rural-source/patrols", map[string]any{
		"plantId": 1, "sourceId": src.ID, "patrolNo": "P-ZERO-OK", "fenceIntact": true, "turbidityNtu": 0, "nh3nMgL": 0,
	}); w.Code != http.StatusOK {
		t.Fatalf("explicit zero patrol expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 3. 数值业务上限校验
	if err := CreateSource(db, &RuralSource{
		PlantID: 1, SourceCode: "SRC-BIG", SourceType: SourceTypeStream, DesignM3Day: MaxDesignM3Day + 1,
		BackupSourceName: "备井", Creator: "甲", CreatorUserID: 801,
	}, []uint{1}); err == nil {
		t.Fatal("designM3Day > MaxDesignM3Day must fail")
	}
	if err := CreatePatrol(db, &SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "P-BIG-T", FenceIntact: true,
		TurbidityNtu: MaxTurbidityNtuLimit + 1, Nh3nMgL: 0.1, Inspector: "甲", InspectorUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("turbidity > limit must fail")
	}
	if err := CreatePatrol(db, &SourcePatrol{
		PlantID: 1, SourceID: src.ID, PatrolNo: "P-BIG-N", FenceIntact: true,
		TurbidityNtu: 1, Nh3nMgL: MaxNh3nMgLLimit + 1, Inspector: "甲", InspectorUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("nh3n > limit must fail")
	}

	// 4. 中文满字长放行，超长返 400（覆盖 64 / 128 / 255 字符上限）
	cn64 := strings.Repeat("水", 64)
	cn65 := strings.Repeat("水", 65)
	cn128 := strings.Repeat("源", 128)
	cn129 := strings.Repeat("源", 129)
	cn255 := strings.Repeat("备", 255)
	cn256 := strings.Repeat("备", 256)

	srcCN := RuralSource{
		PlantID: 1, SourceCode: cn64, SourceName: cn128, SourceType: SourceTypeWell,
		DesignM3Day: 500, BackupSourceName: cn128, Creator: cn64, CreatorUserID: 801,
	}
	if err := CreateSource(db, &srcCN, []uint{1}); err != nil {
		t.Fatalf("exact max Chinese rune lengths should pass: %v", err)
	}
	if err := CreateSource(db, &RuralSource{
		PlantID: 1, SourceCode: cn65, SourceName: "名", SourceType: SourceTypeWell,
		DesignM3Day: 500, BackupSourceName: "备", Creator: "甲", CreatorUserID: 801,
	}, []uint{1}); err == nil {
		t.Fatal("65-rune sourceCode must fail")
	}
	if err := CreateSource(db, &RuralSource{
		PlantID: 1, SourceCode: "SRC-129", SourceName: cn129, SourceType: SourceTypeWell,
		DesignM3Day: 500, BackupSourceName: "备", Creator: "甲", CreatorUserID: 801,
	}, []uint{1}); err == nil {
		t.Fatal("129-rune sourceName must fail")
	}
	if err := CreatePatrol(db, &SourcePatrol{
		PlantID: 1, SourceID: srcCN.ID, PatrolNo: "P-REM-256", FenceIntact: false,
		TurbidityNtu: 12, Nh3nMgL: 0.2, Remark: cn256, Inspector: "甲", InspectorUserID: 801,
	}, []uint{1}, now); err == nil {
		t.Fatal("256-rune remark must fail")
	}
	lockPat := SourcePatrol{
		PlantID: 1, SourceID: srcCN.ID, PatrolNo: cn64, FenceIntact: false,
		TurbidityNtu: 12, Nh3nMgL: 0.2, Remark: cn255, Inspector: cn64, InspectorUserID: 801,
	}
	if err := CreatePatrol(db, &lockPat, []uint{1}, now); err != nil {
		t.Fatalf("255-rune remark & 64-rune patrolNo should pass: %v", err)
	}

	// 5. 事务外预查 + FOR UPDATE 门禁：多张保供单交替核准与终结，确保主水源与在途保供单状态严丝合缝
	if err := CreateSwitchOrder(db, &BackupSwitchOrder{
		PlantID: 1, SourceID: srcCN.ID, SwitchNo: "SW-BIG", BackupMode: BackupModeWell,
		SupplyM3Day: MaxSupplyM3Day + 1, Creator: "调度甲", CreatorUserID: 802,
	}, []uint{1}); err == nil {
		t.Fatal("supplyM3Day > MaxSupplyM3Day must fail")
	}
	sw1 := BackupSwitchOrder{
		PlantID: 1, SourceID: srcCN.ID, SwitchNo: "SW-GATE-1", BackupMode: BackupModeWell,
		SupplyM3Day: 300, Remark: cn255, Creator: "调度甲", CreatorUserID: 802,
	}
	if err := CreateSwitchOrder(db, &sw1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveSwitchOrder(db, sw1.ID, []uint{1}, cn65, 803, now); err == nil {
		t.Fatal("65-rune switch approver must fail")
	}
	if _, err := ApproveSwitchOrder(db, sw1.ID, []uint{1}, cn64, 803, now); err != nil {
		t.Fatalf("64-rune switch approver should pass: %v", err)
	}

	sw2 := BackupSwitchOrder{
		PlantID: 1, SourceID: srcCN.ID, SwitchNo: "SW-GATE-2", BackupMode: BackupModeTruck,
		SupplyM3Day: 200, Creator: "调度甲", CreatorUserID: 802,
	}
	if err := CreateSwitchOrder(db, &sw2, []uint{1}); err != nil {
		t.Fatal(err)
	}
	// 并发执行 FinishSwitchOrder(sw1) 与 ApproveSwitchOrder(sw2)，结束后必存在 sw2 保供执行中且水源仍为备源保供中
	var wg sync.WaitGroup
	wg.Add(2)
	var errFin, errApp error
	go func() {
		defer wg.Done()
		_, errFin = FinishSwitchOrder(db, sw1.ID, []uint{1}, "归档员", 804, "归档sw1", now)
	}()
	go func() {
		defer wg.Done()
		_, errApp = ApproveSwitchOrder(db, sw2.ID, []uint{1}, "审批员", 805, now)
	}()
	wg.Wait()
	if errFin != nil || errApp != nil {
		t.Fatalf("concurrent finish/approve failed: errFin=%v errApp=%v", errFin, errApp)
	}
	var gotSrc RuralSource
	if err := db.First(&gotSrc, srcCN.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSrc.Status != StatusSourceBackup {
		t.Fatalf("source must remain %s while sw2 is active, got %s", StatusSourceBackup, gotSrc.Status)
	}
	// 终结最后一张在途单 sw2 -> 水源回退为异常停取切备
	if _, err := FinishSwitchOrder(db, sw2.ID, []uint{1}, "归档员", 804, "归档sw2", now); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&gotSrc, srcCN.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSrc.Status != StatusSourceStopped {
		t.Fatalf("source must revert to %s after last active switch finishes, got %s", StatusSourceStopped, gotSrc.Status)
	}
}
