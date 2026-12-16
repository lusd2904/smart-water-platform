package handler

import (
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

func t29dr4bStation(id uint, kind, name string) model.PumpStation {
	return model.PumpStation{Base: model.Base{ID: id}, PlantID: 1, Kind: kind, Name: name, Status: "running"}
}

func t29dr4bEnergy(valid bool, source string, demo bool, value float64) gin.H {
	return gin.H{"valid": valid, "source": source, "isDemo": demo, "totalVolM3": value, "headUnitKwh": value, "unitKwhPerKm3": value}
}

func t29dr4bPoints(at time.Time, withEnergy, withVolume, withHead bool, volume float64) map[string]t29dr4Point {
	out := map[string]t29dr4Point{}
	if withEnergy {
		out["energy_total"] = t29dr4Point{At: at, Value: 100, MaxGap: 15 * time.Minute}
	}
	if withVolume {
		out["volume_total"] = t29dr4Point{At: at, Value: volume, MaxGap: 15 * time.Minute}
	}
	if withHead {
		out["head"] = t29dr4Point{At: at, Value: 4, MaxGap: 15 * time.Minute}
	}
	return out
}

func TestT29DR4BEnergyCoverageEligibleNotRankedAfterTwelve(t *testing.T) {
	stations := make([]model.PumpStation, 0, 13)
	energies := map[uint]gin.H{}
	points := t29dr4Points{}
	for i := uint(1); i <= 13; i++ {
		station := t29dr4bStation(i, "sewage", "泵站")
		stations = append(stations, station)
		energies[i] = t29dr4bEnergy(true, "measured", false, float64(i))
		points[t29dr4Target{1, "pump", i}] = t29dr4bPoints(time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), true, true, true, 100)
	}
	ranked := make([]gin.H, 0, 12)
	for i := uint(1); i <= 12; i++ {
		ranked = append(ranked, gin.H{"id": i})
	}
	coverage := t29dr4EnergyCoverage(stations, energies, points, ranked)
	if coverage["candidateCount"] != 13 || coverage["rankedCount"] != 12 || coverage["eligibleCount"] != 1 || coverage["invalidCount"] != 0 || coverage["missingCount"] != 0 {
		t.Fatalf("超过12个有效站的覆盖计数错误: %v", coverage)
	}
	items := coverage["items"].([]gin.H)
	if len(items) != 1 || items[0]["status"] != "eligible_not_ranked" || items[0]["reason"] != "有效计量区间未进入前 12 名" {
		t.Fatalf("第13个有效站应标记为未入榜: %v", items)
	}
}

func TestT29DR4BEnergyCoverageMissingAndInvalidReasons(t *testing.T) {
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	stations := []model.PumpStation{t29dr4bStation(1, "sewage", "无电表站"), t29dr4bStation(2, "rain", "零水量站"), t29dr4bStation(3, "integrated", "缺扬程站")}
	energies := map[uint]gin.H{1: t29dr4bEnergy(false, "missing", false, 0), 2: t29dr4bEnergy(false, "missing", false, 0), 3: t29dr4bEnergy(false, "missing", false, 0)}
	points := map[t29dr4Target]map[string]t29dr4Point{
		{1, "pump", 1}: {},
		{1, "pump", 2}: t29dr4bPoints(at, true, true, true, 0),
		{1, "pump", 3}: t29dr4bPoints(at, true, true, false, 100),
	}
	coverage := t29dr4EnergyCoverage(stations, energies, points, nil)
	if coverage["missingCount"] != 2 || coverage["invalidCount"] != 1 || coverage["eligibleCount"] != 0 {
		t.Fatalf("缺测/无效计数错误: %v", coverage)
	}
	byID := map[uint]gin.H{}
	for _, item := range coverage["items"].([]gin.H) {
		byID[item["id"].(uint)] = item
	}
	if byID[1]["status"] != "missing" || byID[1]["reason"] == "" || byID[2]["reason"] != "IntervalM3 为 0 或缺失" || byID[3]["reason"] != "MeanHead 缺失" {
		t.Fatalf("缺测与无效原因不具体: %v", byID)
	}
}

func TestT29DR4BEnergyCoverageDemoExcludedAndNoDataNull(t *testing.T) {
	station := t29dr4bStation(1, "sewage", "演示站")
	points := map[t29dr4Target]map[string]t29dr4Point{{1, "pump", 1}: t29dr4bPoints(time.Now(), true, true, true, 100)}
	coverage := t29dr4EnergyCoverage([]model.PumpStation{station}, map[uint]gin.H{1: t29dr4bEnergy(true, "seed", true, 1)}, points, nil)
	if coverage["rankedCount"] != 0 || coverage["missingCount"] != 1 {
		t.Fatalf("演示数据不得入榜: %v", coverage)
	}
	noData := t29dr4EnergyCoverage([]model.PumpStation{station}, map[uint]gin.H{1: t29dr4bEnergy(false, "missing", false, 0)}, map[t29dr4Target]map[string]t29dr4Point{}, nil)
	for _, key := range []string{"candidateCount", "rankedCount", "eligibleCount", "invalidCount", "missingCount"} {
		if noData[key] != nil {
			t.Fatalf("无可判定数据时 %s 应为 null: %v", key, noData)
		}
	}
}

func TestT29DR4BEnergyCoverageCountsBalance(t *testing.T) {
	stations := []model.PumpStation{t29dr4bStation(1, "sewage", "入榜站"), t29dr4bStation(2, "rain", "未入榜站"), t29dr4bStation(3, "integrated", "缺测站")}
	energies := map[uint]gin.H{1: t29dr4bEnergy(true, "measured", false, 1), 2: t29dr4bEnergy(true, "measured", false, 2), 3: t29dr4bEnergy(false, "missing", false, 0)}
	points := map[t29dr4Target]map[string]t29dr4Point{{1, "pump", 1}: t29dr4bPoints(time.Now(), true, true, true, 100), {1, "pump", 2}: t29dr4bPoints(time.Now(), true, true, true, 100), {1, "pump", 3}: {}}
	coverage := t29dr4EnergyCoverage(stations, energies, points, []gin.H{{"id": uint(1)}})
	if coverage["candidateCount"].(int) != coverage["rankedCount"].(int)+coverage["eligibleCount"].(int)+coverage["invalidCount"].(int)+coverage["missingCount"].(int) {
		t.Fatalf("覆盖计数之和不等于候选数: %v", coverage)
	}
}
