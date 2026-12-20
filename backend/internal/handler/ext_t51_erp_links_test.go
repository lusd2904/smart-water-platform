package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t51ErpTestEnv struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func newT51ErpTestEnv(t *testing.T) *t51ErpTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t51erp_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	allModels := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{},
		&BizMaterial{}, &BizMaterialTxn{}, &BizSupplier{}, &BizPurchaseReq{}, &BizPurchaseItem{}, &BizPurchaseFlow{},
		&T48AnnualBudget{}, &T49BudgetTxn{}, &T48ArAgingLedger{},
		&T42CisAccount{},
	)
	if err := db.AutoMigrate(allModels...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "江南水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南净水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北再生水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南净水厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北再生水厂", ShortName: "城北厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "集团管理员", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhao_m", Name: "赵明", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "qian_l", Name: "钱琳", RoleID: 1, OrgID: 2})

	env := &t51ErpTestEnv{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		plants: []uint{1},
	}
	api := env.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   env.userID,
			Role:     "admin",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: env.plants,
		})
		c.Next()
	})
	env.h.registerT41GroupCore(api)
	env.h.registerT50EamScm(api)
	env.h.registerT50PppContract(api)
	env.h.registerT48CisMeter(api)
	return env
}

func t51DoJSON(t *testing.T, r *gin.Engine, method, path string, body any) (int, map[string]any) {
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
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("invalid json response (%d): %s", w.Code, w.Body.String())
	}
	return w.Code, res
}

func TestT51Link1ProjectTransferToFixedAssetCard(t *testing.T) {
	env := newT51ErpTestEnv(t)

	// 1. 新建工程 -> 竣工验收 -> 一键转固，验证事务内自动生成对应折旧卡片
	spec := []map[string]any{
		{"code": "BLW-101", "name": "磁悬浮鼓风机", "category": "鼓风机", "model": "Mag100", "maker": "苏鼓", "powerKw": 110, "critical": true},
		{"code": "FM-102", "name": "进水电磁流量计", "category": "仪表", "model": "DN600", "maker": "川仪", "powerKw": 0.2, "critical": false},
	}
	code, createRes := t51DoJSON(t, env.r, http.MethodPost, "/api/biz/t41-group/projects", map[string]any{
		"projCode":       "PRJ-T51-001",
		"projName":       "城南厂曝气节能改造",
		"plantId":        1,
		"projType":       "提标改造",
		"budgetWan":      300,
		"contractWan":    240,
		"progressPct":    95,
		"status":         "accepted",
		"assetEquipSpec": spec,
	})
	if code != http.StatusOK {
		t.Fatalf("create project failed: %d %v", code, createRes)
	}
	projID := uint(createRes["data"].(map[string]any)["project"].(map[string]any)["id"].(float64))

	code, transRes := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t41-group/projects/%d/transfer-assets", projID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("transfer assets failed: %d %v", code, transRes)
	}

	var cards []T50FixedAssetCard
	env.h.DB.Where("project_id = ?", projID).Order("asset_code ASC").Find(&cards)
	if len(cards) != 2 {
		t.Fatalf("expected 2 fixed asset cards created, got %d", len(cards))
	}
	if cards[0].AssetCode != "FA-PRJ-PRJ-T51-001-1" || cards[1].AssetCode != "FA-PRJ-PRJ-T51-001-2" {
		t.Fatalf("unexpected asset codes: %s, %s", cards[0].AssetCode, cards[1].AssetCode)
	}
	if math.Abs(cards[0].OriginalValWan-120) > 0.01 || math.Abs(cards[1].OriginalValWan-120) > 0.01 {
		t.Fatalf("expected evenly split original value 120, got %.2f / %.2f", cards[0].OriginalValWan, cards[1].OriginalValWan)
	}
	if cards[0].EquipmentID == 0 || cards[0].EquipmentCode == "" || cards[0].ProjectCode != "PRJ-T51-001" {
		t.Fatalf("missing link fields on card: %+v", cards[0])
	}
	if cards[1].AssetCategory != "instrument_it" {
		t.Fatalf("expected instrument_it category for flow meter, got %s", cards[1].AssetCategory)
	}
	if cards[0].MonthlyDepWan <= 0 || cards[0].NetBookValWan != cards[0].OriginalValWan {
		t.Fatalf("metrics not synced: monthly=%.4f nbv=%.2f", cards[0].MonthlyDepWan, cards[0].NetBookValWan)
	}

	// 2. 历史已转固工程（contractWan=0 走 budgetWan 保底）通过 sync-from-projects 幂等补建
	legacy := T41WaterProject{
		ProjCode:           "PRJ-LEGACY-002",
		ProjName:           "历史管网改造",
		PlantID:            1,
		ProjType:           "管网改造",
		BudgetWan:          80,
		ContractWan:        0,
		ChangeAccumWan:     0,
		Status:             "transferred",
		TransferredToAsset: true,
		AssetPrefix:        "T41LEG",
	}
	if err := env.h.DB.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	legDev := model.Device{PlantID: 1, Code: "T41LEG-PIPE-1", Name: "DN400球墨铸铁管", Category: "管网", Status: "running"}
	if err := env.h.DB.Create(&legDev).Error; err != nil {
		t.Fatal(err)
	}
	// 其他厂站工程不应被当前厂站同步
	otherProj := T41WaterProject{
		ProjCode:           "PRJ-OTHER-P2",
		ProjName:           "城北厂工程",
		PlantID:            2,
		ProjType:           "水厂扩建",
		BudgetWan:          100,
		ContractWan:        90,
		Status:             "transferred",
		TransferredToAsset: true,
	}
	if err := env.h.DB.Create(&otherProj).Error; err != nil {
		t.Fatal(err)
	}

	code, syncRes := t51DoJSON(t, env.r, http.MethodPost, "/api/biz/t50-eam-scm/assets/sync-from-projects", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("sync-from-projects failed: %d %v", code, syncRes)
	}
	sData := syncRes["data"].(map[string]any)
	if int(sData["createdCount"].(float64)) != 1 || int(sData["skippedCount"].(float64)) != 2 {
		t.Fatalf("expected created=1 skipped=2, got %v", sData)
	}
	var legCard T50FixedAssetCard
	env.h.DB.Where("asset_code = ?", "FA-PRJ-PRJ-LEGACY-002-1").First(&legCard)
	if math.Abs(legCard.OriginalValWan-80) > 0.01 || legCard.EquipmentID != legDev.ID {
		t.Fatalf("legacy card mismatch: %+v", legCard)
	}

	// 再次执行应全部跳过，幂等无重复
	code, syncRes2 := t51DoJSON(t, env.r, http.MethodPost, "/api/biz/t50-eam-scm/assets/sync-from-projects", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("second sync failed: %d %v", code, syncRes2)
	}
	sData2 := syncRes2["data"].(map[string]any)
	if int(sData2["createdCount"].(float64)) != 0 || int(sData2["skippedCount"].(float64)) != 3 {
		t.Fatalf("expected idempotent created=0 skipped=3, got %v", sData2)
	}

	// 3. link-options 返回当前可见厂站设备与工程
	code, optRes := t51DoJSON(t, env.r, http.MethodGet, "/api/biz/t50-eam-scm/link-options", nil)
	if code != http.StatusOK {
		t.Fatalf("link-options failed: %d %v", code, optRes)
	}
	optData := optRes["data"].(map[string]any)
	devs := optData["devices"].([]any)
	projs := optData["projects"].([]any)
	if len(devs) != 3 || len(projs) != 2 {
		t.Fatalf("expected 3 visible devices & 2 visible projects, got devs=%d projs=%d", len(devs), len(projs))
	}
}

func TestT51Link2VmiReplenishToPurchaseReq(t *testing.T) {
	env := newT51ErpTestEnv(t)

	// 准备合格供应商与缺料 VMI 台账
	sup := T50ScmSupplier{
		SupplierCode: "SUP-CHEM-01",
		PlantID:      1,
		SupplierName: "江苏碧源化工",
		Category:     "chemical",
		QualityScore: 92, DeliveryScore: 90, PriceScore: 88, ServiceScore: 90,
		TotalScore: 90, RatingGrade: "A", Status: "active",
	}
	env.h.DB.Create(&sup)
	stock := T50ChemVmiStock{
		StockCode:      "VMI-PAC-T51",
		PlantID:        1,
		ChemName:       "聚合氯化铝 PAC",
		SpecGrade:      "Al2O3 ≥ 10%",
		SupplierCode:   sup.SupplierCode,
		SupplierName:   sup.SupplierName,
		CurrentStockT:  10,
		AvgDailyUseT:   5,
		LeadTimeDays:   2,
		SafetyDays:     3,
		MaxCapT:        60,
		UnitPriceYuanT: 1800,
	}
	t50EamScmCalcVmi(&stock)
	env.h.DB.Create(&stock)

	code, repRes := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-eam-scm/vmi-stocks/%d/replenish", stock.ID), map[string]any{
		"orderQtyT":    15,
		"supplierCode": sup.SupplierCode,
		"note":         "防寒汛期备药",
	})
	if code != http.StatusOK {
		t.Fatalf("replenish failed: %d %v", code, repRes)
	}
	rData := repRes["data"].(map[string]any)
	prCode, _ := rData["purchaseCode"].(string)
	if !strings.HasPrefix(prCode, "PR-VMI-") || len(prCode) > 32 {
		t.Fatalf("unexpected purchaseCode: %q", prCode)
	}

	var pr BizPurchaseReq
	if err := env.h.DB.Where("code = ?", prCode).First(&pr).Error; err != nil {
		t.Fatalf("BizPurchaseReq not created: %v", err)
	}
	if pr.PlantID != 1 || pr.OrgPath != "/1/2/" || pr.Status != "pending_region" || pr.Applicant != "赵明" || pr.ApplicantID != 10 {
		t.Fatalf("unexpected purchase req fields: %+v", pr)
	}
	if math.Abs(pr.Amount-27000) > 0.01 {
		t.Fatalf("expected amount 27000 yuan, got %.2f", pr.Amount)
	}
	if !strings.Contains(pr.Title, "聚合氯化铝") || !strings.Contains(pr.Title, "15.00") {
		t.Fatalf("title should contain chem name and qty: %q", pr.Title)
	}

	var item BizPurchaseItem
	if err := env.h.DB.Where("req_id = ?", pr.ID).First(&item).Error; err != nil {
		t.Fatalf("BizPurchaseItem not created: %v", err)
	}
	if item.Qty != 15 || item.Price != 1800 || item.Amount != 27000 || item.Unit != "吨" {
		t.Fatalf("unexpected purchase item: %+v", item)
	}

	var updatedStock T50ChemVmiStock
	env.h.DB.First(&updatedStock, stock.ID)
	if updatedStock.LastPurchaseCode != prCode || updatedStock.PendingOrderT != 15 {
		t.Fatalf("stock not updated with purchase code: %+v", updatedStock)
	}

	// 同秒内再次补货应生成不同的唯一采购申请单号
	code, repRes2 := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-eam-scm/vmi-stocks/%d/replenish", stock.ID), map[string]any{
		"orderQtyT": 5,
	})
	if code != http.StatusOK {
		t.Fatalf("second replenish failed: %d %v", code, repRes2)
	}
	prCode2 := repRes2["data"].(map[string]any)["purchaseCode"].(string)
	if prCode2 == "" || prCode2 == prCode || len(prCode2) > 32 {
		t.Fatalf("second purchaseCode should be distinct and <=32 chars: first=%q second=%q", prCode, prCode2)
	}
}

func TestT51Link3PppConfirmToArAgingLedger(t *testing.T) {
	env := newT51ErpTestEnv(t)

	con := T50PppConcession{
		ProjectCode:         "PPP-SZ-2026",
		PlantID:             1,
		ProjectName:         "城南再生水 PPP 一期",
		ModeType:            "PPP",
		GrantorGov:          "苏州市吴中区财政局",
		DesignCapWanM3D:     10,
		GuaranteedRatioPct:  80,
		BaseUnitPrice:       2.0,
		ExcessDiscountRatio: 0.7,
		ProjStatus:          "operating",
	}
	env.h.DB.Create(&con)
	settle := T50PppTakeOrPay{
		SettleCode:       "TOP-202612-001",
		PlantID:          1,
		ConcessionID:     con.ID,
		ProjectCode:      con.ProjectCode,
		PeriodMonth:      "2026-12",
		DaysInMonth:      31,
		GuaranteedVolWan: 248,
		ActualVolWan:     240,
		ShortfallVolWan:  8,
		BasePriceYuan:    2.0,
		GuaranteedFeeWan: 496,
		KpiScore:         95,
		PerfFactor:       1.0,
		PayableFeeWan:    496,
		SettleStatus:     "draft",
	}
	env.h.DB.Create(&settle)

	code, res := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-ppp-contract/take-or-pay/%d/confirm", settle.ID), map[string]any{
		"action": "confirm",
		"note":   "区财政对账无误",
	})
	if code != http.StatusOK {
		t.Fatalf("confirm take-or-pay failed: %d %v", code, res)
	}

	var updated T50PppTakeOrPay
	env.h.DB.First(&updated, settle.ID)
	if updated.SettleStatus != "confirmed" || updated.ArLedgerID == 0 || updated.ArLedgerCode != "AR-PPP-TOP-202612-001" {
		t.Fatalf("settlement missing AR link: %+v", updated)
	}

	var ar T48ArAgingLedger
	if err := env.h.DB.First(&ar, updated.ArLedgerID).Error; err != nil {
		t.Fatalf("AR aging ledger not found: %v", err)
	}
	if ar.LedgerCode != "AR-PPP-TOP-202612-001" || ar.CustomerType != "gov_ppp" || ar.AgingBucket != "0-30" {
		t.Fatalf("unexpected AR ledger fields: %+v", ar)
	}
	if ar.ReceivableWan != 496 || ar.CollectedWan != 0 || ar.OutstandingWan != 496 || ar.DunningStatus != "normal" {
		t.Fatalf("unexpected AR amounts/status: %+v", ar)
	}
	if ar.CustomerName != "苏州市吴中区财政局" || ar.ContractNo != "PPP-SZ-2026" || ar.Period != "2026-12" {
		t.Fatalf("unexpected AR metadata: %+v", ar)
	}

	// 重复确认应被拒绝，且不会产生重复 AR 台账
	code, _ = t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-ppp-contract/take-or-pay/%d/confirm", settle.ID), map[string]any{
		"action": "confirm",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("duplicate confirm should return 400, got %d", code)
	}
	var cnt int64
	env.h.DB.Model(&T48ArAgingLedger{}).Where("ledger_code = ?", "AR-PPP-TOP-202612-001").Count(&cnt)
	if cnt != 1 {
		t.Fatalf("expected exactly 1 AR ledger, got %d", cnt)
	}
}

func TestT51Link4ExpenseContractPayDeductsBudget(t *testing.T) {
	env := newT51ErpTestEnv(t)

	year := time.Now().Year()
	bud := T48AnnualBudget{
		BudgetCode:      fmt.Sprintf("BUD-CHEM-%d-01", year),
		PlantID:         1,
		BudgetYear:      year,
		CostCenter:      "制水生产",
		Category:        "药剂费",
		AnnualBudgetWan: 100,
		ExecutedWan:     70,
		ExecRatePct:     70,
		AlertLevel:      "green",
		Status:          "active",
	}
	env.h.DB.Create(&bud)

	expCT := T50GroupContract{
		ContractNo:       "CON-EXP-2026-01",
		PlantID:          1,
		ContractName:     "年度药剂框架采购合同",
		Direction:        "expense",
		Category:         "chemical",
		CounterpartyName: "江苏碧源化工",
		OriginalAmtWan:   60,
		CurrentAmtWan:    60,
		ContractStatus:   "executing",
	}
	env.h.DB.Create(&expCT)
	ms1 := T50ContractMilestone{
		MilestoneCode: "MS-EXP-01",
		PlantID:       1,
		ContractID:    expCT.ID,
		ContractNo:    expCT.ContractNo,
		SeqNo:         1,
		NodeName:      "首批到货付款",
		PlanAmtWan:    20,
		ActualAmtWan:  20,
		InvoiceNo:     "INV-2026-001",
		ApplicantName: "钱琳",
		NodeStatus:    "submitted",
	}
	ms2 := T50ContractMilestone{
		MilestoneCode: "MS-EXP-02",
		PlantID:       1,
		ContractID:    expCT.ID,
		ContractNo:    expCT.ContractNo,
		SeqNo:         2,
		NodeName:      "二批尾款",
		PlanAmtWan:    15,
		ActualAmtWan:  15,
		InvoiceNo:     "INV-2026-002",
		ApplicantName: "钱琳",
		NodeStatus:    "submitted",
	}
	env.h.DB.Create(&ms1)
	env.h.DB.Create(&ms2)

	// 第 1 笔付款 20 万：预算 70 -> 90（90% 黄灯）
	code, payRes1 := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-ppp-contract/milestones/%d/pay", ms1.ID), map[string]any{
		"action":       "pay",
		"approverName": "赵明",
		"paidDate":     fmt.Sprintf("%d-06-15", year),
	})
	if code != http.StatusOK {
		t.Fatalf("pay milestone 1 failed: %d %v", code, payRes1)
	}
	var gotMS1 T50ContractMilestone
	env.h.DB.First(&gotMS1, ms1.ID)
	if gotMS1.BudgetID != bud.ID || gotMS1.BudgetCode != bud.BudgetCode || gotMS1.BudgetTxnCode == "" {
		t.Fatalf("milestone 1 missing budget linkage: %+v", gotMS1)
	}
	var gotBud T48AnnualBudget
	env.h.DB.First(&gotBud, bud.ID)
	if gotBud.ExecutedWan != 90 || gotBud.ExecRatePct != 90 || gotBud.AlertLevel != "yellow" {
		t.Fatalf("expected budget 90/90%%/yellow, got %.2f/%.2f%%/%s", gotBud.ExecutedWan, gotBud.ExecRatePct, gotBud.AlertLevel)
	}
	var txn1 T49BudgetTxn
	if err := env.h.DB.Where("txn_code = ?", gotMS1.BudgetTxnCode).First(&txn1).Error; err != nil {
		t.Fatalf("T49BudgetTxn not created: %v", err)
	}
	if txn1.TxnType != "expense" || txn1.TxnStatus != "approved" || txn1.AmountWan != 20 || txn1.ApproverName != "赵明" {
		t.Fatalf("unexpected budget txn: %+v", txn1)
	}
	if !strings.Contains(txn1.Summary, expCT.ContractNo) || !strings.Contains(txn1.Summary, ms1.MilestoneCode) {
		t.Fatalf("budget txn summary should cite contract and milestone: %q", txn1.Summary)
	}

	// 第 2 笔付款 15 万：预算 90 -> 105（105% 红灯）
	code, payRes2 := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-ppp-contract/milestones/%d/pay", ms2.ID), map[string]any{
		"action":       "pay",
		"approverName": "赵明",
		"paidDate":     fmt.Sprintf("%d-06-20", year),
	})
	if code != http.StatusOK {
		t.Fatalf("pay milestone 2 failed: %d %v", code, payRes2)
	}
	env.h.DB.First(&gotBud, bud.ID)
	if gotBud.ExecutedWan != 105 || gotBud.ExecRatePct != 105 || gotBud.AlertLevel != "red" {
		t.Fatalf("expected budget 105/105%%/red, got %.2f/%.2f%%/%s", gotBud.ExecutedWan, gotBud.ExecRatePct, gotBud.AlertLevel)
	}

	// 收入合同收款不应扣减预算
	incCT := T50GroupContract{
		ContractNo:       "CON-INC-2026-01",
		PlantID:          1,
		ContractName:     "再生水供应协议",
		Direction:        "income",
		Category:         "reclaimed",
		CounterpartyName: "工业园管委会",
		OriginalAmtWan:   50,
		CurrentAmtWan:    50,
		ContractStatus:   "executing",
	}
	env.h.DB.Create(&incCT)
	msInc := T50ContractMilestone{
		MilestoneCode: "MS-INC-01",
		PlantID:       1,
		ContractID:    incCT.ID,
		ContractNo:    incCT.ContractNo,
		SeqNo:         1,
		NodeName:      "首期收款",
		PlanAmtWan:    10,
		ActualAmtWan:  10,
		InvoiceNo:     "INV-INC-001",
		ApplicantName: "钱琳",
		NodeStatus:    "submitted",
	}
	env.h.DB.Create(&msInc)
	code, _ = t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-ppp-contract/milestones/%d/pay", msInc.ID), map[string]any{
		"action":       "pay",
		"approverName": "赵明",
	})
	if code != http.StatusOK {
		t.Fatalf("income milestone pay failed: %d", code)
	}
	env.h.DB.First(&gotBud, bud.ID)
	if gotBud.ExecutedWan != 105 {
		t.Fatalf("income contract should not deduct budget, got %.2f", gotBud.ExecutedWan)
	}
	var gotMSInc T50ContractMilestone
	env.h.DB.First(&gotMSInc, msInc.ID)
	if gotMSInc.BudgetID != 0 || gotMSInc.BudgetTxnCode != "" {
		t.Fatalf("income milestone should not link budget: %+v", gotMSInc)
	}
}

func TestT51Link5CisAccountsAndRotateSync(t *testing.T) {
	env := newT51ErpTestEnv(t)

	acct := T42CisAccount{
		AccountCode:  "KH-T51-0001",
		PlantID:      1,
		CustomerName: "桂花新村 3 幢 201",
		CustomerType: "居民",
		Address:      "吴中区桂花路 18 号",
		MeterCode:    "WM-OLD-001",
		MeterDnMm:    20,
		PrevReading:  80,
		LastReading:  100,
		Status:       "normal",
	}
	otherAcct := T42CisAccount{
		AccountCode:  "KH-P2-9999",
		PlantID:      2,
		CustomerName: "城北用户",
		CustomerType: "商业",
		MeterCode:    "WM-P2-001",
		Status:       "normal",
	}
	env.h.DB.Create(&acct)
	env.h.DB.Create(&otherAcct)

	// 1. GET /api/biz/t48-cis/cis-accounts 支持关键字与厂站权限过滤
	code, optRes := t51DoJSON(t, env.r, http.MethodGet, "/api/biz/t48-cis/cis-accounts?keyword=桂花", nil)
	if code != http.StatusOK {
		t.Fatalf("cis-accounts failed: %d %v", code, optRes)
	}
	list := optRes["data"].(map[string]any)["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["accountCode"] != "KH-T51-0001" {
		t.Fatalf("unexpected cis-accounts list: %v", list)
	}

	// 2. 准备到期旧表与检定合格新表
	nextDue := time.Now().AddDate(2, 0, 0).Format("2006-01-02")
	oldMeter := T48CisWaterMeter{
		MeterCode:      "WM-OLD-001",
		PlantID:        1,
		AccountNo:      acct.AccountCode,
		CustomerName:   acct.CustomerName,
		CaliberDn:      20,
		MeterType:      "mechanical_wet",
		VerifyCertNo:   "CERT-OLD-1",
		LastVerifyDate: "2020-01-01",
		CycleYears:     6,
		NextDueDate:    "2026-01-01",
		LastReading:    100,
		TotalVolumeM3:  100,
		Status:         "due_rotate",
	}
	newMeter := T48CisWaterMeter{
		MeterCode:      "WM-NEW-001",
		PlantID:        1,
		CaliberDn:      20,
		MeterType:      "nb_ultrasonic",
		VerifyCertNo:   "CERT-NEW-1",
		LastVerifyDate: time.Now().Format("2006-01-02"),
		CycleYears:     6,
		NextDueDate:    nextDue,
		LastReading:    0,
		Status:         "in_stock",
	}
	env.h.DB.Create(&oldMeter)
	env.h.DB.Create(&newMeter)

	oldEnd := 142.5
	newInit := 1.2
	code, rotRes := t51DoJSON(t, env.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-cis/meters/%d/rotate", oldMeter.ID), map[string]any{
		"oldEndReading":  oldEnd,
		"newInitReading": newInit,
		"newMeterCode":   "WM-NEW-001",
		"note":           "JJG 162 到期强检轮换不断账",
	})
	if code != http.StatusOK {
		t.Fatalf("rotate failed: %d %v", code, rotRes)
	}

	var gotOld, gotNew T48CisWaterMeter
	env.h.DB.First(&gotOld, oldMeter.ID)
	env.h.DB.First(&gotNew, newMeter.ID)
	if gotOld.Status != "scrapped" || gotOld.LastReading != 142.5 || gotOld.TotalVolumeM3 != 142.5 || gotOld.ReplacedByCode != "WM-NEW-001" {
		t.Fatalf("old meter mismatch: %+v", gotOld)
	}
	if gotNew.Status != "installed" || gotNew.AccountNo != "KH-T51-0001" || gotNew.LastReading != 1.2 {
		t.Fatalf("new meter mismatch: %+v", gotNew)
	}

	var gotAcct T42CisAccount
	env.h.DB.First(&gotAcct, acct.ID)
	if gotAcct.MeterCode != "WM-NEW-001" || gotAcct.PrevReading != 1.2 || gotAcct.LastReading != 1.2 {
		t.Fatalf("account not synced seamlessly after rotate: %+v", gotAcct)
	}
}
