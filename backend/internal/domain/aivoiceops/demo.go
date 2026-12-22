package aivoiceops

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

func timePtr(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}

// PolishDemoData 幂等填充水务 96xxx AI 语音外呼话术、外呼任务、市民投诉与整改复呼演示数据。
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

		outageContents := []string{
			"您好，这里是市供水集团96xxx智能客服。因主城区DN600供水干管紧急抢修，您所在片区将于今日14时至18时降压停水，请提前做好储水准备，如需送水支援请按1转人工坐席。",
			"您好，这里是新区水务96xxx智能语音客服。因滨河路供水支管阀门更换施工，您所在小区预计今日13时至17时临时停水，请提前蓄水备用，恢复供水后请短暂排空再饮用。",
		}
		billContents := []string{
			"您好，这里是市供水集团96xxx智能客服。您户号对应的本期居民生活用水账单已生成，请于本月25日前通过官方微信公众号或水务网厅完成缴费，避免产生滞纳金，感谢配合。",
			"您好，这里是新区水务96xxx智能语音通知。您绑定的用水户号本期抄表账单已出账，请按期通过官方水务小程序核对水量并完成缴纳，如有水量疑问请拨打96xxx转人工复核。",
		}
		floodContents := []string{
			"紧急防汛叫应通知：气象部门已发布暴雨红色预警，低洼积水风险区请立即停止地下车库作业并做好防涝挡水准备，发现排水井盖移位请立即远离并拨打96xxx水务抢险热线。",
			"防汛应急叫应提示：受强降雨叠加河道高水位影响，沿河片区排水泵站已全面启动强排，请低洼商铺及地下空间值守人员立即撤离至安全区域，水务应急抢险队正在现场处置。",
		}
		wqContents := []string{
			"您好，这里是市供水集团96xxx水质回访智能客服。近期我们完成了您所在片区管网末梢水浊度与余氯专项抽检，全部指标均符合国家饮用水卫生标准，现就用水体验向您开展回访。",
			"您好，这里是新区水务96xxx水质公开回访专席。本月出厂水及二次供水泵房水质在线监测结果已公示，想了解您家中近期自来水清澈度与水压是否满意，欢迎按键评价。",
		}

		for i, p := range plants {
			// 1. 已生效话术（停水抢修通知）+ 1 条日间外呼任务 + 1 条已闭环一般建议投诉
			outageContent := outageContents[i%len(outageContents)]
			scrActiveSeed := VoiceScript{
				PlantID:        p.ID,
				ScriptCode:     fmt.Sprintf("AV-SCR-%d-A", p.ID),
				SceneType:      SceneOutageNotice,
				Content:        outageContent,
				CharLen:        utf8.RuneCountInString(outageContent),
				DailyCap:       1000,
				UsedToday:      180,
				Status:         ScriptStatusActive,
				Creator:        "客服话术专员林雪",
				CreatorUserID:  uint(8501 + i*10),
				Approver:       "客服质检主管周鹏",
				ApproverUserID: uint(8502 + i*10),
				ApprovedAt:     timePtr(now.Add(-24 * time.Hour)),
				ReviewNote:     "口径清晰规范，已核验停水时段与应急人工转接提示，准予上线",
			}
			var scrActive VoiceScript
			if err := tx.Unscoped().Where("script_code = ?", scrActiveSeed.ScriptCode).Attrs(scrActiveSeed).FirstOrCreate(&scrActive).Error; err != nil {
				return err
			}

			taskActiveSeed := OutboundTask{
				PlantID:        p.ID,
				TaskNo:         fmt.Sprintf("AV-TSK-%d-A", p.ID),
				ScriptID:       scrActive.ID,
				TargetCount:    180,
				CallWindowHour: 10,
				ScheduledAt:    timePtr(now.Add(-3 * time.Hour)),
				Status:         TaskStatusDispatched,
				Creator:        "外呼调度员陈杰",
				CreatorUserID:  uint(8503 + i*10),
			}
			var taskActive OutboundTask
			if err := tx.Unscoped().Where("task_no = ?", taskActiveSeed.TaskNo).Attrs(taskActiveSeed).FirstOrCreate(&taskActive).Error; err != nil {
				return err
			}

			cmpMinorSeed := CallComplaint{
				PlantID:        p.ID,
				ComplaintNo:    fmt.Sprintf("AV-CMP-%d-A", p.ID),
				ScriptID:       scrActive.ID,
				TaskID:         taskActive.ID,
				Severity:       SeverityMinor,
				Detail:         "市民反馈AI语速略快，建议在报读预计复水时间前后增加停顿便于老年用户听清",
				ReportedAt:     timePtr(now.Add(-2 * time.Hour)),
				Status:         ComplaintStatusClosed,
				Reporter:       "热线受理员吴敏",
				ReporterUserID: uint(8504 + i*10),
				Closer:         "客服质检主管周鹏",
				CloserUserID:   uint(8502 + i*10),
				ClosedAt:       timePtr(now.Add(-90 * time.Minute)),
				CloseNote:      "已记录TTS语速调优建议，排入下版语音合成参数优化清单",
			}
			var cmpMinor CallComplaint
			if err := tx.Unscoped().Where("complaint_no = ?", cmpMinorSeed.ComplaintNo).Attrs(cmpMinorSeed).FirstOrCreate(&cmpMinor).Error; err != nil {
				return err
			}

			// 2. 投诉熔断停呼话术（水费账单提醒）+ 重大投诉（已闭环）+ 待审批整改复呼单
			billContent := billContents[i%len(billContents)]
			lockAtB := now.Add(-6 * time.Hour)
			scrTrippedReadySeed := VoiceScript{
				PlantID:          p.ID,
				ScriptCode:       fmt.Sprintf("AV-SCR-%d-B", p.ID),
				SceneType:        SceneBillReminder,
				Content:          billContent,
				CharLen:          utf8.RuneCountInString(billContent),
				DailyCap:         600,
				UsedToday:        95,
				Status:           ScriptStatusTripped,
				LastLockAt:       timePtr(lockAtB),
				LastLocker:       "热线受理员吴敏",
				LastLockerUserID: uint(8504 + i*10),
				Creator:          "客服话术专员林雪",
				CreatorUserID:    uint(8501 + i*10),
				Approver:         "客服质检主管周鹏",
				ApproverUserID:   uint(8502 + i*10),
				ApprovedAt:       timePtr(now.Add(-72 * time.Hour)),
				ReviewNote:       "账单催缴提醒口径已复核",
			}
			var scrTrippedReady VoiceScript
			if err := tx.Unscoped().Where("script_code = ?", scrTrippedReadySeed.ScriptCode).Attrs(scrTrippedReadySeed).FirstOrCreate(&scrTrippedReady).Error; err != nil {
				return err
			}

			taskBillSeed := OutboundTask{
				PlantID:        p.ID,
				TaskNo:         fmt.Sprintf("AV-TSK-%d-B", p.ID),
				ScriptID:       scrTrippedReady.ID,
				TargetCount:    95,
				CallWindowHour: 15,
				ScheduledAt:    timePtr(now.Add(-8 * time.Hour)),
				Status:         TaskStatusDispatched,
				Creator:        "外呼调度员陈杰",
				CreatorUserID:  uint(8503 + i*10),
			}
			var taskBill OutboundTask
			if err := tx.Unscoped().Where("task_no = ?", taskBillSeed.TaskNo).Attrs(taskBillSeed).FirstOrCreate(&taskBill).Error; err != nil {
				return err
			}

			cmpMajorClosedSeed := CallComplaint{
				PlantID:        p.ID,
				ComplaintNo:    fmt.Sprintf("AV-CMP-%d-B", p.ID),
				ScriptID:       scrTrippedReady.ID,
				TaskID:         taskBill.ID,
				Severity:       SeverityMajor,
				Detail:         "市民投诉多轮问答中AI误报阶梯水价标准且误提示即将停水，触发重大幻觉投诉并自动熔断停呼",
				ReportedAt:     timePtr(lockAtB),
				Status:         ComplaintStatusClosed,
				Reporter:       "热线受理员吴敏",
				ReporterUserID: uint(8504 + i*10),
				Closer:         "客服质检主管周鹏",
				CloserUserID:   uint(8502 + i*10),
				ClosedAt:       timePtr(now.Add(-3 * time.Hour)),
				CloseNote:      "已致电市民致歉并核实账单无欠费停水风险，已下线违规追问分支并锁定标准费率知识库",
			}
			var cmpMajorClosed CallComplaint
			if err := tx.Unscoped().Where("complaint_no = ?", cmpMajorClosedSeed.ComplaintNo).Attrs(cmpMajorClosedSeed).FirstOrCreate(&cmpMajorClosed).Error; err != nil {
				return err
			}
			if scrTrippedReady.LastLockID == 0 {
				if err := tx.Unscoped().Model(&VoiceScript{}).Where("id = ?", scrTrippedReady.ID).Update("last_lock_id", cmpMajorClosed.ID).Error; err != nil {
					return err
				}
			}

			resumePendingSeed := ScriptResumeReq{
				PlantID:       p.ID,
				ReqNo:         fmt.Sprintf("AV-RES-%d-A", p.ID),
				ScriptID:      scrTrippedReady.ID,
				RectifyNote:   "已关闭账单话术自由问答模式，严格限定为固定模板播报并完成50通内测拨测零幻觉验证，申请三方异人审批复呼",
				Status:        ResumeStatusPending,
				Creator:       "客服话术专员林雪",
				CreatorUserID: uint(8501 + i*10),
			}
			var resumePending ScriptResumeReq
			if err := tx.Unscoped().Where("req_no = ?", resumePendingSeed.ReqNo).Attrs(resumePendingSeed).FirstOrCreate(&resumePending).Error; err != nil {
				return err
			}

			// 3. 待审签话术（应急防汛叫应，支持夜间应急叫应，待异人双签生效）
			floodContent := floodContents[i%len(floodContents)]
			scrPendingSeed := VoiceScript{
				PlantID:       p.ID,
				ScriptCode:    fmt.Sprintf("AV-SCR-%d-C", p.ID),
				SceneType:     SceneFloodAlert,
				Content:       floodContent,
				CharLen:       utf8.RuneCountInString(floodContent),
				DailyCap:      2000,
				UsedToday:     0,
				Status:        ScriptStatusPending,
				Creator:       "应急指挥专员赵阳",
				CreatorUserID: uint(8505 + i*10),
			}
			var scrPending VoiceScript
			if err := tx.Unscoped().Where("script_code = ?", scrPendingSeed.ScriptCode).Attrs(scrPendingSeed).FirstOrCreate(&scrPending).Error; err != nil {
				return err
			}

			// 4. 存在未闭环重大投诉的熔断停呼话术（水质公开回访）
			wqContent := wqContents[i%len(wqContents)]
			lockAtD := now.Add(-1 * time.Hour)
			scrTrippedOpenSeed := VoiceScript{
				PlantID:          p.ID,
				ScriptCode:       fmt.Sprintf("AV-SCR-%d-D", p.ID),
				SceneType:        SceneQualityVisit,
				Content:          wqContent,
				CharLen:          utf8.RuneCountInString(wqContent),
				DailyCap:         400,
				UsedToday:        40,
				Status:           ScriptStatusTripped,
				LastLockAt:       timePtr(lockAtD),
				LastLocker:       "热线受理员吴敏",
				LastLockerUserID: uint(8504 + i*10),
				Creator:          "客服话术专员林雪",
				CreatorUserID:    uint(8501 + i*10),
				Approver:         "客服质检主管周鹏",
				ApproverUserID:   uint(8502 + i*10),
				ApprovedAt:       timePtr(now.Add(-48 * time.Hour)),
				ReviewNote:       "水质回访话术已审签通过",
			}
			var scrTrippedOpen VoiceScript
			if err := tx.Unscoped().Where("script_code = ?", scrTrippedOpenSeed.ScriptCode).Attrs(scrTrippedOpenSeed).FirstOrCreate(&scrTrippedOpen).Error; err != nil {
				return err
			}

			cmpMajorOpenSeed := CallComplaint{
				PlantID:        p.ID,
				ComplaintNo:    fmt.Sprintf("AV-CMP-%d-C", p.ID),
				ScriptID:       scrTrippedOpen.ID,
				Severity:       SeverityMajor,
				Detail:         "市民投诉挂断后短时间内重复回拨两次造成骚扰，系统已立即熔断该回访话术待核查闭环",
				ReportedAt:     timePtr(lockAtD),
				Status:         ComplaintStatusPending,
				Reporter:       "热线受理员吴敏",
				ReporterUserID: uint(8504 + i*10),
			}
			var cmpMajorOpen CallComplaint
			if err := tx.Unscoped().Where("complaint_no = ?", cmpMajorOpenSeed.ComplaintNo).Attrs(cmpMajorOpenSeed).FirstOrCreate(&cmpMajorOpen).Error; err != nil {
				return err
			}
			if scrTrippedOpen.LastLockID == 0 {
				if err := tx.Unscoped().Model(&VoiceScript{}).Where("id = ?", scrTrippedOpen.ID).Update("last_lock_id", cmpMajorOpen.ID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
