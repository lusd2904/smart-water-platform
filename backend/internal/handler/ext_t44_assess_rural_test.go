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
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t44AssessTestEnvCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
}

func t44AssessTestEnv(t *testing.T, withEvidenceTables bool) *t44AssessTestEnvCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t44assess_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		&BizContract{}, &BizAssessIndicator{}, &BizAssessScore{}, &BizAssessItem{},
	)
	if withEvidenceTables {
		models = append(models,
			&T41LimsSample{}, &T41LimsWorksheet{},
			&T42EamSpecialLock{},
			&T43DataQualityLock{},
			&T42HotlineTicket{},
			&T41OpsHandover{},
			&DrRuralFault{},
		)
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北污水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南水厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北污水厂", ShortName: "城北厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhangsan", Name: "张三", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "lisi", Name: "李四", RoleID: 1, OrgID: 1})

	ctx := &t44AssessTestEnvCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	ctx.h.registerT44AssessRural(api)
	return ctx
}

func t44AssessTestDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func TestT44AssessDeductionAutoEvidenceAndPaidLock(t *testing.T) {
	ctx := t44AssessTestEnv(t, true)
	db := ctx.h.DB

	ct := BizContract{
		Code:     "HT-T44-001",
		Name:     "城南厂全厂运维外委合同",
		PlantID:  1,
		OrgPath:  "/1/2/",
		Vendor:   "江苏清源环境运营有限公司",
		StartDay: "2026-01-01",
		EndDay:   "2026-12-31",
		Amount:   120, // 120 万元 / 12 个月 = 100000 元/月
		Status:   "active",
	}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatal(err)
	}

	now := bizNow()
	month := now.Format("2006-01")
	monthStart := time.Date(now.Year(), now.Month(), 1, 8, 0, 0, 0, bizLoc)
	duePast := monthStart.Add(-2 * time.Hour)
	if duePast.Month() != now.Month() {
		duePast = monthStart.Add(1 * time.Hour)
	}

	// 写入 6 大跨模块客观违约证据：3 + 5 + 4 + 2 + 2 + 1 = 17 分
	if err := db.Create(&T41LimsSample{
		Barcode: "LIMS-EX-01", PlantID: 1, SampleType: "finished", PointName: "出厂水口",
		SampledAt: &monthStart, Status: "exceeded",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T42EamSpecialLock{
		LockCode: "SPEC-LOCK-01", PlantID: 1, EquipName: "行车起重机", WorkArea: "污泥间",
		NextInspectAt: monthStart, LockReason: "定检超期锁票", Status: "locked", TriggeredAt: monthStart,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T43DataQualityLock{
		PlantID: 1, Month: month, CompositeScore: 78.0, ThresholdScore: 85.0,
		OpenSevereCount: 1, Status: "locked", LockReason: "月度质检未达标",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T42HotlineTicket{
		TicketCode: "HOT-SUP-01", PlantID: 1, Category: "水质异味", SatisfyScore: 2, Status: "supervising",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WorkOrder{
		Code: "WO-OVER-01", PlantID: 1, OrgPath: "/1/2/", Type: "维修", Title: "加药泵超期未修",
		Status: "processing", DueAt: &duePast,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T41OpsHandover{
		PlantID: 1, ShiftDate: monthStart.Format("2006-01-02"), ShiftName: "早班",
		HandoverFrom: "王一", HandoverTo: "赵二", Status: "pending", ConfirmedAt: nil,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 验证合同下拉查询
	code, ctRes := t44AssessTestDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t44-assess/contracts", nil)
	if code != http.StatusOK {
		t.Fatalf("查询合同失败: %d %v", code, ctRes)
	}
	if len(ctRes["data"].(map[string]any)["list"].([]any)) == 0 {
		t.Fatalf("应返回至少 1 个外委合同")
	}

	// 1. 触发自动取证扣款算式
	code, calcRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/calculate", map[string]any{
		"contractId": ct.ID,
		"month":      month,
	})
	if code != http.StatusOK {
		t.Fatalf("自动取证测算失败: %d %v", code, calcRes)
	}
	ded := calcRes["data"].(map[string]any)["deduction"].(map[string]any)
	pts := ded["totalDeductPoints"].(float64)
	if math.Abs(pts-17.0) > 0.01 {
		t.Fatalf("期望 6 项累计扣 17 分，实际 %v", pts)
	}
	// 100000 * (10*0.005 + 7*0.008) = 100000 * 0.106 = 10600 元
	dedYuan := ded["deductionYuan"].(float64)
	if math.Abs(dedYuan-10600.0) > 0.01 {
		t.Fatalf("期望阶梯应扣 10600 元，实际 %v", dedYuan)
	}
	payYuan := ded["payableYuan"].(float64)
	if math.Abs(payYuan-89400.0) > 0.01 {
		t.Fatalf("期望应付 89400 元，实际 %v", payYuan)
	}
	idStr := strconv.FormatInt(int64(ded["id"].(float64)), 10)

	// 2. 提交 -> 异人审批 -> 付款锁账
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/submit", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("提交审批失败: %d", code)
	}
	ctx.userID = 11 // 切换为李四审批
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/approve", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("异人审批失败: %d", code)
	}
	code, payRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/pay", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("付款锁账失败: %d %v", code, payRes)
	}
	if payRes["data"].(map[string]any)["status"] != "paid" {
		t.Fatalf("期望进入 paid 状态，实际 %v", payRes["data"])
	}

	// 3. paid 状态防篡改拦截：禁止重算与申诉
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/calculate", map[string]any{
		"contractId": ct.ID,
		"month":      month,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("paid 后重算必须返 HTTP 400，实际 %d", code)
	}
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/appeal", map[string]any{
		"appealNote":       "付款后尝试补申诉",
		"appealAdjustYuan": 100,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("paid 后申诉必须返 HTTP 400，实际 %d", code)
	}
}

func TestT44AssessDeductionAppealAndSamePersonGate(t *testing.T) {
	// 故意不创建外围取证表，同时验证缺表容错（HasTable 防错）
	ctx := t44AssessTestEnv(t, false)
	db := ctx.h.DB

	ct := BizContract{
		Code: "HT-T44-002", Name: "仪表维保合同", PlantID: 1, OrgPath: "/1/2/",
		Vendor: "科仪公司", StartDay: "2026-01-01", EndDay: "2026-12-31", Amount: 60, Status: "active",
	}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatal(err)
	}

	month := bizNow().Format("2006-01")
	code, calcRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/calculate", map[string]any{
		"contractId":         ct.ID,
		"month":              month,
		"monthlyBaseFeeYuan": 50000,
	})
	if code != http.StatusOK {
		t.Fatalf("缺表容错测算失败: %d %v", code, calcRes)
	}
	dedID := uint(calcRes["data"].(map[string]any)["deduction"].(map[string]any)["id"].(float64))
	// 人为注入 4000 元应扣额，测试超 50% 申诉门禁
	db.Model(&T44ContractDeduction{}).Where("id = ?", dedID).Updates(map[string]any{
		"deduction_yuan": 4000,
		"payable_yuan":   46000,
	})
	idStr := strconv.FormatUint(uint64(dedID), 10)

	// 硬门禁 1：未填 appealNote 拦截 400
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/appeal", map[string]any{
		"appealAdjustYuan": 1000,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺少 appealNote 必须返 400，实际 %d", code)
	}

	// 硬门禁 1：调减 > 50% (2500 > 2000) 且无 approvalDocNo 必须返 400
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/appeal", map[string]any{
		"appealNote":       "申请大幅调减",
		"appealAdjustYuan": 2500,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超 50%% 调减无集团批文号必须返 400，实际 %d", code)
	}

	// 补齐集团批文号后申诉成功
	code, appRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/appeal", map[string]any{
		"appealNote":       "集团专题会同意调减",
		"appealAdjustYuan": 2500,
		"approvalDocNo":    "JT-KH-2026-019",
	})
	if code != http.StatusOK {
		t.Fatalf("补齐批文号申诉应成功: %d %v", code, appRes)
	}
	if math.Abs(appRes["data"].(map[string]any)["payableYuan"].(float64)-48500.0) > 0.01 {
		t.Fatalf("期望申诉后应付 48500，实际 %v", appRes["data"])
	}

	// 硬门禁 3 跳步拦截：未提交/未审批直接付款返 400
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/pay", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("draft 直接付款必须返 400，实际 %d", code)
	}

	// 张三提交审批
	ctx.userID = 10
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/submit", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("提交失败: %d", code)
	}

	// 硬门禁 2：张三同人自审自批必须返 400
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/approve", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同人自审自批必须返 HTTP 400，实际 %d", code)
	}

	// 切换李四异人审批放行
	ctx.userID = 11
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/deductions/"+idStr+"/approve", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("异人审批应成功: %d", code)
	}
}

func TestT44AssessRuralThreeRatesAndSubsidyIssueGate(t *testing.T) {
	ctx := t44AssessTestEnv(t, true)
	db := ctx.h.DB

	// 写入 1 条未修复农村故障（dr_rural_faults）
	if err := db.Create(&DrRuralFault{
		PlantID: 1, StationID: 1, Vendor: "苏水运维", Kind: "提升泵故障", ReportedAt: bizNow(), FixedAt: nil,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 新建低达标农污站（水质达标率 80% < 85%，运行率 88% < 90%）
	code, facRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/rural/facilities", map[string]any{
		"plantId":                1,
		"townName":               "光福镇",
		"villageName":            "冲山村农污站",
		"category":               "农村污水",
		"scaleType":              "分散微动力",
		"keeperName":             "钱师傅",
		"keeperPhone":            "13900001111",
		"runRatePct":             88.0,
		"qualityPassPct":         80.0,
		"inspectCoverPct":        85.0,
		"feeCollectRatePct":      80.0,
		"monthlySubsidyBaseYuan": 10000,
	})
	if code != http.StatusOK {
		t.Fatalf("新建农污站台账失败: %d %v", code, facRes)
	}
	fac := facRes["data"].(map[string]any)
	facID := uint(fac["id"].(float64))
	if fac["status"] != "rectifying" {
		t.Fatalf("低达标站点应自动标记 rectifying，实际 %v", fac["status"])
	}

	// 2. 核算月度补贴：三项触发条件全部命中 -> 30% 核减，实发 7000 元
	month := bizNow().Format("2006-01")
	code, subRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/rural/subsidies/calculate", map[string]any{
		"facilityId": facID,
		"month":      month,
	})
	if code != http.StatusOK {
		t.Fatalf("核算农村补贴失败: %d %v", code, subRes)
	}
	sub := subRes["data"].(map[string]any)
	penalty := sub["penaltyRatioPct"].(float64)
	if penalty < 20 || penalty > 30 {
		t.Fatalf("低达标+未闭环故障核减率应在 20%%~30%% 之间，实际 %v", penalty)
	}
	if math.Abs(sub["finalPayYuan"].(float64)-7000.0) > 0.01 {
		t.Fatalf("期望核减 30%% 后实发 7000 元，实际 %v", sub["finalPayYuan"])
	}
	subIDStr := strconv.FormatInt(int64(sub["id"].(float64)), 10)

	// 3. 硬门禁 4：未经核验验收直接发放必须返 HTTP 400
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/rural/subsidies/"+subIDStr+"/issue", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("未核验直接发放补贴必须返 HTTP 400，实际 %d", code)
	}

	// 4. 现场核验后再发放成功，重复发放返 400
	code, verRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/rural/subsidies/"+subIDStr+"/verify", map[string]any{})
	if code != http.StatusOK || !verRes["data"].(map[string]any)["verified"].(bool) {
		t.Fatalf("现场核验验收失败: %d %v", code, verRes)
	}
	code, issRes := t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/rural/subsidies/"+subIDStr+"/issue", map[string]any{})
	if code != http.StatusOK || issRes["data"].(map[string]any)["status"] != "issued" {
		t.Fatalf("核验后发放补贴失败: %d %v", code, issRes)
	}
	code, _ = t44AssessTestDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t44-assess/rural/subsidies/"+subIDStr+"/issue", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("已发放补贴重复发放必须返 HTTP 400，实际 %d", code)
	}
}

func TestT44AssessDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	if err := PolishT44AssessRuralDemoData(nil); err != nil {
		t.Fatalf("nil DB 应返回 nil: %v", err)
	}

	// 1. 无 plants 表的完全空库：必须返回 nil 且不创建任何表
	emptyDB, err := gorm.Open(sqlite.Open("file:t44assess_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT44AssessRuralDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行应返回 nil: %v", err)
	}
	for _, tbl := range []string{"t44_contract_deductions", "t44_rural_facilities", "t44_rural_subsidies"} {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效，不应创建表 %s", tbl)
		}
	}

	// 2. 有 plants 表但 0 行厂站：同样不建表
	zeroDB, err := gorm.Open(sqlite.Open("file:t44assess_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT44AssessRuralDemoData(zeroDB); err != nil {
		t.Fatalf("0 行 plants 应返回 nil: %v", err)
	}
	for _, tbl := range []string{"t44_contract_deductions", "t44_rural_facilities", "t44_rural_subsidies"} {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("0 厂站守卫失效，不应创建表 %s", tbl)
		}
	}

	// 3. 有厂站库连续执行 2 次，验证数量与幂等性
	ctx := t44AssessTestEnv(t, false)
	if err := PolishT44AssessRuralDemoData(ctx.h.DB); err != nil {
		t.Fatalf("首次 PolishT44AssessRuralDemoData 失败: %v", err)
	}
	counts := func() (int64, int64, int64) {
		var c1, c2, c3 int64
		ctx.h.DB.Model(&T44ContractDeduction{}).Count(&c1)
		ctx.h.DB.Model(&T44RuralFacility{}).Count(&c2)
		ctx.h.DB.Model(&T44RuralSubsidy{}).Count(&c3)
		return c1, c2, c3
	}
	c1, c2, c3 := counts()
	if c1 != 3 || c2 != 4 || c3 != 3 {
		t.Fatalf("期望生成 (3, 4, 3) 条演示数据，实际 (%d, %d, %d)", c1, c2, c3)
	}
	if err := PolishT44AssessRuralDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次 PolishT44AssessRuralDemoData 失败: %v", err)
	}
	n1, n2, n3 := counts()
	if n1 != c1 || n2 != c2 || n3 != c3 {
		t.Fatalf("PolishT44AssessRuralDemoData 非幂等：(%d,%d,%d) -> (%d,%d,%d)", c1, c2, c3, n1, n2, n3)
	}
}
