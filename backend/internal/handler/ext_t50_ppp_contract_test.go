package handler

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t50PppConTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	role   string
	plants []uint
}

func t50PppConTestEnv(t *testing.T) *t50PppConTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t50pppcon_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南净水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北再生水厂", Type: "plant"},
		{Base: model.Base{ID: 4}, Path: "/1/4/", Code: "P3", Name: "东郊再生水厂", Type: "plant"},
		{Base: model.Base{ID: 5}, Path: "/1/5/", Code: "P4", Name: "高新污泥厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南净水厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北再生水厂", ShortName: "城北厂", Capacity: 15},
		{Base: model.Base{ID: 3}, OrgID: 4, Name: "东郊再生水厂", ShortName: "东郊厂", Capacity: 10},
		{Base: model.Base{ID: 4}, OrgID: 5, Name: "高新污泥厂", ShortName: "高新厂", Capacity: 8.5},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "集团管理员", Perms: "*"})
	db.Create(&model.Role{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂站经理", Perms: ""})
	db.Create(&BizRolePerm{RoleCode: "plant_mgr", Menus: "finance,project", Buttons: "finance.edit,project.edit"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "chen_zy", Name: "陈志远", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "huang_f", Name: "黄芳", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "zhou_mh", Name: "周明辉", RoleID: 2, OrgID: 2})

	ctx := &t50PppConTestCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		role:   "admin",
		plants: []uint{1, 3},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     ctx.role,
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT50PppContract(api)
	return ctx
}

func t50PppConDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 非法 JSON (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func t50PppConMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	f, ok := m["id"].(float64)
	if !ok || f <= 0 {
		t.Fatalf("期望有效 id，实际: %v", m)
	}
	return strconv.Itoa(int(f))
}

func t50PppConApprox(a, b float64) bool {
	return math.Abs(a-b) < 0.01
}

func TestT50PppConPriceAdjustFormulaGatesAndWriteback(t *testing.T) {
	ctx := t50PppConTestEnv(t)

	// 创建测试特许经营项目（基准单价 2.00 元/m³，触发阈值 5.0%）
	code, res := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/concessions", map[string]any{
		"plantId":             1,
		"projectCode":         "PPP-T50-TEST-01",
		"projectName":         "江南水务特许测试项目",
		"modeType":            "PPP",
		"grantorGov":          "苏州市水务局",
		"totalInvestWan":      30000,
		"concessionYears":     25,
		"startDate":           "2020-01-01",
		"handbackDate":        "2045-01-01",
		"designCapWanM3D":     10,
		"guaranteedRatioPct":  80,
		"baseUnitPrice":       2.0,
		"excessDiscountRatio": 0.45,
		"adjustCycleYears":    3,
		"triggerThresholdPct": 5.0,
		"handbackReserveWan":  1000,
		"targetReserveWan":    2500,
	})
	if code != http.StatusOK {
		t.Fatalf("创建特许经营项目失败: %d %v", code, res)
	}
	conIDStr := t50PppConMustID(t, res["data"].(map[string]any))
	conID, _ := strconv.Atoi(conIDStr)

	// 1. 五项权重合计 != 1.00 必须拦 400
	code, _ = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/simulate", map[string]any{
		"concessionId":  conID,
		"dryRun":        true,
		"weightPower":   0.30,
		"weightChem":    0.20,
		"weightLabor":   0.20,
		"weightCpi":     0.15,
		"weightFixed":   0.10, // 合计 0.95 != 1.0
		"deltaPowerPct": 10,
		"deltaChemPct":  10,
		"deltaLaborPct": 10,
		"deltaCpiPct":   5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("五权重合计不为 1 必须返 400，实际 %d", code)
	}

	// 2. 未达触发阈值（综合涨幅 < 5%）dryRun 允许，正式提交必须拦 400
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/simulate", map[string]any{
		"concessionId":  conID,
		"dryRun":        true,
		"weightPower":   0.28,
		"weightChem":    0.16,
		"weightLabor":   0.22,
		"weightCpi":     0.19,
		"weightFixed":   0.15,
		"deltaPowerPct": 3.0,
		"deltaChemPct":  2.0,
		"deltaLaborPct": 3.0,
		"deltaCpiPct":   1.0, // 0.84 + 0.32 + 0.66 + 0.19 = 2.01%
	})
	if code != http.StatusOK {
		t.Fatalf("dryRun 试算失败: %d %v", code, res)
	}
	dry := res["data"].(map[string]any)
	if dry["triggerMet"].(bool) || !t50PppConApprox(dry["compositeIndexPct"].(float64), 2.01) {
		t.Fatalf("期望 triggerMet=false, composite=2.01%%，实际 %v", dry)
	}

	code, _ = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/simulate", map[string]any{
		"concessionId":  conID,
		"dryRun":        false,
		"adjustStage":   "submitted",
		"weightPower":   0.28,
		"weightChem":    0.16,
		"weightLabor":   0.22,
		"weightCpi":     0.19,
		"weightFixed":   0.15,
		"deltaPowerPct": 3.0,
		"deltaChemPct":  2.0,
		"deltaLaborPct": 3.0,
		"deltaCpiPct":   1.0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未达触发阈值且无特殊政策依据必须拦 400，实际 %d", code)
	}

	// 3. 达标测算并正式提交（0.28*10 + 0.16*12 + 0.22*9 + 0.19*4 = 2.8+1.92+1.98+0.76 = 7.46%）
	//    新单价 = 2.00 * (1 + 0.0746) = 2.1492 元/m³
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/simulate", map[string]any{
		"concessionId":  conID,
		"dryRun":        false,
		"adjustStage":   "submitted",
		"applicantName": "陈志远",
		"weightPower":   0.28,
		"weightChem":    0.16,
		"weightLabor":   0.22,
		"weightCpi":     0.19,
		"weightFixed":   0.15,
		"deltaPowerPct": 10.0,
		"deltaChemPct":  12.0,
		"deltaLaborPct": 9.0,
		"deltaCpiPct":   4.0,
	})
	if code != http.StatusOK {
		t.Fatalf("达标提交调价申请失败: %d %v", code, res)
	}
	adjData := res["data"].(map[string]any)
	adjID := t50PppConMustID(t, adjData)
	if !t50PppConApprox(adjData["compositeIndexPct"].(float64), 7.46) || !t50PppConApprox(adjData["proposedPriceYuan"].(float64), 2.1492) {
		t.Fatalf("调价公式精算不符: %v", adjData)
	}

	// 4. 同人审批必须拦 400
	code, _ = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/"+adjID+"/approve", map[string]any{
		"action":       "approve",
		"approverName": "陈志远",
		"hearingRefNo": "苏发改价〔2026〕99号",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("调价同人审批必须拦 400，实际 %d", code)
	}

	// 5. 缺少听证批复文号必须拦 400
	code, _ = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/"+adjID+"/approve", map[string]any{
		"action":       "approve",
		"approverName": "黄芳",
		"hearingRefNo": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺听证批复文号必须拦 400，实际 %d", code)
	}

	// 6. 异人审批带文号通过，并原子回写主表新单价与调价日期
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/"+adjID+"/approve", map[string]any{
		"action":            "approve",
		"approverName":      "黄芳",
		"hearingRefNo":      "苏发改价〔2026〕99号",
		"approvedPriceYuan": 2.15,
		"effectiveDate":     "2026-12-20",
	})
	if code != http.StatusOK {
		t.Fatalf("异人审批调价失败: %d %v", code, res)
	}
	var updatedCon T50PppConcession
	ctx.h.DB.First(&updatedCon, conID)
	if !t50PppConApprox(updatedCon.BaseUnitPrice, 2.15) || updatedCon.LastAdjustDate != "2026-12-20" || updatedCon.ProjStatus != "operating" {
		t.Fatalf("批复未原子回写主表: price=%v date=%v status=%v", updatedCon.BaseUnitPrice, updatedCon.LastAdjustDate, updatedCon.ProjStatus)
	}
}

func TestT50PppConTakeOrPayExactFormulaAndFourKpiTiers(t *testing.T) {
	ctx := t50PppConTestEnv(t)

	// 创建项目：10 万m³/d，30 天保底比例 80% => 保底水量 240 万m³；基本单价 2.00；超额折价 0.50 => 超额单价 1.00
	code, res := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/concessions", map[string]any{
		"plantId":             1,
		"projectCode":         "BOT-TOP-TEST-01",
		"projectName":         "保底水量测算测试项目",
		"modeType":            "BOT",
		"grantorGov":          "吴中区水务局",
		"totalInvestWan":      20000,
		"concessionYears":     25,
		"startDate":           "2021-01-01",
		"handbackDate":        "2046-01-01",
		"designCapWanM3D":     10,
		"guaranteedRatioPct":  80,
		"baseUnitPrice":       2.0,
		"excessDiscountRatio": 0.50,
	})
	if code != http.StatusOK {
		t.Fatalf("创建项目失败: %d %v", code, res)
	}
	conID, _ := strconv.Atoi(t50PppConMustID(t, res["data"].(map[string]any)))

	// 四档绩效系数 + 补差/超额精确算式
	cases := []struct {
		name     string
		period   string
		actual   float64
		kpi      float64
		wantSF   float64
		wantEx   float64
		wantGFee float64
		wantEFee float64
		wantFac  float64
		wantPay  float64
	}{
		{"欠量补差_优秀100%", "2026-04", 200, 92, 40, 0, 480, 0, 1.00, 480.00},
		{"超额折价_良好95%", "2026-06", 280, 85, 0, 40, 480, 40, 0.95, 494.00},
		{"恰好保底_合格85%", "2026-09", 240, 75, 0, 0, 480, 0, 0.85, 408.00},
		{"超额折价_预警70%", "2026-11", 300, 62, 0, 60, 480, 60, 0.70, 378.00},
	}

	var firstID string
	for i, tc := range cases {
		code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/take-or-pay/calculate", map[string]any{
			"concessionId": conID,
			"periodMonth":  tc.period,
			"actualVolWan": tc.actual,
			"kpiScore":     tc.kpi,
		})
		if code != http.StatusOK {
			t.Fatalf("[%s] 结算失败: %d %v", tc.name, code, res)
		}
		d := res["data"].(map[string]any)
		if i == 0 {
			firstID = t50PppConMustID(t, d)
		}
		if !t50PppConApprox(d["shortfallVolWan"].(float64), tc.wantSF) ||
			!t50PppConApprox(d["excessVolWan"].(float64), tc.wantEx) ||
			!t50PppConApprox(d["guaranteedFeeWan"].(float64), tc.wantGFee) ||
			!t50PppConApprox(d["excessFeeWan"].(float64), tc.wantEFee) ||
			!t50PppConApprox(d["perfFactor"].(float64), tc.wantFac) ||
			!t50PppConApprox(d["payableFeeWan"].(float64), tc.wantPay) {
			t.Fatalf("[%s] 算式不符: 实际 %v", tc.name, d)
		}
	}

	// 确认 -> 付款，已确认后禁止重复重算
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/take-or-pay/"+firstID+"/confirm", map[string]any{"action": "confirm"}); c != http.StatusOK {
		t.Fatalf("确认结算单失败: %d", c)
	}
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/take-or-pay/calculate", map[string]any{
		"concessionId": conID, "periodMonth": "2026-04", "actualVolWan": 210, "kpiScore": 95,
	}); c != http.StatusBadRequest {
		t.Fatalf("已确认月份重复重算必须拦 400，实际 %d", c)
	}
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/take-or-pay/"+firstID+"/confirm", map[string]any{"action": "pay"}); c != http.StatusOK {
		t.Fatalf("标记结清失败: %d", c)
	}
}

func TestT50PppConContractChangeAndAntiOverpaymentGate(t *testing.T) {
	ctx := t50PppConTestEnv(t)

	// 创建 100 万支出合同
	code, res := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/contracts", map[string]any{
		"plantId":          1,
		"contractNo":       "HT-OVERPAY-001",
		"contractName":     "泵站防超付测试工程合同",
		"direction":        "expense",
		"category":         "engineering",
		"counterpartyName": "华东建设测试单位",
		"originalAmtWan":   100.00,
		"retentionRatePct": 5.0,
		"signDate":         "2026-01-01",
		"expireDate":       "2027-12-31",
		"legalReviewer":    "顾文静",
	})
	if code != http.StatusOK {
		t.Fatalf("创建合同失败: %d %v", code, res)
	}
	ctID := t50PppConMustID(t, res["data"].(map[string]any))

	// 1. 变更超 10% 未填双审意见必须拦 400
	code, _ = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/contracts/"+ctID+"/change", map[string]any{
		"deltaAmtWan":  12.0,
		"reason":       "新增基坑支护工程量",
		"legalOpinion": "同意合规备案", // 缺总师意见
	})
	if code != http.StatusBadRequest {
		t.Fatalf("变更超 10%% 缺总师意见必须拦 400，实际 %d", code)
	}

	// 2. 补充法务+总师双审意见后放行 -> 现行总额 112.00 万
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/contracts/"+ctID+"/change", map[string]any{
		"deltaAmtWan":     12.0,
		"changeRefNo":     "QZ-2026-01",
		"reason":          "新增基坑支护工程量",
		"legalOpinion":    "条款合规无争议",
		"chiefEngOpinion": "现场地勘确需增补支护",
	})
	if code != http.StatusOK {
		t.Fatalf("带双审意见登记变更失败: %d %v", code, res)
	}
	if !t50PppConApprox(res["data"].(map[string]any)["currentAmtWan"].(float64), 112.00) {
		t.Fatalf("现行合同额应为 112.00，实际 %v", res["data"])
	}

	// 3. 添加 2 个里程碑：60 万 + 52.01 万（故意超 0.01 万）
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/contracts/"+ctID+"/milestones", map[string]any{
		"seqNo": 1, "nodeName": "首笔进度款", "planAmtWan": 60.00, "dueDate": "2026-06-30",
	})
	if code != http.StatusOK {
		t.Fatalf("创建里程碑1失败: %d", code)
	}
	ms1ID := t50PppConMustID(t, res["data"].(map[string]any))

	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/contracts/"+ctID+"/milestones", map[string]any{
		"seqNo": 2, "nodeName": "尾款节点", "planAmtWan": 52.01, "dueDate": "2026-12-30",
	})
	if code != http.StatusOK {
		t.Fatalf("创建里程碑2失败: %d", code)
	}
	ms2ID := t50PppConMustID(t, res["data"].(map[string]any))

	// 4. 缺发票号拦 400
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/milestones/"+ms1ID+"/pay", map[string]any{
		"action": "pay", "actualAmtWan": 60.00, "applicantName": "陈志远", "approverName": "黄芳",
	}); c != http.StatusBadRequest {
		t.Fatalf("缺发票号必须拦 400，实际 %d", c)
	}

	// 5. 同人审批拦 400
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/milestones/"+ms1ID+"/pay", map[string]any{
		"action": "pay", "actualAmtWan": 60.00, "invoiceNo": "FP-001", "applicantName": "黄芳", "approverName": "黄芳",
	}); c != http.StatusBadRequest {
		t.Fatalf("里程碑同人审批必须拦 400，实际 %d", c)
	}

	// 6. 里程碑1正常付款 60 万
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/milestones/"+ms1ID+"/pay", map[string]any{
		"action": "pay", "actualAmtWan": 60.00, "invoiceNo": "FP-001", "applicantName": "陈志远", "approverName": "黄芳",
	})
	if code != http.StatusOK {
		t.Fatalf("里程碑1付款失败: %d %v", code, res)
	}

	// 7. 里程碑2 超付哪怕 0.01 万（60.00 + 52.01 = 112.01 > 112.00）必须严格拦截 400！
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/milestones/"+ms2ID+"/pay", map[string]any{
		"action": "submit", "actualAmtWan": 52.01, "invoiceNo": "FP-002", "applicantName": "陈志远",
	}); c != http.StatusBadRequest {
		t.Fatalf("请款超付 0.01 万必须拦 400，实际 %d", c)
	}
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/milestones/"+ms2ID+"/pay", map[string]any{
		"action": "pay", "actualAmtWan": 52.01, "invoiceNo": "FP-002", "applicantName": "陈志远", "approverName": "黄芳",
	}); c != http.StatusBadRequest {
		t.Fatalf("付款超付 0.01 万必须拦 400，实际 %d", c)
	}

	// 8. 精确付 52.00 万（60.00 + 52.00 == 112.00）放行，且合同主表原子更新至 100%
	code, res = t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/milestones/"+ms2ID+"/pay", map[string]any{
		"action": "pay", "actualAmtWan": 52.00, "invoiceNo": "FP-002", "applicantName": "陈志远", "approverName": "黄芳",
	})
	if code != http.StatusOK {
		t.Fatalf("精确结清合同尾款失败: %d %v", code, res)
	}
	var ct T50GroupContract
	ctx.h.DB.First(&ct, ctID)
	if !t50PppConApprox(ct.PaidOrRecWan, 112.00) || !t50PppConApprox(ct.ExecPct, 100.00) {
		t.Fatalf("合同主表累计未原子更新: paid=%v pct=%v", ct.PaidOrRecWan, ct.ExecPct)
	}
}

func TestT50PppConCrossPlant403AndApprovePerm(t *testing.T) {
	ctx := t50PppConTestEnv(t)

	// 跨厂查询 403
	for _, url := range []string{
		"/api/biz/t50-ppp-contract/overview?plantId=2",
		"/api/biz/t50-ppp-contract/concessions?plantId=2",
		"/api/biz/t50-ppp-contract/contracts?plantId=2",
	} {
		if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodGet, url, nil); c != http.StatusForbidden {
			t.Fatalf("%s 跨厂必须返 403，实际 %d", url, c)
		}
	}

	// 跨厂访问 Plant 2 的特许经营项目详情必须 403
	var plant2Con T50PppConcession
	ctx.h.DB.Where("plant_id = ?", 2).First(&plant2Con)
	if plant2Con.ID == 0 {
		t.Fatal("种子数据缺少 plant_id=2 的特许经营项目")
	}
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-ppp-contract/concessions/"+strconv.Itoa(int(plant2Con.ID))+"/detail", nil); c != http.StatusForbidden {
		t.Fatalf("跨厂读取特许经营详情必须返 403，实际 %d", c)
	}

	// 切换无 finance.approve 权限的 plant_mgr，调价批复/保底确认必须 403
	ctx.userID = 12
	ctx.role = "plant_mgr"
	var subAdj T50PppPriceAdjust
	ctx.h.DB.Where("plant_id = ? AND adjust_stage = ?", 1, "submitted").First(&subAdj)
	if subAdj.ID == 0 {
		// 若种子 plant 1 无 submitted，取任意 plant 1 调价单验证权限拦截在先
		ctx.h.DB.Where("plant_id = ?", 1).First(&subAdj)
	}
	if c, _ := t50PppConDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-ppp-contract/price-adjusts/"+strconv.Itoa(int(subAdj.ID))+"/approve", map[string]any{
		"action": "approve", "hearingRefNo": "无权测试",
	}); c != http.StatusForbidden {
		t.Fatalf("无 finance.approve 权限批复调价必须返 403，实际 %d", c)
	}
}

func TestT50PppConEmptyDBGuardAndIdempotentSeed(t *testing.T) {
	// 1. 完全空库（无 plants 表）：严禁建表、严禁写数
	db1, err := gorm.Open(sqlite.Open("file:t50ppp_empty1?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT50PppContractDemoData(db1); err != nil {
		t.Fatalf("空库守卫应返回 nil: %v", err)
	}
	if db1.Migrator().HasTable(&T50PppConcession{}) || db1.Migrator().HasTable(&T50GroupContract{}) {
		t.Fatal("无 plants 表时严禁建表")
	}

	// 2. 有 plants 表但 0 行：严禁建表、严禁写数
	db2, err := gorm.Open(sqlite.Open("file:t50ppp_empty2?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db2.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT50PppContractDemoData(db2); err != nil {
		t.Fatalf("空 plants 表守卫应返回 nil: %v", err)
	}
	if db2.Migrator().HasTable(&T50PppConcession{}) || db2.Migrator().HasTable(&T50ContractMilestone{}) {
		t.Fatal("plants 0 行时严禁建表")
	}

	// 3. 丰满种子数量 + 幂等校验
	ctx := t50PppConTestEnv(t)
	if err := PolishT50PppContractDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次幂等初始化失败: %v", err)
	}
	var cCon, cAdj, cTop, cCt, cMs int64
	ctx.h.DB.Model(&T50PppConcession{}).Count(&cCon)
	ctx.h.DB.Model(&T50PppPriceAdjust{}).Count(&cAdj)
	ctx.h.DB.Model(&T50PppTakeOrPay{}).Count(&cTop)
	ctx.h.DB.Model(&T50GroupContract{}).Count(&cCt)
	ctx.h.DB.Model(&T50ContractMilestone{}).Count(&cMs)

	if cCon != 6 || cAdj != 6 || cTop != 12 || cCt != 10 || cMs != 24 {
		t.Fatalf("种子数量不符: concessions=%d adjusts=%d takeOrPay=%d contracts=%d milestones=%d", cCon, cAdj, cTop, cCt, cMs)
	}
}
