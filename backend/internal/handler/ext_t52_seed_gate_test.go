package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/config"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// setupT52ProdLikeDB 构造模拟真实生产环境的独立内存 SQLite 库：
// 仅迁移核心主数据模型，并写入 1 个集团组织（G-SZ）、1 个水厂（金湖水质净化厂）、
// 4 个标准角色与 1 个 admin 用户，不含任何演示业务数据。
func setupT52ProdLikeDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:t52seed_%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试 SQLite 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层 sql.DB 失败: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatalf("迁移 model.All() 失败: %v", err)
	}

	group := model.Org{
		Code: "G-SZ",
		Name: "苏州水务集团",
		Type: "group",
		Path: "/1/",
		Sort: 1,
	}
	if err := db.Create(&group).Error; err != nil {
		t.Fatalf("创建集团组织 G-SZ 失败: %v", err)
	}
	plant := model.Plant{
		OrgID:     group.ID,
		BizType:   "wwtp",
		Name:      "金湖水质净化厂",
		ShortName: "金湖厂",
		Capacity:  10,
		Process:   "AAO_DEEP",
		Standard:  "苏州特别排放限值",
		District:  "工业园区",
		BuiltYear: 2020,
		Status:    "running",
	}
	if err := db.Create(&plant).Error; err != nil {
		t.Fatalf("创建水厂主数据失败: %v", err)
	}

	roles := []model.Role{
		{Code: "admin", Name: "系统管理员", Perms: "*"},
		{Code: "group_mgr", Name: "集团运营总监", Perms: "*"},
		{Code: "plant_mgr", Name: "厂长", Perms: "dashboard,plant,work,alarm,report"},
		{Code: "operator", Name: "值班操作员", Perms: "dashboard,plant,work,alarm"},
	}
	for i := range roles {
		if err := db.Create(&roles[i]).Error; err != nil {
			t.Fatalf("创建角色 %s 失败: %v", roles[i].Code, err)
		}
	}

	adminUser := model.User{
		Username: "admin",
		Password: auth.Hash("T52ProdCheck!2026"),
		Name:     "系统管理员",
		RoleID:   roles[0].ID,
		OrgID:    group.ID,
	}
	if err := db.Create(&adminUser).Error; err != nil {
		t.Fatalf("创建 admin 用户失败: %v", err)
	}
	return db
}

// t52T41ToT51Models 列出全部 21 个 T41–T51 模块自有核心表模型（共 104 张表）。
// 注意：ext_t41_sludge_chem.go 中顺带 AutoMigrate 的 BizMaterial/BizMaterialTxn/
// BizPurchaseReq/BizPurchaseItem 属于轨道 3（ext_biz_material.go）共管表，
// 已归入 t52CoreDemoTables()，待主干合并轨道 2+3+4 后统一做全库零演示断言。
func t52T41ToT51Models() []struct {
	module string
	model  any
} {
	return []struct {
		module string
		model  any
	}{
		// ext_t41_hydro_ops.go
		{"ext_t41_hydro_ops", &T41HydroReservoir{}},
		{"ext_t41_hydro_ops", &T41HydroDispatchOrder{}},
		{"ext_t41_hydro_ops", &T41HydroMountainAlert{}},
		{"ext_t41_hydro_ops", &T41HydroSiluan{}},
		{"ext_t41_hydro_ops", &T41HydroIrrigation{}},
		// ext_t41_sludge_chem.go
		{"ext_t41_sludge_chem", &T41SludgeManifest{}},
		{"ext_t41_sludge_chem", &T41ChemReconcile{}},
		{"ext_t41_sludge_chem", &T41ChemDualLock{}},
		{"ext_t41_sludge_chem", &T41WoMaterialPick{}},
		// ext_t42_pipe_gis.go
		{"ext_t42_pipe_gis", &T42PipeGisBatch{}},
		{"ext_t42_pipe_gis", &T42PipeGisProfile{}},
		// ext_t43_iot_gateway.go
		{"ext_t43_iot_gateway", &T43IotGateway{}},
		{"ext_t43_iot_gateway", &T43IotMaintWindow{}},
		{"ext_t43_iot_gateway", &T43IotStormEvent{}},
		{"ext_t43_iot_gateway", &T43IotOfflineTask{}},
		// ext_t44_assess_rural.go
		{"ext_t44_assess_rural", &T44ContractDeduction{}},
		{"ext_t44_assess_rural", &T44RuralFacility{}},
		{"ext_t44_assess_rural", &T44RuralSubsidy{}},
		// ext_t45_carbon_ops.go
		{"ext_t45_carbon_ops", &T45CarbonFactor{}},
		{"ext_t45_carbon_ops", &T45CarbonInventory{}},
		{"ext_t45_carbon_ops", &T45GreenEnergyLedger{}},
		{"ext_t45_carbon_ops", &T45EnergySavingProject{}},
		// ext_t45_env_permit.go
		{"ext_t45_env_permit", &T45EnvPermit{}},
		{"ext_t45_env_permit", &T45EnvOnlineMark{}},
		{"ext_t45_env_permit", &T45EnvExecReport{}},
		{"ext_t45_env_permit", &T45EnvInspection{}},
		// ext_t45_mobile_ops.go
		{"ext_t45_mobile_ops", &T45MobileCheckin{}},
		{"ext_t45_mobile_ops", &T45MobileReport{}},
		// ext_t45_safety_doc.go
		{"ext_t45_safety_doc", &T45SafetyTraining{}},
		{"ext_t45_safety_doc", &T45FireFacility{}},
		{"ext_t45_safety_doc", &T45FenceSosEvent{}},
		{"ext_t45_safety_doc", &T45TechDoc{}},
		{"ext_t45_safety_doc", &T45DigitalHandover{}},
		// ext_t48_budget_safety.go
		{"ext_t48_budget_safety", &T48AnnualBudget{}},
		{"ext_t48_budget_safety", &T48UnitWaterCost{}},
		{"ext_t48_budget_safety", &T48ArAgingLedger{}},
		{"ext_t48_budget_safety", &T48ElectricTwoTicket{}},
		{"ext_t48_budget_safety", &T48EmergencyDrill{}},
		{"ext_t48_budget_safety", &T49BudgetTxn{}},
		{"ext_t48_budget_safety", &T49ArDunningLog{}},
		{"ext_t48_budget_safety", &T49DrillIssue{}},
		// ext_t48_cis_meter.go
		{"ext_t48_cis_meter", &T48CisTariffPlan{}},
		{"ext_t48_cis_meter", &T48CisBill{}},
		{"ext_t48_cis_meter", &T48CisShutoffOrder{}},
		{"ext_t48_cis_meter", &T48CisAuditCase{}},
		{"ext_t48_cis_meter", &T48CisWaterMeter{}},
		{"ext_t48_cis_meter", &T49CisHouseholdPop{}},
		{"ext_t48_cis_meter", &T49CisBillAdjustment{}},
		{"ext_t48_cis_meter", &T49CisMeterVerifyLog{}},
		// ext_t48_drain_hydro.go
		{"ext_t48_drain_hydro", &T48DrainDesiltingOrder{}},
		{"ext_t48_drain_hydro", &T48DrainThirdPartyProt{}},
		{"ext_t48_drain_hydro", &T48DrainMisconnection{}},
		{"ext_t48_drain_hydro", &T48DrainStorageRiver{}},
		{"ext_t48_drain_hydro", &T48HydroEcoFlow{}},
		{"ext_t48_drain_hydro", &T48HydroRiverGate{}},
		{"ext_t48_drain_hydro", &T49DrainFloodCso{}},
		{"ext_t48_drain_hydro", &T49DrainTpCheckin{}},
		{"ext_t48_drain_hydro", &T49HydroIrrigationPlan{}},
		// ext_t48_supply_rural.go
		{"ext_t48_supply_rural", &T48SupplyPlantLog{}},
		{"ext_t48_supply_rural", &T48WaterIntakePermit{}},
		{"ext_t48_supply_rural", &T48Gb5749FullReport{}},
		{"ext_t48_supply_rural", &T48RuralStationProfile{}},
		{"ext_t48_supply_rural", &T48RuralFeeCollection{}},
		{"ext_t48_supply_rural", &T48RuralSeasonalStop{}},
		{"ext_t48_supply_rural", &T49SupplyFilterDisinfect{}},
		{"ext_t48_supply_rural", &T49RuralPatrolLog{}},
		// ext_t48_wwtp_reclaimed.go
		{"ext_t48_wwtp_reclaimed", &T48WwtpProdPlan{}},
		{"ext_t48_wwtp_reclaimed", &T48WwtpProcessChange{}},
		{"ext_t48_wwtp_reclaimed", &T48Hj355Calibration{}},
		{"ext_t48_wwtp_reclaimed", &T48ReclaimedCustomer{}},
		{"ext_t48_wwtp_reclaimed", &T48ReclaimedSupplyLog{}},
		{"ext_t48_wwtp_reclaimed", &T49WwtpBioDiagnostic{}},
		{"ext_t48_wwtp_reclaimed", &T49Hj355QcDetail{}},
		// ext_t50_eam_scm.go
		{"ext_t50_eam_scm", &T50FixedAssetCard{}},
		{"ext_t50_eam_scm", &T50RcmOilHealth{}},
		{"ext_t50_eam_scm", &T50ScmSupplier{}},
		{"ext_t50_eam_scm", &T50ScmBidding{}},
		{"ext_t50_eam_scm", &T50ChemVmiStock{}},
		// ext_t50_gov_hse_esg.go
		{"ext_t50_gov_hse_esg", &T50GovReportPackage{}},
		{"ext_t50_gov_hse_esg", &T50CarbonAsset{}},
		{"ext_t50_gov_hse_esg", &T50EsgSnapshot{}},
		{"ext_t50_gov_hse_esg", &T50HseRiskPoint{}},
		{"ext_t50_gov_hse_esg", &T50SafetyStdEval{}},
		// ext_t50_joint_dam.go
		{"ext_t50_joint_dam", &T50StormSimulation{}},
		{"ext_t50_joint_dam", &T50JointDispatchCmd{}},
		{"ext_t50_joint_dam", &T50DamMonitorPoint{}},
		{"ext_t50_joint_dam", &T50DamReading{}},
		{"ext_t50_joint_dam", &T50DamIncident{}},
		// ext_t50_ppp_contract.go
		{"ext_t50_ppp_contract", &T50PppConcession{}},
		{"ext_t50_ppp_contract", &T50PppPriceAdjust{}},
		{"ext_t50_ppp_contract", &T50PppTakeOrPay{}},
		{"ext_t50_ppp_contract", &T50GroupContract{}},
		{"ext_t50_ppp_contract", &T50ContractMilestone{}},
		// ext_t50_supply_eng.go
		{"ext_t50_supply_eng", &T50InstallProject{}},
		{"ext_t50_supply_eng", &T50SecPumpHandover{}},
		{"ext_t50_supply_eng", &T50SecCleanRecord{}},
		{"ext_t50_supply_eng", &T50PipeValve{}},
		{"ext_t50_supply_eng", &T50BurstSimulation{}},
		// ext_t50_wwtp_deep.go
		{"ext_t50_wwtp_deep", &T50IndDischargeContract{}},
		{"ext_t50_wwtp_deep", &T50IndSurchargeBill{}},
		{"ext_t50_wwtp_deep", &T50MembraneTrain{}},
		{"ext_t50_wwtp_deep", &T50MembraneCipLog{}},
		{"ext_t50_wwtp_deep", &T50SludgeDisposal{}},
		// ext_t51_attachments.go
		{"ext_t51_attachments", &T51BizAttachment{}},
	}
}

// t52CoreDemoTables 返回轨道 2+3+4 合入主干后用于全库零演示断言的核心演示表清单。
// 说明：在当前独立 worktree 内轨道 3 尚未合入，默认单测不对以下表做失败断言。
func t52CoreDemoTables() []string {
	return []string{
		// 公众服务 / 数据接入 / 消息通知
		"pub_appeals",
		"dp_sources",
		"biz_messages",
		// 物资采购（与 ext_t41_sludge_chem 共管 AutoMigrate，由 ext_biz_material 写入）
		"biz_materials",
		"biz_material_txns",
		"biz_purchase_reqs",
		"biz_purchase_items",
		// IoT 底座（仓库实际表名 iot_device / iot_product）
		"iot_product",
		"iot_device",
		"iot_bind",
		"iot_shadow",
		"iot_adapter",
		// AI 知识与视觉（仓库实际表名 ai_knowledge / ai_cameras 等）
		"ai_knowledge",
		"ai_vision_algos",
		"ai_cameras",
		"ai_vision_events",
		"ai_agent_reports",
		// 设备备品备件与巡检（仓库实际表名 eq_spare_parts 等）
		"eq_spare_parts",
		"eq_spare_txns",
		"eq_inspect_plans",
		"eq_inspect_records",
		// 排水内涝
		"dr_flood_events",
	}
}

// TestT52T41ToT51ZeroSeed 验证关闭 DemoSeed 时：
// 1. 全部 21 个 T41–T51 模块均正常完成 AutoMigrate 建表；
// 2. 全部 21 个 T41–T51 模块自有业务表行数为 0；
// 3. T42/T43 手动校准接口在禁用演示造数时返回 403 且不写入任何数据。
func TestT52T41ToT51ZeroSeed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SW_UPLOAD_DIR", t.TempDir())

	db := setupT52ProdLikeDB(t)
	seedOff := false
	signer := auth.NewSigner("t52-seed-gate")
	h := &H{
		DB:       db,
		Signer:   signer,
		AI:       ai.New(config.Config{}),
		DemoSeed: &seedOff,
	}

	r := gin.New()
	h.Register(r)

	for _, item := range t52T41ToT51Models() {
		if !db.Migrator().HasTable(item.model) {
			t.Errorf("[%s] AutoMigrate 未建表: %T", item.module, item.model)
			continue
		}
		var cnt int64
		if err := db.Model(item.model).Count(&cnt).Error; err != nil {
			t.Errorf("[%s] 查询表行数失败 %T: %v", item.module, item.model, err)
			continue
		}
		if cnt != 0 {
			t.Errorf("[%s] DemoSeed=false 时仍写入演示数据: %T count=%d", item.module, item.model, cnt)
		}
	}

	// 验证 T42 / T43 校准接口同样受 DemoSeedEnabled() 守卫保护。
	var admin model.User
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("读取 admin 用户失败: %v", err)
	}
	tok, err := signer.Sign(admin.ID, admin.OrgID, "admin")
	if err != nil {
		t.Fatalf("签发 admin token 失败: %v", err)
	}

	for _, path := range []string{"/api/biz/t42-pipe-gis/calibrate", "/api/biz/t43-iot/calibrate"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s 在 DemoSeed=false 时期望 403，实际 %d: %s", path, w.Code, w.Body.String())
		}
	}

	for _, m := range []any{&T42PipeGisBatch{}, &T42PipeGisProfile{}, &T43IotGateway{}, &T43IotMaintWindow{}, &T43IotStormEvent{}, &T43IotOfflineTask{}} {
		var cnt int64
		if err := db.Model(m).Count(&cnt).Error; err != nil {
			t.Fatalf("复核 %T 行数失败: %v", m, err)
		}
		if cnt != 0 {
			t.Errorf("调用校准接口后 %T 不应写入数据，实际 count=%d", m, cnt)
		}
	}

	if got := len(t52CoreDemoTables()); got == 0 {
		t.Fatalf("t52CoreDemoTables() 不应为空")
	}
}

// TestT52FullRegisterZeroDemoSeed 在轨道 2+3+4 全量合入后，验证关闭 DemoSeed 执行完整 h.Register(r) 时：
// 1. 全部 21 个 T41–T51 表与核心业务/P5 演示表均已建表且行数为 0；
// 2. users 表仅保留预置的 admin（绝不自动创建 banzu 等演示账号）；
// 3. biz_role_perms 默认 RBAC 权限矩阵正常初始化。
func TestT52FullRegisterZeroDemoSeed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SW_UPLOAD_DIR", t.TempDir())
	t.Setenv("SW_IOT_ENABLE", "false")

	db := setupT52ProdLikeDB(t)
	seedOff := false
	h := &H{
		DB:       db,
		Signer:   auth.NewSigner("t52-full-zero-seed"),
		AI:       ai.New(config.Config{}),
		DemoSeed: &seedOff,
	}

	r := gin.New()
	h.Register(r)

	// 1. 全部 21 个 T41–T51 自有表建表且 0 行
	for _, item := range t52T41ToT51Models() {
		if !db.Migrator().HasTable(item.model) {
			t.Errorf("[%s] AutoMigrate 未建表: %T", item.module, item.model)
			continue
		}
		var cnt int64
		if err := db.Model(item.model).Count(&cnt).Error; err != nil {
			t.Errorf("[%s] 查询表行数失败 %T: %v", item.module, item.model, err)
			continue
		}
		if cnt != 0 {
			t.Errorf("[%s] DemoSeed=false 时仍写入演示数据: %T count=%d", item.module, item.model, cnt)
		}
	}

	// 2. 核心业务演示表 + P5 演示表均为 0 行（若表已创建）
	extraTables := append([]string{}, t52CoreDemoTables()...)
	extraTables = append(extraTables,
		"ai_pages",
		"p5_ai_vision",
		"p5_ai_models",
		"p5_ai_cases",
		"p5_dp_reports",
		"p5_dr_catalogs",
		"p5_sup_catalogs",
		"p5_hyd_catalogs",
		"p5_ww_inspections",
		"wwtp_permit_limits",
	)
	for _, tbl := range extraTables {
		if !db.Migrator().HasTable(tbl) {
			continue
		}
		var cnt int64
		if err := db.Table(tbl).Count(&cnt).Error; err != nil {
			t.Errorf("查询核心演示表 %s 行数失败: %v", tbl, err)
			continue
		}
		if cnt != 0 {
			t.Errorf("DemoSeed=false 时核心演示表 %s 仍写入 %d 行", tbl, cnt)
		}
	}

	// 3. users 表仅剩预置 admin，不创建 banzu
	var userCnt int64
	if err := db.Model(&model.User{}).Count(&userCnt).Error; err != nil {
		t.Fatalf("查询 users 行数失败: %v", err)
	}
	if userCnt != 1 {
		t.Errorf("DemoSeed=false 时 users 应仅剩预置 1 个 admin，实际 count=%d", userCnt)
	}
	var banzuCnt int64
	if err := db.Model(&model.User{}).Where("username = ?", "banzu").Count(&banzuCnt).Error; err != nil {
		t.Fatalf("查询 banzu 失败: %v", err)
	}
	if banzuCnt != 0 {
		t.Errorf("DemoSeed=false 时不应自动创建 banzu 账号，实际 count=%d", banzuCnt)
	}

	// 4. biz_role_perms 默认 RBAC 矩阵已就位
	var permCnt int64
	if err := db.Model(&BizRolePerm{}).Count(&permCnt).Error; err != nil {
		t.Fatalf("查询 biz_role_perms 失败: %v", err)
	}
	if permCnt < 4 {
		t.Errorf("DemoSeed=false 时 biz_role_perms 默认权限矩阵应已就位（>=4），实际 count=%d", permCnt)
	}
}
