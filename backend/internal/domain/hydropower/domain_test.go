package hydropower

import (
	"bytes"
	"encoding/json"
	"errors"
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
	if ids, ok := h.plantIDs(ctx); ok || len(ids) != 0 {
		t.Fatal("missing scope must return ok=false and empty plantIDs")
	}
	if _, err := h.query(ctx, &HydroUnit{}, false, false); err == nil {
		t.Fatal("missing scope query must fail")
	} else {
		var re requestError
		if !errors.As(err, &re) || re.code != http.StatusForbidden {
			t.Fatalf("expected 403 for missing scope, got %v", err)
		}
	}

	// 非 admin 空范围 nil / []uint{}：GET 返回 200 []，带 ?plantId=1 返回 403，写操作优先返回 403
	_ = seedUnit(t, db, 1, "SCOPE-U1", 800, 1.5)
	for idx, emptyScope := range []*mw.Scope{
		{UserID: 2, Role: "operator", PlantIDs: nil},
		{UserID: 2, Role: "operator", PlantIDs: []uint{}},
	} {
		rEmpty := gin.New()
		gEmpty := rEmpty.Group("/api/biz/t79-hydro-power", func(c *gin.Context) {
			c.Set("sw.scope", emptyScope)
			c.Next()
		})
		Register(gEmpty, db)

		w := httptest.NewRecorder()
		rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-hydro-power/units", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("case %d: empty scope GET expected 200, got %d: %s", idx, w.Code, w.Body.String())
		}
		if !bytes.Contains(w.Body.Bytes(), []byte(`"list":[]`)) {
			t.Fatalf("case %d: empty scope GET expected explicit empty array [], got %s", idx, w.Body.String())
		}
		w = httptest.NewRecorder()
		rEmpty.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/biz/t79-hydro-power/units?plantId=1", nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("case %d: empty scope GET ?plantId=1 expected 403, got %d", idx, w.Code)
		}

		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/api/biz/t79-hydro-power/units", `{bad-json`},
			{http.MethodPost, "/api/biz/t79-hydro-power/eco-checks", `{bad-json`},
			{http.MethodPost, "/api/biz/t79-hydro-power/generations", `{bad-json`},
			{http.MethodPut, "/api/biz/t79-hydro-power/generations/abc/verify", `{}`},
			{http.MethodPost, "/api/biz/t79-hydro-power/resumes", `{bad-json`},
			{http.MethodPut, "/api/biz/t79-hydro-power/resumes/abc/approve", `{}`},
		} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rEmpty.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("case %d: empty scope %s %s expected 403 first, got %d: %s", idx, tc.method, tc.path, w.Code, w.Body.String())
			}
		}
	}

	// admin 空切片 PlantIDs=nil 可读取全部厂站
	ctx.Set("sw.scope", &mw.Scope{UserID: 1, Role: "admin", PlantIDs: nil})
	if ids, ok := h.plantIDs(ctx); !ok || len(ids) != 2 {
		t.Fatalf("admin nil scope expected ok=true and 2 plants, got ok=%v ids=%v", ok, ids)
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

	// 删除最小厂站后新增高 ID 厂站再重跑 PolishDemoData，基于 P%02d 主键不撞 1062 且幂等
	if err := db.Delete(&model.Plant{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 8}, OrgID: 108, Name: "云岭水库枢纽"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := PolishDemoData(db); err != nil {
			t.Fatalf("PolishDemoData after plant shift failed: %v", err)
		}
	}
}

func TestT79AuditRegressionsHydroPower(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)

	if err := db.Create(&model.User{Base: model.Base{ID: 901}, Username: "hp_u1", Name: "运行甲"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 902}, Username: "hp_u2", Name: "审批乙"}).Error; err != nil {
		t.Fatal(err)
	}

	u := seedUnit(t, db, 1, "HP-REG-U1", 1000, 1.5)

	// 1. P0-7: sameActor uid==0 fail-closed 与写/双签拒绝 uid==0
	if !sameActor(0, 1, "A", "B") || !sameActor(1, 0, "A", "B") {
		t.Fatal("sameActor must fail-closed when uid == 0")
	}
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "HP-UID0-CHK", ActualFlowM3s: 2.0,
		Checker: "匿名", CheckerUserID: 0,
	}, now); err == nil {
		t.Fatal("CreateEcoCheck with uid==0 must be rejected")
	}
	if err := CreateGeneration(db, &PowerGenBill{
		PlantID: 1, UnitID: u.ID, PeriodMonth: "2026-09", BillNo: "HP-UID0-GEN",
		GenKwh: 1000, TariffYuan: 0.3, Operator: "匿名", OperatorUserID: 0,
	}); err == nil {
		t.Fatal("CreateGeneration with uid==0 must be rejected")
	}

	// 2. P1-2: 0.001 舍入归零与 1e308 溢出拦截
	if err := CreateGeneration(db, &PowerGenBill{
		PlantID: 1, UnitID: u.ID, PeriodMonth: "2026-08", BillNo: "HP-ZERO-ROUND",
		GenKwh: 0.001, TariffYuan: 0.001, Operator: "运行甲", OperatorUserID: 901,
	}); err == nil {
		t.Fatal("CreateGeneration rounding settleYuan to 0 must be rejected")
	}
	if err := CreateGeneration(db, &PowerGenBill{
		PlantID: 1, UnitID: u.ID, PeriodMonth: "2026-08", BillNo: "HP-OVERFLOW",
		GenKwh: 1e308, TariffYuan: 10, Operator: "运行甲", OperatorUserID: 901,
	}); err == nil {
		t.Fatal("CreateGeneration 1e308 overflow must be rejected")
	}

	// 3. P0-7: 正常态禁止预填复机申请单
	if err := CreateResume(db, &UnitResumeReq{
		PlantID: 1, UnitID: u.ID, ResumeNo: "HP-PRE-RES",
		RectifyNote: "正常态预填", Applicant: "运行甲", ApplicantUserID: 901,
	}); err == nil {
		t.Fatal("CreateResume on normal unit must be rejected")
	}

	// 先创建一笔待核销电费单用于后面测试 ?plantId=abc 写后回读
	bill := PowerGenBill{
		PlantID: 1, UnitID: u.ID, PeriodMonth: "2026-09", BillNo: "HP-REG-BILL-1",
		GenKwh: 10000, TariffYuan: 0.32, Operator: "运行甲", OperatorUserID: 901,
	}
	if err := CreateGeneration(db, &bill); err != nil {
		t.Fatal(err)
	}
	if err := VerifyGeneration(db, bill.ID, []uint{1}, "审批乙", 0, now); err == nil {
		t.Fatal("VerifyGeneration with uid==0 must be rejected")
	}

	// 4. P0-7: 单调锁基线防倒退 & 复检合格后再次超标拦解锁
	tLockLate := now.Add(-5 * time.Minute)
	lockLate := EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "HP-MONO-LATE", ActualFlowM3s: 1.0,
		CheckedAt: &tLockLate, Checker: "值班员", CheckerUserID: 901,
	}
	if err := CreateEcoCheck(db, &lockLate, now); err != nil {
		t.Fatal(err)
	}
	tLockEarly := now.Add(-15 * time.Minute)
	lockEarly := EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "HP-MONO-EARLY", ActualFlowM3s: 0.8,
		CheckedAt: &tLockEarly, Checker: "值班员", CheckerUserID: 901,
	}
	if err := CreateEcoCheck(db, &lockEarly, now); err != nil {
		t.Fatal(err)
	}
	var gotU HydroUnit
	if err := db.First(&gotU, u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotU.LastLockAt == nil || !gotU.LastLockAt.UTC().Equal(tLockLate) {
		t.Fatalf("LastLockAt must not regress: want %v, got %v", tLockLate, gotU.LastLockAt)
	}
	if gotU.LastLockID != lockEarly.ID {
		t.Fatalf("LastLockID expected %d, got %d", lockEarly.ID, gotU.LastLockID)
	}

	if err := CreateResume(db, &UnitResumeReq{
		PlantID: 1, UnitID: u.ID, ResumeNo: "HP-UID0-RES",
		RectifyNote: "整改", Applicant: "匿名", ApplicantUserID: 0,
	}); err == nil {
		t.Fatal("CreateResume with uid==0 must be rejected")
	}
	resReq := UnitResumeReq{
		PlantID: 1, UnitID: u.ID, ResumeNo: "HP-REG-RES-1",
		RectifyNote: "已调节泄流闸门", Applicant: "运行甲", ApplicantUserID: 901,
	}
	if err := CreateResume(db, &resReq); err != nil {
		t.Fatal(err)
	}

	// 锁后先录合格复核，再出现更晚不合格记录 -> 拦截解锁
	tPass1 := tLockLate.Add(time.Minute)
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "HP-PASS-1", ActualFlowM3s: 2.0,
		CheckedAt: &tPass1, Checker: "第三方复测员", CheckerUserID: 903,
	}, now); err != nil {
		t.Fatal(err)
	}
	tFailAfter := tLockLate.Add(2 * time.Minute)
	if err := db.Create(&EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "HP-FAIL-AFTER", ActualFlowM3s: 1.1,
		Passed: false, CheckedAt: &tFailAfter, Checker: "第三方复测员", CheckerUserID: 903,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, resReq.ID, []uint{1}, "审批乙", 902, now); err == nil {
		t.Fatal("latest post-lock failed check must block resume approval")
	}

	// 最新合格复核 -> uid==0 拦截；HTTP 带 ?plantId=abc 写后回读必须 200
	tPass2 := tLockLate.Add(3 * time.Minute)
	if err := CreateEcoCheck(db, &EcoFlowCheck{
		PlantID: 1, UnitID: u.ID, CheckNo: "HP-PASS-2", ActualFlowM3s: 2.2,
		CheckedAt: &tPass2, Checker: "第三方复测员", CheckerUserID: 903,
	}, now); err != nil {
		t.Fatal(err)
	}
	if err := ApproveResume(db, resReq.ID, []uint{1}, "审批乙", 0, now); err == nil {
		t.Fatal("ApproveResume with uid==0 must be rejected")
	}

	r := gin.New()
	g := r.Group("/api/biz/t79-hydro-power", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 902, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(g, db)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-hydro-power/generations/%d/verify?plantId=abc", bill.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT verifyGeneration with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/biz/t79-hydro-power/resumes/%d/approve?plantId=abc", resReq.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT approveResume with ?plantId=abc expected 200, got %d: %s", w.Code, w.Body.String())
	}
}
