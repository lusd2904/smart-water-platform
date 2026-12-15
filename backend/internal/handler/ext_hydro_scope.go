package handler

import (
	"strings"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// hydPlantScope restricts T21 core rows to both the authorized plants and the
// current organization subtree. An empty or incomplete scope always denies.
func hydPlantScope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	ids := append([]uint(nil), sc.PlantIDs...)
	path := sc.Org.Path
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 || path == "" {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ? AND org_path LIKE ?", ids, path+"%")
	}
}

// hydPlantOrgPaths maps the current PlantIDs to organization paths. Paths are
// kept inside the current organization subtree even if a malformed scope is
// supplied by a caller.
func hydPlantOrgPaths(db *gorm.DB, ids []uint, currentPath string) []string {
	if len(ids) == 0 || currentPath == "" {
		return nil
	}
	var paths []string
	db.Model(&model.Org{}).
		Select("orgs.path").
		Joins("JOIN plants ON plants.org_id = orgs.id").
		Where("plants.id IN ? AND orgs.path LIKE ?", ids, currentPath+"%").
		Distinct().Pluck("orgs.path", &paths)
	return paths
}

// hydFloodResponseScope scopes organization-level responses through the plants
// they cover, since response rows intentionally have plant_id=0. It admits a
// response at an ancestor of an authorized plant, or under that plant node.
func hydFloodResponseScope(h *H, c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	paths := hydPlantOrgPaths(h.DB, sc.PlantIDs, sc.Org.Path)
	ancestors := make([]string, 0, len(paths)*3)
	seen := map[string]bool{}
	for _, path := range paths {
		for _, ancestor := range hydAncestors(path) {
			if !seen[ancestor] {
				seen[ancestor] = true
				ancestors = append(ancestors, ancestor)
			}
		}
	}
	return func(db *gorm.DB) *gorm.DB {
		if len(paths) == 0 {
			return db.Where("1 = 0")
		}
		conditions := []string{"org_path IN ?"}
		args := []any{ancestors}
		for _, path := range paths {
			conditions = append(conditions, "org_path LIKE ?")
			args = append(args, path+"%")
		}
		return db.Where("("+strings.Join(conditions, " OR ")+")", args...)
	}
}

// hydFloodCanWrite requires every plant covered by an organization response to
// be authorized. A partial plant scope may read an upper response, but cannot
// launch or change a response for plants outside that scope.
func hydFloodCanWrite(db *gorm.DB, c *gin.Context, path string) bool {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 || path == "" || sc.Org.Path == "" {
		return false
	}
	if !strings.HasPrefix(path, sc.Org.Path) && !strings.HasPrefix(sc.Org.Path, path) {
		return false
	}
	var total, denied int64
	q := db.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", path+"%")
	if q.Count(&total).Error != nil || total == 0 {
		return false
	}
	if q.Where("plants.id NOT IN ? OR orgs.path NOT LIKE ?", sc.PlantIDs, sc.Org.Path+"%").Count(&denied).Error != nil {
		return false
	}
	return denied == 0
}
