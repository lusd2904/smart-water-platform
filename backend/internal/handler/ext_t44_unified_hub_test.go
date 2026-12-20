package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t44HubTestSeq atomic.Int64

func t44HubTestOpenDB(t *testing.T, migrateBizBase bool) (*gorm.DB, *H) {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	name += "_" + strconv.FormatInt(t44HubTestSeq.Add(1), 10)
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存数据库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层数据库连接失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if migrateBizBase {
		if err := db.AutoMigrate(
			&model.Org{},
			&model.Plant{},
			&model.User{},
			&model.Role{},
			&BizRolePerm{},
			&BizAuditLog{},
		); err != nil {
			t.Fatalf("初始化基础表失败: %v", err)
		}
	}
	return db, &H{DB: db}
}

func t44HubTestMigrateTenTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(
		&T41LimsSample{},
		&T41HsePermit{},
		&T41OpsHandover{},
		&T41SludgeManifest{},
		&T41HydroDispatchOrder{},
		&T41HydroMountainAlert{},
		&T41SupplyBurstValve{},
		&T42CisMeterReading{},
		&T42HotlineTicket{},
		&T42EamOverhaul{},
		&T42EamSpecialLock{},
		&T43DataQualityLock{},
		&T43AiProposal{},
	); err != nil {
		t.Fatalf("迁移 T41-T43 专业业务表失败: %v", err)
	}
}

func t44HubTestRouter(h *H, userID uint, role, rootPath string, org model.Org, plantIDs []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   userID,
			Role:     role,
			RootPath: rootPath,
			Org:      org,
			PlantIDs: plantIDs,
		})
		c.Next()
	})
	h.registerT44UnifiedHub(r.Group("/api"))
	return r
}

func t44HubTestGet(r http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, bytes.NewReader(nil))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func t44HubTestDecode(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("预期 HTTP 200，实际=%d body=%s", w.Code, w.Body.String())
	}
	var wrap struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wrap); err != nil {
		t.Fatalf("响应非合法 JSON: %v body=%s", err, w.Body.String())
	}
	if wrap.Code != 0 {
		t.Fatalf("接口业务返回错误 code=%d msg=%s", wrap.Code, wrap.Msg)
	}
	if dst != nil && len(wrap.Data) > 0 {
		if err := json.Unmarshal(wrap.Data, dst); err != nil {
			t.Fatalf("解析响应 data 失败: %v raw=%s", err, string(wrap.Data))
		}
	}
}

func t44HubTestSeedOrgAndPlants(t *testing.T, db *gorm.DB) (model.Org, model.Org, model.Org) {
	t.Helper()
	groupOrg := model.Org{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "水务集团", Type: "group"}
	plant1Org := model.Org{Base: model.Base{ID: 2}, ParentID: 1, Path: "/1/2/", Code: "P1", Name: "城南水厂组织", Type: "plant"}
	plant2Org := model.Org{Base: model.Base{ID: 3}, ParentID: 1, Path: "/1/3/", Code: "P2", Name: "城北污水厂组织", Type: "plant"}
	db.Create(&groupOrg)
	db.Create(&plant1Org)
	db.Create(&plant2Org)

	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南自来水厂", ShortName: "城南水厂"})
	db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北污水处理厂", ShortName: "城北污水厂"})

	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "系统管理员"})
	db.Create(&model.Role{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂长"})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "admin", Name: "集团指挥官", OrgID: 1, RoleID: 1})
	db.Create(&model.User{Base: model.Base{ID: 2}, Username: "p1mgr", Name: "城南厂长", OrgID: 2, RoleID: 2})
	return groupOrg, plant1Org, plant2Org
}

func t44HubTestSeedAllTenCategories(t *testing.T, db *gorm.DB, now time.Time) {
	t.Helper()
	t44HubTestMigrateTenTables(t, db)
	retainUntil := now.Add(48 * time.Hour)
	diff := 6.8
	normalDiff := 1.2
	receiptKg := 9320.0
	issuedAt := now.Add(-45 * time.Minute)

	// 1. t41_lims_samples：1 条非终态（待复核）+ 1 条已处置终态（不应命中）
	db.Create(&T41LimsSample{
		Barcode: "SMP-T44-01", PlantID: 1, SampleType: "finished", PointName: "清水池出厂水",
		Collector: "李化验", SampledAt: &now, RetainUntil: &retainUntil, Status: "reviewed",
	})
	db.Create(&T41LimsSample{
		Barcode: "SMP-T44-DONE", PlantID: 1, SampleType: "finished", PointName: "已处置样本",
		Collector: "李化验", SampledAt: &now, RetainUntil: &retainUntil, Status: "disposed",
	})

	// 2. t41_hse_permits：1 条未关闭作业中（红线）+ 1 条已关闭（不应命中）
	db.Create(&T41HsePermit{
		Code: "HSE-T44-01", PlantID: 1, PermitType: "confined_space", Title: "格栅井清淤作业",
		WorkArea: "预处理间", Applicant: "张工", Status: "working",
	})
	db.Create(&T41HsePermit{
		Code: "HSE-T44-CLOSED", PlantID: 1, PermitType: "hot_work", Title: "已关票动火",
		WorkArea: "机修间", Applicant: "张工", Status: "closed",
	})

	// 3. t41_ops_handovers：1 条待接班确认 + 1 条已确认（不应命中）
	db.Create(&T41OpsHandover{
		PlantID: 1, ShiftDate: now.Format("2006-01-02"), ShiftName: "早班",
		HandoverFrom: "早班长", HandoverTo: "中班长", Status: "pending",
	})
	db.Create(&T41OpsHandover{
		PlantID: 1, ShiftDate: now.Add(-24 * time.Hour).Format("2006-01-02"), ShiftName: "晚班",
		HandoverFrom: "晚班长", HandoverTo: "早班长", Status: "confirmed", ConfirmedAt: &now,
	})

	// 4. t41_sludge_manifests：1 条三段平衡超差红线（6.8% > 3%）+ 1 条已归档合格（不应命中）
	db.Create(&T41SludgeManifest{
		ManifestNo: "SL-T44-01", PlantID: 2, SludgeType: "dewatered", OutNetWeightKg: 10000,
		ReceiptWeightKg: &receiptKg, DiffPct: &diff, CarrierPlate: "苏A88888", DestUnit: "绿源处置厂", Status: "received",
	})
	db.Create(&T41SludgeManifest{
		ManifestNo: "SL-T44-DONE", PlantID: 2, SludgeType: "dewatered", OutNetWeightKg: 10000,
		DiffPct: &normalDiff, CarrierPlate: "苏A99999", DestUnit: "绿源处置厂", Status: "archived",
	})

	// 5. t41_hydro_dispatch_orders & t41_hydro_mountain_alerts
	db.Create(&T41HydroDispatchOrder{
		OrgPath: "/1/2/", OrderCode: "HD-T44-01", ReservoirID: 1, ReservoirName: "青山水库",
		DispatchType: "pre_release", TargetFlowM3s: 120, TargetLevelM: 48.5, Issuer: "流域调度中心",
		IssuedAt: &issuedAt, Status: "issued",
	})
	db.Create(&T41HydroDispatchOrder{
		OrgPath: "/1/2/", OrderCode: "HD-T44-DONE", ReservoirID: 1, ReservoirName: "青山水库",
		DispatchType: "eco_flow", TargetFlowM3s: 15, TargetLevelM: 46.0, Issuer: "流域调度中心",
		IssuedAt: &issuedAt, Status: "completed",
	})
	db.Create(&T41HydroMountainAlert{
		OrgPath: "/1/2/", AlertCode: "MA-T44-01", TownName: "清溪镇", VillageName: "石桥村",
		RainfallMm: 86.5, WhoOrganize: "镇防汛办", ResponseDeadlineMin: 15, IssuedAt: &issuedAt,
		IsTimeout: true, Status: "issued",
	})
	db.Create(&T41HydroMountainAlert{
		OrgPath: "/1/2/", AlertCode: "MA-T44-DONE", TownName: "清溪镇", VillageName: "东村",
		RainfallMm: 22.0, WhoOrganize: "镇防汛办", ResponseDeadlineMin: 30, IssuedAt: &issuedAt,
		AckedAt: &now, Status: "closed",
	})

	// 6. t41_supply_burst_valves：1 条爆管关阀未复水（红线）+ 1 条已复水（不应命中）
	db.Create(&T41SupplyBurstValve{
		EventCode: "BV-T44-01", PlantID: 1, Location: "解放路DN400主干管", PipeDnMm: 400,
		AffectedHouseholds: 1200, OutageHours: 6.5, Status: "repairing",
	})
	db.Create(&T41SupplyBurstValve{
		EventCode: "BV-T44-DONE", PlantID: 1, Location: "人民路支管", PipeDnMm: 150,
		AffectedHouseholds: 80, OutageHours: 2.0, Status: "reopened", ReopenedAt: &now,
	})

	// 7. t42_cis_meter_readings & t42_hotline_tickets
	db.Create(&T42CisMeterReading{
		ReadCode: "RD-T44-01", PlantID: 1, AccountCode: "ACC-001", CustomerName: "宏达印染",
		PeriodMonth: "2026-12", UsageM3: 1800, SpikePct: 210.5, NeedVerify: true, Status: "pending_verify",
	})
	db.Create(&T42CisMeterReading{
		ReadCode: "RD-T44-DONE", PlantID: 1, AccountCode: "ACC-002", CustomerName: "幸福小区",
		PeriodMonth: "2026-12", UsageM3: 320, Status: "billed",
	})
	db.Create(&T42HotlineTicket{
		TicketCode: "HT-T44-01", PlantID: 1, Category: "水压偏低", CallerName: "王先生",
		Address: "锦绣花园3栋", Urgency: "紧急", SatisfyScore: 1, Status: "supervising",
	})
	db.Create(&T42HotlineTicket{
		TicketCode: "HT-T44-DONE", PlantID: 1, Category: "报装咨询", CallerName: "赵女士",
		Address: "新区商业街", Urgency: "普通", SatisfyScore: 5, Status: "closed", ClosedAt: &now,
	})

	// 8. t42_eam_overhauls & t42_eam_special_locks
	db.Create(&T42EamOverhaul{
		OrderCode: "OH-T44-01", PlantID: 2, RepairLevel: "大修", Title: "二期鼓风机大修决算",
		EquipName: "1号离心鼓风机", BudgetYuan: 100000, FinalAccountYuan: 125000, OverBudgetApproved: false,
		Status: "accepted",
	})
	db.Create(&T42EamOverhaul{
		OrderCode: "OH-T44-DONE", PlantID: 2, RepairLevel: "小修", Title: "已决算阀门小修",
		EquipName: "进水电动阀", BudgetYuan: 10000, FinalAccountYuan: 9800, Status: "settled", SettledAt: &now,
	})
	db.Create(&T42EamSpecialLock{
		LockCode: "SLK-T44-01", PlantID: 2, SpecialEquipID: 11, EquipCode: "SE-011", EquipName: "桥式起重机",
		WorkArea: "脱水机房", NextInspectAt: now.Add(-48 * time.Hour), LockReason: "起重机定检超期2天，强锁作业",
		Status: "locked", TriggeredAt: now,
	})
	db.Create(&T42EamSpecialLock{
		LockCode: "SLK-T44-DONE", PlantID: 2, SpecialEquipID: 12, EquipCode: "SE-012", EquipName: "压力容器",
		WorkArea: "加氯间", NextInspectAt: now.Add(30 * 24 * time.Hour), LockReason: "已复检",
		Status: "unlocked", TriggeredAt: now,
	})

	// 9. t43_data_quality_locks
	db.Create(&T43DataQualityLock{
		PlantID: 2, Month: "2026-12", CompositeScore: 71.5, ThresholdScore: 85.0,
		OpenSevereCount: 3, Status: "locked", LockReason: "12月进出水在线缺失3项严重问题，月报反向锁止",
	})
	db.Create(&T43DataQualityLock{
		PlantID: 1, Month: "2026-11", CompositeScore: 95.0, ThresholdScore: 85.0,
		OpenSevereCount: 0, Status: "unlocked",
	})

	// 10. t43_ai_proposals
	db.Create(&T43AiProposal{
		ProposalCode: "AI-T44-01", PlantID: 2, Domain: "污水工艺", TargetType: "work_order",
		Title: "生化池好氧段DO偏低加风优化建议", ConfidencePct: 92, Status: "pending_review", ProposedBy: "AI智能体",
	})
	db.Create(&T43AiProposal{
		ProposalCode: "AI-T44-DONE", PlantID: 2, Domain: "污水工艺", TargetType: "work_order",
		Title: "已执行的历史建议", ConfidencePct: 88, Status: "executed", ProposedBy: "AI智能体",
	})
}

// 用例 1：缺表与空库状态下调用 t44HubCollectTodos、/summary 与 /redlines 零报错返回空。
func TestT44HubEmptyAndMissingTables(t *testing.T) {
	db, h := t44HubTestOpenDB(t, true)
	groupOrg, _, _ := t44HubTestSeedOrgAndPlants(t, db)
	now := time.Now()

	// 1. 10 类 T41-T43 表均未创建时直接调用 t44HubCollectTodos
	sc := &mw.Scope{UserID: 1, Role: "admin", RootPath: "/1/", Org: groupOrg, PlantIDs: []uint{1, 2}}
	allMenus := map[string]bool{
		"work": true, "report": true, "order": true, "equip": true,
		"safety": true, "hydro": true, "material": true, "public": true, "data": true, "config": true,
	}
	items, domainCounts := h.t44HubCollectTodos(sc, allMenus, map[uint]string{1: "城南水厂", 2: "城北污水厂"}, now)
	if len(items) != 0 {
		t.Fatalf("缺表状态下预期返回 0 条待办，实际=%d", len(items))
	}
	for _, k := range t44HubDomainOrder {
		if domainCounts[k] != 0 {
			t.Fatalf("缺表状态下域 %s 计数应为 0，实际=%d", k, domainCounts[k])
		}
	}

	// 2. 通过 HTTP 接口调用 /summary 与 /redlines
	r := t44HubTestRouter(h, 1, "admin", "/1/", groupOrg, []uint{1, 2})
	var sumResp struct {
		Items        []t44HubItem        `json:"items"`
		DomainCounts map[string]int64    `json:"domainCounts"`
		Redlines     []t44HubRedlineItem `json:"redlines"`
		Counts       map[string]int64    `json:"counts"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary"), &sumResp)
	if len(sumResp.Items) != 0 || len(sumResp.Redlines) != 0 || sumResp.Counts["total"] != 0 {
		t.Fatalf("缺表/空库 /summary 应返回空列表，实际 total=%d redlines=%d", len(sumResp.Items), len(sumResp.Redlines))
	}

	var redResp struct {
		List  []t44HubRedlineItem `json:"list"`
		Total int64               `json:"total"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/redlines"), &redResp)
	if redResp.Total != 0 || len(redResp.List) != 0 {
		t.Fatalf("缺表/空库 /redlines 应返回 0 条，实际=%d", redResp.Total)
	}
}

// 用例 2：写入全量 10 类 T41-T43 待办数据后验证汇总条数、5 大域聚合与 6 类红线识别完全准确。
func TestT44HubAggregateAllTenCategoriesAndRedlines(t *testing.T) {
	db, h := t44HubTestOpenDB(t, true)
	groupOrg, _, _ := t44HubTestSeedOrgAndPlants(t, db)
	now := time.Now()
	t44HubTestSeedAllTenCategories(t, db, now)

	// 1. 直接验证 t44HubCollectTodos 返回（10 类共计 13 条待办记录）
	sc := &mw.Scope{UserID: 1, Role: "admin", RootPath: "/1/", Org: groupOrg, PlantIDs: []uint{1, 2}}
	allMenus := map[string]bool{
		"work": true, "report": true, "order": true, "equip": true,
		"safety": true, "hydro": true, "material": true, "public": true, "data": true, "config": true,
	}
	items, dc := h.t44HubCollectTodos(sc, allMenus, map[uint]string{1: "城南水厂", 2: "城北污水厂"}, now)
	if len(items) != 13 {
		t.Fatalf("预期聚合 13 条 T41-T43 非终态待办，实际=%d", len(items))
	}
	wantDomains := map[string]int64{
		t44HubDomainSafetyRedline: 3, // hse_permit + hydro_dispatch + hydro_mountain
		t44HubDomainWaterQuality:  3, // lims_sample + ops_handover + sludge_manifest
		t44HubDomainSupplyDrain:   3, // burst_valve + cis_reading + hotline_ticket
		t44HubDomainAssetFinance:  2, // eam_overhaul + eam_special_lock
		t44HubDomainDataAI:        2, // data_quality_lock + ai_proposal
	}
	for k, want := range wantDomains {
		if dc[k] != want {
			t.Fatalf("业务域 %s 统计不符：预期=%d 实际=%d", k, want, dc[k])
		}
	}

	// 2. 验证 /summary 接口
	r := t44HubTestRouter(h, 1, "admin", "/1/", groupOrg, []uint{1, 2})
	var sumResp struct {
		Items        []t44HubItem        `json:"items"`
		DomainCounts map[string]int64    `json:"domainCounts"`
		PlantRanking []t44HubPlantRank   `json:"plantRanking"`
		Redlines     []t44HubRedlineItem `json:"redlines"`
		Counts       map[string]int64    `json:"counts"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary"), &sumResp)
	if sumResp.Counts["total"] != 13 || sumResp.Counts["redlines"] != 6 || sumResp.Counts["plants"] != 2 || sumResp.Counts["dataAi"] != 2 {
		t.Fatalf("/summary KPI 计数异常: %+v", sumResp.Counts)
	}
	if len(sumResp.PlantRanking) != 2 {
		t.Fatalf("预期厂站热力排行 2 座厂站，实际=%d", len(sumResp.PlantRanking))
	}

	// 3. 验证 /redlines 专汇总 6 类红线阻塞（特检锁票、月报锁、爆管、污泥超差、HSE、山洪）
	var redResp struct {
		List   []t44HubRedlineItem `json:"list"`
		Total  int64               `json:"total"`
		ByKind map[string]int64    `json:"byKind"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/redlines"), &redResp)
	if redResp.Total != 6 {
		t.Fatalf("预期识别 6 条红线硬阻塞，实际=%d", redResp.Total)
	}
	wantLinks := map[string]string{
		"eam_special_lock":  "/biz/equip/overhaul",
		"data_quality_lock": "/biz/data/lineage-lock",
		"burst_valve":       "/biz/order/supply-dma",
		"sludge_manifest":   "/biz/material/sludge",
		"hse_permit":        "/biz/safety/hse-permits",
		"hydro_mountain":    "/biz/hydro/flood",
	}
	for kind, wantLink := range wantLinks {
		if redResp.ByKind[kind] != 1 {
			t.Fatalf("红线类型 %s 数量应为 1，实际=%d", kind, redResp.ByKind[kind])
		}
		found := false
		for _, it := range redResp.List {
			if it.Kind == kind {
				found = true
				wantWithID := wantLink + "?id=" + strconv.FormatUint(uint64(it.ID), 10)
				if it.Link != wantWithID || strings.TrimSpace(it.Reason) == "" {
					t.Fatalf("红线项 %s 链接或阻塞原因异常: link=%s want=%s reason=%s", kind, it.Link, wantWithID, it.Reason)
				}
			}
		}
		if !found {
			t.Fatalf("红线清单缺少类型 %s", kind)
		}
	}
}

// 用例 3：菜单权限与厂站数据权限严格隔离，越权 ?plantId= 返回 403。
func TestT44HubMenuAndPlantScopeIsolation(t *testing.T) {
	db, h := t44HubTestOpenDB(t, true)
	_, plant1Org, _ := t44HubTestSeedOrgAndPlants(t, db)
	now := time.Now()
	t44HubTestSeedAllTenCategories(t, db, now)

	// 定制 plant_mgr 角色权限：刻意移除 hydro 与 data 菜单，且用户仅授权厂站 1
	db.Create(&BizRolePerm{
		RoleCode:  "plant_mgr",
		Menus:     "work,report,order,equip,safety,material,public,config",
		Buttons:   "*",
		DataScope: "subtree",
	})

	r := t44HubTestRouter(h, 2, "plant_mgr", "/1/2/", plant1Org, []uint{1})

	// 1. 正常请求 /summary：不得看到 hydro/data 待办，且不得泄露厂站 2 的数据
	var sumResp struct {
		Items        []t44HubItem        `json:"items"`
		DomainCounts map[string]int64    `json:"domainCounts"`
		Redlines     []t44HubRedlineItem `json:"redlines"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary"), &sumResp)
	for _, it := range sumResp.Items {
		if it.PlantID == 2 {
			t.Fatalf("发生越权厂站数据泄露：plantId=2 出现在仅授权厂站 1 的响应中 (%+v)", it)
		}
		if it.Kind == "hydro_dispatch" || it.Kind == "hydro_mountain" || it.Kind == "data_quality_lock" {
			t.Fatalf("发生菜单权限泄露：无 hydro/data 菜单权限却返回 %s", it.Kind)
		}
	}
	// 厂站 1 下且在允许菜单内的条目应为：lims_sample(1) + hse_permit(1) + ops_handover(1) + burst_valve(1) + cis_reading(1) + hotline_ticket(1) = 6 条
	if len(sumResp.Items) != 6 {
		t.Fatalf("厂站 1 且无 hydro/data 菜单时预期返回 6 条，实际=%d", len(sumResp.Items))
	}

	// 2. 传入无权厂站 ?plantId=2 必须返回 HTTP 403
	w403 := t44HubTestGet(r, "/api/biz/t44-hub/summary?plantId=2")
	if w403.Code != http.StatusForbidden {
		t.Fatalf("越权访问 ?plantId=2 预期 403，实际=%d body=%s", w403.Code, w403.Body.String())
	}
	wRed403 := t44HubTestGet(r, "/api/biz/t44-hub/redlines?plantId=2")
	if wRed403.Code != http.StatusForbidden {
		t.Fatalf("越权访问 /redlines?plantId=2 预期 403，实际=%d body=%s", wRed403.Code, wRed403.Body.String())
	}

	// 3. 剥夺 work 菜单权限后访问 /api/biz/t44-hub/summary 应被菜单守卫拦截（403）
	db.Model(&BizRolePerm{}).Where("role_code = ?", "plant_mgr").Update("menus", "report,order")
	wNoWork := t44HubTestGet(r, "/api/biz/t44-hub/summary")
	if wNoWork.Code != http.StatusForbidden {
		t.Fatalf("无 work 菜单权限访问预期 403，实际=%d", wNoWork.Code)
	}
}

// 用例 4：domain、urgentOnly=1、kw 与合法 plantId 筛选参数准确过滤。
func TestT44HubQueryFilters(t *testing.T) {
	db, h := t44HubTestOpenDB(t, true)
	groupOrg, _, _ := t44HubTestSeedOrgAndPlants(t, db)
	now := time.Now()
	t44HubTestSeedAllTenCategories(t, db, now)

	r := t44HubTestRouter(h, 1, "admin", "/1/", groupOrg, []uint{1, 2})

	// 1. 按 domain=water_quality 过滤（预期 3 条，且 domainCounts 仍保留全貌 5 域统计）
	var byDomain struct {
		Items        []t44HubItem     `json:"items"`
		DomainCounts map[string]int64 `json:"domainCounts"`
		Counts       map[string]int64 `json:"counts"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary?domain=water_quality"), &byDomain)
	if len(byDomain.Items) != 3 || byDomain.Counts["total"] != 3 {
		t.Fatalf("domain=water_quality 预期 3 条，实际=%d", len(byDomain.Items))
	}
	for _, it := range byDomain.Items {
		if it.Domain != t44HubDomainWaterQuality {
			t.Fatalf("筛选结果混入非 water_quality 域数据: %s", it.Domain)
		}
	}
	if byDomain.DomainCounts[t44HubDomainDataAI] != 2 {
		t.Fatalf("筛选单域时 domainCounts 应保留当前厂站视角的全域计数，预期 data_ai=2 实际=%d", byDomain.DomainCounts[t44HubDomainDataAI])
	}

	// 2. 按 urgentOnly=1 过滤（仅返回紧急/红线/超时事项，共 9 条）
	var byUrgent struct {
		Items []t44HubItem `json:"items"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary?urgentOnly=1"), &byUrgent)
	if len(byUrgent.Items) == 0 {
		t.Fatal("urgentOnly=1 不应返回空")
	}
	for _, it := range byUrgent.Items {
		if !it.Urgent {
			t.Fatalf("urgentOnly=1 筛选结果出现非紧急事项: %+v", it)
		}
	}
	// 确认非紧急项（如 ops_handover / cis_reading / ai_proposal / lims_sample）已被过滤掉
	for _, it := range byUrgent.Items {
		if it.Kind == "ops_handover" || it.Kind == "cis_reading" || it.Kind == "ai_proposal" {
			t.Fatalf("非紧急事项 %s 不应出现在 urgentOnly=1 结果中", it.Kind)
		}
	}

	// 3. 按 kw=鼓风机 过滤（精确命中 1 条大修记录）
	var byKw struct {
		Items []t44HubItem `json:"items"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary?kw=%E9%BC%93%E9%A3%8E%E6%9C%BA"), &byKw)
	if len(byKw.Items) != 1 || byKw.Items[0].Kind != "eam_overhaul" {
		t.Fatalf("关键词 kw=鼓风机 预期命中 1 条 eam_overhaul，实际=%+v", byKw.Items)
	}

	// 4. 按合法 ?plantId=2 过滤（城北污水厂记录：sludge_manifest + eam_overhaul + eam_special_lock + data_quality_lock + ai_proposal = 5 条）
	var byPlant struct {
		Items []t44HubItem `json:"items"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary?plantId=2"), &byPlant)
	if len(byPlant.Items) != 5 {
		t.Fatalf("plantId=2 预期 5 条待办，实际=%d", len(byPlant.Items))
	}
	for _, it := range byPlant.Items {
		if it.PlantID != 2 {
			t.Fatalf("plantId=2 筛选出现其它厂站数据: plantId=%d", it.PlantID)
		}
	}
}

// 用例 5：验证 T45 围栏 SOS、消防超期故障、在线异常标记与环保督察待办无缝融入全域统一待办与红线清单。
func TestT45HubIntegratesSafetyAndEnvRedlines(t *testing.T) {
	db, h := t44HubTestOpenDB(t, true)
	groupOrg, _, _ := t44HubTestSeedOrgAndPlants(t, db)
	if err := db.AutoMigrate(&T45FenceSosEvent{}, &T45FireFacility{}, &T45EnvOnlineMark{}, &T45EnvInspection{}); err != nil {
		t.Fatalf("迁移 T45 融合表失败: %v", err)
	}
	now := time.Now()
	db.Create(&T45FenceSosEvent{
		EventCode: "SOS-HUB-01", PlantID: 2, EventType: "sos_help", ZoneName: "污泥沼气区",
		PersonName: "张巡检", BadgeNo: "B-09", TriggeredAt: now, Status: "open",
	})
	db.Create(&T45FireFacility{
		FacCode: "FIRE-HUB-01", PlantID: 2, Name: "可燃气体报警器", FacType: "可燃气体报警器",
		Location: "脱水机房", ExpireDate: "2026-01-01", PressureOk: false, Status: "fault",
	})
	db.Create(&T45EnvOnlineMark{
		MarkCode: "MK-HUB-01", PlantID: 2, PointName: "总排口COD", MetricCode: "cod_out",
		MarkType: "calibration", StartAt: now.Add(-2 * time.Hour), EndAt: now.Add(-1 * time.Hour),
		DurationHours: 1, VoucherNo: "JZ-001", Reason: "零点漂移校准", NeedsDualReview: true,
		Status: "pending", SubmittedBy: "李化验",
	})
	db.Create(&T45EnvInspection{
		InspectCode: "INSP-HUB-01", PlantID: 2, SourceOrg: "省环保督察组", Severity: "major",
		IssueDesc: "在线采样管路保温整改", Deadline: "2026-12-31", Status: "rectifying",
	})

	r := t44HubTestRouter(h, 1, "admin", "/1/", groupOrg, []uint{1, 2})
	var sumResp struct {
		Items    []t44HubItem        `json:"items"`
		Redlines []t44HubRedlineItem `json:"redlines"`
		Counts   map[string]int64    `json:"counts"`
	}
	t44HubTestDecode(t, t44HubTestGet(r, "/api/biz/t44-hub/summary"), &sumResp)
	if sumResp.Counts["total"] != 4 || sumResp.Counts["redlines"] != 4 {
		t.Fatalf("T45 融合后预期 total=4 redlines=4，实际 counts=%+v", sumResp.Counts)
	}

	wantLinks := map[string]string{
		"t45_fence_sos":       "/biz/safety/protect?tab=sos",
		"t45_fire_facility":   "/biz/safety/protect?tab=fire",
		"t45_env_online_mark": "/biz/report/env-permit?tab=marks",
		"t45_env_inspection":  "/biz/report/env-permit?tab=inspections",
	}
	for kind, wantLink := range wantLinks {
		hit := false
		for _, rl := range sumResp.Redlines {
			if rl.Kind == kind {
				hit = true
				wantWithID := wantLink + "&id=" + strconv.FormatUint(uint64(rl.ID), 10)
				if rl.Link != wantWithID {
					t.Fatalf("T45 红线 %s 跳转链接应为 %s，实际=%s", kind, wantWithID, rl.Link)
				}
			}
		}
		if !hit {
			t.Fatalf("T45 红线未融合类型 %s", kind)
		}
	}
}
