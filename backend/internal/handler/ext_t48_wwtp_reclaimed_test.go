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

type t48WwtpTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t48WwtpSetupTest(t *testing.T, seedDemo bool) *t48WwtpTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t48wwtp_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "平江水质净化厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "阳澄水质净化厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "平江水质净化厂", ShortName: "平江厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "xuchenxi", Name: "许晨曦", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "zhangweiming", Name: "张维明", RoleID: 1, OrgID: 1})

	ctx := &t48WwtpTestCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		plants: []uint{1},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT48WwtpReclaimed(api)
	if !seedDemo {
		db.Where("1 = 1").Delete(&T49Hj355QcDetail{})
		db.Where("1 = 1").Delete(&T49WwtpBioDiagnostic{})
		db.Where("1 = 1").Delete(&T48ReclaimedSupplyLog{})
		db.Where("1 = 1").Delete(&T48ReclaimedCustomer{})
		db.Where("1 = 1").Delete(&T48Hj355Calibration{})
		db.Where("1 = 1").Delete(&T48WwtpProcessChange{})
		db.Where("1 = 1").Delete(&T48WwtpProdPlan{})
	}
	return ctx
}

func t48WwtpDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t48WwtpDataMap(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	m, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 data 对象: %v", out)
	}
	return m
}

func t48WwtpAlmost(a, b, eps float64) bool {
	return math.Abs(a-b) <= eps
}

func TestT48WwtpProdPlanGatesAndCalc(t *testing.T) {
	ctx := t48WwtpSetupTest(t, false)

	// 跨厂新增拦 403
	code, _ := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/prod-plans", map[string]any{
		"plantId": 2, "period": "2026-12", "planVolumeWanM3": 400,
		"planPowerKwhM3": 0.32, "planCarbonGM3": 18, "planPacGM3": 24,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂创建生产计划应返回 403，实际 %d", code)
	}

	// 计划水量或单耗 <= 0 拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/prod-plans", map[string]any{
		"plantId": 1, "period": "2026-12", "planVolumeWanM3": 0,
		"planPowerKwhM3": 0.32, "planCarbonGM3": 18, "planPacGM3": 24,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("计划水量 <=0 应返回 400，实际 %d", code)
	}
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/prod-plans", map[string]any{
		"plantId": 1, "period": "2026-12", "planVolumeWanM3": 500,
		"planPowerKwhM3": -0.1, "planCarbonGM3": 18, "planPacGM3": 24,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("计划电耗 <=0 应返回 400，实际 %d", code)
	}

	// 正常创建
	code, res := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/prod-plans", map[string]any{
		"planCode": "WP-202612-PJ-T1", "plantId": 1, "period": "2026-12",
		"designCapWanM3d": 20, "planVolumeWanM3": 527,
		"planPowerKwhM3": 0.30, "planCarbonGM3": 18, "planPacGM3": 24,
		"targetSludgeMoisturePct": 60,
	})
	if code != http.StatusOK {
		t.Fatalf("创建生产计划失败 (%d): %v", code, res)
	}
	pid := uint(t48WwtpDataMap(t, res)["id"].(float64))

	// 批准
	code, res = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/prod-plans/%d/approve", pid), map[string]any{})
	if code != http.StatusOK || t48WwtpDataMap(t, res)["status"] != "approved" {
		t.Fatalf("批准生产计划失败 (%d): %v", code, res)
	}

	// 回填实绩：电耗 0.33 > 0.30*1.05 应判定为 over_budget，负荷率 = 496 / (20*31) * 100 = 80%
	code, res = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/prod-plans/%d/report-actual", pid), map[string]any{
		"actualVolumeWanM3": 496, "actualPowerKwhM3": 0.33, "actualCarbonGM3": 17.5,
		"actualPacGM3": 23.0, "actualSludgeMoisturePct": 59.0, "close": false,
	})
	if code != http.StatusOK {
		t.Fatalf("回填实绩失败 (%d): %v", code, res)
	}
	dm := t48WwtpDataMap(t, res)
	if !t48WwtpAlmost(dm["loadRatePct"].(float64), 80.0, 0.05) {
		t.Fatalf("负荷率应为 80.0%%，实际 %v", dm["loadRatePct"])
	}
	if dm["complianceStatus"] != "over_budget" {
		t.Fatalf("电耗超预算 5%% 应判定 over_budget，实际 %v", dm["complianceStatus"])
	}

	// 结案锁账
	code, res = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/prod-plans/%d/report-actual", pid), map[string]any{
		"actualVolumeWanM3": 527, "actualPowerKwhM3": 0.295, "actualCarbonGM3": 17.2,
		"actualPacGM3": 22.8, "actualSludgeMoisturePct": 58.2, "close": true,
	})
	if code != http.StatusOK || t48WwtpDataMap(t, res)["status"] != "closed" {
		t.Fatalf("结案生产计划失败 (%d): %v", code, res)
	}
	if t48WwtpDataMap(t, res)["complianceStatus"] != "on_track" {
		t.Fatalf("各项受控应判定 on_track，实际 %v", t48WwtpDataMap(t, res)["complianceStatus"])
	}

	// closed 状态禁再修改
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/prod-plans/%d/report-actual", pid), map[string]any{
		"actualVolumeWanM3": 500, "actualPowerKwhM3": 0.31,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("closed 计划禁再回填应返回 400，实际 %d", code)
	}
}

func TestT48WwtpProcessChangeLifecycleAndGates(t *testing.T) {
	ctx := t48WwtpSetupTest(t, false)

	// 高风险变更缺回退预案拦 400
	code, _ := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/process-changes", map[string]any{
		"plantId": 1, "processUnit": "a2o_bio", "paramName": "好氧区溶解氧DO",
		"paramUnit": "mg/L", "beforeVal": "1.8", "afterVal": "2.6",
		"changeReason": "冬季氨氮升高需提高DO", "riskLevel": "high", "rollbackPlan": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("高风险变更缺回退预案应返回 400，实际 %d", code)
	}

	// 正常提交高风险变更（申请人：许晨曦 id=10）
	code, res := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/process-changes", map[string]any{
		"changeCode": "PC-202612-T01", "plantId": 1, "processUnit": "a2o_bio",
		"paramName": "好氧区溶解氧DO", "paramUnit": "mg/L", "beforeVal": "1.8", "afterVal": "2.5",
		"changeReason": "冬季氨氮升高至42mg/L，保障硝化效果", "riskLevel": "high",
		"rollbackPlan": "若缺氧区ORP高于-50mV立即回退至1.8mg/L",
	})
	if code != http.StatusOK {
		t.Fatalf("提交高风险变更失败 (%d): %v", code, res)
	}
	cid := uint(t48WwtpDataMap(t, res)["id"].(float64))

	// 未审批禁执行拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/apply", cid), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("未审批执行变更应返回 400，实际 %d", code)
	}

	// 同人自申自批拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/approve", cid), map[string]any{
		"reviewNote": "自审尝试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人自申自批应返回 400，实际 %d", code)
	}

	// 切换为另一位授权审批人（张维明 id=11）
	ctx.userID = 11
	code, res = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/approve", cid), map[string]any{
		"reviewNote": "同意按窗口期执行",
	})
	if code != http.StatusOK || t48WwtpDataMap(t, res)["status"] != "approved" {
		t.Fatalf("异人审批通过失败 (%d): %v", code, res)
	}

	// 未生效禁回退拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/rollback", cid), map[string]any{
		"rollbackReason": "测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未生效执行回退应返回 400，实际 %d", code)
	}

	// 执行生效
	code, res = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/apply", cid), map[string]any{})
	if code != http.StatusOK || t48WwtpDataMap(t, res)["status"] != "applied" {
		t.Fatalf("执行变更生效失败 (%d): %v", code, res)
	}

	// 回退缺原因拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/rollback", cid), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("回退缺原因应返回 400，实际 %d", code)
	}

	// 正常回退闭环
	code, res = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/rollback", cid), map[string]any{
		"rollbackReason": "缺氧区ORP升至-42mV，按预案回退复原",
	})
	if code != http.StatusOK || t48WwtpDataMap(t, res)["status"] != "rolled_back" {
		t.Fatalf("回退变更失败 (%d): %v", code, res)
	}

	// 驳回缺意见拦 400
	ctx.userID = 10
	_, res2 := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/process-changes", map[string]any{
		"changeCode": "PC-202612-T02", "plantId": 1, "processUnit": "chem_dosing",
		"paramName": "PAC投加比", "paramUnit": "g/m³", "beforeVal": "24", "afterVal": "18",
		"changeReason": "拟降耗试运行", "riskLevel": "normal",
	})
	cid2 := uint(t48WwtpDataMap(t, res2)["id"].(float64))
	ctx.userID = 11
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/reject", cid2), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("驳回缺意见应返回 400，实际 %d", code)
	}
	code, res2 = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/reject", cid2), map[string]any{
		"reviewNote": "进水总磷波动较大，暂缓下调",
	})
	if code != http.StatusOK || t48WwtpDataMap(t, res2)["status"] != "rejected" {
		t.Fatalf("驳回变更失败 (%d): %v", code, res2)
	}
}

func TestT48WwtpHj355CalibrationGatesAndWorkOrder(t *testing.T) {
	ctx := t48WwtpSetupTest(t, false)

	// StdOrLabVal <= 0 拦 400
	code, _ := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-calibrations", map[string]any{
		"plantId": 1, "monitorPoint": "总排口", "factorCode": "COD",
		"calType": "standard_check", "stdOrLabVal": 0, "analyzerVal": 10,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("标样浓度 <=0 应返回 400，实际 %d", code)
	}

	// pH 越界 0~14 拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-calibrations", map[string]any{
		"plantId": 1, "monitorPoint": "总排口", "factorCode": "pH",
		"calType": "zero_span_drift", "stdOrLabVal": 15.2, "analyzerVal": 15.0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("pH 越界应返回 400，实际 %d", code)
	}

	// pH 误差 0.6 > ±0.5 判定不合格
	code, resPh := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-calibrations", map[string]any{
		"calCode": "CAL-HJ355-T-PH", "plantId": 1, "monitorPoint": "进水在线监测站",
		"factorCode": "pH", "calType": "zero_span_drift", "stdOrLabVal": 7.0, "analyzerVal": 7.6,
		"calDate": "2026-12-10",
	})
	if code != http.StatusOK {
		t.Fatalf("登记 pH 校准失败 (%d): %v", code, resPh)
	}
	if t48WwtpDataMap(t, resPh)["qualified"] != false {
		t.Fatalf("pH 误差 0.6 应判不合格，实际 %v", t48WwtpDataMap(t, resPh))
	}

	// COD 标样核查 50 -> 58（相对误差 +16% > ±10%）应判不合格，且周期 7 天
	code, resCod := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-calibrations", map[string]any{
		"calCode": "CAL-HJ355-T-COD", "plantId": 1, "monitorPoint": "总排口 DW001",
		"factorCode": "COD", "instrumentModel": "HACH CODmax II",
		"calType": "standard_check", "stdOrLabVal": 50.0, "analyzerVal": 58.0,
		"calDate": "2026-12-15",
	})
	if code != http.StatusOK {
		t.Fatalf("登记 COD 校准失败 (%d): %v", code, resCod)
	}
	dm := t48WwtpDataMap(t, resCod)
	if dm["qualified"] != false || dm["nextDueDate"] != "2026-12-22" {
		t.Fatalf("COD +16%% 应判不合格且下次到期 2026-12-22，实际 %v", dm)
	}
	calID := uint(dm["id"].(float64))

	// 不合格记录禁止直接合格归档（拦 400）
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/hj355-calibrations/%d/verify", calID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("不合格校准直接合格归档应返回 400，实际 %d", code)
	}

	// 整改派单并自动生成工单回写单号
	code, resRect := t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/hj355-calibrations/%d/rectify", calID), map[string]any{
		"rectifyAction": "清洗消解池并更换蠕动泵管后重新标定", "createWorkOrder": true,
	})
	if code != http.StatusOK {
		t.Fatalf("整改派单失败 (%d): %v", code, resRect)
	}
	calObj := t48WwtpDataMap(t, resRect)["calibration"].(map[string]any)
	woCode, _ := calObj["workOrderCode"].(string)
	if woCode == "" || calObj["status"] != "rectifying" {
		t.Fatalf("整改派单应自动生成工单并回写单号，实际 %v", calObj)
	}
	var wo model.WorkOrder
	if err := ctx.h.DB.Where("code = ?", woCode).First(&wo).Error; err != nil {
		t.Fatalf("未查到自动创建的工单 %s: %v", woCode, err)
	}

	// 复检合格后方可归档
	code, resVer := t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/hj355-calibrations/%d/verify", calID), map[string]any{
		"recheckAnalyzerVal": 51.5, // +3% 合格
	})
	if code != http.StatusOK {
		t.Fatalf("复检合格归档失败 (%d): %v", code, resVer)
	}
	vm := t48WwtpDataMap(t, resVer)
	if vm["status"] != "verified" || vm["qualified"] != true {
		t.Fatalf("复检合格后应置为 verified & qualified=true，实际 %v", vm)
	}
}

func TestT48WwtpReclaimedWaterConservationAndQualityGates(t *testing.T) {
	ctx := t48WwtpSetupTest(t, false)

	// 新增再生水大用户，服务端自动对齐国标
	code, resCu := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/reclaimed-customers", map[string]any{
		"customerCode": "RC-SZ-T01", "plantId": 1, "customerName": "华能苏州热电厂",
		"usageCategory": "industrial_cooling", "contractNo": "HT-T01",
		"annualQuotaWanM3": 1200, "unitPriceYuan": 2.0, "pipelineDn": "DN500",
	})
	if code != http.StatusOK {
		t.Fatalf("新增再生水用户失败 (%d): %v", code, resCu)
	}
	cu := t48WwtpDataMap(t, resCu)
	if cu["waterStandard"] != "GB/T 19923-2024 工业用水" {
		t.Fatalf("工业冷却应自动对齐 GB/T 19923-2024，实际 %v", cu["waterStandard"])
	}
	custID := uint(cu["id"].(float64))

	// 产水 > 处理总量拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/reclaimed-logs", map[string]any{
		"plantId": 1, "customerId": custID, "period": "2026-12",
		"wwtpTreatedWanM3": 100, "producedWanM3": 120, "suppliedWanM3": 80, "selfUsedWanM3": 10,
		"turbidityNtu": 2.0, "residualChlorine": 0.4, "bod5MgL": 4.0, "nh3nMgL": 1.0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("产出量大于处理总量应返回 400，实际 %d", code)
	}

	// 产销水量守恒倒挂（外供+自用 > 产水）拦 400
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/reclaimed-logs", map[string]any{
		"plantId": 1, "customerId": custID, "period": "2026-12",
		"wwtpTreatedWanM3": 400, "producedWanM3": 100, "suppliedWanM3": 85, "selfUsedWanM3": 20,
		"turbidityNtu": 2.0, "residualChlorine": 0.4, "bod5MgL": 4.0, "nh3nMgL": 1.0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("产销守恒倒挂应返回 400，实际 %d", code)
	}

	// 水质不达标记录（浊度 6.2 > 5.0），核算校验：回用率=(60+20)/400*100=20%，收入=60*2.0=120万元
	code, resLog := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/reclaimed-logs", map[string]any{
		"logCode": "RL-202612-T01", "plantId": 1, "customerId": custID, "period": "2026-12",
		"wwtpTreatedWanM3": 400, "producedWanM3": 90, "suppliedWanM3": 60, "selfUsedWanM3": 20,
		"turbidityNtu": 6.2, "residualChlorine": 0.35, "bod5MgL": 5.0, "nh3nMgL": 1.2,
		"unitPriceYuan": 2.0,
	})
	if code != http.StatusOK {
		t.Fatalf("登记再生水台账失败 (%d): %v", code, resLog)
	}
	lm := t48WwtpDataMap(t, resLog)
	if !t48WwtpAlmost(lm["reuseRatePct"].(float64), 20.0, 0.01) {
		t.Fatalf("回用率应为 20.0%%，实际 %v", lm["reuseRatePct"])
	}
	if !t48WwtpAlmost(lm["revenueWan"].(float64), 120.0, 0.01) {
		t.Fatalf("外供收入应为 120.0 万元，实际 %v", lm["revenueWan"])
	}
	if lm["qualityPass"] != false {
		t.Fatalf("浊度 6.2 应判水质不合格，实际 %v", lm["qualityPass"])
	}
	logID := uint(lm["id"].(float64))

	// 水质不达标缺说明禁结算（拦 400）
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/reclaimed-logs/%d/settle", logID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("水质不合格缺处置说明应禁止结算返回 400，实际 %d", code)
	}

	// 补填说明后允许结算
	code, resSettle := t48WwtpDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t48-wwtp/reclaimed-logs/%d/settle", logID), map[string]any{
		"qualityNote": "已降频改切备用超滤膜组并经用户确认按备用水源口径结算",
	})
	if code != http.StatusOK || t48WwtpDataMap(t, resSettle)["status"] != "settled" {
		t.Fatalf("补填说明后结算失败 (%d): %v", code, resSettle)
	}

	// 跨厂查询总览拦 403
	code, _ = t48WwtpDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-wwtp/overview?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂查询总览应返回 403，实际 %d", code)
	}
}

func TestT48WwtpDemoDataEmptyGuardAndIdempotent(t *testing.T) {
	// 1. nil db 安全返回 nil
	if err := PolishT48WwtpReclaimedDemoData(nil); err != nil {
		t.Fatalf("nil db 应返回 nil，实际 %v", err)
	}

	// 2. 空库无 plants 表：不得建表
	emptyDB, err := gorm.Open(sqlite.Open("file:t48wwtp_empty_notable?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT48WwtpReclaimedDemoData(emptyDB); err != nil {
		t.Fatalf("空库无 plants 表应返回 nil，实际 %v", err)
	}
	if emptyDB.Migrator().HasTable(&T48WwtpProdPlan{}) {
		t.Fatalf("空库守卫失效：无 plants 表时不应调用 AutoMigrate")
	}

	// 3. 有 plants 表但 0 行：不得建业务表
	zeroDB, err := gorm.Open(sqlite.Open("file:t48wwtp_empty_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT48WwtpReclaimedDemoData(zeroDB); err != nil {
		t.Fatalf("0 行厂站应返回 nil，实际 %v", err)
	}
	if zeroDB.Migrator().HasTable(&T48ReclaimedSupplyLog{}) {
		t.Fatalf("空库守卫失效：0 行厂站不应建表写数")
	}

	// 4. 有厂站时幂等初始化（调用两次行数完全一致）
	ctx := t48WwtpSetupTest(t, true)
	if err := PolishT48WwtpReclaimedDemoData(ctx.h.DB); err != nil {
		t.Fatalf("第二次调用幂等初始化失败: %v", err)
	}
	var cPlan, cBio, cChg, cCal, cQc, cCust, cLog int64
	ctx.h.DB.Model(&T48WwtpProdPlan{}).Count(&cPlan)
	ctx.h.DB.Model(&T49WwtpBioDiagnostic{}).Count(&cBio)
	ctx.h.DB.Model(&T48WwtpProcessChange{}).Count(&cChg)
	ctx.h.DB.Model(&T48Hj355Calibration{}).Count(&cCal)
	ctx.h.DB.Model(&T49Hj355QcDetail{}).Count(&cQc)
	ctx.h.DB.Model(&T48ReclaimedCustomer{}).Count(&cCust)
	ctx.h.DB.Model(&T48ReclaimedSupplyLog{}).Count(&cLog)
	if cPlan != 10 || cBio != 10 || cChg != 8 || cCal != 10 || cQc != 12 || cCust != 7 || cLog != 10 {
		t.Fatalf("幂等行数异常: plans=%d bios=%d changes=%d cals=%d qcs=%d customers=%d logs=%d", cPlan, cBio, cChg, cCal, cQc, cCust, cLog)
	}

	// 校验所有再生水种子严格满足水量守恒且回用率不超 100%
	var allLogs []T48ReclaimedSupplyLog
	ctx.h.DB.Find(&allLogs)
	for _, lg := range allLogs {
		if lg.ProducedWanM3 > lg.WwtpTreatedWanM3+1e-6 {
			t.Fatalf("再生水种子 %s 违反产水量<=处理总量: prod=%.2f treated=%.2f", lg.LogCode, lg.ProducedWanM3, lg.WwtpTreatedWanM3)
		}
		if lg.SuppliedWanM3+lg.SelfUsedWanM3 > lg.ProducedWanM3+1e-6 {
			t.Fatalf("再生水种子 %s 违反外供+自用<=产水量: sup=%.2f self=%.2f prod=%.2f", lg.LogCode, lg.SuppliedWanM3, lg.SelfUsedWanM3, lg.ProducedWanM3)
		}
		if lg.ReuseRatePct < 15 || lg.ReuseRatePct > 65 {
			t.Fatalf("再生水种子 %s 回用率 %.2f%% 偏离合理区间 15%%~65%%", lg.LogCode, lg.ReuseRatePct)
		}
	}

	// 校验总览返回
	ctx.plants = []uint{1, 2}
	code, ov := t48WwtpDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-wwtp/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("总览查询失败 (%d): %v", code, ov)
	}
	od := t48WwtpDataMap(t, ov)
	if od["hj355TotalCount"].(float64) != 10 {
		t.Fatalf("总览 hj355TotalCount 应为 10，实际 %v", od["hj355TotalCount"])
	}
	if od["bioDiagCount"].(float64) != 10 {
		t.Fatalf("总览 bioDiagCount 应为 10，实际 %v", od["bioDiagCount"])
	}
	if od["hj355QcCount"].(float64) != 12 {
		t.Fatalf("总览 hj355QcCount 应为 12，实际 %v", od["hj355QcCount"])
	}
	if len(od["reclaimedMonthTrend"].([]any)) != 3 {
		t.Fatalf("总览 reclaimedMonthTrend 应包含近 3 个月，实际 %v", od["reclaimedMonthTrend"])
	}
	if len(od["bioTrendSeries"].([]any)) == 0 {
		t.Fatalf("总览 bioTrendSeries 不应为空")
	}
}

func TestT49WwtpBioDiagHj355QcAndReclaimedDetail(t *testing.T) {
	ctx := t48WwtpSetupTest(t, false)
	ctx.plants = []uint{1, 2}

	// 1. 生化工艺诊断参数门禁
	badPayloads := []map[string]any{
		{"plantId": 1, "inflowM3d": 0, "mlssMgL": 3200, "aerobicVolM3": 50000, "inTnMgL": 35, "mlvssRatio": 0.7},
		{"plantId": 1, "inflowM3d": 100000, "mlssMgL": -100, "aerobicVolM3": 50000, "inTnMgL": 35, "mlvssRatio": 0.7},
		{"plantId": 1, "inflowM3d": 100000, "mlssMgL": 3200, "aerobicVolM3": 0, "inTnMgL": 35, "mlvssRatio": 0.7},
		{"plantId": 1, "inflowM3d": 100000, "mlssMgL": 3200, "aerobicVolM3": 50000, "inTnMgL": 0, "mlvssRatio": 0.7},
		{"plantId": 1, "inflowM3d": 100000, "mlssMgL": 3200, "aerobicVolM3": 50000, "inTnMgL": 35, "mlvssRatio": 1.2},
	}
	for i, bp := range badPayloads {
		code, _ := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/bio-diagnostics", bp)
		if code != http.StatusBadRequest {
			t.Fatalf("生化诊断门禁 #%d 应返回 400，实际 %d", i, code)
		}
	}

	// 2. 丝状菌污泥膨胀自动识别：SV30=62, MLSS=3400 -> SVI=182.35 > 150
	code, res := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/bio-diagnostics", map[string]any{
		"diagCode": "BIO-T49-BULK", "plantId": 1, "diagDate": "2026-12-18",
		"inflowM3d": 120000, "inCodMgL": 290, "inBod5MgL": 120, "inTnMgL": 40, "inTpMgL": 4.0,
		"outTnMgL": 9.5, "outTpMgL": 0.25, "mlssMgL": 3400, "mlvssRatio": 0.70, "sv30Pct": 62,
		"aerobicVolM3": 54000, "airFlowNm3d": 650000, "actualCarbonKgD": 3200, "actualPacKgD": 3600,
		"waterTempC": 11.5,
	})
	if code != http.StatusOK {
		t.Fatalf("新增污泥膨胀诊断失败 (%d): %v", code, res)
	}
	bd := t48WwtpDataMap(t, res)
	if !t48WwtpAlmost(bd["sviMlG"].(float64), 182.35, 0.05) {
		t.Fatalf("SVI 应为 182.35 mL/g，实际 %v", bd["sviMlG"])
	}
	if bd["diagStatus"] != "sludge_bulking" {
		t.Fatalf("SVI>150 应判 sludge_bulking，实际 %v", bd["diagStatus"])
	}
	if !t48WwtpAlmost(bd["cnRatio"].(float64), 3.0, 0.02) {
		t.Fatalf("C/N 应为 3.0，实际 %v", bd["cnRatio"])
	}
	bulkID := uint(bd["id"].(float64))

	// 生化详情接口
	code, detRes := t48WwtpDoJSON(t, ctx.r, http.MethodGet, fmt.Sprintf("/api/biz/t48-wwtp/bio-diagnostics/%d/detail", bulkID), nil)
	if code != http.StatusOK {
		t.Fatalf("查询生化诊断详情失败 (%d): %v", code, detRes)
	}
	if len(t48WwtpDataMap(t, detRes)["metrics"].([]any)) != 6 {
		t.Fatalf("生化诊断详情应返回 6 项机理卡片")
	}

	// 3. 过曝气识别：气水比 = 780000/100000 = 7.8 > 7.0
	code, airRes := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/bio-diagnostics", map[string]any{
		"diagCode": "BIO-T49-AIR", "plantId": 1, "diagDate": "2026-12-19",
		"inflowM3d": 100000, "inCodMgL": 310, "inBod5MgL": 160, "inTnMgL": 35, "inTpMgL": 3.8,
		"outTnMgL": 8.0, "outTpMgL": 0.22, "mlssMgL": 3500, "mlvssRatio": 0.70, "sv30Pct": 38,
		"aerobicVolM3": 50000, "airFlowNm3d": 780000, "actualCarbonKgD": 0, "actualPacKgD": 3000,
		"waterTempC": 14.0,
	})
	if code != http.StatusOK || t48WwtpDataMap(t, airRes)["diagStatus"] != "over_aeration" {
		t.Fatalf("气水比 7.8 应判 over_aeration，实际 (%d) %v", code, airRes)
	}

	// 4. 低碳源识别：C/N = 120/40 = 3.0 < 4.0
	code, cnRes := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/bio-diagnostics", map[string]any{
		"diagCode": "BIO-T49-LOWCN", "plantId": 1, "diagDate": "2026-12-19",
		"inflowM3d": 100000, "inCodMgL": 260, "inBod5MgL": 120, "inTnMgL": 40, "inTpMgL": 3.8,
		"outTnMgL": 9.0, "outTpMgL": 0.22, "mlssMgL": 3500, "mlvssRatio": 0.70, "sv30Pct": 38,
		"aerobicVolM3": 50000, "airFlowNm3d": 540000, "actualCarbonKgD": 5400, "actualPacKgD": 3000,
		"waterTempC": 11.0,
	})
	if code != http.StatusOK || t48WwtpDataMap(t, cnRes)["diagStatus"] != "low_cn" {
		t.Fatalf("C/N=3.0 应判 low_cn，实际 (%d) %v", code, cnRes)
	}

	// 5. 工艺变更详情联动最新生化诊断基线
	_, chgCreate := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/process-changes", map[string]any{
		"changeCode": "PC-T49-D1", "plantId": 1, "processUnit": "blower",
		"paramName": "气水比上限", "paramUnit": "Nm³/m³", "beforeVal": "7.8", "afterVal": "5.8",
		"changeReason": "消除过曝气", "riskLevel": "high", "rollbackPlan": "末段DO<1.5恢复至6.8",
	})
	chgID := uint(t48WwtpDataMap(t, chgCreate)["id"].(float64))
	code, chgDet := t48WwtpDoJSON(t, ctx.r, http.MethodGet, fmt.Sprintf("/api/biz/t48-wwtp/process-changes/%d/detail", chgID), nil)
	if code != http.StatusOK {
		t.Fatalf("查询工艺变更详情失败 (%d): %v", code, chgDet)
	}
	if t48WwtpDataMap(t, chgDet)["latestBioDiag"] == nil {
		t.Fatalf("工艺变更详情应关联厂站最新生化诊断基线")
	}

	// 6. HJ 355 24h 漂移子表：超差自动判不合格
	_, calRes := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-calibrations", map[string]any{
		"calCode": "CAL-T49-01", "plantId": 1, "monitorPoint": "总排口 DW001",
		"factorCode": "COD", "calType": "standard_check", "stdOrLabVal": 50.0, "analyzerVal": 51.0,
	})
	calID := uint(t48WwtpDataMap(t, calRes)["id"].(float64))
	code, qcBad := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-qc", map[string]any{
		"qcCode": "QC-T49-BAD", "plantId": 1, "calibrationId": calID, "factorCode": "COD",
		"zeroDriftPct": 6.2, "spanDriftPct": 4.0, "reagentBatchNo": "K2Cr-01", "maintAction": "清洗光学窗",
	})
	if code != http.StatusOK || t48WwtpDataMap(t, qcBad)["driftPass"] != false {
		t.Fatalf("24h 零点漂移 6.2%% 应自动判 driftPass=false，实际 (%d) %v", code, qcBad)
	}
	code, qcOk := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/hj355-qc", map[string]any{
		"qcCode": "QC-T49-OK", "plantId": 1, "calibrationId": calID, "factorCode": "COD",
		"zeroDriftPct": 1.8, "spanDriftPct": -4.5, "reagentBatchNo": "K2Cr-02", "maintAction": "标液核查",
	})
	if code != http.StatusOK || t48WwtpDataMap(t, qcOk)["driftPass"] != true {
		t.Fatalf("漂移 1.8%%/-4.5%% 应判 driftPass=true，实际 (%d) %v", code, qcOk)
	}
	code, calDet := t48WwtpDoJSON(t, ctx.r, http.MethodGet, fmt.Sprintf("/api/biz/t48-wwtp/hj355-calibrations/%d/detail", calID), nil)
	if code != http.StatusOK || len(t48WwtpDataMap(t, calDet)["qcDetails"].([]any)) != 2 {
		t.Fatalf("校准详情应关联 2 条 24h 漂移记录，实际 (%d) %v", code, calDet)
	}

	// 7. 再生水国标逐项限值比对（景观补水 GB/T 18921-2019 BOD5 限值 ≤6.0）
	_, cuRes := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/reclaimed-customers", map[string]any{
		"customerCode": "RC-T49-LAND", "plantId": 1, "customerName": "生态湿地补水站",
		"usageCategory": "landscape_env", "contractNo": "HT-T49-01",
		"annualQuotaWanM3": 500, "unitPriceYuan": 1.50,
	})
	cuID := uint(t48WwtpDataMap(t, cuRes)["id"].(float64))
	_, lgRes := t48WwtpDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-wwtp/reclaimed-logs", map[string]any{
		"logCode": "RL-T49-LAND", "plantId": 1, "customerId": cuID, "period": "2026-12",
		"wwtpTreatedWanM3": 400, "producedWanM3": 160, "suppliedWanM3": 120, "selfUsedWanM3": 20,
		"turbidityNtu": 2.0, "residualChlorine": 0.30, "bod5MgL": 7.5, "nh3nMgL": 1.2, "unitPriceYuan": 1.50,
	})
	lgID := uint(t48WwtpDataMap(t, lgRes)["id"].(float64))
	code, lgDet := t48WwtpDoJSON(t, ctx.r, http.MethodGet, fmt.Sprintf("/api/biz/t48-wwtp/reclaimed-logs/%d/detail", lgID), nil)
	if code != http.StatusOK {
		t.Fatalf("查询再生水国标详情失败 (%d): %v", code, lgDet)
	}
	ld := t48WwtpDataMap(t, lgDet)
	if ld["standardCode"] != "GB/T 18921-2019" {
		t.Fatalf("景观补水应匹配 GB/T 18921-2019，实际 %v", ld["standardCode"])
	}
	if ld["overallStandardPass"] != false {
		t.Fatalf("景观补水 BOD5=7.5>6.0 应判 overallStandardPass=false，实际 %v", ld["overallStandardPass"])
	}
	checks := ld["standardChecks"].([]any)
	if len(checks) != 6 {
		t.Fatalf("国标逐项比对表应含 6 项指标，实际 %d", len(checks))
	}
	stmt := ld["statement"].(map[string]any)
	if stmt["statementNo"] != "STM-RL-T49-LAND" {
		t.Fatalf("对账单号异常: %v", stmt["statementNo"])
	}
}
