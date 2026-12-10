// 默认物模型目录与降级设备生成：覆盖计划 3.3 节全部 30 个产品类及 X08–X21 新增点位
package main

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
)

// DefaultPlants 当数据库尚未初始化 plants 时使用的 8 厂兜底档案（与 seed.go 一致）
var DefaultPlants = []PlantInfo{
	{ID: 1, Code: "P-PJ", Name: "平江水质净化厂", Process: "AAO_DEEP", Capacity: 12},
	{ID: 2, Code: "P-YC", Name: "阳澄水质净化厂", Process: "MBR", Capacity: 8},
	{ID: 3, Code: "P-HQ", Name: "虎丘净水厂", Process: "AAO_DEEP", Capacity: 5},
	{ID: 4, Code: "P-JH", Name: "金湖水质净化厂", Process: "AAO_DEEP", Capacity: 20},
	{ID: 5, Code: "P-DH", Name: "东湖水质净化厂", Process: "MBBR_IFAS", Capacity: 10},
	{ID: 6, Code: "P-TH", Name: "太湖湾净水厂", Process: "AGS", Capacity: 6},
	{ID: 7, Code: "P-YH", Name: "运河南水质净化厂", Process: "AAO_DEEP", Capacity: 10},
	{ID: 8, Code: "P-SS", Name: "狮山净水厂", Process: "MBR", Capacity: 8},
}

// DefaultAdapters 返回第 0 批支持的 7 类北向/南向协议适配器
func DefaultAdapters() []AdapterSpec {
	return []AdapterSpec{
		{Name: "gw-mqtt-drain", Protocol: "mqtt", SampleSec: 60},
		{Name: "gw-modbus-meter", Protocol: "modbus", SampleSec: 60},
		{Name: "gw-opcua-wwtp", Protocol: "opcua", SampleSec: 60},
		{Name: "gw-s7-plc", Protocol: "s7", SampleSec: 60},
		{Name: "gw-iec104-pump", Protocol: "iec104", SampleSec: 30},
		{Name: "gw-http-wq", Protocol: "http", SampleSec: 300},
		{Name: "gw-gb28181-cam", Protocol: "gb28181", SampleSec: 60},
	}
}

func p(prod, code, name, unit string, lo, hi float64, sec int, kind string, procs ...string) PropertySpec {
	return PropertySpec{
		ProductKey: prod,
		Code:       code,
		Name:       name,
		Unit:       unit,
		RangeLo:    lo,
		RangeHi:    hi,
		SampleSec:  sec,
		Kind:       kind,
		Processes:  procs,
	}
}

// DefaultCatalog 返回计划第 3.3 节及补充调研 X08–X21 全部 30 个产品类定义
// 不含第 0 批明确排除的大坝应力应变与测缝、无人船 ADCP、卫星遥感、LED 情报板、污泥运输车
func DefaultCatalog() []ProductSpec {
	return []ProductSpec{
		{
			Key: "wwtp_inout", Name: "污水厂进出水在线监测", Protocol: "opcua", Category: "wwtp",
			DefaultSampleSec: 60, DefaultDeviceCount: 8,
			Properties: []PropertySpec{
				p("wwtp_inout", "inflow", "进水瞬时流量", "m³/h", 0, 20000, 60, "flow"),
				p("wwtp_inout", "outflow", "出水瞬时流量", "m³/h", 0, 20000, 60, "flow"),
				p("wwtp_inout", "cod_in", "进水COD", "mg/L", 0, 1000, 60, "quality"),
				p("wwtp_inout", "cod_out", "出水COD", "mg/L", 0, 200, 60, "quality"),
				p("wwtp_inout", "nh3_in", "进水氨氮", "mg/L", 0, 100, 60, "quality"),
				p("wwtp_inout", "nh3_out", "出水氨氮", "mg/L", 0, 30, 60, "quality"),
				p("wwtp_inout", "tn_in", "进水总氮", "mg/L", 0, 120, 60, "quality"),
				p("wwtp_inout", "tn_out", "出水总氮", "mg/L", 0, 40, 60, "quality"),
				p("wwtp_inout", "tp_in", "进水总磷", "mg/L", 0, 20, 60, "quality"),
				p("wwtp_inout", "tp_out", "出水总磷", "mg/L", 0, 5, 60, "quality"),
				p("wwtp_inout", "ss_in", "进水SS", "mg/L", 0, 600, 60, "quality"),
				p("wwtp_inout", "ss_out", "出水SS", "mg/L", 0, 60, 60, "quality"),
				p("wwtp_inout", "ph_in", "进水pH", "无量纲", 4, 10, 60, "quality"),
				p("wwtp_inout", "ph_out", "出水pH", "无量纲", 5, 10, 60, "quality"),
				p("wwtp_inout", "bod_in", "进水BOD5", "mg/L", 0, 500, 60, "quality"),
				p("wwtp_inout", "bod_out", "出水BOD5", "mg/L", 0, 40, 60, "quality"),
				p("wwtp_inout", "water_temp", "水温", "℃", 0, 40, 60, "quality"),
			},
		},
		{
			Key: "wwtp_unit", Name: "污水厂工艺单元测点", Protocol: "s7", Category: "wwtp",
			DefaultSampleSec: 60, DefaultDeviceCount: 8,
			Properties: []PropertySpec{
				p("wwtp_unit", "do_aerobic", "好氧区DO", "mg/L", 0, 10, 60, "process"),
				p("wwtp_unit", "do_anoxic", "缺氧区DO", "mg/L", 0, 4, 60, "process"),
				p("wwtp_unit", "orp_anaerobic", "厌氧区ORP", "mV", -500, 200, 60, "process"),
				p("wwtp_unit", "orp_anoxic", "缺氧区ORP", "mV", -300, 300, 60, "process"),
				p("wwtp_unit", "orp_aerobic", "好氧区ORP", "mV", -100, 500, 60, "process"),
				p("wwtp_unit", "mlss", "污泥浓度MLSS", "mg/L", 500, 12000, 60, "process"),
				p("wwtp_unit", "no3_n", "缺氧末端硝氮NO3-N", "mg/L", 0, 30, 60, "process"),
				p("wwtp_unit", "internal_recycle_ratio", "内回流比", "%", 50, 450, 60, "process"),
				p("wwtp_unit", "external_recycle_ratio", "外回流比", "%", 20, 180, 60, "process"),
				p("wwtp_unit", "sludge_level", "泥位", "m", 0, 5, 60, "level"),
				p("wwtp_unit", "anoxic_ph", "缺氧区pH", "无量纲", 5.5, 9.0, 60, "process"),
				p("wwtp_unit", "po4_p", "正磷酸盐PO4-P", "mg/L", 0, 10, 60, "quality"),
				p("wwtp_unit", "air_branch_flow", "曝气支管空气流量", "Nm³/h", 0, 8000, 60, "flow"),
				p("wwtp_unit", "air_branch_pressure", "曝气支管压力", "kPa", 0, 120, 60, "pressure"),
				p("wwtp_unit", "air_valve_open", "曝气调节阀开度", "%", 0, 100, 60, "valve"),
				p("wwtp_unit", "sec_eff_ss", "二沉池出水SS", "mg/L", 0, 50, 60, "quality"),
				p("wwtp_unit", "sec_sludge_level", "二沉池泥位", "m", 0, 4.5, 60, "level"),
				p("wwtp_unit", "sludge_tank_level", "储泥池液位", "m", 0, 6, 60, "level"),
				p("wwtp_unit", "waste_sludge_valve", "排泥阀状态", "开度%", 0, 100, 60, "valve"),
				p("wwtp_unit", "waste_sludge_flow", "剩余污泥流量", "m³/h", 0, 400, 60, "flow"),
				p("wwtp_unit", "disinfect_residual_cl", "消毒余氯", "mg/L", 0, 5, 60, "quality"),
				p("wwtp_unit", "uv_intensity", "紫外消毒强度", "mW/cm²", 0, 60, 60, "process"),
				p("wwtp_unit", "naclo_flow", "次氯酸钠投加流量", "L/h", 0, 600, 60, "flow"),
				p("wwtp_unit", "odor_h2s", "除臭H2S浓度", "ppm", 0, 50, 60, "gas"),
				p("wwtp_unit", "odor_nh3", "除臭NH3浓度", "ppm", 0, 50, 60, "gas"),
				p("wwtp_unit", "reclaimed_flow", "再生水产水量", "m³/h", 0, 5000, 60, "flow"),
				// 按工艺路线区分的专用属性
				p("wwtp_unit", "mbr_tmp", "MBR跨膜压差TMP", "kPa", 0, 60, 60, "pressure", "MBR"),
				p("wwtp_unit", "mbr_flux", "MBR膜通量", "LMH", 0, 40, 60, "process", "MBR"),
				p("wwtp_unit", "mbbr_screen_dp", "MBBR拦网压差", "kPa", 0, 20, 60, "pressure", "MBBR_IFAS"),
				p("wwtp_unit", "ags_cycle_phase", "AGS周期阶段(1进水2曝气3沉淀4滗水)", "阶段", 1, 4, 60, "state", "AGS"),
				p("wwtp_unit", "svi", "污泥容积指数SVI", "mL/g", 20, 220, 60, "process", "AGS"),
				p("wwtp_unit", "sv30", "30分钟沉降比SV30", "%", 5, 80, 60, "process", "AGS"),
			},
		},
		{
			Key: "wwtp_meter", Name: "污水厂能耗药耗计量", Protocol: "modbus", Category: "wwtp",
			DefaultSampleSec: 300, DefaultDeviceCount: 8,
			Properties: []PropertySpec{
				p("wwtp_meter", "power_blower", "鼓风分项电量", "kWh", 0, 50000, 300, "power"),
				p("wwtp_meter", "power_lift", "提升分项电量", "kWh", 0, 30000, 300, "power"),
				p("wwtp_meter", "power_dewater", "脱水分项电量", "kWh", 0, 10000, 300, "power"),
				p("wwtp_meter", "power_dose", "加药分项电量", "kWh", 0, 8000, 300, "power"),
				p("wwtp_meter", "pac_flow", "PAC投加流量", "L/h", 0, 500, 60, "flow"),
				p("wwtp_meter", "carbon_flow", "碳源投加流量", "L/h", 0, 800, 60, "flow"),
				p("wwtp_meter", "pam_flow", "PAM投加流量", "L/h", 0, 300, 60, "flow"),
				p("wwtp_meter", "naclo_flow", "次氯酸钠投加流量", "L/h", 0, 500, 60, "flow"),
				p("wwtp_meter", "blower_air_flow", "鼓风机总风量", "Nm³/h", 0, 40000, 60, "flow"),
				p("wwtp_meter", "blower_out_pressure", "鼓风机出口压力", "kPa", 0, 120, 60, "pressure"),
			},
		},
		{
			Key: "pump_rtu", Name: "排水泵站RTU", Protocol: "iec104", Category: "drainage",
			DefaultSampleSec: 30, DefaultDeviceCount: 180,
			Properties: []PropertySpec{
				p("pump_rtu", "forebay_level", "前池液位", "m", 0, 8, 30, "level"),
				p("pump_rtu", "pump_run_count", "运行泵台数", "台", 0, 8, 30, "state"),
				p("pump_rtu", "pump_status", "泵组运行状态", "0/1", 0, 1, 30, "state"),
				p("pump_rtu", "pump_current", "运行电流", "A", 0, 300, 30, "elec"),
				p("pump_rtu", "pump_freq", "变频器频率", "Hz", 0, 50, 30, "elec"),
				p("pump_rtu", "out_flow", "出水流量", "m³/h", 0, 12000, 30, "flow"),
				p("pump_rtu", "gate_open", "闸门开度", "%", 0, 100, 30, "valve"),
				p("pump_rtu", "run_mode", "运行模式(1经济2暴雨3联调4断网5本地)", "枚举", 1, 5, 60, "state"),
				p("pump_rtu", "power_kwh", "泵站电量", "kWh", 0, 20000, 300, "power"),
				p("pump_rtu", "room_temp", "站内温度", "℃", -10, 55, 60, "env"),
				p("pump_rtu", "room_humidity", "站内湿度", "%RH", 10, 100, 60, "env"),
				p("pump_rtu", "smoke_alarm", "烟感告警", "0/1", 0, 1, 60, "alarm"),
				p("pump_rtu", "flood_alarm", "水淹告警", "0/1", 0, 1, 60, "alarm"),
				p("pump_rtu", "fan_status", "轴流风机状态", "0/1", 0, 1, 60, "state"),
			},
		},
		{
			Key: "storage_tank", Name: "调蓄池自控站", Protocol: "iec104", Category: "drainage",
			DefaultSampleSec: 60, DefaultDeviceCount: 13,
			Properties: []PropertySpec{
				p("storage_tank", "level", "调蓄池液位", "m", 0, 10, 60, "level"),
				p("storage_tank", "in_flow", "进水流量", "m³/h", 0, 15000, 60, "flow"),
				p("storage_tank", "out_flow", "放空流量", "m³/h", 0, 10000, 60, "flow"),
				p("storage_tank", "flush_status", "冲洗状态", "0/1", 0, 1, 60, "state"),
				p("storage_tank", "drain_status", "放空状态", "0/1", 0, 1, 60, "state"),
				p("storage_tank", "volume_m3", "当前蓄水量", "m³", 0, 50000, 60, "volume"),
			},
		},
		{
			Key: "cso_well", Name: "合流制截流井与溢流口", Protocol: "mqtt", Category: "drainage",
			DefaultSampleSec: 30, DefaultDeviceCount: 42,
			Properties: []PropertySpec{
				p("cso_well", "level", "截流井液位", "m", 0, 6, 30, "level"),
				p("cso_well", "intercept_gate_open", "截流闸开度", "%", 0, 100, 30, "valve"),
				p("cso_well", "overflow_status", "溢流状态", "0/1", 0, 1, 30, "state"),
				p("cso_well", "overflow_flow", "溢流流量", "m³/h", 0, 10000, 30, "flow"),
			},
		},
		{
			Key: "manhole_level", Name: "管网检查井液位计", Protocol: "mqtt", Category: "drainage",
			BatteryPowered: true, DefaultSampleSec: 60, DefaultDeviceCount: 220,
			Properties: []PropertySpec{
				p("manhole_level", "level", "检查井水深", "m", 0, 5, 60, "level"),
				p("manhole_level", "fullness", "管段充满度", "无量纲", 0, 1.2, 60, "level"),
			},
		},
		{
			Key: "manhole_flow", Name: "管网流量流速仪(含雷达)", Protocol: "mqtt", Category: "drainage",
			BatteryPowered: true, DefaultSampleSec: 30, DefaultDeviceCount: 140,
			Properties: []PropertySpec{
				p("manhole_flow", "level", "管道液位", "m", 0, 5, 30, "level"),
				p("manhole_flow", "velocity", "多普勒流速", "m/s", 0, 5, 30, "flow"),
				p("manhole_flow", "radar_velocity", "雷达表面流速", "m/s", 0, 5, 30, "flow"),
				p("manhole_flow", "flow", "瞬时流量", "m³/h", 0, 8000, 30, "flow"),
			},
		},
		{
			Key: "manhole_quality", Name: "管网水质监测节点", Protocol: "mqtt", Category: "drainage",
			DefaultSampleSec: 60, DefaultDeviceCount: 120,
			Properties: []PropertySpec{
				p("manhole_quality", "cod", "管网COD", "mg/L", 0, 1500, 60, "quality"),
				p("manhole_quality", "nh3", "管网氨氮", "mg/L", 0, 150, 60, "quality"),
				p("manhole_quality", "conductivity", "电导率", "uS/cm", 0, 10000, 60, "quality"),
				p("manhole_quality", "ph", "pH", "无量纲", 3, 12, 60, "quality"),
				p("manhole_quality", "do", "溶解氧", "mg/L", 0, 15, 60, "quality"),
				p("manhole_quality", "turbidity", "浊度", "NTU", 0, 1000, 60, "quality"),
				p("manhole_quality", "orp", "氧化还原电位ORP", "mV", -500, 600, 60, "quality"),
				p("manhole_quality", "tss", "悬浮物TSS", "mg/L", 0, 1200, 60, "quality"),
				p("manhole_quality", "tn", "总氮TN", "mg/L", 0, 180, 60, "quality"),
				p("manhole_quality", "tp", "总磷TP", "mg/L", 0, 30, 60, "quality"),
			},
		},
		{
			Key: "manhole_cover", Name: "智能井盖位移满溢终端", Protocol: "mqtt", Category: "drainage",
			BatteryPowered: true, DefaultSampleSec: 60, DefaultDeviceCount: 180,
			Properties: []PropertySpec{
				p("manhole_cover", "displacement", "井盖位移角", "°", 0, 90, 60, "state"),
				p("manhole_cover", "overflow_alarm", "井盖满溢告警", "0/1", 0, 1, 60, "alarm"),
			},
		},
		{
			Key: "pipe_gas", Name: "管网有毒有害气体监测", Protocol: "mqtt", Category: "drainage",
			BatteryPowered: true, DefaultSampleSec: 60, DefaultDeviceCount: 80,
			Properties: []PropertySpec{
				p("pipe_gas", "h2s", "硫化氢H2S", "ppm", 0, 100, 60, "gas"),
				p("pipe_gas", "ch4", "甲烷CH4", "%LEL", 0, 100, 60, "gas"),
				p("pipe_gas", "co", "一氧化碳CO", "ppm", 0, 500, 60, "gas"),
				p("pipe_gas", "o2", "氧气O2", "%VOL", 0, 25, 60, "gas"),
				p("pipe_gas", "tvoc", "总挥发性有机物TVOC", "ppm", 0, 100, 60, "gas"),
			},
		},
		{
			Key: "outfall_monitor", Name: "入河排口监测终端", Protocol: "mqtt", Category: "drainage",
			DefaultSampleSec: 60, DefaultDeviceCount: 188,
			Properties: []PropertySpec{
				p("outfall_monitor", "flow", "排口流量", "m³/h", 0, 8000, 60, "flow"),
				p("outfall_monitor", "cod", "排口COD", "mg/L", 0, 500, 60, "quality"),
				p("outfall_monitor", "nh3", "排口氨氮", "mg/L", 0, 60, 60, "quality"),
				p("outfall_monitor", "tp", "排口总磷", "mg/L", 0, 10, 60, "quality"),
				p("outfall_monitor", "do", "排口溶解氧", "mg/L", 0, 15, 60, "quality"),
				p("outfall_monitor", "level", "排口液位", "m", 0, 5, 60, "level"),
				p("outfall_monitor", "conductivity", "排口电导率", "uS/cm", 0, 8000, 60, "quality"),
			},
		},
		{
			Key: "river_section", Name: "河道断面水质水位站", Protocol: "mqtt", Category: "drainage",
			DefaultSampleSec: 60, DefaultDeviceCount: 24,
			Properties: []PropertySpec{
				p("river_section", "do", "溶解氧DO", "mg/L", 0, 15, 60, "quality"),
				p("river_section", "cod", "COD", "mg/L", 0, 100, 60, "quality"),
				p("river_section", "nh3", "氨氮", "mg/L", 0, 20, 60, "quality"),
				p("river_section", "tp", "总磷", "mg/L", 0, 5, 60, "quality"),
				p("river_section", "transparency", "透明度", "cm", 0, 200, 60, "quality"),
				p("river_section", "orp", "氧化还原电位ORP", "mV", -400, 500, 60, "quality"),
				p("river_section", "level", "河道水位", "m", 0, 10, 60, "level"),
			},
		},
		{
			Key: "rain_gauge", Name: "自动雨量站", Protocol: "mqtt", Category: "flood",
			BatteryPowered: true, DefaultSampleSec: 300, DefaultDeviceCount: 46,
			Properties: []PropertySpec{
				p("rain_gauge", "rain_5m", "5分钟雨量", "mm", 0, 60, 300, "rain"),
				p("rain_gauge", "rain_1h", "1小时累计雨量", "mm", 0, 240, 300, "rain"),
				p("rain_gauge", "rain_24h", "24小时累计雨量", "mm", 0, 500, 300, "rain"),
				p("rain_gauge", "rain_intensity", "瞬时雨强", "mm/h", 0, 480, 300, "rain"),
			},
		},
		{
			Key: "waterlog", Name: "道路易涝积水监测站", Protocol: "mqtt", Category: "flood",
			BatteryPowered: true, DefaultSampleSec: 30, DefaultDeviceCount: 60,
			Properties: []PropertySpec{
				p("waterlog", "depth", "积水深度", "cm", 0, 300, 30, "level"),
				p("waterlog", "rising_rate", "水位涨率", "cm/min", -10, 20, 30, "level"),
			},
		},
		{
			Key: "household_outlet", Name: "重点排水户纳管监测", Protocol: "mqtt", Category: "drainage",
			DefaultSampleSec: 60, DefaultDeviceCount: 120,
			Properties: []PropertySpec{
				p("household_outlet", "cod", "排放口COD", "mg/L", 0, 2000, 60, "quality"),
				p("household_outlet", "nh3", "排放口氨氮", "mg/L", 0, 150, 60, "quality"),
				p("household_outlet", "flow", "排放口流量", "m³/h", 0, 500, 60, "flow"),
				p("household_outlet", "conductivity", "排放口电导率", "uS/cm", 0, 12000, 60, "quality"),
				p("household_outlet", "ph", "排放口pH", "无量纲", 2, 13, 60, "quality"),
			},
		},
		{
			Key: "rural_station", Name: "农村污水处理站", Protocol: "mqtt", Category: "rural",
			DefaultSampleSec: 60, DefaultDeviceCount: 120,
			Properties: []PropertySpec{
				p("rural_station", "heartbeat", "站点心跳", "0/1", 0, 1, 60, "heartbeat"),
				p("rural_station", "daily_power", "日电量", "kWh", 0, 500, 300, "power"),
				p("rural_station", "cod_out", "出水COD", "mg/L", 0, 200, 60, "quality"),
				p("rural_station", "nh3_out", "出水氨氮", "mg/L", 0, 30, 60, "quality"),
				p("rural_station", "tp_out", "出水总磷", "mg/L", 0, 5, 60, "quality"),
				p("rural_station", "flow", "处理流量", "m³/h", 0, 50, 60, "flow"),
			},
		},
		{
			Key: "supply_source", Name: "供水水源地在线站", Protocol: "mqtt", Category: "supply",
			DefaultSampleSec: 60, DefaultDeviceCount: 8,
			Properties: []PropertySpec{
				p("supply_source", "turbidity", "原水浊度", "NTU", 0, 200, 60, "quality"),
				p("supply_source", "residual_cl", "水源参考余氯", "mg/L", 0, 2, 60, "quality"),
				p("supply_source", "ph", "原水pH", "无量纲", 5.5, 9.5, 60, "quality"),
				p("supply_source", "water_temp", "原水水温", "℃", 0, 40, 60, "quality"),
				p("supply_source", "water_level", "取水口水位", "m", 0, 20, 60, "level"),
				p("supply_source", "intake_flow", "取水流量", "m³/h", 0, 30000, 60, "flow"),
			},
		},
		{
			Key: "supply_dma", Name: "供水DMA及大口径流量压力", Protocol: "mqtt", Category: "supply",
			BatteryPowered: true, DefaultSampleSec: 60, DefaultDeviceCount: 40,
			Properties: []PropertySpec{
				p("supply_dma", "in_flow", "DMA入口流量", "m³/h", 0, 3000, 60, "flow"),
				p("supply_dma", "pressure", "DMA入口压力", "MPa", 0, 1.2, 60, "pressure"),
				p("supply_dma", "night_min_flow", "夜间参考流量", "m³/h", 0, 1000, 60, "flow"),
				p("supply_dma", "main_flow", "大口径干管流量", "m³/h", 0, 15000, 60, "flow"),
				p("supply_dma", "main_pressure", "大口径干管压力", "MPa", 0, 1.2, 60, "pressure"),
				p("supply_dma", "noise_db", "管网漏水噪声", "dB", 0, 100, 60, "acoustic"),
			},
		},
		{
			Key: "supply_quality", Name: "供水管网末梢水质点", Protocol: "mqtt", Category: "supply",
			DefaultSampleSec: 60, DefaultDeviceCount: 36,
			Properties: []PropertySpec{
				p("supply_quality", "residual_cl", "游离余氯", "mg/L", 0, 2, 60, "quality"),
				p("supply_quality", "turbidity", "管网浊度", "NTU", 0, 10, 60, "quality"),
				p("supply_quality", "ph", "管网pH", "无量纲", 6, 9, 60, "quality"),
				p("supply_quality", "water_temp", "管网水温", "℃", 0, 40, 60, "quality"),
			},
		},
		{
			Key: "supply_secondary", Name: "二次供水泵房水箱", Protocol: "modbus", Category: "supply",
			DefaultSampleSec: 60, DefaultDeviceCount: 32,
			Properties: []PropertySpec{
				p("supply_secondary", "tank_level", "二供水箱液位", "m", 0, 5, 60, "level"),
				p("supply_secondary", "residual_cl", "水箱余氯", "mg/L", 0, 2, 60, "quality"),
				p("supply_secondary", "turbidity", "水箱浊度", "NTU", 0, 10, 60, "quality"),
				p("supply_secondary", "out_pressure", "加压出水压力", "MPa", 0, 1.6, 60, "pressure"),
				p("supply_secondary", "pump_freq", "变频频率", "Hz", 0, 50, 60, "elec"),
				p("supply_secondary", "power_kwh", "二供泵房电量", "kWh", 0, 5000, 300, "power"),
			},
		},
		{
			Key: "supply_plant", Name: "自来水厂工艺与能耗", Protocol: "opcua", Category: "supply",
			DefaultSampleSec: 60, DefaultDeviceCount: 8,
			Properties: []PropertySpec{
				p("supply_plant", "sediment_turbidity", "沉淀池出水浊度", "NTU", 0, 15, 60, "quality"),
				p("supply_plant", "filter_head_loss", "滤池水头损失", "m", 0, 3.5, 60, "level"),
				p("supply_plant", "contact_time", "消毒接触时间", "min", 0, 120, 60, "process"),
				p("supply_plant", "clear_tank_level", "清水池液位", "m", 0, 6, 60, "level"),
				p("supply_plant", "delivery_pump_freq", "送水泵频率", "Hz", 0, 50, 60, "elec"),
				p("supply_plant", "out_flow", "出厂流量", "m³/h", 0, 30000, 60, "flow"),
				p("supply_plant", "out_pressure", "出厂压力", "MPa", 0, 1.2, 60, "pressure"),
				p("supply_plant", "power_intake", "取水分项电量", "kWh", 0, 30000, 300, "power"),
				p("supply_plant", "power_delivery", "送水分项电量", "kWh", 0, 50000, 300, "power"),
				p("supply_plant", "power_secondary", "二供分项电量", "kWh", 0, 20000, 300, "power"),
			},
		},
		{
			Key: "hydro_reservoir", Name: "水利水库水文站", Protocol: "iec104", Category: "hydro",
			DefaultSampleSec: 60, DefaultDeviceCount: 12,
			Properties: []PropertySpec{
				p("hydro_reservoir", "water_level", "库水位", "m", 0, 100, 60, "level"),
				p("hydro_reservoir", "in_flow", "入库流量", "m³/s", 0, 2000, 60, "flow"),
				p("hydro_reservoir", "out_flow", "出库流量", "m³/s", 0, 2000, 60, "flow"),
				p("hydro_reservoir", "eco_flow", "生态下泄流量", "m³/s", 0, 200, 60, "flow"),
			},
		},
		{
			Key: "hydro_gate", Name: "水利闸站测控终端", Protocol: "iec104", Category: "hydro",
			DefaultSampleSec: 60, DefaultDeviceCount: 18,
			Properties: []PropertySpec{
				p("hydro_gate", "gate_open", "闸门开度", "m", 0, 10, 60, "valve"),
				p("hydro_gate", "upper_level", "闸上内河水位", "m", 0, 20, 60, "level"),
				p("hydro_gate", "lower_level", "闸下外江水位", "m", 0, 20, 60, "level"),
				p("hydro_gate", "discharge_flow", "过闸流量", "m³/s", 0, 1500, 60, "flow"),
			},
		},
		{
			Key: "hydro_levee", Name: "堤防安全与渗压监测", Protocol: "mqtt", Category: "hydro",
			BatteryPowered: true, DefaultSampleSec: 60, DefaultDeviceCount: 24,
			Properties: []PropertySpec{
				p("hydro_levee", "water_level", "堤防水位", "m", 0, 20, 60, "level"),
				p("hydro_levee", "seepage_pressure", "渗压", "kPa", 0, 500, 60, "pressure"),
				p("hydro_levee", "displacement", "表面水平位移", "mm", -50, 50, 60, "displacement"),
				p("hydro_levee", "uplift_pressure", "扬压力", "kPa", 0, 400, 60, "pressure"),
			},
		},
		{
			Key: "video_status", Name: "视频监控通道状态", Protocol: "gb28181", Category: "video",
			DefaultSampleSec: 60, DefaultDeviceCount: 160,
			Properties: []PropertySpec{
				p("video_status", "channel_online", "通道在线状态", "0/1", 0, 1, 60, "state"),
				p("video_status", "heartbeat", "SIP目录心跳", "0/1", 0, 1, 60, "heartbeat"),
			},
		},
		{
			Key: "device_selfcheck", Name: "电池终端自检公共属性组", Protocol: "mqtt", Category: "common",
			BatteryPowered: true, DefaultSampleSec: 300, DefaultDeviceCount: 8,
			Properties: []PropertySpec{
				p("device_selfcheck", "batt_v", "电池电压", "V", 3, 4.3, 300, "selfcheck"),
				p("device_selfcheck", "tilt", "安装倾角", "°", 0, 30, 300, "selfcheck"),
				p("device_selfcheck", "water_in", "壳体进水告警", "0/1", 0, 1, 300, "selfcheck"),
				p("device_selfcheck", "case_temp", "壳内温度", "℃", -20, 70, 300, "selfcheck"),
				p("device_selfcheck", "case_hum", "壳内湿度", "%", 0, 95, 300, "selfcheck"),
			},
		},
		{
			Key: "wq_chem", Name: "化学法在线水质仪", Protocol: "http", Category: "wq",
			DefaultSampleSec: 300, DefaultDeviceCount: 16,
			Properties: []PropertySpec{
				p("wq_chem", "cod", "化学法COD", "mg/L", 0, 500, 300, "quality"),
				p("wq_chem", "nh3", "化学法氨氮", "mg/L", 0, 50, 300, "quality"),
				p("wq_chem", "tn", "化学法总氮", "mg/L", 0, 80, 300, "quality"),
				p("wq_chem", "tp", "化学法总磷", "mg/L", 0, 15, 300, "quality"),
				p("wq_chem", "drift_pct", "零点漂移", "%", -10, 10, 300, "diag"),
				p("wq_chem", "maint_flag", "消解清洗周期标记", "0/1", 0, 1, 300, "state"),
			},
		},
		{
			Key: "wq_electrode", Name: "电极法在线水质仪", Protocol: "mqtt", Category: "wq",
			DefaultSampleSec: 60, DefaultDeviceCount: 24,
			Properties: []PropertySpec{
				p("wq_electrode", "ph", "电极法pH", "无量纲", 2, 12, 60, "quality"),
				p("wq_electrode", "do", "荧光法溶解氧", "mg/L", 0, 20, 60, "quality"),
				p("wq_electrode", "conductivity", "电导率", "uS/cm", 0, 10000, 60, "quality"),
				p("wq_electrode", "turbidity", "散射浊度", "NTU", 0, 1000, 60, "quality"),
				p("wq_electrode", "orp", "ORP", "mV", -500, 600, 60, "quality"),
				p("wq_electrode", "cod_uv", "UV法COD", "mg/L", 0, 500, 60, "quality"),
				p("wq_electrode", "nh3_ise", "离子选择电极氨氮", "mg/L", 0, 60, 60, "quality"),
				p("wq_electrode", "drift_pct", "电极漂移", "%", -15, 15, 60, "diag"),
				p("wq_electrode", "maint_flag", "电极擦洗标记", "0/1", 0, 1, 60, "state"),
			},
		},
		{
			Key: "device_vib", Name: "主设备温振多测点传感器", Protocol: "modbus", Category: "equip",
			DefaultSampleSec: 60, DefaultDeviceCount: 48,
			Properties: []PropertySpec{
				p("device_vib", "vib_drive_x", "驱动端X向振动烈度", "mm/s", 0, 25, 60, "vibration"),
				p("device_vib", "vib_drive_y", "驱动端Y向振动烈度", "mm/s", 0, 25, 60, "vibration"),
				p("device_vib", "vib_nondrive_x", "非驱动端X向振动烈度", "mm/s", 0, 25, 60, "vibration"),
				p("device_vib", "vib_nondrive_y", "非驱动端Y向振动烈度", "mm/s", 0, 25, 60, "vibration"),
				p("device_vib", "temp_bearing_de", "驱动端轴承温度", "℃", 0, 110, 60, "temperature"),
				p("device_vib", "temp_bearing_nde", "非驱动端轴承温度", "℃", 0, 110, 60, "temperature"),
				p("device_vib", "temp_winding", "电机绕组温度", "℃", 0, 140, 60, "temperature"),
				p("device_vib", "current", "主电机相电流", "A", 0, 500, 60, "elec"),
			},
		},
	}
}

// IsBatteryProduct 判断指定产品是否为电池供电终端（用于合并 X15 自检属性组）
func IsBatteryProduct(productKey string) bool {
	switch productKey {
	case "manhole_level", "manhole_flow", "manhole_cover", "pipe_gas",
		"rain_gauge", "waterlog", "supply_dma", "hydro_levee", "device_selfcheck":
		return true
	default:
		return false
	}
}

// MergeBatterySelfCheck 将 device_selfcheck 公共属性组按 code 去重后合入电池供电终端
func MergeBatterySelfCheck(props []PropertySpec, selfCheck []PropertySpec) []PropertySpec {
	if len(selfCheck) == 0 {
		return props
	}
	seen := make(map[string]struct{}, len(props))
	out := make([]PropertySpec, 0, len(props)+len(selfCheck))
	for _, prop := range props {
		seen[prop.Code] = struct{}{}
		out = append(out, prop)
	}
	for _, sc := range selfCheck {
		if _, exists := seen[sc.Code]; exists {
			continue
		}
		sc.ProductKey = ""
		out = append(out, sc)
	}
	return out
}

// FilterPropertiesForDevice 根据设备的厂站工艺过滤属性（保留通用属性及匹配工艺的专用属性）
func FilterPropertiesForDevice(props []PropertySpec, plantProcess string) []PropertySpec {
	out := make([]PropertySpec, 0, len(props))
	proc := strings.ToUpper(strings.TrimSpace(plantProcess))
	for _, prop := range props {
		if len(prop.Processes) == 0 {
			out = append(out, prop)
			continue
		}
		if proc == "" {
			continue
		}
		for _, allowed := range prop.Processes {
			if strings.EqualFold(allowed, proc) {
				out = append(out, prop)
				break
			}
		}
	}
	return out
}

// BuildFallbackSnapshot 生成离线/无 iot_* 表时的完整默认物模型与模拟设备快照
func BuildFallbackSnapshot(plants []PlantInfo, scale float64, maxDevices int, rng *rand.Rand) Snapshot {
	if len(plants) == 0 {
		plants = DefaultPlants
	}
	if rng == nil {
		rng = rand.New(rand.NewSource(20261210))
	}

	catalog := DefaultCatalog()
	products := make(map[string]ProductSpec, len(catalog))
	propsByProd := make(map[string][]PropertySpec, len(catalog))
	var selfCheckProps []PropertySpec
	for _, prod := range catalog {
		products[prod.Key] = prod
		if prod.Key == "device_selfcheck" {
			selfCheckProps = prod.Properties
		}
	}
	for _, prod := range catalog {
		if prod.BatteryPowered && prod.Key != "device_selfcheck" {
			propsByProd[prod.Key] = MergeBatterySelfCheck(prod.Properties, selfCheckProps)
		} else {
			cp := make([]PropertySpec, len(prod.Properties))
			copy(cp, prod.Properties)
			propsByProd[prod.Key] = cp
		}
	}

	var devices []SimDevice
	for _, prod := range catalog {
		count := prod.DefaultDeviceCount
		if count <= 0 {
			count = 1
		}
		// 厂级产品（wwtp_inout / wwtp_unit / wwtp_meter / supply_plant）与厂站一一对应
		if prod.Key == "wwtp_inout" || prod.Key == "wwtp_unit" || prod.Key == "wwtp_meter" {
			for idx, pl := range plants {
				devices = append(devices, SimDevice{
					IOTCode:        fmt.Sprintf("%s-%s-%03d", prod.Key, pl.Code, idx+1),
					ProductKey:     prod.Key,
					PlantID:        pl.ID,
					PlantCode:      fmt.Sprintf("P%02d", pl.ID), // 与后端 iotPlantCode 一致
					PlantProcess:   pl.Process,
					PlantCapacity:  pl.Capacity,
					TargetType:     "plant",
					TargetID:       pl.ID,
					Lng:            120.55 + rng.Float64()*0.25,
					Lat:            31.15 + rng.Float64()*0.25,
					BatteryPowered: prod.BatteryPowered,
				})
			}
			continue
		}

		for i := 0; i < count; i++ {
			pl := plants[i%len(plants)]
			targetType := prod.Category
			meta := map[string]string(nil)
			if prod.Key == "outfall_monitor" {
				if i >= 128 {
					targetType = "outfall_rain"
					meta = map[string]string{"outfall_kind": "rain"}
				} else if i%12 == 0 {
					targetType = "outfall_dry_mix"
					meta = map[string]string{"outfall_kind": "dry_mix"}
				} else {
					targetType = "outfall_cso"
					meta = map[string]string{"outfall_kind": "cso"}
				}
			}
			devices = append(devices, SimDevice{
				IOTCode:        fmt.Sprintf("%s-%04d", prod.Key, i+1),
				ProductKey:     prod.Key,
				PlantID:        pl.ID,
				PlantCode:      fmt.Sprintf("P%02d", pl.ID), // 与后端 iotPlantCode 一致
				PlantProcess:   pl.Process,
				PlantCapacity:  pl.Capacity,
				TargetType:     targetType,
				TargetID:       uint(i + 1),
				Lng:            120.52 + rng.Float64()*0.28,
				Lat:            31.12 + rng.Float64()*0.30,
				BatteryPowered: prod.BatteryPowered,
				Meta:           meta,
			})
		}
	}

	devices = ApplyDeviceScale(devices, scale, maxDevices)
	return Snapshot{
		Source:         "fallback",
		Products:       products,
		PropsByProduct: propsByProd,
		Devices:        devices,
		Adapters:       DefaultAdapters(),
	}
}

// ApplyDeviceScale 按比例与上限缩减模拟设备规模，同时保证每个产品类至少保留 1 台设备
func ApplyDeviceScale(devices []SimDevice, scale float64, maxDevices int) []SimDevice {
	if len(devices) == 0 {
		return nil
	}
	if scale <= 0 || scale > 1.0 {
		scale = 1.0
	}
	if scale >= 1.0 && (maxDevices <= 0 || len(devices) <= maxDevices) {
		out := make([]SimDevice, len(devices))
		copy(out, devices)
		return out
	}

	// 先按 ProductKey 分组，保持产品顺序确定性
	byProd := make(map[string][]SimDevice)
	var keys []string
	for _, d := range devices {
		if _, ok := byProd[d.ProductKey]; !ok {
			keys = append(keys, d.ProductKey)
		}
		byProd[d.ProductKey] = append(byProd[d.ProductKey], d)
	}
	sort.Strings(keys)

	// 第一轮：按比例裁剪每个产品（至少留 1 台）
	scaled := make([]SimDevice, 0, len(devices))
	for _, k := range keys {
		list := byProd[k]
		keep := int(math.Round(float64(len(list)) * scale))
		if keep < 1 {
			keep = 1
		}
		if keep > len(list) {
			keep = len(list)
		}
		byProd[k] = list[:keep]
		scaled = append(scaled, list[:keep]...)
	}

	if maxDevices <= 0 || len(scaled) <= maxDevices {
		return scaled
	}

	// 第二轮：若仍超过 maxDevices，轮询抽取每类第 1 台后再按其余设备轮询填充
	out := make([]SimDevice, 0, maxDevices)
	pos := make(map[string]int, len(keys))
	for _, k := range keys {
		if len(byProd[k]) > 0 {
			out = append(out, byProd[k][0])
			pos[k] = 1
		}
	}
	if len(out) >= maxDevices {
		// maxDevices 小于产品数时仍必须覆盖全产品点类，避免丢失任何物模型产品
		return out
	}
	for len(out) < maxDevices {
		progressed := false
		for _, k := range keys {
			idx := pos[k]
			if idx < len(byProd[k]) {
				out = append(out, byProd[k][idx])
				pos[k] = idx + 1
				progressed = true
				if len(out) >= maxDevices {
					break
				}
			}
		}
		if !progressed {
			break
		}
	}
	return out
}
