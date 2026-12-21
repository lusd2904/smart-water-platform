package hsefire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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

func seedZone(t *testing.T, db *gorm.DB, plantID uint, code, status string) FireZone {
	t.Helper()
	z := FireZone{
		PlantID:      plantID,
		ZoneCode:     code,
		ZoneName:     "重点防火区-" + code,
		RiskLevel:    RiskLevelA,
		HydrantCount: 4,
		Status:       status,
	}
	if err := db.Create(&z).Error; err != nil {
		t.Fatal(err)
	}
	return z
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
	Register(r.Group("/biz/t81-hse-fire"), db)
	return r
}

func TestPlantScopeIsolationAndEmptyScopeBehavior(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一水厂"}).Error
	_ = db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "二水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 101}, Username: "op1", Name: "操作员甲"}).Error

	z1 := seedZone(t, db, 1, "ZN-P1", ZoneStatusNormal)
	z2 := seedZone(t, db, 2, "ZN-P2", ZoneStatusNormal)

	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	// 1. 非 admin 空范围：查询返回 200 空集，写接口一律返回 403
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: nil}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t81-hse-fire/zones", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("empty scope GET zones status=%d body=%s", w.Code, w.Body.String())
	}
	var listResp struct {
		Code int `json:"code"`
		Data struct {
			List []FireZone `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 0 {
		t.Fatalf("empty scope should return empty list, got %d", len(listResp.Data.List))
	}

	// 非 admin 空范围 POST /zones 必须返回 403
	body, _ := json.Marshal(map[string]any{
		"plantId": 1, "zoneCode": "ZN-EMPTY", "zoneName": "测试区", "riskLevel": "甲类", "hydrantCount": 2,
	})
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/biz/t81-hse-fire/zones", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("empty scope POST zones expected 403, got %d body=%s", w.Code, w.Body.String())
	}

	// 非 admin 空范围 PUT /hotworks/1/approve 必须返回 403
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/biz/t81-hse-fire/hotworks/1/approve", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("empty scope PUT approve expected 403, got %d", w.Code)
	}

	// 2. 厂站 1 用户只能看到厂站 1 数据，显式查 plantId=2 返回 403
	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{1}}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t81-hse-fire/zones", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("plant 1 GET zones status=%d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 1 || listResp.Data.List[0].ID != z1.ID {
		t.Fatalf("expected only plant 1 zone, got %+v", listResp.Data.List)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t81-hse-fire/zones?plantId=2", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross plant query expected 403, got %d", w.Code)
	}

	// 跨厂站关联 ZoneID 巡检与动火必须被拒绝
	crossChk := FireEquipCheck{
		PlantID: 1, ZoneID: z2.ID, CheckNo: "CHK-CROSS",
		PressureMpa: 0.2, ExtinguisherOk: true, AlarmLinked: true,
		Inspector: "操作员甲", InspectorUserID: 101,
	}
	if err := CreateCheck(db, &crossChk, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("cross plant zone check should fail")
	}
	crossHW := HotWorkGate{
		PlantID: 1, ZoneID: z2.ID, PermitNo: "HW-CROSS",
		WorkDesc: "焊接", GasCleared: true, FireWatchName: "看火人",
		Applicant: "操作员甲", ApplicantUserID: 101,
	}
	if err := CreateHotWork(db, &crossHW, []uint{1}); err == nil {
		t.Fatal("cross plant hot work should fail")
	}

	// 3. admin 空 PlantIDs 返回全量厂站数据
	curScope = &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/biz/t81-hse-fire/zones", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET zones status=%d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.List) != 2 {
		t.Fatalf("admin should see 2 zones, got %d", len(listResp.Data.List))
	}
}

func TestZoneValidationAndDefectAutoLock(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 防火区参数校验
	badCount := FireZone{PlantID: 1, ZoneCode: "Z-BAD-1", ZoneName: "测试", RiskLevel: RiskLevelA, HydrantCount: 0}
	if err := CreateZone(db, &badCount, []uint{1}); err == nil {
		t.Fatal("hydrantCount <= 0 should fail")
	}
	badRisk := FireZone{PlantID: 1, ZoneCode: "Z-BAD-2", ZoneName: "测试", RiskLevel: "丁类", HydrantCount: 2}
	if err := CreateZone(db, &badRisk, []uint{1}); err == nil {
		t.Fatal("invalid risk level should fail")
	}

	// 即使客户端尝试传入缺陷禁动火，CreateZone 必须强制为正常受控
	z1 := FireZone{PlantID: 1, ZoneCode: "Z-OK-1", ZoneName: "加氯间", RiskLevel: RiskLevelA, HydrantCount: 3, Status: ZoneStatusLocked}
	if err := CreateZone(db, &z1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	if z1.Status != ZoneStatusNormal {
		t.Fatalf("zone initial status=%s, want %s", z1.Status, ZoneStatusNormal)
	}

	// 边界合格巡检：静压 == 0.15 MPa 且器材完好、报警联动正常 -> Passed=true 且不锁区
	t0 := now.Add(-30 * time.Minute)
	cPass := FireEquipCheck{
		PlantID: 1, ZoneID: z1.ID, CheckNo: "CHK-BORDER-PASS",
		PressureMpa: 0.15, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &t0, Inspector: "巡检员甲", InspectorUserID: 201,
	}
	if err := CreateCheck(db, &cPass, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if !cPass.Passed {
		t.Fatal("pressure=0.15 with extinguisherOk and alarmLinked should pass")
	}
	var gotZone FireZone
	_ = db.First(&gotZone, z1.ID).Error
	if gotZone.Status != ZoneStatusNormal {
		t.Fatalf("passing check should keep zone normal, got %s", gotZone.Status)
	}

	// 水压不足 (< 0.15 MPa) 自动红牌锁区
	t1 := now.Add(-20 * time.Minute)
	cLowP := FireEquipCheck{
		PlantID: 1, ZoneID: z1.ID, CheckNo: "CHK-LOW-P",
		PressureMpa: 0.14, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &t1, Inspector: "巡检员甲", InspectorUserID: 201,
	}
	if err := CreateCheck(db, &cLowP, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if cLowP.Passed {
		t.Fatal("pressure=0.14 must fail")
	}
	_ = db.First(&gotZone, z1.ID).Error
	if gotZone.Status != ZoneStatusLocked || gotZone.LastLockID != cLowP.ID {
		t.Fatalf("expected zone locked at check %d, got status=%s lastLockID=%d", cLowP.ID, gotZone.Status, gotZone.LastLockID)
	}

	// 报警未联动同样自动锁区并单调推进 LastLockID / LastLockAt
	z2 := seedZone(t, db, 1, "Z-OK-2", ZoneStatusNormal)
	t2 := now.Add(-15 * time.Minute)
	cNoAlarm := FireEquipCheck{
		PlantID: 1, ZoneID: z2.ID, CheckNo: "CHK-NO-ALARM",
		PressureMpa: 0.30, ExtinguisherOk: true, AlarmLinked: false,
		CheckedAt: &t2, Inspector: "巡检员乙", InspectorUserID: 202,
	}
	if err := CreateCheck(db, &cNoAlarm, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if cNoAlarm.Passed {
		t.Fatal("alarmLinked=false must fail")
	}
	var gotZone2 FireZone
	if err := db.First(&gotZone2, z2.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotZone2.Status != ZoneStatusLocked || gotZone2.LastLockID != cNoAlarm.ID {
		t.Fatalf("alarm defect should lock zone, got %+v", gotZone2)
	}

	// 已停用防火区禁止录入巡检
	zDisabled := seedZone(t, db, 1, "Z-DIS", ZoneStatusDisabled)
	cDis := FireEquipCheck{
		PlantID: 1, ZoneID: zDisabled.ID, CheckNo: "CHK-DIS",
		PressureMpa: 0.25, ExtinguisherOk: true, AlarmLinked: true,
		Inspector: "巡检员甲", InspectorUserID: 201,
	}
	if err := CreateCheck(db, &cDis, []uint{1}, now); err == nil {
		t.Fatal("disabled zone should reject check")
	}
}

func TestHotWorkGateLockAndDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	z := seedZone(t, db, 1, "Z-HW", ZoneStatusNormal)

	// 气体检测未合格禁止申请
	hwNoGas := HotWorkGate{
		PlantID: 1, ZoneID: z.ID, PermitNo: "HW-NOGAS",
		WorkDesc: "补焊", GasCleared: false, FireWatchName: "看火人王",
		Applicant: "Alice", ApplicantUserID: 301,
	}
	if err := CreateHotWork(db, &hwNoGas, []uint{1}); err == nil {
		t.Fatal("gasCleared=false should be rejected")
	}

	// 正常受控时申请两张动火票
	hw1 := HotWorkGate{
		PlantID: 1, ZoneID: z.ID, PermitNo: "HW-1",
		WorkDesc: "管道焊接", GasCleared: true, FireWatchName: "看火人王",
		Applicant: "Alice", ApplicantUserID: 301,
	}
	if err := CreateHotWork(db, &hw1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	hw2 := HotWorkGate{
		PlantID: 1, ZoneID: z.ID, PermitNo: "HW-2",
		WorkDesc: "平台切割", GasCleared: true, FireWatchName: "看火人李",
		Applicant: "Alice", ApplicantUserID: 301,
	}
	if err := CreateHotWork(db, &hw2, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 审批异人校验：UID==0、同UID、忽略大小写与空白同名均必须被阻断
	if err := ApproveHotWork(db, hw1.ID, []uint{1}, "Bob", 0, now); err == nil {
		t.Fatal("approverUserID=0 must fail")
	}
	if err := ApproveHotWork(db, hw1.ID, []uint{1}, "Bob", 301, now); err == nil {
		t.Fatal("same userID must fail")
	}
	if err := ApproveHotWork(db, hw1.ID, []uint{1}, "  alice ", 302, now); err == nil {
		t.Fatal("case-insensitive same name must fail")
	}

	// 正常异人批准 hw1，并测试完工关闭
	if err := ApproveHotWork(db, hw1.ID, []uint{1}, "Bob", 302, now); err != nil {
		t.Fatal(err)
	}
	if err := CloseHotWork(db, hw1.ID, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 触发巡检不合格红牌锁区 -> 锁区后既禁止新建动火申请，也禁止批准已提交的待双签动火票 hw2
	lockTime := now.Add(-5 * time.Minute)
	failChk := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-LOCK-HW",
		PressureMpa: 0.10, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &lockTime, Inspector: "巡检员", InspectorUserID: 303,
	}
	if err := CreateCheck(db, &failChk, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	hwBlocked := HotWorkGate{
		PlantID: 1, ZoneID: z.ID, PermitNo: "HW-LOCKED-NEW",
		WorkDesc: "锁区新建", GasCleared: true, FireWatchName: "看火人王",
		Applicant: "Alice", ApplicantUserID: 301,
	}
	if err := CreateHotWork(db, &hwBlocked, []uint{1}); err == nil {
		t.Fatal("locked zone must reject new hot work")
	}
	if err := ApproveHotWork(db, hw2.ID, []uint{1}, "Bob", 302, now); err == nil {
		t.Fatal("locked zone must reject approving pending hot work")
	}
}

func TestUnlockPreLockCheckSecondLockAndThreePartyDualSign(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	z := seedZone(t, db, 1, "Z-ULK", ZoneStatusNormal)

	// 正常状态下不能提交解禁申请
	preUlk := FireDefectClose{
		PlantID: 1, ZoneID: z.ID, UnlockNo: "ULK-NORMAL",
		RectifyDetail: "无需解禁", Applicant: "整改员", ApplicantUserID: 401,
	}
	if err := CreateUnlock(db, &preUlk, []uint{1}); err == nil {
		t.Fatal("normal zone should reject unlock request")
	}

	// T-40m: 锁前旧合格检查（绝不能用于锁后解禁）
	tPre := now.Add(-40 * time.Minute)
	oldPass := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-PRE-PASS",
		PressureMpa: 0.25, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &tPre, Inspector: "老巡检", InspectorUserID: 400,
	}
	if err := CreateCheck(db, &oldPass, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// T-30m: 第一次锁区
	tLock1 := now.Add(-30 * time.Minute)
	lock1 := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-LOCK-1",
		PressureMpa: 0.12, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &tLock1, Inspector: "巡检甲", InspectorUserID: 402,
	}
	if err := CreateCheck(db, &lock1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	ulk := FireDefectClose{
		PlantID: 1, ZoneID: z.ID, UnlockNo: "ULK-1",
		RectifyDetail: "更换稳压泵阀门并恢复报警联动", Applicant: "Rectifier", ApplicantUserID: 403,
	}
	if err := CreateUnlock(db, &ulk, []uint{1}); err != nil {
		t.Fatal(err)
	}

	// 只有锁前旧合格检查，解禁审批必须拦截
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Approver", 409, now); err == nil {
		t.Fatal("pre-lock passing check must not satisfy unlock gate")
	}

	// T-20m: 第一次锁后合格复检
	tPass1 := now.Add(-20 * time.Minute)
	pass1 := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-PASS-1",
		PressureMpa: 0.22, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &tPass1, Inspector: "InspectorA", InspectorUserID: 404,
	}
	if err := CreateCheck(db, &pass1, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// T-10m: 尚未解禁前再次巡检不合格触发二次锁区 -> 第一次合格复检失效，必须拦截解禁
	tLock2 := now.Add(-10 * time.Minute)
	lock2 := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-LOCK-2",
		PressureMpa: 0.20, ExtinguisherOk: false, AlarmLinked: true,
		CheckedAt: &tLock2, Inspector: "巡检乙", InspectorUserID: 405,
	}
	if err := CreateCheck(db, &lock2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Approver", 409, now); err == nil {
		t.Fatal("second lock must invalidate prior passing check")
	}

	// T-5m: 二次锁区后的最新合格复检
	tPass2 := now.Add(-5 * time.Minute)
	pass2 := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-PASS-2",
		PressureMpa: 0.24, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &tPass2, Inspector: "RecheckerB", InspectorUserID: 406,
	}
	if err := CreateCheck(db, &pass2, []uint{1}, now); err != nil {
		t.Fatal(err)
	}

	// 异人双签阻断：UID==0 / 同申请人UID或同名大小写 / 同最新复检人UID或同名大小写
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Approver", 0, now); err == nil {
		t.Fatal("approverUserID=0 must fail")
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Other", 403, now); err == nil {
		t.Fatal("same applicant userID must fail")
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, " rectifier ", 409, now); err == nil {
		t.Fatal("case-insensitive same applicant name must fail")
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "Other", 406, now); err == nil {
		t.Fatal("same inspector userID must fail")
	}
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, " RECHECKERB ", 409, now); err == nil {
		t.Fatal("case-insensitive same inspector name must fail")
	}

	// 合法三方异人审批成功，防火区恢复正常受控
	if err := ApproveUnlock(db, ulk.ID, []uint{1}, "ApproverC", 409, now); err != nil {
		t.Fatal(err)
	}
	var updatedZone FireZone
	_ = db.First(&updatedZone, z.ID).Error
	if updatedZone.Status != ZoneStatusNormal {
		t.Fatalf("zone status=%s, want %s", updatedZone.Status, ZoneStatusNormal)
	}
	var updatedUlk FireDefectClose
	_ = db.First(&updatedUlk, ulk.ID).Error
	if updatedUlk.Status != UnlockApproved || updatedUlk.ApproverUserID != 409 {
		t.Fatalf("unexpected unlock state: %+v", updatedUlk)
	}
}

func TestFutureTimeRejectedAndHTTPDTOOverridesForgedFields(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一水厂"}).Error
	_ = db.Create(&model.User{Base: model.Base{ID: 501}, Username: "insp1", Name: "真巡检员"}).Error
	z := seedZone(t, db, 1, "Z-DTO", ZoneStatusNormal)

	// Engine 层直接拒绝未来巡检时间 (> now + 1m)
	now := time.Now().UTC()
	future := now.Add(2 * time.Minute)
	badChk := FireEquipCheck{
		PlantID: 1, ZoneID: z.ID, CheckNo: "CHK-FUTURE",
		PressureMpa: 0.25, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &future, Inspector: "真巡检员", InspectorUserID: 501,
	}
	if err := CreateCheck(db, &badChk, []uint{1}, now); err == nil {
		t.Fatal("future checkedAt must be rejected by engine")
	}

	// HTTP 层使用专用 DTO 屏蔽伪造字段并强制覆写 CheckedAt = time.Now().UTC()
	r := setupRouter(db, func(*gin.Context) *mw.Scope {
		return &mw.Scope{UserID: 501, Role: "operator", PlantIDs: []uint{1}}
	})

	// 1. 伪造防火区状态与 ID
	zoneBody, _ := json.Marshal(map[string]any{
		"id":           8888,
		"plantId":      1,
		"zoneCode":     "Z-HTTP-DTO",
		"zoneName":     "配电间",
		"riskLevel":    "乙类",
		"hydrantCount": 3,
		"status":       ZoneStatusDisabled,
		"lastLockId":   999,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/biz/t81-hse-fire/zones", bytes.NewReader(zoneBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST zones status=%d body=%s", w.Code, w.Body.String())
	}
	var gotZ FireZone
	if err := db.Where("zone_code = ?", "Z-HTTP-DTO").First(&gotZ).Error; err != nil {
		t.Fatal(err)
	}
	if gotZ.ID == 8888 || gotZ.Status != ZoneStatusNormal || gotZ.LastLockID != 0 {
		t.Fatalf("forged zone fields leaked: %+v", gotZ)
	}

	// 2. 伪造巡检 passed=true、未来 checkedAt 与 inspector
	chkBody, _ := json.Marshal(map[string]any{
		"id":              7777,
		"plantId":         1,
		"zoneId":          gotZ.ID,
		"checkNo":         "CHK-HTTP-DTO",
		"pressureMpa":     0.10, // 实际不合格，尝试伪造 passed=true
		"extinguisherOk":  true,
		"alarmLinked":     true,
		"passed":          true,
		"checkedAt":       time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		"inspector":       "伪造巡检员",
		"inspectorUserId": 9999,
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/biz/t81-hse-fire/checks", bytes.NewReader(chkBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST checks status=%d body=%s", w.Code, w.Body.String())
	}
	var gotChk FireEquipCheck
	if err := db.Where("check_no = ?", "CHK-HTTP-DTO").First(&gotChk).Error; err != nil {
		t.Fatal(err)
	}
	if gotChk.ID == 7777 || gotChk.Passed || gotChk.Inspector != "真巡检员" || gotChk.InspectorUserID != 501 {
		t.Fatalf("forged check fields leaked: %+v", gotChk)
	}
	if gotChk.CheckedAt == nil || gotChk.CheckedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("checkedAt was not overridden to UTC now: %v", gotChk.CheckedAt)
	}
}

func TestConcurrentApproveHotWorkAndUnlock(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()

	// 1. 并发审批动火许可，仅允许成功 1 次
	z1 := seedZone(t, db, 1, "Z-CONC-HW", ZoneStatusNormal)
	hw := HotWorkGate{
		PlantID: 1, ZoneID: z1.ID, PermitNo: "HW-CONC",
		WorkDesc: "并发审批测试", GasCleared: true, FireWatchName: "看火人",
		Applicant: "申请人", ApplicantUserID: 601,
	}
	if err := CreateHotWork(db, &hw, []uint{1}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	hwOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := ApproveHotWork(db, hw.ID, []uint{1}, "审批人", uint(610+idx), now); err == nil {
				mu.Lock()
				hwOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if hwOK != 1 {
		t.Fatalf("concurrent hotwork approvals=%d, want 1", hwOK)
	}

	// 2. 并发审批缺陷解禁单，仅允许成功 1 次
	z2 := seedZone(t, db, 1, "Z-CONC-ULK", ZoneStatusNormal)
	tLock := now.Add(-10 * time.Minute)
	failChk := FireEquipCheck{
		PlantID: 1, ZoneID: z2.ID, CheckNo: "CHK-CONC-FAIL",
		PressureMpa: 0.10, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &tLock, Inspector: "巡检甲", InspectorUserID: 701,
	}
	if err := CreateCheck(db, &failChk, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	tPass := now.Add(-2 * time.Minute)
	passChk := FireEquipCheck{
		PlantID: 1, ZoneID: z2.ID, CheckNo: "CHK-CONC-PASS",
		PressureMpa: 0.25, ExtinguisherOk: true, AlarmLinked: true,
		CheckedAt: &tPass, Inspector: "复检乙", InspectorUserID: 702,
	}
	if err := CreateCheck(db, &passChk, []uint{1}, now); err != nil {
		t.Fatal(err)
	}
	ulk := FireDefectClose{
		PlantID: 1, ZoneID: z2.ID, UnlockNo: "ULK-CONC",
		RectifyDetail: "整改完毕", Applicant: "整改丙", ApplicantUserID: 703,
	}
	if err := CreateUnlock(db, &ulk, []uint{1}); err != nil {
		t.Fatal(err)
	}
	ulkOK := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := ApproveUnlock(db, ulk.ID, []uint{1}, "复核丁", uint(710+idx), now); err == nil {
				mu.Lock()
				ulkOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ulkOK != 1 {
		t.Fatalf("concurrent unlock approvals=%d, want 1", ulkOK)
	}
	var gotZ2 FireZone
	_ = db.First(&gotZ2, z2.ID).Error
	if gotZ2.Status != ZoneStatusNormal {
		t.Fatalf("expected zone restored to normal, got %s", gotZ2.Status)
	}
}

func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "东区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 2, Name: "西区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		m any
		n int64
	}{
		{&FireZone{}, 4},
		{&FireEquipCheck{}, 6},
		{&HotWorkGate{}, 2},
		{&FireDefectClose{}, 2},
	} {
		var cnt int64
		if err := db.Model(item.m).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != item.n {
			t.Fatalf("%T count=%d, want %d", item.m, cnt, item.n)
		}
	}

	// 验证不同厂站主键变更（下标漂移）时不会撞键
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 3}, OrgID: 3, Name: "南区水厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("demo data failed after plant id drift: %v", err)
	}
	var zoneCnt int64
	if err := db.Model(&FireZone{}).Count(&zoneCnt).Error; err != nil {
		t.Fatal(err)
	}
	if zoneCnt != 6 {
		t.Fatalf("expected 6 fire zones across plants 1/2/3, got %d", zoneCnt)
	}
}

func TestZeroUserIDFailClosedAndEmptyScopePriority403(t *testing.T) {
	db := testDB(t)
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	_ = db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 1, Name: "一水厂"}).Error
	zNormal := seedZone(t, db, 1, "ZN-UID0-A", ZoneStatusNormal)
	zLocked := seedZone(t, db, 1, "ZN-UID0-B", ZoneStatusLocked)

	// 1. sameActor 任一 id == 0 必须 fail-closed 返回 true
	if !sameActor(0, 10, "Alice", "Bob") || !sameActor(10, 0, "Alice", "Bob") || !sameActor(0, 0, "Alice", "Bob") {
		t.Fatal("sameActor must fail-closed when either actor ID is 0")
	}

	// 2. Engine 层 CreateCheck / CreateHotWork / CreateUnlock 强制拒绝 uid == 0
	if err := CreateCheck(db, &FireEquipCheck{
		PlantID: 1, ZoneID: zNormal.ID, CheckNo: "CHK-UID0",
		PressureMpa: 0.22, ExtinguisherOk: true, AlarmLinked: true,
		Inspector: "无ID巡检员", InspectorUserID: 0,
	}, []uint{1}, time.Now().UTC()); err == nil {
		t.Fatal("CreateCheck must reject InspectorUserID == 0")
	}
	if err := CreateHotWork(db, &HotWorkGate{
		PlantID: 1, ZoneID: zNormal.ID, PermitNo: "HW-UID0",
		WorkDesc: "补焊", GasCleared: true, FireWatchName: "看火人",
		Applicant: "无ID申请人", ApplicantUserID: 0,
	}, []uint{1}); err == nil {
		t.Fatal("CreateHotWork must reject ApplicantUserID == 0")
	}
	if err := CreateUnlock(db, &FireDefectClose{
		PlantID: 1, ZoneID: zLocked.ID, UnlockNo: "ULK-UID0",
		RectifyDetail: "整改完毕", Applicant: "无ID解禁人", ApplicantUserID: 0,
	}, []uint{1}); err == nil {
		t.Fatal("CreateUnlock must reject ApplicantUserID == 0")
	}

	// 3. Handler 层：uid == 0 被拒绝；空范围写入口优先返回 403（早于 bindJSON / parseID）
	var curScope *mw.Scope
	r := setupRouter(db, func(*gin.Context) *mw.Scope { return curScope })

	curScope = &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{1}}
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/biz/t81-hse-fire/zones", `{"plantId":1,"zoneCode":"Z-H0","zoneName":"区","riskLevel":"甲类","hydrantCount":2}`},
		{http.MethodPost, "/biz/t81-hse-fire/checks", fmt.Sprintf(`{"plantId":1,"zoneId":%d,"checkNo":"C-H0","pressureMpa":0.22,"extinguisherOk":true,"alarmLinked":true}`, zNormal.ID)},
		{http.MethodPost, "/biz/t81-hse-fire/hotworks", fmt.Sprintf(`{"plantId":1,"zoneId":%d,"permitNo":"H-H0","workDesc":"焊","gasCleared":true,"fireWatchName":"王"}`, zNormal.ID)},
		{http.MethodPost, "/biz/t81-hse-fire/unlocks", fmt.Sprintf(`{"plantId":1,"zoneId":%d,"unlockNo":"U-H0","rectifyDetail":"改"}`, zLocked.ID)},
		{http.MethodPut, "/biz/t81-hse-fire/hotworks/1/approve", `{}`},
		{http.MethodPut, "/biz/t81-hse-fire/hotworks/1/close", `{}`},
		{http.MethodPut, "/biz/t81-hse-fire/unlocks/1/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("uid==0 %s %s expected 400, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	curScope = &mw.Scope{UserID: 101, Role: "operator", PlantIDs: []uint{}}
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/biz/t81-hse-fire/zones", `{bad-json`},
		{http.MethodPost, "/biz/t81-hse-fire/checks", `{bad-json`},
		{http.MethodPost, "/biz/t81-hse-fire/hotworks", `{bad-json`},
		{http.MethodPost, "/biz/t81-hse-fire/unlocks", `{bad-json`},
		{http.MethodPut, "/biz/t81-hse-fire/hotworks/abc/approve", `{}`},
		{http.MethodPut, "/biz/t81-hse-fire/hotworks/abc/close", `{}`},
		{http.MethodPut, "/biz/t81-hse-fire/unlocks/abc/approve", `{}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope priority %s %s expected 403, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
