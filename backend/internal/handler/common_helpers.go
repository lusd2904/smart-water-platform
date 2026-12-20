// common_helpers.go 汇总 handler 包内委托给 internal/httputil 的共享辅助函数。
// 注意：请勿在此重复声明历史已存在的 r1/r2/round 函数。
package handler

import (
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"

	"gorm.io/gorm"
)

// applyPlantScope 按允许的厂站 ID 集合追加数据权限过滤，委托至 httputil.ApplyPlantScope。
func applyPlantScope(db *gorm.DB, col string, plantIDs []uint) *gorm.DB {
	return httputil.ApplyPlantScope(db, col, plantIDs)
}

// resolveActor 从请求上下文与数据库解析当前操作者摘要，委托至 httputil.ResolveActor。
func resolveActor(db *gorm.DB, sc *mw.Scope) httputil.Actor {
	return httputil.ResolveActor(db, sc)
}

// sortedPlantKey 返回去重升序拼接后的厂站 ID 缓存键片段，委托至 httputil.SortedPlantKey。
func sortedPlantKey(plantIDs []uint) string {
	return httputil.SortedPlantKey(plantIDs)
}
