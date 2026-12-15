// 模拟器环境变量配置解析，不向日志输出任何密钥或连接串口令
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config 描述 iot-sim 运行所需的全部可配置参数
type Config struct {
	DBDriver string
	DSN      string

	MQTTURL      string
	MQTTUser     string
	MQTTPassword string
	ClientID     string
	QoS          byte
	TopicPrefix  string

	TimeScale       float64
	MinIntervalSec  int
	DeviceScale     float64
	MaxDevices      int
	ReloadSec       int
	OfflineRate     float64
	FaultRate       float64
	RainMode        string
	RainOverrideMMH float64
	FallbackCatalog bool
	Seed            int64
	DryRun          bool
	t29i2OneShot    bool
}

// LoadConfig 从环境变量加载模拟器配置，缺省值可直接用于本地演示
func LoadConfig() Config {
	user := envStr("SW_IOT_SIM_USER", "")
	if user == "" {
		user = envStr("SW_IOT_MQTT_USER", "")
	}
	pass := envStr("SW_IOT_SIM_PASSWORD", "")
	if pass == "" {
		pass = envStr("SW_IOT_MQTT_PASSWORD", "")
	}

	qos := envInt("SW_IOT_SIM_QOS", 1)
	if qos != 0 && qos != 1 {
		qos = 1
	}

	timeScale := envFloat("SW_IOT_SIM_TIME_SCALE", 1.0)
	if timeScale <= 0 {
		timeScale = 1.0
	}

	minInterval := envInt("SW_IOT_SIM_MIN_INTERVAL_SEC", 60)
	if minInterval < 1 {
		minInterval = 1
	}

	deviceScale := envFloat("SW_IOT_SIM_DEVICE_SCALE", 1.0)
	if deviceScale <= 0 || deviceScale > 1.0 {
		deviceScale = 1.0
	}

	maxDevices := envInt("SW_IOT_SIM_MAX_DEVICES", 300)
	if maxDevices < 0 {
		maxDevices = 0
	}

	reloadSec := envInt("SW_IOT_SIM_RELOAD_SEC", 60)
	if reloadSec < 5 {
		reloadSec = 5
	}

	offlineRate := clampFloat(envFloat("SW_IOT_SIM_OFFLINE_RATE", 0.02), 0, 0.5)
	faultRate := clampFloat(envFloat("SW_IOT_SIM_FAULT_RATE", 0.01), 0, 0.5)

	rainMode := strings.ToLower(strings.TrimSpace(envStr("SW_IOT_SIM_RAIN_MODE", "auto")))
	switch rainMode {
	case "auto", "dry", "rain", "storm":
	default:
		rainMode = "auto"
	}

	return Config{
		DBDriver:        strings.ToLower(strings.TrimSpace(envStr("SW_DB_DRIVER", "mysql"))),
		DSN:             os.Getenv("SW_DSN"),
		MQTTURL:         envStr("SW_IOT_MQTT_URL", "mqtt://127.0.0.1:1883"),
		MQTTUser:        user,
		MQTTPassword:    pass,
		ClientID:        envStr("SW_IOT_SIM_CLIENT_ID", "sw-iot-sim"),
		QoS:             byte(qos),
		TopicPrefix:     sanitizeTopicPrefix(envStr("SW_IOT_SIM_TOPIC_PREFIX", "sw/v1")),
		TimeScale:       timeScale,
		MinIntervalSec:  minInterval,
		DeviceScale:     deviceScale,
		MaxDevices:      maxDevices,
		ReloadSec:       reloadSec,
		OfflineRate:     offlineRate,
		FaultRate:       faultRate,
		RainMode:        rainMode,
		RainOverrideMMH: envFloat("SW_IOT_SIM_RAIN_OVERRIDE_MMH", -1),
		FallbackCatalog: envBool("SW_IOT_SIM_FALLBACK_CATALOG", true),
		Seed:            envInt64("SW_IOT_SIM_SEED", 20261210),
		DryRun:          envBool("SW_IOT_SIM_DRY_RUN", false),
		t29i2OneShot:    envBool("IOTSIM_ONESHOT", true),
	}
}

// Summary 返回脱敏后的配置摘要，用于启动日志（不包含密码与 DSN）
func (c Config) Summary() string {
	return fmt.Sprintf(
		"dbDriver=%s mqtt=%s clientId=%s qos=%d prefix=%s timeScale=%.2f minInterval=%ds deviceScale=%.2f maxDevices=%d offlineRate=%.3f faultRate=%.3f rainMode=%s dryRun=%v oneShot=%v",
		c.DBDriver, c.MQTTURL, c.ClientID, c.QoS, c.TopicPrefix,
		c.TimeScale, c.MinIntervalSec, c.DeviceScale, c.MaxDevices,
		c.OfflineRate, c.FaultRate, c.RainMode, c.DryRun, c.t29i2OneShot,
	)
}

func envStr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envInt64(key string, def int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func envFloat(key string, def float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return def
	}
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
