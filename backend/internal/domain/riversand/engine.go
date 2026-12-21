package riversand

import (
	"math"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

var (
	manifestGate sync.Mutex
	seizureGate  sync.Mutex
)

type RuleError string

func (e RuleError) Error() string   { return string(e) }
func rule(s string) error           { return RuleError(s) }
func finitePositive(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&SandPermit{}, &TransportManifest{}, &ShorelineProject{}, &PatrolSeizure{})
}
func inClosedPeriod(now time.Time, start, end string) bool {
	parse := func(s string) (int, int, bool) {
		t, e := time.Parse("01-02", strings.TrimSpace(s))
		if e != nil {
			return 0, 0, false
		}
		return int(t.Month()), t.Day(), true
	}
	sm, sd, a := parse(start)
	em, ed, b := parse(end)
	if !a || !b {
		return false
	}
	cur, lo, hi := int(now.Month())*100+now.Day(), sm*100+sd, em*100+ed
	if lo <= hi {
		return cur >= lo && cur <= hi
	}
	return cur >= lo || cur <= hi
}
func permitActive(p SandPermit, now time.Time) bool {
	return p.Status == "生效中" && !p.Closed && (p.ValidFrom == nil || !now.Before(*p.ValidFrom)) && (p.ValidTo == nil || !now.After(*p.ValidTo)) && !inClosedPeriod(now, p.ClosedStart, p.ClosedEnd)
}
func IssueManifest(db *gorm.DB, m *TransportManifest, actor httputil.Actor, plantIDs []uint, now time.Time) error {
	manifestGate.Lock()
	defer manifestGate.Unlock()
	if m == nil || m.PlantID == 0 || m.PermitID == 0 || !finitePositive(m.VolumeM3) || strings.TrimSpace(m.ManifestNo) == "" || strings.TrimSpace(m.Carrier) == "" || strings.TrimSpace(m.Destination) == "" {
		return rule("运砂联单信息或数量无效")
	}
	if actor.UserID == 0 || strings.TrimSpace(actor.Name) == "" {
		return rule("无法确认签发人身份")
	}
	if !httputil.ContainsPlant(plantIDs, m.PlantID) {
		return rule("无权访问该厂站数据")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var p SandPermit
		if e := httputil.ApplyPlantScope(tx.Model(&SandPermit{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", m.PermitID, m.PlantID).Error; e != nil {
			return rule("许可证不存在或厂站不匹配")
		}
		if !permitActive(p, now) {
			return rule("许可证未生效、已到期或处于禁采期")
		}
		if p.UsedM3+m.VolumeM3 > p.ApprovedM3 {
			return rule("运砂量超过许可证剩余许可量")
		}
		res := httputil.ApplyPlantScope(tx.Model(&SandPermit{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ? AND used_m3 + ? <= approved_m3", p.ID, p.PlantID, "生效中", m.VolumeM3).Update("used_m3", gorm.Expr("used_m3 + ?", m.VolumeM3))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return rule("许可额度已变化，请重试")
		}
		m.ID = 0
		m.Status = "待发运"
		m.Issuer = actor.Name
		m.IssuerUserID = actor.UserID
		m.Verifier = ""
		m.VerifierUserID = 0
		issued := now
		m.IssuedAt = &issued
		return tx.Create(m).Error
	})
}
func VerifyManifest(db *gorm.DB, id uint, plantIDs []uint, actor httputil.Actor) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var m TransportManifest
		if e := httputil.ApplyPlantScope(tx.Model(&TransportManifest{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, "id = ?", id).Error; e != nil {
			return e
		}
		if m.Status != "待发运" {
			return rule("联单已核验")
		}
		if actor.UserID == 0 || strings.TrimSpace(actor.Name) == "" {
			return rule("无法确认核验人身份")
		}
		if (m.IssuerUserID > 0 && actor.UserID == m.IssuerUserID) || strings.EqualFold(strings.TrimSpace(m.Issuer), strings.TrimSpace(actor.Name)) {
			return rule("签发人与核验人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&TransportManifest{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, m.PlantID, "待发运").Updates(map[string]any{"status": "已核验", "verifier": actor.Name, "verifier_user_id": actor.UserID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return rule("联单状态已变化")
		}
		_ = now
		return nil
	})
}
func CreateShoreline(db *gorm.DB, p *ShorelineProject) error {
	if p == nil || p.PlantID == 0 || strings.TrimSpace(p.ProjectNo) == "" || strings.TrimSpace(p.ProjectName) == "" || !finitePositive(p.ShorelineMeters) {
		return rule("岸线项目资料无效")
	}
	p.ID = 0
	p.ReviewConclusion = ""
	p.Reviewer = ""
	p.ReviewerUserID = 0
	p.Approver = ""
	p.ApproverUserID = 0
	p.Status = "待审查"
	p.ApprovedAt = nil
	return db.Create(p).Error
}
func ReviewShoreline(db *gorm.DB, id uint, plantIDs []uint, actor httputil.Actor, conclusion string) error {
	if actor.UserID == 0 || strings.TrimSpace(actor.Name) == "" || strings.TrimSpace(conclusion) == "" {
		return rule("审查结论或审查人无效")
	}
	res := httputil.ApplyPlantScope(db.Model(&ShorelineProject{}), "plant_id", plantIDs).Where("id = ? AND status = ?", id, "待审查").Updates(map[string]any{"status": "已审查待批", "review_conclusion": strings.TrimSpace(conclusion), "reviewer": actor.Name, "reviewer_user_id": actor.UserID})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return rule("项目不处于待审查状态")
	}
	return nil
}
func ApproveShoreline(db *gorm.DB, id uint, plantIDs []uint, actor httputil.Actor) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var p ShorelineProject
		if e := httputil.ApplyPlantScope(tx.Model(&ShorelineProject{}), "plant_id", plantIDs).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ?", id).Error; e != nil {
			return e
		}
		if p.Status != "已审查待批" {
			return rule("项目不处于待批复状态")
		}
		if strings.TrimSpace(p.FloodEvalDocNo) == "" {
			return rule("缺少洪评通过文号，禁止批复")
		}
		if actor.UserID == 0 || strings.TrimSpace(actor.Name) == "" {
			return rule("无法确认批准人身份")
		}
		if (p.ReviewerUserID > 0 && p.ReviewerUserID == actor.UserID) || strings.EqualFold(strings.TrimSpace(p.Reviewer), strings.TrimSpace(actor.Name)) {
			return rule("审查人与批准人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&ShorelineProject{}), "plant_id", plantIDs).Where("id = ? AND plant_id = ? AND status = ?", id, p.PlantID, "已审查待批").Updates(map[string]any{"status": "已批复", "approver": actor.Name, "approver_user_id": actor.UserID, "approved_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return rule("项目状态已变化")
		}
		return nil
	})
}
func CreateSeizure(db *gorm.DB, p *PatrolSeizure) error {
	if p == nil || p.PlantID == 0 || strings.TrimSpace(p.CaseNo) == "" || strings.TrimSpace(p.Officer) == "" || !finitePositive(p.SeizedM3) || p.FineAmount < 0 || math.IsNaN(p.FineAmount) || math.IsInf(p.FineAmount, 0) {
		return rule("查扣案件信息无效")
	}
	p.ID = 0
	p.Status = "已查扣"
	p.PaymentVoucher = ""
	p.Reviewer = ""
	p.ReviewerUserID = 0
	p.ClosedAt = nil
	return db.Create(p).Error
}
func MarkPayable(db *gorm.DB, id, plantID uint, ids []uint) error {
	res := httputil.ApplyPlantScope(db.Model(&PatrolSeizure{}), "plant_id", ids).Where("id = ? AND plant_id = ? AND status = ?", id, plantID, "已查扣").Update("status", "待缴款")
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return rule("案件不处于已查扣状态")
	}
	return nil
}
func CloseSeizure(db *gorm.DB, id, plantID uint, ids []uint, actor httputil.Actor, voucher string) error {
	if strings.TrimSpace(voucher) == "" || actor.UserID == 0 || strings.TrimSpace(actor.Name) == "" {
		return rule("结案需填写缴款凭证并绑定复核人")
	}
	seizureGate.Lock()
	defer seizureGate.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var p PatrolSeizure
		if e := httputil.ApplyPlantScope(tx.Model(&PatrolSeizure{}), "plant_id", ids).Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ? AND plant_id = ?", id, plantID).Error; e != nil {
			return e
		}
		if p.Status != "待缴款" {
			return rule("案件不处于待缴款状态")
		}
		if (p.OfficerUserID > 0 && p.OfficerUserID == actor.UserID) || strings.EqualFold(strings.TrimSpace(p.Officer), strings.TrimSpace(actor.Name)) {
			return rule("办案人与复核人必须不同")
		}
		now := time.Now()
		res := httputil.ApplyPlantScope(tx.Model(&PatrolSeizure{}), "plant_id", ids).Where("id = ? AND plant_id = ? AND status = ?", id, plantID, "待缴款").Updates(map[string]any{"status": "已结案", "payment_voucher": strings.TrimSpace(voucher), "reviewer": actor.Name, "reviewer_user_id": actor.UserID, "closed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return rule("案件状态已变化")
		}
		return nil
	})
}
