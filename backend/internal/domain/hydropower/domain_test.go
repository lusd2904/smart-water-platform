package hydropower

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedUnit(t *testing.T, db *gorm.DB, plantID uint, code string, ratedKw, minFlow float64) HydroUnit {
	t.Helper()
	u := HydroUnit{
		PlantID:       plantID,
		UnitCode:      code,
		UnitName:      "测试生态机组-" + code,
		RatedKw:       ratedKw,
		MinEcoFlowM3s: minFlow,
	}
	if err := CreateUnit(db, &u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestScopeEmptyAndCrossPlantBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "青龙水库电站"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "碧溪水库电站"}).Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{DB: db}

	// 无 scope
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	if len(h.plantIDs(ctx)) != 0 {
		t.Fatal("missing scope must return empty plantIDs")
	}

	// 非 admin 空范围 nil
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: nil})
	if h.authorized(ctx, 1) {
		t.Fatal("non-admin nil scope must not authorize plant")
	}
	if _, err := h.query(ctx, &HydroUnit{}, false, false); err == nil {
		t.Fatal("non-admin nil scope query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusForbidden {
			t.Fatalf("expected 403, got %v", err)
		}
	}

	// 非 admin 空切片 []uint{}
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: []uint{}})
	if _, err := h.query(ctx, &HydroUnit{}, false, false); err == nil {
		t.Fatal("non-admin empty slice scope query must fail")
	}

	// admin 空切片 PlantIDs=nil 可读取全部厂站
	ctx.Set("sw.scope", &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil})
	if ids := h.plantIDs(ctx); len(ids) != 2 {
		t.Fatalf("admin nil scope expected 2 plants, got %v", ids)
	}

	// 跨厂站查询拦截
	ctx.Set("sw.scope", &mw.Scope{UserID: 2, Role: "operator", PlantIDs: []uint{1}})
	ctx.Request = httptest.NewRequest(http.MethodGet, "/?plantId=2", nil)
	if _, err := h.query(ctx, &HydroUnit{}, false, false); err == nil {
		t.Fatal("cross-plant query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusForbidden {
			t.Fatalf("expected cross-plant 403, got %v", err)
		}
	}

	// 厂站 1 关联厂站 2 的机组执行检测/结算/复机均必须拒绝
	u2 := seedUnit(t, db, 2, "P2-U1", 800, 1.5)
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID:       1,
		UnitID:        u2.ID,
		CheckNo:       "XP-CHK-1",
		ActualFlowM3s: 1.0,
		Checker:       "巡测员",
		CheckerUserID: 2,
	}, time.Now()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant eco check, got %v", err)
	}
	if err := CreateGeneration(db, &PowerGenBill{
		PlantID:        1,
		UnitID:         u2.ID,
		PeriodMonth:    "2026-11",
		BillNo:         "XP-GEN-1",
		GenKwh:         10000,
		TariffYuan:     0.32,
		Operator:       "运行班长",
		OperatorUserID: 2,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant generation, got %v", err)
	}
	if err := CreateResume(db, &UnitResumeReq{
		PlantID:         1,
		UnitID:          u2.ID,
		ResumeNo:        "XP-RES-1",
		RectifyNote:     "跨厂站申请测试",
		Applicant:       "运维班长",
		ApplicantUserID: 2,
	}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for cross-plant resume, got %v", err)
	}
}

func TestEcoFlowRedlineAutoLockAndGenerationGate(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	u := seedUnit(t, db, 1, "U-LOCK-1", 1000, 1.5)

	// 1. 达标检测不锁机
	passChk := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "CHK-PASS-1",
		ActualFlowM3s: 1.5,
		Checker:       "巡测员甲",
		CheckerUserID: 11,
	}
	if err := CreateEcoCheck(db, &passChk, now.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !passChk.Passed {
		t.Fatal("actual flow == minEcoFlow should pass")
	}

	// 正常发电态允许登记结算，服务端自动计算 SettleYuan
	bill := PowerGenBill{
		PlantID:        1,
		UnitID:         u.ID,
		PeriodMonth:    "2026-10",
		BillNo:         "GEN-OK-1",
		GenKwh:         12345.6,
		TariffYuan:     0.325,
		SettleYuan:     1, // 应被服务端覆写
		Operator:       "运行班长",
		OperatorUserID: 12,
	}
	if err := CreateGeneration(db, &bill); err != nil {
		t.Fatal(err)
	}
	if bill.SettleYuan != 4012.32 || bill.Status != StatusBillPending {
		t.Fatalf("expected settleYuan=4012.32 pending, got %+v", bill)
	}

	// 2. 低于下限自动触发红线锁机，并记录 LastLockID/LastLockAt
	lockTime := now.Add(-time.Minute)
	failChk := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "CHK-FAIL-1",
		ActualFlowM3s: 1.25,
		Passed:        true, // 应被服务端覆写为 false
		Checker:       "生态值班员",
		CheckerUserID: 13,
	}
	if err := CreateEcoCheck(db, &failChk, lockTime); err != nil {
		t.Fatal(err)
	}
	if failChk.Passed {
		t.Fatal("actual flow < minEcoFlow must set Passed=false")
	}

	var gotU HydroUnit
	if err := db.First(&gotU, u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotU.Status != StatusUnitLocked {
		t.Fatalf("expected unit status=%s, got %s", StatusUnitLocked, gotU.Status)
	}
	if gotU.LastLockID != failChk.ID || gotU.LastLockAt == nil || !gotU.LastLockAt.Equal(*failChk.CheckedAt) {
		t.Fatalf("expected LastLockID=%d LastLockAt=%v, got id=%d at=%v", failChk.ID, failChk.CheckedAt, gotU.LastLockID, gotU.LastLockAt)
	}

	// 3. 锁机期间禁止新增发电结算
	err := CreateGeneration(db, &PowerGenBill{
		PlantID:        1,
		UnitID:         u.ID,
		PeriodMonth:    "2026-11",
		BillNo:         "GEN-LOCKED-1",
		GenKwh:         50000,
		TariffYuan:     0.32,
		Operator:       "运行班长",
		OperatorUserID: 12,
	})
	if err == nil {
		t.Fatal("locked unit must reject new generation bill")
	}

	// 4. 检修停运期间禁止新增发电结算
	uMaint := seedUnit(t, db, 1, "U-MAINT-1", 600, 1.0)
	if err := db.Model(&HydroUnit{}).Where("id = ?", uMaint.ID).Update("status", StatusUnitMaint).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateGeneration(db, &PowerGenBill{
		PlantID:        1,
		UnitID:         uMaint.ID,
		PeriodMonth:    "2026-11",
		BillNo:         "GEN-MAINT-1",
		GenKwh:         20000,
		TariffYuan:     0.32,
		Operator:       "运行班长",
		OperatorUserID: 12,
	}); err == nil {
		t.Fatal("maintenance unit must reject new generation bill")
	}
}

func TestMonthlyGenerationDuplicateConflict409(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := db.Create(&model.User{Base: model.Base{ID: 61}, Username: "op1", Name: "发电班长"}).Error; err != nil {
		t.Fatal(err)
	}
	u1 := seedUnit(t, db, 1, "DUP-U1", 900, 1.2)
	u2 := seedUnit(t, db, 1, "DUP-U2", 900, 1.2)

	r := gin.New()
	g := r.Group("/api/biz/t79-hydro-power", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 61, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	postGen := func(unitID uint, month, billNo string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"plantId":1,"unitId":%d,"periodMonth":"%s","billNo":"%s","genKwh":100000,"tariffYuan":0.32}`, unitID, month, billNo)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-hydro-power/generations", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	if w := postGen(u1.ID, "2026-11", "DUP-BILL-1"); w.Code != http.StatusOK {
		t.Fatalf("first bill expected 200, got %d: %s", w.Code, w.Body.String())
	}
	// 同厂站同机组同月换单号再次结算 -> 409 冲突
	if w := postGen(u1.ID, "2026-11", "DUP-BILL-2"); w.Code != http.StatusConflict {
		t.Fatalf("duplicate (plant,unit,month) expected 409, got %d: %s", w.Code, w.Body.String())
	}
	// 同机组不同月 -> 允许
	if w := postGen(u1.ID, "2026-12", "DUP-BILL-3"); w.Code != http.StatusOK {
		t.Fatalf("different month expected 200, got %d: %s", w.Code, w.Body.String())
	}
	// 同月不同机组 -> 允许
	if w := postGen(u2.ID, "2026-11", "DUP-BILL-4"); w.Code != http.StatusOK {
		t.Fatalf("different unit same month expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestResumeRequiresPostLockPassedCheckAndThirdPartyDualSign(t *testing.T) {
	db := testDB(t)
	base := time.Now().UTC().Add(-20 * time.Minute)
	u := seedUnit(t, db, 1, "RES-U1", 1200, 2.0)

	// 1. 锁机前的合格检查
	prePass := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "RES-PRE-PASS",
		ActualFlowM3s: 2.5,
		Checker:       "检测员甲",
		CheckerUserID: 201,
	}
	if err := CreateEcoCheck(db, &prePass, base); err != nil {
		t.Fatal(err)
	}

	// 2. 触发生态红线锁机
	lockAt := base.Add(2 * time.Minute)
	lockChk := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "RES-LOCK-1",
		ActualFlowM3s: 1.4,
		Checker:       "值班员",
		CheckerUserID: 202,
	}
	if err := CreateEcoCheck(db, &lockChk, lockAt); err != nil {
		t.Fatal(err)
	}

	// 3. 提交复机申请
	req := UnitResumeReq{
		PlantID:         1,
		UnitID:          u.ID,
		ResumeNo:        "RES-REQ-1",
		RectifyNote:     "已完成生态放水阀开度调整",
		Applicant:       "Alice",
		ApplicantUserID: 301,
	}
	if err := CreateResume(db, &req); err != nil {
		t.Fatal(err)
	}

	// 锁机前合格检查不得用于复机
	if err := ApproveResume(db, req.ID, []uint{1}, "Carol", 303, base.Add(3*time.Minute)); err == nil {
		t.Fatal("pre-lock passed check must not unlock unit")
	}

	// 4. 锁机后仍然不合格的检查也不得复机（同时刷新 LastLockID/LastLockAt）
	lockChk2 := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "RES-LOCK-2",
		ActualFlowM3s: 1.8,
		Checker:       "值班员",
		CheckerUserID: 202,
	}
	if err := CreateEcoCheck(db, &lockChk2, base.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, req.ID, []uint{1}, "Carol", 303, base.Add(5*time.Minute)); err == nil {
		t.Fatal("post-lock failed check must not unlock unit")
	}

	// 5. 锁机后的合格复核记录（id > LastLockID && checked_at > LastLockAt）
	postPass := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "RES-POST-PASS",
		ActualFlowM3s: 2.3,
		Checker:       "BobChecker",
		CheckerUserID: 302,
	}
	if err := CreateEcoCheck(db, &postPass, base.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if postPass.ID <= lockChk2.ID {
		t.Fatalf("expected monotonic check ID > %d, got %d", lockChk2.ID, postPass.ID)
	}

	// 审批人=申请人（同 ID 或姓名大小写空白）必须拦截
	if err := ApproveResume(db, req.ID, []uint{1}, "OtherName", 301, base.Add(7*time.Minute)); err == nil {
		t.Fatal("approver == applicant userID must be rejected")
	}
	if err := ApproveResume(db, req.ID, []uint{1}, "  ALICE ", 399, base.Add(7*time.Minute)); err == nil {
		t.Fatal("approver == applicant name (trim+EqualFold) must be rejected")
	}
	// 审批人=合格复核检测人（同 ID 或姓名大小写空白）必须拦截
	if err := ApproveResume(db, req.ID, []uint{1}, "OtherName", 302, base.Add(7*time.Minute)); err == nil {
		t.Fatal("approver == checker userID must be rejected")
	}
	if err := ApproveResume(db, req.ID, []uint{1}, " bobchecker ", 399, base.Add(7*time.Minute)); err == nil {
		t.Fatal("approver == checker name (trim+EqualFold) must be rejected")
	}
	// 跨厂站审批必须拦截
	if err := ApproveResume(db, req.ID, []uint{2}, "Carol", 303, base.Add(7*time.Minute)); err == nil {
		t.Fatal("cross-plant resume approval must be rejected")
	}

	// 6. 第三方异人审批成功
	if err := ApproveResume(db, req.ID, []uint{1}, "Carol", 303, base.Add(8*time.Minute)); err != nil {
		t.Fatalf("third-party approval should succeed, got %v", err)
	}
	var gotU HydroUnit
	if err := db.First(&gotU, u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotU.Status != StatusUnitNormal {
		t.Fatalf("expected unit unlocked to %s, got %s", StatusUnitNormal, gotU.Status)
	}
	var gotR UnitResumeReq
	if err := db.First(&gotR, req.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotR.Status != StatusResumeApproved || gotR.Approver != "Carol" || gotR.ApproverUserID != 303 || gotR.ApprovedAt == nil {
		t.Fatalf("expected approved resume, got %+v", gotR)
	}

	// 7. 复机后再次触发锁机，旧的 postPass 不得用于二次复机
	lockChk3 := EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "RES-LOCK-3",
		ActualFlowM3s: 1.1,
		Checker:       "值班员",
		CheckerUserID: 202,
	}
	if err := CreateEcoCheck(db, &lockChk3, base.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	req2 := UnitResumeReq{
		PlantID:         1,
		UnitID:          u.ID,
		ResumeNo:        "RES-REQ-2",
		RectifyNote:     "二次锁机后申请复机",
		Applicant:       "Alice",
		ApplicantUserID: 301,
	}
	if err := CreateResume(db, &req2); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, req2.ID, []uint{1}, "Carol", 303, base.Add(11*time.Minute)); err == nil {
		t.Fatal("old passed check before new lock must not unlock second lock")
	}
}

func TestFutureCheckedAtAndDTOForgeryBlocked(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC()
	u := seedUnit(t, db, 1, "TIME-U1", 1000, 1.5)
	future := now.Add(2 * time.Minute)

	// Engine 层拦截未来 checkedAt (> now + 1m)
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID:       1,
		UnitID:        u.ID,
		CheckNo:       "FT-CHK-1",
		ActualFlowM3s: 2.0,
		CheckedAt:     &future,
		Checker:       "水文员",
		CheckerUserID: 1,
	}, now); err == nil {
		t.Fatal("future checkedAt must be rejected by engine")
	}

	// HTTP 层专用 DTO 防伪造验证
	gin.SetMode(gin.TestMode)
	if err := db.Create(&model.User{Base: model.Base{ID: 71}, Username: "hydro_op", Name: "水电运行员"}).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	g := r.Group("/api/biz/t79-hydro-power", func(ctx *gin.Context) {
		ctx.Set("sw.scope", &mw.Scope{UserID: 71, Role: "operator", PlantIDs: []uint{1}})
		ctx.Next()
	})
	Register(g, db)

	// 1. 伪造机组 ID/Status/LastLockID
	uBody := `{"id":999,"plantId":1,"unitCode":"DTO-U1","unitName":"DTO测试机组","ratedKw":500,"minEcoFlowM3s":1.2,"status":"生态红线锁机","lastLockId":88}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/biz/t79-hydro-power/units", bytes.NewBufferString(uBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected unit status %d: %s", w.Code, w.Body.String())
	}
	var uResp struct {
		Data HydroUnit `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &uResp); err != nil {
		t.Fatal(err)
	}
	if uResp.Data.ID == 999 || uResp.Data.Status != StatusUnitNormal || uResp.Data.LastLockID != 0 {
		t.Fatalf("unit DTO forgery not blocked: %+v", uResp.Data)
	}

	// 2. 伪造发电结算 SettleYuan/Status/Operator/Reviewer
	gBody := fmt.Sprintf(`{"id":888,"plantId":1,"unitId":%d,"periodMonth":"2026-10","billNo":"DTO-GEN-1","genKwh":1000,"tariffYuan":0.4,"settleYuan":999999,"status":"已核销","operator":"伪造人","reviewer":"伪造复核人"}`, uResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-hydro-power/generations", bytes.NewBufferString(gBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected gen status %d: %s", w.Code, w.Body.String())
	}
	var gResp struct {
		Data PowerGenBill `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &gResp); err != nil {
		t.Fatal(err)
	}
	if gResp.Data.ID == 888 || gResp.Data.SettleYuan != 400 || gResp.Data.Status != StatusBillPending || gResp.Data.Operator != "水电运行员" || gResp.Data.Reviewer != "" {
		t.Fatalf("generation DTO forgery not blocked: %+v", gResp.Data)
	}

	// 3. 伪造生态检测 Passed/CheckedAt/Checker
	cBody := fmt.Sprintf(`{"id":777,"plantId":1,"unitId":%d,"checkNo":"DTO-CHK-1","actualFlowM3s":0.5,"passed":true,"checkedAt":"2099-01-01T00:00:00Z","checker":"伪造检测人"}`, uResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-hydro-power/eco-checks", bytes.NewBufferString(cBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected check status %d: %s", w.Code, w.Body.String())
	}
	var cResp struct {
		Data EcoFlowCheck `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cResp); err != nil {
		t.Fatal(err)
	}
	if cResp.Data.ID == 777 || cResp.Data.Passed || cResp.Data.Checker != "水电运行员" || cResp.Data.CheckedAt == nil || cResp.Data.CheckedAt.Year() >= 2099 {
		t.Fatalf("eco-check DTO forgery not blocked: %+v", cResp.Data)
	}

	// 4. 伪造复机申请 Status/Applicant/Approver
	rBody := fmt.Sprintf(`{"id":666,"plantId":1,"unitId":%d,"resumeNo":"DTO-RES-1","rectifyNote":"整改说明","status":"已复机","applicant":"伪造申请人","approver":"伪造审批人"}`, uResp.Data.ID)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/biz/t79-hydro-power/resumes", bytes.NewBufferString(rBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected resume status %d: %s", w.Code, w.Body.String())
	}
	var rResp struct {
		Data UnitResumeReq `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rResp); err != nil {
		t.Fatal(err)
	}
	if rResp.Data.ID == 666 || rResp.Data.Status != StatusResumePending || rResp.Data.Applicant != "水电运行员" || rResp.Data.Approver != "" {
		t.Fatalf("resume DTO forgery not blocked: %+v", rResp.Data)
	}
}

func TestConcurrentVerifyAndResumeRaceSafety(t *testing.T) {
	db := testDB(t)
	base := time.Now().UTC().Add(-10 * time.Minute)
	u := seedUnit(t, db, 1, "RACE-U1", 1000, 1.5)

	// 1. 发电结算核销：异人校验 + 并发仅 1 次成功
	bill := PowerGenBill{
		PlantID:        1,
		UnitID:         u.ID,
		PeriodMonth:    "2026-11",
		BillNo:         "RACE-GEN-1",
		GenKwh:         50000,
		TariffYuan:     0.35,
		Operator:       "Alice",
		OperatorUserID: 401,
	}
	if err := CreateGeneration(db, &bill); err != nil {
		t.Fatal(err)
	}
	if err := VerifyGeneration(db, bill.ID, []uint{1}, "Other", 401, base); err == nil {
		t.Fatal("same userID verify must be rejected")
	}
	if err := VerifyGeneration(db, bill.ID, []uint{1}, "  alice ", 402, base); err == nil {
		t.Fatal("same name case-insensitive verify must be rejected")
	}
	if err := VerifyGeneration(db, bill.ID, []uint{2}, "Bob", 402, base); err == nil {
		t.Fatal("cross-plant verify must be rejected")
	}

	const workers = 6
	var wg sync.WaitGroup
	var mu sync.Mutex
	verifyOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := VerifyGeneration(db, bill.ID, []uint{1}, fmt.Sprintf("Reviewer%d", idx), uint(500+idx), base.Add(time.Minute)); err == nil {
				mu.Lock()
				verifyOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if verifyOK != 1 {
		t.Fatalf("expected exactly 1 concurrent verify success, got %d", verifyOK)
	}

	// 2. 复机双签并发安全（同一锁机机组挂 2 张待双签单，并发审批所有单据，全局仅 1 次成功解锁）
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "RACE-LOCK", ActualFlowM3s: 0.9,
		Checker: "值班员", CheckerUserID: 410,
	}, base.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "RACE-PASS", ActualFlowM3s: 2.0,
		Checker: "复核员", CheckerUserID: 411,
	}, base.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	res1 := UnitResumeReq{PlantID: 1, UnitID: u.ID, ResumeNo: "RACE-RES-1", RectifyNote: "整改一", Applicant: "申请人甲", ApplicantUserID: 412}
	res2 := UnitResumeReq{PlantID: 1, UnitID: u.ID, ResumeNo: "RACE-RES-2", RectifyNote: "整改二", Applicant: "申请人乙", ApplicantUserID: 413}
	if err := CreateResume(db, &res1); err != nil {
		t.Fatal(err)
	}
	if err := CreateResume(db, &res2); err != nil {
		t.Fatal(err)
	}

	resumeOK := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			targetID := res1.ID
			if idx%2 == 1 {
				targetID = res2.ID
			}
			if err := ApproveResume(db, targetID, []uint{1}, fmt.Sprintf("Approver%d", idx), uint(600+idx), base.Add(4*time.Minute)); err == nil {
				mu.Lock()
				resumeOK++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if resumeOK != 1 {
		t.Fatalf("expected exactly 1 concurrent resume approval success across unit, got %d", resumeOK)
	}

	var gotU HydroUnit
	if err := db.First(&gotU, u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotU.Status != StatusUnitNormal {
		t.Fatalf("expected unlocked unit status=%s, got %s", StatusUnitNormal, gotU.Status)
	}
	var approvedCount int64
	if err := db.Model(&UnitResumeReq{}).Where("unit_id = ? AND status = ?", u.ID, StatusResumeApproved).Count(&approvedCount).Error; err != nil {
		t.Fatal(err)
	}
	if approvedCount != 1 {
		t.Fatalf("expected exactly 1 approved resume row, got %d", approvedCount)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 101, Name: "青龙水库枢纽"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 102, Name: "碧溪水库枢纽"}).Error; err != nil {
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
		{&HydroUnit{}, 6},
		{&EcoFlowCheck{}, 6},
		{&PowerGenBill{}, 4},
		{&UnitResumeReq{}, 2},
	} {
		var cnt int64
		if err := db.Model(tc.model).Count(&cnt).Error; err != nil {
			t.Fatal(err)
		}
		if cnt != tc.want {
			t.Fatalf("%T expected %d rows, got %d", tc.model, tc.want, cnt)
		}
	}

	// 验证演示数据中待双签复机单与待核销电费单可直接执行异人双签
	var pendingResume UnitResumeReq
	if err := db.Where("plant_id = ? AND status = ?", 1, StatusResumePending).First(&pendingResume).Error; err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, pendingResume.ID, []uint{1}, "值班总调度", 1, time.Now()); err != nil {
		t.Fatalf("demo pending resume should be approvable: %v", err)
	}

	var pendingBill PowerGenBill
	if err := db.Where("plant_id = ? AND status = ?", 1, StatusBillPending).First(&pendingBill).Error; err != nil {
		t.Fatal(err)
	}
	if err := VerifyGeneration(db, pendingBill.ID, []uint{1}, "财务复核主管", 1, time.Now()); err != nil {
		t.Fatalf("demo pending bill should be verifiable: %v", err)
	}
}
