package rainstorage

import (
	"gorm.io/gorm"
	"time"
)

// CaptureRainfall 为调蓄池初雨事件提供领域适配入口。
func CaptureRainfall(db *gorm.DB, event *CaptureEvent) error { return capture(db, event, time.Now()) }
