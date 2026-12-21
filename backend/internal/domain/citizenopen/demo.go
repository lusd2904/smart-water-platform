package citizenopen

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishDemoData 幂等写入水厂公众开放日四张业务表的全中文演示数据。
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
		openFuture1 := now.Add(72 * time.Hour)
		openFuture2 := now.Add(120 * time.Hour)
		openPast := now.Add(-48 * time.Hour)
		bookedAt1 := now.Add(-36 * time.Hour)
		bookedAt2 := now.Add(-24 * time.Hour)
		bookedAt3 := now.Add(-72 * time.Hour)
		approvedAt := now.Add(-47 * time.Hour)
		submittedAt := now.Add(-20 * time.Hour)

		for i, p := range plants {
			tag := fmt.Sprintf("P%02d", p.ID)

			// 1. 报名中场次（含未成年人团体预约 + 待双签安全告知单）
			openCode := fmt.Sprintf("CO-SES-T80-%sA", tag)
			openSess := OpenSession{}
			if err := tx.Unscoped().Where("session_code = ?", openCode).Attrs(OpenSession{
				PlantID:        p.ID,
				SessionCode:    openCode,
				Title:          fmt.Sprintf("%s世界水日少儿科普开放专场", p.Name),
				OpenDate:       &openFuture1,
				MaxCapacity:    40,
				RemainingSeats: 16,
				LeadGuide:      "科普讲解员林静",
				Status:         SessionStatusOpen,
			}).FirstOrCreate(&openSess).Error; err != nil {
				return err
			}

			minorBookingNo := fmt.Sprintf("CO-BK-T80-%sA", tag)
			minorBooking := OpenBooking{}
			if err := tx.Unscoped().Where("booking_no = ?", minorBookingNo).Attrs(OpenBooking{
				PlantID:       p.ID,
				SessionID:     openSess.ID,
				BookingNo:     minorBookingNo,
				GroupName:     "市实验小学环保小卫士研学团",
				ContactName:   "张老师",
				ContactPhone:  fmt.Sprintf("1380013%04d", p.ID%10000),
				VisitorCount:  24,
				HasMinors:     true,
				BookedAt:      &bookedAt1,
				Creator:       "公众服务专员周晴",
				CreatorUserID: 9901 + uint(i),
				Status:        BookingStatusBooked,
			}).FirstOrCreate(&minorBooking).Error; err != nil {
				return err
			}

			pendingSignNo := fmt.Sprintf("CO-SG-T80-%sA", tag)
			pendingSign := SafetyBriefSignoff{}
			if err := tx.Unscoped().Where("signoff_no = ?", pendingSignNo).Attrs(SafetyBriefSignoff{
				PlantID:         p.ID,
				SessionID:       openSess.ID,
				SignoffNo:       pendingSignNo,
				SafetyChecklist: "已完成沉淀池临边护栏巡查、反光背心与安全帽清点、未成年人一对五专人护送编组及应急撤离路线交底。",
				PPEVerified:     true,
				MinorEscortOk:   true,
				Proposer:        "安全宣讲员刘畅",
				ProposerUserID:  9911 + uint(i),
				Status:          SignoffStatusPending,
			}).FirstOrCreate(&pendingSign).Error; err != nil {
				return err
			}

			// 2. 已满员场次（社区市民满员预约）
			fullCode := fmt.Sprintf("CO-SES-T80-%sB", tag)
			fullSess := OpenSession{}
			if err := tx.Unscoped().Where("session_code = ?", fullCode).Attrs(OpenSession{
				PlantID:        p.ID,
				SessionCode:    fullCode,
				Title:          fmt.Sprintf("%s净水工艺透明工厂市民开放日", p.Name),
				OpenDate:       &openFuture2,
				MaxCapacity:    30,
				RemainingSeats: 0,
				LeadGuide:      "工艺讲解员陈浩",
				Status:         SessionStatusFull,
			}).FirstOrCreate(&fullSess).Error; err != nil {
				return err
			}

			fullBookingNo := fmt.Sprintf("CO-BK-T80-%sB", tag)
			fullBooking := OpenBooking{}
			if err := tx.Unscoped().Where("booking_no = ?", fullBookingNo).Attrs(OpenBooking{
				PlantID:       p.ID,
				SessionID:     fullSess.ID,
				BookingNo:     fullBookingNo,
				GroupName:     "滨河街道居民代表参观团",
				ContactName:   "王主任",
				ContactPhone:  fmt.Sprintf("1390013%04d", p.ID%10000),
				VisitorCount:  30,
				HasMinors:     false,
				BookedAt:      &bookedAt2,
				Creator:       "公众服务专员周晴",
				CreatorUserID: 9901 + uint(i),
				Status:        BookingStatusBooked,
			}).FirstOrCreate(&fullBooking).Error; err != nil {
				return err
			}

			// 3. 安全放行场次（已放行双签 + 已入场预约 + 待回访满意度记录）
			relCode := fmt.Sprintf("CO-SES-T80-%sC", tag)
			relSess := OpenSession{}
			if err := tx.Unscoped().Where("session_code = ?", relCode).Attrs(OpenSession{
				PlantID:        p.ID,
				SessionCode:    relCode,
				Title:          fmt.Sprintf("%s节水科普与水质化验体验开放日", p.Name),
				OpenDate:       &openPast,
				MaxCapacity:    35,
				RemainingSeats: 7,
				LeadGuide:      "水质科普员孙悦",
				Status:         SessionStatusReleased,
			}).FirstOrCreate(&relSess).Error; err != nil {
				return err
			}

			enteredBookingNo := fmt.Sprintf("CO-BK-T80-%sC", tag)
			enteredBooking := OpenBooking{}
			if err := tx.Unscoped().Where("booking_no = ?", enteredBookingNo).Attrs(OpenBooking{
				PlantID:       p.ID,
				SessionID:     relSess.ID,
				BookingNo:     enteredBookingNo,
				GroupName:     "城建学院给排水专业见习班",
				ContactName:   "李辅导员",
				ContactPhone:  fmt.Sprintf("1370013%04d", p.ID%10000),
				VisitorCount:  28,
				HasMinors:     false,
				BookedAt:      &bookedAt3,
				Creator:       "公众服务专员周晴",
				CreatorUserID: 9901 + uint(i),
				Status:        BookingStatusEntered,
			}).FirstOrCreate(&enteredBooking).Error; err != nil {
				return err
			}

			relSignNo := fmt.Sprintf("CO-SG-T80-%sC", tag)
			relSign := SafetyBriefSignoff{}
			if err := tx.Unscoped().Where("signoff_no = ?", relSignNo).Attrs(SafetyBriefSignoff{
				PlantID:         p.ID,
				SessionID:       relSess.ID,
				SignoffNo:       relSignNo,
				SafetyChecklist: "已完成全员安全帽佩戴核查、加药间禁入边界宣导及实名入厂核验。",
				PPEVerified:     true,
				MinorEscortOk:   false,
				Proposer:        "安全宣讲员刘畅",
				ProposerUserID:  9911 + uint(i),
				Approver:        "值班安全长赵明",
				ApproverUserID:  9921 + uint(i),
				Status:          SignoffStatusReleased,
				ApprovedAt:      &approvedAt,
			}).FirstOrCreate(&relSign).Error; err != nil {
				return err
			}

			fbNo := fmt.Sprintf("CO-FB-T80-%sC", tag)
			fb := OpenFeedback{}
			if err := tx.Unscoped().Where("feedback_no = ?", fbNo).Attrs(OpenFeedback{
				PlantID:     p.ID,
				SessionID:   relSess.ID,
				FeedbackNo:  fbNo,
				BookingID:   enteredBooking.ID,
				Rating:      5,
				Comment:     "膜处理车间与浊度余氯现场检测演示直观生动，安全引导细致有序。",
				SubmittedAt: &submittedAt,
				Status:      FeedbackStatusPending,
			}).FirstOrCreate(&fb).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
