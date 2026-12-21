package groupfinance

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"sync"
	"time"
)

var financeMu sync.Mutex

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func conflict() error                { return requestError{409, "该记录已核销，请刷新后重试"} }
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&CapInstrument{}, &Drawdown{}, &Repayment{}, &DscrTest{})
}
func allowedPurpose(v string) bool {
	switch strings.TrimSpace(v) {
	case "涉水工程", "管网改造", "设备购置", "项目资本金":
		return true
	}
	return false
}
func createDrawdown(db *gorm.DB, in *Drawdown) error {
	in.DrawdownNo = strings.TrimSpace(in.DrawdownNo)
	in.PurposeType = strings.TrimSpace(in.PurposeType)
	in.AuditDocNo = strings.TrimSpace(in.AuditDocNo)
	in.Applicant = strings.TrimSpace(in.Applicant)
	in.Approver = strings.TrimSpace(in.Approver)
	if in.PlantID == 0 || in.InstrumentID == 0 {
		return invalid("请指定厂站和融资工具")
	}
	if in.DrawdownNo == "" || in.AuditDocNo == "" {
		return invalid("请填写拨付编号和审核单号")
	}
	if !allowedPurpose(in.PurposeType) {
		return invalid("该支出用途不在专款专用范围内")
	}
	if !finite(in.AmountWan) || in.AmountWan <= 0 {
		return invalid("拨付金额须为有效正数")
	}
	if in.Applicant == "" || in.Approver == "" || strings.EqualFold(in.Applicant, in.Approver) {
		return invalid("申请人与审批人须填写且不能为同一人")
	}
	financeMu.Lock()
	defer financeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var cap CapInstrument
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND plant_id = ?", in.InstrumentID, in.PlantID).First(&cap).Error; err != nil {
			return err
		}
		if cap.Status != "有效" {
			return invalid("融资工具非有效状态，禁止拨付")
		}
		if cap.UsedAmountWan+in.AmountWan > cap.TotalAmountWan {
			return invalid("拨付金额超过剩余额度")
		}
		cap.UsedAmountWan = httputil.Round2(cap.UsedAmountWan + in.AmountWan)
		if cap.UsedAmountWan >= cap.TotalAmountWan {
			cap.Status = "已结清"
		}
		if err := tx.Model(&CapInstrument{}).Where("id = ? AND plant_id = ?", cap.ID, cap.PlantID).Updates(map[string]any{"used_amount_wan": cap.UsedAmountWan, "status": cap.Status}).Error; err != nil {
			return err
		}
		in.ID = 0
		in.CreatedAt = time.Now()
		return tx.Create(in).Error
	})
}
func payRepayment(db *gorm.DB, id uint, payer string) (Repayment, error) {
	payer = strings.TrimSpace(payer)
	if payer == "" {
		return Repayment{}, invalid("请填写划款人")
	}
	financeMu.Lock()
	defer financeMu.Unlock()
	var row Repayment
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, id).Error; err != nil {
			return err
		}
		if row.Status != "待划款" {
			return conflict()
		}
		now := time.Now()
		r := tx.Model(&Repayment{}).Where("id = ? AND status = ?", id, "待划款").Updates(map[string]any{"payer": payer, "status": "已划款", "paid_at": now})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return conflict()
		}
		row.Payer, row.Status, row.PaidAt = payer, "已划款", &now
		return nil
	})
	return row, err
}
func buildDscr(in DscrTest) (DscrTest, error) {
	in.TestNo = strings.TrimSpace(in.TestNo)
	in.ScenarioName = strings.TrimSpace(in.ScenarioName)
	if in.PlantID == 0 || in.InstrumentID == 0 || in.TestNo == "" || in.ScenarioName == "" {
		return in, invalid("请填写厂站、融资工具、测试编号和场景名称")
	}
	if !finite(in.EbitdaWan) || in.EbitdaWan < 0 || !finite(in.DebtServiceWan) || in.DebtServiceWan <= 0 {
		return in, invalid("EBITDA须为非负数且偿债服务额须为正数")
	}
	in.DscrRatio = httputil.Round2(in.EbitdaWan / in.DebtServiceWan)
	switch {
	case in.DscrRatio < 1.2:
		in.RiskLevel = "红色预警"
	case in.DscrRatio < 1.5:
		in.RiskLevel = "黄色关注"
	default:
		in.RiskLevel = "健康"
	}
	in.TestedAt = time.Now()
	return in, nil
}
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
