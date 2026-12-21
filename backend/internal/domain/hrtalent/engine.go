package hrtalent

import (
	"math"
	"strings"
	"swplatform/internal/httputil"
	"time"

	"gorm.io/gorm"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(message string) error   { return requestError{status: 400, message: message} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }

var certificateTypes = map[string]bool{"电工": true, "焊工": true, "有限空间监护": true, "压力容器": true, "CMA化验": true}

func certificateStatus(validUntil time.Time, status string, now time.Time) (string, int) {
	if strings.TrimSpace(status) == "已吊销" {
		return "已吊销", int(validUntil.Sub(now).Hours() / 24)
	}
	days := int(math.Floor(validUntil.Sub(now).Hours() / 24))
	if days < 0 {
		return "已过期", days
	}
	if days <= 30 {
		return "即将到期", days
	}
	return "有效", days
}

func normalizeCertificate(c *Certificate, now time.Time) error {
	c.PersonName, c.CertificateType = strings.TrimSpace(c.PersonName), strings.TrimSpace(c.CertificateType)
	c.CertificateNo, c.IssuingAuthority = strings.TrimSpace(c.CertificateNo), strings.TrimSpace(c.IssuingAuthority)
	if c.PersonName == "" || !certificateTypes[c.CertificateType] || c.CertificateNo == "" || c.IssuingAuthority == "" || c.ValidUntil.IsZero() {
		return invalid("请填写人员、特种证书类型、证号、发证机构和有效期")
	}
	if c.Status != "已吊销" {
		c.Status = ""
	}
	c.Status, c.RemainingDays = certificateStatus(c.ValidUntil, c.Status, now)
	return nil
}

func normalizeShift(s *Shift) error {
	s.PersonName, s.JobName = strings.TrimSpace(s.PersonName), strings.TrimSpace(s.JobName)
	if s.PersonName == "" || s.JobName == "" || s.StartAt.IsZero() || s.EndAt.IsZero() || !s.EndAt.After(s.StartAt) {
		return invalid("请填写人员、岗位以及有效的开始和结束时间")
	}
	d := s.EndAt.Sub(s.StartAt).Hours()
	if d > 24 {
		return invalid("单个班次时长不得超过24小时")
	}
	s.Hours, s.Status = httputil.Round2(d), "已排班"
	return nil
}

func shiftGate(db *gorm.DB, s *Shift, excludeID uint, now time.Time) error {
	if s.IsSpecial {
		var cs []Certificate
		if err := httputil.ApplyPlantScope(db, "plant_id", []uint{s.PlantID}).Where("person_name = ?", s.PersonName).Find(&cs).Error; err != nil {
			return err
		}
		qualified := false
		for i := range cs {
			status, _ := certificateStatus(cs[i].ValidUntil, cs[i].Status, now)
			if status == "有效" || status == "即将到期" {
				qualified = true
				break
			}
		}
		if !qualified {
			return invalid("特种岗位缺少同厂站有效证书，禁止排班")
		}
	}
	var rows []Shift
	q := httputil.ApplyPlantScope(db, "plant_id", []uint{s.PlantID}).Where("person_name = ? AND end_at > ? AND start_at < ?", s.PersonName, s.StartAt.Add(-24*time.Hour), s.EndAt)
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return err
	}
	total := s.EndAt.Sub(s.StartAt).Hours()
	for _, row := range rows {
		total += row.EndAt.Sub(row.StartAt).Hours()
	}
	if total > 16 {
		return invalid("人员24小时滚动班次总时长超过16小时，禁止排班")
	}
	return nil
}

func normalizeSkill(s *SkillAssessment) error {
	s.PersonName, s.CurrentLevel, s.AppliedLevel, s.Assessor = strings.TrimSpace(s.PersonName), strings.TrimSpace(s.CurrentLevel), strings.TrimSpace(s.AppliedLevel), strings.TrimSpace(s.Assessor)
	if s.PersonName == "" || s.AppliedLevel == "" || s.Assessor == "" || !finite(s.PracticalScore) || s.PracticalScore < 0 || s.PracticalScore > 100 {
		return invalid("请填写人员、申请等级、实操考核分数和评定人，分数须为0至100")
	}
	s.PromotionResult, s.Status = "未晋级", "已评定"
	if s.PracticalScore >= 80 {
		s.PromotionResult = "评定通过"
	}
	return nil
}

func normalizeAllowance(a *PieceworkAllowance) error {
	a.WorkOrderNo, a.WorkerName, a.Preparer, a.Reviewer = strings.TrimSpace(a.WorkOrderNo), strings.TrimSpace(a.WorkerName), strings.TrimSpace(a.Preparer), strings.TrimSpace(a.Reviewer)
	if a.WorkOrderNo == "" || a.WorkerName == "" || a.Preparer == "" || a.Reviewer == "" {
		return invalid("请填写工单、作业人员、制单人和复核人")
	}
	if a.Preparer == a.Reviewer {
		return invalid("制单人与复核人必须为不同人员")
	}
	if !finite(a.Quantity) || !finite(a.UnitPrice) || a.Quantity <= 0 || a.UnitPrice < 0 {
		return invalid("工单量须为正数，单价须为非负数")
	}
	a.Amount, a.Status = httputil.Round2(a.Quantity*a.UnitPrice), "待发放"
	return nil
}
