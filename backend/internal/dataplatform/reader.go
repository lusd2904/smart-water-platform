package dataplatform

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/cache"

	"gorm.io/gorm"
)

const adsCacheTTL = 30 * time.Second

// LoadAdsCockpit 读取指定厂站范围的驾驶舱宽表数据（30 秒缓存）。
func LoadAdsCockpit(ctx context.Context, db *gorm.DB, store *cache.Store, plantIDs []uint) ([]AdsCockpitKpi, error) {
	ids := normalizePlantIDs(plantIDs)
	if len(ids) == 0 {
		return []AdsCockpitKpi{}, nil
	}
	cacheKey := "dp:ads:cockpit:" + joinUintIDs(ids)
	if store != nil {
		var cached []AdsCockpitKpi
		if hit, err := store.GetJSON(ctx, cacheKey, &cached); err == nil && hit {
			return cached, nil
		}
	}
	var out []AdsCockpitKpi
	if err := db.WithContext(ctx).Where("plant_id IN ?", ids).Order("plant_id ASC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("读取驾驶舱宽表失败: %w", err)
	}
	if store != nil {
		_ = store.SetJSON(ctx, cacheKey, out, adsCacheTTL)
	}
	return out, nil
}

// LoadAdsOpsTrend 读取指定厂站范围近 days 天的运营综合日汇总趋势（30 秒缓存）。
func LoadAdsOpsTrend(ctx context.Context, db *gorm.DB, store *cache.Store, plantIDs []uint, days int) ([]DwsOpsDay, error) {
	ids := normalizePlantIDs(plantIDs)
	if len(ids) == 0 {
		return []DwsOpsDay{}, nil
	}
	if days <= 0 {
		days = 14
	}
	cacheKey := fmt.Sprintf("dp:ads:ops_trend:%s:%d", joinUintIDs(ids), days)
	if store != nil {
		var cached []DwsOpsDay
		if hit, err := store.GetJSON(ctx, cacheKey, &cached); err == nil && hit {
			return cached, nil
		}
	}
	var latestDay string
	_ = db.WithContext(ctx).Model(&DwsOpsDay{}).
		Select("COALESCE(MAX(day), '')").
		Where("plant_id IN ?", ids).
		Scan(&latestDay).Error
	if latestDay == "" {
		return []DwsOpsDay{}, nil
	}
	endDate, err := time.Parse("2006-01-02", latestDay)
	if err != nil {
		return nil, fmt.Errorf("解析最新运营统计日 %q 失败: %w", latestDay, err)
	}
	startDay := endDate.AddDate(0, 0, -(days - 1)).Format("2006-01-02")

	var out []DwsOpsDay
	if err := db.WithContext(ctx).
		Where("plant_id IN ? AND day >= ? AND day <= ?", ids, startDay, latestDay).
		Order("day ASC, plant_id ASC").
		Find(&out).Error; err != nil {
		return nil, fmt.Errorf("读取运营日趋势失败: %w", err)
	}
	if store != nil {
		_ = store.SetJSON(ctx, cacheKey, out, adsCacheTTL)
	}
	return out, nil
}

// LoadAdsGovReport 读取指定厂站范围与月份（空则读全月）的主管部门上报数据集（30 秒缓存）。
func LoadAdsGovReport(ctx context.Context, db *gorm.DB, store *cache.Store, plantIDs []uint, month string) ([]AdsGovReport, error) {
	ids := normalizePlantIDs(plantIDs)
	if len(ids) == 0 {
		return []AdsGovReport{}, nil
	}
	month = strings.TrimSpace(month)
	cacheKey := fmt.Sprintf("dp:ads:gov:%s:%s", joinUintIDs(ids), month)
	if store != nil {
		var cached []AdsGovReport
		if hit, err := store.GetJSON(ctx, cacheKey, &cached); err == nil && hit {
			return cached, nil
		}
	}
	q := db.WithContext(ctx).Where("plant_id IN ?", ids)
	if month != "" {
		q = q.Where("month = ?", month)
	}
	var out []AdsGovReport
	if err := q.Order("month DESC, plant_id ASC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("读取主管部门上报数据集失败: %w", err)
	}
	if store != nil {
		_ = store.SetJSON(ctx, cacheKey, out, adsCacheTTL)
	}
	return out, nil
}

// LoadAdsAssess 读取指定厂站范围的运维考核评分数据集（30 秒缓存）。
func LoadAdsAssess(ctx context.Context, db *gorm.DB, store *cache.Store, plantIDs []uint) ([]AdsAssessScore, error) {
	ids := normalizePlantIDs(plantIDs)
	if len(ids) == 0 {
		return []AdsAssessScore{}, nil
	}
	cacheKey := "dp:ads:assess:" + joinUintIDs(ids)
	if store != nil {
		var cached []AdsAssessScore
		if hit, err := store.GetJSON(ctx, cacheKey, &cached); err == nil && hit {
			return cached, nil
		}
	}
	var out []AdsAssessScore
	if err := db.WithContext(ctx).Where("plant_id IN ?", ids).Order("day DESC, plant_id ASC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("读取运维考核评分数据集失败: %w", err)
	}
	if store != nil {
		_ = store.SetJSON(ctx, cacheKey, out, adsCacheTTL)
	}
	return out, nil
}

// GetTableCounts 统计全部 9 张数仓物理表与 ELT 执行流水表的实时行数。
func GetTableCounts(db *gorm.DB) map[string]int64 {
	tables := []string{
		"dwd_wq_hour",
		"dwd_energy_hour",
		"dwd_alarm_event",
		"dws_wq_day",
		"dws_energy_day",
		"dws_ops_day",
		"ads_cockpit_kpi",
		"ads_gov_report",
		"ads_assess_score",
		"dp_elt_runs",
	}
	counts := make(map[string]int64, len(tables))
	if db == nil {
		return counts
	}
	for _, tbl := range tables {
		if !db.Migrator().HasTable(tbl) {
			counts[tbl] = 0
			continue
		}
		var n int64
		_ = db.Table(tbl).Count(&n).Error
		counts[tbl] = n
	}
	return counts
}

// LatestRun 返回最近一次 ELT 执行流水记录，无记录时返回 nil, nil。
func LatestRun(db *gorm.DB) (*DpEltRun, error) {
	if db == nil || !db.Migrator().HasTable(&DpEltRun{}) {
		return nil, nil
	}
	var run DpEltRun
	res := db.Order("started_at DESC, id DESC").Limit(1).Find(&run)
	if res.Error != nil {
		return nil, fmt.Errorf("查询最近 ELT 流水失败: %w", res.Error)
	}
	if run.ID == 0 {
		return nil, nil
	}
	return &run, nil
}

func normalizePlantIDs(ids []uint) []uint {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uint]struct{}, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func joinUintIDs(ids []uint) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(uint64(id), 10)
	}
	return strings.Join(parts, ",")
}
