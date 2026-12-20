package handler

// ext_iot.go 物联网接入后端核心（T25 第 0 批）：表结构、迁移、启动挂载。
// 种子见 ext_iot_seed.go，订阅入库见 ext_iot_ingest.go，质量位规则见 ext_iot_quality.go。
//
// ===================== MQTT 约定（模拟器按此发，订阅端按此收） =====================
// 主题：sw/v1/{plantCode}/{productKey}/{deviceCode}/telemetry
//   plantCode  = "P%02d" 格式的厂站编码（plants.id，如 P01）
//   productKey = iot_product.key（如 pump_rtu）
//   deviceCode = iot_device.iot_code（全局唯一，如 P01-PU-7，格式 P%02d-{种类}-id）
//   订阅过滤器：sw/v1/+/+/+/telemetry，QoS 1
//
// 报文（UTF-8 JSON，一条报文 = 一台设备在同一采样时刻的一组属性）：
//   {
//     "ts":    1765330800000,                 // 设备采样时间，Unix 毫秒，必填
//     "seq":   1024,                          // 设备端递增序号，可选，仅用于诊断
//     "props": {                              // key = iot_property.code；null 或缺省 = 该属性缺测
//       "level": 1.23, "flow": null, "batt_v": 3.62
//     },
//     "flags": { "maint": false, "fault": false },   // 可选：维护中 → 本报文属性 q=5；设备故障 → q=6
//     "backfill": false                       // 可选：断线补传标记，仅用于日志；是否迟到由接收时间判断
//   }
// props 里只放两类属性：该设备在 iot_bind 中有绑定的属性；iot_device.battery=1 时再加 device_selfcheck 公共属性组
// （batt_v、tilt、water_in、case_temp、case_hum）。自检属性不绑定读数表，只进 iot_shadow.reported，并参与 q 判定。
//
// ===================== 质量位 q（monitor_readings / device_readings） =====================
//   0 正常  1 缺测  2 超量程  3 恒值  4 突变  5 维护  6 故障（含设备自检异常、设备时间与接收时间偏差 > 10 分钟）
//   优先级：故障（flags.fault、自检异常、|设备时间-接收时间|>10 分钟）> 维护 > 缺测 > 超量程 > 恒值 > 突变 > 正常。
//   恒值只判 analog，连续 6 个相等值；雨量、累计、状态不判恒值（晴天雨量为 0 不是恒值故障）。
//   突变只判 analog，且量程上限大于下限，相邻变化超过量程跨度的 30%。hi<=lo 时不判超量程、不判突变。
//   自检量程：batt_v 3.0–4.3 V，tilt 0–30°，water_in>=1 算故障，case_temp -20–70℃，case_hum 0–95%。
//   报文里没有自检属性不算故障。迟到（接收晚于设备时间 60s 以上）只计 late，不单独改 q。
//
// ===================== 三个率口径（iot_stats_hour，按设备时间所在整点计） =====================
//   expected = Σ(该设备已绑定属性) 每小时应有点数 3600/sample_sec，当前小时按已过去的比例折算。自检属性不计入。
//   received = 不重复采样点数，含缺测（报文显式 value=null；分批上报时报文没带的属性跳过，不计）。缺测不写入 value=0 的行（避免旧图把缺测画成 0），只计 received、不计 valid。
//   dup      = 同一设备、属性、设备时间的重复（读数表唯一键丢弃，或缺测/仅指标的内存去重）
//   late     = 接收时间晚于设备时间 60 s 以上；与 dup 分开计，迟到且重复则两者都加
//   valid    = received 中 q=0 的点数
//   到报率 = received/expected；有效率 = valid/received

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
)

// iotBootDelay 等其余 ext 模块（供水 / 水利 / AI 等）建表补数完成后再播种、再订阅
const iotBootDelay = 8 * time.Second

var (
	// iotReady 在种子完成（或失败）后关闭；demo feed 在 SW_IOT_ENABLE=true 时等它，避免读到空的 iot_bind
	iotReady     = make(chan struct{})
	iotReadyOnce sync.Once
)

func iotEnabled() bool { return os.Getenv("SW_IOT_ENABLE") == "true" }

func iotPlantCode(plantID uint) string { return fmt.Sprintf("P%02d", plantID) }

// IotProduct 产品（物模型）
type IotProduct struct {
	model.Base
	Key      string `gorm:"size:32;uniqueIndex" json:"key"`
	Name     string `gorm:"size:64" json:"name"`
	Protocol string `gorm:"size:16" json:"protocol"` // mqtt|modbus|opcua|s7|iec104|http|gb28181
	Category string `gorm:"size:32" json:"category"` // 所属板块：wwtp|drainage|supply|hydro|video|common
}

func (IotProduct) TableName() string { return "iot_product" }

// IotProperty 属性（物模型点表）
type IotProperty struct {
	model.Base
	ProductKey string  `gorm:"size:32;uniqueIndex:uk_iot_prop,priority:1" json:"productKey"`
	Code       string  `gorm:"size:32;uniqueIndex:uk_iot_prop,priority:2" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Unit       string  `gorm:"size:16" json:"unit"`
	RangeLo    float64 `json:"rangeLo"`
	RangeHi    float64 `json:"rangeHi"`
	SampleSec  int     `json:"sampleSec"`
	Kind       string  `gorm:"size:16" json:"kind"` // analog 模拟量|state 状态量|accum 累计/区间量|rain 间歇量
}

func (IotProperty) TableName() string { return "iot_property" }

// IotDevice 物联网设备（一台终端 / 一个采集点）
type IotDevice struct {
	model.Base
	IotCode    string     `gorm:"size:40;uniqueIndex" json:"iotCode"`
	Name       string     `gorm:"size:96" json:"name"`
	ProductKey string     `gorm:"size:32;index" json:"productKey"`
	PlantID    uint       `gorm:"index" json:"plantId"`
	TargetType string     `gorm:"size:32;index:idx_iot_dev_target,priority:1" json:"targetType"` // pump|storage|cso|manhole|pipe|outfall|household|rural|plant|plant_unit|plant_device|river|rain|waterlog|camera|sup_*|hyd_*
	TargetID   uint       `gorm:"index:idx_iot_dev_target,priority:2" json:"targetId"`
	Lng        float64    `json:"lng"`
	Lat        float64    `json:"lat"`
	Battery    bool       `json:"battery"`          // 电池供电终端：带 device_selfcheck 公共属性组
	SecretHash string     `gorm:"size:64" json:"-"` // 随机密钥的 SHA-256，不存明文
	LastSeen   *time.Time `json:"lastSeen"`
	Online     bool       `gorm:"index" json:"online"`
}

func (IotDevice) TableName() string { return "iot_device" }

// IotBind 属性绑定：某设备的某属性 → 现有 monitor_points / devices 读数，或厂级指标 metric_points
//
//	target=monitor：target_id=monitor_points.id，target_code=monitor_points.code
//	target=device ：target_id=devices.id，target_code=device_readings.code
//	target=metric ：target_id=plants.id，target_code=metric code，agg 决定整点聚合方式
//
// 同一属性可绑多个目标（如进水流量既写 inflow 指标又写别处）。
// 同一监测点、同一设备读数（target+target_id+target_code）只被一条绑定占用。
// 厂级指标例外：多个分项可以绑到同一个 metric code，整点按 agg 汇总（sum 相加）。
type IotBind struct {
	model.Base
	ProductKey string `gorm:"size:32" json:"productKey"`
	PropCode   string `gorm:"size:32;uniqueIndex:uk_iot_bind,priority:2" json:"propCode"`
	IotCode    string `gorm:"size:40;uniqueIndex:uk_iot_bind,priority:1" json:"iotCode"`
	Target     string `gorm:"size:8;uniqueIndex:uk_iot_bind,priority:3;index:idx_iot_bind_tgt,priority:1" json:"target"`
	TargetID   uint   `gorm:"uniqueIndex:uk_iot_bind,priority:4;index:idx_iot_bind_tgt,priority:2" json:"targetId"`
	TargetCode string `gorm:"size:32;uniqueIndex:uk_iot_bind,priority:5;index:idx_iot_bind_tgt,priority:3" json:"targetCode"`
	Agg        string `gorm:"size:8" json:"agg"` // avg|sum|last|integral
}

func (IotBind) TableName() string { return "iot_bind" }

// IotShadow 设备影子：reported 为最近一次上报的属性值，desired 只存采集周期与报警阈值
type IotShadow struct {
	ID        uint       `gorm:"primaryKey" json:"-"`
	IotCode   string     `gorm:"size:40;uniqueIndex" json:"iotCode"`
	Reported  string     `gorm:"type:text" json:"reported"` // JSON
	Desired   string     `gorm:"type:text" json:"desired"`  // JSON：{"sampleSec":60,"alarmLimit":{"属性code":阈值}}
	DesiredAt *time.Time `json:"desiredAt"`
	Version   int        `json:"version"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

func (IotShadow) TableName() string { return "iot_shadow" }

// IotAdapter 采集适配器：按（厂站，协议）一条，反映该组设备的最近报文时间与状态。
// ProductKey 列存协议名，作为分组键（同一厂的 mqtt 设备共用一条）。
type IotAdapter struct {
	model.Base
	Name            string     `gorm:"size:96" json:"name"`
	Protocol        string     `gorm:"size:16" json:"protocol"`
	PlantID         uint       `gorm:"index:idx_iot_adp,priority:1" json:"plantId"`
	ProductKey      string     `gorm:"size:32;index:idx_iot_adp,priority:2" json:"productKey"` // 此处存协议名
	PointCount      int        `json:"pointCount"`                                             // 已绑定的读数点数
	SampleSec       int        `json:"sampleSec"`
	LastMsgAt       *time.Time `json:"lastMsgAt"`
	LastHeartbeatAt *time.Time `json:"lastHeartbeatAt"`
	Status          string     `gorm:"size:16" json:"status"` // online|offline|idle
}

func (IotAdapter) TableName() string { return "iot_adapter" }

// IotStatsHour 设备小时统计（口径见文件头）
type IotStatsHour struct {
	ID       uint      `gorm:"primaryKey" json:"-"`
	IotCode  string    `gorm:"size:40;uniqueIndex:uk_iot_stats,priority:1" json:"iotCode"`
	Hour     time.Time `gorm:"uniqueIndex:uk_iot_stats,priority:2" json:"hour"`
	Expected int       `json:"expected"`
	Received int       `json:"received"`
	Valid    int       `json:"valid"`
	Dup      int       `json:"dup"`
	Late     int       `json:"late"`
}

func (IotStatsHour) TableName() string { return "iot_stats_hour" }

// IotMonReading / IotDevReading 写入 monitor_readings / device_readings 用的带 q 列版本。
// 不参与 AutoMigrate（表由 model 包建，q 列由 iotMigrate 补）。
type IotMonReading struct {
	ID      uint      `gorm:"primaryKey"`
	PointID uint      `gorm:"column:point_id"`
	TS      time.Time `gorm:"column:ts"`
	Value   float64   `gorm:"column:value"`
	Q       int8      `gorm:"column:q"`
}

func (IotMonReading) TableName() string { return "monitor_readings" }

type IotDevReading struct {
	ID       uint      `gorm:"primaryKey"`
	DeviceID uint      `gorm:"column:device_id"`
	Code     string    `gorm:"column:code"`
	TS       time.Time `gorm:"column:ts"`
	Value    float64   `gorm:"column:value"`
	Q        int8      `gorm:"column:q"`
}

func (IotDevReading) TableName() string { return "device_readings" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		// 启动挂载点：不改 main.go / handler.go，随 ext 路由注册一并执行（与 drMigrate 同写法）。
		// 建表同步完成；播种与 MQTT 订阅放后台 goroutine，等其余 ext 模块（供水 / 水利 / AI）建表补数后再跑。
		if err := iotMigrate(h); err != nil {
			log.Printf("[iot] migrate: %v", err)
			iotReadyOnce.Do(func() { close(iotReady) })
			return
		}
		go iotBoot(h)
	})
}

func iotBoot(h *H) {
	time.Sleep(iotBootDelay)
	iotEnsureBizMenu(h)
	// 仅在启用演示数据时执行物联网演示设备播种；真实 MQTT 订阅仍独立启动。
	if h.DemoSeedEnabled() {
		if err := iotSeed(h); err != nil {
			log.Printf("[iot] seed: %v", err)
		}
	}
	iotReadyOnce.Do(func() { close(iotReady) })
	if !iotEnabled() {
		log.Printf("[iot] SW_IOT_ENABLE 不是 true，未启动 MQTT 订阅")
		return
	}
	iotRun(h)
}

// iotMigrate 建 7 张 iot_* 表；给老库 iot_adapter 补 last_heartbeat_at 列；给读数表加 q 列与「点 + ts」唯一键（先去重）
func iotMigrate(h *H) error {
	m := h.DB.Migrator()
	if m.HasTable("iot_adapter") && !m.HasColumn("iot_adapter", "last_heartbeat_at") {
		if err := h.DB.Exec("ALTER TABLE iot_adapter ADD COLUMN last_heartbeat_at DATETIME NULL").Error; err != nil {
			return fmt.Errorf("iot_adapter 加 last_heartbeat_at 列: %w", err)
		}
		log.Printf("[iot] iot_adapter 已加列 last_heartbeat_at DATETIME NULL")
	}
	if err := h.DB.AutoMigrate(&IotProduct{}, &IotProperty{}, &IotDevice{}, &IotBind{}, &IotShadow{}, &IotAdapter{}, &IotStatsHour{}); err != nil {
		return fmt.Errorf("automigrate: %w", err)
	}
	specs := []struct {
		table, index string
		keys         []string
	}{
		{"monitor_readings", "uk_mr_point_ts", []string{"point_id", "ts"}},
		{"device_readings", "uk_dr_dev_code_ts", []string{"device_id", "code", "ts"}},
	}
	for _, s := range specs {
		if err := iotEnsureQAndUnique(h, s.table, s.index, s.keys); err != nil {
			return fmt.Errorf("%s: %w", s.table, err)
		}
	}
	iotEnsureBizMenu(h)
	return nil
}

func iotEnsureQAndUnique(h *H, table, index string, keys []string) error {
	m := h.DB.Migrator()
	if !m.HasColumn(table, "q") {
		if err := h.DB.Exec("ALTER TABLE " + table + " ADD COLUMN q TINYINT DEFAULT 0").Error; err != nil {
			return fmt.Errorf("加 q 列: %w", err)
		}
		log.Printf("[iot] %s 已加列 q TINYINT DEFAULT 0", table)
	}
	if m.HasIndex(table, index) {
		return nil
	}
	// 先按保留最早一行（id 最小）去重，再建唯一键；去重条数写日志
	n, err := iotDedupe(h, table, keys)
	if err != nil {
		return fmt.Errorf("去重: %w", err)
	}
	log.Printf("[iot] %s 按 (%s) 去重 %d 行（保留最早一行）", table, strings.Join(keys, ", "), n)
	if err := h.DB.Exec(fmt.Sprintf("CREATE UNIQUE INDEX %s ON %s (%s)", index, table, strings.Join(keys, ", "))).Error; err != nil {
		return fmt.Errorf("建唯一键 %s: %w", index, err)
	}
	log.Printf("[iot] %s 已建唯一键 %s (%s)", table, index, strings.Join(keys, ", "))
	return nil
}

// iotDedupe 删除 keys 重复的行，每组保留 id 最小的一行；返回删除行数。无重复时不执行 DELETE。
func iotDedupe(h *H, table string, keys []string) (int64, error) {
	cols := strings.Join(keys, ", ")
	var dup int64
	q := fmt.Sprintf("SELECT COALESCE(SUM(c - 1), 0) FROM (SELECT COUNT(*) AS c FROM %s GROUP BY %s HAVING COUNT(*) > 1) t", table, cols)
	if err := h.DB.Raw(q).Row().Scan(&dup); err != nil {
		return 0, err
	}
	if dup == 0 {
		return 0, nil
	}
	del := fmt.Sprintf("DELETE FROM %s WHERE id NOT IN (SELECT mid FROM (SELECT MIN(id) AS mid FROM %s GROUP BY %s) k)", table, table, cols)
	r := h.DB.Exec(del)
	return r.RowsAffected, r.Error
}
