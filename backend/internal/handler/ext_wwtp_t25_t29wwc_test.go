package handler

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"math"
	"swplatform/internal/model"
	"testing"
	"time"
)

func t29wwcWaterBalanceFixture(t *testing.T, missingCode string) (t29wwData, time.Time, time.Time) {
	t.Helper()
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	end := start.Add(24 * time.Hour)
	meters := []struct {
		code, prop string
		value      float64
	}{
		{code: "inflow", prop: "flow_in", value: 100},
		{code: "effluent", prop: "flow_out", value: 70},
		{code: "reuse", prop: "reuse_flow", value: 5},
		{code: "selfUse", prop: "self_use", value: 2},
		{code: "sludgeLoss", prop: "sludge_waste_flow", value: 1},
	}
	for _, meter := range meters {
		b := t29wwTestBinding(t, h, 1, 0, "wwtp_inout", meter.prop, "point-"+meter.prop, "m³/h", "analog", 3600, meter.value, iotQOK, "mqtt", time.Now().Add(-time.Minute))
		for slot := 0; slot < 24; slot++ {
			if meter.code == missingCode && slot == 5 {
				continue
			}
			at := start.Add(time.Duration(slot) * time.Hour)
			t29wwExec(t, h.DB, "INSERT INTO monitor_readings(point_id,ts,value,q,source,recv_ts) VALUES(?,?,?,?,?,?)", b.PointID, at, meter.value, iotQOK, "mqtt", at)
		}
	}
	return t29wwLoad(h.DB, 1, start, end), start, end
}

func TestT29WWCWaterBalanceMeasuredAndIncomplete(t *testing.T) {
	t.Run("complete", func(t *testing.T) {
		data, start, end := t29wwcWaterBalanceFixture(t, "")
		balance := t29wwWaterBalance(data, 1, start, end)
		expected := map[string]float64{"inflow": 2400, "effluent": 1680, "reuse": 120, "selfUse": 48, "sludgeLoss": 24, "residualM3": 528}
		for key, want := range expected {
			got, ok := balance[key].(*float64)
			if !ok || got == nil || math.Abs(*got-want) > 1e-6 {
				t.Fatalf("%s = %v, want %.6f", key, balance[key], want)
			}
		}
		if balance["source"] != "measured" {
			t.Fatalf("source = %v", balance["source"])
		}
		asOf, ok := balance["asOf"].(*time.Time)
		if !ok || asOf == nil || !asOf.After(start.Add(22*time.Hour)) || !asOf.Before(end) {
			t.Fatalf("unreasonable asOf: %v", balance["asOf"])
		}
		for _, key := range []string{"inflow", "effluent", "reuse", "selfUse", "sludgeLoss"} {
			if balance["sources"].(gin.H)[key] != "measured" {
				t.Fatalf("%s source = %v", key, balance["sources"].(gin.H)[key])
			}
		}
	})
	t.Run("missing_component", func(t *testing.T) {
		data, start, end := t29wwcWaterBalanceFixture(t, "selfUse")
		balance := t29wwWaterBalance(data, 1, start, end)
		residual, ok := balance["residualM3"].(*float64)
		if !ok || residual != nil || balance["source"] == "measured" || balance["sources"].(gin.H)["selfUse"] == "measured" {
			t.Fatalf("incomplete balance claimed a measured residual: %v", balance)
		}
	})
}

func t29wwcQualityBinding(t *testing.T, h *H, plantID uint) t29wwBinding {
	t.Helper()
	t29wwcIotCode := fmt.Sprintf("cod-out-%d", plantID)
	t29wwCreate(t, h.DB, &IotDevice{IotCode: t29wwcIotCode, PlantID: plantID, TargetType: "plant", TargetID: plantID, ProductKey: "wwtp_inout"})
	var t29wwcPropertyCount int64
	if err := h.DB.Model(&IotProperty{}).Where("product_key = ? AND code = ?", "wwtp_inout", "cod_out").Count(&t29wwcPropertyCount).Error; err != nil {
		t.Fatal(err)
	}
	if t29wwcPropertyCount == 0 {
		t29wwCreate(t, h.DB, &IotProperty{ProductKey: "wwtp_inout", Code: "cod_out", Unit: "mg/L", Kind: "analog", SampleSec: 3600})
	}
	point := model.MonitorPoint{PlantID: plantID, Code: t29wwcIotCode, Kind: "quality", Target: "plant", TargetID: plantID}
	t29wwCreate(t, h.DB, &point)
	t29wwCreate(t, h.DB, &IotBind{IotCode: t29wwcIotCode, ProductKey: "wwtp_inout", PropCode: "cod_out", Target: "monitor", TargetID: point.ID, TargetCode: point.Code})
	t29wwcValue := 10.0
	t29wwcRecv := time.Now().Add(-48 * time.Hour)
	t29wwcDevTS := t29wwcRecv
	t29wwCreate(t, h.DB, &t29i7IotPointLatest{PointID: point.ID, PlantID: plantID, PointCode: point.Code, IotCode: t29wwcIotCode, PropCode: "cod_out", Value: &t29wwcValue, Q: iotQOK, DevTS: &t29wwcDevTS, RecvTS: t29wwcRecv, Source: "mqtt", SampleSec: 3600})
	return t29wwBinding{PointID: point.ID, PointCode: point.Code, IotCode: t29wwcIotCode, PropCode: "cod_out", ProductKey: "wwtp_inout", TargetType: "plant", TargetID: plantID, SampleSec: 3600, Unit: "mg/L", Kind: "analog"}
}

func t29wwcInsertQuality(t *testing.T, h *H, b t29wwBinding, qualities ...int8) {
	t.Helper()
	first := time.Now().In(wwLoc()).Truncate(time.Hour).Add(-23 * time.Hour)
	for slot, q := range qualities {
		at := first.Add(time.Duration(slot) * time.Hour)
		t29wwExec(t, h.DB, "INSERT INTO monitor_readings(point_id,ts,value,q,source,recv_ts) VALUES(?,?,?,?,?,?)", b.PointID, at, 10, q, "mqtt", at)
	}
}

func TestT29WWCHJ356RateUses24HourExpectedSlots(t *testing.T) {
	t.Run("valid_bad_and_missing", func(t *testing.T) {
		h := t29wwTestDB(t)
		b := t29wwcQualityBinding(t, h, 1)
		t29wwcInsertQuality(t, h, b, iotQOK, iotQOK, iotQOK, iotQFault)
		otherPlant := t29wwcQualityBinding(t, h, 2)
		t29wwcInsertQuality(t, h, otherPlant, iotQOK, iotQOK, iotQOK, iotQOK)
		status, data := t29wwRequest(t, h, "/quality?plantId=1&days=1", []uint{1, 2})
		if status != 200 {
			t.Fatalf("status = %d", status)
		}
		summary := data["qSummary"].(map[string]any)
		for key, want := range map[string]float64{"totalPoints": 24, "receivedPoints": 4, "missingPoints": 20, "validPoints": 3, "validRate": 12.5} {
			if summary[key] != want {
				t.Fatalf("qSummary[%s] = %v, want %v", key, summary[key], want)
			}
		}
		if summary["source"] != "measured" {
			t.Fatalf("source = %v", summary["source"])
		}
	})
	t.Run("bad_quality_only", func(t *testing.T) {
		h := t29wwTestDB(t)
		b := t29wwcQualityBinding(t, h, 1)
		t29wwcInsertQuality(t, h, b, iotQFault)
		status, data := t29wwRequest(t, h, "/quality?plantId=1&days=1", []uint{1})
		if status != 200 {
			t.Fatalf("boundary status = %d", status)
		}
		summary := data["qSummary"].(map[string]any)
		if summary["totalPoints"] != float64(24) || summary["receivedPoints"] != float64(1) || summary["missingPoints"] != float64(23) || summary["validPoints"] != float64(0) || summary["validRate"] != float64(0) || summary["source"] != "missing" {
			t.Fatalf("quality-only boundary: %v", summary)
		}
	})
}

func t29wwcEnergyFixture(t *testing.T) (t29wwData, time.Time, time.Time) {
	t.Helper()
	h := t29wwTestDB(t)
	now := time.Now().In(wwLoc())
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	end := start.Add(24 * time.Hour)
	meters := []struct {
		prop  string
		value float64
	}{
		{prop: "power", value: 10},
		{prop: "power_blow", value: 1},
		{prop: "power_lift", value: 2},
		{prop: "power_dewater", value: 1},
		{prop: "power_dose", value: 1},
	}
	for _, meter := range meters {
		b := t29wwTestBinding(t, h, 1, 0, "wwtp_meter", meter.prop, "meter-"+meter.prop, "kWh", "accum", 3600, meter.value, iotQOK, "mqtt", time.Now().Add(-time.Minute))
		for slot := 0; slot < 24; slot++ {
			at := start.Add(time.Duration(slot) * time.Hour)
			t29wwExec(t, h.DB, "INSERT INTO monitor_readings(point_id,ts,value,q,source,recv_ts) VALUES(?,?,?,?,?,?)", b.PointID, at, meter.value, iotQOK, "mqtt", at)
		}
	}
	return t29wwLoad(h.DB, 1, start, end), start, end
}

func t29wwcSetTariff(t *testing.T, configured bool) {
	t.Helper()
	values := []string{"", "", ""}
	if configured {
		values = []string{"0.98", "0.65", "0.34"}
	}
	for i, key := range []string{"SW_WW_TARIFF_PEAK", "SW_WW_TARIFF_FLAT", "SW_WW_TARIFF_VALLEY"} {
		t.Setenv(key, values[i])
	}
}

func t29wwcAssertEnergyValues(t *testing.T, energy map[string]any) {
	t.Helper()
	if energy["source"] != "measured" {
		t.Fatalf("energy source = %v", energy["source"])
	}
	tou := energy["tou"].(gin.H)
	for key, want := range map[string]float64{"peakKwh": 80, "flatKwh": 80, "valleyKwh": 80} {
		if tou[key] != want {
			t.Fatalf("tou[%s] = %v, want %v", key, tou[key], want)
		}
	}
}

func TestT29WWCPeakFlatValleyEnergyAndTariffBoundary(t *testing.T) {
	data, start, end := t29wwcEnergyFixture(t)
	t29wwcSetTariff(t, true)
	energy := t29wwEnergy(data, 1, start, end, "hour")
	t29wwcAssertEnergyValues(t, energy)
	tou := energy["tou"].(gin.H)
	if math.Abs(tou["estCost"].(float64)-157.6) > 1e-6 || tou["source"] != "estimated" || tou["isDemo"] != false {
		t.Fatalf("configured tariff: %v", tou)
	}

	t29wwcSetTariff(t, false)
	energy = t29wwEnergy(data, 1, start, end, "hour")
	t29wwcAssertEnergyValues(t, energy)
	tou = energy["tou"].(gin.H)
	if tou["estCost"] != nil || tou["source"] != "seed" || tou["isDemo"] != true {
		t.Fatalf("unconfigured tariff should leave cost missing: %v", tou)
	}
}
