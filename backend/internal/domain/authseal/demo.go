package authseal

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入集团电子签章双人保管、用印双签授权、核定用印流水与审计冻结全中文样例数据。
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
	var plants []model.Plant
	if err := db.Order("id").Limit(2).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}

	now := time.Now().UTC().Truncate(time.Second)
	approvedAt := now.Add(-12 * time.Hour)
	usedAt := now.Add(-6 * time.Hour)
	occurredAt := now.Add(-3 * time.Hour)

	activeSealNames := []string{"水务集团第一水厂合同专用章", "水务集团第二水厂电子签章"}
	frozenSealNames := []string{"水务集团第一水厂财务专用章", "水务集团第二水厂行政公章"}
	docTitlesApproved := []string{"2026年度净水药剂集中采购补充协议", "二期泵房变频机组运维维保合同"}
	docTitlesPending := []string{"供水管网漏损改造工程竣工结算会签单", "智慧水务表具年度检定服务委托书"}
	freezeDetails := []string{
		"审计抽查发现夜间财务用印台账缺少保管人B现场复核记录，已立即执行审计冻结待整改。",
		"视频巡检发现空白介绍信未登记用印流水擅自加盖公章，已封存印模并启动合规核查。",
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			// 1. 在管正常印章（双人保管）
			sealActiveCode := "AS-SEAL-" + tag + "-01"
			var sealActive OrgSeal
			if err := tx.Unscoped().
				Where("seal_code = ?", sealActiveCode).
				Attrs(OrgSeal{
					PlantID:    p.ID,
					SealCode:   sealActiveCode,
					SealName:   activeSealNames[i%len(activeSealNames)],
					SealType:   []string{SealTypeContract, SealTypeEsign}[i%2],
					CustodianA: []string{"陈立明", "周婉清"}[i%2],
					CustodianB: []string{"林志远", "赵海峰"}[i%2],
					Status:     SealStatusActive,
				}).
				FirstOrCreate(&sealActive).Error; err != nil {
				return err
			}

			// 2. 审计冻结印章（存在待整改冻结记录）
			sealFrozenCode := "AS-SEAL-" + tag + "-02"
			var sealFrozen OrgSeal
			if err := tx.Unscoped().
				Where("seal_code = ?", sealFrozenCode).
				Attrs(OrgSeal{
					PlantID:    p.ID,
					SealCode:   sealFrozenCode,
					SealName:   frozenSealNames[i%len(frozenSealNames)],
					SealType:   []string{SealTypeFinance, SealTypeOfficial}[i%2],
					CustodianA: []string{"王丽华", "孙建军"}[i%2],
					CustodianB: []string{"吴晓东", "郑佳琪"}[i%2],
					Status:     SealStatusFrozen,
				}).
				FirstOrCreate(&sealFrozen).Error; err != nil {
				return err
			}

			// 3. 已双签授权单（核定5次，已用2次，剩余3次）
			grantApprovedNo := "AS-GRANT-" + tag + "-01"
			var grantApproved SealAuthGrant
			if err := tx.Unscoped().
				Where("grant_no = ?", grantApprovedNo).
				Attrs(SealAuthGrant{
					PlantID:         p.ID,
					SealID:          sealActive.ID,
					GrantNo:         grantApprovedNo,
					DocTitle:        docTitlesApproved[i%len(docTitlesApproved)],
					MaxUses:         5,
					RemainingUses:   3,
					Applicant:       "采购专员刘洋",
					ApplicantUserID: uint(8101 + i*10),
					Approver:        "法务总监张敏",
					ApproverUserID:  uint(8102 + i*10),
					Status:          GrantStatusApproved,
					ApprovedAt:      timePtr(approvedAt),
				}).
				FirstOrCreate(&grantApproved).Error; err != nil {
				return err
			}

			// 4. 待双签授权单（便于演示异人双签授权）
			grantPendingNo := "AS-GRANT-" + tag + "-02"
			var grantPending SealAuthGrant
			if err := tx.Unscoped().
				Where("grant_no = ?", grantPendingNo).
				Attrs(SealAuthGrant{
					PlantID:         p.ID,
					SealID:          sealActive.ID,
					GrantNo:         grantPendingNo,
					DocTitle:        docTitlesPending[i%len(docTitlesPending)],
					MaxUses:         3,
					RemainingUses:   3,
					Applicant:       "工程经办李强",
					ApplicantUserID: uint(8103 + i*10),
					Status:          GrantStatusPending,
				}).
				FirstOrCreate(&grantPending).Error; err != nil {
				return err
			}

			// 5. 核定用印流水（对应已授权单扣减2次）
			useLogNo := "AS-USE-" + tag + "-01"
			var useLog SealUseLog
			if err := tx.Unscoped().
				Where("log_no = ?", useLogNo).
				Attrs(SealUseLog{
					PlantID:        p.ID,
					SealID:         sealActive.ID,
					GrantID:        grantApproved.ID,
					LogNo:          useLogNo,
					UseCount:       2,
					DocHash:        fmt.Sprintf("SHA256:T81AS%s202604019F8E7D6C5B4A3210", tag),
					UsedAt:         timePtr(usedAt),
					Operator:       "印章监印员陈立明",
					OperatorUserID: uint(8104 + i*10),
				}).
				FirstOrCreate(&useLog).Error; err != nil {
				return err
			}

			// 6. 越权/合规审计冻结记录（待整改，便于演示异人解封）
			freezeNo := "AS-FRZ-" + tag + "-01"
			var freeze SealAuditFreeze
			if err := tx.Unscoped().
				Where("freeze_no = ?", freezeNo).
				Attrs(SealAuditFreeze{
					PlantID:        p.ID,
					SealID:         sealFrozen.ID,
					FreezeNo:       freezeNo,
					IssueType:      []string{IssueTypeDualMissing, IssueTypeBlankPage}[i%2],
					Detail:         freezeDetails[i%len(freezeDetails)],
					OccurredAt:     timePtr(occurredAt),
					Reporter:       "内控审计员黄婷",
					ReporterUserID: uint(8105 + i*10),
					Status:         FreezeStatusPending,
				}).
				FirstOrCreate(&freeze).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
