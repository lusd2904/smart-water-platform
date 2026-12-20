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

type t50GovEsgTestCtx struct {
	h      *H
	db     *gorm.DB
	r      *gin.Engine
	userID uint
	role   string
	plants []uint
	orgs   []model.Org
}

func t50GovEsgSetupTest(t *testing.T, withExtTables bool, seedDemo bool) *t50GovEsgTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t50govesg_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	if withExtTables {
		models = append(models, &T29b4MonthlyReport{}, &T45EnvPermit{}, &T45EnvOnlineMark{}, &T45EnvInspection{})
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南水质净化厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北水质净化厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南水质净化厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北水质净化厂", ShortName: "城北厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhoumingyuan", Name: "周明远", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "linzhiyuan", Name: "林致远", RoleID: 1, OrgID: 1})

	ctx := &t50GovEsgTestCtx{
		h:      &H{DB: db},
		db:     db,
		r:      gin.New(),
		userID: 10,
		role:   "plant_mgr",
		plants: []uint{1},
		orgs:   orgs,
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     ctx.role,
			Org:      ctx.orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	if err := db.AutoMigrate(
		&T50GovReportPackage{},
		&T50CarbonAsset{},
		&T50EsgSnapshot{},
		&T50HseRiskPoint{},
		&T50SafetyStdEval{},
	); err != nil {
		t.Fatal(err)
	}
	ctx.h.registerT50GovHseEsg(api)
	if !seedDemo {
		db.Where("1 = 1").Delete(&T50GovReportPackage{})
		db.Where("1 = 1").Delete(&T50CarbonAsset{})
		db.Where("1 = 1").Delete(&T50EsgSnapshot{})
		db.Where("1 = 1").Delete(&T50HseRiskPoint{})
		db.Where("1 = 1").Delete(&T50SafetyStdEval{})
	}
	return ctx
}

func t50GovEsgDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t50GovEsgDataMap(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	m, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 data 对象: %v", out)
	}
	return m
}

func TestT50GovEsgEmptyDBGuardAndSeedIdempotent(t *testing.T) {
	// 1. 纯空库（无 plants 表）严格守卫：不建表不写数
	dbEmpty, err := gorm.Open(sqlite.Open("file:t50_empty_guard?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT50GovHseEsgDemoData(dbEmpty); err != nil {
		t.Fatalf("无 plants 表时应直接返回 nil，实际: %v", err)
	}
	if dbEmpty.Migrator().HasTable(&T50GovReportPackage{}) {
		t.Fatalf("空库守卫失败：不应创建 t50_gov_report_packages")
	}

	// 2. 有 plants 表但 0 行：同样不建表不写数
	if err := dbEmpty.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT50GovHseEsgDemoData(dbEmpty); err != nil {
		t.Fatalf("plants 0 行时应直接返回 nil，实际: %v", err)
	}
	if dbEmpty.Migrator().HasTable(&T50CarbonAsset{}) {
		t.Fatalf("空库守卫失败：plants 0 行不应创建业务表")
	}

	// 3. 有厂站后首次播种 + 二次调用幂等验证
	ctx := t50GovEsgSetupTest(t, false, true)
	if err := PolishT50GovHseEsgDemoData(ctx.db); err != nil {
		t.Fatalf("二次播种应幂等返回 nil，实际: %v", err)
	}
	var pkgCnt, assetCnt, esgCnt, riskCnt, stdCnt int64
	ctx.db.Model(&T50GovReportPackage{}).Count(&pkgCnt)
	ctx.db.Model(&T50CarbonAsset{}).Count(&assetCnt)
	ctx.db.Model(&T50EsgSnapshot{}).Count(&esgCnt)
	ctx.db.Model(&T50HseRiskPoint{}).Count(&riskCnt)
	ctx.db.Model(&T50SafetyStdEval{}).Count(&stdCnt)
	if pkgCnt != 8 || assetCnt != 10 || esgCnt != 4 || riskCnt != 12 || stdCnt != 6 {
		t.Fatalf("种子数量不符: pkg=%d asset=%d esg=%d risk=%d std=%d", pkgCnt, assetCnt, esgCnt, riskCnt, stdCnt)
	}
	for _, cl := range []string{"red", "orange", "yellow", "blue"} {
		var cnt int64
		ctx.db.Model(&T50HseRiskPoint{}).Where("risk_color = ?", cl).Count(&cnt)
		if cnt != 3 {
			t.Fatalf("四色风险点 %s 数量应为 3，实际 %d", cl, cnt)
		}
	}

	// 总览接口校验
	code, res := t50GovEsgDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t50-gov-hse-esg/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("overview 应返回 200，实际 %d: %v", code, res)
	}
}

func TestT50GovEsgPackages12ChecksAndHardGates(t *testing.T) {
	ctx := t50GovEsgSetupTest(t, true, false)

	// 写入外部跨表数据用于联动校验（t29b4_monthly_reports.inflow_total 单位为 m³，500 万m³ = 5,000,000 m³）
	inflow := 5000000.0
	power := 1600000.0
	sludge := 4800.0
	pass := 99.2
	ctx.db.Create(&T29b4MonthlyReport{
		PlantID: 1, Month: "2026-11",
		InflowTotal: &inflow, PowerTotal: &power, SludgeTotal: &sludge,
		DailyCount: 30, ApprovedDaily: 30, WaterPassRate: &pass, Status: "approved",
	})
	ctx.db.Create(&T45EnvPermit{
		PermitNo: "91320500VALID01", PlantID: 1, ValidFrom: "2024-01-01", ValidTo: "2030-12-31", Status: "active",
	})

	// 跨厂创建拦 403
	code, _ := t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/gov-packages", map[string]any{
		"plantId": 2, "authority": "mohurd", "periodLabel": "2026-11", "waterVolWanM3": 400,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂创建上报包应返回 403，实际 %d", code)
	}

	// 1. 构造含多重红牌的上报包：绝干泥产率 = 1600/900 = 1.7778 (>1.35) + 在线有效率 84% (<90%) + 异常标记 2 条
	code, res := t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/gov-packages", map[string]any{
		"pkgCode": "GOV-BAD-001", "plantId": 1, "authority": "mee", "periodLabel": "2026-11",
		"waterVolWanM3": 500, "codReducedT": 900, "drySludgeT": 1600, "powerKwhM3": 0.32,
		"onlineValidRatePct": 84.0, "labPassRatePct": 98.5, "pendingMarkCount": 2,
	})
	if code != http.StatusOK {
		t.Fatalf("创建异常上报包失败: %d %v", code, res)
	}
	badPkg := t50GovEsgDataMap(t, res)["pkg"].(map[string]any)
	badID := uint(badPkg["id"].(float64))
	if int(badPkg["blockerCount"].(float64)) < 3 {
		t.Fatalf("异常包应至少检出 3 项阻塞红牌，实际 %v", badPkg["blockerCount"])
	}
	checks := t50GovEsgDataMap(t, res)["checks"].([]any)
	if len(checks) != 12 {
		t.Fatalf("勾稽引擎应输出 12 项校验明细，实际 %d", len(checks))
	}

	// 提交阻塞包硬拦截 400
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/gov-packages/%d/submit", badID), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("阻塞红牌包提交应返回 400，实际 %d: %v", code, res)
	}

	// 2. 构造全部通过的健康上报包
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/gov-packages", map[string]any{
		"pkgCode": "GOV-OK-001", "plantId": 1, "authority": "mohurd", "periodLabel": "2026-11",
		"waterVolWanM3": 500, "codReducedT": 1200, "drySludgeT": 960, "powerKwhM3": 0.32,
		"onlineValidRatePct": 98.6, "labPassRatePct": 99.4, "pendingMarkCount": 0,
	})
	if code != http.StatusOK {
		t.Fatalf("创建健康上报包失败: %d %v", code, res)
	}
	okPkg := t50GovEsgDataMap(t, res)["pkg"].(map[string]any)
	okID := uint(okPkg["id"].(float64))
	if int(okPkg["blockerCount"].(float64)) != 0 || int(okPkg["passedChecks"].(float64)) != 12 {
		t.Fatalf("健康包应 12/12 全部通过，实际 passed=%v blocker=%v", okPkg["passedChecks"], okPkg["blockerCount"])
	}

	// 重跑勾稽
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/gov-packages/%d/run-checks", okID), nil)
	if code != http.StatusOK {
		t.Fatalf("重跑勾稽应返回 200，实际 %d", code)
	}

	// 提交锁账（用户 10 周明远）
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/gov-packages/%d/submit", okID), nil)
	if code != http.StatusOK {
		t.Fatalf("健康包提交应返回 200，实际 %d", code)
	}

	// 同人受理拦截 400
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/gov-packages/%d/accept", okID), map[string]any{
		"action": "accept", "receiptNo": "MOHURD-2026-99999",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人审核归档应返回 400，实际 %d", code)
	}

	// 切换异人（用户 11 林致远），空回执号拦 400
	ctx.userID = 11
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/gov-packages/%d/accept", okID), map[string]any{
		"action": "accept", "receiptNo": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺少回执编号归档应返回 400，实际 %d", code)
	}

	// 异人 + 回执号成功归档
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/gov-packages/%d/accept", okID), map[string]any{
		"action": "accept", "receiptNo": "MOHURD-2026-11-90001", "note": "核验一致归档",
	})
	if code != http.StatusOK {
		t.Fatalf("异人回执归档应返回 200，实际 %d: %v", code, res)
	}
	if t50GovEsgDataMap(t, res)["pkg"].(map[string]any)["pkgStatus"] != "accepted" {
		t.Fatalf("归档后状态应为 accepted")
	}
}

func TestT50GovEsgCarbonAndEsgEngine(t *testing.T) {
	ctx := t50GovEsgSetupTest(t, false, false)

	// 碳资产市值/盈亏精算：5000 t * 60 = 30万，市值 5000 * 80 = 40万，浮盈 10万
	code, res := t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/carbon-assets", map[string]any{
		"assetCode": "CCER-TEST-001", "plantId": 1, "assetType": "ccer_credit",
		"projectSource": "沼气发电减排", "vintageYear": 2026,
		"volumeTco2e": 5000, "unitCostYuan": 60, "marketPriceYuan": 80,
	})
	if code != http.StatusOK {
		t.Fatalf("新增碳资产失败: %d %v", code, res)
	}
	asset := t50GovEsgDataMap(t, res)["asset"].(map[string]any)
	aid := uint(asset["id"].(float64))
	if math.Abs(asset["bookValWan"].(float64)-30.0) > 1e-4 ||
		math.Abs(asset["marketValWan"].(float64)-40.0) > 1e-4 ||
		math.Abs(asset["unrealizedPnlWan"].(float64)-10.0) > 1e-4 {
		t.Fatalf("碳资产精算错误: %+v", asset)
	}

	// 出售变现
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/carbon-assets/%d/dispose", aid), map[string]any{
		"action": "trade", "tradedPriceYuan": 82,
	})
	if code != http.StatusOK {
		t.Fatalf("碳资产出售应返回 200，实际 %d: %v", code, res)
	}
	if math.Abs(t50GovEsgDataMap(t, res)["asset"].(map[string]any)["realizedRevWan"].(float64)-41.0) > 1e-4 {
		t.Fatalf("变现金额精算错误")
	}

	// 重复处置拦 400
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/carbon-assets/%d/dispose", aid), map[string]any{
		"action": "retire",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已交易碳资产重复注销应返回 400，实际 %d", code)
	}

	// ESG 加权评分与评级：0.45*92 + 0.30*90 + 0.25*88 = 41.4 + 27 + 22 = 90.4 -> AAA
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/esg-snapshots/generate", map[string]any{
		"plantId": 1, "reportYear": 2026, "envScore": 92, "socScore": 90, "govScore": 88,
	})
	if code != http.StatusOK {
		t.Fatalf("生成 ESG 快照失败: %d %v", code, res)
	}
	snap := t50GovEsgDataMap(t, res)["snapshot"].(map[string]any)
	sid := uint(snap["id"].(float64))
	if math.Abs(snap["totalEsgScore"].(float64)-90.4) > 1e-2 || snap["esgRating"] != "AAA" {
		t.Fatalf("ESG 评分评级异常: score=%v rating=%v", snap["totalEsgScore"], snap["esgRating"])
	}
	if len(t50GovEsgDataMap(t, res)["metrics"].([]any)) != 18 {
		t.Fatalf("ESG 披露指标应为 18 项")
	}
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/esg-snapshots/%d/publish", sid), nil)
	if code != http.StatusOK {
		t.Fatalf("发布 ESG 快照应返回 200，实际 %d", code)
	}
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/esg-snapshots/%d/publish", sid), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("重复发布 ESG 快照应返回 400，实际 %d", code)
	}
}

func TestT50GovEsgLecBoundariesAndStdEvalVeto(t *testing.T) {
	// LEC 边界精确验证
	cases := []struct {
		l, e, c float64
		wantD   float64
		wantClr string
	}{
		{3, 3, 40, 360, "red"},    // > 320
		{2, 4, 40, 320, "orange"}, // == 320 -> orange
		{2, 2, 40, 160, "yellow"}, // == 160 -> yellow
		{1, 10, 7, 70, "blue"},    // == 70  -> blue
	}
	for _, tc := range cases {
		d, cl, _ := t50GovEsgCalcLec(tc.l, tc.e, tc.c)
		if d != tc.wantD || cl != tc.wantClr {
			t.Fatalf("LEC(%.1f,%.1f,%.1f) 期望 %.1f/%s 实际 %.1f/%s", tc.l, tc.e, tc.c, tc.wantD, tc.wantClr, d, cl)
		}
	}

	ctx := t50GovEsgSetupTest(t, false, false)

	// 非法 LEC 因子 <= 0 拦 400
	code, _ := t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/risk-points", map[string]any{
		"plantId": 1, "areaOrUnit": "泵房", "hazardSource": "触电", "scoreL": 0, "scoreE": 6, "scoreC": 15,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("L<=0 应返回 400，实际 %d", code)
	}

	// 重大风险（red）缺四维管控措施拦 400
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/risk-points", map[string]any{
		"plantId": 1, "areaOrUnit": "储气柜", "hazardSource": "爆炸", "scoreL": 3, "scoreE": 6, "scoreC": 40,
		"measureEng": "防爆", "measureMgmt": "动火票", "measurePpe": "防静电服", // 故意缺 measureEmerg
	})
	if code != http.StatusBadRequest {
		t.Fatalf("重大风险缺应急措施应返回 400，实际 %d", code)
	}

	// 填全四维措施成功创建重大风险并一键派生工单
	code, res := t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/risk-points", map[string]any{
		"plantId": 1, "areaOrUnit": "沼气储气柜", "hazardSource": "火灾爆炸", "scoreL": 3, "scoreE": 6, "scoreC": 40,
		"measureEng": "水封阻火", "measureMgmt": "一级动火审批", "measurePpe": "防静电服", "measureEmerg": "氮气吹扫",
	})
	if code != http.StatusOK {
		t.Fatalf("填全措施创建重大风险失败: %d %v", code, res)
	}
	rid := uint(t50GovEsgDataMap(t, res)["id"].(float64))
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/risk-points/%d/create-wo", rid), map[string]any{
		"dueDays": 1,
	})
	if code != http.StatusOK {
		t.Fatalf("派生隐患工单失败: %d %v", code, res)
	}
	if t50GovEsgDataMap(t, res)["woCode"] == "" {
		t.Fatalf("派生工单缺少 woCode")
	}

	// 标准化自评：一票否决（虽 95 分仍强判 unqualified 并拦截 certify）
	elsHigh := []t50GovEsgStdElement{
		{Code: "goal_duty", Name: "目标职责", MaxScore: 10, Score: 9.5},
		{Code: "policy_mgmt", Name: "制度化管理", MaxScore: 12, Score: 11.4},
		{Code: "edu_train", Name: "教育培训", MaxScore: 12, Score: 11.4},
		{Code: "site_mgmt", Name: "现场管理", MaxScore: 20, Score: 19.0},
		{Code: "risk_ctrl", Name: "风险管控", MaxScore: 20, Score: 19.0},
		{Code: "emergency", Name: "应急管理", MaxScore: 10, Score: 9.5},
		{Code: "accident", Name: "事故管理", MaxScore: 8, Score: 7.6},
		{Code: "improve", Name: "持续改进", MaxScore: 8, Score: 7.6},
	}
	rawEls, _ := json.Marshal(elsHigh)
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/std-evals", map[string]any{
		"plantId": 1, "evalYear": 2026, "elementsJson": string(rawEls), "vetoTriggered": true,
	})
	if code != http.StatusOK {
		t.Fatalf("创建否决自评失败: %d %v", code, res)
	}
	vetoEv := t50GovEsgDataMap(t, res)["eval"].(map[string]any)
	vetoID := uint(vetoEv["id"].(float64))
	if vetoEv["targetGrade"] != "unqualified" {
		t.Fatalf("触发一票否决时应强制判 unqualified，实际 %v", vetoEv["targetGrade"])
	}
	ctx.userID = 11
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/std-evals/%d/certify", vetoID), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("一票否决认证应返回 400，实际 %d", code)
	}

	// 正常一级达标自评 + 异人认证
	ctx.userID = 10
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t50-gov-hse-esg/std-evals", map[string]any{
		"plantId": 1, "evalYear": 2026, "elementsJson": string(rawEls), "vetoTriggered": false,
	})
	if code != http.StatusOK {
		t.Fatalf("创建正常一级自评失败: %d %v", code, res)
	}
	okEv := t50GovEsgDataMap(t, res)["eval"].(map[string]any)
	okStdID := uint(okEv["id"].(float64))
	if okEv["targetGrade"] != "level1" {
		t.Fatalf("95 分无否决应判 level1，实际 %v", okEv["targetGrade"])
	}
	// 同人认证拦 400
	code, _ = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/std-evals/%d/certify", okStdID), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("同人认证应返回 400，实际 %d", code)
	}
	// 异人认证成功
	ctx.userID = 11
	code, res = t50GovEsgDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t50-gov-hse-esg/std-evals/%d/certify", okStdID), nil)
	if code != http.StatusOK {
		t.Fatalf("异人认证应返回 200，实际 %d: %v", code, res)
	}
}
