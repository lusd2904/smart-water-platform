package handler

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"os"
	"swplatform/internal/model"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func iotBatchTestIngest(t *testing.T) *iotIngest {
	t.Helper()
	var db *gorm.DB
	if os.Getenv("SW_TEST_MYSQL_SOCKET") != "" {
		db = handlerMySQLTestDB(t)
		if err := db.AutoMigrate(&IotDevice{}, &IotAdapter{}, &IotStatsHour{}, &IotShadow{}); err != nil {
			t.Fatal(err)
		}
	} else {
		db = iotAPITestDB(t)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.AutoMigrate(&model.MonitorReading{}, &model.DeviceReading{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"ALTER TABLE monitor_readings ADD COLUMN q TINYINT DEFAULT 0",
		"ALTER TABLE device_readings ADD COLUMN q TINYINT DEFAULT 0",
		"CREATE UNIQUE INDEX uk_batch_mon ON monitor_readings(point_id,ts)",
		"CREATE UNIQUE INDEX uk_batch_dev ON device_readings(device_id,code,ts)",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	g := newIotIngest(db)
	g.dev = map[string]*iotDevInfo{}
	g.binds = map[string][]iotBindInfo{}
	for i, code := range []string{"P01-BATCH-A", "P01-BATCH-B"} {
		id := uint(i + 1)
		g.dev[code] = &iotDevInfo{Code: code, Product: "batch", PlantID: 1, Protocol: "mqtt"}
		rule := iotPropRule{Kind: "state", Lo: 0, Hi: 10000, SampleSec: 60}
		g.binds[code] = []iotBindInfo{
			{Prop: "flow", Target: "monitor", TargetID: id, Rule: rule},
			{Prop: "flow", Target: "device", TargetID: id, TargetCode: "flow", Rule: rule},
		}
		if err := db.Create(&IotDevice{IotCode: code, ProductKey: "batch", PlantID: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&IotAdapter{Name: "批量接入", PlantID: 1, Protocol: "mqtt", ProductKey: "mqtt", Status: "idle"}).Error; err != nil {
		t.Fatal(err)
	}
	return g
}

func iotBatchMsg(code string, at, recv time.Time, value float64, online bool) iotMsg {
	state := 0
	if online {
		state = 1
	}
	body, _ := json.Marshal(map[string]any{"ts": at.UnixMilli(), "props": map[string]any{"flow": value, "online": state}})
	return iotMsg{topic: "sw/v1/P01/batch/" + code + "/telemetry", body: body, recv: recv}
}

func iotBatchCount(t *testing.T, g *iotIngest, table string, want int64) {
	t.Helper()
	var n int64
	if err := g.db.Table(table).Count(&n).Error; err != nil || n != want {
		t.Fatalf("%s 行数%d，期望%d，错误%v", table, n, want, err)
	}
}

func TestIotBatchFlushAndLatestState(t *testing.T) {
	g := iotBatchTestIngest(t)
	var monCreates, devCreates atomic.Int32
	if err := g.db.Callback().Create().Before("gorm:create").Register("测试批量次数", func(tx *gorm.DB) {
		switch tx.Statement.Table {
		case "monitor_readings":
			monCreates.Add(1)
		case "device_readings":
			devCreates.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Truncate(time.Second)
	const code = "P01-BATCH-A"
	for i := 0; i < 205; i++ {
		at := base.Add(time.Duration(i) * time.Millisecond)
		g.handle(iotBatchMsg(code, at, at, float64(i), i != 204))
	}
	// 相同读数的两次重报，且接收时间更早，不能回退在线状态、影子及适配器时间。
	for i := 0; i < 2; i++ {
		g.handle(iotBatchMsg(code, base, base, 0, true))
	}
	iotBatchCount(t, g, "monitor_readings", 0)
	iotBatchCount(t, g, "device_readings", 0)
	g.Flush()
	iotBatchCount(t, g, "monitor_readings", 205)
	iotBatchCount(t, g, "device_readings", 205)
	if monCreates.Load() != 3 || devCreates.Load() != 3 {
		t.Fatalf("未按100条成批写入 mon=%d dev=%d", monCreates.Load(), devCreates.Load())
	}
	var dev IotDevice
	if err := g.db.Where("iot_code = ?", code).First(&dev).Error; err != nil {
		t.Fatal(err)
	}
	latest := base.Add(204 * time.Millisecond)
	if dev.LastSeen == nil || !dev.LastSeen.Equal(latest) || dev.Online {
		t.Fatalf("设备未保留最新状态 %+v", dev)
	}
	var adapter IotAdapter
	if err := g.db.First(&adapter).Error; err != nil {
		t.Fatal(err)
	}
	if adapter.LastMsgAt == nil || !adapter.LastMsgAt.Equal(latest) || adapter.Status != "online" {
		t.Fatalf("适配器时间未合并 %+v", adapter)
	}
	var shadow IotShadow
	if err := g.db.First(&shadow).Error; err != nil {
		t.Fatal(err)
	}
	var body struct{ TS int64 }
	if err := json.Unmarshal([]byte(shadow.Reported), &body); err != nil || body.TS != latest.UnixMilli() {
		t.Fatalf("影子未保留最新报文 %+v %v", body, err)
	}
	var stats []IotStatsHour
	if err := g.db.Find(&stats).Error; err != nil {
		t.Fatal(err)
	}
	received, valid, dup := 0, 0, 0
	for _, s := range stats {
		received += s.Received
		valid += s.Valid
		dup += s.Dup
	}
	if received != 205 || valid != 205 || dup != 2 {
		t.Fatalf("批量去重统计 received=%d valid=%d dup=%d", received, valid, dup)
	}
	// 再次刷盘不重复写；跨批重报仍只计 dup。
	g.Flush()
	g.handle(iotBatchMsg(code, base, base, 0, true))
	g.Flush()
	iotBatchCount(t, g, "monitor_readings", 205)
	if err := g.db.Find(&stats).Error; err != nil {
		t.Fatal(err)
	}
	dup = 0
	for _, s := range stats {
		dup += s.Dup
	}
	if dup != 3 {
		t.Fatalf("跨批重复未计数: %d", dup)
	}
	if err := g.db.First(&shadow).Error; err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(shadow.Reported), &body); err != nil || body.TS != latest.UnixMilli() {
		t.Fatalf("跨批旧报文回退影子 %+v %v", body, err)
	}
}

func TestIotBatchConcurrentHandleAndFlush(t *testing.T) {
	g := iotBatchTestIngest(t)
	base := time.Now().Truncate(time.Second)
	var wg sync.WaitGroup
	for i := 0; i < 80; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code := "P01-BATCH-A"
			if i%2 != 0 {
				code = "P01-BATCH-B"
			}
			at := base.Add(time.Duration(i) * time.Millisecond)
			g.handle(iotBatchMsg(code, at, at, float64(i), i < 78))
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 8; i++ {
			g.Flush()
		}
	}()
	wg.Wait()
	g.Flush()
	iotBatchCount(t, g, "monitor_readings", 80)
	iotBatchCount(t, g, "device_readings", 80)
	var devs []IotDevice
	if err := g.db.Order("iot_code").Find(&devs).Error; err != nil {
		t.Fatal(err)
	}
	for i, dev := range devs {
		if dev.LastSeen == nil || !dev.LastSeen.Equal(base.Add(time.Duration(78+i)*time.Millisecond)) || dev.Online {
			t.Fatalf("并发合并状态不对 %+v", dev)
		}
	}
	var adapter IotAdapter
	if err := g.db.First(&adapter).Error; err != nil {
		t.Fatal(err)
	}
	if adapter.LastMsgAt == nil || !adapter.LastMsgAt.Equal(base.Add(79*time.Millisecond)) {
		t.Fatalf("跨设备适配器未取最大时间 %+v", adapter)
	}
}

func TestIotBatchThresholdSynchronousAndQueue(t *testing.T) {
	for _, mode := range []string{"阈值", "同步", "队列"} {
		t.Run(mode, func(t *testing.T) {
			g := iotBatchTestIngest(t)
			base := time.Now().Truncate(time.Second)
			switch mode {
			case "阈值":
				for i := 0; i < iotBatchMax; i++ {
					at := base.Add(time.Duration(i) * time.Millisecond)
					g.handle(iotBatchMsg("P01-BATCH-A", at, at, float64(i), true))
				}
				iotBatchCount(t, g, "monitor_readings", iotBatchMax)
			case "同步":
				g.SetSynchronous(true)
				g.handle(iotBatchMsg("P01-BATCH-A", base, base, 1, true))
				iotBatchCount(t, g, "monitor_readings", 1)
				g.SetSynchronous(false)
				g.handle(iotBatchMsg("P01-BATCH-A", base.Add(time.Second), base.Add(time.Second), 2, true))
				iotBatchCount(t, g, "monitor_readings", 1)
				g.Flush()
				iotBatchCount(t, g, "monitor_readings", 2)
			case "队列":
				g.ch <- iotBatchMsg("P01-BATCH-A", base, base, 1, true)
				g.Flush()
				iotBatchCount(t, g, "monitor_readings", 1)
			}
		})
	}
}

func TestIotBatchRollbackRetainsPending(t *testing.T) {
	g := iotBatchTestIngest(t)
	base := time.Now().Truncate(time.Second)
	g.handle(iotBatchMsg("P01-BATCH-A", base, base, 1, true))
	const callback = "测试设备写失败"
	if err := g.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "device_readings" {
			tx.AddError(fmt.Errorf("测试批量回滚"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	g.Flush()
	iotBatchCount(t, g, "monitor_readings", 0)
	if len(g.pending) != 1 {
		t.Fatal("失败后缓冲丢失")
	}
	if err := g.db.Callback().Create().Remove(callback); err != nil {
		t.Fatal(err)
	}
	g.Flush()
	iotBatchCount(t, g, "monitor_readings", 1)
	iotBatchCount(t, g, "device_readings", 1)
	if len(g.pending) != 0 {
		t.Fatal("成功重试后未清空缓冲")
	}
}

func TestIotBatchLockFreeFlushDoesNotBlockHandle(t *testing.T) {
	g := iotBatchTestIngest(t)
	base := time.Now().Truncate(time.Second)
	g.handle(iotBatchMsg("P01-BATCH-A", base, base, 1, true))

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	const callback = "t54_slow_monitor_create"
	if err := g.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "monitor_readings" {
			once.Do(func() {
				close(entered)
				<-release
			})
		}
	}); err != nil {
		t.Fatal(err)
	}

	flushDone := make(chan struct{})
	go func() {
		defer close(flushDone)
		g.Flush()
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("刷盘未进入 DB 写入事务")
	}

	// DB 慢写入期间 g.mu 不得被占用，且不依赖单连接 SQLite 的入队/心跳处理应立即完成。
	if !g.mu.TryLock() {
		close(release)
		t.Fatal("慢刷盘期间 g.mu 仍被持有")
	}
	g.mu.Unlock()

	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		g.handleAdapterHeartbeat("P01-MQTT", []byte(`{"ts":"2026-12-20T08:00:00+08:00","adapter":"批量接入","protocol":"mqtt","plant_id":1,"status":"online"}`), base.Add(time.Second))
	}()
	select {
	case <-hbDone:
	case <-time.After(1 * time.Second):
		close(release)
		t.Fatal("慢刷盘期间内存锁被阻塞")
	}

	close(release)
	select {
	case <-flushDone:
	case <-time.After(3 * time.Second):
		t.Fatal("释放阻塞后刷盘未完成")
	}
	if err := g.db.Callback().Create().Remove(callback); err != nil {
		t.Fatal(err)
	}
	g.handle(iotBatchMsg("P01-BATCH-B", base.Add(time.Second), base.Add(time.Second), 2, true))
	g.Flush()
	iotBatchCount(t, g, "monitor_readings", 2)
	iotBatchCount(t, g, "device_readings", 2)
}
