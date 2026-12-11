package handler

// T25 截图复核的一次性数据修正。
// t25_levee_station_fill、t25_hydro_dupname_fix 都在本文件 init 里用 migrateOnce 注册
// （ext_hydro_fix.go 排在 ext_hydro.go / ext_hydro_f2.go 之后，回调时堤防和水库表已经建好）。
// 不改 handler.go。

import (
	"fmt"
	"log"
	"strings"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const hydDupNameMigKey = "t25_hydro_dupname_fix"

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
