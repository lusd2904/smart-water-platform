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

type t48BudSafTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t48BudSafTestEnv(t *testing.T) *t48BudSafTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t48budsaf_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "lin_xf", Name: "林晓峰", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "zhou_mh", Name: "周明辉", RoleID: 1, OrgID: 3})

	ctx := &t48BudSafTestCtx{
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
	ctx.h.registerT48BudgetSafety(api)
	return ctx
}

func t48BudSafDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t48BudSafMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	idFloat, ok := m["id"].(float64)
	if !ok || idFloat <= 0 {
		t.Fatalf("期望有效 id 字段，实际: %v", m)
	}
	return strconv.Itoa(int(idFloat))
}

func t48BudSafApprox(a, b float64) bool {
	return math.Abs(a-b) < 0.01
}

func TestT48BudSafBudgetGatesAndAlertSwitch(t *testing.T) {
	ctx := t48BudSafTestEnv(t)

	// 1. 预算金额 <= 0 拦 400
	code, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/budgets", map[string]any{
		"plantId": 1, "budgetYear": 2026, "costCenter": "污水运营", "category": "电费", "annualBudgetWan": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("年度预算为 0 必须返 400，实际 %d", code)
	}

	// 2. 创建绿灯预算（50%）
	code, res := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/budgets", map[string]any{
		"plantId":         1,
		"budgetYear":      2026,
		"costCenter":      "污水运营",
		"category":        "电费",
		"annualBudgetWan": 100,
		"executedWan":     40,
		"committedWan":    10,
		"ownerName":       "陈志远",
	})
	if code != http.StatusOK {
		t.Fatalf("创建预算失败: %d %v", code, res)
	}
	d := res["data"].(map[string]any)
	id := t48BudSafMustID(t, d)
	if d["alertLevel"] != "green" || !t48BudSafApprox(d["execRatePct"].(float64), 50) {
		t.Fatalf("期望 green/50%%，实际 %v/%v", d["alertLevel"], d["execRatePct"])
	}

	// 3. 录入发生额 40 -> 90% 切换黄灯
	code, res = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/budgets/"+id+"/expense", map[string]any{
		"executedDeltaWan": 40,
		"note":             "迎峰度夏电费结算",
	})
	if code != http.StatusOK {
		t.Fatalf("录入发生额失败: %d %v", code, res)
	}
	d = res["data"].(map[string]any)
	if d["alertLevel"] != "yellow" || !t48BudSafApprox(d["execRatePct"].(float64), 90) {
		t.Fatalf("期望 yellow/90%%，实际 %v/%v", d["alertLevel"], d["execRatePct"])
	}

	// 4. 再录入 15 -> 105% 红灯但未填超支原因拦 400
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/budgets/"+id+"/expense", map[string]any{
		"executedDeltaWan": 15,
		"note":             "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超 100%% 未填超支原因必须返 400，实际 %d", code)
	}

	// 5. 补充超支原因后放行并切换红灯
	code, res = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/budgets/"+id+"/expense", map[string]any{
		"executedDeltaWan": 15,
		"note":             "极端高温负荷激增导致鼓风机超发",
	})
	if code != http.StatusOK {
		t.Fatalf("带超支原因录入失败: %d %v", code, res)
	}
	d = res["data"].(map[string]any)
	if d["alertLevel"] != "red" || !t48BudSafApprox(d["execRatePct"].(float64), 105) {
		t.Fatalf("期望 red/105%%，实际 %v/%v", d["alertLevel"], d["execRatePct"])
	}

	// 6. 锁定后禁止再 PUT 或录入
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t48-budget-safety/budgets/"+id, map[string]any{
		"status": "locked",
	})
	if code != http.StatusOK {
		t.Fatalf("锁定预算失败: %d", code)
	}
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t48-budget-safety/budgets/"+id, map[string]any{
		"annualBudgetWan": 200,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已锁定预算 PUT 必须返 400，实际 %d", code)
	}

	// 7. 跨厂越权 403
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-budget-safety/budgets?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂查询预算必须返 403，实际 %d", code)
	}
}

func TestT48BudSafUnitWaterCostFormulaAndLock(t *testing.T) {
	ctx := t48BudSafTestEnv(t)

	// 1. 水量为 0 或分项为负拦 400
	code, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/unit-costs", map[string]any{
		"plantId": 1, "period": "2026-12", "plantType": "wwtp", "volumeWanM3": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("水量为 0 必须返 400，实际 %d", code)
	}
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/unit-costs", map[string]any{
		"plantId": 1, "period": "2026-12", "plantType": "wwtp", "volumeWanM3": 100, "powerCostWan": -1,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("负成本分项必须返 400，实际 %d", code)
	}

	// 2. 新建并校验六维汇总与吨水单价（总计 200 万 / 200 万m³ = 1.00 元/m³）
	code, res := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/unit-costs", map[string]any{
		"plantId":            1,
		"period":             "2026-12",
		"plantType":          "wwtp",
		"volumeWanM3":        200,
		"powerCostWan":       50,
		"chemCostWan":        30,
		"laborCostWan":       40,
		"maintCostWan":       20,
		"sludgeOrRawCostWan": 25,
		"deprecAdminCostWan": 35,
		"benchmarkYuan":      0.8,
	})
	if code != http.StatusOK {
		t.Fatalf("创建吨水成本失败: %d %v", code, res)
	}
	d := res["data"].(map[string]any)
	id := t48BudSafMustID(t, d)
	if !t48BudSafApprox(d["totalCostWan"].(float64), 200) ||
		!t48BudSafApprox(d["unitCostYuan"].(float64), 1.0) ||
		!t48BudSafApprox(d["variancePct"].(float64), 25.0) {
		t.Fatalf("六维汇总算式不符: %v", d)
	}

	// 3. 核定确认后禁止 PUT 修改
	code, res = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/unit-costs/"+id+"/confirm", map[string]any{})
	if code != http.StatusOK || res["data"].(map[string]any)["status"] != "confirmed" {
		t.Fatalf("核定确认失败: %d %v", code, res)
	}
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPut, "/api/biz/t48-budget-safety/unit-costs/"+id, map[string]any{
		"powerCostWan": 10,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已核定核算单 PUT 必须返 400，实际 %d", code)
	}
}

func TestT48BudSafArAgingBadDebtAndCollect(t *testing.T) {
	ctx := t48BudSafTestEnv(t)

	// 1. 验证 5 档账龄坏账计提比例
	cases := []struct {
		days   int
		bucket string
		rate   float64
	}{
		{15, "0-30", 0},
		{60, "31-90", 2},
		{120, "91-180", 5},
		{240, "181-365", 20},
		{400, "365+", 50},
	}
	var lastID string
	for i, tc := range cases {
		code, res := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/ar-ledgers", map[string]any{
			"ledgerCode":    "AR-T48-" + strconv.Itoa(i+1),
			"plantId":       1,
			"customerName":  "苏州客户" + strconv.Itoa(i+1),
			"customerType":  "industrial",
			"period":        "2026-10",
			"receivableWan": 100,
			"collectedWan":  0,
			"overdueDays":   tc.days,
		})
		if code != http.StatusOK {
			t.Fatalf("创建应收失败(%d): %d %v", tc.days, code, res)
		}
		d := res["data"].(map[string]any)
		if d["agingBucket"] != tc.bucket || !t48BudSafApprox(d["badDebtRatePct"].(float64), tc.rate) || !t48BudSafApprox(d["badDebtProvisionWan"].(float64), tc.rate) {
			t.Fatalf("账龄/坏账计提不符(%d天): %v", tc.days, d)
		}
		lastID = t48BudSafMustID(t, d)
	}

	// 2. 催收缺 note 拦 400
	code, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/ar-ledgers/"+lastID+"/dunning", map[string]any{
		"dunningStatus": "escalated",
		"note":          "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("催收缺 note 必须返 400，实际 %d", code)
	}

	// 3. 回款超额或 <=0 拦 400
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/ar-ledgers/"+lastID+"/collect", map[string]any{
		"amountWan": 101,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超额回款必须返 400，实际 %d", code)
	}

	// 4. 分次还清 -> 自动置 settled、逾期天数清零、坏账准备归零
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/ar-ledgers/"+lastID+"/collect", map[string]any{
		"amountWan": 40,
		"note":      "首期转账到账",
	})
	if code != http.StatusOK {
		t.Fatalf("部分回款失败: %d", code)
	}
	code, res := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/ar-ledgers/"+lastID+"/collect", map[string]any{
		"amountWan": 60,
		"note":      "尾款结清",
	})
	if code != http.StatusOK {
		t.Fatalf("结清回款失败: %d %v", code, res)
	}
	d := res["data"].(map[string]any)
	if d["dunningStatus"] != "settled" || int(d["overdueDays"].(float64)) != 0 ||
		!t48BudSafApprox(d["outstandingWan"].(float64), 0) || !t48BudSafApprox(d["badDebtProvisionWan"].(float64), 0) {
		t.Fatalf("清零后应自动 settled/0天/0坏账，实际 %v", d)
	}
}

func TestT48BudSafTwoTicketsHardGatesAndLifecycle(t *testing.T) {
	ctx := t48BudSafTestEnv(t)

	// 1. 倒闸操作票缺监护人拦 400
	code, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets", map[string]any{
		"plantId": 1, "ticketType": "switch_op", "substationName": "10kV 配电室",
		"voltageLevel": "10kV", "workContent": "倒闸切换", "leaderName": "王海涛",
		"switchStepsJson": `[{"seq":1,"step":"断开断路器","done":false},{"seq":2,"step":"验电接地","done":false}]`,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("倒闸票缺监护人必须返 400，实际 %d", code)
	}

	// 2. 倒闸操作票步骤不足 2 步拦 400
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets", map[string]any{
		"plantId": 1, "ticketType": "switch_op", "substationName": "10kV 配电室",
		"voltageLevel": "10kV", "workContent": "倒闸切换", "leaderName": "王海涛", "guardianName": "沈建国",
		"switchStepsJson": `[{"seq":1,"step":"仅一步","done":false}]`,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("倒闸票步骤不足 2 步必须返 400，实际 %d", code)
	}

	// 3. 第一种工作票：签发人=负责人拦 400
	code, res := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets", map[string]any{
		"plantId": 1, "ticketType": "work_first", "substationName": "10kV 总配电室",
		"voltageLevel": "10kV", "workContent": "更换互感器", "safetyMeasures": "停电验电接地",
		"issuerName": "王海涛", "leaderName": "王海涛",
	})
	if code != http.StatusOK {
		t.Fatalf("创建第一种工作票草稿失败: %d %v", code, res)
	}
	w1ID := t48BudSafMustID(t, res["data"].(map[string]any))

	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+w1ID+"/issue", map[string]any{
		"issuerName": "王海涛", "leaderName": "王海涛",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("签发人=负责人必须返 400，实际 %d", code)
	}

	// 4. 异人签发 -> 缺接地确认许可拦 400 -> 勾选接地确认许可成功 -> 关闭成功
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+w1ID+"/issue", map[string]any{
		"issuerName": "周明辉", "leaderName": "王海涛", "safetyMeasures": "全停、验电、挂接接地线、挂标示牌",
	})
	if code != http.StatusOK {
		t.Fatalf("第一种工作票签发失败: %d", code)
	}
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+w1ID+"/permit", map[string]any{
		"permitterName": "林晓峰", "groundConfirmed": false,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("第一种工作票缺接地确认必须返 400，实际 %d", code)
	}
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+w1ID+"/permit", map[string]any{
		"permitterName": "林晓峰", "groundConfirmed": true,
	})
	if code != http.StatusOK {
		t.Fatalf("第一种工作票许可失败: %d", code)
	}
	code, woRes := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+w1ID+"/create-wo", map[string]any{})
	if code != http.StatusOK || woRes["data"].(map[string]any)["ticket"].(map[string]any)["workOrderCode"] == "" {
		t.Fatalf("电气两票联动生成工单失败: %d %v", code, woRes)
	}
	code, closeRes := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+w1ID+"/close", map[string]any{
		"closeNote": "检修完毕，拆除接地线并恢复送电正常",
	})
	if code != http.StatusOK || closeRes["data"].(map[string]any)["status"] != "closed" {
		t.Fatalf("工作票终结失败: %d %v", code, closeRes)
	}

	// 5. 倒闸操作票全流程：未完成全部步骤禁止关闭
	code, res = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets", map[string]any{
		"plantId": 1, "ticketType": "switch_op", "substationName": "鼓风机高压室",
		"voltageLevel": "10kV", "workContent": "1# 风机转检修", "safetyMeasures": "唱票复诵与绝缘防护",
		"issuerName": "周明辉", "leaderName": "王海涛", "guardianName": "沈建国",
		"switchStepsJson": `[{"seq":1,"step":"断开断路器","done":true},{"seq":2,"step":"验电接地","done":false}]`,
	})
	if code != http.StatusOK {
		t.Fatalf("创建倒闸票失败: %d %v", code, res)
	}
	swID := t48BudSafMustID(t, res["data"].(map[string]any))
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+swID+"/issue", map[string]any{}); c != http.StatusOK {
		t.Fatalf("倒闸票签发失败: %d", c)
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+swID+"/permit", map[string]any{"permitterName": "林晓峰", "groundConfirmed": true}); c != http.StatusOK {
		t.Fatalf("倒闸票许可失败: %d", c)
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+swID+"/close", map[string]any{"closeNote": "尝试未勾选全步关闭"}); c != http.StatusBadRequest {
		t.Fatalf("倒闸票未勾选全部步骤关闭必须返 400，实际 %d", c)
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/two-tickets/"+swID+"/close", map[string]any{
		"closeNote":       "全部操作步骤复核无误",
		"switchStepsJson": `[{"seq":1,"step":"断开断路器","done":true},{"seq":2,"step":"验电接地","done":true}]`,
	}); c != http.StatusOK {
		t.Fatalf("倒闸票全步完成后关闭失败: %d", c)
	}
}

func TestT48BudSafEmergencyDrillFiveStageLoop(t *testing.T) {
	ctx := t48BudSafTestEnv(t)

	// 1. 参演人数 <= 0 拦 400
	code, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills", map[string]any{
		"plantId": 1, "planTitle": "防汛演练", "scenario": "flood", "drillMode": "practical",
		"commanderName": "陈志远", "participantCount": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("参演人数为 0 必须返 400，实际 %d", code)
	}

	// 2. 新建 planned
	code, res := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills", map[string]any{
		"plantId": 1, "planTitle": "防汛排涝实战演练", "scenario": "flood", "drillMode": "practical",
		"plannedDate": "2026-12-28", "commanderName": "陈志远", "participantCount": 20,
	})
	if code != http.StatusOK {
		t.Fatalf("新建演练失败: %d %v", code, res)
	}
	id := t48BudSafMustID(t, res["data"].(map[string]any))

	// 3. 跳步拦 400
	code, _ = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{
		"targetStage": "executed",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跳步推进必须返 400，实际 %d", code)
	}

	// 4. planned -> briefed -> executed
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{"targetStage": "briefed"}); c != http.StatusOK {
		t.Fatalf("推进 briefed 失败: %d", c)
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{"targetStage": "executed", "responseMinutes": 10.5}); c != http.StatusOK {
		t.Fatalf("推进 executed 失败: %d", c)
	}

	// 5. 评估缺分或问题拦 400
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{"targetStage": "evaluated", "issuesFound": "无问题"}); c != http.StatusBadRequest {
		t.Fatalf("评估缺分必须返 400，实际 %d", c)
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{"targetStage": "evaluated", "score": 88, "issuesFound": "   "}); c != http.StatusBadRequest {
		t.Fatalf("评估缺问题清单必须返 400，实际 %d", c)
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{"targetStage": "evaluated", "score": 88, "issuesFound": "防汛沙袋搬运路径照明偏暗"}); c != http.StatusOK {
		t.Fatalf("合法评估推进失败: %d", c)
	}

	// 6. 改进缺措施/复核说明拦 400
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{"targetStage": "improved", "improveActions": "补装照明"}); c != http.StatusBadRequest {
		t.Fatalf("改进缺 verifyNote 必须返 400，实际 %d", c)
	}
	code, res = t48BudSafDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-budget-safety/drills/"+id+"/advance", map[string]any{
		"targetStage":    "improved",
		"improveActions": "新增防爆投光灯 4 盏",
		"verifyNote":     "已完成现场安装与夜间亮度复核",
	})
	if code != http.StatusOK || res["data"].(map[string]any)["stage"] != "improved" {
		t.Fatalf("完成改进闭环失败: %d %v", code, res)
	}
}

func TestT48BudSafOverviewCrossPlantAndDemoIdempotency(t *testing.T) {
	if err := PolishT48BudgetSafetyDemoData(nil); err != nil {
		t.Fatalf("nil DB 应返回 nil: %v", err)
	}

	tables := []string{
		"t48_annual_budgets",
		"t48_unit_water_costs",
		"t48_ar_aging_ledgers",
		"t48_electric_two_tickets",
		"t48_emergency_drills",
	}

	// 1. 无 plants 表空库不建表
	emptyDB, err := gorm.Open(sqlite.Open("file:t48budsaf_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT48BudgetSafetyDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行应返回 nil: %v", err)
	}
	for _, tbl := range tables {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效，不应建表 %s", tbl)
		}
	}

	// 2. 有 plants 表但 0 行不建表
	zeroDB, err := gorm.Open(sqlite.Open("file:t48budsaf_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT48BudgetSafetyDemoData(zeroDB); err != nil {
		t.Fatalf("0 厂站库执行应返回 nil: %v", err)
	}
	for _, tbl := range tables {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("0 厂站守卫失效，不应建表 %s", tbl)
		}
	}

	// 3. 有厂站库重复执行幂等 + 总览字段完整 + 跨厂 403
	ctx := t48BudSafTestEnv(t)
	counts := func() [5]int64 {
		var c [5]int64
		ctx.h.DB.Model(&T48AnnualBudget{}).Count(&c[0])
		ctx.h.DB.Model(&T48UnitWaterCost{}).Count(&c[1])
		ctx.h.DB.Model(&T48ArAgingLedger{}).Count(&c[2])
		ctx.h.DB.Model(&T48ElectricTwoTicket{}).Count(&c[3])
		ctx.h.DB.Model(&T48EmergencyDrill{}).Count(&c[4])
		return c
	}
	c1 := counts()
	expect := [5]int64{6, 4, 6, 4, 5}
	if c1 != expect {
		t.Fatalf("期望演示数据条数 %v，实际 %v", expect, c1)
	}
	if err := PolishT48BudgetSafetyDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次执行失败: %v", err)
	}
	if c2 := counts(); c2 != c1 {
		t.Fatalf("非幂等: %v -> %v", c1, c2)
	}

	code, res := t48BudSafDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-budget-safety/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("总览查询失败: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	for _, key := range []string{"budget", "unitCost", "ar", "tickets", "drills", "charts"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("总览缺少字段 %s", key)
		}
	}
	if c, _ := t48BudSafDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-budget-safety/overview?plantId=2", nil); c != http.StatusForbidden {
		t.Fatalf("跨厂总览必须返 403，实际 %d", c)
	}
}
