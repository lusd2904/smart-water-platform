package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29d3TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t29d3.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&model.Org{},
		&model.Plant{},
		&model.PumpStation{},
		&model.Outfall{},
		&model.MetricPoint{},
		&model.User{},
		&model.Role{},
		&BizRolePerm{},
		&DrDispatchOrder{},
		&t29d3Plan{},
		&t29d3PlanApproval{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func t29d3SeedFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&[]model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 1, Name: "平江污水处理厂", ShortName: "平江厂", Capacity: 10},
		{Base: model.Base{ID: 2}, OrgID: 2, Name: "城南污水处理厂", ShortName: "城南厂", Capacity: 8},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.PumpStation{
		{Base: model.Base{ID: 11}, PlantID: 1, Code: "PS-01", Name: "平江一号提升泵站", Kind: "sewage", Capacity: 2400, PumpCount: 4, Status: "running", Level: 2.8},
		{Base: model.Base{ID: 12}, PlantID: 1, Code: "ST-01", Name: "平江调蓄池", Kind: "storage", Capacity: 15000, Status: "standby", Level: 1.1},
		{Base: model.Base{ID: 21}, PlantID: 2, Code: "PS-02", Name: "城南提升泵站", Kind: "sewage", Capacity: 1800, PumpCount: 3, Status: "running", Level: 2.5},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Outfall{Base: model.Base{ID: 31}, PlantID: 1, Code: "CSO-01", Kind: "cso", River: "平江", Status: "normal"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.User{
		{Base: model.Base{ID: 1}, Username: "admin", Name: "管理员", RoleID: 1, OrgID: 1},
		{Base: model.Base{ID: 2}, Username: "op1", Name: "运行班组", RoleID: 2, OrgID: 1},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.Role{
		{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员", Perms: "*"},
		{Base: model.Base{ID: 2}, Code: "operator", Name: "运行班组", Perms: ""},
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func t29d3NewRouter(h *H, role string, userID uint, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: "/1/",
			Org:      model.Org{Base: model.Base{ID: 1}, Path: "/1/", Type: "group"},
			PlantIDs: plants,
		})
		c.Next()
	})
	h.t29d3RegisterRoutes(api)
	return r
}

func t29d3DoReq(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t29d3DecodeData(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var env struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal failed: %v, body=%s", err, w.Body.String())
	}
	return env.Data
}

func TestT29d3SeedIdempotencyAndFivePlanTypes(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	t29d3SeedPlansIfEmpty(db)
	t29d3SeedPlansIfEmpty(db) // 重复调用应幂等

	var plans []t29d3Plan
	if err := db.Where("plant_id = ?", 1).Find(&plans).Error; err != nil {
		t.Fatal(err)
	}
	if len(plans) != 5 {
		t.Fatalf("平江厂应预置 5 类方案，实际=%d", len(plans))
	}
	seen := map[string]bool{}
	for _, p := range plans {
		seen[p.PlanType] = true
		if p.Source != t29d3SrcSeed || !p.IsDemo {
			t.Fatalf("种子方案应标记 source=seed, isDemo=true, got source=%s isDemo=%v", p.Source, p.IsDemo)
		}
	}
	for _, pt := range []string{t29d3PlanPreLower, t29d3PlanPeakShaving, t29d3PlanStorageEnable, t29d3PlanPlantBypass, t29d3PlanInterceptRatio} {
		if !seen[pt] {
			t.Fatalf("缺少方案类型: %s", pt)
		}
	}
}

func TestT29d3AllFivePlanTypesCreateAndValidation(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1, 2})

	validCases := []t29d3PlanWriteReq{
		{
			PlantID: 1, Name: "自定义雨前预降", PlanType: t29d3PlanPreLower, TargetType: "pump", TargetID: 11, TargetName: "平江一号提升泵站",
			Triggers:     []t29d3TriggerCond{{Metric: "rain6hMm", Label: "未来6h雨量", Op: "gte", Threshold: t29d3F64Ptr(12), Unit: "mm", Required: true}},
			TargetValues: t29d3TargetValues{TargetLevelM: t29d3F64Ptr(1.3), PreDrawMin: t29d3IntPtr(90)},
			Constraints:  t29d3PlanConstraints{MaxPlantLoadPct: t29d3F64Ptr(88), CheckRiverBacking: true, ForbidKeyOverflow: true},
		},
		{
			PlantID: 1, Name: "自定义错峰开泵", PlanType: t29d3PlanPeakShaving, TargetType: "pump", TargetID: 11, TargetName: "平江一号提升泵站",
			Triggers:     []t29d3TriggerCond{{Metric: "tariffPeriod", Label: "电价时段", Op: "eq", TextValue: "peak", Required: true}},
			TargetValues: t29d3TargetValues{ValleyWindow: "00:00-08:00", PeakReducePct: t29d3F64Ptr(30)},
			Constraints:  t29d3PlanConstraints{ForbidKeyOverflow: true},
		},
		{
			PlantID: 1, Name: "自定义调蓄启用", PlanType: t29d3PlanStorageEnable, TargetType: "storage", TargetID: 12, TargetName: "平江调蓄池",
			Triggers:     []t29d3TriggerCond{{Metric: "pipeFullnessPct", Label: "充满度", Op: "gte", Threshold: t29d3F64Ptr(80), Unit: "%", Required: true}},
			TargetValues: t29d3TargetValues{EnableLevelM: t29d3F64Ptr(2.9), KeepRatePct: t29d3F64Ptr(20), DrainCurve: []t29d3DrainCurvePt{{Hour: 2, TargetLevelM: 2.2, ReleaseRateM3H: 450, GateOpenPct: 50}}},
			Constraints:  t29d3PlanConstraints{MaxPlantLoadPct: t29d3F64Ptr(80), CheckRiverBacking: true},
		},
		{
			PlantID: 1, Name: "自定义厂内超越", PlanType: t29d3PlanPlantBypass, TargetType: "plant", TargetID: 1, TargetName: "平江污水处理厂",
			Triggers:     []t29d3TriggerCond{{Metric: "plantLoadPct", Label: "负荷", Op: "gte", Threshold: t29d3F64Ptr(120), Unit: "%", Required: true}},
			TargetValues: t29d3TargetValues{GateCode: "BYP-01", GateOpenPct: t29d3F64Ptr(30), BypassFlowM3H: t29d3F64Ptr(400), BypassRatioPct: t29d3F64Ptr(15)},
			Constraints:  t29d3PlanConstraints{ForbidDryWeatherBypass: true, RequireEmergencyDisinfect: true, RequireApprovalReport: true},
		},
		{
			PlantID: 1, Name: "自定义截流倍数调整", PlanType: t29d3PlanInterceptRatio, TargetType: "cso", TargetID: 31, TargetName: "CSO-01",
			Triggers:     []t29d3TriggerCond{{Metric: "rain1hMm", Label: "近1h雨量", Op: "gte", Threshold: t29d3F64Ptr(10), Unit: "mm", Required: true}},
			TargetValues: t29d3TargetValues{N0Target: t29d3F64Ptr(2.8), GateCurve: []t29d3GateCurvePt{{RainMmH: 10, LevelM: 2.3, GateOpenPct: 70, N0: 2.8}}},
			Constraints:  t29d3PlanConstraints{MaxPlantLoadPct: t29d3F64Ptr(92), CheckRiverBacking: true},
		},
	}

	for _, req := range validCases {
		w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans", req)
		if w.Code != http.StatusOK {
			t.Fatalf("创建方案 %s 失败 (%d): %s", req.PlanType, w.Code, w.Body.String())
		}
		data := t29d3DecodeData(t, w)
		if data["source"] != t29d3SrcSeed || data["origin"] != "operator" || data["isDemo"] != false {
			t.Fatalf("人工编制方案应标 source=seed、origin=operator 且非演示，got=%v", data)
		}
	}

	// 非法载荷校验：厂内超越未启用旱天禁越；截流倍数越界；调蓄缺少放空曲线
	bad1 := validCases[3]
	bad1.Constraints.ForbidDryWeatherBypass = false
	if w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans", bad1); w.Code != http.StatusBadRequest {
		t.Fatalf("厂内超越缺失旱天禁越约束应返回 400，实际=%d", w.Code)
	}
	bad2 := validCases[4]
	bad2.TargetValues.N0Target = t29d3F64Ptr(15)
	if w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans", bad2); w.Code != http.StatusBadRequest {
		t.Fatalf("截流倍数越界应返回 400，实际=%d", w.Code)
	}
	bad3 := validCases[2]
	bad3.TargetValues.DrainCurve = nil
	if w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans", bad3); w.Code != http.StatusBadRequest {
		t.Fatalf("调蓄启用缺失放空曲线应返回 400，实际=%d", w.Code)
	}
}

func TestT29d3LifecycleCountersignVersionAndEffectiveWindow(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1})
	ra := t29d3NewRouter(h, "admin", 2, []uint{1})

	// 创建带会签部门的方案
	createReq := t29d3PlanWriteReq{
		PlantID: 1, Name: "会签测试预降方案", PlanType: t29d3PlanPreLower, TargetType: "pump", TargetID: 11, TargetName: "平江一号提升泵站",
		Triggers:         []t29d3TriggerCond{{Metric: "rain6hMm", Label: "未来6h雨量", Op: "gte", Threshold: t29d3F64Ptr(15), Unit: "mm", Required: true}},
		TargetValues:     t29d3TargetValues{TargetLevelM: t29d3F64Ptr(1.4), PreDrawMin: t29d3IntPtr(120)},
		Constraints:      t29d3PlanConstraints{CheckRiverBacking: true, ForbidKeyOverflow: true},
		CountersignDepts: []string{"调度中心", "生产运行部"},
		SeasonalRule:     "汛期 05-01~10-15",
	}
	w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans", createReq)
	if w.Code != http.StatusOK {
		t.Fatalf("create failed: %s", w.Body.String())
	}
	planID := uint(t29d3DecodeData(t, w)["id"].(float64))

	// 提交审批 -> 进入 countersigning
	w = t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(planID)+"/submit", map[string]any{"comment": "提请会签"})
	if w.Code != http.StatusOK || t29d3DecodeData(t, w)["approvalStatus"] != t29d3StatusCountersign || t29d3DecodeData(t, w)["submittedById"] != float64(1) {
		t.Fatalf("submit 应进入 countersigning: %d %s", w.Code, w.Body.String())
	}

	// 会签未完成时直接审批通过应被拒绝
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(planID)+"/approve", map[string]any{"decision": "approve"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未完成会签直接 approve 应返回 400，实际=%d", w.Code)
	}

	// 部门 1 会签同意
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(planID)+"/countersign", map[string]any{
		"department": "调度中心", "decision": "agree", "comment": "同意预降参数",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("countersign 1 failed: %s", w.Body.String())
	}
	p1 := t29d3DecodeData(t, w)["plan"].(map[string]any)
	if p1["approvalStatus"] != t29d3StatusCountersign {
		t.Fatalf("单部门会签后应仍为 countersigning，got=%v", p1["approvalStatus"])
	}

	// 部门 2 会签同意 -> 全部会签完成自动进入 approved
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(planID)+"/countersign", map[string]any{
		"department": "生产运行部", "decision": "agree", "comment": "工艺确认无误",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("countersign 2 failed: %s", w.Body.String())
	}
	p2 := t29d3DecodeData(t, w)["plan"].(map[string]any)
	if p2["approvalStatus"] != t29d3StatusApproved {
		t.Fatalf("全部会签完成后应转为 approved，got=%v", p2["approvalStatus"])
	}

	// 启用生效时段
	effFrom := time.Now().Add(-time.Hour)
	effTo := time.Now().Add(48 * time.Hour)
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(planID)+"/activate", map[string]any{
		"effectiveFrom": effFrom, "effectiveTo": effTo, "comment": "汛期启用",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("activate failed: %s", w.Body.String())
	}
	act := t29d3DecodeData(t, w)
	if act["approvalStatus"] != t29d3StatusActive || act["isActiveVersion"] != true {
		t.Fatalf("activate 状态错误: %v", act)
	}

	// 升版创建 V2
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(planID)+"/revise", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("revise failed: %s", w.Body.String())
	}
	v2 := t29d3DecodeData(t, w)
	v2ID := uint(v2["id"].(float64))
	if int(v2["version"].(float64)) != 2 || v2["approvalStatus"] != t29d3StatusDraft {
		t.Fatalf("V2 版本号或状态错误: %v", v2)
	}

	// V2 提交 -> 会签驳回 -> 编辑回草稿 -> 再会签通过并启用，应将 V1 置为非当前生效版本
	_ = t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/submit", nil)
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/countersign", map[string]any{
		"department": "调度中心", "decision": "reject", "comment": "需调低目标水位",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("countersign reject failed: %s", w.Body.String())
	}
	rejPlan := t29d3DecodeData(t, w)["plan"].(map[string]any)
	if rejPlan["approvalStatus"] != t29d3StatusRejected {
		t.Fatalf("驳回后应为 rejected，got=%v", rejPlan["approvalStatus"])
	}

	// 驳回后允许编辑且清空会签清单后走直接审批
	editReq := createReq
	editReq.TargetValues.TargetLevelM = t29d3F64Ptr(1.2)
	editReq.CountersignDepts = nil
	w = t29d3DoReq(ra, http.MethodPut, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID), editReq)
	if w.Code != http.StatusOK || t29d3DecodeData(t, w)["approvalStatus"] != t29d3StatusDraft {
		t.Fatalf("驳回后编辑应回到 draft: %d %s", w.Code, w.Body.String())
	}
	_ = t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/submit", nil)
	if rejSelf := t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/approve", map[string]any{"decision": "approve", "comment": "编辑者不得自审"}); rejSelf.Code != http.StatusForbidden {
		t.Fatalf("编辑者 ra 自行审批应返回 403，实际=%d %s", rejSelf.Code, rejSelf.Body.String())
	}
	rc := t29d3NewRouter(h, "admin", 3, []uint{1})
	if okApp := t29d3DoReq(rc, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/approve", map[string]any{"decision": "approve", "comment": "V2 独立审批通过"}); okApp.Code != http.StatusOK {
		t.Fatalf("独立审批人 rc 审批 V2 应成功，实际=%d %s", okApp.Code, okApp.Body.String())
	}
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/activate", map[string]any{"effectiveFrom": effFrom, "effectiveTo": effTo})
	if w.Code != http.StatusOK {
		t.Fatalf("V2 activate failed: %s", w.Body.String())
	}
	var v1Row t29d3Plan
	db.First(&v1Row, planID)
	if v1Row.IsActiveVersion {
		t.Fatalf("V2 启用后 V1 的 isActiveVersion 应置为 false")
	}

	// 归档 V2
	w = t29d3DoReq(ra, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(v2ID)+"/archive", map[string]any{"comment": "汛末归档"})
	if w.Code != http.StatusOK || t29d3DecodeData(t, w)["approvalStatus"] != t29d3StatusArchived {
		t.Fatalf("archive failed: %d %s", w.Code, w.Body.String())
	}
}

func TestT29d3DraftDoesNotWriteOrdersAndChecksConstraints(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1})

	// 把预置的厂内超越方案审批通过，便于测试旱天禁越与雨天放行
	if err := db.Model(&t29d3Plan{}).Where("plant_id = ? AND plan_type = ?", 1, t29d3PlanPlantBypass).
		Updates(map[string]any{"approval_status": t29d3StatusActive, "is_active_version": true}).Error; err != nil {
		t.Fatal(err)
	}

	var beforeOrders int64
	db.Model(&DrDispatchOrder{}).Count(&beforeOrders)

	// 场景1：暴雨+高负荷 -> 雨前预降、调蓄启用、厂内超越、截流倍数应触发，错峰不触发（因为近1h降雨>=5mm）
	w := t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/draft", map[string]any{
		"plantId": 1,
		"scenario": map[string]any{
			"rain1hMm":            28.0,
			"rain6hMm":            42.0,
			"plantLoadPct":        122.0,
			"forebayLevelM":       2.9,
			"pipeFullnessPct":     88.0,
			"storageFillRatePct":  95.0,
			"csoLevelM":           2.9,
			"riverMarginM":        0.35,
			"tariffPeriod":        "peak",
			"keyZoneOverflowRisk": false,
		},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("draft 请求失败: %d %s", w.Code, w.Body.String())
	}
	data := t29d3DecodeData(t, w)
	if data["persistedToOrders"] != false {
		t.Fatalf("persistedToOrders 必须为 false，实际=%v", data["persistedToOrders"])
	}
	orderDraft := data["orderDraft"].(map[string]any)
	targets := orderDraft["targets"].([]any)
	if len(targets) == 0 {
		t.Fatalf("暴雨高负荷场景应生成至少一条草稿靶标")
	}

	// 场景2：旱天(rain1h=0, rain6h=0)调用厂内超越方案生成草稿 -> 必须被旱天禁越约束阻断
	var bypassPlan t29d3Plan
	db.Where("plant_id = ? AND plan_type = ?", 1, t29d3PlanPlantBypass).First(&bypassPlan)
	w = t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/"+t29d3UintStr(bypassPlan.ID)+"/draft", map[string]any{
		"scenario": map[string]any{
			"rain1hMm":           0.0,
			"rain6hMm":           0.0,
			"plantLoadPct":       120.0,
			"storageFillRatePct": 95.0,
			"riverMarginM":       0.5,
		},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("by-id draft 失败: %s", w.Body.String())
	}
	pd := t29d3DecodeData(t, w)["planDraft"].(map[string]any)
	if pd["blocked"] != true {
		t.Fatalf("旱天启用厂内超越必须被约束阻断 (blocked=true)，实际=%v", pd)
	}

	// 场景3：外江顶托(riverMarginM = -0.2) -> 预降/调蓄放空阻断；重点区冒溢风险 -> 错峰降载阻断
	w = t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/draft", map[string]any{
		"plantId": 1,
		"scenario": map[string]any{
			"rain1hMm":            2.0,
			"rain6hMm":            18.0,
			"plantLoadPct":        75.0,
			"forebayLevelM":       2.6,
			"pipeFullnessPct":     85.0,
			"riverMarginM":        -0.2,
			"tariffPeriod":        "peak",
			"keyZoneOverflowRisk": true,
		},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("constraint check draft 失败: %s", w.Body.String())
	}
	d3 := t29d3DecodeData(t, w)
	targets3 := d3["orderDraft"].(map[string]any)["targets"].([]any)
	if len(targets3) != 0 {
		t.Fatalf("外江顶托且重点区冒溢风险时，预降/错峰/调蓄均应被阻断不进 orderDraft，实际=%v", targets3)
	}

	var afterOrders int64
	db.Model(&DrDispatchOrder{}).Count(&afterOrders)
	if afterOrders != beforeOrders {
		t.Fatalf("草稿生成绝对不能写入 dr_dispatch_orders！before=%d after=%d", beforeOrders, afterOrders)
	}
}

func TestT29d3IotPointLatestAndMissingDegradation(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1})

	// 1) iot_point_latest 表不存在时不得报错 500，所有无测值信号返回 missing + null
	w := t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/draft", map[string]any{"plantId": 1})
	if w.Code != http.StatusOK {
		t.Fatalf("缺 iot_point_latest 表时不应 500，got=%d %s", w.Code, w.Body.String())
	}
	d1 := t29d3DecodeData(t, w)
	sigs1 := d1["signalsByPlant"].(map[string]any)["1"].(map[string]any)
	rainSig := sigs1["rain6hMm"].(map[string]any)
	if rainSig["source"] != t29d3SrcMissing || rainSig["value"] != nil {
		t.Fatalf("缺测必须返回 value=null 且 source=missing，got=%v", rainSig)
	}
	matched1 := d1["matchedPlans"].([]any)
	for _, item := range matched1 {
		m := item.(map[string]any)
		if m["triggerStatus"] != "insufficient_data" || m["triggered"] != false {
			t.Fatalf("缺测时不得误触发方案，got=%v", m)
		}
	}

	// 2) 创建 iot_point_latest 契约表：插入有效 mqtt 行、过期 mqtt 行、坏质量码 q=2 行、seed 来源行
	if err := db.Exec(`CREATE TABLE iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code TEXT,
		value REAL,
		q INTEGER,
		dev_ts DATETIME,
		recv_ts DATETIME,
		source TEXT
	)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	stale := now.Add(-20 * time.Minute)
	// 有效 mqtt 行：rain_6h = 18.5, forebay_level = 2.7
	db.Exec(`INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (101, 1, 'P1_RAIN_6H', 18.5, 0, ?, ?, 'mqtt')`, now, now)
	db.Exec(`INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (102, 1, 'P1_FOREBAY_LEVEL', 2.7, 0, ?, ?, 'mqtt')`, now, now)
	// 过期行（超过 15 分钟）-> 不得算 measured
	db.Exec(`INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (103, 1, 'P1_PIPE_FULLNESS', 92.0, 0, ?, ?, 'mqtt')`, stale, stale)
	// 质量码 q=2 -> 不得算 measured
	db.Exec(`INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (104, 1, 'P1_CSO_LEVEL', 3.4, 2, ?, ?, 'mqtt')`, now, now)
	// source='seed' -> 不得算 measured
	db.Exec(`INSERT INTO iot_point_latest(point_id, plant_id, point_code, value, q, dev_ts, recv_ts, source) VALUES (105, 1, 'P1_RAIN_1H', 25.0, 0, ?, ?, 'seed')`, now, now)

	w = t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/draft", map[string]any{
		"plantId":  1,
		"planType": t29d3PlanPreLower,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("draft with iot_point_latest failed: %d %s", w.Code, w.Body.String())
	}
	d2 := t29d3DecodeData(t, w)
	sigs2 := d2["signalsByPlant"].(map[string]any)["1"].(map[string]any)
	if sigs2["rain6hMm"].(map[string]any)["source"] != t29d3SrcMeasured || sigs2["forebayLevelM"].(map[string]any)["source"] != t29d3SrcMeasured {
		t.Fatalf("有效 mqtt+q=0+未过期 行应标为 measured，got=%v", sigs2)
	}
	if sigs2["pipeFullnessPct"].(map[string]any)["source"] != t29d3SrcMissing {
		t.Fatalf("超过 15 分钟的 mqtt 行应视为 missing，got=%v", sigs2["pipeFullnessPct"])
	}
	if sigs2["csoLevelM"].(map[string]any)["source"] != t29d3SrcMissing {
		t.Fatalf("q=2 的行应视为 missing，got=%v", sigs2["csoLevelM"])
	}
	if sigs2["rain1hMm"].(map[string]any)["source"] != t29d3SrcMissing {
		t.Fatalf("source=seed 的行不得算 measured，got=%v", sigs2["rain1hMm"])
	}
	matched2 := d2["matchedPlans"].([]any)
	if len(matched2) != 1 || matched2[0].(map[string]any)["triggered"] != true {
		t.Fatalf("有效实测满足触发条件应触发雨前预降方案，got=%v", matched2)
	}
}

func TestT29d3InterceptRatioAndGateCurve(t *testing.T) {
	n0, ok := t29d3CalcInterceptRatio(900, 300)
	if !ok || n0 == nil || *n0 != 2.0 {
		t.Fatalf("GB 50014 n0 计算错误: ok=%v n0=%v", ok, n0)
	}
	if _, ok := t29d3CalcInterceptRatio(200, 300); ok {
		t.Fatalf("截流能力小于旱流污水应返回 false")
	}
	if _, ok := t29d3CalcInterceptRatio(200, 0); ok {
		t.Fatalf("旱流为 0 应返回 false")
	}

	curve := []t29d3GateCurvePt{
		{RainMmH: 10, LevelM: 2.0, GateOpenPct: 80, N0: 3.0},
		{RainMmH: 30, LevelM: 3.0, GateOpenPct: 40, N0: 2.0},
	}
	rain := 20.0
	gate, n := t29d3EvalGateCurve(curve, &rain, nil)
	if gate == nil || *gate != 60 || n == nil || *n != 2.5 {
		t.Fatalf("闸门曲线插值错误: gate=%v n0=%v", gate, n)
	}
}

func TestT29d3PlantScopeAndPermissions(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}

	// 用户仅拥有 Plant 1 权限，访问 Plant 2 应被拒绝
	r1 := t29d3NewRouter(h, "admin", 1, []uint{1})
	w := t29d3DoReq(r1, http.MethodGet, "/api/drainage/dispatch/plans?plantId=2", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("越权查询 Plant 2 应返回 403，实际=%d", w.Code)
	}

	var p2 t29d3Plan
	db.Where("plant_id = ?", 2).First(&p2)
	w = t29d3DoReq(r1, http.MethodGet, "/api/drainage/dispatch/plans/"+t29d3UintStr(p2.ID), nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("越权查详情应返回 404，实际=%d", w.Code)
	}

	// 运行班组（无 order 菜单/无编辑权限）访问 /api/biz/order/dispatch/plans 写接口应返回 403
	rOp := t29d3NewRouter(h, "operator", 2, []uint{1})
	w = t29d3DoReq(rOp, http.MethodPost, "/api/biz/order/dispatch/plans", map[string]any{"plantId": 1, "name": "越权新建"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("无权限角色创建方案应返回 403，实际=%d", w.Code)
	}
}

func t29d3UintStr(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}

// GET 必须是纯读：注册后注入禁止写入回调，并验证缺表时不会偷偷迁移。
func TestT29d3GetReadOnlyAndKeywordScope(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1})
	if err := db.Model(&t29d3Plan{}).Where("plant_id = ?", 2).Updates(map[string]any{"name": "foreign-marker", "code": gorm.Expr("'foreign-code-' || id"), "target_name": "foreign-target"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, kw := range []string{"foreign-marker", "foreign-code", "foreign-target", "%"} {
		query := kw
		if kw == "%" {
			query = "%25"
		}
		w := t29d3DoReq(r, http.MethodGet, "/api/drainage/dispatch/plans?keyword="+query, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("keyword %q: %d %s", kw, w.Code, w.Body.String())
		}
		list := t29d3DecodeData(t, w)["list"].([]any)
		for _, row := range list {
			if row.(map[string]any)["plantId"] != float64(1) {
				t.Fatalf("keyword escaped plant scope: %v", row)
			}
		}
		if kw != "%" && len(list) != 0 {
			t.Fatalf("foreign keyword leaked rows: %v", list)
		}
	}
	var plan t29d3Plan
	if err := db.Where("plant_id = ?", 1).First(&plan).Error; err != nil {
		t.Fatal(err)
	}
	writes := 0
	deny := func(tx *gorm.DB) { writes++; tx.AddError(errors.New("unexpected request write")) }
	if err := db.Callback().Create().Before("gorm:create").Register("t29d3_deny_create", deny); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("t29d3_deny_update", deny); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("t29d3_deny_delete", deny); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/drainage/dispatch/plans/types", "/api/drainage/dispatch/plans", "/api/drainage/dispatch/plans/" + t29d3UintStr(plan.ID), "/api/biz/order/dispatch/plans"} {
		w := t29d3DoReq(r, http.MethodGet, path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, w.Code)
		}
	}
	if writes != 0 {
		t.Fatalf("GET performed %d writes", writes)
	}
	if err := db.Migrator().DropTable(&t29d3Plan{}); err != nil {
		t.Fatal(err)
	}
	_ = t29d3DoReq(r, http.MethodGet, "/api/drainage/dispatch/plans", nil)
	if db.Migrator().HasTable(&t29d3Plan{}) {
		t.Fatal("GET recreated schema")
	}
}

func TestT29d3ApprovalFailureRollsBackEveryMutation(t *testing.T) {
	cases := []struct {
		name, method, suffix, status, action string
		body                                 any
	}{
		{"create", http.MethodPost, "", t29d3StatusDraft, "create", nil},
		{"update", http.MethodPut, "", t29d3StatusDraft, "update", nil},
		{"revise", http.MethodPost, "/revise", t29d3StatusActive, "revise", nil},
		{"submit", http.MethodPost, "/submit", t29d3StatusDraft, "submit", nil},
		{"countersign", http.MethodPost, "/countersign", t29d3StatusCountersign, "countersign", map[string]any{"department": "调度中心", "decision": "agree"}},
		{"final_countersign", http.MethodPost, "/countersign", t29d3StatusCountersign, "approve", map[string]any{"department": "调度中心", "decision": "agree"}},
		{"countersign_reject", http.MethodPost, "/countersign", t29d3StatusCountersign, "countersign", map[string]any{"department": "调度中心", "decision": "reject"}},
		{"approve", http.MethodPost, "/approve", t29d3StatusPendingReview, "approve", map[string]any{"decision": "approve"}},
		{"reject", http.MethodPost, "/approve", t29d3StatusPendingReview, "reject", map[string]any{"decision": "reject"}},
		{"activate", http.MethodPost, "/activate", t29d3StatusApproved, "activate", map[string]any{}},
		{"archive", http.MethodPost, "/archive", t29d3StatusActive, "archive", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := t29d3TestDB(t)
			t29d3SeedFixture(t, db)
			h := &H{DB: db}
			r := t29d3NewRouter(h, "admin", 1, []uint{1})
			var plan t29d3Plan
			if err := db.Where("plant_id = ? AND plan_type = ?", 1, t29d3PlanPreLower).First(&plan).Error; err != nil {
				t.Fatal(err)
			}
			depts := ""
			if strings.Contains(tc.name, "countersign") {
				depts = "调度中心"
			}
			if err := db.Model(&plan).Updates(map[string]any{"approval_status": tc.status, "countersign_depts": depts}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.First(&plan, plan.ID).Error; err != nil {
				t.Fatal(err)
			}
			before := plan
			var plansBefore, logsBefore int64
			db.Model(&t29d3Plan{}).Count(&plansBefore)
			db.Model(&t29d3PlanApproval{}).Count(&logsBefore)
			// 只在要求的审批记录写入时故障；final_countersign 验证前一条会签也随之回滚。
			if err := db.Callback().Create().Before("gorm:create").Register("t29d3_fail_approval", func(tx *gorm.DB) {
				if log, ok := tx.Statement.Dest.(*t29d3PlanApproval); ok && log.Action == tc.action {
					tx.AddError(errors.New("injected approval failure"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(plan.ID) + tc.suffix
			body := tc.body
			if tc.name == "create" || tc.name == "update" {
				body = t29d3PlanWriteReq{PlantID: 1, Name: "事务测试", PlanType: t29d3PlanPreLower, TargetType: "pump", TargetID: 11, Triggers: []t29d3TriggerCond{{Metric: "rain6hMm", Op: "gte", Threshold: t29d3F64Ptr(10), Required: true}}, TargetValues: t29d3TargetValues{TargetLevelM: t29d3F64Ptr(1.2)}}
			}
			if tc.name == "create" {
				path = "/api/biz/order/dispatch/plans"
			}
			w := t29d3DoReq(r, tc.method, path, body)
			if w.Code != http.StatusInternalServerError {
				t.Fatalf("expected injected failure, got %d: %s", w.Code, w.Body.String())
			}
			var after t29d3Plan
			if err := db.First(&after, plan.ID).Error; err != nil {
				t.Fatal(err)
			}
			if after.ApprovalStatus != before.ApprovalStatus || !after.UpdatedAt.Equal(before.UpdatedAt) || after.TargetsJSON != before.TargetsJSON || after.IsActiveVersion != before.IsActiveVersion {
				t.Fatalf("mutation escaped rollback: before=%+v after=%+v", before, after)
			}
			var plansAfter, logsAfter int64
			db.Model(&t29d3Plan{}).Count(&plansAfter)
			db.Model(&t29d3PlanApproval{}).Count(&logsAfter)
			if plansAfter != plansBefore || logsAfter != logsBefore {
				t.Fatalf("partial writes: plans %d/%d, approvals %d/%d", plansBefore, plansAfter, logsBefore, logsAfter)
			}
		})
	}
}

func TestT29d3LatestFreshnessQualityAmbiguityAndLegacyIsolation(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	if err := db.AutoMigrate(&t29i7IotPointLatest{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	value := 12.0
	cases := []struct {
		code, source string
		q            int8
		age          time.Duration
		sample       int
		valid        bool
		value        *float64
	}{
		{"P1_RAIN_6H", "mqtt", 0, 20 * time.Minute, 600, true, &value},
		{"P1_FOREBAY_LEVEL", "mqtt", 0, 15 * time.Minute, 60, true, &value},
		{"stale", "mqtt", 0, 31 * time.Minute, 600, false, &value},
		{"future", "mqtt", 0, -2 * time.Minute, 60, false, &value},
		{"bad2", "mqtt", 2, time.Minute, 60, false, &value},
		{"bad3", "mqtt", 3, time.Minute, 60, false, &value},
		{"bad4", "mqtt", 4, time.Minute, 60, false, &value},
		{"bad6", "mqtt", 6, time.Minute, 60, false, &value},
		{"seed", "seed", 0, time.Minute, 60, false, &value},
		{"sim", "simulated", 0, time.Minute, 60, false, &value},
		{"demo", "demo_feed", 0, time.Minute, 60, false, &value},
		{"null", "mqtt", 0, time.Minute, 60, false, nil},
	}
	for i, tc := range cases {
		if err := db.Create(&t29i7IotPointLatest{PointID: uint(i + 1), PlantID: 1, PointCode: tc.code, Value: tc.value, Q: tc.q, RecvTS: now.Add(-tc.age), Source: tc.source, SampleSec: tc.sample}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&t29i7IotPointLatest{PointID: 99, PlantID: 2, PointCode: "P2_RAIN_1H", Value: &value, RecvTS: now, Source: "mqtt"}).Error; err != nil {
		t.Fatal(err)
	}
	rows := t29d3ReadIotPointLatest(db, 1, now)
	for _, tc := range cases {
		_, ok := rows[strings.ToLower(tc.code)]
		if ok != tc.valid {
			t.Errorf("%s fresh=%v want %v", tc.code, ok, tc.valid)
		}
	}
	if _, ok := rows["p2_rain_1h"]; ok {
		t.Fatal("latest read leaked other plant")
	}
	// 新鲜 metric_points 和泵站台账值不再成为实测回填。
	if err := db.Create(&model.MetricPoint{PlantID: 1, Code: "inflow", Value: 2000, TS: now}).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	sigs := h.t29d3ResolveSignals(1, t29d3ScenarioInput{}, now)
	if sigs["plantLoadPct"].Value != nil || sigs["plantLoadPct"].Source != t29d3SrcMissing {
		t.Fatalf("legacy metric read used: %+v", sigs["plantLoadPct"])
	}
	// 两个同类信号不得由 map 遍历顺序任意选择。
	if err := db.Create(&t29i7IotPointLatest{PointID: 100, PlantID: 1, PointCode: "OTHER_FOREBAY_LEVEL", Value: &value, RecvTS: now, Source: "mqtt"}).Error; err != nil {
		t.Fatal(err)
	}
	if sig := h.t29d3ResolveSignals(1, t29d3ScenarioInput{}, now)["forebayLevelM"]; sig.Value != nil || sig.Source != t29d3SrcMissing {
		t.Fatalf("ambiguous signal chosen: %+v", sig)
	}
	// 表结构损坏使原生 SQL 失败时安全缺测。
	if err := db.Migrator().DropTable(&t29i7IotPointLatest{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE iot_point_latest(point_id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if len(t29d3ReadIotPointLatest(db, 1, now)) != 0 {
		t.Fatal("query failure must return missing")
	}
}

func TestT29d3ScopedCyclesAndMeasuredInflowEstimate(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	for _, sql := range []string{
		"CREATE TABLE iot_point_latest(point_id INTEGER PRIMARY KEY,plant_id INTEGER,point_code TEXT,value REAL,q INTEGER,dev_ts DATETIME,recv_ts DATETIME,source TEXT)",
		"CREATE TABLE iot_device(iot_code TEXT,product_key TEXT,plant_id INTEGER)",
		"CREATE TABLE iot_bind(iot_code TEXT,target TEXT,target_id INTEGER,prop_code TEXT)",
		"CREATE TABLE iot_property(product_key TEXT,code TEXT,sample_sec INTEGER)",
		"INSERT INTO iot_device VALUES('dev1','pump',1),('dev2','slow',2)",
		"INSERT INTO iot_bind VALUES('dev1','monitor',1,'flow'),('dev2','monitor',2,'flow')",
		"INSERT INTO iot_property VALUES('pump','flow',600),('slow','flow',3600)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	if err := db.Exec("INSERT INTO iot_point_latest VALUES(1,1,'inflow',3000,0,NULL,?,'mqtt'),(2,1,'P1_RAIN_1H',42,0,NULL,?,'mqtt')", now.Add(-20*time.Minute), now.Add(-20*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	sigs := h.t29d3ResolveSignals(1, t29d3ScenarioInput{}, now)
	if sigs["plantLoadPct"].Value == nil || *sigs["plantLoadPct"].Value != 72 || sigs["plantLoadPct"].Source != t29d3SrcEstimated {
		t.Fatalf("load must be explicitly estimated from fresh inflow: %+v", sigs["plantLoadPct"])
	}
	if sigs["rain1hMm"].Source != t29d3SrcMissing {
		t.Fatal("foreign sample period extended freshness")
	}
}

func TestT29d3DraftBlocksMissingUnapprovedExpiredAndScenarioScope(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1, 2})
	w := t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/draft", map[string]any{"scenario": map[string]any{"rain6hMm": 20}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("multi-plant scenario should be rejected: %d", w.Code)
	}
	var plan t29d3Plan
	if err := db.Where("plant_id = ? AND plan_type = ?", 1, t29d3PlanPlantBypass).First(&plan).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{t29d3StatusDraft, t29d3StatusPendingReview, t29d3StatusRejected, t29d3StatusArchived, t29d3StatusApproved} {
		if err := db.Model(&plan).Update("approval_status", status).Error; err != nil {
			t.Fatal(err)
		}
		w = t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/"+t29d3UintStr(plan.ID)+"/draft", map[string]any{"scenario": map[string]any{"plantLoadPct": 122, "storageFillRatePct": 95}})
		if w.Code != http.StatusOK {
			t.Fatalf("draft: %d %s", w.Code, w.Body.String())
		}
		data := t29d3DecodeData(t, w)
		pd := data["planDraft"].(map[string]any)
		if pd["blocked"] != true || pd["readyForOrder"] != false || len(data["orderDraft"].(map[string]any)["targets"].([]any)) != 0 || len(data["simActions"].([]any)) != 0 {
			t.Fatalf("missing rainfall or unapproved plan emitted commands: %v", data)
		}
	}
	// 缺曲线输入不插入固定闸门开度；场景输入标记 estimated + isDemo。
	curve := []t29d3GateCurvePt{{RainMmH: 10, LevelM: 2, GateOpenPct: 80, N0: 3}}
	if g, n := t29d3EvalGateCurve(curve, nil, nil); g != nil || n != nil {
		t.Fatal("missing curve input must yield null values")
	}
	if err := db.Model(&plan).Updates(map[string]any{"approval_status": t29d3StatusApproved, "effective_to": time.Now().Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	w = t29d3DoReq(r, http.MethodPost, "/api/drainage/dispatch/plans/"+t29d3UintStr(plan.ID)+"/draft", map[string]any{"scenario": map[string]any{"plantLoadPct": 122, "storageFillRatePct": 95, "rain1hMm": 20, "riverMarginM": 0.5}})
	data := t29d3DecodeData(t, w)
	if len(data["orderDraft"].(map[string]any)["targets"].([]any)) != 0 {
		t.Fatal("expired plan emitted command")
	}
	sig := data["signals"].(map[string]any)["rain1hMm"].(map[string]any)
	if sig["source"] != t29d3SrcEstimated || sig["isDemo"] != true || sig["asOf"] == nil {
		t.Fatalf("scenario provenance lost: %v", sig)
	}
}

func TestT29d3TargetScopeAndStaleState(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3NewRouter(h, "admin", 1, []uint{1})
	in := t29d3PlanWriteReq{PlantID: 1, Name: "跨厂对象", PlanType: t29d3PlanPreLower, TargetType: "pump", TargetID: 21, Triggers: []t29d3TriggerCond{{Metric: "rain6hMm", Op: "gte", Threshold: t29d3F64Ptr(10), Required: true}}, TargetValues: t29d3TargetValues{TargetLevelM: t29d3F64Ptr(1.5)}}
	w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans", in)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("foreign target accepted: %d %s", w.Code, w.Body.String())
	}
	var plan t29d3Plan
	if err := db.Where("plant_id = ?", 1).First(&plan).Error; err != nil {
		t.Fatal(err)
	}
	stalePlan := plan
	if err := db.Model(&plan).Update("approval_status", t29d3StatusArchived).Error; err != nil {
		t.Fatal(err)
	}
	called := false
	if err := t29d3WithPlanTx(db, &stalePlan, func(tx *gorm.DB, p *t29d3Plan) error { called = true; return nil }); !errors.Is(err, t29d3ErrStateChanged) || called {
		t.Fatalf("stale state not rejected: %v called=%v", err, called)
	}
}

func TestT29d3ActionsUseOnlyConfiguredTargets(t *testing.T) {
	for _, plan := range []t29d3Plan{
		{PlanType: t29d3PlanPreLower, TargetID: 11, TargetValues: t29d3TargetValues{PreDrawMin: t29d3IntPtr(90)}},
		{PlanType: t29d3PlanPeakShaving, TargetID: 11, TargetValues: t29d3TargetValues{PumpSchedule: []t29d3PumpSlot{{Window: "10:00-11:00", TargetPumps: 2, LoadPct: 80}}}},
		{PlanType: t29d3PlanStorageEnable, TargetID: 12, TargetValues: t29d3TargetValues{EnableLevelM: t29d3F64Ptr(3), DrainCurve: []t29d3DrainCurvePt{{Hour: 2, TargetLevelM: 1, ReleaseRateM3H: 400}}}},
		{PlanType: t29d3PlanPlantBypass, TargetID: 1, TargetValues: t29d3TargetValues{GateCode: "gate", GateOpenPct: t29d3F64Ptr(30), BypassRatioPct: t29d3F64Ptr(15)}},
	} {
		cmd, sim := t29d3FormatAction(plan, nil)
		if sim != nil {
			t.Fatalf("%s generated unsupported/default simulation: %+v", plan.PlanType, sim)
		}
		for _, forbidden := range []string{"1.50m", "减泵 20%", "保留 20%", "流量 0 m³/h"} {
			if strings.Contains(cmd, forbidden) {
				t.Fatalf("%s invented %q: %s", plan.PlanType, forbidden, cmd)
			}
		}
	}
}
