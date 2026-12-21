package groupgov

import (
	"errors"
	"math"
	"strings"
	"time"

	"swplatform/internal/httputil"
)

var (
	ErrInvalid      = errors.New("参数不完整或无效")
	ErrBudget       = errors.New("预算余额不足")
	ErrWhitelist    = errors.New("合同号或收款方不在有效白名单")
	ErrDuplicate    = errors.New("幂等号已使用")
	ErrApproval     = errors.New("审批人与制单人不得相同")
	ErrIdentity     = errors.New("劳务实名核验或三级安全教育未完成")
	ErrSDS          = errors.New("SDS 已过期或未登记")
	ErrIncompatible = errors.New("储区存在禁忌物，禁止入库")
	ErrFiling       = errors.New("剧毒或易制毒化学品公安备案号缺失")
	ErrDualSign     = errors.New("危化品领用必须双人双签")
	ErrReport       = errors.New("缺少有效签章测试报告，不能标记通过")
	ErrChemDocs     = errors.New("危化品一书一签尚未发放")
	ErrChemStock    = errors.New("危化品库存不足或流转数量无效")
)

// CollectionAdvice calculates each account's transferable balance above its reserve.
func CollectionAdvice(accounts []TreasuryAccount) []map[string]any {
	out := make([]map[string]any, 0, len(accounts))
	for _, a := range accounts {
		amount := math.Max(0, a.Balance-a.MinimumReserve)
		out = append(out, map[string]any{"plantId": a.PlantID, "legalEntity": a.LegalEntity, "accountMasked": a.AccountMasked, "poolCode": a.PoolCode, "balance": httputil.Round2(a.Balance), "reserve": httputil.Round2(a.MinimumReserve), "collectible": httputil.Round2(amount)})
	}
	return out
}

type PaymentInput struct {
	PlantID         uint    `json:"plantId"`
	OrderNo         string  `json:"orderNo"`
	IdempotencyKey  string  `json:"idempotencyKey"`
	ContractNo      string  `json:"contractNo"`
	PayeeName       string  `json:"payeeName"`
	PayeeAccount    string  `json:"payeeAccount"`
	Amount          float64 `json:"amount"`
	BudgetAvailable float64 `json:"budgetAvailable"`
	Maker           string  `json:"maker"`
	Approver        string  `json:"approver"`
}

func ValidatePayment(in PaymentInput, contractValid, payeeValid, idempotencyUnique bool) error {
	if in.PlantID == 0 || in.OrderNo == "" || in.IdempotencyKey == "" || in.ContractNo == "" || in.PayeeName == "" || in.Amount <= 0 || strings.TrimSpace(in.Maker) == "" || strings.TrimSpace(in.Approver) == "" {
		return ErrInvalid
	}
	if in.Amount > in.BudgetAvailable {
		return ErrBudget
	}
	if !contractValid || !payeeValid {
		return ErrWhitelist
	}
	if !idempotencyUnique {
		return ErrDuplicate
	}
	if strings.EqualFold(strings.TrimSpace(in.Maker), strings.TrimSpace(in.Approver)) {
		return ErrApproval
	}
	return nil
}

func CanEnterSite(w SiteWorker) error {
	if !w.Verified || w.TrainingLevel < 3 {
		return ErrIdentity
	}
	return nil
}
func IsControlledHazard(level string) bool {
	s := strings.ToLower(strings.TrimSpace(level))
	return s == "toxic" || s == "precursor" || s == "剧毒" || s == "易制毒" || s == "剧毒化学品" || s == "易制毒化学品"
}
func ValidateChemInbound(lot ChemLot, now time.Time, zoneCompatible bool) error {
	if !lot.OneBookIssued || !lot.OneLabelIssued {
		return ErrChemDocs
	}
	if lot.CASNo == "" || lot.SDSFile == "" || lot.SDSExpiresAt.IsZero() || lot.SDSExpiresAt.Before(now) {
		return ErrSDS
	}
	if !zoneCompatible {
		return ErrIncompatible
	}
	return nil
}
func ValidateChemOutbound(lot ChemLot, txn ChemTxn) error {
	if !lot.OneBookIssued || !lot.OneLabelIssued {
		return ErrChemDocs
	}
	if txn.Quantity <= 0 || txn.Quantity > lot.Quantity {
		return ErrChemStock
	}
	if IsControlledHazard(lot.HazardLevel) && strings.TrimSpace(lot.PoliceFilingNo) == "" {
		return ErrFiling
	}
	if strings.TrimSpace(txn.OperatorOne) == "" || strings.TrimSpace(txn.OperatorTwo) == "" || strings.EqualFold(strings.TrimSpace(txn.OperatorOne), strings.TrimSpace(txn.OperatorTwo)) {
		return ErrDualSign
	}
	return nil
}
func ValidateXCResult(row XCMatrix) error {
	if strings.EqualFold(row.Status, "passed") && (!row.ReportSigned || strings.TrimSpace(row.ReportFile) == "") {
		return ErrReport
	}
	return nil
}
func BlockingComplianceCount(rows []ComplianceCheck) int {
	n := 0
	for _, r := range rows {
		if r.BlockRelease && !strings.EqualFold(r.Status, "closed") && !strings.EqualFold(r.Status, "整改完成") {
			n++
		}
	}
	return n
}
