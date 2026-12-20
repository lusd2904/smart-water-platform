package handler

// T25 截图复核的一次性数据修正。
// t25_levee_station_fill、t25_hydro_dupname_fix、t25_hydro_dupname_sync_v2 都在本文件 init 里用 migrateOnce 注册
// （ext_hydro_fix.go 排在 ext_hydro.go / ext_hydro_f1.go / ext_hydro_f2.go 之后，回调时堤防、水库、闸站、评价与安全测点表已经建好）。
// 不改 handler.go。

import (
	"fmt"
	"log"
	"strings"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	hydDupNameMigKey   = "t25_hydro_dupname_fix"
	hydDupSyncV2MigKey = "t25_hydro_dupname_sync_v2"
)

func init() {
	AddRoutes(func(h *H, _ *gin.RouterGroup) {
		hydT25FixMigrate(h)
	})
}

func hydT25FixMigrate(h *H) {
	if h == nil || h.DB == nil {
		return
	}
	if err := h.DB.AutoMigrate(&SwMigration{}); err != nil {
		log.Printf("[hydro-fix] migration table: %v", err)
		return
	}
	// 关闭演示数据开关时跳过演示校准迁移，且不写入 sw_migrations 键。
	if !h.DemoSeedEnabled() {
		return
	}
	if h.DB.Migrator().HasTable(&HydLevee{}) && h.DB.Migrator().HasTable(&HydStation{}) && h.DB.Migrator().HasTable(&model.Plant{}) {
		if _, err := h.migrateOnce(drJointFillMigKey, drJointFillLeveeStations); err != nil {
			log.Printf("[hydro-fix] levee stations: %v", err)
		}
	}
	if !h.DB.Migrator().HasTable(&HydReservoir{}) {
		return
	}
	var n int64
	if err := h.DB.Model(&HydReservoir{}).Count(&n).Error; err != nil {
		log.Printf("[hydro-fix] reservoirs: %v", err)
		return
	}
	if n == 0 {
		return
	}
	if _, err := h.migrateOnce(hydDupNameMigKey, hydFixDupReservoirNames); err != nil {
		log.Printf("[hydro-fix] dup names: %v", err)
	}
	if _, err := h.migrateOnce(hydDupSyncV2MigKey, hydFixDupSyncV2); err != nil {
		log.Printf("[hydro-fix] dup sync v2: %v", err)
	}
}

func hydFixParentPath(p string) string {
	trimmed := strings.Trim(strings.TrimSpace(p), "/")
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 {
		return ""
	}
	return "/" + strings.Join(parts[:len(parts)-1], "/") + "/"
}

func hydFixPlantTag(tx *gorm.DB, id uint) string {
	var p model.Plant
	tx.Select("id, short_name, district").First(&p, id)
	if s := strings.TrimSpace(p.ShortName); s != "" {
		return s
	}
	if s := strings.TrimSpace(p.District); s != "" {
		return s
	}
	return fmt.Sprintf("厂%d", id)
}

func hydFixRegionLabel(tx *gorm.DB, path string, plantID uint) string {
	parent := hydFixParentPath(path)
	if parent != "" {
		var o model.Org
		tx.Select("id, name").Where("path = ?", parent).Limit(1).Find(&o)
		if s := strings.TrimSpace(o.Name); s != "" {
			return s
		}
	}
	return hydFixPlantTag(tx, plantID)
}

func hydFixRegionShort(tx *gorm.DB, path string, plantID uint) string {
	lbl := hydFixRegionLabel(tx, path, plantID)
	short := strings.TrimSuffix(lbl, "区域")
	if strings.TrimSpace(short) == "" {
		return lbl
	}
	return short
}

func hydFixClip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// hydFixDupReservoirNames 只改「上山水库」「横山水库」这两组重名，按所属区域加后缀。
func hydFixDupReservoirNames(tx *gorm.DB) error {
	var n int64
	if err := tx.Model(&HydReservoir{}).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("hyd reservoirs empty")
	}
	renamed := 0
	for _, base := range []string{"上山水库", "横山水库"} {
		var rows []HydReservoir
		if err := tx.Where("name = ?", base).Order("id").Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) < 2 {
			continue
		}
		used := map[string]bool{}
		for _, r := range rows {
			label := hydFixRegionLabel(tx, r.OrgPath, r.PlantID)
			name := base + "（" + label + "）"
			if used[name] {
				name = base + "（" + label + "·" + hydFixPlantTag(tx, r.PlantID) + "）"
			}
			if used[name] {
				name = fmt.Sprintf("%s（%s·%d）", base, label, r.ID)
			}
			used[name] = true
			name = hydFixClip(name, 64)
			if err := tx.Model(&HydReservoir{}).Where("id = ?", r.ID).Update("name", name).Error; err != nil {
				return err
			}
			renamed++
		}
	}
	log.Printf("[hydro-fix] reservoir renamed %d", renamed)
	return nil
}

type hydDedupItem struct {
	ID      uint
	Name    string
	Kind    string
	OrgPath string
	PlantID uint
}

// hydFixDedupTable 为存在重名的记录按所属区域追加后缀，避免列表和下拉混淆。
func hydFixDedupTable(tx *gorm.DB, modelPtr any, hasKind bool, labelFn func(hydDedupItem) string) (int, error) {
	if !tx.Migrator().HasTable(modelPtr) {
		return 0, nil
	}
	cols := "id, name, org_path, plant_id"
	if hasKind {
		cols = "id, name, kind, org_path, plant_id"
	}
	var rows []hydDedupItem
	if err := tx.Model(modelPtr).Select(cols).Order("id").Find(&rows).Error; err != nil {
		return 0, err
	}
	groupKey := func(kind, name string) string {
		if hasKind {
			return kind + "\x00" + name
		}
		return name
	}
	counts := make(map[string]int, len(rows))
	used := make(map[string]bool, len(rows))
	for _, r := range rows {
		k := groupKey(r.Kind, r.Name)
		counts[k]++
		used[k] = true
	}
	renamed := 0
	for _, r := range rows {
		if counts[groupKey(r.Kind, r.Name)] < 2 {
			continue
		}
		label := labelFn(r)
		cands := []string{
			hydFixClip(r.Name+"（"+label+"）", 64),
			hydFixClip(r.Name+"（"+label+"·"+hydFixPlantTag(tx, r.PlantID)+"）", 64),
			hydFixClip(fmt.Sprintf("%s（%s·%d）", r.Name, label, r.ID), 64),
			hydFixClip(fmt.Sprintf("%s（%d）", r.Name, r.ID), 64),
		}
		var chosen string
		for _, c := range cands {
			if !used[groupKey(r.Kind, c)] {
				chosen = c
				break
			}
		}
		if chosen == "" || chosen == r.Name {
			continue
		}
		used[groupKey(r.Kind, chosen)] = true
		if err := tx.Model(modelPtr).Where("id = ?", r.ID).Update("name", chosen).Error; err != nil {
			return renamed, err
		}
		renamed++
	}
	return renamed, nil
}

func hydFixLoadNames[T any](tx *gorm.DB, modelPtr any, extract func(T) (uint, string)) (map[uint]string, error) {
	out := map[uint]string{}
	if !tx.Migrator().HasTable(modelPtr) {
		return out, nil
	}
	var rows []T
	if err := tx.Select("id, name").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		id, name := extract(r)
		out[id] = name
	}
	return out, nil
}

// hydFixDupSyncV2 消歧全部重名水库、闸站、测站、工程，并同步大坝鉴定与安全测点的冗余名称。
func hydFixDupSyncV2(tx *gorm.DB) error {
	fullRegion := func(r hydDedupItem) string { return hydFixRegionLabel(tx, r.OrgPath, r.PlantID) }
	shortRegion := func(r hydDedupItem) string { return hydFixRegionShort(tx, r.OrgPath, r.PlantID) }
	projectLabel := func(r hydDedupItem) string {
		if r.Kind == "水库" {
			return fullRegion(r)
		}
		return shortRegion(r)
	}

	resN, err := hydFixDedupTable(tx, &HydReservoir{}, false, fullRegion)
	if err != nil {
		return err
	}
	gateN, err := hydFixDedupTable(tx, &HydGate{}, false, shortRegion)
	if err != nil {
		return err
	}
	staN, err := hydFixDedupTable(tx, &HydStation{}, false, shortRegion)
	if err != nil {
		return err
	}
	prjN, err := hydFixDedupTable(tx, &HydProject{}, true, projectLabel)
	if err != nil {
		return err
	}

	resNames, err := hydFixLoadNames(tx, &HydReservoir{}, func(r HydReservoir) (uint, string) { return r.ID, r.Name })
	if err != nil {
		return err
	}
	gateNames, err := hydFixLoadNames(tx, &HydGate{}, func(g HydGate) (uint, string) { return g.ID, g.Name })
	if err != nil {
		return err
	}

	apSync := 0
	if tx.Migrator().HasTable(&HydAppraisal{}) && len(resNames) > 0 {
		var aps []HydAppraisal
		if err := tx.Select("id, reservoir_id, name").Order("id").Find(&aps).Error; err != nil {
			return err
		}
		for _, a := range aps {
			target := hydFixClip(resNames[a.ReservoirID], 64)
			if target == "" || a.Name == target {
				continue
			}
			if err := tx.Model(&HydAppraisal{}).Where("id = ?", a.ID).Update("name", target).Error; err != nil {
				return err
			}
			apSync++
		}
	}

	spSync := 0
	if tx.Migrator().HasTable(&HydSafetyPoint{}) {
		var pts []HydSafetyPoint
		if err := tx.Select("id, name, object_kind, object_id, object_name").Order("id").Find(&pts).Error; err != nil {
			return err
		}
		for _, p := range pts {
			var rawObj string
			switch p.ObjectKind {
			case "水库":
				rawObj = resNames[p.ObjectID]
			case "水闸":
				rawObj = gateNames[p.ObjectID]
			}
			newObj := hydFixClip(rawObj, 64)
			if newObj == "" || newObj == p.ObjectName {
				continue
			}
			upd := map[string]any{"object_name": newObj}
			if strings.HasPrefix(p.Name, p.ObjectName) {
				suffix := strings.TrimPrefix(p.Name, p.ObjectName)
				upd["name"] = hydFixClip(newObj+suffix, 64)
			}
			if err := tx.Model(&HydSafetyPoint{}).Where("id = ?", p.ID).Updates(upd).Error; err != nil {
				return err
			}
			spSync++
		}
	}

	log.Printf("[hydro-fix] sync v2: res=%d gate=%d sta=%d prj=%d appraisal=%d safety=%d", resN, gateN, staN, prjN, apSync, spSync)
	return nil
}
