package handler

import (
	"time"

	"github.com/gin-gonic/gin"
)

const (
	hydSourceExtSeed   = "ext_seed"
	hydSourceSimulated = "simulated"
	hydSourceEstimated = "estimated"
	hydSourceMeasured  = "measured"

	hydQualityGood    = "good"
	hydQualityStale   = "stale"
	hydQualityMissing = "missing"
)

// hydQualityMeta keeps one provenance contract for live values and forecasts.
// collectedAt is nil when the source has no collection/generation timestamp.
func hydQualityMeta(source, quality string, collectedAt *time.Time) gin.H {
	var timestamp any
	if collectedAt != nil && !collectedAt.IsZero() {
		timestamp = collectedAt.UTC().Format(time.RFC3339Nano)
	}
	return gin.H{"source": source, "quality": quality, "collectedAt": timestamp}
}

func hydSetQuality(dst gin.H, source, quality string, collectedAt *time.Time) {
	for key, value := range hydQualityMeta(source, quality, collectedAt) {
		dst[key] = value
	}
}

func hydSetPointQuality(dst gin.H, fc bool, validAt, generatedAt time.Time) {
	source := hydSourceSimulated
	collectedAt := validAt
	if fc {
		source = hydSourceEstimated
		collectedAt = generatedAt
	}
	hydSetQuality(dst, source, hydQualityGood, &collectedAt)
}

const hydEmergencyBlockReason = "当前触发条件全部来自演示或推算数据，不能确认真实应急响应；请使用演练确认"

func hydEmergencyTriggerSources() []string {
	return []string{hydSourceSimulated, hydSourceEstimated, hydSourceExtSeed}
}

// The current rain/level chain only calls hydRainAt/hydResAt/hydLeveeAt.
// Replace this server-owned provenance only when qualified IoT inputs are wired;
// a request's source/quality/triggerSources fields are never trusted as evidence.
func hydEmergencyHasMeasuredTrigger() bool {
	for _, source := range hydEmergencyTriggerSources() {
		if source == hydSourceMeasured {
			return true
		}
	}
	return false
}

// Exercise confirmation is computed only; it must never reach the write path.
func hydEmergencyConfirmation(exercise bool, level int, orgName, reason string, now time.Time) (gin.H, string) {
	if exercise {
		out := gin.H{
			"code": "DRILL-" + now.Format("20060102150405"), "orgName": orgName,
			"level": level, "status": "exercise", "reason": reason, "exercise": true, "persisted": false,
		}
		hydSetQuality(out, hydSourceSimulated, hydQualityGood, &now)
		return out, ""
	}
	if !hydEmergencyHasMeasuredTrigger() {
		return nil, hydEmergencyBlockReason
	}
	return nil, ""
}

func hydArrivalQuality(last, now time.Time, limit time.Duration) gin.H {
	quality := hydQualityGood
	if last.IsZero() {
		return hydQualityMeta(hydSourceSimulated, hydQualityMissing, nil)
	}
	lag := now.Sub(last)
	if lag > limit*3 {
		quality = hydQualityMissing
	} else if lag > limit {
		quality = hydQualityStale
	}
	return hydQualityMeta(hydSourceSimulated, quality, &last)
}

func hydReportQuality(total, stale, missing int, last time.Time) gin.H {
	quality := hydQualityGood
	if total == 0 || missing > 0 {
		quality = hydQualityMissing
	} else if stale > 0 {
		quality = hydQualityStale
	}
	return hydQualityMeta(hydSourceSimulated, quality, &last)
}
