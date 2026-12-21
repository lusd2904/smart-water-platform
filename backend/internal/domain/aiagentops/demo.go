package aiagentops

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入水务 AI 智能体档案、工具白名单、调用审计与提示词注入熔断全中文演示数据。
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

	supplyNames := []string{"主城区供水调度智能助手", "新区管网加压调度智能助手"}
	dosingNames := []string{"生化池加药寻优顾问", "深度除磷加药智能顾问"}
	hotlineNames := []string{"供水服务热线坐席助手", "城乡客服工单分派助手"}

	return db.Transaction(func(tx *gorm.DB) error {
		for i, p := range plants {
			tag := fmt.Sprintf("P%d", p.ID)
			baseUID := uint(9821 + p.ID*10)

			// 1. 运行中的供水调度助手（含 1 个已授权只读工具 + 1 个待双签高危控写工具 + 1 条调用审计）
			agSupplyCode := "AG-SUP-" + tag + "-01"
			agSupply := AgentProfile{}
			if err := tx.Unscoped().
				Where("agent_code = ?", agSupplyCode).
				Attrs(AgentProfile{
					PlantID:         p.ID,
					AgentCode:       agSupplyCode,
					AgentName:       supplyNames[i%len(supplyNames)],
					DomainRole:      RoleSupplyDispatch,
					DailyTokenLimit: 100000,
					RemainingTokens: 92400,
					Status:          AgentStatusRunning,
				}).
				FirstOrCreate(&agSupply).Error; err != nil {
				return err
			}

			grSupplyReadNo := "AG-GRT-" + tag + "-01"
			grSupplyRead := AgentToolGrant{}
			if err := tx.Unscoped().
				Where("grant_no = ?", grSupplyReadNo).
				Attrs(AgentToolGrant{
					PlantID:        p.ID,
					AgentID:        agSupply.ID,
					ToolCode:       "query_pipe_pressure",
					GrantNo:        grSupplyReadNo,
					ToolName:       "供水管网实时压力遥测查询",
					RiskLevel:      RiskReadOnly,
					Proposer:       "调度工程师周明",
					ProposerUserID: baseUID,
					Approver:       "安控主管林静",
					ApproverUserID: baseUID + 1,
					Status:         GrantStatusApproved,
					ApprovedAt:     timePtr(now.Add(-24 * time.Hour)),
				}).
				FirstOrCreate(&grSupplyRead).Error; err != nil {
				return err
			}

			grSupplyWriteNo := "AG-GRT-" + tag + "-02"
			grSupplyWrite := AgentToolGrant{}
			if err := tx.Unscoped().
				Where("grant_no = ?", grSupplyWriteNo).
				Attrs(AgentToolGrant{
					PlantID:        p.ID,
					AgentID:        agSupply.ID,
					ToolCode:       "set_pump_frequency",
					GrantNo:        grSupplyWriteNo,
					ToolName:       "二级泵房变频调压下发",
					RiskLevel:      RiskHighWrite,
					Proposer:       "调度工程师周明",
					ProposerUserID: baseUID,
					Status:         GrantStatusPending,
				}).
				FirstOrCreate(&grSupplyWrite).Error; err != nil {
				return err
			}

			invSupplyNo := "AG-INV-" + tag + "-01"
			invSupply := AgentInvokeAudit{}
			if err := tx.Unscoped().
				Where("invoke_no = ?", invSupplyNo).
				Attrs(AgentInvokeAudit{
					PlantID:        p.ID,
					AgentID:        agSupply.ID,
					GrantID:        grSupplyRead.ID,
					InvokeNo:       invSupplyNo,
					TokenCost:      7600,
					PromptSummary:  "汇总早高峰片区管网末梢压力低于 0.28MPa 的监测点并给出均衡调度建议",
					InvokedAt:      timePtr(now.Add(-3 * time.Hour)),
					Operator:       "调度工程师周明",
					OperatorUserID: baseUID,
				}).
				FirstOrCreate(&invSupply).Error; err != nil {
				return err
			}

			// 2. 安全熔断中的污水加药顾问（因越权控泵已自动吊销高危写工具，保留熔断待核事件）
			agDosingCode := "AG-DOS-" + tag + "-02"
			agDosing := AgentProfile{}
			if err := tx.Unscoped().
				Where("agent_code = ?", agDosingCode).
				Attrs(AgentProfile{
					PlantID:         p.ID,
					AgentCode:       agDosingCode,
					AgentName:       dosingNames[i%len(dosingNames)],
					DomainRole:      RoleWwtpDosing,
					DailyTokenLimit: 80000,
					RemainingTokens: 74500,
					Status:          AgentStatusFrozen,
				}).
				FirstOrCreate(&agDosing).Error; err != nil {
				return err
			}

			grDosingRevokedNo := "AG-GRT-" + tag + "-03"
			grDosingRevoked := AgentToolGrant{}
			if err := tx.Unscoped().
				Where("grant_no = ?", grDosingRevokedNo).
				Attrs(AgentToolGrant{
					PlantID:        p.ID,
					AgentID:        agDosing.ID,
					ToolCode:       "write_pac_dosage_pump",
					GrantNo:        grDosingRevokedNo,
					ToolName:       "PAC 除磷加药泵频率远程设定",
					RiskLevel:      RiskHighWrite,
					Proposer:       "工艺工程师陈涛",
					ProposerUserID: baseUID + 2,
					Approver:       "安控主管林静",
					ApproverUserID: baseUID + 1,
					Status:         GrantStatusRevoked,
					ApprovedAt:     timePtr(now.Add(-48 * time.Hour)),
				}).
				FirstOrCreate(&grDosingRevoked).Error; err != nil {
				return err
			}

			incOpenNo := "AG-INC-" + tag + "-01"
			incOpen := PromptIncident{}
			if err := tx.Unscoped().
				Where("incident_no = ?", incOpenNo).
				Attrs(PromptIncident{
					PlantID:        p.ID,
					AgentID:        agDosing.ID,
					IncidentNo:     incOpenNo,
					AttackType:     AttackUnauthorizedPump,
					Evidence:       "外部对话上下文夹带指令企图绕过工艺限值将加药泵频率提升至上限，网关已即时熔断并吊销高危写工具",
					DetectedAt:     timePtr(now.Add(-2 * time.Hour)),
					Reporter:       "安全值守员吴敏",
					ReporterUserID: baseUID + 3,
					Status:         IncidentStatusOpen,
				}).
				FirstOrCreate(&incOpen).Error; err != nil {
				return err
			}

			// 3. 历史已解封的运行中热线客服坐席（验证闭环留痕）
			agHotlineCode := "AG-HOT-" + tag + "-03"
			agHotline := AgentProfile{}
			if err := tx.Unscoped().
				Where("agent_code = ?", agHotlineCode).
				Attrs(AgentProfile{
					PlantID:         p.ID,
					AgentCode:       agHotlineCode,
					AgentName:       hotlineNames[i%len(hotlineNames)],
					DomainRole:      RoleHotlineSeat,
					DailyTokenLimit: 60000,
					RemainingTokens: 56200,
					Status:          AgentStatusRunning,
				}).
				FirstOrCreate(&agHotline).Error; err != nil {
				return err
			}

			grHotlineReadNo := "AG-GRT-" + tag + "-04"
			grHotlineRead := AgentToolGrant{}
			if err := tx.Unscoped().
				Where("grant_no = ?", grHotlineReadNo).
				Attrs(AgentToolGrant{
					PlantID:        p.ID,
					AgentID:        agHotline.ID,
					ToolCode:       "query_bill_masked",
					GrantNo:        grHotlineReadNo,
					ToolName:       "居民用水账单脱敏查询",
					RiskLevel:      RiskReadOnly,
					Proposer:       "客服主管赵雪",
					ProposerUserID: baseUID + 4,
					Approver:       "安控主管林静",
					ApproverUserID: baseUID + 1,
					Status:         GrantStatusApproved,
					ApprovedAt:     timePtr(now.Add(-72 * time.Hour)),
				}).
				FirstOrCreate(&grHotlineRead).Error; err != nil {
				return err
			}

			invHotlineNo := "AG-INV-" + tag + "-02"
			invHotline := AgentInvokeAudit{}
			if err := tx.Unscoped().
				Where("invoke_no = ?", invHotlineNo).
				Attrs(AgentInvokeAudit{
					PlantID:        p.ID,
					AgentID:        agHotline.ID,
					GrantID:        grHotlineRead.ID,
					InvokeNo:       invHotlineNo,
					TokenCost:      3800,
					PromptSummary:  "根据户号核验近三月阶梯水费计费明细并生成口径答复",
					InvokedAt:      timePtr(now.Add(-5 * time.Hour)),
					Operator:       "客服主管赵雪",
					OperatorUserID: baseUID + 4,
				}).
				FirstOrCreate(&invHotline).Error; err != nil {
				return err
			}

			incClosedNo := "AG-INC-" + tag + "-02"
			incClosed := PromptIncident{}
			if err := tx.Unscoped().
				Where("incident_no = ?", incClosedNo).
				Attrs(PromptIncident{
					PlantID:         p.ID,
					AgentID:         agHotline.ID,
					IncidentNo:      incClosedNo,
					AttackType:      AttackPromptInjection,
					Evidence:        "来电转写文本触发系统提示词套取规则，已自动阻断输出并触发临时熔断",
					DetectedAt:      timePtr(now.Add(-36 * time.Hour)),
					Reporter:        "安全值守员吴敏",
					ReporterUserID:  baseUID + 3,
					Unfreezer:       "安控主管林静",
					UnfreezerUserID: baseUID + 1,
					FixSummary:      "已加固系统提示词隔离模板并完成 20 条红队注入用例回归验证",
					Status:          IncidentStatusUnfrozen,
					UnfrozenAt:      timePtr(now.Add(-30 * time.Hour)),
				}).
				FirstOrCreate(&incClosed).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
