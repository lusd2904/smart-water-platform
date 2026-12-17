package handler

import (
	"strings"
	"testing"
	"time"

	"swplatform/internal/model"
)

func TestT36ProcessBlowerRatioBenchmarks(t *testing.T) {
	for _, tc := range []struct {
		process string
		want    float64
	}{{"AAO_DEEP", .46}, {"MBR", .52}, {"MBBR_IFAS", .44}, {"AGS", .40}} {
		got, _ := w2ProcessBlowerRatio(tc.process)
		if got != tc.want {
			t.Fatalf("%s ratio = %.2f, want %.2f", tc.process, got, tc.want)
		}
	}
}

func TestT36SpecialInspectionAndHealthBands(t *testing.T) {
	for _, tc := range []struct {
		device model.Device
		want   string
	}{
		{model.Device{Category: "格栅机"}, "电流/扭矩与温升"},
		{model.Device{Category: "仪表", Name: "液位计"}, "零点/量程"},
		{model.Device{Category: "阀门"}, "动作响应"},
	} {
		if got := deviceInspectionStandard(&tc.device); !strings.Contains(got, tc.want) {
			t.Fatalf("inspection standard %q missing %q", got, tc.want)
		}
	}
	for _, d := range []model.Device{
		{Base: model.Base{ID: 1}, Status: "fault", Health: 65},
		{Base: model.Base{ID: 2}, Status: "maintain", Health: 65},
		{Base: model.Base{ID: 3}, Status: "running", Health: 65},
		{Base: model.Base{ID: 4}, Status: "running", Health: 97.5},
	} {
		score := deviceHealthGradient(&d)
		switch d.Status {
		case "fault":
			if score < 58 || score > 68 {
				t.Fatalf("fault score %.1f", score)
			}
		case "maintain":
			if score < 72 || score > 84 {
				t.Fatalf("maintain score %.1f", score)
			}
		default:
			if d.Health == 65 && (score < 72 || score > 84) {
				t.Fatalf("subhealthy score %.1f", score)
			}
			if d.Health != 65 && (score < 88 || score > 98.1) {
				t.Fatalf("healthy score %.1f", score)
			}
		}
	}
}

func TestT36VisionSeedCoversFourWaterScenarios(t *testing.T) {
	want := map[string]bool{"river_four": false, "flood_level": false, "helmet": false, "meter_ocr": false}
	for _, algo := range aiVisionSeed {
		if _, ok := want[algo.Code]; ok && algo.Accuracy > 0 && algo.Scene != "" {
			want[algo.Code] = true
		}
	}
	for code, found := range want {
		if !found {
			t.Errorf("missing professional vision scene %s", code)
		}
	}
}

func TestT36VisionEventsCoverAllProfessionalScenes(t *testing.T) {
	h, _, _, _ := ckTestEnv(t)
	h.aiSeedStatic()
	h.aiEnsureCameras()
	aiVisionMu.Lock()
	aiVisionLast = time.Time{}
	aiVisionMu.Unlock()
	h.aiEnsureVisionEvents()
	counts := map[string]int{}
	var rows []struct {
		Algo  string
		Count int
	}
	if err := h.DB.Model(&AIVisionEvent{}).Select("algo, count(*) AS count").Group("algo").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		counts[row.Algo] = row.Count
	}
	for _, code := range []string{"river_four", "flood_level", "helmet", "intrusion", "meter_ocr"} {
		if counts[code] == 0 {
			t.Errorf("no reviewable event generated for %s", code)
		}
	}
}
