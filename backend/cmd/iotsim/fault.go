// 断线补传与质量故障注入状态机：验证三个率（在线率/到报率/有效率）与质量位 q 判定
package main

import (
	"hash/fnv"
	"math"
	"math/rand"
	"sort"
	"sync"
	"time"
)

// FaultKind 定义可注入的质量故障类型
type FaultKind int

const (
	FaultNone       FaultKind = iota
	FaultOutOfRange           // 超量程（触发 q=2）
	FaultStuck                // 恒值锁死（触发 q=3）
	FaultSpike                // 数值突变（触发 q=4）
	FaultMaint                // 运维校准标记（触发 q=5）
	FaultDevice               // 终端故障+电池异常（触发 q=6）
)

const maxDeviceBackfillBuffer = 200

type deviceFaultState struct {
	offlineCapable bool
	qualityCapable bool

	offlineUntil  time.Time
	nextOfflineAt time.Time
	buffer        []TelemetryPayload

	faultKind   FaultKind
	faultUntil  time.Time
	nextFaultAt time.Time
	lastGood    map[string]float64
	stuckVal    map[string]float64
}

// FaultManager 管理所有模拟设备的断线缓冲队列与周期性质量故障注入
type FaultManager struct {
	mu          sync.Mutex
	offlineRate float64
	faultRate   float64
	rng         *rand.Rand
	states      map[string]*deviceFaultState
}

// NewFaultManager 按产品分层抽样分配断线和故障能力，保证每类产品稳定覆盖 1–3% 异常比例
func NewFaultManager(devices []SimDevice, offlineRate, faultRate float64, seed int64, now time.Time) *FaultManager {
	fm := &FaultManager{
		offlineRate: offlineRate,
		faultRate:   faultRate,
		rng:         rand.New(rand.NewSource(seed ^ 0x5f3759df)),
		states:      make(map[string]*deviceFaultState, len(devices)),
	}
	fm.SyncDevices(devices, now)
	return fm
}

// SyncDevices 在点表重载后增量同步设备状态，保留既有断线队列
func (fm *FaultManager) SyncDevices(devices []SimDevice, now time.Time) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	byProd := make(map[string][]SimDevice)
	var keys []string
	for _, d := range devices {
		if _, ok := byProd[d.ProductKey]; !ok {
			keys = append(keys, d.ProductKey)
		}
		byProd[d.ProductKey] = append(byProd[d.ProductKey], d)
	}
	sort.Strings(keys)

	for _, k := range keys {
		list := byProd[k]
		offCount := 0
		if fm.offlineRate > 0 && len(list) > 0 {
			offCount = int(math.Round(float64(len(list)) * fm.offlineRate))
			if offCount == 0 && len(list) >= 10 {
				offCount = 1
			}
		}
		faultCount := 0
		if fm.faultRate > 0 && len(list) > 0 {
			faultCount = int(math.Round(float64(len(list)) * fm.faultRate))
			if faultCount == 0 && len(list) >= 20 {
				faultCount = 1
			}
		}

		for idx, d := range list {
			st, exists := fm.states[d.IOTCode]
			if !exists {
				st = &deviceFaultState{
					lastGood: make(map[string]float64),
					stuckVal: make(map[string]float64),
				}
				fm.states[d.IOTCode] = st
			}
			// 将断线抽样与故障抽样分布在不同索引段
			st.offlineCapable = idx < offCount
			st.qualityCapable = idx >= offCount && idx < offCount+faultCount
			if st.offlineCapable && st.nextOfflineAt.IsZero() {
				// 错峰在启动后 2~15 分钟内进入首次断线窗口
				h := fnvHash(d.IOTCode)
				st.nextOfflineAt = now.Add(time.Duration(120+h%780) * time.Second)
			}
			if st.qualityCapable && st.nextFaultAt.IsZero() {
				h := fnvHash(d.IOTCode)
				st.nextFaultAt = now.Add(time.Duration(60+h%480) * time.Second)
			}
		}
	}
}

// ForceOffline 测试或人工触发指定设备进入断线状态
func (fm *FaultManager) ForceOffline(iotCode string, dur time.Duration, now time.Time) {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	st := fm.ensureStateLocked(iotCode)
	st.offlineUntil = now.Add(dur)
	st.nextOfflineAt = now.Add(dur + 30*time.Minute)
}

// ForceClearOffline 测试或人工恢复指定设备上线，下一次 Apply 将冲刷缓存补传报文
func (fm *FaultManager) ForceClearOffline(iotCode string) {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if st, ok := fm.states[iotCode]; ok {
		st.offlineUntil = time.Time{}
	}
}

// ForceFault 测试或人工为指定设备注入质量故障
func (fm *FaultManager) ForceFault(iotCode string, kind FaultKind, dur time.Duration, now time.Time) {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	st := fm.ensureStateLocked(iotCode)
	st.faultKind = kind
	st.faultUntil = now.Add(dur)
	st.stuckVal = make(map[string]float64)
}

// BufferedCount 返回当前该设备待补传报文数
func (fm *FaultManager) BufferedCount(iotCode string) int {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if st, ok := fm.states[iotCode]; ok {
		return len(st.buffer)
	}
	return 0
}

func (fm *FaultManager) ensureStateLocked(iotCode string) *deviceFaultState {
	st, ok := fm.states[iotCode]
	if !ok {
		st = &deviceFaultState{
			lastGood: make(map[string]float64),
			stuckVal: make(map[string]float64),
		}
		fm.states[iotCode] = st
	}
	return st
}

// Apply 对设备报文执行质量故障注入与断线补传状态转换
// 返回值 payloads 为本次应发送的报文序列（先补传旧报文，再发当前实时报文）；buffered=true 表示设备正处于断线期
func (fm *FaultManager) Apply(dev SimDevice, props []PropertySpec, pts []TelemetryPoint, now time.Time, seq uint64, timeScale float64) (payloads []TelemetryPayload, buffered bool) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if timeScale <= 0 {
		timeScale = 1.0
	}
	st := fm.ensureStateLocked(dev.IOTCode)

	// 推进自动故障调度窗口
	if st.qualityCapable && now.After(st.faultUntil) && !st.nextFaultAt.IsZero() && !now.Before(st.nextFaultAt) {
		dur := scaleDuration(time.Duration(3+fm.rng.Intn(6))*time.Minute, timeScale)
		st.faultKind = FaultKind(1 + fm.rng.Intn(5)) // 轮流覆盖 5 类故障
		st.faultUntil = now.Add(dur)
		st.nextFaultAt = st.faultUntil.Add(scaleDuration(time.Duration(10+fm.rng.Intn(20))*time.Minute, timeScale))
		st.stuckVal = make(map[string]float64)
	}

	// 应用质量故障
	outPts := make([]TelemetryPoint, len(pts))
	copy(outPts, pts)
	propByCode := make(map[string]PropertySpec, len(props))
	for _, pr := range props {
		propByCode[pr.Code] = pr
	}

	if st.faultKind != FaultNone && now.Before(st.faultUntil) {
		injectFaultPoints(st, outPts, propByCode, st.faultKind)
	} else {
		st.faultKind = FaultNone
		for _, pt := range outPts {
			st.lastGood[pt.Code] = pt.Value
		}
	}

	cur := TelemetryPayload{
		TS:     now.In(cstZone).Format(time.RFC3339),
		Seq:    seq,
		Points: outPts,
	}

	// 推进自动断线窗口（断线 1~10 分钟）
	if st.offlineCapable && now.After(st.offlineUntil) && !st.nextOfflineAt.IsZero() && !now.Before(st.nextOfflineAt) {
		offDur := scaleDuration(time.Duration(1+fm.rng.Intn(10))*time.Minute, timeScale)
		st.offlineUntil = now.Add(offDur)
		st.nextOfflineAt = st.offlineUntil.Add(scaleDuration(time.Duration(15+fm.rng.Intn(30))*time.Minute, timeScale))
	}

	// 处于断线期内：落本地队列，不发布
	if !st.offlineUntil.IsZero() && now.Before(st.offlineUntil) {
		if len(st.buffer) >= maxDeviceBackfillBuffer {
			copy(st.buffer, st.buffer[1:])
			st.buffer[len(st.buffer)-1] = cur
		} else {
			st.buffer = append(st.buffer, cur)
		}
		return nil, true
	}

	// 恢复上线：先按原时间戳和序号顺序补传（标记 backfill:true），再发当前实时报文
	if len(st.buffer) > 0 {
		out := make([]TelemetryPayload, 0, len(st.buffer)+1)
		for _, old := range st.buffer {
			old.Backfill = true
			out = append(out, old)
		}
		st.buffer = nil
		out = append(out, cur)
		return out, false
	}

	return []TelemetryPayload{cur}, false
}

func injectFaultPoints(st *deviceFaultState, pts []TelemetryPoint, props map[string]PropertySpec, kind FaultKind) {
	if len(pts) == 0 {
		return
	}
	switch kind {
	case FaultOutOfRange:
		for i := range pts {
			if pr, ok := props[pts[i].Code]; ok && !isDiscreteKind(pr.Kind) {
				span := pr.RangeHi - pr.RangeLo
				if span <= 0 {
					span = 100
				}
				pts[i].Value = roundN(pr.RangeHi+span*0.25, 3)
				return
			}
		}
		pts[0].Value = roundN(pts[0].Value*2.0+50, 3)

	case FaultStuck:
		for i := range pts {
			if locked, ok := st.stuckVal[pts[i].Code]; ok {
				pts[i].Value = locked
			} else {
				st.stuckVal[pts[i].Code] = pts[i].Value
			}
		}

	case FaultSpike:
		for i := range pts {
			if pr, ok := props[pts[i].Code]; ok && !isDiscreteKind(pr.Kind) {
				prev, hasPrev := st.lastGood[pts[i].Code]
				if !hasPrev || prev <= 0 {
					prev = pts[i].Value
				}
				spike := math.Max(prev*2.4, pr.RangeLo+(pr.RangeHi-pr.RangeLo)*0.95)
				if spike <= prev {
					spike = prev + 50
				}
				pts[i].Value = roundN(spike, 3)
				return
			}
		}

	case FaultMaint:
		for i := range pts {
			pts[i].Flag = "M"
		}

	case FaultDevice:
		for i := range pts {
			pts[i].Flag = "F"
			switch pts[i].Code {
			case "battery_v":
				pts[i].Value = 2.85
			case "water_ingress":
				pts[i].Value = 1
			}
		}
	}
}

func isDiscreteKind(kind string) bool {
	switch kind {
	case "state", "alarm", "heartbeat", "selfcheck":
		return true
	default:
		return false
	}
}

func scaleDuration(d time.Duration, scale float64) time.Duration {
	if scale <= 1.0 {
		return d
	}
	scaled := time.Duration(float64(d) / scale)
	if scaled < 5*time.Second {
		return 5 * time.Second
	}
	return scaled
}

func fnvHash(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}
