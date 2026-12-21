package drainsilt

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入排水管网检查井淤积排查、清淤外运联单与防坠网双签销号中文演示数据。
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
	insNormalAt := now.Add(-36 * time.Hour)
	insSiltRedAt := now.Add(-18 * time.Hour)
	insNetRedAt := now.Add(-12 * time.Hour)
	insRecheckAt := now.Add(-2 * time.Hour)
	verified1At := now.Add(-24 * time.Hour)
	verified2At := now.Add(-6 * time.Hour)
	blockedAt := now.Add(-4 * time.Hour)

	roadNormal := []string{"解放东路与滨河大道交叉口DN800雨水检查井", "人民南路排水主干道DN800合流检查井"}
	roadSiltRed := []string{"建设路下穿立交北口DN1000雨水检查井", "经开区纬三路低洼段DN1000雨水检查井"}
	roadNetRed := []string{"学院路公交站台旁DN600雨水检查井", "和平西路农贸市场口DN600雨水检查井"}
	disposalSites := []string{"城东生态淤泥资源化处置中心", "城南市政渣土规范消纳场"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", i+1)
			baseUID := uint(9821 + i*20)
			siteName := disposalSites[i%len(disposalSites)]

			// 1. 正常通水检查井
			wNormal := ManholeAsset{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND well_code = ?", p.ID, "DS-WELL-"+tag+"-01").
				Attrs(ManholeAsset{
					PlantID:        p.ID,
					WellCode:       "DS-WELL-" + tag + "-01",
					RoadName:       roadNormal[i%len(roadNormal)],
					PipeDiameterMm: 800,
					MaxSiltPct:     DefaultMaxSiltPct,
					HasSafetyNet:   true,
					Status:         StatusManholeNormal,
				}).
				FirstOrCreate(&wNormal).Error; err != nil {
				return err
			}

			// 2. 淤积红牌检查井（已完成清淤外运与合格复测，待第三人双签销号恢复）
			wSiltRed := ManholeAsset{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND well_code = ?", p.ID, "DS-WELL-"+tag+"-02").
				Attrs(ManholeAsset{
					PlantID:        p.ID,
					WellCode:       "DS-WELL-" + tag + "-02",
					RoadName:       roadSiltRed[i%len(roadSiltRed)],
					PipeDiameterMm: 1000,
					MaxSiltPct:     DefaultMaxSiltPct,
					HasSafetyNet:   true,
					LastAlertAt:    timePtr(insSiltRedAt),
					Status:         StatusManholeSiltRed,
				}).
				FirstOrCreate(&wSiltRed).Error; err != nil {
				return err
			}

			// 3. 防坠缺失红牌检查井（含待过磅核销联单及超 5% 偏差拦截样例）
			wNetRed := ManholeAsset{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND well_code = ?", p.ID, "DS-WELL-"+tag+"-03").
				Attrs(ManholeAsset{
					PlantID:        p.ID,
					WellCode:       "DS-WELL-" + tag + "-03",
					RoadName:       roadNetRed[i%len(roadNetRed)],
					PipeDiameterMm: 600,
					MaxSiltPct:     DefaultMaxSiltPct,
					HasSafetyNet:   false,
					LastAlertAt:    timePtr(insNetRedAt),
					Status:         StatusManholeMissingNet,
				}).
				FirstOrCreate(&wNetRed).Error; err != nil {
				return err
			}

			// 排查记录：正常通水井合格排查
			insNormal := SiltInspectLog{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND inspect_no = ?", p.ID, "DS-INS-"+tag+"-01").
				Attrs(SiltInspectLog{
					PlantID:         p.ID,
					ManholeID:       wNormal.ID,
					InspectNo:       "DS-INS-" + tag + "-01",
					SiltPct:         8.5,
					NetIntact:       true,
					Passed:          true,
					InspectedAt:     timePtr(insNormalAt),
					Inspector:       "管网巡查员周强",
					InspectorUserID: baseUID + 1,
				}).
				FirstOrCreate(&insNormal).Error; err != nil {
				return err
			}

			// 排查记录：淤积红牌触发记录
			insSiltFail := SiltInspectLog{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND inspect_no = ?", p.ID, "DS-INS-"+tag+"-02").
				Attrs(SiltInspectLog{
					PlantID:         p.ID,
					ManholeID:       wSiltRed.ID,
					InspectNo:       "DS-INS-" + tag + "-02",
					SiltPct:         34.5,
					NetIntact:       true,
					Passed:          false,
					InspectedAt:     timePtr(insSiltRedAt),
					Inspector:       "管网巡查员周强",
					InspectorUserID: baseUID + 1,
				}).
				FirstOrCreate(&insSiltFail).Error; err != nil {
				return err
			}
			if wSiltRed.LastAlertID == 0 {
				if err := tx.Model(&ManholeAsset{}).
					Where("id = ? AND last_alert_id = 0", wSiltRed.ID).
					Updates(map[string]any{
						"last_alert_id": insSiltFail.ID,
						"last_alert_at": insSiltRedAt,
					}).Error; err != nil {
					return err
				}
			}

			// 排查记录：淤积红牌清淤后的合格复测记录
			insRecheck := SiltInspectLog{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND inspect_no = ?", p.ID, "DS-INS-"+tag+"-03").
				Attrs(SiltInspectLog{
					PlantID:         p.ID,
					ManholeID:       wSiltRed.ID,
					InspectNo:       "DS-INS-" + tag + "-03",
					SiltPct:         6.2,
					NetIntact:       true,
					Passed:          true,
					InspectedAt:     timePtr(insRecheckAt),
					Inspector:       "CCTV复测专员吴明",
					InspectorUserID: baseUID + 2,
				}).
				FirstOrCreate(&insRecheck).Error; err != nil {
				return err
			}

			// 排查记录：防坠网缺失红牌触发记录
			insNetFail := SiltInspectLog{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND inspect_no = ?", p.ID, "DS-INS-"+tag+"-04").
				Attrs(SiltInspectLog{
					PlantID:         p.ID,
					ManholeID:       wNetRed.ID,
					InspectNo:       "DS-INS-" + tag + "-04",
					SiltPct:         26.8,
					NetIntact:       false,
					Passed:          false,
					InspectedAt:     timePtr(insNetRedAt),
					Inspector:       "管网巡查员郑涛",
					InspectorUserID: baseUID + 3,
				}).
				FirstOrCreate(&insNetFail).Error; err != nil {
				return err
			}
			if wNetRed.LastAlertID == 0 {
				if err := tx.Model(&ManholeAsset{}).
					Where("id = ? AND last_alert_id = 0", wNetRed.ID).
					Updates(map[string]any{
						"last_alert_id": insNetFail.ID,
						"last_alert_at": insNetRedAt,
					}).Error; err != nil {
					return err
				}
			}

			// 联单 1：正常井已核销电子联单
			m1 := SiltDisposalManifest{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND manifest_no = ?", p.ID, "DS-MAN-"+tag+"-01").
				Attrs(SiltDisposalManifest{
					PlantID:        p.ID,
					ManholeID:      wNormal.ID,
					ManifestNo:     "DS-MAN-" + tag + "-01",
					DredgeTon:      12.5,
					ReceiveTon:     12.2,
					DeviationPct:   2.4,
					SiteName:       siteName,
					Creator:        "吸污清淤队长林峰",
					CreatorUserID:  baseUID + 4,
					Reviewer:       "消纳场司磅员孙悦",
					ReviewerUserID: baseUID + 5,
					Status:         StatusManifestVerified,
					VerifiedAt:     timePtr(verified1At),
				}).
				FirstOrCreate(&m1).Error; err != nil {
				return err
			}

			// 联单 2：淤积红牌井已核销联单（不阻断销号）
			m2 := SiltDisposalManifest{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND manifest_no = ?", p.ID, "DS-MAN-"+tag+"-02").
				Attrs(SiltDisposalManifest{
					PlantID:        p.ID,
					ManholeID:      wSiltRed.ID,
					ManifestNo:     "DS-MAN-" + tag + "-02",
					DredgeTon:      18.0,
					ReceiveTon:     17.6,
					DeviationPct:   2.22,
					SiteName:       siteName,
					Creator:        "吸污清淤队长林峰",
					CreatorUserID:  baseUID + 4,
					Reviewer:       "消纳场司磅员孙悦",
					ReviewerUserID: baseUID + 5,
					Status:         StatusManifestVerified,
					VerifiedAt:     timePtr(verified2At),
				}).
				FirstOrCreate(&m2).Error; err != nil {
				return err
			}

			// 联单 3：防坠缺失红牌井待过磅核销联单
			m3 := SiltDisposalManifest{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND manifest_no = ?", p.ID, "DS-MAN-"+tag+"-03").
				Attrs(SiltDisposalManifest{
					PlantID:       p.ID,
					ManholeID:     wNetRed.ID,
					ManifestNo:    "DS-MAN-" + tag + "-03",
					DredgeTon:     10.0,
					ReceiveTon:    0,
					DeviationPct:  0,
					SiteName:      siteName,
					Creator:       "清淤押运员赵军",
					CreatorUserID: baseUID + 6,
					Status:        StatusManifestPending,
				}).
				FirstOrCreate(&m3).Error; err != nil {
				return err
			}

			// 联单 4：偏差超 5% 拦截样例联单
			m4 := SiltDisposalManifest{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND manifest_no = ?", p.ID, "DS-MAN-"+tag+"-04").
				Attrs(SiltDisposalManifest{
					PlantID:        p.ID,
					ManholeID:      wNetRed.ID,
					ManifestNo:     "DS-MAN-" + tag + "-04",
					DredgeTon:      15.0,
					ReceiveTon:     13.2,
					DeviationPct:   12.0,
					SiteName:       siteName,
					Creator:        "清淤押运员赵军",
					CreatorUserID:  baseUID + 6,
					Reviewer:       "消纳场稽核员何磊",
					ReviewerUserID: baseUID + 7,
					Status:         StatusManifestBlocked,
					VerifiedAt:     timePtr(blockedAt),
				}).
				FirstOrCreate(&m4).Error; err != nil {
				return err
			}

			// 销号单：淤积红牌井待双签销号单
			cls := WellAcceptClose{}
			if err := tx.Unscoped().
				Where("plant_id = ? AND close_no = ?", p.ID, "DS-CLS-"+tag+"-01").
				Attrs(WellAcceptClose{
					PlantID:         p.ID,
					ManholeID:       wSiltRed.ID,
					CloseNo:         "DS-CLS-" + tag + "-01",
					NetInstalled:    true,
					CloseNote:       "已完成高压冲洗与吸污清淤外运核销，复测淤积率降至6.2%，确认井盖防坠网安装牢固完好",
					Applicant:       "排水养护班长韩雪",
					ApplicantUserID: baseUID + 8,
					Status:          StatusClosePending,
				}).
				FirstOrCreate(&cls).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
