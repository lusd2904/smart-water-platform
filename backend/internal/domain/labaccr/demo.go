package labaccr

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入 CMA/CNAS 实验室认可、盲样锁证、方法偏离与恢复签发全中文演示数据。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		now := time.Now()
		for i, p := range plants {
			idx := i + 1
			// 1. 处于“盲样暂停签发”状态的认可项目（含不满意暂停盲样 + 暂停后满意复测盲样 + 待双签恢复申请）
			suspCode := fmt.Sprintf("LA-CMA-%02dA", idx)
			suspScopeSeed := AccrScope{
				PlantID:   p.ID,
				ScopeCode: suspCode,
				ItemName:  []string{"化学需氧量（CODcr）", "总磷（TP）"}[i],
				MethodStd: []string{"HJ 828-2017 重铬酸盐法", "GB 11893-89 钼酸铵分光光度法"}[i],
				Status:    ScopeStatusSuspended,
			}
			var suspScope AccrScope
			if err := tx.Unscoped().Where("plant_id = ? AND scope_code = ?", p.ID, suspCode).Attrs(suspScopeSeed).FirstOrCreate(&suspScope).Error; err != nil {
				return err
			}

			failAt := now.Add(-48 * time.Hour)
			failTestNo := fmt.Sprintf("BT-FAIL-%02d", idx)
			failTestSeed := BlindTest{
				PlantID:      p.ID,
				ScopeID:      suspScope.ID,
				TestNo:       failTestNo,
				ZScore:       []float64{3.42, -3.18}[i],
				Verdict:      VerdictUnsatisfactory,
				TestedAt:     &failAt,
				Tester:       []string{"化验员周岚", "化验员陈默"}[i],
				TesterUserID: uint(7810 + idx),
			}
			var failTest BlindTest
			if err := tx.Unscoped().Where("plant_id = ? AND test_no = ?", p.ID, failTestNo).Attrs(failTestSeed).FirstOrCreate(&failTest).Error; err != nil {
				return err
			}

			if suspScope.LastSuspendID == 0 || suspScope.LastSuspendAt == nil {
				if err := tx.Unscoped().Model(&AccrScope{}).
					Where("id = ? AND plant_id = ?", suspScope.ID, p.ID).
					Updates(map[string]any{
						"last_suspend_id": failTest.ID,
						"last_suspend_at": failTest.TestedAt,
					}).Error; err != nil {
					return err
				}
			}

			retestAt := now.Add(-6 * time.Hour)
			retestNo := fmt.Sprintf("BT-RETEST-%02d", idx)
			retestSeed := BlindTest{
				PlantID:      p.ID,
				ScopeID:      suspScope.ID,
				TestNo:       retestNo,
				ZScore:       []float64{0.64, -0.45}[i],
				Verdict:      VerdictSatisfactory,
				TestedAt:     &retestAt,
				Tester:       []string{"质控复测员沈洁", "质控复测员韩宇"}[i],
				TesterUserID: uint(7820 + idx),
			}
			var retest BlindTest
			if err := tx.Unscoped().Where("plant_id = ? AND test_no = ?", p.ID, retestNo).Attrs(retestSeed).FirstOrCreate(&retest).Error; err != nil {
				return err
			}

			resumeNo := fmt.Sprintf("RS-ACCR-%02d", idx)
			resumeSeed := ResumeRequest{
				PlantID:         p.ID,
				ScopeID:         suspScope.ID,
				ResumeNo:        resumeNo,
				RectifyDesc:     []string{"已完成消解仪温控核查与标准曲线重绘，复测盲样Z值为0.64（满意）", "已更换过期钼酸铵显色剂并重新标定，复测盲样Z值为-0.45（满意）"}[i],
				Applicant:       []string{"技术主管许峰", "技术主管唐静"}[i],
				ApplicantUserID: uint(7830 + idx),
				Status:          ResumeStatusPending,
			}
			var resume ResumeRequest
			if err := tx.Unscoped().Where("plant_id = ? AND resume_no = ?", p.ID, resumeNo).Attrs(resumeSeed).FirstOrCreate(&resume).Error; err != nil {
				return err
			}

			// 2. 处于“认可有效”状态的认可项目（含满意盲样 + 待批准方法偏离申请）
			validCode := fmt.Sprintf("LA-CMA-%02dB", idx)
			validScopeSeed := AccrScope{
				PlantID:   p.ID,
				ScopeCode: validCode,
				ItemName:  []string{"氨氮（NH3-N）", "总氮（TN）"}[i],
				MethodStd: []string{"HJ 535-2009 纳氏试剂分光光度法", "HJ 636-2012 碱性过硫酸钾消解紫外分光光度法"}[i],
				Status:    ScopeStatusValid,
			}
			var validScope AccrScope
			if err := tx.Unscoped().Where("plant_id = ? AND scope_code = ?", p.ID, validCode).Attrs(validScopeSeed).FirstOrCreate(&validScope).Error; err != nil {
				return err
			}

			okAt := now.Add(-24 * time.Hour)
			okTestNo := fmt.Sprintf("BT-OK-%02d", idx)
			okTestSeed := BlindTest{
				PlantID:      p.ID,
				ScopeID:      validScope.ID,
				TestNo:       okTestNo,
				ZScore:       []float64{-0.52, 1.15}[i],
				Verdict:      VerdictSatisfactory,
				TestedAt:     &okAt,
				Tester:       []string{"化验员陆宁", "化验员宋清"}[i],
				TesterUserID: uint(7840 + idx),
			}
			var okTest BlindTest
			if err := tx.Unscoped().Where("plant_id = ? AND test_no = ?", p.ID, okTestNo).Attrs(okTestSeed).FirstOrCreate(&okTest).Error; err != nil {
				return err
			}

			devNo := fmt.Sprintf("MD-DEV-%02d", idx)
			devSeed := MethodDeviation{
				PlantID:        p.ID,
				ScopeID:        validScope.ID,
				DevNo:          devNo,
				Reason:         []string{"原批次酒石酸钾钠临近效期，需临时切换经核验的备用分析纯批次", "高压灭菌锅例行年检期间临时启用备用同型号消解灭菌釜"}[i],
				TempMeasure:    []string{"每批同步加测2组空白与有证标准物质质控样，回收率控制在95%~105%", "全程记录升温曲线并同步做双平行样与加标回收核查"}[i],
				Proposer:       []string{"化验班长赵衡", "化验班长魏敏"}[i],
				ProposerUserID: uint(7850 + idx),
				Status:         DeviationStatusPending,
			}
			var dev MethodDeviation
			if err := tx.Unscoped().Where("plant_id = ? AND dev_no = ?", p.ID, devNo).Attrs(devSeed).FirstOrCreate(&dev).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
