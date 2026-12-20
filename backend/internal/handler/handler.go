// Package handler HTTP 接口
package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/config"
	"swplatform/internal/dataplatform"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/seed"
	"swplatform/internal/ts"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// extRoutes 各业务模块在自己的 ext_<模块>.go 中通过 init() 追加路由，避免多人同时修改本文件
var extRoutes []func(h *H, a *gin.RouterGroup)

// AddRoutes 供模块文件在 init() 中调用
func AddRoutes(f func(h *H, a *gin.RouterGroup)) { extRoutes = append(extRoutes, f) }

// publicRoutes 免登录接口（挂在 /api/open 下，如公众信息公开、预约与投诉提交），只能返回可公开数据
var publicRoutes []func(h *H, p *gin.RouterGroup)

// AddPublicRoutes 供模块文件在 init() 中注册免登录接口
func AddPublicRoutes(f func(h *H, p *gin.RouterGroup)) { publicRoutes = append(publicRoutes, f) }

type H struct {
	DB       *gorm.DB
	Signer   *auth.Signer
	TS       ts.Store
	AI       *ai.Engine
	Cache    *cache.Store
	DemoSeed *bool
	Config   *config.Config
}

var (
	fallbackCacheOnce sync.Once
	fallbackCache     *cache.Store
)

// DemoSeedEnabled 返回当前实例是否启用演示数据写入与校准。
func (h *H) DemoSeedEnabled() bool {
	if h != nil && h.DemoSeed != nil {
		return *h.DemoSeed
	}
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("SW_SEED_DEMO")), "false")
}

const (
	dashboardCacheTTL  = 15 * time.Second
	metricDefsCacheTTL = 60 * time.Second
	metricDefsCacheKey = "meta:metric_defs"
)

func (h *H) cacheStore() *cache.Store {
	if h != nil && h.Cache != nil {
		return h.Cache
	}
	fallbackCacheOnce.Do(func() {
		fallbackCache = cache.NewMemory()
	})
	return fallbackCache
}

// dataCacheStore 返回显式绑定的缓存实例，用于热数据与驾驶舱缓存。
// 当未注入 h.Cache（例如使用独立内存库且不传 Cache 的存量单测）时返回 nil，避免跨实例串缓存。
func (h *H) dataCacheStore() *cache.Store {
	if h != nil && h.Cache != nil {
		return h.Cache
	}
	return nil
}

// invalidateDashboardCache 清理驾驶舱相关热缓存（dash: 前缀）。
func (h *H) invalidateDashboardCache() {
	store := h.dataCacheStore()
	if store == nil {
		return
	}
	_ = store.DelPrefix(context.Background(), "dash:")
}

func groupDashboardCacheKey(orgID uint, plantIDs []uint) string {
	cp := make([]uint, len(plantIDs))
	copy(cp, plantIDs)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	parts := make([]string, len(cp))
	for i, id := range cp {
		parts[i] = strconv.FormatUint(uint64(id), 10)
	}
	return fmt.Sprintf("dash:group:%d:%s", orgID, strings.Join(parts, ","))
}

func (h *H) Register(r *gin.Engine) {
	if h.Config != nil {
		mw.SetAllowTileQueryToken(h.Config.AllowTileQueryToken)
	}
	api := r.Group("/api")
	api.GET("/health", func(c *gin.Context) { resp.OK(c, gin.H{"status": "up", "model": h.AI.DisplayName()}) })
	api.POST("/auth/login", h.login)
	open := api.Group("/open")
	for _, f := range publicRoutes {
		f(h, open)
	}
	a := api.Group("", mw.Auth(h.Signer, h.DB))
	a.GET("/auth/me", h.me)
	a.POST("/auth/logout", h.logout)
	a.GET("/orgs/tree", h.orgTree)
	a.GET("/nav", h.nav)
	a.GET("/dashboard/group", h.groupDashboard)
	a.GET("/plants", h.plants)
	a.GET("/plants/:id/overview", h.plantOverview)
	a.GET("/plants/:id/units", h.plantUnits)
	a.GET("/plants/:id/devices", h.devices)
	a.GET("/plants/:id/series", h.series)
	a.GET("/metrics/defs", h.metricDefs)
	a.POST("/metrics/query", h.metricQuery)
	a.GET("/alarms", h.alarms)
	a.PATCH("/alarms/:id", h.alarmUpdate)
	a.GET("/workorders", h.workorders)
	a.POST("/workorders", mw.RequirePerm(h.DB, "workorder.create"), h.workorderCreate)
	a.PATCH("/workorders/:id", h.workorderUpdate)
	a.GET("/ai/models", h.aiModels)
	a.POST("/ai/ask", mw.RequirePerm(h.DB, "ai.use"), h.aiRateLimit(), h.aiAsk)
	a.GET("/ai/reports", h.reportList)
	a.POST("/ai/reports", mw.RequirePerm(h.DB, "report.save"), h.reportSave)
	a.POST("/ai/reports/:id/run", h.reportRun)
	h.RegisterNetwork(a)
	for _, f := range extRoutes {
		f(h, a)
	}
}

// hasAnyPerm 实时校验角色权限（与 mw.RequirePerm 口径一致：admin 或 * 或命中任一权限码即放行）。
func (h *H) hasAnyPerm(roleCode string, perms ...string) bool {
	if roleCode == "admin" {
		return true
	}
	if h == nil || h.DB == nil || roleCode == "" {
		return false
	}
	var r model.Role
	if h.DB.Select("perms").Where("code = ?", roleCode).First(&r).Error != nil {
		return false
	}
	raw := strings.TrimSpace(r.Perms)
	if raw == "*" {
		return true
	}
	want := make(map[string]bool, len(perms))
	for _, p := range perms {
		if p = strings.TrimSpace(p); p != "" {
			want[p] = true
		}
	}
	for _, item := range strings.Split(raw, ",") {
		p := strings.TrimSpace(item)
		if p == "*" || want[p] {
			return true
		}
	}
	return false
}

// aiRateLimit 对 AI 推理/生成/问数类接口按用户做分钟与小时双窗口限流。
func (h *H) aiRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := mw.Get(c)
		perMin := 30
		perHour := 300
		if h.Config != nil {
			if h.Config.AIRatePerMin > 0 {
				perMin = h.Config.AIRatePerMin
			}
			if h.Config.AIRatePerHour > 0 {
				perHour = h.Config.AIRatePerHour
			}
		}
		ctx := c.Request.Context()
		store := h.cacheStore()
		uid := strconv.FormatUint(uint64(sc.UserID), 10)
		if n, err := store.IncrWindow(ctx, "ai:rl:min:"+uid, time.Minute); err == nil && n > int64(perMin) {
			h.recordAudit(c, "ai.ratelimit", c.Request.URL.Path, fmt.Sprintf("AI 每分钟调用超限（%d/%d）", n, perMin), http.StatusTooManyRequests)
			resp.Fail(c, http.StatusTooManyRequests, "AI 调用过于频繁，请稍后再试")
			return
		}
		if n, err := store.IncrWindow(ctx, "ai:rl:hr:"+uid, time.Hour); err == nil && n > int64(perHour) {
			h.recordAudit(c, "ai.ratelimit", c.Request.URL.Path, fmt.Sprintf("AI 每小时调用超限（%d/%d）", n, perHour), http.StatusTooManyRequests)
			resp.Fail(c, http.StatusTooManyRequests, "AI 调用过于频繁，请稍后再试")
			return
		}
		c.Next()
	}
}

// canAccessReportTemplate 校验报表模板的组织归属隔离权限。
func (h *H) canAccessReportTemplate(sc *mw.Scope, tpl model.ReportTemplate) bool {
	if sc == nil {
		return false
	}
	if sc.Role == "admin" {
		return true
	}
	creator := strings.TrimSpace(tpl.Creator)
	if creator == "" || creator == "系统" || creator == "系统初始化" || creator == "系统预置" {
		return true
	}
	if h == nil || h.DB == nil {
		return false
	}
	var u model.User
	if sc.UserID > 0 && h.DB.Select("id, username, name").Limit(1).Find(&u, sc.UserID).Error == nil && u.ID > 0 {
		if creator == u.Username || (u.Name != "" && creator == u.Name) {
			return true
		}
	}
	if sc.Org.Path == "" {
		return false
	}
	var creators []model.User
	if h.DB.Select("id, org_id").Where("username = ? OR name = ?", creator, creator).Find(&creators).Error != nil || len(creators) == 0 {
		return false
	}
	orgIDs := make([]uint, 0, len(creators))
	for _, cu := range creators {
		if cu.OrgID > 0 {
			orgIDs = append(orgIDs, cu.OrgID)
		}
	}
	if len(orgIDs) == 0 {
		return false
	}
	var orgs []model.Org
	if h.DB.Select("id, path").Where("id IN ?", orgIDs).Find(&orgs).Error != nil {
		return false
	}
	for _, o := range orgs {
		if o.Path != "" && strings.HasPrefix(o.Path, sc.Org.Path) {
			return true
		}
	}
	return false
}

// ---------- 认证 ----------
// setAuthCookie 写入或清除 HttpOnly 会话 Cookie。
func (h *H) setAuthCookie(c *gin.Context, tok string, maxAge int) {
	sameSite := http.SameSiteLaxMode
	secureMode := "auto"
	if h != nil && h.Config != nil {
		switch strings.ToLower(strings.TrimSpace(h.Config.CookieSameSite)) {
		case "strict":
			sameSite = http.SameSiteStrictMode
		case "none":
			sameSite = http.SameSiteNoneMode
		default:
			sameSite = http.SameSiteLaxMode
		}
		switch strings.ToLower(strings.TrimSpace(h.Config.CookieSecureMode)) {
		case "true":
			secureMode = "true"
		case "false":
			secureMode = "false"
		default:
			secureMode = "auto"
		}
	}
	var secure bool
	switch secureMode {
	case "true":
		secure = true
	case "false":
		secure = false
	default:
		secure = (c.Request != nil && c.Request.TLS != nil) || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
	}
	if sameSite == http.SameSiteNoneMode {
		secure = true
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     mw.AuthCookieName,
		Value:    tok,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: sameSite,
		Secure:   secure,
	})
}

func (h *H) login(c *gin.Context) {
	var in struct{ Username, Password string }
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	ip := c.ClientIP()
	uname := strings.TrimSpace(in.Username)
	maxFails, lockMin, ipPer5Min := 10, 10, 30
	if h.Config != nil {
		if h.Config.LoginMaxFails > 0 {
			maxFails = h.Config.LoginMaxFails
		}
		if h.Config.LoginLockMin > 0 {
			lockMin = h.Config.LoginLockMin
		}
		if h.Config.LoginIPPer5Min > 0 {
			ipPer5Min = h.Config.LoginIPPer5Min
		}
	}
	ctx := c.Request.Context()
	store := h.cacheStore()
	lockKey := "auth:lock:" + ip + ":" + uname
	failKey := "auth:fail:" + ip + ":" + uname
	ipKey := "auth:ip:" + ip

	if _, locked, err := store.Get(ctx, lockKey); err == nil && locked {
		h.recordAuditWithUser(c, 0, uname, "", "auth.login.locked", c.Request.URL.Path, "登录失败次数过多，账号与IP已临时锁定", http.StatusTooManyRequests)
		resp.Fail(c, http.StatusTooManyRequests, "登录失败次数过多，请稍后再试")
		return
	}
	if n, err := store.IncrWindow(ctx, ipKey, 5*time.Minute); err == nil && n > int64(ipPer5Min) {
		h.recordAuditWithUser(c, 0, uname, "", "auth.login.ratelimit", c.Request.URL.Path, fmt.Sprintf("单IP登录请求超限（%d/%d）", n, ipPer5Min), http.StatusTooManyRequests)
		resp.Fail(c, http.StatusTooManyRequests, "登录请求过于频繁，请稍后再试")
		return
	}

	var u model.User
	found := uname != "" && h.DB.Where("username = ?", uname).First(&u).Error == nil
	if found && h.DB.Migrator().HasColumn(&model.User{}, "disabled") {
		var row struct {
			Disabled bool `gorm:"column:disabled"`
		}
		if h.DB.Model(&model.User{}).Select("disabled").Where("id = ?", u.ID).Take(&row).Error == nil && row.Disabled {
			h.recordAuditWithUser(c, u.ID, u.Username, "", "auth.login.disabled", c.Request.URL.Path, "账号已禁用，拒绝登录", http.StatusForbidden)
			resp.Fail(c, http.StatusForbidden, "账号已禁用，请联系管理员")
			return
		}
	}
	if !found || !auth.Check(u.Password, in.Password) {
		failCnt, _ := store.IncrWindow(ctx, failKey, 5*time.Minute)
		if failCnt >= int64(maxFails) {
			_ = store.Set(ctx, lockKey, "1", time.Duration(lockMin)*time.Minute)
		}
		h.recordAuditWithUser(c, 0, uname, "", "auth.login.fail", c.Request.URL.Path, fmt.Sprintf("用户名或密码错误（失败次数 %d）", failCnt), http.StatusUnauthorized)
		resp.Fail(c, http.StatusUnauthorized, "用户名或密码错误")
		return
	}

	_ = store.Del(ctx, failKey)
	var r model.Role
	h.DB.First(&r, u.RoleID)
	tok, err := h.Signer.SignWithVersion(u.ID, u.OrgID, r.Code, u.TokenVersion)
	if err != nil {
		h.recordAuditWithUser(c, u.ID, u.Username, r.Code, "auth.login.error", c.Request.URL.Path, "签发登录令牌失败", http.StatusInternalServerError)
		resp.Fail(c, http.StatusInternalServerError, "签发登录令牌失败")
		return
	}
	u.Role = &r
	h.setAuthCookie(c, tok, 43200)
	h.recordAuditWithUser(c, u.ID, u.Username, r.Code, "auth.login.ok", c.Request.URL.Path, "登录成功", http.StatusOK)
	resp.OK(c, gin.H{"token": tok, "user": u})
}

func (h *H) logout(c *gin.Context) {
	sc := mw.Get(c)
	var ttl time.Duration
	if sc.ExpiresAt.IsZero() {
		ttl = 24 * time.Hour
	} else {
		ttl = time.Until(sc.ExpiresAt)
		if ttl < time.Minute {
			ttl = time.Minute
		}
	}
	if err := mw.RevokeToken(c.Request.Context(), sc.JTI, ttl); err != nil {
		h.recordAudit(c, "auth.logout", c.Request.URL.Path, "登出吊销令牌失败", http.StatusInternalServerError)
		resp.Fail(c, http.StatusInternalServerError, "退出登录失败")
		return
	}
	mw.InvalidateUserCache(sc.UserID)
	h.setAuthCookie(c, "", -1)
	h.recordAudit(c, "auth.logout", c.Request.URL.Path, "主动退出登录并吊销当前令牌", http.StatusOK)
	resp.OK(c, gin.H{"ok": true})
}

func (h *H) me(c *gin.Context) {
	sc := mw.Get(c)
	var u model.User
	h.DB.First(&u, sc.UserID)
	var r model.Role
	h.DB.First(&r, u.RoleID)
	u.Role = &r
	var root model.Org
	h.DB.First(&root, u.OrgID)
	resp.OK(c, gin.H{"user": u, "rootOrg": root, "currentOrg": sc.Org})
}

func (h *H) orgTree(c *gin.Context) {
	sc := mw.Get(c)
	var list []*model.Org
	h.DB.Where("path LIKE ?", sc.RootPath+"%").Order("sort").Find(&list)
	m := map[uint]*model.Org{}
	for _, o := range list {
		m[o.ID] = o
	}
	var roots []*model.Org
	for _, o := range list {
		if p, ok := m[o.ParentID]; ok {
			p.Children = append(p.Children, o)
		} else {
			roots = append(roots, o)
		}
	}
	resp.OK(c, roots)
}

func (h *H) nav(c *gin.Context) {
	var list []*model.NavItem
	h.DB.Order("level, sort").Find(&list)
	m := map[uint]*model.NavItem{}
	var roots []*model.NavItem
	for _, n := range list {
		m[n.ID] = n
		if n.Level == 1 {
			roots = append(roots, n)
		} else if p := m[n.ParentID]; p != nil {
			p.Children = append(p.Children, n)
		}
	}
	resp.OK(c, roots)
}

// ---------- 驾驶舱 ----------
func (h *H) plantNames(ids []uint) map[uint]string {
	var ps []model.Plant
	h.DB.Where("id IN ?", ids).Find(&ps)
	out := map[uint]string{}
	for _, p := range ps {
		out[p.ID] = p.ShortName
	}
	return out
}

func (h *H) loadMetricDefs(ctx context.Context) ([]model.MetricDef, error) {
	store := h.dataCacheStore()
	if store != nil {
		var cached []model.MetricDef
		if ok, err := store.GetJSON(ctx, metricDefsCacheKey, &cached); err == nil && ok {
			if cached == nil {
				cached = []model.MetricDef{}
			}
			return cached, nil
		}
	}
	var defs []model.MetricDef
	if err := h.DB.Find(&defs).Error; err != nil {
		return nil, err
	}
	if defs == nil {
		defs = []model.MetricDef{}
	}
	if store != nil {
		_ = store.SetJSON(ctx, metricDefsCacheKey, defs, metricDefsCacheTTL)
	}
	return defs, nil
}

func (h *H) metricMap() map[string]dsl.MetricInfo {
	defs, _ := h.loadMetricDefs(context.Background())
	m := map[string]dsl.MetricInfo{}
	for _, d := range defs {
		m[d.Code] = dsl.MetricInfo{Code: d.Code, Name: d.Name, Unit: d.Unit, Agg: d.Agg}
	}
	return m
}

func (h *H) run(q dsl.Query, scope []uint) (*dsl.Result, error) {
	mm := h.metricMap()
	if err := q.Validate(mm, scope); err != nil {
		return nil, err
	}
	r, err := h.TS.Execute(q, mm, h.plantNames(q.PlantIDs))
	if err != nil {
		return nil, err
	}
	derive(r)
	return r, nil
}

// derive 派生指标：吨水电耗 = 用电量 / 处理水量
func derive(r *dsl.Result) {
	has := map[string]bool{}
	for _, m := range r.Query.Metrics {
		has[m] = true
	}
	if has["power"] && has["inflow"] {
		r.Columns = append(r.Columns, dsl.Column{Key: "kwh_t", Name: "吨水电耗", Unit: "kWh/m³"})
		for _, row := range r.Rows {
			p, _ := row["power"].(float64)
			q, _ := row["inflow"].(float64)
			if q > 0 {
				row["kwh_t"] = math.Round(p/q*1000) / 1000
			}
		}
	}
}

func (h *H) groupDashboard(c *gin.Context) {
	sc := mw.Get(c)
	store := h.dataCacheStore()
	cacheKey := groupDashboardCacheKey(sc.Org.ID, sc.PlantIDs)
	if store != nil {
		var cached map[string]any
		if ok, err := store.GetJSON(c.Request.Context(), cacheKey, &cached); err == nil && ok {
			resp.OK(c, cached)
			return
		}
	}
	ids := sc.PlantIDs
	var plants []model.Plant
	wwtpIDs := make([]uint, 0, len(ids))
	wwtpOrgIDs := make([]uint, 0, len(ids))
	if len(ids) > 0 {
		pq := h.DB.Where("id IN ?", ids)
		if h.DB.Migrator().HasColumn(&model.Plant{}, "biz_type") {
			pq = pq.Where("biz_type = '' OR biz_type = 'wwtp' OR biz_type IS NULL")
		}
		pq.Find(&plants)
	}
	var cap float64
	for _, p := range plants {
		cap += p.Capacity
		wwtpIDs = append(wwtpIDs, p.ID)
		if p.OrgID > 0 {
			wwtpOrgIDs = append(wwtpOrgIDs, p.OrgID)
		}
	}
	ids = wwtpIDs
	var (
		yd              *dsl.Result
		byPlant         *dsl.Result
		trend           *dsl.Result
		dataSource      = "ods_fallback"
		adsAsOf         string
		adsQualityScore float64
	)
	if len(ids) > 0 && h.DB.Migrator().HasTable(&dataplatform.AdsCockpitKpi{}) {
		adsRows, adsErr := dataplatform.LoadAdsCockpit(c.Request.Context(), h.DB, h.Cache, ids)
		if adsErr == nil && len(adsRows) > 0 {
			trendRows, trendErr := dataplatform.LoadAdsOpsTrend(c.Request.Context(), h.DB, h.Cache, ids, 30)
			if trendErr != nil {
				trendRows = nil
			}
			yd, byPlant, trend, adsAsOf, adsQualityScore = h.buildGroupDashboardFromADS(adsRows, trendRows)
			dataSource = "ads"
		}
	}
	if dataSource != "ads" {
		yd, _ = h.run(dsl.Query{Metrics: []string{"inflow", "power", "pac", "carbon", "sludge"}, TimeRange: dsl.TimeRange{Preset: "yesterday"}}, ids)
		if yd != nil {
			yd.Columns = append(yd.Columns, dsl.Column{Key: "kwhPerKt", Name: "吨水电耗（千吨口径）", Unit: "kWh/千吨"})
			for _, row := range yd.Rows {
				row["kwhPerKt"] = nil
				p, pOK := row["power"].(float64)
				q, qOK := row["inflow"].(float64)
				if pOK && qOK && q > 0 {
					row["kwhPerKt"] = math.Round(p/q*1_000_000) / 1000
				}
			}
		}
		byPlant, _ = h.run(dsl.Query{Metrics: []string{"inflow", "power", "cod_out", "nh3_out", "tn_out", "tp_out"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "yesterday"}}, ids)
		trend, _ = h.run(dsl.Query{Metrics: []string{"inflow", "power"}, GroupBy: "time", Granularity: "day", TimeRange: dsl.TimeRange{Preset: "last_30d"}}, ids)
	}
	type t29i13LivePoint struct {
		PointID   uint      `json:"pointId"`
		PlantID   uint      `json:"plantId"`
		PointCode string    `json:"pointCode"`
		PropCode  string    `json:"-"`
		Value     float64   `json:"value"`
		RecvTS    time.Time `json:"recvTs"`
		SampleSec int       `json:"-"`
	}
	type t29i13LiveMetric struct {
		Key     string
		Code    string
		Aliases []string
		Unit    string
		IsSum   bool
	}
	t29i13Metrics := []t29i13LiveMetric{
		{Key: "inflow", Code: "inflow", Aliases: []string{"flow_in"}, Unit: "m³/h", IsSum: true},
		{Key: "power", Code: "power", Unit: "kWh", IsSum: true},
		{Key: "cod", Code: "cod_out", Unit: "mg/L"},
		{Key: "nh3", Code: "nh3_out", Unit: "mg/L"},
		{Key: "tn", Code: "tn_out", Unit: "mg/L"},
		{Key: "tp", Code: "tp_out", Unit: "mg/L"},
	}
	t29i13CoreCodes := []string{"inflow", "flow_in", "power", "cod_out", "nh3_out", "tn_out", "tp_out"}
	t29i13Live := gin.H{"source": "missing", "isDemo": false, "asOf": nil, "points": []gin.H{}}
	t29i13Latest := make([]t29i13LivePoint, 0)
	t29i13HasPropCode := false
	if len(ids) > 0 && h.DB.Migrator().HasTable("iot_point_latest") {
		t29i13HasPropCode = h.DB.Migrator().HasColumn("iot_point_latest", "prop_code")
		var qErr error
		if t29i13HasPropCode {
			qErr = h.DB.Raw(`SELECT point_id, plant_id, point_code, prop_code, value, recv_ts FROM iot_point_latest
				WHERE plant_id IN ? AND source = 'mqtt' AND q = 0
				AND value IS NOT NULL
				AND (point_code IN ? OR prop_code IN ?)
				ORDER BY recv_ts DESC, point_id DESC`, ids, t29i13CoreCodes, t29i13CoreCodes).Scan(&t29i13Latest).Error
		} else {
			qErr = h.DB.Raw(`SELECT point_id, plant_id, point_code, '' AS prop_code, value, recv_ts FROM iot_point_latest
				WHERE plant_id IN ? AND source = 'mqtt' AND q = 0
				AND value IS NOT NULL
				AND point_code IN ?
				ORDER BY recv_ts DESC, point_id DESC`, ids, t29i13CoreCodes).Scan(&t29i13Latest).Error
		}
		if qErr != nil {
			t29i13Latest = nil
		} else if len(t29i13Latest) > 0 {
			t29i13PointIDs := make([]uint, 0, len(t29i13Latest))
			for _, point := range t29i13Latest {
				t29i13PointIDs = append(t29i13PointIDs, point.PointID)
			}
			type t29i13SamplePeriod struct {
				PointID   uint
				SampleSec int
			}
			t29i13Periods := make([]t29i13SamplePeriod, 0)
			if err := h.DB.Raw(`SELECT b.target_id AS point_id, MAX(p.sample_sec) AS sample_sec
				FROM iot_bind AS b JOIN iot_property AS p ON p.product_key = b.product_key AND p.code = b.prop_code
				WHERE b.target = 'monitor' AND b.target_id IN ? GROUP BY b.target_id`, t29i13PointIDs).Scan(&t29i13Periods).Error; err == nil {
				t29i13PeriodByID := make(map[uint]int, len(t29i13Periods))
				for _, period := range t29i13Periods {
					t29i13PeriodByID[period.PointID] = period.SampleSec
				}
				for i := range t29i13Latest {
					t29i13Latest[i].SampleSec = t29i13PeriodByID[t29i13Latest[i].PointID]
				}
			}
		}
	}
	t29i13Fresh := make([]t29i13LivePoint, 0, len(t29i13Latest))
	t29i13Now := time.Now()
	for _, point := range t29i13Latest {
		t29i13FreshFor := 15 * time.Minute
		if t29i13Period := time.Duration(point.SampleSec*3) * time.Second; t29i13Period > t29i13FreshFor {
			t29i13FreshFor = t29i13Period
		}
		if point.RecvTS.IsZero() || t29i13Now.Sub(point.RecvTS) > t29i13FreshFor {
			continue
		}
		t29i13Fresh = append(t29i13Fresh, point)
	}
	var t29i13AsOf *time.Time
	t29i13LivePoints := make([]gin.H, 0, len(t29i13Fresh))
	for _, point := range t29i13Fresh {
		t29i13PointTime := point.RecvTS
		t29i13LivePoints = append(t29i13LivePoints, gin.H{
			"pointId": point.PointID, "plantId": point.PlantID, "pointCode": point.PointCode,
			"value": point.Value, "source": "measured", "isDemo": false, "asOf": t29i13PointTime,
		})
		if t29i13AsOf == nil {
			t29i13AsOf = &t29i13PointTime
		}
	}
	t29i13Live["points"] = t29i13LivePoints
	t29i13MatchCode := func(code string, m t29i13LiveMetric) bool {
		if code == m.Code {
			return true
		}
		for _, alias := range m.Aliases {
			if code == alias {
				return true
			}
		}
		return false
	}
	for _, metric := range t29i13Metrics {
		value := gin.H{"value": nil, "unit": metric.Unit, "source": "missing", "isDemo": false, "asOf": nil}
		seenPlant := map[uint]bool{}
		matched := make([]t29i13LivePoint, 0, len(ids))
		// 优先按 point_code 精确匹配，同一厂站取最新一条新鲜点位
		for _, point := range t29i13Fresh {
			if seenPlant[point.PlantID] || !t29i13MatchCode(point.PointCode, metric) {
				continue
			}
			seenPlant[point.PlantID] = true
			matched = append(matched, point)
		}
		// 若表存在 prop_code 列，再按 prop_code 补充未命中的厂站
		if t29i13HasPropCode {
			for _, point := range t29i13Fresh {
				if seenPlant[point.PlantID] || !t29i13MatchCode(point.PropCode, metric) {
					continue
				}
				seenPlant[point.PlantID] = true
				matched = append(matched, point)
			}
		}
		if len(matched) == 1 {
			p := matched[0]
			t29i13PointTime := p.RecvTS
			value["value"] = p.Value
			value["plantId"] = p.PlantID
			value["source"] = "measured"
			value["asOf"] = t29i13PointTime
		} else if len(matched) > 1 {
			sum := 0.0
			latestTS := matched[0].RecvTS
			for _, p := range matched {
				sum += p.Value
				if p.RecvTS.After(latestTS) {
					latestTS = p.RecvTS
				}
			}
			aggVal := sum
			if !metric.IsSum {
				aggVal = sum / float64(len(matched))
			}
			value["value"] = math.Round(aggVal*100) / 100
			value["plantCount"] = len(matched)
			value["source"] = "measured"
			value["asOf"] = latestTS
		}
		t29i13Live[metric.Key] = value
	}
	if len(t29i13Fresh) > 0 {
		t29i13Live["source"] = "measured"
		t29i13Live["asOf"] = t29i13AsOf
	}
	var openAlarms, aiAlarms, woPending int64
	h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND status <> 'closed'", ids).Count(&openAlarms)
	h.DB.Model(&model.Alarm{}).Where("plant_id IN ? AND status <> 'closed' AND source = 'ai'", ids).Count(&aiAlarms)
	h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ? AND status <> 'done'", ids).Count(&woPending)
	var orgs []model.Org
	if len(wwtpOrgIDs) > 0 {
		h.DB.Where("path LIKE ? AND type = 'plant' AND id IN ?", sc.Org.Path+"%", wwtpOrgIDs).Find(&orgs)
	} else {
		orgs = []model.Org{}
	}
	payload := gin.H{"org": sc.Org, "plantCount": len(plants), "capacity": cap, "yesterday": yd, "byPlant": byPlant, "trend": trend, "live": t29i13Live,
		"openAlarms": openAlarms, "aiAlarms": aiAlarms, "pendingWorkOrders": woPending, "plants": plants, "plantOrgs": orgs,
		"dataSource": dataSource}
	if dataSource == "ads" {
		payload["adsAsOf"] = adsAsOf
		payload["adsQualityScore"] = adsQualityScore
	}
	if store != nil {
		_ = store.SetJSON(c.Request.Context(), cacheKey, payload, dashboardCacheTTL)
	}
	resp.OK(c, payload)
}

// buildGroupDashboardFromADS 基于数仓 ADS 驾驶舱宽表与运营日趋势构建与实时 DSL 查询等价的结果结构。
func (h *H) buildGroupDashboardFromADS(adsRows []dataplatform.AdsCockpitKpi, trendRows []dataplatform.DwsOpsDay) (yd, byPlant, trend *dsl.Result, adsAsOf string, adsQualityScore float64) {
	mm := h.metricMap()
	colOf := func(code, fallbackName, fallbackUnit string) dsl.Column {
		if mi, ok := mm[code]; ok {
			return dsl.Column{Key: code, Name: mi.Name, Unit: mi.Unit}
		}
		return dsl.Column{Key: code, Name: fallbackName, Unit: fallbackUnit}
	}
	round3 := func(v float64) float64 { return math.Round(v*1000) / 1000 }

	var sumInflow, sumPower, sumPac, sumCarbon, sumSludge, qualitySum float64
	plantRows := make([]map[string]any, 0, len(adsRows))
	for _, r := range adsRows {
		sumInflow += r.Inflow
		sumPower += r.Power
		sumPac += r.Pac
		sumCarbon += r.Carbon
		sumSludge += r.Sludge
		qualitySum += r.DataQualityScore
		if r.StatDay > adsAsOf {
			adsAsOf = r.StatDay
		}
		plantRows = append(plantRows, map[string]any{
			"dim":     r.PlantName,
			"plantId": r.PlantID,
			"inflow":  round3(r.Inflow),
			"power":   round3(r.Power),
			"cod_out": round3(r.CodOut),
			"nh3_out": round3(r.Nh3Out),
			"tn_out":  round3(r.TnOut),
			"tp_out":  round3(r.TpOut),
		})
	}
	sort.Slice(plantRows, func(i, j int) bool {
		return fmt.Sprint(plantRows[i]["dim"]) < fmt.Sprint(plantRows[j]["dim"])
	})
	if len(adsRows) > 0 {
		adsQualityScore = math.Round(qualitySum/float64(len(adsRows))*10) / 10
	}

	ydRow := map[string]any{
		"dim":    "合计",
		"inflow": round3(sumInflow),
		"power":  round3(sumPower),
		"pac":    round3(sumPac),
		"carbon": round3(sumCarbon),
		"sludge": round3(sumSludge),
	}
	yd = &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"inflow", "power", "pac", "carbon", "sludge"},
			GroupBy:   "none",
			TimeRange: dsl.TimeRange{Preset: "yesterday"},
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "范围"},
			colOf("inflow", "进水量", "m³"),
			colOf("power", "用电量", "kWh"),
			colOf("pac", "PAC投加量", "kg"),
			colOf("carbon", "碳源投加量", "kg"),
			colOf("sludge", "污泥产量", "t"),
		},
		Rows: []map[string]any{ydRow},
	}
	derive(yd)
	yd.Columns = append(yd.Columns, dsl.Column{Key: "kwhPerKt", Name: "吨水电耗（千吨口径）", Unit: "kWh/千吨"})
	ydRow["kwhPerKt"] = nil
	if sumInflow > 0 {
		ydRow["kwhPerKt"] = math.Round(sumPower/sumInflow*1_000_000) / 1000
	}

	byPlant = &dsl.Result{
		Query: dsl.Query{
			Metrics:   []string{"inflow", "power", "cod_out", "nh3_out", "tn_out", "tp_out"},
			GroupBy:   "plant",
			TimeRange: dsl.TimeRange{Preset: "yesterday"},
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "厂站"},
			colOf("inflow", "进水量", "m³"),
			colOf("power", "用电量", "kWh"),
			colOf("cod_out", "出水COD", "mg/L"),
			colOf("nh3_out", "出水氨氮", "mg/L"),
			colOf("tn_out", "出水总氮", "mg/L"),
			colOf("tp_out", "出水总磷", "mg/L"),
		},
		Rows: plantRows,
	}
	derive(byPlant)

	type dayAgg struct {
		inflow float64
		power  float64
	}
	dayMap := make(map[string]*dayAgg)
	for _, tr := range trendRows {
		if tr.Day == "" {
			continue
		}
		ag := dayMap[tr.Day]
		if ag == nil {
			ag = &dayAgg{}
			dayMap[tr.Day] = ag
		}
		ag.inflow += tr.InflowSum
		ag.power += tr.PowerSum
	}
	days := make([]string, 0, len(dayMap))
	for d := range dayMap {
		days = append(days, d)
	}
	sort.Strings(days)
	tRows := make([]map[string]any, 0, len(days))
	for _, d := range days {
		ag := dayMap[d]
		tRows = append(tRows, map[string]any{
			"dim":    d,
			"inflow": round3(ag.inflow),
			"power":  round3(ag.power),
		})
	}
	trend = &dsl.Result{
		Query: dsl.Query{
			Metrics:     []string{"inflow", "power"},
			GroupBy:     "time",
			Granularity: "day",
			TimeRange:   dsl.TimeRange{Preset: "last_30d"},
		},
		Columns: []dsl.Column{
			{Key: "dim", Name: "时间"},
			colOf("inflow", "进水量", "m³"),
			colOf("power", "用电量", "kWh"),
		},
		Rows: tRows,
	}
	derive(trend)
	return yd, byPlant, trend, adsAsOf, adsQualityScore
}

// ---------- 厂站 ----------
func (h *H) plantID(c *gin.Context) (uint, bool) {
	id, _ := strconv.Atoi(c.Param("id"))
	for _, p := range mw.Get(c).PlantIDs {
		if p == uint(id) {
			return p, true
		}
	}
	resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
	return 0, false
}

func (h *H) plants(c *gin.Context) {
	sc := mw.Get(c)
	var ps []model.Plant
	if len(sc.PlantIDs) > 0 {
		q := h.DB.Where("id IN ?", sc.PlantIDs)
		if bt := strings.TrimSpace(c.Query("bizType")); bt != "" && h.DB.Migrator().HasColumn(&model.Plant{}, "biz_type") {
			if bt == "wwtp" {
				q = q.Where("biz_type = '' OR biz_type = 'wwtp' OR biz_type IS NULL")
			} else {
				q = q.Where("biz_type = ?", bt)
			}
		}
		q.Order("id ASC").Find(&ps)
	}
	for i := range ps {
		if name, ok := seed.ProcessName[ps[i].Process]; ok {
			ps[i].Process = name
		}
		if ps[i].BizType == "" {
			ps[i].BizType = "wwtp"
		}
	}
	resp.OK(c, ps)
}

func (h *H) plantOverview(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	store := h.dataCacheStore()
	cacheKey := fmt.Sprintf("dash:plant:%d", id)
	if store != nil {
		var cached map[string]any
		if ok, err := store.GetJSON(c.Request.Context(), cacheKey, &cached); err == nil && ok {
			resp.OK(c, cached)
			return
		}
	}
	var p model.Plant
	h.DB.First(&p, id)
	p.Process = seed.ProcessName[p.Process]
	codes := []string{"inflow", "cod_in", "nh3_in", "tn_in", "tp_in", "cod_out", "nh3_out", "tn_out", "tp_out", "do_avg", "mlss"}
	latest, _ := h.TS.Latest(id, codes)
	today, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power", "pac", "carbon"}, PlantIDs: []uint{id}, TimeRange: dsl.TimeRange{Preset: "today"}}, []uint{id})
	defs, _ := h.loadMetricDefs(c.Request.Context())
	var dc []struct {
		Status string
		N      int64
	}
	h.DB.Model(&model.Device{}).Select("status, count(*) as n").Where("plant_id = ?", id).Group("status").Scan(&dc)
	var alarms []model.Alarm
	h.DB.Where("plant_id = ? AND status <> 'closed'", id).Order("level, created_at desc").Limit(8).Find(&alarms)
	payload := gin.H{"plant": p, "latest": latest, "today": today, "metricDefs": defs, "deviceStat": dc, "alarms": alarms}
	if store != nil {
		_ = store.SetJSON(c.Request.Context(), cacheKey, payload, dashboardCacheTTL)
	}
	resp.OK(c, payload)
}

func (h *H) plantUnits(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var us []model.ProcessUnit
	h.DB.Where("plant_id = ?", id).Order("sort").Find(&us)
	resp.OK(c, us)
}

func (h *H) devices(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var ds []model.Device
	q := h.DB.Where("plant_id = ?", id)
	if u := c.Query("unitId"); u != "" {
		q = q.Where("unit_id = ?", u)
	}
	q.Order("health").Find(&ds)
	resp.OK(c, ds)
}

func (h *H) series(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if hours <= 0 || hours > 24*31 {
		hours = 24
	}
	end := time.Now()
	start := end.Add(-time.Duration(hours) * time.Hour)
	rawCodes := strings.Split(c.Query("codes"), ",")
	seen := make(map[string]bool, len(rawCodes))
	codes := make([]string, 0, len(rawCodes))
	for _, code := range rawCodes {
		code = strings.TrimSpace(code)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
	}
	type multiSeriesStore interface {
		SeriesMulti(plantID uint, codes []string, start, end time.Time) (map[string][]model.MetricPoint, error)
	}
	out := gin.H{}
	if len(codes) > 0 {
		if ms, ok := h.TS.(multiSeriesStore); ok {
			multi, _ := ms.SeriesMulti(id, codes, start, end)
			for _, code := range codes {
				pts := multi[code]
				arr := make([][2]any, 0, len(pts))
				for _, p := range pts {
					arr = append(arr, [2]any{p.TS.Format("01-02 15:04"), p.Value})
				}
				out[code] = arr
			}
		} else {
			for _, code := range codes {
				pts, _ := h.TS.Series(id, code, start, end)
				arr := make([][2]any, 0, len(pts))
				for _, p := range pts {
					arr = append(arr, [2]any{p.TS.Format("01-02 15:04"), p.Value})
				}
				out[code] = arr
			}
		}
	}
	resp.OK(c, out)
}

// ---------- 指标 ----------
func (h *H) metricDefs(c *gin.Context) {
	defs, err := h.loadMetricDefs(c.Request.Context())
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "查询指标定义失败")
		return
	}
	resp.OK(c, defs)
}

func (h *H) metricQuery(c *gin.Context) {
	var q dsl.Query
	if c.ShouldBindJSON(&q) != nil {
		resp.Fail(c, 400, "DSL 格式错误")
		return
	}
	r, err := h.run(q, mw.Get(c).PlantIDs)
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	resp.OK(c, r)
}

// ---------- 预警 / 工单 ----------
func (h *H) alarms(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", sc.PlantIDs)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	if s := c.Query("source"); s != "" {
		q = q.Where("source = ?", s)
	}
	var total int64
	q.Count(&total)
	var list []model.Alarm
	q.Order("created_at desc").Limit(200).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) alarmUpdate(c *gin.Context) {
	var in struct{ Status string }
	c.ShouldBindJSON(&in)
	if in.Status != "ack" && in.Status != "closed" {
		resp.Fail(c, http.StatusBadRequest, "状态非法")
		return
	}
	sc := mw.Get(c)
	if in.Status == "closed" {
		if !h.hasAnyPerm(sc.Role, "workorder.approve") {
			resp.Fail(c, http.StatusForbidden, "无权关闭预警")
			return
		}
	} else {
		if !h.hasAnyPerm(sc.Role, "workorder.handle", "workorder.create", "workorder.approve") {
			resp.Fail(c, http.StatusForbidden, "无权处置预警")
			return
		}
	}
	upd := map[string]any{"status": in.Status}
	if in.Status == "closed" {
		upd["closed_at"] = time.Now()
	}
	res := h.DB.Model(&model.Alarm{}).Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).Updates(upd)
	if res.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新预警失败")
		return
	}
	if res.RowsAffected == 0 {
		resp.Fail(c, http.StatusNotFound, "预警不存在或无权操作")
		return
	}
	h.invalidateDashboardCache()
	h.recordAudit(c, "cockpit.alarm.update", c.Request.URL.Path, fmt.Sprintf("预警 #%s 状态更新为 %s", c.Param("id"), in.Status), http.StatusOK)
	resp.OK(c, nil)
}

func (h *H) workorders(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&model.WorkOrder{}).Where("plant_id IN ?", sc.PlantIDs)
	if s := c.Query("status"); s != "" {
		q = q.Where("status = ?", s)
	}
	var total int64
	q.Count(&total)
	var list []model.WorkOrder
	q.Order("created_at desc").Limit(200).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// workorderCreate AI 生成的工单以 draft 提交，需人工确认后才流转（写操作人工确认原则）
func (h *H) workorderCreate(c *gin.Context) {
	var w model.WorkOrder
	if c.ShouldBindJSON(&w) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	sc := mw.Get(c)
	ok := false
	for _, id := range sc.PlantIDs {
		ok = ok || id == w.PlantID
	}
	if !ok {
		resp.Fail(c, 403, "无权在该厂站创建工单")
		return
	}
	var o model.Org
	h.DB.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", w.PlantID).First(&o)
	var u model.User
	h.DB.First(&u, sc.UserID)
	w.ID, w.OrgPath, w.Creator = 0, o.Path, u.Name
	w.Code = fmt.Sprintf("WO%s", time.Now().Format("060102150405"))
	if w.Status == "" {
		w.Status = "pending"
	}
	if err := h.DB.Create(&w).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建工单失败")
		return
	}
	h.invalidateDashboardCache()
	h.recordAudit(c, "cockpit.workorder.create", c.Request.URL.Path, fmt.Sprintf("创建工单 %s（厂站 #%d）", w.Code, w.PlantID), http.StatusOK)
	resp.OK(c, w)
}

var woFlow = map[string][]string{"draft": {"pending"}, "pending": {"processing"}, "processing": {"review"}, "review": {"done", "processing"}}

func (h *H) workorderUpdate(c *gin.Context) {
	var in struct{ Status, Assignee string }
	c.ShouldBindJSON(&in)
	sc := mw.Get(c)
	var w model.WorkOrder
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), sc.PlantIDs).First(&w).Error != nil {
		resp.Fail(c, http.StatusNotFound, "工单不存在")
		return
	}
	if in.Status == "done" || w.Status == "review" {
		if !h.hasAnyPerm(sc.Role, "workorder.approve") {
			resp.Fail(c, http.StatusForbidden, "无权审核或关闭工单")
			return
		}
	} else {
		if !h.hasAnyPerm(sc.Role, "workorder.handle", "workorder.create", "workorder.approve") {
			resp.Fail(c, http.StatusForbidden, "无权更新工单")
			return
		}
	}
	if in.Status != "" {
		allowed := false
		for _, s := range woFlow[w.Status] {
			allowed = allowed || s == in.Status
		}
		if !allowed {
			resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("不能从 %s 流转到 %s", w.Status, in.Status))
			return
		}
		w.Status = in.Status
	}
	if in.Assignee != "" {
		w.Assignee = in.Assignee
	}
	if err := h.DB.Save(&w).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新工单失败")
		return
	}
	h.invalidateDashboardCache()
	h.recordAudit(c, "cockpit.workorder.update", c.Request.URL.Path, fmt.Sprintf("工单 #%d 更新（状态=%s）", w.ID, w.Status), http.StatusOK)
	resp.OK(c, w)
}

// ---------- AI ----------
func (h *H) aiModels(c *gin.Context) {
	var list []model.AIModel
	q := h.DB.Order("id")
	if n := c.Query("nav1"); n != "" {
		q = q.Where("nav1 = ?", n)
	}
	q.Find(&list)
	resp.OK(c, list)
}

func (h *H) catalog(scope []uint) ai.Catalog {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	var ps []model.Plant
	h.DB.Where("id IN ?", scope).Find(&ps)
	cat := ai.Catalog{}
	for _, d := range defs {
		cat.Metrics = append(cat.Metrics, ai.MetricDesc{Code: d.Code, Name: d.Name, Unit: d.Unit, Synonyms: d.Synonyms})
	}
	// 长名称优先匹配，避免“进水氨氮”被“氨氮”误吞
	sort.Slice(cat.Metrics, func(i, j int) bool { return len(cat.Metrics[i].Name) > len(cat.Metrics[j].Name) })
	for _, p := range ps {
		cat.Plants = append(cat.Plants, ai.PlantDesc{ID: p.ID, Name: p.Name, Short: p.ShortName})
	}
	return cat
}

func (h *H) aiAsk(c *gin.Context) {
	var in struct{ Question string }
	c.ShouldBindJSON(&in)
	res := h.aiAskWithT47Guards(c, in.Question)
	h.recordAudit(c, "ai.ask", c.Request.URL.Path, "AI 智能问数", http.StatusOK)
	resp.OK(c, res)
}

func (h *H) reportList(c *gin.Context) {
	sc := mw.Get(c)
	var list []model.ReportTemplate
	h.DB.Order("id desc").Find(&list)
	out := make([]model.ReportTemplate, 0, len(list))
	for _, tpl := range list {
		if h.canAccessReportTemplate(sc, tpl) {
			out = append(out, tpl)
		}
	}
	resp.OK(c, out)
}

func (h *H) reportSave(c *gin.Context) {
	var t model.ReportTemplate
	c.ShouldBindJSON(&t)
	var q dsl.Query
	if json.Unmarshal([]byte(t.DSL), &q) != nil {
		resp.Fail(c, http.StatusBadRequest, "DSL 非法")
		return
	}
	var u model.User
	h.DB.First(&u, mw.Get(c).UserID)
	t.ID, t.Creator = 0, u.Name
	if err := h.DB.Create(&t).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存报表模板失败")
		return
	}
	h.recordAudit(c, "ai.report.save", c.Request.URL.Path, fmt.Sprintf("保存报表模板 #%d（%s）", t.ID, t.Name), http.StatusOK)
	resp.OK(c, t)
}

func (h *H) reportRun(c *gin.Context) {
	sc := mw.Get(c)
	var t model.ReportTemplate
	if h.DB.First(&t, c.Param("id")).Error != nil {
		resp.Fail(c, http.StatusNotFound, "模板不存在")
		return
	}
	if !h.canAccessReportTemplate(sc, t) {
		resp.Fail(c, http.StatusForbidden, "无权访问该报表模板")
		return
	}
	var q dsl.Query
	json.Unmarshal([]byte(t.DSL), &q)
	q.PlantIDs = nil // 按当前用户视角重新取数
	r, err := h.run(q, sc.PlantIDs)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	resp.OK(c, gin.H{"template": t, "result": r})
}
