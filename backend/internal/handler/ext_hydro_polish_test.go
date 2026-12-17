package handler

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestPolishHydroDemoDataIsIdempotentAndScoped(t *testing.T) {
	db := t29hy1DB(t)
	stations := make([]HydStation, 39)
	for i := range stations {
		stations[i] = HydStation{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Code: string(rune('A' + i)), Name: "站点", Kind: "雨量站"}
	}
	if err := db.Create(&stations).Error; err != nil {
		t.Fatal(err)
	}
	reservoirs := make([]HydReservoir, 12)
	for i := range reservoirs {
		reservoirs[i] = HydReservoir{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Name: "水库", FloodLimit: 10}
	}
	if err := db.Create(&reservoirs).Error; err != nil {
		t.Fatal(err)
	}
	levees := []HydLevee{{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Name: "堤段", Warn: 3, Guard: 4}, {SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Name: "堤段", Warn: 3, Guard: 4}}
	if err := db.Create(&levees).Error; err != nil {
		t.Fatal(err)
	}
	gates := make([]HydGate, 16)
	for i := range gates {
		gates[i] = HydGate{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/"}, Name: "闸泵", Units: 1}
	}
	if err := db.Create(&gates).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishHydroDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishHydroDemoData(db); err != nil {
		t.Fatal(err)
	}
	var rainfall, forecast, heartbeat int64
	if err := db.Model(&HydDemoRainHourly{}).Count(&rainfall).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&HydDemoForecast24h{}).Count(&forecast).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&HydDemoHeartbeat{}).Where("kind = ? AND active = ?", "station", true).Count(&heartbeat).Error; err != nil {
		t.Fatal(err)
	}
	if rainfall != 37*24 || forecast != 37*24 || heartbeat != 37 {
		t.Fatalf("idempotent rows/rate mismatch: rain=%d forecast=%d arrived=%d", rainfall, forecast, heartbeat)
	}
	var readings []HydDemoAssetReading
	if err := db.Find(&readings).Error; err != nil {
		t.Fatal(err)
	}
	resOver, leveeOver, running, flow := 0, 0, 0, 0.0
	for _, row := range readings {
		switch row.Kind {
		case "reservoir":
			if row.Value > 10 {
				resOver++
			}
		case "levee":
			if row.Value > 3 {
				leveeOver++
			}
		case "gate":
			if row.Running {
				running++
			}
			flow += row.FlowM3s
		}
	}
	if resOver != 2 || leveeOver != 1 || running != 4 || flow != 18.5 {
		t.Fatalf("asset telemetry mismatch: reservoir=%d levee=%d gates=%d flow=%.1f", resOver, leveeOver, running, flow)
	}
	var total, max float64
	if err := db.Model(&HydDemoRainHourly{}).Where("station_id = ?", stations[0].ID).Select("sum(mm)").Scan(&total).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&HydDemoRainHourly{}).Where("station_id = ?", stations[0].ID).Select("max(mm)").Scan(&max).Error; err != nil {
		t.Fatal(err)
	}
	if total < 4.8 || total > 6.5 || max >= 25 {
		t.Fatalf("rainfall out of safe demo range: total %.2f max-hour %.2f", total, max)
	}
	stationRows := make([]gin.H, 0, len(stations))
	for _, station := range stations {
		stationRows = append(stationRows, gin.H{"id": station.ID, "name": station.Name, "unit": "甲区"})
	}
	out := gin.H{"stations": stationRows, "kpi": gin.H{}, "trend": []gin.H{}, "byUnit": []gin.H{{"name": "甲区"}}}
	if !hydDemoApplyRainOverview(db, stations, time.Now(), out) {
		t.Fatal("persisted scoped observations should enable demo overview")
	}
	kpi := out["kpi"].(gin.H)
	if kpi["avg24"].(float64) < 1.4 || kpi["avg24"].(float64) > 2.2 || kpi["avgF24"].(float64) < 3.5 || kpi["avgF24"].(float64) > 3.7 {
		t.Fatalf("unexpected demo averages: %+v", kpi)
	}
	missing := 0
	for _, row := range out["stations"].([]gin.H) {
		if row["h24"] == nil {
			missing++
		}
	}
	if missing != 2 {
		t.Fatalf("two maintenance stations should remain missing, got %d", missing)
	}
	var rows []HydDemoHeartbeat
	if err := db.Where("kind = ? AND active = ?", "station", true).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.LastSeen.IsZero() || time.Since(row.LastSeen) > 5*time.Minute {
			t.Fatalf("newly polished heartbeat is stale: %v", row.LastSeen)
		}
	}
}
