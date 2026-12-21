package handler

import (
	"fmt"
	"math"
	"strings"
	"time"

	"swplatform/internal/dsl"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type t58AiMetric struct {
	Label     string  `json:"指标"`
	Value     float64 `json:"数值"`
	Unit      string  `json:"单位"`
	Dimension string  `json:"维度"`
}
type t58AiSpec struct {
	topic, title, answer string
	tables               []string
	metrics              []t58AiMetric
}

func (h *H) aiTryEnterpriseAsk(c *gin.Context, msg string) (gin.H, bool) {
	s := strings.ReplaceAll(strings.TrimSpace(msg), " ", "")
	if s == "" {
		return nil, false
	}
	topic := ""
	switch {
	case strings.Contains(s, "预算执行") || strings.Contains(s, "吨水全成本") || strings.Contains(s, "预算排名"):
		topic = "budget"
	case strings.Contains(s, "双碳") || strings.Contains(s, "碳资产") || strings.Contains(s, "ESG评级") || strings.Contains(s, "绿电占比"):
		topic = "carbon"
	case strings.Contains(s, "排污许可") || strings.Contains(s, "三部委") || strings.Contains(s, "配额余量"):
		topic = "permit"
	case strings.Contains(s, "CIS营收") || strings.Contains(s, "应收账龄催收") || strings.Contains(s, "大表强检"):
		topic = "cis"
	case strings.Contains(s, "PPP特许经营") || strings.Contains(s, "集团合同防超付") || strings.Contains(s, "保底调价") || strings.Contains(s, "集团合同") || strings.Contains(s, "防超付"):
		topic = "ppp"
	case strings.Contains(s, "红线阻塞") || strings.Contains(s, "八大作业票") || strings.Contains(s, "四色风险点") || strings.Contains(s, "电气两票执行"):
		topic = "hse"
	case strings.Contains(s, "生化镜检") || strings.Contains(s, "膜系统TMP") || strings.Contains(s, "工业废水加价") || strings.Contains(s, "再生水回用供水量") || strings.Contains(s, "工业废水超标加价") || strings.Contains(s, "待CIP") || strings.Contains(s, "再生水回用量"):
		topic = "wwtp"
	case strings.Contains(s, "反冲洗") || strings.Contains(s, "消毒CT") || strings.Contains(s, "GB5749全分析") || strings.Contains(s, "爆管仿真最大") || strings.Contains(s, "二供洗消") || strings.Contains(s, "爆管仿真"):
		topic = "supply"
	case strings.Contains(s, "大坝渗压位移") || strings.Contains(s, "水库群联合调度") || strings.Contains(s, "灌区配水完成率") || strings.Contains(s, "大坝测点") || strings.Contains(s, "联合调度") || strings.Contains(s, "生态流量"):
		topic = "hydro"
	case strings.Contains(s, "物理数仓表行数") || strings.Contains(s, "最近ELT汇算") || strings.Contains(s, "质量评分均值") || strings.Contains(s, "SQL迁移版本") || strings.Contains(s, "最近ELT") || strings.Contains(s, "数据质量评分") || strings.Contains(s, "物理数仓"):
		topic = "platform"
	default:
		return nil, false
	}
	sc := mw.Get(c)
	if h.DB == nil {
		return h.aiCrossResp(msg, "数据中台尚未连接，当前无法读取该专题指标。", nil, .5, nil, nil), true
	}
	if sc == nil || len(sc.PlantIDs) == 0 {
		return h.aiCrossResp(msg, "当前组织视角没有授权厂站，无法查询该专题业务数据。", nil, 1, nil, nil), true
	}
	result := h.t58AiAggregate(topic, sc)
	if result == nil || len(result.Rows) == 0 {
		return h.aiCrossResp(msg, "该专题相关业务表缺失或暂无有效记录，当前没有可汇总的业务指标。", nil, .9, t58AiFollowUps(topic), nil), true
	}
	answer := t58AiNarrative(topic, result.Rows)
	return h.aiCrossResp(msg, answer, result, .94, t58AiFollowUps(topic), nil), true
}

func (h *H) t58AiAggregate(topic string, sc *mw.Scope) *dsl.Result {
	q := dsl.Query{GroupBy: "none", Chart: "bar", Title: map[string]string{"budget": "全面预算执行与吨水全成本", "carbon": "双碳与ESG", "permit": "排污许可与监管上报", "cis": "供水CIS营收与强检", "ppp": "PPP与集团合同", "hse": "安全风险与作业票", "wwtp": "污水深度处理与再生水", "supply": "供水消毒与爆管仿真", "hydro": "大坝监测与联合调度", "platform": "数据中台运行摘要"}[topic]}
	rows := []map[string]any{}
	add := func(label, unit, dimension string, value float64) {
		rows = append(rows, map[string]any{"指标": label, "数值": httputil.Round2(value), "单位": unit, "维度": dimension})
	}
	// 聚合 SQL 只使用已核对的实体字段；Scoped tables always use fail-closed plant filtering.
	var agg struct {
		A, B, C, D float64
		N          int64
	}
	query := func(table string, model any, selectSQL string, scoped bool, args ...any) bool {
		agg = struct {
			A, B, C, D float64
			N          int64
		}{}
		if !h.DB.Migrator().HasTable(table) {
			return false
		}
		db := h.DB.Model(model)
		if scoped {
			db = httputil.ApplyPlantScope(db, "plant_id", sc.PlantIDs)
		}
		return db.Select(selectSQL, args...).Scan(&agg).Error == nil
	}
	switch topic {
	case "budget":
		if query("t48_annual_budgets", &T48AnnualBudget{}, "COALESCE(SUM(annual_budget_wan),0) AS a, COALESCE(SUM(executed_wan),0) AS b", true) {
			add("年度预算额", "万元", "授权厂站", agg.A)
			add("已支出", "万元", "授权厂站", agg.B)
			if agg.A > 0 {
				add("预算执行率", "%", "授权厂站", agg.B/agg.A*100)
			}
		}
		if query("t48_unit_water_costs", &T48UnitWaterCost{}, "COALESCE(AVG(unit_cost_yuan),0) AS a, COALESCE(MAX(unit_cost_yuan),0) AS b, COALESCE(MIN(unit_cost_yuan),0) AS c", true) {
			add("平均吨水全成本", "元/m³", "授权厂站", agg.A)
			add("最高吨水全成本", "元/m³", "授权厂站", agg.B)
			add("最低吨水全成本", "元/m³", "授权厂站", agg.C)
		}
		var plantCosts []struct {
			PlantID uint
			Cost    float64
		}
		var plantBudgets []struct {
			PlantID  uint
			Budget   float64
			Executed float64
		}
		if h.DB.Migrator().HasTable("t48_annual_budgets") {
			err := httputil.ApplyPlantScope(h.DB.Model(&T48AnnualBudget{}), "plant_id", sc.PlantIDs).Select("plant_id, COALESCE(SUM(annual_budget_wan),0) AS budget, COALESCE(SUM(executed_wan),0) AS executed").Group("plant_id").Order("plant_id ASC").Find(&plantBudgets).Error
			if err == nil && len(plantBudgets) > 0 {
				high, low := -1.0, math.MaxFloat64
				var highPlant, lowPlant uint
				for _, pb := range plantBudgets {
					name := t58AiPlantName(h.DB, pb.PlantID)
					rows = append(rows, map[string]any{"指标": "厂站年度预算额", "数值": pb.Budget, "单位": "万元", "维度": name})
					rows = append(rows, map[string]any{"指标": "厂站年度已支出", "数值": pb.Executed, "单位": "万元", "维度": name})
					if pb.Budget > 0 {
						rate := pb.Executed / pb.Budget * 100
						rows = append(rows, map[string]any{"指标": "厂站预算执行率", "数值": rate, "单位": "%", "维度": name})
						if rate > high {
							high, highPlant = rate, pb.PlantID
						}
						if rate < low {
							low, lowPlant = rate, pb.PlantID
						}
					}
				}
				if highPlant > 0 {
					rows = append(rows, map[string]any{"指标": "最高预算执行率厂站", "数值": high, "单位": "%", "维度": t58AiPlantName(h.DB, highPlant)})
				}
				if lowPlant > 0 {
					rows = append(rows, map[string]any{"指标": "最低预算执行率厂站", "数值": low, "单位": "%", "维度": t58AiPlantName(h.DB, lowPlant)})
				}
			}
		}
		if h.DB.Migrator().HasTable("t48_unit_water_costs") {
			err := httputil.ApplyPlantScope(h.DB.Model(&T48UnitWaterCost{}), "plant_id", sc.PlantIDs).Select("plant_id, AVG(unit_cost_yuan) AS cost").Group("plant_id").Order("cost DESC").Find(&plantCosts).Error
			if err == nil && len(plantCosts) > 0 {
				for _, pc := range plantCosts {
					rows = append(rows, map[string]any{"指标": "厂站吨水全成本", "数值": pc.Cost, "单位": "元/m³", "维度": t58AiPlantName(h.DB, pc.PlantID)})
				}
				rows = append(rows, map[string]any{"指标": "最高吨水成本厂站", "数值": plantCosts[0].Cost, "单位": "元/m³", "维度": t58AiPlantName(h.DB, plantCosts[0].PlantID)})
				last := plantCosts[len(plantCosts)-1]
				rows = append(rows, map[string]any{"指标": "最低吨水成本厂站", "数值": last.Cost, "单位": "元/m³", "维度": t58AiPlantName(h.DB, last.PlantID)})
			}
		}
	case "carbon":
		if query("t45_carbon_inventories", &T45CarbonInventory{}, "COALESCE(SUM(net_tco2e),0) AS a", true) {
			add("净碳排放", "tCO₂e", "授权厂站", agg.A)
		}
		var greenPowerKwh float64
		if query("t45_green_energy_ledger", &T45GreenEnergyLedger{}, "COALESCE(SUM(generated_kwh),0) AS a", true) {
			greenPowerKwh = agg.A
			add("绿电发电量", "kWh", "授权厂站", agg.A)
		}
		var consumedPowerKwh float64
		if h.DB.Migrator().HasTable("t45_carbon_inventories") {
			if httputil.ApplyPlantScope(h.DB.Model(&T45CarbonInventory{}), "plant_id", sc.PlantIDs).Select("COALESCE(SUM(power_kwh),0)").Scan(&consumedPowerKwh).Error == nil && consumedPowerKwh > 0 {
				add("绿电发电占比", "%", "授权厂站", greenPowerKwh/consumedPowerKwh*100)
			}
		}
		if query("t50_carbon_assets", &T50CarbonAsset{}, "COALESCE(SUM(volume_tco2e),0) AS a, COALESCE(SUM(market_val_wan),0) AS b", true) {
			add("碳资产持有量", "吨", "授权厂站", agg.A)
			add("碳资产市场估值", "万元", "授权厂站", agg.B)
		}
		if query("t50_esg_snapshots", &T50EsgSnapshot{}, "COALESCE(MAX(total_esg_score),0) AS a", true) {
			add("ESG最高综合分", "分", "授权厂站", agg.A)
		}
		var latestESG T50EsgSnapshot
		if h.DB.Migrator().HasTable("t50_esg_snapshots") && httputil.ApplyPlantScope(h.DB.Model(&T50EsgSnapshot{}), "plant_id", sc.PlantIDs).Where("snap_status = ?", "published").Order("report_year DESC, id DESC").First(&latestESG).Error == nil {
			rows = append(rows, map[string]any{"指标": "最新ESG评级", "数值": latestESG.EsgRating, "单位": "", "维度": fmt.Sprintf("%d年，综合分%.2f", latestESG.ReportYear, latestESG.TotalEsgScore)})
		}
	case "permit":
		if query("t45_env_permits", &T45EnvPermit{}, "SUM(CASE WHEN status IN ('active','expiring') THEN 1 ELSE 0 END) AS n, COALESCE(SUM(CASE WHEN status IN ('active','expiring') THEN annual_cod_limit_t ELSE 0 END),0) AS a, COALESCE(SUM(CASE WHEN status IN ('active','expiring') THEN annual_nh3_limit_t ELSE 0 END),0) AS b", true) {
			add("有效许可证数", "张", "授权厂站", float64(agg.N))
			add("COD年配额", "吨", "授权厂站", agg.A)
			add("氨氮年配额", "吨", "授权厂站", agg.B)
		}
		if query("t45_env_exec_reports", &T45EnvExecReport{}, "COALESCE(SUM(actual_cod_t),0) AS a, COALESCE(SUM(actual_nh3_t),0) AS b, SUM(CASE WHEN status='archived' THEN 1 ELSE 0 END) AS n", true) {
			add("COD已用配额", "吨", "执行报告", agg.A)
			add("氨氮已用配额", "吨", "执行报告", agg.B)
			add("已归档执行报告", "份", "执行报告", float64(agg.N))
		}
		var permitCOD, permitNH3, usedCOD, usedNH3 float64
		if h.DB.Migrator().HasTable("t45_env_permits") && h.DB.Migrator().HasTable("t45_env_exec_reports") {
			_ = httputil.ApplyPlantScope(h.DB.Model(&T45EnvPermit{}).Where("status IN ?", []string{"active", "expiring"}), "plant_id", sc.PlantIDs).Select("COALESCE(SUM(annual_cod_limit_t),0)").Scan(&permitCOD).Error
			_ = httputil.ApplyPlantScope(h.DB.Model(&T45EnvPermit{}).Where("status IN ?", []string{"active", "expiring"}), "plant_id", sc.PlantIDs).Select("COALESCE(SUM(annual_nh3_limit_t),0)").Scan(&permitNH3).Error
			_ = httputil.ApplyPlantScope(h.DB.Model(&T45EnvExecReport{}), "plant_id", sc.PlantIDs).Select("COALESCE(SUM(actual_cod_t),0)").Scan(&usedCOD).Error
			_ = httputil.ApplyPlantScope(h.DB.Model(&T45EnvExecReport{}), "plant_id", sc.PlantIDs).Select("COALESCE(SUM(actual_nh3_t),0)").Scan(&usedNH3).Error
			add("COD年配额余量", "吨", "有效许可证", permitCOD-usedCOD)
			add("氨氮年配额余量", "吨", "有效许可证", permitNH3-usedNH3)
			if permitCOD > 0 {
				add("COD配额使用率", "%", "有效许可证", usedCOD/permitCOD*100)
			}
			if permitNH3 > 0 {
				add("氨氮配额使用率", "%", "有效许可证", usedNH3/permitNH3*100)
			}
		}
		if query("t50_gov_report_packages", &T50GovReportPackage{}, "COUNT(*) AS n, SUM(CASE WHEN pkg_status IN ('submitted','accepted') THEN 1 ELSE 0 END) AS a", true) {
			add("三部委已报送包", "个", "授权厂站", agg.A)
			if agg.N > 0 {
				add("三部委上报合规率", "%", "授权厂站", agg.A/float64(agg.N)*100)
			}
		}
	case "cis":
		if query("t48_cis_bills", &T48CisBill{}, "COALESCE(SUM(total_amount),0) AS a, COALESCE(SUM(paid_amount),0) AS b", true) {
			add("水费应收", "元", "授权厂站", agg.A)
			add("水费实收", "元", "授权厂站", agg.B)
			if agg.A > 0 {
				add("收缴率", "%", "授权厂站", agg.B/agg.A*100)
			}
		}
		if query("t48_ar_aging_ledgers", &T48ArAgingLedger{}, "COALESCE(SUM(CASE WHEN overdue_days>90 THEN outstanding_wan ELSE 0 END),0) AS a", true) {
			add("超90天长账龄未收金额", "万元", "授权厂站", agg.A)
		}
		today := time.Now().Format("2006-01-02")
		nearDue := time.Now().AddDate(0, 0, 90).Format("2006-01-02")
		if query("t48_cis_water_meters", &T48CisWaterMeter{}, "SUM(CASE WHEN caliber_dn>=50 THEN 1 ELSE 0 END) AS n, SUM(CASE WHEN caliber_dn>=50 AND status='installed' AND verify_cert_no<>'' AND next_due_date>=? THEN 1 ELSE 0 END) AS a, SUM(CASE WHEN caliber_dn>=50 AND (status='due_rotate' OR (next_due_date<>'' AND next_due_date<=?)) THEN 1 ELSE 0 END) AS b, SUM(CASE WHEN caliber_dn>=50 AND status='installed' AND next_due_date>? AND next_due_date<=? THEN 1 ELSE 0 END) AS c", true, today, today, today, nearDue) {
			add("大表总数", "只", "授权厂站", float64(agg.N))
			add("强检合格/在期", "只", "授权厂站", agg.A)
			add("临期强检大表（90天内）", "只", "授权厂站", agg.C)
			add("超期强检大表", "只", "授权厂站", agg.B)
		}
	case "ppp":
		if query("t50_ppp_concessions", &T50PppConcession{}, "SUM(CASE WHEN proj_status='operating' THEN 1 ELSE 0 END) AS n", true) {
			add("PPP在管项目", "个", "授权厂站", float64(agg.N))
		}
		if query("t50_ppp_take_or_pay", &T50PppTakeOrPay{}, "COALESCE(SUM(shortfall_vol_wan)*10000,0) AS a, COALESCE(SUM(shortfall_vol_wan*base_price_yuan),0) AS b", true) {
			add("保底水量差额", "m³", "授权厂站", agg.A)
			add("保底补偿金额", "万元", "授权厂站", agg.B)
		}
		if query("t50_group_contracts", &T50GroupContract{}, "COALESCE(SUM(CASE WHEN direction='expense' THEN current_amt_wan ELSE 0 END),0) AS a, COALESCE(SUM(CASE WHEN direction='expense' THEN paid_or_rec_wan ELSE 0 END),0) AS b, SUM(CASE WHEN direction='expense' THEN 1 ELSE 0 END) AS n, SUM(CASE WHEN direction='expense' AND paid_or_rec_wan>current_amt_wan THEN 1 ELSE 0 END) AS c, SUM(CASE WHEN direction='expense' AND exec_pct>100 THEN 1 ELSE 0 END) AS d", true) {
			add("集团合同总额", "万元", "授权厂站", agg.A)
			add("已付金额", "万元", "授权厂站", agg.B)
			if agg.A > 0 {
				add("合同支付率", "%", "授权厂站", agg.B/agg.A*100)
			}
			add("疑似超付合同", "份", "付款超过合同额", agg.C)
			add("高风险执行合同", "份", "执行比例超过100%", agg.D)
		}
	case "hse":
		if query("t50_hse_risk_points", &T50HseRiskPoint{}, "SUM(CASE WHEN risk_color='red' THEN 1 ELSE 0 END) AS a, SUM(CASE WHEN risk_color='orange' THEN 1 ELSE 0 END) AS b, SUM(CASE WHEN risk_color='yellow' THEN 1 ELSE 0 END) AS c, SUM(CASE WHEN risk_color='blue' THEN 1 ELSE 0 END) AS d", true) {
			add("红色风险点", "个", "四色分级", agg.A)
			add("橙色风险点", "个", "四色分级", agg.B)
			add("黄色风险点", "个", "四色分级", agg.C)
			add("蓝色风险点", "个", "四色分级", agg.D)
		}
		if query("t41_hse_permits", &T41HsePermit{}, "SUM(CASE WHEN status IN ('working','suspended') THEN 1 ELSE 0 END) AS a", true) {
			add("在办八大作业票", "张", "八大作业", agg.A)
		}
		if query("t48_electric_two_tickets", &T48ElectricTwoTicket{}, "COUNT(*) AS n", true) {
			add("电气两票执行数", "张", "电气两票", float64(agg.N))
		}
		if query("t45_fence_sos_events", &T45FenceSosEvent{}, "SUM(CASE WHEN status NOT IN ('closed','resolved') THEN 1 ELSE 0 END) AS n", true) {
			add("未闭环电子围栏SOS", "起", "电子围栏", float64(agg.N))
		}
	case "wwtp":
		if query("t49_wwtp_bio_diagnostics", &T49WwtpBioDiagnostic{}, "COUNT(DISTINCT CASE WHEN diag_status='sludge_bulking' THEN plant_id END) AS n, SUM(CASE WHEN diag_status='sludge_bulking' THEN 1 ELSE 0 END) AS a, COALESCE(AVG(sv30_pct),0) AS b", true) {
			add("SV30平均值", "%", "生化诊断", agg.B)
			add("SV30膨胀异常风险厂站数", "座", "授权厂站", float64(agg.N))
		}
		if query("t50_membrane_trains", &T50MembraneTrain{}, "COALESCE(AVG(current_tmp_kpa),0) AS a, SUM(CASE WHEN health_status='replace_warn' THEN 1 ELSE 0 END) AS b, SUM(CASE WHEN health_status='need_cip' THEN 1 ELSE 0 END) AS c", true) {
			add("膜组平均TMP", "kPa", "膜列", agg.A)
			add("高风险膜列", "列", "膜列", agg.B)
			add("待CIP膜列", "列", "膜列", agg.C)
		}
		if query("t50_ind_discharge_contracts", &T50IndDischargeContract{}, "COUNT(*) AS n", true) {
			add("工业纳管合同", "份", "授权厂站", float64(agg.N))
		}
		if query("t50_ind_surcharge_bills", &T50IndSurchargeBill{}, "COALESCE(SUM(penalty_fee_yuan),0) AS a", true) {
			add("超标加价应收", "元", "授权厂站", agg.A)
		}
		if query("t48_reclaimed_supply_logs", &T48ReclaimedSupplyLog{}, "COALESCE(SUM(supplied_wan_m3),0) AS a", true) {
			add("再生水回用供水量", "万m³", "授权厂站", agg.A)
		}
	case "supply":
		if query("t49_supply_filter_disinfect", &T49SupplyFilterDisinfect{}, "COUNT(*) AS n, SUM(CASE WHEN ct_pass=1 THEN 1 ELSE 0 END) AS a", true) {
			if agg.N > 0 {
				add("滤池/消毒CT达标率", "%", "运行记录", agg.A/float64(agg.N)*100)
			}
		}
		if query("t48_gb5749_full_reports", &T48Gb5749FullReport{}, "COUNT(*) AS n, COALESCE(AVG(pass_rate_pct),0) AS a", true) {
			if agg.N > 0 {
				add("GB5749全分析合格率", "%", "全分析报告", agg.A)
			}
		}
		if query("t50_sec_clean_records", &T50SecCleanRecord{}, "COUNT(*) AS n, SUM(CASE WHEN clean_status='qualified' THEN 1 ELSE 0 END) AS a", true) {
			if agg.N > 0 {
				add("二供水箱洗消合格率", "%", "洗消记录", agg.A/float64(agg.N)*100)
			}
		}
		if query("t50_burst_simulations", &T50BurstSimulation{}, "COALESCE(MAX(affected_households),0) AS a, COALESCE(MAX(est_total_loss_m3),0) AS b", true) {
			add("爆管仿真最大影响户数", "户", "仿真记录", agg.A)
			add("最大估算漏水量", "m³", "仿真记录", agg.B)
		}
	case "hydro":
		if query("t50_dam_monitor_points", &T50DamMonitorPoint{}, "COUNT(*) AS n, SUM(CASE WHEN safety_status='normal' THEN 1 ELSE 0 END) AS a", true) {
			add("大坝正常测点", "个", "测点", agg.A)
			add("大坝测点总数", "个", "测点", float64(agg.N))
		}
		if query("t50_dam_readings", &T50DamReading{}, "SUM(CASE WHEN reading_grade IN ('attention','danger') THEN 1 ELSE 0 END) AS n", true) {
			add("超限告警读数", "条", "监测读数", float64(agg.N))
		}
		if query("t50_joint_dispatch_cmds", &T50JointDispatchCmd{}, "COUNT(*) AS n, SUM(CASE WHEN cmd_status IN ('executed','reviewed') THEN 1 ELSE 0 END) AS a", true) {
			if agg.N > 0 {
				add("联合调度令完成率", "%", "调度令", agg.A/float64(agg.N)*100)
			}
		}
		if query("t48_hydro_eco_flows", &T48HydroEcoFlow{}, "COUNT(*) AS n, SUM(CASE WHEN eco_status='compliant' THEN 1 ELSE 0 END) AS a", true) {
			if agg.N > 0 {
				add("生态流量达标率", "%", "生态流量", agg.A/float64(agg.N)*100)
			}
		}
		if query("t49_hydro_irrigation_plans", &T49HydroIrrigationPlan{}, "COALESCE(SUM(terminal_deliv_wan_m3),0) AS a, COALESCE(SUM(quota_wan_m3),0) AS b", true) {
			if agg.B > 0 {
				add("灌区配水完成率", "%", "终端配水量/计划配额", agg.A/agg.B*100)
			}
		}
	case "platform":
		for _, item := range []struct {
			name  string
			model any
		}{{"dwd_wq_hour", nil}, {"dwd_energy_hour", nil}, {"dwd_alarm_event", nil}, {"dws_wq_day", nil}, {"dws_energy_day", nil}, {"dws_ops_day", nil}, {"ads_cockpit_kpi", nil}, {"ads_gov_report", nil}, {"ads_assess_score", nil}} {
			if h.DB.Migrator().HasTable(item.name) {
				var n int64
				db := h.DB.Table(item.name)
				if t58AiHasPlantID(h.DB, item.name) {
					db = httputil.ApplyPlantScope(db, "plant_id", sc.PlantIDs)
				}
				db.Count(&n)
				add(item.name, "行", "物理数仓表", float64(n))
			}
		}
		if h.DB.Migrator().HasTable("dp_elt_runs") {
			var latest struct {
				Status     string
				DurationMs int64 `gorm:"column:duration_ms"`
			}
			if h.DB.Table("dp_elt_runs").Select("status, duration_ms").Order("started_at DESC").Limit(1).Scan(&latest).Error == nil && latest.Status != "" {
				add("最近ELT耗时", "ms", latest.Status, float64(latest.DurationMs))
			}
		}
		if h.DB.Migrator().HasTable("dp_quality_scores") {
			var score float64
			if httputil.ApplyPlantScope(h.DB.Table("dp_quality_scores"), "plant_id", sc.PlantIDs).Select("COALESCE(AVG(score),0)").Scan(&score).Error == nil {
				add("数据质量评分均值", "分", "授权厂站", score)
			}
		}
		if h.DB.Migrator().HasTable("sw_schema_migrations") {
			var version string
			if h.DB.Table("sw_schema_migrations").Select("version").Order("version DESC").Limit(1).Scan(&version).Error == nil && version != "" {
				add("最新SQL迁移版本", "版本", "只读元信息", 0)
				rows[len(rows)-1]["数值"] = version
			}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	q.Metrics = []string{"enterprise_metrics"}
	q.GroupBy = "none"
	cols := []dsl.Column{{Key: "指标", Name: "指标"}, {Key: "数值", Name: "数值"}, {Key: "单位", Name: "单位"}, {Key: "维度", Name: "维度"}}
	return &dsl.Result{Query: q, Columns: cols, Rows: rows}
}

func t58AiFollowUps(topic string) []string {
	switch topic {
	case "budget":
		return []string{"按厂站查看年度预算执行率和吨水成本排名", "哪些厂站预算执行率超过90%？"}
	case "carbon":
		return []string{"查看双碳排放、绿电占比和ESG评级", "按厂站查看双碳排放和绿电占比"}
	case "permit":
		return []string{"查看排污许可配额余量及使用率", "三部委监管上报有哪些待归档？"}
	case "cis":
		return []string{"供水CIS营收收缴率、超90天应收与大表强检", "大表强检临期清单有多少？"}
	case "ppp":
		return []string{"PPP特许经营保底水量差额与补偿金额", "集团合同防超付支付率和高风险合同提示"}
	case "hse":
		return []string{"HSE四色风险点、八大作业票超期与电子围栏SOS闭环", "红线阻塞和未闭环电子围栏SOS数量"}
	case "wwtp":
		return []string{"污水生化镜检SV30异常、膜系统TMP与再生水回用量", "工业废水超标加价应收与膜列待CIP数量"}
	case "supply":
		return []string{"滤池反冲洗、消毒CT和GB5749全分析合格率", "二供洗消合格率及爆管仿真最大影响户数"}
	case "hydro":
		return []string{"查看大坝测点告警和联合调度完成率", "生态流量与灌区配水完成率是多少？"}
	default:
		return []string{"查看最近ELT运行状态和数据质量评分", "查看9张物理数仓表行数与最新SQL迁移版本"}
	}
}

func t58AiNarrative(topic string, rows []map[string]any) string {
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, fmt.Sprintf("%s %v%s", r["指标"], r["数值"], r["单位"]))
	}
	return map[string]string{"budget": "预算与成本聚合结果：", "carbon": "双碳与ESG聚合结果：", "permit": "排污许可与监管上报聚合结果：", "cis": "CIS营收、账龄与大表强检聚合结果：", "ppp": "PPP经营和集团合同聚合结果：", "hse": "HSE风险点及作业票聚合结果：", "wwtp": "污水深度处理与再生水聚合结果：", "supply": "供水消毒、全分析与爆管仿真结果：", "hydro": "大坝、水库调度与灌区水利指标：", "platform": "数据中台只读运行摘要："}[topic] + strings.Join(parts, "；") + "。统计范围为当前授权厂站，缺失的业务表未计入。"
}

func t58AiHasPlantID(db *gorm.DB, table string) bool {
	cols, err := db.Migrator().ColumnTypes(table)
	if err != nil {
		return false
	}
	for _, col := range cols {
		if strings.EqualFold(col.Name(), "plant_id") {
			return true
		}
	}
	return false
}

func t58AiPlantName(db *gorm.DB, id uint) string {
	var plant model.Plant
	if err := db.Select("id, name, short_name").First(&plant, id).Error; err != nil {
		return fmt.Sprintf("厂站%d", id)
	}
	if strings.TrimSpace(plant.ShortName) != "" {
		return plant.ShortName
	}
	if strings.TrimSpace(plant.Name) != "" {
		return plant.Name
	}
	return fmt.Sprintf("厂站%d", id)
}
