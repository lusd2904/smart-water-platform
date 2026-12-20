package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func TestEquipmentW08ProfilesAndPlantScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _, _, _ := ckTestEnv(t)
	devices := []model.Device{
		{PlantID: 1, Category: "水泵", Name: "中型水泵", PowerKW: 90},
		{PlantID: 1, Category: "鼓风机", Name: "大型鼓风机", PowerKW: 500},
		{PlantID: 1, Category: "搅拌器", Name: "搅拌器", PowerKW: 15},
		{PlantID: 2, Category: "水泵", Name: "其他厂水泵", PowerKW: 55},
	}
	if err := h.DB.Create(&devices).Error; err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Group 2", "Group 1", "Group 2"} {
		p := deviceVibrationProfile(&devices[i])
		if !containsString(p.machineGroup, want) || p.standardCode == "" || p.tripThreshold <= 0 {
			t.Fatalf("device profile %d incomplete: %+v", i, p)
		}
		for _, key := range []string{"aMax", "bMax", "cMax"} {
			if _, ok := p.zoneThresholds[key]; !ok {
				t.Fatalf("profile missing %s threshold: %+v", key, p.zoneThresholds)
			}
		}
	}
	r := gin.New()
	r.GET("/profiles", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); h.deviceVibrationProfiles(c) })
	url := fmt.Sprintf("/profiles?ids=%s,%s,%s,%s", strconv.Itoa(int(devices[0].ID)), strconv.Itoa(int(devices[1].ID)), strconv.Itoa(int(devices[2].ID)), strconv.Itoa(int(devices[3].ID)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("profile endpoint status %d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	data := body["data"].(map[string]any)
	rows := data["list"].([]any)
	if len(rows) != 3 {
		t.Fatalf("PlantIDs filter leaked or lost rows: %d", len(rows))
	}
	for _, item := range rows {
		profile := item.(map[string]any)
		if profile["standardCode"] == nil || profile["machineGroup"] == nil || profile["zoneThresholds"] == nil || profile["thresholdSource"] != "standard_profile" || profile["isDemo"] != false {
			t.Fatalf("profile metadata incomplete: %v", profile)
		}
	}
}

func TestWwtpT25W11SeparatesMeasuredAndEstimated(t *testing.T) {
	h, _, _, plantTok := ckTestEnv(t)
	if err := h.DB.AutoMigrate(&WwUnitSensor{}, &WwQualityFlag{}); err != nil {
		t.Fatal(err)
	}
	var plant model.Plant
	if err := h.DB.First(&plant).Error; err != nil {
		t.Fatal(err)
	}
	r := wwMount(h)
	code, body := ckDoJSON(t, r, http.MethodGet, "/api/wwtp/production/"+strconv.Itoa(int(plant.ID))+"/detail", plantTok)
	if code != http.StatusOK {
		t.Fatalf("W11 detail request status %d: %v", code, body)
	}
	energy := body["data"].(map[string]any)["energySplit"].(map[string]any)
	for _, key := range []string{"quality", "measured", "estimated"} {
		if energy[key] == nil {
			t.Fatalf("W11 missing %s separation fields: %v", key, energy)
		}
	}
	measured := energy["measured"].(map[string]any)
	estimated := energy["estimated"].(map[string]any)
	if measured["items"] == nil || measured["tou"] == nil || estimated["items"] == nil || estimated["tou"] == nil {
		t.Fatalf("W11 measured/estimated shape incomplete: %v", energy)
	}
	quality := energy["quality"].(map[string]any)
	if quality["measuredCoveragePct"] == nil {
		t.Fatalf("W11 measured coverage absent: %v", quality)
	}
}

func containsString(value, part string) bool { return strings.Contains(value, part) }
