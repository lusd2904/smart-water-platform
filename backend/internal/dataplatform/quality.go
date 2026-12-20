package dataplatform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

const (
	// qualityIssueThreshold 规则得分低于该阈值时自动生成或保持未闭环问题。
	qualityIssueThreshold = 85.0
)

var (
	// 匹配 SQL 单行注释（-- ... / # ...）与块注释（/* ... */）。
	reBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reLineComment  = regexp.MustCompile(`(?m)(--|#).*?$`)
	// 匹配危险写操作或系统指令关键字（按单词边界严格校验）。
	reForbiddenSQL = regexp.MustCompile(`(?i)\b(INSERT|UPDATE|DELETE|DROP|ALTER|TRUNCATE|CREATE|GRANT|REVOKE|REPLACE|EXEC|EXECUTE|CALL|PRAGMA|ATTACH|DETACH|LOAD_FILE)\b`)
	reIntoOutfile  = regexp.MustCompile(`(?i)\bINTO\s+(OUTFILE|DUMPFILE)\b`)
	reSelectPrefix = regexp.MustCompile(`(?i)^SELECT\b`)
)

// ValidateReadOnlySQL 校验用户或配置提供的 SQL 是否为单条只读 SELECT 语句。
func ValidateReadOnlySQL(sqlStr string) error {
	cleaned := reBlockComment.ReplaceAllString(sqlStr, " ")
	cleaned = reLineComment.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return errors.New("SQL 不能为空")
	}
	if strings.Contains(cleaned, ";") {
		return errors.New("禁止多语句执行（检测到分号）")
	}
	if !reSelectPrefix.MatchString(cleaned) {
		return errors.New("仅允许以 SELECT 开头的只读查询语句")
	}
	if reIntoOutfile.MatchString(cleaned) {
		return errors.New("禁止使用 INTO OUTFILE / INTO DUMPFILE")
	}
	if match := reForbiddenSQL.FindString(cleaned); match != "" {
		return fmt.Errorf("检测到禁止的 SQL 关键字: %s", strings.ToUpper(match))
	}
	return nil
}

// defaultQualityRules 内置 5 大维度共 12 条默认数据质量规则。
func defaultQualityRules() []dpRuleRow {
	return []dpRuleRow{
		{Code: "QR-01", Name: "点位数据完整率", Dimension: "完整性", Target: "metric_points", Expr: "统计日核心指标覆盖率", Level: 1, Enabled: true},
		{Code: "QR-02", Name: "出水水质四项非空率", Dimension: "完整性", Target: "dwd_wq_hour", Expr: "COD/NH3/TN/TP 四项非零有效率", Level: 2, Enabled: true},
		{Code: "QR-03", Name: "水质值域合法率", Dimension: "准确性", Target: "metric_points", Expr: "0 <= COD <= 800, 0 <= NH3 <= 100", Level: 1, Enabled: true},
		{Code: "QR-04", Name: "流量电耗非负率", Dimension: "准确性", Target: "dwd_energy_hour", Expr: "inflow >= 0 且 power >= 0", Level: 2, Enabled: true},
		{Code: "QR-05", Name: "仪表非恒零有效波动率", Dimension: "准确性", Target: "metric_points", Expr: "近统计窗口内非恒零采样比例", Level: 2, Enabled: true},
		{Code: "QR-06", Name: "小时水质新鲜度", Dimension: "及时性", Target: "dwd_wq_hour", Expr: "最新小时距基准时间间隔", Level: 1, Enabled: true},
		{Code: "QR-07", Name: "能耗日覆盖连续性", Dimension: "及时性", Target: "dwd_energy_hour", Expr: "近 7 天能耗有效覆盖天数", Level: 3, Enabled: true},
		{Code: "QR-08", Name: "吨水电耗合理区间率", Dimension: "一致性", Target: "dws_energy_day", Expr: "100 <= kwh_per_kt <= 1500", Level: 2, Enabled: true},
		{Code: "QR-09", Name: "设备台账编码一致率", Dimension: "一致性", Target: "devices", Expr: "设备编码非空且关联有效厂站", Level: 2, Enabled: true},
		{Code: "QR-10", Name: "日水质达标与非负一致性", Dimension: "一致性", Target: "dws_wq_day", Expr: "出水指标非负且达标率在 0~100", Level: 2, Enabled: true},
		{Code: "QR-11", Name: "小时水质主键唯一率", Dimension: "唯一性", Target: "dwd_wq_hour", Expr: "(plant_id, hour) 唯一率", Level: 3, Enabled: true},
		{Code: "QR-12", Name: "告警事件无重复异常率", Dimension: "唯一性", Target: "alarms", Expr: "同厂同标题同时刻无重复告警", Level: 3, Enabled: true},
	}
}

type ruleEvalResult struct {
	score     float64
	badCount  int
	totalRows int
}

// EvaluateQualityRules 按厂站执行 5 维度 12 条质量规则评分，回写 dp_quality_scores 与 dp_quality_issues。
func EvaluateQualityRules(ctx context.Context, db *gorm.DB, now time.Time) (int, int, map[uint]float64, error) {
	if db == nil {
		return 0, 0, nil, errors.New("数据库连接不能为空")
	}
	plantAvg := make(map[uint]float64)

	var plants []model.Plant
	if db.Migrator().HasTable(&model.Plant{}) {
		if err := db.WithContext(ctx).Order("id").Find(&plants).Error; err != nil {
			return 0, 0, nil, fmt.Errorf("查询厂站列表失败: %w", err)
		}
	}
	if len(plants) == 0 {
		return 0, 0, plantAvg, nil
	}

	rules, err := loadActiveRules(ctx, db)
	if err != nil {
		return 0, 0, nil, err
	}
	if len(rules) == 0 {
		return 0, 0, plantAvg, nil
	}

	// 统一统计锚点：优先以数仓最新小时/日为准，避免历史演示库时间滞后造成误判。
	anchorDay := detectQualityAnchorDay(ctx, db, now)
	statDay := anchorDay
	if statDay == "" {
		statDay = now.Format("2006-01-02")
	}

	hasScoreTbl := db.Migrator().HasTable(&dpScoreRow{})
	hasIssueTbl := db.Migrator().HasTable(&dpIssueRow{})

	issuesFound := 0
	for _, p := range plants {
		dimScores := make(map[string][]float64, 5)
		var allScores []float64

		for _, rule := range rules {
			res := evalSingleRule(ctx, db, p.ID, rule.Code, statDay, now)
			score := round1(clampScore(res.score))
			dimScores[rule.Dimension] = append(dimScores[rule.Dimension], score)
			allScores = append(allScores, score)

			if hasIssueTbl {
				found, err := syncQualityIssue(ctx, db, p.ID, rule, score, res.badCount, now)
				if err != nil {
					return 0, 0, nil, err
				}
				if found {
					issuesFound++
				}
			}
		}

		if len(allScores) > 0 {
			plantAvg[p.ID] = round1(avgFloats(allScores))
		}

		if hasScoreTbl {
			for dim, vals := range dimScores {
				if len(vals) == 0 {
					continue
				}
				avgScore := round1(avgFloats(vals))
				if err := upsertQualityScore(ctx, db, p.ID, statDay, dim, avgScore); err != nil {
					return 0, 0, nil, err
				}
			}
		}
	}

	return len(rules), issuesFound, plantAvg, nil
}

func loadActiveRules(ctx context.Context, db *gorm.DB) ([]dpRuleRow, error) {
	if !db.Migrator().HasTable(&dpRuleRow{}) {
		return defaultQualityRules(), nil
	}
	var rows []dpRuleRow
	if err := db.WithContext(ctx).Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("查询质量规则失败: %w", err)
	}
	if len(rows) == 0 {
		return defaultQualityRules(), nil
	}
	active := make([]dpRuleRow, 0, len(rows))
	for _, r := range rows {
		if r.Enabled {
			active = append(active, r)
		}
	}
	if len(active) == 0 {
		return defaultQualityRules(), nil
	}
	return active, nil
}

func detectQualityAnchorDay(ctx context.Context, db *gorm.DB, now time.Time) string {
	var day string
	if db.Migrator().HasTable(&DwdWqHour{}) {
		_ = db.WithContext(ctx).Model(&DwdWqHour{}).Select("COALESCE(MAX(day), '')").Scan(&day).Error
		if day != "" {
			return day
		}
	}
	if db.Migrator().HasTable(&DwdEnergyHour{}) {
		_ = db.WithContext(ctx).Model(&DwdEnergyHour{}).Select("COALESCE(MAX(day), '')").Scan(&day).Error
		if day != "" {
			return day
		}
	}
	if maxTS, ok := queryMaxMetricTS(ctx, db); ok {
		return maxTS.Format("2006-01-02")
	}
	return now.Format("2006-01-02")
}

func evalSingleRule(ctx context.Context, db *gorm.DB, plantID uint, code, statDay string, now time.Time) ruleEvalResult {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "QR-01":
		return evalQR01MetricCoverage(ctx, db, plantID, statDay)
	case "QR-02":
		return evalQR02EffluentNotNull(ctx, db, plantID, statDay)
	case "QR-03":
		return evalQR03WqRange(ctx, db, plantID)
	case "QR-04":
		return evalQR04EnergyNonNegative(ctx, db, plantID)
	case "QR-05":
		return evalQR05NonConstantZero(ctx, db, plantID)
	case "QR-06":
		return evalQR06Freshness(ctx, db, plantID, statDay, now)
	case "QR-07":
		return evalQR07DayContinuity(ctx, db, plantID, statDay)
	case "QR-08":
		return evalQR08KwhPerKtRange(ctx, db, plantID)
	case "QR-09":
		return evalQR09DeviceConsistency(ctx, db, plantID)
	case "QR-10":
		return evalQR10WqDayConsistency(ctx, db, plantID)
	case "QR-11":
		return evalQR11HourUniqueness(ctx, db, plantID)
	case "QR-12":
		return evalQR12AlarmUniqueness(ctx, db, plantID)
	default:
		return ruleEvalResult{score: 100}
	}
}

// QR-01（完整性）：统计日 metric_points 核心指标覆盖率。
func evalQR01MetricCoverage(ctx context.Context, db *gorm.DB, plantID uint, statDay string) ruleEvalResult {
	if !db.Migrator().HasTable(&model.MetricPoint{}) {
		return ruleEvalResult{score: 100}
	}
	expected := []string{
		"inflow", "cod_in", "nh3_in", "tn_in", "tp_in",
		"cod_out", "nh3_out", "tn_out", "tp_out", "power",
	}
	dayExpr := sqlDayExpr(db, "ts")
	var cnt int64
	err := db.WithContext(ctx).Model(&model.MetricPoint{}).
		Select("COUNT(DISTINCT code)").
		Where("plant_id = ? AND "+dayExpr+" = ? AND code IN ?", plantID, statDay, expected).
		Scan(&cnt).Error
	if err != nil {
		return ruleEvalResult{score: 0, badCount: len(expected), totalRows: len(expected)}
	}
	// 若指定统计日无点位，退回全量覆盖统计避免空窗误报。
	if cnt == 0 {
		_ = db.WithContext(ctx).Model(&model.MetricPoint{}).
			Select("COUNT(DISTINCT code)").
			Where("plant_id = ? AND code IN ?", plantID, expected).
			Scan(&cnt).Error
	}
	bad := len(expected) - int(cnt)
	if bad < 0 {
		bad = 0
	}
	return ruleEvalResult{
		score:     float64(cnt) / float64(len(expected)) * 100,
		badCount:  bad,
		totalRows: len(expected),
	}
}

// QR-02（完整性）：dwd_wq_hour 四项出水指标非零有效率。
func evalQR02EffluentNotNull(ctx context.Context, db *gorm.DB, plantID uint, statDay string) ruleEvalResult {
	if !db.Migrator().HasTable(&DwdWqHour{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total int64
		Valid int64
	}
	q := db.WithContext(ctx).Model(&DwdWqHour{}).
		Select("COUNT(*) AS total, SUM(CASE WHEN cod_out > 0 AND nh3_out > 0 AND tn_out > 0 AND tp_out > 0 THEN 1 ELSE 0 END) AS valid").
		Where("plant_id = ? AND day = ?", plantID, statDay)
	_ = q.Scan(&agg).Error
	if agg.Total == 0 {
		_ = db.WithContext(ctx).Model(&DwdWqHour{}).
			Select("COUNT(*) AS total, SUM(CASE WHEN cod_out > 0 AND nh3_out > 0 AND tn_out > 0 AND tp_out > 0 THEN 1 ELSE 0 END) AS valid").
			Where("plant_id = ?", plantID).
			Scan(&agg).Error
	}
	if agg.Total == 0 {
		return ruleEvalResult{score: 0, badCount: 1}
	}
	bad := int(agg.Total - agg.Valid)
	return ruleEvalResult{score: float64(agg.Valid) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-03（准确性）：metric_points COD/NH3 值域合法率（0<=COD<=800，0<=NH3<=100）。
func evalQR03WqRange(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&model.MetricPoint{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total int64
		Valid int64
	}
	_ = db.WithContext(ctx).Model(&model.MetricPoint{}).
		Select(`COUNT(*) AS total,
			SUM(CASE
				WHEN code IN ('cod_in', 'cod_out') AND value >= 0 AND value <= 800 THEN 1
				WHEN code IN ('nh3_in', 'nh3_out') AND value >= 0 AND value <= 100 THEN 1
				ELSE 0 END) AS valid`).
		Where("plant_id = ? AND code IN ?", plantID, []string{"cod_in", "cod_out", "nh3_in", "nh3_out"}).
		Scan(&agg).Error
	if agg.Total == 0 {
		return ruleEvalResult{score: 100}
	}
	bad := int(agg.Total - agg.Valid)
	return ruleEvalResult{score: float64(agg.Valid) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-04（准确性）：dwd_energy_hour 流量与电耗非负率。
func evalQR04EnergyNonNegative(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&DwdEnergyHour{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total int64
		Valid int64
	}
	_ = db.WithContext(ctx).Model(&DwdEnergyHour{}).
		Select("COUNT(*) AS total, SUM(CASE WHEN inflow >= 0 AND power >= 0 THEN 1 ELSE 0 END) AS valid").
		Where("plant_id = ?", plantID).
		Scan(&agg).Error
	if agg.Total == 0 {
		return ruleEvalResult{score: 100}
	}
	bad := int(agg.Total - agg.Valid)
	return ruleEvalResult{score: float64(agg.Valid) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-05（准确性）：metric_points 非恒零有效波动率。
func evalQR05NonConstantZero(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&model.MetricPoint{}) {
		return ruleEvalResult{score: 100}
	}
	var rows []struct {
		Code  string
		Cnt   int64
		MinV  float64
		MaxV  float64
		NonZr int64
	}
	_ = db.WithContext(ctx).Model(&model.MetricPoint{}).
		Select("code, COUNT(*) AS cnt, MIN(value) AS min_v, MAX(value) AS max_v, SUM(CASE WHEN value <> 0 THEN 1 ELSE 0 END) AS non_zr").
		Where("plant_id = ?", plantID).
		Group("code").
		Scan(&rows).Error
	if len(rows) == 0 {
		return ruleEvalResult{score: 100}
	}
	good := 0
	for _, r := range rows {
		if r.Cnt < 2 || (r.NonZr > 0 && r.MaxV > r.MinV) {
			good++
		}
	}
	bad := len(rows) - good
	return ruleEvalResult{score: float64(good) / float64(len(rows)) * 100, badCount: bad, totalRows: len(rows)}
}

// QR-06（及时性）：dwd_wq_hour 最新小时新鲜度。
func evalQR06Freshness(ctx context.Context, db *gorm.DB, plantID uint, anchorDay string, now time.Time) ruleEvalResult {
	if !db.Migrator().HasTable(&DwdWqHour{}) {
		return ruleEvalResult{score: 100}
	}
	var latest string
	_ = db.WithContext(ctx).Model(&DwdWqHour{}).
		Select("COALESCE(MAX(hour), '')").
		Where("plant_id = ?", plantID).
		Scan(&latest).Error
	if latest == "" {
		return ruleEvalResult{score: 0, badCount: 1, totalRows: 1}
	}
	anchor, err := time.Parse("2006-01-02", anchorDay)
	if err != nil {
		anchor = now
	}
	latestTime, err := time.Parse("2006-01-02 15:04", latest)
	if err != nil {
		return ruleEvalResult{score: 90, totalRows: 1}
	}
	// 与全局最新统计日对比，滞后 24h 内满分，超出按每小时扣分。
	refEnd := anchor.Add(23 * time.Hour)
	lagHours := refEnd.Sub(latestTime).Hours()
	if lagHours <= 24 {
		return ruleEvalResult{score: 100, totalRows: 1}
	}
	score := 100 - (lagHours-24)*2
	if score < 0 {
		score = 0
	}
	bad := 0
	if score < qualityIssueThreshold {
		bad = 1
	}
	return ruleEvalResult{score: score, badCount: bad, totalRows: 1}
}

// QR-07（及时性）：dwd_energy_hour 近 7 天日覆盖连续性。
func evalQR07DayContinuity(ctx context.Context, db *gorm.DB, plantID uint, anchorDay string) ruleEvalResult {
	if !db.Migrator().HasTable(&DwdEnergyHour{}) {
		return ruleEvalResult{score: 100}
	}
	var totalDays int64
	_ = db.WithContext(ctx).Model(&DwdEnergyHour{}).
		Select("COUNT(DISTINCT day)").
		Scan(&totalDays).Error
	if totalDays == 0 {
		return ruleEvalResult{score: 100}
	}
	target := int64(7)
	if totalDays < target {
		target = totalDays
	}
	anchor, err := time.Parse("2006-01-02", anchorDay)
	if err != nil {
		return ruleEvalResult{score: 100}
	}
	startDay := anchor.AddDate(0, 0, -int(target-1)).Format("2006-01-02")
	var got int64
	_ = db.WithContext(ctx).Model(&DwdEnergyHour{}).
		Select("COUNT(DISTINCT day)").
		Where("plant_id = ? AND day >= ? AND day <= ?", plantID, startDay, anchorDay).
		Scan(&got).Error
	bad := int(target - got)
	if bad < 0 {
		bad = 0
	}
	return ruleEvalResult{score: float64(got) / float64(target) * 100, badCount: bad, totalRows: int(target)}
}

// QR-08（一致性）：dws_energy_day 吨水电耗合理区间（100..1500 kWh/kt）。
func evalQR08KwhPerKtRange(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&DwsEnergyDay{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total int64
		Valid int64
	}
	_ = db.WithContext(ctx).Model(&DwsEnergyDay{}).
		Select("COUNT(*) AS total, SUM(CASE WHEN inflow_sum > 0 AND kwh_per_kt >= 100 AND kwh_per_kt <= 1500 THEN 1 ELSE 0 END) AS valid").
		Where("plant_id = ?", plantID).
		Scan(&agg).Error
	if agg.Total == 0 {
		return ruleEvalResult{score: 100}
	}
	bad := int(agg.Total - agg.Valid)
	return ruleEvalResult{score: float64(agg.Valid) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-09（一致性）：devices 编码非空且关联有效厂站比例。
func evalQR09DeviceConsistency(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&model.Device{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total int64
		Valid int64
	}
	_ = db.WithContext(ctx).Model(&model.Device{}).
		Select("COUNT(*) AS total, SUM(CASE WHEN code IS NOT NULL AND code <> '' AND plant_id > 0 THEN 1 ELSE 0 END) AS valid").
		Where("plant_id = ?", plantID).
		Scan(&agg).Error
	if agg.Total == 0 {
		return ruleEvalResult{score: 100}
	}
	bad := int(agg.Total - agg.Valid)
	return ruleEvalResult{score: float64(agg.Valid) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-10（一致性）：dws_wq_day 出水指标非负且达标率在 0~100。
func evalQR10WqDayConsistency(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&DwsWqDay{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total int64
		Valid int64
	}
	_ = db.WithContext(ctx).Model(&DwsWqDay{}).
		Select("COUNT(*) AS total, SUM(CASE WHEN cod_out_avg >= 0 AND nh3_out_avg >= 0 AND tn_out_avg >= 0 AND tp_out_avg >= 0 AND compliant_rate >= 0 AND compliant_rate <= 100 THEN 1 ELSE 0 END) AS valid").
		Where("plant_id = ?", plantID).
		Scan(&agg).Error
	if agg.Total == 0 {
		return ruleEvalResult{score: 100}
	}
	bad := int(agg.Total - agg.Valid)
	return ruleEvalResult{score: float64(agg.Valid) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-11（唯一性）：dwd_wq_hour (plant_id, hour) 唯一率。
func evalQR11HourUniqueness(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&DwdWqHour{}) {
		return ruleEvalResult{score: 100}
	}
	var agg struct {
		Total  int64
		UniqHr int64
	}
	_ = db.WithContext(ctx).Model(&DwdWqHour{}).
		Select("COUNT(*) AS total, COUNT(DISTINCT hour) AS uniq_hr").
		Where("plant_id = ?", plantID).
		Scan(&agg).Error
	if agg.Total == 0 {
		return ruleEvalResult{score: 100}
	}
	bad := int(agg.Total - agg.UniqHr)
	return ruleEvalResult{score: float64(agg.UniqHr) / float64(agg.Total) * 100, badCount: bad, totalRows: int(agg.Total)}
}

// QR-12（唯一性）：alarms 同厂同标题同时刻无重复异常率。
func evalQR12AlarmUniqueness(ctx context.Context, db *gorm.DB, plantID uint) ruleEvalResult {
	if !db.Migrator().HasTable(&model.Alarm{}) {
		return ruleEvalResult{score: 100}
	}
	var total int64
	_ = db.WithContext(ctx).Model(&model.Alarm{}).Where("plant_id = ?", plantID).Count(&total).Error
	if total == 0 {
		return ruleEvalResult{score: 100}
	}
	var dupGroups []struct {
		Cnt int64
	}
	_ = db.WithContext(ctx).Model(&model.Alarm{}).
		Select("COUNT(*) AS cnt").
		Where("plant_id = ?", plantID).
		Group("title, created_at").
		Having("COUNT(*) > 1").
		Scan(&dupGroups).Error
	dupRows := int64(0)
	for _, g := range dupGroups {
		dupRows += g.Cnt - 1
	}
	valid := total - dupRows
	if valid < 0 {
		valid = 0
	}
	return ruleEvalResult{score: float64(valid) / float64(total) * 100, badCount: int(dupRows), totalRows: int(total)}
}

func upsertQualityScore(ctx context.Context, db *gorm.DB, plantID uint, day, dim string, score float64) error {
	var existing dpScoreRow
	res := db.WithContext(ctx).Where("plant_id = ? AND day = ? AND dimension = ?", plantID, day, dim).Limit(1).Find(&existing)
	if res.Error != nil {
		return fmt.Errorf("查询质量评分失败: %w", res.Error)
	}
	if existing.ID > 0 {
		return db.WithContext(ctx).Model(&dpScoreRow{}).Where("id = ?", existing.ID).Update("score", score).Error
	}
	return db.WithContext(ctx).Create(&dpScoreRow{
		PlantID:   plantID,
		Day:       day,
		Dimension: dim,
		Score:     score,
	}).Error
}

func syncQualityIssue(ctx context.Context, db *gorm.DB, plantID uint, rule dpRuleRow, score float64, badCount int, now time.Time) (bool, error) {
	issueCode := fmt.Sprintf("QI-ELT-%d-%s", plantID, rule.Code)
	if len(issueCode) > 32 {
		issueCode = issueCode[:32]
	}
	var existing dpIssueRow
	if err := db.WithContext(ctx).Where("code = ?", issueCode).Limit(1).Find(&existing).Error; err != nil {
		return false, fmt.Errorf("查询质量问题记录失败: %w", err)
	}

	if score < qualityIssueThreshold {
		if badCount <= 0 {
			badCount = 1
		}
		level := rule.Level
		if level <= 0 {
			level = 2
		}
		title := fmt.Sprintf("%s（%s）当前得分 %.1f", rule.Name, rule.Code, score)
		if existing.ID == 0 {
			if err := db.WithContext(ctx).Create(&dpIssueRow{
				PlantID:   plantID,
				RuleID:    rule.ID,
				Code:      issueCode,
				Title:     title,
				Dimension: rule.Dimension,
				Asset:     rule.Target,
				Level:     level,
				Count:     badCount,
				Status:    "open",
				Assignee:  "ELT自动质检",
				FoundAt:   now,
				ClosedAt:  nil,
			}).Error; err != nil {
				return false, fmt.Errorf("写入质量问题失败: %w", err)
			}
		} else {
			upd := map[string]any{
				"title":     title,
				"count":     badCount,
				"status":    "open",
				"found_at":  now,
				"closed_at": nil,
			}
			if err := db.WithContext(ctx).Model(&dpIssueRow{}).Where("id = ?", existing.ID).Updates(upd).Error; err != nil {
				return false, fmt.Errorf("更新质量问题失败: %w", err)
			}
		}
		return true, nil
	}

	// 指标恢复至阈值及以上时自动闭环既有未关闭问题。
	if existing.ID > 0 && existing.Status != "closed" {
		if err := db.WithContext(ctx).Model(&dpIssueRow{}).Where("id = ?", existing.ID).Updates(map[string]any{
			"status":    "closed",
			"closed_at": now,
		}).Error; err != nil {
			return false, fmt.Errorf("自动闭环质量问题失败: %w", err)
		}
	}
	return false, nil
}

func clampScore(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func avgFloats(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}
