// 物模型结构、MQTT Topic 拼装与遥测 JSON 报文定义
package main

import (
	"fmt"
	"strings"
	"time"
)

var cstZone = time.FixedZone("CST", 8*3600)

// TimeLocation 返回东八区时区对象，保证时间戳固定带 +08:00 偏移
func TimeLocation() *time.Location {
	return cstZone
}

// ProductSpec 描述一类物联网产品
type ProductSpec struct {
	Key                string
	Name               string
	Protocol           string
	Category           string
	BatteryPowered     bool
	DefaultSampleSec   int
	DefaultDeviceCount int
	Properties         []PropertySpec
}

// PropertySpec 对应计划 3.2 节 iot_property 结构
type PropertySpec struct {
	ProductKey string
	Code       string
	Name       string
	Unit       string
	RangeLo    float64
	RangeHi    float64
	SampleSec  int
	Kind       string
	// Processes 非空时表示该属性仅适用于指定工艺路线的污水厂（如 MBR/MBBR_IFAS/AGS）
	Processes []string
}

// PlantInfo 从 plants 与 orgs 关联加载的厂站元信息
type PlantInfo struct {
	ID       uint
	Code     string
	Name     string
	Process  string
	Capacity float64
}

// SimDevice 对应 iot_device 的运行时模拟对象
type SimDevice struct {
	IOTCode        string
	ProductKey     string
	PlantID        uint
	PlantCode      string
	PlantProcess   string
	PlantCapacity  float64
	TargetType     string
	TargetID       uint
	Lng            float64
	Lat            float64
	BatteryPowered bool
	Meta           map[string]string
}

// AdapterSpec 对应计划 3.2 节 iot_adapter 协议适配器定义
type AdapterSpec struct {
	Name      string
	Protocol  string
	SampleSec int
}

// Snapshot 表示一次从数据库或内置目录加载的完整点表快照
type Snapshot struct {
	Source         string // "db" 或 "fallback"
	Products       map[string]ProductSpec
	PropsByProduct map[string][]PropertySpec
	Devices        []SimDevice
	Adapters       []AdapterSpec
}

// TelemetryPoint 表示遥测报文中的单个测点读数
type TelemetryPoint struct {
	Code  string  `json:"code"`
	Value float64 `json:"value"`
	// Flag 仅在注入运维/设备故障时附带（"M"=维护，"F"=故障），正常报文省略
	Flag string `json:"flag,omitempty"`
}

// TelemetryPayload 对齐计划 6.6 节约定的 JSON 遥测格式
type TelemetryPayload struct {
	TS       string           `json:"ts"`
	Seq      uint64           `json:"seq"`
	Backfill bool             `json:"backfill,omitempty"`
	Points   []TelemetryPoint `json:"points"`
}

// AdapterHeartbeat 表示协议适配器周期上报的心跳报文
type AdapterHeartbeat struct {
	TS         string `json:"ts"`
	Adapter    string `json:"adapter"`
	Protocol   string `json:"protocol"`
	PlantID    uint   `json:"plant_id"`
	PointCount int    `json:"point_count"`
	SampleSec  int    `json:"sample_sec"`
	Status     string `json:"status"`
}

// BuildTelemetryTopic 按计划 6.6 拼装遥测主题：sw/v1/{plantCode}/{productKey}/{deviceCode}/telemetry
func BuildTelemetryTopic(prefix, plantCode, productKey, deviceCode string) string {
	p := sanitizeTopicPrefix(prefix)
	plant := sanitizeTopicSegment(plantCode, "GROUP")
	prod := sanitizeTopicSegment(productKey, "unknown")
	dev := sanitizeTopicSegment(deviceCode, "unknown")
	return fmt.Sprintf("%s/%s/%s/%s/telemetry", p, plant, prod, dev)
}

// BuildAdapterHeartbeatTopic 拼装协议适配器心跳主题：sw/v1/{plantCode}/adapter/{adapterName}/heartbeat
func BuildAdapterHeartbeatTopic(prefix, plantCode, adapterName string) string {
	p := sanitizeTopicPrefix(prefix)
	plant := sanitizeTopicSegment(plantCode, "GROUP")
	adapter := sanitizeTopicSegment(adapterName, "default")
	return fmt.Sprintf("%s/%s/adapter/%s/heartbeat", p, plant, adapter)
}

func sanitizeTopicPrefix(prefix string) string {
	trimmed := strings.TrimSpace(prefix)
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return "sw/v1"
	}
	parts := strings.Split(trimmed, "/")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		seg := sanitizeTopicSegment(part, "")
		if seg != "" {
			cleaned = append(cleaned, seg)
		}
	}
	if len(cleaned) == 0 {
		return "sw/v1"
	}
	return strings.Join(cleaned, "/")
}

func sanitizeTopicSegment(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '+', '#', '/', '\x00', ' ', '\t', '\r', '\n':
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}
	return out
}
