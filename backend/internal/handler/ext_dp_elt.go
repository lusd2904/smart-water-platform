package handler

// ext_dp_elt.go 数据中台（T55）ELT 控制接口、ADS 统一读取接口、AI 语义层摘要与周期调度器。
//
// 严格遵守零演示数据铁律：Register 钩子仅执行数仓物理表 AutoMigrate 建表与路由挂载，
// 绝不在 Register 内触发 Engine.Run 或写入任何业务行。

import (
	"context"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"time"

	"swplatform/internal/cache"
	"swplatform/internal/dataplatform"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	dpDefaultELTIntervalMin = 15
	dpDefaultLookbackDays   = 35
	dpStartupDelay          = 3 * time.Second
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if h != nil && h.DB != nil {
			if err := dataplatform.AutoMigrate(h.DB); err != nil {
				log.Printf("[dataplatform] 自动迁移数仓物理表失败: %v", err)
			}
		}

		// 业务办理端（/api/biz/data/*），受 data 菜单权限及按钮权限控制
		b := a.Group("/biz", h.bizAudit(), h.bizLoad())
		dg := b.Group("/data", bizMenuGuard("data"))
		bizR(dg, http.MethodGet, "/elt/status", "查询数据中台ELT状态", h.dpEltStatus)
		bizR(dg, http.MethodPost, "/elt/run", "手动触发数据中台ELT", bizNeed("data.quality.fix"), h.dpEltRun)
		bizR(dg, http.MethodPost, "/quality/execute", "手动执行质量规则引擎", bizNeed("data.quality.fix"), h.dpQualityExecute)
		bizR(dg, http.MethodGet, "/ads/cockpit", "查询ADS驾驶舱宽表", h.dpAdsCockpit)
		bizR(dg, http.MethodGet, "/ads/gov-report", "查询ADS上报汇总宽表", h.dpAdsGovReport)
		bizR(dg, http.MethodGet, "/ads/assess", "查询ADS考核评分宽表", h.dpAdsAssess)

		// 兼容旧路径只读入口
		a.GET("/data/elt/status", func(c *gin.Context) {
			c.Header("X-SW-Deprecated-Route", "/api/biz/data/*")
			c.Next()
		}, h.dpEltStatus)

		// AI 语义层权威宽表摘要
		a.GET("/ai/ads/summary", h.aiAdsSummary)
	})
}

func (h *H) dpEltIntervalMin() int {
	if h != nil && h.Config != nil && h.Config.DPELTIntervalMin >= 0 {
		return h.Config.DPELTIntervalMin
	}
	return dpDefaultELTIntervalMin
}

func (h *H) dpEltStatus(c *gin.Context) {
	latest, err := dataplatform.LatestRun(h.DB)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询最近 ELT 执行记录失败："+err.Error())
		return
	}
	_, locked, err := h.cacheStore().Get(c.Request.Context(), dataplatform.EltLockKey)
	if err != nil {
		locked = false
	}
	resp.OK(c, gin.H{
		"latestRun":       latest,
		"warehouseTables": dataplatform.GetTableCounts(h.DB),
		"lockKey":         dataplatform.EltLockKey,
		"locked":          locked,
		"intervalMin":     h.dpEltIntervalMin(),
	})
}

func (h *H) dpEltRun(c *gin.Context) {
	var in struct {
		LookbackDays int `json:"lookbackDays"`
	}
	if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	lookbackDays := in.LookbackDays
	if lookbackDays <= 0 {
		lookbackDays = dpDefaultLookbackDays
	}
	engine := &dataplatform.Engine{
		DB:    h.DB,
		Cache: h.dataCacheStore(),
	}
	run, err := engine.Run(c.Request.Context(), "manual", lookbackDays)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行数据中台 ELT 失败："+err.Error())
		return
	}
	if run != nil && run.Status == "success" {
		h.invalidateDashboardCache()
	}
	resp.OK(c, run)
}

func (h *H) dpQualityExecute(c *gin.Context) {
	rulesEval, issuesFound, plantAvg, err := dataplatform.EvaluateQualityRules(c.Request.Context(), h.DB, time.Now())
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "执行质量规则引擎失败："+err.Error())
		return
	}
	resp.OK(c, gin.H{
		"rulesEvaluated": rulesEval,
		"issuesFound":    issuesFound,
		"plantAvg":       plantAvg,
	})
}

func (h *H) dpAdsCockpit(c *gin.Context) {
	sc := mw.Get(c)
	rows, err := dataplatform.LoadAdsCockpit(c.Request.Context(), h.DB, h.dataCacheStore(), sc.PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询驾驶舱宽表失败："+err.Error())
		return
	}
	resp.OK(c, rows)
}

func (h *H) dpAdsGovReport(c *gin.Context) {
	sc := mw.Get(c)
	rows, err := dataplatform.LoadAdsGovReport(c.Request.Context(), h.DB, h.dataCacheStore(), sc.PlantIDs, c.Query("month"))
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询上报汇总宽表失败："+err.Error())
		return
	}
	resp.OK(c, rows)
}

func (h *H) dpAdsAssess(c *gin.Context) {
	sc := mw.Get(c)
	rows, err := dataplatform.LoadAdsAssess(c.Request.Context(), h.DB, h.dataCacheStore(), sc.PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询考核评分宽表失败："+err.Error())
		return
	}
	resp.OK(c, rows)
}

func (h *H) aiAdsSummary(c *gin.Context) {
	sc := mw.Get(c)
	ctx := c.Request.Context()
	store := h.dataCacheStore()

	cockpit, err := dataplatform.LoadAdsCockpit(ctx, h.DB, store, sc.PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取驾驶舱宽表摘要失败："+err.Error())
		return
	}
	govReport, err := dataplatform.LoadAdsGovReport(ctx, h.DB, store, sc.PlantIDs, c.Query("month"))
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取上报汇总宽表摘要失败："+err.Error())
		return
	}
	assess, err := dataplatform.LoadAdsAssess(ctx, h.DB, store, sc.PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取考核评分宽表摘要失败："+err.Error())
		return
	}

	if len(cockpit) > 0 {
		var sumQ float64
		var latest time.Time
		for _, row := range cockpit {
			sumQ += row.DataQualityScore
			if row.UpdatedAt.After(latest) {
				latest = row.UpdatedAt
			}
		}
		for _, row := range govReport {
			if row.UpdatedAt.After(latest) {
				latest = row.UpdatedAt
			}
		}
		for _, row := range assess {
			if row.UpdatedAt.After(latest) {
				latest = row.UpdatedAt
			}
		}
		var asOf any
		if !latest.IsZero() {
			asOf = latest.Format(time.RFC3339)
		}
		resp.OK(c, gin.H{
			"dataSource":      "ads",
			"cockpit":         cockpit,
			"govReport":       govReport,
			"assess":          assess,
			"avgQualityScore": math.Round(sumQ/float64(len(cockpit))*10) / 10,
			"asOf":            asOf,
		})
		return
	}

	// ADS 尚未产出时回退读取 ODS 实时基础台账摘要
	fallbackCockpit, avgQuality, asOf := h.buildOdsFallbackSummary(ctx, sc.PlantIDs)
	resp.OK(c, gin.H{
		"dataSource":      "ods_fallback",
		"cockpit":         fallbackCockpit,
		"govReport":       govReport,
		"assess":          assess,
		"avgQualityScore": avgQuality,
		"asOf":            asOf,
	})
}

func (h *H) buildOdsFallbackSummary(ctx context.Context, plantIDs []uint) ([]dataplatform.AdsCockpitKpi, float64, any) {
	out := make([]dataplatform.AdsCockpitKpi, 0)
	if h == nil || h.DB == nil || len(plantIDs) == 0 {
		return out, 0, nil
	}
	if !h.DB.Migrator().HasTable(&model.Plant{}) {
		return out, 0, nil
	}
	var plants []model.Plant
	if err := h.DB.WithContext(ctx).Where("id IN ?", plantIDs).Order("id ASC").Find(&plants).Error; err != nil || len(plants) == 0 {
		return out, 0, nil
	}

	type alarmAgg struct {
		PlantID uint
		Open    int
		AI      int
	}
	alarmMap := make(map[uint]alarmAgg)
	if h.DB.Migrator().HasTable(&model.Alarm{}) {
		var rows []alarmAgg
		_ = h.DB.WithContext(ctx).Model(&model.Alarm{}).
			Select("plant_id, SUM(CASE WHEN status IN ('open', 'ack') THEN 1 ELSE 0 END) AS open, SUM(CASE WHEN source = 'ai' AND status IN ('open', 'ack') THEN 1 ELSE 0 END) AS ai").
			Where("plant_id IN ?", plantIDs).
			Group("plant_id").
			Scan(&rows).Error
		for _, r := range rows {
			alarmMap[r.PlantID] = r
		}
	}

	type woAgg struct {
		PlantID uint
		Pending int
	}
	woMap := make(map[uint]int)
	if h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		var rows []woAgg
		_ = h.DB.WithContext(ctx).Model(&model.WorkOrder{}).
			Select("plant_id, SUM(CASE WHEN status IN ('draft', 'pending', 'processing', 'review') THEN 1 ELSE 0 END) AS pending").
			Where("plant_id IN ?", plantIDs).
			Group("plant_id").
			Scan(&rows).Error
		for _, r := range rows {
			woMap[r.PlantID] = r.Pending
		}
	}

	type devAgg struct {
		PlantID uint
		Total   int
		Running int
	}
	devMap := make(map[uint]devAgg)
	if h.DB.Migrator().HasTable(&model.Device{}) {
		var rows []devAgg
		_ = h.DB.WithContext(ctx).Model(&model.Device{}).
			Select("plant_id, COUNT(*) AS total, SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END) AS running").
			Where("plant_id IN ?", plantIDs).
			Group("plant_id").
			Scan(&rows).Error
		for _, r := range rows {
			devMap[r.PlantID] = r
		}
	}

	qualityMap := make(map[uint]float64)
	if h.DB.Migrator().HasTable(&DpScore{}) {
		type qAgg struct {
			PlantID uint
			Avg     float64
		}
		var rows []qAgg
		_ = h.DB.WithContext(ctx).Model(&DpScore{}).
			Select("plant_id, AVG(score) AS avg").
			Where("plant_id IN ?", plantIDs).
			Group("plant_id").
			Scan(&rows).Error
		for _, r := range rows {
			qualityMap[r.PlantID] = math.Round(r.Avg*10) / 10
		}
	}

	now := time.Now()
	today := now.Format("2006-01-02")
	var sumQ float64
	out = make([]dataplatform.AdsCockpitKpi, 0, len(plants))
	for _, p := range plants {
		al := alarmMap[p.ID]
		dv := devMap[p.ID]
		onlineRate := 0.0
		if dv.Total > 0 {
			onlineRate = math.Round(float64(dv.Running)/float64(dv.Total)*1000) / 10
		}
		qs := qualityMap[p.ID]
		sumQ += qs
		out = append(out, dataplatform.AdsCockpitKpi{
			PlantID:           p.ID,
			PlantName:         p.Name,
			StatDay:           today,
			Capacity:          p.Capacity,
			DeviceOnlineRate:  onlineRate,
			DataQualityScore:  qs,
			OpenAlarms:        al.Open,
			AiAlarms:          al.AI,
			PendingWorkOrders: woMap[p.ID],
			UpdatedAt:         now,
		})
	}
	return out, math.Round(sumQ/float64(len(plants))*10) / 10, now.Format(time.RFC3339)
}

func dpHasPlants(db *gorm.DB) bool {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return false
	}
	var cnt int64
	if err := db.Model(&model.Plant{}).Count(&cnt).Error; err != nil {
		return false
	}
	return cnt > 0
}

// StartDataPlatformScheduler 启动数据中台周期 ELT 调度器（仅在 intervalMin > 0 且 db 非空时启动）。
// 启动后先延迟 3 秒避开建表竞争，若库内存在厂站则执行一轮 startup ELT，
// 随后按 intervalMin 分钟周期执行 scheduled ELT，依赖 Redis/内存分布式锁防多副本重入，并在 ctx 取消时优雅退出。
func StartDataPlatformScheduler(ctx context.Context, db *gorm.DB, store *cache.Store, intervalMin int) {
	if intervalMin <= 0 || db == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	engine := &dataplatform.Engine{
		DB:    db,
		Cache: store,
	}
	go func() {
		timer := time.NewTimer(dpStartupDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			log.Printf("[dataplatform] 周期调度器启动前收到退出信号，已停止")
			return
		case <-timer.C:
		}

		if dpHasPlants(db) {
			if run, err := engine.Run(ctx, "startup", dpDefaultLookbackDays); err != nil {
				log.Printf("[dataplatform] 启动预热 ELT 执行失败: %v", err)
			} else if run != nil && run.Status != "skipped_lock" {
				log.Printf("[dataplatform] 启动预热 ELT 完成: runId=%s status=%s dwd=%d dws=%d ads=%d duration=%dms",
					run.RunID, run.Status, run.DwdRows, run.DwsRows, run.AdsRows, run.DurationMs)
			}
		}

		ticker := time.NewTicker(time.Duration(intervalMin) * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				log.Printf("[dataplatform] 周期调度器收到退出信号，已停止")
				return
			case <-ticker.C:
				if ctx.Err() != nil {
					return
				}
				if !dpHasPlants(db) {
					continue
				}
				if run, err := engine.Run(ctx, "scheduled", dpDefaultLookbackDays); err != nil {
					log.Printf("[dataplatform] 周期 ELT 执行失败: %v", err)
				} else if run != nil && run.Status != "skipped_lock" {
					log.Printf("[dataplatform] 周期 ELT 完成: runId=%s status=%s dwd=%d dws=%d ads=%d duration=%dms",
						run.RunID, run.Status, run.DwdRows, run.DwsRows, run.AdsRows, run.DurationMs)
				}
			}
		}
	}()
}
