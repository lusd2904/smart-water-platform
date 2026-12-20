package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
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

type t50SupEngTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	role   string
	plants []uint
}

func t50SupEngSetupTest(t *testing.T, seed bool) *t50SupEngTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t50supeng_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "白洋湾水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "相城水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "白洋湾水厂", ShortName: "白洋湾", Capacity: 40},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "相城水厂", ShortName: "相城", Capacity: 25},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "水厂主管", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "gujianhua", Name: "顾建华", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "zhouzhiyuan", Name: "周志远", RoleID: 1, OrgID: 2})

	ctx := &t50SupEngTestCtx{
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
	ctx.h.registerT50SupplyEng(api)

	if !seed {
		db.Where("1 = 1").Delete(&T50BurstSimulation{})
		db.Where("1 = 1").Delete(&T50PipeValve{})
		db.Where("1 = 1").Delete(&T50SecCleanRecord{})
		db.Where("1 = 1").Delete(&T50SecPumpHandover{})
		db.Where("1 = 1").Delete(&T50InstallProject{})
	}
	return ctx
}

func t50SupEngDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func TestT50SupEng_EmptyDBGuardAndIdempotentSeeds(t *testing.T) {
	// 1. db == nil 守卫
	if err := PolishT50SupplyEngDemoData(nil); err != nil {
		t.Fatalf("nil db 应直接返回 nil, got: %v", err)
	}
	// 2. 无 plants 表守卫（绝不建表）
	dsn := "file:t50supeng_empty_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	emptyDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT50SupplyEngDemoData(emptyDB); err != nil {
		t.Fatalf("无 plants 表应直接返回 nil, got: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T50InstallProject{}) {
		t.Fatal("空库守卫未生效：不应提前创建 t50_install_projects 表")
	}
	// 3. 有 plants 表但 0 行守卫
	if err := emptyDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT50SupplyEngDemoData(emptyDB); err != nil {
		t.Fatalf("0 行 plants 表应直接返回 nil, got: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T50InstallProject{}) {
		t.Fatal("空库守卫未生效：0 行 plants 不应创建业务表")
	}

	// 4. 丰满种子数量与幂等性校验
	ctx := t50SupEngSetupTest(t, true)
	if err := PolishT50SupplyEngDemoData(ctx.h.DB); err != nil {
		t.Fatalf("重复幂等初始化失败: %v", err)
	}
	checks := []struct {
		model any
		want  int64
		name  string
	}{
		{&T50InstallProject{}, 10, "报装工程"},
		{&T50SecPumpHandover{}, 10, "二供泵房"},
		{&T50SecCleanRecord{}, 14, "洗消记录"},
		{&T50PipeValve{}, 16, "关键阀门"},
		{&T50BurstSimulation{}, 8, "爆管仿真"},
	}
	for _, ck := range checks {
		var cnt int64
		ctx.h.DB.Model(ck.model).Count(&cnt)
		if cnt != ck.want {
			t.Fatalf("%s 种子数期望 %d，实际 %d", ck.name, ck.want, cnt)
		}
	}
}

func TestT50SupEng_InstallLifecycleAndGates(t *testing.T) {
	ctx := t50SupEngSetupTest(t, false)

	// 红线外收费硬拦截 400
	code, out := t50SupEngDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-supply-eng/installs", map[string]any{
		"plantId":           1,
		"applicantOrg":      "苏州工业科技公司",
		"projectName":       "违规红线收费测试项目",
		"projectType":       "micro_3d",
		"designDn":          50,
		"dailyDemandM3":     30,
		"redlineOutsideFee": 1500,
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["msg"]), "129") {
		t.Fatalf("红线外收费应拦截 400 并提示国办函〔2020〕129号，实际 %d: %v", code, out)
	}

	// 正常受理创建
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-supply-eng/installs", map[string]any{
		"plantId":           1,
		"applicantOrg":      "苏州姑苏文创企业",
		"projectName":       "平江路DN80报装工程",
		"projectType":       "std_5d",
		"designDn":          80,
		"dailyDemandM3":     90,
		"redlineOutsideFee": 0,
		"insideBudgetWan":   5.2,
	})
	if code != http.StatusOK {
		t.Fatalf("新建报装工程失败 %d: %v", code, out)
	}
	data := out["data"].(map[string]any)
	id := int(data["id"].(float64))
	if int(data["slaWorkdays"].(float64)) != 5 {
		t.Fatalf("std_5d SLA 应核定为 5 工作日，实际 %v", data["slaWorkdays"])
	}

	// 禁跳步：accepted 直接 connect 拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action": "connect",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跳步通水应拦截 400，实际 %d", code)
	}

	// 推进踏勘
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":       "survey",
		"surveyCoord":  "干将东路K1+200",
		"surveyorName": "顾建华",
	})
	if code != http.StatusOK {
		t.Fatalf("联合踏勘失败 %d: %v", code, out)
	}

	// 审勘分离：审核人与踏勘人同人拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":       "quote",
		"approverName": "顾建华",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("审勘同人应拦截 400，实际 %d", code)
	}

	// 推进报价预算（异人）
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":          "quote",
		"approverName":    "周志远",
		"insideBudgetWan": 5.6,
	})
	if code != http.StatusOK {
		t.Fatalf("方案预算核定失败 %d: %v", code, out)
	}

	// 推进开工
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":   "start",
		"paidFlag": true,
	})
	if code != http.StatusOK {
		t.Fatalf("开工接入失败 %d: %v", code, out)
	}

	// 试压不足拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":          "test-accept",
		"pressureTestMpa": 0.75,
		"disinfectClMgL":  25,
		"disinfectHours":  24,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("水压试验<0.9MPa 应拦截 400，实际 %d", code)
	}
	// 消毒游离氯不足拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":          "test-accept",
		"pressureTestMpa": 0.95,
		"disinfectClMgL":  12,
		"disinfectHours":  24,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("消毒氯<20mg/L 应拦截 400，实际 %d", code)
	}
	// 浸泡时长不足拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":          "test-accept",
		"pressureTestMpa": 0.95,
		"disinfectClMgL":  22,
		"disinfectHours":  12,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("浸泡时长<24h 应拦截 400，实际 %d", code)
	}

	// 试压消毒达标验收
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action":          "test-accept",
		"pressureTestMpa": 0.96,
		"disinfectClMgL":  24.0,
		"disinfectHours":  25,
	})
	if code != http.StatusOK {
		t.Fatalf("试压消毒合格验收失败 %d: %v", code, out)
	}

	// 装表通水自动生成 CIS 户号与表号
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", id), map[string]any{
		"action": "connect",
	})
	if code != http.StatusOK {
		t.Fatalf("装表通水失败 %d: %v", code, out)
	}
	cd := out["data"].(map[string]any)
	if !strings.HasPrefix(fmt.Sprint(cd["linkedAccountNo"]), "CIS-3205-") {
		t.Fatalf("通水未自动生成唯一 CIS 户号: %v", cd["linkedAccountNo"])
	}
	if !strings.HasPrefix(fmt.Sprint(cd["linkedMeterCode"]), "WM-DN80-") {
		t.Fatalf("通水未自动生成水表编码: %v", cd["linkedMeterCode"])
	}
}

func TestT50SupEng_SecCleanAndCycleRefresh(t *testing.T) {
	ctx := t50SupEngSetupTest(t, false)
	code, out := t50SupEngDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-supply-eng/sec-rooms", map[string]any{
		"plantId":           1,
		"communityName":     "平江锦苑",
		"districtName":      "姑苏区",
		"handoverType":      "old_retrofit",
		"designHouseholds":  820,
		"targetPressureMpa": 0.56,
		"nightPressureMpa":  0.48,
		"lastCleanDate":     "2026-06-01",
	})
	if code != http.StatusOK {
		t.Fatalf("登记二供泵房失败 %d: %v", code, out)
	}
	rm := out["data"].(map[string]any)
	roomID := int(rm["id"].(float64))

	// 浸泡不足拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/sec-rooms/%d/clean", roomID), map[string]any{
		"cleanDate":         "2026-12-20",
		"drainConfirmed":    true,
		"scrubConfirmed":    true,
		"soakClMgL":         58,
		"soakMinutes":       15,
		"rinseTurbidityNtu": 0.2,
		"rinseClMgL":        0.5,
		"coliformPass":      true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("浸泡时间<30min 应拦截 400，实际 %d", code)
	}

	// 浓度不足且显式留痕失败记录，不应刷新主表
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/sec-rooms/%d/clean", roomID), map[string]any{
		"cleanDate":         "2026-12-20",
		"drainConfirmed":    true,
		"scrubConfirmed":    true,
		"soakClMgL":         35,
		"soakMinutes":       35,
		"rinseTurbidityNtu": 0.2,
		"rinseClMgL":        0.5,
		"coliformPass":      false,
		"recordIfFailed":    true,
	})
	if code != http.StatusOK {
		t.Fatalf("显式留痕失败记录应返回 200，实际 %d: %v", code, out)
	}
	var chkRoom T50SecPumpHandover
	ctx.h.DB.First(&chkRoom, roomID)
	if chkRoom.LastCleanDate != "2026-06-01" {
		t.Fatalf("复检不合格严禁刷新主表洗消日期，实际 %s", chkRoom.LastCleanDate)
	}

	// 合格洗消事务刷新主表 +180 天周期
	cleanDate := "2026-12-20"
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/sec-rooms/%d/clean", roomID), map[string]any{
		"cleanDate":         cleanDate,
		"drainConfirmed":    true,
		"scrubConfirmed":    true,
		"soakClMgL":         62,
		"soakMinutes":       40,
		"rinseTurbidityNtu": 0.16,
		"rinseClMgL":        0.52,
		"coliformPass":      true,
		"labReportNo":       "CMA-3205-269999",
	})
	if code != http.StatusOK {
		t.Fatalf("合格洗消提交失败 %d: %v", code, out)
	}
	ctx.h.DB.First(&chkRoom, roomID)
	ct, _ := time.ParseInLocation("2006-01-02", cleanDate, bizLoc)
	wantDue := ct.AddDate(0, 0, 180).Format("2006-01-02")
	if chkRoom.LastCleanDate != cleanDate || chkRoom.NextCleanDueDate != wantDue {
		t.Fatalf("主表周期未刷新：期望 last=%s due=%s，实际 last=%s due=%s", cleanDate, wantDue, chkRoom.LastCleanDate, chkRoom.NextCleanDueDate)
	}
}

func TestT50SupEng_ValveExerciseAndBurstExpandedSim(t *testing.T) {
	ctx := t50SupEngSetupTest(t, false)
	// 创建同分区 3 只阀门，其中 1 只锈死卡涩
	v1 := T50PipeValve{ValveCode: "TV-1", PlantID: 1, RoadSection: "干将路西段", ZoneCode: "DMA-T1", PipeDn: 600, ValveType: "butterfly", TurnDir: "clockwise", FullTurns: 60, CurrentTurns: 60, OpenPct: 100, WellCondition: "good", CriticalFlag: true}
	v2 := T50PipeValve{ValveCode: "TV-2", PlantID: 1, RoadSection: "干将路中段", ZoneCode: "DMA-T1", PipeDn: 600, ValveType: "gate", TurnDir: "clockwise", FullTurns: 60, CurrentTurns: 60, OpenPct: 100, WellCondition: "good", CriticalFlag: true}
	v3 := T50PipeValve{ValveCode: "TV-3", PlantID: 1, RoadSection: "外围备份闸", ZoneCode: "DMA-T1", PipeDn: 400, ValveType: "gate", TurnDir: "clockwise", FullTurns: 40, CurrentTurns: 40, OpenPct: 100, WellCondition: "good", CriticalFlag: false}
	ctx.h.DB.Create(&v1)
	ctx.h.DB.Create(&v2)
	ctx.h.DB.Create(&v3)

	// 阀门启闭保养圈数越界拦 400
	code, _ := t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/valves/%d/exercise", v2.ID), map[string]any{
		"currentTurns":  999,
		"wellCondition": "good",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("圈数越界应拦截 400，实际 %d", code)
	}

	// 将 v2 标记为锈死卡涩
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/valves/%d/exercise", v2.ID), map[string]any{
		"currentTurns":  60,
		"wellCondition": "stuck",
	})
	if code != http.StatusOK {
		t.Fatalf("更新阀门卡涩状态失败 %d", code)
	}

	// 运行爆管仿真：必须命中卡涩阀 TV-2 并触发二次扩大关阀
	code, out := t50SupEngDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-supply-eng/burst-sims/simulate", map[string]any{
		"plantId":         1,
		"zoneCode":        "DMA-T1",
		"burstLocation":   "干将路地铁站口",
		"burstPipeDn":     600,
		"workPressureMpa": 0.36,
		"burstHours":      6,
	})
	if code != http.StatusOK {
		t.Fatalf("爆管仿真推演失败 %d: %v", code, out)
	}
	dd := out["data"].(map[string]any)
	sim := dd["simulation"].(map[string]any)
	simID := int(sim["id"].(float64))
	stuck := dd["stuckValves"].([]any)
	expanded := dd["expandedValves"].([]any)
	if len(stuck) == 0 || len(expanded) == 0 {
		t.Fatalf("命中卡涩阀必须触发二次扩大关阀方案，stuck=%v expanded=%v", stuck, expanded)
	}
	if sim["estLeakRateM3H"].(float64) <= 0 || sim["tankerCountNeeded"].(float64) <= 0 {
		t.Fatalf("孔口漏损流量与送水车台次应为正数: %v", sim)
	}

	// 派发抢修工单（验证联动 model.WorkOrder）
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/burst-sims/%d/dispatch", simID), map[string]any{
		"assignee": "抢修先锋队",
	})
	if code != http.StatusOK {
		t.Fatalf("派发抢修工单失败 %d: %v", code, out)
	}
	var woCnt int64
	ctx.h.DB.Model(&model.WorkOrder{}).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("期望联动创建 1 张抢修工单，实际 %d", woCnt)
	}

	// 复水未排气冲洗拦 400
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/burst-sims/%d/restore", simID), map[string]any{
		"flushVerified": false,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未排气冲洗复水应拦截 400，实际 %d", code)
	}

	// 排气冲洗合格闭环
	code, out = t50SupEngDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-supply-eng/burst-sims/%d/restore", simID), map[string]any{
		"flushVerified": true,
	})
	if code != http.StatusOK {
		t.Fatalf("合格复水闭环失败 %d: %v", code, out)
	}
	if out["data"].(map[string]any)["status"] != "restored" {
		t.Fatalf("复水后状态应为 restored，实际 %v", out["data"].(map[string]any)["status"])
	}
}

func TestT50SupEng_CrossPlantForbidden403(t *testing.T) {
	ctx := t50SupEngSetupTest(t, true)
	// 当前用户仅授权 plantId=1，访问 plantId=2 应全部 403
	code, _ := t50SupEngDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-supply-eng/overview?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂总览应返回 403，实际 %d", code)
	}
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-supply-eng/installs", map[string]any{
		"plantId":       2,
		"applicantOrg":  "跨厂测试企业",
		"projectName":   "越权报装工程",
		"projectType":   "micro_3d",
		"designDn":      40,
		"dailyDemandM3": 20,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新建报装应返回 403，实际 %d", code)
	}
	code, _ = t50SupEngDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-supply-eng/burst-sims/simulate", map[string]any{
		"plantId":         2,
		"zoneCode":        "DMA-XC-01",
		"burstLocation":   "越权路段",
		"burstPipeDn":     400,
		"workPressureMpa": 0.3,
		"burstHours":      4,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂爆管仿真应返回 403，实际 %d", code)
	}
}
