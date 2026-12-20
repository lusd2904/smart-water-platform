package handler

// ext_t57_runtime_api.go 服务运行态可观测诊断只读接口（T57）。
//
// 严格遵守零演示数据铁律：Register 钩子仅挂载只读路由，
// 绝不在 Register 期执行 AutoMigrate 或任何写库操作。

import (
	"net/http"
	"runtime"
	"time"

	"swplatform/internal/httputil"
	"swplatform/internal/migrate"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/biz/data", h.bizAudit(), h.bizLoad(), bizMenuGuard("data"))
		bizR(g, http.MethodGet, "/runtime/health", "查询服务运行态诊断与连接池状态", h.dpRuntimeHealth)
	})
}

type runtimeDBHealth struct {
	Dialect        string  `json:"dialect"`
	OpenConns      int     `json:"openConns"`
	InUse          int     `json:"inUse"`
	Idle           int     `json:"idle"`
	WaitCount      int64   `json:"waitCount"`
	WaitDurationMs float64 `json:"waitDurationMs"`
}

type runtimeEltSummary struct {
	RunID          string    `json:"runId"`
	Status         string    `json:"status"`
	DurationMs     int64     `json:"durationMs"`
	DwdRows        int       `json:"dwdRows"`
	DwsRows        int       `json:"dwsRows"`
	AdsRows        int       `json:"adsRows"`
	RulesEvaluated int       `json:"rulesEvaluated"`
	StartedAt      time.Time `json:"startedAt"`
}

type runtimeHealthResp struct {
	GoVersion     string             `json:"goVersion"`
	Goroutines    int                `json:"goroutines"`
	AllocMB       float64            `json:"allocMB"`
	SysMB         float64            `json:"sysMB"`
	NumGC         uint32             `json:"numGC"`
	DB            runtimeDBHealth    `json:"db"`
	CacheMode     string             `json:"cacheMode"`
	SchemaVersion string             `json:"schemaVersion"`
	LatestElt     *runtimeEltSummary `json:"latestElt"`
}

func (h *H) dpRuntimeHealth(c *gin.Context) {
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusInternalServerError, "数据库未初始化")
		return
	}
	ctx := c.Request.Context()

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	dbInfo := runtimeDBHealth{}
	if h.DB.Dialector != nil {
		dbInfo.Dialect = h.DB.Dialector.Name()
	}
	if sqlDB, err := h.DB.DB(); err == nil && sqlDB != nil {
		stats := sqlDB.Stats()
		dbInfo.OpenConns = stats.OpenConnections
		dbInfo.InUse = stats.InUse
		dbInfo.Idle = stats.Idle
		dbInfo.WaitCount = stats.WaitCount
		dbInfo.WaitDurationMs = httputil.Round2(float64(stats.WaitDuration.Microseconds()) / 1000)
	}

	var latestElt *runtimeEltSummary
	if h.DB.WithContext(ctx).Migrator().HasTable("dp_elt_runs") {
		var row struct {
			RunID          string    `gorm:"column:run_id"`
			Status         string    `gorm:"column:status"`
			DurationMs     int64     `gorm:"column:duration_ms"`
			DwdRows        int       `gorm:"column:dwd_rows"`
			DwsRows        int       `gorm:"column:dws_rows"`
			AdsRows        int       `gorm:"column:ads_rows"`
			RulesEvaluated int       `gorm:"column:rules_evaluated"`
			StartedAt      time.Time `gorm:"column:started_at"`
		}
		res := h.DB.WithContext(ctx).
			Table("dp_elt_runs").
			Select("run_id, status, duration_ms, dwd_rows, dws_rows, ads_rows, rules_evaluated, started_at").
			Order("started_at DESC, id DESC").
			Limit(1).
			Find(&row)
		if res.Error == nil && res.RowsAffected > 0 {
			latestElt = &runtimeEltSummary{
				RunID:          row.RunID,
				Status:         row.Status,
				DurationMs:     row.DurationMs,
				DwdRows:        row.DwdRows,
				DwsRows:        row.DwsRows,
				AdsRows:        row.AdsRows,
				RulesEvaluated: row.RulesEvaluated,
				StartedAt:      row.StartedAt,
			}
		}
	}

	resp.OK(c, runtimeHealthResp{
		GoVersion:     runtime.Version(),
		Goroutines:    runtime.NumGoroutine(),
		AllocMB:       httputil.Round2(float64(ms.Alloc) / 1024 / 1024),
		SysMB:         httputil.Round2(float64(ms.Sys) / 1024 / 1024),
		NumGC:         ms.NumGC,
		DB:            dbInfo,
		CacheMode:     h.cacheStore().Mode(),
		SchemaVersion: migrate.LatestVersion(ctx, h.DB),
		LatestElt:     latestElt,
	})
}
