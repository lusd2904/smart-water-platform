// ext_wwtp_t25.go T25 第 1 批：污水厂主态势补齐（W01–W07、W11、X01、X29、X33、X34、Twin3D 报警定位与统一新指标 ext 种子）。
// 包括：
//   - 21 个新指标 metric_points 幂等 ext 种子（绝不覆盖已有数据或未来 iot-sim 写入）
//   - GET /wwtp/production/:id/detail（W01 测点矩阵、W02/X34 6套工艺模板、W07 水量平衡、W11 分单元/峰谷电量、W06/X01 排泥回路、X33 SV30/SVI、2D 工艺流程总图）
//   - GET /wwtp/quality/detail（W03 q 标记带、W04 biz_lab_records 化验比对、W05 wwtp_permit_limits 8因子许可执行）
//   - GET /wwtp/control/:id/eval（X29 建议值 vs 实际值、节电/节药/减泥效果评估与保护上下限）
//   - GET /wwtp/plants/:id/alarm-anchors（Twin3D 报警三维定位锚点）
//   - GET /wwtp/predict/ext（A02 出水 NH3/TN/TP 提前量、溢流风险、设备剩余寿命）
//   - GET /wwtp/ask/catalog（A03 可问指标口径与示例问题，问数页仍走 /ai/ask）
package handler

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/ai"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/seed"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

// ===================== 新表定义（ext_wwtp_t25）=====================

// WwUnitSensor 工艺单元在线测点与专用模板点（W01、W02、X01、X33、X34）。
type WwUnitSensor struct {
	model.Base
	PlantID     uint      `gorm:"index" json:"plantId"`
	UnitID      uint      `gorm:"index" json:"unitId"`
	UnitName    string    `gorm:"size:64" json:"unitName"`
	Stage       string    `gorm:"size:32" json:"stage"`
	Group       string    `gorm:"size:24;index" json:"group"` // matrix|mbr|mbbr|ags|oxditch|daf|clothfilter|sludge_loop|svi
	Code        string    `gorm:"size:48;index" json:"code"`
	Name        string    `gorm:"size:64" json:"name"`
	Unit        string    `gorm:"size:16" json:"unit"`
	Value       float64   `json:"value"`
	LoLimit     float64   `json:"loLimit"`
	HiLimit     float64   `json:"hiLimit"`
	Status      string    `gorm:"size:16" json:"status"` // normal|warn|alarm
	Source      string    `gorm:"size:32" json:"source"`
	Q           int       `json:"q"`
	IotPropHint string    `gorm:"size:64" json:"iotPropHint"` // 第 0 批合入后切换的 iot_property 目标点
	UpdatedAtTS time.Time `json:"updatedAtTs"`
}

func (WwUnitSensor) TableName() string { return "ww_unit_sensors" }

// WwQualityFlag 出水在线监测 HJ 356 质量标记（W03）；第 0 批合入后优先探测 monitor_readings.q。
type WwQualityFlag struct {
	ID       uint      `gorm:"primaryKey" json:"-"`
	PlantID  uint      `gorm:"index:idx_ww_qf,priority:1" json:"plantId"`
	Code     string    `gorm:"size:32;index:idx_ww_qf,priority:2" json:"code"`
	TS       time.Time `gorm:"index:idx_ww_qf,priority:3" json:"ts"`
	Q        int       `json:"q"` // 0正常 1缺测 2超量程 3恒值 4突变 5维护/校准 6故障
	FlagCode string    `gorm:"size:8" json:"flagCode"`
	Note     string    `gorm:"size:128" json:"note"`
}

func (WwQualityFlag) TableName() string { return "ww_quality_flags" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		mdMigrate(h)
		_ = h.DB.AutoMigrate(&WwUnitSensor{}, &WwQualityFlag{}, &WwControlLog{}, &BizLabRecord{}, &AICamera{}, &AIVisionEvent{})
		h.wwEnsureT25Seeds()
		a.GET("/wwtp/production/:id/detail", h.wwProductionDetail)
		a.GET("/wwtp/quality/detail", h.wwQualityDetail)
		a.GET("/wwtp/control/:id/eval", h.wwControlEval)
		a.GET("/wwtp/plants/:id/alarm-anchors", h.wwAlarmAnchors)
		a.GET("/wwtp/predict/ext", h.wwPredictExt)
		a.GET("/wwtp/ask/catalog", h.wwAskCatalog)
	})
}

func wwLoc() *time.Location { return ckCST }

// wwEnsureT25Seeds 幂等补齐污水厂第 1 批所需全部 ext 种子与新指标历史数据。
func (h *H) wwEnsureT25Seeds() {
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	h.wwEnsureMetricExtSeeds(plants)
	h.wwEnsureUnitSensors(plants)
	h.wwEnsureQualityFlags(plants)
}

// wwEnsureMetricExtSeeds 为第 0 批新增的 21 个 metric_defs 幂等补充历史 ext 种子，逐 code 判空绝不覆盖已有数据。
func (h *H) wwEnsureMetricExtSeeds(plants []model.Plant) {
	if len(plants) == 0 {
		return
	}
	extCodes := []string{
		"power_blower", "power_lift", "power_dewater", "power_dose", "pam", "naclo",
		"bod_in", "ss_out", "ph_out",
		"collection_rate", "foreign_water_ratio", "leak_rate_rwl", "leak_rate_rbl",
		"fullness", "dry_wet_ratio", "overflow_count", "overflow_volume",
		"online_rate", "arrival_rate", "valid_rate", "benchmark_score",
	}
	var existing []struct {
		Code string
		N    int64
	}
	h.DB.Model(&model.MetricPoint{}).Select("code, COUNT(*) as n").Where("code IN ?", extCodes).Group("code").Scan(&existing)
	hasCode := map[string]bool{}
	for _, e := range existing {
		if e.N > 0 {
			hasCode[e.Code] = true
		}
	}
	needAny := false
	for _, c := range extCodes {
		if !hasCode[c] {
			needAny = true
			break
		}
	}
	if !needAny {
		return
	}

	now := time.Now().In(wwLoc()).Truncate(time.Hour)
	start30 := now.AddDate(0, 0, -30)
	start7 := now.Add(-7 * 24 * time.Hour)

	// 读取各厂现有关键基础点做联动基线
	var basePts []model.MetricPoint
	h.DB.Where("code IN ? AND ts >= ?", []string{"inflow", "power", "sludge", "cod_in", "cod_out"}, start30).Find(&basePts)
	type bKey struct {
		pid uint
		ts  int64
	}
	bMap := map[bKey]map[string]float64{}
	for _, pt := range basePts {
		k := bKey{pt.PlantID, pt.TS.Truncate(time.Hour).Unix()}
		if bMap[k] == nil {
			bMap[k] = map[string]float64{}
		}
		bMap[k][pt.Code] = pt.Value
	}

	r := rand.New(rand.NewSource(2503))
	var batch []model.MetricPoint
	add := func(pid uint, code string, ts time.Time, v float64) {
		if hasCode[code] {
			return
		}
		batch = append(batch, model.MetricPoint{PlantID: pid, Code: code, TS: ts, Value: math.Round(v*1000) / 1000})
	}

	for idx, p := range plants {
		lowBod := p.BuiltYear <= 2010 || strings.Contains(p.ShortName, "虎丘") || strings.Contains(p.ShortName, "运河")
		bodRatio := 0.48
		collBase := 75.5 + float64((idx*3)%8)
		fwBase := 16.0 + float64((idx*2)%6)
		if lowBod {
			bodRatio = 0.37
			collBase = 63.5 + float64(idx%4)*1.5
			fwBase = 29.0 + float64(idx%3)*3.0
		}
		blowerShare := 0.51
		if p.Process == "MBR" {
			blowerShare = 0.56
		} else if p.Process == "AGS" {
			blowerShare = 0.48
		}

		// 前 23 天按日 + 近 7 天按小时，保持体积可控且支撑小时曲线与月日趋势
		for d := -29; d <= 0; d++ {
			dayTS := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, wwLoc()).AddDate(0, 0, d)
			isHourly := !dayTS.Before(start7)
			if !isHourly {
				inflowD := p.Capacity * 10000 * (0.78 + r.Float64()*0.14)
				powerD := inflowD * 0.28 * (0.94 + r.Float64()*0.12)
				sludgeD := inflowD * 0.00068
				add(p.ID, "power_blower", dayTS, powerD*blowerShare)
				add(p.ID, "power_lift", dayTS, powerD*0.21)
				add(p.ID, "power_dewater", dayTS, powerD*0.12)
				add(p.ID, "power_dose", dayTS, powerD*0.08)
				add(p.ID, "pam", dayTS, sludgeD*5.2)
				add(p.ID, "naclo", dayTS, inflowD*0.0042)
				add(p.ID, "bod_in", dayTS, (220+float64((idx*11)%35))*bodRatio)
				add(p.ID, "ss_out", dayTS, 4.8+r.Float64()*2.6)
				add(p.ID, "ph_out", dayTS, 7.1+r.Float64()*0.3)
			}
			// 板块/物联日指标（供 AI 问数全覆盖）
			add(p.ID, "collection_rate", dayTS, collBase+(r.Float64()-0.5)*1.2)
			add(p.ID, "foreign_water_ratio", dayTS, fwBase+(r.Float64()-0.5)*2.0)
			add(p.ID, "leak_rate_rwl", dayTS, 12.2+float64(idx%4)*0.8+(r.Float64()-0.5)*0.4)
			add(p.ID, "leak_rate_rbl", dayTS, 8.6+float64(idx%4)*0.7+(r.Float64()-0.5)*0.3)
			add(p.ID, "fullness", dayTS, 0.54+float64(idx%5)*0.06+(r.Float64()-0.5)*0.08)
			add(p.ID, "dry_wet_ratio", dayTS, 1.45+float64(idx%4)*0.22+(r.Float64()-0.5)*0.15)
			ovCnt := float64((idx + (d + 30)) % 3)
			add(p.ID, "overflow_count", dayTS, ovCnt)
			add(p.ID, "overflow_volume", dayTS, ovCnt*(240+r.Float64()*320))
			add(p.ID, "online_rate", dayTS, 97.6+float64(idx%3)*0.6-(r.Float64()*0.8))
			add(p.ID, "arrival_rate", dayTS, 96.8+float64(idx%3)*0.5-(r.Float64()*0.9))
			add(p.ID, "valid_rate", dayTS, 96.4+float64(idx%3)*0.6-(r.Float64()*0.8))
			add(p.ID, "benchmark_score", dayTS, 82.0+float64((idx*3)%10)+(r.Float64()-0.5)*2.0)
		}

		// 近 7 天逐时生成厂级分项电量、PAM/次钠药量及进水 BOD5/出水 SS/pH
		for ts := start7; !ts.After(now); ts = ts.Add(time.Hour) {
			vals := bMap[bKey{p.ID, ts.Unix()}]
			inflow := vals["inflow"]
			if inflow <= 0 {
				inflow = p.Capacity * 10000 / 24 * 0.85
			}
			power := vals["power"]
			if power <= 0 {
				power = inflow * 0.28
			}
			sludge := vals["sludge"]
			if sludge <= 0 {
				sludge = inflow * 0.00068
			}
			codIn := vals["cod_in"]
			if codIn <= 0 {
				codIn = 230
			}
			codOut := vals["cod_out"]
			if codOut <= 0 {
				codOut = 16
			}
			wave := 1 + 0.04*math.Sin(float64(ts.Hour())/24*2*math.Pi)
			add(p.ID, "power_blower", ts, power*blowerShare*wave)
			add(p.ID, "power_lift", ts, power*0.21*(2-wave))
			add(p.ID, "power_dewater", ts, power*0.12*(0.9+r.Float64()*0.2))
			add(p.ID, "power_dose", ts, power*0.08*(0.92+r.Float64()*0.16))
			add(p.ID, "pam", ts, sludge*5.2*(0.94+r.Float64()*0.12))
			add(p.ID, "naclo", ts, inflow*0.0042*(0.95+r.Float64()*0.1))
			add(p.ID, "bod_in", ts, codIn*bodRatio*(0.96+r.Float64()*0.08))
			add(p.ID, "ss_out", ts, math.Max(2.5, math.Min(9.4, codOut*0.34+r.Float64()*0.8)))
			add(p.ID, "ph_out", ts, 7.15+(r.Float64()-0.5)*0.36)
		}
	}
	if len(batch) > 0 {
		h.DB.CreateInBatches(&batch, 500)
	}
}

// wwEnsureUnitSensors 生成 W01 测点矩阵、W02/X34 六套工艺模板专用点、X01 排泥回路点与 X33 SV30/SVI 点。
func (h *H) wwEnsureUnitSensors(plants []model.Plant) {
	var cnt int64
	if h.DB.Model(&WwUnitSensor{}).Count(&cnt); cnt > 0 {
		return
	}
	now := time.Now().In(wwLoc())
	r := rand.New(rand.NewSource(2508))
	var rows []WwUnitSensor
	for idx, p := range plants {
		var units []model.ProcessUnit
		h.DB.Where("plant_id = ?", p.ID).Order("sort, id").Find(&units)
		findUnit := func(kw ...string) model.ProcessUnit {
			for _, u := range units {
				for _, k := range kw {
					if strings.Contains(u.Name, k) || strings.Contains(u.Stage, k) {
						return u
					}
				}
			}
			if len(units) > 0 {
				return units[0]
			}
			return model.ProcessUnit{Name: "全厂工艺段", Stage: "生物处理"}
		}
		preU := findUnit("格栅", "沉砂", "预处理")
		bioU := findUnit("生物", "AGS", "MBR", "IFAS")
		clarU := findUnit("二沉", "缓冲", "沉淀")
		deepU := findUnit("滤池", "沉淀", "膜池", "深度处理")
		disU := findUnit("消毒")
		sluU := findUnit("污泥")
		odorU := findUnit("除臭")

		mk := func(u model.ProcessUnit, grp, code, name, unit string, val, lo, hi float64, hint string) {
			st := "normal"
			if (hi > 0 && val > hi) || (lo != 0 && val < lo) {
				st = "warn"
			}
			rows = append(rows, WwUnitSensor{
				PlantID: p.ID, UnitID: u.ID, UnitName: u.Name, Stage: u.Stage,
				Group: grp, Code: code, Name: name, Unit: unit, Value: r2(val),
				LoLimit: lo, HiLimit: hi, Status: st, Source: "ext_seed", IotPropHint: hint, UpdatedAtTS: now,
			})
		}

		// W01：全工艺测点矩阵
		mk(preU, "matrix", "screen_diff", "格栅前后液位差", "cm", 12.5+float64(idx%4)*2.1, 0, 25, "wwtp_unit.screen_diff")
		mk(preU, "matrix", "ss_in", "进水悬浮物 SS", "mg/L", 168+float64(idx*9), 0, 350, "wwtp_unit.ss_in")
		mk(bioU, "matrix", "orp_anaerobic", "厌氧区 ORP", "mV", -310+float64(idx%5)*14, -450, -200, "wwtp_unit.orp_anaerobic")
		mk(bioU, "matrix", "orp_anoxic", "缺氧区 ORP", "mV", -95+float64(idx%4)*12, -200, 0, "wwtp_unit.orp_anoxic")
		mk(bioU, "matrix", "ph_anoxic", "缺氧区 pH", "无量纲", 7.12+r.Float64()*0.22, 6.5, 8.2, "wwtp_unit.ph_anoxic")
		mk(bioU, "matrix", "no3_anoxic", "缺氧末 NO3-N", "mg/L", 2.1+r.Float64()*1.3, 0, 5.0, "wwtp_unit.no3_anoxic")
		mk(bioU, "matrix", "do_aerobic_1", "好氧前段 DO", "mg/L", 1.55+r.Float64()*0.3, 1.0, 2.8, "wwtp_unit.do_aerobic_1")
		mk(bioU, "matrix", "do_aerobic_2", "好氧中段 DO", "mg/L", 2.05+r.Float64()*0.35, 1.5, 3.0, "wwtp_unit.do_aerobic_2")
		mk(bioU, "matrix", "do_aerobic_3", "好氧末段 DO", "mg/L", 2.38+r.Float64()*0.4, 1.5, 3.5, "wwtp_unit.do_aerobic_3")
		mk(bioU, "matrix", "po4_bio", "生化池正磷酸盐", "mg/L", 0.38+r.Float64()*0.25, 0, 1.2, "wwtp_unit.po4_bio")
		mk(bioU, "matrix", "ir_ratio", "内回流比(硝化液)", "%", 220+float64((idx*15)%60), 150, 350, "wwtp_unit.ir_ratio")
		mk(bioU, "matrix", "ras_ratio", "外回流比(污泥)", "%", 72+float64((idx*7)%25), 50, 120, "wwtp_unit.ras_ratio")
		mk(bioU, "matrix", "srt", "污泥龄 SRT", "d", 14.5+float64(idx%5)*1.2, 8, 25, "wwtp_unit.srt")
		mk(bioU, "matrix", "air_branch_flow", "曝气支管空气流量", "m³/h", 1420+p.Capacity*65, 200, 6000, "wwtp_unit.air_branch_flow")
		mk(bioU, "matrix", "air_branch_press", "曝气支管压力", "kPa", 54.5+r.Float64()*4, 35, 75, "wwtp_unit.air_branch_press")
		mk(bioU, "matrix", "air_valve_open", "调节阀开度", "%", 64+float64(idx%4)*5, 15, 95, "wwtp_unit.air_valve_open")
		mk(bioU, "matrix", "blower_flow", "鼓风机风量", "m³/min", 95+p.Capacity*4.8, 20, 400, "wwtp_meter.blower_flow")
		mk(bioU, "matrix", "blower_press", "风机出口压力", "kPa", 62.4+r.Float64()*3.5, 45, 80, "wwtp_meter.blower_press")
		mk(clarU, "matrix", "sludge_level", "二沉池泥位", "m", 0.92+float64(idx%3)*0.22, 0.2, 1.6, "wwtp_unit.sludge_level")
		mk(clarU, "matrix", "clar_ss_out", "二沉池出水 SS", "mg/L", 7.8+r.Float64()*2.8, 0, 15, "wwtp_unit.clar_ss_out")
		mk(sluU, "matrix", "sludge_tank_lvl", "储泥池液位", "m", 2.45+r.Float64()*0.7, 0.5, 4.2, "wwtp_unit.sludge_tank_lvl")
		mk(sluU, "matrix", "sludge_valve", "排泥电动阀开度", "%", 48+float64((idx*9)%28), 0, 100, "wwtp_unit.sludge_valve")
		mk(disU, "matrix", "cl_residual", "消毒出水余氯", "mg/L", 0.35+r.Float64()*0.25, 0.1, 1.5, "wwtp_unit.cl_residual")
		mk(disU, "matrix", "naclo_flow", "次氯酸钠投加流量", "L/h", 26+p.Capacity*2.1, 0, 150, "wwtp_unit.naclo_flow")
		mk(disU, "matrix", "uv_intensity", "紫外线透射/强度", "mW/cm²", 32.5+r.Float64()*5, 20, 60, "wwtp_unit.uv_intensity")
		mk(odorU, "matrix", "odor_h2s", "除臭排放口 H2S", "ppm", 0.85+r.Float64()*1.2, 0, 5.0, "wwtp_unit.odor_h2s")
		mk(odorU, "matrix", "odor_nh3", "除臭排放口 NH3", "ppm", 2.4+r.Float64()*2.1, 0, 15.0, "wwtp_unit.odor_nh3")
		mk(deepU, "matrix", "reuse_flow", "再生水回用流量", "m³/h", 65+p.Capacity*8.5, 0, 1500, "wwtp_unit.reuse_flow")

		// W02 + X34 六套工艺模板专用参数
		mk(deepU, "mbr", "mbr_tmp", "跨膜压差 TMP", "kPa", 18.4+float64(idx%4)*3.2, 2, 35, "wwtp_unit.mbr_tmp")
		mk(deepU, "mbr", "mbr_flux", "膜通量", "LMH", 16.8+r.Float64()*2.6, 8, 25, "wwtp_unit.mbr_flux")
		mk(deepU, "mbr", "mbr_turb", "膜产水浊度", "NTU", 0.14+r.Float64()*0.08, 0, 0.5, "wwtp_unit.mbr_turb")
		mk(deepU, "mbr", "mbr_clean_h", "距下次化学清洗", "h", 96+float64((idx*17)%72), 12, 240, "wwtp_unit.mbr_clean_h")

		mk(bioU, "mbbr", "mbbr_fluid", "填料流化率", "%", 88.5+r.Float64()*7, 70, 100, "wwtp_unit.mbbr_fluid")
		mk(bioU, "mbbr", "mbbr_screen_dp", "拦截筛网压差", "kPa", 2.1+r.Float64()*1.1, 0, 5.0, "wwtp_unit.mbbr_screen_dp")
		mk(bioU, "mbbr", "mbbr_biofilm", "生物膜厚度", "μm", 285+float64(idx*15), 100, 500, "wwtp_unit.mbbr_biofilm")
		mk(bioU, "mbbr", "mbbr_fill", "填料填充比", "%", 42.0, 25, 65, "wwtp_unit.mbbr_fill")

		mk(bioU, "ags", "ags_phase", "SBR周期阶段(1曝/2沉/3排)", "阶段", float64(1+(idx%3)), 1, 3, "wwtp_unit.ags_phase")
		mk(bioU, "ags", "ags_rem_min", "当前阶段剩余时长", "min", 22+float64(idx*4), 0, 120, "wwtp_unit.ags_rem_min")
		mk(bioU, "ags", "ags_svi5", "颗粒污泥 SVI5", "mL/g", 58+r.Float64()*10, 30, 90, "wwtp_unit.ags_svi5")
		mk(bioU, "ags", "ags_svi30", "颗粒污泥 SVI30", "mL/g", 44+r.Float64()*8, 25, 80, "wwtp_unit.ags_svi30")
		mk(bioU, "ags", "ags_diam", "好氧颗粒平均粒径", "mm", 1.35+r.Float64()*0.35, 0.5, 2.5, "wwtp_unit.ags_diam")

		mk(bioU, "oxditch", "ox_brush_freq", "转刷/微曝运行频率", "Hz", 41.5+r.Float64()*4.5, 25, 50, "wwtp_unit.ox_brush_freq")
		mk(bioU, "oxditch", "ox_velocity", "沟道混合液流速", "m/s", 0.34+r.Float64()*0.06, 0.25, 0.5, "wwtp_unit.ox_velocity")
		mk(bioU, "oxditch", "ox_do_grad", "首末端 DO 梯度", "mg/L", 1.85+r.Float64()*0.4, 0.5, 3.0, "wwtp_unit.ox_do_grad")
		mk(bioU, "oxditch", "ox_anoxic_pct", "缺氧段容积占比", "%", 34.0, 20, 45, "wwtp_unit.ox_anoxic_pct")

		mk(deepU, "daf", "daf_press", "溶气罐压力", "MPa", 0.42+r.Float64()*0.05, 0.30, 0.55, "wwtp_unit.daf_press")
		mk(deepU, "daf", "daf_recycle", "溶气水回流比", "%", 18.5+r.Float64()*3.5, 10, 30, "wwtp_unit.daf_recycle")
		mk(deepU, "daf", "daf_scraper_hz", "刮渣机运行频率", "Hz", 28.0+r.Float64()*6, 10, 50, "wwtp_unit.daf_scraper_hz")
		mk(deepU, "daf", "daf_ss", "气浮出水 SS", "mg/L", 4.6+r.Float64()*1.8, 0, 10, "wwtp_unit.daf_ss")

		mk(deepU, "clothfilter", "cf_headloss", "纤维转盘过滤液位差", "m", 0.24+r.Float64()*0.12, 0.05, 0.45, "wwtp_unit.cf_headloss")
		mk(deepU, "clothfilter", "cf_backwash", "反冲洗频次", "次/h", 2.4+r.Float64()*1.0, 0.5, 6, "wwtp_unit.cf_backwash")
		mk(deepU, "clothfilter", "cf_dp", "滤布运行压差", "kPa", 3.1+r.Float64()*1.2, 0, 6.0, "wwtp_unit.cf_dp")
		mk(deepU, "clothfilter", "cf_turb", "滤后出水浊度", "NTU", 0.85+r.Float64()*0.35, 0, 2.0, "wwtp_unit.cf_turb")

		// X01/W06 排泥控制回路专用点
		sludgeM3 := p.Capacity * 10000 * 0.0042 * (0.9 + r.Float64()*0.2)
		mk(clarU, "sludge_loop", "sl_level", "二沉池泥水界面", "m", 0.92+float64(idx%3)*0.24, 0.2, 1.6, "wwtp_unit.sludge_level")
		mk(clarU, "sludge_loop", "sl_ss_out", "二沉池出水 SS", "mg/L", 7.8+r.Float64()*2.8, 0, 15, "wwtp_unit.clar_ss_out")
		mk(sluU, "sludge_loop", "sl_tank_lvl", "储泥池液位", "m", 2.45+r.Float64()*0.7, 0.5, 4.2, "wwtp_unit.sludge_tank_lvl")
		mk(sluU, "sludge_loop", "sl_valve", "排泥阀开度", "%", 48+float64((idx*9)%28), 10, 95, "wwtp_unit.sludge_valve")
		mk(sluU, "sludge_loop", "sl_waste_flow", "剩余污泥排出量", "m³/d", sludgeM3, 50, 2500, "wwtp_unit.sludge_waste_flow")

		// X33 SV30 / SVI（演示口径 150）
		sv30 := 36.0 + float64((idx*5)%14)
		if idx%4 == 2 {
			sv30 = 56.0 // 构造 1~2 座高 SVI 厂演示超过 150 预警
		}
		mk(bioU, "svi", "sv30", "30分钟沉降比 SV30", "%", sv30, 15, 50, "wwtp_unit.sv30")
	}
	h.DB.CreateInBatches(&rows, 300)
}

// wwEnsureQualityFlags 为 8 厂 4 因子生成近 30 天逐时 HJ 356 质控标记（W03）。
func (h *H) wwEnsureQualityFlags(plants []model.Plant) {
	var cnt int64
	if h.DB.Model(&WwQualityFlag{}).Count(&cnt); cnt > 0 {
		return
	}
	now := time.Now().In(wwLoc()).Truncate(time.Hour)
	start := now.AddDate(0, 0, -30)
	type qRule struct {
		q    int
		flag string
		note string
	}
	abn := []qRule{
		{5, "M", "在线仪表日常维护校准（HJ 356 标记 M）"},
		{6, "F", "分析仪故障/试剂余量不足（HJ 356 标记 F）"},
		{1, "D", "传输中断缺测，缺测不补0（HJ 356 标记 D）"},
		{3, "C", "连续3小时读数恒值异常（HJ 356 标记 C）"},
		{2, "T", "超量程异常标记（HJ 356 标记 T）"},
		{4, "T", "瞬时突变异常标记（HJ 356 标记 T）"},
	}
	r := rand.New(rand.NewSource(2503))
	var batch []WwQualityFlag
	for pi, p := range plants {
		for ci, code := range complianceCodes {
			// 在近 30 天内布置 3 段连续 2~3 小时的非 0 异常标记带，其余保持 q=0 正常
			abnSlots := map[int64]qRule{}
			for seg := 0; seg < 3; seg++ {
				hOff := (seg*9+pi*3+ci*2)*24 + 6 + r.Intn(12)
				dur := 2 + r.Intn(2)
				qr := abn[(pi+ci+seg)%len(abn)]
				anchor := start.Add(time.Duration(hOff) * time.Hour)
				for k := 0; k < dur; k++ {
					t := anchor.Add(time.Duration(k) * time.Hour)
					if !t.After(now) {
						abnSlots[t.Unix()] = qr
					}
				}
			}
			for ts := start; !ts.After(now); ts = ts.Add(time.Hour) {
				if qr, ok := abnSlots[ts.Unix()]; ok {
					batch = append(batch, WwQualityFlag{PlantID: p.ID, Code: code, TS: ts, Q: qr.q, FlagCode: qr.flag, Note: qr.note})
				} else {
					batch = append(batch, WwQualityFlag{PlantID: p.ID, Code: code, TS: ts, Q: 0, FlagCode: "N"})
				}
			}
		}
	}
	h.DB.CreateInBatches(&batch, 1000)
}

// wwQualityFlagsFor 查询某厂某因子 HJ 356 标记序列；第 0 批合入后优先探测 monitor_readings.q。
func (h *H) wwQualityFlagsFor(plantID uint, code string, start, end time.Time) (map[int64]WwQualityFlag, string) {
	out := map[int64]WwQualityFlag{}
	if h.DB.Migrator().HasTable("monitor_readings") && h.DB.Migrator().HasTable("monitor_points") && h.DB.Migrator().HasTable("iot_bind") && h.DB.Migrator().HasColumn("monitor_readings", "q") {
		var rows []struct {
			TS time.Time
			Q  int
		}
		err := h.DB.Raw(`SELECT mr.ts, mr.q FROM monitor_readings mr JOIN monitor_points mp ON mp.id = mr.point_id
			JOIN iot_bind ib ON ib.target = 'monitor' AND ib.target_id = mp.id
			WHERE mp.plant_id = ? AND mp.kind = 'quality' AND mp.target IN ('plant','outfall')
			AND (mp.code = ? OR mp.code LIKE ? OR ib.target_code = ? OR ib.prop_code = ?)
			AND mr.ts >= ? AND mr.ts <= ?`, plantID, code, "%"+code+"%", code, code, start, end).Scan(&rows).Error
		if err == nil && len(rows) > 0 {
			flagMap := map[int]string{0: "N", 1: "D", 2: "T", 3: "C", 4: "T", 5: "M", 6: "F"}
			for _, r := range rows {
				ts := r.TS.Truncate(time.Hour)
				out[ts.Unix()] = WwQualityFlag{PlantID: plantID, Code: code, TS: ts, Q: r.Q, FlagCode: flagMap[r.Q], Note: "来自 iot-sim/monitor_readings.q"}
			}
			return out, "iot_live"
		}
	}
	var qfs []WwQualityFlag
	h.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts <= ?", plantID, code, start, end).Order("ts").Find(&qfs)
	for _, f := range qfs {
		out[f.TS.Truncate(time.Hour).Unix()] = f
	}
	return out, "ext_seed"
}

// wwMeasuredBlowerRatio 读取近 24h 实测鼓风占比 power_blower / power（W11），用于替代精确曝气写死 55%。
func (h *H) wwMeasuredBlowerRatio(plantID uint) (ratio float64, source string) {
	now := time.Now()
	var res []struct {
		Code string
		Sum  float64
	}
	h.DB.Model(&model.MetricPoint{}).Select("code, coalesce(sum(value),0) as sum").
		Where("plant_id = ? AND code IN ? AND ts >= ?", plantID, []string{"power_blower", "power"}, now.Add(-24*time.Hour)).
		Group("code").Scan(&res)
	var blower, total float64
	for _, x := range res {
		if x.Code == "power_blower" {
			blower = x.Sum
		} else if x.Code == "power" {
			total = x.Sum
		}
	}
	if total > 0 && blower > 0 && blower <= total {
		return r2(blower / total), "W11 分项电表实测"
	}
	return 0.55, "默认基线(0.55，待接分项电表)"
}

// wwSVI 污泥容积指数：SV30(%) × 10000 ÷ MLSS(mg/L)。MLSS 低于 800 时按 800 计，避免除零和演示尖峰。
func wwSVI(sv30, mlss float64) float64 {
	return r1(sv30 * 10000 / math.Max(800, mlss))
}

// wwBalanceResidual 水量闭合差（m³）及其占进水的百分比。闭合差 = 进水 − 出水 − 回用 − 厂内自用 − 污泥带走。
func wwBalanceResidual(inflow, effluent, reuse, selfUse, sludge float64) (m3, pct float64) {
	m3 = math.Round(inflow - effluent - reuse - selfUse - sludge)
	pct = r2(m3 / math.Max(1, inflow) * 100)
	return m3, pct
}

// wwBoundUnitReading reads the newest bound monitor value for a unit sensor.
func (h *H) wwBoundUnitReading(plantID uint, sensor WwUnitSensor, since time.Time) (float64, int, string, time.Time, bool) {
	if h.DB.Migrator().HasTable("iot_bind") && h.DB.Migrator().HasTable("device_readings") {
		prop := strings.TrimPrefix(sensor.IotPropHint, "wwtp_unit.")
		aliases := map[string][]string{
			"orp_anaerobic": {"orp"}, "orp_anoxic": {"orp"}, "ph_anoxic": {"ph"}, "no3_anoxic": {"no3n"},
			"do_aerobic_1": {"do"}, "do_aerobic_2": {"do"}, "do_aerobic_3": {"do"},
			"po4_bio": {"po4"}, "air_branch_flow": {"air_flow"}, "blower_flow": {"air_flow"},
			"air_branch_press": {"air_press"}, "blower_press": {"air_press"}, "mbr_tmp": {"tmp"},
			"mbr_flux": {"flux"}, "sv30": {"svi"}, "cl_residual": {"cl"}, "uv_intensity": {"uv"},
			"odor_h2s": {"h2s"}, "odor_nh3": {"nh3"}, "sludge_tank_lvl": {"sludge_tank_level"},
			"sludge_valve": {"sludge_valve"}, "naclo_flow": {"naclo_flow"}, "reuse_flow": {"reuse_flow"},
		}
		props := append([]string{prop}, aliases[sensor.Code]...)
		var row struct {
			Value float64
			Q     int
			TS    time.Time
		}
		query := `SELECT dr.value, COALESCE(dr.q,0) AS q, dr.ts FROM device_readings dr
			JOIN iot_bind ib ON ib.target = 'device' AND ib.target_id = dr.device_id AND ib.target_code = dr.code
			JOIN iot_device d ON d.id = dr.device_id
			WHERE d.plant_id = ? AND d.target_type = 'plant_unit' AND d.target_id = ?
			AND ib.prop_code IN ? AND dr.ts >= ? ORDER BY dr.ts DESC LIMIT 1`
		if h.DB.Migrator().HasTable("iot_device") && h.DB.Migrator().HasColumn("device_readings", "q") && h.DB.Raw(query, plantID, sensor.UnitID, props, since).Scan(&row).Error == nil && !row.TS.IsZero() {
			return row.Value, row.Q, "iot_live", row.TS, true
		}
	}
	if h.DB.Migrator().HasTable("iot_bind") && h.DB.Migrator().HasTable("monitor_readings") && h.DB.Migrator().HasTable("monitor_points") {
		var row struct {
			Value float64
			Q     int
			TS    time.Time
		}
		err := h.DB.Raw(`SELECT mr.value, COALESCE(mr.q,0) AS q, mr.ts FROM monitor_readings mr
			JOIN monitor_points mp ON mp.id = mr.point_id
			JOIN iot_bind ib ON ib.target = 'monitor' AND ib.target_id = mp.id
			WHERE mp.plant_id = ? AND (ib.target_code = ? OR ib.prop_code = ? OR ib.prop_code = ?)
			AND mr.ts >= ? ORDER BY mr.ts DESC LIMIT 1`, plantID, sensor.IotPropHint, sensor.IotPropHint, strings.TrimPrefix(sensor.IotPropHint, "wwtp_unit."), since).Scan(&row).Error
		if err == nil && !row.TS.IsZero() {
			return row.Value, row.Q, "iot_live", row.TS, true
		}
	}
	var metric model.MetricPoint
	if err := h.DB.Where("plant_id = ? AND code = ? AND ts >= ?", plantID, sensor.Code, since).Order("ts desc").First(&metric).Error; err == nil {
		return metric.Value, 0, "metric_points", metric.TS, true
	}
	return 0, 0, "", time.Time{}, false
}

func wwApplyUnitReading(sensor *WwUnitSensor, value float64, q int, source string, at time.Time, ok bool) {
	if !ok {
		sensor.Source = "demo"
		return
	}
	sensor.Value, sensor.Q, sensor.Source, sensor.UpdatedAtTS = value, q, source, at
	if q == 1 || q == 5 || q == 6 {
		sensor.Status = "offline"
	} else if q != 0 || (sensor.HiLimit > 0 && value > sensor.HiLimit) || (sensor.LoLimit != 0 && value < sensor.LoLimit) {
		sensor.Status = "warn"
	} else {
		sensor.Status = "normal"
	}
}

func wwPermitMetric(factor string) string {
	return map[string]string{"cod": "cod_out", "nh3": "nh3_out", "tn": "tn_out", "tp": "tp_out", "ss": "ss_out", "ph": "ph_out", "bod5": "bod_out"}[factor]
}

func wwMonitorRate(measuredDays, periodDays int) float64 { return mdDayRate(measuredDays, periodDays) }

func wwWaterTerm(value float64, source string, inflow, ratio float64) (float64, string) {
	if source != "" {
		return value, source
	}
	return math.Round(inflow * ratio), "estimated"
}

func (h *H) wwMetricTotal(plantID uint, codes []string, start, end time.Time) (float64, string) {
	var pts []model.MetricPoint
	if err := h.DB.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts <= ?", plantID, codes, start, end).Order("ts").Find(&pts).Error; err != nil || len(pts) == 0 {
		return 0, ""
	}
	var total float64
	for _, p := range pts {
		total += p.Value
	}
	return math.Round(total), "metric_points"
}

// wwPlantInScope 解析查询参数 plantId；为空时取当前视角第一座可见厂。不在 PlantIDs 内返回 403。
func (h *H) wwPlantInScope(c *gin.Context) (uint, bool) {
	sc := mw.Get(c)
	ids := sc.PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 403, "当前视角无可见厂站")
		return 0, false
	}
	pid := ids[0]
	if pStr := c.Query("plantId"); pStr != "" {
		parsed, _ := strconv.Atoi(pStr)
		allowed := false
		for _, id := range ids {
			if id == uint(parsed) {
				allowed = true
				pid = id
				break
			}
		}
		if !allowed {
			resp.Fail(c, 403, "无权访问该厂站")
			return 0, false
		}
	}
	return pid, true
}

// wwProductionDetail 生产运行扩展详情（W01、W02、X34、W07、W11、W06/X01、X33、2D 工艺总图）。
func (h *H) wwProductionDetail(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	h.wwEnsureT25Seeds()

	var p model.Plant
	h.DB.First(&p, id)
	rk := c.DefaultQuery("range", "24h")
	now := time.Now().In(wwLoc())
	var start time.Time
	gran := "hour"
	switch rk {
	case "7d":
		start = now.Add(-7 * 24 * time.Hour)
	case "30d":
		start = now.Add(-30 * 24 * time.Hour)
		gran = "day"
	default:
		rk = "24h"
		start = now.Add(-24 * time.Hour)
	}

	// 1. W01 工艺测点矩阵 & W02/X34 专用模板 & X01 排泥回路 & X33 SV30
	var sensors []WwUnitSensor
	h.DB.Where("plant_id = ?", id).Order("id").Find(&sensors)
	for i := range sensors {
		v, q, src, at, ok := h.wwBoundUnitReading(id, sensors[i], now.Add(-24*time.Hour))
		wwApplyUnitReading(&sensors[i], v, q, src, at, ok)
	}
	matrixGroups := map[string][]WwUnitSensor{}
	stageOrder := []string{"预处理", "生物处理", "深度处理", "消毒", "污泥处理", "除臭"}
	tmplMap := map[string][]WwUnitSensor{}
	var sludgeSensors []WwUnitSensor
	var sv30Sensor *WwUnitSensor
	for i := range sensors {
		s := sensors[i]
		switch s.Group {
		case "matrix":
			matrixGroups[s.Stage] = append(matrixGroups[s.Stage], s)
		case "sludge_loop":
			sludgeSensors = append(sludgeSensors, s)
		case "svi":
			if s.Code == "sv30" {
				sv30Sensor = &sensors[i]
			}
		default:
			tmplMap[s.Group] = append(tmplMap[s.Group], s)
		}
	}
	var matrix []gin.H
	for _, st := range stageOrder {
		if items := matrixGroups[st]; len(items) > 0 {
			matrix = append(matrix, gin.H{"stage": st, "items": items})
		}
	}

	// 默认激活模板匹配 plants.process
	activeTmpl := "oxditch"
	switch p.Process {
	case "MBR":
		activeTmpl = "mbr"
	case "MBBR_IFAS":
		activeTmpl = "mbbr"
	case "AGS":
		activeTmpl = "ags"
	default:
		activeTmpl = "oxditch"
	}
	tmplMeta := []struct{ Key, Name, Desc string }{
		{"mbr", "MBR 膜生物反应器", "重点监控跨膜压差 TMP、膜通量、产水浊度与化学清洗周期"},
		{"mbbr", "MBBR / IFAS 移动床", "重点监控填料流化率、拦网压差与生物膜厚度"},
		{"ags", "AGS 好氧颗粒污泥", "重点监控周期阶段(曝/沉/排)、SVI5/SVI30 与颗粒粒径"},
		{"oxditch", "氧化沟 / 改良 AAO", "重点监控转刷频率、沟道流速、首末端 DO 梯度与缺氧容积占比"},
		{"daf", "高效气浮 (DAF)", "重点监控溶气压力、溶气回流比、刮渣机频率与出水 SS"},
		{"clothfilter", "纤维转盘滤池", "重点监控过滤液位差、反冲洗频次、滤布压差与滤后浊度"},
	}
	templates := make([]gin.H, 0, len(tmplMeta))
	for _, m := range tmplMeta {
		templates = append(templates, gin.H{
			"key": m.Key, "name": m.Name, "desc": m.Desc, "isPlantProcess": m.Key == activeTmpl,
			"sensors": tmplMap[m.Key],
		})
	}

	// 2. W07 厂内水量平衡。没有计量点时各分项明确标记估算。
	var inflowPts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts <= ?", id, "inflow", start, now).Order("ts").Find(&inflowPts)
	var totInflow float64
	for _, pt := range inflowPts {
		totInflow += pt.Value
	}
	inflowSource := "metric_points"
	if totInflow == 0 {
		inflowSource = "estimated"
		totInflow = p.Capacity * 10000 * (now.Sub(start).Hours() / 24) * 0.85
	}
	if totInflow == 0 {
		totInflow = 0
	}
	effVol, effSrc := h.wwMetricTotal(id, []string{"effluent", "flow_out", "outflow"}, start, now)
	reuseVol, reuseSrc := h.wwMetricTotal(id, []string{"reuse_flow"}, start, now)
	selfVol, selfSrc := h.wwMetricTotal(id, []string{"self_use", "selfuse_flow"}, start, now)
	sludgeVol, sludgeSrc := h.wwMetricTotal(id, []string{"sludge_waste_flow"}, start, now)
	effVol, effSrc = wwWaterTerm(effVol, effSrc, totInflow, .95)
	reuseVol, reuseSrc = wwWaterTerm(reuseVol, reuseSrc, totInflow, .028)
	selfVol, selfSrc = wwWaterTerm(selfVol, selfSrc, totInflow, .015)
	sludgeVol, sludgeSrc = wwWaterTerm(sludgeVol, sludgeSrc, totInflow, .006)
	residualVol, residualPct := wwBalanceResidual(totInflow, effVol, reuseVol, selfVol, sludgeVol)

	waterBalance := gin.H{
		"inflow": math.Round(totInflow), "effluent": effVol, "reuse": reuseVol, "sources": gin.H{"inflow": inflowSource, "effluent": effSrc, "reuse": reuseSrc, "selfUse": selfSrc, "sludgeLoss": sludgeSrc},
		"selfUse": selfVol, "sludgeLoss": sludgeVol,
		"residualM3": residualVol, "residualPct": residualPct,
		"formula": "闭合差 = 进水 − 出水 − 回用 − 厂内自用 − 污泥带走",
		"nodes": []gin.H{
			{"name": "进水总管"}, {"name": "厂内水处理主线"}, {"name": "达标出水排河"},
			{"name": "再生水回用"}, {"name": "厂内自用水"}, {"name": "剩余污泥带走"}, {"name": "计量闭合差"},
		},
		"links": []gin.H{
			{"source": "进水总管", "target": "厂内水处理主线", "value": math.Round(totInflow)},
			{"source": "厂内水处理主线", "target": "达标出水排河", "value": effVol},
			{"source": "厂内水处理主线", "target": "再生水回用", "value": reuseVol},
			{"source": "厂内水处理主线", "target": "厂内自用水", "value": selfVol},
			{"source": "厂内水处理主线", "target": "剩余污泥带走", "value": sludgeVol},
			{"source": "厂内水处理主线", "target": "计量闭合差", "value": math.Abs(residualVol)},
		},
	}

	// 3. W11 分单元电量与峰谷电量
	eCodes := []string{"power", "power_blower", "power_lift", "power_dewater", "power_dose"}
	var ePts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts <= ?", id, eCodes, start, now).Order("ts").Find(&ePts)
	bucketMap := map[string]map[string]float64{}
	eTotals := map[string]float64{}
	eSamples := map[string]int{}
	var peakKwh, flatKwh, valleyKwh float64
	for _, pt := range ePts {
		lt := pt.TS.In(wwLoc())
		dim := lt.Format("01-02 15时")
		if gran == "day" {
			dim = lt.Format("01-02")
		}
		if bucketMap[dim] == nil {
			bucketMap[dim] = map[string]float64{}
		}
		bucketMap[dim][pt.Code] += pt.Value
		eTotals[pt.Code] += pt.Value
		eSamples[pt.Code]++
		if pt.Code == "power" {
			hr := lt.Hour()
			switch {
			case (hr >= 8 && hr < 11) || (hr >= 17 && hr < 22):
				peakKwh += pt.Value
			case hr >= 23 || hr < 7:
				valleyKwh += pt.Value
			default:
				flatKwh += pt.Value
			}
		}
	}
	var dims []string
	for k := range bucketMap {
		dims = append(dims, k)
	}
	sort.Strings(dims)
	serBlower, serLift, serDewater, serDose, serOther := make([]float64, 0, len(dims)), make([]float64, 0, len(dims)), make([]float64, 0, len(dims)), make([]float64, 0, len(dims)), make([]float64, 0, len(dims))
	for _, dim := range dims {
		m := bucketMap[dim]
		tot := m["power"]
		sub := m["power_blower"] + m["power_lift"] + m["power_dewater"] + m["power_dose"]
		oth := math.Max(0, tot-sub)
		serBlower = append(serBlower, r1(m["power_blower"]))
		serLift = append(serLift, r1(m["power_lift"]))
		serDewater = append(serDewater, r1(m["power_dewater"]))
		serDose = append(serDose, r1(m["power_dose"]))
		serOther = append(serOther, r1(oth))
	}
	totPow := eTotals["power"]
	subSum := eTotals["power_blower"] + eTotals["power_lift"] + eTotals["power_dewater"] + eTotals["power_dose"]
	otherPow := math.Max(0, totPow-subSum)
	measuredItems := []gin.H{}
	estimatedItems := []gin.H{}
	energyNames := map[string]string{"power_blower": "鼓风曝气", "power_lift": "进水提升", "power_dewater": "污泥脱水", "power_dose": "加药系统"}
	for _, code := range []string{"power_blower", "power_lift", "power_dewater", "power_dose"} {
		item := gin.H{"code": code, "name": energyNames[code], "kwh": r1(eTotals[code]), "status": "missing", "quality": "no_meter", "source": "missing"}
		if eSamples[code] > 0 {
			item["status"], item["quality"], item["source"] = "measured", "valid", "metric_points"
			measuredItems = append(measuredItems, item)
		} else {
			estimatedItems = append(estimatedItems, item)
		}
	}
	estimatedItems = append(estimatedItems, gin.H{"code": "power_other", "name": "辅助照明及其他", "kwh": r1(otherPow), "status": "estimated", "quality": "residual_estimate", "source": "total_minus_submeters"})
	measuredTou := gin.H{"peakKwh": r1(peakKwh), "flatKwh": r1(flatKwh), "valleyKwh": r1(valleyKwh), "quality": "missing", "source": "missing"}
	if eSamples["power"] > 0 {
		measuredTou["quality"], measuredTou["source"] = "valid", "metric_points"
	}
	measuredCoverage := 0.0
	coveredMeters := 0
	for _, code := range eCodes {
		if eSamples[code] > 0 {
			coveredMeters++
		}
	}
	measuredCoverage = r1(float64(coveredMeters) / float64(len(eCodes)) * 100)
	blowerRatio, blowerSrc := h.wwMeasuredBlowerRatio(id)
	touSum := peakKwh + flatKwh + valleyKwh
	// 演示峰谷电价：峰 0.98 元/kWh，平 0.65，谷 0.34
	touCost := peakKwh*0.98 + flatKwh*0.65 + valleyKwh*0.34
	energySplit := gin.H{
		"totalPower": r1(totPow), "blowerRatio": r1(blowerRatio * 100), "blowerSource": blowerSrc,
		"quality":   gin.H{"status": "partial", "measuredCoveragePct": measuredCoverage, "meterCount": len(eCodes), "coveredMeterCount": coveredMeters},
		"measured":  gin.H{"items": measuredItems, "tou": measuredTou, "totalKwh": r1(totPow)},
		"estimated": gin.H{"items": estimatedItems, "tou": gin.H{"status": "unavailable", "reason": "缺少分时总电表读数，无法可靠推算峰平谷分布"}},
		"items": []gin.H{
			{"code": "power_blower", "name": "鼓风曝气", "kwh": r1(eTotals["power_blower"]), "pct": r1(eTotals["power_blower"] / math.Max(1, totPow) * 100)},
			{"code": "power_lift", "name": "进水提升", "kwh": r1(eTotals["power_lift"]), "pct": r1(eTotals["power_lift"] / math.Max(1, totPow) * 100)},
			{"code": "power_dewater", "name": "污泥脱水", "kwh": r1(eTotals["power_dewater"]), "pct": r1(eTotals["power_dewater"] / math.Max(1, totPow) * 100)},
			{"code": "power_dose", "name": "加药系统", "kwh": r1(eTotals["power_dose"]), "pct": r1(eTotals["power_dose"] / math.Max(1, totPow) * 100)},
			{"code": "power_other", "name": "辅助照明及其他", "kwh": r1(otherPow), "pct": r1(otherPow / math.Max(1, totPow) * 100)},
		},
		"series": gin.H{"t": dims, "blower": serBlower, "lift": serLift, "dewater": serDewater, "dose": serDose, "other": serOther},
		"tou": gin.H{
			"peakKwh": r1(peakKwh), "flatKwh": r1(flatKwh), "valleyKwh": r1(valleyKwh),
			"valleyPct": r1(valleyKwh / math.Max(1, touSum) * 100),
			"estCost":   r1(touCost),
			"quality":   measuredTou["quality"], "status": "measured", "source": measuredTou["source"],
			"note": "按厂站当地时区逐条读取 power 总表数据并按峰08-11/17-22、谷23-07、其余平归类；电价 0.98/0.65/0.34 元为演示费率（演示口径，非考核）。无总表读数时不估算峰平谷。",
		},
	}

	// 4. W06/X01 排泥控制回路 + X33 SV30/SVI
	slCur := 420.0
	slLevel := 1.05
	for _, s := range sludgeSensors {
		if s.Code == "sl_waste_flow" {
			slCur = s.Value
		} else if s.Code == "sl_level" {
			slLevel = s.Value
		}
	}
	slSug := math.Round(slCur * clampF(1+0.35*(slLevel-1.0), 0.75, 1.25))
	var slTS []string
	var slCurArr, slSugArr, slLvlArr []float64
	for i := -23; i <= 0; i++ {
		t := now.Add(time.Duration(i) * time.Hour)
		slTS = append(slTS, t.Format("15:04"))
		lv := r2(slLevel + 0.12*math.Sin(float64(i)/6))
		slLvlArr = append(slLvlArr, lv)
		slCurArr = append(slCurArr, r1(slCur*(0.96+0.04*math.Cos(float64(i)/5))))
		slSugArr = append(slSugArr, r1(slCur*clampF(1+0.35*(lv-1.0), 0.75, 1.25)))
	}
	sludgeLoop := gin.H{
		"sensors": sludgeSensors, "currentWaste": slCur, "suggestWaste": slSug,
		"unit": "m³/d", "guard": gin.H{"lo": 50, "hi": 2500, "status": "受控正常（演示只读）"},
		"series": gin.H{"t": slTS, "level": slLvlArr, "current": slCurArr, "suggest": slSugArr},
		"note":   "X01 排泥控制回路：依据二沉池泥位、MLSS 与储泥池液位给出剩余污泥排泥建议，采纳仅写入控制日志，不直接写 PLC",
	}

	var mlssPts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code = ? AND ts >= ?", id, "mlss", now.Add(-24*time.Hour)).Order("ts").Find(&mlssPts)
	sv30Val := 38.0
	if sv30Sensor != nil {
		sv30Val = sv30Sensor.Value
	}
	var sviT []string
	var sviSeries, sv30Series []float64
	latestMLSS := 3600.0
	for i, mp := range mlssPts {
		sviT = append(sviT, mp.TS.In(wwLoc()).Format("15:04"))
		v30 := r1(sv30Val + 1.8*math.Sin(float64(i)/4))
		sv30Series = append(sv30Series, v30)
		sviSeries = append(sviSeries, wwSVI(v30, mp.Value))
		latestMLSS = mp.Value
	}
	latestSVI := wwSVI(sv30Val, latestMLSS)
	sviObj := gin.H{
		"sv30": sv30Val, "mlss": r1(latestMLSS), "svi": latestSVI, "threshold": 150,
		"alarm": latestSVI > 150, "series": gin.H{"t": sviT, "sv30": sv30Series, "svi": sviSeries},
		"caliberNote": "演示口径，非考核：SVI = SV30(%) × 10000 ÷ MLSS(mg/L)；阈值 150 mL/g 为演示报警线（采纳周期 45–60 分钟）",
	}

	// 5. 2D 工艺流程总图数据
	var units []model.ProcessUnit
	h.DB.Where("plant_id = ?", id).Order("sort, id").Find(&units)
	var devAgg []struct {
		UnitID uint
		Status string
		N      int64
		AvgH   float64
	}
	h.DB.Model(&model.Device{}).Select("unit_id, status, count(*) as n, avg(health) as avg_h").
		Where("plant_id = ? AND station_type = ?", id, "plant").Group("unit_id, status").Scan(&devAgg)
	uDev := map[uint]struct {
		tot, run, fault int64
		hSum            float64
	}{}
	for _, a := range devAgg {
		x := uDev[a.UnitID]
		x.tot += a.N
		x.hSum += a.AvgH * float64(a.N)
		if a.Status == "running" {
			x.run += a.N
		} else if a.Status == "fault" {
			x.fault += a.N
		}
		uDev[a.UnitID] = x
	}
	latestVals, _ := h.TS.Latest(id, []string{"inflow", "cod_in", "do_avg", "mlss", "cod_out", "nh3_out", "tn_out", "tp_out", "ss_out", "cl_residual"})
	flowNodes := make([]gin.H, 0, len(units))
	for _, u := range units {
		d := uDev[u.ID]
		avgH := 90.0
		if d.tot > 0 {
			avgH = r1(d.hSum / float64(d.tot))
		}
		keyVal := "--"
		switch {
		case strings.Contains(u.Name, "泵房"):
			keyVal = fmt.Sprintf("%.0f m³/h", latestVals["inflow"])
		case strings.Contains(u.Name, "格栅") || strings.Contains(u.Name, "沉砂"):
			keyVal = fmt.Sprintf("COD %.0f mg/L", latestVals["cod_in"])
		case u.Stage == "生物处理" && !strings.Contains(u.Name, "二沉"):
			keyVal = fmt.Sprintf("DO %.2f · MLSS %.0f", latestVals["do_avg"], latestVals["mlss"])
		case strings.Contains(u.Name, "二沉"):
			keyVal = fmt.Sprintf("泥位 %.2f m", slLevel)
		case strings.Contains(u.Name, "沉淀"):
			keyVal = fmt.Sprintf("TP %.2f mg/L", latestVals["tp_out"])
		case strings.Contains(u.Name, "滤池"):
			keyVal = fmt.Sprintf("TN %.1f mg/L", latestVals["tn_out"])
		case strings.Contains(u.Name, "消毒"):
			keyVal = fmt.Sprintf("COD %.1f mg/L", latestVals["cod_out"])
		case strings.Contains(u.Name, "污泥"):
			keyVal = fmt.Sprintf("排泥 %.0f m³/d", slCur)
		}
		flowNodes = append(flowNodes, gin.H{
			"id": u.ID, "code": u.Code, "name": u.Name, "stage": u.Stage,
			"total": d.tot, "running": d.run, "fault": d.fault, "avgHealth": avgH, "keyParam": keyVal,
		})
	}

	resp.OK(c, gin.H{
		"plant": gin.H{
			"id": p.ID, "name": p.Name, "shortName": p.ShortName, "capacity": p.Capacity,
			"processCode": p.Process, "processName": seed.ProcessName[p.Process], "standard": p.Standard,
		},
		"range": rk, "matrix": matrix,
		"processPanel": gin.H{"activeTemplate": activeTmpl, "templates": templates},
		"waterBalance": waterBalance,
		"energySplit":  energySplit,
		"sludgeLoop":   sludgeLoop,
		"svi":          sviObj,
		"flow2d":       gin.H{"nodes": flowNodes},
	})
}

// wwQualityDetail 水质合规扩展：W03 q 标记带、W04 在线与化验比对（biz_lab_records）、W05 排污许可执行。
func (h *H) wwQualityDetail(c *gin.Context) {
	h.wwEnsureT25Seeds()
	sc := mw.Get(c)
	ids := sc.PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 403, "当前视角无可见厂站")
		return
	}
	pid := ids[0]
	if pStr := c.Query("plantId"); pStr != "" {
		parsed, _ := strconv.Atoi(pStr)
		allowed := false
		for _, id := range ids {
			if id == uint(parsed) {
				allowed = true
				pid = id
				break
			}
		}
		if !allowed {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 || days > 90 {
		days = 30
	}
	code := c.DefaultQuery("code", "cod_out")
	codeOK := false
	for _, cc := range complianceCodes {
		if cc == code {
			codeOK = true
			break
		}
	}
	if !codeOK {
		code = "cod_out"
	}

	var pl model.Plant
	h.DB.First(&pl, pid)
	names := h.plantNames(ids)
	now := time.Now().In(wwLoc())
	start := now.AddDate(0, 0, -days)

	permits := h.ckPermitsByPlant([]uint{pid})
	defLim := h.ckMetricDefLimits()
	dailyLim, instantLim := mdPermitDailyInstant(permits, pid, code, defLim[code])

	// 1. W03 在线值 + q 标记带
	var pts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts <= ?", pid, code, start, now).Order("ts").Find(&pts)
	qMap, qSource := h.wwQualityFlagsFor(pid, code, start, now)

	qLabels := map[int]struct{ code, name, color string }{
		0: {"N", "正常", "#34d399"},
		1: {"D", "缺测", "#64748b"},
		2: {"T", "超量程", "#f87171"},
		3: {"C", "恒值", "#fbbf24"},
		4: {"T", "突变", "#fb923c"},
		5: {"M", "维护/校准", "#a78bfa"},
		6: {"F", "仪表故障", "#ef4444"},
	}
	qCounts := map[string]int{"N": 0, "M": 0, "F": 0, "D": 0, "C": 0, "T": 0}
	type qPt struct {
		T     string  `json:"t"`
		Value float64 `json:"value"`
		Q     int     `json:"q"`
		Flag  string  `json:"flag"`
		Label string  `json:"label"`
	}
	type qBand struct {
		Start string `json:"start"`
		End   string `json:"end"`
		Q     int    `json:"q"`
		Flag  string `json:"flag"`
		Label string `json:"label"`
		Color string `json:"color"`
		Hours int    `json:"hours"`
		Note  string `json:"note"`
	}
	qSeries := make([]qPt, 0, len(pts))
	var bands []qBand
	var curBand *qBand
	validN := 0
	for _, pt := range pts {
		tLocal := pt.TS.In(wwLoc())
		tStr := tLocal.Format("01-02 15:00")
		qf, hasF := qMap[pt.TS.Truncate(time.Hour).Unix()]
		q := 0
		note := ""
		if hasF {
			q = qf.Q
			note = qf.Note
		}
		ql := qLabels[q]
		if ql.code == "" {
			ql = qLabels[0]
		}
		qCounts[ql.code]++
		if q == 0 {
			validN++
			if curBand != nil {
				bands = append(bands, *curBand)
				curBand = nil
			}
		} else {
			if curBand != nil && curBand.Q == q {
				curBand.End = tStr
				curBand.Hours++
			} else {
				if curBand != nil {
					bands = append(bands, *curBand)
				}
				curBand = &qBand{Start: tStr, End: tStr, Q: q, Flag: ql.code, Label: ql.name, Color: ql.color, Hours: 1, Note: note}
			}
		}
		qSeries = append(qSeries, qPt{T: tStr, Value: r2(pt.Value), Q: q, Flag: ql.code, Label: ql.name})
	}
	if curBand != nil {
		bands = append(bands, *curBand)
	}
	expectedN := days * 24
	if expectedN < len(pts) {
		expectedN = len(pts)
	}
	validRate := mdDayRate(validN, expectedN)

	// 2. W04 在线与化验比对（biz_lab_records 真实表 vs metric_points 日均）
	var labRecs []BizLabRecord
	labStartDay := start.Format("2006-01-02")
	h.DB.Where("plant_id = ? AND day >= ?", pid, labStartDay).Order("day desc, code").Find(&labRecs)
	demoLabCount := 0
	var onlinePts []model.MetricPoint
	compareCodes := []string{"cod_out", "nh3_out", "tn_out", "tp_out", "cod_in", "nh3_in"}
	h.DB.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts <= ?", pid, compareCodes, start, now).Find(&onlinePts)
	type dayCode struct{ day, code string }
	onDaySum := map[dayCode]float64{}
	onDayN := map[dayCode]int{}
	for _, pt := range onlinePts {
		dc := dayCode{pt.TS.In(wwLoc()).Format("2006-01-02"), pt.Code}
		onDaySum[dc] += pt.Value
		onDayN[dc]++
	}
	var defs []model.MetricDef
	h.DB.Where("code IN ?", compareCodes).Find(&defs)
	defName := map[string]string{}
	for _, d := range defs {
		defName[d.Code] = d.Name
	}

	var labPairs []gin.H
	var needCalib []gin.H
	var passPairs int
	calibSeen := map[string]bool{}
	for _, lr := range labRecs {
		if lr.Operator == "化验员" { // bizSeedReport legacy demo rows have a fixed operator label.
			demoLabCount++
			continue
		}
		dc := dayCode{lr.Day, lr.Code}
		n := onDayN[dc]
		if n == 0 {
			continue
		}
		onlineAvg := r2(onDaySum[dc] / float64(n))
		absDiff := math.Abs(onlineAvg - lr.Value)
		relDiff := r1(absDiff / math.Max(0.01, lr.Value) * 100)
		// HJ 355-2019 简化判定：常规相对误差 ≤ 15%；低浓度 TP≤0.5 时绝对误差 ≤0.05，氨氮≤2 时绝对误差 ≤0.3
		pass := relDiff <= 15.0
		if lr.Code == "tp_out" && lr.Value <= 0.5 {
			pass = absDiff <= 0.05 || relDiff <= 15.0
		} else if lr.Code == "nh3_out" && lr.Value <= 2.0 {
			pass = absDiff <= 0.3 || relDiff <= 15.0
		}
		if pass {
			passPairs++
		} else if !calibSeen[lr.Code] {
			calibSeen[lr.Code] = true
			needCalib = append(needCalib, gin.H{
				"code": lr.Code, "name": defName[lr.Code], "day": lr.Day,
				"onlineVal": onlineAvg, "labVal": lr.Value, "relDiffPct": relDiff,
				"advice": "超出 HJ 355-2019 比对误差允许范围，建议安排仪表校准并复测",
			})
		}
		labPairs = append(labPairs, gin.H{
			"day": lr.Day, "code": lr.Code, "name": defName[lr.Code],
			"onlineVal": onlineAvg, "labVal": lr.Value, "absDiff": r2(absDiff),
			"relDiffPct": relDiff, "pass": pass, "operator": lr.Operator,
		})
	}
	labPassRate := mdDayRate(passPairs, len(labPairs))

	// 3. W05 排污许可执行（8 因子）
	var pLimits []WwtpPermitLimit
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&pLimits)
	var flowPts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code = ? AND ts >= ? AND ts <= ?", pid, "inflow", start, now).Find(&flowPts)
	flowByDay := map[string]float64{}
	var totFlowM3 float64
	for _, fp := range flowPts {
		flowByDay[fp.TS.In(wwLoc()).Format("2006-01-02")] += fp.Value
		totFlowM3 += fp.Value
	}
	factorName := map[string]string{
		"cod": "化学需氧量 COD", "nh3": "氨氮 NH3-N", "tn": "总氮 TN", "tp": "总磷 TP",
		"bod5": "五日生化需氧量 BOD5", "ss": "悬浮物 SS", "ph": "pH 值", "fecal": "粪大肠菌群",
	}
	var allOutPts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts <= ?", pid, []string{"cod_out", "nh3_out", "tn_out", "tp_out", "ss_out", "ph_out", "bod_out"}, start, now).Find(&allOutPts)
	byCodeDay := map[string]map[string]*struct {
		sum float64
		n   int
		mx  float64
	}{}
	instOverByCode := map[string]int{}
	limByCode := map[string]WwtpPermitLimit{}
	for _, plim := range pLimits {
		if mc := wwPermitMetric(plim.Factor); mc != "" {
			limByCode[mc] = plim
		}
	}
	for _, pt := range allOutPts {
		if byCodeDay[pt.Code] == nil {
			byCodeDay[pt.Code] = map[string]*struct {
				sum float64
				n   int
				mx  float64
			}{}
		}
		dk := pt.TS.In(wwLoc()).Format("2006-01-02")
		b := byCodeDay[pt.Code][dk]
		if b == nil {
			b = &struct {
				sum float64
				n   int
				mx  float64
			}{}
			byCodeDay[pt.Code][dk] = b
		}
		b.sum += pt.Value
		b.n++
		if pt.Value > b.mx {
			b.mx = pt.Value
		}
		if il := limByCode[pt.Code].InstantLimit; il > 0 && pt.Value > il {
			instOverByCode[pt.Code]++
		}
	}

	var permitRows []gin.H
	for _, plim := range pLimits {
		mc := wwPermitMetric(plim.Factor)
		var avgVal, maxVal, actualTon, limitTon float64
		var overDaily, measDays int
		if mc != "" {
			var sumAll float64
			for _, b := range byCodeDay[mc] {
				if b.n == 0 {
					continue
				}
				measDays++
				dAvg := b.sum / float64(b.n)
				sumAll += dAvg
				if b.mx > maxVal {
					maxVal = b.mx
				}
				if plim.DailyLimit > 0 && dAvg > plim.DailyLimit {
					overDaily++
				}
			}
			if measDays > 0 {
				avgVal = r2(sumAll / float64(measDays))
			}
		}
		// 排放量估算(t) = 浓度(mg/L) × 水量(m³) / 1e6
		if plim.Factor != "ph" && plim.Factor != "fecal" && totFlowM3 > 0 && avgVal > 0 {
			actualTon = r2(avgVal * totFlowM3 / 1e6)
			limitTon = r2(plim.DailyLimit * totFlowM3 / 1e6)
		}
		monitorRate := wwMonitorRate(measDays, days)
		frequencyGap := plim.Factor == "bod5" || plim.Factor == "fecal"
		measurementSource := "metric_points"
		if mc == "" || measDays == 0 {
			measurementSource = "缺少有效出水监测记录"
		} else if frequencyGap {
			measurementSource = "metric_points；许可证化验频次未配置"
		}
		permitRows = append(permitRows, gin.H{
			"factor": plim.Factor, "name": factorName[plim.Factor],
			"dailyLimit": plim.DailyLimit, "instantLimit": plim.InstantLimit,
			"winterLimit": plim.WinterLimit, "winterTempC": plim.WinterTempC,
			"source": plim.Source, "avgVal": avgVal, "maxVal": r2(maxVal),
			"actualTon": actualTon, "limitTon": limitTon,
			"overDaily": overDaily, "instantOver": instOverByCode[mc],
			"selfMonitorRate": monitorRate, "dataGap": mc == "" || measDays == 0 || frequencyGap,
			"measurementSource": measurementSource,
			"completionBasis":   "近期间有有效监测记录天数 ÷ 期间日数；许可证化验频次未配置时仅供查缺，不作为正式履约率",
		})
	}

	var plantList []gin.H
	for _, idItem := range ids {
		plantList = append(plantList, gin.H{"id": idItem, "name": names[idItem]})
	}

	missingN := expectedN - len(pts)
	if missingN < 0 {
		missingN = 0
	}
	resp.OK(c, gin.H{
		"plant":  gin.H{"id": pl.ID, "name": pl.Name, "shortName": pl.ShortName, "standard": pl.Standard},
		"plants": plantList,
		"code":   code, "days": days,
		"qSummary": gin.H{
			"totalPoints": expectedN, "receivedPoints": len(pts), "missingPoints": missingN, "validPoints": validN, "validRate": validRate,
			"counts": qCounts, "dataSource": qSource,
			"dailyLimit": dailyLim, "instantLimit": instantLim,
			"basis": "HJ 356-2019 有效性判别与标记（N正常/M维护/F故障/D缺测/C恒值/T超限），有效率 = q=0条数 ÷ 应测条数",
		},
		"qSeries": qSeries, "qBands": bands,
		"labCompare": gin.H{
			"totalPairs": len(labPairs), "passPairs": passPairs, "passRate": labPassRate, "source": "biz_lab_records", "empty": len(labPairs) == 0, "demoCount": demoLabCount,
			"needCalibration": needCalib, "pairs": labPairs,
			"basis": "HJ 355-2019 在线与手工化验比对：常规相对偏差 ≤ 15%（低浓度 TP≤0.5mg/L 绝对差 ≤0.05、NH3≤2 绝对差 ≤0.3）",
		},
		"permitExec": gin.H{
			"list":   permitRows,
			"notice": "四项日均值与瞬时值对照 GB 18918 修改单及 wwtp_permit_limits，标注「待许可证核对」待正式副本核准",
		},
	})
}

// wwControlEval 控制效果评估：建议值对比实际值、节电量、节药量、减泥量与安全保护状态（X29）。
func (h *H) wwControlEval(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	h.wwEnsureT25Seeds()

	var pl model.Plant
	h.DB.First(&pl, id)
	var logs []WwControlLog
	h.DB.Where("plant_id = ?", id).Order("created_at desc").Limit(100).Find(&logs)
	if len(logs) == 0 {
		resp.OK(c, gin.H{"plant": gin.H{"id": id}, "days": 14, "empty": true, "message": "暂无真实控制采纳/调整日志，无法评估前后效果", "summary": gin.H{"logCount": 0, "adoptedCount": 0, "modifiedCount": 0, "adoptRate": 0, "caliberNote": "暂无真实控制日志"}, "byLoop": []gin.H{}, "dailySavings": []gin.H{}, "protections": []gin.H{}})
		return
	}

	var adoptedN, modifiedN int
	byLoopStats := map[string]struct {
		cnt        int
		maeSum     float64
		followSum  float64
		savePctSum float64
	}{}
	for _, lg := range logs {
		if lg.Mode == "采纳建议" {
			adoptedN++
		} else {
			modifiedN++
		}
		st := byLoopStats[lg.Loop]
		st.cnt++
		st.maeSum += math.Abs(lg.After - lg.Suggest)
		if lg.Suggest > 0 {
			st.followSum += math.Max(0, 1-math.Abs(lg.After-lg.Suggest)/lg.Suggest)
		}
		st.savePctSum += lg.SavingPct
		byLoopStats[lg.Loop] = st
	}

	// 计算 14 天基准消耗用于估算累计节电节药量（演示评估口径）
	now := time.Now().In(wwLoc())
	start14 := now.AddDate(0, 0, -14)
	var pts []model.MetricPoint
	h.DB.Where("plant_id = ? AND code IN ? AND ts >= ? AND ts <= ?", id, []string{"power", "pac", "carbon", "sludge"}, start14, now).Find(&pts)
	dayMap := map[string]map[string]float64{}
	tot14 := map[string]float64{}
	for _, pt := range pts {
		dk := pt.TS.In(wwLoc()).Format("01-02")
		if dayMap[dk] == nil {
			dayMap[dk] = map[string]float64{}
		}
		dayMap[dk][pt.Code] += pt.Value
		tot14[pt.Code] += pt.Value
	}
	aerRate := 0.0
	if st := byLoopStats["aeration"]; st.cnt > 0 && st.savePctSum > 0 {
		aerRate = clampF(st.savePctSum/float64(st.cnt)/100, 0.03, 0.18)
	}
	pacRate := 0.0
	if st := byLoopStats["pac"]; st.cnt > 0 && st.savePctSum > 0 {
		pacRate = clampF(st.savePctSum/float64(st.cnt)/100, 0.02, 0.18)
	}
	carbRate := 0.0
	if st := byLoopStats["carbon"]; st.cnt > 0 && st.savePctSum > 0 {
		carbRate = clampF(st.savePctSum/float64(st.cnt)/100, 0.02, 0.20)
	}
	sludgeRate := 0.0
	if st := byLoopStats["sludge"]; st.cnt > 0 && st.savePctSum > 0 {
		sludgeRate = clampF(st.savePctSum/float64(st.cnt)/100, 0.02, 0.16)
	}

	var dKeys []string
	for k := range dayMap {
		dKeys = append(dKeys, k)
	}
	sort.Strings(dKeys)
	var dailySavings []gin.H
	for i, dk := range dKeys {
		m := dayMap[dk]
		w := 0.92 + 0.16*math.Sin(float64(i)/3)
		dailySavings = append(dailySavings, gin.H{
			"day": dk, "powerSaveKwh": r1(m["power"] * aerRate * w),
			"pacSaveKg": r1(m["pac"] * pacRate * w), "carbonSaveKg": r1(m["carbon"] * carbRate * w),
		})
	}

	savedPower := r1(tot14["power"] * aerRate)
	savedPac := r1(tot14["pac"] * pacRate)
	savedCarbon := r1(tot14["carbon"] * carbRate)
	savedSludge := r1(tot14["sludge"] * sludgeRate)
	savedMoneyWan := r2((savedPower*0.65 + savedPac*2.2 + savedCarbon*3.5 + savedSludge*280) / 10000)

	// 各回路 14 日建议 vs 实际对比与保护边界
	bounds := map[string][2]float64{"aeration": {0.5, 4.0}, "pac": {1, 200}, "carbon": {1, 300}, "sludge": {50, 2500}}
	loopOrder := []string{"aeration", "pac", "carbon", "sludge"}
	var byLoop []gin.H
	var protections []gin.H
	var followSumAll float64
	var followLoopN int

	for _, lp := range loopOrder {
		meta := w2Loops[lp]
		st := byLoopStats[lp]
		mae, follow := 0.0, 0.0
		if st.cnt > 0 {
			mae = round(st.maeSum/float64(st.cnt), 3)
			follow = r1(st.followSum / float64(st.cnt) * 100)
			followSumAll += follow
			followLoopN++
		}
		loopSavePct := map[string]float64{"aeration": aerRate, "pac": pacRate, "carbon": carbRate, "sludge": sludgeRate}[lp] * 100
		// 构造 14 天建议 vs 实际均值对比系列
		var tsArr []string
		var beforeArr, sugArr, actArr []float64
		for i := len(logs) - 1; i >= 0; i-- {
			if logs[i].Loop != lp {
				continue
			}
			tsArr = append(tsArr, logs[i].CreatedAt.In(wwLoc()).Format("01-02 15:04"))
			beforeArr = append(beforeArr, round(logs[i].Before, 2))
			sugArr = append(sugArr, round(logs[i].Suggest, 2))
			actArr = append(actArr, round(logs[i].After, 2))
		}
		b := bounds[lp]
		byLoop = append(byLoop, gin.H{
			"loop": lp, "name": meta.name, "param": meta.param, "unit": meta.unit,
			"count": st.cnt, "mae": mae, "followRate": follow,
			"savePct": r1(loopSavePct),
			"series":  gin.H{"t": tsArr, "before": beforeArr, "suggest": sugArr, "actual": actArr},
		})
		protections = append(protections, gin.H{
			"loop": lp, "name": meta.name, "param": meta.param,
			"lo": b[0], "hi": b[1], "unit": meta.unit,
			"status": map[bool]string{true: "已记录", false: "暂无日志"}[st.cnt > 0], "autoFallback": "超限自动切回手动（仅记录日志，不向 PLC 下发）",
		})
	}

	avgFollow := 0.0
	if followLoopN > 0 {
		avgFollow = r1(followSumAll / float64(followLoopN))
	}
	adoptRate := 0.0
	if len(logs) > 0 {
		adoptRate = r1(float64(adoptedN) / float64(len(logs)) * 100)
	}

	resp.OK(c, gin.H{
		"plant": pl, "days": 14,
		"summary": gin.H{
			"logCount": len(logs), "adoptedCount": adoptedN, "modifiedCount": modifiedN,
			"adoptRate": adoptRate, "avgFollowRate": avgFollow,
			"savedPowerKwh": savedPower, "savedPowerPct": r1(aerRate * 100),
			"savedPacKg": savedPac, "savedCarbonKg": savedCarbon,
			"savedSludgeT": savedSludge, "savedMoneyWan": savedMoneyWan,
			"caliberNote": "演示口径，非考核：节电量/节药量/减泥量基于近14天实测消耗与采纳建议偏差对比估算",
		},
		"byLoop":       byLoop,
		"dailySavings": dailySavings,
		"protections":  protections,
	})
}

// wwAlarmAnchors 厂级 Twin3D 报警三维定位锚点（匹配工艺单元、故障设备及附近摄像头）。
func (h *H) wwAlarmAnchors(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var alarms []model.Alarm
	h.DB.Where("plant_id = ? AND status <> 'closed'", id).Order("level, created_at desc").Limit(30).Find(&alarms)
	var units []model.ProcessUnit
	h.DB.Where("plant_id = ?", id).Order("sort, id").Find(&units)
	var devs []model.Device
	h.DB.Where("plant_id = ? AND station_type = ?", id, "plant").Order("status = 'fault' desc, health").Find(&devs)
	var cams []AICamera
	h.DB.Where("plant_id = ?", id).Order("id").Find(&cams)

	findUnit := func(kws ...string) *model.ProcessUnit {
		for _, kw := range kws {
			for i := range units {
				if strings.Contains(units[i].Name, kw) || strings.Contains(units[i].Stage, kw) {
					return &units[i]
				}
			}
		}
		if len(units) > 0 {
			return &units[0]
		}
		return nil
	}

	anchors := make([]gin.H, 0, len(alarms))
	for _, al := range alarms {
		var u *model.ProcessUnit
		// 先直接按标题匹配工艺单元名
		for i := range units {
			if strings.Contains(al.Title, units[i].Name) || strings.Contains(al.Content, units[i].Name) {
				u = &units[i]
				break
			}
		}
		// 其次按设备名匹配
		var matchedDev *model.Device
		for i := range devs {
			if strings.Contains(al.Title, devs[i].Name) || strings.Contains(al.Title, devs[i].Code) || strings.Contains(al.Content, devs[i].Name) {
				matchedDev = &devs[i]
				if u == nil {
					for j := range units {
						if units[j].ID == devs[i].UnitID {
							u = &units[j]
							break
						}
					}
				}
				break
			}
		}
		// 再按类别与关键字兜底匹配单元
		if u == nil {
			txt := al.Title + " " + al.Content
			switch {
			case strings.Contains(txt, "格栅") || strings.Contains(txt, "进水") || strings.Contains(txt, "提升泵"):
				u = findUnit("泵房", "格栅", "预处理")
			case strings.Contains(txt, "风机") || strings.Contains(txt, "曝气") || strings.Contains(txt, "DO") || strings.Contains(txt, "氨氮") || strings.Contains(txt, "总氮") || strings.Contains(txt, "TN") || strings.Contains(txt, "SVI"):
				u = findUnit("生物", "MBR", "AGS", "IFAS")
			case strings.Contains(txt, "二沉") || strings.Contains(txt, "泥位") || strings.Contains(txt, "排泥"):
				u = findUnit("二沉", "污泥")
			case strings.Contains(txt, "TP") || strings.Contains(txt, "总磷") || strings.Contains(txt, "PAC") || strings.Contains(txt, "滤池"):
				u = findUnit("沉淀", "滤池", "深度处理")
			case strings.Contains(txt, "COD") || strings.Contains(txt, "余氯") || strings.Contains(txt, "消毒"):
				u = findUnit("消毒", "滤池", "沉淀")
			case strings.Contains(txt, "除臭") || strings.Contains(txt, "H2S") || strings.Contains(txt, "气体"):
				u = findUnit("除臭", "污泥", "泵房")
			case al.Category == "设备":
				for i := range devs {
					if devs[i].Status == "fault" {
						matchedDev = &devs[i]
						for j := range units {
							if units[j].ID == devs[i].UnitID {
								u = &units[j]
								break
							}
						}
						break
					}
				}
				if u == nil {
					u = findUnit("生物", "泵房")
				}
			case al.Category == "安全":
				u = findUnit("污泥", "除臭", "泵房")
			default:
				u = findUnit("生物", "消毒")
			}
		}
		if matchedDev == nil && u != nil {
			for i := range devs {
				if devs[i].UnitID == u.ID && devs[i].Status == "fault" {
					matchedDev = &devs[i]
					break
				}
			}
		}
		var matchedCam *AICamera
		if u != nil {
			for i := range cams {
				if strings.Contains(cams[i].Name, u.Name) || (cams[i].Location == "厂区" && strings.Contains(u.Name, strings.TrimPrefix(cams[i].Name, ""))) {
					matchedCam = &cams[i]
					break
				}
			}
		}
		if matchedCam == nil && len(cams) > 0 {
			matchedCam = &cams[0]
		}
		var unitID uint
		unitName := ""
		if u != nil {
			unitID, unitName = u.ID, u.Name
		}
		var devID uint
		devName := ""
		if matchedDev != nil {
			devID, devName = matchedDev.ID, matchedDev.Name
		}
		var camID uint
		camName := ""
		camOnline := false
		if matchedCam != nil {
			camID, camName, camOnline = matchedCam.ID, matchedCam.Name, matchedCam.Online
		}
		anchors = append(anchors, gin.H{
			"alarmId": al.ID, "level": al.Level, "category": al.Category, "source": al.Source,
			"title": al.Title, "content": al.Content, "status": al.Status, "createdAt": al.CreatedAt,
			"unitId": unitID, "unitName": unitName,
			"deviceId": devID, "deviceName": devName,
			"cameraId": camID, "cameraName": camName, "cameraOnline": camOnline,
		})
	}
	resp.OK(c, gin.H{"anchors": anchors})
}

// wwAskP0 A03 优先可问的指标。问数仍由 /ai/ask 按指标全名命中，这里只标注优先级。
var wwAskP0 = map[string]bool{
	"collection_rate": true, "foreign_water_ratio": true, "cod_out": true, "nh3_out": true,
	"tn_out": true, "tp_out": true, "inflow": true, "power": true, "valid_rate": true,
	"online_rate": true, "arrival_rate": true, "benchmark_score": true,
}

// wwPredictExt A02：出水氨氮/总氮/总磷 24h 预测提前量、排口溢流风险、设备剩余寿命（演示口径）。
func (h *H) wwPredictExt(c *gin.Context) {
	pid, ok := h.wwPlantInScope(c)
	if !ok {
		return
	}
	var pl model.Plant
	h.DB.First(&pl, pid)
	permits := h.ckPermitsByPlant([]uint{pid})
	defLim := h.ckMetricDefLimits()
	lim := h.w2Limits()
	fallback := map[string]float64{"nh3_out": 10, "tn_out": 20, "tp_out": 1}
	targets := []struct{ code, name string }{
		{"nh3_out", "出水氨氮"},
		{"tn_out", "出水总氮"},
		{"tp_out", "出水总磷"},
	}
	effluent := make([]gin.H, 0, len(targets))
	for _, tg := range targets {
		hist := h.aiHist(pid, tg.code, 15)
		fc := ai.SeasonalForecast(hist, 24, 7, 72)
		daily, instant := mdPermitDailyInstant(permits, pid, tg.code, defLim[tg.code])
		limit := instant
		if limit <= 0 {
			limit = lim[tg.code]
		}
		if limit <= 0 {
			limit = fallback[tg.code]
		}
		maeSum := 0.0
		n, hit := 0, 0
		for _, b := range fc.Backtest {
			maeSum += math.Abs(b.Actual - b.Pred)
			n++
			if (b.Actual <= limit) == (b.Pred <= limit) {
				hit++
			}
		}
		mae := 0.0
		if n > 0 {
			mae = r2(maeSum / float64(n))
		}
		lead := 24
		leadAt := ""
		for i, p := range fc.Points {
			if p.Yhat > limit {
				lead = i + 1
				leadAt = p.T.In(wwLoc()).Format("01-02 15:04")
				break
			}
		}
		pts := make([]gin.H, 0, len(fc.Points))
		for _, p := range fc.Points {
			pts = append(pts, gin.H{
				"t": p.T.In(wwLoc()).Format("01-02 15:04"), "yhat": r2(p.Yhat), "lo": r2(p.Lo), "hi": r2(p.Hi),
			})
		}
		effluent = append(effluent, gin.H{
			"code": tg.code, "name": tg.name, "method": fc.Method,
			"limit": r2(limit), "dailyLimit": r2(daily), "instantLimit": r2(instant),
			"mape": fc.MAPE, "accuracy": fc.Accuracy, "mae": mae,
			"hitRate": mdDayRate(hit, n), "leadHours": lead, "leadAt": leadAt, "horizon": 24,
			"forecast": pts,
		})
	}

	var ofs []model.Outfall
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&ofs)
	risks := make([]gin.H, 0)
	for _, o := range ofs {
		if !o.DryFlow && o.Kind != "cso" && o.Status != "abnormal" {
			continue
		}
		var why []string
		if o.DryFlow {
			why = append(why, "晴天有水")
		}
		if o.Kind == "cso" {
			why = append(why, "合流溢流口")
		}
		if o.Status == "abnormal" {
			why = append(why, "状态异常")
		}
		risks = append(risks, gin.H{
			"id": o.ID, "code": o.Code, "kind": o.Kind, "river": o.River,
			"lng": o.Lng, "lat": o.Lat, "dryFlow": o.DryFlow, "status": o.Status,
			"reason": strings.Join(why, "、"),
		})
	}

	var devs []model.Device
	h.DB.Where("plant_id = ? AND station_type = ?", pid, "plant").Order("health asc, id").Limit(12).Find(&devs)
	year := time.Now().Year()
	ruls := make([]gin.H, 0, len(devs))
	for _, d := range devs {
		age := 8.0
		if d.InstallYear > 0 {
			age = float64(year - d.InstallYear)
			if age < 0 {
				age = 0
			}
		}
		health := d.Health
		if health <= 0 {
			health = 80
		}
		remain := math.Max(0, 15*health/100-age*0.15)
		ruls = append(ruls, gin.H{
			"id": d.ID, "code": d.Code, "name": d.Name, "category": d.Category,
			"health": d.Health, "installYear": d.InstallYear, "status": d.Status,
			"remainYears": r1(remain),
		})
	}

	resp.OK(c, gin.H{
		"plant":         gin.H{"id": pl.ID, "name": pl.Name, "shortName": pl.ShortName},
		"effluent":      effluent,
		"overflowRisks": risks,
		"equipmentRul":  ruls,
		"caliberNote":   "演示口径，非考核：出水 NH3/TN/TP 用季节性朴素法预测 24 小时，提前量为首个预测值超过瞬时限值的小时；溢流风险取本厂晴天有水、合流口或异常排口；设备剩余寿命 = max(0, 15×健康度/100 − 役龄×0.15)，安装年缺失按 8 年。",
	})
}

// wwAskCatalog A03：列出 metric_defs 的口径与可直接用于 /ai/ask 的示例问题。字典不按厂站过滤。
func (h *H) wwAskCatalog(c *gin.Context) {
	mdMigrate(h)
	var defs []model.MetricDef
	h.DB.Order("category, code").Find(&defs)
	items := make([]gin.H, 0, len(defs))
	for _, d := range defs {
		items = append(items, gin.H{
			"code": d.Code, "name": d.Name, "unit": d.Unit, "agg": d.Agg,
			"category": d.Category, "caliber": d.Synonyms, "limit": d.Limit,
			"askExample": "近7天" + d.Name, "p0": wwAskP0[d.Code],
		})
	}
	resp.OK(c, gin.H{
		"items": items,
		"note":  "问数命中规则：问题需包含指标全名，或同义词里用英文逗号分隔的词。示例问题可直接用于 /ai/ask。本接口只列口径，不按厂站过滤。",
	})
}
