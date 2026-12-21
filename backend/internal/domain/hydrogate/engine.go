package hydrogate

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

var executeMu sync.Mutex

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库连接不可用")
	}
	return db.AutoMigrate(&GateAsset{}, &GateOrder{}, &FlowCalc{}, &GatePatrol{})
}
func Round2(v float64) float64 { return httputil.Round2(v) }
func CalculateFlow(mu, width, open, head, maxOpen float64) (float64, error) {
	for _, v := range []float64{mu, width, open, head, maxOpen} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, errors.New("水力参数无效")
		}
	}
	if mu < .4 || mu > .9 || head < 0 || open < 0 || open > maxOpen || width <= 0 {
		return 0, errors.New("水力参数超出允许范围")
	}
	return Round2(mu * width * open * math.Sqrt(2*9.81*head)), nil
}
func ExecuteOrder(db *gorm.DB, id uint, reviewer string, plantIDs []uint) error {
	executeMu.Lock()
	defer executeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var o GateOrder
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}), "plant_id", plantIDs).First(&o, id).Error; e != nil {
			return e
		}
		if o.Status != "待执行" {
			return errors.New("指令状态不是待执行")
		}
		var g GateAsset
		if e := httputil.ApplyPlantScope(tx.Clauses(clause.Locking{Strength: "UPDATE"}), "plant_id", plantIDs).Where("plant_id = ?", o.PlantID).First(&g, o.GateID).Error; e != nil {
			return e
		}
		if g.Status == "检修锁定" {
			return errors.New("闸门处于检修锁定状态")
		}
		var n int64
		if e := tx.Model(&GatePatrol{}).Where("plant_id = ? AND gate_id = ? AND defect_level = ? AND status = ?", o.PlantID, g.ID, "严重", "待整改").Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return errors.New("存在严重未闭环机电缺陷")
		}
		delta := math.Abs(o.TargetOpenM - g.CurrentOpenM)
		reviewer = strings.TrimSpace(reviewer)
		if delta >= 1 && (reviewer == "" || reviewer == o.Issuer) {
			return errors.New("开度变化达到1米须由他人复核")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&GateOrder{}), "plant_id", plantIDs).Where("id = ? AND status = ?", o.ID, "待执行").Updates(map[string]any{"status": "已执行", "executed_at": now, "reviewer": reviewer, "delta_open_m": Round2(delta)})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("指令已被处理")
		}
		return httputil.ApplyPlantScope(tx.Model(&GateAsset{}), "plant_id", plantIDs).Where("id = ?", g.ID).Update("current_open_m", o.TargetOpenM).Error
	})
}
