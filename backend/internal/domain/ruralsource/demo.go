package ruralsource

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 在单一事务内幂等写入农村集中供水水源地巡查、停取切备与复检双签恢复取水演示数据。
// 全局唯一单号均编入水厂 p.ID 并按唯一键 Unscoped 查重，确保跨水厂零冲突且多次执行完全幂等。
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
	normalPatrolAt := now.Add(-14 * time.Hour)
	lockPatrolAt := now.Add(-10 * time.Hour)
	switchApproveAt := now.Add(-8 * time.Hour)
	retestPatrolAt := now.Add(-2 * time.Hour)
	fenceLockAt := now.Add(-5 * time.Hour)

	normalNames := []string{"青龙山溪引水取水口", "白云岭深井集中水源地"}
	backupNames := []string{"翠峰小水库农村取水口", "龙泉溪拦水坝取水口"}
	stoppedNames := []string{"松林村2号深井水源", "石桥水库东岸取水口"}
	normalBackups := []string{"青龙村备用深井", "邻村镇级管网互联点"}
	backupBackups := []string{"翠峰镇级管网互联点", "龙泉村备用深井"}
	stoppedBackups := []string{"县应急运水车保障队", "石桥村2号备井"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			pidTag := fmt.Sprintf("P%d", p.ID)
			uidBase := uint(10000) + p.ID*20

			// 1. 正常取水水源地 + 合规巡查
			srcNormalCode := fmt.Sprintf("RS-SRC-%s-01", pidTag)
			var srcNormal RuralSource
			if err := tx.Unscoped().
				Where("source_code = ?", srcNormalCode).
				Attrs(RuralSource{
					PlantID:          p.ID,
					SourceCode:       srcNormalCode,
					SourceName:       normalNames[i%len(normalNames)],
					SourceType:       SourceTypeStream,
					DesignM3Day:      1200.0 + float64(i*200),
					BackupSourceName: normalBackups[i%len(normalBackups)],
					Status:           StatusSourceNormal,
					Creator:          "农水建档员陈卫国",
					CreatorUserID:    uidBase + 1,
				}).
				FirstOrCreate(&srcNormal).Error; err != nil {
				return err
			}

			patNormalNo := fmt.Sprintf("RS-PAT-%s-01", pidTag)
			var patNormal SourcePatrol
			if err := tx.Unscoped().
				Where("patrol_no = ?", patNormalNo).
				Attrs(SourcePatrol{
					PlantID:         p.ID,
					SourceID:        srcNormal.ID,
					PatrolNo:        patNormalNo,
					FenceIntact:     true,
					TurbidityNtu:    3.20,
					Nh3nMgL:         0.18,
					Abnormal:        false,
					Remark:          "一级保护区围网与界碑标牌完好，原水快检浊度及氨氮稳定达标。",
					PatrolledAt:     timePtr(normalPatrolAt),
					Inspector:       "水源巡查员周明",
					InspectorUserID: uidBase + 2,
				}).
				FirstOrCreate(&patNormal).Error; err != nil {
				return err
			}

			// 2. 备源保供中水源地（已完成红牌停取 -> 双签切备 -> 锁后合格复检 -> 待审批复取申请）
			srcBackupCode := fmt.Sprintf("RS-SRC-%s-02", pidTag)
			var srcBackup RuralSource
			if err := tx.Unscoped().
				Where("source_code = ?", srcBackupCode).
				Attrs(RuralSource{
					PlantID:          p.ID,
					SourceCode:       srcBackupCode,
					SourceName:       backupNames[i%len(backupNames)],
					SourceType:       SourceTypeReservoir,
					DesignM3Day:      1800.0 + float64(i*150),
					BackupSourceName: backupBackups[i%len(backupBackups)],
					Status:           StatusSourceBackup,
					LastLockAt:       timePtr(lockPatrolAt),
					LastLocker:       "水源巡查员周明",
					LastLockerUserID: uidBase + 2,
					Creator:          "农水建档员陈卫国",
					CreatorUserID:    uidBase + 1,
				}).
				FirstOrCreate(&srcBackup).Error; err != nil {
				return err
			}

			patFailNo := fmt.Sprintf("RS-PAT-%s-02", pidTag)
			var patFail SourcePatrol
			if err := tx.Unscoped().
				Where("patrol_no = ?", patFailNo).
				Attrs(SourcePatrol{
					PlantID:         p.ID,
					SourceID:        srcBackup.ID,
					PatrolNo:        patFailNo,
					FenceIntact:     true,
					TurbidityNtu:    14.60,
					Nh3nMgL:         0.32,
					Abnormal:        true,
					Remark:          "强降雨导致上游泥沙入库，原水浊度超 10 NTU 红线，已自动停取切备。",
					PatrolledAt:     timePtr(lockPatrolAt),
					Inspector:       "水源巡查员周明",
					InspectorUserID: uidBase + 2,
				}).
				FirstOrCreate(&patFail).Error; err != nil {
				return err
			}

			if srcBackup.LastLockID == 0 {
				if err := tx.Model(&RuralSource{}).
					Where("id = ? AND plant_id = ? AND last_lock_id = 0", srcBackup.ID, p.ID).
					Updates(map[string]any{
						"last_lock_id":        patFail.ID,
						"last_lock_at":        timePtr(lockPatrolAt),
						"last_locker":         patFail.Inspector,
						"last_locker_user_id": patFail.InspectorUserID,
					}).Error; err != nil {
					return err
				}
			}

			swActiveNo := fmt.Sprintf("RS-SW-%s-01", pidTag)
			var swActive BackupSwitchOrder
			if err := tx.Unscoped().
				Where("switch_no = ?", swActiveNo).
				Attrs(BackupSwitchOrder{
					PlantID:        p.ID,
					SourceID:       srcBackup.ID,
					SwitchNo:       swActiveNo,
					BackupMode:     BackupModeInterconnect,
					SupplyM3Day:    1650.0,
					Remark:         "已开启邻村镇级供水管网互联阀门，保障沿线 6 个自然村稳定供水。",
					Status:         StatusSwitchActive,
					Creator:        "调度值班员赵磊",
					CreatorUserID:  uidBase + 3,
					Approver:       "农水站长孙海涛",
					ApproverUserID: uidBase + 4,
					ApprovedAt:     timePtr(switchApproveAt),
				}).
				FirstOrCreate(&swActive).Error; err != nil {
				return err
			}

			patRetestNo := fmt.Sprintf("RS-PAT-%s-03", pidTag)
			var patRetest SourcePatrol
			if err := tx.Unscoped().
				Where("patrol_no = ?", patRetestNo).
				Attrs(SourcePatrol{
					PlantID:         p.ID,
					SourceID:        srcBackup.ID,
					PatrolNo:        patRetestNo,
					FenceIntact:     true,
					TurbidityNtu:    4.80,
					Nh3nMgL:         0.21,
					Abnormal:        false,
					Remark:          "沉沙池清淤及滤网冲洗后复检，围网立标完好且原水浊度与氨氮双达标。",
					PatrolledAt:     timePtr(retestPatrolAt),
					Inspector:       "水质复检员林静",
					InspectorUserID: uidBase + 5,
				}).
				FirstOrCreate(&patRetest).Error; err != nil {
				return err
			}

			resReqNo := fmt.Sprintf("RS-RES-%s-01", pidTag)
			var resReq SourceResumeReq
			if err := tx.Unscoped().
				Where("req_no = ?", resReqNo).
				Attrs(SourceResumeReq{
					PlantID:        p.ID,
					SourceID:       srcBackup.ID,
					ReqNo:          resReqNo,
					RetestPatrolID: patRetest.ID,
					Remark:         "复检合格且沉沙拦截设施复位，申请三方异人双签核准主水源恢复取水。",
					Status:         StatusResumePending,
					Creator:        "运维班长刘强",
					CreatorUserID:  uidBase + 6,
				}).
				FirstOrCreate(&resReq).Error; err != nil {
				return err
			}

			// 3. 异常停取切备水源地（围网破损触发红牌 + 待审批切备保供令）
			srcStoppedCode := fmt.Sprintf("RS-SRC-%s-03", pidTag)
			var srcStopped RuralSource
			if err := tx.Unscoped().
				Where("source_code = ?", srcStoppedCode).
				Attrs(RuralSource{
					PlantID:          p.ID,
					SourceCode:       srcStoppedCode,
					SourceName:       stoppedNames[i%len(stoppedNames)],
					SourceType:       SourceTypeWell,
					DesignM3Day:      680.0 + float64(i*120),
					BackupSourceName: stoppedBackups[i%len(stoppedBackups)],
					Status:           StatusSourceStopped,
					LastLockAt:       timePtr(fenceLockAt),
					LastLocker:       "水源巡查员周明",
					LastLockerUserID: uidBase + 2,
					Creator:          "农水建档员陈卫国",
					CreatorUserID:    uidBase + 1,
				}).
				FirstOrCreate(&srcStopped).Error; err != nil {
				return err
			}

			patFenceNo := fmt.Sprintf("RS-PAT-%s-04", pidTag)
			var patFence SourcePatrol
			if err := tx.Unscoped().
				Where("patrol_no = ?", patFenceNo).
				Attrs(SourcePatrol{
					PlantID:         p.ID,
					SourceID:        srcStopped.ID,
					PatrolNo:        patFenceNo,
					FenceIntact:     false,
					TurbidityNtu:    2.60,
					Nh3nMgL:         0.64,
					Abnormal:        true,
					Remark:          "保护区西侧围网倾倒破损且原水氨氮 0.64 mg/L 超标，已红牌停取待切备。",
					PatrolledAt:     timePtr(fenceLockAt),
					Inspector:       "水源巡查员周明",
					InspectorUserID: uidBase + 2,
				}).
				FirstOrCreate(&patFence).Error; err != nil {
				return err
			}

			if srcStopped.LastLockID == 0 {
				if err := tx.Model(&RuralSource{}).
					Where("id = ? AND plant_id = ? AND last_lock_id = 0", srcStopped.ID, p.ID).
					Updates(map[string]any{
						"last_lock_id":        patFence.ID,
						"last_lock_at":        timePtr(fenceLockAt),
						"last_locker":         patFence.Inspector,
						"last_locker_user_id": patFence.InspectorUserID,
					}).Error; err != nil {
					return err
				}
			}

			swPendingNo := fmt.Sprintf("RS-SW-%s-02", pidTag)
			var swPending BackupSwitchOrder
			if err := tx.Unscoped().
				Where("switch_no = ?", swPendingNo).
				Attrs(BackupSwitchOrder{
					PlantID:       p.ID,
					SourceID:      srcStopped.ID,
					SwitchNo:      swPendingNo,
					BackupMode:    BackupModeTruck,
					SupplyM3Day:   320.0,
					Remark:        "申请调派 4 台次应急运水车定点向村高位水池补水保供。",
					Status:        StatusSwitchPending,
					Creator:       "调度值班员赵磊",
					CreatorUserID: uidBase + 3,
				}).
				FirstOrCreate(&swPending).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
