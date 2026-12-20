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

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t50WwtpDeepTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	role   string
	plants []uint
}

func t50WwtpDeepSetupTest(t *testing.T, seedDemo bool) *t50WwtpDeepTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t50wwtpdeep_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(), &BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{})
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "平江水质净化厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "阳澄水质净化厂", Type: "plant"},
		{Base: model.Base{ID: 4}, Path: "/1/4/", Code: "P3", Name: "吴江水质净化厂", Type: "plant"},
		{Base: model.Base{ID: 5}, Path: "/1/5/", Code: "P4", Name: "常熟水质净化厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "平江水质净化厂", ShortName: "平江厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 15},
		{Base: model.Base{ID: 3}, OrgID: 4, Name: "吴江水质净化厂", ShortName: "吴江厂", Capacity: 12},
		{Base: model.Base{ID: 4}, OrgID: 5, Name: "常熟水质净化厂", ShortName: "常熟厂", Capacity: 10},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "xuchenxi", Name: "许晨曦", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "zhangweiming", Name: "张维明", RoleID: 1, OrgID: 1})

	ctx := &t50WwtpDeepTestCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		role:   "plant_mgr",
		plants: []uint{1},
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
	ctx.h.registerT50WwtpDeep(api)
	if !seedDemo {
		db.Where("1 = 1").Delete(&T50IndSurchargeBill{})
		db.Where("1 = 1").Delete(&T50IndDischargeContract{})
		db.Where("1 = 1").Delete(&T50MembraneCipLog{})
		db.Where("1 = 1").Delete(&T50MembraneTrain{})
		db.Where("1 = 1").Delete(&T50SludgeDisposal{})
	}
	return ctx
}

func t50WwtpDeepDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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
		t.Fatalf("%s %s 非法 JSON 响应 (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestT50WwtpDeepEmptyGuardAndSeedIdempotent(t *testing.T) {
	// 1. nil db
	if err := PolishT50WwtpDeepDemoData(nil); err != nil {
		t.Fatalf("nil db 应直接返回 nil，实际: %v", err)
	}
	// 2. 无 plants 表
	db1, err := gorm.Open(sqlite.Open("file:t50deep_empty1?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT50WwtpDeepDemoData(db1); err != nil {
		t.Fatalf("无 plants 表应返回 nil，实际: %v", err)
	}
	if db1.Migrator().HasTable(&T50IndDischargeContract{}) || db1.Migrator().HasTable(&T50SludgeDisposal{}) {
		t.Fatal("空库守卫失效：无 plants 表时不应建表")
	}
	// 3. plants 表 0 行
	if err := db1.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT50WwtpDeepDemoData(db1); err != nil {
		t.Fatalf("plants 为 0 行应返回 nil，实际: %v", err)
	}
	if db1.Migrator().HasTable(&T50MembraneTrain{}) {
		t.Fatal("空库守卫失效：plants 为 0 行时不应建表")
	}

	// 4. 丰满种子幂等检查
	ctx := t50WwtpDeepSetupTest(t, true)
	if err := PolishT50WwtpDeepDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次执行种子初始化失败: %v", err)
	}
	var cCnt, bCnt, mCnt, cipCnt, sCnt int64
	ctx.h.DB.Model(&T50IndDischargeContract{}).Count(&cCnt)
	ctx.h.DB.Model(&T50IndSurchargeBill{}).Count(&bCnt)
	ctx.h.DB.Model(&T50MembraneTrain{}).Count(&mCnt)
	ctx.h.DB.Model(&T50MembraneCipLog{}).Count(&cipCnt)
	ctx.h.DB.Model(&T50SludgeDisposal{}).Count(&sCnt)

	if cCnt != 8 || bCnt != 12 || mCnt != 10 || cipCnt != 14 || sCnt != 12 {
		t.Fatalf("种子数量不符预期: contracts=%d(期望8) bills=%d(期望12) membranes=%d(期望10) cips=%d(期望14) sludges=%d(期望12)",
			cCnt, bCnt, mCnt, cipCnt, sCnt)
	}

	// 总览接口（全厂）
	ctx.plants = []uint{1, 2, 3, 4}
	code, res := t50WwtpDeepDoJSON(t, ctx.r, "GET", "/api/biz/t50-wwtp-deep/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("overview 应返回 200，实际 %d: %v", code, res)
	}
	data := res["data"].(map[string]any)
	ind := data["industrial"].(map[string]any)
	if int(ind["contractCount"].(float64)) != 8 {
		t.Fatalf("overview contractCount 应为 8，实际 %v", ind["contractCount"])
	}
	mem := data["membrane"].(map[string]any)
	if int(mem["trainCount"].(float64)) != 10 {
		t.Fatalf("overview trainCount 应为 10，实际 %v", mem["trainCount"])
	}
	sl := data["sludge"].(map[string]any)
	if int(sl["batchCount"].(float64)) != 12 {
		t.Fatalf("overview batchCount 应为 12，实际 %v", sl["batchCount"])
	}
}

func TestT50WwtpDeepIndustrialSurchargeAndCutoff(t *testing.T) {
	ctx := t50WwtpDeepSetupTest(t, false)
	// 新建 plant 1 纳管协议
	code, res := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-contracts", map[string]any{
		"plantId":           1,
		"enterpriseName":    "苏州华联精密电镀有限公司",
		"industryType":      "精细化工",
		"agreedDailyM3":     1500,
		"stdCodLimit":       400,
		"stdNh3Limit":       40,
		"featurePollutants": "总铜/总镍/氰化物",
		"baseFeeYuanM3":     4.0,
		"valveRemoteReady":  true,
		"staggerSchedule":   "00:00-06:00 错峰排放",
		"contactName":       "刘工",
	})
	if code != http.StatusOK {
		t.Fatalf("创建协议失败 %d: %v", code, res)
	}
	ctID := uint(res["data"].(map[string]any)["id"].(float64))

	// 硬门禁：水量 <= 0 或浓度 < 0 返回 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-bills/calculate", map[string]any{
		"contractId": ctID, "actualVolM3": 0, "measuredCodMgL": 300, "measuredNh3MgL": 20, "dryRun": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("水量为 0 应拦 400，实际 %d", code)
	}
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-bills/calculate", map[string]any{
		"contractId": ctID, "actualVolM3": 1000, "measuredCodMgL": -10, "measuredNh3MgL": 20, "dryRun": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("负浓度应拦 400，实际 %d", code)
	}

	// 4 档阶梯惩罚倍率校验
	cases := []struct {
		name       string
		cod        float64
		nh3        float64
		featHit    bool
		featDesc   string
		wantFactor float64
		wantCutoff bool
		wantPen    float64
	}{
		{"达标1.0x", 380, 35, false, "", 1.0, false, 0},
		{"轻度超标1.3x", 560, 35, false, "", 1.3, false, 1200},
		{"中度超标1.8x", 800, 35, false, "", 1.8, false, 3200},
		{"重度超标>2.5x触发关阀", 1080, 35, false, "", 2.5, true, 6000},
		{"特征因子超标触发关阀", 360, 30, true, "检出总镍 0.48mg/L", 2.5, true, 6000},
	}
	for _, tc := range cases {
		code, r := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-bills/calculate", map[string]any{
			"contractId": ctID, "periodMonth": "2026-12", "actualVolM3": 1000,
			"measuredCodMgL": tc.cod, "measuredNh3MgL": tc.nh3,
			"featureFactorHit": tc.featHit, "featureFactorDesc": tc.featDesc,
			"dryRun": true,
		})
		if code != http.StatusOK {
			t.Fatalf("%s 试算失败: %d %v", tc.name, code, r)
		}
		calc := r["data"].(map[string]any)["calculation"].(map[string]any)
		if math.Abs(calc["surchargeFactor"].(float64)-tc.wantFactor) > 1e-6 {
			t.Fatalf("%s 系数不符: got=%v want=%v", tc.name, calc["surchargeFactor"], tc.wantFactor)
		}
		if calc["triggerCutoff"].(bool) != tc.wantCutoff {
			t.Fatalf("%s 截流标志不符: got=%v want=%v", tc.name, calc["triggerCutoff"], tc.wantCutoff)
		}
		if math.Abs(calc["penaltyFeeYuan"].(float64)-tc.wantPen) > 1e-6 {
			t.Fatalf("%s 罚金不符: got=%v want=%v", tc.name, calc["penaltyFeeYuan"], tc.wantPen)
		}
	}

	// 落库一笔轻度超标账单 -> 同人审核拦 400 -> 异人审核通过
	code, rMild := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-bills/calculate", map[string]any{
		"contractId": ctID, "periodMonth": "2026-12", "actualVolM3": 2000,
		"measuredCodMgL": 520, "measuredNh3MgL": 36, "dryRun": false,
	})
	if code != http.StatusOK {
		t.Fatalf("落库轻度账单失败: %d %v", code, rMild)
	}
	mildID := uint(rMild["data"].(map[string]any)["bill"].(map[string]any)["id"].(float64))

	// 同人审核拦 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/ind-bills/%d/confirm", mildID), map[string]any{"note": "同人自审"})
	if code != http.StatusBadRequest {
		t.Fatalf("同人审核应拦 400，实际 %d", code)
	}
	// 非截流账单执行关阀拦 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/ind-bills/%d/enforce-cutoff", mildID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("非截流账单执行关阀应拦 400，实际 %d", code)
	}

	// 切换为异人 张维明 审核通过
	ctx.userID = 11
	code, rConf := t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/ind-bills/%d/confirm", mildID), map[string]any{"note": "复核无误"})
	if code != http.StatusOK {
		t.Fatalf("异人审核应成功，实际 %d: %v", code, rConf)
	}
	if rConf["data"].(map[string]any)["billStatus"].(string) != "confirmed" {
		t.Fatalf("审核后状态应为 confirmed")
	}

	// 落库一笔检出有毒特征因子账单并执行远程关阀事务联动
	code, rCut := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-bills/calculate", map[string]any{
		"contractId": ctID, "periodMonth": "2026-12", "actualVolM3": 1500,
		"measuredCodMgL": 430, "measuredNh3MgL": 32,
		"featureFactorHit": true, "featureFactorDesc": "总镍超标 0.55 mg/L", "dryRun": false,
	})
	if code != http.StatusOK {
		t.Fatalf("落库特征因子超标账单失败: %d %v", code, rCut)
	}
	cutID := uint(rCut["data"].(map[string]any)["bill"].(map[string]any)["id"].(float64))

	code, rEnf := t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/ind-bills/%d/enforce-cutoff", cutID), map[string]any{
		"reason": "总镍瞬间冲击风险，立即关阀取证",
	})
	if code != http.StatusOK {
		t.Fatalf("远程关阀应成功，实际 %d: %v", code, rEnf)
	}
	var updatedCt T50IndDischargeContract
	ctx.h.DB.First(&updatedCt, ctID)
	if updatedCt.ContractStatus != "valve_closed" {
		t.Fatalf("关阀后合同状态应联动为 valve_closed，实际 %s", updatedCt.ContractStatus)
	}
	var updatedBill T50IndSurchargeBill
	ctx.h.DB.First(&updatedBill, cutID)
	if !updatedBill.CutoffExecuted || updatedBill.WorkOrderID == 0 || updatedBill.BillStatus != "cutoff_enforced" {
		t.Fatalf("关阀后账单状态/工单未联动更新: %+v", updatedBill)
	}
	var wo model.WorkOrder
	if err := ctx.h.DB.First(&wo, updatedBill.WorkOrderID).Error; err != nil {
		t.Fatalf("关联环保取证工单未落库: %v", err)
	}
	// 重复关阀拦 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/ind-bills/%d/enforce-cutoff", cutID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("重复执行关阀应拦 400，实际 %d", code)
	}
}

func TestT50WwtpDeepMembraneDecayAndCipTransaction(t *testing.T) {
	ctx := t50WwtpDeepSetupTest(t, false)
	// 创建膜组（衰减率 = (160-100)/160 = 37.5% -> need_cip）
	code, res := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/membranes", map[string]any{
		"plantId": 1, "trainCode": "MBR-TEST-01", "processStage": "mbr_bio",
		"membraneBrand": "碧水源 RF-150", "moduleCount": 40, "totalAreaM2": 16000,
		"installDate": "2022-06-01", "designLifeYears": 6, "replacementCostWan": 320,
		"currentFluxLmh": 15.2, "currentTmpKpa": 38.0, "basePermLmhBar": 160, "currentPermLmhBar": 100,
	})
	if code != http.StatusOK {
		t.Fatalf("新增膜组失败: %d %v", code, res)
	}
	tr := res["data"].(map[string]any)
	trID := uint(tr["id"].(float64))
	if math.Abs(tr["decayRatePct"].(float64)-37.5) > 0.01 {
		t.Fatalf("衰减率应为 37.5%%，实际 %v", tr["decayRatePct"])
	}
	if tr["healthStatus"].(string) != "need_cip" {
		t.Fatalf("健康状态应为 need_cip，实际 %v", tr["healthStatus"])
	}

	// 1. 登记高效恢复 CIP：permBefore=100, permAfter=136 -> (136-100)/(160-100)=60%
	code, r1 := t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/membranes/%d/cip", trID), map[string]any{
		"cleanMode": "cip_offline", "cleanDate": "2026-12-01", "naoclConcMgL": 3000, "citricConcMgL": 2000,
		"soakHours": 8, "tmpBeforeKpa": 38.0, "tmpAfterKpa": 24.5, "permBefore": 100, "permAfter": 136,
		"chemCostYuan": 15200,
	})
	if code != http.StatusOK {
		t.Fatalf("登记 CIP 失败: %d %v", code, r1)
	}
	log1 := r1["data"].(map[string]any)["cipLog"].(map[string]any)
	if math.Abs(log1["recoveryRatePct"].(float64)-60.0) > 0.01 {
		t.Fatalf("CIP 恢复率应为 60%%，实际 %v", log1["recoveryRatePct"])
	}
	tr1 := r1["data"].(map[string]any)["train"].(map[string]any)
	if math.Abs(tr1["currentTmpKpa"].(float64)-24.5) > 0.01 || tr1["healthStatus"].(string) != "healthy" {
		t.Fatalf("主表应原子更新为 TMP=24.5 / healthy，实际 tmp=%v status=%v", tr1["currentTmpKpa"], tr1["healthStatus"])
	}

	// 2. 登记低恢复率 CIP（<30%）：permBefore=80, permAfter=92 -> 12/80=15% -> 自动标红不可逆污染 & replace_warn
	code, r2 := t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/membranes/%d/cip", trID), map[string]any{
		"cleanMode": "cip_offline", "cleanDate": "2026-12-18", "naoclConcMgL": 3200, "citricConcMgL": 2400,
		"soakHours": 10, "tmpBeforeKpa": 43.0, "tmpAfterKpa": 40.5, "permBefore": 80, "permAfter": 92,
		"chemCostYuan": 18000,
	})
	if code != http.StatusOK {
		t.Fatalf("登记低恢复率 CIP 失败: %d %v", code, r2)
	}
	log2 := r2["data"].(map[string]any)["cipLog"].(map[string]any)
	if !strings.Contains(log2["conclusion"].(string), "不可逆污染") {
		t.Fatalf("恢复率 <30%% 应自动标注不可逆污染，实际: %s", log2["conclusion"])
	}
	tr2 := r2["data"].(map[string]any)["train"].(map[string]any)
	if tr2["healthStatus"].(string) != "replace_warn" {
		t.Fatalf("低恢复且衰减>35%% 应升级 replace_warn，实际 %v", tr2["healthStatus"])
	}

	// 详情接口校验
	code, det := t50WwtpDeepDoJSON(t, ctx.r, "GET", fmt.Sprintf("/api/biz/t50-wwtp-deep/membranes/%d/detail", trID), nil)
	if code != http.StatusOK {
		t.Fatalf("膜组详情失败: %d %v", code, det)
	}
	if len(det["data"].(map[string]any)["cipLogs"].([]any)) != 2 {
		t.Fatalf("详情应包含 2 条 CIP 记录")
	}
}

func TestT50WwtpDeepSludgeConservationAndGates(t *testing.T) {
	ctx := t50WwtpDeepSetupTest(t, false)

	// 1. 硬门禁：干化后含水率不降反升 -> 400
	code, _ := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/sludge-disposals", map[string]any{
		"plantId": 1, "periodMonth": "2026-12", "disposalRoute": "incineration", "receiverOrg": "蓝天热电",
		"wetWeightInT": 1000, "moistureInPct": 70, "wetWeightOutT": 800, "moistureOutPct": 75,
		"heavyMetalPass": true, "unitPriceDryYuanT": 1100,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("含水率不降反升应拦 400，实际 %d", code)
	}

	// 2. 硬门禁：重金属不合格严禁好氧堆肥土地利用 -> 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/sludge-disposals", map[string]any{
		"plantId": 1, "periodMonth": "2026-12", "disposalRoute": "compost_soil", "receiverOrg": "绿园基地",
		"wetWeightInT": 1000, "moistureInPct": 80, "wetWeightOutT": 500, "moistureOutPct": 60,
		"heavyMetalPass": false, "unitPriceDryYuanT": 850,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("重金属不合格用于堆肥应拦 400，实际 %d", code)
	}

	// 3. 高偏差批次（dryIn=200, dryOut=160 -> diff=20% > 8%）禁直接结算，支持带核查结论转争议
	code, rBad := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/sludge-disposals", map[string]any{
		"plantId": 1, "periodMonth": "2026-12", "disposalRoute": "incineration", "receiverOrg": "蓝天热电",
		"wetWeightInT": 1000, "moistureInPct": 80, "wetWeightOutT": 400, "moistureOutPct": 60,
		"heatValueKcalKg": 2300, "heavyMetalPass": true, "labCertNo": "LAB-01", "unitPriceDryYuanT": 1100,
	})
	if code != http.StatusOK {
		t.Fatalf("创建高偏差批次失败: %d %v", code, rBad)
	}
	badData := rBad["data"].(map[string]any)
	badID := uint(badData["id"].(float64))
	if math.Abs(badData["dryMassDiffPct"].(float64)-20.0) > 0.01 {
		t.Fatalf("偏差率应为 20%%，实际 %v", badData["dryMassDiffPct"])
	}
	// 直接结算应拦 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/sludge-disposals/%d/settle", badID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("偏差>8%% 直接结算应拦 400，实际 %d", code)
	}
	// 转争议但无说明拦 400
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/sludge-disposals/%d/settle", badID), map[string]any{"dispute": true, "note": ""})
	if code != http.StatusBadRequest {
		t.Fatalf("转争议无说明应拦 400，实际 %d", code)
	}
	// 转争议带核查结论成功
	code, rDisp := t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/sludge-disposals/%d/settle", badID), map[string]any{"dispute": true, "note": "地磅检定发现零漂，待第三方复秤"})
	if code != http.StatusOK || rDisp["data"].(map[string]any)["batchStatus"].(string) != "disputed" {
		t.Fatalf("带结论转争议应成功，实际 %d %v", code, rDisp)
	}

	// 4. 守恒合规批次（dryIn=200, dryOut=198 -> diff=1%）结算成功
	code, rOk := t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/sludge-disposals", map[string]any{
		"plantId": 1, "periodMonth": "2026-12", "disposalRoute": "brick_building", "receiverOrg": "绿建建材厂",
		"wetWeightInT": 1000, "moistureInPct": 80, "wetWeightOutT": 440, "moistureOutPct": 55,
		"heatValueKcalKg": 2000, "heavyMetalPass": true, "labCertNo": "LAB-02", "unitPriceDryYuanT": 1000,
	})
	if code != http.StatusOK {
		t.Fatalf("创建合规批次失败: %d %v", code, rOk)
	}
	okData := rOk["data"].(map[string]any)
	okID := uint(okData["id"].(float64))
	if math.Abs(okData["settlementWan"].(float64)-19.8) > 0.01 {
		t.Fatalf("绝干结算额应为 19.80 万元，实际 %v", okData["settlementWan"])
	}
	code, rSet := t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/sludge-disposals/%d/settle", okID), map[string]any{"note": "质检及地磅双核无误"})
	if code != http.StatusOK || rSet["data"].(map[string]any)["batchStatus"].(string) != "settled" {
		t.Fatalf("合规批次结算应成功，实际 %d %v", code, rSet)
	}
}

func TestT50WwtpDeepCrossPlantForbidden(t *testing.T) {
	ctx := t50WwtpDeepSetupTest(t, true)
	// ctx 仅授权 plant 1，尝试越权访问 plant 2
	code, _ := t50WwtpDeepDoJSON(t, ctx.r, "GET", "/api/biz/t50-wwtp-deep/overview?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂 overview 应返回 403，实际 %d", code)
	}
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "GET", "/api/biz/t50-wwtp-deep/ind-contracts?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂 ind-contracts 应返回 403，实际 %d", code)
	}
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", "/api/biz/t50-wwtp-deep/ind-contracts", map[string]any{
		"plantId": 2, "enterpriseName": "越权企业", "industryType": "纺织印染",
		"agreedDailyM3": 1000, "stdCodLimit": 400, "stdNh3Limit": 35, "baseFeeYuanM3": 3.2,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新增协议应返回 403，实际 %d", code)
	}

	var p2Bill T50IndSurchargeBill
	ctx.h.DB.Where("plant_id = ?", 2).First(&p2Bill)
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "GET", fmt.Sprintf("/api/biz/t50-wwtp-deep/ind-bills/%d/detail", p2Bill.ID), nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂账单详情应返回 403，实际 %d", code)
	}

	var p2Mem T50MembraneTrain
	ctx.h.DB.Where("plant_id = ?", 2).First(&p2Mem)
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "GET", fmt.Sprintf("/api/biz/t50-wwtp-deep/membranes/%d/detail", p2Mem.ID), nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂膜组详情应返回 403，实际 %d", code)
	}
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/membranes/%d/cip", p2Mem.ID), map[string]any{
		"cleanMode": "efm_online", "tmpBeforeKpa": 36, "tmpAfterKpa": 28, "permBefore": 90, "permAfter": 120,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂登记 CIP 应返回 403，实际 %d", code)
	}

	var p2Sludge T50SludgeDisposal
	ctx.h.DB.Where("plant_id = ?", 2).First(&p2Sludge)
	code, _ = t50WwtpDeepDoJSON(t, ctx.r, "POST", fmt.Sprintf("/api/biz/t50-wwtp-deep/sludge-disposals/%d/settle", p2Sludge.ID), map[string]any{"note": "越权结算"})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂结算污泥应返回 403，实际 %d", code)
	}
}
