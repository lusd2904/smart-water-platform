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

type t45CarbonTestEnvCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
}

func t45CarbonNewDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:t45carbon_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	return db
}

func t45CarbonTestEnv(t *testing.T, withCrossTables bool) *t45CarbonTestEnvCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := t45CarbonNewDB(t)

	models := append(model.All(), &BizRolePerm{}, &BizAuditLog{}, &BizMessage{})
	if withCrossTables {
		models = append(models, &T29b4MonthlyReport{}, &T41ChemReconcile{})
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P-PJ", Name: "平江污水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P-YC", Name: "阳澄污水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "平江污水处理厂", ShortName: "平江厂", Capacity: 12},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "阳澄污水处理厂", ShortName: "阳澄厂", Capacity: 8},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhangsan", Name: "张三", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "lisi", Name: "李四", RoleID: 1, OrgID: 1})

	ctx := &t45CarbonTestEnvCtx{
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
	ctx.h.registerT45CarbonOps(api)
	return ctx
}

func t45CarbonTestDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t45CarbonAlmostEq(a, b, eps float64) bool {
	return math.Abs(a-b) <= eps
}

// 1. 空库守卫与幂等性测试
func TestT45CarbonDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	db := t45CarbonNewDB(t)

	// 无 plants 表时直接返回 nil
	if err := PolishT45CarbonDemoData(db); err != nil {
		t.Fatalf("无 plants 表应优雅返回 nil，实际: %v", err)
	}
	if db.Migrator().HasTable(&T45CarbonFactor{}) {
		t.Fatalf("空库守卫未生效，不应创建 t45_carbon_factors")
	}

	// 有 plants 表但 0 行时直接返回 nil
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT45CarbonDemoData(db); err != nil {
		t.Fatalf("0 厂站空库应返回 nil，实际: %v", err)
	}
	if db.Migrator().HasTable(&T45CarbonInventory{}) {
		t.Fatalf("0 厂站空库守卫未生效，不应建表写数据")
	}

	// 写入 2 个厂站并重复调用两次，检查幂等性
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 10, Name: "平江厂", ShortName: "平江厂", Capacity: 12})
	db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 11, Name: "阳澄厂", ShortName: "阳澄厂", Capacity: 8})
	if err := PolishT45CarbonDemoData(db); err != nil {
		t.Fatalf("首次初始化失败: %v", err)
	}
	var f1, i1, g1, p1 int64
	db.Model(&T45CarbonFactor{}).Count(&f1)
	db.Model(&T45CarbonInventory{}).Count(&i1)
	db.Model(&T45GreenEnergyLedger{}).Count(&g1)
	db.Model(&T45EnergySavingProject{}).Count(&p1)

	if f1 != 8 || i1 != 6 || g1 != 6 || p1 != 5 {
		t.Fatalf("首次演示数据行数不符: factors=%d inv=%d green=%d proj=%d", f1, i1, g1, p1)
	}

	if err := PolishT45CarbonDemoData(db); err != nil {
		t.Fatalf("重复初始化失败: %v", err)
	}
	var f2, i2, g2, p2 int64
	db.Model(&T45CarbonFactor{}).Count(&f2)
	db.Model(&T45CarbonInventory{}).Count(&i2)
	db.Model(&T45GreenEnergyLedger{}).Count(&g2)
	db.Model(&T45EnergySavingProject{}).Count(&p2)

	if f2 != f1 || i2 != i1 || g2 != g1 || p2 != p1 {
		t.Fatalf("重复初始化出现重复行: factors=%d/%d inv=%d/%d green=%d/%d proj=%d/%d", f1, f2, i1, i2, g1, g2, p1, p2)
	}
}

// 2. 碳排放因子版本锁定、防修改、派生与旧版自动废止事务测试
func TestT45CarbonFactorLifecycleAndHardGates(t *testing.T) {
	ctx := t45CarbonTestEnv(t, false)
	db := ctx.h.DB

	// 查找当前已锁定的 EF-GRID-EC v2024.1
	var orig T45CarbonFactor
	if err := db.Where("factor_code = ? AND status = ?", "EF-GRID-EC", "locked").First(&orig).Error; err != nil {
		t.Fatal(err)
	}

	// 硬门禁：已锁定因子禁止 PUT 修改 -> 400
	code, _ := t45CarbonTestDoJSON(t, ctx.r, "PUT", "/api/biz/t45-carbon/factors/"+strconv.Itoa(int(orig.ID)), map[string]any{
		"value": 0.9999,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已锁定因子 PUT 应返回 400，实际 %d", code)
	}

	// 查找已废止因子，禁止 PUT 修改 -> 400
	var dep T45CarbonFactor
	if err := db.Where("status = ?", "deprecated").First(&dep).Error; err != nil {
		t.Fatal(err)
	}
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "PUT", "/api/biz/t45-carbon/factors/"+strconv.Itoa(int(dep.ID)), map[string]any{
		"name": "尝试篡改历史版",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已废止因子 PUT 应返回 400，实际 %d", code)
	}
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/factors/"+strconv.Itoa(int(dep.ID))+"/lock", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("已废止因子重新锁定应返回 400，实际 %d", code)
	}

	// 从锁定因子派生新版本 -> draft
	code, res := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/factors/"+strconv.Itoa(int(orig.ID))+"/fork", map[string]any{
		"value":     0.5550,
		"sourceDoc": "2026华东电网排放因子修订稿",
	})
	if code != http.StatusOK {
		t.Fatalf("派生新版本失败 (%d): %v", code, res)
	}
	forkData := res["data"].(map[string]any)
	forkID := int(forkData["id"].(float64))
	if forkData["status"] != "draft" {
		t.Fatalf("派生版本状态应为 draft，实际 %v", forkData["status"])
	}

	// 草稿版本允许 PUT 修改
	code, res = t45CarbonTestDoJSON(t, ctx.r, "PUT", "/api/biz/t45-carbon/factors/"+strconv.Itoa(forkID), map[string]any{
		"value": 0.5480,
	})
	if code != http.StatusOK {
		t.Fatalf("修改草稿因子失败 (%d): %v", code, res)
	}

	// 锁定新版本：事务内必须将原锁定版 EF-GRID-EC 自动置为 deprecated
	code, res = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/factors/"+strconv.Itoa(forkID)+"/lock", nil)
	if code != http.StatusOK {
		t.Fatalf("锁定新版本失败 (%d): %v", code, res)
	}
	var refreshedOrig, refreshedFork T45CarbonFactor
	db.First(&refreshedOrig, orig.ID)
	db.First(&refreshedFork, forkID)
	if refreshedOrig.Status != "deprecated" {
		t.Fatalf("原锁定版应被自动置为 deprecated，实际 %s", refreshedOrig.Status)
	}
	if refreshedFork.Status != "locked" || !t45CarbonAlmostEq(refreshedFork.Value, 0.5480, 1e-4) {
		t.Fatalf("新版本应锁定且值正确，实际 status=%s value=%f", refreshedFork.Status, refreshedFork.Value)
	}
}

// 3. 绿电台账物理上限与核证硬门禁 + 未核证绿电严禁抵扣测试
func TestT45CarbonGreenEnergyHardGatesAndInventoryOffset(t *testing.T) {
	ctx := t45CarbonTestEnv(t, false)
	month := "2026-08"

	// 物理上限校验：100 kW * 24 * 31 = 74400 kWh
	code, _ := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/green-energy", map[string]any{
		"plantId":      1,
		"month":        month,
		"sourceType":   "pv",
		"installedKw":  100,
		"generatedKwh": 80000,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超物理上限绿电登记应返回 400，实际 %d", code)
	}

	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/green-energy", map[string]any{
		"plantId":      1,
		"month":        month,
		"sourceType":   "pv",
		"installedKw":  100,
		"generatedKwh": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("发电量<=0 应返回 400，实际 %d", code)
	}

	// 登记 2 条绿电：第 1 条核证，第 2 条保持未核证草稿
	code, res1 := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/green-energy", map[string]any{
		"plantId":      1,
		"month":        month,
		"sourceType":   "pv",
		"installedKw":  1000,
		"generatedKwh": 100000,
	})
	if code != http.StatusOK {
		t.Fatalf("登记绿电 1 失败 (%d): %v", code, res1)
	}
	g1 := res1["data"].(map[string]any)
	g1ID := int(g1["id"].(float64))
	g1Avoided := g1["avoidedTco2e"].(float64)

	// 无 CertNo 核证应拦截 -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/green-energy/"+strconv.Itoa(g1ID)+"/verify", map[string]any{
		"certNo": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("空 CertNo 核证应返回 400，实际 %d", code)
	}

	// 填写非空 CertNo 核证通过
	code, resV := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/green-energy/"+strconv.Itoa(g1ID)+"/verify", map[string]any{
		"certNo": "GEC-TEST-2026-888",
	})
	if code != http.StatusOK || resV["data"].(map[string]any)["status"] != "verified" {
		t.Fatalf("绿电核证失败 (%d): %v", code, resV)
	}

	// 第 2 条未核证草稿
	code, res2 := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/green-energy", map[string]any{
		"plantId":      1,
		"month":        month,
		"sourceType":   "biogas_chp",
		"installedKw":  500,
		"generatedKwh": 120000,
	})
	if code != http.StatusOK {
		t.Fatalf("登记绿电 2 失败 (%d): %v", code, res2)
	}

	// 执行碳盘查核算：只能抵扣第 1 条已核证绿电
	code, invRes := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/inventories/calculate", map[string]any{
		"plantId":     1,
		"month":       month,
		"inflowWanM3": 200,
		"powerKwh":    500000,
		"codRemovedT": 400,
		"tnRemovedT":  50,
		"pacKg":       20000,
		"pamKg":       1000,
		"carbonKg":    25000,
		"naoclKg":     5000,
	})
	if code != http.StatusOK {
		t.Fatalf("碳盘查核算失败 (%d): %v", code, invRes)
	}
	inv := invRes["data"].(map[string]any)
	offset := inv["greenOffsetTco2e"].(float64)
	if !t45CarbonAlmostEq(offset, g1Avoided, 1e-3) {
		t.Fatalf("未核证绿电不应计入抵扣！期望 %.4f，实际 %.4f", g1Avoided, offset)
	}
	// 核算数值核验
	wantCh4 := 400 * 0.21
	wantN2o := 50 * 2.15
	wantPwr := 500000 * 0.5703 / 1000.0
	wantChem := (20000*1.12 + 1000*1.45 + 25000*1.08 + 5000*0.92) / 1000.0
	wantGross := wantCh4 + wantN2o + wantPwr + wantChem
	if !t45CarbonAlmostEq(inv["grossTco2e"].(float64), wantGross, 1e-2) {
		t.Fatalf("总排放核算不符: want %.4f got %.4f", wantGross, inv["grossTco2e"].(float64))
	}
}

// 4. 跨表联动、异人签发与已签发禁止覆盖核算测试
func TestT45CarbonInventoryCrossTableAndCertifyGates(t *testing.T) {
	ctx := t45CarbonTestEnv(t, true)
	db := ctx.h.DB
	month := "2026-09"

	inflow := 3000000.0 // 300 万m³
	power := 900000.0
	pac := 30000.0
	carbon := 40000.0
	db.Create(&T29b4MonthlyReport{
		PlantID: 1, Month: month,
		InflowTotal: &inflow, PowerTotal: &power, PacTotal: &pac, CarbonTotal: &carbon,
		Status: "approved",
	})
	db.Create(&T41ChemReconcile{
		PlantID: 1, PeriodMonth: month, ChemCode: "PAM", ChemName: "PAM", BookUsedKg: 1500, Status: "reconciled",
	})
	db.Create(&T41ChemReconcile{
		PlantID: 1, PeriodMonth: month, ChemCode: "NAOCL", ChemName: "次氯酸钠", BookUsedKg: 8000, Status: "reconciled",
	})

	// 缺省传入水量/电耗/药剂，验证跨表自动补齐
	code, res := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/inventories/calculate", map[string]any{
		"plantId":     1,
		"month":       month,
		"codRemovedT": 600,
		"tnRemovedT":  75,
	})
	if code != http.StatusOK {
		t.Fatalf("跨表核算失败 (%d): %v", code, res)
	}
	inv := res["data"].(map[string]any)
	invID := int(inv["id"].(float64))
	if !t45CarbonAlmostEq(inv["inflowWanM3"].(float64), 300, 1e-2) || !t45CarbonAlmostEq(inv["pamKg"].(float64), 1500, 1e-2) || !t45CarbonAlmostEq(inv["naoclKg"].(float64), 8000, 1e-2) {
		t.Fatalf("跨表取值未生效: inflow=%v pam=%v naocl=%v", inv["inflowWanM3"], inv["pamKg"], inv["naoclKg"])
	}
	if !strings.Contains(inv["factorSnapshotJson"].(string), "t29b4_monthly_reports") || !strings.Contains(inv["factorSnapshotJson"].(string), "t41_chem_reconciles") {
		t.Fatalf("口径快照应记录跨表来源: %s", inv["factorSnapshotJson"])
	}

	// 张三提交
	ctx.userID = 10
	code, res = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/inventories/"+strconv.Itoa(invID)+"/submit", nil)
	if code != http.StatusOK || res["data"].(map[string]any)["status"] != "submitted" {
		t.Fatalf("提交失败 (%d): %v", code, res)
	}

	// 硬门禁：张三自提自签 -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/inventories/"+strconv.Itoa(invID)+"/certify", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("同人自提自签应返回 400，实际 %d", code)
	}

	// 李四异人签发 -> 200 certified
	ctx.userID = 11
	code, res = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/inventories/"+strconv.Itoa(invID)+"/certify", nil)
	if code != http.StatusOK || res["data"].(map[string]any)["status"] != "certified" {
		t.Fatalf("异人签发失败 (%d): %v", code, res)
	}

	// 硬门禁：已签发报告禁止重新覆盖核算 -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/inventories/calculate", map[string]any{
		"plantId":     1,
		"month":       month,
		"inflowWanM3": 999,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已签发报告重算应返回 400，实际 %d", code)
	}

	// 总览查询验证
	code, ov := t45CarbonTestDoJSON(t, ctx.r, "GET", "/api/biz/t45-carbon/overview?month="+month, nil)
	if code != http.StatusOK {
		t.Fatalf("总览查询失败 (%d): %v", code, ov)
	}
	if ov["data"].(map[string]any)["summary"].(map[string]any)["certifiedCount"].(float64) < 1 {
		t.Fatalf("总览 certifiedCount 应 >= 1: %v", ov["data"])
	}
}

// 5. 节能降碳技改项目推进与 MRV 核验硬门禁测试
func TestT45CarbonProjectMrvLifecycleAndGates(t *testing.T) {
	ctx := t45CarbonTestEnv(t, false)

	code, res := t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects", map[string]any{
		"plantId":               1,
		"projName":              "平江厂二沉池变频改造",
		"category":              "泵组变频",
		"investWan":             90,
		"expectedSaveKwhYr":     300000,
		"expectedReduceTco2eYr": 171.09,
	})
	if code != http.StatusOK {
		t.Fatalf("新建技改项目失败 (%d): %v", code, res)
	}
	pid := int(res["data"].(map[string]any)["id"].(float64))

	// 硬门禁：planned 状态禁止直接 MRV 核验 -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/mrv-verify", map[string]any{
		"mrvBasis":            "测试依据",
		"actualReduceTco2eYr": 150,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("非 verifying 状态 MRV 核验应返回 400，实际 %d", code)
	}

	// planned -> implementing -> verifying
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/advance", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("推进至 implementing 失败: %d", code)
	}
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/advance", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("推进至 verifying 失败: %d", code)
	}

	// 硬门禁：空 mrvBasis -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/mrv-verify", map[string]any{
		"mrvBasis":            "  ",
		"actualReduceTco2eYr": 150,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("空 MrvBasis 应返回 400，实际 %d", code)
	}

	// 硬门禁：actualReduceTco2eYr <= 0 -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/mrv-verify", map[string]any{
		"mrvBasis":            "电表同比核算",
		"actualReduceTco2eYr": 0,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("实测减排量<=0 应返回 400，实际 %d", code)
	}

	// 正常 MRV 核验通过
	code, res = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/mrv-verify", map[string]any{
		"mrvBasis":            "依据 GB/T 28750 连续 90 天电表比对验证报告",
		"actualSaveKwhYr":     280000,
		"actualReduceTco2eYr": 159.68,
	})
	if code != http.StatusOK || res["data"].(map[string]any)["status"] != "verified" {
		t.Fatalf("MRV 核验失败 (%d): %v", code, res)
	}

	// 已核验项目禁止继续推进 -> 400
	code, _ = t45CarbonTestDoJSON(t, ctx.r, "POST", "/api/biz/t45-carbon/projects/"+strconv.Itoa(pid)+"/advance", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("已核验项目推进应返回 400，实际 %d", code)
	}
}

// 6. 跨厂越权 HTTP 403 拦截测试
func TestT45CarbonCrossPlantForbidden(t *testing.T) {
	ctx := t45CarbonTestEnv(t, false)
	db := ctx.h.DB

	// 当前用户仅授权厂站 1，尝试访问厂站 2
	var p2Inv T45CarbonInventory
	db.Where("plant_id = ?", 2).First(&p2Inv)
	var p2Green T45GreenEnergyLedger
	db.Where("plant_id = ?", 2).First(&p2Green)
	var p2Proj T45EnergySavingProject
	db.Where("plant_id = ?", 2).First(&p2Proj)

	cases := []struct {
		method string
		url    string
		body   any
	}{
		{"GET", "/api/biz/t45-carbon/overview?plantId=2", nil},
		{"GET", "/api/biz/t45-carbon/inventories?plantId=2", nil},
		{"POST", "/api/biz/t45-carbon/inventories/calculate", map[string]any{"plantId": 2, "month": "2026-11"}},
		{"POST", "/api/biz/t45-carbon/inventories/" + strconv.Itoa(int(p2Inv.ID)) + "/submit", nil},
		{"POST", "/api/biz/t45-carbon/inventories/" + strconv.Itoa(int(p2Inv.ID)) + "/certify", nil},
		{"GET", "/api/biz/t45-carbon/green-energy?plantId=2", nil},
		{"POST", "/api/biz/t45-carbon/green-energy", map[string]any{"plantId": 2, "month": "2026-11", "sourceType": "pv", "installedKw": 100, "generatedKwh": 5000}},
		{"POST", "/api/biz/t45-carbon/green-energy/" + strconv.Itoa(int(p2Green.ID)) + "/verify", map[string]any{"certNo": "X-403"}},
		{"GET", "/api/biz/t45-carbon/projects?plantId=2", nil},
		{"POST", "/api/biz/t45-carbon/projects", map[string]any{"plantId": 2, "projName": "越权项目", "category": "精准曝气"}},
		{"POST", "/api/biz/t45-carbon/projects/" + strconv.Itoa(int(p2Proj.ID)) + "/advance", map[string]any{}},
		{"POST", "/api/biz/t45-carbon/projects/" + strconv.Itoa(int(p2Proj.ID)) + "/mrv-verify", map[string]any{"mrvBasis": "越权", "actualReduceTco2eYr": 10}},
	}
	for _, tc := range cases {
		code, _ := t45CarbonTestDoJSON(t, ctx.r, tc.method, tc.url, tc.body)
		if code != http.StatusForbidden {
			t.Errorf("%s %s 应返回 403 越权拦截，实际 %d", tc.method, tc.url, code)
		}
	}
}
