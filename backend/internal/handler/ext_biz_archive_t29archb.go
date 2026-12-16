package handler

import (
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

const t29archbHouseholdSelect = "id, plant_id, zone_id, manhole_id, code, name, industry, level, permit, permit_to, daily_flow, lng, lat, risk"

// t29archbHousehold is the archive serialization projection. The legacy model
// keeps float64 fields for compatibility, while this projection preserves NULL
// from the archive tables as JSON null.
type t29archbHousehold struct {
	ID        uint       `gorm:"column:id"`
	PlantID   uint       `gorm:"column:plant_id"`
	ZoneID    uint       `gorm:"column:zone_id"`
	ManholeID uint       `gorm:"column:manhole_id"`
	Code      string     `gorm:"column:code"`
	Name      string     `gorm:"column:name"`
	Industry  string     `gorm:"column:industry"`
	Level     string     `gorm:"column:level"`
	Permit    string     `gorm:"column:permit"`
	PermitTo  *time.Time `gorm:"column:permit_to"`
	DailyFlow *float64   `gorm:"column:daily_flow"`
	Lng       *float64   `gorm:"column:lng"`
	Lat       *float64   `gorm:"column:lat"`
	Risk      string     `gorm:"column:risk"`
}

type t29archbPretreatment struct {
	Facility       string     `json:"facility"`
	CleanCycleDays *int       `json:"cleanCycleDays"`
	LastClean      *time.Time `json:"lastClean"`
}

type t29archbPoint struct {
	ID        uint       `json:"id"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	PlantID   uint       `json:"plantId"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Kind      string     `json:"kind"`
	Target    string     `json:"target"`
	TargetID  uint       `json:"targetId"`
	Unit      string     `json:"unit"`
	Limit     *float64   `json:"limit"`
	Lng       *float64   `json:"lng"`
	Lat       *float64   `json:"lat"`
	Online    bool       `json:"online"`
	Last      *float64   `json:"last"`
	Source    string     `json:"source"`
	IsDemo    bool       `json:"isDemo"`
	AsOf      *time.Time `json:"asOf"`
}

const t29archbPointSelect = "id, created_at, updated_at, plant_id, code, name, kind, target, target_id, unit, `limit`, lng, lat, online, last"

func (h *H) t29archbHouseholdsByIDs(plantIDs, householdIDs []uint) []t29archbHousehold {
	if h == nil || h.DB == nil || len(plantIDs) == 0 || len(householdIDs) == 0 {
		return []t29archbHousehold{}
	}
	var rows []t29archbHousehold
	h.DB.Model(&model.Household{}).
		Select(t29archbHouseholdSelect).
		Where("plant_id IN ? AND id IN ?", plantIDs, householdIDs).
		Order("id").Scan(&rows)
	return rows
}

func (h *H) t29archbPointsForHousehold(plantIDs []uint, householdID uint) []t29archbPoint {
	if h == nil || h.DB == nil || len(plantIDs) == 0 || householdID == 0 {
		return []t29archbPoint{}
	}
	var rows []t29archbPoint
	h.DB.Model(&model.MonitorPoint{}).
		Select(t29archbPointSelect).
		Where("plant_id IN ? AND target = ? AND target_id = ?", plantIDs, "household", householdID).
		Order("id").Scan(&rows)
	return t29archbEnrichPoints(h.DB, plantIDs, rows)
}

func t29archbEnrichPoints(db *gorm.DB, plantIDs []uint, points []t29archbPoint) []t29archbPoint {
	if db == nil || len(plantIDs) == 0 || len(points) == 0 {
		return points
	}
	pointIDs := make([]uint, 0, len(points))
	for _, point := range points {
		pointIDs = append(pointIDs, point.ID)
	}
	latest, _ := IotLatestByPointIDs(db, plantIDs, pointIDs)
	byID := make(map[uint]t29i7IotPointLatest, len(latest))
	for _, row := range latest {
		byID[row.PointID] = row
	}
	for i := range points {
		points[i].Source = "missing"
		points[i].IsDemo = false
		points[i].AsOf = nil
		row, hasLatest := byID[points[i].ID]
		if hasLatest {
			switch {
			case row.Source == "mqtt" && row.Q == 0 && row.Fresh && row.Value != nil:
				points[i].Last = row.Value
				points[i].Source = "measured"
				points[i].AsOf = row.AsOf
			case row.Source == "seed" && row.Value != nil:
				points[i].Last = row.Value
				points[i].Source = "seed"
				points[i].IsDemo = true
				points[i].AsOf = row.AsOf
			case (row.Source == "simulated" || row.Source == "demo_feed") && row.Value != nil:
				points[i].Last = row.Value
				points[i].Source = "estimated"
				points[i].IsDemo = true
				points[i].AsOf = row.AsOf
			default:
				points[i].Last = nil
			}
			if points[i].Source == "missing" {
				points[i].AsOf = nil
			}
			continue
		}
		points[i].Last = nil
	}
	return points
}

func (h *H) t29archbHouseholdProvenance(plantIDs []uint, householdID uint) (string, bool, *time.Time) {
	points := h.t29archbPointsForHousehold(plantIDs, householdID)
	var fallback *t29archbPoint
	for i := range points {
		if points[i].Source == "measured" {
			return points[i].Source, points[i].IsDemo, points[i].AsOf
		}
		if fallback == nil && (points[i].Source == "estimated" || points[i].Source == "seed") {
			fallback = &points[i]
		}
	}
	if fallback != nil {
		return fallback.Source, fallback.IsDemo, fallback.AsOf
	}
	return "missing", false, nil
}
