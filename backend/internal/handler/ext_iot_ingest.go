package handler

// 订阅 sw/v1/+/+/+/telemetry，QoS 1，断线自动重连。
// 地址 SW_IOT_MQTT_URL，账号 SW_IOT_MQTT_USER / SW_IOT_MQTT_PASSWORD（与 docker-compose 一致）。代码里不写默认口令，日志不打印地址里的账号。
//
// 入库五步：校验设备（iot_code 存在，且厂站编码、产品与主题一致）→ 按 iot_bind 写读数 →
// 按 ext_iot_quality.go 写 q → 更新 last_seen、online、影子 reported、小时统计 →
// 整点把厂级指标汇总进 metric_points（只用 q=0，没有合格点就不插 0）。
// 读数在内存里攒满 500 条或每 1 秒写一批。每条 INSERT IGNORE 自己提交，重复行 RowsAffected=0 计 dup。
//
// Demo feed 互斥不在本文件改 ext_demo_feed.go（那份文件不在本批可改范围）。
// 主线程登记后按下面两处改：
//
//  1. ext_demo_feed.go init 里那个 goroutine（现在是 time.Sleep(15*time.Second) 之后调 h.demoFeed）：
//     SW_IOT_ENABLE=true 时改为先等 iotReady（select 加 2*time.Minute 超时），
//     再 fmt.Printf IotDemoSkipCounts 的三个数；否则仍睡 15 秒。
//  2. demoFeedOne 拼好 INSERT 之后，仅当 SW_IOT_ENABLE=true 时按表名追加条件，河道、易涝、气体表不动：
//     monitor_readings：AND point_id NOT IN (SELECT target_id FROM iot_bind WHERE target='monitor' AND target_id>0)
//     device_readings ：AND (device_id, code) NOT IN (SELECT target_id, target_code FROM iot_bind WHERE target='device')
//     metric_points   ：AND (plant_id, code) NOT IN (SELECT target_id, target_code FROM iot_bind WHERE target='metric')

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"sort"
	"strings"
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
	mon, devOK bool
	monRow     IotMonReading
	devRow     IotDevReading
	mets       []iotMetPut
	code, prop string
	hour       time.Time
	q          int8
	late       bool
	alarms     []iotAlarmHit
	plant      uint
}

type iotMetPut struct {
	Plant     uint
	Code, Agg string
	Sec       int
	Value     float64
	At, Hour  time.Time
}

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
	At time.Time
	V  float64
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

type iotIngest struct {
	db         *gorm.DB
	ch         chan iotMsg
	dev        map[string]*iotDevInfo
	binds      map[string][]iotBindInfo
	qst        *iotQState
	pending    []iotPend
	stat       map[string]*iotStatAcc
	met        map[string]*iotMetAcc
	seen       map[string]int64
	alarm      map[uint]*iotAlarmMem
	alarmOpen  map[string]bool
	live       map[string]iotLive
	shadow     map[string]string
	adp        map[string]time.Time
	adpHB      map[string]iotAdapterHBRec
	adpCheckAt time.Time
	expAt      time.Time
	logAt      time.Time
	dropN      int64
	badN       int
	skipN      int
	tsw        ts.Writer
	tsBuf      []ts.Point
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
	g.loop()
}

func newIotIngest(db *gorm.DB) *iotIngest {
	return &iotIngest{
		db: db, ch: make(chan iotMsg, 2048), qst: newIotQState(),
		stat: map[string]*iotStatAcc{}, met: map[string]*iotMetAcc{},
		seen: map[string]int64{}, alarm: map[uint]*iotAlarmMem{}, alarmOpen: map[string]bool{},
		live: map[string]iotLive{}, shadow: map[string]string{}, adp: map[string]time.Time{},
		adpHB: map[string]iotAdapterHBRec{},
	}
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
	msg := iotMsg{topic: m.Topic(), body: body, recv: time.Now()}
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
			if len(g.pending) >= iotBatchMax {
				g.flush()
			}
		case now := <-flush.C:
			g.rollMetrics(now)
			g.touchExpected(now)
			g.flush()
			g.checkAdapterOffline(now)
			g.maybePrune(now)
			g.maybeLog(now)
		case <-reload.C:
			if err := g.reload(); err != nil {
				log.Printf("[iot] 刷新缓存: %v", err)
			}
		}
	}
}

func (g *iotIngest) handle(msg iotMsg) {
	if adpName, ok := iotParseAdapterTopic(msg.topic); ok {
		g.handleAdapterHeartbeat(adpName, msg.body, msg.recv)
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
		q := iotJudgeQ(g.qst, iotQKey(code, prop), rule, present, val, msgFault || tel.PtFault[prop], tel.Maint || tel.PtMaint[prop])
		key := fmt.Sprintf("%s\x00%s\x00%d", code, prop, tel.TS)
		if !present {
			if g.dupMem(key, hour) {
				g.addStat(code, hour, iotTally(1, 1, q, late), 0)
				continue
			}
			g.addStat(code, hour, iotTally(0, 0, q, late), 0)
			g.hitAlarms(dev, list, 0, q, devTS)
			continue
		}
		p := iotPend{code: code, prop: prop, hour: hour, q: q, late: late, plant: dev.PlantID}
		for _, b := range list {
			switch b.Target {
			case "monitor":
				p.mon = true
				p.monRow = IotMonReading{PointID: b.TargetID, TS: devTS, Value: val, Q: q}
				if b.Limit > 0 {
					p.alarms = append(p.alarms, iotAlarmHit{
						Point: b.TargetID, Name: b.PointName, Limit: b.Limit, Value: val,
						Q: q, At: devTS, Plant: dev.PlantID, Org: dev.OrgPath,
					})
				}
			case "device":
				if b.TargetCode == "" || len(b.TargetCode) > 16 {
					continue
				}
				p.devOK = true
				p.devRow = IotDevReading{DeviceID: b.TargetID, Code: b.TargetCode, TS: devTS, Value: val, Q: q}
			case "metric":
				p.mets = append(p.mets, iotMetPut{
					Plant: dev.PlantID, Code: b.TargetCode, Agg: b.Agg, Sec: b.SampleSec,
					Value: val, At: devTS, Hour: hour,
				})
			}
		}
		if !p.mon && !p.devOK {
			if g.dupMem(key, hour) {
				g.addStat(code, hour, iotTally(1, 1, q, late), 0)
				continue
			}
			g.addStat(code, hour, iotTally(0, 0, q, late), 0)
			if q == iotQOK {
				for _, m := range p.mets {
					g.addMetric(m)
				}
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
	g.live[dev.Code] = iotLive{At: recv, Online: online}
	if dev.Protocol != "" && dev.PlantID > 0 {
		g.adp[fmt.Sprintf("%d\x00%s", dev.PlantID, dev.Protocol)] = recv
	}
	body, err := json.Marshal(struct {
		TS       int64               `json:"ts"`
		Seq      int64               `json:"seq"`
		Props    map[string]*float64 `json:"props"`
		Maint    bool                `json:"maint"`
		Fault    bool                `json:"fault"`
		Backfill bool                `json:"backfill"`
	}{tel.TS, tel.Seq, tel.Props, tel.Maint, tel.Fault, tel.Backfill})
	if err == nil {
		g.shadow[dev.Code] = string(body)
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

func (g *iotIngest) flush() {
	g.flushRows()
	g.flushStats()
	g.flushShadow()
	g.flushDevices()
	g.flushAdapters()
	g.flushAdapterHeartbeats()
	g.flushTS()
}

func (g *iotIngest) flushRows() {
	if len(g.pending) == 0 {
		return
	}
	for i := range g.pending {
		p := &g.pending[i]
		raw, dups := 0, 0
		if p.mon {
			dup, err := g.insertIgnore(&p.monRow, "PointID", "TS", "Value", "Q")
			if err != nil {
				log.Printf("[iot] 监测读数写入: %v", err)
			} else {
				raw++
				if dup {
					dups++
				} else {
					g.noteTS(ts.Point{Kind: "monitor", PlantID: p.plant, PointID: p.monRow.PointID, Code: p.prop, TS: p.monRow.TS, Value: p.monRow.Value, Q: p.monRow.Q})
				}
			}
		}
		if p.devOK {
			dup, err := g.insertIgnore(&p.devRow, "DeviceID", "Code", "TS", "Value", "Q")
			if err != nil {
				log.Printf("[iot] 设备读数写入: %v", err)
			} else {
				raw++
				if dup {
					dups++
				} else {
					g.noteTS(ts.Point{Kind: "device", PlantID: p.plant, DeviceID: p.devRow.DeviceID, Code: p.devRow.Code, TS: p.devRow.TS, Value: p.devRow.Value, Q: p.devRow.Q})
				}
			}
		}
		if raw == 0 {
			continue
		}
		g.addStat(p.code, p.hour, iotTally(raw, dups, p.q, p.late), 0)
		if raw > 0 && dups >= raw {
			continue
		}
		if p.q == iotQOK {
			for _, m := range p.mets {
				g.addMetric(m)
			}
		}
		for _, a := range p.alarms {
			g.noteAlarm(a)
		}
	}
	g.pending = g.pending[:0]
}

func (g *iotIngest) insertIgnore(row any, cols ...string) (bool, error) {
	res := g.db.Clauses(clause.Insert{Modifier: "IGNORE"}).Select(cols).Create(row)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 0, nil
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

func (g *iotIngest) flushStats() {
	if len(g.stat) == 0 {
		return
	}
	const q = `INSERT INTO iot_stats_hour (iot_code, hour, expected, received, valid, dup, late)
VALUES (?,?,?,?,?,?,?)
ON DUPLICATE KEY UPDATE
  expected = GREATEST(expected, VALUES(expected)),
  received = received + VALUES(received),
  valid = valid + VALUES(valid),
  dup = dup + VALUES(dup),
  late = late + VALUES(late)`
	for k, a := range g.stat {
		err := g.db.Exec(q, a.Code, a.Hour, a.Expected, a.Received, a.Valid, a.Dup, a.Late).Error
		if err != nil {
			log.Printf("[iot] 小时统计: %v", err)
			continue
		}
		delete(g.stat, k)
	}
}

func (g *iotIngest) addMetric(m iotMetPut) {
	if m.Plant == 0 || m.Code == "" {
		return
	}
	if m.Hour.Before(time.Now().Add(-24 * time.Hour)) {
		return
	}
	agg := m.Agg
	if agg == "" {
		agg = "avg"
	}
	key := fmt.Sprintf("%d\x00%s\x00%d", m.Plant, m.Code, m.Hour.Unix())
	acc := g.met[key]
	if acc == nil {
		acc = &iotMetAcc{PlantID: m.Plant, Code: m.Code, Agg: agg, Sec: m.Sec, Hour: m.Hour}
		g.met[key] = acc
	}
	acc.Vals = append(acc.Vals, iotTimed{At: m.At, V: m.Value})
	cur := time.Now().Truncate(time.Hour)
	if acc.Written || acc.Hour.Before(cur) {
		g.writeMetric(acc)
		acc.Written = true
	}
}

func (g *iotIngest) rollMetrics(now time.Time) {
	cur := now.Truncate(time.Hour)
	for k, acc := range g.met {
		if !acc.Written && acc.Hour.Before(cur) {
			g.writeMetric(acc)
			acc.Written = true
		}
		if acc.Hour.Before(cur.Add(-24 * time.Hour)) {
			delete(g.met, k)
		}
	}
}

func (g *iotIngest) writeMetric(acc *iotMetAcc) {
	if len(acc.Vals) == 0 {
		return
	}
	ordered := append([]iotTimed(nil), acc.Vals...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].At.Before(ordered[j].At) })
	values := make([]float64, len(ordered))
	for i, v := range ordered {
		values[i] = v.V
	}
	got, ok := iotAggregate(acc.Agg, values, acc.Sec)
	if !ok {
		return
	}
	var id uint
	err := g.db.Raw("SELECT id FROM metric_points WHERE plant_id = ? AND code = ? AND ts = ? LIMIT 1", acc.PlantID, acc.Code, acc.Hour).Scan(&id).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("[iot] 指标查询: %v", err)
		return
	}
	if id == 0 {
		if err := g.db.Create(&model.MetricPoint{PlantID: acc.PlantID, Code: acc.Code, TS: acc.Hour, Value: got}).Error; err != nil {
			log.Printf("[iot] 指标写入: %v", err)
		} else {
			g.noteTS(ts.Point{Kind: "metric", PlantID: acc.PlantID, Code: acc.Code, TS: acc.Hour, Value: got})
		}
		return
	}
	if err := g.db.Model(&model.MetricPoint{}).Where("plant_id = ? AND code = ? AND ts = ?", acc.PlantID, acc.Code, acc.Hour).Update("value", got).Error; err != nil {
		log.Printf("[iot] 指标更新: %v", err)
	} else {
		g.noteTS(ts.Point{Kind: "metric", PlantID: acc.PlantID, Code: acc.Code, TS: acc.Hour, Value: got})
	}
}

func (g *iotIngest) noteTS(p ts.Point) {
	if g == nil || g.tsw == nil {
		return
	}
	g.tsBuf = append(g.tsBuf, p)
}

func (g *iotIngest) flushTS() {
	if g == nil || g.tsw == nil || len(g.tsBuf) == 0 {
		return
	}
	pts := g.tsBuf
	g.tsBuf = nil
	if err := g.tsw.WritePoints(pts); err != nil {
		log.Printf("[iot] TDengine 写入: %v", err)
	}
}

func (g *iotIngest) noteAlarm(a iotAlarmHit) {
	if a.Point == 0 || a.Limit <= 0 {
		return
	}
	st := g.alarm[a.Point]
	if st != nil && !st.Last.IsZero() && a.At.Before(st.Last) {
		return
	}
	if st != nil && !st.Last.IsZero() && a.At.Sub(st.Last) > iotAlarmGap {
		st = nil
	}
	over := a.Q == iotQOK && a.Value > a.Limit
	if !over {
		delete(g.alarm, a.Point)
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
	ev := fmt.Sprintf(`{"pointId":%d}`, a.Point)
	if g.alarmOpen[ev] {
		st.Fired = true
		return
	}
	name := a.Name
	if name == "" {
		name = fmt.Sprintf("#%d", a.Point)
	}
	row := model.Alarm{
		PlantID: a.Plant, OrgPath: a.Org, Level: 2, Category: "工艺", Source: "rule",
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

func (g *iotIngest) flushShadow() {
	if len(g.shadow) == 0 {
		return
	}
	const q = `INSERT INTO iot_shadow (iot_code, reported, desired, version, updated_at)
VALUES (?, ?, '{}', 1, ?)
ON DUPLICATE KEY UPDATE reported = VALUES(reported), version = version + 1, updated_at = VALUES(updated_at)`
	now := time.Now()
	for code, body := range g.shadow {
		if err := g.db.Exec(q, code, body, now).Error; err != nil {
			log.Printf("[iot] 影子写入: %v", err)
			continue
		}
		delete(g.shadow, code)
	}
}

func (g *iotIngest) flushDevices() {
	for code, lv := range g.live {
		if err := g.db.Exec("UPDATE iot_device SET last_seen = ?, online = ? WHERE iot_code = ?", lv.At, lv.Online, code).Error; err != nil {
			log.Printf("[iot] 更新在线状态: %v", err)
			continue
		}
		delete(g.live, code)
	}
}

func (g *iotIngest) flushAdapters() {
	for key, at := range g.adp {
		plant, proto, ok := strings.Cut(key, "\x00")
		if !ok {
			delete(g.adp, key)
			continue
		}
		if err := g.db.Exec("UPDATE iot_adapter SET last_msg_at = ?, status = 'online' WHERE plant_id = ? AND protocol = ?", at, plant, proto).Error; err != nil {
			log.Printf("[iot] 更新适配器: %v", err)
			continue
		}
		delete(g.adp, key)
	}
}

func (g *iotIngest) handleAdapterHeartbeat(topicName string, body []byte, recv time.Time) {
	hb, err := iotParseAdapterHeartbeat(body, topicName)
	if err != nil {
		g.badN++
		return
	}
	g.adpHB[hb.Adapter] = iotAdapterHBRec{topicName: topicName, hb: hb, recv: recv}
}

func (g *iotIngest) flushAdapterHeartbeats() {
	if len(g.adpHB) == 0 {
		return
	}
	for k, rec := range g.adpHB {
		hb := rec.hb
		var row IotAdapter
		err := g.db.Where("name = ?", hb.Adapter).Limit(1).Find(&row).Error
		if err != nil {
			log.Printf("[iot] 查询适配器心跳目标: %v", err)
			continue
		}
		if row.ID == 0 && rec.topicName != "" {
			if err := g.db.Where("REPLACE(name, ' ', '-') = ?", rec.topicName).Limit(1).Find(&row).Error; err != nil {
				log.Printf("[iot] 查询适配器心跳别名: %v", err)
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
				continue
			}
			delete(g.adpHB, k)
			continue
		}
		if hb.Protocol == "" {
			delete(g.adpHB, k)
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
			continue
		}
		delete(g.adpHB, k)
	}
}

func (g *iotIngest) checkAdapterOffline(now time.Time) {
	if !g.adpCheckAt.IsZero() && now.Sub(g.adpCheckAt) < iotAdapterCheckEvery {
		return
	}
	g.adpCheckAt = now
	var rows []IotAdapter
	if err := g.db.Select("id, sample_sec, last_heartbeat_at, last_msg_at, status").Find(&rows).Error; err != nil {
		log.Printf("[iot] 检查适配器超时: %v", err)
		return
	}
	for _, a := range rows {
		if a.Status == "offline" {
			continue
		}
		timeout := iotAdapterTimeout(a.SampleSec)
		expired := (a.LastHeartbeatAt != nil && now.Sub(*a.LastHeartbeatAt) > timeout) ||
			(a.LastHeartbeatAt == nil && a.LastMsgAt != nil && now.Sub(*a.LastMsgAt) > timeout)
		if !expired {
			continue
		}
		if err := g.db.Model(&IotAdapter{}).Where("id = ?", a.ID).Update("status", "offline").Error; err != nil {
			log.Printf("[iot] 标记适配器离线: %v", err)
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
	dev, binds, open, err := iotLoadCache(g.db)
	if err != nil {
		return err
	}
	g.dev = dev
	g.binds = binds
	g.alarmOpen = open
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
	if err := db.Select("iot_code", "product_key", "plant_id").Find(&devs).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("读设备: %w", err)
	}
	out := map[string]*iotDevInfo{}
	for _, d := range devs {
		out[d.IotCode] = &iotDevInfo{
			Code: d.IotCode, Product: d.ProductKey, Protocol: proto[d.ProductKey],
			PlantID: d.PlantID, OrgPath: orgPath[d.PlantID],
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
		if b.Target == "monitor" {
			if p, ok := pt[b.TargetID]; ok {
				info.Limit = p.Limit
				info.PointName = p.Name
			}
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
		if strings.HasPrefix(e, `{"pointId":`) {
			open[e] = true
		}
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
