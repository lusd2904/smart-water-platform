// 物理曲线与降雨响应信号引擎：避免纯随机抖动，沿用日变化与降雨水力耦合规律
package main

import (
	"hash/fnv"
	"math"
	"math/rand"
	"strings"
	"time"
)

// SignalEngine 根据设备物模型、时间日变化和降雨响应生成物理自洽的模拟值
type SignalEngine struct {
	cfg Config
}

// NewSignalEngine 构造信号引擎
func NewSignalEngine(cfg Config) *SignalEngine {
	return &SignalEngine{cfg: cfg}
}

// RainIntensity 计算指定时刻和设备站点的瞬时雨强 (mm/h)
// auto 模式下每天 14:00-18:00 产生一场平滑降雨峰，其余时间严格为 0，确保晴雨对比清晰
func (e *SignalEngine) RainIntensity(t time.Time, devHash uint32) float64 {
	spatial := 0.85 + float64(devHash%31)/100.0
	if e.cfg.RainOverrideMMH >= 0 {
		if e.cfg.RainOverrideMMH == 0 {
			return 0
		}
		return roundN(e.cfg.RainOverrideMMH*spatial, 2)
	}

	switch e.cfg.RainMode {
	case "dry":
		return 0
	case "rain":
		return roundN(8.0*spatial, 2)
	case "storm":
		return roundN(26.0*spatial, 2)
	default: // auto
		local := t.In(cstZone)
		hourFrac := float64(local.Hour()) + float64(local.Minute())/60.0 + float64(local.Second())/3600.0
		if hourFrac < 14.0 || hourFrac >= 18.0 {
			return 0
		}
		phase := (hourFrac - 14.0) / 4.0 // 0..1
		return roundN(14.0*math.Sin(math.Pi*phase)*spatial, 2)
	}
}

// AccumulatedRain6h 计算过去 6 小时递减加权累积降雨影响指标（与 seed/network.go 口径一致）
func (e *SignalEngine) AccumulatedRain6h(t time.Time, devHash uint32) float64 {
	acc := 0.0
	for h := 0; h < 6; h++ {
		weight := float64(6-h) / 6.0
		acc += e.RainIntensity(t.Add(-time.Duration(h)*time.Hour), devHash) * weight
	}
	return acc
}

// Rain24h 计算过去 24 小时累计降雨量 (mm)
func (e *SignalEngine) Rain24h(t time.Time, devHash uint32) float64 {
	total := 0.0
	for h := 0; h < 24; h++ {
		total += e.RainIntensity(t.Add(-time.Duration(h)*time.Hour), devHash)
	}
	return roundN(total, 2)
}

// GeneratePoints 为设备的一组同周期属性生成测点读数
func (e *SignalEngine) GeneratePoints(dev SimDevice, props []PropertySpec, t time.Time, rng *rand.Rand) []TelemetryPoint {
	pts := make([]TelemetryPoint, 0, len(props))
	for _, prop := range props {
		val := e.GenerateValue(dev, prop, t, rng)
		pts = append(pts, TelemetryPoint{
			Code:  prop.Code,
			Value: val,
		})
	}
	return pts
}

// GenerateValue 计算单个属性在时刻 t 的模拟数值，并严格钳位到 [RangeLo, RangeHi]
func (e *SignalEngine) GenerateValue(dev SimDevice, prop PropertySpec, t time.Time, rng *rand.Rand) float64 {
	if rng == nil {
		rng = rand.New(rand.NewSource(1))
	}
	h := hashDeviceCode(dev.IOTCode)
	devBias := 0.88 + float64(h%25)/100.0 // 0.88..1.12 确定性个体差异

	local := t.In(cstZone)
	diurSewage := diurnalSewageCurve(local)
	diurSupply := diurnalSupplyCurve(local)
	rain := e.RainIntensity(local, h)
	accRain := e.AccumulatedRain6h(local, h)

	capScale := 1.0
	if dev.PlantCapacity > 0 {
		capScale = dev.PlantCapacity / 10.0 // 以 10 万 m³/d 为基准缩放流量/电量
	}
	noise := func(amp float64) float64 {
		return rng.NormFloat64() * amp
	}

	var val float64
	handled := true

	switch dev.ProductKey {
	case "wwtp_inout":
		baseFlow := 4166.7 * capScale // 10万m³/d ≈ 4166.7 m³/h
		dilute := 1.0 / (1.0 + math.Min(0.45, accRain*0.015))
		switch prop.Code {
		case "inflow":
			val = baseFlow*diurSewage*(1+math.Min(0.55, accRain*0.02)) + noise(baseFlow*0.025)
		case "outflow":
			val = baseFlow*0.97*diurSewage*(1+math.Min(0.50, accRain*0.018)) + noise(baseFlow*0.02)
		case "cod_in":
			val = 320*devBias*diurSewage*dilute + noise(10)
		case "cod_out":
			val = (18.5+math.Min(6, accRain*0.18))*devBias*(0.95+0.08*diurSewage) + noise(1.2)
		case "nh3_in":
			val = 28*devBias*diurSewage*dilute + noise(1.2)
		case "nh3_out":
			val = 0.55*devBias*(0.92+0.12*diurSewage) + noise(0.08)
		case "tn_in":
			val = 38*devBias*diurSewage*dilute + noise(1.5)
		case "tn_out":
			val = 7.2*devBias*(0.94+0.08*diurSewage) + noise(0.35)
		case "tp_in":
			val = 3.8*devBias*diurSewage*dilute + noise(0.18)
		case "tp_out":
			val = 0.16*devBias + noise(0.02)
		case "ss_in":
			val = 190*devBias*diurSewage*dilute + noise(8)
		case "ss_out":
			val = 5.2*devBias + noise(0.5)
		case "ph_in":
			val = 7.25 + noise(0.12)
		case "ph_out":
			val = 7.35 + noise(0.08)
		case "bod_in":
			val = 135*devBias*diurSewage*dilute + noise(6)
		case "bod_out":
			val = 4.6*devBias + noise(0.4)
		case "water_temp":
			val = 18.0 + 2.0*math.Sin(float64(local.Hour()-10)/24.0*2*math.Pi) + noise(0.2)
		default:
			handled = false
		}

	case "wwtp_unit":
		switch prop.Code {
		case "do_aerobic":
			val = 2.15 + 0.25*math.Sin(float64(local.Minute())/60.0*2*math.Pi) + noise(0.08)
		case "do_anoxic":
			val = 0.32 + noise(0.05)
		case "orp_anaerobic":
			val = -260 + noise(15)
		case "orp_anoxic":
			val = -60 + noise(12)
		case "orp_aerobic":
			val = 140 + noise(15)
		case "mlss":
			base := 3800.0
			if strings.EqualFold(dev.PlantProcess, "MBR") {
				base = 7500.0
			} else if strings.EqualFold(dev.PlantProcess, "AGS") {
				base = 5200.0
			}
			val = base*devBias + noise(80)
		case "no3_n":
			val = 3.8*devBias + noise(0.3)
		case "internal_recycle_ratio":
			val = 220*devBias + noise(8)
		case "external_recycle_ratio":
			val = 75*devBias + noise(4)
		case "sludge_level", "sec_sludge_level":
			val = 1.25*devBias + 0.1*diurSewage + noise(0.06)
		case "anoxic_ph":
			val = 7.15 + noise(0.08)
		case "po4_p":
			val = 0.35*devBias + noise(0.05)
		case "air_branch_flow":
			val = 2200*capScale*diurSewage + noise(80)
		case "air_branch_pressure":
			val = 58*devBias + noise(1.5)
		case "air_valve_open":
			val = 52 + 12*(diurSewage-1.0) + noise(2)
		case "sec_eff_ss":
			val = 6.0*devBias + noise(0.6)
		case "sludge_tank_level":
			val = 2.6 + 0.4*math.Sin(float64(local.Hour())/12.0*math.Pi) + noise(0.08)
		case "waste_sludge_valve":
			if local.Hour()%4 == 0 && local.Minute() < 30 {
				val = 75
			} else {
				val = 0
			}
		case "waste_sludge_flow":
			if local.Hour()%4 == 0 && local.Minute() < 30 {
				val = 85 * capScale
			} else {
				val = 0
			}
		case "disinfect_residual_cl":
			val = 0.45*devBias + noise(0.04)
		case "uv_intensity":
			val = 34*devBias + noise(1.0)
		case "naclo_flow":
			val = 120*capScale*diurSewage + noise(5)
		case "odor_h2s":
			val = 1.2*devBias + noise(0.25)
		case "odor_nh3":
			val = 2.4*devBias + noise(0.4)
		case "reclaimed_flow":
			val = 950*capScale*diurSewage + noise(35)
		case "mbr_tmp":
			val = 18.5*devBias + noise(0.8)
		case "mbr_flux":
			val = 16.5*diurSewage + noise(0.6)
		case "mbbr_screen_dp":
			val = 4.2*devBias + noise(0.3)
		case "ags_cycle_phase":
			// 按 15 分钟轮换 1-4 阶段（1进水 2曝气 3沉淀 4滗水）
			return float64((local.Minute()/15)%4 + 1)
		case "svi":
			val = 88*devBias + noise(3)
		case "sv30":
			val = 28*devBias + noise(1.5)
		default:
			handled = false
		}

	case "wwtp_meter":
		switch prop.Code {
		case "power_blower":
			val = 880*capScale*diurSewage + noise(25)
		case "power_lift":
			val = 410*capScale*diurSewage*(1+accRain*0.02) + noise(15)
		case "power_dewater":
			val = 140*capScale + noise(8)
		case "power_dose":
			val = 65*capScale + noise(4)
		case "pac_flow":
			val = 78*capScale*diurSewage + noise(3)
		case "carbon_flow":
			val = 115*capScale*diurSewage + noise(5)
		case "pam_flow":
			val = 38*capScale + noise(2)
		case "naclo_flow":
			val = 95*capScale*diurSewage + noise(4)
		case "blower_air_flow":
			val = 14500*capScale*diurSewage + noise(350)
		case "blower_out_pressure":
			val = 64*devBias + noise(1.5)
		default:
			handled = false
		}

	case "pump_rtu":
		runMode := 1.0 // 经济恒液位
		if rain >= 15 {
			runMode = 2.0 // 暴雨全负荷
		} else if rain > 0.5 || accRain > 2.0 {
			runMode = 3.0 // 联调模式
		}
		pumpsOn := math.Round(math.Min(6, 1+diurSewage+accRain*0.18))
		switch prop.Code {
		case "forebay_level":
			val = 1.6*devBias*diurSewage + accRain*0.11 + noise(0.05)
		case "pump_run_count":
			return clampToRange(pumpsOn, prop.RangeLo, prop.RangeHi)
		case "pump_status":
			if pumpsOn > 0 {
				return 1
			}
			return 0
		case "pump_current":
			val = pumpsOn*32.0*devBias + noise(2.5)
		case "pump_freq":
			val = 36.0 + math.Min(14.0, accRain*0.6+diurSewage*3.0) + noise(0.4)
		case "out_flow":
			val = pumpsOn*780.0*devBias + noise(25)
		case "gate_open":
			if rain > 1.0 {
				val = 90 + noise(2)
			} else {
				val = 65 + noise(2)
			}
		case "run_mode":
			return runMode
		case "power_kwh":
			val = pumpsOn*55.0*devBias + noise(3)
		case "room_temp":
			val = 22.0 + 4.0*math.Sin(float64(local.Hour()-9)/24.0*2*math.Pi) + noise(0.4)
		case "room_humidity":
			val = 58.0 + math.Min(25.0, rain*1.2) + noise(2.0)
		case "smoke_alarm", "flood_alarm":
			return 0
		case "fan_status":
			if pumpsOn >= 2 || rain > 2.0 {
				return 1
			}
			return 0
		default:
			handled = false
		}

	case "storage_tank":
		fillRatio := math.Min(0.92, 0.12+accRain*0.035)
		switch prop.Code {
		case "level":
			val = fillRatio*6.5*devBias + noise(0.05)
		case "in_flow":
			if accRain > 0.5 {
				val = accRain*320.0*devBias + noise(20)
			} else {
				val = 0
			}
		case "out_flow":
			if rain == 0 && accRain > 0.2 {
				val = 1200*devBias + noise(30) // 雨后放空
			} else {
				val = 0
			}
		case "flush_status":
			return 0
		case "drain_status":
			if rain == 0 && accRain > 0.2 {
				return 1
			}
			return 0
		case "volume_m3":
			val = fillRatio*20000*devBias + noise(80)
		default:
			handled = false
		}

	case "cso_well":
		overflow := rain > 6.0 || accRain > 14.0
		switch prop.Code {
		case "level":
			val = 1.1*devBias*diurSewage + accRain*0.14 + noise(0.05)
		case "intercept_gate_open":
			if overflow {
				val = 25 + noise(2)
			} else {
				val = 85 + noise(2)
			}
		case "overflow_status":
			if overflow {
				return 1
			}
			return 0
		case "overflow_flow":
			if !overflow {
				return 0
			}
			val = (accRain-10.0)*180.0*devBias + noise(15)
		default:
			handled = false
		}

	case "manhole_level":
		lvl := 0.85*devBias*diurSewage + accRain*0.12 + noise(0.04)
		switch prop.Code {
		case "level":
			val = lvl
		case "fullness":
			val = (lvl / 2.2) // 假定典型管径 ~2.2m 等效液位比
		default:
			handled = false
		}

	case "manhole_flow":
		lvl := 0.9*devBias*diurSewage + accRain*0.11 + noise(0.03)
		vel := 0.68*diurSewage + accRain*0.04 + noise(0.04)
		switch prop.Code {
		case "level":
			val = lvl
		case "velocity":
			val = vel
		case "radar_velocity":
			val = vel*1.04 + noise(0.02)
		case "flow":
			val = vel * math.Max(0.1, lvl) * 650.0
		default:
			handled = false
		}

	case "manhole_quality":
		dilute := 1.0 / (1.0 + accRain*0.02)
		switch prop.Code {
		case "cod":
			val = 260*devBias*diurSewage*dilute + noise(12)
		case "nh3":
			val = 24*devBias*diurSewage*dilute + noise(1.2)
		case "conductivity":
			val = 1150*devBias*dilute + noise(35)
		case "ph":
			val = 7.2 + noise(0.15)
		case "do":
			val = 1.4 + rain*0.08 + noise(0.15)
		case "turbidity":
			val = 95*devBias + accRain*4.0 + noise(6)
		case "orp":
			val = -40 + rain*4.5 + noise(12)
		case "tss":
			val = 160*devBias + accRain*5.0 + noise(10)
		case "tn":
			val = 34*devBias*dilute + noise(1.5)
		case "tp":
			val = 3.2*devBias*dilute + noise(0.2)
		default:
			handled = false
		}

	case "manhole_cover":
		switch prop.Code {
		case "displacement":
			val = 0.6 + noise(0.25)
		case "overflow_alarm":
			if accRain > 22.0 && h%10 == 0 {
				return 1
			}
			return 0
		default:
			handled = false
		}

	case "pipe_gas":
		switch prop.Code {
		case "h2s":
			val = 1.8*devBias*diurSewage + noise(0.3)
		case "ch4":
			val = 2.2*devBias + noise(0.35)
		case "co":
			val = 4.5*devBias + noise(0.8)
		case "o2":
			val = 20.6 + noise(0.15)
		case "tvoc":
			val = 3.0*devBias + noise(0.5)
		default:
			handled = false
		}

	case "outfall_monitor":
		outKind := dev.Meta["outfall_kind"]
		isDry := rain == 0 && accRain < 0.2
		switch prop.Code {
		case "flow":
			if outKind == "rain" && isDry {
				return 0 // 计划 3.3：晴天雨水口应为 0
			}
			if outKind == "dry_mix" && isDry {
				val = 28*devBias + noise(3)
			} else if outKind == "rain" {
				val = accRain*140*devBias + noise(10)
			} else {
				val = 45*devBias + accRain*210*devBias + noise(12)
			}
		case "cod":
			if outKind == "rain" && isDry {
				val = 10 + noise(1)
			} else if outKind == "dry_mix" {
				val = 115*devBias + noise(8)
			} else {
				val = 24*devBias + accRain*1.8 + noise(2)
			}
		case "nh3":
			if outKind == "dry_mix" {
				val = 11*devBias + noise(0.8)
			} else {
				val = 0.85*devBias + noise(0.12)
			}
		case "tp":
			val = 0.18*devBias + noise(0.03)
		case "do":
			val = 5.8 - math.Min(1.5, accRain*0.05) + noise(0.2)
		case "level":
			if outKind == "rain" && isDry {
				val = 0.05 + noise(0.01)
			} else {
				val = 0.45*devBias + accRain*0.09 + noise(0.03)
			}
		case "conductivity":
			if outKind == "dry_mix" {
				val = 1350*devBias + noise(40)
			} else {
				val = 420*devBias + noise(20)
			}
		default:
			handled = false
		}

	case "river_section":
		switch prop.Code {
		case "do":
			val = 6.2 - math.Min(1.0, accRain*0.03) + noise(0.2)
		case "cod":
			val = 16.5*devBias + accRain*0.35 + noise(0.9)
		case "nh3":
			val = 0.75*devBias + accRain*0.03 + noise(0.06)
		case "tp":
			val = 0.14*devBias + noise(0.02)
		case "transparency":
			val = math.Max(15, 78*devBias-accRain*1.8+noise(3))
		case "orp":
			val = 180 + noise(12)
		case "level":
			val = 2.8*devBias + accRain*0.06 + noise(0.03)
		default:
			handled = false
		}

	case "rain_gauge":
		switch prop.Code {
		case "rain_5m":
			if rain == 0 {
				return 0
			}
			val = rain / 12.0
		case "rain_1h":
			val = rain
		case "rain_24h":
			return clampToRange(e.Rain24h(local, h), prop.RangeLo, prop.RangeHi)
		case "rain_intensity":
			val = rain
		default:
			handled = false
		}

	case "waterlog":
		switch prop.Code {
		case "depth":
			if rain == 0 && accRain < 1.5 {
				return 0
			}
			val = math.Max(0, (accRain-1.5)*1.8*devBias+noise(0.8))
		case "rising_rate":
			if rain == 0 && accRain < 1.5 {
				return 0
			}
			val = (rain - 3.0) * 0.15
		default:
			handled = false
		}

	case "household_outlet":
		switch prop.Code {
		case "cod":
			val = 280*devBias*diurSewage + noise(15)
		case "nh3":
			val = 26*devBias*diurSewage + noise(1.8)
		case "flow":
			val = 18*devBias*diurSewage + noise(1.2)
		case "conductivity":
			val = 1400*devBias + noise(45)
		case "ph":
			val = 7.3 + noise(0.2)
		default:
			handled = false
		}

	case "rural_station":
		switch prop.Code {
		case "heartbeat":
			return 1
		case "daily_power":
			val = 42*devBias + noise(2)
		case "cod_out":
			val = 34*devBias + noise(2.5)
		case "nh3_out":
			val = 3.2*devBias + noise(0.3)
		case "tp_out":
			val = 0.42*devBias + noise(0.05)
		case "flow":
			val = 6.5*devBias*diurSewage + noise(0.4)
		default:
			handled = false
		}

	case "supply_source":
		switch prop.Code {
		case "turbidity":
			val = 8.5*devBias + accRain*0.8 + noise(0.6)
		case "residual_cl":
			val = 0.02 + noise(0.01)
		case "ph":
			val = 7.45 + noise(0.08)
		case "water_temp":
			val = 17.5 + noise(0.3)
		case "water_level":
			val = 5.4*devBias + accRain*0.03 + noise(0.03)
		case "intake_flow":
			val = 6200*devBias*diurSupply + noise(120)
		default:
			handled = false
		}

	case "supply_dma":
		switch prop.Code {
		case "in_flow":
			val = 420*devBias*diurSupply + noise(12)
		case "pressure":
			val = 0.38 - 0.05*(diurSupply-0.8) + noise(0.01)
		case "night_min_flow":
			val = 110*devBias + noise(4)
		case "main_flow":
			val = 3200*devBias*diurSupply + noise(60)
		case "main_pressure":
			val = 0.44 - 0.04*(diurSupply-0.8) + noise(0.01)
		case "noise_db":
			val = 24*devBias + noise(2.0)
		default:
			handled = false
		}

	case "supply_quality":
		switch prop.Code {
		case "residual_cl":
			val = 0.36*devBias + noise(0.03)
		case "turbidity":
			val = 0.28*devBias + noise(0.03)
		case "ph":
			val = 7.4 + noise(0.06)
		case "water_temp":
			val = 18.0 + noise(0.25)
		default:
			handled = false
		}

	case "supply_secondary":
		switch prop.Code {
		case "tank_level":
			val = 2.8*devBias + 0.3*math.Sin(float64(local.Hour())/6.0*math.Pi) + noise(0.05)
		case "residual_cl":
			val = 0.32*devBias + noise(0.03)
		case "turbidity":
			val = 0.31*devBias + noise(0.03)
		case "out_pressure":
			val = 0.56*devBias + noise(0.02)
		case "pump_freq":
			val = 41.0 + 4.5*(diurSupply-0.8) + noise(0.4)
		case "power_kwh":
			val = 180*devBias*diurSupply + noise(6)
		default:
			handled = false
		}

	case "supply_plant":
		switch prop.Code {
		case "sediment_turbidity":
			val = 1.8*devBias + noise(0.15)
		case "filter_head_loss":
			val = 1.15*devBias + noise(0.06)
		case "contact_time":
			val = 38.0*devBias + noise(1.2)
		case "clear_tank_level":
			val = 3.6*devBias + noise(0.08)
		case "delivery_pump_freq":
			val = 43.0 + 4.0*(diurSupply-0.8) + noise(0.4)
		case "out_flow":
			val = 5800*devBias*diurSupply + noise(90)
		case "out_pressure":
			val = 0.48*devBias + noise(0.015)
		case "power_intake":
			val = 920*devBias*diurSupply + noise(25)
		case "power_delivery":
			val = 1650*devBias*diurSupply + noise(40)
		case "power_secondary":
			val = 520*devBias*diurSupply + noise(15)
		default:
			handled = false
		}

	case "hydro_reservoir":
		switch prop.Code {
		case "water_level":
			val = 22.5*devBias + accRain*0.04 + noise(0.02)
		case "in_flow":
			val = 48*devBias + accRain*8.5 + noise(2.5)
		case "out_flow":
			val = 42*devBias + accRain*5.0 + noise(2.0)
		case "eco_flow":
			val = 6.5*devBias + noise(0.3)
		default:
			handled = false
		}

	case "hydro_gate":
		switch prop.Code {
		case "gate_open":
			if accRain > 2.0 {
				val = 2.8*devBias + noise(0.1)
			} else {
				val = 0.8*devBias + noise(0.05)
			}
		case "upper_level":
			val = 3.4*devBias + accRain*0.05 + noise(0.03)
		case "lower_level":
			val = 2.6*devBias + accRain*0.04 + noise(0.03)
		case "discharge_flow":
			val = 35*devBias + accRain*6.0 + noise(2.0)
		default:
			handled = false
		}

	case "hydro_levee":
		switch prop.Code {
		case "water_level":
			val = 3.8*devBias + accRain*0.05 + noise(0.03)
		case "seepage_pressure":
			val = 68*devBias + accRain*1.2 + noise(1.5)
		case "displacement":
			val = 1.5*devBias + noise(0.25)
		case "uplift_pressure":
			val = 52*devBias + accRain*0.9 + noise(1.2)
		default:
			handled = false
		}

	case "video_status":
		switch prop.Code {
		case "channel_online":
			if h%35 == 0 {
				return 0 // ~3% 通道离线
			}
			return 1
		case "heartbeat":
			if h%35 == 0 {
				return 0
			}
			return 1
		default:
			handled = false
		}

	case "wq_chem":
		// 化学法水质仪：量程稳、漂移慢（~±1.5%）
		drift := 1.2 * math.Sin(float64(local.Day())*0.3+float64(h%7))
		switch prop.Code {
		case "cod":
			val = 22*devBias*(1+drift/100) + noise(0.8)
		case "nh3":
			val = 0.8*devBias*(1+drift/100) + noise(0.05)
		case "tn":
			val = 8.5*devBias*(1+drift/100) + noise(0.3)
		case "tp":
			val = 0.19*devBias*(1+drift/100) + noise(0.015)
		case "drift_pct":
			val = drift + noise(0.2)
		case "maint_flag":
			if local.Hour() == 2 && local.Minute() < 15 {
				return 1
			}
			return 0
		default:
			handled = false
		}

	case "wq_electrode":
		// 电极法水质仪：响应快、漂移略高于化学法（~±4%）
		drift := 3.8 * math.Sin(float64(local.Hour())*0.25+float64(h%5))
		switch prop.Code {
		case "ph":
			val = 7.3 + noise(0.08)
		case "do":
			val = 5.2 + noise(0.2)
		case "conductivity":
			val = 760*devBias + noise(25)
		case "turbidity":
			val = 18*devBias + accRain*1.5 + noise(1.2)
		case "orp":
			val = 160 + noise(10)
		case "cod_uv":
			val = 26*devBias*(1+drift/100) + noise(1.5)
		case "nh3_ise":
			val = 1.1*devBias*(1+drift/100) + noise(0.1)
		case "drift_pct":
			val = drift + noise(0.4)
		case "maint_flag":
			if local.Minute() < 3 {
				return 1
			}
			return 0
		default:
			handled = false
		}

	case "device_vib":
		switch prop.Code {
		case "vib_drive_x", "vib_drive_y":
			val = 2.4*devBias + noise(0.2)
		case "vib_nondrive_x", "vib_nondrive_y":
			val = 1.9*devBias + noise(0.18)
		case "temp_bearing_de":
			val = 54*devBias + noise(1.2)
		case "temp_bearing_nde":
			val = 48*devBias + noise(1.0)
		case "temp_winding":
			val = 66*devBias + noise(1.5)
		case "current":
			val = 48*devBias*diurSewage + noise(1.8)
		default:
			handled = false
		}

	default:
		handled = false
	}

	// 公共自检属性组（X15）：可能出现在 device_selfcheck 产品，也可能并入电池终端
	if !handled {
		switch prop.Code {
		case "battery_v":
			val = 3.68 - float64(h%5)*0.05 + noise(0.01)
			handled = true
		case "tilt_deg":
			val = 1.2 + float64(h%4)*0.3 + noise(0.1)
			handled = true
		case "water_ingress":
			return 0
		case "shell_temp":
			val = 21.0 + 5.0*math.Sin(float64(local.Hour()-9)/24.0*2*math.Pi) + noise(0.3)
			handled = true
		case "shell_humidity":
			val = 45.0 + math.Min(20.0, rain*0.8) + noise(1.5)
			handled = true
		}
	}

	// 对数据库自定义新增属性的通用物理曲线兜底
	if !handled {
		mid := (prop.RangeLo + prop.RangeHi) / 2.0
		span := prop.RangeHi - prop.RangeLo
		if span <= 0 {
			span = 10
		}
		val = mid + span*0.1*(diurSewage-1.0) + noise(span*0.015)
	}

	val = clampToRange(val, prop.RangeLo, prop.RangeHi)
	return roundN(val, 3)
}

func diurnalSewageCurve(t time.Time) float64 {
	// 早峰 ~10 时，晚峰 ~20 时，凌晨 3–4 时低谷
	hour := float64(t.Hour()) + float64(t.Minute())/60.0
	return 1.0 + 0.18*math.Sin((hour-9.0)/24.0*2*math.Pi) + 0.08*math.Sin((hour-19.0)/12.0*2*math.Pi)
}

func diurnalSupplyCurve(t time.Time) float64 {
	// 供水：夜间 2–4 时最小流量约 0.38 倍均值，日间早晚高峰约 1.25 倍
	hour := float64(t.Hour()) + float64(t.Minute())/60.0
	return 0.92 + 0.34*math.Sin((hour-8.5)/24.0*2*math.Pi) - 0.14*math.Cos((hour-3.0)/12.0*2*math.Pi)
}

func clampToRange(v, lo, hi float64) float64 {
	if hi > lo {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
	}
	return v
}

func roundN(v float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

func hashDeviceCode(code string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(code))
	return h.Sum32()
}
