package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"swplatform/internal/dataplatform"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() { AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT58CockpitPanorama(a) }) }

func (h *H) registerT58CockpitPanorama(a *gin.RouterGroup) {
	g := a.Group("/cockpit/panorama")
	g.GET("/business", h.t58CkBusiness)
	g.GET("/safety", h.t58CkSafety)
	g.GET("/project", h.t58CkProject)
	g.GET("/governance", h.t58CkGovernance)
}

func (h *H) t58CkCached(c *gin.Context, name string, build func([]uint) map[string]any) {
	ids := append([]uint(nil), mw.Get(c).PlantIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	raw, _ := json.Marshal(ids)
	sum := sha256.Sum256(raw)
	key := "t58:cockpit:" + name + ":" + hex.EncodeToString(sum[:])
	if h.Cache != nil {
		if val, ok, err := h.Cache.Get(c.Request.Context(), key); err == nil && ok {
			var result map[string]any
			if json.Unmarshal([]byte(val), &result) == nil {
				resp.OK(c, result)
				return
			}
		}
	}
	result := map[string]any{"hasData": false}
	if h.DB != nil {
		result = build(ids)
	}
	if h.Cache != nil {
		if val, err := json.Marshal(result); err == nil {
			_ = h.Cache.Set(context.Background(), key, string(val), 30*time.Second)
		}
	}
	resp.OK(c, result)
}

func t58CkCount(db *gorm.DB, model any, ids []uint) (int64, bool) {
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(model) {
		return 0, false
	}
	var count int64
	if err := db.Model(model).Where("plant_id IN ?", ids).Count(&count).Error; err != nil {
		return 0, false
	}
	var total int64
	if err := db.Session(&gorm.Session{NewDB: true}).Model(model).Where("plant_id IN ?", ids).Count(&total).Error; err != nil {
		return 0, false
	}
	return count, total > 0
}

func t58CkSum(db *gorm.DB, model any, ids []uint, column string) (float64, bool) {
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(model) {
		return 0, false
	}
	var value *float64
	if err := db.Model(model).Where("plant_id IN ?", ids).Select("SUM(" + column + ")").Scan(&value).Error; err != nil || value == nil {
		return 0, false
	}
	return *value, true
}

func t58CkAvg(db *gorm.DB, model any, ids []uint, column string) (float64, bool) {
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(model) {
		return 0, false
	}
	var value *float64
	if err := db.Model(model).Where("plant_id IN ?", ids).Select("AVG(" + column + ")").Scan(&value).Error; err != nil || value == nil {
		return 0, false
	}
	return *value, true
}

func t58CkProjectChangeCount(db *gorm.DB, ids []uint) (int64, bool) {
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&T41ProjectChange{}) || !db.Migrator().HasTable(&T41WaterProject{}) {
		return 0, false
	}
	var approved int64
	query := db.Model(&T41ProjectChange{}).Joins("JOIN t41_water_projects ON t41_water_projects.id = t41_project_changes.project_id").Where("t41_water_projects.plant_id IN ?", ids)
	if err := query.Where("t41_project_changes.status = ?", "approved").Count(&approved).Error; err != nil {
		return 0, false
	}
	var total int64
	query = db.Session(&gorm.Session{NewDB: true}).Model(&T41ProjectChange{}).Joins("JOIN t41_water_projects ON t41_water_projects.id = t41_project_changes.project_id").Where("t41_water_projects.plant_id IN ?", ids)
	if err := query.Count(&total).Error; err != nil {
		return 0, false
	}
	return approved, total > 0
}

func t58CkNullable(v float64, ok bool, places int) any {
	if !ok {
		return nil
	}
	switch places {
	case 1:
		return httputil.Round1(v)
	case 2:
		return httputil.Round2(v)
	case 3:
		return httputil.Round3(v)
	default:
		return httputil.Round4(v)
	}
}

func (h *H) t58CkBusiness(c *gin.Context) {
	h.t58CkCached(c, "business", func(ids []uint) map[string]any {
		db := h.DB
		budget, hb := t58CkSum(db, &T48AnnualBudget{}, ids, "annual_budget_wan")
		actual, ha := t58CkSum(db, &T48AnnualBudget{}, ids, "executed_wan")
		cost, hc := t58CkSum(db, &T48UnitWaterCost{}, ids, "total_cost_wan")
		volume, hv := t58CkSum(db, &T48UnitWaterCost{}, ids, "volume_wan_m3")
		power, hp := t58CkSum(db, &T48UnitWaterCost{}, ids, "power_cost_wan")
		chem, hch := t58CkSum(db, &T48UnitWaterCost{}, ids, "chem_cost_wan")
		labor, hl := t58CkSum(db, &T48UnitWaterCost{}, ids, "labor_cost_wan")
		depr, hd := t58CkSum(db, &T48UnitWaterCost{}, ids, "deprec_admin_cost_wan")
		bills, hbill := t58CkCount(db, &T48CisBill{}, ids)
		paid, hpaid := t58CkSum(db, &T48CisBill{}, ids, "paid_amount")
		unpaid, hunpaid := t58CkSum(db, &T48CisBill{}, ids, "unpaid_amount")
		ar90, hasAR90 := t58CkSum(db.Model(&T48ArAgingLedger{}).Where("aging_bucket IN ?", []string{"91-180", "181-365", "365+"}), &T48ArAgingLedger{}, ids, "outstanding_wan")
		pppN, hppp := t58CkCount(db.Model(&T50PppConcession{}).Where("proj_status IN ?", []string{"operating", "price_adjusting", "handback_prep"}), &T50PppConcession{}, ids)
		guaranteed, hg := t58CkSum(db, &T50PppTakeOrPay{}, ids, "guaranteed_vol_wan")
		actualVol, hav := t58CkSum(db, &T50PppTakeOrPay{}, ids, "actual_vol_wan")
		priceAdjust, hpa := t58CkCount(db.Model(&T50PppPriceAdjust{}).Where("adjust_stage IN ?", []string{"submitted", "hearing"}), &T50PppPriceAdjust{}, ids)
		carbon, hcarbon := t58CkSum(db, &T45CarbonInventory{}, ids, "gross_tco2e")
		carbonPower, hcpower := t58CkSum(db, &T45CarbonInventory{}, ids, "power_kwh")
		green, hgreen := t58CkSum(db, &T45GreenEnergyLedger{}, ids, "generated_kwh")
		assets, hassets := t58CkSum(db.Model(&T50CarbonAsset{}).Where("asset_type IN ?", []string{"ccer_credit", "gec_cert"}), &T50CarbonAsset{}, ids, "volume_tco2e")
		return map[string]any{"hasData": hb || hc || hbill || hasAR90 || hppp || hg || hcarbon || hgreen || hassets, "budget": t58CkNullable(budget, hb, 2), "actual": t58CkNullable(actual, ha, 2), "executionPct": t58CkNullable(httputil.SafeDiv(actual, budget)*100, hb && ha && budget != 0, 1), "unitCost": map[string]any{"hasData": hc, "totalWan": t58CkNullable(cost, hc, 2), "unitCostYuan": t58CkNullable(httputil.SafeDiv(cost, volume), hc && hv && volume != 0, 3), "powerWan": t58CkNullable(power, hp, 2), "chemicalWan": t58CkNullable(chem, hch, 2), "laborWan": t58CkNullable(labor, hl, 2), "depreciationWan": t58CkNullable(depr, hd, 2)}, "cis": map[string]any{"hasData": hbill || hasAR90, "bills": t58CkNullable(float64(bills), hbill, 0), "collectedWan": t58CkNullable(paid/10000, hpaid, 2), "receivableBalanceWan": t58CkNullable(unpaid/10000, hunpaid, 2), "over90DaysWan": t58CkNullable(ar90, hasAR90, 2), "collectionPct": t58CkNullable(httputil.SafeDiv(paid, paid+unpaid)*100, hpaid && hunpaid && paid+unpaid != 0, 1)}, "ppp": map[string]any{"hasData": hppp || hg || hav || hpa, "activeProjects": t58CkNullable(float64(pppN), hppp, 0), "guaranteedWanM3": t58CkNullable(guaranteed, hg, 2), "actualWanM3": t58CkNullable(actualVol, hav, 2), "fulfillmentPct": t58CkNullable(httputil.SafeDiv(actualVol, guaranteed)*100, hg && hav && guaranteed != 0, 1), "priceAdjusting": t58CkNullable(float64(priceAdjust), hpa, 0)}, "carbon": map[string]any{"hasData": hcarbon || hgreen || hassets, "grossTco2e": t58CkNullable(carbon, hcarbon, 2), "greenKwh": t58CkNullable(green, hgreen, 2), "greenSharePct": t58CkNullable(httputil.SafeDiv(green, carbonPower)*100, hgreen && hcpower && carbonPower != 0, 1), "certifiedAssetsTco2e": t58CkNullable(assets, hassets, 2)}}
	})
}

func (h *H) t58CkSafety(c *gin.Context) {
	h.t58CkCached(c, "safety", func(ids []uint) map[string]any {
		db := h.DB
		red, hr := t58CkCount(db.Model(&T50HseRiskPoint{}).Where("risk_color = ? AND risk_status = ?", "red", "active"), &T50HseRiskPoint{}, ids)
		orange, ho := t58CkCount(db.Model(&T50HseRiskPoint{}).Where("risk_color = ? AND risk_status = ?", "orange", "active"), &T50HseRiskPoint{}, ids)
		yellow, hy := t58CkCount(db.Model(&T50HseRiskPoint{}).Where("risk_color = ? AND risk_status = ?", "yellow", "active"), &T50HseRiskPoint{}, ids)
		blue, hb := t58CkCount(db.Model(&T50HseRiskPoint{}).Where("risk_color = ? AND risk_status = ?", "blue", "active"), &T50HseRiskPoint{}, ids)
		activePermit, hp := t58CkCount(db.Model(&T41HsePermit{}).Where("status IN ?", []string{"working", "suspended"}), &T41HsePermit{}, ids)
		electric, he := t58CkCount(db.Model(&T48ElectricTwoTicket{}).Where("status IN ?", []string{"issued", "permitted", "executing"}), &T48ElectricTwoTicket{}, ids)
		overdue, ho2 := t58CkCount(db.Model(&T41HsePermit{}).Where("status = ?", "suspended"), &T41HsePermit{}, ids)
		permits, hpe := t58CkCount(db.Model(&T45EnvPermit{}).Where("status IN ?", []string{"active", "expiring"}), &T45EnvPermit{}, ids)
		quota, hq := t58CkCount(db.Model(&T45EnvExecReport{}).Where("quota_use_pct >= ?", 90), &T45EnvExecReport{}, ids)
		reports, hrp := t58CkCount(db, &T45EnvExecReport{}, ids)
		archived, har := t58CkCount(db.Model(&T45EnvExecReport{}).Where("status = ?", "archived"), &T45EnvExecReport{}, ids)
		drills, hd := t58CkCount(db, &T48EmergencyDrill{}, ids)
		fire, hf := t58CkCount(db, &T45FireFacility{}, ids)
		normal, hn := t58CkCount(db.Model(&T45FireFacility{}).Where("status = ? AND pressure_ok = ?", "normal", true), &T45FireFacility{}, ids)
		sos, hs := t58CkCount(db.Model(&T45FenceSosEvent{}).Where("status IN ?", []string{"open", "acked"}), &T45FenceSosEvent{}, ids)
		return map[string]any{"hasData": hr || ho || hy || hb || hp || he || hpe || hrp || hd || hf || hs, "risks": map[string]any{"hasData": hr || ho || hy || hb, "red": t58CkNullable(float64(red), hr, 0), "orange": t58CkNullable(float64(orange), ho, 0), "yellow": t58CkNullable(float64(yellow), hy, 0), "blue": t58CkNullable(float64(blue), hb, 0)}, "permits": map[string]any{"hasData": hp || he, "activeHighRisk": t58CkNullable(float64(activePermit), hp, 0), "activeElectric": t58CkNullable(float64(electric), he, 0), "blocked": t58CkNullable(float64(overdue), ho2, 0)}, "environment": map[string]any{"hasData": hpe || hrp, "validPermits": t58CkNullable(float64(permits), hpe, 0), "quotaWarnings": t58CkNullable(float64(quota), hq, 0), "archivedRatePct": t58CkNullable(httputil.SafeDiv(float64(archived), float64(reports))*100, hrp && har && reports > 0, 1)}, "response": map[string]any{"hasData": hd || hf || hs, "drills": t58CkNullable(float64(drills), hd, 0), "fireGoodPct": t58CkNullable(httputil.SafeDiv(float64(normal), float64(fire))*100, hf && hn && fire > 0, 1), "openFenceSos": t58CkNullable(float64(sos), hs, 0)}}
	})
}

func (h *H) t58CkProject(c *gin.Context) {
	h.t58CkCached(c, "project", func(ids []uint) map[string]any {
		db := h.DB
		projects, hp := t58CkCount(db.Model(&T41WaterProject{}).Where("status = ?", "building"), &T41WaterProject{}, ids)
		budget, hb := t58CkSum(db, &T41WaterProject{}, ids, "budget_wan")
		changes, hc := t58CkProjectChangeCount(db, ids)
		warnProjects, hwarn := t58CkCount(db.Model(&T41WaterProject{}).Where("budget_light IN ?", []string{"yellow", "red"}), &T41WaterProject{}, ids)
		transferred, htransferred := t58CkCount(db.Model(&T41WaterProject{}).Where("transferred_to_asset = ? OR status = ?", true, "transferred"), &T41WaterProject{}, ids)
		completedProjects, hcompletedProjects := t58CkCount(db.Model(&T41WaterProject{}).Where("status IN ?", []string{"completed", "accepted", "transferred"}), &T41WaterProject{}, ids)
		contracts, hct := t58CkSum(db, &T50GroupContract{}, ids, "current_amt_wan")
		paid, hpaid := t58CkSum(db, &T50GroupContract{}, ids, "paid_or_rec_wan")
		milestones, hm := t58CkCount(db.Model(&T50ContractMilestone{}).Where("node_status = ?", "rejected"), &T50ContractMilestone{}, ids)
		handovers, hh := t58CkCount(db, &T45DigitalHandover{}, ids)
		complete, hcomplete := t58CkCount(db.Model(&T45DigitalHandover{}).Where("has_as_built_drawings = ? AND has_equip_ledger = ? AND has_io_point_table = ? AND has_twin3d_model = ? AND status = ?", true, true, true, true, "archived"), &T45DigitalHandover{}, ids)
		return map[string]any{"hasData": hp || hb || hc || hwarn || htransferred || hct || hm || hh, "waterProjects": map[string]any{"hasData": hp || hb || hc || hwarn || hcompletedProjects, "building": t58CkNullable(float64(projects), hp, 0), "budgetWan": t58CkNullable(budget, hb, 2), "approvedChanges": t58CkNullable(float64(changes), hc, 0), "budgetWarnings": t58CkNullable(float64(warnProjects), hwarn, 0), "assetTransferRatePct": t58CkNullable(httputil.SafeDiv(float64(transferred), float64(completedProjects))*100, htransferred && hcompletedProjects && completedProjects > 0, 1)}, "contracts": map[string]any{"hasData": hct || hm, "currentAmountWan": t58CkNullable(contracts, hct, 2), "paidOrReceivedWan": t58CkNullable(paid, hpaid, 2), "paymentPct": t58CkNullable(httputil.SafeDiv(paid, contracts)*100, hct && hpaid && contracts != 0, 1), "blockedPayments": t58CkNullable(float64(milestones), hm, 0)}, "handover": map[string]any{"hasData": hh, "total": t58CkNullable(float64(handovers), hh, 0), "completeRatePct": t58CkNullable(httputil.SafeDiv(float64(complete), float64(handovers))*100, hh && hcomplete && handovers > 0, 1)}}
	})
}

func (h *H) t58CkGovernance(c *gin.Context) {
	h.t58CkCached(c, "governance", func(ids []uint) map[string]any {
		db := h.DB
		total, ht := t58CkCount(db, &T50GovReportPackage{}, ids)
		submitted, hs := t58CkCount(db.Model(&T50GovReportPackage{}).Where("pkg_status IN ?", []string{"submitted", "accepted"}), &T50GovReportPackage{}, ids)
		var esg *T50EsgSnapshot
		he := false
		if db.Migrator().HasTable(&T50EsgSnapshot{}) {
			var row T50EsgSnapshot
			if db.Where("plant_id IN ? AND snap_status = ?", ids, "published").Order("report_year DESC").First(&row).Error == nil {
				esg = &row
				he = true
			}
		}
		quality, hq := t58CkAvg(db, &dataplatform.AdsCockpitKpi{}, ids, "data_quality_score")
		green, hg := t58CkSum(db, &T45GreenEnergyLedger{}, ids, "generated_kwh")
		carbonPower, hcpower := t58CkSum(db, &T45CarbonInventory{}, ids, "power_kwh")
		var asOf any
		if db.Migrator().HasTable(&dataplatform.AdsCockpitKpi{}) {
			var row dataplatform.AdsCockpitKpi
			if db.Where("plant_id IN ?", ids).Order("stat_day DESC").First(&row).Error == nil {
				asOf = row.StatDay
			}
		}
		var esgOut any
		if he {
			esgOut = map[string]any{"year": esg.ReportYear, "rating": esg.EsgRating, "score": esg.TotalEsgScore}
		}
		return map[string]any{"hasData": ht || he || hq || hg || hcpower, "reports": map[string]any{"hasData": ht, "total": t58CkNullable(float64(total), ht, 0), "submittedRatePct": t58CkNullable(httputil.SafeDiv(float64(submitted), float64(total))*100, ht && hs && total > 0, 1)}, "esg": map[string]any{"hasData": he, "latest": esgOut}, "warehouse": map[string]any{"hasData": hq, "qualityScore": t58CkNullable(quality, hq, 1), "statDay": asOf}, "greenKwh": t58CkNullable(green, hg, 2), "greenSharePct": t58CkNullable(httputil.SafeDiv(green, carbonPower)*100, hg && hcpower && carbonPower != 0, 1)}
	})
}
