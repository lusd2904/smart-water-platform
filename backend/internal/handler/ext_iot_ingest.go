package handler

// 订阅 sw/v1/+/+/+/telemetry，QoS 1，断线自动重连。
// 地址 SW_IOT_MQTT_URL，账号 SW_IOT_MQTT_USER / SW_IOT_MQTT_PASSWORD（与 docker-compose 一致）。代码里不写默认口令，日志不打印地址里的账号。
//
// 入库五步：校验设备（iot_code 存在，且厂站编码、产品与主题一致）→ 按 iot_bind 写读数 →
// 按 ext_iot_quality.go 写 q → 更新 last_seen、online、影子 reported、小时统计 →
// 整点把厂级指标汇总进 metric_points（只用 q=0，没有合格点就不插 0）。
// 读数按条数或时间窗口批量提交；同一设备及适配器的状态在内存合并。
// Flush 可供外部同步刷盘，SetSynchronous 可用于需要即时持久化的调用方。

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"swplatform/internal/model"
	"swplatform/internal/ts"
)

const (
	iotBatchMax           = 500
	iotFlushEvery         = time.Second
	iotReloadEvery        = 5 * time.Minute
	iotTopicFilter        = "sw/v1/+/+/+/telemetry"
	iotAdapterTopicFilter = "sw/v1/GROUP/adapter/+/heartbeat"
)

type iotMsg struct {
	topic string
	body  []byte
	recv  time.Time
}

type iotDevInfo struct {
	Code, Product, Protocol, OrgPath string
	PlantID                          uint
	Secs                             []int
	t29i7CreatedAt                   time.Time
}

type iotBindInfo struct {
	Prop, Target, TargetCode, Agg string
	TargetID                      uint
	SampleSec                     int
	Limit                         float64
	PointName                     string
	Rule                          iotPropRule
}

type iotAlarmHit struct {
	Point        uint
	Name         string
	Limit, Value float64
	Q            int8
	At           time.Time
	Plant        uint
	Org          string
}

type iotPend struct {
	mon, devOK   bool
	monRow       IotMonReading
	devRow       IotDevReading
	t29i7Latest  []t29i7IotPointLatest
	t29i7Source  string
	t29i7Current bool
	mets         []iotMetPut
	code, prop   string
	hour         time.Time
	q            int8
	late         bool
	alarms       []iotAlarmHit
	plant        uint
}

type iotMetPut struct {
	Plant             uint
	Source, Code, Agg string
	Sec               int
	Value             float64
	At, Hour          time.Time
}

// iotMetricHour stores mergeable totals for one hourly value. Its primary key
// serializes writers across instances; iotMetricSample provides durable deduplication.
type iotMetricHour struct {
	PlantID    uint      `gorm:"primaryKey;autoIncrement:false"`
	Code       string    `gorm:"size:64;primaryKey"`
	Hour       time.Time `gorm:"primaryKey"`
	Agg        string    `gorm:"size:8"`
	Sec        int
	Count      int64
	Sum        float64
	LastValue  float64
	LastAt     time.Time
	LastSource string `gorm:"size:128"`
}

func (iotMetricHour) TableName() string { return "iot_metric_hour" }

type iotMetricSample struct {
	ID      uint      `gorm:"primaryKey"`
	PlantID uint      `gorm:"uniqueIndex:uk_iot_metric_sample,priority:1;index:idx_iot_metric_sample_hour,priority:1"`
	Code    string    `gorm:"size:64;uniqueIndex:uk_iot_metric_sample,priority:2;index:idx_iot_metric_sample_hour,priority:2"`
	Source  string    `gorm:"size:128;uniqueIndex:uk_iot_metric_sample,priority:3"`
	At      time.Time `gorm:"uniqueIndex:uk_iot_metric_sample,priority:4"`
	Hour    time.Time `gorm:"index:idx_iot_metric_sample_hour,priority:3"`
	Value   float64
}

func (iotMetricSample) TableName() string { return "iot_metric_samples" }

type iotStatAcc struct {
	Code     string
	Hour     time.Time
	Expected int
	iotCounts
}

type iotMetAcc struct {
	PlantID uint
	Code    string
	Agg     string
	Sec     int
	Hour    time.Time
	Vals    []iotTimed
	Written bool
}

type iotTimed struct {
	At     time.Time
	V      float64
	Source string
}

type iotAlarmMem struct {
	Since, Last time.Time
	Fired       bool
}

type iotLive struct {
	At     time.Time
	Online bool
}

type iotAdapterHBRec struct {
	topicName string
	hb        iotAdapterHeartbeat
	recv      time.Time
}

type iotMetBatchItem struct {
	key     string
	acc     iotMetAcc
	publish bool
}

// iotFlushBatch 表示从内存缓冲区快照剥离出的待落库批次，仅由持有 flushMu 的单次刷盘独占消费。
type iotFlushBatch struct {
	pending          []iotPend
	stat             map[string]*iotStatAcc
	met              []iotMetBatchItem
	shadow           map[string]string
	shadowAt         map[string]time.Time
	live             map[string]iotLive
	adp              map[string]time.Time
	adpHB            map[string]iotAdapterHBRec
	tsw              ts.Writer
	tsBuf            []ts.Point
	t29i7LatestReady bool
}

func (b *iotFlushBatch) empty() bool {
	return len(b.pending) == 0 && len(b.stat) == 0 && len(b.met) == 0 &&
		len(b.shadow) == 0 && len(b.live) == 0 && len(b.adp) == 0 &&
		len(b.adpHB) == 0 && len(b.tsBuf) == 0
}

func (b *iotFlushBatch) addStat(code string, hour time.Time, c iotCounts, expected int) {
	if code == "" || hour.IsZero() {
		return
	}
	if c.Received == 0 && c.Valid == 0 && c.Dup == 0 && c.Late == 0 && expected <= 0 {
		return
	}
	if b.stat == nil {
		b.stat = map[string]*iotStatAcc{}
	}
	key := fmt.Sprintf("%s\x00%d", code, hour.Unix())
	a := b.stat[key]
	if a == nil {
		a = &iotStatAcc{Code: code, Hour: hour}
		b.stat[key] = a
	}
	if expected > a.Expected {
		a.Expected = expected
	}
	a.Received += c.Received
	a.Valid += c.Valid
	a.Dup += c.Dup
	a.Late += c.Late
}

type iotIngest struct {
	mu                 sync.Mutex
	flushMu            sync.Mutex // 独立于 mu 的刷盘互斥锁；加锁顺序恒为 flushMu -> mu
	synchronous        bool
	db                 *gorm.DB
	ch                 chan iotMsg
	dev                map[string]*iotDevInfo
	binds              map[string][]iotBindInfo
	qst                *iotQState
	pending            []iotPend
	stat               map[string]*iotStatAcc
	met                map[string]*iotMetAcc
	seen               map[string]int64
	alarm              map[uint]*iotAlarmMem
	alarmOpen          map[string]bool
	live               map[string]iotLive
	shadow             map[string]string
	shadowAt           map[string]time.Time
	adp                map[string]time.Time
	adpHB              map[string]iotAdapterHBRec
	t29i7LatestReady   bool
	t29i7Samples       map[string]t29i7Sample
	t29i7DeviceSources map[string]string
	t29i7AlarmLevels   map[string]int
	t29i7StartedAt     time.Time
	adpCheckAt         time.Time
	expAt              time.Time
	logAt              time.Time
	dropN              int64
	badN               int
	skipN              int
	tsw                ts.Writer
	tsBuf              []ts.Point
}

func iotRun(h *H) {
	if h == nil || h.DB == nil {
		log.Printf("[iot] 无数据库，未订阅")
		return
	}
	rawURL := strings.TrimSpace(os.Getenv("SW_IOT_MQTT_URL"))
	if rawURL == "" {
		log.Printf("[iot] SW_IOT_MQTT_URL 为空，未订阅")
		return
	}
	user := os.Getenv("SW_IOT_MQTT_USER")
	pass := os.Getenv("SW_IOT_MQTT_PASSWORD")
	if pass == "" {
		pass = os.Getenv("SW_IOT_MQTT_PASS") // 兼容早期变量名
	}
	g := newIotIngest(h.DB)
	if w, ok := h.TS.(ts.Writer); ok {
		g.tsw = w
	}
	if err := g.reload(); err != nil {
		log.Printf("[iot] 装载绑定失败: %v", err)
	}
	opts := mqtt.NewClientOptions().AddBroker(rawURL)
	opts.SetClientID(fmt.Sprintf("sw-platform-iot-%d", os.Getpid()))
	opts.SetAutoReconnect(true)
	opts.SetConnectRetry(true)
	opts.SetConnectRetryInterval(5 * time.Second)
	opts.SetConnectTimeout(10 * time.Second)
	opts.SetKeepAlive(30 * time.Second)
	opts.SetOrderMatters(false)
	opts.SetCleanSession(true)
	if user != "" {
		opts.SetUsername(user)
		opts.SetPassword(pass)
	}
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		for _, filter := range []string{iotTopicFilter, iotAdapterTopicFilter} {
			f := filter
			tok := c.Subscribe(f, 1, g.onMessage)
			go func() {
				tok.Wait()
				if err := tok.Error(); err != nil {
					log.Printf("[iot] 订阅 %s 失败: %v", f, err)
					return
				}
				log.Printf("[iot] 已订阅 %s", f)
			}()
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		log.Printf("[iot] MQTT 断开: %v", err)
	})
	client := mqtt.NewClient(opts)
	tok := client.Connect()
	if !tok.WaitTimeout(10 * time.Second) {
		log.Printf("[iot] MQTT 尚未连上 %s，将自动重试", iotBrokerLabel(rawURL))
	} else if err := tok.Error(); err != nil {
		log.Printf("[iot] MQTT 连接失败: %v", err)
	} else {
		log.Printf("[iot] MQTT 已连接 %s", iotBrokerLabel(rawURL))
	}
	RegisterShutdown(func() {
		client.Disconnect(250)
		g.Flush()
	})
	g.loop()
}

func newIotIngest(db *gorm.DB) *iotIngest {
	g := &iotIngest{
		db: db, ch: make(chan iotMsg, 2048), qst: newIotQState(),
		stat: map[string]*iotStatAcc{}, met: map[string]*iotMetAcc{},
		seen: map[string]int64{}, alarm: map[uint]*iotAlarmMem{}, alarmOpen: map[string]bool{},
		live: map[string]iotLive{}, shadow: map[string]string{}, shadowAt: map[string]time.Time{}, adp: map[string]time.Time{},
		adpHB:        map[string]iotAdapterHBRec{},
		t29i7Samples: map[string]t29i7Sample{}, t29i7DeviceSources: map[string]string{}, t29i7AlarmLevels: map[string]int{}, t29i7StartedAt: time.Now(),
	}
	if db != nil {
		g.t29i7LatestReady = db.Migrator().HasTable(&t29i7IotPointLatest{})
		if err := db.AutoMigrate(&iotMetricHour{}, &iotMetricSample{}); err != nil {
			log.Printf("[iot] 指标聚合状态表初始化失败: %v", err)
			return g
		}
		if err := db.Where("hour < ?", time.Now().Add(-24*time.Hour)).Delete(&iotMetricSample{}).Error; err != nil {
			log.Printf("[iot] 清理过期指标采样状态失败: %v", err)
		}
		if err := db.Where("hour < ?", time.Now().Add(-24*time.Hour)).Delete(&iotMetricHour{}).Error; err != nil {
			log.Printf("[iot] 清理过期指标聚合状态失败: %v", err)
		}
		// Restore unfinished hours even if no further telemetry arrives after restart.
		var hours []iotMetricHour
		if err := db.Select("plant_id", "code", "hour", "agg", "sec").Where("hour >= ?", time.Now().Add(-24*time.Hour)).Find(&hours).Error; err != nil {
			log.Printf("[iot] 恢复指标聚合状态失败: %v", err)
		} else {
			for _, hour := range hours {
				g.metricAcc(iotMetPut{Plant: hour.PlantID, Code: hour.Code, Hour: hour.Hour, Agg: hour.Agg, Sec: hour.Sec})
			}
		}
		g.t29i7RestoreSamples()
		if db.Migrator().HasTable(&model.Alarm{}) {
			if open, err := iotOpenAlarms(db); err == nil {
				g.alarmOpen = open
			}
		}
	}
	return g
}

func iotBrokerLabel(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "broker"
	}
	return u.Scheme + "://" + u.Host
}

func (g *iotIngest) onMessage(_ mqtt.Client, m mqtt.Message) {
	body := append([]byte(nil), m.Payload()...)
	now := time.Now()
	if err := iotAuthenticate(g.db, m.Topic(), body, now); err != nil {
		return
	}
	msg := iotMsg{topic: m.Topic(), body: body, recv: now}
	select {
	case g.ch <- msg:
	default:
		atomic.AddInt64(&g.dropN, 1)
	}
}

func (g *iotIngest) loop() {
	flush := time.NewTicker(iotFlushEvery)
	reload := time.NewTicker(iotReloadEvery)
	defer flush.Stop()
	defer reload.Stop()
	for {
		select {
		case msg := <-g.ch:
			g.handle(msg)
		case now := <-flush.C:
			g.flushWithTick(now)
		case <-reload.C:
			if err := g.reload(); err != nil {
				log.Printf("[iot] 刷新缓存: %v", err)
			}
		}
	}
}

// handle 与 Flush 共用内存锁 mu；慢 DB 写入在独立的 flushMu 下两段式完成，避免阻塞入队与质量判定。
func (g *iotIngest) handle(msg iotMsg) {
	g.mu.Lock()
	g.handleLocked(msg)
	needFlush := g.db != nil && (g.synchronous || len(g.pending) >= iotBatchMax || len(g.live) >= iotBatchMax)
	g.mu.Unlock()
	if needFlush {
		g.flushBatch()
	}
}

func (g *iotIngest) handleLocked(msg iotMsg) {
	if adpName, ok := iotParseAdapterTopic(msg.topic); ok {
		g.handleAdapterHeartbeatLocked(adpName, msg.body, msg.recv)
		return
	}
	plant, product, code, ok := iotParseTopic(msg.topic)
	if !ok {
		g.badN++
		return
	}
	tel, err := iotParseTelemetry(msg.body)
	if err != nil {
		g.badN++
		return
	}
	dev := g.dev[code]
	if dev == nil || iotPlantCode(dev.PlantID) != plant || dev.Product != product {
		g.skipN++
		return
	}
	devTS := time.UnixMilli(tel.TS)
	late := iotLate(devTS, msg.recv)
	msgFault := tel.Fault || iotSkewFault(devTS, msg.recv) || iotAnySelfcheckBad(tel.Props)
	g.noteLive(dev, msg.recv, tel)
	binds := g.binds[code]
	persistedDuplicates := g.t29i7PersistedDuplicates(binds, tel, devTS)
	byProp := map[string][]iotBindInfo{}
	var order []string
	for _, b := range binds {
		if _, ok := byProp[b.Prop]; !ok {
			order = append(order, b.Prop)
		}
		byProp[b.Prop] = append(byProp[b.Prop], b)
	}
	hour := devTS.Truncate(time.Hour)
	for _, prop := range order {
		list := byProp[prop]
		ptr, exists := tel.Props[prop]
		if !exists {
			// 分批上报：报文没带的已绑定属性（未到采样周期）不算缺测、不计 received；只有显式 value=null 才算缺测
			continue
		}
		present := ptr != nil
		var val float64
		if present {
			val = *ptr
		}
		rule := list[0].Rule
		rule.SampleSec = t29i7SampleSec(list[0])
		fault, maint := msgFault || tel.PtFault[prop], tel.Maint || tel.PtMaint[prop]
		key := fmt.Sprintf("%s\x00%s\x00%d\x00%s", code, prop, tel.TS, tel.t29i7Source)
		if g.dupMem(key, hour) || persistedDuplicates[prop] || (tel.t29i7Source == "mqtt" && g.t29i7IsResend(code, prop, devTS, tel.Seq, rule, present, val, fault, maint)) {
			g.addStat(code, hour, iotTally(1, 1, iotQOK, late), 0)
			continue
		}
		q, current := g.t29i7JudgeSample(code, prop, devTS, msg.recv, tel.t29i7Source, rule, present, val, fault, maint)
		if current {
			sample := g.t29i7Samples[iotQKey(code, prop)]
			sample.Seq = tel.Seq
			g.t29i7Samples[iotQKey(code, prop)] = sample
		}
		if !present {
			p := iotPend{code: code, prop: prop, hour: hour, q: q, late: late, plant: dev.PlantID, t29i7Source: tel.t29i7Source, t29i7Current: current}
			for _, b := range list {
				if b.Target == "monitor" {
					p.t29i7Latest = append(p.t29i7Latest, t29i7IotPointLatest{
						PointID: b.TargetID, PlantID: dev.PlantID, PointCode: t29i7PointCode(b, list, dev.PlantID), IotCode: code, PropCode: prop, SampleSec: t29i7SampleSec(b), Value: nil, Q: q,
						DevTS: &devTS, RecvTS: msg.recv, Source: tel.t29i7Source,
					})
				}
			}
			// A null without a monitor destination has no database row to flush.
			// Preserve immediate received/missing accounting for metric-only batches.
			if len(p.t29i7Latest) == 0 {
				g.addStat(code, hour, iotTally(0, 0, q, late), 0)
				if current {
					g.t29i7PointReport(code, prop, dev.PlantID, q)
					for _, b := range list {
						g.t29i7QualityAlarmEvent(t29i7QualityEvidence(code, prop, b.Target, b.TargetID, b.TargetCode), dev.PlantID, prop, "属性 "+prop, q)
					}
				}
				continue
			}
			g.pending = append(g.pending, p)
			continue
		}
		p := iotPend{code: code, prop: prop, hour: hour, q: q, late: late, plant: dev.PlantID, t29i7Source: tel.t29i7Source, t29i7Current: current}
		for _, b := range list {
			switch b.Target {
			case "monitor":
				p.mon = true
				p.monRow = IotMonReading{PointID: b.TargetID, TS: devTS, Value: val, Q: q}
				value := val
				p.t29i7Latest = append(p.t29i7Latest, t29i7IotPointLatest{
					PointID: b.TargetID, PlantID: dev.PlantID, PointCode: t29i7PointCode(b, list, dev.PlantID), IotCode: code, PropCode: prop, SampleSec: t29i7SampleSec(b), Value: &value, Q: q,
					QualityRun: g.t29i7QualityRun(code, prop),
					DevTS:      &devTS, RecvTS: msg.recv, Source: tel.t29i7Source,
				})
				limit := t29i7ResolveAlarmLimit(g.db, code, prop, b.Limit)
				p.alarms = append(p.alarms, iotAlarmHit{
					Point: b.TargetID, Name: b.PointName, Limit: limit, Value: val,
					Q: q, At: devTS, Plant: dev.PlantID, Org: dev.OrgPath,
				})
			case "device":
				if b.TargetCode == "" || len(b.TargetCode) > 16 {
					continue
				}
				p.devOK = true
				p.devRow = IotDevReading{DeviceID: b.TargetID, Code: b.TargetCode, TS: devTS, Value: val, Q: q}
			case "metric":
				p.mets = append(p.mets, iotMetPut{
					Plant: dev.PlantID, Source: code + "\x00" + prop, Code: b.TargetCode, Agg: b.Agg, Sec: b.SampleSec,
					Value: val, At: devTS, Hour: hour,
				})
			}
		}
		if !p.mon && !p.devOK {
			g.addStat(code, hour, iotTally(0, 0, q, late), 0)
			if q == iotQOK && tel.t29i7Source == "mqtt" {
				for _, m := range p.mets {
					g.addMetric(m)
				}
			}
			for _, m := range p.mets {
				if !current || tel.t29i7Source != "mqtt" {
					continue
				}
				g.t29i7QualityAlarmEvent(t29i7QualityEvidence(code, prop, "metric", 0, m.Code), dev.PlantID, m.Code, "指标 "+m.Code, q)
			}
			if current {
				g.t29i7PointReport(code, prop, dev.PlantID, q)
			}
			continue
		}
		g.pending = append(g.pending, p)
	}
}

func (g *iotIngest) noteLive(dev *iotDevInfo, recv time.Time, tel iotTelemetry) {
	online := true
	if p := tel.Props["online"]; p != nil && *p < 1 {
		online = false
	}
	if old, ok := g.live[dev.Code]; ok && recv.Before(old.At) {
		return
	}
	if recv.Before(g.shadowAt[dev.Code]) {
		return
	}
	if g.t29i7DeviceSources == nil {
		g.t29i7DeviceSources = map[string]string{}
	}
	g.t29i7DeviceSources[dev.Code] = tel.t29i7Source
	g.live[dev.Code] = iotLive{At: recv, Online: online}
	if dev.Protocol != "" && dev.PlantID > 0 {
		key := fmt.Sprintf("%d\x00%s", dev.PlantID, dev.Protocol)
		if recv.After(g.adp[key]) {
			g.adp[key] = recv
		}
	}
	body, err := json.Marshal(struct {
		TS       int64               `json:"ts"`
		Seq      int64               `json:"seq"`
		Props    map[string]*float64 `json:"props"`
		Maint    bool                `json:"maint"`
		Fault    bool                `json:"fault"`
		Backfill bool                `json:"backfill"`
		Source   string              `json:"source"`
	}{tel.TS, tel.Seq, tel.Props, tel.Maint, tel.Fault, tel.Backfill, tel.t29i7Source})
	if err == nil {
		g.shadow[dev.Code] = string(body)
		g.shadowAt[dev.Code] = recv
	}
}

func (g *iotIngest) dupMem(key string, hour time.Time) bool {
	if prev, ok := g.seen[key]; ok {
		return prev == hour.Unix()
	}
	g.seen[key] = hour.Unix()
	return false
}

func (g *iotIngest) hitAlarms(dev *iotDevInfo, list []iotBindInfo, val float64, q int8, at time.Time) {
	for _, b := range list {
		if b.Target != "monitor" || b.Limit <= 0 {
			continue
		}
		g.noteAlarm(iotAlarmHit{
			Point: b.TargetID, Name: b.PointName, Limit: b.Limit, Value: val,
			Q: q, At: at, Plant: dev.PlantID, Org: dev.OrgPath,
		})
	}
}

// SetSynchronous 开启后每次 handle 返回前刷盘，供同步调用及测试使用。
func (g *iotIngest) SetSynchronous(enabled bool) {
	g.mu.Lock()
	g.synchronous = enabled
	needFlush := enabled && g.db != nil
	g.mu.Unlock()
	if needFlush {
		g.Flush()
	}
}

// Flush 同步排空调用时已入队的报文与缓冲；停机时先停止生产者，再调用本方法。
// 两段式无锁刷盘：先在 mu 内快速 swap 批次并立即释放 mu，再在 flushMu 下执行 DB 批量写入。
func (g *iotIngest) Flush() {
	if g == nil {
		return
	}
	g.flushMu.Lock()
	defer g.flushMu.Unlock()
	g.mu.Lock()
	for n := len(g.ch); n > 0; n-- {
		select {
		case msg := <-g.ch:
			g.handleLocked(msg)
		default:
		}
	}
	var batch *iotFlushBatch
	if g.db != nil {
		batch = g.takeFlushBatchLocked(time.Now(), false)
	}
	g.mu.Unlock()
	if batch != nil && !batch.empty() {
		g.writeFlushBatch(batch)
	}
}

func (g *iotIngest) flushBatch() {
	if g == nil || g.db == nil {
		return
	}
	g.flushMu.Lock()
	defer g.flushMu.Unlock()
	g.mu.Lock()
	batch := g.takeFlushBatchLocked(time.Now(), false)
	g.mu.Unlock()
	if !batch.empty() {
		g.writeFlushBatch(batch)
	}
}

func (g *iotIngest) flushWithTick(now time.Time) {
	if g == nil {
		return
	}
	g.flushMu.Lock()
	defer g.flushMu.Unlock()
	g.mu.Lock()
	g.touchExpected(now)
	var batch *iotFlushBatch
	if g.db != nil {
		batch = g.takeFlushBatchLocked(now, true)
	}
	g.mu.Unlock()
	if batch != nil && !batch.empty() {
		g.writeFlushBatch(batch)
	}
	g.mu.Lock()
	g.checkAdapterOffline(now)
	g.maybePrune(now)
	g.maybeLog(now)
	g.mu.Unlock()
}

func (g *iotIngest) flush() { g.Flush() }

func (g *iotIngest) takeFlushBatchLocked(now time.Time, roll bool) *iotFlushBatch {
	batch := &iotFlushBatch{
		tsw:              g.tsw,
		t29i7LatestReady: g.t29i7LatestReady,
	}
	if len(g.pending) > 0 {
		batch.pending = g.pending
		g.pending = nil
	}
	if len(g.stat) > 0 {
		batch.stat = g.stat
		g.stat = map[string]*iotStatAcc{}
	}
	cur := now.Truncate(time.Hour)
	for k, acc := range g.met {
		rollPublish := roll && !acc.Written && acc.Hour.Before(cur)
		if len(acc.Vals) > 0 || rollPublish {
			copied := *acc
			copied.Vals = acc.Vals
			acc.Vals = nil
			publish := acc.Written || acc.Hour.Before(cur)
			if rollPublish {
				publish = true
			}
			batch.met = append(batch.met, iotMetBatchItem{key: k, acc: copied, publish: publish})
		} else if roll && len(acc.Vals) == 0 && acc.Written && acc.Hour.Before(cur.Add(-24*time.Hour)) {
			delete(g.met, k)
		}
	}
	if len(g.shadow) > 0 {
		batch.shadow = g.shadow
		batch.shadowAt = g.shadowAt
		g.shadow = map[string]string{}
		g.shadowAt = map[string]time.Time{}
	}
	if len(g.live) > 0 {
		batch.live = g.live
		g.live = map[string]iotLive{}
	}
	if len(g.adp) > 0 {
		batch.adp = g.adp
		g.adp = map[string]time.Time{}
	}
	if len(g.adpHB) > 0 {
		batch.adpHB = g.adpHB
		g.adpHB = map[string]iotAdapterHBRec{}
	}
	if len(g.tsBuf) > 0 {
		batch.tsBuf = g.tsBuf
		g.tsBuf = nil
	}
	return batch
}

func (g *iotIngest) writeFlushBatch(batch *iotFlushBatch) {
	g.flushRowsBatch(batch)
	g.flushMetricsBatch(batch)
	g.flushStatsBatch(batch)
	g.flushShadowBatch(batch)
	g.flushDevicesBatch(batch)
	g.flushAdaptersBatch(batch)
	g.flushAdapterHeartbeatsBatch(batch)
	g.flushTSBatch(batch)
}

func (g *iotIngest) flushRowsBatch(batch *iotFlushBatch) {
	if len(batch.pending) == 0 {
		return
	}
	var mons []IotMonReading
	var devs []IotDevReading
	for _, p := range batch.pending {
		if p.mon {
			mons = append(mons, p.monRow)
		}
		if p.devOK {
			devs = append(devs, p.devRow)
		}
	}
	var monDup, devDup []bool
	var merged []*iotMetAcc
	var metricPoints []model.MetricPoint
	var latestRows []t29i7IotPointLatest
	err := g.db.Transaction(func(tx *gorm.DB) (err error) {
		monDup, err = iotInsertReadings(tx, mons, []string{"point_id", "ts"},
			func(r IotMonReading) string { return fmt.Sprintf("%d/%d", r.PointID, r.TS.UnixNano()) },
			func(r IotMonReading) []any { return []any{r.PointID, r.TS} },
			"PointID", "TS", "Value", "Q")
		if err != nil {
			return err
		}
		devDup, err = iotInsertReadings(tx, devs, []string{"device_id", "code", "ts"},
			func(r IotDevReading) string { return fmt.Sprintf("%d/%s/%d", r.DeviceID, r.Code, r.TS.UnixNano()) },
			func(r IotDevReading) []any { return []any{r.DeviceID, r.Code, r.TS} },
			"DeviceID", "Code", "TS", "Value", "Q")
		if err != nil {
			return err
		}
		groups := map[string]*iotMetAcc{}
		mi, di := 0, 0
		for _, p := range batch.pending {
			raw, dups := 0, 0
			if p.mon {
				raw++
				if monDup[mi] {
					dups++
				}
				mi++
			}
			if p.devOK {
				raw++
				if devDup[di] {
					dups++
				}
				di++
			}
			if raw > 0 && dups >= raw {
				continue
			}
			if batch.t29i7LatestReady {
				latestRows = append(latestRows, p.t29i7Latest...)
			}
			if p.q != iotQOK || p.t29i7Source != "mqtt" {
				continue
			}
			for _, m := range p.mets {
				if !iotMetricEligible(m) {
					continue
				}
				key := iotMetricKey(m.Plant, m.Code, m.Hour)
				acc := groups[key]
				if acc == nil {
					acc = &iotMetAcc{PlantID: m.Plant, Code: m.Code, Agg: m.Agg, Sec: m.Sec, Hour: m.Hour}
					groups[key] = acc
				}
				acc.Vals = append(acc.Vals, iotTimed{At: m.At, V: m.Value, Source: m.Source})
			}
		}
		// Consistent lock order prevents deadlocks when batches span multiple hours.
		keys := make([]string, 0, len(groups))
		for key := range groups {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			acc := groups[key]
			publish := acc.Hour.Before(time.Now().Truncate(time.Hour))
			point, err := iotMergeMetric(tx, acc, publish)
			if err != nil {
				return err
			}
			if point != nil {
				metricPoints = append(metricPoints, *point)
			}
			acc.Written = publish
			merged = append(merged, acc)
		}
		if batch.t29i7LatestReady {
			if err := t29i7UpsertLatest(tx, latestRows); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("[iot] 读数批量写入，保留缓冲等待重试: %v", err)
		g.mu.Lock()
		g.pending = append(batch.pending, g.pending...)
		g.mu.Unlock()
		return
	}
	mi, di := 0, 0
	for _, p := range batch.pending {
		raw, dups := 0, 0
		if p.mon {
			raw++
			if monDup[mi] {
				dups++
			} else if batch.tsw != nil {
				batch.tsBuf = append(batch.tsBuf, ts.Point{Kind: "monitor", PlantID: p.plant, PointID: p.monRow.PointID, Code: p.prop, TS: p.monRow.TS, Value: p.monRow.Value, Q: p.monRow.Q})
			}
			mi++
		}
		if p.devOK {
			raw++
			if devDup[di] {
				dups++
			} else if batch.tsw != nil {
				batch.tsBuf = append(batch.tsBuf, ts.Point{Kind: "device", PlantID: p.plant, DeviceID: p.devRow.DeviceID, Code: p.devRow.Code, TS: p.devRow.TS, Value: p.devRow.Value, Q: p.devRow.Q})
			}
			di++
		}
		batch.addStat(p.code, p.hour, iotTally(raw, dups, p.q, p.late), 0)
	}
	if batch.tsw != nil {
		for _, point := range metricPoints {
			batch.tsBuf = append(batch.tsBuf, ts.Point{Kind: "metric", PlantID: point.PlantID, Code: point.Code, TS: point.TS, Value: point.Value})
		}
	}
	// 短暂重新加锁写回内存状态（指标 Written 标记与告警/质量状态机）
	g.mu.Lock()
	for _, acc := range merged {
		tracked := g.metricAcc(iotMetPut{Plant: acc.PlantID, Code: acc.Code, Agg: acc.Agg, Sec: acc.Sec, Hour: acc.Hour})
		tracked.Written = tracked.Written || acc.Written
	}
	mi, di = 0, 0
	for _, p := range batch.pending {
		raw, dups := 0, 0
		if p.mon {
			raw++
			if monDup[mi] {
				dups++
			}
			mi++
		}
		if p.devOK {
			raw++
			if devDup[di] {
				dups++
			}
			di++
		}
		if raw > 0 && dups >= raw {
			continue
		}
		if !p.t29i7Current || p.t29i7Source != "mqtt" {
			continue
		}
		for _, a := range p.alarms {
			g.noteAlarm(a)
		}
		for _, latest := range p.t29i7Latest {
			g.t29i7QualityAlarm(latest, p.q)
		}
		g.t29i7PointReport(p.code, p.prop, p.plant, p.q)
		if len(p.t29i7Latest) == 0 && p.devOK {
			g.t29i7QualityAlarmEvent(
				t29i7QualityEvidence(p.code, p.prop, "device", p.devRow.DeviceID, p.devRow.Code),
				p.plant, p.devRow.Code, fmt.Sprintf("设备 %d 属性 %s", p.devRow.DeviceID, p.prop), p.q,
			)
		}
	}
	g.mu.Unlock()
}

// iotInsertReadings 用联合唯一索引批量判断重报，保留逐报文统计语义。
// 查询和插入均每批不超过一百行；同批重复先在内存合并，避免依赖批量自增 ID 推算。
func iotInsertReadings[T any](db *gorm.DB, rows []T, columns []string, key func(T) string, tuple func(T) []any, selected ...string) ([]bool, error) {
	dups := make([]bool, len(rows))
	known := map[string]bool{}
	for start := 0; start < len(rows); start += 100 {
		end := min(start+100, len(rows))
		tuples := make([][]any, 0, end-start)
		for _, r := range rows[start:end] {
			tuples = append(tuples, tuple(r))
		}
		var existing []T
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("("+strings.Join(columns, ",")+") IN ?", tuples).Find(&existing).Error; err != nil {
			return nil, err
		}
		for _, r := range existing {
			known[key(r)] = true
		}
	}
	fresh := make([]T, 0, len(rows))
	for i, r := range rows {
		k := key(r)
		dups[i] = known[k]
		if !known[k] {
			fresh = append(fresh, r)
			known[k] = true
		}
	}
	if len(fresh) > 0 {
		q := db
		if db.Dialector.Name() == "mysql" {
			q = q.Clauses(clause.Insert{Modifier: "IGNORE"})
		} else {
			q = q.Clauses(clause.OnConflict{DoNothing: true})
		}
		r := q.Select(selected).CreateInBatches(&fresh, 100)
		if r.Error != nil {
			return nil, r.Error
		}
		// 其他写入者抢先插入时回滚本事务，下轮重新读取，避免错计 received/dup。
		if r.RowsAffected != int64(len(fresh)) {
			return nil, fmt.Errorf("批量读数存在并发重报，等待重试")
		}
	}
	return dups, nil
}

func (g *iotIngest) addStat(code string, hour time.Time, c iotCounts, expected int) {
	if code == "" || hour.IsZero() {
		return
	}
	if c.Received == 0 && c.Valid == 0 && c.Dup == 0 && c.Late == 0 && expected <= 0 {
		return
	}
	key := fmt.Sprintf("%s\x00%d", code, hour.Unix())
	a := g.stat[key]
	if a == nil {
		a = &iotStatAcc{Code: code, Hour: hour}
		g.stat[key] = a
	}
	if expected > a.Expected {
		a.Expected = expected
	}
	a.Received += c.Received
	a.Valid += c.Valid
	a.Dup += c.Dup
	a.Late += c.Late
}

// iotIncoming 统一批量冲突更新的方言差异，列名均来自代码常量。
func iotIncoming(db *gorm.DB, column string) string {
	if db.Dialector.Name() == "mysql" {
		return "VALUES(" + column + ")"
	}
	return "excluded." + column
}

func (g *iotIngest) flushStatsBatch(batch *iotFlushBatch) {
	if len(batch.stat) == 0 {
		return
	}
	rows := make([]IotStatsHour, 0, len(batch.stat))
	for _, a := range batch.stat {
		rows = append(rows, IotStatsHour{IotCode: a.Code, Hour: a.Hour, Expected: a.Expected,
			Received: a.Received, Valid: a.Valid, Dup: a.Dup, Late: a.Late})
	}
	maxFn := "GREATEST"
	if g.db.Dialector.Name() == "sqlite" {
		maxFn = "MAX"
	}
	updates := map[string]any{"expected": gorm.Expr(maxFn + "(iot_stats_hour.expected, " + iotIncoming(g.db, "expected") + ")")}
	for _, col := range []string{"received", "valid", "dup", "late"} {
		updates[col] = gorm.Expr("iot_stats_hour." + col + " + " + iotIncoming(g.db, col))
	}
	r := g.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "iot_code"}, {Name: "hour"}},
		DoUpdates: clause.Assignments(updates)}).CreateInBatches(&rows, 100)
	if r.Error != nil {
		log.Printf("[iot] 小时统计: %v", r.Error)
		g.mu.Lock()
		for _, a := range batch.stat {
			g.addStat(a.Code, a.Hour, a.iotCounts, a.Expected)
		}
		g.mu.Unlock()
	}
}

func iotMetricKey(plant uint, code string, hour time.Time) string {
	return fmt.Sprintf("%d\x00%s\x00%d", plant, code, hour.Unix())
}

func iotMetricEligible(m iotMetPut) bool {
	return m.Plant != 0 && m.Code != "" && !m.Hour.Before(time.Now().Add(-24*time.Hour))
}

func (g *iotIngest) metricAcc(m iotMetPut) *iotMetAcc {
	key := iotMetricKey(m.Plant, m.Code, m.Hour)
	acc := g.met[key]
	if acc == nil {
		agg := m.Agg
		if agg == "" {
			agg = "avg"
		}
		acc = &iotMetAcc{PlantID: m.Plant, Code: m.Code, Agg: agg, Sec: m.Sec, Hour: m.Hour}
		g.met[key] = acc
	}
	return acc
}

func (g *iotIngest) addMetric(m iotMetPut) {
	if !iotMetricEligible(m) {
		return
	}
	acc := g.metricAcc(m)
	acc.Vals = append(acc.Vals, iotTimed{At: m.At, V: m.Value, Source: m.Source})
}

func (g *iotIngest) flushMetricsBatch(batch *iotFlushBatch) {
	for i := range batch.met {
		item := &batch.met[i]
		acc := &item.acc
		var point *model.MetricPoint
		err := g.db.Transaction(func(tx *gorm.DB) (err error) {
			point, err = iotMergeMetric(tx, acc, item.publish)
			return err
		})
		if err != nil {
			log.Printf("[iot] 小时指标合并失败，保留缓冲等待重试: %v", err)
			if len(acc.Vals) > 0 {
				g.mu.Lock()
				tracked := g.metricAcc(iotMetPut{Plant: acc.PlantID, Code: acc.Code, Agg: acc.Agg, Sec: acc.Sec, Hour: acc.Hour})
				tracked.Vals = append(acc.Vals, tracked.Vals...)
				g.mu.Unlock()
			}
			continue
		}
		g.mu.Lock()
		tracked := g.metricAcc(iotMetPut{Plant: acc.PlantID, Code: acc.Code, Agg: acc.Agg, Sec: acc.Sec, Hour: acc.Hour})
		tracked.Written = tracked.Written || item.publish
		g.mu.Unlock()
		if point != nil && batch.tsw != nil {
			batch.tsBuf = append(batch.tsBuf, ts.Point{Kind: "metric", PlantID: point.PlantID, Code: point.Code, TS: point.TS, Value: point.Value})
		}
	}
}

func (g *iotIngest) rollMetrics(now time.Time) {
	cur := now.Truncate(time.Hour)
	for k, acc := range g.met {
		if !acc.Written && acc.Hour.Before(cur) {
			g.writeMetric(acc, true)
		}
		if len(acc.Vals) == 0 && acc.Written && acc.Hour.Before(cur.Add(-24*time.Hour)) {
			delete(g.met, k)
		}
	}
}

func (g *iotIngest) writeMetric(acc *iotMetAcc, publish bool) {
	var point *model.MetricPoint
	err := g.db.Transaction(func(tx *gorm.DB) (err error) {
		point, err = iotMergeMetric(tx, acc, publish)
		return err
	})
	if err != nil {
		log.Printf("[iot] 小时指标合并失败，保留缓冲等待重试: %v", err)
		return
	}
	acc.Vals = nil
	acc.Written = acc.Written || publish
	if point != nil {
		g.noteMetricTS(*point)
	}
}

// iotMergeMetric holds the unique hour row lock through sample merge and metric
// update. The transaction commits both together, including its deduplication keys.
func iotMergeMetric(tx *gorm.DB, acc *iotMetAcc, publish bool) (*model.MetricPoint, error) {
	agg := acc.Agg
	if agg == "" {
		agg = "avg"
	}
	state := iotMetricHour{PlantID: acc.PlantID, Code: acc.Code, Hour: acc.Hour, Agg: agg, Sec: acc.Sec}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error; err != nil {
		return nil, err
	}
	query := tx.Where("plant_id = ? AND code = ? AND hour = ?", acc.PlantID, acc.Code, acc.Hour)
	if err := query.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state).Error; err != nil {
		return nil, err
	}
	var current model.MetricPoint
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("plant_id = ? AND code = ? AND ts = ?", acc.PlantID, acc.Code, acc.Hour).Order("id ASC").Limit(1).Find(&current).Error; err != nil {
		return nil, err
	}
	// A pre-upgrade aggregate has no recoverable sample count. Keep it as one
	// baseline contribution so new samples can never replace it with a lone value.
	if state.Count == 0 && current.ID != 0 {
		state.Count = 1
		state.Sum = current.Value
		state.LastValue = current.Value
		state.LastAt = acc.Hour.Add(-time.Nanosecond)
		state.LastSource = "__legacy_hour__"
	}
	ordered := append([]iotTimed(nil), acc.Vals...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].At.Equal(ordered[j].At) {
			return ordered[i].Source < ordered[j].Source
		}
		return ordered[i].At.Before(ordered[j].At)
	})
	for _, sample := range ordered {
		row := iotMetricSample{
			PlantID: acc.PlantID, Code: acc.Code, Source: sample.Source,
			At: sample.At, Hour: acc.Hour, Value: sample.V,
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected == 0 {
			continue
		}
		state.Count++
		state.Sum += sample.V
		if sample.At.After(state.LastAt) || (sample.At.Equal(state.LastAt) && sample.Source > state.LastSource) {
			state.LastAt = sample.At
			state.LastSource = sample.Source
			state.LastValue = sample.V
		}
	}
	if err := tx.Model(&iotMetricHour{}).Where("plant_id = ? AND code = ? AND hour = ?", acc.PlantID, acc.Code, acc.Hour).Updates(map[string]any{
		"count": state.Count, "sum": state.Sum,
		"last_value": state.LastValue, "last_at": state.LastAt, "last_source": state.LastSource,
	}).Error; err != nil {
		return nil, err
	}
	if !publish || state.Count == 0 {
		return nil, nil
	}
	got := state.Sum / float64(state.Count)
	switch state.Agg {
	case "sum":
		got = state.Sum
	case "last":
		got = state.LastValue
	case "integral":
		sec := state.Sec
		if sec <= 0 {
			sec = 60
		}
		got = state.Sum * float64(sec) / 3600
	}
	if current.ID == 0 {
		current = model.MetricPoint{PlantID: acc.PlantID, Code: acc.Code, TS: acc.Hour, Value: got}
		if err := tx.Create(&current).Error; err != nil {
			return nil, err
		}
	} else {
		if err := tx.Model(&current).Update("value", got).Error; err != nil {
			return nil, err
		}
		current.Value = got
	}
	return &current, nil
}

func (g *iotIngest) noteMetricTS(point model.MetricPoint) {
	g.noteTS(ts.Point{Kind: "metric", PlantID: point.PlantID, Code: point.Code, TS: point.TS, Value: point.Value})
}

func (g *iotIngest) noteTS(p ts.Point) {
	if g == nil || g.tsw == nil {
		return
	}
	g.tsBuf = append(g.tsBuf, p)
}

func (g *iotIngest) flushTSBatch(batch *iotFlushBatch) {
	if batch.tsw == nil || len(batch.tsBuf) == 0 {
		return
	}
	if err := batch.tsw.WritePoints(batch.tsBuf); err != nil {
		log.Printf("[iot] TDengine 写入: %v", err)
	}
}

func (g *iotIngest) noteAlarm(a iotAlarmHit) {
	if a.Point == 0 {
		return
	}
	ev := fmt.Sprintf(`{"pointId":%d}`, a.Point)
	if a.Limit <= 0 {
		delete(g.alarm, a.Point)
		if g.alarmOpen[ev] {
			g.t29i7CloseAlarm(ev)
		}
		return
	}
	st := g.alarm[a.Point]
	if st != nil && !st.Last.IsZero() && a.At.Before(st.Last) {
		return
	}
	if st != nil && !st.Last.IsZero() && a.At.Sub(st.Last) > iotAlarmGap {
		st = nil
	}
	if a.Q != iotQOK {
		delete(g.alarm, a.Point)
		return
	}
	over := a.Value > a.Limit
	if !over {
		delete(g.alarm, a.Point)
		if g.alarmOpen[ev] {
			g.t29i7CloseAlarm(ev)
		}
		return
	}
	if st == nil {
		st = &iotAlarmMem{Since: a.At}
		g.alarm[a.Point] = st
	}
	st.Last = a.At
	if st.Fired || a.At.Sub(st.Since) < iotAlarmSustain {
		return
	}
	if g.alarmOpen[ev] {
		st.Fired = true
		return
	}
	name := a.Name
	if name == "" {
		name = fmt.Sprintf("#%d", a.Point)
	}
	row := model.Alarm{
		PlantID: a.Plant, OrgPath: a.Org, Level: t29i7OfflineAlarmLevels["limit"], Category: "工艺", Source: "rule",
		Title:    iotClip(fmt.Sprintf("监测点超限 %s", name), 80),
		Content:  fmt.Sprintf("监测点 %d 值 %.4g 超过限值 %.4g，已持续 %d 分钟", a.Point, a.Value, a.Limit, int(iotAlarmSustain/time.Minute)),
		Evidence: ev, Status: "open",
	}
	if err := g.db.Create(&row).Error; err != nil {
		log.Printf("[iot] 告警写入: %v", err)
		return
	}
	st.Fired = true
	g.alarmOpen[ev] = true
}

func (g *iotIngest) t29i7QualityAlarm(row t29i7IotPointLatest, q int8) {
	if g == nil || g.db == nil || row.PointID == 0 {
		return
	}
	evidence := fmt.Sprintf(`{"kind":"iot_quality","pointId":%d}`, row.PointID)
	name := row.PointCode
	if name == "" {
		name = fmt.Sprintf("#%d", row.PointID)
	}
	g.t29i7QualityAlarmEvent(evidence, row.PlantID, name, fmt.Sprintf("监测点 %d", row.PointID), q)
}

func t29i7QualityEvidence(iotCode, propCode, target string, targetID uint, targetCode string) string {
	evidence, _ := json.Marshal(struct {
		Kind       string `json:"kind"`
		IotCode    string `json:"iotCode"`
		PropCode   string `json:"propCode"`
		Target     string `json:"target"`
		TargetID   uint   `json:"targetId"`
		TargetCode string `json:"targetCode"`
	}{"iot_quality", iotCode, propCode, target, targetID, targetCode})
	return string(evidence)
}

func (g *iotIngest) t29i7QualityAlarmEvent(evidence string, plant uint, name, subject string, q int8) {
	if g == nil || g.db == nil || evidence == "" {
		return
	}
	if level, ok := t29i7QualityAlarmLevels[q]; ok {
		g.t29i7OpenAlarm(evidence, plant, "数据质量", level,
			fmt.Sprintf("采集质量异常 %s", name),
			fmt.Sprintf("%s质量码 q=%d", subject, q))
		return
	}
	if q == iotQOK {
		g.t29i7CloseAlarm(evidence)
	}
}

func (g *iotIngest) t29i7OpenAlarm(evidence string, plant uint, category string, level int, title, content string) {
	if evidence == "" || g == nil || g.db == nil {
		return
	}
	if g.alarmOpen == nil {
		g.alarmOpen = map[string]bool{}
	}
	if g.t29i7AlarmLevels == nil {
		g.t29i7AlarmLevels = map[string]int{}
	}
	if g.alarmOpen[evidence] && g.t29i7AlarmLevels[evidence] == level {
		return
	}
	var existing model.Alarm
	err := g.db.Where("source = ? AND evidence = ? AND status <> ?", "rule", evidence, "closed").First(&existing).Error
	if err == nil {
		if existing.Level != level || existing.Content != content {
			if err := g.db.Model(&existing).Updates(map[string]any{"level": level, "title": iotClip(title, 80), "content": content}).Error; err != nil {
				log.Printf("[iot] 更新告警等级失败: %v", err)
				return
			}
		}
		g.alarmOpen[evidence] = true
		g.t29i7AlarmLevels[evidence] = level
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("[iot] 查询告警状态: %v", err)
		return
	}
	row := model.Alarm{PlantID: plant, Level: level, Category: category, Source: "rule", Title: iotClip(title, 80), Content: content, Evidence: evidence, Status: "open"}
	if err := g.db.Create(&row).Error; err != nil {
		log.Printf("[iot] 告警写入: %v", err)
		return
	}
	g.alarmOpen[evidence] = true
	g.t29i7AlarmLevels[evidence] = level
}

func (g *iotIngest) t29i7CloseAlarm(evidence string) {
	if evidence == "" || g == nil || g.db == nil {
		return
	}
	if !g.alarmOpen[evidence] {
		return
	}
	now := time.Now()
	if err := g.db.Model(&model.Alarm{}).Where("source = ? AND evidence = ? AND status <> ?", "rule", evidence, "closed").Updates(map[string]any{"status": "closed", "closed_at": now}).Error; err != nil {
		log.Printf("[iot] 告警恢复: %v", err)
		return
	}
	delete(g.alarmOpen, evidence)
	delete(g.t29i7AlarmLevels, evidence)
}

func (g *iotIngest) flushShadowBatch(batch *iotFlushBatch) {
	if len(batch.shadow) == 0 {
		return
	}
	rows := make([]IotShadow, 0, len(batch.shadow))
	for code, body := range batch.shadow {
		rows = append(rows, IotShadow{IotCode: code, Reported: body, Desired: "{}", Version: 1, UpdatedAt: batch.shadowAt[code]})
	}
	newer := "iot_shadow.updated_at IS NULL OR iot_shadow.updated_at <= " + iotIncoming(g.db, "updated_at")
	r := g.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "iot_code"}}, DoUpdates: clause.Set{
		{Column: clause.Column{Name: "reported"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(g.db, "reported") + " ELSE iot_shadow.reported END")},
		{Column: clause.Column{Name: "version"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN iot_shadow.version + 1 ELSE iot_shadow.version END")},
		// MySQL 按赋值顺序求值，更新时间必须放在比较它的字段之后。
		{Column: clause.Column{Name: "updated_at"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(g.db, "updated_at") + " ELSE iot_shadow.updated_at END")},
	}}).CreateInBatches(&rows, 100)
	if r.Error != nil {
		log.Printf("[iot] 影子写入: %v", r.Error)
		g.mu.Lock()
		for code, body := range batch.shadow {
			oldAt := batch.shadowAt[code]
			if curAt, ok := g.shadowAt[code]; !ok || curAt.Before(oldAt) {
				g.shadow[code] = body
				g.shadowAt[code] = oldAt
			}
		}
		g.mu.Unlock()
	}
}

// flushDevicesBatch 每百台设备一条 UPDATE，不创建不存在的台账；旧报文不得回退持久状态。
func (g *iotIngest) flushDevicesBatch(batch *iotFlushBatch) {
	if len(batch.live) == 0 {
		return
	}
	keys := make([]string, 0, len(batch.live))
	for k := range batch.live {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for start := 0; start < len(keys); start += 100 {
		slice := keys[start:min(start+100, len(keys))]
		online, seen := "CASE", "CASE"
		var onlineArgs, seenArgs []any
		for _, code := range slice {
			lv := batch.live[code]
			condition := " WHEN iot_code = ? AND (last_seen IS NULL OR last_seen <= ?) THEN ?"
			online += condition
			seen += condition
			onlineArgs = append(onlineArgs, code, lv.At, lv.Online)
			seenArgs = append(seenArgs, code, lv.At, lv.At)
		}
		// MySQL 从左向右赋值：先判定 online，再更新 last_seen。
		q := "UPDATE iot_device SET online = " + online + " ELSE online END, last_seen = " + seen + " ELSE last_seen END WHERE iot_code IN ?"
		args := append(onlineArgs, seenArgs...)
		args = append(args, slice)
		if err := g.db.Exec(q, args...).Error; err != nil {
			log.Printf("[iot] 批量更新在线状态: %v", err)
			g.mu.Lock()
			for _, code := range slice {
				lv := batch.live[code]
				if cur, ok := g.live[code]; !ok || cur.At.Before(lv.At) {
					g.live[code] = lv
				}
			}
			g.mu.Unlock()
		}
	}
}

// flushAdaptersBatch 相同厂站及协议在内存取最大接收时间，批量更新已有适配器。
func (g *iotIngest) flushAdaptersBatch(batch *iotFlushBatch) {
	if len(batch.adp) == 0 {
		return
	}
	keys := make([]string, 0, len(batch.adp))
	for k := range batch.adp {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for start := 0; start < len(keys); start += 100 {
		slice := keys[start:min(start+100, len(keys))]
		status, seen := "CASE", "CASE"
		var statusArgs, seenArgs []any
		var tuples [][]any
		for _, key := range slice {
			plant, proto, ok := strings.Cut(key, "\x00")
			if !ok {
				continue
			}
			at := batch.adp[key]
			condition := " WHEN plant_id = ? AND protocol = ? AND (last_msg_at IS NULL OR last_msg_at <= ?) THEN ?"
			status += condition
			seen += condition
			statusArgs = append(statusArgs, plant, proto, at, "online")
			seenArgs = append(seenArgs, plant, proto, at, at)
			tuples = append(tuples, []any{plant, proto})
		}
		if len(tuples) == 0 {
			continue
		}
		q := "UPDATE iot_adapter SET status = " + status + " ELSE status END, last_msg_at = " + seen + " ELSE last_msg_at END WHERE (plant_id, protocol) IN ?"
		args := append(statusArgs, seenArgs...)
		args = append(args, tuples)
		if err := g.db.Exec(q, args...).Error; err != nil {
			log.Printf("[iot] 批量更新适配器: %v", err)
			g.mu.Lock()
			for _, key := range slice {
				at := batch.adp[key]
				if cur, ok := g.adp[key]; !ok || cur.Before(at) {
					g.adp[key] = at
				}
			}
			g.mu.Unlock()
		}
	}
}

func (g *iotIngest) handleAdapterHeartbeat(topicName string, body []byte, recv time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.handleAdapterHeartbeatLocked(topicName, body, recv)
}

func (g *iotIngest) handleAdapterHeartbeatLocked(topicName string, body []byte, recv time.Time) {
	hb, err := iotParseAdapterHeartbeat(body, topicName)
	if err != nil {
		g.badN++
		return
	}
	if old, ok := g.adpHB[hb.Adapter]; !ok || !recv.Before(old.recv) {
		g.adpHB[hb.Adapter] = iotAdapterHBRec{topicName: topicName, hb: hb, recv: recv}
	}
}

func (g *iotIngest) flushAdapterHeartbeats() {
	g.mu.Lock()
	if len(g.adpHB) == 0 {
		g.mu.Unlock()
		return
	}
	batch := &iotFlushBatch{adpHB: g.adpHB}
	g.adpHB = map[string]iotAdapterHBRec{}
	g.mu.Unlock()
	g.flushAdapterHeartbeatsBatch(batch)
}

func (g *iotIngest) flushAdapterHeartbeatsBatch(batch *iotFlushBatch) {
	if len(batch.adpHB) == 0 {
		return
	}
	for k, rec := range batch.adpHB {
		hb := rec.hb
		var row IotAdapter
		err := g.db.Where("name = ?", hb.Adapter).Limit(1).Find(&row).Error
		if err != nil {
			log.Printf("[iot] 查询适配器心跳目标: %v", err)
			g.mu.Lock()
			if old, ok := g.adpHB[k]; !ok || old.recv.Before(rec.recv) {
				g.adpHB[k] = rec
			}
			g.mu.Unlock()
			continue
		}
		if row.ID == 0 && rec.topicName != "" {
			if err := g.db.Where("REPLACE(name, ' ', '-') = ?", rec.topicName).Limit(1).Find(&row).Error; err != nil {
				log.Printf("[iot] 查询适配器心跳别名: %v", err)
				g.mu.Lock()
				if old, ok := g.adpHB[k]; !ok || old.recv.Before(rec.recv) {
					g.adpHB[k] = rec
				}
				g.mu.Unlock()
				continue
			}
		}
		if row.ID > 0 {
			recv := rec.recv
			upd := map[string]any{
				"last_heartbeat_at": recv,
				"status":            hb.Status,
			}
			if row.SampleSec <= 0 && hb.SampleSec > 0 {
				upd["sample_sec"] = hb.SampleSec
			}
			if row.PointCount == 0 && hb.PointCount > 0 {
				upd["point_count"] = hb.PointCount
			}
			if err := g.db.Model(&IotAdapter{}).Where("id = ?", row.ID).Updates(upd).Error; err != nil {
				log.Printf("[iot] 更新适配器心跳: %v", err)
				g.mu.Lock()
				if old, ok := g.adpHB[k]; !ok || old.recv.Before(rec.recv) {
					g.adpHB[k] = rec
				}
				g.mu.Unlock()
			}
			continue
		}
		if hb.Protocol == "" {
			continue
		}
		sec := hb.SampleSec
		if sec <= 0 {
			sec = iotDefaultSampleSec
		}
		recv := rec.recv
		newRow := IotAdapter{
			Name:            hb.Adapter,
			Protocol:        hb.Protocol,
			PlantID:         hb.PlantID,
			ProductKey:      hb.Protocol,
			PointCount:      hb.PointCount,
			SampleSec:       sec,
			LastHeartbeatAt: &recv,
			Status:          hb.Status,
		}
		if err := g.db.Create(&newRow).Error; err != nil {
			log.Printf("[iot] 新增适配器心跳记录: %v", err)
			g.mu.Lock()
			if old, ok := g.adpHB[k]; !ok || old.recv.Before(rec.recv) {
				g.adpHB[k] = rec
			}
			g.mu.Unlock()
		}
	}
}

func (g *iotIngest) checkAdapterOffline(now time.Time) {
	if !g.adpCheckAt.IsZero() && now.Sub(g.adpCheckAt) < iotAdapterCheckEvery {
		return
	}
	g.adpCheckAt = now
	var rows []IotAdapter
	if err := g.db.Select("id, name, plant_id, sample_sec, last_heartbeat_at, last_msg_at, status, created_at").Find(&rows).Error; err != nil {
		log.Printf("[iot] 检查适配器超时: %v", err)
	}
	for _, a := range rows {
		timeout := iotAdapterTimeout(a.SampleSec)
		lastActivity := a.LastHeartbeatAt
		if a.LastMsgAt != nil && (lastActivity == nil || a.LastMsgAt.After(*lastActivity)) {
			lastActivity = a.LastMsgAt
		}
		if lastActivity == nil {
			lastActivity = &a.CreatedAt
		}
		expired := !lastActivity.IsZero() && now.Sub(*lastActivity) > timeout
		evidence := fmt.Sprintf(`{"kind":"iot_offline_adapter","adapterId":%d}`, a.ID)
		if expired {
			if a.Status != "offline" {
				if err := g.db.Model(&IotAdapter{}).Where("id = ?", a.ID).Update("status", "offline").Error; err != nil {
					log.Printf("[iot] 标记适配器离线: %v", err)
				}
			}
			g.t29i7OpenAlarm(evidence, a.PlantID, "设备", t29i7OfflineAlarmLevels["adapter"], "采集适配器离线", fmt.Sprintf("适配器 %s 超过 %d 个采集周期未收到报文", a.Name, iotOfflinePeriods))
		} else {
			if a.Status == "offline" {
				if err := g.db.Model(&IotAdapter{}).Where("id = ?", a.ID).Update("status", "online").Error; err != nil {
					log.Printf("[iot] 恢复适配器在线状态: %v", err)
				}
			}
			g.t29i7CloseAlarm(evidence)
		}
	}
	g.t29i7CheckDeviceOffline(now)
	g.t29i7CheckPointMissing(now)
}

func (g *iotIngest) t29i7CheckDeviceOffline(now time.Time) {
	var rows []IotDevice
	if err := g.db.Select("id, iot_code, plant_id, created_at, last_seen, online").Find(&rows).Error; err != nil {
		log.Printf("[iot] 检查设备超时: %v", err)
		return
	}
	for _, dev := range rows {
		if source := g.t29i7DeviceSources[dev.IotCode]; source != "" && source != "mqtt" {
			continue
		}
		sec := 0
		if cached := g.dev[dev.IotCode]; cached != nil {
			for _, v := range cached.Secs {
				if v > 0 && (sec == 0 || v < sec) {
					sec = v
				}
			}
		}
		if sec <= 0 {
			sec = iotDefaultSampleSec
		}
		lastSeen := dev.LastSeen
		if lastSeen == nil {
			lastSeen = &dev.CreatedAt
		}
		expired := !lastSeen.IsZero() && now.Sub(*lastSeen) > iotDeviceTimeout(sec)
		evidence := fmt.Sprintf(`{"kind":"iot_offline_device","iotCode":"%s"}`, dev.IotCode)
		if expired {
			if dev.Online {
				if err := g.db.Model(&IotDevice{}).Where("id = ?", dev.ID).Update("online", false).Error; err != nil {
					log.Printf("[iot] 标记设备离线: %v", err)
				}
			}
			g.t29i7OpenAlarm(evidence, dev.PlantID, "设备", t29i7OfflineAlarmLevels["device"], "物联网设备离线", fmt.Sprintf("设备 %s 超过 %d 个采集周期未收到报文", dev.IotCode, iotOfflinePeriods))
		} else {
			if !dev.Online {
				if err := g.db.Model(&IotDevice{}).Where("id = ?", dev.ID).Update("online", true).Error; err != nil {
					log.Printf("[iot] 恢复设备在线状态: %v", err)
				}
			}
			g.t29i7CloseAlarm(evidence)
		}
	}
}

func (g *iotIngest) touchExpected(now time.Time) {
	if !g.expAt.IsZero() && now.Sub(g.expAt) < time.Minute {
		return
	}
	g.expAt = now
	hour := now.Truncate(time.Hour)
	elapsed := now.Sub(hour)
	for code, dev := range g.dev {
		if len(dev.Secs) == 0 {
			continue
		}
		exp := iotExpected(dev.Secs, elapsed)
		g.addStat(code, hour, iotCounts{}, exp)
	}
}

func (g *iotIngest) maybePrune(now time.Time) {
	if now.Sub(g.logAt) < time.Minute && !g.logAt.IsZero() {
		return
	}
	cut := now.Add(-2 * time.Hour).Unix()
	for k, h := range g.seen {
		if h < cut {
			delete(g.seen, k)
		}
	}
}

func (g *iotIngest) maybeLog(now time.Time) {
	if !g.logAt.IsZero() && now.Sub(g.logAt) < time.Minute {
		return
	}
	g.logAt = now
	drop := atomic.SwapInt64(&g.dropN, 0)
	if g.badN == 0 && g.skipN == 0 && drop == 0 {
		return
	}
	log.Printf("[iot] 最近一分钟：解析失败 %d，设备不匹配 %d，队列满丢弃 %d", g.badN, g.skipN, drop)
	g.badN = 0
	g.skipN = 0
}

func (g *iotIngest) reload() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	dev, binds, open, err := iotLoadCache(g.db)
	if err != nil {
		return err
	}
	g.dev = dev
	g.binds = binds
	g.alarmOpen = open
	clear(g.t29i7AlarmLevels)
	g.t29i7RestoreSamples()
	for point, st := range g.alarm {
		if st == nil || !st.Fired {
			continue
		}
		ev := fmt.Sprintf(`{"pointId":%d}`, point)
		if !open[ev] {
			st.Fired = false
		}
	}
	return nil
}

func iotLoadCache(db *gorm.DB) (map[string]*iotDevInfo, map[string][]iotBindInfo, map[string]bool, error) {
	var prods []IotProduct
	if err := db.Select("key", "protocol").Find(&prods).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读产品: %w", err)
	}
	proto := map[string]string{}
	for _, p := range prods {
		proto[p.Key] = p.Protocol
	}
	var props []IotProperty
	if err := db.Select("product_key", "code", "range_lo", "range_hi", "sample_sec", "kind").Find(&props).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读属性: %w", err)
	}
	rules := map[string]iotPropRule{}
	for _, p := range props {
		rules[p.ProductKey+"\x00"+p.Code] = iotPropRule{Kind: p.Kind, Lo: p.RangeLo, Hi: p.RangeHi, SampleSec: p.SampleSec}
	}
	var orgs []struct {
		ID   uint
		Path string
	}
	if err := db.Raw("SELECT p.id AS id, o.path AS path FROM plants p JOIN orgs o ON o.id = p.org_id").Scan(&orgs).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读厂站: %w", err)
	}
	orgPath := map[uint]string{}
	for _, o := range orgs {
		orgPath[o.ID] = o.Path
	}
	var devs []IotDevice
	if err := db.Select("iot_code", "product_key", "plant_id", "created_at").Find(&devs).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读设备: %w", err)
	}
	out := map[string]*iotDevInfo{}
	for _, d := range devs {
		out[d.IotCode] = &iotDevInfo{
			Code: d.IotCode, Product: d.ProductKey, Protocol: proto[d.ProductKey],
			PlantID: d.PlantID, OrgPath: orgPath[d.PlantID], t29i7CreatedAt: d.CreatedAt,
		}
	}
	var pts []model.MonitorPoint
	if err := db.Find(&pts).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读监测点: %w", err)
	}
	pt := map[uint]model.MonitorPoint{}
	for _, p := range pts {
		pt[p.ID] = p
	}
	var rows []IotBind
	if err := db.Select("iot_code", "prop_code", "target", "target_id", "target_code", "agg", "product_key").Find(&rows).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读绑定: %w", err)
	}
	binds := map[string][]iotBindInfo{}
	secSeen := map[string]map[string]int{}
	for _, b := range rows {
		if b.IotCode == "" || b.PropCode == "" || b.TargetID == 0 {
			continue
		}
		info := iotBindInfo{
			Prop: b.PropCode, Target: b.Target, TargetCode: b.TargetCode, Agg: b.Agg, TargetID: b.TargetID,
			Rule: rules[b.ProductKey+"\x00"+b.PropCode],
		}
		if info.Rule.SampleSec > 0 {
			info.SampleSec = info.Rule.SampleSec
		} else {
			info.SampleSec = 60
		}
		device := out[b.IotCode]
		if device == nil || device.Product != b.ProductKey {
			continue
		}
		if b.Target == "monitor" {
			p, ok := pt[b.TargetID]
			if !ok || p.PlantID != device.PlantID || p.Code != b.TargetCode {
				continue
			}
			info.Limit, info.PointName = p.Limit, p.Name
		}
		if b.Target == "metric" && b.TargetID != device.PlantID {
			continue
		}
		binds[b.IotCode] = append(binds[b.IotCode], info)
		if secSeen[b.IotCode] == nil {
			secSeen[b.IotCode] = map[string]int{}
		}
		if _, ok := secSeen[b.IotCode][b.PropCode]; !ok {
			secSeen[b.IotCode][b.PropCode] = info.SampleSec
		}
	}
	for code, set := range secSeen {
		d := out[code]
		if d == nil {
			continue
		}
		for _, sec := range set {
			if sec > 0 {
				d.Secs = append(d.Secs, sec)
			}
		}
	}
	open, err := iotOpenAlarms(db)
	if err != nil {
		return nil, nil, nil, err
	}
	return out, binds, open, nil
}

func iotOpenAlarms(db *gorm.DB) (map[string]bool, error) {
	var evs []string
	err := db.Model(&model.Alarm{}).Where("source = ? AND status <> ?", "rule", "closed").Pluck("evidence", &evs).Error
	if err != nil {
		return nil, fmt.Errorf("读未关闭告警: %w", err)
	}
	open := map[string]bool{}
	for _, e := range evs {
		open[e] = true
	}
	return open, nil
}

// IotBoundPointIDs 已被物联网绑定占用的 monitor_points.id。
func IotBoundPointIDs(db *gorm.DB) ([]uint, error) {
	if db == nil {
		return nil, fmt.Errorf("无数据库")
	}
	var ids []uint
	err := db.Raw("SELECT DISTINCT target_id FROM iot_bind WHERE target = 'monitor' AND target_id > 0").Scan(&ids).Error
	return ids, err
}

// iotBoundPointIDs 与 IotBoundPointIDs 相同，方便同包按这个名字调用。
func iotBoundPointIDs(db *gorm.DB) ([]uint, error) { return IotBoundPointIDs(db) }

// IotDemoSkipCounts 统计 demo feed 在物联网开启后应跳过的监测点、设备读数和厂级指标条数。
func IotDemoSkipCounts(db *gorm.DB) (mon, dev, met int, err error) {
	if db == nil {
		return 0, 0, 0, fmt.Errorf("无数据库")
	}
	if err = db.Raw("SELECT COUNT(DISTINCT target_id) FROM iot_bind WHERE target = 'monitor' AND target_id > 0").Row().Scan(&mon); err != nil {
		return 0, 0, 0, err
	}
	if err = db.Raw("SELECT COUNT(*) FROM iot_bind WHERE target = 'device'").Row().Scan(&dev); err != nil {
		return 0, 0, 0, err
	}
	if err = db.Raw("SELECT COUNT(DISTINCT target_id, target_code) FROM iot_bind WHERE target = 'metric'").Row().Scan(&met); err != nil {
		return 0, 0, 0, err
	}
	return mon, dev, met, nil
}
