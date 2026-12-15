package handler

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRuralT26Percentiles(t *testing.T) {
	values := []float64{24, 4, 12, 8}
	if got := ruralDurationPercentile(values, 0.5); got != float64(10) {
		t.Fatalf("P50 = %v, want 10", got)
	}
	if got := ruralDurationPercentile(values, 0.9); got != 20.4 {
		t.Fatalf("P90 = %v, want 20.4", got)
	}
	if values[0] != 24 || ruralDurationPercentile(nil, 0.9) != nil || ruralDurationMean(nil) != nil {
		t.Fatal("percentile reordered input or fabricated a missing duration")
	}
}

func TestRuralT26OpenFaultExcluded(t *testing.T) {
	reported := time.Now().Add(-48 * time.Hour)
	fixed := reported.Add(8 * time.Hour)
	month := reported.Format("2006-01")
	a := &ruralSLAAggregate{Trend: map[string]*ruralSLAPeriod{}}
	a.add(month, reported, nil)
	a.add(month, reported, &fixed)
	rows := ruralSLAGroupRows(map[string]*ruralSLAAggregate{"风机故障": a}, "kind")
	if rows[0]["completed"] != 1 || rows[0]["openExcluded"] != 1 || rows[0]["medianFixH"] != float64(8) {
		t.Fatalf("open fault entered completed duration statistics: %#v", rows[0])
	}
	trend := rows[0]["trend"].([]gin.H)
	if len(trend) != 1 || trend[0]["openExcluded"] != 1 || trend[0]["p90FixH"] != float64(8) {
		t.Fatal("monthly cohort differs from group")
	}
	row := ruralSLATrendRow(month, &ruralSLAPeriod{Total: 1, Open: 1, Latest: reported})
	if row["medianFixH"] != nil || row["p90FixH"] != nil || row["fixMeta"].(gin.H)["quality"] != "missing" {
		t.Fatal("open-only cohort fabricated a repair duration")
	}
}

func TestRuralT26MissingAndStale(t *testing.T) {
	missing := ruralDataMeta("ext_seed", time.Time{}, time.Hour)
	stale := ruralDataMeta("ext_seed", time.Now().Add(-2*time.Hour), time.Hour)
	if missing["quality"] != "missing" || missing["timestamp"] != nil || stale["quality"] != "stale" || stale["timestamp"] == nil {
		t.Fatal("missing and stale samples must keep distinct quality and timestamps")
	}
	_, metrics := ruralStatisticMeta(gin.H{"count": 0, "rate": nil}, "推算", time.Now(), true)
	if metrics["count"].(gin.H)["quality"] != "good" || metrics["rate"].(gin.H)["quality"] != "missing" {
		t.Fatal("a valid zero must differ from a missing metric")
	}
}
