package privgrant

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入政企水务核心系统特权账号限时提权、越权熔断与解封双签全中文样例数据。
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
	approvedAt := now.Add(-2 * time.Hour)
	expireAt := now.Add(6 * time.Hour)
	detectedAt := now.Add(-4 * time.Hour)
	closedAt := now.Add(-1 * time.Hour)

	openRoleNames := []string{"SCADA总控核心联锁特权席位", "政务数据中台脱敏主控特权席位"}
	frozenRoleNames := []string{"生产数据库主库DBA特权席位", "集团财务司库大额划拨特权席位"}
	openDomains := []string{DomainSCADA, DomainGovData}
	frozenDomains := []string{DomainProdDB, DomainTreasury}
	alertSummaries := []string{
		"检测到特权会话在非变更窗口执行 DROP TABLE 历史水质归档表指令，堡垒机已阻断并自动熔断席位池。",
		"检测到财务司库特权会话尝试绕过双签白名单批量导出对公账户密钥，已立即吊销会话并安全熔断。",
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)
			baseUID := uint(8400 + i*20)

			// 1. 正常开放特权席位池（已占用 1 / 3 席位）
			openCode := "PG-ROLE-" + tag + "-01"
			var roleOpen PrivRolePool
			if err := tx.Unscoped().
				Where("role_code = ?", openCode).
				Attrs(PrivRolePool{
					PlantID:       p.ID,
					RoleCode:      openCode,
					RoleName:      openRoleNames[i%len(openRoleNames)],
					SysDomain:     openDomains[i%len(openDomains)],
					MaxHours:      8,
					MaxConcurrent: 3,
					ActiveCount:   1,
					Status:        RoleStatusOpen,
					Creator:       "信息安全主管周明远",
					CreatorUserID: baseUID + 1,
				}).
				FirstOrCreate(&roleOpen).Error; err != nil {
				return err
			}

			// 2. 安全熔断冻结特权席位池（待审计闭环与双签解封）
			frozenCode := "PG-ROLE-" + tag + "-02"
			var roleFrozen PrivRolePool
			if err := tx.Unscoped().
				Where("role_code = ?", frozenCode).
				Attrs(PrivRolePool{
					PlantID:          p.ID,
					RoleCode:         frozenCode,
					RoleName:         frozenRoleNames[i%len(frozenRoleNames)],
					SysDomain:        frozenDomains[i%len(frozenDomains)],
					MaxHours:         4,
					MaxConcurrent:    2,
					ActiveCount:      0,
					Status:           RoleStatusFrozen,
					LastLockAt:       timePtr(detectedAt),
					LastLocker:       "安全值守员陈思琪",
					LastLockerUserID: baseUID + 6,
					Creator:          "信息安全主管周明远",
					CreatorUserID:    baseUID + 1,
				}).
				FirstOrCreate(&roleFrozen).Error; err != nil {
				return err
			}

			// 3. 生效中提权单（占用正常开放岗位 1 个席位）
			grantActiveNo := "PG-GRT-" + tag + "-01"
			var grantActive PrivGrantReq
			if err := tx.Unscoped().
				Where("grant_no = ?", grantActiveNo).
				Attrs(PrivGrantReq{
					PlantID:        p.ID,
					RoleID:         roleOpen.ID,
					GrantNo:        grantActiveNo,
					GranteeName:    "自控运维工程师林浩",
					GranteeUID:     baseUID + 2,
					DurationHours:  4,
					Reason:         "高峰供水时段二级泵房变频联锁参数在线整定与压力回调核验",
					Status:         GrantStatusActive,
					Creator:        "运行班长赵建国",
					CreatorUserID:  baseUID + 3,
					Approver:       "生产总监沈文博",
					ApproverUserID: baseUID + 4,
					ApprovedAt:     timePtr(approvedAt),
					ExpireAt:       timePtr(expireAt),
				}).
				FirstOrCreate(&grantActive).Error; err != nil {
				return err
			}

			// 4. 待审批提权单（便于演示三方异人双签核准或驳回）
			grantPendingNo := "PG-GRT-" + tag + "-02"
			var grantPending PrivGrantReq
			if err := tx.Unscoped().
				Where("grant_no = ?", grantPendingNo).
				Attrs(PrivGrantReq{
					PlantID:       p.ID,
					RoleID:        roleOpen.ID,
					GrantNo:       grantPendingNo,
					GranteeName:   "仪表班技术员吴晨",
					GranteeUID:    baseUID + 5,
					DurationHours: 2,
					Reason:        "在线浊度仪校准曲线下发及 SCADA 报警阈值联动验证",
					Status:        GrantStatusPending,
					Creator:       "运行班长赵建国",
					CreatorUserID: baseUID + 3,
				}).
				FirstOrCreate(&grantPending).Error; err != nil {
				return err
			}

			// 5. 因高危越权被原子吊销的提权单
			grantViolatedNo := "PG-GRT-" + tag + "-03"
			var grantViolated PrivGrantReq
			if err := tx.Unscoped().
				Where("grant_no = ?", grantViolatedNo).
				Attrs(PrivGrantReq{
					PlantID:        p.ID,
					RoleID:         roleFrozen.ID,
					GrantNo:        grantViolatedNo,
					GranteeName:    "外协驻场DBA孙磊",
					GranteeUID:     baseUID + 7,
					DurationHours:  2,
					Reason:         "季度历史归档表索引重建与慢查询排查",
					Status:         GrantStatusViolated,
					Creator:        "信息中心经办李欣",
					CreatorUserID:  baseUID + 8,
					Approver:       "生产总监沈文博",
					ApproverUserID: baseUID + 4,
					ApprovedAt:     timePtr(now.Add(-5 * time.Hour)),
					ExpireAt:       timePtr(now.Add(-3 * time.Hour)),
					Revoker:        "安全值守员陈思琪",
					RevokerUserID:  baseUID + 6,
					RevokedAt:      timePtr(detectedAt),
				}).
				FirstOrCreate(&grantViolated).Error; err != nil {
				return err
			}

			// 6. 高危越权审计告警：首厂站演示已核销闭环（可双签解封），次厂站演示待处置（阻断解封）
			alertNo := "PG-ALT-" + tag + "-01"
			alertAttrs := PrivAuditAlert{
				PlantID:        p.ID,
				RoleID:         roleFrozen.ID,
				GrantID:        grantViolated.ID,
				AlertNo:        alertNo,
				Severity:       SeverityCritical,
				CmdSummary:     alertSummaries[i%len(alertSummaries)],
				DetectedAt:     timePtr(detectedAt),
				Status:         AlertStatusOpen,
				Reporter:       "安全值守员陈思琪",
				ReporterUserID: baseUID + 6,
			}
			if i == 0 {
				alertAttrs.Status = AlertStatusClosed
				alertAttrs.Closer = "合规审计经理郑婉清"
				alertAttrs.CloserUserID = baseUID + 9
				alertAttrs.ClosedAt = timePtr(closedAt)
			}
			var alert PrivAuditAlert
			if err := tx.Unscoped().
				Where("alert_no = ?", alertNo).
				Attrs(alertAttrs).
				FirstOrCreate(&alert).Error; err != nil {
				return err
			}

			// 幂等补齐冻结岗位的锁基线 ID，确保解封双签校验可追溯到最新告警。
			if roleFrozen.LastLockID == 0 {
				if err := tx.Model(&PrivRolePool{}).
					Where("id = ? AND plant_id = ? AND last_lock_id = 0", roleFrozen.ID, p.ID).
					Updates(map[string]any{
						"last_lock_id":        alert.ID,
						"last_lock_at":        timePtr(detectedAt),
						"last_locker":         alert.Reporter,
						"last_locker_user_id": alert.ReporterUserID,
					}).Error; err != nil {
					return err
				}
			}

			// 7. 解封双签审批单（首厂站告警已闭环，可直接演示三方异人双签核准解封）
			if i == 0 {
				unfreezeNo := "PG-UNF-" + tag + "-01"
				var unfreeze RoleUnfreezeReq
				if err := tx.Unscoped().
					Where("req_no = ?", unfreezeNo).
					Attrs(RoleUnfreezeReq{
						PlantID:       p.ID,
						RoleID:        roleFrozen.ID,
						ReqNo:         unfreezeNo,
						AuditReportNo: "AUD-RPT-" + tag + "-2026-01",
						Status:        UnfreezeStatusPending,
						Creator:       "信息中心经办李欣",
						CreatorUserID: baseUID + 8,
					}).
					FirstOrCreate(&unfreeze).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
