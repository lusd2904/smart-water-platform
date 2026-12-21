package citizenplus

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

var ErrBalance = errors.New("节水积分余额不足")

type Engine struct{ DB *gorm.DB }

func (e Engine) Pay(account, period, key, channel string) (Payment, error) {
	var out Payment
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("account_no = ? AND period = ?", account, period).First(&bill).Error; err != nil {
			return err
		}
		if bill.Amount < 0 {
			return errors.New("账单金额不能为负数")
		}
		if err := tx.Where("account_no = ? AND period = ? AND idempotency_key = ?", account, period, key).First(&out).Error; err == nil {
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if bill.Status == "已缴" {
			return errors.New("账单已缴费，禁止重复入账")
		}
		out = Payment{PlantID: bill.PlantID, BillID: bill.ID, AccountNo: account, Period: period, IdempotencyKey: key, Channel: channel, Amount: httputil.Round2(bill.Amount), Status: "支付中"}
		if err := tx.Create(&out).Error; err != nil {
			if findErr := tx.Where("account_no = ? AND period = ? AND idempotency_key = ?", account, period, key).First(&out).Error; findErr == nil {
				return nil
			}
			return err
		}
		return nil
	})
	return out, err
}

func (e Engine) WritePaymentStatus(id uint, status string) error {
	if status != "成功" && status != "失败" && status != "支付中" {
		return errors.New("支付状态不正确")
	}
	return e.DB.Transaction(func(tx *gorm.DB) error {
		var p Payment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, id).Error; err != nil {
			return err
		}
		if p.Status == "成功" && status != "成功" {
			return errors.New("已成功入账的单据不可回退")
		}
		if status == "成功" && p.Status != "成功" {
			var bill Bill
			if err := tx.First(&bill, p.BillID).Error; err != nil {
				return err
			}
			if bill.Status == "已缴" {
				return errors.New("账单已缴费，禁止重复入账")
			}
			result := tx.Model(&Bill{}).Where("id = ? AND status <> ?", bill.ID, "已缴").Update("status", "已缴")
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("账单已缴费，禁止重复入账")
			}
		}
		p.Status = status
		return tx.Save(&p).Error
	})
}

func (e Engine) Redeem(plant uint, account, item string, points int) (Redemption, error) {
	var out Redemption
	if points <= 0 {
		return out, errors.New("核销积分必须大于零")
	}
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		var a PointAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND account_no = ?", plant, account).First(&a).Error; err != nil {
			return err
		}
		if a.Balance < points {
			return ErrBalance
		}
		result := tx.Model(&PointAccount{}).Where("id = ? AND balance >= ?", a.ID, points).Update("balance", gorm.Expr("balance - ?", points))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrBalance
		}
		out = Redemption{PlantID: plant, AccountNo: account, Points: points, Item: item}
		return tx.Create(&out).Error
	})
	return out, err
}

func (e Engine) ArchiveReply(id uint, reply string) error {
	var o HearingOpinion
	if err := e.DB.First(&o, id).Error; err != nil {
		return err
	}
	o.Reply, o.Status = reply, "已答复"
	return e.DB.Save(&o).Error
}

// SettlePoints 按低于第一阶梯限额的节水量计算积分，每账期仅计一次。
func (e Engine) SettlePoints(billID uint) (PointAccount, error) {
	var out PointAccount
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, billID).Error; err != nil {
			return err
		}
		result := tx.Model(&Bill{}).Where("id = ? AND points_settled = ?", billID, false).Update("points_settled", true)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return tx.Where("account_no = ?", bill.AccountNo).First(&out).Error
		}
		saved := httputil.Round2(20 - bill.UsageM3)
		if saved < 0 {
			saved = 0
		}
		out = PointAccount{PlantID: bill.PlantID, AccountNo: bill.AccountNo}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&out).Error; err != nil {
			return err
		}
		if err := tx.Model(&PointAccount{}).Where("plant_id = ? AND account_no = ?", bill.PlantID, bill.AccountNo).Updates(map[string]any{"balance": gorm.Expr("balance + ?", int(saved*10)), "saved_m3": gorm.Expr("saved_m3 + ?", saved)}).Error; err != nil {
			return err
		}
		return tx.Where("account_no = ?", bill.AccountNo).First(&out).Error
	})
	return out, err
}
