package handler

import (
	"fmt"
	"strings"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

// iotSeed 幂等写入产品、属性、设备、绑定和适配器。已有唯一键的行跳过。
//
// 设备从库内对象生成，不造随机点。新增类（井下水质、井盖、管网气体、雨水口流量，
// 以及没有监测点可绑的断面、易涝、供水、水利、视频、截流井）会补监测点，编码以 IOT 开头，
// kind 固定为 iot，避免灌进排水总览按 level/quality/flow 的计数和液位占比。
// 监测点与设备读数同一目标只绑一次；厂级指标允许多个分项汇总。
//
// 挑选是确定性的：按 id 升序后取 i*n/want，气体避开已选水质井。
// 电池供电：井下、井盖、管网气体、雨量、易涝、排口、重点户、农污、噪声、堤防、断面。

type iotPropDef struct {
	Code, Name, Unit, Kind string
	Lo, Hi                 float64
	Sec                    int
}

type iotProdDef struct {
	Key, Name, Proto, Cat string
	Props                 []iotPropDef
}

func pd(code, name, unit, kind string, lo, hi float64, sec int) iotPropDef {
	return iotPropDef{code, name, unit, kind, lo, hi, sec}
}

func iotCatalog() []iotProdDef {
	wq60 := func(code, name, unit string, lo, hi float64) iotPropDef {
		return pd(code, name, unit, "analog", lo, hi, 60)
	}
	return []iotProdDef{
		{Key: "wwtp_inout", Name: "污水厂进出水", Proto: "opcua", Cat: "wwtp", Props: []iotPropDef{
			pd("flow_in", "进水流量", "m³/h", "analog", 0, 50000, 60),
			pd("flow_out", "出水流量", "m³/h", "analog", 0, 50000, 60),
			wq60("cod_in", "进水COD", "mg/L", 0, 2000), wq60("cod_out", "出水COD", "mg/L", 0, 200),
			wq60("nh3_in", "进水氨氮", "mg/L", 0, 100), wq60("nh3_out", "出水氨氮", "mg/L", 0, 20),
			wq60("tn_in", "进水总氮", "mg/L", 0, 150), wq60("tn_out", "出水总氮", "mg/L", 0, 40),
			wq60("tp_in", "进水总磷", "mg/L", 0, 30), wq60("tp_out", "出水总磷", "mg/L", 0, 5),
			wq60("ss_in", "进水SS", "mg/L", 0, 2000), wq60("ss_out", "出水SS", "mg/L", 0, 100),
			wq60("ph_in", "进水pH", "", 0, 14), wq60("ph_out", "出水pH", "", 0, 14),
			wq60("bod_in", "进水BOD", "mg/L", 0, 1000), wq60("bod_out", "出水BOD", "mg/L", 0, 100),
		}},
		{Key: "wwtp_unit", Name: "污水厂过程单元", Proto: "opcua", Cat: "wwtp", Props: []iotPropDef{
			wq60("do", "溶解氧", "mg/L", 0, 12), wq60("orp", "ORP", "mV", -500, 500),
			wq60("mlss", "MLSS", "mg/L", 0, 20000), wq60("no3n", "硝氮", "mg/L", 0, 50),
			pd("ras_flow", "回流流量", "m³/h", "analog", 0, 20000, 30),
			pd("was_flow", "剩余污泥流量", "m³/h", "analog", 0, 2000, 30),
			wq60("sludge_level", "泥位", "m", 0, 8), wq60("ph", "pH", "", 0, 14), wq60("po4", "正磷酸盐", "mg/L", 0, 20),
			pd("air_flow", "空气流量", "m³/h", "analog", 0, 100000, 30),
			wq60("air_press", "空气压力", "kPa", 0, 200), wq60("valve_open", "调节阀开度", "%", 0, 100),
			wq60("ss_out", "出水SS", "mg/L", 0, 200),
			pd("sludge_tank_level", "储泥池液位", "m", "analog", 0, 8, 60),
			pd("sludge_valve", "排泥阀", "", "state", 0, 1, 60),
			wq60("tmp", "跨膜压差", "kPa", -80, 80), pd("flux", "膜通量", "L/m²·h", "analog", 0, 50, 60),
			pd("cycle_stage", "AGS周期阶段", "", "state", 0, 6, 60), wq60("svi", "SVI", "mL/g", 0, 300),
			wq60("cl", "余氯", "mg/L", 0, 5), wq60("uv", "紫外强度", "mW/cm²", 0, 50),
			pd("naclo_flow", "次氯酸钠流量", "L/h", "analog", 0, 500, 60),
			wq60("h2s", "硫化氢", "ppm", 0, 50), wq60("nh3", "氨气", "ppm", 0, 50),
			pd("reuse_flow", "再生水流量", "m³/h", "analog", 0, 5000, 60),
			pd("level", "液位", "m", "analog", 0, 15, 60), pd("flow", "流量", "m³/h", "analog", 0, 30000, 30),
		}},
		{Key: "wwtp_meter", Name: "污水厂分项计量", Proto: "opcua", Cat: "wwtp", Props: []iotPropDef{
			pd("power_blow", "鼓风电量", "kWh", "accum", 0, 100000, 300),
			pd("power_lift", "提升电量", "kWh", "accum", 0, 100000, 300),
			pd("power_dewater", "脱水电量", "kWh", "accum", 0, 100000, 300),
			pd("power_dose", "加药电量", "kWh", "accum", 0, 100000, 300),
			pd("flow_pac", "PAC区间投加", "kg", "accum", 0, 5000, 300),
			pd("flow_carbon", "碳源区间投加", "kg", "accum", 0, 5000, 300),
			pd("flow_pam", "PAM区间投加", "kg", "accum", 0, 2000, 300),
			pd("flow_naclo", "次氯酸钠区间投加", "kg", "accum", 0, 2000, 300),
			pd("air_flow", "风机风量", "m³/h", "analog", 0, 100000, 60),
			wq60("air_press", "风机出口压力", "kPa", 0, 200),
		}},
		{Key: "pump_rtu", Name: "泵站RTU", Proto: "modbus", Cat: "drainage", Props: []iotPropDef{
			pd("forebay_level", "前池液位", "m", "analog", 0, 15, 60),
			pd("pump_run", "泵组运行", "", "state", 0, 1, 60),
			wq60("current", "电流", "A", 0, 800), wq60("freq", "频率", "Hz", 0, 60),
			pd("out_flow", "出水流量", "m³/h", "analog", 0, 30000, 30),
			wq60("gate_open", "闸门开度", "%", 0, 100),
			pd("run_mode", "运行模式", "", "state", 0, 4, 60),
			wq60("room_temp", "站内温度", "℃", -10, 60), wq60("room_hum", "站内湿度", "%", 0, 100),
			pd("smoke", "烟感", "", "state", 0, 1, 60), pd("flood", "水淹", "", "state", 0, 1, 60),
			pd("fan_state", "风机状态", "", "state", 0, 1, 60),
		}},
		{Key: "storage_tank", Name: "调蓄池", Proto: "modbus", Cat: "drainage", Props: []iotPropDef{
			pd("level", "液位", "m", "analog", 0, 15, 60),
			pd("flow_in", "进水流量", "m³/h", "analog", 0, 20000, 30),
			pd("flow_out", "出水流量", "m³/h", "analog", 0, 20000, 30),
			pd("flush", "冲洗", "", "state", 0, 1, 60), pd("drain", "放空", "", "state", 0, 1, 60),
		}},
		{Key: "cso_well", Name: "截流井", Proto: "modbus", Cat: "drainage", Props: []iotPropDef{
			pd("level", "液位", "m", "analog", 0, 10, 60), wq60("gate_open", "截流闸开度", "%", 0, 100),
			pd("overflow", "溢流状态", "", "state", 0, 1, 60),
			pd("overflow_flow", "溢流流量", "m³/h", "analog", 0, 20000, 30),
		}},
		{Key: "manhole_level", Name: "窨井液位", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			pd("level", "液位", "m", "analog", 0, 20, 60),
		}},
		{Key: "manhole_flow", Name: "窨井流量", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			pd("flow", "流量", "m³/h", "analog", 0, 10000, 30),
			pd("velocity", "流速", "m/s", "analog", 0, 5, 30),
		}},
		{Key: "manhole_quality", Name: "窨井水质", Proto: "mqtt", Cat: "drainage", Props: iotMHQualityProps()},
		{Key: "manhole_cover", Name: "智能井盖", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			wq60("disp", "位移", "mm", 0, 200), pd("full", "满溢", "", "state", 0, 1, 60),
		}},
		{Key: "pipe_gas", Name: "管网气体", Proto: "mqtt", Cat: "drainage", Props: iotGasProps()},
		{Key: "outfall_monitor", Name: "排口监测", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			pd("flow", "流量", "m³/h", "analog", 0, 20000, 30),
			wq60("cod", "COD", "mg/L", 0, 1000), wq60("nh3", "氨氮", "mg/L", 0, 100),
			wq60("tp", "总磷", "mg/L", 0, 20), wq60("do", "溶解氧", "mg/L", 0, 20),
			pd("level", "水位", "m", "analog", 0, 10, 60),
		}},
		{Key: "river_section", Name: "河道断面", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			wq60("do", "溶解氧", "mg/L", 0, 20), wq60("cod", "COD", "mg/L", 0, 200),
			wq60("nh3", "氨氮", "mg/L", 0, 20), wq60("tp", "总磷", "mg/L", 0, 5),
			wq60("trans", "透明度", "m", 0, 5), wq60("orp", "ORP", "mV", -500, 500),
			pd("level", "水位", "m", "analog", 0, 15, 60),
		}},
		{Key: "rain_gauge", Name: "雨量计", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			pd("rain", "5分钟雨量", "mm", "rain", 0, 200, 300),
		}},
		{Key: "waterlog", Name: "易涝点", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			pd("depth", "积水深度", "cm", "analog", 0, 200, 60),
		}},
		{Key: "household_outlet", Name: "重点户排口", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			wq60("cod", "COD", "mg/L", 0, 2000), wq60("nh3", "氨氮", "mg/L", 0, 200),
			pd("flow", "流量", "m³/h", "analog", 0, 500, 30),
		}},
		{Key: "rural_station", Name: "农污站", Proto: "mqtt", Cat: "drainage", Props: []iotPropDef{
			pd("heartbeat", "心跳", "", "state", 0, 1, 60),
			pd("energy", "区间电量", "kWh", "accum", 0, 10000, 300),
			wq60("cod", "出水COD", "mg/L", 0, 500), wq60("nh3", "出水氨氮", "mg/L", 0, 100),
			wq60("tp", "出水总磷", "mg/L", 0, 20),
		}},
		{Key: "supply_dma", Name: "DMA入口", Proto: "mqtt", Cat: "supply", Props: iotFlowPress()},
		{Key: "supply_trunk", Name: "大口径管段", Proto: "mqtt", Cat: "supply", Props: iotFlowPress()},
		{Key: "supply_quality", Name: "供水管网水质", Proto: "mqtt", Cat: "supply", Props: []iotPropDef{
			wq60("cl", "余氯", "mg/L", 0, 5), wq60("turb", "浊度", "NTU", 0, 20),
		}},
		{Key: "supply_tank", Name: "二供水箱", Proto: "mqtt", Cat: "supply", Props: []iotPropDef{
			wq60("level", "水箱液位", "%", 0, 100), wq60("cl", "余氯", "mg/L", 0, 5),
		}},
		{Key: "supply_process", Name: "水厂过程", Proto: "mqtt", Cat: "supply", Props: []iotPropDef{
			wq60("sed_turb", "沉淀池浊度", "NTU", 0, 50), wq60("headloss", "滤池水头损失", "m", 0, 5),
			wq60("contact_min", "消毒接触时间", "min", 0, 180), wq60("clear_level", "清水池液位", "m", 0, 8),
			wq60("pump_freq", "送水泵频率", "Hz", 0, 60),
		}},
		{Key: "supply_source", Name: "水源在线", Proto: "mqtt", Cat: "supply", Props: []iotPropDef{
			wq60("turb", "浊度", "NTU", 0, 200), wq60("cl", "余氯", "mg/L", 0, 5),
			wq60("ph", "pH", "", 0, 14), wq60("temp", "水温", "℃", 0, 40),
		}},
		{Key: "supply_noise", Name: "噪声记录仪", Proto: "mqtt", Cat: "supply", Props: []iotPropDef{
			wq60("noise", "噪声", "dB", 0, 140),
		}},
		{Key: "supply_power", Name: "供水分项电表", Proto: "mqtt", Cat: "supply", Props: []iotPropDef{
			pd("kwh", "区间电量", "kWh", "accum", 0, 100000, 300),
		}},
		{Key: "hydro_reservoir", Name: "水库", Proto: "iec104", Cat: "hydro", Props: []iotPropDef{
			pd("level", "水位", "m", "analog", 0, 80, 60),
			pd("inflow", "入库流量", "m³/s", "analog", 0, 500, 60),
			pd("outflow", "出库流量", "m³/s", "analog", 0, 500, 60),
		}},
		{Key: "hydro_gate", Name: "闸站", Proto: "iec104", Cat: "hydro", Props: []iotPropDef{
			wq60("opening", "闸门开度", "%", 0, 100), pd("flow", "流量", "m³/s", "analog", 0, 200, 60),
		}},
		{Key: "hydro_levee", Name: "堤防", Proto: "iec104", Cat: "hydro", Props: []iotPropDef{
			pd("level", "水位", "m", "analog", 0, 20, 60), wq60("seep", "渗压", "kPa", 0, 500),
			wq60("disp", "位移", "mm", 0, 200),
		}},
		{Key: "video_status", Name: "视频通道", Proto: "gb28181", Cat: "video", Props: []iotPropDef{
			pd("online", "通道在线", "", "state", 0, 1, 60),
		}},
		{Key: "device_selfcheck", Name: "设备自检", Proto: "mqtt", Cat: "common", Props: []iotPropDef{
			// 量程与 ext_iot_quality.go 的自检故障判定一致。
			pd("batt_v", "电池电压", "V", "analog", 3, 4.3, 60),
			pd("tilt", "姿态倾角", "°", "analog", 0, 30, 60),
			pd("water_in", "进水", "", "state", 0, 1, 60),
			pd("case_temp", "壳内温度", "℃", "analog", -20, 70, 60),
			pd("case_hum", "壳内湿度", "%", "analog", 0, 95, 60),
		}},
		{Key: "wq_chem", Name: "化学法水质仪", Proto: "opcua", Cat: "wwtp", Props: []iotPropDef{
			// 化学法量程宽、周期与电极法不同（电极法见 wq_electrode）。
			wq60("cod", "COD", "mg/L", 0, 5000), wq60("nh3", "氨氮", "mg/L", 0, 500),
			wq60("tn", "总氮", "mg/L", 0, 500), wq60("tp", "总磷", "mg/L", 0, 50),
			wq60("tss", "TSS", "mg/L", 0, 5000), wq60("no3n", "硝氮", "mg/L", 0, 200),
		}},
		{Key: "wq_electrode", Name: "电极法水质仪", Proto: "opcua", Cat: "wwtp", Props: []iotPropDef{
			wq60("ph", "pH", "", 0, 14), wq60("do", "溶解氧", "mg/L", 0, 20),
			wq60("orp", "ORP", "mV", -2000, 2000), wq60("cond", "电导率", "uS/cm", 0, 5000),
			wq60("turb", "浊度", "NTU", 0, 100), wq60("cl", "余氯", "mg/L", 0, 5),
			wq60("temp", "温度", "℃", 0, 40), wq60("uvt", "UVT", "%", 0, 100),
		}},
		{Key: "device_vib", Name: "主设备振动温度", Proto: "opcua", Cat: "wwtp", Props: []iotPropDef{
			wq60("vib_de", "驱动端振动", "mm/s", 0, 20), wq60("temp_de", "驱动端温度", "℃", 0, 120),
			wq60("vib_nde", "非驱动端振动", "mm/s", 0, 20), wq60("temp_nde", "非驱动端温度", "℃", 0, 120),
		}},
	}
}

func iotMHQualityProps() []iotPropDef {
	wq := func(code, name, unit string, lo, hi float64) iotPropDef {
		return pd(code, name, unit, "analog", lo, hi, 60)
	}
	return []iotPropDef{
		wq("cod", "COD", "mg/L", 0, 2000), wq("nh3", "氨氮", "mg/L", 0, 200),
		wq("cond", "电导率", "uS/cm", 0, 20000), wq("ph", "pH", "", 0, 14),
		wq("do", "溶解氧", "mg/L", 0, 20), wq("turb", "浊度", "NTU", 0, 4000),
		wq("orp", "ORP", "mV", -2000, 2000), wq("tss", "TSS", "mg/L", 0, 5000),
		wq("tn", "总氮", "mg/L", 0, 300), wq("tp", "总磷", "mg/L", 0, 50),
	}
}

func iotGasProps() []iotPropDef {
	wq := func(code, name, unit string, hi float64) iotPropDef {
		return pd(code, name, unit, "analog", 0, hi, 60)
	}
	return []iotPropDef{
		wq("h2s", "硫化氢", "ppm", 100), wq("ch4", "甲烷", "%LEL", 100),
		wq("co", "一氧化碳", "ppm", 500), wq("o2", "氧气", "%", 25), wq("tvoc", "TVOC", "ppm", 1000),
	}
}

func iotFlowPress() []iotPropDef {
	return []iotPropDef{
		pd("flow", "流量", "m³/h", "analog", 0, 8000, 60),
		pd("press", "压力", "MPa", "analog", 0, 1.6, 60),
	}
}

// iotPickIndex 在 n 个按固定顺序排列的对象里取 want 个下标。
// exclude 为 true 的下标跳过，改取其后第一个空位。n>=want 且排除项不多时返回 want 个。
func iotPickIndex(n, want int, exclude []bool) []int {
	if want <= 0 || n <= 0 {
		return nil
	}
	if want > n {
		want = n
	}
	out := make([]int, 0, want)
	used := make([]bool, n)
	take := func(i int) bool {
		if i < 0 || i >= n || used[i] || (exclude != nil && i < len(exclude) && exclude[i]) {
			return false
		}
		used[i] = true
		out = append(out, i)
		return true
	}
	for i := 0; i < want; i++ {
		idx := i * n / want
		if take(idx) {
			continue
		}
		found := false
		for d := 1; d < n; d++ {
			if take((idx + d) % n) {
				found = true
				break
			}
		}
		if !found {
			break
		}
	}
	return out
}

func iotLegacyPoint(code string) bool { return !strings.HasPrefix(code, "IOT") }

// iotSecret returns only the verifier; startup propagates provisioning failures.
func iotSecret(code string) string {
	credential, err := t29i3DeviceKey(code, true)
	if err != nil {
		return ""
	}
	verifier, _ := t29i3KeyVerifier(code, credential)
	return verifier
}

func iotClip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func iotReadingCode(prop string) string {
	switch prop {
	case "sludge_tank_level":
		return "sludge_lv"
	default:
		if len(prop) > 16 {
			return prop[:16]
		}
		return prop
	}
}

func iotCode(plant uint, kind string, id uint) string {
	return fmt.Sprintf("P%02d-%s-%d", plant, kind, id)
}

func iotPtCode(prefix string, id uint, suf string) string {
	return fmt.Sprintf("IOT%s%d%s", prefix, id, suf)
}

func devBind(prop string, id uint, code string) IotBind {
	return IotBind{PropCode: prop, Target: "device", TargetID: id, TargetCode: code, Agg: "last"}
}

func monBind(prop string, id uint, code string) IotBind {
	return IotBind{PropCode: prop, Target: "monitor", TargetID: id, TargetCode: code, Agg: "last"}
}

func metBind(prop, agg, metric string, plant uint) IotBind {
	return IotBind{PropCode: prop, Target: "metric", TargetID: plant, TargetCode: metric, Agg: agg}
}

type iotDevRow struct {
	ID, PlantID, UnitID, StationID uint
	Name, Category, StationType    string
}

type iotGear struct {
	Pumps, Valves, Cabs, Flows []iotDevRow
}

type iotRuralGear struct {
	Meter iotDevRow
	OK    bool
}

type iotPt struct {
	ID, PlantID, TargetID          uint
	Code, Name, Kind, Target, Unit string
	Limit, Lng, Lat                float64
}

type iotOrg struct {
	Lng, Lat float64
	Path     string
}

type iotAdpAcc struct {
	Plant, Points, Sample int
	Proto                 string
}

type iotSrc struct {
	orgs       map[uint]iotOrg
	units      []model.ProcessUnit
	byUnit     map[uint][]iotDevRow
	byPlant    map[uint][]iotDevRow
	station    map[uint]*iotGear
	rural      map[uint]*iotRuralGear
	vib        []iotDevRow
	manholes   []model.Manhole
	stations   []model.PumpStation
	outfalls   []model.Outfall
	mhLevel    []iotPt
	mhFlow     []iotPt
	pumpLevel  map[uint]iotPt
	gasPts     []iotPt
	outQual    map[uint][]iotPt
	hhQual     []iotPt
	rainPts    []iotPt
	water      []DrWaterlogPoint
	rivers     []DrRiverSection
	ruralSt    []model.RuralStation
	sources    []SupSource
	splants    []SupPlant
	dmas       []SupDma
	houses     []SupPumphouse
	qps        []SupQualityPoint
	reservoirs []HydReservoir
	gates      []HydGate
	levees     []HydLevee
	cams       []AICamera
	metrics    map[string]bool
}

type iotSeeder struct {
	db          *gorm.DB
	mp          map[string]uint
	want        map[string]model.MonitorPoint
	wantOrd     []string
	haveDev     map[string]bool
	queued      map[string]bool
	haveBind    map[string]bool
	queuedB     map[string]bool
	occ         map[string]string
	proto       map[string]string
	sampleSec   map[string]int
	metrics     map[string]bool
	orgs        map[uint]iotOrg
	adp         map[string]*iotAdpAcc
	insertDev   []IotDevice
	insertBind  []IotBind
	nDev, nBind map[string]int
	addedPts    int
	addedAdp    int
	skipOcc     int
	skipMetric  int
	mq, mc, pg  []model.Manhole
	flowOF      []model.Outfall
}

func newIotSeeder(h *H) *iotSeeder {
	return &iotSeeder{
		db: h.DB, mp: map[string]uint{}, want: map[string]model.MonitorPoint{},
		haveDev: map[string]bool{}, queued: map[string]bool{},
		haveBind: map[string]bool{}, queuedB: map[string]bool{}, occ: map[string]string{},
		proto: map[string]string{}, sampleSec: map[string]int{},
		adp: map[string]*iotAdpAcc{}, nDev: map[string]int{}, nBind: map[string]int{},
	}
}

func iotSeed(h *H) error {
	if h == nil || h.DB == nil {
		return fmt.Errorf("iot seed: 无数据库")
	}
	if _, err := t29i3KeyDir(true); err != nil {
		return err
	}
	s := newIotSeeder(h)
	if err := s.loadBase(); err != nil {
		return err
	}
	if err := s.ensureProducts(iotCatalog()); err != nil {
		return err
	}
	src, err := s.loadSrc()
	if err != nil {
		return err
	}
	s.metrics = src.metrics
	s.orgs = src.orgs
	s.prepare(src)
	s.planPoints(src)
	if err := s.flushPoints(); err != nil {
		return err
	}
	s.planDevices(src)
	if err := s.flushDevices(); err != nil {
		return err
	}
	if err := s.flushAdapters(); err != nil {
		return err
	}
	s.logDone()
	return nil
}
