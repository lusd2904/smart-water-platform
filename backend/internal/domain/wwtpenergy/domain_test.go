package wwtpenergy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:wwtpenergy_%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.User{}); err != nil {
		t.Fatalf("迁移基础表失败: %v", err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("迁移领域表失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		sqlDB.SetMaxOpenConns(4)
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func seedBase(t *testing.T, db *gorm.DB) (p1, p2 model.Plant, u1, u2, u3 model.User) {
	t.Helper()
	org1 := model.Org{Path: "/1/831/", Code: "ORG-WE-1", Name: "城东污水厂", Type: "plant"}
	org2 := model.Org{Path: "/1/832/", Code: "ORG-WE-2", Name: "城西污水厂", Type: "plant"}
	if err := db.Create(&org1).Error; err != nil {
		t.Fatalf("创建组织1失败: %v", err)
	}
	if err := db.Create(&org2).Error; err != nil {
		t.Fatalf("创建组织2失败: %v", err)
	}
	p1 = model.Plant{OrgID: org1.ID, BizType: "wwtp", Name: "城东污水处理厂", ShortName: "城东污水厂"}
	p2 = model.Plant{OrgID: org2.ID, BizType: "wwtp", Name: "城西污水处理厂", ShortName: "城西污水厂"}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatalf("创建厂站1失败: %v", err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatalf("创建厂站2失败: %v", err)
	}
	u1 = model.User{Username: "alice", Name: "Alice", OrgID: org1.ID}
	u2 = model.User{Username: "bob", Name: "Bob", OrgID: org1.ID}
	u3 = model.User{Username: "alice_case", Name: " aLiCe ", OrgID: org1.ID}
	for _, u := range []*model.User{&u1, &u2, &u3} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("创建用户失败: %v", err)
		}
	}
	return
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	g := r.Group("/api/biz/t83-wwtp-energy")
	Register(g, db)
	return r
}

type apiResp struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func doReq(t *testing.T, r *gin.Engine, method, path string, body any) (int, apiResp) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var out apiResp
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// 1. 厂站隔离与空范围安全（非 admin 空范围写 403、读空集，跨厂站越权拦截）
func TestPlantIsolationAndEmptyScope(t *testing.T) {
	db := openTestDB(t)
	p1, p2, u1, u2, _ := seedBase(t, db)

	rNoScope := newTestRouter(db, nil)
	rEmpty := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{}})
	rP1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rP2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p2.ID}})
	rAdmin := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "admin", PlantIDs: nil})

	// 缺失 scope 读写均 403
	code, _ := doReq(t, rNoScope, http.MethodGet, "/api/biz/t83-wwtp-energy/units", nil)
	if code != http.StatusForbidden {
		t.Fatalf("缺失 scope GET 应返回 403，实际 %d", code)
	}

	// Plant 2 建单元
	code, res := doReq(t, rP2, http.MethodPost, "/api/biz/t83-wwtp-energy/units", map[string]any{
		"plantId": p2.ID, "unitCode": "WE-P2-01", "unitName": "城西鼓风机",
		"processStage": StageAeration, "benchKwhPerM3": 0.16,
	})
	if code != http.StatusOK || res.Code != 0 {
		t.Fatalf("Plant 2 创建单元失败: %d %+v", code, res)
	}
	var p2Unit EnergyUnit
	_ = json.Unmarshal(res.Data, &p2Unit)

	// 非 admin 空范围：GET 不传 plantId 返回 200 空集
	for _, ep := range []string{"/units", "/logs", "/plans", "/locks"} {
		c, r := doReq(t, rEmpty, http.MethodGet, "/api/biz/t83-wwtp-energy"+ep, nil)
		if c != http.StatusOK || r.Code != 0 {
			t.Fatalf("空范围 GET %s 应返回 200 空集，实际 %d %+v", ep, c, r)
		}
		var payload struct {
			List []json.RawMessage `json:"list"`
		}
		if err := json.Unmarshal(r.Data, &payload); err != nil {
			t.Fatalf("解析列表失败: %v", err)
		}
		if len(payload.List) != 0 {
			t.Fatalf("空范围 GET %s 应返回空数组，实际 %d 条", ep, len(payload.List))
		}
	}

	// 非 admin 空范围：显式查某厂站 403；所有写接口 403
	code, _ = doReq(t, rEmpty, http.MethodGet, fmt.Sprintf("/api/biz/t83-wwtp-energy/units?plantId=%d", p2.ID), nil)
	if code != http.StatusForbidden {
		t.Fatalf("空范围带 plantId 查询应返回 403，实际 %d", code)
	}
	code, _ = doReq(t, rEmpty, http.MethodPost, "/api/biz/t83-wwtp-energy/units", map[string]any{
		"plantId": p1.ID, "unitCode": "WE-EMP-01", "unitName": "空范围单元",
		"processStage": StageAeration, "benchKwhPerM3": 0.16,
	})
	if code != http.StatusForbidden {
		t.Fatalf("空范围 POST /units 应返回 403，实际 %d", code)
	}
	code, _ = doReq(t, rEmpty, http.MethodPut, "/api/biz/t83-wwtp-energy/logs/1/review", map[string]any{"reviewNote": "越权"})
	if code != http.StatusForbidden {
		t.Fatalf("空范围 PUT /logs/1/review 应返回 403，实际 %d", code)
	}
	code, _ = doReq(t, rEmpty, http.MethodPut, "/api/biz/t83-wwtp-energy/plans/1/approve", map[string]any{})
	if code != http.StatusForbidden {
		t.Fatalf("空范围 PUT /plans/1/approve 应返回 403，实际 %d", code)
	}
	code, _ = doReq(t, rEmpty, http.MethodPut, "/api/biz/t83-wwtp-energy/locks/1/lock", map[string]any{})
	if code != http.StatusForbidden {
		t.Fatalf("空范围 PUT /locks/1/lock 应返回 403，实际 %d", code)
	}

	// Plant 1 跨厂站查询 Plant 2 返回 403
	code, _ = doReq(t, rP1, http.MethodGet, fmt.Sprintf("/api/biz/t83-wwtp-energy/units?plantId=%d", p2.ID), nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂站查询应返回 403，实际 %d", code)
	}
	// Plant 1 借用 Plant 2 的 UnitID 录入电耗或错峰方案必须拦截
	code, _ = doReq(t, rP1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": p2Unit.ID, "logNo": "LOG-CROSS-1",
		"periodMonth": "2026-10", "treatedM3": 10000, "powerKwh": 1600,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨厂站借用 UnitID 录入电耗应返回 400，实际 %d", code)
	}
	code, _ = doReq(t, rP1, http.MethodPost, "/api/biz/t83-wwtp-energy/plans", map[string]any{
		"plantId": p1.ID, "unitId": p2Unit.ID, "planNo": "PLAN-CROSS-1",
		"targetSavePct": 15, "doLowerBoundMgL": 1.8, "strategyDesc": "跨厂借用测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨厂站借用 UnitID 提交错峰方案应返回 400，实际 %d", code)
	}

	// admin(PlantIDs==nil) 可读取全厂站数据
	code, res = doReq(t, rAdmin, http.MethodGet, "/api/biz/t83-wwtp-energy/units", nil)
	if code != http.StatusOK {
		t.Fatalf("admin 查询应返回 200，实际 %d", code)
	}
	var adminUnits struct {
		List []EnergyUnit `json:"list"`
	}
	_ = json.Unmarshal(res.Data, &adminUnits)
	if len(adminUnits.List) != 1 || adminUnits.List[0].ID != p2Unit.ID {
		t.Fatalf("admin 应看到 Plant 2 单元，实际 %+v", adminUnits.List)
	}
}

// 2. 吨水电耗超 15% 红牌触发、检修停运拦截与异人复核（阻断同ID/同名大小写/空说明）
func TestPowerLogOverAlertAndCrossActorReview(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3 := seedBase(t, db)

	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	r2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "manager", PlantIDs: []uint{p1.ID}})
	r3SameName := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "manager", PlantIDs: []uint{p1.ID}})

	// 创建运行监控单元（基准 0.2000 kWh/m3）与检修停运单元
	code, res := doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/units", map[string]any{
		"plantId": p1.ID, "unitCode": "WE-AER-01", "unitName": "一期鼓风机组",
		"processStage": StageAeration, "benchKwhPerM3": 0.20, "status": StatusUnitMonitoring,
	})
	if code != http.StatusOK {
		t.Fatalf("创建运行监控单元失败: %d %+v", code, res)
	}
	var monUnit EnergyUnit
	_ = json.Unmarshal(res.Data, &monUnit)

	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/units", map[string]any{
		"plantId": p1.ID, "unitCode": "WE-MAINT-01", "unitName": "检修脱水机",
		"processStage": StageSludgeDewater, "benchKwhPerM3": 0.05, "status": StatusUnitMaint,
	})
	if code != http.StatusOK {
		t.Fatalf("创建检修停运单元失败: %d %+v", code, res)
	}
	var maintUnit EnergyUnit
	_ = json.Unmarshal(res.Data, &maintUnit)

	// 检修停运单元禁止录电耗
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": maintUnit.ID, "logNo": "LOG-MAINT-1",
		"periodMonth": "2026-10", "treatedM3": 10000, "powerKwh": 500,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("检修停运单元录入电耗应返回 400，实际 %d", code)
	}

	// 边界正常：0.2300 kWh/m3 vs 0.2000 => 恰好 +15.00%，不触发红牌
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": monUnit.ID, "logNo": "LOG-NORM-15",
		"periodMonth": "2026-10", "treatedM3": 10000, "powerKwh": 2300,
	})
	if code != http.StatusOK {
		t.Fatalf("正常边界电耗录入失败: %d %+v", code, res)
	}
	var normLog UnitPowerLog
	_ = json.Unmarshal(res.Data, &normLog)
	if normLog.UnitKwhPerM3 != 0.23 || normLog.OverPct != 15 || normLog.OverAlert || normLog.Status != StatusLogNormal {
		t.Fatalf("15%% 边界核算异常: %+v", normLog)
	}

	// 正常达标记录不允许走超耗复核
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", normLog.ID), map[string]any{
		"reviewNote": "正常无需复核",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("正常达标记录复核应返回 400，实际 %d", code)
	}

	// 红牌超耗：0.2500 kWh/m3 vs 0.2000 => +25.00% > 15%
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": monUnit.ID, "logNo": "LOG-OVER-25",
		"periodMonth": "2026-10", "treatedM3": 10000, "powerKwh": 2500,
	})
	if code != http.StatusOK {
		t.Fatalf("红牌超耗录入失败: %d %+v", code, res)
	}
	var overLog UnitPowerLog
	_ = json.Unmarshal(res.Data, &overLog)
	if overLog.UnitKwhPerM3 != 0.25 || overLog.OverPct != 25 || !overLog.OverAlert || overLog.Status != StatusLogOverPending {
		t.Fatalf("红牌超耗计算异常: %+v", overLog)
	}

	// 复核说明为空拒绝
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", overLog.ID), map[string]any{
		"reviewNote": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("空复核说明应返回 400，实际 %d", code)
	}

	// 同 UserID 拒绝
	code, _ = doReq(t, r1, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", overLog.ID), map[string]any{
		"reviewNote": "自审测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同 UserID 复核应返回 400，实际 %d", code)
	}

	// 不同 UserID 但 trim+EqualFold 同名 (" aLiCe " vs "Alice") 拒绝
	code, _ = doReq(t, r3SameName, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", overLog.ID), map[string]any{
		"reviewNote": "同名大小写绕过测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同名大小写复核应返回 400，实际 %d", code)
	}

	// ReviewerUserID == 0 在 engine 层拒绝
	if _, err := ReviewPowerLog(db, overLog.ID, []uint{p1.ID}, "匿名复核", 0, "说明", time.Now().UTC()); err == nil {
		t.Fatalf("ReviewerUserID=0 应被拒绝")
	}

	// 异人 u2 复核归因成功
	code, res = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", overLog.ID), map[string]any{
		"reviewNote": "夜间工业高氨氮冲击导致鼓风机满频运行",
	})
	if code != http.StatusOK {
		t.Fatalf("异人复核归因应成功，实际 %d %+v", code, res)
	}
	var reviewed UnitPowerLog
	_ = json.Unmarshal(res.Data, &reviewed)
	if reviewed.Status != StatusLogReviewed || reviewed.ReviewerUserID != u2.ID || reviewed.ReviewedAt == nil {
		t.Fatalf("复核归因结果异常: %+v", reviewed)
	}

	// 重复复核拒绝
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", overLog.ID), map[string]any{
		"reviewNote": "重复复核",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("重复复核应返回 400，实际 %d", code)
	}
}

// 3. 低谷错峰曝气方案 DO < 1.5 mg/L 硬拦截、目标节电率校验与异人双签
func TestPeakShiftPlanSafetyAndDualSign(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3 := seedBase(t, db)

	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	r2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "manager", PlantIDs: []uint{p1.ID}})
	r3SameName := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "manager", PlantIDs: []uint{p1.ID}})

	code, res := doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/units", map[string]any{
		"plantId": p1.ID, "unitCode": "WE-PLAN-U1", "unitName": "好氧池曝气机组",
		"processStage": StageAeration, "benchKwhPerM3": 0.16,
	})
	if code != http.StatusOK {
		t.Fatalf("建单元失败: %d", code)
	}
	var unit EnergyUnit
	_ = json.Unmarshal(res.Data, &unit)

	// DO 下限 < 1.5 mg/L 硬拦截（1.49、1.2、0）
	for _, badDo := range []float64{1.49, 1.2, 0, -0.5} {
		code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/plans", map[string]any{
			"plantId": p1.ID, "unitId": unit.ID, "planNo": fmt.Sprintf("PLAN-BAD-DO-%.2f", badDo),
			"targetSavePct": 15, "doLowerBoundMgL": badDo, "strategyDesc": "过度降风试验",
		})
		if code != http.StatusBadRequest {
			t.Fatalf("DO=%.2f 低于 1.5 mg/L 必须返回 400，实际 %d", badDo, code)
		}
	}

	// 目标节电率越界拦截（<=0 或 >40）
	for _, badPct := range []float64{0, -5, 40.01, 60} {
		code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/plans", map[string]any{
			"plantId": p1.ID, "unitId": unit.ID, "planNo": fmt.Sprintf("PLAN-BAD-PCT-%.2f", badPct),
			"targetSavePct": badPct, "doLowerBoundMgL": 1.8, "strategyDesc": "越界节电率",
		})
		if code != http.StatusBadRequest {
			t.Fatalf("TargetSavePct=%.2f 越界必须返回 400，实际 %d", badPct, code)
		}
	}

	// 合法边界 DO = 1.5 mg/L, TargetSavePct = 40%
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/plans", map[string]any{
		"plantId": p1.ID, "unitId": unit.ID, "planNo": "PLAN-OK-01",
		"targetSavePct": 40, "doLowerBoundMgL": 1.5, "strategyDesc": "谷电蓄氧峰电保守运行",
	})
	if code != http.StatusOK {
		t.Fatalf("合法错峰方案提交失败: %d %+v", code, res)
	}
	var plan PeakShiftPlan
	_ = json.Unmarshal(res.Data, &plan)
	if plan.Status != StatusPlanPending || plan.DoLowerBoundMgL != 1.5 || plan.TargetSavePct != 40 {
		t.Fatalf("错峰方案落库状态异常: %+v", plan)
	}

	// 同人 UserID 双签拦截
	code, _ = doReq(t, r1, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/plans/%d/approve", plan.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("提报人本人审批错峰方案应返回 400，实际 %d", code)
	}
	// 同名大小写双签拦截
	code, _ = doReq(t, r3SameName, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/plans/%d/approve", plan.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同名大小写审批错峰方案应返回 400，实际 %d", code)
	}

	// 异人 u2 双签审批启用
	code, res = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/plans/%d/approve", plan.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("异人审批错峰方案应成功，实际 %d %+v", code, res)
	}
	var approved PeakShiftPlan
	_ = json.Unmarshal(res.Data, &approved)
	if approved.Status != StatusPlanEnabled || approved.ApproverUserID != u2.ID || approved.ApprovedAt == nil {
		t.Fatalf("错峰方案审批结果异常: %+v", approved)
	}

	// 重复审批拒绝
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/plans/%d/approve", plan.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("重复审批错峰方案应返回 400，实际 %d", code)
	}
}

// 4. 月度能效定稿锁：唯一 409、无记录禁锁、存在超耗待核禁锁、异人双签锁定、定稿后禁补录电耗
func TestMonthLockWorkflowAndFreezeGate(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3 := seedBase(t, db)

	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	r2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "manager", PlantIDs: []uint{p1.ID}})
	r3SameName := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "manager", PlantIDs: []uint{p1.ID}})

	// 建单元
	code, res := doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/units", map[string]any{
		"plantId": p1.ID, "unitCode": "WE-LK-U1", "unitName": "主鼓风机组",
		"processStage": StageAeration, "benchKwhPerM3": 0.16,
	})
	if code != http.StatusOK {
		t.Fatalf("建单元失败: %d", code)
	}
	var unit EnergyUnit
	_ = json.Unmarshal(res.Data, &unit)

	// 空月份创建定稿单（防除零），尝试锁定必须被拒（至少 1 条记录）
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/locks", map[string]any{
		"plantId": p1.ID, "periodMonth": "2026-08", "lockNo": "LK-202608",
	})
	if code != http.StatusOK {
		t.Fatalf("创建空月定稿单失败: %d %+v", code, res)
	}
	var emptyLock EnergyMonthLock
	_ = json.Unmarshal(res.Data, &emptyLock)
	if emptyLock.AvgKwhPerM3 != 0 || emptyLock.TotalTreatedM3 != 0 {
		t.Fatalf("空月汇总应防除零归 0，实际 %+v", emptyLock)
	}
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/locks/%d/lock", emptyLock.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("无电耗记录月份定稿应返回 400，实际 %d", code)
	}

	// 同 (plant_id, period_month) 重复创建必须返回 409 Conflict
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/locks", map[string]any{
		"plantId": p1.ID, "periodMonth": "2026-08", "lockNo": "LK-202608-DUP",
	})
	if code != http.StatusConflict {
		t.Fatalf("同厂站同月重复创建定稿单应返回 409，实际 %d", code)
	}

	// 2026-09 录入 1 条正常 + 1 条红牌超耗
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": unit.ID, "logNo": "LOG-09-NORM",
		"periodMonth": "2026-09", "treatedM3": 10000, "powerKwh": 1600,
	})
	if code != http.StatusOK {
		t.Fatalf("录入正常电耗失败: %d", code)
	}
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": unit.ID, "logNo": "LOG-09-OVER",
		"periodMonth": "2026-09", "treatedM3": 10000, "powerKwh": 2000, // 0.20 vs 0.16 => +25%
	})
	if code != http.StatusOK {
		t.Fatalf("录入超耗电耗失败: %d", code)
	}
	var overLog UnitPowerLog
	_ = json.Unmarshal(res.Data, &overLog)

	// 创建 2026-09 月度定稿单
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/locks", map[string]any{
		"plantId": p1.ID, "periodMonth": "2026-09", "lockNo": "LK-202609",
	})
	if code != http.StatusOK {
		t.Fatalf("创建 2026-09 定稿单失败: %d %+v", code, res)
	}
	var monthLock EnergyMonthLock
	_ = json.Unmarshal(res.Data, &monthLock)
	if monthLock.TotalTreatedM3 != 20000 || monthLock.TotalPowerKwh != 3600 || monthLock.AvgKwhPerM3 != 0.18 {
		t.Fatalf("月度汇总计算错误: %+v", monthLock)
	}

	// 存在未闭环超耗待核，异人 u2 也不允许定稿锁定
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/locks/%d/lock", monthLock.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("存在超耗待核红牌记录时应禁止定稿锁定，实际 %d", code)
	}

	// 异人 u2 复核归因该红牌记录
	code, _ = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/logs/%d/review", overLog.ID), map[string]any{
		"reviewNote": "工艺调优期间短时增风，经核查确认合理",
	})
	if code != http.StatusOK {
		t.Fatalf("复核红牌记录失败: %d", code)
	}

	// 发起人 u1 与同名大小写 u3 均禁止定稿锁定
	code, _ = doReq(t, r1, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/locks/%d/lock", monthLock.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("发起人本人定稿应返回 400，实际 %d", code)
	}
	code, _ = doReq(t, r3SameName, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/locks/%d/lock", monthLock.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同名大小写定稿应返回 400，实际 %d", code)
	}

	// 异人 u2 定稿锁定成功
	code, res = doReq(t, r2, http.MethodPut, fmt.Sprintf("/api/biz/t83-wwtp-energy/locks/%d/lock", monthLock.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("异人定稿锁定应成功，实际 %d %+v", code, res)
	}
	var finalized EnergyMonthLock
	_ = json.Unmarshal(res.Data, &finalized)
	if finalized.Status != StatusLockFinalized || finalized.ApproverUserID != u2.ID || finalized.LockedAt == nil {
		t.Fatalf("月度定稿锁定结果异常: %+v", finalized)
	}

	// 月度定稿后，严禁向 2026-09 补录电耗
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": unit.ID, "logNo": "LOG-09-AFTER-LOCK",
		"periodMonth": "2026-09", "treatedM3": 10000, "powerKwh": 1600,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("月度定稿后补录同月电耗应返回 400，实际 %d", code)
	}

	// 未锁定的 2026-10 仍可正常录入
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"plantId": p1.ID, "unitId": unit.ID, "logNo": "LOG-10-OK",
		"periodMonth": "2026-10", "treatedM3": 10000, "powerKwh": 1600,
	})
	if code != http.StatusOK {
		t.Fatalf("未锁定月份录入电耗应成功，实际 %d", code)
	}
}

// 5. 未来时间戳拒绝与 HTTP DTO 防伪造字段校验
func TestRejectFutureTimeAndForgedDTO(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, _ := seedBase(t, db)

	unit := EnergyUnit{
		PlantID: p1.ID, UnitCode: "WE-FUT-U1", UnitName: "提升泵组",
		ProcessStage: StageInflowLift, BenchKwhPerM3: 0.10, Status: StatusUnitMonitoring,
	}
	if err := CreateUnit(db, []uint{p1.ID}, &unit); err != nil {
		t.Fatalf("创建单元失败: %v", err)
	}

	future := time.Now().UTC().Add(10 * time.Minute)
	// Engine 层拒绝未来 LoggedAt
	if err := CreatePowerLog(db, []uint{p1.ID}, &UnitPowerLog{
		PlantID: p1.ID, UnitID: unit.ID, LogNo: "LOG-FUT-1", PeriodMonth: "2026-11",
		TreatedM3: 10000, PowerKwh: 1000, LoggedAt: &future, Operator: u1.Name, OperatorUserID: u1.ID,
	}); err == nil {
		t.Fatalf("engine 应拦截未来 LoggedAt")
	}

	// Engine 层拒绝未来 ReviewedAt / ApprovedAt / LockedAt
	validLog := UnitPowerLog{
		PlantID: p1.ID, UnitID: unit.ID, LogNo: "LOG-FUT-OVER", PeriodMonth: "2026-11",
		TreatedM3: 10000, PowerKwh: 1300, Operator: u1.Name, OperatorUserID: u1.ID,
	}
	if err := CreatePowerLog(db, []uint{p1.ID}, &validLog); err != nil {
		t.Fatalf("录入超耗失败: %v", err)
	}
	if _, err := ReviewPowerLog(db, validLog.ID, []uint{p1.ID}, u2.Name, u2.ID, "归因", future); err == nil {
		t.Fatalf("engine 应拦截未来 ReviewedAt")
	}

	validPlan := PeakShiftPlan{
		PlantID: p1.ID, UnitID: unit.ID, PlanNo: "PLAN-FUT-1",
		TargetSavePct: 10, DoLowerBoundMgL: 1.8, StrategyDesc: "错峰",
		Proposer: u1.Name, ProposerUserID: u1.ID,
	}
	if err := CreatePeakShiftPlan(db, []uint{p1.ID}, &validPlan); err != nil {
		t.Fatalf("创建方案失败: %v", err)
	}
	if _, err := ApprovePeakShiftPlan(db, validPlan.ID, []uint{p1.ID}, u2.Name, u2.ID, future); err == nil {
		t.Fatalf("engine 应拦截未来 ApprovedAt")
	}

	validLock := EnergyMonthLock{
		PlantID: p1.ID, PeriodMonth: "2026-11", LockNo: "LK-FUT-1",
		Creator: u1.Name, CreatorUserID: u1.ID,
	}
	if err := CreateMonthLock(db, []uint{p1.ID}, &validLock); err != nil {
		t.Fatalf("创建月度锁失败: %v", err)
	}
	if _, err := FinalizeMonthLock(db, validLock.ID, []uint{p1.ID}, u2.Name, u2.ID, future); err == nil {
		t.Fatalf("engine 应拦截未来 LockedAt")
	}

	// HTTP 层注入伪造字段与未来时间：必须全部被 DTO 丢弃并强制覆写 LoggedAt
	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	code, res := doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/logs", map[string]any{
		"id":             9999,
		"plantId":        p1.ID,
		"unitId":         unit.ID,
		"logNo":          "LOG-FORGE-1",
		"periodMonth":    "2026-12",
		"treatedM3":      10000,
		"powerKwh":       1300, // 0.13 vs 0.10 => +30% 红牌
		"unitKwhPerM3":   0.01,
		"overPct":        -90,
		"overAlert":      false,
		"status":         StatusLogNormal,
		"operator":       "伪造操作人",
		"operatorUserId": 99999,
		"reviewer":       "伪造复核人",
		"loggedAt":       "2099-01-01T00:00:00Z",
	})
	if code != http.StatusOK {
		t.Fatalf("HTTP 录入电耗失败: %d %+v", code, res)
	}
	var forgedLog UnitPowerLog
	_ = json.Unmarshal(res.Data, &forgedLog)
	if forgedLog.ID == 9999 || forgedLog.UnitKwhPerM3 != 0.13 || forgedLog.OverPct != 30 || !forgedLog.OverAlert ||
		forgedLog.Status != StatusLogOverPending || forgedLog.Operator != u1.Name || forgedLog.OperatorUserID != u1.ID ||
		forgedLog.Reviewer != "" || forgedLog.LoggedAt == nil || forgedLog.LoggedAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("HTTP 未屏蔽伪造电耗字段: %+v", forgedLog)
	}

	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/plans", map[string]any{
		"id":              8888,
		"plantId":         p1.ID,
		"unitId":          unit.ID,
		"planNo":          "PLAN-FORGE-1",
		"targetSavePct":   15,
		"doLowerBoundMgL": 1.8,
		"strategyDesc":    "防伪造方案",
		"status":          StatusPlanEnabled,
		"approver":        "伪造审批人",
		"approverUserId":  7777,
		"proposer":        "伪造提报人",
	})
	if code != http.StatusOK {
		t.Fatalf("HTTP 创建错峰方案失败: %d %+v", code, res)
	}
	var forgedPlan PeakShiftPlan
	_ = json.Unmarshal(res.Data, &forgedPlan)
	if forgedPlan.ID == 8888 || forgedPlan.Status != StatusPlanPending || forgedPlan.Approver != "" || forgedPlan.ApproverUserID != 0 ||
		forgedPlan.Proposer != u1.Name || forgedPlan.ProposerUserID != u1.ID {
		t.Fatalf("HTTP 未屏蔽伪造方案字段: %+v", forgedPlan)
	}

	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t83-wwtp-energy/locks", map[string]any{
		"id":             7777,
		"plantId":        p1.ID,
		"periodMonth":    "2026-12",
		"lockNo":         "LK-FORGE-1",
		"totalTreatedM3": 999999,
		"totalPowerKwh":  1,
		"avgKwhPerM3":    0.0001,
		"status":         StatusLockFinalized,
		"approver":       "伪造审批人",
		"creator":        "伪造创建人",
	})
	if code != http.StatusOK {
		t.Fatalf("HTTP 创建月度定稿单失败: %d %+v", code, res)
	}
	var forgedLock EnergyMonthLock
	_ = json.Unmarshal(res.Data, &forgedLock)
	if forgedLock.ID == 7777 || forgedLock.Status != StatusLockPending || forgedLock.Approver != "" ||
		forgedLock.Creator != u1.Name || forgedLock.TotalTreatedM3 != 10000 || forgedLock.TotalPowerKwh != 1300 {
		t.Fatalf("HTTP 未屏蔽伪造定稿单字段: %+v", forgedLock)
	}
}

// 6. 并发竞态与行锁协调验证（-race）：
// (a) 并发“超耗电耗补录”与“月度定稿锁定”强一致；
// (b) 并发双签审批方案/定稿锁仅允许成功一次；
// (c) 并发创建同厂同月定稿单仅允许成功一次。
func TestConcurrencyAndRaceCoordination(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, _ := seedBase(t, db)
	scope := []uint{p1.ID}

	unit := EnergyUnit{
		PlantID: p1.ID, UnitCode: "WE-RACE-U1", UnitName: "并发测试曝气机",
		ProcessStage: StageAeration, BenchKwhPerM3: 0.16, Status: StatusUnitMonitoring,
	}
	if err := CreateUnit(db, scope, &unit); err != nil {
		t.Fatalf("建单元失败: %v", err)
	}

	// (a) 先录一条正常电耗并建定稿单，然后并发“补录红牌超耗”与“异人定稿锁定”
	if err := CreatePowerLog(db, scope, &UnitPowerLog{
		PlantID: p1.ID, UnitID: unit.ID, LogNo: "RACE-BASE-1", PeriodMonth: "2026-07",
		TreatedM3: 10000, PowerKwh: 1600, Operator: u1.Name, OperatorUserID: u1.ID,
	}); err != nil {
		t.Fatalf("录入基准电耗失败: %v", err)
	}
	lock := EnergyMonthLock{
		PlantID: p1.ID, PeriodMonth: "2026-07", LockNo: "RACE-LK-07",
		Creator: u1.Name, CreatorUserID: u1.ID,
	}
	if err := CreateMonthLock(db, scope, &lock); err != nil {
		t.Fatalf("创建月度锁失败: %v", err)
	}

	var wg sync.WaitGroup
	var logErr, lockErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		logErr = CreatePowerLog(db, scope, &UnitPowerLog{
			PlantID: p1.ID, UnitID: unit.ID, LogNo: "RACE-OVER-1", PeriodMonth: "2026-07",
			TreatedM3: 10000, PowerKwh: 2200, Operator: u1.Name, OperatorUserID: u1.ID, // +37.5% 红牌
		})
	}()
	go func() {
		defer wg.Done()
		_, lockErr = FinalizeMonthLock(db, lock.ID, scope, u2.Name, u2.ID, time.Now().UTC())
	}()
	wg.Wait()

	if logErr == nil && lockErr == nil {
		t.Fatalf("并发超耗补录与月度定稿锁定绝不可同时成功")
	}
	var finalLock EnergyMonthLock
	_ = db.First(&finalLock, lock.ID).Error
	var openCnt int64
	db.Model(&UnitPowerLog{}).Where("plant_id = ? AND period_month = ? AND status = ?", p1.ID, "2026-07", StatusLogOverPending).Count(&openCnt)
	if finalLock.Status == StatusLockFinalized && openCnt > 0 {
		t.Fatalf("一致性被破坏：月度已定稿但仍残留 %d 条未复核红牌记录", openCnt)
	}

	// (b) 并发 8 协程同时审批同一错峰方案，恰好成功 1 次
	plan := PeakShiftPlan{
		PlantID: p1.ID, UnitID: unit.ID, PlanNo: "RACE-PLAN-1",
		TargetSavePct: 16, DoLowerBoundMgL: 1.8, StrategyDesc: "并发审批测试",
		Proposer: u1.Name, ProposerUserID: u1.ID,
	}
	if err := CreatePeakShiftPlan(db, scope, &plan); err != nil {
		t.Fatalf("创建错峰方案失败: %v", err)
	}
	var approveOK int32
	wg.Add(8)
	for i := 0; i < 8; i++ {
		i := i
		go func() {
			defer wg.Done()
			if _, err := ApprovePeakShiftPlan(db, plan.ID, scope, fmt.Sprintf("审批人%d", i), uint(9000+i), time.Now().UTC()); err == nil {
				atomic.AddInt32(&approveOK, 1)
			}
		}()
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("并发审批错峰方案期望恰好成功 1 次，实际 %d 次", approveOK)
	}

	// (c) 并发 6 协程创建同厂同月定稿单，恰好成功 1 次
	var createLockOK int32
	wg.Add(6)
	for i := 0; i < 6; i++ {
		i := i
		go func() {
			defer wg.Done()
			lk := EnergyMonthLock{
				PlantID: p1.ID, PeriodMonth: "2026-06", LockNo: fmt.Sprintf("RACE-LK-06-%d", i),
				Creator: u1.Name, CreatorUserID: u1.ID,
			}
			if err := CreateMonthLock(db, scope, &lk); err == nil {
				atomic.AddInt32(&createLockOK, 1)
			}
		}()
	}
	wg.Wait()
	if createLockOK != 1 {
		t.Fatalf("并发创建同厂同月定稿单期望恰好成功 1 次，实际 %d 次", createLockOK)
	}
}

// 7. 演示数据幂等性
func TestPolishDemoDataIdempotent(t *testing.T) {
	db := openTestDB(t)
	_, _, _, _, _ = seedBase(t, db)

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("首次灌入演示数据失败: %v", err)
	}
	c1 := countAllTables(t, db)
	for i, n := range c1 {
		if n == 0 {
			t.Fatalf("首次灌入后第 %d 张演示表为空", i)
		}
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("二次灌入演示数据失败: %v", err)
	}
	c2 := countAllTables(t, db)
	if c1 != c2 {
		t.Fatalf("演示数据灌入不幂等: first=%v second=%v", c1, c2)
	}

	// 删除首厂并新增污水厂后重跑，验证按真实 p.ID 与唯一键列查重不撞 1062
	var plants []model.Plant
	if err := db.Order("id").Find(&plants).Error; err != nil || len(plants) < 2 {
		t.Fatalf("查询厂站失败: %v", err)
	}
	if err := db.Unscoped().Delete(&model.Plant{}, plants[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	org3 := model.Org{Path: "/1/833/", Code: "ORG-WE-3", Name: "城北污水厂", Type: "plant"}
	if err := db.Create(&org3).Error; err != nil {
		t.Fatal(err)
	}
	p3 := model.Plant{OrgID: org3.ID, BizType: "wwtp", Name: "城北污水处理厂", ShortName: "城北污水厂"}
	if err := db.Create(&p3).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatalf("删首厂后重跑 PolishDemoData 不应撞 1062，实际失败: %v", err)
	}
	c3 := countAllTables(t, db)
	if c3[0] != 9 {
		t.Fatalf("删首厂并新增厂站后期望累计 9 个单元，实际 %v", c3)
	}
}

// 8. T83 红队深审回归：优先403、+Inf 防归零绕过红牌、uid==0 双签 fail-closed、中文满字长放行/超长400
func TestAuditRegressions_Priority403_InfOverflow_FailClosed_RuneLen(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, _ := seedBase(t, db)

	// 1. P1-01：空 PlantIDs 传坏 JSON / 非法 ID / uid==0 全部 7 个写入口优先返回 403
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})
	badWriteCases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/biz/t83-wwtp-energy/units", `{bad-json`},
		{http.MethodPost, "/api/biz/t83-wwtp-energy/logs", `{bad-json`},
		{http.MethodPut, "/api/biz/t83-wwtp-energy/logs/bad-id/review", `{bad-json`},
		{http.MethodPost, "/api/biz/t83-wwtp-energy/plans", `{bad-json`},
		{http.MethodPut, "/api/biz/t83-wwtp-energy/plans/0/approve", `{bad-json`},
		{http.MethodPost, "/api/biz/t83-wwtp-energy/locks", `{bad-json`},
		{http.MethodPut, "/api/biz/t83-wwtp-energy/locks/abc/lock", `{bad-json`},
	}
	for _, tc := range badWriteCases {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rEmpty.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("空 PlantIDs %s %s 应最优先返回 403，实际 %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 2. P0-05：极端大数导致 +Inf 溢出必须返回 400，绝不能经 Round 静默归零绕过 15% 红牌
	tinyBenchUnit := EnergyUnit{
		PlantID: p1.ID, UnitCode: "WE-INF-U1", UnitName: "溢出测试单元",
		ProcessStage: StageAeration, BenchKwhPerM3: 0.0001, Status: StatusUnitMonitoring,
	}
	if err := CreateUnit(db, []uint{p1.ID}, &tinyBenchUnit); err != nil {
		t.Fatalf("创建极小基准单元失败: %v", err)
	}
	overflowCases := []struct {
		name      string
		treatedM3 float64
		powerKwh  float64
	}{
		{"PowerKwh=+Inf除法溢出", 0.01, 1e307},
		{"OverPct=+Inf除法溢出", 0.01, 1e305},
		{"超业务上限PowerKwh", 1000, 1e12},
		{"超业务上限TreatedM3", 1e12, 1000},
		{"NaN耗电量", 1000, math.NaN()},
		{"+Inf耗电量", 1000, math.Inf(1)},
	}
	for i, tc := range overflowCases {
		err := CreatePowerLog(db, []uint{p1.ID}, &UnitPowerLog{
			PlantID: p1.ID, UnitID: tinyBenchUnit.ID, LogNo: fmt.Sprintf("WE-INF-%d", i),
			PeriodMonth: "2026-10", TreatedM3: tc.treatedM3, PowerKwh: tc.powerKwh,
			Operator: u1.Name, OperatorUserID: u1.ID,
		})
		if err == nil {
			t.Fatalf("用例 %s 必须返回错误拦截，绝不可归零落库", tc.name)
		}
	}

	// 3. P1-03：sameActor 双侧 uid==0 fail-closed，历史脏数据（OperatorUserID==0）不得被通过
	if !sameActor(0, u2.ID, "历史人", u2.Name) || !sameActor(u2.ID, 0, u2.Name, "历史人") || !sameActor(0, 0, "甲", "乙") {
		t.Fatal("sameActor 对任一侧 uid==0 必须 fail-closed")
	}
	legacyLog := UnitPowerLog{
		PlantID: p1.ID, UnitID: tinyBenchUnit.ID, LogNo: "WE-LEGACY-0", PeriodMonth: "2026-10",
		TreatedM3: 1000, PowerKwh: 500, UnitKwhPerM3: 0.5, OverPct: 100, OverAlert: true,
		Operator: "历史导入员", OperatorUserID: 0, Status: StatusLogOverPending,
	}
	if err := db.Create(&legacyLog).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewPowerLog(db, legacyLog.ID, []uint{p1.ID}, u2.Name, u2.ID, "尝试复核脏数据", time.Now().UTC()); err == nil {
		t.Fatal("OperatorUserID==0 的历史红牌记录在双签复核时必须 fail-closed 阻断")
	}

	// 4. P1-08：中文满字长（64 / 128 汉字）放行，超长（65 / 129 汉字）返回 400
	full64 := strings.Repeat("电", 64)
	full128 := strings.Repeat("能", 128)
	over65 := strings.Repeat("电", 65)
	over129 := strings.Repeat("能", 129)

	okUnit := EnergyUnit{
		PlantID: p1.ID, UnitCode: full64, UnitName: full128,
		ProcessStage: StageAeration, BenchKwhPerM3: 0.16, Status: StatusUnitMonitoring,
	}
	if err := CreateUnit(db, []uint{p1.ID}, &okUnit); err != nil {
		t.Fatalf("64/128 中文字符应放行，实际失败: %v", err)
	}
	if err := CreateUnit(db, []uint{p1.ID}, &EnergyUnit{
		PlantID: p1.ID, UnitCode: over65, UnitName: "正常单元",
		ProcessStage: StageAeration, BenchKwhPerM3: 0.16, Status: StatusUnitMonitoring,
	}); err == nil {
		t.Fatal("65 汉字 UnitCode 必须被拒")
	}
	if err := CreateUnit(db, []uint{p1.ID}, &EnergyUnit{
		PlantID: p1.ID, UnitCode: "WE-LEN-OK", UnitName: over129,
		ProcessStage: StageAeration, BenchKwhPerM3: 0.16, Status: StatusUnitMonitoring,
	}); err == nil {
		t.Fatal("129 汉字 UnitName 必须被拒")
	}
	if err := CreatePowerLog(db, []uint{p1.ID}, &UnitPowerLog{
		PlantID: p1.ID, UnitID: okUnit.ID, LogNo: full64, PeriodMonth: "2026-10",
		TreatedM3: 1000, PowerKwh: 160, Operator: u1.Name, OperatorUserID: u1.ID,
	}); err != nil {
		t.Fatalf("64 汉字 LogNo 应放行，实际失败: %v", err)
	}
	if err := CreatePowerLog(db, []uint{p1.ID}, &UnitPowerLog{
		PlantID: p1.ID, UnitID: okUnit.ID, LogNo: over65, PeriodMonth: "2026-10",
		TreatedM3: 1000, PowerKwh: 160, Operator: u1.Name, OperatorUserID: u1.ID,
	}); err == nil {
		t.Fatal("65 汉字 LogNo 必须被拒")
	}
}

func countAllTables(t *testing.T, db *gorm.DB) [4]int64 {
	t.Helper()
	var c [4]int64
	db.Model(&EnergyUnit{}).Count(&c[0])
	db.Model(&UnitPowerLog{}).Count(&c[1])
	db.Model(&PeakShiftPlan{}).Count(&c[2])
	db.Model(&EnergyMonthLock{}).Count(&c[3])
	return c
}
