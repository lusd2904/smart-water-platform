package handler

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"swplatform/internal/ai"
	"swplatform/internal/middleware"
	"swplatform/internal/testutil"
)

func TestT58EnterpriseAskAggregatesAllTopics(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	models := []any{&T48AnnualBudget{}, &T48UnitWaterCost{}, &T45CarbonInventory{}, &T45GreenEnergyLedger{}, &T50CarbonAsset{}, &T50EsgSnapshot{}, &T45EnvPermit{}, &T45EnvExecReport{}, &T50GovReportPackage{}, &T48CisBill{}, &T48ArAgingLedger{}, &T48CisWaterMeter{}, &T50PppConcession{}, &T50PppTakeOrPay{}, &T50GroupContract{}, &T50HseRiskPoint{}, &T41HsePermit{}, &T48ElectricTwoTicket{}, &T45FenceSosEvent{}, &T49WwtpBioDiagnostic{}, &T50MembraneTrain{}, &T50IndDischargeContract{}, &T50IndSurchargeBill{}, &T48ReclaimedSupplyLog{}, &T49SupplyFilterDisinfect{}, &T48Gb5749FullReport{}, &T50SecCleanRecord{}, &T50BurstSimulation{}, &T50DamMonitorPoint{}, &T50DamReading{}, &T50JointDispatchCmd{}, &T48HydroEcoFlow{}, &T49HydroIrrigationPlan{}}
	if err := db.Migrator().CreateTable(models...); err != nil {
		t.Fatal(err)
	}
	seed := []any{
		&T48AnnualBudget{PlantID: 1, AnnualBudgetWan: 100, ExecutedWan: 50}, &T48UnitWaterCost{PlantID: 1, UnitCostYuan: 2},
		&T45CarbonInventory{PlantID: 1, NetTco2e: 9, PowerKwh: 100}, &T45GreenEnergyLedger{PlantID: 1, GeneratedKwh: 40, MaxPossibleKwh: 100}, &T50CarbonAsset{PlantID: 1, VolumeTco2e: 5, MarketValWan: 20}, &T50EsgSnapshot{PlantID: 1, TotalEsgScore: 88, EsgRating: "AA"},
		&T45EnvPermit{PlantID: 1, Status: "active", AnnualCodLimitT: 100, AnnualNh3LimitT: 10}, &T45EnvExecReport{PlantID: 1, ActualCodT: 20, ActualNh3T: 2, Status: "archived"}, &T50GovReportPackage{PlantID: 1, PkgStatus: "submitted"},
		&T48CisBill{PlantID: 1, TotalAmount: 100, PaidAmount: 70}, &T48ArAgingLedger{PlantID: 1, OverdueDays: 100, OutstandingWan: 3}, &T48CisWaterMeter{PlantID: 1, Status: "due_rotate"},
		&T50PppConcession{PlantID: 1, ProjStatus: "operating"}, &T50PppTakeOrPay{PlantID: 1, ShortfallVolWan: 2, BasePriceYuan: 3, GuaranteedFeeWan: 8}, &T50GroupContract{PlantID: 1, CurrentAmtWan: 50, PaidOrRecWan: 10},
		&T50HseRiskPoint{PlantID: 1, RiskColor: "red"}, &T41HsePermit{PlantID: 1, Status: "executing"}, &T48ElectricTwoTicket{PlantID: 1}, &T45FenceSosEvent{PlantID: 1, Status: "open"},
		&T49WwtpBioDiagnostic{PlantID: 1, Sv30Pct: 30, DiagStatus: "sludge_bulking"}, &T50MembraneTrain{PlantID: 1, CurrentTmpKpa: 45, HealthStatus: "need_cip"}, &T50IndDischargeContract{PlantID: 1}, &T50IndSurchargeBill{PlantID: 1, PenaltyFeeYuan: 12}, &T48ReclaimedSupplyLog{PlantID: 1, SuppliedWanM3: 4},
		&T49SupplyFilterDisinfect{PlantID: 1, CtPass: true}, &T48Gb5749FullReport{PlantID: 1, Status: "published", PassRatePct: 100}, &T50SecCleanRecord{PlantID: 1, CleanStatus: "qualified"}, &T50BurstSimulation{PlantID: 1, AffectedHouseholds: 11, EstTotalLossM3: 22},
		&T50DamMonitorPoint{PlantID: 1, SafetyStatus: "normal"}, &T50DamReading{PlantID: 1, ReadingGrade: "danger"}, &T50JointDispatchCmd{PlantID: 1, CmdStatus: "executed"}, &T48HydroEcoFlow{PlantID: 1, EcoStatus: "compliant"}, &T49HydroIrrigationPlan{PlantID: 1, Stage: "settled", QuotaWanM3: 10, TerminalDeliveredWanM3: 8},
	}
	for _, row := range seed {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	if err := db.Exec("CREATE TABLE dp_elt_runs (id integer primary key, status text, duration_ms integer, started_at datetime)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO dp_elt_runs(status,duration_ms,started_at) VALUES ('success',123,'2026-12-21')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE dp_quality_scores (id integer primary key, plant_id integer, score real)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO dp_quality_scores(plant_id,score) VALUES (1,91)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE sw_schema_migrations (version text primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO sw_schema_migrations(version) VALUES ('0042')").Error; err != nil {
		t.Fatal(err)
	}
	h := &H{DB: db}
	sc := &middleware.Scope{PlantIDs: []uint{1}}
	for _, topic := range []string{"budget", "carbon", "permit", "cis", "ppp", "hse", "wwtp", "supply", "hydro", "platform"} {
		r := h.t58AiAggregate(topic, sc)
		if r == nil || len(r.Rows) == 0 || len(r.Columns) < 3 {
			t.Fatalf("%s: expected populated dsl result", topic)
		}
	}
	check := func(topic, label string, want float64) {
		t.Helper()
		r := h.t58AiAggregate(topic, sc)
		for _, row := range r.Rows {
			if row["指标"] == label {
				got, ok := row["数值"].(float64)
				if !ok || got != want {
					t.Fatalf("%s %s: got %v want %v", topic, label, row["数值"], want)
				}
				return
			}
		}
		t.Fatalf("%s missing metric %q", topic, label)
	}
	check("budget", "预算执行率", 50)
	check("carbon", "绿电发电占比", 40)
	check("permit", "COD已用配额", 20)
	check("cis", "收缴率", 70)
	check("ppp", "保底水量差额", 20000)
	check("hse", "红色风险点", 1)
	check("wwtp", "待CIP膜列", 1)
	check("supply", "GB5749全分析合格率", 100)
	check("hydro", "联合调度令完成率", 100)
	check("hydro", "灌区配水完成率", 80)
	check("platform", "数据质量评分均值", 91)
	if out, ok := h.aiTryEnterpriseAsk(nil, "今日出水 COD 和氨氮均值"); ok || out != nil {
		t.Fatal("经典水质问句被企业专题劫持")
	}
}

func TestT58EnterpriseAskMissingTablesAndPlantScope(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	h := &H{DB: db}
	sc := &middleware.Scope{PlantIDs: []uint{1}}
	if h.t58AiAggregate("budget", sc) != nil {
		t.Fatal("missing tables should return no result")
	}
	if err := db.Migrator().CreateTable(&T48AnnualBudget{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T48AnnualBudget{PlantID: 2, AnnualBudgetWan: 100, ExecutedWan: 70}).Error; err != nil {
		t.Fatal(err)
	}
	r := h.t58AiAggregate("budget", sc)
	if r == nil {
		t.Fatal("expected budget output")
	}
	for _, row := range r.Rows {
		if strings.Contains(row["指标"].(string), "预算") && row["数值"].(float64) != 0 {
			t.Fatalf("PlantIDs scope leaked: %+v", row)
		}
	}
}

func TestT58EnterpriseAskAllFollowUpsMatched(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &H{DB: nil, AI: &ai.Engine{}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1}})
	topics := []string{"budget", "carbon", "permit", "cis", "ppp", "hse", "wwtp", "supply", "hydro", "platform"}
	for _, topic := range topics {
		fups := t58AiFollowUps(topic)
		if len(fups) == 0 {
			t.Fatalf("topic %s has no follow-ups", topic)
		}
		for _, q := range fups {
			if _, matched := h.aiTryEnterpriseAsk(c, q); !matched {
				t.Fatalf("topic %s follow-up %q failed to match any enterprise topic", topic, q)
			}
		}
	}
}
