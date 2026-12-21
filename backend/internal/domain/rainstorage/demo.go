package rainstorage

import (
	"errors"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"time"
)

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	var plants []model.Plant
	if e := db.Order("id").Limit(2).Find(&plants).Error; e != nil {
		return e
	}
	now := time.Now()
	for i, p := range plants {
		tank := StorageTank{}
		code := []string{"RST-QY-01", "RST-NX-02"}[i]
		seed := StorageTank{PlantID: p.ID, TankCode: code, Name: []string{"清源调蓄池", "南溪调蓄池"}[i], CapacityM3: 1200, CurrentVolM3: []float64{180, 90}[i], LevelPct: []float64{15, 7.5}[i], InflowCODMgL: 80, InflowSSMgL: 120, Status: "蓄水中"}
		if e := db.Transaction(func(tx *gorm.DB) error {
			return tx.Unscoped().Where("plant_id = ? AND tank_code = ?", p.ID, code).Attrs(seed).FirstOrCreate(&tank).Error
		}); e != nil {
			return e
		}
		for _, s := range []struct {
			model any
			key   string
			attrs any
		}{{&CaptureEvent{}, "event_no", CaptureEvent{PlantID: p.ID, TankID: tank.ID, EventNo: code + "-RAIN", RainMM: 18, InflowM3: 60, CapturedM3: 60, ReducedCODKg: 4.8, ReducedSSKg: 7.2, OccurredAt: &now, Recorder: "值班员", UserID: uint(730 + i)}}, {&DrainOrder{}, "order_no", DrainOrder{PlantID: p.ID, TankID: tank.ID, OrderNo: code + "-DRAIN", TargetPlant: "城东污水厂", PlantMarginM3: 300, DrainVolM3: 100, Dispatcher: "调度员甲", DispatcherUserID: 730, Status: "待执行"}}, {&FlushRecord{}, "flush_no", FlushRecord{PlantID: p.ID, TankID: tank.ID, FlushNo: code + "-FLUSH", SludgeTon: 1.2, PostFlushLevelPct: 10, Executor: "清淤员甲", ExecutorUserID: 731, Status: "待复核"}}} {
			if e := db.Transaction(func(tx *gorm.DB) error {
				return tx.Unscoped().Where("plant_id = ? AND "+s.key+" = ?", p.ID, seedKey(s.key, s.attrs)).Attrs(s.attrs).FirstOrCreate(s.model).Error
			}); e != nil {
				return e
			}
		}
	}
	return nil
}
func seedKey(key string, v any) string {
	switch x := v.(type) {
	case CaptureEvent:
		return x.EventNo
	case DrainOrder:
		return x.OrderNo
	case FlushRecord:
		return x.FlushNo
	}
	return ""
}
