package seawaterdesal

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

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var cipMu sync.Mutex

func prepareROLog(r *RoLog) error {
	if r.FeedFlowM3H <= 0 || r.PermeateFlowM3H < 0 || r.PermeateFlowM3H > r.FeedFlowM3H || r.FeedTdsMgL <= 0 || r.PermeateTdsMgL < 0 || r.PermeateTdsMgL > r.FeedTdsMgL || r.PowerKW < 0 || r.DeltaPBar < 0 || !finite(r.FeedFlowM3H) || !finite(r.PermeateFlowM3H) || !finite(r.FeedTdsMgL) || !finite(r.PermeateTdsMgL) || !finite(r.PowerKW) || !finite(r.DeltaPBar) {
		return invalid("运行数据无效：流量、TDS、功率及压差不满足范围要求")
	}
	r.RecoveryPct = httputil.Round2(r.PermeateFlowM3H / r.FeedFlowM3H * 100)
	r.SaltRejPct = httputil.Round2((1 - r.PermeateTdsMgL/r.FeedTdsMgL) * 100)
	r.SpecEnergyKwhM3 = 0
	if r.PermeateFlowM3H > 0 {
		r.SpecEnergyKwhM3 = httputil.Round2(r.PowerKW / r.PermeateFlowM3H)
	}
	r.NeedCIP = r.DeltaPBar >= 3.0 || r.SaltRejPct < 98.5
	if r.LoggedAt.IsZero() {
		r.LoggedAt = time.Now()
	}
	return nil
}
func recordROLog(db *gorm.DB, r *RoLog, operator string) error {
	if err := prepareROLog(r); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var train SwroTrain
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", r.PlantID).First(&train, r.TrainID).Error; err != nil {
			return err
		}
		r.ID = 0
		if err := tx.Create(r).Error; err != nil {
			return err
		}
		if !r.NeedCIP {
			return nil
		}
		if err := tx.Model(&SwroTrain{}).Where("id = ? AND plant_id = ?", train.ID, r.PlantID).Update("status", "需化学清洗").Error; err != nil {
			return err
		}
		if strings.TrimSpace(operator) == "" {
			operator = "自动监测系统"
		}
		return tx.Create(&CipOrder{PlantID: r.PlantID, TrainID: r.TrainID, RoLogID: r.ID, OrderNo: r.LogNo + "-CIP", ChemicalPlan: "按膜元件材质及污染类型执行酸洗/碱洗程序", Operator: operator, Status: "待清洗"}).Error
	})
}
func verifyCIP(db *gorm.DB, id uint, verifier string, postDeltaP float64) error {
	cipMu.Lock()
	defer cipMu.Unlock()
	verifier = strings.TrimSpace(verifier)
	if !finite(postDeltaP) || postDeltaP < 0 || postDeltaP >= 2.0 {
		return invalid("清洗后压差须满足0≤压差＜2.0 bar")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var order CipOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, id).Error; err != nil {
			return err
		}
		if order.Status != "待清洗" {
			return requestError{409, "工单状态已变化，不能重复验收"}
		}
		if verifier == "" || strings.EqualFold(verifier, strings.TrimSpace(order.Operator)) {
			return invalid("验收人须填写且不得与操作人为同一人")
		}
		var train SwroTrain
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ?", order.PlantID).First(&train, order.TrainID).Error; err != nil {
			return err
		}
		now := time.Now()
		res := tx.Model(&CipOrder{}).Where("id = ? AND status = ?", order.ID, "待清洗").Updates(map[string]any{"post_delta_p_bar": postDeltaP, "verifier": verifier, "status": "已验收", "verified_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return requestError{409, "工单状态已变化，不能重复验收"}
		}
		res = tx.Model(&SwroTrain{}).Where("id = ? AND plant_id = ?", train.ID, order.PlantID).Update("status", "正常产水")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("膜列状态更新失败")
		}
		return nil
	})
}
func prepareBrine(b *BrineDischarge) error {
	if !finite(b.BrineFlowM3H) || !finite(b.ResidualClMgL) || !finite(b.TempRiseC) || !finite(b.SalinityG_L) || b.BrineFlowM3H <= 0 || b.ResidualClMgL < 0 || b.TempRiseC < 0 || b.SalinityG_L < 0 {
		return invalid("浓盐水排放数据无效")
	}
	if b.ResidualClMgL > 0.05 {
		return invalid("余氯超过0.05 mg/L，禁止排放")
	}
	if b.TempRiseC > 4.0 {
		return invalid("温升超过4.0℃，禁止排放")
	}
	if b.DischargedAt.IsZero() {
		b.DischargedAt = time.Now()
	}
	return nil
}
