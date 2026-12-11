package handler

// 一次性补齐易涝点河道在堤防名单里没有的外江测站。
// 迁移键 t25_levee_station_fill，由 ext_hydro_fix.go 在堤防表就绪后用 migrateOnce 注册。
// 每条河固定 1 座水文站 + 1 段堤防（共 14 行）。水位、坐标是常量；归属厂站取该河易涝点最多的厂，
// 没有易涝点时取离备用坐标最近、且带组织路径的厂，保证 plant_id / org_path 能通过 PlantIDs 过滤。

import (
	"fmt"
	"log"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

const drJointFillMigKey = "t25_levee_station_fill"

// drJointFillSpec 一条待补河道。Level 是常水位，Rise 固定为 0，读时水位落在该常量附近。
type drJointFillSpec struct {
	River    string
	Code     string
	Level    float64
	Warn     float64
	Guard    float64
	Crest    float64
	Lng      float64
	Lat      float64
	LengthKm float64
	Grade    int
}

var drJointFillSpecs = []drJointFillSpec{
	{River: "外城河", Code: "WCH", Level: 3.20, Warn: 3.60, Guard: 4.10, Crest: 5.20, Lng: 120.79607, Lat: 31.32183, LengthKm: 3.2, Grade: 3},
	{River: "斜塘河", Code: "XTH", Level: 3.05, Warn: 3.50, Guard: 4.00, Crest: 5.10, Lng: 120.81000, Lat: 31.29000, LengthKm: 4.6, Grade: 3},
	{River: "苏申外港", Code: "SSWG", Level: 2.85, Warn: 3.40, Guard: 3.90, Crest: 5.00, Lng: 120.66311, Lat: 31.30417, LengthKm: 5.4, Grade: 2},
	{River: "太湖", Code: "THU", Level: 3.35, Warn: 3.80, Guard: 4.65, Crest: 5.80, Lng: 120.66855, Lat: 31.31144, LengthKm: 8.0, Grade: 2},
	{River: "大龙港", Code: "DLG", Level: 2.70, Warn: 3.20, Guard: 3.70, Crest: 4.80, Lng: 120.62346, Lat: 31.36543, LengthKm: 3.8, Grade: 3},
	{River: "阳澄湖", Code: "YCH", Level: 3.10, Warn: 3.60, Guard: 4.20, Crest: 5.30, Lng: 120.63718, Lat: 31.40356, LengthKm: 6.2, Grade: 2},
	{River: "顿塘河", Code: "DTH", Level: 2.95, Warn: 3.45, Guard: 3.95, Crest: 5.05, Lng: 120.53835, Lat: 31.32883, LengthKm: 4.1, Grade: 3},
}

func drJointOrgPath(tx *gorm.DB, plantID uint) (string, bool) {
	if plantID == 0 {
		return "", false
	}
	var p model.Plant
	if err := tx.Select("id, org_id").First(&p, plantID).Error; err != nil || p.ID == 0 || p.OrgID == 0 {
		return "", false
	}
	var o model.Org
	if err := tx.Select("id, path").First(&o, p.OrgID).Error; err != nil || o.Path == "" {
		return "", false
	}
	return o.Path, true
}

type drJointFillHit struct {
	PlantID uint
	N       int
	Lng     float64
	Lat     float64
	Coords  int
}

func drJointFillHits(tx *gorm.DB, river string) map[uint]*drJointFillHit {
	out := map[uint]*drJointFillHit{}
	if !tx.Migrator().HasTable(&DrWaterlogExt{}) {
		return out
	}
	var exts []DrWaterlogExt
	if err := tx.Select("plant_id, point_id, river").Find(&exts).Error; err != nil {
		return out
	}
	ids := make([]uint, 0)
	ownerOf := map[uint]uint{}
	for _, e := range exts {
		if e.PlantID == 0 || !drJointRiverMatch(e.River, river) {
			continue
		}
		h := out[e.PlantID]
		if h == nil {
			h = &drJointFillHit{PlantID: e.PlantID}
			out[e.PlantID] = h
		}
		h.N++
		if e.PointID > 0 {
			ids = append(ids, e.PointID)
			ownerOf[e.PointID] = e.PlantID
		}
	}
	if len(ids) == 0 || !tx.Migrator().HasTable(&DrWaterlogPoint{}) {
		return out
	}
	var pts []DrWaterlogPoint
	tx.Select("id, lng, lat").Where("id IN ?", ids).Find(&pts)
	for _, p := range pts {
		h := out[ownerOf[p.ID]]
		if h == nil || (p.Lng == 0 && p.Lat == 0) {
			continue
		}
		h.Lng += p.Lng
		h.Lat += p.Lat
		h.Coords++
	}
	return out
}

func drJointFillOwner(tx *gorm.DB, river string, lng, lat float64) (uint, string, bool) {
	hits := drJointFillHits(tx, river)
	bestID := uint(0)
	bestN := 0
	for pid, h := range hits {
		if bestID == 0 || h.N > bestN || (h.N == bestN && pid < bestID) {
			path, ok := drJointOrgPath(tx, pid)
			if !ok {
				continue
			}
			_ = path
			bestID = pid
			bestN = h.N
		}
	}
	if bestID == 0 {
		bestID = drJointNearestPlant(tx, lng, lat)
	}
	if bestID == 0 {
		return 0, "", false
	}
	path, ok := drJointOrgPath(tx, bestID)
	return bestID, path, ok
}

func drJointNearestPlant(tx *gorm.DB, lng, lat float64) uint {
	var plants []model.Plant
	if err := tx.Order("id").Find(&plants).Error; err != nil || len(plants) == 0 {
		return 0
	}
	type acc struct {
		n        int
		lng, lat float64
	}
	by := map[uint]*acc{}
	if tx.Migrator().HasTable(&HydStation{}) {
		var sts []HydStation
		tx.Select("plant_id, lng, lat").Find(&sts)
		for _, s := range sts {
			if s.PlantID == 0 || (s.Lng == 0 && s.Lat == 0) {
				continue
			}
			a := by[s.PlantID]
			if a == nil {
				a = &acc{}
				by[s.PlantID] = a
			}
			a.n++
			a.lng += s.Lng
			a.lat += s.Lat
		}
	}
	bestID := uint(0)
	bestD := 0.0
	for _, p := range plants {
		if _, ok := drJointOrgPath(tx, p.ID); !ok {
			continue
		}
		d := 1e18
		if a := by[p.ID]; a != nil && a.n > 0 {
			d = drHaversineM(lng, lat, a.lng/float64(a.n), a.lat/float64(a.n))
		}
		if bestID == 0 || d < bestD || (d == bestD && p.ID < bestID) {
			bestID = p.ID
			bestD = d
		}
	}
	return bestID
}

func drJointFillCoord(hits map[uint]*drJointFillHit, fallbackLng, fallbackLat float64) (float64, float64) {
	sumLng, sumLat := 0.0, 0.0
	n := 0
	for _, h := range hits {
		if h.Coords == 0 {
			continue
		}
		sumLng += h.Lng
		sumLat += h.Lat
		n += h.Coords
	}
	if n == 0 {
		return fallbackLng, fallbackLat
	}
	return sumLng / float64(n), sumLat / float64(n)
}

func drJointFillLeveeStations(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&HydLevee{}) || !tx.Migrator().HasTable(&HydStation{}) {
		return fmt.Errorf("t25 levee fill: hyd tables missing")
	}
	var lvs []HydLevee
	if err := tx.Select("id, code, river").Find(&lvs).Error; err != nil {
		return err
	}
	haveRiver := map[string]bool{}
	haveCode := map[string]bool{}
	for _, l := range lvs {
		if k := drJointRiverKey(l.River); k != "" {
			haveRiver[k] = true
		}
		if l.Code != "" {
			haveCode[l.Code] = true
		}
	}
	var sts []HydStation
	if err := tx.Select("id, code").Find(&sts).Error; err != nil {
		return err
	}
	for _, s := range sts {
		if s.Code != "" {
			haveCode[s.Code] = true
		}
	}
	inserted := 0
	for _, spec := range drJointFillSpecs {
		key := drJointRiverKey(spec.River)
		stCode := "T25-ST-" + spec.Code
		lvCode := "T25-DF-" + spec.Code
		if key == "" || haveRiver[key] || haveCode[stCode] || haveCode[lvCode] {
			continue
		}
		hits := drJointFillHits(tx, spec.River)
		plantID, path, ok := drJointFillOwner(tx, spec.River, spec.Lng, spec.Lat)
		if !ok || plantID == 0 || path == "" {
			return fmt.Errorf("t25 levee fill: no plant for %s", spec.River)
		}
		lng, lat := drJointFillCoord(hits, spec.Lng, spec.Lat)
		ref := SupOrgRef{PlantID: plantID, OrgPath: path}
		st := HydStation{
			SupOrgRef: ref, Code: stCode, Name: spec.River + "外江水文站", Kind: "水文站", Factor: 1,
			Lng: lng, Lat: lat,
		}
		if err := tx.Create(&st).Error; err != nil {
			return err
		}
		lv := HydLevee{
			SupOrgRef: ref, Code: lvCode, Name: spec.River + "堤段", River: spec.River, Grade: spec.Grade,
			LengthKm: spec.LengthKm, StationID: st.ID, BaseLv: spec.Level, Warn: spec.Warn, Guard: spec.Guard, Crest: spec.Crest,
			Rise: 0, RiskPoints: 0, LastPatrol: "2026-12-01",
			Lng: lng, Lat: lat, Lng2: supR(lng+0.012, 5), Lat2: supR(lat+0.006, 5),
		}
		if err := tx.Create(&lv).Error; err != nil {
			return err
		}
		haveRiver[key] = true
		haveCode[stCode] = true
		haveCode[lvCode] = true
		inserted += 2
	}
	log.Printf("[joint] t25 levee stations inserted=%d", inserted)
	return nil
}
