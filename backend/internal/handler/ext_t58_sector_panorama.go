package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/cockpit/sector/supply-deep", func(c *gin.Context) { h.t58SecPanorama(c, "supply") })
		a.GET("/cockpit/sector/wwtp-deep", func(c *gin.Context) { h.t58SecPanorama(c, "wwtp") })
		a.GET("/cockpit/sector/drainage-deep", func(c *gin.Context) { h.t58SecPanorama(c, "drainage") })
		a.GET("/cockpit/sector/hydro-deep", func(c *gin.Context) { h.t58SecPanorama(c, "hydro") })
	})
}

type t58SecTable struct {
	name string
	cols []string
	date string
}

var t58SecTables = map[string][]t58SecTable{
	"supply":   {{"filterDisinfect", []string{"ct_value", "ct_required", "ct_pass"}, "record_date"}, {"gb5749Reports", []string{"report_type", "pass_rate_pct", "status"}, "sample_date"}, {"secondaryCleaning", []string{"clean_status"}, "clean_date"}, {"meterVerification", []string{"status"}, "next_due_date"}, {"meterVerifyLogs", []string{"qualified"}, "verify_date"}, {"burstSimulations", []string{"affected_households", "status"}, "created_at"}},
	"wwtp":     {{"bioDiagnostics", []string{"diag_status", "svi_ml_g"}, "diag_date"}, {"membraneTrains", []string{"current_tmp_kpa", "decay_rate_pct", "health_status"}, "updated_at"}, {"membraneCipLogs", []string{"clean_mode", "recovery_rate_pct"}, "clean_date"}, {"dischargeContracts", []string{"contract_status"}, "updated_at"}, {"surchargeBills", []string{"total_fee_yuan", "bill_status"}, "period_month"}, {"reclaimedCustomers", []string{"customer_status"}, "updated_at"}, {"reclaimedSupply", []string{"supplied_wan_m3"}, "supply_period"}, {"sludgeDisposals", []string{"dry_solids_out_t", "batch_status"}, "period_month"}},
	"drainage": {{"misconnections", []string{"rec_status", "water_test_passed"}, "updated_at"}, {"floodCso", []string{"record_type", "overflow_vol_m3", "response_status"}, "last_event_date"}, {"desiltingOrders", []string{"rec_status", "actual_length_m", "sludge_m3"}, "completed_date"}, {"stormSimulations", []string{"return_period_yr", "storage_fill_pct", "est_overflow_wan_m3", "sim_status"}, "created_at"}},
	"hydro":    {{"damMonitorPoints", []string{"sensor_type", "safety_status", "latest_value"}, "latest_time"}, {"damReadings", []string{"reading_grade", "measured_val"}, "sample_time"}, {"damIncidents", []string{"severity_grade", "incident_status"}, "updated_at"}, {"dispatchCommands", []string{"cmd_status"}, "executed_at"}, {"ecoFlows", []string{"actual_flow_m3s", "min_eco_flow_m3s", "eco_status", "guarantee_rate_pct"}, "stat_period"}, {"irrigationPlans", []string{"quota_wan_m3", "terminal_deliv_wan_m3", "plan_stage"}, ""}},
}

var t58SecTableNames = map[string]string{
	"filterDisinfect": "t49_supply_filter_disinfect", "gb5749Reports": "t48_gb5749_full_reports", "secondaryCleaning": "t50_sec_clean_records", "meterVerification": "t48_cis_water_meters", "meterVerifyLogs": "t49_cis_meter_verify_logs", "burstSimulations": "t50_burst_simulations",
	"bioDiagnostics": "t49_wwtp_bio_diagnostics", "membraneTrains": "t50_membrane_trains", "membraneCipLogs": "t50_membrane_cip_logs", "dischargeContracts": "t50_ind_discharge_contracts", "surchargeBills": "t50_ind_surcharge_bills", "reclaimedCustomers": "t48_reclaimed_customers", "reclaimedSupply": "t48_reclaimed_supply_logs", "sludgeDisposals": "t50_sludge_disposals",
	"misconnections": "t48_drain_misconnections", "floodCso": "t49_drain_flood_cso", "desiltingOrders": "t48_drain_desilting_orders", "stormSimulations": "t50_storm_simulations",
	"damMonitorPoints": "t50_dam_monitor_points", "damReadings": "t50_dam_readings", "damIncidents": "t50_dam_incidents", "dispatchCommands": "t50_joint_dispatch_cmds", "ecoFlows": "t48_hydro_eco_flows", "irrigationPlans": "t49_hydro_irrigation_plans",
}

func t58SecPlantHash(ids []uint) string {
	copyIDs := append([]uint(nil), ids...)
	sort.Slice(copyIDs, func(i, j int) bool { return copyIDs[i] < copyIDs[j] })
	parts := make([]string, len(copyIDs))
	for i, id := range copyIDs {
		parts[i] = fmt.Sprint(id)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, ",")))
	return hex.EncodeToString(sum[:8])
}

func t58SecNumeric(value any) (float64, bool) {
	switch v := value.(type) {
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	case float32:
		return float64(v), true
	case float64:
		return v, true
	case []byte:
		n, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64)
		return n, err == nil
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func t58SecStatus(value any) string {
	if bytes, ok := value.([]byte); ok {
		return string(bytes)
	}
	return fmt.Sprint(value)
}

func (h *H) t58SecPanorama(c *gin.Context, sector string) {
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusInternalServerError, "数据库未初始化")
		return
	}
	ids := mw.Get(c).PlantIDs
	key := "cockpit:t58:sector:" + sector + ":" + t58SecPlantHash(ids)
	store := h.dataCacheStore()
	if store != nil {
		var cached map[string]any
		if ok, err := store.GetJSON(c.Request.Context(), key, &cached); err == nil && ok {
			resp.OK(c, cached)
			return
		}
	}
	out := map[string]any{"hasData": false, "sector": sector, "metrics": map[string]any{}}
	metrics := out["metrics"].(map[string]any)
	if len(ids) > 0 {
		for _, spec := range t58SecTables[sector] {
			name := t58SecTableNames[spec.name]
			if !h.DB.Migrator().HasTable(name) {
				metrics[spec.name] = nil
				continue
			}
			var records []map[string]any
			if err := h.DB.Table(name).Where("plant_id IN ?", ids).Find(&records).Error; err != nil || len(records) == 0 {
				metrics[spec.name] = nil
				continue
			}
			row := map[string]any{"count": len(records)}
			if spec.date != "" {
				latest := ""
				for _, record := range records {
					if value, ok := record[spec.date]; ok && fmt.Sprint(value) > latest {
						latest = fmt.Sprint(value)
					}
				}
				if latest != "" {
					row["latestDate"] = latest
				}
			}
			for _, col := range spec.cols {
				var total float64
				var numberCount int
				var truthCount int
				flagColumn := strings.HasSuffix(col, "pass") || strings.HasSuffix(col, "passed") || col == "qualified"
				statusColumn := strings.Contains(col, "status") || strings.HasSuffix(col, "type") || strings.HasSuffix(col, "grade") || strings.HasSuffix(col, "_stage") || col == "clean_mode"
				statusCounts := map[string]int{}
				for _, record := range records {
					value, ok := record[col]
					if !ok || value == nil {
						continue
					}
					if value == true {
						truthCount++
						continue
					}
					if flagColumn {
						if n, ok := t58SecNumeric(value); ok && n != 0 {
							truthCount++
						}
						continue
					}
					if statusColumn {
						statusCounts[t58SecStatus(value)]++
						continue
					}
					if number, ok := t58SecNumeric(value); ok {
						total += number
						numberCount++
					}
				}
				if numberCount > 0 {
					row["avg_"+col] = httputil.Round2(total / float64(numberCount))
					row["sum_"+col] = httputil.Round2(total)
				}
				if truthCount > 0 || flagColumn {
					row["passed_"+col] = truthCount
				}
				if len(statusCounts) > 0 {
					row[col+"Counts"] = statusCounts
				}
			}
			metrics[spec.name] = row
			out["hasData"] = true
		}
	}
	if store != nil {
		_ = store.SetJSON(c.Request.Context(), key, out, 30*time.Second)
	}
	resp.OK(c, out)
}
