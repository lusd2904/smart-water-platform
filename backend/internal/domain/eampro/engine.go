package eampro

import (
	"errors"
	"strings"
	"swplatform/internal/httputil"
)

func CalculateCBM(vibration, temperature, iron *float64) (health, rul *float64, status string) {
	if vibration == nil || temperature == nil || iron == nil {
		return nil, nil, "待补测"
	}
	// 基于三类传感器的规则评分与线性寿命估算，缺任一指标均不推断。
	score := httputil.Round(100-*vibration*8-max(0, *temperature-40)*.5-*iron*.2, 1)
	if score < 0 {
		score = 0
	}
	h := score
	r := httputil.Round(score*24, 1)
	if score < 60 {
		return &h, &r, "待检修"
	}
	return &h, &r, "正常"
}
func CalculateStock(onHand, daily, lead, safety float64) (safe, reorder, suggested float64) {
	safe = httputil.Round(daily*safety, 2)
	reorder = httputil.Round(daily*(lead+safety), 2)
	suggested = httputil.Round(max(0, reorder-onHand), 2)
	return
}
func validateSettlement(consumed, settled float64) error {
	if consumed <= 0 {
		return errors.New("须先登记真实领用消耗数量")
	}
	if settled > consumed {
		return errors.New("结算数量不得超过已登记消耗数量")
	}
	if settled < 0 {
		return errors.New("结算数量不能为负")
	}
	return nil
}
func validateAward(s Supplier, applicant, approver string) error {
	if s.Blacklisted {
		return errors.New("黑名单供应商禁止投标与中标")
	}
	if applicant == "" || approver == "" || applicant == approver {
		return errors.New("定标审批须由不同人员签核")
	}
	return nil
}
func validateScrap(finance, equipment string) error {
	finance = strings.TrimSpace(finance)
	equipment = strings.TrimSpace(equipment)
	if finance == "" || equipment == "" || finance == equipment {
		return errors.New("报废须财务与设备双人异名签核")
	}
	return nil
}
