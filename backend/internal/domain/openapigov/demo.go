package openapigov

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

// PolishDemoData 幂等填充政务共享 OpenAPI 应用备案、配额核销、密钥双签轮换与异常熔断中文演示数据。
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
			tag := fmt.Sprintf("P%02d", p.ID)
			activeAppSeed := OpenApiApp{
				PlantID:        p.ID,
				AppCode:        fmt.Sprintf("OA-APP-%sA", tag),
				AppName:        []string{"生态环境在线监测数据共享应用", "城管排水管网联调共享应用"}[i],
				OrgName:        []string{"市生态环境局数据中心", "市城市管理局数字化中心"}[i],
				DailyQuota:     5000,
				RemainingQuota: 4680,
				KeyVersion:     2,
				Status:         StatusAppActive,
			}
			var activeApp OpenApiApp
			if err := tx.Unscoped().Where("app_code = ?", activeAppSeed.AppCode).Attrs(activeAppSeed).FirstOrCreate(&activeApp).Error; err != nil {
				return err
			}

			frozenAppSeed := OpenApiApp{
				PlantID:        p.ID,
				AppCode:        fmt.Sprintf("OA-APP-%sB", tag),
				AppName:        []string{"应急防汛水情实时推送应用", "水利防洪调度政务接口应用"}[i],
				OrgName:        []string{"市应急管理指挥中心", "市水利局信息中心"}[i],
				DailyQuota:     3000,
				RemainingQuota: 2450,
				KeyVersion:     1,
				Status:         StatusAppFrozen,
			}
			var frozenApp OpenApiApp
			if err := tx.Unscoped().Where("app_code = ?", frozenAppSeed.AppCode).Attrs(frozenAppSeed).FirstOrCreate(&frozenApp).Error; err != nil {
				return err
			}

			quotaSeed := ApiQuotaCall{
				PlantID:        p.ID,
				AppID:          activeApp.ID,
				CallNo:         fmt.Sprintf("OA-CALL-%sA", tag),
				ApiPath:        []string{"/api/open/v1/water-quality/realtime", "/api/open/v1/drainage/levels"}[i],
				CallCount:      320,
				CalledAt:       timePtr(now.Add(-3 * time.Hour)),
				Operator:       "数据治理专员周明",
				OperatorUserID: uint(910 + i),
			}
			var quota ApiQuotaCall
			if err := tx.Unscoped().Where("call_no = ?", quotaSeed.CallNo).Attrs(quotaSeed).FirstOrCreate(&quota).Error; err != nil {
				return err
			}

			doneRotSeed := ApiKeyRotation{
				PlantID:        p.ID,
				AppID:          activeApp.ID,
				RotateNo:       fmt.Sprintf("OA-ROT-%sA", tag),
				Reason:         "季度例行政务共享接口密钥合规轮换",
				OldKeyVersion:  1,
				NewKeyVersion:  2,
				Proposer:       "接口运维员林晨",
				ProposerUserID: uint(920 + i),
				Approver:       "安全审计主管徐敏",
				ApproverUserID: uint(930 + i),
				Status:         StatusRotateDone,
				ApprovedAt:     timePtr(now.Add(-24 * time.Hour)),
			}
			var doneRot ApiKeyRotation
			if err := tx.Unscoped().Where("rotate_no = ?", doneRotSeed.RotateNo).Attrs(doneRotSeed).FirstOrCreate(&doneRot).Error; err != nil {
				return err
			}

			pendingRotSeed := ApiKeyRotation{
				PlantID:        p.ID,
				AppID:          frozenApp.ID,
				RotateNo:       fmt.Sprintf("OA-ROT-%sB", tag),
				Reason:         "排查发现测试环境疑似暴露访问凭据，申请双签紧急轮换密钥",
				OldKeyVersion:  1,
				NewKeyVersion:  0,
				Proposer:       "接口运维员林晨",
				ProposerUserID: uint(920 + i),
				Status:         StatusRotatePending,
			}
			var pendingRot ApiKeyRotation
			if err := tx.Unscoped().Where("rotate_no = ?", pendingRotSeed.RotateNo).Attrs(pendingRotSeed).FirstOrCreate(&pendingRot).Error; err != nil {
				return err
			}

			breachAt := now.Add(-2 * time.Hour)
			breachSeed := ApiBreachEvent{
				PlantID:        p.ID,
				AppID:          frozenApp.ID,
				BreachNo:       fmt.Sprintf("OA-BRC-%sA", tag),
				BreachType:     BreachKeyLeak,
				Detail:         "网关审计检测到非白名单网段使用旧版签名调用，已自动触发熔断冻结并阻断配额核销",
				OccurredAt:     timePtr(breachAt),
				Reporter:       "安全监控员郑凯",
				ReporterUserID: uint(940 + i),
				Status:         StatusBreachPending,
			}
			var breach ApiBreachEvent
			if err := tx.Unscoped().Where("breach_no = ?", breachSeed.BreachNo).Attrs(breachSeed).FirstOrCreate(&breach).Error; err != nil {
				return err
			}
			if frozenApp.LastBreachID == 0 || frozenApp.LastBreachAt == nil {
				if err := tx.Unscoped().Model(&OpenApiApp{}).Where("id = ?", frozenApp.ID).Updates(map[string]any{
					"last_breach_id": breach.ID,
					"last_breach_at": breach.OccurredAt,
				}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
