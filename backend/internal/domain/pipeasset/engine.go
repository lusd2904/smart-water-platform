package pipeasset

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"swplatform/internal/httputil"
	"time"
)

// EnsureSchema 在领域包内创建本领域表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库连接不可用")
	}
	return db.AutoMigrate(&Contract{}, &PurchaseOrder{}, &Acceptance{}, &TraceItem{}, &Recall{}, &Disposal{})
}

// validateContract 校验协议关键字段与有效期。
func validateContract(c *Contract) error {
	if c.PlantID == 0 || c.Code == "" || c.Supplier == "" || c.Category == "" || c.CapWan <= 0 || c.OrderedWan < 0 || c.OrderedWan > c.CapWan {
		return errors.New("协议字段或金额上限无效")
	}
	if _, e := time.Parse("2006-01-02", c.StartDate); e != nil {
		return errors.New("协议开始日期无效")
	}
	if _, e := time.Parse("2006-01-02", c.EndDate); e != nil || c.EndDate < c.StartDate {
		return errors.New("协议结束日期无效")
	}
	return nil
}

// ValidateOrder 在事务内原子扣减协议可用额度并保存订单。
func ValidateOrder(tx *gorm.DB, order *PurchaseOrder) error {
	if order.AmountWan <= 0 || math.IsNaN(order.AmountWan) || math.IsInf(order.AmountWan, 0) {
		return errors.New("订单金额须为有效正数")
	}
	var c Contract
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, order.ContractID).Error; err != nil {
		return errors.New("年度框架协议不存在")
	}
	if c.PlantID != order.PlantID {
		return errors.New("协议与订单厂站不一致")
	}
	now := time.Now().Format("2006-01-02")
	if c.StartDate == "" || c.EndDate == "" || now < c.StartDate || now > c.EndDate {
		return errors.New("年度框架协议未生效或已过期，禁止下单")
	}
	if c.CapWan <= 0 || c.OrderedWan+order.AmountWan > c.CapWan+1e-9 {
		return errors.New("订单金额将超过年度框架协议上限，已拦截")
	}
	c.OrderedWan = httputil.Round2(c.OrderedWan + order.AmountWan)
	if err := tx.Model(&c).Update("ordered_wan", c.OrderedWan).Error; err != nil {
		return err
	}
	order.Supplier = c.Supplier
	return tx.Create(order).Error
}

// ValidateAcceptance 校验涉水物资凭证与有效期，服务端计算放行状态。
func ValidateAcceptance(a *Acceptance) error {
	a.Passed = false
	a.Status = "待验收"
	if a.PlantID == 0 || a.Item == "" || a.Code == "" {
		return errors.New("厂站、物资名称和验收单号不能为空")
	}
	if a.WaterRelated {
		if a.HygienePermit == "" || a.QualityReport == "" {
			return errors.New("涉水物资缺少卫生许可批件号或出厂质检报告号，禁止验收入库")
		}
		d, err := time.Parse("2006-01-02", a.PermitExpiry)
		if err != nil || d.Before(time.Now().Truncate(24*time.Hour)) {
			return errors.New("涉水产品卫生许可批件已过期或有效期无效，禁止验收入库")
		}
	}
	a.Passed = true
	a.Status = "验收放行"
	return nil
}

// ValidateTrace 检查单件溯源码与批次、施工位置。
func ValidateTrace(t *TraceItem) error {
	if t.PlantID == 0 || t.Code == "" || t.Batch == "" || t.Supplier == "" || t.QualityBatch == "" || t.Project == "" || t.Segment == "" || t.Community == "" {
		return errors.New("溯源记录须完整填写物资码、批次、供应商、质检批号和工程位置")
	}
	t.RecallStatus = "正常使用"
	return nil
}

// ValidateDisposal 阻止无评估价或申请审批同人的成交核准。
func ValidateDisposal(d *Disposal) error {
	if d.PlantID == 0 || d.Assets == "" || d.Recycler == "" || d.Applicant == "" || d.Approver == "" {
		return errors.New("处置资产、回收商、申请人与审批人均须填写")
	}
	if d.Approved && (d.Appraisal <= 0 || d.Applicant == d.Approver) {
		return errors.New("成交核准须填写正数评估价且申请人与审批人不得相同")
	}
	if d.Appraisal < 0 {
		return errors.New("评估价不得为负数")
	}
	if d.Approved {
		d.Status = "成交核准"
	} else {
		d.Status = "待审批"
	}
	return nil
}
