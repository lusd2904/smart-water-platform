package sitehse

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&Project{}, &Reading{}, &Environment{}, &Assessment{}, &Issue{}, &Review{})
}

// PolishDemoData 按表独立幂等，厂站来自真实档案；没有厂站时不写演示业务记录。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		pick := func(i int) uint { return ids[i%len(ids)] }
		seed := func(model any, rows any) error {
			var n int64
			if err := tx.Model(model).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return tx.Create(rows).Error
			}
			return nil
		}
		ps := []Project{
			{PlantID: pick(0), Name: "北区污水厂二期深基坑支护", Kind: "深基坑", Status: "已审签", Expert: "张建国", Opinion: "支护计算及应急预案论证通过", ApprovalDoc: "专审〔2026〕018号", DisplacementLimit: 20, SettlementLimit: 15, WaterLimit: 3},
			{PlantID: pick(1), Name: "东区净水车间高支模", Kind: "高支模", Status: "待论证", DisplacementLimit: 10, SettlementLimit: 8, WaterLimit: 2},
			{PlantID: pick(2), Name: "南区泵房主机起重吊装", Kind: "起重吊装", Status: "停工整改", Expert: "李海", Opinion: "吊装专项方案论证通过", ApprovalDoc: "专审〔2026〕021号", DisplacementLimit: 12, SettlementLimit: 8, WaterLimit: 2},
		}
		if err := seed(&Project{}, &ps); err != nil {
			return err
		}
		var projects []Project
		if err := tx.Order("id").Limit(3).Find(&projects).Error; err != nil {
			return err
		}
		rs := []Reading{}
		for i := 0; i < 3; i++ {
			p := projects[i%len(projects)]
			rs = append(rs, Reading{PlantID: p.PlantID, ProjectID: p.ID, Displacement: []float64{3, 8, 30}[i], Settlement: 2, Water: 1, Exceeded: i == 2, MeasuredAt: time.Now().Add(time.Duration(i-3) * time.Hour)})
		}
		if err := seed(&Reading{}, &rs); err != nil {
			return err
		}
		es := []Environment{
			{PlantID: pick(0), Location: "北区土方作业点", PM10: 188, Noise: 72, PM10Limit: 150, NoiseLimit: 70, SprayOrder: "超标联动：下达喷淋降尘指令并通知现场降噪", Status: "已联动"},
			{PlantID: pick(1), Location: "东区施工大门", PM10: 68, Noise: 58, PM10Limit: 150, NoiseLimit: 70, Status: "正常"},
			{PlantID: pick(2), Location: "南区吊装作业区", PM10: 98, Noise: 75, PM10Limit: 150, NoiseLimit: 70, SprayOrder: "噪声超标联动喷淋降尘并通知降噪", Status: "已联动"},
		}
		if err := seed(&Environment{}, &es); err != nil {
			return err
		}
		raw, _ := json.Marshal([]float64{12, 12, 12, 12, 12, 12, 12, 12})
		as := []Assessment{}
		for i := 0; i < 3; i++ {
			as = append(as, Assessment{PlantID: pick(i), Year: 2026, Evaluator: []string{"王敏", "周宁", "李海"}[i], ScoresJSON: string(raw), Score: []float64{94, 96, 95}[i], Status: []string{"整改中", "已申报", "自评中"}[i]})
		}
		if err := seed(&Assessment{}, &as); err != nil {
			return err
		}
		var assessments []Assessment
		if err := tx.Order("id").Limit(3).Find(&assessments).Error; err != nil {
			return err
		}
		is := []Issue{}
		for i := 0; i < 3; i++ {
			a := assessments[i%len(assessments)]
			is = append(is, Issue{PlantID: a.PlantID, AssessmentID: a.ID, Element: i, Description: []string{"重大隐患治理验收资料未完成", "安全制度修订记录归档", "新进人员培训台账签字缺失"}[i], Deduction: float64(2 - i%2), Veto: i == 0, Owner: "安全管理部王敏", Status: []string{"待整改", "已销号", "待整改"}[i], Remedy: []string{"", "已补齐制度归档资料", ""}[i], Verifier: []string{"", "周宁", ""}[i]})
		}
		if err := seed(&Issue{}, &is); err != nil {
			return err
		}
		reviews := []Review{}
		for i := 0; i < 3; i++ {
			a := assessments[i%len(assessments)]
			reviews = append(reviews, Review{PlantID: a.PlantID, AssessmentID: a.ID, Year: 2023 + i, Score: float64(91 + i), Reviewer: "集团安全总监周宁", Conclusion: fmt.Sprintf("%d年度复评：%s", 2023+i, []string{"持续达标，强化风险管控", "制度资料通过核验", "现场隐患须持续整改"}[i]), Status: []string{"持续达标", "持续达标", "整改跟踪"}[i]})
		}
		return seed(&Review{}, &reviews)
	})
}
