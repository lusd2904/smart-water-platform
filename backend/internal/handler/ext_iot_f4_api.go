package handler

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/ts"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, _ *gin.RouterGroup) {
		installIotShadowDesiredAtCallbacks(h.DB)
	})
}

// The legacy configuration endpoint uses map-based GORM updates. Track only
// desired changes so telemetry updates cannot extend the acknowledgement clock.
func installIotShadowDesiredAtCallbacks(db *gorm.DB) {
	if db == nil {
		return
	}
	_ = db.Callback().Create().Before("gorm:create").Register("iot:shadow_desired_at_create", func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "iot_shadow" {
			return
		}
		now := time.Now()
		tx.Statement.SetColumn("DesiredAt", &now)
	})
	_ = db.Callback().Update().Before("gorm:update").Register("iot:shadow_desired_at_update", func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "iot_shadow" || !iotShadowDesiredChanged(tx) {
			return
		}
		now := time.Now()
		tx.Statement.SetColumn("DesiredAt", &now)
	})
}

func iotShadowDesiredChanged(tx *gorm.DB) bool {
	if values, ok := tx.Statement.Dest.(map[string]any); ok {
		for key := range values {
			if strings.EqualFold(key, "desired") {
				return true
			}
		}
	}
	return tx.Statement.Changed("Desired")
}

func iotF4Plants(c *gin.Context) ([]uint, bool) {
	if _, ok := iotMustScope(c); !ok {
		return nil, false
	}
	return mw.Get(c).PlantIDs, true
}

func (h *H) iotF4TSStatus(c *gin.Context) {
	ids, ok := iotF4Plants(c)
	if !ok {
		return
	}
	snap := ts.Snapshot()
	active := snap.Active
	if active == "" {
		active = "mysql"
	}
	requested := snap.Requested
	if requested == "" {
		requested = "mysql"
	}
	var last any
	var lag any
	var lagText string
	caliber := "mysql 模式：当前视角内 monitor_readings 最新采样时间与现在的差。这是采样滞后，不是入库墙钟。"
	if active == "tdengine" {
		caliber = "tdengine 模式：最近一次 REST 写入耗时。MySQL 原有写入和小时回写仍保留。尚未写入时没有延迟。"
		if !snap.LastWrite.IsZero() {
			last = snap.LastWrite
			sec := math.Round(snap.WriteCost.Seconds()*10) / 10
			lag = sec
			lagText = f4LagText(sec)
		} else {
			lagText = "尚未写入 TDengine"
		}
	} else if tsAt, found := h.f4LatestReading(ids); found {
		last = tsAt
		sec := time.Since(tsAt).Seconds()
		if sec < 0 {
			sec = 0
		}
		sec = math.Round(sec*10) / 10
		lag = sec
		lagText = f4LagText(sec)
	} else if len(ids) == 0 {
		lagText = "当前视角没有厂站"
	} else {
		lagText = "当前视角没有监测读数"
	}
	resp.OK(c, gin.H{
		"note": f4TsStatusNote(active, requested, snap.Fallback, snap.Reason), "caliber": iotF4Caliber,
		"backend": active, "requested": requested,
		"fallback": snap.Fallback, "fallbackReason": snap.Reason,
		"lastWriteAt": last, "writeLagSec": lag, "writeLagText": lagText,
		"writeLagCaliber": caliber,
		"retention":       ts.Retentions(),
		"retentionNote":   "库 sw 的 KEEP 等于厂级指标天数。监测秒级和设备读数的更短天数是策略常量：一个库只有一个 KEEP，不能按超级表拆开。秒级点只在 tdengine 模式额外写入，MySQL 原有写入和小时回写不动。",
	})
}

// f4TsStatusNote 只根据时序后端快照写说明，不提影子和告警联动。
func f4TsStatusNote(active, requested string, fallback bool, reason string) string {
	act := "MySQL"
	if active == "tdengine" {
		act = "TDengine"
	}
	req := "MySQL"
	if requested == "tdengine" {
		req = "TDengine"
	}
	if active == "tdengine" && !fallback {
		return "当前时序后端是 TDengine，已连通。写入：入库后额外写一份到时序库，MySQL 原有写入和小时回写仍保留。查询侧延迟取最近一次 REST 写入耗时；还没写过则没有延迟。保留天数见下方。"
	}
	if fallback {
		msg := "请求时序后端是 " + req + "，当前没有连通，已回退到 " + act + "。"
		if strings.TrimSpace(reason) != "" {
			msg += "原因：" + strings.TrimSpace(reason) + "。"
		}
		msg += "写入与查询都走 MySQL，原有写入和小时回写不动。保留天数见下方。"
		return msg
	}
	return "当前时序后端是 MySQL，没有连接 TDengine。写入与查询都在 MySQL（监测读数和小时回写）。保留天数见下方。"
}

func (h *H) f4LatestReading(ids []uint) (time.Time, bool) {
	if h == nil || h.DB == nil || len(ids) == 0 {
		return time.Time{}, false
	}
	if !h.DB.Migrator().HasTable("monitor_readings") || !h.DB.Migrator().HasTable("monitor_points") {
		return time.Time{}, false
	}
	var row model.MonitorReading
	err := h.DB.Raw("SELECT r.* FROM monitor_readings r INNER JOIN monitor_points p ON p.id = r.point_id WHERE p.plant_id IN ? ORDER BY r.ts DESC LIMIT 1", ids).Scan(&row).Error
	if err != nil || row.TS.IsZero() {
		return time.Time{}, false
	}
	return row.TS, true
}

func f4LagText(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec + 0.5)
	if s < 60 {
		return strconv.Itoa(s) + " 秒"
	}
	if s < 3600 {
		return strconv.Itoa(s/60) + " 分 " + strconv.Itoa(s%60) + " 秒"
	}
	return strconv.Itoa(s/3600) + " 小时 " + strconv.Itoa((s%3600)/60) + " 分"
}

func (h *H) iotF4Shadow(c *gin.Context) {
	ids, ok := iotF4Plants(c)
	if !ok {
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	if code == "" || len(ids) == 0 {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		return
	}
	var dev IotDevice
	if err := h.DB.Omit("SecretHash").Where("iot_code = ? AND plant_id IN ?", code, ids).Limit(1).Find(&dev).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取设备失败")
		return
	}
	if dev.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		return
	}
	body := h.f4ShadowBody(dev, time.Now())
	resp.OK(c, body)
}

func (h *H) f4ShadowBody(dev IotDevice, now time.Time) gin.H {
	var shadow IotShadow
	h.DB.Where("iot_code = ?", dev.IotCode).Limit(1).Find(&shadow)
	props, root := f4Reported(shadow.Reported)
	desired := f4JSONMap(shadow.Desired)
	cfg, hasCfg := f4ReportedCfg(root)
	ver := f4DesiredVer(shadow.Version, desired)
	desiredAt := shadow.UpdatedAt // legacy rows without desired_at use their previous clock.
	if shadow.DesiredAt != nil {
		desiredAt = *shadow.DesiredAt
	}
	ack := f4Ack(hasCfg, cfg, ver, desiredAt, now, time.Duration(iotF4AckTimeoutMin)*time.Minute)
	var cfgOut any
	if hasCfg {
		cfgOut = cfg
	}
	var reportedAt any
	if len(props) > 0 && props[0].At != nil {
		reportedAt = *props[0].At
	}
	on := iotDeviceOnline(dev, h.f4SampleSec(dev.ProductKey), now)
	return gin.H{
		"note": iotF4Note, "caliber": iotF4Caliber,
		"iotCode": dev.IotCode, "name": dev.Name, "plantId": dev.PlantID,
		"online": on, "lastSeen": dev.LastSeen, "reportedAt": reportedAt,
		"rows":           f4ShadowTable(desired, props),
		"desired":        desired,
		"desiredVersion": ver,
		"desiredAt":      desiredAt,
		"cfgVersion":     cfgOut,
		"ack":            ack,
		"ackText":        f4AckText(ack),
		"ackTimeoutMin":  iotF4AckTimeoutMin,
		"receiptNote":    "iot-sim 未订阅配置下发主题，不会把 cfgVersion 回填进 reported。未带回执版本时显示待回执；期望配置超过 " + strconv.Itoa(iotF4AckTimeoutMin) + " 分钟仍无 cfgVersion 记为回执超时。掉线仍返回最后上报值和期望配置。",
	}
}

func (h *H) f4SampleSec(productKey string) int {
	if productKey == "" || h == nil || h.DB == nil || !h.DB.Migrator().HasTable("iot_property") {
		return 0
	}
	var props []IotProperty
	h.DB.Where("product_key = ?", productKey).Find(&props)
	sec := 0
	for _, p := range props {
		if p.SampleSec > 0 && (sec == 0 || p.SampleSec < sec) {
			sec = p.SampleSec
		}
	}
	return sec
}

func (h *H) iotF4ShadowsLatest(c *gin.Context) {
	ids, ok := iotF4Plants(c)
	if !ok {
		return
	}
	codes, truncated := f4SplitCodes(c.Query("codes"), iotF4CodeMax)
	list := []gin.H{}
	if len(codes) > 0 && len(ids) > 0 {
		var devs []IotDevice
		h.DB.Omit("SecretHash").Where("iot_code IN ? AND plant_id IN ?", codes, ids).Find(&devs)
		by := map[string]IotDevice{}
		var found []string
		keys := map[string]struct{}{}
		var prodKeys []string
		for _, d := range devs {
			by[d.IotCode] = d
			found = append(found, d.IotCode)
			if d.ProductKey != "" {
				if _, ok := keys[d.ProductKey]; !ok {
					keys[d.ProductKey] = struct{}{}
					prodKeys = append(prodKeys, d.ProductKey)
				}
			}
		}
		secOf := map[string]int{}
		if len(prodKeys) > 0 && h.DB.Migrator().HasTable("iot_property") {
			var props []IotProperty
			h.DB.Where("product_key IN ?", prodKeys).Find(&props)
			for _, p := range props {
				if p.SampleSec <= 0 {
					continue
				}
				if s, ok := secOf[p.ProductKey]; !ok || p.SampleSec < s {
					secOf[p.ProductKey] = p.SampleSec
				}
			}
		}
		shadows := map[string]IotShadow{}
		if len(found) > 0 {
			var rows []IotShadow
			h.DB.Where("iot_code IN ?", found).Find(&rows)
			for _, s := range rows {
				shadows[s.IotCode] = s
			}
		}
		now := time.Now()
		for _, code := range codes {
			d, ok := by[code]
			if !ok {
				continue
			}
			sh := shadows[d.IotCode]
			props, _ := f4Reported(sh.Reported)
			var at any
			if len(props) > 0 && props[0].At != nil {
				at = *props[0].At
			}
			list = append(list, gin.H{
				"iotCode": d.IotCode, "name": d.Name, "plantId": d.PlantID,
				"online": iotDeviceOnline(d, secOf[d.ProductKey], now), "lastSeen": d.LastSeen,
				"values": f4ValueMap(props), "reportedAt": at,
			})
		}
	}
	resp.OK(c, gin.H{
		"note": iotF4Note, "caliber": iotF4Caliber,
		"list": list, "limit": iotF4CodeMax, "truncated": truncated,
	})
}

func (h *H) iotF4AlarmLinkage(c *gin.Context) {
	ids, ok := iotF4Plants(c)
	if !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 || len(ids) == 0 {
		resp.Fail(c, http.StatusNotFound, "告警不存在或无权访问")
		return
	}
	var alarm model.Alarm
	if err := h.DB.Where("id = ? AND plant_id IN ?", id, ids).Limit(1).Find(&alarm).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取告警失败")
		return
	}
	if alarm.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "告警不存在或无权访问")
		return
	}
	var rules []IotF4AlarmRule
	h.DB.Find(&rules)
	rule := f4PickRule(rules, alarm)
	since := time.Now().Add(-iotF4SeriesWindow)
	var samples []f4Sample
	from := "none"
	if rule != nil {
		samples, from = h.f4LoadSeries(alarm.PlantID, *rule, since)
	}
	basis := f4Basis{}
	if rule != nil {
		basis = f4Judge(samples, rule.Threshold, rule.RateLimit, rule.SustainMin, rule.Dir)
	}
	resp.OK(c, gin.H{
		"note": iotF4Note, "caliber": iotF4Caliber,
		"alarmId": alarm.ID, "matched": rule != nil,
		"rule":  f4RuleJSON(rule),
		"basis": f4BasisJSON(basis, from, len(samples)),
		"video": h.f4VideoJSON(alarm.PlantID, rule),
		"draft": f4Draft(alarm, rule, basis),
	})
}

func f4RuleJSON(rule *IotF4AlarmRule) any {
	if rule == nil {
		return nil
	}
	return gin.H{
		"id": rule.ID, "code": rule.Code, "kind": rule.Kind, "name": rule.Name,
		"dir": rule.Dir, "threshold": rule.Threshold, "rateLimit": rule.RateLimit,
		"sustainMin": rule.SustainMin, "level": rule.Level, "preset": rule.Preset,
		"team": rule.Team,
	}
}

func f4Num(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func f4BasisJSON(b f4Basis, from string, n int) gin.H {
	dir := b.Dir
	if dir == "" {
		dir = "high"
	}
	return gin.H{
		"threshold":  gin.H{"limit": b.ThresholdLimit, "actual": f4Num(b.ThresholdActual), "hit": b.ThresholdHit, "armed": b.ThresholdArmed, "dir": dir, "text": "最新值与规则阈值比较。high 为高于阈值，low 为低于阈值。"},
		"rate":       gin.H{"limit": b.RateLimit, "actual": f4Num(b.RateActual), "hit": b.RateHit, "armed": b.RateArmed, "text": "相对上一采样点的变化率绝对值。"},
		"sustain":    gin.H{"needMin": b.SustainNeedMin, "actualMin": b.SustainActualMin, "hit": b.SustainHit, "armed": b.SustainArmed, "text": "最近一段连续越限的分钟数。只有一个点时时长为 0。"},
		"seriesFrom": from, "seriesN": n, "hasSamples": b.HasSamples,
	}
}

func (h *H) f4LoadSeries(plant uint, rule IotF4AlarmRule, since time.Time) ([]f4Sample, string) {
	if rule.Kind != "prop" {
		if s := h.f4MetricSeries(plant, rule.Code, since); len(s) > 0 {
			return s, "metric_points"
		}
	}
	if s := h.f4MonitorSeries(plant, rule.Code, since); len(s) > 0 {
		return s, "monitor_readings"
	}
	if s := h.f4DeviceSeries(plant, rule.Code, since); len(s) > 0 {
		return s, "device_readings"
	}
	if rule.Kind == "prop" {
		if s := h.f4MetricSeries(plant, rule.Code, since); len(s) > 0 {
			return s, "metric_points"
		}
	}
	return nil, "none"
}

func (h *H) f4MetricSeries(plant uint, code string, since time.Time) []f4Sample {
	if h.DB == nil || !h.DB.Migrator().HasTable("metric_points") {
		return nil
	}
	var pts []model.MetricPoint
	if err := h.DB.Where("plant_id = ? AND code = ? AND ts >= ?", plant, code, since).Order("ts").Limit(500).Find(&pts).Error; err != nil {
		return nil
	}
	out := make([]f4Sample, 0, len(pts))
	for _, p := range pts {
		out = append(out, f4Sample{TS: p.TS, V: p.Value})
	}
	return out
}

func (h *H) f4MonitorSeries(plant uint, code string, since time.Time) []f4Sample {
	if h.DB == nil || !h.DB.Migrator().HasTable("monitor_points") || !h.DB.Migrator().HasTable("monitor_readings") {
		return nil
	}
	var pt model.MonitorPoint
	if err := h.DB.Where("plant_id = ? AND code = ?", plant, code).Limit(1).Find(&pt).Error; err != nil || pt.ID == 0 {
		return nil
	}
	var rows []model.MonitorReading
	if err := h.DB.Where("point_id = ? AND ts >= ?", pt.ID, since).Order("ts").Limit(500).Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]f4Sample, 0, len(rows))
	for _, r := range rows {
		out = append(out, f4Sample{TS: r.TS, V: r.Value})
	}
	return out
}

func (h *H) f4DeviceSeries(plant uint, code string, since time.Time) []f4Sample {
	if h.DB == nil || !h.DB.Migrator().HasTable("device_readings") || !h.DB.Migrator().HasTable("devices") {
		return nil
	}
	var rows []struct {
		TS    time.Time `gorm:"column:ts"`
		Value float64   `gorm:"column:value"`
	}
	err := h.DB.Table("device_readings AS r").
		Joins("JOIN devices AS d ON d.id = r.device_id").
		Where("d.plant_id = ? AND r.code = ? AND r.ts >= ?", plant, code, since).
		Order("r.ts").Limit(500).
		Select("r.ts AS ts, r.value AS value").Scan(&rows).Error
	if err != nil {
		return nil
	}
	out := make([]f4Sample, 0, len(rows))
	for _, r := range rows {
		out = append(out, f4Sample{TS: r.TS, V: r.Value})
	}
	return out
}

func (h *H) f4VideoJSON(plantID uint, rule *IotF4AlarmRule) gin.H {
	preset := 0
	if rule != nil {
		preset = rule.Preset
	}
	if rule == nil {
		return gin.H{"available": false, "text": "未命中联动规则，没有可联动的预置位", "iotCode": "", "name": "", "preset": 0, "plantId": plantID}
	}
	devs := h.f4VideoDevices(plantID)
	if len(devs) == 0 {
		return gin.H{"available": false, "text": "无可用视频通道", "iotCode": "", "name": "", "preset": preset, "plantId": plantID}
	}
	d := f4PickVideo(devs)
	return gin.H{
		"available": true, "text": d.Name, "iotCode": d.IotCode, "name": d.Name,
		"preset": preset, "online": d.Online, "lastSeen": d.LastSeen, "plantId": d.PlantID,
	}
}

func (h *H) f4VideoDevices(plantID uint) []IotDevice {
	if h.DB == nil || plantID == 0 || !h.DB.Migrator().HasTable("iot_device") {
		return nil
	}
	var devs []IotDevice
	h.DB.Where("plant_id = ?", plantID).Find(&devs)
	prod := map[string]IotProduct{}
	if h.DB.Migrator().HasTable("iot_product") {
		var keys []string
		seen := map[string]bool{}
		for _, d := range devs {
			if d.ProductKey != "" && !seen[d.ProductKey] {
				seen[d.ProductKey] = true
				keys = append(keys, d.ProductKey)
			}
		}
		if len(keys) > 0 {
			var ps []IotProduct
			h.DB.Where("`key` IN ?", keys).Find(&ps)
			for _, p := range ps {
				prod[p.Key] = p
			}
		}
	}
	var out []IotDevice
	for _, d := range devs {
		p := prod[d.ProductKey]
		if d.ProductKey == "video_status" || d.TargetType == "camera" || p.Category == "video" || strings.EqualFold(p.Protocol, "gb28181") {
			out = append(out, d)
		}
	}
	return out
}

func f4PickVideo(devs []IotDevice) IotDevice {
	best := 0
	var bestAt time.Time
	for i := range devs {
		var at time.Time
		if devs[i].LastSeen != nil {
			at = *devs[i].LastSeen
		}
		if i == 0 || at.After(bestAt) || (at.Equal(bestAt) && devs[i].ID < devs[best].ID) {
			best = i
			bestAt = at
		}
	}
	return devs[best]
}

func f4Draft(alarm model.Alarm, rule *IotF4AlarmRule, b f4Basis) gin.H {
	lv := alarm.Level
	if lv < 1 || lv > 3 {
		lv = 2
	}
	head := "按联动依据现场复核后再处置。"
	if rule != nil && rule.Suggest != "" {
		head = rule.Suggest
	}
	return gin.H{
		"title": "处置：" + alarm.Title, "type": bizAlarmWoTypeOf(alarm.Category),
		"level": lv, "levelName": f4LevelName(lv),
		"action": head + f4BasisText(b), "team": f4Team(alarm.Category, rule),
		"caliber": iotF4Caliber,
	}
}

func (h *H) iotF4LinkageStats(c *gin.Context) {
	ids, ok := iotF4Plants(c)
	if !ok {
		return
	}
	since := time.Now().Add(-7 * 24 * time.Hour)
	var alarms []model.Alarm
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND created_at >= ?", ids, since).Find(&alarms)
	}
	var rules []IotF4AlarmRule
	h.DB.Order("id").Find(&rules)
	counts := map[uint]int{}
	matched := 0
	for _, a := range alarms {
		if r := f4PickRule(rules, a); r != nil {
			counts[r.ID]++
			matched++
		}
	}
	type hit struct {
		ID    uint
		Code  string
		Name  string
		Level int
		Hits  int
	}
	var hits []hit
	for _, r := range rules {
		if counts[r.ID] == 0 {
			continue
		}
		hits = append(hits, hit{r.ID, r.Code, r.Name, r.Level, counts[r.ID]})
	}
	for i := 0; i < len(hits); i++ {
		for j := i + 1; j < len(hits); j++ {
			if hits[j].Hits > hits[i].Hits || (hits[j].Hits == hits[i].Hits && hits[j].Code < hits[i].Code) {
				hits[i], hits[j] = hits[j], hits[i]
			}
		}
	}
	byRule := make([]gin.H, 0, len(hits))
	for _, x := range hits {
		byRule = append(byRule, gin.H{"ruleId": x.ID, "code": x.Code, "name": x.Name, "level": x.Level, "hits": x.Hits})
	}
	videoPlants := h.f4VideoPlantSet(ids)
	videoN, woN := 0, 0
	if len(alarms) > 0 {
		var alarmIDs []uint
		for _, a := range alarms {
			alarmIDs = append(alarmIDs, a.ID)
			if videoPlants[a.PlantID] {
				videoN++
			}
		}
		if h.DB.Migrator().HasTable("work_orders") {
			var linked []uint
			h.DB.Model(&model.WorkOrder{}).Where("alarm_id IN ?", alarmIDs).Distinct().Pluck("alarm_id", &linked)
			woN = len(linked)
		}
	}
	total := len(alarms)
	resp.OK(c, gin.H{
		"note": iotF4Note, "caliber": iotF4Caliber, "days": 7,
		"alarmTotal": total, "matched": matched, "unmatched": total - matched,
		"byRule":      byRule,
		"videoLinked": videoN, "videoRate": f4Ratio(videoN, total),
		"workOrderLinked": woN, "workOrderRate": f4Ratio(woN, total),
		"videoCaliber":     "有视频联动 = 告警所在厂存在视频类设备（产品类别 video、协议 gb28181、产品 video_status 或目标 camera）。找不到不计，不编造通道。",
		"workOrderCaliber": "已转工单 = work_orders.alarm_id 能对上。本接口只统计，不创建工单。",
		"ruleCaliber":      "命中 = 告警标题、内容或证据里的指标编码对上规则。近 7 天按 created_at，并按当前视角厂站过滤。",
	})
}

func f4Ratio(n, d int) float64 {
	if d <= 0 {
		return 0
	}
	return math.Round(float64(n)/float64(d)*1000) / 1000
}

func (h *H) f4VideoPlantSet(ids []uint) map[uint]bool {
	out := map[uint]bool{}
	if h.DB == nil || len(ids) == 0 || !h.DB.Migrator().HasTable("iot_device") {
		return out
	}
	var devs []IotDevice
	h.DB.Where("plant_id IN ?", ids).Find(&devs)
	prod := map[string]IotProduct{}
	if h.DB.Migrator().HasTable("iot_product") {
		var ps []IotProduct
		h.DB.Where("category = ? OR protocol = ?", "video", "gb28181").Find(&ps)
		for _, p := range ps {
			prod[p.Key] = p
		}
	}
	for _, d := range devs {
		p := prod[d.ProductKey]
		if d.ProductKey == "video_status" || d.TargetType == "camera" || p.Category == "video" || strings.EqualFold(p.Protocol, "gb28181") {
			out[d.PlantID] = true
		}
	}
	return out
}
