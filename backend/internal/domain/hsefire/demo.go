package hsefire

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 在单一事务内幂等写入厂站消防巡检、红牌锁动火与整改复检解禁全链路演示数据。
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

	now := time.Now().UTC()
	normalCheckAt := now.Add(-12 * time.Hour)
	lockCheckAt := now.Add(-8 * time.Hour)
	recheckPassAt := now.Add(-2 * time.Hour)

	normalNames := []string{"加氯间及次氯酸钠储罐防火区", "沼气脱硫与储气柜重点防火区"}
	lockedNames := []string{"高压配电室及变频泵房防火区", "污泥干化车间及热媒炉防火区"}
	hotWorkDescs := []string{
		"加药间外围 DN150 碳钢支撑架补焊加固作业，现场已清空易燃物并配齐两具干粉灭火器。",
		"脱硫塔外侧检修平台护栏氧割修复，已完成动火点周边可燃气体复测合格。",
	}
	defectNotes := []string{
		"最不利点室内消火栓静压仅 0.11 MPa（低于 0.15 MPa 规范下限）且声光报警联动未触发。",
		"区域手提式干粉灭火器压力表跌入红区失效且消火栓管网静压 0.12 MPa 不足，立即红牌锁动火。",
	}
	rectifyDetails := []string{
		"已完成消防稳压泵止回阀检修并更换报警联动模块，复测最不利点静压恢复至 0.24 MPa 且报警联动正常。",
		"已成批更换 6 具效期内磷酸铵盐干粉灭火器并校准消防稳压罐压力，复检压力 0.22 MPa 全部合格。",
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("%02d", i+1)

			// 1. 正常受控防火区（用于展示动火作业许可联动双签）
			zNormalCode := fmt.Sprintf("HF-ZN-T81-%sA", tag)
			zNormal := FireZone{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND zone_code = ?", p.ID, zNormalCode).
				Attrs(FireZone{
					PlantID:      p.ID,
					ZoneCode:     zNormalCode,
					ZoneName:     normalNames[i%len(normalNames)],
					RiskLevel:    RiskLevelA,
					HydrantCount: 4 + i,
					Status:       ZoneStatusNormal,
				}).
				FirstOrCreate(&zNormal).Error; err != nil {
				return err
			}

			// 2. 缺陷禁动火防火区（用于展示巡检不合格红牌锁区及复检后待解禁）
			zLockedCode := fmt.Sprintf("HF-ZN-T81-%sB", tag)
			zLocked := FireZone{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND zone_code = ?", p.ID, zLockedCode).
				Attrs(FireZone{
					PlantID:      p.ID,
					ZoneCode:     zLockedCode,
					ZoneName:     lockedNames[i%len(lockedNames)],
					RiskLevel:    RiskLevelB,
					HydrantCount: 6 + i,
					LastLockAt:   &lockCheckAt,
					Status:       ZoneStatusLocked,
				}).
				FirstOrCreate(&zLocked).Error; err != nil {
				return err
			}

			// 3. 正常区合格巡检记录
			chkNormalNo := fmt.Sprintf("HF-CHK-T81-%sA", tag)
			chkNormal := FireEquipCheck{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND check_no = ?", p.ID, chkNormalNo).
				Attrs(FireEquipCheck{
					PlantID:         p.ID,
					ZoneID:          zNormal.ID,
					CheckNo:         chkNormalNo,
					PressureMpa:     0.28,
					ExtinguisherOk:  true,
					AlarmLinked:     true,
					Passed:          true,
					DefectNote:      "消火栓静压、器材效期及火灾自动报警联动均符合规范。",
					CheckedAt:       &normalCheckAt,
					Inspector:       "消防巡检员周明",
					InspectorUserID: 9901 + uint(i),
				}).
				FirstOrCreate(&chkNormal).Error; err != nil {
				return err
			}

			// 4. 锁区触发的不合格巡检记录
			chkFailNo := fmt.Sprintf("HF-CHK-T81-%sB", tag)
			chkFail := FireEquipCheck{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND check_no = ?", p.ID, chkFailNo).
				Attrs(FireEquipCheck{
					PlantID:         p.ID,
					ZoneID:          zLocked.ID,
					CheckNo:         chkFailNo,
					PressureMpa:     0.11,
					ExtinguisherOk:  i == 0,
					AlarmLinked:     false,
					Passed:          false,
					DefectNote:      defectNotes[i%len(defectNotes)],
					CheckedAt:       &lockCheckAt,
					Inspector:       "消防巡检员周明",
					InspectorUserID: 9901 + uint(i),
				}).
				FirstOrCreate(&chkFail).Error; err != nil {
				return err
			}

			// 若防火区尚未记录锁区巡检基线 ID，则回填幂等基线（仅在 LastLockID == 0 时生效）
			if zLocked.LastLockID == 0 {
				if err := tx.Model(&FireZone{}).
					Where("id = ? AND plant_id = ? AND last_lock_id = 0", zLocked.ID, p.ID).
					Updates(map[string]any{
						"last_lock_id": chkFail.ID,
						"last_lock_at": &lockCheckAt,
					}).Error; err != nil {
					return err
				}
			}

			// 5. 锁区后整改完成的合格复检记录
			chkPassNo := fmt.Sprintf("HF-CHK-T81-%sC", tag)
			chkPass := FireEquipCheck{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND check_no = ?", p.ID, chkPassNo).
				Attrs(FireEquipCheck{
					PlantID:         p.ID,
					ZoneID:          zLocked.ID,
					CheckNo:         chkPassNo,
					PressureMpa:     0.24,
					ExtinguisherOk:  true,
					AlarmLinked:     true,
					Passed:          true,
					DefectNote:      "整改后复测最不利点静压达标、器材均在有效期内、报警联动正常。",
					CheckedAt:       &recheckPassAt,
					Inspector:       "安全复检员孙丽",
					InspectorUserID: 9911 + uint(i),
				}).
				FirstOrCreate(&chkPass).Error; err != nil {
				return err
			}

			// 6. 正常受控区的待双签动火作业许可
			permitNo := fmt.Sprintf("HF-HW-T81-%s", tag)
			hw := HotWorkGate{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND permit_no = ?", p.ID, permitNo).
				Attrs(HotWorkGate{
					PlantID:         p.ID,
					ZoneID:          zNormal.ID,
					PermitNo:        permitNo,
					WorkDesc:        hotWorkDescs[i%len(hotWorkDescs)],
					GasCleared:      true,
					FireWatchName:   "专职看火人王强",
					Applicant:       "检修班长赵磊",
					ApplicantUserID: 9921 + uint(i),
					Status:          HotWorkPending,
				}).
				FirstOrCreate(&hw).Error; err != nil {
				return err
			}

			// 7. 缺陷禁动火区的待复核解禁申请单
			unlockNo := fmt.Sprintf("HF-ULK-T81-%s", tag)
			ulk := FireDefectClose{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND unlock_no = ?", p.ID, unlockNo).
				Attrs(FireDefectClose{
					PlantID:         p.ID,
					ZoneID:          zLocked.ID,
					UnlockNo:        unlockNo,
					RectifyDetail:   rectifyDetails[i%len(rectifyDetails)],
					Applicant:       "设备整改人李华",
					ApplicantUserID: 9931 + uint(i),
					Status:          UnlockPending,
				}).
				FirstOrCreate(&ulk).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
