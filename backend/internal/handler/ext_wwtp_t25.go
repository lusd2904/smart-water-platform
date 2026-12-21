// ext_wwtp_t25.go 污水厂主态势：绑定实测、缺测、许可口径与只读控制评估。
// 包括：
//   - 工艺测点仅初始化定义；实时数值读取 I7 最新表，不生成历史业务值
//   - GET /wwtp/production/:id/detail（W01 测点矩阵、W02/X34 6套工艺模板、W07 水量平衡、W11 分单元/峰谷电量、W06/X01 排泥回路、X33 SV30/SVI、2D 工艺流程总图）
//   - GET /wwtp/quality/detail（W03 q 标记带、W04 biz_lab_records 化验比对、W05 wwtp_permit_limits 8因子许可执行）
//   - GET /wwtp/control/:id/eval（X29 建议值 vs 实际值、节电/节药/减泥效果评估与保护上下限）
//   - GET /wwtp/plants/:id/alarm-anchors（Twin3D 报警三维定位锚点）
//   - GET /wwtp/predict/ext（A02 出水 NH3/TN/TP 提前量、溢流风险、设备剩余寿命）
//   - GET /wwtp/ask/catalog（A03 可问指标口径与示例问题，问数页仍走 /ai/ask）
package handler

import (
	"encoding/json"
	"math"
	"os"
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
	"gorm.io/gorm"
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
		var plants []model.Plant
		h.DB.Order("id").Find(&plants)
		h.wwEnsureUnitSensors(plants)
		a.GET("/wwtp/production/:id/detail", h.wwProductionDetail)
		a.GET("/wwtp/quality/detail", h.wwQualityDetail)
		a.GET("/wwtp/control/:id/eval", h.wwControlEval)
		a.GET("/wwtp/plants/:id/alarm-anchors", h.wwAlarmAnchors)
		a.GET("/wwtp/predict/ext", h.wwPredictExt)
		a.GET("/wwtp/ask/catalog", h.wwAskCatalog)
	})
}

func wwLoc() *time.Location { return ckCST }

// wwEnsureT25Seeds retains its signature for other modules. Reads never seed measurements.
func (h *H) wwEnsureT25Seeds()                           {}
func (h *H) wwEnsureMetricExtSeeds(plants []model.Plant) {}
func (h *H) wwEnsureQualityFlags(plants []model.Plant)   {}

// wwEnsureUnitSensors initializes metadata only, once at route registration.
func (h *H) wwEnsureUnitSensors(plants []model.Plant) {
	for _, p := range plants {
		var count int64
		if h.DB.Model(&WwUnitSensor{}).Where("plant_id = ?", p.ID).Count(&count).Error != nil || count > 0 {
			continue
		}
		var units []model.ProcessUnit
		if h.DB.Where("plant_id = ?", p.ID).Order("sort, id").Find(&units).Error != nil {
			continue
		}
		find := func(words ...string) model.ProcessUnit {
			for _, u := range units {
				for _, word := range words {
					if strings.Contains(u.Name, word) || strings.Contains(u.Stage, word) {
						return u
					}
				}
			}
			return model.ProcessUnit{}
		}
		preU, bioU := find("格栅", "沉砂", "预处理"), find("生物", "AGS", "MBR", "IFAS")
		clarU, deepU := find("二沉"), find("滤池", "膜池", "深度处理")
		disU, sluU, odorU := find("消毒"), find("污泥"), find("除臭")
		specs := []struct {
			u                       model.ProcessUnit
			group, code, name, unit string
			lo, hi                  float64
			hint                    string
		}{
			{preU, "matrix", "screen_diff", "格栅前后液位差", "cm", 0, 25, "wwtp_unit.screen_diff"},
			{preU, "matrix", "ss_in", "进水悬浮物 SS", "mg/L", 0, 350, "wwtp_unit.ss_in"},
			{bioU, "matrix", "orp_anaerobic", "厌氧区 ORP", "mV", -450, -200, "wwtp_unit.orp_anaerobic"},
			{bioU, "matrix", "orp_anoxic", "缺氧区 ORP", "mV", -200, 0, "wwtp_unit.orp_anoxic"},
			{bioU, "matrix", "ph_anoxic", "缺氧区 pH", "无量纲", 6.5, 8.2, "wwtp_unit.ph_anoxic"},
			{bioU, "matrix", "no3_anoxic", "缺氧末 NO3-N", "mg/L", 0, 5.0, "wwtp_unit.no3_anoxic"},
			{bioU, "matrix", "do_aerobic_1", "好氧前段 DO", "mg/L", 1.0, 2.8, "wwtp_unit.do_aerobic_1"},
			{bioU, "matrix", "do_aerobic_2", "好氧中段 DO", "mg/L", 1.5, 3.0, "wwtp_unit.do_aerobic_2"},
			{bioU, "matrix", "do_aerobic_3", "好氧末段 DO", "mg/L", 1.5, 3.5, "wwtp_unit.do_aerobic_3"},
			{bioU, "matrix", "po4_bio", "生化池正磷酸盐", "mg/L", 0, 1.2, "wwtp_unit.po4_bio"},
			{bioU, "matrix", "ir_ratio", "内回流比(硝化液)", "%", 150, 350, "wwtp_unit.ir_ratio"},
			{bioU, "matrix", "ras_ratio", "外回流比(污泥)", "%", 50, 120, "wwtp_unit.ras_ratio"},
			{bioU, "matrix", "srt", "污泥龄 SRT", "d", 8, 25, "wwtp_unit.srt"},
			{bioU, "matrix", "air_branch_flow", "曝气支管空气流量", "m³/h", 200, 6000, "wwtp_unit.air_branch_flow"},
			{bioU, "matrix", "air_branch_press", "曝气支管压力", "kPa", 35, 75, "wwtp_unit.air_branch_press"},
			{bioU, "matrix", "air_valve_open", "调节阀开度", "%", 15, 95, "wwtp_unit.air_valve_open"},
			{bioU, "matrix", "blower_flow", "鼓风机风量", "m³/min", 20, 400, "wwtp_meter.blower_flow"},
			{bioU, "matrix", "blower_press", "风机出口压力", "kPa", 45, 80, "wwtp_meter.blower_press"},
			{clarU, "matrix", "sludge_level", "二沉池泥位", "m", 0.2, 1.6, "wwtp_unit.sludge_level"},
			{clarU, "matrix", "clar_ss_out", "二沉池出水 SS", "mg/L", 0, 15, "wwtp_unit.clar_ss_out"},
			{sluU, "matrix", "sludge_tank_lvl", "储泥池液位", "m", 0.5, 4.2, "wwtp_unit.sludge_tank_lvl"},
			{sluU, "matrix", "sludge_valve", "排泥电动阀开度", "%", 0, 100, "wwtp_unit.sludge_valve"},
			{disU, "matrix", "cl_residual", "消毒出水余氯", "mg/L", 0.1, 1.5, "wwtp_unit.cl_residual"},
			{disU, "matrix", "naclo_flow", "次氯酸钠投加流量", "L/h", 0, 150, "wwtp_unit.naclo_flow"},
			{disU, "matrix", "uv_intensity", "紫外线透射/强度", "mW/cm²", 20, 60, "wwtp_unit.uv_intensity"},
			{odorU, "matrix", "odor_h2s", "除臭排放口 H2S", "ppm", 0, 5.0, "wwtp_unit.odor_h2s"},
			{odorU, "matrix", "odor_nh3", "除臭排放口 NH3", "ppm", 0, 15.0, "wwtp_unit.odor_nh3"},
			{deepU, "matrix", "reuse_flow", "再生水回用流量", "m³/h", 0, 1500, "wwtp_unit.reuse_flow"},
			{deepU, "mbr", "mbr_tmp", "跨膜压差 TMP", "kPa", 2, 35, "wwtp_unit.mbr_tmp"},
			{deepU, "mbr", "mbr_flux", "膜通量", "LMH", 8, 25, "wwtp_unit.mbr_flux"},
			{deepU, "mbr", "mbr_turb", "膜产水浊度", "NTU", 0, 0.5, "wwtp_unit.mbr_turb"},
			{deepU, "mbr", "mbr_clean_h", "距下次化学清洗", "h", 12, 240, "wwtp_unit.mbr_clean_h"},
			{bioU, "mbbr", "mbbr_fluid", "填料流化率", "%", 70, 100, "wwtp_unit.mbbr_fluid"},
			{bioU, "mbbr", "mbbr_screen_dp", "拦截筛网压差", "kPa", 0, 5.0, "wwtp_unit.mbbr_screen_dp"},
			{bioU, "mbbr", "mbbr_biofilm", "生物膜厚度", "μm", 100, 500, "wwtp_unit.mbbr_biofilm"},
			{bioU, "mbbr", "mbbr_fill", "填料填充比", "%", 25, 65, "wwtp_unit.mbbr_fill"},
			{bioU, "ags", "ags_phase", "SBR周期阶段(1曝/2沉/3排)", "阶段", 1, 3, "wwtp_unit.ags_phase"},
			{bioU, "ags", "ags_rem_min", "当前阶段剩余时长", "min", 0, 120, "wwtp_unit.ags_rem_min"},
			{bioU, "ags", "ags_svi5", "颗粒污泥 SVI5", "mL/g", 30, 90, "wwtp_unit.ags_svi5"},
			{bioU, "ags", "ags_svi30", "颗粒污泥 SVI30", "mL/g", 25, 80, "wwtp_unit.ags_svi30"},
			{bioU, "ags", "ags_diam", "好氧颗粒平均粒径", "mm", 0.5, 2.5, "wwtp_unit.ags_diam"},
			{bioU, "oxditch", "ox_brush_freq", "转刷/微曝运行频率", "Hz", 25, 50, "wwtp_unit.ox_brush_freq"},
			{bioU, "oxditch", "ox_velocity", "沟道混合液流速", "m/s", 0.25, 0.5, "wwtp_unit.ox_velocity"},
			{bioU, "oxditch", "ox_do_grad", "首末端 DO 梯度", "mg/L", 0.5, 3.0, "wwtp_unit.ox_do_grad"},
			{bioU, "oxditch", "ox_anoxic_pct", "缺氧段容积占比", "%", 20, 45, "wwtp_unit.ox_anoxic_pct"},
			{deepU, "daf", "daf_press", "溶气罐压力", "MPa", 0.30, 0.55, "wwtp_unit.daf_press"},
			{deepU, "daf", "daf_recycle", "溶气水回流比", "%", 10, 30, "wwtp_unit.daf_recycle"},
			{deepU, "daf", "daf_scraper_hz", "刮渣机运行频率", "Hz", 10, 50, "wwtp_unit.daf_scraper_hz"},
			{deepU, "daf", "daf_ss", "气浮出水 SS", "mg/L", 0, 10, "wwtp_unit.daf_ss"},
			{deepU, "clothfilter", "cf_headloss", "纤维转盘过滤液位差", "m", 0.05, 0.45, "wwtp_unit.cf_headloss"},
			{deepU, "clothfilter", "cf_backwash", "反冲洗频次", "次/h", 0.5, 6, "wwtp_unit.cf_backwash"},
			{deepU, "clothfilter", "cf_dp", "滤布运行压差", "kPa", 0, 6.0, "wwtp_unit.cf_dp"},
			{deepU, "clothfilter", "cf_turb", "滤后出水浊度", "NTU", 0, 2.0, "wwtp_unit.cf_turb"},
			{clarU, "sludge_loop", "sl_level", "二沉池泥水界面", "m", 0.2, 1.6, "wwtp_unit.sludge_level"},
			{clarU, "sludge_loop", "sl_ss_out", "二沉池出水 SS", "mg/L", 0, 15, "wwtp_unit.clar_ss_out"},
			{sluU, "sludge_loop", "sl_tank_lvl", "储泥池液位", "m", 0.5, 4.2, "wwtp_unit.sludge_tank_lvl"},
			{sluU, "sludge_loop", "sl_valve", "排泥阀开度", "%", 10, 95, "wwtp_unit.sludge_valve"},
			{sluU, "sludge_loop", "sl_waste_flow", "剩余污泥排出量", "m³/d", 50, 2500, "wwtp_unit.sludge_waste_flow"},
			{bioU, "svi", "sv30", "30分钟沉降比 SV30", "%", 15, 50, "wwtp_unit.sv30"},
		}
		rows := make([]WwUnitSensor, 0, len(specs))
		for _, m := range specs {
			rows = append(rows, WwUnitSensor{PlantID: p.ID, UnitID: m.u.ID, UnitName: m.u.Name, Stage: m.u.Stage, Group: m.group, Code: m.code, Name: m.name, Unit: m.unit, LoLimit: m.lo, HiLimit: m.hi, Source: "missing", Status: "offline", Q: int(iotQMissing), IotPropHint: m.hint, UpdatedAtTS: time.Now()})
		}
		if len(rows) > 0 {
			h.DB.CreateInBatches(&rows, 300)
		}
	}
}

// t29wwBinding identifies one exact point and its actual device asset.
type t29wwBinding struct {
	PointID                                              uint
	PointCode, IotCode, PropCode, ProductKey, TargetType string
	TargetID                                             uint
	SampleSec                                            int
	Unit, Kind, Agg                                      string
}
type t29wwReading struct {
	Value  *float64   `json:"value"`
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	Q      int8       `json:"q"`
	State  string     `json:"state"`
	Origin string     `json:"origin,omitempty"`
}
type t29wwSample struct {
	PointID uint
	TS      time.Time
	Value   *float64
	Q       int8
	Source  string
	RecvTS  time.Time
}
type t29wwData struct {
	Bindings []t29wwBinding
	Latest   map[uint]t29i7IotPointLatest
	History  map[uint][]t29wwSample
}

func t29wwMissing(state string) t29wwReading {
	return t29wwReading{Source: "missing", Q: iotQMissing, State: state}
}
func t29wwFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func t29wwFreshFor(sec int) time.Duration {
	age := 15 * time.Minute
	if sec > 0 && time.Duration(sec)*3*time.Second > age {
		age = time.Duration(sec) * 3 * time.Second
	}
	return age
}
func t29wwLatest(row t29i7IotPointLatest, b t29wwBinding, now time.Time) t29wwReading {
	r := t29wwMissing("missing")
	r.Q, r.Origin = row.Q, row.Source
	if !row.RecvTS.IsZero() {
		at := row.RecvTS
		r.AsOf = &at
	}
	sec := b.SampleSec
	if sec <= 0 {
		sec = row.SampleSec
	}
	switch {
	case row.Source != "mqtt":
		r.State = "non_measured"
	case row.Q != iotQOK:
		r.State = "quality_error"
	case row.RecvTS.IsZero() || row.RecvTS.After(now) || now.Sub(row.RecvTS) > t29wwFreshFor(sec):
		r.State = "stale"
	case row.Value == nil || !t29wwFinite(*row.Value):
		r.State = "missing"
	default:
		v := *row.Value
		r.Value = &v
		r.Source = "measured"
		r.State = "measured"
	}
	return r
}
func t29wwLoad(db *gorm.DB, plantID uint, start, now time.Time) t29wwData {
	out := t29wwData{Latest: map[uint]t29i7IotPointLatest{}, History: map[uint][]t29wwSample{}}
	if db == nil || plantID == 0 {
		return out
	}
	var latest []t29i7IotPointLatest
	if db.Raw("SELECT * FROM iot_point_latest WHERE plant_id = ?", plantID).Scan(&latest).Error != nil {
		return out
	}
	var bindings []t29wwBinding
	if db.Raw(`SELECT b.target_id AS point_id,b.target_code AS point_code,b.iot_code,b.prop_code,
 d.product_key,d.target_type,d.target_id,COALESCE(p.sample_sec,0) AS sample_sec,p.unit,p.kind,
 (SELECT mb.agg FROM iot_bind mb WHERE mb.iot_code=b.iot_code AND mb.prop_code=b.prop_code AND mb.target='metric' AND mb.target_id=d.plant_id LIMIT 1) AS agg
 FROM iot_bind b JOIN iot_device d ON d.iot_code=b.iot_code
 JOIN monitor_points m ON m.id=b.target_id AND m.plant_id=d.plant_id AND m.code=b.target_code
 LEFT JOIN iot_property p ON p.product_key=d.product_key AND p.code=b.prop_code
 WHERE b.target='monitor' AND d.plant_id=?`, plantID).Scan(&bindings).Error != nil {
		return out
	}
	counts := map[uint]int{}
	for _, b := range bindings {
		counts[b.PointID]++
	}
	ids := []uint{}
	for _, b := range bindings {
		if counts[b.PointID] == 1 {
			out.Bindings = append(out.Bindings, b)
			ids = append(ids, b.PointID)
		}
	}
	for _, row := range latest {
		for _, b := range out.Bindings {
			if row.PlantID == plantID && row.PointID == b.PointID && row.PointCode == b.PointCode && (row.IotCode == "" || row.IotCode == b.IotCode) && (row.PropCode == "" || row.PropCode == b.PropCode) {
				out.Latest[b.PointID] = row
			}
		}
	}
	if len(ids) == 0 {
		return out
	}
	var samples []t29wwSample
	// SELECT * permits legacy history, but missing per-row source/recv_ts makes
	// those rows ineligible. A good current MQTT row cannot certify old seeds.
	if db.Raw("SELECT * FROM monitor_readings WHERE point_id IN ? AND ts >= ? AND ts < ? ORDER BY ts", ids, start, now).Scan(&samples).Error == nil {
		for _, v := range samples {
			if !v.RecvTS.After(now) {
				out.History[v.PointID] = append(out.History[v.PointID], v)
			}
		}
	}
	for _, b := range out.Bindings {
		row, ok := out.Latest[b.PointID]
		if !ok || row.DevTS == nil || row.DevTS.Before(start) || !row.DevTS.Before(now) {
			continue
		}
		duplicate := false
		for _, v := range out.History[b.PointID] {
			if v.TS.Equal(*row.DevTS) {
				duplicate = true
				break
			}
		}
		if !duplicate && !row.RecvTS.After(now) {
			out.History[b.PointID] = append(out.History[b.PointID], t29wwSample{PointID: b.PointID, TS: *row.DevTS, Value: row.Value, Q: row.Q, Source: row.Source, RecvTS: row.RecvTS})
		}
	}
	return out
}
func t29wwSelect(data t29wwData, accept func(t29wwBinding) bool) (t29wwBinding, bool) {
	var chosen t29wwBinding
	n := 0
	for _, b := range data.Bindings {
		if accept(b) {
			chosen = b
			n++
		}
	}
	return chosen, n == 1
}
func t29wwRead(data t29wwData, b t29wwBinding, ok bool, now time.Time) t29wwReading {
	if !ok {
		return t29wwMissing("unbound_or_ambiguous")
	}
	row, exists := data.Latest[b.PointID]
	if !exists {
		return t29wwMissing("missing")
	}
	return t29wwLatest(row, b, now)
}
func t29wwUnitBinding(data t29wwData, sensor WwUnitSensor) (t29wwBinding, bool) {
	product, prop, _ := strings.Cut(sensor.IotPropHint, ".")
	// No generic DO/ORP aliases for zonal values, and SVI is not SV30.
	aliases := map[string]string{"mbr_tmp": "tmp", "mbr_flux": "flux", "sl_level": "sludge_level", "sl_tank_lvl": "sludge_tank_level", "cl_residual": "cl", "uv_intensity": "uv", "odor_h2s": "h2s", "odor_nh3": "nh3"}
	return t29wwSelect(data, func(b t29wwBinding) bool {
		return sensor.UnitID > 0 && b.TargetType == "plant_unit" && b.TargetID == sensor.UnitID && b.ProductKey == product && (b.PropCode == prop || b.PointCode == sensor.Code || b.PointCode == sensor.IotPropHint || (aliases[sensor.Code] != "" && b.PropCode == aliases[sensor.Code]))
	})
}
func t29wwMetricBinding(data t29wwData, pid uint, code string) (t29wwBinding, bool) {
	aliases := map[string]string{"inflow": "flow_in", "effluent": "flow_out", "outflow": "flow_out", "power_blower": "power_blow", "pac": "flow_pac", "carbon": "flow_carbon"}
	prop := code
	if v := aliases[code]; v != "" {
		prop = v
	}
	return t29wwSelect(data, func(b t29wwBinding) bool {
		return b.TargetType == "plant" && b.TargetID == pid && (b.ProductKey == "wwtp_inout" || b.ProductKey == "wwtp_meter") && b.PropCode == prop
	})
}
func (h *H) wwBoundUnitReading(pid uint, sensor WwUnitSensor, since time.Time) (float64, int, string, time.Time, bool) {
	now := time.Now()
	data := t29wwLoad(h.DB, pid, since, now)
	b, ok := t29wwUnitBinding(data, sensor)
	r := t29wwRead(data, b, ok, now)
	at := time.Time{}
	if r.AsOf != nil {
		at = *r.AsOf
	}
	if r.Value == nil {
		return 0, int(r.Q), r.Source, at, false
	}
	return *r.Value, int(r.Q), r.Source, at, true
}
func wwApplyUnitReading(s *WwUnitSensor, v float64, q int, source string, at time.Time, ok bool) {
	s.Value, s.Q, s.Source, s.UpdatedAtTS, s.Status = 0, q, "missing", at, "offline"
	if !ok || source != "measured" || q != int(iotQOK) || !t29wwFinite(v) {
		return
	}
	s.Value, s.Source, s.Status = v, "measured", "normal"
	if (s.HiLimit > 0 && v > s.HiLimit) || (s.LoLimit != 0 && v < s.LoLimit) {
		s.Status = "warn"
	}
}

type t29wwSensor struct {
	WwUnitSensor
	Value  *float64   `json:"value"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	State  string     `json:"state"`
}

func t29wwSensorView(s WwUnitSensor, r t29wwReading) t29wwSensor {
	at := time.Time{}
	if r.AsOf != nil {
		at = *r.AsOf
	}
	v := 0.0
	if r.Value != nil {
		v = *r.Value
	}
	wwApplyUnitReading(&s, v, int(r.Q), r.Source, at, r.Value != nil)
	return t29wwSensor{WwUnitSensor: s, Value: r.Value, IsDemo: r.IsDemo, AsOf: r.AsOf, State: r.State}
}
func t29wwSampleGood(s t29wwSample, b t29wwBinding) bool {
	return s.Source == "mqtt" && s.Q == iotQOK && s.Value != nil && t29wwFinite(*s.Value) && !s.RecvTS.IsZero() && !s.RecvTS.Before(s.TS.Add(-time.Minute)) && s.RecvTS.Sub(s.TS) <= t29wwFreshFor(b.SampleSec)
}

// Complete quantities require provenance on every configured interval.
func t29wwQuantity(data t29wwData, b t29wwBinding, ok bool, start, end time.Time) t29wwReading {
	r := t29wwMissing("incomplete_or_unverified_history")
	if !ok || b.SampleSec <= 0 || !end.After(start) {
		return r
	}
	rate := b.Unit == "m³/h" || b.Unit == "m3/h" || b.Unit == "kW"
	interval := b.Kind == "accum" && b.Agg == "sum" && (b.Unit == "kWh" || b.Unit == "m³" || b.Unit == "m3" || b.Unit == "kg")
	if !rate && !interval {
		r.State = "unknown_meter_basis"
		return r
	}
	slots := map[int64]float64{}
	bad := map[int64]bool{}
	var at time.Time
	for _, s := range data.History[b.PointID] {
		if s.TS.Before(start) || !s.TS.Before(end) {
			continue
		}
		slot := int64(s.TS.Sub(start).Seconds()) / int64(b.SampleSec)
		if !t29wwSampleGood(s, b) || *s.Value < 0 {
			bad[slot] = true
			continue
		}
		if _, exists := slots[slot]; exists {
			bad[slot] = true
			continue
		}
		slots[slot] = *s.Value
		if s.RecvTS.After(at) {
			at = s.RecvTS
		}
	}
	expected := int(math.Ceil(end.Sub(start).Seconds() / float64(b.SampleSec)))
	if len(slots) != expected || len(bad) > 0 {
		return r
	}
	sum := 0.0
	for _, v := range slots {
		if rate {
			v *= float64(b.SampleSec) / 3600
		}
		sum += v
	}
	if !t29wwFinite(sum) {
		return r
	}
	sum = r2(sum)
	return t29wwReading{Value: &sum, Source: "measured", AsOf: &at, Q: iotQOK, State: "complete"}
}
func t29wwTotal(data t29wwData, pid uint, codes []string, start, end time.Time) t29wwReading {
	var b t29wwBinding
	n := 0
	seen := map[uint]bool{}
	for _, code := range codes {
		candidate, ok := t29wwMetricBinding(data, pid, code)
		if ok && !seen[candidate.PointID] {
			b = candidate
			n++
			seen[b.PointID] = true
		}
	}
	return t29wwQuantity(data, b, n == 1, start, end)
}
func (h *H) wwMetricTotal(pid uint, codes []string, start, end time.Time) (float64, string) {
	r := t29wwTotal(t29wwLoad(h.DB, pid, start, end), pid, codes, start, end)
	if r.Value == nil {
		return 0, "missing"
	}
	return *r.Value, r.Source
}
func wwWaterTerm(value float64, source string, inflow, ratio float64) (float64, string) {
	if source == "measured" && t29wwFinite(value) {
		return value, source
	}
	return 0, "missing"
}
func wwBalanceResidual(inflow, effluent, reuse, selfUse, sludge float64) (m3, pct float64) {
	m3 = r2(inflow - effluent - reuse - selfUse - sludge)
	if inflow > 0 {
		pct = r2(m3 / inflow * 100)
	}
	return
}
func wwSVI(sv30, mlss float64) float64 {
	if mlss <= 0 || sv30 < 0 {
		return 0
	}
	return r1(sv30 * 10000 / mlss)
}
func (h *H) wwMeasuredBlowerRatio(pid uint) (float64, string) {
	now := time.Now()
	start := now.Add(-24 * time.Hour)
	data := t29wwLoad(h.DB, pid, start, now)
	total, blower := t29wwTotal(data, pid, []string{"power"}, start, now), t29wwTotal(data, pid, []string{"power_blower"}, start, now)
	if total.Value == nil || blower.Value == nil || *total.Value <= 0 || *blower.Value > *total.Value {
		return 0, "missing"
	}
	return r2(*blower.Value / *total.Value), "measured"
}
func (h *H) wwQualityFlagsFor(pid uint, code string, start, end time.Time) (map[int64]WwQualityFlag, string) {
	out := map[int64]WwQualityFlag{}
	data := t29wwLoad(h.DB, pid, start, end)
	b, ok := t29wwMetricBinding(data, pid, code)
	if !ok {
		return out, "missing"
	}
	flags := map[int8]string{iotQOK: "N", iotQMissing: "D", iotQRange: "T", iotQFlat: "C", iotQSpike: "T", iotQMaint: "M", iotQFault: "F"}
	for _, s := range data.History[b.PointID] {
		if s.Source != "mqtt" || s.RecvTS.IsZero() || s.RecvTS.After(end) {
			continue
		}
		ts := s.TS.Truncate(time.Hour)
		out[ts.Unix()] = WwQualityFlag{PlantID: pid, Code: code, TS: ts, Q: int(s.Q), FlagCode: flags[s.Q], Note: "绑定 MQTT 点位质量位"}
	}
	if len(out) == 0 {
		return out, "missing"
	}
	return out, "measured"
}
func wwPermitMetric(factor string) string {
	return map[string]string{"cod": "cod_out", "nh3": "nh3_out", "tn": "tn_out", "tp": "tp_out", "ss": "ss_out", "ph": "ph_out", "bod5": "bod_out", "fecal": "fecal_out"}[factor]
}
func wwMonitorRate(measuredDays, periodDays int) float64 { return mdDayRate(measuredDays, periodDays) }
func (h *H) wwPlantInScope(c *gin.Context) (uint, bool) {
	ids := mw.Get(c).PlantIDs
	if len(ids) == 0 {
		resp.Fail(c, 403, "当前视角无可见厂站")
		return 0, false
	}
	if raw := c.Query("plantId"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 64)
		if err == nil {
			for _, id := range ids {
				if uint64(id) == n {
					return id, true
				}
			}
		}
		resp.Fail(c, 403, "无权访问该厂站")
		return 0, false
	}
	return ids[0], true
}
func t29wwPathInScope(c *gin.Context) (uint, bool) {
	n, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err == nil && n > 0 {
		for _, id := range mw.Get(c).PlantIDs {
			if uint64(id) == n {
				return id, true
			}
		}
	}
	resp.Fail(c, 403, "无权访问该厂站")
	return 0, false
}
func t29wwMeta(items ...t29wwReading) (string, *time.Time) {
	var at *time.Time
	for _, r := range items {
		if r.Value == nil || r.Source != "measured" {
			return "missing", nil
		}
		if r.AsOf != nil && (at == nil || r.AsOf.After(*at)) {
			at = r.AsOf
		}
	}
	if len(items) == 0 {
		return "missing", nil
	}
	return "measured", at
}
func t29wwWaterBalance(data t29wwData, pid uint, start, end time.Time) gin.H {
	names := []string{"inflow", "effluent", "reuse", "selfUse", "sludgeLoss"}
	codes := [][]string{{"inflow"}, {"effluent", "outflow", "flow_out"}, {"reuse_flow"}, {"self_use", "selfuse_flow"}, {"sludge_waste_flow"}}
	readings := make([]t29wwReading, len(names))
	out := gin.H{}
	sources := gin.H{}
	terms := gin.H{}
	for i, name := range names {
		readings[i] = t29wwTotal(data, pid, codes[i], start, end)
		out[name] = readings[i].Value
		sources[name] = readings[i].Source
		terms[name] = readings[i]
	}
	source, at := t29wwMeta(readings...)
	var residual, pct, absResidual *float64
	if source == "measured" {
		a, b := wwBalanceResidual(*readings[0].Value, *readings[1].Value, *readings[2].Value, *readings[3].Value, *readings[4].Value)
		residual = &a
		if *readings[0].Value > 0 {
			pct = &b
		}
		v := math.Abs(a)
		absResidual = &v
	}
	nodes := []gin.H{{"name": "进水总管"}, {"name": "厂内水处理主线"}, {"name": "达标出水排河"}, {"name": "再生水回用"}, {"name": "厂内自用水"}, {"name": "剩余污泥带走"}, {"name": "计量闭合差"}}
	links := []gin.H{}
	for i, target := range []string{"厂内水处理主线", "达标出水排河", "再生水回用", "厂内自用水", "剩余污泥带走"} {
		from := "厂内水处理主线"
		if i == 0 {
			from = "进水总管"
		}
		links = append(links, gin.H{"source": from, "target": target, "value": readings[i].Value, "measurementSource": readings[i].Source, "isDemo": false, "asOf": readings[i].AsOf})
	}
	links = append(links, gin.H{"source": "厂内水处理主线", "target": "计量闭合差", "value": absResidual, "measurementSource": source, "isDemo": false, "asOf": at})
	out["sources"], out["readings"], out["source"], out["isDemo"], out["asOf"] = sources, terms, source, false, at
	out["residualM3"], out["residualPct"], out["nodes"], out["links"] = residual, pct, nodes, links
	out["formula"] = "闭合差 = 进水 − 出水 − 回用 − 厂内自用 − 污泥带走；任一未计量分项为空"
	return out
}

type t29wwTariff struct {
	Peak   float64    `json:"peak"`
	Flat   float64    `json:"flat"`
	Valley float64    `json:"valley"`
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	Note   string     `json:"note"`
}

func t29wwTariffConfig() t29wwTariff {
	demo := t29wwTariff{Peak: 0.98, Flat: 0.65, Valley: 0.34, Source: "seed", IsDemo: true, Note: "演示费率，非考核；配置 SW_WW_TARIFF_PEAK/FLAT/VALLEY 后使用配置费率"}
	values := []float64{}
	for _, key := range []string{"SW_WW_TARIFF_PEAK", "SW_WW_TARIFF_FLAT", "SW_WW_TARIFF_VALLEY"} {
		v, err := strconv.ParseFloat(os.Getenv(key), 64)
		if err != nil || !t29wwFinite(v) || v < 0 {
			return demo
		}
		values = append(values, v)
	}
	return t29wwTariff{Peak: values[0], Flat: values[1], Valley: values[2], Source: "estimated", Note: "配置电价；费用为估算，时段为峰08-11/17-22、谷23-07、其余平，须与当地合同核对"}
}
func t29wwTouBucket(at time.Time) string {
	hour := at.In(wwLoc()).Hour()
	if (hour >= 8 && hour < 11) || (hour >= 17 && hour < 22) {
		return "peak"
	}
	if hour >= 23 || hour < 7 {
		return "valley"
	}
	return "flat"
}
func t29wwEnergy(data t29wwData, pid uint, start, end time.Time, gran string) gin.H {
	codes := []string{"power", "power_blower", "power_lift", "power_dewater", "power_dose"}
	labels := []string{"总电表", "鼓风曝气", "进水提升", "污泥脱水", "加药系统"}
	readings := make([]t29wwReading, 5)
	items, measured, missing := []gin.H{}, []gin.H{}, []gin.H{}
	covered := 0
	for i, code := range codes {
		readings[i] = t29wwTotal(data, pid, []string{code}, start, end)
		if readings[i].Value != nil {
			covered++
		}
	}
	total := readings[0]
	var blowerPct *float64
	for i := 1; i < len(codes); i++ {
		var pct *float64
		if readings[i].Value != nil && total.Value != nil && *total.Value > 0 && *readings[i].Value <= *total.Value {
			v := r1(*readings[i].Value / *total.Value * 100)
			pct = &v
			if i == 1 {
				blowerPct = pct
			}
		}
		item := gin.H{"code": codes[i], "name": labels[i], "kwh": readings[i].Value, "pct": pct, "source": readings[i].Source, "isDemo": false, "asOf": readings[i].AsOf, "status": readings[i].Source, "quality": readings[i].State}
		items = append(items, item)
		if readings[i].Value != nil {
			measured = append(measured, item)
		} else {
			missing = append(missing, item)
		}
	}
	source, at := t29wwMeta(readings...)
	var other *float64
	otherSource := "missing"
	if source == "measured" {
		v := *total.Value
		for _, r := range readings[1:] {
			v -= *r.Value
		}
		if v >= 0 {
			v = r1(v)
			other = &v
			otherSource = "estimated"
		}
	}
	otherItem := gin.H{"code": "power_other", "name": "辅助照明及其他", "kwh": other, "pct": nil, "source": otherSource, "isDemo": false, "asOf": at, "status": otherSource, "quality": "total_minus_submeters"}
	items = append(items, otherItem)
	missing = append(missing, otherItem)
	tariff := t29wwTariffConfig()
	tou := gin.H{"peakKwh": nil, "flatKwh": nil, "valleyKwh": nil, "valleyPct": nil, "estCost": nil, "source": "missing", "isDemo": false, "asOf": nil, "quality": "missing", "status": "missing", "tariff": tariff, "note": tariff.Note}
	b, ok := t29wwMetricBinding(data, pid, "power")
	if ok && total.Value != nil {
		sums := map[string]float64{"peak": 0, "flat": 0, "valley": 0}
		for _, s := range data.History[b.PointID] {
			if !s.TS.Before(start) && s.TS.Before(end) && t29wwSampleGood(s, b) {
				v := *s.Value
				if b.Unit == "kW" {
					v *= float64(b.SampleSec) / 3600
				}
				sums[t29wwTouBucket(s.TS)] += v
			}
		}
		tou["peakKwh"], tou["flatKwh"], tou["valleyKwh"] = r1(sums["peak"]), r1(sums["flat"]), r1(sums["valley"])
		if *total.Value > 0 {
			tou["valleyPct"] = r1(sums["valley"] / *total.Value * 100)
		}
		if !tariff.IsDemo {
			tou["estCost"] = r1(sums["peak"]*tariff.Peak + sums["flat"]*tariff.Flat + sums["valley"]*tariff.Valley)
		}
		tou["source"], tou["isDemo"], tou["asOf"], tou["quality"], tou["status"] = tariff.Source, tariff.IsDemo, total.AsOf, "valid", "estimated"
	}
	ts := []string{}
	series := map[string][]*float64{"blower": {}, "lift": {}, "dewater": {}, "dose": {}, "other": {}}
	step := time.Hour
	if gran == "day" {
		step = 24 * time.Hour
	}
	for t := start; t.Before(end); t = t.Add(step) {
		e := t.Add(step)
		if e.After(end) {
			e = end
		}
		ts = append(ts, t.In(wwLoc()).Format("01-02 15:04"))
		for i, key := range []string{"blower", "lift", "dewater", "dose"} {
			r := t29wwTotal(data, pid, []string{codes[i+1]}, t, e)
			series[key] = append(series[key], r.Value)
		}
		series["other"] = append(series["other"], nil)
	}
	return gin.H{"totalPower": total.Value, "blowerRatio": blowerPct, "blowerSource": map[bool]string{true: "measured", false: "missing"}[blowerPct != nil], "source": source, "isDemo": false, "asOf": at, "quality": gin.H{"status": source, "measuredCoveragePct": r1(float64(covered) / 5 * 100), "meterCount": 5, "coveredMeterCount": covered}, "measured": gin.H{"items": measured, "totalKwh": total.Value, "tou": gin.H{"peakKwh": tou["peakKwh"], "flatKwh": tou["flatKwh"], "valleyKwh": tou["valleyKwh"], "source": total.Source, "isDemo": false, "asOf": total.AsOf}}, "estimated": gin.H{"items": missing, "tou": gin.H{"status": "unavailable", "reason": "缺少逐条来源与完整分时总表时不估算分时电量"}}, "items": items, "series": gin.H{"t": ts, "blower": series["blower"], "lift": series["lift"], "dewater": series["dewater"], "dose": series["dose"], "other": series["other"], "source": source, "isDemo": false, "asOf": at}, "tou": tou}
}
func t29wwDailyLoad(data t29wwData, p model.Plant, now time.Time) gin.H {
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc())
	start := end.AddDate(0, 0, -1)
	volume := t29wwTotal(data, p.ID, []string{"inflow"}, start, end)
	var pct *float64
	if volume.Value != nil && p.Capacity > 0 && t29wwFinite(p.Capacity) {
		v := r2(*volume.Value / (p.Capacity * 10000) * 100)
		pct = &v
	}
	return gin.H{"day": start.Format("2006-01-02"), "start": start, "end": end, "inflowM3": volume.Value, "loadPct": pct, "source": volume.Source, "isDemo": false, "asOf": volume.AsOf, "compliance": map[bool]string{true: "available", false: "no_data"}[pct != nil], "basis": "日负荷率 = 昨日完整自然日实测进水量(m³) ÷ 设计日规模(万m³/d × 10000)；不以当前小时外推"}
}

// wwProductionDetail returns values only from exact, scoped bindings.
func (h *H) wwProductionDetail(c *gin.Context) {
	id, ok := t29wwPathInScope(c)
	if !ok {
		return
	}
	var p model.Plant
	h.DB.First(&p, id)
	now := time.Now().In(wwLoc())
	rk := c.DefaultQuery("range", "24h")
	start := now.Add(-24 * time.Hour)
	gran := "hour"
	switch rk {
	case "7d":
		start = now.AddDate(0, 0, -7)
	case "30d":
		start = now.AddDate(0, 0, -30)
		gran = "day"
	default:
		rk = "24h"
	}
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc()).AddDate(0, 0, -1)
	loadStart := start
	if yesterday.Before(loadStart) {
		loadStart = yesterday
	}
	data := t29wwLoad(h.DB, id, loadStart, now)
	var sensors []WwUnitSensor
	h.DB.Where("plant_id = ?", id).Order("id").Find(&sensors)
	matrixMap, templateMap := map[string][]t29wwSensor{}, map[string][]t29wwSensor{}
	sludgeSensors := []t29wwSensor{}
	byCode := map[string]t29wwReading{}
	for _, s := range sensors {
		b, bound := t29wwUnitBinding(data, s)
		r := t29wwRead(data, b, bound, now)
		view := t29wwSensorView(s, r)
		byCode[s.Code] = r
		switch s.Group {
		case "matrix":
			matrixMap[s.Stage] = append(matrixMap[s.Stage], view)
		case "sludge_loop":
			sludgeSensors = append(sludgeSensors, view)
		default:
			templateMap[s.Group] = append(templateMap[s.Group], view)
		}
	}
	matrix := []gin.H{}
	stages := []string{}
	for stage := range matrixMap {
		stages = append(stages, stage)
	}
	sort.Strings(stages)
	for _, stage := range stages {
		matrix = append(matrix, gin.H{"stage": stage, "items": matrixMap[stage]})
	}
	active := map[string]string{"MBR": "mbr", "MBBR_IFAS": "mbbr", "AGS": "ags"}[p.Process]
	if active == "" {
		active = "oxditch"
	}
	templates := []gin.H{}
	for _, m := range [][3]string{{"mbr", "MBR 膜生物反应器", "跨膜压差、膜通量、产水浊度"}, {"mbbr", "MBBR / IFAS 移动床", "填料流化率、拦网压差、生物膜厚度"}, {"ags", "AGS 好氧颗粒污泥", "周期阶段、沉降指数、颗粒粒径"}, {"oxditch", "氧化沟 / 改良 AAO", "分区溶解氧、流速、转刷频率"}, {"daf", "高效气浮 (DAF)", "溶气压力、回流比、出水悬浮物"}, {"clothfilter", "纤维转盘滤池", "过滤压差、反冲洗频次、浊度"}} {
		items := templateMap[m[0]]
		if items == nil {
			items = []t29wwSensor{}
		}
		templates = append(templates, gin.H{"key": m[0], "name": m[1], "desc": m[2], "isPlantProcess": active == m[0], "sensors": items})
	}
	sl := byCode["sl_waste_flow"]
	if sl.Source == "" {
		sl = t29wwMissing("unbound")
	}
	sludge := gin.H{"sensors": sludgeSensors, "currentWaste": sl.Value, "suggestWaste": nil, "unit": "m³/d", "source": sl.Source, "isDemo": false, "asOf": sl.AsOf, "guard": gin.H{"lo": 50, "hi": 2500, "status": "无关联反馈", "source": "seed", "isDemo": true, "asOf": nil}, "series": gin.H{"t": []string{}, "level": []any{}, "current": []any{}, "suggest": []any{}}, "note": "只展示绑定读数；缺少同期控制日志与仪表反馈时不合成建议或趋势"}
	svi := gin.H{"sv30": nil, "mlss": nil, "svi": nil, "threshold": 150, "alarm": nil, "source": "missing", "isDemo": false, "asOf": nil, "series": gin.H{"t": []string{}, "sv30": []any{}, "svi": []any{}}, "caliberNote": "SVI = SV30(%) × 10000 ÷ MLSS(mg/L)；要求同单元同期绑定读数；150 为演示阈值，不生成告警"}
	for _, sensor := range sensors {
		if sensor.Code != "sv30" {
			continue
		}
		b, ok := t29wwSelect(data, func(b t29wwBinding) bool {
			return b.ProductKey == "wwtp_unit" && b.TargetType == "plant_unit" && b.TargetID == sensor.UnitID && b.PropCode == "mlss"
		})
		mlss := t29wwRead(data, b, ok, now)
		sv := byCode["sv30"]
		if sv.Value != nil && mlss.Value != nil && *mlss.Value > 0 && sv.AsOf != nil && mlss.AsOf != nil && math.Abs(sv.AsOf.Sub(*mlss.AsOf).Seconds()) <= float64(max(1, b.SampleSec)) {
			v := wwSVI(*sv.Value, *mlss.Value)
			svi["sv30"], svi["mlss"], svi["svi"], svi["source"], svi["asOf"] = sv.Value, mlss.Value, v, "measured", mlss.AsOf
		}
	}
	var units []model.ProcessUnit
	h.DB.Where("plant_id = ?", id).Order("sort,id").Find(&units)
	nodes := []gin.H{}
	for _, u := range units {
		values := gin.H{}
		for _, sensor := range sensors {
			if sensor.UnitID == u.ID {
				values[sensor.Code] = byCode[sensor.Code]
			}
		}
		nodes = append(nodes, gin.H{"id": u.ID, "code": u.Code, "name": u.Name, "stage": u.Stage, "total": nil, "running": nil, "fault": nil, "avgHealth": nil, "keyParam": "缺测：查看已绑定测点", "readings": values, "source": "missing", "isDemo": false, "asOf": nil})
	}
	balance := t29wwWaterBalance(data, id, start, now)
	resp.OK(c, gin.H{"plant": gin.H{"id": p.ID, "name": p.Name, "shortName": p.ShortName, "capacity": p.Capacity, "processCode": p.Process, "processName": seed.ProcessName[p.Process], "standard": p.Standard}, "range": rk, "matrix": matrix, "processPanel": gin.H{"activeTemplate": active, "templates": templates}, "waterBalance": balance, "energySplit": t29wwEnergy(data, id, start, now, gran), "dailyLoad": t29wwDailyLoad(data, p, now), "sludgeLoop": sludge, "svi": svi, "flow2d": gin.H{"nodes": nodes}, "source": balance["source"], "isDemo": false, "asOf": balance["asOf"], "compliance": "no_data"})
}

// Permit frequency is configured independently from daily and instant limits.
// Example SW_WW_PERMIT_FREQUENCY_JSON: {"1":{"cod":{"samplesPerDay":1440}}}.
type t29wwPermitRule struct {
	SamplesPerDay int      `json:"samplesPerDay"`
	DailyLower    *float64 `json:"dailyLower"`
	InstantLower  *float64 `json:"instantLower"`
}

func t29wwPermitRules(pid uint) map[string]t29wwPermitRule {
	all := map[string]map[string]t29wwPermitRule{}
	if json.Unmarshal([]byte(os.Getenv("SW_WW_PERMIT_FREQUENCY_JSON")), &all) != nil {
		return map[string]t29wwPermitRule{}
	}
	out := map[string]t29wwPermitRule{}
	for factor, r := range all[strconv.FormatUint(uint64(pid), 10)] {
		if r.SamplesPerDay > 0 && r.SamplesPerDay <= 86400 && (r.DailyLower == nil || t29wwFinite(*r.DailyLower)) && (r.InstantLower == nil || t29wwFinite(*r.InstantLower)) {
			out[factor] = r
		}
	}
	return out
}
func t29wwConfirmedLimit(source string) bool {
	lower := strings.ToLower(source)
	return strings.TrimSpace(source) != "" && !strings.Contains(source, "待") && !strings.Contains(source, "演示") && !strings.Contains(lower, "seed") && !strings.Contains(lower, "demo") && !strings.Contains(lower, "estimated")
}
func t29wwDayMean(data t29wwData, b t29wwBinding, ok bool, day time.Time) t29wwReading {
	r := t29wwMissing("incomplete_or_unverified_history")
	if !ok || b.SampleSec <= 0 {
		return r
	}
	end := day.AddDate(0, 0, 1)
	slots := map[int64]float64{}
	bad := false
	var at time.Time
	for _, s := range data.History[b.PointID] {
		if s.TS.Before(day) || !s.TS.Before(end) {
			continue
		}
		slot := int64(s.TS.Sub(day).Seconds()) / int64(b.SampleSec)
		if !t29wwSampleGood(s, b) {
			bad = true
			continue
		}
		if _, exists := slots[slot]; exists {
			bad = true
			continue
		}
		slots[slot] = *s.Value
		if s.RecvTS.After(at) {
			at = s.RecvTS
		}
	}
	n := int(math.Ceil(end.Sub(day).Seconds() / float64(b.SampleSec)))
	if bad || len(slots) != n || n == 0 {
		return r
	}
	sum := 0.0
	for _, v := range slots {
		sum += v
	}
	v := r2(sum / float64(n))
	return t29wwReading{Value: &v, Source: "measured", AsOf: &at, State: "complete"}
}
func t29wwOver(value, upper float64, lower *float64) bool {
	return value > upper || (lower != nil && value < *lower)
}
func t29wwPermitRow(data t29wwData, pid uint, plim WwtpPermitLimit, rule t29wwPermitRule, start, now time.Time, days int) gin.H {
	code := wwPermitMetric(plim.Factor)
	b, ok := t29wwMetricBinding(data, pid, code)
	latest := t29wwRead(data, b, ok, now)
	limitOK := t29wwConfirmedLimit(plim.Source) && t29wwFinite(plim.DailyLimit) && t29wwFinite(plim.InstantLimit)
	// Temperature-qualified winter limits and pH lower bounds need their own evidence.
	boundsOK := plim.WinterLimit <= 0 && (plim.Factor != "ph" || (rule.DailyLower != nil && rule.InstantLower != nil))
	dailyLimitOK := limitOK && boundsOK && plim.DailyLimit > 0
	instantLimitOK := limitOK && boundsOK && plim.InstantLimit > 0
	var avg, maxVal, actualTon, limitTon, rate *float64
	var overDaily, instantOver *int
	completed, received := 0, 0
	expectedDays := 0
	sum := 0.0
	maxValue := math.Inf(-1)
	overD, overI := 0, 0
	var asOf *time.Time
	for _, s := range data.History[b.PointID] {
		if s.TS.Before(start) || !s.TS.Before(now) || !t29wwSampleGood(s, b) {
			continue
		}
		received++
		if asOf == nil || s.RecvTS.After(*asOf) {
			at := s.RecvTS
			asOf = &at
		}
		if *s.Value > maxValue {
			maxValue = *s.Value
		}
		if instantLimitOK && t29wwOver(*s.Value, plim.InstantLimit, rule.InstantLower) {
			overI++
		}
	}
	for day := start; !day.AddDate(0, 0, 1).After(now); day = day.AddDate(0, 0, 1) {
		expectedDays++
		if rule.SamplesPerDay <= 0 || b.SampleSec <= 0 || int(math.Ceil(86400/float64(b.SampleSec))) < rule.SamplesPerDay {
			continue
		}
		r := t29wwDayMean(data, b, ok, day)
		if r.Value == nil {
			continue
		}
		completed++
		sum += *r.Value
		asOf = r.AsOf
		if dailyLimitOK && t29wwOver(*r.Value, plim.DailyLimit, rule.DailyLower) {
			overD++
		}
	}
	source := "missing"
	compliance := "no_data"
	if completed > 0 {
		v := r2(sum / float64(completed))
		avg = &v
		source = "measured"
	}
	if received > 0 {
		source = "measured"
		v := r2(maxValue)
		maxVal = &v
		if instantLimitOK {
			instantOver = &overI
		}
	}
	factorVolume := t29wwTotal(data, pid, []string{"inflow"}, start, now)
	if avg != nil && factorVolume.Value != nil && *factorVolume.Value > 0 {
		actual := r2(*avg * *factorVolume.Value / 1e6)
		actualTon = &actual
		if dailyLimitOK {
			limit := r2(plim.DailyLimit * *factorVolume.Value / 1e6)
			limitTon = &limit
		}
	}
	if rule.SamplesPerDay > 0 && completed > 0 && expectedDays > 0 {
		v := r1(float64(completed) / float64(expectedDays) * 100)
		rate = &v
	}
	if completed > 0 && dailyLimitOK {
		overDaily = &overD
	}
	if completed == expectedDays && expectedDays > 0 && dailyLimitOK && instantLimitOK {
		compliance = "compliant"
		if overD > 0 || overI > 0 {
			compliance = "non_compliant"
		}
	}
	instantCompliance := "no_data"
	if latest.Value != nil && instantLimitOK {
		instantCompliance = "compliant"
		if t29wwOver(*latest.Value, plim.InstantLimit, rule.InstantLower) {
			instantCompliance = "non_compliant"
		}
	}
	var expected *int
	if rule.SamplesPerDay > 0 {
		v := expectedDays * rule.SamplesPerDay
		expected = &v
	}
	return gin.H{"factor": plim.Factor, "name": map[string]string{"cod": "化学需氧量 COD", "nh3": "氨氮 NH3-N", "tn": "总氮 TN", "tp": "总磷 TP", "bod5": "五日生化需氧量 BOD5", "ss": "悬浮物 SS", "ph": "pH 值", "fecal": "粪大肠菌群"}[plim.Factor], "dailyLimit": plim.DailyLimit, "instantLimit": plim.InstantLimit, "dailyLower": rule.DailyLower, "instantLower": rule.InstantLower, "winterLimit": plim.WinterLimit, "winterTempC": plim.WinterTempC, "permitSource": plim.Source, "limitsConfirmed": limitOK, "seasonalLimitUnresolved": plim.WinterLimit > 0, "samplesPerDay": rule.SamplesPerDay, "expectedSamples": expected, "receivedSamples": received, "completedDays": completed, "expectedDays": expectedDays, "avgVal": avg, "maxVal": maxVal, "actualTon": actualTon, "limitTon": limitTon, "overDaily": overDaily, "instantOver": instantOver, "selfMonitorRate": rate, "dataGap": compliance == "no_data", "measurementSource": source, "source": source, "isDemo": false, "asOf": asOf, "compliance": compliance, "latest": latest, "instantCompliance": instantCompliance, "completionBasis": "完整有效自然日 ÷ 应测日；需独立配置许可证应测频次，历史逐条来源可核验。未配置频次、冬季条件未核实、pH 下限缺失时不判达标；无同期出水计量时排放吨数为空"}
}

// wwQualityDetail never writes labs, quality flags, or metric seeds.
func (h *H) wwQualityDetail(c *gin.Context) {
	pid, ok := h.wwPlantInScope(c)
	if !ok {
		return
	}
	days, err := strconv.Atoi(c.DefaultQuery("days", "30"))
	if err != nil || days <= 0 || days > 90 {
		days = 30
	}
	code := c.DefaultQuery("code", "cod_out")
	valid := false
	for _, factor := range []string{"cod", "nh3", "tn", "tp", "ss", "ph", "bod5", "fecal"} {
		if wwPermitMetric(factor) == code {
			valid = true
		}
	}
	if !valid {
		code = "cod_out"
	}
	now := time.Now().In(wwLoc())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, wwLoc())
	start := today.AddDate(0, 0, -days)
	t29wwcQualityStart := now.Add(-time.Duration(days) * 24 * time.Hour)
	data := t29wwLoad(h.DB, pid, start, now)
	b, bound := t29wwMetricBinding(data, pid, code)
	latest := t29wwRead(data, b, bound, now)
	var pl model.Plant
	h.DB.First(&pl, pid)
	counts := map[string]int{"N": 0, "M": 0, "F": 0, "D": 0, "C": 0, "T": 0}
	flags := map[int8]string{iotQOK: "N", iotQMissing: "D", iotQRange: "T", iotQFlat: "C", iotQSpike: "T", iotQMaint: "M", iotQFault: "F"}
	series, bands := []gin.H{}, []gin.H{}
	received, good := 0, 0
	slots := map[int64]bool{}
	var asOf *time.Time
	for _, s := range data.History[b.PointID] {
		if s.TS.Before(t29wwcQualityStart) || s.Source != "mqtt" || s.RecvTS.IsZero() || s.RecvTS.After(now) || s.RecvTS.Sub(s.TS) > t29wwFreshFor(b.SampleSec) || s.RecvTS.Before(s.TS.Add(-time.Minute)) {
			continue
		}
		slot := s.TS.Unix()
		if b.SampleSec > 0 {
			slot /= int64(b.SampleSec)
		}
		if slots[slot] {
			continue
		}
		slots[slot] = true
		received++
		flag := flags[s.Q]
		if flag == "" {
			flag = "D"
		}
		counts[flag]++
		r := t29wwMissing("quality_error")
		r.Q = s.Q
		r.AsOf = &s.RecvTS
		if t29wwSampleGood(s, b) {
			good++
			r.Value = s.Value
			r.Source = "measured"
			r.State = "measured"
		}
		asOf = r.AsOf
		series = append(series, gin.H{"t": s.TS.In(wwLoc()).Format("01-02 15:04"), "value": r.Value, "q": s.Q, "flag": flag, "label": map[bool]string{true: "正常", false: "缺测或质量异常"}[r.Value != nil], "source": r.Source, "isDemo": false, "asOf": r.AsOf})
		if r.Value == nil {
			bands = append(bands, gin.H{"start": s.TS.Format("01-02 15:04"), "end": s.TS.Format("01-02 15:04"), "q": s.Q, "flag": flag, "label": "质量异常", "color": "#64748b", "hours": nil, "note": "绑定点位原始质量位"})
		}
	}
	var expected, missing *int
	var rate *float64
	if bound && b.SampleSec > 0 {
		v := int(math.Ceil(now.Sub(t29wwcQualityStart).Seconds() / float64(b.SampleSec)))
		expected = &v
		m := max(0, v-received)
		missing = &m
		counts["D"] += m
		if received > 0 && v >= received && v > 0 {
			r := r1(float64(good) / float64(v) * 100)
			rate = &r
		}
	}
	source := "missing"
	if good > 0 {
		source = "measured"
	}
	var limits []WwtpPermitLimit
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&limits)
	rules := t29wwPermitRules(pid)
	limitMap := map[string]WwtpPermitLimit{}
	for _, limit := range limits {
		limitMap[limit.Factor] = limit
	}
	rows := []gin.H{}
	overall := "compliant"
	var dailyLimit, instantLimit *float64
	for _, factor := range []string{"cod", "nh3", "tn", "tp", "bod5", "ss", "ph", "fecal"} {
		limit, exists := limitMap[factor]
		if !exists {
			limit = WwtpPermitLimit{PlantID: pid, Factor: factor}
		}
		row := t29wwPermitRow(data, pid, limit, rules[factor], start, now, days)
		rows = append(rows, row)
		state := row["compliance"].(string)
		if state == "non_compliant" {
			overall = state
		} else if state == "no_data" && overall != "non_compliant" {
			overall = "no_data"
		}
		if wwPermitMetric(factor) == code {
			dailyLimit = &limit.DailyLimit
			instantLimit = &limit.InstantLimit
		}
	}
	labs := []BizLabRecord{}
	h.DB.Where("plant_id = ? AND day >= ? AND day < ?", pid, start.Format("2006-01-02"), today.Format("2006-01-02")).Order("day desc,code").Find(&labs)
	pairs, calibration := []gin.H{}, []gin.H{}
	demoCount, passed := 0, 0
	for _, lab := range labs {
		if lab.OperatorID == 0 || lab.Operator == "化验员" {
			demoCount++
			continue
		}
		day, err := time.ParseInLocation("2006-01-02", lab.Day, wwLoc())
		if err != nil || !t29wwFinite(lab.Value) {
			continue
		}
		binding, ok := t29wwMetricBinding(data, pid, lab.Code)
		avg := t29wwDayMean(data, binding, ok, day)
		if avg.Value == nil {
			continue
		}
		diff := math.Abs(*avg.Value - lab.Value)
		var rel *float64
		pass := false
		if lab.Value != 0 {
			v := r1(diff / math.Abs(lab.Value) * 100)
			rel = &v
			pass = v <= 15
		}
		if lab.Code == "tp_out" && lab.Value <= 0.5 {
			pass = pass || diff <= 0.05
		}
		if lab.Code == "nh3_out" && lab.Value <= 2 {
			pass = pass || diff <= 0.3
		}
		pair := gin.H{"day": lab.Day, "code": lab.Code, "name": lab.Code, "onlineVal": avg.Value, "labVal": lab.Value, "absDiff": r2(diff), "relDiffPct": rel, "pass": pass, "operator": lab.Operator, "source": "measured", "isDemo": false, "asOf": avg.AsOf}
		pairs = append(pairs, pair)
		if pass {
			passed++
		} else {
			calibration = append(calibration, gin.H{"code": lab.Code, "name": lab.Code, "day": lab.Day, "onlineVal": avg.Value, "labVal": lab.Value, "relDiffPct": rel, "advice": "比对偏差超限，安排仪表校准并复测", "source": "measured", "isDemo": false, "asOf": avg.AsOf})
		}
	}
	var passRate *float64
	labSource := "missing"
	if len(pairs) > 0 {
		v := r1(float64(passed) / float64(len(pairs)) * 100)
		passRate = &v
		labSource = "measured"
	}
	plantList := []gin.H{}
	names := h.plantNames(mw.Get(c).PlantIDs)
	for _, id := range mw.Get(c).PlantIDs {
		plantList = append(plantList, gin.H{"id": id, "name": names[id]})
	}
	resp.OK(c, gin.H{"plant": gin.H{"id": pl.ID, "name": pl.Name, "shortName": pl.ShortName, "standard": pl.Standard}, "plants": plantList, "code": code, "days": days, "source": source, "isDemo": false, "asOf": asOf, "compliance": overall, "latest": latest, "qSummary": gin.H{"totalPoints": expected, "receivedPoints": received, "missingPoints": missing, "validPoints": good, "validRate": rate, "counts": counts, "dataSource": source, "source": source, "isDemo": false, "asOf": asOf, "dailyLimit": dailyLimit, "instantLimit": instantLimit, "basis": "有效率 = 绑定点位 q=0 且逐条来源为 MQTT 的样本数 ÷ 配置采样周期的应测数；无来源历史不参与"}, "qSeries": series, "qBands": bands, "labCompare": gin.H{"totalPairs": len(pairs), "passPairs": passed, "passRate": passRate, "source": labSource, "isDemo": false, "asOf": asOf, "empty": len(pairs) == 0, "demoCount": demoCount, "needCalibration": calibration, "pairs": pairs, "basis": "仅认证操作员化验与同日完整 MQTT 在线均值配对；不补演示化验，无配对返回无数据"}, "permitExec": gin.H{"list": rows, "source": source, "isDemo": false, "asOf": asOf, "compliance": overall, "notice": "许可证因子、日均限值、瞬时限值、应测频次分别配置；缺测不计为完成，待核对许可证不判达标"}})
}

// Logs contain accepted setpoints, not actual instrument feedback. Without a
// log-to-reading association this endpoint must not claim measured savings.
func (h *H) wwControlEval(c *gin.Context) {
	id, ok := t29wwPathInScope(c)
	if !ok {
		return
	}
	var pl model.Plant
	h.DB.First(&pl, id)
	logs := []WwControlLog{}
	h.DB.Where("plant_id = ? AND created_at >= ?", id, time.Now().AddDate(0, 0, -14)).Order("created_at desc").Limit(100).Find(&logs)
	adopted, modified := 0, 0
	for _, log := range logs {
		if log.Mode == "采纳建议" {
			adopted++
		} else {
			modified++
		}
	}
	loops, protections := []gin.H{}, []gin.H{}
	bounds := map[string][2]float64{"aeration": {0.5, 4}, "pac": {1, 200}, "carbon": {1, 300}, "sludge": {50, 2500}}
	for _, lp := range []string{"aeration", "pac", "carbon", "sludge"} {
		meta := w2Loops[lp]
		ts := []string{}
		before, suggest, setpoints := []float64{}, []float64{}, []float64{}
		actual := []*float64{}
		for i := len(logs) - 1; i >= 0; i-- {
			log := logs[i]
			if log.Loop != lp {
				continue
			}
			ts = append(ts, log.CreatedAt.In(wwLoc()).Format("01-02 15:04"))
			before = append(before, log.Before)
			suggest = append(suggest, log.Suggest)
			setpoints = append(setpoints, log.After)
			actual = append(actual, nil)
		}
		loops = append(loops, gin.H{"loop": lp, "name": meta.name, "param": meta.param, "unit": meta.unit, "count": len(ts), "mae": nil, "followRate": nil, "savePct": nil, "source": "missing", "isDemo": false, "asOf": nil, "compliance": "no_data", "series": gin.H{"t": ts, "before": before, "suggest": suggest, "actual": actual, "acceptedSetpoint": setpoints}, "actualBasis": "采纳设定值保留在 acceptedSetpoint；actual 需要关联仪表反馈"})
		protections = append(protections, gin.H{"loop": lp, "name": meta.name, "param": meta.param, "lo": bounds[lp][0], "hi": bounds[lp][1], "unit": meta.unit, "status": "无关联反馈", "source": "seed", "isDemo": true, "asOf": nil, "autoFallback": "仅示意保护边界，不向 PLC 下发"})
	}
	var adoptRate *float64
	if len(logs) > 0 {
		v := r1(float64(adopted) / float64(len(logs)) * 100)
		adoptRate = &v
	}
	resp.OK(c, gin.H{"plant": pl, "days": 14, "empty": true, "source": "missing", "isDemo": false, "asOf": nil, "compliance": "no_data", "message": "无控制日志关联的同期仪表读数，暂无控制效果数据", "summary": gin.H{"logCount": len(logs), "adoptedCount": adopted, "modifiedCount": modified, "adoptRate": adoptRate, "avgFollowRate": nil, "savedPowerKwh": nil, "savedPowerPct": nil, "savedPacKg": nil, "savedCarbonKg": nil, "savedSludgeT": nil, "savedMoneyWan": nil, "source": "missing", "isDemo": false, "asOf": nil, "caliberNote": "日志中的设定值及 savingPct 不作为实测反馈或节省事实"}, "byLoop": loops, "dailySavings": []gin.H{}, "protections": protections})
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
