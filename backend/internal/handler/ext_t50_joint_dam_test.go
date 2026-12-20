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

type t50JntDamTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t50JntDamNewEnv(t *testing.T) *t50JntDamTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t50jntdam_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "园区金鸡湖中心", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "姑苏片区水务中心", ShortName: "姑苏中心", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "园区金鸡湖中心", ShortName: "园区中心", Capacity: 25},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "片区经理", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhou_hw", Name: "周宏伟", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "gu_xf", Name: "顾晓峰", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "park_mgr", Name: "园区经理", RoleID: 1, OrgID: 3})

	ctx := &t50JntDamTestCtx{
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
	ctx.h.registerT50JointDam(api)
	return ctx
}

func t50JntDamDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t50JntDamMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	idFloat, ok := m["id"].(float64)
	if !ok || idFloat <= 0 {
		t.Fatalf("期望有效 id 字段，实际: %v", m)
	}
	return strconv.Itoa(int(idFloat))
}

func TestT50JntDamHydraulicFormulaAndDryRun(t *testing.T) {
	ctx := t50JntDamNewEnv(t)

	var beforeCnt int64
	ctx.h.DB.Model(&T50StormSimulation{}).Count(&beforeCnt)

	// dryRun 实时预演
	code, res := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/storm-sims/simulate", map[string]any{
		"plantId":         1,
		"basinName":       "姑苏古城测试片区",
		"returnPeriodYr":  50,
		"rainfallMm":      160.0,
		"durationHours":   6.0,
		"catchmentKm2":    10.0,
		"runoffCoeff":     0.75,
		"riverLevelM":     3.70,
		"storageCapWanM3": 18.0,
		"pumpCapM3S":      36.0,
		"wwtpMaxShockM3H": 6000.0,
		"dryRun":          true,
	})
	if code != http.StatusOK {
		t.Fatalf("dryRun 水力推演失败: %d %v", code, res)
	}
	data := res["data"].(map[string]any)

	// 总径流量 = 10.0 * 160.0 * 0.75 / 10.0 = 120.00 万m³
	gotRunoff := data["totalRunoffWanM3"].(float64)
	if math.Abs(gotRunoff-120.0) > 0.01 {
		t.Fatalf("总产流径流量计算错误，期望 120.00，实际 %.2f", gotRunoff)
	}
	// 12 步长水文过程线
	series := data["hourlySeries"].([]any)
	if len(series) != 12 {
		t.Fatalf("水文过程线步长应为 12，实际 %d", len(series))
	}
	// 溢流削减率应在 [0, 100] 且 > 0
	reducePct := data["overflowReducePct"].(float64)
	if reducePct <= 0 || reducePct > 100 {
		t.Fatalf("联调预腾空溢流削减率异常: %.2f", reducePct)
	}
	// ActionPlan 应生成 4 类协同靶点
	plan := data["actionPlan"].([]any)
	if len(plan) != 4 {
		t.Fatalf("应生成 4 条分时段协同指令，实际 %d", len(plan))
	}

	// 验证 dryRun 不落库
	var afterCnt int64
	ctx.h.DB.Model(&T50StormSimulation{}).Count(&afterCnt)
	if afterCnt != beforeCnt {
		t.Fatalf("dryRun 模式不应写库，写入前 %d 写入后 %d", beforeCnt, afterCnt)
	}
}

func TestT50JntDamDispatchAndCmdHardGates(t *testing.T) {
	ctx := t50JntDamNewEnv(t)

	// 1. 正式保存推演方案
	code, res := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/storm-sims/simulate", map[string]any{
		"plantId":         1,
		"simCode":         "STM-TEST-001",
		"basinName":       "姑苏古城核心片区",
		"returnPeriodYr":  20,
		"rainfallMm":      132.0,
		"durationHours":   5.0,
		"catchmentKm2":    8.0,
		"runoffCoeff":     0.72,
		"riverLevelM":     3.30,
		"storageCapWanM3": 16.0,
		"pumpCapM3S":      32.0,
		"wwtpMaxShockM3H": 6500.0,
		"dryRun":          false,
	})
	if code != http.StatusOK {
		t.Fatalf("保存推演方案失败: %d %v", code, res)
	}
	simID := t50JntDamMustID(t, res["data"].(map[string]any))

	// 2. 一键批量下发协同指令
	code, res = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/storm-sims/"+simID+"/dispatch", nil)
	if code != http.StatusOK {
		t.Fatalf("一键下发协同指令失败: %d %v", code, res)
	}
	cmds := res["data"].(map[string]any)["commands"].([]any)
	if len(cmds) != 4 {
		t.Fatalf("一键下发应生成 4 条指令，实际 %d", len(cmds))
	}

	// 重复下发拦 400
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/storm-sims/"+simID+"/dispatch", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("重复下发应拦 400，实际 %d", code)
	}

	// 3. 验证单条指令严格门禁（禁跳步）与复盘误差精算
	firstCmd := cmds[0].(map[string]any)
	firstID := strconv.Itoa(int(firstCmd["id"].(float64)))

	// issued -> execute 跳步拦 400
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+firstID+"/advance", map[string]any{
		"action": "execute",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("issued->execute 跳步应拦 400，实际 %d", code)
	}
	// issued -> review 跳步拦 400
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+firstID+"/advance", map[string]any{
		"action": "review", "measuredVal": 0.55,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("issued->review 跳步应拦 400，实际 %d", code)
	}

	// 依次推进全部 4 条指令完成复盘，确认主表自动变为 reviewed
	for idx, raw := range cmds {
		cm := raw.(map[string]any)
		cid := strconv.Itoa(int(cm["id"].(float64)))
		pred := cm["predictedVal"].(float64)

		code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+cid+"/advance", map[string]any{
			"action": "ack", "executorName": "张明辉",
		})
		if code != http.StatusOK {
			t.Fatalf("第 %d 条 ack 失败: %d", idx, code)
		}
		// acked -> review 跳步拦 400
		if idx == 0 {
			code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+cid+"/advance", map[string]any{
				"action": "review", "measuredVal": pred,
			})
			if code != http.StatusBadRequest {
				t.Fatalf("acked->review 跳步应拦 400，实际 %d", code)
			}
		}
		code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+cid+"/advance", map[string]any{
			"action": "execute",
		})
		if code != http.StatusOK {
			t.Fatalf("第 %d 条 execute 失败: %d", idx, code)
		}
		// review 缺实测值拦 400
		if idx == 0 {
			code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+cid+"/advance", map[string]any{
				"action": "review",
			})
			if code != http.StatusBadRequest {
				t.Fatalf("复盘缺实测值应拦 400，实际 %d", code)
			}
		}
		measured := pred * 1.10 // 偏差 10%
		code, rRes := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dispatch-cmds/"+cid+"/advance", map[string]any{
			"action": "review", "measuredVal": measured, "reviewNote": "按实测复盘核对",
		})
		if code != http.StatusOK {
			t.Fatalf("第 %d 条 review 失败: %d %v", idx, code, rRes)
		}
		gotErr := rRes["data"].(map[string]any)["command"].(map[string]any)["errorPct"].(float64)
		expectedErr := t50JntDamCalcErrorPct(pred, t50JntDamRound2(measured))
		if math.Abs(gotErr-expectedErr) > 0.05 {
			t.Fatalf("复盘误差计算偏差，期望 %.2f，实际 %.2f", expectedErr, gotErr)
		}
	}

	var simCheck T50StormSimulation
	ctx.h.DB.First(&simCheck, simID)
	if simCheck.SimStatus != "reviewed" {
		t.Fatalf("全部指令复盘后主表应自动推进为 reviewed，实际 %s", simCheck.SimStatus)
	}
}

func TestT50JntDamPointGradingAndIncidentLifecycle(t *testing.T) {
	ctx := t50JntDamNewEnv(t)

	// 警戒上限 <= 正常上限 拦 400
	code, _ := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-points", map[string]any{
		"plantId": 1, "damName": "测试闸坝", "damGrade": "grade2_watch",
		"sensorType": "piezometer", "normalUpper": 50.0, "alertUpper": 45.0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("alertUpper <= normalUpper 应拦 400，实际 %d", code)
	}

	// 新建渗压监测测点
	code, res := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-points", map[string]any{
		"plantId": 1, "pointCode": "DAM-T-PZ-01", "damName": "太湖大堤吴中试验段",
		"damGrade": "grade3_limit", "sectionStake": "K0+500 坝基",
		"sensorType": "piezometer", "unit": "kPa", "normalUpper": 45.0, "alertUpper": 60.0,
	})
	if code != http.StatusOK {
		t.Fatalf("新建测点失败: %d %v", code, res)
	}
	ptID := t50JntDamMustID(t, res["data"].(map[string]any))

	// 录入正常读数
	code, r1 := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-points/"+ptID+"/reading", map[string]any{
		"sampleTime": "2026-12-10 08:00", "reservoirLevelM": 3.20, "floodLimitLevelM": 3.80, "measuredValue": 38.0,
	})
	if code != http.StatusOK {
		t.Fatalf("录入正常读数失败: %d", code)
	}
	if r1["data"].(map[string]any)["reading"].(map[string]any)["readingGrade"] != "normal" {
		t.Fatalf("38.0 应定级为 normal")
	}
	if r1["data"].(map[string]any)["triggerIncident"] != false {
		t.Fatalf("正常读数不应触发险情提示")
	}

	// 录入关注级读数
	code, r2 := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-points/"+ptID+"/reading", map[string]any{
		"sampleTime": "2026-12-15 08:00", "reservoirLevelM": 3.65, "floodLimitLevelM": 3.80, "measuredValue": 52.0,
	})
	if code != http.StatusOK {
		t.Fatalf("录入关注级读数失败: %d", code)
	}
	if r2["data"].(map[string]any)["reading"].(map[string]any)["readingGrade"] != "attention" {
		t.Fatalf("52.0 应定级为 attention")
	}

	// 录入险情超限读数（超警戒 + 超汛限）
	code, r3 := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-points/"+ptID+"/reading", map[string]any{
		"sampleTime": "2026-12-18 09:00", "reservoirLevelM": 3.95, "floodLimitLevelM": 3.80, "measuredValue": 64.5,
	})
	if code != http.StatusOK {
		t.Fatalf("录入险情读数失败: %d", code)
	}
	d3 := r3["data"].(map[string]any)
	if d3["reading"].(map[string]any)["readingGrade"] != "danger" {
		t.Fatalf("64.5 应定级为 danger")
	}
	if d3["triggerIncident"] != true {
		t.Fatalf("超警戒及超汛限应返回 triggerIncident=true")
	}
	if d3["point"].(map[string]any)["safetyStatus"] != "danger" {
		t.Fatalf("主表状态应同步更新为 danger")
	}

	// 验证详情返回相关性
	code, det := t50JntDamDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-joint-dam/dam-points/"+ptID+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("获取测点详情失败: %d", code)
	}
	corr := det["data"].(map[string]any)["correlation"].(float64)
	if corr < 0.90 {
		t.Fatalf("单调递增读数与水位相关性应接近 1，实际 %.4f", corr)
	}

	// 立案险情单并验证事务工单联动 + 同人销号拦 400
	ptIDNum, _ := strconv.Atoi(ptID)
	code, incRes := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents", map[string]any{
		"plantId": 1, "pointId": ptIDNum, "incidentType": "uplift_high",
		"severity": "critical", "commanderName": "周宏伟",
	})
	if code != http.StatusOK {
		t.Fatalf("立案险情单失败: %d %v", code, incRes)
	}
	incID := t50JntDamMustID(t, incRes["data"].(map[string]any))

	// reported -> rescue 跳步拦 400
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents/"+incID+"/advance", map[string]any{
		"action": "rescue", "rescueTeam": "抢险一队",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("reported->rescue 跳步应拦 400，实际 %d", code)
	}

	// limit 事务联动创建防汛抢险工单
	code, limRes := t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents/"+incID+"/advance", map[string]any{
		"action": "limit", "limitRunMeasure": "泄洪压降水位至 3.60m 以下", "commanderName": "周宏伟",
	})
	if code != http.StatusOK {
		t.Fatalf("limit 推进失败: %d %v", code, limRes)
	}
	woID := uint(limRes["data"].(map[string]any)["incident"].(map[string]any)["workOrderId"].(float64))
	if woID == 0 {
		t.Fatalf("limit 应在事务内联动创建 model.WorkOrder 工单")
	}
	var wo model.WorkOrder
	if err := ctx.h.DB.First(&wo, woID).Error; err != nil {
		t.Fatalf("未查询到联动的防汛抢险工单: %v", err)
	}

	// rescue 推进
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents/"+incID+"/advance", map[string]any{
		"action": "rescue", "rescueTeam": "苏州防汛专业突击队",
	})
	if code != http.StatusOK {
		t.Fatalf("rescue 推进失败: %d", code)
	}

	// 缺销号佐证拦 400
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents/"+incID+"/advance", map[string]any{
		"action": "close", "closeEvidence": "", "verifierName": "顾晓峰",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺佐证销号应拦 400，实际 %d", code)
	}

	// 同人复核销号拦 400
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents/"+incID+"/advance", map[string]any{
		"action": "close", "closeEvidence": "复测渗压降至 42 kPa 以下", "verifierName": "周宏伟",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人复核销号应拦 400，实际 %d", code)
	}

	// 异人复核销号成功，且联动工单状态更新为 done
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-incidents/"+incID+"/advance", map[string]any{
		"action": "close", "closeEvidence": "复测渗压降至 42 kPa 以下，连续稳定 24h", "verifierName": "顾晓峰",
	})
	if code != http.StatusOK {
		t.Fatalf("异人复核销号应通过，实际 %d", code)
	}
	ctx.h.DB.First(&wo, woID)
	if wo.Status != "done" {
		t.Fatalf("险情销号后联动工单应置为 done，实际 %s", wo.Status)
	}
}

func TestT50JntDamCrossPlantForbidden(t *testing.T) {
	ctx := t50JntDamNewEnv(t)

	// 查找属于 plantId=2（当前用户仅授权 plantId=1）的种子记录
	var otherSim T50StormSimulation
	ctx.h.DB.Where("plant_id = ?", 2).First(&otherSim)
	if otherSim.ID == 0 {
		t.Fatal("缺少 plantId=2 种子暴雨推演记录")
	}
	code, _ := t50JntDamDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-joint-dam/storm-sims/"+strconv.Itoa(int(otherSim.ID))+"/detail", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂读取推演详情应拦 403，实际 %d", code)
	}
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-joint-dam/storm-sims?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂筛选推演列表应拦 403，实际 %d", code)
	}

	var otherPt T50DamMonitorPoint
	ctx.h.DB.Where("plant_id = ?", 2).First(&otherPt)
	if otherPt.ID == 0 {
		t.Fatal("缺少 plantId=2 种子大坝测点")
	}
	code, _ = t50JntDamDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-joint-dam/dam-points/"+strconv.Itoa(int(otherPt.ID))+"/reading", map[string]any{
		"reservoirLevelM": 3.2, "measuredValue": 30.0,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂录入大坝读数应拦 403，实际 %d", code)
	}
}

func TestT50JntDamEmptyGuardAndSeedIdempotent(t *testing.T) {
	// 1. 全空库（连 plants 表都不存在）直接 return nil 且不建表
	emptyDB, err := gorm.Open(sqlite.Open("file:t50jntdam_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT50JointDamDemoData(emptyDB); err != nil {
		t.Fatalf("空库守卫应返回 nil，实际 %v", err)
	}
	if emptyDB.Migrator().HasTable(&T50StormSimulation{}) {
		t.Fatalf("空库守卫不应越权创建业务表")
	}

	// 2. plants 表存在但 0 行，仍直接 return nil
	_ = emptyDB.AutoMigrate(&model.Plant{})
	if err := PolishT50JointDamDemoData(emptyDB); err != nil {
		t.Fatalf("0 厂站守卫应返回 nil，实际 %v", err)
	}

	// 3. 完整环境丰满种子数量与幂等校验
	ctx := t50JntDamNewEnv(t)
	var simCnt, cmdCnt, ptCnt, rdCnt, incCnt int64
	ctx.h.DB.Model(&T50StormSimulation{}).Count(&simCnt)
	ctx.h.DB.Model(&T50JointDispatchCmd{}).Count(&cmdCnt)
	ctx.h.DB.Model(&T50DamMonitorPoint{}).Count(&ptCnt)
	ctx.h.DB.Model(&T50DamReading{}).Count(&rdCnt)
	ctx.h.DB.Model(&T50DamIncident{}).Count(&incCnt)

	if simCnt != 6 || cmdCnt != 14 || ptCnt != 12 || rdCnt != 24 || incCnt != 6 {
		t.Fatalf("种子数量不符: sims=%d(6) cmds=%d(14) pts=%d(12) rds=%d(24) incs=%d(6)",
			simCnt, cmdCnt, ptCnt, rdCnt, incCnt)
	}

	// 二次执行应严格幂等
	if err := PolishT50JointDamDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次执行幂等初始化失败: %v", err)
	}
	var simCnt2, cmdCnt2, ptCnt2, rdCnt2, incCnt2 int64
	ctx.h.DB.Model(&T50StormSimulation{}).Count(&simCnt2)
	ctx.h.DB.Model(&T50JointDispatchCmd{}).Count(&cmdCnt2)
	ctx.h.DB.Model(&T50DamMonitorPoint{}).Count(&ptCnt2)
	ctx.h.DB.Model(&T50DamReading{}).Count(&rdCnt2)
	ctx.h.DB.Model(&T50DamIncident{}).Count(&incCnt2)
	if simCnt2 != simCnt || cmdCnt2 != cmdCnt || ptCnt2 != ptCnt || rdCnt2 != rdCnt || incCnt2 != incCnt {
		t.Fatalf("重复执行种子初始化未保持幂等")
	}
}
