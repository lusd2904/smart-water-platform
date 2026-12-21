package riversand

import (
	"gorm.io/gorm"
	"strings"
	"swplatform/internal/httputil"
	"swplatform/internal/middleware"
)

// PlantIDsForScope 为领域接口解析厂站范围；仅允许存在厂站数据的管理员回退全量范围。
func PlantIDsForScope(db *gorm.DB, sc *middleware.Scope) []uint {
	if sc == nil {
		return nil
	}
	if sc.PlantIDs != nil {
		return sc.PlantIDs
	}
	if !strings.EqualFold(strings.TrimSpace(sc.Role), "admin") || db == nil || !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if db.Table("plants").Order("id").Pluck("id", &ids).Error != nil {
		return nil
	}
	return ids
}
func actor(db *gorm.DB, sc *middleware.Scope) httputil.Actor {
	a := httputil.ResolveActor(db, sc)
	if strings.TrimSpace(a.Name) == "" {
		a.Name = a.Username
	}
	return a
}
