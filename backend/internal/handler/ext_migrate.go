package handler

// 一次性数据迁移标记（T22-0）：已有库（含云上 MySQL）上只需执行一次的数据调整，
// 执行成功后在 sw_migrations 记一条 key，之后启动不再执行，避免覆盖人工调整（如手工把 moved 改回 enabled）。

import (
	"sync"
	"time"

	"gorm.io/gorm"
)

// SwMigration 已执行的一次性迁移
type SwMigration struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Key       string    `gorm:"size:64;uniqueIndex" json:"key"`
	AppliedAt time.Time `json:"appliedAt"`
}

func (SwMigration) TableName() string { return "sw_migrations" }

var (
	swMigOnce sync.Once
	swMigErr  error
)

// migrateOnce 在事务里执行 fn 并写入标记；key 已存在则跳过。返回是否本次执行。
func (h *H) migrateOnce(key string, fn func(tx *gorm.DB) error) (bool, error) {
	swMigOnce.Do(func() { swMigErr = h.DB.AutoMigrate(&SwMigration{}) })
	if swMigErr != nil {
		return false, swMigErr
	}
	var cnt int64
	if err := h.DB.Model(&SwMigration{}).Where("`key` = ?", key).Count(&cnt).Error; err != nil || cnt > 0 {
		return false, err
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := fn(tx); err != nil {
			return err
		}
		return tx.Create(&SwMigration{Key: key, AppliedAt: time.Now()}).Error
	})
	return err == nil, err
}
