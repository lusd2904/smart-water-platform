package handler

import (
	"bytes"
	"encoding/json"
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

type t48DrHyTestEnvCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t48DrHyTestEnv(t *testing.T) *t48DrHyTestEnvCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t48drhy_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "姑苏片区水务中心", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "吴中城南污水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "姑苏片区水务中心", ShortName: "姑苏中心", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "吴中城南污水厂", ShortName: "城南厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "片区经理", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhou_hw", Name: "周宏伟", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "gu_xf", Name: "顾晓峰", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "other_mgr", Name: "吴中厂长", RoleID: 1, OrgID: 3})

	ctx := &t48DrHyTestEnvCtx{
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
	ctx.h.registerT48DrainHydro(api)
	return ctx
}

func t48DrHyDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t48DrHyMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	idFloat, ok := m["id"].(float64)
	if !ok || idFloat <= 0 {
		t.Fatalf("期望有效 id 字段，实际: %v", m)
	}
	return strconv.Itoa(int(idFloat))
}

func TestT48DrHyDesiltingVoucherHardGate(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	// 计划清淤长度 <= 0 拦 400
	code, _ := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/desilting", map[string]any{
		"plantId": 1, "roadSection": "人民路中段", "facilityType": "sewer_pipe", "planLengthM": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("计划长度<=0 应拦 400，实际 %d", code)
	}

	// 新建清淤计划
	code, res := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/desilting", map[string]any{
		"plantId": 1, "orderCode": "DS-T-001", "roadSection": "干将西路污水干管",
		"facilityType": "sewer_pipe", "pipeDn": "DN800", "planLengthM": 300, "teamName": "姑苏管网养护一队",
	})
	if code != http.StatusOK {
		t.Fatalf("新建清淤计划失败: %d %v", code, res)
	}
	id := t48DrHyMustID(t, res["data"].(map[string]any))

	// 缺淤泥处置联单拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/desilting/"+id+"/verify", map[string]any{
		"actualLengthM": 305, "sludgeM3": 12.4, "disposalVoucher": "", "verifierName": "周宏伟",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺处置联单应拦 400，实际 %d", code)
	}

	// 缺验收人拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/desilting/"+id+"/verify", map[string]any{
		"actualLengthM": 305, "sludgeM3": 12.4, "disposalVoucher": "SZ-SL-001", "verifierName": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺验收人应拦 400，实际 %d", code)
	}

	// 正常验收通过
	code, res = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/desilting/"+id+"/verify", map[string]any{
		"actualLengthM": 305, "sludgeM3": 12.4, "disposalVoucher": "SZ-SL-202612-0901", "verifierName": "周宏伟",
	})
	if code != http.StatusOK {
		t.Fatalf("清淤正常验收失败: %d %v", code, res)
	}
	if res["data"].(map[string]any)["status"] != "verified" {
		t.Fatalf("期望状态 verified，实际 %v", res["data"])
	}
}

func TestT48DrHyThirdPartyFourStepAndSuspend(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	// 1. 申报第三方施工保护
	code, res := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party", map[string]any{
		"plantId": 1, "protCode": "TP-T-001", "projectName": "地铁出入口基坑围护",
		"constructorOrg": "中铁十局姑苏地铁项目部", "affectedPipeDesc": "DN1000 污水干管",
		"distanceToPipeM": 2.5, "riskLevel": "high", "applicantName": "陆建明",
	})
	if code != http.StatusOK {
		t.Fatalf("申报失败: %d %v", code, res)
	}
	id := t48DrHyMustID(t, res["data"].(map[string]any))

	// 同人审批拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/approve-scheme", map[string]any{
		"protSchemeNo": "BH-001", "briefingRecord": "已完成交底", "approverName": "陆建明",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人审批应拦 400，实际 %d", code)
	}

	// 未审批跳步进场监护拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/start-guard", map[string]any{
		"guardianName": "林志强",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跳步进场监护应拦 400，实际 %d", code)
	}

	// 异人审批通过
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/approve-scheme", map[string]any{
		"protSchemeNo": "BH-001", "briefingRecord": "已完成钢板桩防护交底签字", "approverName": "周宏伟",
	})
	if code != http.StatusOK {
		t.Fatalf("审批方案失败: %d", code)
	}

	// 进场监护
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/start-guard", map[string]any{
		"guardianName": "林志强",
	})
	if code != http.StatusOK {
		t.Fatalf("进场监护失败: %d", code)
	}

	// 无签到记录禁验收拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/accept", map[string]any{
		"settlementMm": 8.0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("无签到记录应拦 400，实际 %d", code)
	}

	// 签到一次
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/checkin", map[string]any{
		"guardianName": "林志强", "note": "上午旁站巡查正常",
	})
	if code != http.StatusOK {
		t.Fatalf("签到失败: %d", code)
	}

	// 沉降超过 20mm 禁验收拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/accept", map[string]any{
		"settlementMm": 23.5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("沉降超 20mm 应拦 400，实际 %d", code)
	}

	// 正常复测验收通过
	code, res = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id+"/accept", map[string]any{
		"settlementMm": 9.2, "note": "沉降复测合格",
	})
	if code != http.StatusOK {
		t.Fatalf("正常验收失败: %d %v", code, res)
	}
	if res["data"].(map[string]any)["stage"] != "accepted" {
		t.Fatalf("期望 stage=accepted，实际 %v", res["data"])
	}

	// 另一单据：测试停工联动创建 WorkOrder
	code, res2 := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party", map[string]any{
		"plantId": 1, "protCode": "TP-T-002", "projectName": "管廊违规开挖",
		"constructorOrg": "某市政施工队", "affectedPipeDesc": "DN600 雨水管",
		"distanceToPipeM": 1.2, "riskLevel": "high", "applicantName": "王慧敏",
	})
	if code != http.StatusOK {
		t.Fatalf("新建第二单失败: %d", code)
	}
	id2 := t48DrHyMustID(t, res2["data"].(map[string]any))

	code, suspRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+id2+"/suspend", map[string]any{
		"suspendReason": "未按交底方案擅自机械开挖管线上覆土",
	})
	if code != http.StatusOK {
		t.Fatalf("责令停工失败: %d %v", code, suspRes)
	}
	sData := suspRes["data"].(map[string]any)
	rec := sData["record"].(map[string]any)
	if rec["stage"] != "suspended" {
		t.Fatalf("期望 stage=suspended，实际 %v", rec["stage"])
	}
	if rec["workOrderCode"] == "" || rec["workOrderCode"] == nil {
		t.Fatalf("停工应联动生成巡查工单，实际 %v", rec)
	}
	var woCount int64
	ctx.h.DB.Model(&model.WorkOrder{}).Where("code = ?", rec["workOrderCode"]).Count(&woCount)
	if woCount != 1 {
		t.Fatalf("期望 work_orders 表新增 1 条工单，实际 %d", woCount)
	}
}

func TestT48DrHyMisconnectionWaterTestGate(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	code, res := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/misconnections", map[string]any{
		"plantId": 1, "caseCode": "MC-T-001", "districtName": "姑苏区",
		"addressDesc": "学士街排口", "misconnType": "sewage_to_rain", "sourceUnit": "临街餐饮店",
		"estLeakM3D": 18.5, "estCodReduceKgD": 6.2,
	})
	if code != http.StatusOK {
		t.Fatalf("新建混错接失败: %d", code)
	}
	id := t48DrHyMustID(t, res["data"].(map[string]any))

	// 从 found 跳步直接 verify 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/misconnections/"+id+"/verify", map[string]any{
		"waterTestPassed": true, "verifierName": "周宏伟",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跳步销号应拦 400，实际 %d", code)
	}

	// 启动改造
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/misconnections/"+id+"/start-rectify", map[string]any{
		"designPlan": "改接 DN200 污水支管", "rectifyUnit": "姑苏改造项目部",
	})
	if code != http.StatusOK {
		t.Fatalf("启动改造失败: %d", code)
	}

	// 未通过通水/闭水试验禁销号拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/misconnections/"+id+"/verify", map[string]any{
		"waterTestPassed": false, "verifierName": "周宏伟",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未通水试验应拦 400，实际 %d", code)
	}

	// 通过通水试验正常销号
	code, res = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/misconnections/"+id+"/verify", map[string]any{
		"waterTestPassed": true, "verifierName": "周宏伟",
	})
	if code != http.StatusOK {
		t.Fatalf("混错接销号失败: %d %v", code, res)
	}
	if res["data"].(map[string]any)["status"] != "verified" {
		t.Fatalf("期望 verified，实际 %v", res["data"])
	}
}

func TestT48DrHyStorageModeAndBlackOdorGrade(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	// 1. 新建截流蓄水态调蓄池
	code, res := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers", map[string]any{
		"plantId": 1, "recordCode": "SR-T-001", "recordKind": "storage_tank",
		"assetName": "测试区调蓄池", "designVolM3": 10000, "currentVolM3": 6000, "storageMode": "rain_capture",
	})
	if code != http.StatusOK {
		t.Fatalf("新建调蓄池失败: %d %v", code, res)
	}
	tankID := t48DrHyMustID(t, res["data"].(map[string]any))

	// 超设计容积拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+tankID+"/switch-mode", map[string]any{
		"storageMode": "rain_capture", "currentVolM3": 12000,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超容积应拦 400，实际 %d", code)
	}

	// 从 rain_capture 跳过 post_drain_flush 直切 dry_standby 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+tankID+"/switch-mode", map[string]any{
		"storageMode": "dry_standby", "currentVolM3": 100, "flushCompleted": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跳过冲洗直切待命应拦 400，实际 %d", code)
	}

	// 先切入 post_drain_flush
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+tankID+"/switch-mode", map[string]any{
		"storageMode": "post_drain_flush", "currentVolM3": 1200, "flushCompleted": false,
	})
	if code != http.StatusOK {
		t.Fatalf("切入冲洗模式失败: %d", code)
	}

	// 未抽空（>5%，1200 > 500）切 dry_standby 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+tankID+"/switch-mode", map[string]any{
		"storageMode": "dry_standby", "currentVolM3": 1200, "flushCompleted": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未抽空切待命应拦 400，实际 %d", code)
	}

	// 未完成冲洗切 dry_standby 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+tankID+"/switch-mode", map[string]any{
		"storageMode": "dry_standby", "currentVolM3": 200, "flushCompleted": false,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未完成冲洗切待命应拦 400，实际 %d", code)
	}

	// 抽空且完成冲洗切 dry_standby 通过
	code, res = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+tankID+"/switch-mode", map[string]any{
		"storageMode": "dry_standby", "currentVolM3": 300, "flushCompleted": true,
	})
	if code != http.StatusOK {
		t.Fatalf("合法恢复待命失败: %d %v", code, res)
	}

	// 2. 黑臭水体自动分级（忽视前端伪造字段）
	code, rRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers", map[string]any{
		"plantId": 1, "recordCode": "SR-T-002", "recordKind": "black_odorous_river",
		"assetName": "外城河断面", "transparencyCm": 8, "doMgL": 0.1, "nh3nMgL": 18, "orpMv": -230,
		"blackOdorGrade": "clear",
	})
	if code != http.StatusOK {
		t.Fatalf("新建河道断面失败: %d %v", code, rRes)
	}
	riverData := rRes["data"].(map[string]any)
	riverID := t48DrHyMustID(t, riverData)
	if riverData["blackOdorGrade"] != "severe" {
		t.Fatalf("期望服务端判定 severe，实际 %v", riverData["blackOdorGrade"])
	}

	// 采样 -> mild
	code, mRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+riverID+"/sample", map[string]any{
		"transparencyCm": 22, "doMgL": 2.4, "nh3nMgL": 6.0, "orpMv": 80,
	})
	if code != http.StatusOK || mRes["data"].(map[string]any)["blackOdorGrade"] != "mild" {
		t.Fatalf("期望 mild，实际 %d %v", code, mRes)
	}

	// 采样 -> clear
	code, cRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/storage-rivers/"+riverID+"/sample", map[string]any{
		"transparencyCm": 45, "doMgL": 5.8, "nh3nMgL": 1.2, "orpMv": 160,
	})
	if code != http.StatusOK || cRes["data"].(map[string]any)["blackOdorGrade"] != "clear" {
		t.Fatalf("期望 clear，实际 %d %v", code, cRes)
	}
}

func TestT48DrHyEcoFlowAndRiverGate(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	// 生态基流 <= 0 拦 400
	code, _ := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/eco-flows", map[string]any{
		"plantId": 1, "basinOrRiver": "阳澄湖", "controlSection": "东闸",
		"minEcoFlowM3S": 0, "actualFlowM3S": 5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("minEcoFlow<=0 应拦 400，实际 %d", code)
	}

	// 实测低于基流自动判 breach
	code, eRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/eco-flows", map[string]any{
		"plantId": 1, "flowCode": "EF-T-001", "basinOrRiver": "太湖水系",
		"controlSection": "胥口断面", "waterRightWanM3": 1200, "actualUseWanM3": 980,
		"minEcoFlowM3S": 10, "actualFlowM3S": 7.5, "period": "2026-12",
	})
	if code != http.StatusOK {
		t.Fatalf("新建生态基流失败: %d %v", code, eRes)
	}
	eData := eRes["data"].(map[string]any)
	eID := t48DrHyMustID(t, eData)
	if eData["ecoStatus"] != "breach" {
		t.Fatalf("期望自动判 breach，实际 %v", eData["ecoStatus"])
	}

	// 空措施 dispatch 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/eco-flows/"+eID+"/dispatch", map[string]any{
		"dispatchMeasure": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("空补水措施应拦 400，实际 %d", code)
	}

	// 执行补水调度（尚未完全达标则缓解为 warning）
	code, dRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/eco-flows/"+eID+"/dispatch", map[string]any{
		"dispatchMeasure": "开启上游2号闸门应急生态补水", "actualFlowM3S": 8.5,
	})
	if code != http.StatusOK || dRes["data"].(map[string]any)["ecoStatus"] != "warning" {
		t.Fatalf("期望缓解为 warning，实际 %d %v", code, dRes)
	}

	// 河湖长巡河/闸泵跳步销号与缺影像编号拦 400
	code, rgRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/river-gates", map[string]any{
		"plantId": 1, "itemCode": "RG-T-001", "itemKind": "river_patrol",
		"riverOrStationName": "平江河", "chiefOrMaintainer": "周宏伟",
		"issueOrTaskTitle": "岸坡浮萍聚集", "severity": "medium",
	})
	if code != http.StatusOK {
		t.Fatalf("新建巡河任务失败: %d", code)
	}
	rgID := t48DrHyMustID(t, rgRes["data"].(map[string]any))

	// open 直接 close 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/river-gates/"+rgID+"/close", map[string]any{
		"rectifyMeasure": "已清理", "photoVoucherNo": "IMG-01",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("open 跳步销号应拦 400，实际 %d", code)
	}

	// 交办生成工单
	code, dispRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/river-gates/"+rgID+"/dispatch", map[string]any{
		"assignee": "保洁一班",
	})
	if code != http.StatusOK {
		t.Fatalf("交办失败: %d %v", code, dispRes)
	}
	rgRec := dispRes["data"].(map[string]any)["record"].(map[string]any)
	if rgRec["workOrderCode"] == "" || rgRec["workOrderCode"] == nil {
		t.Fatalf("交办应联动创建工单，实际 %v", rgRec)
	}

	// 缺影像编号拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/river-gates/"+rgID+"/close", map[string]any{
		"rectifyMeasure": "已打捞清运完毕", "photoVoucherNo": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺影像编号应拦 400，实际 %d", code)
	}

	// 正常销号
	code, cRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/river-gates/"+rgID+"/close", map[string]any{
		"rectifyMeasure": "已打捞清运完毕", "photoVoucherNo": "IMG-PJ-20261209",
	})
	if code != http.StatusOK || cRes["data"].(map[string]any)["status"] != "closed" {
		t.Fatalf("巡河销号失败: %d %v", code, cRes)
	}
}

func TestT48DrHyCrossPlantForbiddenAndDemoGuard(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	// 跨厂查询总览与列表返 403
	code, _ := t48DrHyDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-drain-hydro/overview?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂总览应返 403，实际 %d", code)
	}
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-drain-hydro/desilting?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂列表应返 403，实际 %d", code)
	}
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/desilting", map[string]any{
		"plantId": 2, "roadSection": "越权路段", "facilityType": "sewer_pipe", "planLengthM": 100,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂创建应返 403，实际 %d", code)
	}

	// 空库守卫：无 plants 表不建表不报错
	emptyDB, err := gorm.Open(sqlite.Open("file:t48drhy_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT48DrainHydroDemoData(nil); err != nil {
		t.Fatalf("nil db 应返回 nil: %v", err)
	}
	if err := PolishT48DrainHydroDemoData(emptyDB); err != nil {
		t.Fatalf("无 plants 表应返回 nil: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T48DrainDesiltingOrder{}) {
		t.Fatal("空库守卫严禁调用 AutoMigrate 建表")
	}

	// 有 plants 表但 0 行也不写数不建表
	if err := emptyDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT48DrainHydroDemoData(emptyDB); err != nil {
		t.Fatalf("0 行厂站应返回 nil: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T48DrainDesiltingOrder{}) {
		t.Fatal("0 行厂站严禁调用 AutoMigrate 建表")
	}

	// 幂等验证：重复调用不增行
	var c1, c2 int64
	ctx.h.DB.Model(&T48DrainDesiltingOrder{}).Count(&c1)
	if err := PolishT48DrainHydroDemoData(ctx.h.DB); err != nil {
		t.Fatal(err)
	}
	ctx.h.DB.Model(&T48DrainDesiltingOrder{}).Count(&c2)
	if c1 == 0 || c1 != c2 {
		t.Fatalf("期望幂等数据非空且不重复写入: before=%d after=%d", c1, c2)
	}

	// 确认总览接口可正常返回聚合数据
	code, ov := t48DrHyDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-drain-hydro/overview", nil)
	if code != http.StatusOK || ov["data"] == nil {
		t.Fatalf("总览接口失败: %d %v", code, ov)
	}
}

func TestT49DrHyFloodCsoTpLogAndIrrigation(t *testing.T) {
	ctx := t48DrHyTestEnv(t)

	// 1. 核验 T49 幂等种子数据量
	checkCnt := func(modelPtr any, want int64, label string) {
		t.Helper()
		var got int64
		if err := ctx.h.DB.Model(modelPtr).Count(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s 种子数量不符: want=%d got=%d", label, want, got)
		}
	}
	checkCnt(&T48DrainDesiltingOrder{}, 8, "清淤养护")
	checkCnt(&T48DrainThirdPartyProt{}, 6, "第三方施工保护")
	checkCnt(&T49DrainTpCheckin{}, 14, "旁站沉降日志")
	checkCnt(&T48DrainMisconnection{}, 7, "雨污混错接")
	checkCnt(&T48DrainStorageRiver{}, 10, "调蓄池与黑臭水体")
	checkCnt(&T49DrainFloodCso{}, 10, "易涝点与CSO")
	checkCnt(&T48HydroEcoFlow{}, 6, "生态基流")
	checkCnt(&T49HydroIrrigationPlan{}, 7, "现代化灌区轮灌")
	checkCnt(&T48HydroRiverGate{}, 10, "河湖长四乱与闸泵")

	// 2. 易涝点一点一策布防门禁 + CSO 溢流 COD 负荷精算
	code, _ := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso", map[string]any{
		"plantId": 1, "recordType": "cso_outfall", "pointName": "负数拦截测试",
		"overflowVolM3": -10, "overflowCodMgL": 200,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("溢流体积为负应拦 400，实际 %d", code)
	}
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso", map[string]any{
		"plantId": 1, "recordType": "cso_outfall", "pointName": "COD负数测试",
		"overflowVolM3": 100, "overflowCodMgL": -5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("溢流COD为负应拦 400，实际 %d", code)
	}

	// 新建无责任人与方案的易涝点 -> 启动布防应拦 400
	code, fpRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso", map[string]any{
		"plantId": 1, "recordCode": "FP-T-001", "recordType": "flood_point",
		"pointName": "测试下穿立交", "districtName": "姑苏区", "warnDepthCm": 15,
	})
	if code != http.StatusOK {
		t.Fatalf("新建易涝点失败: %d %v", code, fpRes)
	}
	fpID := t48DrHyMustID(t, fpRes["data"].(map[string]any))
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso/"+fpID+"/deploy", map[string]any{
		"dutyLeader": "", "onePointPlan": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("易涝点缺责任人与方案启动布防应拦 400，实际 %d", code)
	}
	code, depRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso/"+fpID+"/deploy", map[string]any{
		"dutyLeader": "周宏伟", "onePointPlan": "前置 1000m³/h 移动泵车与 200 只沙袋强排。", "mobilePumpM3H": 1000, "sandbagCount": 200,
	})
	if code != http.StatusOK || depRes["data"].(map[string]any)["responseStatus"] != "deployed" {
		t.Fatalf("易涝点正常布防失败: %d %v", code, depRes)
	}

	// 新建 CSO 并登记雨季溢流事件，服务端精确计算 COD 负荷 (4000 * 250 / 1000 = 1000 kg)
	code, csoRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso", map[string]any{
		"plantId": 1, "recordCode": "CSO-T-001", "recordType": "cso_outfall",
		"pointName": "测试合流制溢流口", "districtName": "姑苏区", "codLoadKg": 99999,
	})
	if code != http.StatusOK {
		t.Fatalf("新建CSO失败: %d %v", code, csoRes)
	}
	csoID := t48DrHyMustID(t, csoRes["data"].(map[string]any))
	code, evRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/flood-cso/"+csoID+"/record-event", map[string]any{
		"rainfallMm": 45.2, "overflowMin": 80, "overflowVolM3": 4000, "overflowCodMgL": 250, "responseStatus": "draining",
	})
	if code != http.StatusOK {
		t.Fatalf("CSO登记溢流事件失败: %d %v", code, evRes)
	}
	if got := evRes["data"].(map[string]any)["codLoadKg"].(float64); got != 1000 {
		t.Fatalf("CSO COD 负荷精算错误: want=1000 got=%.2f", got)
	}
	code, fcDet := t48DrHyDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-drain-hydro/flood-cso/"+csoID+"/detail", nil)
	if code != http.StatusOK || fcDet["data"] == nil {
		t.Fatalf("CSO详情接口失败: %d %v", code, fcDet)
	}

	// 3. 第三方施工旁站签到日志子表 + 事务联动主表次数/沉降 + >20mm 返回告警
	code, tpRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party", map[string]any{
		"plantId": 1, "protCode": "TP-T-LOG", "projectName": "测试基坑沉降联动",
		"constructorOrg": "苏州建设", "affectedPipeDesc": "DN1000 污水干管",
		"distanceToPipeM": 2.0, "riskLevel": "high", "applicantName": "陆建明",
	})
	if code != http.StatusOK {
		t.Fatalf("新建施工保护失败: %d", code)
	}
	tpID := t48DrHyMustID(t, tpRes["data"].(map[string]any))
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+tpID+"/approve-scheme", map[string]any{
		"protSchemeNo": "BH-LOG-1", "briefingRecord": "已完成交底", "approverName": "周宏伟",
	})
	if code != http.StatusOK {
		t.Fatalf("审批方案失败: %d", code)
	}
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+tpID+"/start-guard", map[string]any{
		"guardianName": "陈建国",
	})
	if code != http.StatusOK {
		t.Fatalf("进场监护失败: %d", code)
	}

	// 第一次正常沉降签到 (8.5mm -> overLimit=false)
	code, ci1 := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+tpID+"/checkin", map[string]any{
		"guardianName": "陈建国", "settlementMm": 8.5, "pipeIntact": true,
		"photoVoucherNo": "IMG-LOG-1", "findingNote": "沉降受控",
	})
	if code != http.StatusOK {
		t.Fatalf("第一次签到失败: %d %v", code, ci1)
	}
	ci1Data := ci1["data"].(map[string]any)
	if ci1Data["overLimit"] != false {
		t.Fatalf("8.5mm 不应超限告警: %v", ci1Data)
	}

	// 第二次超限沉降签到 (21.6mm -> overLimit=true)
	code, ci2 := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/third-party/"+tpID+"/checkin", map[string]any{
		"guardianName": "陈建国", "settlementMm": 21.6, "pipeIntact": false,
		"photoVoucherNo": "IMG-LOG-2", "findingNote": "超红线预警",
	})
	if code != http.StatusOK {
		t.Fatalf("第二次签到失败: %d %v", code, ci2)
	}
	ci2Data := ci2["data"].(map[string]any)
	if ci2Data["overLimit"] != true {
		t.Fatalf("21.6mm 必须返回 overLimit=true: %v", ci2Data)
	}
	rec := ci2Data["record"].(map[string]any)
	if int(rec["checkinCount"].(float64)) != 2 || rec["settlementMm"].(float64) != 21.6 {
		t.Fatalf("主表次数或沉降未同步更新: %v", rec)
	}
	// 详情聚合接口验证返回 2 条日志
	code, tpDet := t48DrHyDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-drain-hydro/third-party/"+tpID+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("第三方施工详情失败: %d %v", code, tpDet)
	}
	logs := tpDet["data"].(map[string]any)["logs"].([]any)
	if len(logs) != 2 {
		t.Fatalf("期望旁站日志 2 条，实际 %d", len(logs))
	}

	// 4. 现代化灌区干-支-斗三级轮灌：水量守恒、跳步拦截、渠系利用系数与超定额累进水费精算
	// 渠首引水 <= 0 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations", map[string]any{
		"plantId": 1, "districtName": "测试灌区", "canalHierarchy": "干渠→支渠→斗口",
		"cropType": "水稻", "headIntakeWanM3": 0, "quotaWanM3": 100, "terminalDeliveredWanM3": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("渠首引水<=0 应拦 400，实际 %d", code)
	}
	// 实配大于引水违背水量守恒拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations", map[string]any{
		"plantId": 1, "districtName": "测试灌区", "canalHierarchy": "干渠→支渠→斗口",
		"cropType": "水稻", "headIntakeWanM3": 100, "quotaWanM3": 90, "terminalDeliveredWanM3": 105,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("实配>引水违背守恒应拦 400，实际 %d", code)
	}

	// 正常创建 planned 计划
	code, irRes := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations", map[string]any{
		"plantId": 1, "planCode": "IRR-T-001", "districtName": "吴中太湖生态灌区",
		"canalHierarchy": "西干渠 → 二支渠 → 测试1#斗口", "cropType": "水稻",
		"irrAreaWanMu": 2.0, "rotationRound": "第5轮灌",
		"headIntakeWanM3": 200, "quotaWanM3": 100, "terminalDeliveredWanM3": 0,
		"baseWaterPrice": 0.12, "excessSurchargeRate": 1.5, "droughtLevel": "mild",
	})
	if code != http.StatusOK {
		t.Fatalf("创建灌区计划失败: %d %v", code, irRes)
	}
	irID := t48DrHyMustID(t, irRes["data"].(map[string]any))

	// planned 直接跳步 settled 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations/"+irID+"/advance", map[string]any{
		"targetStage": "settled", "terminalDeliveredWanM3": 120,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("planned 跳步 settled 应拦 400，实际 %d", code)
	}

	// 推进至 irrigating
	code, st1 := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations/"+irID+"/advance", map[string]any{
		"targetStage": "irrigating",
	})
	if code != http.StatusOK || st1["data"].(map[string]any)["record"].(map[string]any)["stage"] != "irrigating" {
		t.Fatalf("推进 irrigating 失败: %d %v", code, st1)
	}

	// 结算违背水量守恒 (210 > 200) 拦 400
	code, _ = t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations/"+irID+"/advance", map[string]any{
		"targetStage": "settled", "terminalDeliveredWanM3": 210,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("结算实配>引水应拦 400，实际 %d", code)
	}

	// 正常结算：引水 200、定额 100、实配 104 -> 利用系数 0.52 (<0.55 渗漏预警 leakWarn=true)
	// 水费：100 * 0.12 + 4 * 0.12 * 1.5 = 12.0 + 0.72 = 12.72 万元
	code, st2 := t48DrHyDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-drain-hydro/irrigations/"+irID+"/advance", map[string]any{
		"targetStage": "settled", "terminalDeliveredWanM3": 104,
	})
	if code != http.StatusOK {
		t.Fatalf("灌区结算失败: %d %v", code, st2)
	}
	st2Data := st2["data"].(map[string]any)
	irRec := st2Data["record"].(map[string]any)
	if irRec["canalEfficiency"].(float64) != 0.52 {
		t.Fatalf("渠系水利用系数精算错误: want=0.52 got=%v", irRec["canalEfficiency"])
	}
	if irRec["totalWaterFeeWan"].(float64) != 12.72 {
		t.Fatalf("超定额累进水费精算错误: want=12.72 got=%v", irRec["totalWaterFeeWan"])
	}
	if st2Data["leakWarn"] != true {
		t.Fatalf("利用系数 0.52 应触发 leakWarn=true: %v", st2Data)
	}

	// 5. 其余新增详情接口连通性验证
	var dsRow T48DrainDesiltingOrder
	ctx.h.DB.First(&dsRow)
	var mcRow T48DrainMisconnection
	ctx.h.DB.First(&mcRow)
	var srRow T48DrainStorageRiver
	ctx.h.DB.Where("record_kind = ?", "black_odorous_river").First(&srRow)
	var efRow T48HydroEcoFlow
	ctx.h.DB.First(&efRow)
	var rgRow T48HydroRiverGate
	ctx.h.DB.First(&rgRow)
	for _, u := range []string{
		"/api/biz/t48-drain-hydro/desilting/" + strconv.Itoa(int(dsRow.ID)) + "/detail",
		"/api/biz/t48-drain-hydro/misconnections/" + strconv.Itoa(int(mcRow.ID)) + "/detail",
		"/api/biz/t48-drain-hydro/storage-rivers/" + strconv.Itoa(int(srRow.ID)) + "/detail",
		"/api/biz/t48-drain-hydro/irrigations/" + irID + "/detail",
		"/api/biz/t48-drain-hydro/eco-flows/" + strconv.Itoa(int(efRow.ID)) + "/detail",
		"/api/biz/t48-drain-hydro/river-gates/" + strconv.Itoa(int(rgRow.ID)) + "/detail",
	} {
		code, dRes := t48DrHyDoJSON(t, ctx.r, http.MethodGet, u, nil)
		if code != http.StatusOK || dRes["data"] == nil {
			t.Fatalf("详情接口 %s 失败: %d %v", u, code, dRes)
		}
	}

	// 6. 总览聚合含 floodCso 与 irrigation 字段
	code, ov := t48DrHyDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-drain-hydro/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("总览接口失败: %d", code)
	}
	ovData := ov["data"].(map[string]any)
	if ovData["floodCso"] == nil || ovData["irrigation"] == nil {
		t.Fatalf("总览接口缺少 floodCso 或 irrigation: %v", ovData)
	}
}
