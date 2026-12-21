package grpaudit

import (
	"errors"
	"math"
	"strings"
	"swplatform/internal/httputil"
)

// ValidateDecision 检查大额资金决策的党委及法务前置审查。
func ValidateDecision(v Decision) error {
	if v.Title == "" || v.AmountWan < 0 || math.IsNaN(v.AmountWan) || math.IsInf(v.AmountWan, 0) {
		return errors.New("事项名称或金额不正确")
	}
	if v.Status == "已通过" && v.AmountWan >= 500 && (strings.TrimSpace(v.PartyRecord) == "" || strings.TrimSpace(v.LegalOpinion) == "") {
		return errors.New("大额资金审批须补齐党委前置研究记录及法务合法性审查意见")
	}
	return nil
}

// ValidateIssue 检查审计整改销号条件。
func ValidateIssue(v AuditIssue) error {
	if strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Owner) == "" {
		return errors.New("审计问题及责任人不能为空")
	}
	if v.Status == "已销号" && (strings.TrimSpace(v.Evidence) == "" || strings.TrimSpace(v.Auditor) == "" || strings.TrimSpace(v.Reviewer) == "" || strings.TrimSpace(v.Auditor) == strings.TrimSpace(v.Reviewer)) {
		return errors.New("销号须提供佐证材料并由不同审计人员复核")
	}
	return nil
}

// QuoteDispersion 计算有效报价相对平均价的离散度百分比。
func QuoteDispersion(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	lo, hi, sum := values[0], values[0], 0.0
	for _, v := range values {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
		sum += v
	}
	if sum == 0 {
		return 0
	}
	return httputil.Round2((hi - lo) / (sum / float64(len(values))) * 100)
}

// DetectBidRisk 判断标段是否存在围串标风险。
func DetectBidRisk(rows []BidCase) bool {
	ips, contacts := map[string]bool{}, map[string]bool{}
	quotes := []float64{}
	risk := false
	for _, r := range rows {
		if r.IP != "" && ips[r.IP] {
			risk = true
		}
		if r.Contact != "" && contacts[r.Contact] {
			risk = true
		}
		ips[r.IP] = true
		contacts[r.Contact] = true
		if r.QuoteWan > 0 {
			quotes = append(quotes, r.QuoteWan)
		}
	}
	return risk || (len(quotes) > 1 && QuoteDispersion(quotes) < 1.5)
}
