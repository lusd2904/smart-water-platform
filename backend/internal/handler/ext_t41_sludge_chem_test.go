package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t41SludgeTestEnv struct {
	db *gorm.DB
	h  *H
}

func setupT41TestEnv(t *testing.T, name string) *t41SludgeTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", name)), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}, &model.WorkOrder{},
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{},
		&BizMaterial{}, &BizMaterialTxn{}, &BizPurchaseReq{}, &BizPurchaseItem{},
		&T41SludgeManifest{}, &T41ChemReconcile{}, &T41ChemDualLock{}, &T41WoMaterialPick{},
	); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "G1", Name: "水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "P1", Name: "金湖污水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, ParentID: 1, Path: "/1/3/", Code: "P2", Name: "城东污水厂", Type: "plant"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "金湖污水处理厂", ShortName: "金湖厂"},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城东污水处理厂", ShortName: "城东厂"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	roles := []model.Role{
		{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员", Perms: "*"},
		{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂长", Perms: "*"},
		{Base: model.Base{ID: 3}, Code: "operator", Name: "运行班组", Perms: "*"},
	}
	if err := db.Create(&roles).Error; err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", RoleID: 1, OrgID: 1},
		{Base: model.Base{ID: 2}, Username: "jinhu_a", Name: "申领员张伟", RoleID: 2, OrgID: 2},
		{Base: model.Base{ID: 3}, Username: "jinhu_b", Name: "复核员王明", RoleID: 2, OrgID: 2},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	return &t41SludgeTestEnv{db: db, h: &H{DB: db}}
}

func (e *t41SludgeTestEnv) routerFor(userID uint, role, rootPath string, plants []uint) *gin.Engine {
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: rootPath,
			PlantIDs: plants,
		})
		c.Next()
	})
	e.h.registerT41SludgeChem(api)
	return r
}

func t41SludgeDoJSON(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestT41SludgeChemSludgeBalanceAndGate(t *testing.T) {
	env := setupT41TestEnv(t, "t41_sludge_gate")
	r := env.routerFor(2, "plant_mgr", "/1/2/", []uint{1})

	// 1. 新建五联单：毛重 32000，皮重 12000，含水率 78.5% => 净重 20000，绝干泥 4300
	w := t41SludgeDoJSON(t, r, http.MethodPost, "/api/biz/t41-sludge-chem/sludge-manifests", map[string]any{
		"plantId":       1,
		"sludgeType":    "dewatered",
		"grossWeightKg": 32000,
		"tareWeightKg":  12000,
		"moisturePct":   78.5,
		"carrierPlate":  "苏E·9988A",
		"gpsTrackNo":    "GPS-T41-001",
		"destUnit":      "苏州热电协同处置厂",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create manifest failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var createResp struct {
		Data T41SludgeManifest `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatal(err)
	}
	m := createResp.Data
	if math.Abs(m.OutNetWeightKg-20000) > 0.01 || math.Abs(m.DrySolidsKg-4300) > 0.01 {
		t.Fatalf("unexpected net/dry calc: net=%v dry=%v", m.OutNetWeightKg, m.DrySolidsKg)
	}

	// 2. 发运放行
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/dispatch", m.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("dispatch failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. 录入超 3% 偏差回执：出厂 20000 kg，回执 19000 kg => 偏差 5.00%
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/receive", m.ID), map[string]any{
		"receiptWeightKg": 19000,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("receive failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var rcptResp struct {
		Data T41SludgeManifest `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rcptResp); err != nil {
		t.Fatal(err)
	}
	if rcptResp.Data.DiffPct == nil || math.Abs(*rcptResp.Data.DiffPct-5.0) > 0.01 || !rcptResp.Data.DiffAlert {
		t.Fatalf("expected 5%% diff alert, got: %+v", rcptResp.Data)
	}

	// 4. 未经异常复核直接核销与直接归档 -> 均必须返回 HTTP 400 硬门禁拦截
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/verify", m.ID), map[string]any{})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when verifying >3%% diff without approval, got %d: %s", w.Code, w.Body.String())
	}
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/archive", m.ID), map[string]any{})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when archiving >3%% diff without approval, got %d: %s", w.Code, w.Body.String())
	}

	// 5. 先提交异常偏差复核审批（空说明应被 400 拒绝）
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/diff-approve", m.ID), map[string]any{
		"diffReason": "   ",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank diffReason, got %d", w.Code)
	}
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/diff-approve", m.ID), map[string]any{
		"diffReason": "长途运输途中沥水及处置场地磅零点复校核实，差异 1000kg 经双方确认无抛洒。",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("diff-approve failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 6. 复核审批通过后，核销确认与归档闭环均应成功
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/verify", m.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("verify after diff-approve failed: status=%d body=%s", w.Code, w.Body.String())
	}
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/sludge-manifests/%d/archive", m.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("archive after verify failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var archResp struct {
		Data T41SludgeManifest `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &archResp); err != nil {
		t.Fatal(err)
	}
	if archResp.Data.Status != "archived" || archResp.Data.DiffApprovedBy == "" {
		t.Fatalf("expected archived manifest with approver, got %+v", archResp.Data)
	}
}

func TestT41SludgeChemReconcileAndPurity(t *testing.T) {
	env := setupT41TestEnv(t, "t41_chem_reconcile")
	r := env.routerFor(2, "plant_mgr", "/1/2/", []uint{1})

	// 期初 10000 + 入库 15000 - 期末 7000 = 账面消耗 18000 kg；有效含量 28% => 折纯 5040 kg；SCADA 17500 => 偏差 +2.86%
	w := t41SludgeDoJSON(t, r, http.MethodPost, "/api/biz/t41-sludge-chem/chem-reconciles", map[string]any{
		"plantId":      1,
		"periodMonth":  "2026-11",
		"chemCode":     "PAC",
		"purityPct":    28,
		"beginStockKg": 10000,
		"inStockKg":    15000,
		"endStockKg":   7000,
		"scadaMeterKg": 17500,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create reconcile failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var respData struct {
		Data T41ChemReconcile `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &respData); err != nil {
		t.Fatal(err)
	}
	rec := respData.Data
	if math.Abs(rec.BookUsedKg-18000) > 0.01 || math.Abs(rec.PureUsedKg-5040) > 0.01 {
		t.Fatalf("unexpected book/pure calc: book=%v pure=%v", rec.BookUsedKg, rec.PureUsedKg)
	}
	if rec.VariancePct == nil || math.Abs(*rec.VariancePct-2.86) > 0.02 {
		t.Fatalf("unexpected variancePct: %v", rec.VariancePct)
	}

	// 确认核销
	w = t41SludgeDoJSON(t, r, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/chem-reconciles/%d/confirm", rec.ID), map[string]any{
		"conclusion": "四维核销一致",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("confirm reconcile failed: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestT41SludgeChemDualLockGate(t *testing.T) {
	env := setupT41TestEnv(t, "t41_dual_lock")
	rApplicant := env.routerFor(2, "plant_mgr", "/1/2/", []uint{1})
	rCoLocker := env.routerFor(3, "plant_mgr", "/1/2/", []uint{1})

	// 1. 申领员张伟发起危化品领用申请
	w := t41SludgeDoJSON(t, rApplicant, http.MethodPost, "/api/biz/t41-sludge-chem/dual-locks", map[string]any{
		"plantId":    1,
		"chemName":   "次氯酸钠（10%有效氯）",
		"quantityKg": 300,
		"purpose":    "消毒间应急投加补液",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create dual-lock failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var createResp struct {
		Data T41ChemDualLock `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatal(err)
	}
	dl := createResp.Data

	// 2. 同人复核放行 -> 必须被 HTTP 400 硬门禁拦截
	w = t41SludgeDoJSON(t, rApplicant, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/dual-locks/%d/co-lock", dl.ID), map[string]any{
		"action": "issue",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when same user attempts co-lock issue, got %d: %s", w.Code, w.Body.String())
	}

	// 3. 异人（复核员王明）复核放行 -> 成功出库
	w = t41SludgeDoJSON(t, rCoLocker, http.MethodPost, fmt.Sprintf("/api/biz/t41-sludge-chem/dual-locks/%d/co-lock", dl.ID), map[string]any{
		"action": "issue",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 when different user co-locks, got %d: %s", w.Code, w.Body.String())
	}
	var issueResp struct {
		Data T41ChemDualLock `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issueResp); err != nil {
		t.Fatal(err)
	}
	if issueResp.Data.Status != "issued" || issueResp.Data.CoLocker != "复核员王明" || issueResp.Data.IssuedAt == nil {
		t.Fatalf("unexpected issued dual-lock record: %+v", issueResp.Data)
	}
}

func TestT41SludgeChemWoPickAndAutoPurchase(t *testing.T) {
	env := setupT41TestEnv(t, "t41_wo_pick")
	r := env.routerFor(2, "plant_mgr", "/1/2/", []uint{1})

	// 准备测试工单与物资（库存 12，安全库存 10，单价 200）
	wo := model.WorkOrder{
		Code:    "WO-T41-001",
		PlantID: 1,
		OrgPath: "/1/2/",
		Type:    "维修",
		Title:   "潜污泵机械密封更换",
		Status:  "processing",
		Creator: "申领员张伟",
	}
	if err := env.db.Create(&wo).Error; err != nil {
		t.Fatal(err)
	}
	mat := BizMaterial{
		PlantID:   1,
		Code:      "BJ-T41-001",
		Name:      "潜污泵机械密封",
		Spec:      "Φ45",
		Unit:      "套",
		Category:  "备品备件",
		Stock:     12,
		SafeStock: 10,
		Price:     200,
	}
	if err := env.db.Create(&mat).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 库存不足拦截（领 15 套 > 当前库存 12 套）=> HTTP 400 且回滚
	w := t41SludgeDoJSON(t, r, http.MethodPost, "/api/biz/t41-sludge-chem/wo-picks", map[string]any{
		"workOrderId": wo.ID,
		"materialId":  mat.ID,
		"qty":         15,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when stock insufficient, got %d: %s", w.Code, w.Body.String())
	}
	var checkMat BizMaterial
	env.db.First(&checkMat, mat.ID)
	if checkMat.Stock != 12 {
		t.Fatalf("stock should remain 12 after rollback, got %v", checkMat.Stock)
	}

	// 2. 正常领料 4 套 => 库存扣至 8 (< 安全库存 10)，真实写 BizMaterialTxn 并自动生成 1 条待审 BizPurchaseReq
	w = t41SludgeDoJSON(t, r, http.MethodPost, "/api/biz/t41-sludge-chem/wo-picks", map[string]any{
		"workOrderId": wo.ID,
		"materialId":  mat.ID,
		"qty":         4,
		"remark":      "1# 潜污泵大修换件",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("wo-pick failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var pickResp struct {
		Data struct {
			Pick                T41WoMaterialPick `json:"pick"`
			Txn                 BizMaterialTxn    `json:"txn"`
			StockAfter          float64           `json:"stockAfter"`
			LowStock            bool              `json:"lowStock"`
			PurchaseAutoCreated bool              `json:"purchaseAutoCreated"`
			PurchaseReqID       uint              `json:"purchaseReqId"`
			PurchaseReqCode     string            `json:"purchaseReqCode"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pickResp); err != nil {
		t.Fatal(err)
	}
	if math.Abs(pickResp.Data.StockAfter-8) > 0.01 || !pickResp.Data.LowStock || !pickResp.Data.PurchaseAutoCreated || pickResp.Data.PurchaseReqID == 0 || pickResp.Data.PurchaseReqCode == "" {
		t.Fatalf("unexpected first pick response: %+v", pickResp.Data)
	}
	env.db.First(&checkMat, mat.ID)
	if math.Abs(checkMat.Stock-8) > 0.01 {
		t.Fatalf("expected DB material stock=8, got %v", checkMat.Stock)
	}
	var txnCount, prCount int64
	env.db.Model(&BizMaterialTxn{}).Where("material_id = ? AND kind = ?", mat.ID, "out").Count(&txnCount)
	env.db.Model(&BizPurchaseReq{}).Where("plant_id = ? AND status = ?", 1, "pending_region").Count(&prCount)
	if txnCount != 1 || prCount != 1 {
		t.Fatalf("expected 1 out txn and 1 pending purchase req, got txn=%d pr=%d", txnCount, prCount)
	}

	// 3. 再次领料 2 套 => 库存扣至 6 (< 安全库存 10)，采购单幂等不重复生成，复用同一待审采购单
	w = t41SludgeDoJSON(t, r, http.MethodPost, "/api/biz/t41-sludge-chem/wo-picks", map[string]any{
		"workOrderId": wo.ID,
		"materialId":  mat.ID,
		"qty":         2,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("second wo-pick failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var pickResp2 struct {
		Data struct {
			StockAfter          float64 `json:"stockAfter"`
			PurchaseAutoCreated bool    `json:"purchaseAutoCreated"`
			PurchaseReqID       uint    `json:"purchaseReqId"`
			PurchaseReqCode     string  `json:"purchaseReqCode"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pickResp2); err != nil {
		t.Fatal(err)
	}
	if math.Abs(pickResp2.Data.StockAfter-6) > 0.01 || pickResp2.Data.PurchaseAutoCreated || pickResp2.Data.PurchaseReqID != pickResp.Data.PurchaseReqID {
		t.Fatalf("expected idempotent reuse of existing pending PR, got %+v", pickResp2.Data)
	}
	env.db.Model(&BizPurchaseReq{}).Where("plant_id = ? AND status = ?", 1, "pending_region").Count(&prCount)
	if prCount != 1 {
		t.Fatalf("expected purchase req count to remain 1 (idempotent), got %d", prCount)
	}
}

func TestT41SludgeChemDemoPolishEmptyAndIdempotent(t *testing.T) {
	// 1. 空库（无 plants 表）守卫
	emptyDB, err := gorm.Open(sqlite.Open("file:t41_demo_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT41SludgeChemDemoData(emptyDB); err != nil {
		t.Fatalf("empty db polish should be no-op: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T41SludgeManifest{}) {
		t.Fatalf("empty db polish should not create tables when plants table missing")
	}

	// 2. 有 plants 表但 0 行守卫
	if err := emptyDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT41SludgeChemDemoData(emptyDB); err != nil {
		t.Fatalf("zero-plant db polish should be no-op: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T41SludgeManifest{}) {
		t.Fatalf("zero-plant db polish should not create tables when plants has 0 rows")
	}

	// 3. 写入厂站后执行两次，验证数据存在且 100% 幂等
	if err := emptyDB.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "金湖污水处理厂", ShortName: "金湖厂"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT41SludgeChemDemoData(emptyDB); err != nil {
		t.Fatalf("first polish failed: %v", err)
	}
	var m1, r1, d1, p1 int64
	emptyDB.Model(&T41SludgeManifest{}).Count(&m1)
	emptyDB.Model(&T41ChemReconcile{}).Count(&r1)
	emptyDB.Model(&T41ChemDualLock{}).Count(&d1)
	emptyDB.Model(&T41WoMaterialPick{}).Count(&p1)
	if m1 == 0 || r1 == 0 || d1 == 0 || p1 == 0 {
		t.Fatalf("expected seeded demo rows, got manifests=%d reconciles=%d locks=%d picks=%d", m1, r1, d1, p1)
	}

	// 第二次执行应完全幂等，条数不变
	if err := PolishT41SludgeChemDemoData(emptyDB); err != nil {
		t.Fatalf("second polish failed: %v", err)
	}
	var m2, r2, d2, p2 int64
	emptyDB.Model(&T41SludgeManifest{}).Count(&m2)
	emptyDB.Model(&T41ChemReconcile{}).Count(&r2)
	emptyDB.Model(&T41ChemDualLock{}).Count(&d2)
	emptyDB.Model(&T41WoMaterialPick{}).Count(&p2)
	if m1 != m2 || r1 != r2 || d1 != d2 || p1 != p2 {
		t.Fatalf("polish is not idempotent: before=(%d,%d,%d,%d) after=(%d,%d,%d,%d)", m1, r1, d1, p1, m2, r2, d2, p2)
	}
}
