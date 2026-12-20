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

type t50EamScmTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t50EamScmTestEnv(t *testing.T) *t50EamScmTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t50eamscm_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "chen_zy", Name: "陈志远", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "gu_wj", Name: "顾文静", RoleID: 1, OrgID: 2})

	ctx := &t50EamScmTestCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		plants: []uint{1},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     "admin",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT50EamScm(api)
	return ctx
}

func t50EamScmDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t50EamScmMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	v, ok := m["id"].(float64)
	if !ok || v <= 0 {
		t.Fatalf("期望有效 id 字段，实际: %v", m)
	}
	return strconv.Itoa(int(v))
}

func t50EamScmApprox(a, b float64) bool {
	return math.Abs(a-b) < 0.01
}

// 1. 测试直线法与双倍余额递减法精确算式、净残值下限保护与大修资本化硬门禁
func TestT50EamScmAssetDepreciationAndCapitalize(t *testing.T) {
	ctx := t50EamScmTestEnv(t)

	// 1a. 年限平均法：原值 120 万，残值率 5%（净残值 6 万），年限 1 年（12 月）-> 每月应计提 (120-6)/12 = 9.50 万
	code, res := t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets", map[string]any{
		"plantId": 1, "assetName": "加药隔膜泵测试机组", "assetCategory": "process_equip",
		"originalValWan": 120, "salvageRatePct": 5, "usefulYears": 1, "depMethod": "straight_line",
		"commissionDate": "2026-01-01", "custodianName": "王海涛",
	})
	if code != http.StatusOK {
		t.Fatalf("创建直线法资产失败: %d %v", code, res)
	}
	slData := res["data"].(map[string]any)
	slID := t50EamScmMustID(t, slData)
	if !t50EamScmApprox(slData["monthlyDepWan"].(float64), 9.5) {
		t.Fatalf("期望直线法月折旧 9.50，实际 %v", slData["monthlyDepWan"])
	}

	// 大修资本化硬门禁：支出 20 万 (16.67% <= 20%) 且延寿 1 年 (< 2 年) -> 必须拦截 400
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets/"+slID+"/capitalize", map[string]any{
		"repairAmountWan": 20, "extendYears": 1, "note": "常规更换密封件",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未超 20%% 且未延寿 2 年的大修必须返 400，实际 %d", code)
	}

	// 大修资本化放行：支出 30 万 (25% > 20%) -> 原值变 150 万
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets/"+slID+"/capitalize", map[string]any{
		"repairAmountWan": 30, "extendYears": 0, "note": "核心缸体与驱动总成升级改造",
	})
	if code != http.StatusOK {
		t.Fatalf("超 20%% 大修资本化应放行，实际 %d %v", code, res)
	}
	capAsset := res["data"].(map[string]any)["asset"].(map[string]any)
	if !t50EamScmApprox(capAsset["originalValWan"].(float64), 150) || !t50EamScmApprox(capAsset["capitalizedRepairWan"].(float64), 30) {
		t.Fatalf("资本化后原值期望 150/30，实际 %v/%v", capAsset["originalValWan"], capAsset["capitalizedRepairWan"])
	}

	// 计提全部 12 期折旧，最后校验净值严格停留在净残值 7.50 万且第 13 期拦截 400
	for i := 0; i < 12; i++ {
		code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets/"+slID+"/depreciate", map[string]any{})
		if code != http.StatusOK {
			t.Fatalf("第 %d 期折旧计提失败: %d %v", i+1, code, res)
		}
	}
	lastAsset := res["data"].(map[string]any)["asset"].(map[string]any)
	if !t50EamScmApprox(lastAsset["netBookValWan"].(float64), 7.5) {
		t.Fatalf("提足折旧后净值必须严格等于净残值 7.50，实际 %v", lastAsset["netBookValWan"])
	}
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets/"+slID+"/depreciate", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("已提足折旧资产再计提必须返 400，实际 %d", code)
	}

	// 1b. 双倍余额递减法：原值 240 万，残值率 5%，年限 5 年（60 月）-> 首月 240 * (2/60) = 8.00 万
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets", map[string]any{
		"plantId": 1, "assetName": "双倍余额离心机", "assetCategory": "process_equip",
		"originalValWan": 240, "salvageRatePct": 5, "usefulYears": 5, "depMethod": "double_declining",
		"commissionDate": "2026-01-01",
	})
	if code != http.StatusOK {
		t.Fatalf("创建双倍余额资产失败: %d %v", code, res)
	}
	ddData := res["data"].(map[string]any)
	if !t50EamScmApprox(ddData["monthlyDepWan"].(float64), 8.0) {
		t.Fatalf("期望双倍余额首月折旧 8.00，实际 %v", ddData["monthlyDepWan"])
	}

	// 1c. 跨厂越权 403
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-eam-scm/assets?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂查询固定资产必须返 403，实际 %d", code)
	}
}

// 2. 测试 RCM 自动评级、MTBF/MTTR/OEE 计算及预测性检修工单事务回写
func TestT50EamScmRcmGradingAndWorkOrder(t *testing.T) {
	ctx := t50EamScmTestEnv(t)

	code, res := t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/assets", map[string]any{
		"plantId": 1, "assetName": "鼓风机A", "assetCategory": "process_equip",
		"originalValWan": 200, "salvageRatePct": 5, "usefulYears": 10, "depMethod": "straight_line",
	})
	if code != http.StatusOK {
		t.Fatalf("创建资产失败: %d %v", code, res)
	}
	assetID := res["data"].(map[string]any)["id"].(float64)

	// 2a. 健康 A 级记录不得派预测性工单（拦 400）
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/rcm-healths", map[string]any{
		"plantId": 1, "assetId": assetID, "periodMonth": "2026-12",
		"runHours": 700, "failureCount": 0, "downtimeHours": 0,
		"oilViscosityCst": 46.2, "oilWaterPpm": 80, "ironWearPpm": 20, "bearingTempC": 62,
	})
	if code != http.StatusOK {
		t.Fatalf("创建 A 级 RCM 记录失败: %d %v", code, res)
	}
	aRec := res["data"].(map[string]any)
	aID := t50EamScmMustID(t, aRec)
	if aRec["rcmGrade"] != "A_normal" {
		t.Fatalf("期望 A_normal，实际 %v", aRec["rcmGrade"])
	}
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/rcm-healths/"+aID+"/create-wo", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("A 级设备派预测性工单必须返 400，实际 %d", code)
	}

	// 2b. 危急 D 级记录（水分 900 ppm + 磨粒 220 ppm + 轴温 97℃）精算 MTBF/MTTR 并一键派工单
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/rcm-healths", map[string]any{
		"plantId": 1, "assetId": assetID, "periodMonth": "2026-12",
		"runHours": 600, "failureCount": 3, "downtimeHours": 30,
		"oilViscosityCst": 33, "oilWaterPpm": 900, "ironWearPpm": 220, "bearingTempC": 97,
		"fmeaMode": "轴承保持架磨损与油品乳化",
	})
	if code != http.StatusOK {
		t.Fatalf("创建 D 级 RCM 记录失败: %d %v", code, res)
	}
	dRec := res["data"].(map[string]any)
	dID := t50EamScmMustID(t, dRec)
	if dRec["rcmGrade"] != "D_immediate_stop" || !t50EamScmApprox(dRec["mtbfHours"].(float64), 200) || !t50EamScmApprox(dRec["mttrHours"].(float64), 10) {
		t.Fatalf("期望 D_immediate_stop / MTBF=200 / MTTR=10，实际 %v / %v / %v", dRec["rcmGrade"], dRec["mtbfHours"], dRec["mttrHours"])
	}
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/rcm-healths/"+dID+"/create-wo", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("D 级设备派预测性检修工单失败: %d %v", code, res)
	}
	woPayload := res["data"].(map[string]any)
	rcmAfter := woPayload["rcm"].(map[string]any)
	if rcmAfter["workOrderCode"] == "" {
		t.Fatalf("工单单号未回写 RCM 记录")
	}
	// 重复派单拦 400
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/rcm-healths/"+dID+"/create-wo", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("重复派单必须返 400，实际 %d", code)
	}
}

// 3. 测试供应商 D 级自动冻结、招采三权重校验、自动淘汰超限价与冻结供应商、异人定标硬门禁
func TestT50EamScmSupplierFreezeAndBiddingMatrix(t *testing.T) {
	ctx := t50EamScmTestEnv(t)

	// 3a. 创建 D 级供应商（总分 < 60）自动冻结
	code, res := t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/suppliers", map[string]any{
		"supplierCode": "SUP-T-D", "plantId": 0, "supplierName": "劣质助剂商", "category": "chemical",
		"qualityScore": 50, "deliveryScore": 45, "priceScore": 65, "serviceScore": 40,
	})
	if code != http.StatusOK {
		t.Fatalf("创建 D 级供应商失败: %d %v", code, res)
	}
	supD := res["data"].(map[string]any)
	if supD["ratingGrade"] != "D" || supD["frozenFlag"] != true || supD["status"] != "frozen" {
		t.Fatalf("期望 D/frozenFlag=true/frozen，实际 %v/%v/%v", supD["ratingGrade"], supD["frozenFlag"], supD["status"])
	}

	// 创建两家合格供应商
	for _, s := range []map[string]any{
		{"supplierCode": "SUP-T-A", "plantId": 0, "supplierName": "优选清源化工", "category": "chemical", "qualityScore": 92, "deliveryScore": 90, "priceScore": 85, "serviceScore": 94},
		{"supplierCode": "SUP-T-B", "plantId": 0, "supplierName": "稳健绿能化工", "category": "chemical", "qualityScore": 80, "deliveryScore": 82, "priceScore": 84, "serviceScore": 80},
	} {
		code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/suppliers", s)
		if code != http.StatusOK {
			t.Fatalf("创建合格供应商失败: %d", code)
		}
	}

	// 3b. 三权重之和 != 100 拦 400
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/biddings", map[string]any{
		"plantId": 1, "bidTitle": "权重错误项目", "category": "chemical",
		"budgetCapWan": 100, "weightTechPct": 50, "weightBizPct": 20, "weightPricePct": 20,
		"quotes": []map[string]any{
			{"supplierCode": "SUP-T-A", "quoteWan": 90, "techScore": 90, "bizScore": 88},
		},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("权重之和不为 100 必须返 400，实际 %d", code)
	}

	// 3c. 创建仅 1 家有效（另一家超限价、一家 D 级冻结）的招采项目，定标必须拦 400
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/biddings", map[string]any{
		"plantId": 1, "bidTitle": "有效供应商不足项目", "category": "chemical",
		"budgetCapWan": 100, "weightTechPct": 50, "weightBizPct": 20, "weightPricePct": 30,
		"applicantName": "陈志远",
		"quotes": []map[string]any{
			{"supplierCode": "SUP-T-A", "quoteWan": 88, "techScore": 90, "bizScore": 88},
			{"supplierCode": "SUP-T-B", "quoteWan": 108, "techScore": 85, "bizScore": 80},
			{"supplierCode": "SUP-T-D", "quoteWan": 75, "techScore": 70, "bizScore": 70},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("创建招采项目失败: %d %v", code, res)
	}
	bid1Payload := res["data"].(map[string]any)
	if int(bid1Payload["validCount"].(float64)) != 1 {
		t.Fatalf("期望仅 1 家有效报价（超限价和D级冻结应自动淘汰），实际 %v", bid1Payload["validCount"])
	}
	bid1ID := t50EamScmMustID(t, bid1Payload["bidding"].(map[string]any))

	// 切换审批人顾文静，但因有效供应商不足 2 家仍必须拦 400
	ctx.userID = 11
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/biddings/"+bid1ID+"/award", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("有效供应商不足 2 家定标必须返 400，实际 %d", code)
	}

	// 3d. 正常 2 家有效 + 1 家 D 级冻结报价 -> 校验同人定标拦 400，异人定标放行
	ctx.userID = 10
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/biddings", map[string]any{
		"plantId": 1, "bidTitle": "PAC 季度集中招标", "category": "chemical",
		"budgetCapWan": 100, "weightTechPct": 50, "weightBizPct": 20, "weightPricePct": 30,
		"applicantName": "陈志远",
		"quotes": []map[string]any{
			{"supplierCode": "SUP-T-A", "quoteWan": 90, "techScore": 92, "bizScore": 90},
			{"supplierCode": "SUP-T-B", "quoteWan": 80, "techScore": 80, "bizScore": 78},
			{"supplierCode": "SUP-T-D", "quoteWan": 70, "techScore": 65, "bizScore": 65},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("创建正常招采项目失败: %d %v", code, res)
	}
	bid2ID := t50EamScmMustID(t, res["data"].(map[string]any)["bidding"].(map[string]any))

	// 同人定标拦 400
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/biddings/"+bid2ID+"/award", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同人定标审批必须返 400，实际 %d", code)
	}
	// 异人顾文静定标放行
	ctx.userID = 11
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/biddings/"+bid2ID+"/award", map[string]any{
		"awardNote": "复核矩阵无误，同意定标",
	})
	if code != http.StatusOK {
		t.Fatalf("异人定标应成功，实际 %d %v", code, res)
	}
	awarded := res["data"].(map[string]any)["bidding"].(map[string]any)
	if awarded["bidStatus"] != "awarded" || awarded["approverName"] != "顾文静" {
		t.Fatalf("定标状态/审批人不符: %v/%v", awarded["bidStatus"], awarded["approverName"])
	}
}

// 4. 测试药剂 VMI 再订货点 ROP 计算与超库容/冻结供应商补货拦 400
func TestT50EamScmVmiRopAndReplenishGates(t *testing.T) {
	ctx := t50EamScmTestEnv(t)

	// 准备合格供应商与冻结供应商
	t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/suppliers", map[string]any{
		"supplierCode": "SUP-V-OK", "plantId": 0, "supplierName": "清源药剂", "category": "chemical",
		"qualityScore": 90, "deliveryScore": 90, "priceScore": 88, "serviceScore": 90,
	})
	t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/suppliers", map[string]any{
		"supplierCode": "SUP-V-FRZ", "plantId": 0, "supplierName": "冻结助剂商", "category": "chemical",
		"qualityScore": 45, "deliveryScore": 48, "priceScore": 50, "serviceScore": 42,
	})

	// 日耗 2t/d，提前期 3天 + 安全 7天 => ROP = 20t；当前 10t (可用 5天 < 7天 => critical_low)，建议补至 50*0.85 - 10 = 32.5t
	code, res := t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/vmi-stocks", map[string]any{
		"plantId": 1, "chemName": "液体PAC", "specGrade": "10%液体", "supplierCode": "SUP-V-FRZ",
		"currentStockT": 10, "avgDailyUseT": 2, "leadTimeDays": 3, "safetyDays": 7, "maxCapT": 50, "unitPriceYuanT": 900,
	})
	if code != http.StatusOK {
		t.Fatalf("创建 VMI 药剂失败: %d %v", code, res)
	}
	st := res["data"].(map[string]any)
	stID := t50EamScmMustID(t, st)
	if !t50EamScmApprox(st["ropPointT"].(float64), 20) ||
		!t50EamScmApprox(st["daysOfSupply"].(float64), 5) ||
		!t50EamScmApprox(st["suggestedOrderT"].(float64), 32.5) ||
		st["stockAlert"] != "critical_low" {
		t.Fatalf("VMI ROP 精算异常: %v", st)
	}

	// 关联 D 级冻结供应商补货必须拦 400
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/vmi-stocks/"+stID+"/replenish", map[string]any{
		"orderQtyT": 10,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("向 D 级冻结供应商补货必须返 400，实际 %d", code)
	}

	// 切换合格供应商但超最大库容（10 + 45 = 55 > 50）必须拦 400
	code, _ = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/vmi-stocks/"+stID+"/replenish", map[string]any{
		"orderQtyT": 45, "supplierCode": "SUP-V-OK",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超储罐最大库容补货必须返 400，实际 %d", code)
	}

	// 合理补货 30t 并立即到罐 -> 40t（可用 20 天 > ROP 20t => normal）
	code, res = t50EamScmDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-eam-scm/vmi-stocks/"+stID+"/replenish", map[string]any{
		"orderQtyT": 30, "supplierCode": "SUP-V-OK", "receiveNow": true,
	})
	if code != http.StatusOK {
		t.Fatalf("合格供应商安全补货失败: %d %v", code, res)
	}
	afterSt := res["data"].(map[string]any)["stock"].(map[string]any)
	if !t50EamScmApprox(afterSt["currentStockT"].(float64), 40) || afterSt["stockAlert"] != "normal" {
		t.Fatalf("补货后期望 40t / normal，实际 %v / %v", afterSt["currentStockT"], afterSt["stockAlert"])
	}
}

// 5. 测试严格空库守卫、丰满种子数量与幂等性
func TestT50EamScmEmptyGuardAndSeedIdempotent(t *testing.T) {
	// 5a. 空库无 plants 表 -> 返回 nil 且不建任何 t50_ 表
	emptyDB, err := gorm.Open(sqlite.Open("file:t50eamscm_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT50EamScmDemoData(emptyDB); err != nil {
		t.Fatalf("空库守卫不应报错: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T50FixedAssetCard{}) {
		t.Fatalf("空库无 plants 表时不得擅自建表")
	}

	// 5b. 正常有厂站环境连续调用两次幂等，核对丰满种子数量
	ctx := t50EamScmTestEnv(t)
	if err := PolishT50EamScmDemoData(ctx.h.DB); err != nil {
		t.Fatal(err)
	}
	if err := PolishT50EamScmDemoData(ctx.h.DB); err != nil {
		t.Fatal(err)
	}
	var cAsset, cRcm, cSup, cFrozen, cBid, cVmi int64
	ctx.h.DB.Model(&T50FixedAssetCard{}).Count(&cAsset)
	ctx.h.DB.Model(&T50RcmOilHealth{}).Count(&cRcm)
	ctx.h.DB.Model(&T50ScmSupplier{}).Count(&cSup)
	ctx.h.DB.Model(&T50ScmSupplier{}).Where("frozen_flag = ?", true).Count(&cFrozen)
	ctx.h.DB.Model(&T50ScmBidding{}).Count(&cBid)
	ctx.h.DB.Model(&T50ChemVmiStock{}).Count(&cVmi)

	if cAsset != 12 || cRcm != 10 || cSup != 10 || cFrozen < 2 || cBid != 8 || cVmi != 10 {
		t.Fatalf("种子数量不符合预期: assets=%d rcm=%d sup=%d frozen=%d bid=%d vmi=%d", cAsset, cRcm, cSup, cFrozen, cBid, cVmi)
	}

	// 5c. 总览接口返回结构完整性校验
	code, res := t50EamScmDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-eam-scm/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("总览接口失败: %d %v", code, res)
	}
	d := res["data"].(map[string]any)
	if d["eam"] == nil || d["scm"] == nil || d["charts"] == nil {
		t.Fatalf("总览返回缺少 eam/scm/charts 字段: %v", d)
	}
}
