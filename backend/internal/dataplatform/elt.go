package dataplatform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"swplatform/internal/cache"
	"swplatform/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// EltLockKey 分布式 ELT 执行锁键名。
	EltLockKey = "dp:elt:lock"

	eltLockTTL          = 5 * time.Minute
	defaultLookbackDays = 35
	carbonFactorKgKwh   = 0.5703

	// 城镇污水厂一级 A 出水参考限值（与 ext_t47_data_sync.go 保持一致）。
	limitCodOut = 30.0
	limitNh3Out = 1.5
	limitTnOut  = 10.0
	limitTpOut  = 0.3
)

// Engine 负责驱动 ODS→DWD→DWS→ADS 全链路幂等 ELT 与质检回写。
type Engine struct {
	DB    *gorm.DB
	Cache *cache.Store

	memMu sync.Mutex
}

// Run 执行一次完整的 ODS→DWD→DWS→ADS 幂等计算与质检任务。
// 当分布式锁或进程内锁被占用时，记录 skipped_lock 流水并立即返回 nil error。
func (e *Engine) Run(ctx context.Context, trigger string, lookbackDays int) (*DpEltRun, error) {
	if e == nil || e.DB == nil {
		return nil, errors.New("ELT 引擎数据库实例未初始化")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(trigger) == "" {
		trigger = "manual"
	}
	if lookbackDays <= 0 {
		lookbackDays = defaultLookbackDays
	}

	now := time.Now()
	runID := newEltRunID(now)
	run := &DpEltRun{
		RunID:        runID,
		TriggerMode:  trigger,
		Status:       "running",
		LookbackDays: lookbackDays,
		StartedAt:    now,
	}

	// 获取互斥锁：有 Cache 时使用 Redis/内存分布式 SetNX 锁，否则回退进程内非阻塞 TryLock。
	locked, release, lockErr := e.acquireLock(ctx, runID)
	if lockErr != nil {
		return nil, fmt.Errorf("获取 ELT 执行锁失败: %w", lockErr)
	}
	if !locked {
		fin := time.Now()
		run.Status = "skipped_lock"
		run.FinishedAt = &fin
		run.DurationMs = fin.Sub(now).Milliseconds()
		run.ErrorMsg = "已有 ELT 任务正在执行，本次跳过"
		if e.DB.Migrator().HasTable(&DpEltRun{}) {
			_ = e.DB.WithContext(ctx).Create(run).Error
		}
		return run, nil
	}
	defer release()

	hasRunTbl := e.DB.Migrator().HasTable(&DpEltRun{})
	if hasRunTbl {
		if err := e.DB.WithContext(ctx).Create(run).Error; err != nil {
			return nil, fmt.Errorf("写入 ELT 运行流水失败: %w", err)
		}
	}

	finalize := func(status string, errMsg string) {
		fin := time.Now()
		run.Status = status
		run.ErrorMsg = truncateStr(errMsg, 512)
		run.FinishedAt = &fin
		run.DurationMs = fin.Sub(now).Milliseconds()
		if hasRunTbl && run.ID > 0 {
			_ = e.DB.WithContext(context.Background()).Model(&DpEltRun{}).Where("id = ?", run.ID).Updates(map[string]any{
				"status":          run.Status,
				"dwd_rows":        run.DwdRows,
				"dws_rows":        run.DwsRows,
				"ads_rows":        run.AdsRows,
				"rules_evaluated": run.RulesEvaluated,
				"issues_found":    run.IssuesFound,
				"duration_ms":     run.DurationMs,
				"error_msg":       run.ErrorMsg,
				"finished_at":     run.FinishedAt,
			}).Error
		}
	}

	// 计算统计时间窗口：以 metric_points 最新时间作为上界锚点，确保历史演示库也能算出完整窗口。
	anchor := now
	if maxTS, ok := queryMaxMetricTS(ctx, e.DB); ok {
		anchor = maxTS
	}
	anchorDayStart := time.Date(anchor.Year(), anchor.Month(), anchor.Day(), 0, 0, 0, 0, anchor.Location())
	winStart := anchorDayStart.AddDate(0, 0, -(lookbackDays - 1))
	winEnd := anchorDayStart.AddDate(0, 0, 1)

	// 1. ODS → DWD
	dwdRows, err := e.buildDwd(ctx, winStart, winEnd, now)
	if err != nil {
		finalize("failed", err.Error())
		return run, err
	}
	run.DwdRows = dwdRows

	// 2. DWD → DWS
	dwsRows, err := e.buildDws(ctx, winStart, winEnd, now)
	if err != nil {
		finalize("failed", err.Error())
		return run, err
	}
	run.DwsRows = dwsRows

	// 3. 执行数据质量规则评分与问题自动闭环
	rulesEval, issuesFound, plantQualityAvg, err := EvaluateQualityRules(ctx, e.DB, now)
	if err != nil {
		finalize("failed", err.Error())
		return run, err
	}
	run.RulesEvaluated = rulesEval
	run.IssuesFound = issuesFound

	// 4. DWS → ADS
	adsRows, err := e.buildAds(ctx, plantQualityAvg, now)
	if err != nil {
		finalize("failed", err.Error())
		return run, err
	}
	run.AdsRows = adsRows

	// 5. 元数据与任务日志回写（目标表存在时安全更新）
	totalRows := int64(dwdRows + dwsRows + adsRows)
	durMs := time.Since(now).Milliseconds()
	e.writeBackMetadata(ctx, now, float64(durMs), totalRows)

	// 6. 失效 ADS 与驾驶舱缓存
	if e.Cache != nil {
		_ = e.Cache.DelPrefix(ctx, "dp:ads:")
		_ = e.Cache.DelPrefix(ctx, "dash:")
	}

	finalize("success", "")
	return run, nil
}

func (e *Engine) acquireLock(ctx context.Context, runID string) (bool, func(), error) {
	if e.Cache != nil {
		ok, err := e.Cache.SetNX(ctx, EltLockKey, runID, eltLockTTL)
		if err != nil || !ok {
			return false, func() {}, err
		}
		release := func() {
			rctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			val, exists, gerr := e.Cache.Get(rctx, EltLockKey)
			if gerr == nil && exists && val == runID {
				_ = e.Cache.Del(rctx, EltLockKey)
			}
		}
		return true, release, nil
	}
	if !e.memMu.TryLock() {
		return false, func() {}, nil
	}
	return true, func() { e.memMu.Unlock() }, nil
}

func (e *Engine) buildDwd(ctx context.Context, winStart, winEnd, now time.Time) (int, error) {
	total := 0
	if e.DB.Migrator().HasTable(&model.MetricPoint{}) {
		n, err := e.buildDwdWqHour(ctx, winStart, winEnd, now)
		if err != nil {
			return 0, err
		}
		total += n

		n, err = e.buildDwdEnergyHour(ctx, winStart, winEnd, now)
		if err != nil {
			return 0, err
		}
		total += n
	}
	if e.DB.Migrator().HasTable(&model.Alarm{}) {
		n, err := e.buildDwdAlarmEvent(ctx, winStart, winEnd, now)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func (e *Engine) buildDwdWqHour(ctx context.Context, winStart, winEnd, now time.Time) (int, error) {
	hourExpr := sqlHourExpr(e.DB, "ts")
	type aggRow struct {
		PlantID uint
		Hour    string
		CodIn   float64
		Nh3In   float64
		TnIn    float64
		TpIn    float64
		CodOut  float64
		Nh3Out  float64
		TnOut   float64
		TpOut   float64
		DoAvg   float64
		Mlss    float64
		Cnt     int
		HasCod  int
		HasNh3  int
		HasTn   int
		HasTp   int
	}
	wqCodes := []string{"cod_in", "nh3_in", "tn_in", "tp_in", "cod_out", "nh3_out", "tn_out", "tp_out", "do_avg", "mlss"}
	var agg []aggRow
	err := e.DB.WithContext(ctx).Model(&model.MetricPoint{}).
		Select(fmt.Sprintf(`plant_id, %s AS hour,
			COALESCE(AVG(CASE WHEN code = 'cod_in' THEN value END), 0) AS cod_in,
			COALESCE(AVG(CASE WHEN code = 'nh3_in' THEN value END), 0) AS nh3_in,
			COALESCE(AVG(CASE WHEN code = 'tn_in' THEN value END), 0) AS tn_in,
			COALESCE(AVG(CASE WHEN code = 'tp_in' THEN value END), 0) AS tp_in,
			COALESCE(AVG(CASE WHEN code = 'cod_out' THEN value END), 0) AS cod_out,
			COALESCE(AVG(CASE WHEN code = 'nh3_out' THEN value END), 0) AS nh3_out,
			COALESCE(AVG(CASE WHEN code = 'tn_out' THEN value END), 0) AS tn_out,
			COALESCE(AVG(CASE WHEN code = 'tp_out' THEN value END), 0) AS tp_out,
			COALESCE(AVG(CASE WHEN code = 'do_avg' THEN value END), 0) AS do_avg,
			COALESCE(AVG(CASE WHEN code = 'mlss' THEN value END), 0) AS mlss,
			COUNT(*) AS cnt,
			SUM(CASE WHEN code = 'cod_out' THEN 1 ELSE 0 END) AS has_cod,
			SUM(CASE WHEN code = 'nh3_out' THEN 1 ELSE 0 END) AS has_nh3,
			SUM(CASE WHEN code = 'tn_out' THEN 1 ELSE 0 END) AS has_tn,
			SUM(CASE WHEN code = 'tp_out' THEN 1 ELSE 0 END) AS has_tp`, hourExpr)).
		Where("ts >= ? AND ts < ? AND code IN ?", winStart, winEnd, wqCodes).
		Group("plant_id, " + hourExpr).
		Scan(&agg).Error
	if err != nil {
		return 0, fmt.Errorf("聚合 dwd_wq_hour 失败: %w", err)
	}
	if len(agg) == 0 {
		return 0, nil
	}

	rows := make([]DwdWqHour, 0, len(agg))
	for _, r := range agg {
		day := r.Hour
		if len(day) >= 10 {
			day = day[:10]
		}
		compliant := r.Cnt > 0
		if r.HasCod > 0 && r.CodOut > limitCodOut {
			compliant = false
		}
		if r.HasNh3 > 0 && r.Nh3Out > limitNh3Out {
			compliant = false
		}
		if r.HasTn > 0 && r.TnOut > limitTnOut {
			compliant = false
		}
		if r.HasTp > 0 && r.TpOut > limitTpOut {
			compliant = false
		}
		rows = append(rows, DwdWqHour{
			PlantID:     r.PlantID,
			Hour:        r.Hour,
			Day:         day,
			CodIn:       round2(r.CodIn),
			Nh3In:       round2(r.Nh3In),
			TnIn:        round2(r.TnIn),
			TpIn:        round2(r.TpIn),
			CodOut:      round2(r.CodOut),
			Nh3Out:      round2(r.Nh3Out),
			TnOut:       round2(r.TnOut),
			TpOut:       round2(r.TpOut),
			DoAvg:       round2(r.DoAvg),
			Mlss:        round1(r.Mlss),
			SampleCount: r.Cnt,
			Compliant:   compliant,
			UpdatedAt:   now,
		})
	}
	err = e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "hour"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"day", "cod_in", "nh3_in", "tn_in", "tp_in",
			"cod_out", "nh3_out", "tn_out", "tp_out",
			"do_avg", "mlss", "sample_count", "compliant", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 dwd_wq_hour 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) buildDwdEnergyHour(ctx context.Context, winStart, winEnd, now time.Time) (int, error) {
	hourExpr := sqlHourExpr(e.DB, "ts")
	type aggRow struct {
		PlantID uint
		Hour    string
		Inflow  float64
		Power   float64
		Pac     float64
		Carbon  float64
		Sludge  float64
		Cnt     int
	}
	codes := []string{"inflow", "power", "pac", "carbon", "sludge"}
	var agg []aggRow
	err := e.DB.WithContext(ctx).Model(&model.MetricPoint{}).
		Select(fmt.Sprintf(`plant_id, %s AS hour,
			COALESCE(SUM(CASE WHEN code = 'inflow' THEN value ELSE 0 END), 0) AS inflow,
			COALESCE(SUM(CASE WHEN code = 'power' THEN value ELSE 0 END), 0) AS power,
			COALESCE(SUM(CASE WHEN code = 'pac' THEN value ELSE 0 END), 0) AS pac,
			COALESCE(SUM(CASE WHEN code = 'carbon' THEN value ELSE 0 END), 0) AS carbon,
			COALESCE(SUM(CASE WHEN code = 'sludge' THEN value ELSE 0 END), 0) AS sludge,
			COUNT(*) AS cnt`, hourExpr)).
		Where("ts >= ? AND ts < ? AND code IN ?", winStart, winEnd, codes).
		Group("plant_id, " + hourExpr).
		Scan(&agg).Error
	if err != nil {
		return 0, fmt.Errorf("聚合 dwd_energy_hour 失败: %w", err)
	}
	if len(agg) == 0 {
		return 0, nil
	}

	rows := make([]DwdEnergyHour, 0, len(agg))
	for _, r := range agg {
		day := r.Hour
		if len(day) >= 10 {
			day = day[:10]
		}
		kwhPerKt := 0.0
		if r.Inflow > 0 {
			kwhPerKt = round2(r.Power * 1000 / r.Inflow)
		}
		rows = append(rows, DwdEnergyHour{
			PlantID:     r.PlantID,
			Hour:        r.Hour,
			Day:         day,
			Inflow:      round2(r.Inflow),
			Power:       round2(r.Power),
			Pac:         round3(r.Pac),
			Carbon:      round3(r.Carbon),
			Sludge:      round3(r.Sludge),
			KwhPerKt:    kwhPerKt,
			SampleCount: r.Cnt,
			UpdatedAt:   now,
		})
	}
	err = e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "hour"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"day", "inflow", "power", "pac", "carbon", "sludge",
			"kwh_per_kt", "sample_count", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 dwd_energy_hour 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) buildDwdAlarmEvent(ctx context.Context, winStart, winEnd, now time.Time) (int, error) {
	dayExpr := sqlDayExpr(e.DB, "created_at")
	type aggRow struct {
		PlantID uint
		Day     string
		Total   int
		Open    int
		Closed  int
		AI      int
		High    int
	}
	var agg []aggRow
	err := e.DB.WithContext(ctx).Model(&model.Alarm{}).
		Select(fmt.Sprintf(`plant_id, %s AS day,
			COUNT(*) AS total,
			SUM(CASE WHEN status IN ('open', 'ack') THEN 1 ELSE 0 END) AS open,
			SUM(CASE WHEN status = 'closed' THEN 1 ELSE 0 END) AS closed,
			SUM(CASE WHEN source = 'ai' THEN 1 ELSE 0 END) AS ai,
			SUM(CASE WHEN level = 1 THEN 1 ELSE 0 END) AS high`, dayExpr)).
		Where("created_at >= ? AND created_at < ?", winStart, winEnd).
		Group("plant_id, " + dayExpr).
		Scan(&agg).Error
	if err != nil {
		return 0, fmt.Errorf("聚合 dwd_alarm_event 失败: %w", err)
	}
	if len(agg) == 0 {
		return 0, nil
	}

	rows := make([]DwdAlarmEvent, 0, len(agg))
	for _, r := range agg {
		rows = append(rows, DwdAlarmEvent{
			PlantID:        r.PlantID,
			Day:            r.Day,
			TotalCount:     r.Total,
			OpenCount:      r.Open,
			ClosedCount:    r.Closed,
			AiCount:        r.AI,
			HighLevelCount: r.High,
			UpdatedAt:      now,
		})
	}
	err = e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"total_count", "open_count", "closed_count",
			"ai_count", "high_level_count", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 dwd_alarm_event 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) buildDws(ctx context.Context, winStart, winEnd, now time.Time) (int, error) {
	startDay := winStart.Format("2006-01-02")
	endDay := winEnd.Format("2006-01-02")
	total := 0

	wqMap, n, err := e.buildDwsWqDay(ctx, startDay, endDay, now)
	if err != nil {
		return 0, err
	}
	total += n

	energyMap, n, err := e.buildDwsEnergyDay(ctx, startDay, endDay, now)
	if err != nil {
		return 0, err
	}
	total += n

	n, err = e.buildDwsOpsDay(ctx, winStart, winEnd, wqMap, energyMap, now)
	if err != nil {
		return 0, err
	}
	total += n

	return total, nil
}

type plantDayKey struct {
	plantID uint
	day     string
}

func (e *Engine) buildDwsWqDay(ctx context.Context, startDay, endDay string, now time.Time) (map[plantDayKey]DwsWqDay, int, error) {
	out := make(map[plantDayKey]DwsWqDay)
	type aggRow struct {
		PlantID      uint
		Day          string
		CodInAvg     float64
		Nh3InAvg     float64
		CodOutAvg    float64
		Nh3OutAvg    float64
		TnOutAvg     float64
		TpOutAvg     float64
		HoursCount   int
		CompliantCnt int
	}
	var agg []aggRow
	err := e.DB.WithContext(ctx).Model(&DwdWqHour{}).
		Select(`plant_id, day,
			COALESCE(AVG(cod_in), 0) AS cod_in_avg,
			COALESCE(AVG(nh3_in), 0) AS nh3_in_avg,
			COALESCE(AVG(cod_out), 0) AS cod_out_avg,
			COALESCE(AVG(nh3_out), 0) AS nh3_out_avg,
			COALESCE(AVG(tn_out), 0) AS tn_out_avg,
			COALESCE(AVG(tp_out), 0) AS tp_out_avg,
			COUNT(*) AS hours_count,
			SUM(CASE WHEN compliant = ? THEN 1 ELSE 0 END) AS compliant_cnt`, true).
		Where("day >= ? AND day < ?", startDay, endDay).
		Group("plant_id, day").
		Scan(&agg).Error
	if err != nil {
		return out, 0, fmt.Errorf("聚合 dws_wq_day 失败: %w", err)
	}
	if len(agg) == 0 {
		return out, 0, nil
	}

	rows := make([]DwsWqDay, 0, len(agg))
	for _, r := range agg {
		month := monthOfDay(r.Day)
		removal := 0.0
		if r.CodInAvg > 0 {
			removal = round1((r.CodInAvg - r.CodOutAvg) / r.CodInAvg * 100)
			if removal < 0 {
				removal = 0
			}
		}
		compRate := 0.0
		if r.HoursCount > 0 {
			compRate = round1(float64(r.CompliantCnt) / float64(r.HoursCount) * 100)
		}
		row := DwsWqDay{
			PlantID:       r.PlantID,
			Day:           r.Day,
			Month:         month,
			CodInAvg:      round2(r.CodInAvg),
			Nh3InAvg:      round2(r.Nh3InAvg),
			CodOutAvg:     round2(r.CodOutAvg),
			Nh3OutAvg:     round2(r.Nh3OutAvg),
			TnOutAvg:      round2(r.TnOutAvg),
			TpOutAvg:      round2(r.TpOutAvg),
			CodRemovalPct: removal,
			CompliantRate: compRate,
			HoursCount:    r.HoursCount,
			UpdatedAt:     now,
		}
		rows = append(rows, row)
		out[plantDayKey{r.PlantID, r.Day}] = row
	}
	err = e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"month", "cod_in_avg", "nh3_in_avg", "cod_out_avg", "nh3_out_avg",
			"tn_out_avg", "tp_out_avg", "cod_removal_pct", "compliant_rate",
			"hours_count", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return out, 0, fmt.Errorf("写入 dws_wq_day 失败: %w", err)
	}
	return out, len(rows), nil
}

func (e *Engine) buildDwsEnergyDay(ctx context.Context, startDay, endDay string, now time.Time) (map[plantDayKey]DwsEnergyDay, int, error) {
	out := make(map[plantDayKey]DwsEnergyDay)
	type aggRow struct {
		PlantID   uint
		Day       string
		InflowSum float64
		PowerSum  float64
		PacSum    float64
		CarbonSum float64
		SludgeSum float64
	}
	var agg []aggRow
	err := e.DB.WithContext(ctx).Model(&DwdEnergyHour{}).
		Select(`plant_id, day,
			COALESCE(SUM(inflow), 0) AS inflow_sum,
			COALESCE(SUM(power), 0) AS power_sum,
			COALESCE(SUM(pac), 0) AS pac_sum,
			COALESCE(SUM(carbon), 0) AS carbon_sum,
			COALESCE(SUM(sludge), 0) AS sludge_sum`).
		Where("day >= ? AND day < ?", startDay, endDay).
		Group("plant_id, day").
		Scan(&agg).Error
	if err != nil {
		return out, 0, fmt.Errorf("聚合 dws_energy_day 失败: %w", err)
	}
	if len(agg) == 0 {
		return out, 0, nil
	}

	rows := make([]DwsEnergyDay, 0, len(agg))
	for _, r := range agg {
		kwhPerKt := 0.0
		if r.InflowSum > 0 {
			kwhPerKt = round2(r.PowerSum * 1000 / r.InflowSum)
		}
		row := DwsEnergyDay{
			PlantID:         r.PlantID,
			Day:             r.Day,
			Month:           monthOfDay(r.Day),
			InflowSum:       round2(r.InflowSum),
			PowerSum:        round2(r.PowerSum),
			PacSum:          round3(r.PacSum),
			CarbonSum:       round3(r.CarbonSum),
			SludgeSum:       round3(r.SludgeSum),
			KwhPerKt:        kwhPerKt,
			CarbonEmissionT: round3(r.PowerSum * carbonFactorKgKwh / 1000),
			UpdatedAt:       now,
		}
		rows = append(rows, row)
		out[plantDayKey{r.PlantID, r.Day}] = row
	}
	err = e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"month", "inflow_sum", "power_sum", "pac_sum", "carbon_sum",
			"sludge_sum", "kwh_per_kt", "carbon_emission_t", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return out, 0, fmt.Errorf("写入 dws_energy_day 失败: %w", err)
	}
	return out, len(rows), nil
}

func (e *Engine) buildDwsOpsDay(
	ctx context.Context,
	winStart, winEnd time.Time,
	wqMap map[plantDayKey]DwsWqDay,
	energyMap map[plantDayKey]DwsEnergyDay,
	now time.Time,
) (int, error) {
	keys := make(map[plantDayKey]struct{}, len(wqMap)+len(energyMap))
	for k := range wqMap {
		keys[k] = struct{}{}
	}
	for k := range energyMap {
		keys[k] = struct{}{}
	}

	// 设备台账汇总（按厂站快照）
	type devAgg struct {
		PlantID uint
		Total   int
		Running int
	}
	devMap := make(map[uint]devAgg)
	if e.DB.Migrator().HasTable(&model.Device{}) {
		var ds []devAgg
		if err := e.DB.WithContext(ctx).Model(&model.Device{}).
			Select("plant_id, COUNT(*) AS total, SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END) AS running").
			Group("plant_id").
			Scan(&ds).Error; err != nil {
			return 0, fmt.Errorf("汇总设备运行状态失败: %w", err)
		}
		for _, d := range ds {
			devMap[d.PlantID] = d
		}
	}

	// 告警汇总（来自 dwd_alarm_event）
	alarmMap := make(map[plantDayKey]DwdAlarmEvent)
	if e.DB.Migrator().HasTable(&DwdAlarmEvent{}) {
		var al []DwdAlarmEvent
		startDay := winStart.Format("2006-01-02")
		endDay := winEnd.Format("2006-01-02")
		if err := e.DB.WithContext(ctx).Where("day >= ? AND day < ?", startDay, endDay).Find(&al).Error; err != nil {
			return 0, fmt.Errorf("读取 dwd_alarm_event 失败: %w", err)
		}
		for _, a := range al {
			k := plantDayKey{a.PlantID, a.Day}
			alarmMap[k] = a
			keys[k] = struct{}{}
		}
	}

	// 工单汇总（按厂站 × 日）
	type woAgg struct {
		PlantID uint
		Day     string
		Total   int
		Pending int
	}
	woMap := make(map[plantDayKey]woAgg)
	if e.DB.Migrator().HasTable(&model.WorkOrder{}) {
		dayExpr := sqlDayExpr(e.DB, "created_at")
		var ws []woAgg
		if err := e.DB.WithContext(ctx).Model(&model.WorkOrder{}).
			Select(fmt.Sprintf(`plant_id, %s AS day,
				COUNT(*) AS total,
				SUM(CASE WHEN status IN ('draft', 'pending', 'processing', 'review') THEN 1 ELSE 0 END) AS pending`, dayExpr)).
			Where("created_at >= ? AND created_at < ?", winStart, winEnd).
			Group("plant_id, " + dayExpr).
			Scan(&ws).Error; err != nil {
			return 0, fmt.Errorf("聚合工单日统计失败: %w", err)
		}
		for _, w := range ws {
			k := plantDayKey{w.PlantID, w.Day}
			woMap[k] = w
			keys[k] = struct{}{}
		}
	}

	if len(keys) == 0 {
		return 0, nil
	}

	rows := make([]DwsOpsDay, 0, len(keys))
	for k := range keys {
		wq := wqMap[k]
		en := energyMap[k]
		dv := devMap[k.plantID]
		al := alarmMap[k]
		wo := woMap[k]
		rows = append(rows, DwsOpsDay{
			PlantID:          k.plantID,
			Day:              k.day,
			Month:            monthOfDay(k.day),
			InflowSum:        en.InflowSum,
			PowerSum:         en.PowerSum,
			CodOutAvg:        wq.CodOutAvg,
			Nh3OutAvg:        wq.Nh3OutAvg,
			TnOutAvg:         wq.TnOutAvg,
			TpOutAvg:         wq.TpOutAvg,
			CompliantRate:    wq.CompliantRate,
			DeviceTotal:      dv.Total,
			DeviceRunning:    dv.Running,
			AlarmTotal:       al.TotalCount,
			AlarmOpen:        al.OpenCount,
			WorkOrderTotal:   wo.Total,
			WorkOrderPending: wo.Pending,
			UpdatedAt:        now,
		})
	}
	err := e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"month", "inflow_sum", "power_sum", "cod_out_avg", "nh3_out_avg",
			"tn_out_avg", "tp_out_avg", "compliant_rate", "device_total",
			"device_running", "alarm_total", "alarm_open", "work_order_total",
			"work_order_pending", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 dws_ops_day 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) buildAds(ctx context.Context, plantQualityAvg map[uint]float64, now time.Time) (int, error) {
	total := 0

	n, err := e.buildAdsCockpitKpi(ctx, plantQualityAvg, now)
	if err != nil {
		return 0, err
	}
	total += n

	n, err = e.buildAdsGovReport(ctx, plantQualityAvg, now)
	if err != nil {
		return 0, err
	}
	total += n

	n, err = e.buildAdsAssessScore(ctx, now)
	if err != nil {
		return 0, err
	}
	total += n

	return total, nil
}

func (e *Engine) buildAdsCockpitKpi(ctx context.Context, plantQualityAvg map[uint]float64, now time.Time) (int, error) {
	var plants []model.Plant
	if e.DB.Migrator().HasTable(&model.Plant{}) {
		if err := e.DB.WithContext(ctx).Order("id").Find(&plants).Error; err != nil {
			return 0, fmt.Errorf("读取厂站档案失败: %w", err)
		}
	}
	if len(plants) == 0 {
		return 0, nil
	}

	// 读取每厂当前未闭环告警数、AI 告警数、待办工单数
	type alarmCnt struct {
		PlantID uint
		Open    int
		AI      int
	}
	alarmCntMap := make(map[uint]alarmCnt)
	if e.DB.Migrator().HasTable(&model.Alarm{}) {
		var acs []alarmCnt
		_ = e.DB.WithContext(ctx).Model(&model.Alarm{}).
			Select("plant_id, SUM(CASE WHEN status IN ('open', 'ack') THEN 1 ELSE 0 END) AS open, SUM(CASE WHEN source = 'ai' AND status IN ('open', 'ack') THEN 1 ELSE 0 END) AS ai").
			Group("plant_id").
			Scan(&acs).Error
		for _, a := range acs {
			alarmCntMap[a.PlantID] = a
		}
	}

	woPendingMap := make(map[uint]int)
	if e.DB.Migrator().HasTable(&model.WorkOrder{}) {
		var wcs []struct {
			PlantID uint
			Pending int
		}
		_ = e.DB.WithContext(ctx).Model(&model.WorkOrder{}).
			Select("plant_id, COUNT(*) AS pending").
			Where("status IN ('draft', 'pending', 'processing', 'review')").
			Group("plant_id").
			Scan(&wcs).Error
		for _, w := range wcs {
			woPendingMap[w.PlantID] = w.Pending
		}
	}

	rows := make([]AdsCockpitKpi, 0, len(plants))
	for _, p := range plants {
		var ops DwsOpsDay
		e.DB.WithContext(ctx).Where("plant_id = ?", p.ID).Order("day DESC").Limit(1).Find(&ops)

		var en DwsEnergyDay
		if ops.Day != "" {
			e.DB.WithContext(ctx).Where("plant_id = ? AND day = ?", p.ID, ops.Day).Limit(1).Find(&en)
		} else {
			e.DB.WithContext(ctx).Where("plant_id = ?", p.ID).Order("day DESC").Limit(1).Find(&en)
		}

		statDay := ops.Day
		if statDay == "" {
			statDay = en.Day
		}
		if statDay == "" {
			statDay = now.Format("2006-01-02")
		}

		inflow := en.InflowSum
		power := en.PowerSum
		kwhPerKt := en.KwhPerKt
		if kwhPerKt == 0 && inflow > 0 {
			kwhPerKt = round2(power * 1000 / inflow)
		}
		// 参考吨水成本（元/m³）：电耗折算 * 0.65 + 药耗折算 * 2.4 + 固定 0.35
		kwhPerM3 := kwhPerKt / 1000
		drugPerM3 := 0.0
		if inflow > 0 {
			drugPerM3 = (en.PacSum + en.CarbonSum) / inflow
		}
		unitCost := round2(kwhPerM3*0.65 + drugPerM3*2.4 + 0.35)

		onlineRate := 0.0
		if ops.DeviceTotal > 0 {
			onlineRate = round1(float64(ops.DeviceRunning) / float64(ops.DeviceTotal) * 100)
		}

		ac := alarmCntMap[p.ID]
		rows = append(rows, AdsCockpitKpi{
			PlantID:           p.ID,
			PlantName:         truncateStr(p.Name, 64),
			StatDay:           statDay,
			Capacity:          p.Capacity,
			Inflow:            inflow,
			Power:             power,
			Pac:               en.PacSum,
			Carbon:            en.CarbonSum,
			Sludge:            en.SludgeSum,
			KwhPerKt:          kwhPerKt,
			CodOut:            ops.CodOutAvg,
			Nh3Out:            ops.Nh3OutAvg,
			TnOut:             ops.TnOutAvg,
			TpOut:             ops.TpOutAvg,
			CompliantRate:     ops.CompliantRate,
			CarbonEmissionT:   en.CarbonEmissionT,
			UnitCostRef:       unitCost,
			DeviceOnlineRate:  onlineRate,
			DataQualityScore:  round1(plantQualityAvg[p.ID]),
			OpenAlarms:        ac.Open,
			AiAlarms:          ac.AI,
			PendingWorkOrders: woPendingMap[p.ID],
			UpdatedAt:         now,
		})
	}

	err := e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"plant_name", "stat_day", "capacity", "inflow", "power", "pac", "carbon",
			"sludge", "kwh_per_kt", "cod_out", "nh3_out", "tn_out", "tp_out",
			"compliant_rate", "carbon_emission_t", "unit_cost_ref", "device_online_rate",
			"data_quality_score", "open_alarms", "ai_alarms", "pending_work_orders", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 ads_cockpit_kpi 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) buildAdsGovReport(ctx context.Context, plantQualityAvg map[uint]float64, now time.Time) (int, error) {
	type plantMonthKey struct {
		plantID uint
		month   string
	}
	type wqAgg struct {
		PlantID uint
		Month   string
		Days    int
		CodOut  float64
		Nh3Out  float64
		TnOut   float64
		TpOut   float64
		Comp    float64
	}
	type enAgg struct {
		PlantID   uint
		Month     string
		Days      int
		InflowSum float64
		PowerSum  float64
		SludgeSum float64
		CarbonT   float64
	}

	wqMap := make(map[plantMonthKey]wqAgg)
	var ws []wqAgg
	if err := e.DB.WithContext(ctx).Model(&DwsWqDay{}).
		Select(`plant_id, month, COUNT(*) AS days,
			COALESCE(AVG(cod_out_avg), 0) AS cod_out,
			COALESCE(AVG(nh3_out_avg), 0) AS nh3_out,
			COALESCE(AVG(tn_out_avg), 0) AS tn_out,
			COALESCE(AVG(tp_out_avg), 0) AS tp_out,
			COALESCE(AVG(compliant_rate), 0) AS comp`).
		Group("plant_id, month").
		Scan(&ws).Error; err != nil {
		return 0, fmt.Errorf("聚合 ads_gov_report 水质月数据失败: %w", err)
	}
	keys := make(map[plantMonthKey]struct{})
	for _, w := range ws {
		k := plantMonthKey{w.PlantID, w.Month}
		wqMap[k] = w
		keys[k] = struct{}{}
	}

	enMap := make(map[plantMonthKey]enAgg)
	var es []enAgg
	if err := e.DB.WithContext(ctx).Model(&DwsEnergyDay{}).
		Select(`plant_id, month, COUNT(*) AS days,
			COALESCE(SUM(inflow_sum), 0) AS inflow_sum,
			COALESCE(SUM(power_sum), 0) AS power_sum,
			COALESCE(SUM(sludge_sum), 0) AS sludge_sum,
			COALESCE(SUM(carbon_emission_t), 0) AS carbon_t`).
		Group("plant_id, month").
		Scan(&es).Error; err != nil {
		return 0, fmt.Errorf("聚合 ads_gov_report 能耗月数据失败: %w", err)
	}
	for _, en := range es {
		k := plantMonthKey{en.PlantID, en.Month}
		enMap[k] = en
		keys[k] = struct{}{}
	}
	if len(keys) == 0 {
		return 0, nil
	}

	rows := make([]AdsGovReport, 0, len(keys))
	for k := range keys {
		wq := wqMap[k]
		en := enMap[k]
		days := wq.Days
		if en.Days > days {
			days = en.Days
		}
		rows = append(rows, AdsGovReport{
			PlantID:              k.plantID,
			Month:                k.month,
			DaysCount:            days,
			TotalInflowKt:        round2(en.InflowSum / 1000),
			TotalPowerMwh:        round2(en.PowerSum / 1000),
			TotalSludgeT:         round2(en.SludgeSum),
			TotalCarbonEmissionT: round3(en.CarbonT),
			AvgCodOut:            round2(wq.CodOut),
			AvgNh3Out:            round2(wq.Nh3Out),
			AvgTnOut:             round2(wq.TnOut),
			AvgTpOut:             round2(wq.TpOut),
			ComplianceRate:       round1(wq.Comp),
			QualityScore:         round1(plantQualityAvg[k.plantID]),
			UpdatedAt:            now,
		})
	}
	err := e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "month"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"days_count", "total_inflow_kt", "total_power_mwh", "total_sludge_t",
			"total_carbon_emission_t", "avg_cod_out", "avg_nh3_out", "avg_tn_out",
			"avg_tp_out", "compliance_rate", "quality_score", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 ads_gov_report 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) buildAdsAssessScore(ctx context.Context, now time.Time) (int, error) {
	if !e.DB.Migrator().HasTable(&model.Plant{}) {
		return 0, nil
	}
	var plants []model.Plant
	if err := e.DB.WithContext(ctx).Order("id").Find(&plants).Error; err != nil {
		return 0, fmt.Errorf("读取厂站列表失败: %w", err)
	}
	if len(plants) == 0 {
		return 0, nil
	}

	hasScoreTbl := e.DB.Migrator().HasTable(&dpScoreRow{})
	rows := make([]AdsAssessScore, 0, len(plants))
	for _, p := range plants {
		var ops DwsOpsDay
		e.DB.WithContext(ctx).Where("plant_id = ?", p.ID).Order("day DESC").Limit(1).Find(&ops)

		statDay := ops.Day
		if statDay == "" {
			statDay = now.Format("2006-01-02")
		}

		dimMap := make(map[string]float64, 5)
		if hasScoreTbl {
			var latestDay string
			_ = e.DB.WithContext(ctx).Model(&dpScoreRow{}).
				Select("COALESCE(MAX(day), '')").
				Where("plant_id = ?", p.ID).
				Scan(&latestDay).Error
			if latestDay != "" {
				var ss []dpScoreRow
				_ = e.DB.WithContext(ctx).Where("plant_id = ? AND day = ?", p.ID, latestDay).Find(&ss).Error
				for _, s := range ss {
					dimMap[s.Dimension] = round1(s.Score)
				}
			}
		}

		comp := dimMap["完整性"]
		acc := dimMap["准确性"]
		tim := dimMap["及时性"]
		con := dimMap["一致性"]
		uni := dimMap["唯一性"]
		// 若已有五维分值则取五维均值，否则置 0。
		composite := 0.0
		if len(dimMap) > 0 {
			vals := make([]float64, 0, len(dimMap))
			for _, v := range dimMap {
				vals = append(vals, v)
			}
			composite = round1(avgFloats(vals))
		}
		devRate := 0.0
		if ops.DeviceTotal > 0 {
			devRate = round1(float64(ops.DeviceRunning) / float64(ops.DeviceTotal) * 100)
		}

		rows = append(rows, AdsAssessScore{
			PlantID:           p.ID,
			Day:               statDay,
			CompletenessScore: comp,
			AccuracyScore:     acc,
			TimelinessScore:   tim,
			ConsistencyScore:  con,
			UniquenessScore:   uni,
			CompositeScore:    composite,
			ComplianceRate:    ops.CompliantRate,
			DeviceRunRate:     devRate,
			UpdatedAt:         now,
		})
	}
	err := e.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "plant_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"completeness_score", "accuracy_score", "timeliness_score",
			"consistency_score", "uniqueness_score", "composite_score",
			"compliance_rate", "device_run_rate", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
	if err != nil {
		return 0, fmt.Errorf("写入 ads_assess_score 失败: %w", err)
	}
	return len(rows), nil
}

func (e *Engine) writeBackMetadata(ctx context.Context, now time.Time, costMs float64, totalRows int64) {
	// 1. 回写 dp_assets：按 tbl_name 匹配真实物理表行数（区分厂站级与全局表）。
	if e.DB.Migrator().HasTable(&dpAssetRow{}) {
		counts := GetTableCounts(e.DB)
		var assets []dpAssetRow
		if err := e.DB.WithContext(ctx).Find(&assets).Error; err == nil {
			for _, a := range assets {
				tbl := strings.TrimSpace(a.Tbl)
				if _, known := counts[tbl]; !known {
					continue
				}
				var rowCnt int64
				if a.PlantID > 0 {
					e.DB.WithContext(ctx).Table(tbl).Where("plant_id = ?", a.PlantID).Count(&rowCnt)
				} else {
					rowCnt = counts[tbl]
				}
				sizeMB := 0.0
				if rowCnt > 0 && a.Fields > 0 {
					sizeMB = round2(float64(rowCnt) * float64(a.Fields) * 8 / 1048576)
				}
				_ = e.DB.WithContext(ctx).Model(&dpAssetRow{}).Where("id = ?", a.ID).Updates(map[string]any{
					"rows":       rowCnt,
					"size_mb":    sizeMB,
					"updated_at": now,
				}).Error
			}
		}
	}

	// 2. 更新 dp_metric_jobs 执行状态与耗时。
	if e.DB.Migrator().HasTable(&dpMetricJobRow{}) {
		_ = e.DB.WithContext(ctx).Model(&dpMetricJobRow{}).Where("1 = 1").Updates(map[string]any{
			"last_run": now,
			"cost_ms":  round1(costMs),
			"status":   "success",
		}).Error
	}

	// 3. 追加真实 dp_job_logs 流水记录。
	if e.DB.Migrator().HasTable(&dpJobLogRow{}) {
		_ = e.DB.WithContext(ctx).Create(&dpJobLogRow{
			PlantID: 0,
			Name:    "数据中台ODS-DWD-DWS-ADS定时ELT",
			Kind:    "计算",
			StartAt: now,
			Seconds: round2(costMs / 1000),
			Rows:    totalRows,
			Status:  "success",
			Msg:     fmt.Sprintf("ELT 完成，写入/更新 %d 行，耗时 %.0f ms", totalRows, costMs),
		}).Error
	}
}

// sqlHourExpr 返回兼容 MySQL 8.0（ONLY_FULL_GROUP_BY）与 SQLite 的小时截断表达式。
func sqlHourExpr(db *gorm.DB, col string) string {
	if db.Dialector.Name() == "mysql" {
		return fmt.Sprintf("DATE_FORMAT(%s, '%%Y-%%m-%%d %%H:00')", col)
	}
	return fmt.Sprintf("substr(%s, 1, 13) || ':00'", col)
}

// sqlDayExpr 返回兼容 MySQL 8.0 与 SQLite 的日期截断表达式。
func sqlDayExpr(db *gorm.DB, col string) string {
	if db.Dialector.Name() == "mysql" {
		return fmt.Sprintf("DATE_FORMAT(%s, '%%Y-%%m-%%d')", col)
	}
	return fmt.Sprintf("substr(%s, 1, 10)", col)
}

// queryMaxMetricTS 安全查询 metric_points 最大时间戳，兼容 SQLite 字符串与 MySQL DATETIME。
func queryMaxMetricTS(ctx context.Context, db *gorm.DB) (time.Time, bool) {
	if !db.Migrator().HasTable(&model.MetricPoint{}) {
		return time.Time{}, false
	}
	var raw sql.NullString
	if err := db.WithContext(ctx).Model(&model.MetricPoint{}).Select("MAX(ts)").Scan(&raw).Error; err != nil || !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return time.Time{}, false
	}
	s := strings.TrimSpace(raw.String)
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func newEltRunID(now time.Time) string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("elt-%d-%s", now.UnixNano(), hex.EncodeToString(buf))
}

func monthOfDay(day string) string {
	if len(day) >= 7 {
		return day[:7]
	}
	return day
}

func truncateStr(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
