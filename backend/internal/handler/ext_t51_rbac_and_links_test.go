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

type t51TestCtx struct {
	db     *gorm.DB
	h      *H
	r      *gin.Engine
	userID uint
	role   string
	root   string
	org    model.Org
	plants []uint
}

func t51SetupAll(t *testing.T) *t51TestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t51_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		&T42CisAccount{}, &T48CisWaterMeter{},
		&T41SludgeManifest{}, &T41LimsSample{}, &T41LimsWorksheet{},
		&T29b4MonthlyReport{},
		&T45CarbonInventory{}, &T45GreenEnergyLedger{}, &T45EnvOnlineMark{}, &T45EnvPermit{}, &T45EnvInspection{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS iot_point_latest (
		point_id INTEGER PRIMARY KEY,
		plant_id INTEGER,
		point_code TEXT,
		value REAL,
		q INTEGER DEFAULT 0,
		recv_ts DATETIME,
		source TEXT
	)`).Error; err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "白洋湾综合厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "白洋湾综合厂", ShortName: "白洋湾", Capacity: 40}).Error; err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "admin", Name: "管理员", Perms: "*"})
	db.Create(&model.Role{Base: model.Base{ID: 2}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.Role{Base: model.Base{ID: 3}, Code: "operator", Name: "运行班组", Perms: ""})
	db.Create(&model.User{Base: model.Base{ID: 1}, Username: "admin", Name: "系统管理员", RoleID: 1, OrgID: 1})
	db.Create(&model.User{Base: model.Base{ID: 2}, Username: "mgr", Name: "张厂长", RoleID: 2, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 3}, Username: "op", Name: "李班长", RoleID: 3, OrgID: 2})

	ctx := &t51TestCtx{
		db:     db,
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 1,
		role:   "admin",
		root:   "/1/",
		org:    orgs[0],
		plants: []uint{1},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     ctx.role,
			Org:      ctx.org,
			RootPath: ctx.root,
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT48SupplyRural(api)
	ctx.h.registerT48WwtpReclaimed(api)
	ctx.h.registerT50SupplyEng(api)
	ctx.h.registerT50WwtpDeep(api)
	ctx.h.registerT50GovHseEsg(api)
	return ctx
}

func (tc *t51TestCtx) asRole(role string, uid uint) {
	tc.role = role
	tc.userID = uid
}

func (tc *t51TestCtx) do(method, path string, body any) (int, map[string]any) {
	var buf *bytes.Buffer
	if body != nil {
		raw, _ := json.Marshal(body)
		buf = bytes.NewBuffer(raw)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	tc.r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestT51RbacGuardsAllFiveEngines(t *testing.T) {
	tc := t51SetupAll(t)

	// 以 operator 身份调用 5 大引擎全部审批/签发/关阀/结算/认证/派单接口，必须全部返回 403
	tc.asRole("operator", 3)

	forbiddenCases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		// ext_t48_supply_rural
		{"t48_sup_plant_log_confirm", "POST", "/api/biz/t48-supply-rural/plant-logs/1/confirm", map[string]any{}},
		{"t48_sup_gb5749_review", "POST", "/api/biz/t48-supply-rural/gb5749-reports/1/review", map[string]any{}},
		{"t48_sup_gb5749_publish", "POST", "/api/biz/t48-supply-rural/gb5749-reports/1/publish", map[string]any{}},
		{"t48_sup_stop_approve", "POST", "/api/biz/t48-supply-rural/seasonal-stops/1/approve", map[string]any{}},
		{"t48_sup_stop_reject", "POST", "/api/biz/t48-supply-rural/seasonal-stops/1/reject", map[string]any{}},
		{"t48_sup_stop_activate", "POST", "/api/biz/t48-supply-rural/seasonal-stops/1/activate", map[string]any{}},
		{"t48_sup_stop_resume", "POST", "/api/biz/t48-supply-rural/seasonal-stops/1/resume", map[string]any{}},
		// ext_t48_wwtp_reclaimed
		{"t48_wwtp_plan_approve", "POST", "/api/biz/t48-wwtp/prod-plans/1/approve", map[string]any{}},
		{"t48_wwtp_change_approve", "POST", "/api/biz/t48-wwtp/process-changes/1/approve", map[string]any{}},
		{"t48_wwtp_change_reject", "POST", "/api/biz/t48-wwtp/process-changes/1/reject", map[string]any{}},
		{"t48_wwtp_change_apply", "POST", "/api/biz/t48-wwtp/process-changes/1/apply", map[string]any{}},
		{"t48_wwtp_change_rollback", "POST", "/api/biz/t48-wwtp/process-changes/1/rollback", map[string]any{}},
		{"t48_wwtp_hj355_verify", "POST", "/api/biz/t48-wwtp/hj355-calibrations/1/verify", map[string]any{}},
		{"t48_wwtp_reclaimed_settle", "POST", "/api/biz/t48-wwtp/reclaimed-logs/1/settle", map[string]any{}},
		// ext_t50_supply_eng
		{"t50_sup_burst_dispatch", "POST", "/api/biz/t50-supply-eng/burst-sims/1/dispatch", map[string]any{}},
		{"t50_sup_burst_restore", "POST", "/api/biz/t50-supply-eng/burst-sims/1/restore", map[string]any{}},
		{"t50_sup_install_quote", "POST", "/api/biz/t50-supply-eng/installs/1/advance", map[string]any{"action": "quote"}},
		{"t50_sup_install_quoted", "POST", "/api/biz/t50-supply-eng/installs/1/advance", map[string]any{"action": "quoted"}},
		{"t50_sup_install_test", "POST", "/api/biz/t50-supply-eng/installs/1/advance", map[string]any{"action": "test-accept"}},
		{"t50_sup_install_connect", "POST", "/api/biz/t50-supply-eng/installs/1/advance", map[string]any{"action": "connect"}},
		{"t50_sup_install_reject", "POST", "/api/biz/t50-supply-eng/installs/1/advance", map[string]any{"action": "reject"}},
		// ext_t50_wwtp_deep
		{"t50_wwtp_bill_confirm", "POST", "/api/biz/t50-wwtp-deep/ind-bills/1/confirm", map[string]any{}},
		{"t50_wwtp_bill_cutoff", "POST", "/api/biz/t50-wwtp-deep/ind-bills/1/enforce-cutoff", map[string]any{}},
		{"t50_wwtp_sludge_settle", "POST", "/api/biz/t50-wwtp-deep/sludge-disposals/1/settle", map[string]any{}},
		// ext_t50_gov_hse_esg
		{"t50_gov_pkg_submit", "POST", "/api/biz/t50-gov-hse-esg/gov-packages/1/submit", map[string]any{}},
		{"t50_gov_pkg_accept", "POST", "/api/biz/t50-gov-hse-esg/gov-packages/1/accept", map[string]any{}},
		{"t50_gov_carbon_dispose", "POST", "/api/biz/t50-gov-hse-esg/carbon-assets/1/dispose", map[string]any{}},
		{"t50_gov_esg_publish", "POST", "/api/biz/t50-gov-hse-esg/esg-snapshots/1/publish", map[string]any{}},
		{"t50_gov_risk_create_wo", "POST", "/api/biz/t50-gov-hse-esg/risk-points/1/create-wo", map[string]any{}},
		{"t50_gov_std_certify", "POST", "/api/biz/t50-gov-hse-esg/std-evals/1/certify", map[string]any{}},
	}

	for _, fc := range forbiddenCases {
		code, resp := tc.do(fc.method, fc.path, fc.body)
		if code != http.StatusForbidden {
			t.Errorf("[%s] expected 403 for operator on %s %s, got %d (%v)", fc.name, fc.method, fc.path, code, resp)
		}
	}

	// 验证 operator 对普通录入接口不被 RBAC 拦截（允许进入业务校验/落库）
	editCases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"t48_sup_plant_log_create", "POST", "/api/biz/t48-supply-rural/plant-logs", map[string]any{"plantId": 1}},
		{"t48_wwtp_bio_create", "POST", "/api/biz/t48-wwtp/bio-diagnostics", map[string]any{"plantId": 1}},
		{"t50_sup_install_create", "POST", "/api/biz/t50-supply-eng/installs", map[string]any{"plantId": 1}},
		{"t50_wwtp_sludge_create", "POST", "/api/biz/t50-wwtp-deep/sludge-disposals", map[string]any{"plantId": 1}},
		{"t50_gov_pkg_create", "POST", "/api/biz/t50-gov-hse-esg/gov-packages", map[string]any{"plantId": 1}},
	}
	for _, ec := range editCases {
		code, _ := tc.do(ec.method, ec.path, ec.body)
		if code == http.StatusForbidden {
			t.Errorf("[%s] operator should pass RBAC guard on %s %s, got 403", ec.name, ec.method, ec.path)
		}
	}

	// 验证 admin 身份正常通过审批接口（例如生成并发布 ESG 快照）
	tc.asRole("admin", 1)
	code, res := tc.do("POST", "/api/biz/t50-gov-hse-esg/esg-snapshots/generate", map[string]any{
		"plantId": 1, "reportYear": 2026,
	})
	if code != http.StatusOK {
		t.Fatalf("admin generate esg failed: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	snapID := int(data["id"].(float64))
	code, res = tc.do("POST", fmt.Sprintf("/api/biz/t50-gov-hse-esg/esg-snapshots/%d/publish", snapID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("admin publish esg failed: %d %v", code, res)
	}
}

func TestT51Link1InstallConnectSyncsCisAndMeter(t *testing.T) {
	tc := t51SetupAll(t)
	tc.asRole("admin", 1)

	code, res := tc.do("POST", "/api/biz/t50-supply-eng/installs", map[string]any{
		"plantId":           1,
		"applicantOrg":      "苏州工业园智能制造有限公司",
		"projectName":       "东区产业园给水接入工程",
		"projectType":       "std_5d",
		"designDn":          80,
		"dailyDemandM3":     120,
		"surveyCoord":       "K2+380",
		"redlineOutsideFee": 0,
		"insideBudgetWan":   3.5,
	})
	if code != http.StatusOK {
		t.Fatalf("create install failed: %d %v", code, res)
	}
	proj := res["data"].(map[string]any)
	pid := int(proj["id"].(float64))

	// operator 可以执行踏勘（survey）
	tc.asRole("operator", 3)
	code, res = tc.do("POST", fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", pid), map[string]any{
		"action": "survey", "surveyCoord": "K2+380", "surveyorName": "李班长",
	})
	if code != http.StatusOK {
		t.Fatalf("operator survey failed: %d %v", code, res)
	}

	// operator 不可执行 quote / test-accept / connect
	for _, act := range []string{"quote", "test-accept", "connect"} {
		code, _ = tc.do("POST", fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", pid), map[string]any{"action": act})
		if code != http.StatusForbidden {
			t.Fatalf("expected 403 for operator action=%s, got %d", act, code)
		}
	}

	// admin 完成全链路直至装表通水
	tc.asRole("admin", 1)
	steps := []map[string]any{
		{"action": "quote", "approverName": "张审核", "insideBudgetWan": 3.5},
		{"action": "start", "paidFlag": true},
		{"action": "test-accept", "pressureTestMpa": 1.0, "disinfectClMgL": 25.0, "disinfectHours": 24.0},
		{"action": "connect"},
	}
	var connected map[string]any
	for _, st := range steps {
		code, res = tc.do("POST", fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/advance", pid), st)
		if code != http.StatusOK {
			t.Fatalf("advance %v failed: %d %v", st["action"], code, res)
		}
		connected = res["data"].(map[string]any)
	}

	accNo := connected["linkedAccountNo"].(string)
	meterCode := connected["linkedMeterCode"].(string)
	if accNo == "" || meterCode == "" {
		t.Fatalf("missing linked account/meter codes: %v %v", accNo, meterCode)
	}

	var acc T42CisAccount
	if tc.db.Where("account_code = ?", accNo).Limit(1).Find(&acc); acc.ID == 0 {
		t.Fatalf("expected T42CisAccount %s to be created", accNo)
	}
	if acc.MeterCode != meterCode || acc.InstallAppID != uint(pid) {
		t.Fatalf("T42CisAccount mismatch: %+v", acc)
	}

	var meter T48CisWaterMeter
	if tc.db.Where("meter_code = ?", meterCode).Limit(1).Find(&meter); meter.ID == 0 {
		t.Fatalf("expected T48CisWaterMeter %s to be created", meterCode)
	}
	if meter.AccountNo != accNo || meter.CaliberDn != 80 || meter.Status != "installed" {
		t.Fatalf("T48CisWaterMeter mismatch: %+v", meter)
	}

	// 验证 detail 接口返回 syncedAccount 与 syncedMeter
	code, res = tc.do("GET", fmt.Sprintf("/api/biz/t50-supply-eng/installs/%d/detail", pid), nil)
	if code != http.StatusOK {
		t.Fatalf("detail failed: %d %v", code, res)
	}
	detail := res["data"].(map[string]any)
	if detail["syncedAccount"] == nil || detail["syncedMeter"] == nil {
		t.Fatalf("expected non-nil syncedAccount and syncedMeter in detail: %v", detail)
	}
}

func TestT51Link2SludgeSyncFromManifestsAndMembranePrefillIot(t *testing.T) {
	tc := t51SetupAll(t)
	tc.asRole("admin", 1)

	out1 := time.Date(2026, 12, 5, 10, 0, 0, 0, bizLoc)
	out2 := time.Date(2026, 12, 12, 14, 0, 0, 0, bizLoc)
	tc.db.Create(&T41SludgeManifest{
		ManifestNo: "SLM-202612-001", PlantID: 1, SludgeType: "dewatered",
		GrossWeightKg: 22000, TareWeightKg: 10000, OutNetWeightKg: 12000, MoisturePct: 45,
		DrySolidsKg: 6600, DestUnit: "苏州热电焚烧厂", Status: "verified", OutAt: &out1,
	})
	tc.db.Create(&T41SludgeManifest{
		ManifestNo: "SLM-202612-002", PlantID: 1, SludgeType: "dewatered",
		GrossWeightKg: 23000, TareWeightKg: 10000, OutNetWeightKg: 13000, MoisturePct: 45,
		DrySolidsKg: 7150, DestUnit: "苏州热电焚烧厂", Status: "verified", OutAt: &out2,
	})

	code, res := tc.do("POST", "/api/biz/t50-wwtp-deep/sludge-disposals/sync-from-manifests", map[string]any{
		"plantId":           1,
		"periodMonth":       "2026-12",
		"disposalRoute":     "incineration",
		"moistureInPct":     80,
		"moistureOutPct":    45,
		"unitPriceDryYuanT": 1050,
		"heatValueKcalKg":   1800,
		"heavyMetalPass":    true,
		"labCertNo":         "HM-2026-99",
	})
	if code != http.StatusOK {
		t.Fatalf("sync-from-manifests failed: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	batch := data["batch"].(map[string]any)
	bid := int(batch["id"].(float64))
	if int(batch["manifestCount"].(float64)) != 2 {
		t.Fatalf("expected manifestCount=2, got %v", batch["manifestCount"])
	}
	if batch["wetWeightOutT"].(float64) != 25.0 {
		t.Fatalf("expected wetWeightOutT=25.0, got %v", batch["wetWeightOutT"])
	}
	if !strings.Contains(batch["manifestCodesJson"].(string), "SLM-202612-001") {
		t.Fatalf("expected manifestCodesJson to include SLM-202612-001, got %v", batch["manifestCodesJson"])
	}
	if !strings.Contains(batch["receiverOrg"].(string), "苏州热电焚烧厂") {
		t.Fatalf("expected receiverOrg from manifest, got %v", batch["receiverOrg"])
	}

	// 验证 detail 返回 linkedManifests
	code, res = tc.do("GET", fmt.Sprintf("/api/biz/t50-wwtp-deep/sludge-disposals/%d/detail", bid), nil)
	if code != http.StatusOK {
		t.Fatalf("sludge detail failed: %d %v", code, res)
	}
	linked := res["data"].(map[string]any)["linkedManifests"].([]any)
	if len(linked) != 2 {
		t.Fatalf("expected 2 linkedManifests, got %d", len(linked))
	}

	// 膜组 IoT 预填
	var train T50MembraneTrain
	if tc.db.Where("plant_id = ?", 1).Limit(1).Find(&train); train.ID == 0 {
		train = T50MembraneTrain{
			TrainCode: "MBR-T51-01", PlantID: 1, ProcessStage: "mbr_bio",
			TotalAreaM2: 4000, CurrentTmpKpa: 32.0, BasePermLmhBar: 150, CurrentPermLmhBar: 112.0,
		}
		tc.db.Create(&train)
	}
	now := bizNow()
	tc.db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, recv_ts, source) VALUES (?, ?, ?, ?, 0, ?, 'mqtt')`,
		5101, 1, "mbr_tmp_kpa", 44.5, now)
	tc.db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, recv_ts, source) VALUES (?, ?, ?, ?, 0, ?, 'mqtt')`,
		5102, 1, "mbr_perm_lmh_bar", 98.2, now)

	code, res = tc.do("GET", fmt.Sprintf("/api/biz/t50-wwtp-deep/membranes/%d/prefill-iot", train.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("membrane prefill-iot failed: %d %v", code, res)
	}
	pf := res["data"].(map[string]any)
	if pf["tmpBeforeKpa"].(float64) != 44.5 || pf["permBeforeLmhBar"].(float64) != 98.2 {
		t.Fatalf("unexpected prefill values: %v", pf)
	}
	srcs := pf["sources"].([]any)
	if len(srcs) != 2 {
		t.Fatalf("expected 2 sources, got %d", len(srcs))
	}
	if srcs[0].(map[string]any)["source"].(string) != "measured" {
		t.Fatalf("expected measured source for TMP, got %v", srcs[0])
	}
}

func TestT51Link3BioDiagPrefillIotLims(t *testing.T) {
	tc := t51SetupAll(t)
	tc.asRole("admin", 1)

	inflowMonthly := 900000.0
	tc.db.Create(&T29b4MonthlyReport{
		PlantID: 1, Month: "2026-12", InflowTotal: &inflowMonthly, DailyCount: 30,
	})
	now := bizNow()
	tc.db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, recv_ts, source) VALUES (?, ?, ?, ?, 0, ?, 'mqtt')`,
		5201, 1, "inflow", 32500.0, now)
	tc.db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, recv_ts, source) VALUES (?, ?, ?, ?, 0, ?, 'mqtt')`,
		5202, 1, "cod_in", 312.5, now)
	tc.db.Exec(`INSERT INTO iot_point_latest (point_id, plant_id, point_code, value, q, recv_ts, source) VALUES (?, ?, ?, ?, 0, ?, 'mqtt')`,
		5203, 1, "do_avg", 2.6, now)

	sample := T41LimsSample{Barcode: "LIMS-T51-01", PlantID: 1, SampleType: "inlet", PointName: "进水口"}
	tc.db.Create(&sample)
	tc.db.Create(&T41LimsWorksheet{SampleID: sample.ID, PlantID: 1, ItemCode: "nh3_in", ItemName: "进水氨氮", CalcResult: 34.8})
	tc.db.Create(&T41LimsWorksheet{SampleID: sample.ID, PlantID: 1, ItemCode: "tn_in", ItemName: "进水总氮", CalcResult: 45.2})
	tc.db.Create(&T41LimsWorksheet{SampleID: sample.ID, PlantID: 1, ItemCode: "sv30", ItemName: "SV30", CalcResult: 31.0})

	code, res := tc.do("GET", "/api/biz/t48-wwtp/bio-diagnostics/prefill?plantId=1", nil)
	if code != http.StatusOK {
		t.Fatalf("bio-diagnostics prefill failed: %d %v", code, res)
	}
	pf := res["data"].(map[string]any)
	if pf["inflowM3d"].(float64) != 32500.0 || pf["codInMgL"].(float64) != 312.5 || pf["doMgL"].(float64) != 2.6 {
		t.Fatalf("expected IoT measured values, got %v", pf)
	}
	if pf["nh3InMgL"].(float64) != 34.8 || pf["tnInMgL"].(float64) != 45.2 || pf["sv30Pct"].(float64) != 31.0 {
		t.Fatalf("expected LIMS measured values, got %v", pf)
	}
	srcs := pf["sources"].([]any)
	if len(srcs) < 8 {
		t.Fatalf("expected 8 source entries, got %d", len(srcs))
	}
}

func TestT51Link4EsgCarbonLinksAndQuarterlyChk01(t *testing.T) {
	tc := t51SetupAll(t)
	tc.asRole("admin", 1)

	tc.db.Where("1 = 1").Delete(&T48Gb5749FullReport{})
	tc.db.Where("1 = 1").Delete(&T50HseRiskPoint{})
	tc.db.Where("1 = 1").Delete(&T29b4MonthlyReport{})

	tc.db.Create(&T45CarbonInventory{
		InvCode: "CINV-T51-01", PlantID: 1, Month: "2026-11",
		GrossTco2e: 1000, GreenOffsetTco2e: 250, NetTco2e: 750, Status: "certified",
	})
	tc.db.Create(&T45GreenEnergyLedger{
		LedgerCode: "GRN-T51-01", PlantID: 1, Month: "2026-11",
		SourceType: "pv", GeneratedKwh: 120000, AvoidedTco2e: 100, Verified: true, Status: "verified",
	})
	tc.db.Create(&T48Gb5749FullReport{
		ReportCode: "GB-T51-01", PlantID: 1, ReportType: "routine_43",
		TotalItems: 43, PassedItems: 42, PassRatePct: 97.67, Status: "published",
	})
	tc.db.Create(&T50HseRiskPoint{
		RiskCode: "RSK-T51-RED", PlantID: 1, AreaOrUnit: "加氯间",
		RiskColor: "red", RiskStatus: "active",
	})
	tc.db.Create(&T50HseRiskPoint{
		RiskCode: "RSK-T51-ORG", PlantID: 1, AreaOrUnit: "厌氧池",
		RiskColor: "orange", RiskStatus: "active",
	})

	code, res := tc.do("POST", "/api/biz/t50-gov-hse-esg/esg-snapshots/generate", map[string]any{
		"plantId": 1, "reportYear": 2026,
	})
	if code != http.StatusOK {
		t.Fatalf("generate esg failed: %d %v", code, res)
	}
	genData := res["data"].(map[string]any)
	snapID := int(genData["id"].(float64))
	ls := genData["linkedSources"].(map[string]any)
	if ls["carbonNetTco2e"].(float64) != 750 || ls["greenGeneratedKwh"].(float64) != 120000 {
		t.Fatalf("unexpected linkedSources carbon/green: %v", ls)
	}
	if ls["carbonNeutralPct"].(float64) != 35.0 { // (250 + 100) / 1000 * 100 = 35%
		t.Fatalf("expected carbonNeutralPct=35.0, got %v", ls["carbonNeutralPct"])
	}
	if ls["gb5749PassRatePct"].(float64) != 97.67 {
		t.Fatalf("expected gb5749PassRatePct=97.67, got %v", ls["gb5749PassRatePct"])
	}
	if int(ls["hseRiskRedOpen"].(float64)) < 1 || int(ls["hseRiskOrangeOpen"].(float64)) < 1 {
		t.Fatalf("expected red & orange active risks counted, got %v", ls)
	}

	// 验证 detail 返回 linkedSources
	code, res = tc.do("GET", fmt.Sprintf("/api/biz/t50-gov-hse-esg/esg-snapshots/%d/detail", snapID), nil)
	if code != http.StatusOK {
		t.Fatalf("esg detail failed: %d %v", code, res)
	}
	if res["data"].(map[string]any)["linkedSources"] == nil {
		t.Fatalf("expected linkedSources in esg detail")
	}

	// 验证 CHK-01 季度包按 1 个月月报折算季度基准（不误判红牌）
	inflowOneMonth := 1000000.0 // 100 万m³
	tc.db.Create(&T29b4MonthlyReport{
		PlantID: 1, Month: "2026-10", InflowTotal: &inflowOneMonth, DailyCount: 31, ApprovedDaily: 31,
	})
	pkgPass := &T50GovReportPackage{
		PlantID: 1, PeriodLabel: "2026-Q4", WaterVolWanM3: 300.0,
		CodReducedT: 100, DrySludgeT: 15,
	}
	checks, _, _, _ := t50GovEsgEvaluateChecks(tc.db, pkgPass)
	if len(checks) == 0 || checks[0].Code != "CHK-01" || !checks[0].Passed {
		t.Fatalf("expected CHK-01 to pass with prorated quarterly baseline, got %+v", checks[0])
	}
	if !strings.Contains(checks[0].Msg, "按 1 个月月报折算季度基准") {
		t.Fatalf("expected CHK-01 msg to note prorating, got %s", checks[0].Msg)
	}

	pkgFail := &T50GovReportPackage{
		PlantID: 1, PeriodLabel: "2026-Q4", WaterVolWanM3: 200.0,
		CodReducedT: 100, DrySludgeT: 15,
	}
	checksFail, _, _, _ := t50GovEsgEvaluateChecks(tc.db, pkgFail)
	if len(checksFail) == 0 || checksFail[0].Passed {
		t.Fatalf("expected CHK-01 to fail when deviating from prorated baseline, got %+v", checksFail[0])
	}
}
