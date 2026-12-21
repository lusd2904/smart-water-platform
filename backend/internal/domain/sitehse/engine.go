package sitehse

import (
	"encoding/json"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"time"
)

var Elements = []string{"目标职责", "制度化管理", "教育培训", "现场管理", "安全风险管控及隐患排查治理", "应急管理", "事故管理", "持续改进"}

func invalid(s string) error { return requestError{400, s} }
func finite(v float64) bool  { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func score(raw string) (float64, error) {
	var xs []float64
	if json.Unmarshal([]byte(raw), &xs) != nil || len(xs) != 8 {
		return 0, invalid("必须提交八大核心要素得分，每项满分12.5分")
	}
	var n float64
	for _, v := range xs {
		if !finite(v) || v < 0 || v > 12.5 {
			return 0, invalid("要素得分须在0至12.5分之间")
		}
		n += v
	}
	return httputil.Round2(n), nil
}
func lock(db *gorm.DB) *gorm.DB { return db.Clauses(clause.Locking{Strength: "UPDATE"}) }
func projectAction(db *gorm.DB, p *Project, action string, in actionInput) error {
	now := time.Now()
	switch action {
	case "approve":
		if p.Status != "待论证" {
			return invalid("仅待论证工程可审签")
		}
		if strings.TrimSpace(in.Expert) == "" || strings.TrimSpace(in.Opinion) == "" || strings.TrimSpace(in.ApprovalDoc) == "" {
			return invalid("请填写专家、论证意见和通过审签文件编号")
		}
		p.Expert, p.Opinion, p.ApprovalDoc = in.Expert, in.Opinion, in.ApprovalDoc
		p.Status = "已审签"
	case "start":
		if p.ApprovalDoc == "" || p.Status != "已审签" {
			return invalid("专项方案未经专家论证通过，禁止开工")
		}
		p.Status = "施工中"
	case "rectify":
		if p.Status != "停工整改" || strings.TrimSpace(in.Note) == "" {
			return invalid("停工整改须登记整改措施")
		}
		p.Rectification = in.Note
		p.RectifiedAt = &now
		p.RetestedAt = nil
	case "resume":
		if p.Status != "停工整改" || p.ApprovalDoc == "" || p.RectifiedAt == nil || p.RetestedAt == nil || p.RetestedAt.Before(*p.RectifiedAt) {
			return invalid("未整改并复测合格，禁止复工")
		}
		p.Status = "施工中"
	default:
		return invalid("无效工程操作")
	}
	return db.Save(p).Error
}
func recordReading(db *gorm.DB, p *Project, r *Reading) error {
	if p.Status != "施工中" && p.Status != "停工整改" {
		return invalid("仅施工中或停工整改工程可录入监测")
	}
	if !finite(r.Displacement) || !finite(r.Settlement) || !finite(r.Water) || r.Displacement < 0 || r.Settlement < 0 || r.Water < 0 {
		return invalid("监测值须为非负有限数值")
	}
	r.ID = 0
	r.PlantID = p.PlantID
	r.ProjectID = p.ID
	r.MeasuredAt = time.Now()
	r.Exceeded = r.Displacement > p.DisplacementLimit || r.Settlement > p.SettlementLimit || r.Water > p.WaterLimit
	if r.Exceeded {
		p.Status = "停工整改"
		p.RectifiedAt = nil
		p.RetestedAt = nil
		p.Rectification = ""
	} else if r.Retest {
		if p.Status != "停工整改" || p.RectifiedAt == nil {
			return invalid("请先完成整改再进行复测")
		}
		p.RetestedAt = &r.MeasuredAt
	}
	if err := db.Create(r).Error; err != nil {
		return err
	}
	return db.Save(p).Error
}
func refreshAssessment(db *gorm.DB, a *Assessment) error {
	base, err := score(a.ScoresJSON)
	if err != nil {
		return err
	}
	var issues []Issue
	if err = db.Where("assessment_id = ?", a.ID).Find(&issues).Error; err != nil {
		return err
	}
	for _, x := range issues {
		base -= x.Deduction
	}
	a.Score = httputil.Round2(math.Max(0, base))
	return db.Save(a).Error
}
func reviewGate(db *gorm.DB, a *Assessment) error {
	if err := refreshAssessment(db, a); err != nil {
		return err
	}
	var n int64
	// 一票否决按厂站整体检查，防止新建自评绕过尚未销号的否决项。
	if err := db.Model(&Issue{}).Where("plant_id = ? AND veto = ? AND status <> ?", a.PlantID, true, "已销号").Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return invalid("存在未销号一票否决项，禁止申报一级达标评审")
	}
	if a.Score < 90 {
		return invalid("自评得分不足90分，禁止申报一级评审")
	}
	if err := db.Model(&Issue{}).Where("assessment_id = ? AND status <> ?", a.ID, "已销号").Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return invalid("扣分项未完成整改闭环，禁止申报")
	}
	return nil
}
