package rdinnov

import (
	"errors"
	"gorm.io/gorm"
	"math"
	"strings"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{400, s} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&RdProject{}, &RdExpenseLedger{}, &PatentAsset{}, &ProjectClosure{})
}
func approveExpense(db *gorm.DB, x *RdExpenseLedger, p *RdProject, name string, uid uint, now time.Time) error {
	name = strings.TrimSpace(name)
	if x.Status != "待复核" || p.Status != "立项在研" {
		return invalid("课题或凭证状态不允许入账")
	}
	if uid == 0 || x.CollectorUserID == 0 || uid == x.CollectorUserID || name == "" || strings.EqualFold(name, strings.TrimSpace(x.Collector)) {
		return invalid("复核人与归集人必须为不同人员")
	}
	if !finite(x.AmountWan) || x.AmountWan <= 0 || p.SpentWan+x.AmountWan > p.BudgetWan+1e-9 {
		return invalid("费用入账将超过课题预算")
	}
	r := db.Model(&RdExpenseLedger{}).Where("id = ? AND plant_id = ? AND status = ?", x.ID, x.PlantID, "待复核").Updates(map[string]any{"reviewer": name, "reviewer_user_id": uid, "status": "已入账", "approved_at": now})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return invalid("凭证状态已变化")
	}
	r = db.Model(&RdProject{}).Where("id = ? AND plant_id = ? AND status = ? AND spent_wan = ?", p.ID, p.PlantID, "立项在研", p.SpentWan).Update("spent_wan", gorm.Expr("spent_wan + ?", x.AmountWan))
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return errors.New("课题预算更新失败")
	}
	return nil
}
func approveClosure(db *gorm.DB, x *ProjectClosure, p *RdProject, name string, uid uint, now time.Time) error {
	name = strings.TrimSpace(name)
	if x.Status != "待验收" || p.Status != "立项在研" {
		return invalid("课题或验收单状态不允许结题")
	}
	if !finite(x.AchieveRatePct) || x.AchieveRatePct < 80 || x.AchieveRatePct > 100 {
		return invalid("成果达成率须在80%至100%之间")
	}
	if uid == 0 || x.ApplicantUserID == 0 || uid == x.ApplicantUserID || name == "" || strings.EqualFold(name, strings.TrimSpace(x.Applicant)) {
		return invalid("验收人与申报人必须为不同人员")
	}
	var n int64
	if e := db.Model(&PatentAsset{}).Where("plant_id = ? AND project_id = ?", x.PlantID, x.ProjectID).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		return invalid("课题至少关联一项专利成果后方可结题")
	}
	r := db.Model(&ProjectClosure{}).Where("id = ? AND plant_id = ? AND status = ?", x.ID, x.PlantID, "待验收").Updates(map[string]any{"approver": name, "approver_user_id": uid, "status": "已通过", "approved_at": now})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return invalid("验收单状态已变化")
	}
	r = db.Model(&RdProject{}).Where("id = ? AND plant_id = ? AND status = ?", p.ID, p.PlantID, "立项在研").Update("status", "已结题验收")
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return invalid("课题状态已变化")
	}
	return nil
}
