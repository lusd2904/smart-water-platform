package handler

// T19 公众服务 · 免登录公众接口（/api/open/*）
// 安全约束：
//   - 只输出可公开数据：厂站基础信息、已发布且启用的出水指标、聚合统计、开放场次、已发布科普；
//     不输出任何他人姓名/手机号、内部人员、组织路径、审核/发布操作人等字段；
//   - 按编号查询（预约号/受理编号）必须同时校验手机号后 4 位，编号或后 4 位不符统一返回“未查询到”，不区分原因；
//   - 所有输入做长度与格式校验，请求体限制 8KB；
//   - 提交类接口按 IP 内存限流（每分钟 5 次）并设全局上限，查询类接口按 IP 每分钟 20 次，超限返回 429。

import (
	"crypto/subtle"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	pubBodyMax       = 8 << 10
	pubSubmitPerMin  = 5
	pubQueryPerMin   = 20
	pubGlobalPerMin  = 300
	pubBookMaxPeople = 10
)

func (h *H) pubRegisterOpen(p *gin.RouterGroup) {
	submit := pubRateLimit(newPubLimiter(pubSubmitPerMin, time.Minute), newPubLimiter(pubGlobalPerMin, time.Minute), "提交过于频繁，请稍后再试")
	query := pubRateLimit(newPubLimiter(pubQueryPerMin, time.Minute), nil, "查询过于频繁，请稍后再试")
	body := pubBodyLimit(pubBodyMax)
	p.GET("/meta", h.pubOpenMeta)
	p.GET("/overview", h.pubOpenOverview)
	p.GET("/quality", h.pubOpenQuality)
	p.GET("/quality/:id/trend", h.pubOpenTrend)
	p.GET("/sessions", h.pubOpenSessions)
	p.POST("/bookings", body, submit, h.pubOpenBook)
	p.GET("/bookings/query", query, h.pubOpenBookQuery)
	p.POST("/complaints", body, submit, h.pubOpenComplain)
	p.GET("/complaints/query", query, h.pubOpenComplainQuery)
	p.GET("/science", h.pubOpenScienceList)
	p.GET("/science/:id", h.pubOpenScienceDetail)
	// A01 I09：浏览次数只在内存累加。优雅退出时落库；未退出则攒到阈值再批量写。不按固定间隔刷库。
	if h != nil && h.DB != nil {
		db := h.DB
		RegisterShutdown(func() { flushPubScienceViews(db) })
	}
}

// ---------- 限流 / 请求体 / 缓存 ----------

// pubLimiter 滑动窗口内存限流（单实例部署足够；多实例需换成共享存储）
type pubLimiter struct {
	mu    sync.Mutex
	n     int
	win   time.Duration
	m     map[string][]time.Time
	sweep time.Time
}

func newPubLimiter(n int, win time.Duration) *pubLimiter {
	return &pubLimiter{n: n, win: win, m: map[string][]time.Time{}}
}

func (l *pubLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.sweep) > l.win {
		for k, ts := range l.m {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= l.win {
				delete(l.m, k)
			}
		}
		l.sweep = now
	}
	ts := l.m[key]
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= l.win {
		i++
	}
	ts = ts[i:]
	if len(ts) >= l.n {
		l.m[key] = ts
		return false
	}
	l.m[key] = append(ts, now)
	return true
}

func pubRateLimit(perIP, global *pubLimiter, msg string) gin.HandlerFunc {
	return func(c *gin.Context) {
		now := time.Now()
		if !perIP.allow(c.ClientIP(), now) || (global != nil && !global.allow("*", now)) {
			c.Header("Retry-After", strconv.Itoa(int(perIP.win.Seconds())))
			resp.Fail(c, http.StatusTooManyRequests, msg)
			return
		}
		c.Next()
	}
}

func pubBodyLimit(n int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > n {
			resp.Fail(c, http.StatusRequestEntityTooLarge, "请求内容过长")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, n)
		c.Next()
	}
}

// pubCached 公众端只读数据缓存：TTL 到期或公开配置/发布/撤回（pubQualityVer 变化）后重新计算
type pubCacheEnt struct {
	ver int64
	at  time.Time
	v   any
}

var pubCache = struct {
	sync.Mutex
	m map[string]pubCacheEnt
}{m: map[string]pubCacheEnt{}}

func pubCached(key string, ttl time.Duration, f func() any) any {
	ver := pubQualityVer.Load()
	pubCache.Lock()
	e, ok := pubCache.m[key]
	pubCache.Unlock()
	if ok && e.ver == ver && time.Since(e.at) < ttl {
		return e.v
	}
	v := f()
	pubCache.Lock()
	if len(pubCache.m) > 500 {
		pubCache.m = map[string]pubCacheEnt{}
	}
	pubCache.m[key] = pubCacheEnt{ver: ver, at: time.Now(), v: v}
	pubCache.Unlock()
	return v
}

// pubPhone4OK 常量时间比较手机号后 4 位
func pubPhone4OK(phone, last4 string) bool {
	if len(phone) < 4 || !pubPhone4Re.MatchString(last4) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(phone[len(phone)-4:]), []byte(last4)) == 1
}

// pubQueryArgs 校验编号（指定前缀）与手机号后 4 位格式
func pubQueryArgs(c *gin.Context, prefix string) (string, string, bool) {
	code := strings.ToUpper(strings.TrimSpace(c.Query("code")))
	last4 := strings.TrimSpace(c.Query("phone4"))
	if !pubCodeRe.MatchString(code) || !strings.HasPrefix(code, prefix) {
		resp.Fail(c, http.StatusBadRequest, "编号格式不正确")
		return "", "", false
	}
	if !pubPhone4Re.MatchString(last4) {
		resp.Fail(c, http.StatusBadRequest, "请输入手机号后 4 位数字")
		return "", "", false
	}
	return code, last4, true
}

const pubNotFoundMsg = "未查询到记录，请核对编号与手机号后 4 位"

// ---------- 首页 / 字典 ----------

func (h *H) pubOpenMeta(c *gin.Context) {
	cats := make([]gin.H, 0, len(pubCategories))
	for _, x := range pubCategories {
		cats = append(cats, gin.H{"name": x.Name, "hours": x.Hours})
	}
	resp.OK(c, gin.H{"categories": cats, "scienceCats": pubScienceCats, "maxPeople": pubBookMaxPeople})
}

func (h *H) pubOpenOverview(c *gin.Context) {
	resp.OK(c, pubCached("overview", time.Minute, func() any {
		now := time.Now()
		plants := h.pubPlantAll()
		capSum := 0.0
		for _, p := range plants {
			capSum += p.Capacity
		}
		var publicPlants int64
		h.DB.Model(&PubDiscloseRecord{}).Where("status = ?", "published").Distinct("plant_id").Count(&publicPlants)
		var rows []PubAppeal
		h.DB.Select("accepted_at", "deadline_at", "handled_at", "satisfaction").Where("accepted_at >= ?", now.AddDate(0, 0, -30)).Find(&rows)
		handled, onTime, visited, score := 0, 0, 0, 0
		for _, a := range rows {
			if a.HandledAt != nil {
				handled++
				if !a.HandledAt.After(a.DeadlineAt) {
					onTime++
				}
			}
			if a.Satisfaction > 0 {
				visited++
				score += a.Satisfaction
			}
		}
		avg := 0.0
		if visited > 0 {
			avg = math.Round(float64(score)/float64(visited)*10) / 10
		}
		var upcoming, visitors int64
		h.DB.Model(&PubSession{}).Where("status = ? AND start_at > ?", "open", now).Count(&upcoming)
		h.DB.Table("pub_bookings").Joins("JOIN pub_sessions ON pub_sessions.id = pub_bookings.session_id").
			Where("pub_bookings.status = ? AND pub_sessions.end_at < ? AND pub_sessions.status <> ?", "approved", now, "cancelled").
			Select("coalesce(sum(pub_bookings.people),0)").Scan(&visitors)
		var sci []PubScience
		h.DB.Select("id", "title", "category", "summary", "published_at").Where("status = ?", "published").Order("published_at desc").Limit(4).Find(&sci)
		return gin.H{
			"plants": len(plants), "capacity": math.Round(capSum*10) / 10, "publicPlants": publicPlants,
			"appeal":  gin.H{"days": 30, "total": len(rows), "handled": handled, "onTimeRate": pubRate(onTime, handled), "avgScore": avg},
			"openday": gin.H{"upcoming": upcoming, "visitors": visitors},
			"science": pubScienceBriefs(sci),
		}
	}))
}

// ---------- 出水水质公开 ----------

// pubPublished 每厂当前生效发布记录中、且公开项仍启用的指标及其频次
func (h *H) pubPublished() (map[uint]PubDiscloseRecord, map[uint]map[string]string) {
	var recs []PubDiscloseRecord
	h.DB.Where("status = ?", "published").Order("published_at").Find(&recs)
	var items []PubDiscloseItem
	h.DB.Where("enabled = ?", true).Find(&items)
	enabled := map[uint]map[string]string{}
	for _, it := range items {
		if enabled[it.PlantID] == nil {
			enabled[it.PlantID] = map[string]string{}
		}
		enabled[it.PlantID][it.MetricCode] = it.Freq
	}
	recByPlant := map[uint]PubDiscloseRecord{}
	freqs := map[uint]map[string]string{}
	for _, r := range recs {
		recByPlant[r.PlantID] = r // 按发布时间升序，后者覆盖
	}
	for pid, r := range recByPlant {
		f := map[string]string{}
		for _, code := range strings.Split(r.Metrics, ",") {
			if fr, ok := enabled[pid][code]; ok && pubIn(pubOutMetrics, code) {
				f[code] = fr
			}
		}
		if len(f) > 0 {
			freqs[pid] = f
		}
	}
	return recByPlant, freqs
}

type pubOpenMetric struct {
	pubMetricVal
	OK bool `json:"ok"` // 是否达标（无数据时为 true，前端按 value=null 显示“暂无数据”）
}

func (h *H) pubOpenQuality(c *gin.Context) {
	resp.OK(c, pubCached("quality", time.Minute, func() any {
		recs, freqs := h.pubPublished()
		defs := h.pubMetricDefs()
		out := []gin.H{}
		for _, p := range h.pubPlantAll() {
			f, ok := freqs[p.ID]
			if !ok {
				continue
			}
			var codes []string
			for _, code := range pubOutMetrics {
				if _, ok := f[code]; ok {
					codes = append(codes, code)
				}
			}
			allOK := true
			ms := []pubOpenMetric{}
			for _, v := range h.pubValues(p.ID, f, codes, defs) {
				ok := v.Value == nil || v.Limit <= 0 || *v.Value <= v.Limit
				allOK = allOK && ok
				ms = append(ms, pubOpenMetric{pubMetricVal: v, OK: ok})
			}
			out = append(out, gin.H{"plant": p, "publishedAt": recs[p.ID].PublishedAt, "metrics": ms, "allOk": allOK})
		}
		return gin.H{"plants": out, "updatedAt": time.Now(), "freqs": pubFreqName}
	}))
}

// pubOpenTrend 近 7 日日均值，仅限该厂当前已发布且启用的指标
func (h *H) pubOpenTrend(c *gin.Context) {
	pid, err := strconv.ParseUint(c.Param("id"), 10, 32)
	code := c.Query("code")
	if err != nil || pid == 0 || !pubIn(pubOutMetrics, code) {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	_, freqs := h.pubPublished()
	if _, ok := freqs[uint(pid)][code]; !ok {
		resp.Fail(c, http.StatusNotFound, "该指标未公开")
		return
	}
	resp.OK(c, pubCached(fmt.Sprintf("trend:%d:%s", pid, code), 10*time.Minute, func() any {
		now := time.Now()
		today := pubDayStart(now)
		start := today.AddDate(0, 0, -7)
		sum := make([]float64, 7)
		cnt := make([]int, 7)
		if h.TS != nil {
			if pts, err := h.TS.Series(uint(pid), code, start, today); err == nil {
				for _, pt := range pts {
					if i := int(pt.TS.Sub(start).Hours() / 24); i >= 0 && i < 7 {
						sum[i] += pt.Value
						cnt[i]++
					}
				}
			}
		}
		days := make([]gin.H, 7)
		for i := range days {
			var v *float64
			if cnt[i] > 0 {
				x := math.Round(sum[i]/float64(cnt[i])*1000) / 1000
				v = &x
			}
			days[i] = gin.H{"d": start.AddDate(0, 0, i).Format("01-02"), "v": v}
		}
		d := h.pubMetricDefs()[code]
		return gin.H{"code": code, "name": d.Name, "unit": d.Unit, "limit": d.Limit, "days": days}
	}))
}

// ---------- 开放日预约 ----------

func (h *H) pubOpenSessions(c *gin.Context) {
	var ss []PubSession
	h.DB.Where("status = ? AND start_at > ?", "open", time.Now()).Order("start_at").Limit(30).Find(&ss)
	plants := map[uint]pubPlant{}
	for _, p := range h.pubPlantAll() {
		plants[p.ID] = p
	}
	names := map[uint]string{}
	for id, p := range plants {
		names[id] = p.Name
	}
	out := []gin.H{}
	for _, v := range h.pubSessionViews(ss, names) {
		out = append(out, gin.H{"id": v.ID, "title": v.Title, "plantName": v.PlantName, "district": plants[v.PlantID].District,
			"process": plants[v.PlantID].Process, "startAt": v.StartAt, "endAt": v.EndAt, "capacity": v.Capacity, "remain": v.Remain,
			"address": v.Address, "note": v.Note})
	}
	resp.OK(c, out)
}

var pubErrFull = fmt.Errorf("full")
var pubErrDup = fmt.Errorf("dup")

func (h *H) pubOpenBook(c *gin.Context) {
	var in struct {
		SessionID uint   `json:"sessionId"`
		Name      string `json:"name"`
		Phone     string `json:"phone"`
		People    int    `json:"people"`
		Unit      string `json:"unit"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Name, in.Phone, in.Unit = pubClean(in.Name, false), strings.TrimSpace(in.Phone), pubClean(in.Unit, false)
	msg := ""
	switch {
	case in.SessionID == 0:
		msg = "请选择场次"
	case !pubNameRe.MatchString(in.Name):
		msg = "姓名需为 1–20 个汉字或字母"
	case !pubPhoneRe.MatchString(in.Phone):
		msg = "手机号格式不正确"
	case in.People < 1 || in.People > pubBookMaxPeople:
		msg = fmt.Sprintf("人数需为 1–%d 人", pubBookMaxPeople)
	case pubLen(in.Unit) > 30:
		msg = "单位名称不超过 30 字"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	var s PubSession
	if h.DB.Where("id = ? AND status = ? AND start_at > ?", in.SessionID, "open", time.Now()).Limit(1).Find(&s); s.ID == 0 {
		resp.Fail(c, http.StatusBadRequest, "该场次不可预约")
		return
	}
	b := PubBooking{SessionID: s.ID, PlantID: s.PlantID, OrgPath: s.OrgPath, Name: in.Name, Phone: in.Phone, People: in.People, Unit: in.Unit, Status: "pending"}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var dup int64
		tx.Model(&PubBooking{}).Where("session_id = ? AND phone = ? AND status IN ?", s.ID, in.Phone, []string{"pending", "approved"}).Count(&dup)
		if dup > 0 {
			return pubErrDup
		}
		var used int64
		tx.Model(&PubBooking{}).Where("session_id = ? AND status IN ?", s.ID, []string{"pending", "approved"}).Select("coalesce(sum(people),0)").Scan(&used)
		if int(used)+in.People > s.Capacity {
			return pubErrFull
		}
		var err error
		for i := 0; i < 3; i++ {
			b.ID, b.Code = 0, pubNewCode("YY", time.Now())
			if err = tx.Create(&b).Error; err == nil {
				return nil
			}
		}
		return err
	})
	switch {
	case err == pubErrDup:
		resp.Fail(c, http.StatusConflict, "该手机号已预约本场次，可凭预约号查询审核状态")
		return
	case err == pubErrFull:
		resp.Fail(c, http.StatusConflict, "该场次剩余名额不足")
		return
	case err != nil:
		resp.Fail(c, http.StatusInternalServerError, "提交失败，请稍后再试")
		return
	}
	resp.OK(c, gin.H{"code": b.Code, "status": b.Status, "statusName": pubBookingStatusName[b.Status], "sessionTitle": s.Title,
		"startAt": s.StartAt, "address": s.Address, "people": b.People})
}

func (h *H) pubOpenBookQuery(c *gin.Context) {
	code, last4, ok := pubQueryArgs(c, "YY")
	if !ok {
		return
	}
	var b PubBooking
	h.DB.Where("code = ?", code).Limit(1).Find(&b)
	if b.ID == 0 || !pubPhone4OK(b.Phone, last4) {
		resp.Fail(c, http.StatusNotFound, pubNotFoundMsg)
		return
	}
	var s PubSession
	h.DB.First(&s, b.SessionID)
	out := gin.H{"code": b.Code, "status": b.Status, "statusName": pubBookingStatusName[b.Status], "name": pubMaskName(b.Name),
		"people": b.People, "createdAt": b.CreatedAt, "reviewedAt": b.ReviewedAt, "sessionTitle": s.Title, "startAt": s.StartAt,
		"endAt": s.EndAt, "address": s.Address, "sessionStatus": s.Status, "note": s.Note}
	if b.Status == "rejected" {
		out["reviewNote"] = b.ReviewNote
	}
	resp.OK(c, out)
}

// ---------- 投诉提交 ----------

func (h *H) pubOpenComplain(c *gin.Context) {
	var in struct {
		Category string `json:"category"`
		Location string `json:"location"`
		Content  string `json:"content"`
		Name     string `json:"name"`
		Phone    string `json:"phone"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Location, in.Content, in.Name, in.Phone = pubClean(in.Location, false), pubClean(in.Content, true), pubClean(in.Name, false), strings.TrimSpace(in.Phone)
	hours, _, catOK := pubCat(in.Category)
	msg := ""
	switch {
	case !catOK:
		msg = "请选择投诉类型"
	case !pubLenOK(in.Location, 2, 100):
		msg = "问题位置需 2–100 字"
	case !pubLenOK(in.Content, 10, 500):
		msg = "问题描述需 10–500 字"
	case in.Name != "" && !pubNameRe.MatchString(in.Name):
		msg = "称呼需为 1–20 个汉字或字母"
	case !pubPhoneRe.MatchString(in.Phone):
		msg = "手机号格式不正确"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if in.Name == "" {
		in.Name = "市民"
	}
	now := time.Now()
	a := PubAppeal{Source: "open", Category: in.Category, Location: in.Location, Content: in.Content, Name: in.Name, Phone: in.Phone,
		OrgPath: h.pubRootPath(), Status: "accepted", Operator: "网上投诉自动受理", AcceptedAt: now, DeadlineAt: now.Add(time.Duration(hours) * time.Hour)}
	if err := h.pubInsertAppeal(&a); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交失败，请稍后再试")
		return
	}
	resp.OK(c, gin.H{"code": a.Code, "category": a.Category, "acceptedAt": a.AcceptedAt, "deadlineAt": a.DeadlineAt, "hours": hours,
		"status": a.Status, "statusName": pubAppealStatusName[a.Status]})
}

func (h *H) pubOpenComplainQuery(c *gin.Context) {
	code, last4, ok := pubQueryArgs(c, "GS")
	if !ok {
		return
	}
	var a PubAppeal
	h.DB.Where("code = ?", code).Limit(1).Find(&a)
	if a.ID == 0 || !pubPhone4OK(a.Phone, last4) {
		resp.Fail(c, http.StatusNotFound, pubNotFoundMsg)
		return
	}
	step := func(k string, at *time.Time) gin.H {
		return gin.H{"k": k, "name": pubAppealStatusName[k], "at": at, "done": at != nil}
	}
	acc := a.AcceptedAt
	timeline := []gin.H{step("accepted", &acc), step("dispatched", a.DispatchedAt), step("handled", a.HandledAt), step("visited", a.VisitedAt)}
	out := gin.H{"code": a.Code, "source": pubSourceName[a.Source], "category": a.Category, "status": a.Status, "statusName": pubAppealStatusName[a.Status],
		"acceptedAt": a.AcceptedAt, "deadlineAt": a.DeadlineAt, "timeline": timeline}
	if a.HandledAt != nil {
		out["feedback"] = a.Feedback
	}
	resp.OK(c, out)
}

// ---------- 科普 ----------

func pubScienceBriefs(list []PubScience) []gin.H {
	out := make([]gin.H, 0, len(list))
	for _, s := range list {
		out = append(out, gin.H{"id": s.ID, "title": s.Title, "category": s.Category, "summary": s.Summary, "publishedAt": s.PublishedAt, "views": s.Views})
	}
	return out
}

func (h *H) pubOpenScienceList(c *gin.Context) {
	q := h.DB.Select("id", "title", "category", "summary", "published_at", "views").Where("status = ?", "published")
	if cat := c.Query("category"); cat != "" {
		if !pubIn(pubScienceCats, cat) {
			resp.Fail(c, http.StatusBadRequest, "栏目不正确")
			return
		}
		q = q.Where("category = ?", cat)
	}
	var list []PubScience
	q.Order("published_at desc").Limit(50).Find(&list)
	t29i14ApplyPendingScienceViews(h.DB, list)
	resp.OK(c, pubScienceBriefs(list))
}

// t29i14ScienceViewFlushBatch 未退出进程时，内存中的浏览增量达到该次数才批量落库。
// 低于该值只在优雅关闭时写入，避免每次浏览或定时刷库（A01 I09）。
const t29i14ScienceViewFlushBatch = 100

var pubScienceViews = struct {
	sync.Mutex
	pending    map[*gorm.DB]map[uint]int
	registered map[*gorm.DB]bool
}{pending: map[*gorm.DB]map[uint]int{}, registered: map[*gorm.DB]bool{}}

func pubDBKey(db *gorm.DB) *gorm.DB {
	// GORM 数据库句柄是指针，可隔离各自独立的数据库缓存。
	return db
}

func flushPubScienceViews(db *gorm.DB) {
	pubScienceViews.Lock()
	defer pubScienceViews.Unlock()
	t29i14FlushPubScienceViewsLocked(db)
}

// t29i14FlushPubScienceViewsLocked 把当前库上全部未落库增量一次写完。调用方须已持有 pubScienceViews 锁。
func t29i14FlushPubScienceViewsLocked(db *gorm.DB) {
	if db == nil {
		return
	}
	key := pubDBKey(db)
	for id, delta := range pubScienceViews.pending[key] {
		if delta <= 0 {
			delete(pubScienceViews.pending[key], id)
			continue
		}
		if err := db.Model(&PubScience{}).Where("id = ?", id).UpdateColumn("views", gorm.Expr("views + ?", delta)).Error; err != nil {
			continue
		}
		delete(pubScienceViews.pending[key], id)
	}
}

func t29i14PendingScienceViewsLocked(db *gorm.DB) int {
	n := 0
	for _, delta := range pubScienceViews.pending[pubDBKey(db)] {
		if delta > 0 {
			n += delta
		}
	}
	return n
}

// t29i14ApplyPendingScienceViews 列表展示叠上尚未落库的次数，不因此写库。
func t29i14ApplyPendingScienceViews(db *gorm.DB, list []PubScience) {
	if db == nil || len(list) == 0 {
		return
	}
	pubScienceViews.Lock()
	defer pubScienceViews.Unlock()
	pending := pubScienceViews.pending[pubDBKey(db)]
	if len(pending) == 0 {
		return
	}
	for i := range list {
		list[i].Views += pending[list[i].ID]
	}
}

func addPubScienceViewLocked(db *gorm.DB, id uint, base int) int {
	key := pubDBKey(db)
	if pubScienceViews.pending[key] == nil {
		pubScienceViews.pending[key] = map[uint]int{}
	}
	pubScienceViews.pending[key][id]++
	if !pubScienceViews.registered[key] {
		pubScienceViews.registered[key] = true
		RegisterShutdown(func() { flushPubScienceViews(db) })
	}
	delta := pubScienceViews.pending[key][id]
	views := base + delta
	if t29i14PendingScienceViewsLocked(db) >= t29i14ScienceViewFlushBatch {
		t29i14FlushPubScienceViewsLocked(db)
	}
	return views
}

func (h *H) pubOpenScienceDetail(c *gin.Context) {
	id, ok := pubParamID(c)
	if !ok {
		return
	}
	pubScienceViews.Lock()
	var s PubScience
	if h.DB.Where("id = ? AND status = ?", id, "published").Limit(1).Find(&s); s.ID == 0 {
		pubScienceViews.Unlock()
		resp.Fail(c, http.StatusNotFound, "内容不存在")
		return
	}
	views := addPubScienceViewLocked(h.DB, s.ID, s.Views)
	pubScienceViews.Unlock()
	resp.OK(c, gin.H{"id": s.ID, "title": s.Title, "category": s.Category, "summary": s.Summary, "content": s.Content,
		"publishedAt": s.PublishedAt, "views": views})
}
