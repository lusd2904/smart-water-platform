package dataarch

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}

// PolishDemoData 幂等填充政务数据归档留存、司法保全冻结、期满销毁双签及电子存证中文演示数据。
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
		now := time.Now().UTC()
		for i, p := range plants {
			// 1. 留存保护中批次（涉密，5年留存未到期）
			protectedArchAt := now.AddDate(-1, 0, 0)
			protectedRetain := protectedArchAt.AddDate(5, 0, 10)
			protectedSeed := ArchiveBatch{
				PlantID:       p.ID,
				BatchNo:       fmt.Sprintf("DA-BAT-%d-A", p.ID),
				DatasetName:   []string{"2025年度供水SCADA泵站运行遥测归档包", "2025年度管网压力与水厂自控遥测归档包"}[i],
				DataDomain:    DomainSupplySCADA,
				SecLevel:      SecLevelSecret,
				RecordCount:   2480000,
				SizeMB:        1864.50,
				ArchivedAt:    timePtr(protectedArchAt),
				RetainUntil:   timePtr(protectedRetain),
				Status:        BatchStatusProtected,
				Creator:       "数据归档专员周明",
				CreatorUserID: uint(951 + i),
			}
			var protectedBatch ArchiveBatch
			if err := tx.Unscoped().Where("batch_no = ?", protectedSeed.BatchNo).Attrs(protectedSeed).FirstOrCreate(&protectedBatch).Error; err != nil {
				return err
			}

			// 2. 司法保全冻结批次（受控，已到期但被司法保全冻结拦截销毁）+ 生效中冻结单
			frozenArchAt := now.AddDate(-4, 0, 0)
			frozenRetain := frozenArchAt.AddDate(3, 0, 10)
			frozenSeed := ArchiveBatch{
				PlantID:       p.ID,
				BatchNo:       fmt.Sprintf("DA-BAT-%d-B", p.ID),
				DatasetName:   []string{"2022年度出厂水水质CMA检测原始报告包", "2022年度原水与管网末梢水CMA检测归档包"}[i],
				DataDomain:    DomainQualityCMA,
				SecLevel:      SecLevelControlled,
				RecordCount:   42600,
				SizeMB:        612.80,
				ArchivedAt:    timePtr(frozenArchAt),
				RetainUntil:   timePtr(frozenRetain),
				Status:        BatchStatusFrozen,
				Creator:       "数据归档专员周明",
				CreatorUserID: uint(951 + i),
			}
			var frozenBatch ArchiveBatch
			if err := tx.Unscoped().Where("batch_no = ?", frozenSeed.BatchNo).Attrs(frozenSeed).FirstOrCreate(&frozenBatch).Error; err != nil {
				return err
			}

			holdSeed := LegalHold{
				PlantID:      p.ID,
				HoldNo:       fmt.Sprintf("DA-HOLD-%d-A", p.ID),
				BatchID:      frozenBatch.ID,
				CaseNo:       fmt.Sprintf("（2026）水审保字第%03d号", p.ID),
				Reason:       "配合市审计局饮用水水质合规专项抽查，对涉案年度CMA原始记录实施司法保全禁删冻结",
				Status:       HoldStatusActive,
				Issuer:       "法务合规主管陈岚",
				IssuerUserID: uint(961 + i),
				IssuedAt:     timePtr(now.Add(-48 * time.Hour)),
			}
			var hold LegalHold
			if err := tx.Unscoped().Where("hold_no = ?", holdSeed.HoldNo).Attrs(holdSeed).FirstOrCreate(&hold).Error; err != nil {
				return err
			}

			// 3. 已到期且待审批销毁的批次 + 待审批销毁申请单
			pendingArchAt := now.AddDate(-2, -1, 0)
			pendingRetain := pendingArchAt.AddDate(1, 0, 15)
			pendingSeed := ArchiveBatch{
				PlantID:       p.ID,
				BatchNo:       fmt.Sprintf("DA-BAT-%d-C", p.ID),
				DatasetName:   []string{"2024年度市民供水热线工单录音与派单归档包", "2024年度客服热线投诉回访工单归档包"}[i],
				DataDomain:    DomainHotline,
				SecLevel:      SecLevelInternal,
				RecordCount:   185400,
				SizeMB:        945.25,
				ArchivedAt:    timePtr(pendingArchAt),
				RetainUntil:   timePtr(pendingRetain),
				Status:        BatchStatusPendingDestroy,
				Creator:       "数据归档专员周明",
				CreatorUserID: uint(951 + i),
			}
			var pendingBatch ArchiveBatch
			if err := tx.Unscoped().Where("batch_no = ?", pendingSeed.BatchNo).Attrs(pendingSeed).FirstOrCreate(&pendingBatch).Error; err != nil {
				return err
			}

			pendingReqSeed := DestroyRequest{
				PlantID:       p.ID,
				ReqNo:         fmt.Sprintf("DA-REQ-%d-A", p.ID),
				BatchID:       pendingBatch.ID,
				Method:        MethodCryptoErase,
				Reason:        "内部级热线工单留存满 365 天且无司法保全冻结，按年度数据清理计划申请密码擦除销毁",
				Status:        DestroyStatusPending,
				Creator:       "数据归档专员周明",
				CreatorUserID: uint(951 + i),
			}
			var pendingReq DestroyRequest
			if err := tx.Unscoped().Where("req_no = ?", pendingReqSeed.ReqNo).Attrs(pendingReqSeed).FirstOrCreate(&pendingReq).Error; err != nil {
				return err
			}

			// 4. 已完成双签销毁的批次 + 已核准销毁申请 + 唯一销毁电子存证
			doneArchAt := now.AddDate(-3, -2, 0)
			doneRetain := doneArchAt.AddDate(1, 0, 10)
			doneSeed := ArchiveBatch{
				PlantID:       p.ID,
				BatchNo:       fmt.Sprintf("DA-BAT-%d-D", p.ID),
				DatasetName:   []string{"2023年度政务统计报送临时汇总副本包", "2023年度水务财务对账临时中间账表归档包"}[i],
				DataDomain:    []string{DomainGovReport, DomainFinanceBill}[i],
				SecLevel:      SecLevelInternal,
				RecordCount:   96200,
				SizeMB:        318.60,
				ArchivedAt:    timePtr(doneArchAt),
				RetainUntil:   timePtr(doneRetain),
				Status:        BatchStatusDestroyed,
				Creator:       "数据归档专员周明",
				CreatorUserID: uint(951 + i),
			}
			var doneBatch ArchiveBatch
			if err := tx.Unscoped().Where("batch_no = ?", doneSeed.BatchNo).Attrs(doneSeed).FirstOrCreate(&doneBatch).Error; err != nil {
				return err
			}

			approvedAt := now.Add(-12 * time.Hour)
			doneReqSeed := DestroyRequest{
				PlantID:        p.ID,
				ReqNo:          fmt.Sprintf("DA-REQ-%d-B", p.ID),
				BatchID:        doneBatch.ID,
				Method:         MethodOverwrite,
				Reason:         "留存期届满且已完成上级政务平台归集核验，执行受控覆写销毁",
				Status:         DestroyStatusApproved,
				Creator:        "数据归档专员周明",
				CreatorUserID:  uint(951 + i),
				Approver:       "数据安全主管徐敏",
				ApproverUserID: uint(971 + i),
				ApprovedAt:     timePtr(approvedAt),
				ReviewNote:     "已复核留存期届满且无在途司法保全，同意按受控覆写标准销毁并签发电子存证",
			}
			var doneReq DestroyRequest
			if err := tx.Unscoped().Where("req_no = ?", doneReqSeed.ReqNo).Attrs(doneReqSeed).FirstOrCreate(&doneReq).Error; err != nil {
				return err
			}

			certNo := fmt.Sprintf("DA-CERT-%d-DEMO", p.ID)
			certSeed := DestroyCert{
				PlantID:      p.ID,
				CertNo:       certNo,
				BatchID:      doneBatch.ID,
				ReqID:        doneReq.ID,
				BatchNo:      doneBatch.BatchNo,
				Method:       doneReq.Method,
				DigestSHA256: computeDestroyDigest(doneBatch, doneReq, certNo, doneReq.Approver, approvedAt),
				IssuedAt:     timePtr(approvedAt),
				Issuer:       doneReq.Approver,
				IssuerUserID: doneReq.ApproverUserID,
			}
			var cert DestroyCert
			if err := tx.Unscoped().Where("cert_no = ?", certSeed.CertNo).Attrs(certSeed).FirstOrCreate(&cert).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
