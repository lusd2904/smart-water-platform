package dataexport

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

// PolishDemoData 幂等填充政务涉敏数据导出水印门禁、下载配额、外泄熔断与解封双签演示数据。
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
		now := time.Now().UTC().Truncate(time.Second)

		for i, p := range plants {
			// 1. 开放审批中的「核心」级水厂SCADA数据集 + 1 条已核准可下导出单 + 1 条待审批导出单
			dsScadaSeed := ExportDataset{
				PlantID:          p.ID,
				DatasetCode:      fmt.Sprintf("DE-DS-%d-A", p.ID),
				DatasetName:      "水厂SCADA核心工艺参数与加药控制日归档",
				DomainName:       DomainSCADA,
				SecLevel:         SecLevelCore,
				MaxRowsPerExport: 50000,
				RequireWatermark: true,
				Status:           DatasetStatusOpen,
				Creator:          "数据资产管理员周岚",
				CreatorUserID:    uint(8601 + i*10),
			}
			var dsScada ExportDataset
			if err := tx.Unscoped().Where("dataset_code = ?", dsScadaSeed.DatasetCode).Attrs(dsScadaSeed).FirstOrCreate(&dsScada).Error; err != nil {
				return err
			}

			ordApprovedSeed := ExportOrder{
				PlantID:        p.ID,
				OrderNo:        fmt.Sprintf("DE-ORD-%d-A", p.ID),
				DatasetID:      dsScada.ID,
				TargetOrg:      "市水务局运行监管处",
				RowCount:       12000,
				MaskVerified:   true,
				WatermarkCode:  fmt.Sprintf("WM-GOV-%d-SCADA01", p.ID),
				MaxDownloads:   3,
				UsedDownloads:  1,
				ExpireAt:       timePtr(now.Add(48 * time.Hour)),
				Status:         OrderStatusApproved,
				Creator:        "数据运营专员陈峰",
				CreatorUserID:  uint(8602 + i*10),
				Approver:       "数据安全主管林涛",
				ApproverUserID: uint(8603 + i*10),
				ApprovedAt:     timePtr(now.Add(-4 * time.Hour)),
				ReviewNote:     "已核验SCADA工控点位脱敏规则及暗水印编码，准予限次下载",
			}
			var ordApproved ExportOrder
			if err := tx.Unscoped().Where("order_no = ?", ordApprovedSeed.OrderNo).Attrs(ordApprovedSeed).FirstOrCreate(&ordApproved).Error; err != nil {
				return err
			}

			ordPendingSeed := ExportOrder{
				PlantID:       p.ID,
				OrderNo:       fmt.Sprintf("DE-ORD-%d-B", p.ID),
				DatasetID:     dsScada.ID,
				TargetOrg:     "市应急管理局值班室",
				RowCount:      8500,
				MaskVerified:  true,
				WatermarkCode: fmt.Sprintf("WM-GOV-%d-SCADA02", p.ID),
				MaxDownloads:  2,
				UsedDownloads: 0,
				ExpireAt:      timePtr(now.Add(72 * time.Hour)),
				Status:        OrderStatusPending,
				Creator:       "数据运营专员陈峰",
				CreatorUserID: uint(8602 + i*10),
			}
			var ordPending ExportOrder
			if err := tx.Unscoped().Where("order_no = ?", ordPendingSeed.OrderNo).Attrs(ordPendingSeed).FirstOrCreate(&ordPending).Error; err != nil {
				return err
			}

			// 2. 开放审批中的「一般」级流域监测数据集 + 1 条次数耗尽导出单
			dsBasinSeed := ExportDataset{
				PlantID:          p.ID,
				DatasetCode:      fmt.Sprintf("DE-DS-%d-B", p.ID),
				DatasetName:      "流域断面水质常规监测月报明细",
				DomainName:       DomainBasin,
				SecLevel:         SecLevelNormal,
				MaxRowsPerExport: 100000,
				RequireWatermark: false,
				Status:           DatasetStatusOpen,
				Creator:          "数据资产管理员周岚",
				CreatorUserID:    uint(8601 + i*10),
			}
			var dsBasin ExportDataset
			if err := tx.Unscoped().Where("dataset_code = ?", dsBasinSeed.DatasetCode).Attrs(dsBasinSeed).FirstOrCreate(&dsBasin).Error; err != nil {
				return err
			}

			ordExhaustedSeed := ExportOrder{
				PlantID:        p.ID,
				OrderNo:        fmt.Sprintf("DE-ORD-%d-C", p.ID),
				DatasetID:      dsBasin.ID,
				TargetOrg:      "市生态环境局水科",
				RowCount:       24000,
				MaskVerified:   false,
				WatermarkCode:  "",
				MaxDownloads:   2,
				UsedDownloads:  2,
				ExpireAt:       timePtr(now.Add(24 * time.Hour)),
				Status:         OrderStatusExhausted,
				Creator:        "数据运营专员陈峰",
				CreatorUserID:  uint(8602 + i*10),
				Approver:       "数据安全主管林涛",
				ApproverUserID: uint(8603 + i*10),
				ApprovedAt:     timePtr(now.Add(-12 * time.Hour)),
				ReviewNote:     "常规公开监测数据核准导出",
			}
			var ordExhausted ExportOrder
			if err := tx.Unscoped().Where("order_no = ?", ordExhaustedSeed.OrderNo).Attrs(ordExhaustedSeed).FirstOrCreate(&ordExhausted).Error; err != nil {
				return err
			}

			// 3. 安全熔断禁出的「重要」级营销户表数据集 + 已吊销导出单 + 已闭环严重外泄事件 + 待审批解封单
			lockAtC := now.Add(-6 * time.Hour)
			dsMktFrozenSeed := ExportDataset{
				PlantID:          p.ID,
				DatasetCode:      fmt.Sprintf("DE-DS-%d-C", p.ID),
				DatasetName:      "营销户表居民用水档案与欠费明细库",
				DomainName:       DomainMarketing,
				SecLevel:         SecLevelImportant,
				MaxRowsPerExport: 30000,
				RequireWatermark: true,
				Status:           DatasetStatusFrozen,
				LastLockAt:       timePtr(lockAtC),
				LastLocker:       "安全溯源专员孙敏",
				LastLockerUserID: uint(8604 + i*10),
				Creator:          "数据资产管理员周岚",
				CreatorUserID:    uint(8601 + i*10),
			}
			var dsMktFrozen ExportDataset
			if err := tx.Unscoped().Where("dataset_code = ?", dsMktFrozenSeed.DatasetCode).Attrs(dsMktFrozenSeed).FirstOrCreate(&dsMktFrozen).Error; err != nil {
				return err
			}

			ordRevokedSeed := ExportOrder{
				PlantID:        p.ID,
				OrderNo:        fmt.Sprintf("DE-ORD-%d-D", p.ID),
				DatasetID:      dsMktFrozen.ID,
				TargetOrg:      "区政务服务数据局",
				RowCount:       15000,
				MaskVerified:   true,
				WatermarkCode:  fmt.Sprintf("WM-GOV-%d-MKT01", p.ID),
				MaxDownloads:   3,
				UsedDownloads:  1,
				ExpireAt:       timePtr(now.Add(24 * time.Hour)),
				Status:         OrderStatusRevoked,
				Creator:        "数据运营专员陈峰",
				CreatorUserID:  uint(8602 + i*10),
				Approver:       "数据安全主管林涛",
				ApproverUserID: uint(8603 + i*10),
				ApprovedAt:     timePtr(now.Add(-10 * time.Hour)),
				ReviewNote:     "外泄事件触发自动吊销",
			}
			var ordRevoked ExportOrder
			if err := tx.Unscoped().Where("order_no = ?", ordRevokedSeed.OrderNo).Attrs(ordRevokedSeed).FirstOrCreate(&ordRevoked).Error; err != nil {
				return err
			}

			incClosedSeed := LeakIncident{
				PlantID:        p.ID,
				IncidentNo:     fmt.Sprintf("DE-INC-%d-A", p.ID),
				DatasetID:      dsMktFrozen.ID,
				OrderID:        ordRevoked.ID,
				Severity:       SeverityMajor,
				EvidenceDesc:   "第三方协作群截图中检出隐形水印编码，确认存在非授权转发行为并立即触发熔断吊销",
				DetectedAt:     timePtr(lockAtC),
				Status:         IncidentStatusClosed,
				Reporter:       "安全溯源专员孙敏",
				ReporterUserID: uint(8604 + i*10),
				Closer:         "数据安全主管林涛",
				CloserUserID:   uint(8603 + i*10),
				ClosedAt:       timePtr(now.Add(-2 * time.Hour)),
				CloseNote:      "已收回外泄副本并完成接收方终端清理与问责通报，水印链路审计闭环",
			}
			var incClosed LeakIncident
			if err := tx.Unscoped().Where("incident_no = ?", incClosedSeed.IncidentNo).Attrs(incClosedSeed).FirstOrCreate(&incClosed).Error; err != nil {
				return err
			}
			if dsMktFrozen.LastLockID == 0 {
				if err := tx.Unscoped().Model(&ExportDataset{}).Where("id = ?", dsMktFrozen.ID).Update("last_lock_id", incClosed.ID).Error; err != nil {
					return err
				}
			}

			unfreezePendingSeed := DatasetUnfreezeReq{
				PlantID:       p.ID,
				ReqNo:         fmt.Sprintf("DE-UNF-%d-A", p.ID),
				DatasetID:     dsMktFrozen.ID,
				AuditNote:     "已升级户表脱敏策略（隐藏门牌号与手机中段）并完成安全基线复检，申请三方异人双签解封",
				Status:        UnfreezeStatusPending,
				Creator:       "数据运营专员陈峰",
				CreatorUserID: uint(8602 + i*10),
			}
			var unfreezePending DatasetUnfreezeReq
			if err := tx.Unscoped().Where("req_no = ?", unfreezePendingSeed.ReqNo).Attrs(unfreezePendingSeed).FirstOrCreate(&unfreezePending).Error; err != nil {
				return err
			}

			// 4. 安全熔断禁出的「核心」级财务票据数据集 + 1 条待处置严重外泄事件（未闭环拦截解封示范）
			lockAtD := now.Add(-1 * time.Hour)
			dsFinFrozenSeed := ExportDataset{
				PlantID:          p.ID,
				DatasetCode:      fmt.Sprintf("DE-DS-%d-D", p.ID),
				DatasetName:      "财务数电票据与财政专户对账底表",
				DomainName:       DomainFinance,
				SecLevel:         SecLevelCore,
				MaxRowsPerExport: 10000,
				RequireWatermark: true,
				Status:           DatasetStatusFrozen,
				LastLockAt:       timePtr(lockAtD),
				LastLocker:       "安全溯源专员孙敏",
				LastLockerUserID: uint(8604 + i*10),
				Creator:          "数据资产管理员周岚",
				CreatorUserID:    uint(8601 + i*10),
			}
			var dsFinFrozen ExportDataset
			if err := tx.Unscoped().Where("dataset_code = ?", dsFinFrozenSeed.DatasetCode).Attrs(dsFinFrozenSeed).FirstOrCreate(&dsFinFrozen).Error; err != nil {
				return err
			}

			incOpenSeed := LeakIncident{
				PlantID:        p.ID,
				IncidentNo:     fmt.Sprintf("DE-INC-%d-B", p.ID),
				DatasetID:      dsFinFrozen.ID,
				Severity:       SeverityMajor,
				EvidenceDesc:   "外发终端审计告警发现财务票据明细离线拷贝企图，系统已自动熔断禁出等待溯源处置",
				DetectedAt:     timePtr(lockAtD),
				Status:         IncidentStatusPending,
				Reporter:       "安全溯源专员孙敏",
				ReporterUserID: uint(8604 + i*10),
			}
			var incOpen LeakIncident
			if err := tx.Unscoped().Where("incident_no = ?", incOpenSeed.IncidentNo).Attrs(incOpenSeed).FirstOrCreate(&incOpen).Error; err != nil {
				return err
			}
			if dsFinFrozen.LastLockID == 0 {
				if err := tx.Unscoped().Model(&ExportDataset{}).Where("id = ?", dsFinFrozen.ID).Update("last_lock_id", incOpen.ID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
