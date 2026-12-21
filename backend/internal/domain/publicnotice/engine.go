package publicnotice

import (
	"errors"
	"math"
	"strings"
	"time"

	"swplatform/internal/httputil"
)

func Round2(v float64) float64 { return math.Round(v*100) / 100 }
func validateQuality(v *QualityReport) error {
	if v.PlantID == 0 || strings.TrimSpace(v.ReportNo) == "" || strings.TrimSpace(v.PeriodMonth) == "" || strings.TrimSpace(v.Preparer) == "" {
		return errors.New("月报编号、月份、编制人和厂站不能为空")
	}
	if v.WaterType != "出厂水" && v.WaterType != "管网末梢水" {
		return errors.New("水样类型不正确")
	}
	if v.TotalCount <= 0 || v.PassedCount < 0 || v.PassedCount > v.TotalCount {
		return errors.New("检测总数和达标数不正确")
	}
	v.PassRatePct = Round2(float64(v.PassedCount) / float64(v.TotalCount) * 100)
	v.Status = "草稿"
	v.Reviewer = ""
	v.PublishedAt = nil
	return nil
}
func validateNotice(v *OutageNotice) error {
	if v.PlantID == 0 || strings.TrimSpace(v.NoticeNo) == "" || strings.TrimSpace(v.AffectedArea) == "" || strings.TrimSpace(v.Publisher) == "" || v.NotifyAt.IsZero() || v.StartAt.IsZero() || v.EndAt.IsZero() {
		return errors.New("公告信息和时间不能为空")
	}
	if !v.EndAt.After(v.StartAt) {
		return errors.New("预计复水时间须晚于停水开始时间")
	}
	switch v.NoticeType {
	case "计划性停水":
		if v.StartAt.Sub(v.NotifyAt) < 24*time.Hour {
			return errors.New("计划停水须提前不少于24小时公示")
		}
	case "应急抢修停水":
		if strings.TrimSpace(v.RepairOrderNo) == "" {
			return errors.New("应急抢修停水须填写抢修单号")
		}
	default:
		return errors.New("停水类型不正确")
	}
	v.Status = "公示中"
	return nil
}
func validateFeedback(v *PublicFeedback) error {
	if v.PlantID == 0 || v.NoticeID == 0 || strings.TrimSpace(v.FeedbackNo) == "" || strings.TrimSpace(v.Handler) == "" {
		return errors.New("回访编号、经办人和关联公告不能为空")
	}
	switch v.Satisfaction {
	case "满意", "基本满意", "不满意":
	default:
		return errors.New("满意度不正确")
	}
	v.Status = "待回访"
	v.Reviewer = ""
	v.ClosedAt = nil
	return nil
}
func containsPlant(ids []uint, id uint) bool { return httputil.ContainsPlant(ids, id) }
