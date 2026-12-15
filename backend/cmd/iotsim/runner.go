// 模拟器主调度循环：多周期分组调度、断点续传、协议适配器心跳与动态点表重载
package main

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"math/rand"
	"sort"
	"sync"
	"time"

	"gorm.io/gorm"
)

type deviceScheduleBucket struct {
	dev       SimDevice
	periodSec int
	props     []PropertySpec
	key       string
	nextAt    time.Time
}

// SimStats 记录运行时发包统计，用于健康观测日志
type SimStats struct {
	Source         string
	DeviceCount    int
	PublishedCount uint64
	BackfillCount  uint64
	BufferedCount  uint64
	AdapterCount   uint64
	ErrorCount     uint64
}

// Runner 编排模拟器加载、周期生成、故障注入、发布与点表热重载
type Runner struct {
	cfg    Config
	db     *gorm.DB
	pub    Publisher
	signal *SignalEngine
	faults *FaultManager
	rng    *rand.Rand

	mu           sync.Mutex
	snap         Snapshot
	buckets      []*deviceScheduleBucket
	seqByDevice  map[string]uint64
	lastReload   time.Time
	lastAdapter  time.Time
	lastLogStats time.Time
	stats        SimStats
}

// NewRunner 构造模拟器执行器并完成首轮点表加载
func NewRunner(cfg Config, db *gorm.DB, pub Publisher, now time.Time) (*Runner, error) {
	rng := rand.New(rand.NewSource(cfg.Seed))
	snap, err := LoadSnapshot(db, cfg, rng)
	if err != nil {
		return nil, err
	}
	r := &Runner{
		cfg:         cfg,
		db:          db,
		pub:         pub,
		signal:      NewSignalEngine(cfg),
		faults:      NewFaultManager(snap.Devices, cfg.OfflineRate, cfg.FaultRate, cfg.Seed, now),
		rng:         rng,
		seqByDevice: make(map[string]uint64, len(snap.Devices)),
		lastReload:  now,
	}
	r.applySnapshotLocked(snap, now)
	return r, nil
}

// Snapshot 返回当前激活的物模型与设备快照副本
func (r *Runner) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snap
}

// Stats 返回当前累积发布统计
func (r *Runner) Stats() SimStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

// Faults 返回故障与断线管理器，供单测精准注入事件
func (r *Runner) Faults() *FaultManager {
	return r.faults
}

func (r *Runner) applySnapshotLocked(snap Snapshot, now time.Time) {
	previous := make(map[string]*deviceScheduleBucket, len(r.buckets))
	for _, bucket := range r.buckets {
		previous[bucket.key] = bucket
	}
	r.snap = snap
	r.stats.Source = snap.Source
	r.stats.DeviceCount = len(snap.Devices)
	r.faults.SyncDevices(snap.Devices, now)

	buckets := make([]*deviceScheduleBucket, 0, len(snap.Devices)*2)
	for _, dev := range snap.Devices {
		rawProps := snap.PropsByProduct[dev.ProductKey]
		devProps := FilterPropertiesForDevice(rawProps, dev.PlantProcess)
		if len(devProps) == 0 {
			continue
		}

		// 按实际调度周期将同设备测点分组（例如电量 300s、液位 30s、水质 60s）
		bySec := make(map[int][]PropertySpec)
		var periods []int
		for _, prop := range devProps {
			sec := effectiveSampleSec(prop.SampleSec, r.cfg)
			if _, ok := bySec[sec]; !ok {
				periods = append(periods, sec)
			}
			bySec[sec] = append(bySec[sec], prop)
		}
		sort.Ints(periods)

		h := hashDeviceCode(dev.IOTCode)
		for _, sec := range periods {
			// 打散首次触发时刻，避免整分钟瞬间涌入全部设备报文
			offset := int(h % uint32(sec))
			props := bySec[sec]
			key := scheduleBucketKey(dev, sec, props)
			bucket := &deviceScheduleBucket{
				dev:       dev,
				periodSec: sec,
				props:     props,
				key:       key,
				nextAt:    now.Add(time.Duration(offset) * time.Second),
			}
			if old := previous[key]; old != nil {
				bucket.nextAt = old.nextAt
			}
			buckets = append(buckets, bucket)
		}
	}
	r.buckets = buckets
}

// scheduleBucketKey changes when any device or property setting that affects generated
// telemetry changes, while remaining stable across directory reloads.
func scheduleBucketKey(dev SimDevice, periodSec int, props []PropertySpec) string {
	ordered := append([]PropertySpec(nil), props...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Code < ordered[j].Code })
	key, _ := json.Marshal(struct {
		Device     SimDevice
		Period     int
		Properties []PropertySpec
	}{dev, periodSec, ordered})
	return string(key)
}

func effectiveSampleSec(sampleSec int, cfg Config) int {
	if sampleSec <= 0 {
		sampleSec = 60
	}
	scaled := int(math.Round(float64(sampleSec) / cfg.TimeScale))
	if scaled < cfg.MinIntervalSec {
		scaled = cfg.MinIntervalSec
	}
	if scaled < 1 {
		scaled = 1
	}
	return scaled
}

// Run 默认发布一轮后返回；关闭单轮模式时持续调度，直到 ctx 取消
func (r *Runner) Run(ctx context.Context) {
	if r.cfg.t29i2OneShot {
		r.t29i2RunOnce(ctx, time.Now().In(cstZone))
		return
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	// 启动即刻触发一轮心跳与首秒内分桶数据
	r.Step(time.Now().In(cstZone))

	for {
		select {
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			now := t.In(cstZone)
			r.MaybeReload(now)
			r.Step(now)
			r.MaybeLogStats(now)
		}
	}
}

// t29i2RunOnce 合并同设备的不同采样周期，只发布一包完整测点和一轮适配器心跳。
func (r *Runner) t29i2RunOnce(ctx context.Context, now time.Time) {
	r.mu.Lock()
	snap := r.snap
	r.mu.Unlock()

	for _, dev := range snap.Devices {
		if ctx.Err() != nil {
			return
		}
		props := FilterPropertiesForDevice(snap.PropsByProduct[dev.ProductKey], dev.PlantProcess)
		if len(props) > 0 {
			r.t29i2Publish(dev, props, now)
		}
	}
	if ctx.Err() == nil {
		r.emitAdapterHeartbeats(now, snap.Adapters, snap.Devices, snap.PropsByProduct)
	}
}

// Step 在给定时间点推进一拍：发送到期设备遥测与适配器心跳
func (r *Runner) Step(now time.Time) {
	r.mu.Lock()
	var due []*deviceScheduleBucket
	for _, bucket := range r.buckets {
		if now.Before(bucket.nextAt) {
			continue
		}
		stepDur := time.Duration(bucket.periodSec) * time.Second
		for !now.Before(bucket.nextAt) {
			bucket.nextAt = bucket.nextAt.Add(stepDur)
		}
		due = append(due, bucket)
	}
	adapters := r.snap.Adapters
	devices := r.snap.Devices
	propsByProd := r.snap.PropsByProduct
	r.mu.Unlock()

	for _, b := range due {
		r.t29i2Publish(b.dev, b.props, now)
	}

	r.emitAdapterHeartbeats(now, adapters, devices, propsByProd)
}

func (r *Runner) t29i2Publish(dev SimDevice, props []PropertySpec, now time.Time) {
	r.mu.Lock()
	r.seqByDevice[dev.IOTCode]++
	seq := r.seqByDevice[dev.IOTCode]
	pts := r.signal.GeneratePoints(dev, props, now, r.rng)
	r.mu.Unlock()

	payloads, buffered := r.faults.Apply(dev, props, pts, now, seq, r.cfg.TimeScale)
	if buffered {
		r.mu.Lock()
		r.stats.BufferedCount++
		r.mu.Unlock()
		return
	}

	topic := BuildTelemetryTopic(r.cfg.TopicPrefix, dev.PlantCode, dev.ProductKey, dev.IOTCode)
	for _, pl := range payloads {
		raw, err := json.Marshal(pl)
		if err != nil {
			r.incError()
			continue
		}
		if err := r.pub.Publish(topic, r.cfg.QoS, raw); err != nil {
			r.incError()
			continue
		}
		r.mu.Lock()
		r.stats.PublishedCount++
		if pl.Backfill {
			r.stats.BackfillCount++
		}
		r.mu.Unlock()
	}
}

func (r *Runner) emitAdapterHeartbeats(now time.Time, adapters []AdapterSpec, devices []SimDevice, propsByProd map[string][]PropertySpec) {
	r.mu.Lock()
	if !r.lastAdapter.IsZero() && now.Before(r.lastAdapter.Add(time.Duration(effectiveSampleSec(60, r.cfg))*time.Second)) {
		r.mu.Unlock()
		return
	}
	r.lastAdapter = now
	products := r.snap.Products
	r.mu.Unlock()

	// 统计每种协议下的测点规模
	pointCountByProto := make(map[string]int)
	for _, dev := range devices {
		proto := "mqtt"
		if spec, ok := products[dev.ProductKey]; ok && spec.Protocol != "" {
			proto = spec.Protocol
		}
		pointCountByProto[proto] += len(FilterPropertiesForDevice(propsByProd[dev.ProductKey], dev.PlantProcess))
	}

	for _, ad := range adapters {
		hb := AdapterHeartbeat{
			TS:         now.In(cstZone).Format(time.RFC3339),
			Adapter:    ad.Name,
			Protocol:   ad.Protocol,
			PlantID:    0,
			PointCount: pointCountByProto[ad.Protocol],
			SampleSec:  ad.SampleSec,
			Status:     "online",
		}
		raw, err := json.Marshal(hb)
		if err != nil {
			r.incError()
			continue
		}
		topic := BuildAdapterHeartbeatTopic(r.cfg.TopicPrefix, "GROUP", ad.Name)
		if err := r.pub.Publish(topic, r.cfg.QoS, raw); err != nil {
			r.incError()
			continue
		}
		r.mu.Lock()
		r.stats.AdapterCount++
		r.mu.Unlock()
	}
}

// MaybeReload 按配置间隔从数据库刷新点表（例如 0-B 启动完成建表后自动从 fallback 切到 db）
func (r *Runner) MaybeReload(now time.Time) {
	if r.db == nil {
		return
	}
	r.mu.Lock()
	due := now.Sub(r.lastReload) >= time.Duration(r.cfg.ReloadSec)*time.Second
	if !due {
		r.mu.Unlock()
		return
	}
	r.lastReload = now
	prevSource := r.snap.Source
	prevCount := len(r.snap.Devices)
	r.mu.Unlock()

	snap, err := LoadSnapshot(r.db, r.cfg, rand.New(rand.NewSource(r.cfg.Seed)))
	if err != nil {
		log.Printf("iot-sim 重载点表失败: %v", err)
		return
	}

	r.mu.Lock()
	r.applySnapshotLocked(snap, now)
	r.mu.Unlock()

	if snap.Source != prevSource || len(snap.Devices) != prevCount {
		log.Printf("iot-sim 点表已刷新: source=%s devices=%d", snap.Source, len(snap.Devices))
	}
}

// MaybeLogStats 每 60 秒打印一行运行时吞吐摘要（不含敏感信息）
func (r *Runner) MaybeLogStats(now time.Time) {
	r.mu.Lock()
	if !r.lastLogStats.IsZero() && now.Sub(r.lastLogStats) < 60*time.Second {
		r.mu.Unlock()
		return
	}
	r.lastLogStats = now
	st := r.stats
	r.mu.Unlock()
	log.Printf("iot-sim status: source=%s devices=%d published=%d backfill=%d buffered=%d adapters=%d errors=%d",
		st.Source, st.DeviceCount, st.PublishedCount, st.BackfillCount, st.BufferedCount, st.AdapterCount, st.ErrorCount)
}

func (r *Runner) incError() {
	r.mu.Lock()
	r.stats.ErrorCount++
	r.mu.Unlock()
}
