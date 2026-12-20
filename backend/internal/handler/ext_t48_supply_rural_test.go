package handler

import (
	"bytes"
	"encoding/json"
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

type t48SupRurTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t48SupRurSetupTest(t *testing.T, seedDemo bool) *t48SupRurTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t48suprur_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "lujianping", Name: "陆建平", RoleID: 1, OrgID: 1})

	ctx := &t48SupRurTestCtx{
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
	ctx.h.registerT48SupplyRural(api)
	if !seedDemo {
		db.Where("1 = 1").Delete(&T49RuralPatrolLog{})
		db.Where("1 = 1").Delete(&T49SupplyFilterDisinfect{})
		db.Where("1 = 1").Delete(&T48RuralSeasonalStop{})
		db.Where("1 = 1").Delete(&T48RuralFeeCollection{})
		db.Where("1 = 1").Delete(&T48RuralStationProfile{})
		db.Where("1 = 1").Delete(&T48Gb5749FullReport{})
		db.Where("1 = 1").Delete(&T48WaterIntakePermit{})
		db.Where("1 = 1").Delete(&T48SupplyPlantLog{})
	}
	return ctx
}

func t48SupRurDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t48SupRurData(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	m, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 data 对象: %v", out)
	}
	return m
}

func TestT48SupRurPlantLogGates(t *testing.T) {
	ctx := t48SupRurSetupTest(t, false)

	// 跨厂新增 403
	code, _ := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs", map[string]any{
		"plantId":        2,
		"waterworksName": "相城水厂",
		"logDate":        "2026-12-20",
		"rawWaterWanM3":  20,
		"treatedWanM3":   19,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新增制水日志应返回 403，实际 %d", code)
	}

	// 产水 > 取原水 拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs", map[string]any{
		"plantId":        1,
		"waterworksName": "白洋湾水厂",
		"logDate":        "2026-12-20",
		"rawWaterWanM3":  30,
		"treatedWanM3":   31,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("产水大于取原水应拦 400，实际 %d", code)
	}

	// 水质超标记录创建后无说明禁止 confirm 拦 400
	code, out := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs", map[string]any{
		"logCode":         "SP-TEST-BADQ",
		"plantId":         1,
		"waterworksName":  "白洋湾水厂",
		"logDate":         "2026-12-20",
		"designCapWanM3D": 40,
		"rawWaterWanM3":   35,
		"treatedWanM3":    33.6,
		"outTurbidityNtu": 1.35,
		"outResidualCl":   0.2,
		"pipeEndCl":       0.03,
	})
	if code != http.StatusOK {
		t.Fatalf("创建水质超标草稿失败: %d %v", code, out)
	}
	d := t48SupRurData(t, out)
	if pass, _ := d["qualityPass"].(bool); pass {
		t.Fatalf("出厂浊度/余氯超标时 qualityPass 应为 false")
	}
	if sr, _ := d["selfUseRatePct"].(float64); sr != 4.0 {
		t.Fatalf("自用水率计算错误，期望 4.0，实际 %v", sr)
	}
	badID := uint(d["id"].(float64))

	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs/"+t48SupRurItoaUint(badID)+"/confirm", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("水质超标无说明禁确认应拦 400，实际 %d", code)
	}

	// 补齐处置说明后允许确认
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs/"+t48SupRurItoaUint(badID)+"/confirm", map[string]any{
		"note": "已加大排泥频次并切换炭砂滤池应急补氯，复检浊度0.18 NTU合格。",
	})
	if code != http.StatusOK {
		t.Fatalf("补充说明后确认失败: %d %v", code, out)
	}
	if st, _ := t48SupRurData(t, out)["status"].(string); st != "confirmed" {
		t.Fatalf("确认后状态应为 confirmed，实际 %s", st)
	}

	// 正常合格日志直接确认
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs", map[string]any{
		"logCode":         "SP-TEST-OK",
		"plantId":         1,
		"waterworksName":  "白洋湾水厂",
		"logDate":         "2026-12-20",
		"rawWaterWanM3":   40,
		"treatedWanM3":    38.8,
		"outTurbidityNtu": 0.14,
		"outResidualCl":   0.65,
		"pipeEndCl":       0.25,
	})
	if code != http.StatusOK {
		t.Fatalf("创建正常日志失败: %d %v", code, out)
	}
	okData := t48SupRurData(t, out)
	if sr, _ := okData["selfUseRatePct"].(float64); sr != 3.0 {
		t.Fatalf("自用水率期望 3.0，实际 %v", sr)
	}
	if pass, _ := okData["qualityPass"].(bool); !pass {
		t.Fatalf("合格水质 qualityPass 应为 true")
	}
	okID := uint(okData["id"].(float64))
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs/"+t48SupRurItoaUint(okID)+"/confirm", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("合格日志直接确认应返回 200，实际 %d", code)
	}
}

func TestT48SupRurIntakePermitGates(t *testing.T) {
	ctx := t48SupRurSetupTest(t, false)
	future := time.Now().AddDate(2, 0, 0).Format("2006-01-02")
	soon := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	past := time.Now().AddDate(0, 0, -5).Format("2006-01-02")

	// 配额 <= 0 拦 400
	code, _ := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits", map[string]any{
		"permitCode":        "WL-BAD-01",
		"plantId":           1,
		"waterworksName":    "白洋湾水厂",
		"sourceName":        "太湖金墅港水源地",
		"sourceType":        "lake",
		"waterQualityGrade": "II",
		"annualQuotaWanM3":  0,
		"validFrom":         "2024-01-01",
		"validUntil":        future,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("配额 <= 0 应拦 400，实际 %d", code)
	}

	// 日期倒挂拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits", map[string]any{
		"permitCode":        "WL-BAD-02",
		"plantId":           1,
		"waterworksName":    "白洋湾水厂",
		"sourceName":        "太湖金墅港水源地",
		"sourceType":        "lake",
		"waterQualityGrade": "II",
		"annualQuotaWanM3":  1000,
		"validFrom":         "2026-05-01",
		"validUntil":        "2026-05-01",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("有效期止<=起应拦 400，实际 %d", code)
	}

	// 正常创建并验证 expiring / expired 自动状态
	code, out := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits", map[string]any{
		"permitCode":        "WL-TEST-EXP",
		"plantId":           1,
		"waterworksName":    "白洋湾水厂",
		"sourceName":        "太湖金墅港水源地",
		"sourceType":        "lake",
		"waterQualityGrade": "II",
		"annualQuotaWanM3":  1000,
		"usedYtdWanM3":      900,
		"validFrom":         "2022-01-01",
		"validUntil":        soon,
	})
	if code != http.StatusOK || t48SupRurData(t, out)["status"] != "expiring" {
		t.Fatalf("临期许可证状态应为 expiring: %d %v", code, out)
	}
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits", map[string]any{
		"permitCode":        "WL-TEST-OLD",
		"plantId":           1,
		"waterworksName":    "白洋湾水厂",
		"sourceName":        "太湖渔洋山水源地",
		"sourceType":        "lake",
		"waterQualityGrade": "II",
		"annualQuotaWanM3":  1000,
		"usedYtdWanM3":      500,
		"validFrom":         "2020-01-01",
		"validUntil":        past,
	})
	if code != http.StatusOK || t48SupRurData(t, out)["status"] != "expired" {
		t.Fatalf("过期许可证状态应为 expired: %d %v", code, out)
	}

	// 创建 valid 许可并测试超配额应急说明门禁
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits", map[string]any{
		"permitCode":        "WL-TEST-OK",
		"plantId":           1,
		"waterworksName":    "白洋湾水厂",
		"sourceName":        "太湖金墅港水源地",
		"sourceType":        "lake",
		"waterQualityGrade": "II",
		"annualQuotaWanM3":  1000,
		"usedYtdWanM3":      950,
		"validFrom":         "2024-01-01",
		"validUntil":        future,
	})
	if code != http.StatusOK {
		t.Fatalf("创建取水许可失败: %d %v", code, out)
	}
	pid := uint(t48SupRurData(t, out)["id"].(float64))

	// 超配额缺应急说明 拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits/"+t48SupRurItoaUint(pid)+"/record-intake", map[string]any{
		"deltaWanM3": 80,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超配额缺说明应拦 400，实际 %d", code)
	}

	// 填写应急说明后自动切换为 over_quota
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/intake-permits/"+t48SupRurItoaUint(pid)+"/record-intake", map[string]any{
		"deltaWanM3": 80,
		"note":       "夏季极端高温保供应急取水，已向江苏省水利厅报备调增。",
	})
	if code != http.StatusOK {
		t.Fatalf("超配额带说明登记失败: %d %v", code, out)
	}
	d := t48SupRurData(t, out)
	if d["status"] != "over_quota" || d["usagePct"] != 103.0 {
		t.Fatalf("状态或占用率错误: status=%v usagePct=%v", d["status"], d["usagePct"])
	}
}

func TestT48SupRurGb5749Gates(t *testing.T) {
	ctx := t48SupRurSetupTest(t, false)

	// 拒绝 106 项 (旧版 GB 5749-2006)
	code, _ := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports", map[string]any{
		"reportCode":     "QA-BAD-106",
		"plantId":        1,
		"waterworksName": "白洋湾水厂",
		"samplePoint":    "出厂水",
		"reportType":     "full_97",
		"sampleDate":     "2026-12-10",
		"labName":        "国家城市供水水质监测网苏州监测站",
		"totalItems":     106,
		"passedItems":    106,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("GB 5749-2022 必须拒绝 106 项，实际 %d", code)
	}

	// 拒绝 GB 5749-2006 标准版本
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports", map[string]any{
		"reportCode":      "QA-BAD-2006",
		"plantId":         1,
		"waterworksName":  "白洋湾水厂",
		"samplePoint":     "出厂水",
		"reportType":      "full_97",
		"standardVersion": "GB 5749-2006",
		"sampleDate":      "2026-12-10",
		"labName":         "国家城市供水水质监测网苏州监测站",
		"totalItems":      97,
		"passedItems":     97,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("必须拒绝 GB 5749-2006 版本，实际 %d", code)
	}

	// 录入一份 97 项全分析（含 1 项不合格）
	code, out := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports", map[string]any{
		"reportCode":     "QA-TEST-97-FAIL",
		"plantId":        1,
		"waterworksName": "白洋湾水厂",
		"samplePoint":    "出厂水",
		"reportType":     "full_97",
		"sampleDate":     "2026-12-10",
		"labName":        "国家城市供水水质监测网苏州监测站",
		"cmaCertNo":      "202410088231",
		"totalItems":     97,
		"passedItems":    96,
		"failedSummary":  "2-甲基异莰醇 12.4 ng/L 略高于参考值 10 ng/L",
		"testerName":     "顾建华",
	})
	if code != http.StatusOK {
		t.Fatalf("录入 97 项报告失败: %d %v", code, out)
	}
	rid := uint(t48SupRurData(t, out)["id"].(float64))

	// 同人审核拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports/"+t48SupRurItoaUint(rid)+"/review", map[string]any{
		"reviewerName": "顾建华",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人审核应拦 400，实际 %d", code)
	}

	// 异人审核通过
	ctx.userID = 11
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports/"+t48SupRurItoaUint(rid)+"/review", map[string]any{
		"reviewerName": "陆建平",
	})
	if code != http.StatusOK {
		t.Fatalf("异人审核应返回 200，实际 %d", code)
	}

	// 不合格报告无整改说明禁公示拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports/"+t48SupRurItoaUint(rid)+"/publish", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("不合格缺整改说明禁公示应拦 400，实际 %d", code)
	}

	// 填写整改说明后成功公示
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports/"+t48SupRurItoaUint(rid)+"/publish", map[string]any{
		"rectifyNote": "已投加粉末活性炭应急吸附，次日复检2-甲基异莰醇降至2.8 ng/L合格。",
	})
	if code != http.StatusOK || t48SupRurData(t, out)["status"] != "published" {
		t.Fatalf("填写整改说明后应公示成功: %d %v", code, out)
	}
}

func TestT48SupRurFeeAndSeasonalStopLinkage(t *testing.T) {
	ctx := t48SupRurSetupTest(t, false)

	// 创建农村农污站档案
	code, out := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-stations", map[string]any{
		"stationCode":       "RF-TEST-001",
		"plantId":           1,
		"townName":          "东山镇",
		"villageName":       "陆巷村",
		"stationName":       "陆巷东组农污处理站",
		"stationCategory":   "rural_sewage",
		"designCapM3D":      100,
		"processType":       "MBR一体化",
		"householdsCovered": 150,
		"populationCovered": 480,
		"powerOnline":       true,
		"flowOnline":        true,
		"runStatus":         "running",
	})
	if code != http.StatusOK {
		t.Fatalf("新增农村站点失败: %d %v", code, out)
	}

	// 跨厂新增农村站点 403
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-stations", map[string]any{
		"stationCode":     "RF-CROSS-001",
		"plantId":         2,
		"townName":        "望亭镇",
		"villageName":     "迎湖村",
		"stationName":     "跨厂站点",
		"stationCategory": "rural_supply",
		"designCapM3D":    500,
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新增农村站点应返回 403，实际 %d", code)
	}

	// 农村水费：实收 > 应收 拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-fees", map[string]any{
		"collectionCode":    "RS-BAD-01",
		"plantId":           1,
		"stationCode":       "RF-TEST-001",
		"townName":          "东山镇",
		"villageName":       "陆巷村",
		"period":            "2026-11",
		"totalHouseholds":   200,
		"meteredHouseholds": 190,
		"receivableYuan":    10000,
		"collectedYuan":     10500,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("实收 > 应收应拦 400，实际 %d", code)
	}

	// 正常创建水费记录并校验装表率与收缴率
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-fees", map[string]any{
		"collectionCode":    "RS-TEST-01",
		"plantId":           1,
		"stationCode":       "RF-TEST-001",
		"townName":          "东山镇",
		"villageName":       "陆巷村",
		"period":            "2026-11",
		"totalHouseholds":   200,
		"meteredHouseholds": 190,
		"receivableYuan":    10000,
		"collectedYuan":     8500,
	})
	if code != http.StatusOK {
		t.Fatalf("创建农村水费记录失败: %d %v", code, out)
	}
	fd := t48SupRurData(t, out)
	if fd["meterRatePct"] != 95.0 || fd["collectionRatePct"] != 85.0 {
		t.Fatalf("装表率/收缴率错误: %v %v", fd["meterRatePct"], fd["collectionRatePct"])
	}
	feeID := uint(fd["id"].(float64))

	// 收缴增量超应收拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-fees/"+t48SupRurItoaUint(feeID)+"/record-collect", map[string]any{
		"deltaYuan": 2000,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("累计收缴超应收应拦 400，实际 %d", code)
	}

	// 正常补缴至 100% 自动变为 verified
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-fees/"+t48SupRurItoaUint(feeID)+"/record-collect", map[string]any{
		"deltaYuan": 1500,
	})
	if code != http.StatusOK || t48SupRurData(t, out)["status"] != "verified" || t48SupRurData(t, out)["collectionRatePct"] != 100.0 {
		t.Fatalf("结清后应自动变为 verified 且 100%%: %d %v", code, out)
	}

	// 季节性停运报备：缺少应急保障措施拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/seasonal-stops", map[string]any{
		"reportCode":       "SS-BAD-01",
		"plantId":          1,
		"stationCode":      "RF-TEST-001",
		"actionType":       "seasonal_stop",
		"reasonCategory":   "winter_low_temp",
		"reasonDetail":     "低温进水不足",
		"plannedStartDate": "2026-12-20",
		"plannedEndDate":   "2027-02-20",
		"minInflowM3D":     3.2,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺少应急保障措施应拦 400，实际 %d", code)
	}

	// 正常提交季节性停运报备
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/seasonal-stops", map[string]any{
		"reportCode":        "SS-TEST-01",
		"plantId":           1,
		"stationCode":       "RF-TEST-001",
		"actionType":        "seasonal_stop",
		"reasonCategory":    "winter_low_temp",
		"reasonDetail":      "冬季气温骤降且进水量低于设计规模5%",
		"plannedStartDate":  "2026-12-20",
		"plannedEndDate":    "2027-02-20",
		"minInflowM3D":      3.2,
		"envBackupMeasures": "调节池暂存，每7日吸污车转运至镇污水厂处置。",
		"applicantName":     "顾建华",
	})
	if code != http.StatusOK {
		t.Fatalf("提交季节性停运报备失败: %d %v", code, out)
	}
	sid := uint(t48SupRurData(t, out)["id"].(float64))

	// 同人审批拦 400
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/seasonal-stops/"+t48SupRurItoaUint(sid)+"/approve", map[string]any{
		"approverName": "顾建华",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人审批应拦 400，实际 %d", code)
	}

	// 异人批准
	ctx.userID = 11
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/seasonal-stops/"+t48SupRurItoaUint(sid)+"/approve", map[string]any{
		"approverName": "陆建平",
		"reviewNote":   "措施合规，批准报备。",
	})
	if code != http.StatusOK {
		t.Fatalf("异人批准失败: %d", code)
	}

	// 启用停运 -> 事务联动更新站点 run_status 为 seasonal_stop
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/seasonal-stops/"+t48SupRurItoaUint(sid)+"/activate", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("启用停运失败: %d", code)
	}
	var st T48RuralStationProfile
	ctx.h.DB.Where("station_code = ?", "RF-TEST-001").First(&st)
	if st.RunStatus != "seasonal_stop" {
		t.Fatalf("启用停运后站点状态应联动为 seasonal_stop，实际 %s", st.RunStatus)
	}

	// 复运恢复 -> 事务联动恢复站点 run_status 为 running
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/seasonal-stops/"+t48SupRurItoaUint(sid)+"/resume", map[string]any{
		"reviewNote": "春季水温回升，恢复正常运行并完成进出水比对验收。",
	})
	if code != http.StatusOK {
		t.Fatalf("复运恢复失败: %d", code)
	}
	ctx.h.DB.Where("station_code = ?", "RF-TEST-001").First(&st)
	if st.RunStatus != "running" {
		t.Fatalf("复运恢复后站点状态应联动为 running，实际 %s", st.RunStatus)
	}
}

func TestT48SupRurPolishEmptyGuardAndIdempotent(t *testing.T) {
	// 1. nil db 守卫
	if err := PolishT48SupplyRuralDemoData(nil); err != nil {
		t.Fatalf("nil db 应直接返回 nil: %v", err)
	}

	// 2. 无 plants 表守卫（绝不调用 AutoMigrate）
	emptyDB, err := gorm.Open(sqlite.Open("file:t48_empty_noplant?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT48SupplyRuralDemoData(emptyDB); err != nil {
		t.Fatalf("无 plants 表应返回 nil: %v", err)
	}
	if emptyDB.Migrator().HasTable("t48_supply_plant_logs") {
		t.Fatalf("空库守卫失效：无 plants 表时不应建表")
	}

	// 3. plants 表 0 行守卫
	if err := emptyDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT48SupplyRuralDemoData(emptyDB); err != nil {
		t.Fatalf("0 行厂站应返回 nil: %v", err)
	}
	if emptyDB.Migrator().HasTable("t48_supply_plant_logs") {
		t.Fatalf("空库守卫失效：0 行厂站时不应建表")
	}

	// 4. 有厂站幂等写入验证
	ctx := t48SupRurSetupTest(t, true)
	if err := PolishT48SupplyRuralDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次幂等执行失败: %v", err)
	}
	var c1, c2, c3, c4, c5, c6, c7, c8 int64
	ctx.h.DB.Model(&T48SupplyPlantLog{}).Count(&c1)
	ctx.h.DB.Model(&T48WaterIntakePermit{}).Count(&c2)
	ctx.h.DB.Model(&T48Gb5749FullReport{}).Count(&c3)
	ctx.h.DB.Model(&T48RuralStationProfile{}).Count(&c4)
	ctx.h.DB.Model(&T48RuralFeeCollection{}).Count(&c5)
	ctx.h.DB.Model(&T48RuralSeasonalStop{}).Count(&c6)
	ctx.h.DB.Model(&T49SupplyFilterDisinfect{}).Count(&c7)
	ctx.h.DB.Model(&T49RuralPatrolLog{}).Count(&c8)
	if c1 != 16 || c2 != 6 || c3 != 6 || c4 != 10 || c5 != 10 || c6 != 5 || c7 != 12 || c8 != 16 {
		t.Fatalf("幂等写入计数异常: logs=%d permits=%d reports=%d stations=%d fees=%d stops=%d filters=%d patrols=%d", c1, c2, c3, c4, c5, c6, c7, c8)
	}

	// 4b. 校验历史空 categories_json 可幂等回填
	ctx.h.DB.Model(&T48Gb5749FullReport{}).Where("report_code = ?", "QA-GB5749-2026H2-01").Update("categories_json", "")
	if err := PolishT48SupplyRuralDemoData(ctx.h.DB); err != nil {
		t.Fatalf("categories_json 回填重入失败: %v", err)
	}
	var rep97 T48Gb5749FullReport
	ctx.h.DB.Where("report_code = ?", "QA-GB5749-2026H2-01").First(&rep97)
	if strings.TrimSpace(rep97.CategoriesJson) == "" || !strings.Contains(rep97.CategoriesJson, "microbial") {
		t.Fatalf("97项报告 categories_json 幂等回填失败: %s", rep97.CategoriesJson)
	}

	// 5. 总览接口校验
	ctx.plants = []uint{1, 2}
	code, out := t48SupRurDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-supply-rural/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("overview 接口失败: %d %v", code, out)
	}
	ov := t48SupRurData(t, out)
	if ov["gb5749Full97Count"] != float64(2) || ov["overQuotaCount"] != float64(1) || ov["seasonalStopActive"] != float64(1) {
		t.Fatalf("overview 统计异常: %v", ov)
	}
	if ov["filterDisinfectCount"] != float64(12) || ov["ruralPatrolCount"] != float64(16) {
		t.Fatalf("overview T49 新增统计异常: filter=%v patrol=%v", ov["filterDisinfectCount"], ov["ruralPatrolCount"])
	}
	if _, ok := ov["ctPassRatePct"]; !ok {
		t.Fatalf("overview 缺少 ctPassRatePct")
	}
	if _, ok := ov["avgPumpEffPct"]; !ok {
		t.Fatalf("overview 缺少 avgPumpEffPct")
	}
	if _, ok := ov["ruralRecentTrend"]; !ok {
		t.Fatalf("overview 缺少 ruralRecentTrend")
	}
}

func TestT49SupRurFilterCtAndRuralPatrol(t *testing.T) {
	ctx := t48SupRurSetupTest(t, false)

	// 1. 参数门禁：停留时间<=0 / 折流系数>1 / 滤后浊度>滤前浊度拦 400
	code, _ := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect", map[string]any{
		"plantId": 1, "waterworksName": "白洋湾水厂", "recordDate": "2026-12-20", "filterGroup": "1# V型滤池",
		"preTurbidityNtu": 1.2, "postTurbidityNtu": 0.12, "contactTankMin": 0, "baffleFactor": 0.6, "disinfectClMgL": 0.6, "waterTempC": 8.5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("停留时间<=0 应拦 400，实际 %d", code)
	}
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect", map[string]any{
		"plantId": 1, "waterworksName": "白洋湾水厂", "recordDate": "2026-12-20", "filterGroup": "1# V型滤池",
		"preTurbidityNtu": 1.2, "postTurbidityNtu": 0.12, "contactTankMin": 40, "baffleFactor": 1.2, "disinfectClMgL": 0.6, "waterTempC": 8.5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("折流系数>1 应拦 400，实际 %d", code)
	}
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect", map[string]any{
		"plantId": 1, "waterworksName": "白洋湾水厂", "recordDate": "2026-12-20", "filterGroup": "1# V型滤池",
		"preTurbidityNtu": 0.5, "postTurbidityNtu": 0.8, "contactTankMin": 40, "baffleFactor": 0.6, "disinfectClMgL": 0.6, "waterTempC": 8.5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("滤后浊度高于滤前浊度未强制放行应拦 400，实际 %d", code)
	}

	// 2. 低温 (<10℃) CT 自动核定 15.0：0.5 * 40 * 0.6 = 12.0 < 15.0 -> ctPass=false, status=warning
	code, out := t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect", map[string]any{
		"recordCode": "PROC-T49-COLD", "plantId": 1, "waterworksName": "白洋湾水厂", "recordDate": "2026-12-20", "filterGroup": "1# V型滤池",
		"filterRunHours": 36, "preTurbidityNtu": 1.5, "postTurbidityNtu": 0.12, "headLossM": 1.9,
		"backwashMinutes": 16, "initialDrainMin": 5, "contactTankMin": 40, "baffleFactor": 0.6,
		"disinfectClMgL": 0.5, "waterTempC": 8.5, "pumpEffPct": 80.2, "clearTankLevelPct": 62,
	})
	if code != http.StatusOK {
		t.Fatalf("低温工艺记录创建失败: %d %v", code, out)
	}
	fd := t48SupRurData(t, out)
	if fd["ctValue"] != 12.0 || fd["ctRequired"] != 15.0 || fd["ctPass"] != false || fd["status"] != "warning" {
		t.Fatalf("低温 CT 精算异常: %v", fd)
	}
	fid := uint(fd["id"].(float64))

	// 3. 整改闭环补氯复检 -> 重新精算 CT: 0.7 * 40 * 0.6 = 16.8 >= 15.0 -> ctPass=true, status=rectified
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect/"+t48SupRurItoaUint(fid)+"/rectify", map[string]any{
		"disinfectClMgL": 0.7, "postTurbidityNtu": 0.11, "note": "上调补氯泵频率并复检达标",
	})
	if code != http.StatusOK {
		t.Fatalf("整改闭环失败: %d %v", code, out)
	}
	rfd := t48SupRurData(t, out)
	if rfd["ctValue"] != 16.8 || rfd["ctPass"] != true || rfd["status"] != "rectified" {
		t.Fatalf("整改后 CT 重算异常: %v", rfd)
	}

	// 4. 常温 (>=10℃) CT 自动核定 10.0：0.5 * 40 * 0.6 = 12.0 >= 10.0 -> ctPass=true, status=normal
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect", map[string]any{
		"recordCode": "PROC-T49-WARM", "plantId": 1, "waterworksName": "白洋湾水厂", "recordDate": "2026-12-20", "filterGroup": "2# 炭砂生物滤池",
		"filterRunHours": 32, "preTurbidityNtu": 1.4, "postTurbidityNtu": 0.13, "headLossM": 1.8,
		"backwashMinutes": 15, "initialDrainMin": 5, "contactTankMin": 40, "baffleFactor": 0.6,
		"disinfectClMgL": 0.5, "waterTempC": 16.0, "pumpEffPct": 81.5, "clearTankLevelPct": 65,
	})
	if code != http.StatusOK {
		t.Fatalf("常温工艺记录创建失败: %d %v", code, out)
	}
	wfd := t48SupRurData(t, out)
	if wfd["ctRequired"] != 10.0 || wfd["ctPass"] != true || wfd["status"] != "normal" {
		t.Fatalf("常温 CT 精算异常: %v", wfd)
	}

	// 5. 强制录入滤后高于滤前异常（带说明放行）
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/filter-disinfect", map[string]any{
		"recordCode": "PROC-T49-FORCE", "plantId": 1, "waterworksName": "白洋湾水厂", "recordDate": "2026-12-20", "filterGroup": "超滤膜组A",
		"preTurbidityNtu": 0.5, "postTurbidityNtu": 0.7, "contactTankMin": 40, "baffleFactor": 0.6,
		"disinfectClMgL": 0.7, "waterTempC": 12.0, "pumpEffPct": 78, "clearTankLevelPct": 60,
		"forceAbnormal": true, "note": "反洗初滤水阀门短时回漏复核留痕",
	})
	if code != http.StatusOK {
		t.Fatalf("forceAbnormal=true 且填说明应放行，实际 %d", code)
	}

	// 6. 制水日报全景详情聚合接口
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/plant-logs", map[string]any{
		"logCode": "SP-T49-DET", "plantId": 1, "waterworksName": "白洋湾水厂", "logDate": "2026-12-20",
		"designCapWanM3D": 40, "rawWaterWanM3": 35, "treatedWanM3": 34, "outTurbidityNtu": 0.12, "outResidualCl": 0.6, "pipeEndCl": 0.25,
	})
	if code != http.StatusOK {
		t.Fatalf("创建制水日志失败: %d %v", code, out)
	}
	logID := uint(t48SupRurData(t, out)["id"].(float64))
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-supply-rural/plant-logs/"+t48SupRurItoaUint(logID)+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("制水日报详情接口失败: %d %v", code, out)
	}
	ldet := t48SupRurData(t, out)
	if ldet["selfUseWanM3"] != 1.0 {
		t.Fatalf("质量守恒自用水量计算错误: %v", ldet["selfUseWanM3"])
	}
	if fls, ok := ldet["recentFilters"].([]any); !ok || len(fls) != 3 {
		t.Fatalf("制水详情应关联最近 3 条滤池记录，实际 %v", ldet["recentFilters"])
	}

	// 7. GB 5749-2022 97项结构化分组校核：3+15+17+2+6 = 43 常规 + 54 扩展 = 97
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/gb5749-reports", map[string]any{
		"reportCode": "QA-T49-97", "plantId": 1, "waterworksName": "白洋湾水厂", "samplePoint": "出厂水",
		"reportType": "full_97", "sampleDate": "2026-12-20", "labName": "国家城市供水水质监测网苏州监测站",
		"totalItems": 97, "passedItems": 97, "testerName": "顾建华",
	})
	if code != http.StatusOK {
		t.Fatalf("创建 97 项报告失败: %d %v", code, out)
	}
	repID := uint(t48SupRurData(t, out)["id"].(float64))
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-supply-rural/gb5749-reports/"+t48SupRurItoaUint(repID)+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("97项报告详情接口失败: %d %v", code, out)
	}
	rdet := t48SupRurData(t, out)
	if rdet["routineCount"] != float64(43) || rdet["extCount"] != float64(54) {
		t.Fatalf("GB 5749-2022 分组口径错误: routine=%v ext=%v", rdet["routineCount"], rdet["extCount"])
	}
	cats, _ := rdet["categories"].([]any)
	if len(cats) != 6 {
		t.Fatalf("97项报告应含 6 大分组(常规5组+扩展1组)，实际 %d", len(cats))
	}

	// 8. 农村巡检门禁 + 自动刷新 LastPatrolDate + 一站一档 360° 聚合接口
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-patrols", map[string]any{
		"stationCode": "RF-NOT-EXIST", "patrolDate": "2026-12-20", "patrolType": "routine",
	})
	if code != http.StatusNotFound {
		t.Fatalf("不存在站点巡检应返回 404，实际 %d", code)
	}

	// 创建本厂站点与跨厂站点
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-stations", map[string]any{
		"stationCode": "RF-T49-01", "plantId": 1, "townName": "金庭镇", "villageName": "明月湾村",
		"stationName": "明月湾农污测试站", "stationCategory": "rural_sewage", "designCapM3D": 150,
		"processType": "A2O+湿地", "lastPatrolDate": "2026-12-01",
	})
	if code != http.StatusOK {
		t.Fatalf("创建农村站点失败: %d %v", code, out)
	}
	stID := uint(t48SupRurData(t, out)["id"].(float64))

	ctx.h.DB.Create(&T48RuralStationProfile{
		StationCode: "RF-T49-OTHER", PlantID: 2, TownName: "望亭镇", VillageName: "迎湖村",
		StationName: "跨厂站点", StationCategory: "rural_sewage", DesignCapM3D: 80, RunStatus: "running",
	})
	code, _ = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-patrols", map[string]any{
		"stationCode": "RF-T49-OTHER", "patrolDate": "2026-12-20", "patrolType": "routine",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂巡检登记应返回 403，实际 %d", code)
	}

	// 正常登记巡检 -> 自动刷新 LastPatrolDate
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-patrols", map[string]any{
		"patrolCode": "RPTL-T49-01", "stationCode": "RF-T49-01", "patrolDate": "2026-12-19", "patrolType": "quality_check",
		"powerMeterKwh": 1200.5, "flowMeterM3": 3400.2, "blowerPumpOk": true, "fenceOdorOk": true,
		"tailwaterDest": "农田灌溉回用", "inCodMgL": 210, "outCodMgL": 29.5, "outNh3nMgL": 2.4, "outTurbidityNtu": 3.1,
		"photoVoucher": "IMG-T49-01",
	})
	if code != http.StatusOK {
		t.Fatalf("正常巡检登记失败: %d %v", code, out)
	}
	if pass, _ := t48SupRurData(t, out)["passFlag"].(bool); !pass {
		t.Fatalf("合格快检 passFlag 应为 true")
	}

	// 校验主表 last_patrol_date 自动更新
	var refreshed T48RuralStationProfile
	ctx.h.DB.First(&refreshed, stID)
	if refreshed.LastPatrolDate != "2026-12-19" {
		t.Fatalf("巡检写入后主档 LastPatrolDate 应刷新为 2026-12-19，实际 %s", refreshed.LastPatrolDate)
	}

	// 异常快检（出水 COD 超 50）-> passFlag=false
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-supply-rural/rural-patrols", map[string]any{
		"patrolCode": "RPTL-T49-02", "stationCode": "RF-T49-01", "patrolDate": "2026-12-20", "patrolType": "fault_inspect",
		"blowerPumpOk": false, "fenceOdorOk": true, "outCodMgL": 65.0, "outNh3nMgL": 9.2,
	})
	if code != http.StatusOK {
		t.Fatalf("异常巡检登记失败: %d %v", code, out)
	}
	if pass, _ := t48SupRurData(t, out)["passFlag"].(bool); pass {
		t.Fatalf("异常巡检 passFlag 应为 false")
	}

	// 一站一档 360° 详情聚合接口验证
	code, out = t48SupRurDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-supply-rural/rural-stations/"+t48SupRurItoaUint(stID)+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("一站一档详情聚合接口失败: %d %v", code, out)
	}
	sdet := t48SupRurData(t, out)
	pts, _ := sdet["patrols"].([]any)
	if len(pts) != 2 {
		t.Fatalf("一站一档详情应含 2 条巡检记录，实际 %d", len(pts))
	}
	if stMap, ok := sdet["station"].(map[string]any); !ok || stMap["lastPatrolDate"] != "2026-12-20" {
		t.Fatalf("一站一档详情站点 lastPatrolDate 应为 2026-12-20，实际 %v", sdet["station"])
	}
}

func t48SupRurItoaUint(v uint) string {
	return string(bytes.TrimSpace(t48SupRurMustJSON(v)))
}

func t48SupRurMustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
