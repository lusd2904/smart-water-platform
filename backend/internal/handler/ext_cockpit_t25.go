// ext_cockpit_t25.go T25 第 1 批：集团综合驾驶舱补齐（G01–G07、G09、G11、X30–X32）。
// 包括：
//   - 导航幂等补齐 /cockpit/region（区域公司驾驶舱）
//   - GET /cockpit/overview/ext（G01 提质增效一张图、G02 今日许可达标日均/瞬时/有效率、G05 预警时效、X32 工单统计）
//   - GET /cockpit/region（G03 区域公司驾驶舱、X31 生产计划偏差与共性问题）
//   - GET /cockpit/twin/events（G04 户网站厂河关联三维事件定位与视频关联）
//   - GET /cockpit/benchmark/ext（G06 规模/工艺分组对标、G07 同环比/累计、biz_assess_* 正式考核排名）
//   - GET /cockpit/business/detail（G09 按效结算差额、biz_contracts 履约提醒、X30 成本/故障率统一口径）
//   - GET /cockpit/safety/map（G11 重大危险源一张图）
package handler

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/dataplatform"
	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/seed"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ===================== 新表定义（ext_cockpit_t25）=====================

// CkEfficiencyStat 提质增效厂级基线档案（G01）；第 0 批合入后优先由 metric_points.bod_in/collection_rate 覆盖。
type CkEfficiencyStat struct {
	model.Base
	PlantID         uint    `gorm:"uniqueIndex" json:"plantId"`
	YearMonth       string  `gorm:"size:10" json:"yearMonth"`
	LivingGenM3     float64 `json:"livingGenM3"`     // 服务范围年生活污水产生量 万m³/年
	CollectedM3     float64 `json:"collectedM3"`     // 年处理生活污水量 万m³/年
	CollectionRate  float64 `json:"collectionRate"`  // 集中收集率 %
	BodInAvg        float64 `json:"bodInAvg"`        // 进水 BOD5 日均值 mg/L
	OnePlantPolicy  bool    `json:"onePlantPolicy"`  // 进水 BOD5 < 100 mg/L 触发一厂一策（建城〔2019〕52号）
	ForeignWaterPct float64 `json:"foreignWaterPct"` // 外水比例估算 %
	MisconnTotal    int     `json:"misconnTotal"`    // 排查混错接总数
	MisconnClosed   int     `json:"misconnClosed"`   // 已整改销号数
	MisconnRate     float64 `json:"misconnRate"`     // 销号率 %
	DataSource      string  `gorm:"size:32" json:"dataSource"`
	Note            string  `gorm:"size:255" json:"note"`
}

func (CkEfficiencyStat) TableName() string { return "ck_efficiency_stats" }

// CkRegionPlan 二级公司 / 厂站月度生产计划（G03、X31）。
type CkRegionPlan struct {
	model.Base
	RegionOrgID     uint    `gorm:"index" json:"regionOrgId"`
	PlantID         uint    `gorm:"uniqueIndex:uk_ck_reg_plan,priority:1" json:"plantId"`
	Month           string  `gorm:"size:7;uniqueIndex:uk_ck_reg_plan,priority:2" json:"month"`
	PlanInflow      float64 `json:"planInflow"`      // 月计划处理水量 万m³
	PlanKwhT        float64 `json:"planKwhT"`        // 计划吨水电耗 kWh/m³
	PlanDrugT       float64 `json:"planDrugT"`       // 计划吨水药耗 g/m³
	PlanCompRate    float64 `json:"planCompRate"`    // 计划达标率 %
	PlanCollectRate float64 `json:"planCollectRate"` // 计划收集率 %
}

func (CkRegionPlan) TableName() string { return "ck_region_plans" }

// CkMonthlyStat 厂级月度历史汇总基线（G07 同环比与年累计）。
type CkMonthlyStat struct {
	model.Base
	PlantID uint    `gorm:"uniqueIndex:uk_ck_month,priority:1" json:"plantId"`
	Month   string  `gorm:"size:7;uniqueIndex:uk_ck_month,priority:2" json:"month"`
	Inflow  float64 `json:"inflow"` // m³
	Power   float64 `json:"power"`  // kWh
	Drug    float64 `json:"drug"`   // kg (PAC + 碳源)
	Sludge  float64 `json:"sludge"` // t
	Source  string  `gorm:"size:32" json:"source"`
}

func (CkMonthlyStat) TableName() string { return "ck_monthly_stats" }

// CkSettlementRule 按效付费结算规则（G09）。
type CkSettlementRule struct {
	model.Base
	PlantID           uint    `gorm:"uniqueIndex" json:"plantId"`
	ContractCode      string  `gorm:"size:32" json:"contractCode"`
	Mode              string  `gorm:"size:32" json:"mode"` // 按达标水量|按污染物削减量|基本水量+绩效考核
	BasePrice         float64 `json:"basePrice"`           // 元/m³
	CodReducePrice    float64 `json:"codReducePrice"`      // 元/kg COD削减
	Nh3ReducePrice    float64 `json:"nh3ReducePrice"`      // 元/kg 氨氮削减
	GuaranteedFlow    float64 `json:"guaranteedFlow"`      // 保底水量 万m³/d
	PenaltyPerOverDay float64 `json:"penaltyPerOverDay"`   // 超标日违约扣款 元/日
}

func (CkSettlementRule) TableName() string { return "ck_settlement_rules" }

// CkMajorHazard 重大危险源一张图（G11）。
type CkMajorHazard struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	Code           string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name           string  `gorm:"size:64" json:"name"`
	Kind           string  `gorm:"size:16;index" json:"kind"` // 沼气|危化品|有限空间
	Level          string  `gorm:"size:8" json:"level"`       // 一级|二级|三级|一般
	Location       string  `gorm:"size:64" json:"location"`
	Lng            float64 `json:"lng"`
	Lat            float64 `json:"lat"`
	Substance      string  `gorm:"size:48" json:"substance"`
	Threshold      string  `gorm:"size:48" json:"threshold"`
	CurrentQty     float64 `json:"currentQty"`
	Unit           string  `gorm:"size:16" json:"unit"`
	Status         string  `gorm:"size:16" json:"status"` // 正常|预警|报警
	Owner          string  `gorm:"size:32" json:"owner"`
	MonitorPointID uint    `json:"monitorPointId"`
}

func (CkMajorHazard) TableName() string { return "ck_major_hazards" }

// 仅在查询时只读检查 quality_flags，不耦合 ext_wwtp_t25 迁移顺序。
type ckQualityFlagRow struct {
	PlantID uint
	Code    string
	TS      time.Time
	Q       int
}

func (ckQualityFlagRow) TableName() string { return "ww_quality_flags" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		mdMigrate(h)
		_ = h.DB.AutoMigrate(
			&CkEfficiencyStat{}, &CkRegionPlan{}, &CkMonthlyStat{}, &CkSettlementRule{}, &CkMajorHazard{},
			&BizContract{}, &BizAssessIndicator{}, &BizAssessScore{}, &BizAssessItem{},
			&AICamera{}, &AIVisionEvent{}, &AIVisionAlgo{},
			&SafetyHazard{}, &SafetyPermit{}, &SafetyChemical{},
		)
		h.ckNavEnsureRegion()
		h.ckEnsureT25Seeds()
		a.GET("/cockpit/overview/ext", h.ckOverviewExt)
		a.GET("/cockpit/region", h.ckRegion)
		a.GET("/cockpit/twin/events", h.ckTwinEvents)
		a.GET("/cockpit/benchmark/ext", h.ckBenchmarkExt)
		a.GET("/cockpit/business/detail", h.ckBusinessDetail)
		a.GET("/cockpit/safety/map", h.ckSafetyMap)
	})
}

// ckNavEnsureRegion 幂等补齐「区域驾驶舱」/cockpit/region 二级导航。
func (h *H) ckNavEnsureRegion() {
	_, _ = h.migrateOnce("t25_nav_cockpit_region", func(tx *gorm.DB) error {
		var cnt int64
		if err := tx.Model(&model.NavItem{}).Count(&cnt).Error; err != nil || cnt == 0 {
			return err
		}
		var has int64
		tx.Model(&model.NavItem{}).Where("code = ?", "cockpit.region").Count(&has)
		if has > 0 {
			return nil
		}
		var parent model.NavItem
		if err := tx.Where("code = ? AND level = 1", "cockpit").Limit(1).Find(&parent).Error; err != nil || parent.ID == 0 {
			return err
		}
		if err := tx.Model(&model.NavItem{}).Where("parent_id = ? AND sort >= 1", parent.ID).
			Update("sort", gorm.Expr("sort + 1")).Error; err != nil {
			return err
		}
		return tx.Create(&model.NavItem{
			ParentID: parent.ID,
			Code:     "cockpit.region",
			Name:     "区域驾驶舱",
			Icon:     "building",
			Desc:     "二级区域公司运行态势、生产计划偏差与共性问题",
			Path:     "/cockpit/region",
			Level:    2,
			Status:   "enabled",
			Sort:     1,
		}).Error
	})
}

var ckCST = time.FixedZone("CST", 8*3600)

func ckNow() time.Time { return time.Now().In(ckCST) }

// ckPlantRegionMap 建立 厂站ID -> 所属区域组织 的映射。
func (h *H) ckPlantRegionMap(plants []model.Plant) map[uint]model.Org {
	var orgs []model.Org
	h.DB.Order("sort, id").Find(&orgs)
	orgByID := map[uint]model.Org{}
	for _, o := range orgs {
		orgByID[o.ID] = o
	}
	res := map[uint]model.Org{}
	for _, p := range plants {
		po := orgByID[p.OrgID]
		if reg, ok := orgByID[po.ParentID]; ok && reg.Type == "region" {
			res[p.ID] = reg
			continue
		}
		// 按 path 回溯找 region
		for _, o := range orgs {
			if o.Type == "region" && o.Path != "" && strings.HasPrefix(po.Path, o.Path) {
				res[p.ID] = o
				break
			}
		}
	}
	return res
}

// ckEnsureT25Seeds 幂等生成集团驾驶舱扩展表种子（仅在对应表为空且存在 plants 时写入）。
func (h *H) ckEnsureT25Seeds() {
	if !h.DemoSeedEnabled() {
		return
	}
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	now := ckNow()
	ym := now.Format("2006-01")
	regMap := h.ckPlantRegionMap(plants)
	var orgs []model.Org
	h.DB.Find(&orgs)
	orgMap := map[uint]model.Org{}
	for _, o := range orgs {
		orgMap[o.ID] = o
	}

	// 1. 提质增效统计 (G01)
	var cnt int64
	if h.DB.Model(&CkEfficiencyStat{}).Count(&cnt); cnt == 0 {
		r := rand.New(rand.NewSource(2501))
		var list []CkEfficiencyStat
		for idx, p := range plants {
			// 老厂/小厂进水 BOD 偏低触发「一厂一策」（虎丘、平江、运河南等）
			lowBod := p.BuiltYear <= 2010 || strings.Contains(p.ShortName, "虎丘") || strings.Contains(p.ShortName, "运河")
			bod := 116.0 + float64((idx*17)%42) + r.Float64()*10
			coll := 74.5 + float64((idx*7)%10) + r.Float64()*2.5
			fw := 14.0 + r.Float64()*8.0
			if lowBod {
				bod = 81.0 + float64((idx*9)%14) + r.Float64()*4
				coll = 62.5 + float64((idx*5)%6) + r.Float64()*2.5
				fw = 28.0 + r.Float64()*9.0
			}
			collected := r1(p.Capacity * 365 * (0.76 + r.Float64()*0.12) * 0.88) // 万m³/年生活污水
			living := r1(collected / (coll / 100))
			mTot := 18 + idx*4 + r.Intn(10)
			mClosed := int(math.Round(float64(mTot) * (0.68 + r.Float64()*0.25)))
			if mClosed > mTot {
				mClosed = mTot
			}
			note := "运行正常，进水浓度达标"
			if bod < 100 {
				note = "进水 BOD5 < 100 mg/L，列为「一厂一策」管网排查重点"
			}
			list = append(list, CkEfficiencyStat{
				PlantID: p.ID, YearMonth: ym, LivingGenM3: living, CollectedM3: collected,
				CollectionRate: r1(coll), BodInAvg: r1(bod), OnePlantPolicy: bod < 100,
				ForeignWaterPct: r1(fw), MisconnTotal: mTot, MisconnClosed: mClosed,
				MisconnRate: r1(float64(mClosed) / float64(mTot) * 100), DataSource: "ext_seed", Note: note,
			})
		}
		h.DB.Create(&list)
	}

	// 2. 区域月度计划 (G03 + X31)
	if h.DB.Model(&CkRegionPlan{}).Count(&cnt); cnt == 0 {
		var list []CkRegionPlan
		months := []string{now.AddDate(0, -1, 0).Format("2006-01"), ym}
		for idx, p := range plants {
			reg := regMap[p.ID]
			baseKwh := 0.27
			if p.Process == "MBR" {
				baseKwh = 0.34
			} else if p.Process == "AGS" {
				baseKwh = 0.25
			} else if p.Process == "MBBR_IFAS" {
				baseKwh = 0.29
			}
			baseDrug := 34.0 + float64((idx*3)%10)
			for _, m := range months {
				t, _ := time.ParseInLocation("2006-01", m, ckCST)
				daysInM := float64(t.AddDate(0, 1, -1).Day())
				planFlow := r1(p.Capacity * daysInM * (0.81 + float64(idx%3)*0.02))
				list = append(list, CkRegionPlan{
					RegionOrgID: reg.ID, PlantID: p.ID, Month: m, PlanInflow: planFlow,
					PlanKwhT: r2(baseKwh), PlanDrugT: r1(baseDrug), PlanCompRate: 99.5, PlanCollectRate: 74.0,
				})
			}
		}
		h.DB.Create(&list)
	}

	// 3. 近 24 个月月度历史汇总基线 (G07)
	if h.DB.Model(&CkMonthlyStat{}).Count(&cnt); cnt == 0 {
		r := rand.New(rand.NewSource(2507))
		var list []CkMonthlyStat
		curMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, ckCST)
		for idx, p := range plants {
			baseKwh := 0.28
			if p.Process == "MBR" {
				baseKwh = 0.35
			} else if p.Process == "AGS" {
				baseKwh = 0.255
			}
			for mOff := -23; mOff <= 0; mOff++ {
				mt := curMonth.AddDate(0, mOff, 0)
				daysInM := float64(mt.AddDate(0, 1, -1).Day())
				// 夏季水量略升，冬季碳源略增，今年整体效率比去年略改善
				seasonFlow := 1.0 + 0.08*math.Sin(float64(mt.Month()-4)/12*2*math.Pi)
				yrBoost := 1.0
				if mOff > -12 {
					yrBoost = 1.035
				}
				load := (0.76 + float64(idx%4)*0.04) * seasonFlow * yrBoost
				inflow := math.Round(p.Capacity * 1e4 * daysInM * load * (0.96 + r.Float64()*0.08))
				kwhFactor := 1.0
				if mOff > -12 {
					kwhFactor = 0.965 // 今年节能同比改善
				}
				power := math.Round(inflow * baseKwh * kwhFactor * (0.95 + r.Float64()*0.1))
				drugSeason := 1.0 + 0.12*math.Cos(float64(mt.Month()-1)/12*2*math.Pi)
				drug := math.Round(inflow * (0.036 * drugSeason) * (0.94 + r.Float64()*0.12))
				sludge := r1(inflow / 1e4 * 6.8 * (0.93 + r.Float64()*0.14))
				list = append(list, CkMonthlyStat{
					PlantID: p.ID, Month: mt.Format("2006-01"),
					Inflow: inflow, Power: power, Drug: drug, Sludge: sludge, Source: "seed_baseline",
				})
			}
		}
		h.DB.CreateInBatches(&list, 200)
	}

	// 4. 按效结算规则 (G09)
	if h.DB.Model(&CkSettlementRule{}).Count(&cnt); cnt == 0 {
		modes := []string{"按达标水量", "按污染物削减量", "基本水量+绩效考核"}
		var list []CkSettlementRule
		for idx, p := range plants {
			price := 1.22 + float64(idx%4)*0.05
			if p.Standard != "一级A" {
				price += 0.08
			}
			list = append(list, CkSettlementRule{
				PlantID: p.ID, ContractCode: fmt.Sprintf("EFF-%d-%02d", now.Year(), p.ID),
				Mode: modes[idx%len(modes)], BasePrice: r2(price),
				CodReducePrice: 0.95, Nh3ReducePrice: 4.8,
				GuaranteedFlow: r1(p.Capacity * 0.78), PenaltyPerOverDay: 5000,
			})
		}
		h.DB.Create(&list)
	}

	// 5. 重大危险源 (G11)
	if h.DB.Model(&CkMajorHazard{}).Count(&cnt); cnt == 0 {
		var gasPts []model.MonitorPoint
		h.DB.Where("kind = ?", "gas").Order("id").Find(&gasPts)
		gasByPlant := map[uint]model.MonitorPoint{}
		for _, g := range gasPts {
			if _, ok := gasByPlant[g.PlantID]; !ok {
				gasByPlant[g.PlantID] = g
			}
		}
		var list []CkMajorHazard
		for idx, p := range plants {
			o := orgMap[p.OrgID]
			lng, lat := o.Lng, o.Lat
			if lng == 0 {
				lng, lat = 120.62+float64(idx)*0.02, 31.30+float64(idx%3)*0.02
			}
			gp := gasByPlant[p.ID]
			if strings.Contains(p.SludgeRoute, "沼气") || strings.Contains(p.SludgeRoute, "厌氧") {
				list = append(list, CkMajorHazard{
					PlantID: p.ID, Code: fmt.Sprintf("HZ-%02d-BG", p.ID),
					Name: p.ShortName + "厌氧消化沼气柜区", Kind: "沼气", Level: "一级",
					Location: "污泥厌氧消化区", Lng: lng + 0.0028, Lat: lat + 0.0018,
					Substance: "CH4 / H2S 混合沼气", Threshold: "CH4 < 25%LEL · 储气量 ≤ 4000 m³",
					CurrentQty: 2680, Unit: "m³", Status: "预警", Owner: "张安全", MonitorPointID: gp.ID,
				})
			}
			list = append(list,
				CkMajorHazard{
					PlantID: p.ID, Code: fmt.Sprintf("HZ-%02d-CH1", p.ID),
					Name: p.ShortName + "次氯酸钠储罐区", Kind: "危化品", Level: "二级",
					Location: "加药间南侧罐区", Lng: lng - 0.0022, Lat: lat + 0.0015,
					Substance: "次氯酸钠溶液 (10%)", Threshold: "储量上限 30 t · 围堰防泄漏",
					CurrentQty: r1(14.5 + float64(idx%5)*2.3), Unit: "t", Status: "正常", Owner: "李化验",
				},
				CkMajorHazard{
					PlantID: p.ID, Code: fmt.Sprintf("HZ-%02d-CF1", p.ID),
					Name: p.ShortName + "进水泵房集水深井", Kind: "有限空间", Level: "三级",
					Location: "粗格栅及进水泵房", Lng: lng + 0.0016, Lat: lat - 0.0021,
					Substance: "H2S / CH4 有毒窒息气体", Threshold: "H2S < 10 ppm · O2 19.5–23.5%",
					CurrentQty: r2(2.1 + float64(idx%4)*0.8), Unit: "ppm(H2S)", Status: func() string {
						if idx%4 == 2 {
							return "预警"
						}
						return "正常"
					}(), Owner: "王运行", MonitorPointID: gp.ID,
				},
			)
		}
		h.DB.Create(&list)
	}
}

// ckPermitsByPlant 读取 wwtp_permit_limits 按 plant_id -> factor 索引。
func (h *H) ckPermitsByPlant(ids []uint) map[uint]map[string]WwtpPermitLimit {
	out := map[uint]map[string]WwtpPermitLimit{}
	if !h.DB.Migrator().HasTable(&WwtpPermitLimit{}) || len(ids) == 0 {
		return out
	}
	var rows []WwtpPermitLimit
	h.DB.Where("plant_id IN ?", ids).Find(&rows)
	for _, r := range rows {
		if out[r.PlantID] == nil {
			out[r.PlantID] = map[string]WwtpPermitLimit{}
		}
		out[r.PlantID][r.Factor] = r
	}
	return out
}

// ckMetricDefLimits 读取 metric_defs 的默认限值。
func (h *H) ckMetricDefLimits() map[string]float64 {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	out := map[string]float64{}
	for _, d := range defs {
		out[d.Code] = d.Limit
	}
	return out
}

// ckValidRatesCache 为 ckValidRates 的 30s 缓存载荷（JSON 反序列化支持 map[uint]float64）。
type ckValidRatesCache struct {
	ByPlant map[uint]float64 `json:"byPlant"`
	Source  string           `json:"source"`
}

const ckValidRatesCacheTTL = 30 * time.Second

// ckValidRates 计算各厂 HJ 356 有效率：优先探测 monitor_readings.q，其次 ww_quality_flags，最后按实收小时完整性兜底。
// 当绑定了 h.Cache 时，对结果缓存 30s，避免高频刷新重复触发 monitor_readings 全区间聚合慢 SQL。
func (h *H) ckValidRates(ids []uint, start, end time.Time) (byPlant map[uint]float64, source string) {
	byPlant = map[uint]float64{}
	if len(ids) == 0 {
		return byPlant, "none"
	}
	store := h.dataCacheStore()
	cacheKey := ""
	if store != nil {
		cacheKey = fmt.Sprintf("dash:ck:valid_rates:%s:%d:%d", sortedPlantKey(ids), start.Unix(), end.Unix())
		var cached ckValidRatesCache
		if ok, err := store.GetJSON(context.Background(), cacheKey, &cached); err == nil && ok {
			if cached.ByPlant == nil {
				cached.ByPlant = map[uint]float64{}
			}
			return cached.ByPlant, cached.Source
		}
	}
	saveCache := func(res map[uint]float64, src string) (map[uint]float64, string) {
		if store != nil && cacheKey != "" {
			_ = store.SetJSON(context.Background(), cacheKey, ckValidRatesCache{
				ByPlant: res,
				Source:  src,
			}, ckValidRatesCacheTTL)
		}
		return res, src
	}
	// 1) 若第 0 批已加 monitor_readings.q 列，尝试读取质控标记
	if h.DB.Migrator().HasColumn(&model.MonitorReading{}, "q") {
		var rows []struct {
			PlantID uint
			Total   int64
			Valid   int64
		}
		err := h.DB.Raw(`SELECT mp.plant_id AS plant_id, COUNT(*) AS total, SUM(CASE WHEN mr.q = 0 THEN 1 ELSE 0 END) AS valid
			FROM monitor_readings mr JOIN monitor_points mp ON mp.id = mr.point_id
			WHERE mp.plant_id IN ? AND mp.kind = 'quality' AND mr.ts >= ? AND mr.ts < ?
			GROUP BY mp.plant_id`, ids, start, end).Scan(&rows).Error
		if err == nil && len(rows) > 0 {
			for _, r := range rows {
				if r.Total > 0 {
					byPlant[r.PlantID] = r2(float64(r.Valid) / float64(r.Total) * 100)
				}
			}
			if len(byPlant) > 0 {
				return saveCache(byPlant, "iot_q_live")
			}
		}
	}
	// 2) 若 ww_quality_flags 存在（第 1 批 ext 种子或实时采集同步），统计 HJ 356 有效率
	if h.DB.Migrator().HasTable(&ckQualityFlagRow{}) {
		var rows []struct {
			PlantID uint
			Total   int64
			Valid   int64
		}
		err := h.DB.Model(&ckQualityFlagRow{}).
			Select("plant_id, COUNT(*) AS total, SUM(CASE WHEN q = 0 THEN 1 ELSE 0 END) AS valid").
			Where("plant_id IN ? AND ts >= ? AND ts < ?", ids, start, end).
			Group("plant_id").Scan(&rows).Error
		if err == nil && len(rows) > 0 {
			for _, r := range rows {
				if r.Total > 0 {
					byPlant[r.PlantID] = r2(float64(r.Valid) / float64(r.Total) * 100)
				}
			}
			if len(byPlant) > 0 {
				return saveCache(byPlant, "ww_quality_flags")
			}
		}
	}
	// 3) 兜底：根据 metric_points 出水四项实收点数 / 应测点数估算
	hours := math.Max(1, math.Round(end.Sub(start).Hours()))
	var cnts []struct {
		PlantID uint
		N       int64
	}
	h.DB.Model(&model.MetricPoint{}).
		Select("plant_id, COUNT(*) AS n").
		Where("plant_id IN ? AND code IN ? AND ts >= ? AND ts < ?", ids, complianceCodes, start, end).
		Group("plant_id").Scan(&cnts)
	exp := hours * float64(len(complianceCodes))
	for _, c := range cnts {
		byPlant[c.PlantID] = r2(math.Min(100, float64(c.N)/exp*100))
	}
	return saveCache(byPlant, "metric_points_completeness")
}

// ckEvalCompliance 分厂评估许可达标（今日/昨日窗口 + 近30天日均达标率 + 瞬时超标次数与最长持续小时 + HJ356 有效率）。
func (h *H) ckEvalCompliance(plants []model.Plant, now time.Time) (gin.H, map[uint]gin.H) {
	ids := make([]uint, 0, len(plants))
	for _, p := range plants {
		ids = append(ids, p.ID)
	}
	permits := h.ckPermitsByPlant(ids)
	defLim := h.ckMetricDefLimits()
	start30 := now.AddDate(0, 0, -30)
	var pts []model.MetricPoint
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND code IN ? AND ts >= ? AND ts <= ?", ids, complianceCodes, start30, now).
			Order("plant_id, code, ts").Find(&pts)
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ckCST)
	periodLabel := "今日 00:00 至今"
	hasToday := false
	for _, pt := range pts {
		if !pt.TS.In(ckCST).Before(todayStart) {
			hasToday = true
			break
		}
	}
	curStart := todayStart
	if !hasToday {
		// 演示库若最新数据停在昨日/前24h，自动取最近24小时作为实时窗口并显式标出时段
		curStart = now.Add(-24 * time.Hour)
		periodLabel = "近 24 小时（今日暂无整点入库）"
	}

	validTodayMap, validSrc := h.ckValidRates(ids, curStart, now)
	valid30Map, _ := h.ckValidRates(ids, start30, now)

	type dayBucket struct {
		sum float64
		n   int
	}
	type factorAgg struct {
		curSum   float64
		curN     int
		curMax   float64
		curInstO int
		instO30  int
		persist  int
		curRun   int
		days30   map[string]*dayBucket
	}
	byPF := map[uint]map[string]*factorAgg{}
	for _, id := range ids {
		byPF[id] = map[string]*factorAgg{}
		for _, c := range complianceCodes {
			byPF[id][c] = &factorAgg{days30: map[string]*dayBucket{}}
		}
	}
	for _, pt := range pts {
		fa := byPF[pt.PlantID][pt.Code]
		if fa == nil {
			continue
		}
		_, instLim := mdPermitDailyInstant(permits, pt.PlantID, pt.Code, defLim[pt.Code])
		lt := pt.TS.In(ckCST)
		dayKey := lt.Format("2006-01-02")
		db := fa.days30[dayKey]
		if db == nil {
			db = &dayBucket{}
			fa.days30[dayKey] = db
		}
		db.sum += pt.Value
		db.n++
		overInst := instLim > 0 && pt.Value > instLim
		if overInst {
			fa.instO30++
		}
		if !lt.Before(curStart) {
			fa.curSum += pt.Value
			fa.curN++
			if pt.Value > fa.curMax {
				fa.curMax = pt.Value
			}
			if overInst {
				fa.curInstO++
				fa.curRun++
				if fa.curRun > fa.persist {
					fa.persist = fa.curRun
				}
			} else {
				fa.curRun = 0
			}
		}
	}

	plantRows := make([]gin.H, 0, len(plants))
	plantMap := map[uint]gin.H{}
	var dailyPassPlants, dailyOverPlants, instOverTodayTot, instOver30Tot, maxPersistAll int
	var sumPass30, sumMeas30 int
	var validSumToday, validSum30 float64
	var validN int

	for _, p := range plants {
		allDays := map[string]bool{}
		dailyPassCur := true
		hasCur := false
		instOverCur, instOver30, maxPersist := 0, 0, 0
		factors := map[string]gin.H{}
		for _, code := range complianceCodes {
			fa := byPF[p.ID][code]
			dLim, iLim := mdPermitDailyInstant(permits, p.ID, code, defLim[code])
			curAvg := 0.0
			overCurDaily := false
			if fa.curN > 0 {
				hasCur = true
				curAvg = r2(fa.curSum / float64(fa.curN))
				if dLim > 0 && curAvg > dLim {
					overCurDaily = true
					dailyPassCur = false
				}
			}
			for dk, db := range fa.days30 {
				if db.n == 0 {
					continue
				}
				okDay := dLim <= 0 || db.sum/float64(db.n) <= dLim
				if prev, seen := allDays[dk]; seen {
					allDays[dk] = prev && okDay
				} else {
					allDays[dk] = okDay
				}
			}
			instOverCur += fa.curInstO
			instOver30 += fa.instO30
			if fa.persist > maxPersist {
				maxPersist = fa.persist
			}
			factors[code] = gin.H{
				"avg": curAvg, "max": r2(fa.curMax), "dailyLimit": dLim, "instantLimit": iLim,
				"overDaily": overCurDaily, "instantOver": fa.curInstO, "instantOver30d": fa.instO30, "samples": fa.curN,
			}
		}
		meas30, pass30 := len(allDays), 0
		for _, ok := range allDays {
			if ok {
				pass30++
			}
		}
		sumMeas30 += meas30
		sumPass30 += pass30
		rate30 := mdDayRate(pass30, meas30)
		dailyStatus := "暂无数据"
		if hasCur {
			if dailyPassCur {
				dailyStatus = "达标"
				dailyPassPlants++
			} else {
				dailyStatus = "超标"
				dailyOverPlants++
			}
		}
		instStatus := "正常"
		if instOverCur > 0 {
			instStatus = "瞬时超限"
		}
		instOverTodayTot += instOverCur
		instOver30Tot += instOver30
		if maxPersist > maxPersistAll {
			maxPersistAll = maxPersist
		}
		vt := validTodayMap[p.ID]
		v30 := valid30Map[p.ID]
		if vt == 0 && v30 > 0 {
			vt = v30
		}
		if v30 > 0 {
			validSumToday += vt
			validSum30 += v30
			validN++
		}
		row := gin.H{
			"plantId": p.ID, "plantName": p.ShortName, "orgId": p.OrgID,
			"processCode": p.Process, "processName": seed.ProcessName[p.Process], "standard": p.Standard,
			"dailyPass": hasCur && dailyPassCur, "dailyStatus": dailyStatus,
			"dailyRate30d": rate30, "measuredDays30d": meas30, "passDays30d": pass30,
			"instantOverToday": instOverCur, "instantOver30d": instOver30, "maxPersistHours": maxPersist,
			"instantStatus": instStatus, "validRateToday": vt, "validRate30d": v30,
			"validSource": validSrc, "factors": factors,
		}
		plantRows = append(plantRows, row)
		plantMap[p.ID] = row
	}
	avgVT, avgV30 := 0.0, 0.0
	if validN > 0 {
		avgVT = r2(validSumToday / float64(validN))
		avgV30 = r2(validSum30 / float64(validN))
	}
	return gin.H{
		"summary": gin.H{
			"plantCount": len(plants), "dailyPassPlants": dailyPassPlants, "dailyOverPlants": dailyOverPlants,
			"dailyRate30d":     mdDayRate(sumPass30, sumMeas30),
			"instantOverToday": instOverTodayTot, "instantOver30d": instOver30Tot, "maxPersistHours": maxPersistAll,
			"validRateToday": avgVT, "validRate30d": avgV30, "validSource": validSrc,
			"periodLabel": periodLabel, "basis": mdRateBasis,
			"permitNotice": "GB 18918-2002 修改单（2026-03-01起）区分日均与瞬时限值；许可证副本待核对",
		},
		"plants": plantRows,
	}, plantMap
}

// ckBuildEfficiency 计算提质增效一张图（G01），优先用近 7d metric_points.bod_in 实时覆盖。
func (h *H) ckBuildEfficiency(plants []model.Plant, now time.Time) (gin.H, map[uint]CkEfficiencyStat) {
	ids := make([]uint, 0, len(plants))
	plantByID := map[uint]model.Plant{}
	for _, p := range plants {
		ids = append(ids, p.ID)
		plantByID[p.ID] = p
	}
	var stats []CkEfficiencyStat
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("plant_id").Find(&stats)
	}
	// 近 7d 实时 metric_points.bod_in / collection_rate / foreign_water_ratio 探测（第 0 批或 ext 种子写入后优先使用）
	bodAvgMap := map[uint]float64{}
	collMap := map[uint]float64{}
	fwMap := map[uint]float64{}
	if len(ids) > 0 {
		var aggs []struct {
			PlantID uint
			Code    string
			Avg     float64
		}
		h.DB.Model(&model.MetricPoint{}).
			Select("plant_id, code, avg(value) as avg").
			Where("plant_id IN ? AND code IN ? AND ts >= ?", ids, []string{"bod_in", "collection_rate", "foreign_water_ratio"}, now.AddDate(0, 0, -7)).
			Group("plant_id, code").Scan(&aggs)
		for _, a := range aggs {
			switch a.Code {
			case "bod_in":
				bodAvgMap[a.PlantID] = r1(a.Avg)
			case "collection_rate":
				collMap[a.PlantID] = r1(a.Avg)
			case "foreign_water_ratio":
				fwMap[a.PlantID] = r1(a.Avg)
			}
		}
	}
	// 旱天出流排口计数（作为混错接线索）
	dryMap := map[uint]int64{}
	if len(ids) > 0 {
		var dryRows []struct {
			PlantID uint
			N       int64
		}
		h.DB.Model(&model.Outfall{}).Select("plant_id, count(*) as n").
			Where("plant_id IN ? AND dry_flow = ?", ids, true).Group("plant_id").Scan(&dryRows)
		for _, r := range dryRows {
			dryMap[r.PlantID] = r.N
		}
	}

	statMap := map[uint]CkEfficiencyStat{}
	rows := make([]gin.H, 0, len(stats))
	var totLiving, totCollected, totCap, bodAboveCap, sumFW float64
	var misTot, misClosed, oneCount int
	var dryTot int64
	srcMode := "ext_seed"
	for _, s := range stats {
		p := plantByID[s.PlantID]
		src := s.DataSource
		if v, ok := bodAvgMap[s.PlantID]; ok && v > 0 {
			s.BodInAvg = v
			s.OnePlantPolicy = v < 100
			src = "metric_points"
			srcMode = "metric_points"
		}
		if v, ok := collMap[s.PlantID]; ok && v > 0 {
			s.CollectionRate = v
			if s.LivingGenM3 > 0 {
				s.CollectedM3 = r1(s.LivingGenM3 * v / 100)
			}
			src = "metric_points"
			srcMode = "metric_points"
		}
		if v, ok := fwMap[s.PlantID]; ok && v > 0 {
			s.ForeignWaterPct = v
		}
		if s.OnePlantPolicy {
			oneCount++
			s.Note = "进水 BOD5 < 100 mg/L，列为「一厂一策」重点整改"
		} else {
			bodAboveCap += p.Capacity
		}
		totLiving += s.LivingGenM3
		totCollected += s.CollectedM3
		totCap += p.Capacity
		sumFW += s.ForeignWaterPct
		misTot += s.MisconnTotal
		misClosed += s.MisconnClosed
		dryTot += dryMap[s.PlantID]
		statMap[s.PlantID] = s
		rows = append(rows, gin.H{
			"plantId": s.PlantID, "plantName": p.Name, "shortName": p.ShortName, "orgId": p.OrgID,
			"capacity": p.Capacity, "district": p.District, "collectionRate": s.CollectionRate,
			"livingGenM3": s.LivingGenM3, "collectedM3": s.CollectedM3, "bodInAvg": s.BodInAvg,
			"onePlantPolicy": s.OnePlantPolicy, "foreignWaterPct": s.ForeignWaterPct,
			"misconnTotal": s.MisconnTotal, "misconnClosed": s.MisconnClosed, "misconnRate": s.MisconnRate,
			"dryOutfalls": dryMap[s.PlantID], "dataSource": src, "note": s.Note,
		})
	}
	collRate, bodCapPct, avgFW, misRate := 0.0, 0.0, 0.0, 0.0
	if totLiving > 0 {
		collRate = r1(totCollected / totLiving * 100)
	}
	if totCap > 0 {
		bodCapPct = r1(bodAboveCap / totCap * 100)
	}
	if len(stats) > 0 {
		avgFW = r1(sumFW / float64(len(stats)))
	}
	if misTot > 0 {
		misRate = r1(float64(misClosed) / float64(misTot) * 100)
	}
	return gin.H{
		"summary": gin.H{
			"collectionRate": collRate, "policyTargetCollection": 70,
			"bodAbove100CapPct": bodCapPct, "policyTargetBodPct": 90,
			"totalCapacity": r1(totCap), "bodAbove100Cap": r1(bodAboveCap),
			"onePlantCount": oneCount, "plantCount": len(plants),
			"avgForeignWaterPct": avgFW, "misconnTotal": misTot, "misconnClosed": misClosed,
			"misconnCloseRate": misRate, "dryOutfallCount": dryTot, "dataSource": srcMode,
			"basis": "收集率=年处理生活污水量/生活污水产生量(目标≥70%)；进水BOD5<100mg/L标记「一厂一策」(建城〔2019〕52号)，BOD>100规模占比目标≥90%",
		},
		"plants": rows,
	}, statMap
}

// ckBuildAlarmSla 预警时效统计与同源合并（G05）。
func (h *H) ckBuildAlarmSla(ids []uint, names map[uint]string, now time.Time) gin.H {
	var alarms []model.Alarm
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("created_at desc").Find(&alarms)
	}
	byLv := map[string]int{"l1": 0, "l2": 0, "l3": 0}
	rawOpen := 0
	mergedSeen := map[string]bool{}
	var ackSumMin float64
	var ackN int
	var closeSumH float64
	var closeN int
	type escItem struct {
		ID             uint      `json:"id"`
		PlantID        uint      `json:"plantId"`
		PlantName      string    `json:"plantName"`
		Level          int       `json:"level"`
		Category       string    `json:"category"`
		Title          string    `json:"title"`
		Status         string    `json:"status"`
		AgeHours       float64   `json:"ageHours"`
		ThresholdHours float64   `json:"thresholdHours"`
		OverdueHours   float64   `json:"overdueHours"`
		CreatedAt      time.Time `json:"createdAt"`
	}
	var escalated []escItem
	slaLimit := map[int]float64{1: 2, 2: 12, 3: 24}

	for _, a := range alarms {
		if a.Status != "closed" {
			rawOpen++
			switch a.Level {
			case 1:
				byLv["l1"]++
			case 2:
				byLv["l2"]++
			default:
				byLv["l3"]++
			}
			// 同源合并：同厂同类别同标题按自然日归并
			dayKey := fmt.Sprintf("%d|%s|%s|%s", a.PlantID, a.Category, a.Title, a.CreatedAt.In(ckCST).Format("2006-01-02"))
			mergedSeen[dayKey] = true

			ageH := math.Max(0, now.Sub(a.CreatedAt).Hours())
			th := slaLimit[a.Level]
			if th == 0 {
				th = 24
			}
			if ageH > th {
				escalated = append(escalated, escItem{
					ID: a.ID, PlantID: a.PlantID, PlantName: names[a.PlantID],
					Level: a.Level, Category: a.Category, Title: a.Title, Status: a.Status,
					AgeHours: r1(ageH), ThresholdHours: th, OverdueHours: r1(ageH - th), CreatedAt: a.CreatedAt,
				})
			}
		}
		if a.Status != "open" && a.UpdatedAt.After(a.CreatedAt) {
			d := a.UpdatedAt.Sub(a.CreatedAt).Minutes()
			if d > 0 && d < 7*24*60 {
				ackSumMin += d
				ackN++
			}
		}
		if a.Status == "closed" && a.ClosedAt != nil && a.ClosedAt.After(a.CreatedAt) {
			d := a.ClosedAt.Sub(a.CreatedAt).Hours()
			if d >= 0 && d < 30*24 {
				closeSumH += d
				closeN++
			}
		}
	}
	sort.Slice(escalated, func(i, j int) bool {
		if escalated[i].Level != escalated[j].Level {
			return escalated[i].Level < escalated[j].Level
		}
		return escalated[i].OverdueHours > escalated[j].OverdueHours
	})
	escTop := escalated
	if len(escTop) > 6 {
		escTop = escTop[:6]
	}
	avgAck, avgClose := 0.0, 0.0
	if ackN > 0 {
		avgAck = r1(ackSumMin / float64(ackN))
	}
	if closeN > 0 {
		avgClose = r1(closeSumH / float64(closeN))
	}
	return gin.H{
		"rawOpenCount": rawOpen, "mergedOpenCount": len(mergedSeen),
		"openByLevel": byLv, "avgAckMin": avgAck, "ackSampleCount": ackN,
		"avgCloseHours": avgClose, "closeSampleCount": closeN,
		"overdueCount": len(escalated), "escalatedTop": escTop,
		"caliberNote": "同源合并按同厂同日同标题去重；确认时长由已处理告警状态更新时间估算；超时阈值 1级>2h / 2级>12h / 3级>24h",
	}
}

// ckBuildWorkOrders 工单统计（新建、超期、闭环，X32）。
func (h *H) ckBuildWorkOrders(ids []uint, now time.Time) gin.H {
	var wos []model.WorkOrder
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Find(&wos)
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ckCST)
	d7Start := now.AddDate(0, 0, -7)
	var newToday, new7d, draft, pending, processing, review, overdue, closed int
	typeCnt := map[string]int{}
	for _, w := range wos {
		typeCnt[w.Type]++
		if !w.CreatedAt.In(ckCST).Before(todayStart) {
			newToday++
		}
		if !w.CreatedAt.Before(d7Start) {
			new7d++
		}
		switch w.Status {
		case "draft":
			draft++
		case "pending":
			pending++
		case "processing":
			processing++
		case "review":
			review++
		case "done":
			closed++
		}
		if w.Status != "done" && w.DueAt != nil && w.DueAt.Before(now) {
			overdue++
		}
	}
	byType := []gin.H{}
	for k, n := range typeCnt {
		byType = append(byType, gin.H{"type": k, "count": n})
	}
	sort.Slice(byType, func(i, j int) bool { return byType[i]["count"].(int) > byType[j]["count"].(int) })
	closeRate := 0.0
	if len(wos) > 0 {
		closeRate = r1(float64(closed) / float64(len(wos)) * 100)
	}
	return gin.H{
		"total": len(wos), "newToday": newToday, "new7d": new7d,
		"draft": draft, "pending": pending, "processing": processing, "review": review,
		"overdue": overdue, "closed": closed, "closeRate": closeRate, "byType": byType,
	}
}

// ckOverviewExt 集团综合驾驶舱扩展数据（G01 + G02 + G05 + X32）。
func (h *H) ckOverviewExt(c *gin.Context) {
	h.ckEnsureT25Seeds()
	sc := mw.Get(c)
	ids := sc.PlantIDs
	var plants []model.Plant
	if len(ids) > 0 {
		h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	}
	names := h.plantNames(ids)
	now := ckNow()
	eff, _ := h.ckBuildEfficiency(plants, now)
	comp, _ := h.ckEvalCompliance(plants, now)
	alarmSla := h.ckBuildAlarmSla(ids, names, now)
	wos := h.ckBuildWorkOrders(ids, now)
	resp.OK(c, gin.H{
		"efficiency":      eff,
		"complianceToday": comp,
		"alarmSla":        alarmSla,
		"workOrders":      wos,
	})
}

// ckRegion 区域公司驾驶舱（G03 + X31）。
func (h *H) ckRegion(c *gin.Context) {
	h.ckEnsureT25Seeds()
	sc := mw.Get(c)
	ids := sc.PlantIDs
	var plants []model.Plant
	if len(ids) > 0 {
		h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	}
	now := ckNow()
	ym := now.Format("2006-01")
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, ckCST)
	daysInM := float64(monthStart.AddDate(0, 1, -1).Day())
	elapsedDays := math.Max(1, now.Sub(monthStart).Hours()/24)

	regByPlant := h.ckPlantRegionMap(plants)
	var orgs []model.Org
	h.DB.Find(&orgs)
	orgMap := map[uint]model.Org{}
	for _, o := range orgs {
		orgMap[o.ID] = o
	}

	eff, effMap := h.ckBuildEfficiency(plants, now)
	_ = eff
	_, compByPlant := h.ckEvalCompliance(plants, now)

	// 昨日与本月汇总
	ydRes, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power", "pac", "carbon"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "yesterday"}}, ids)
	monRes, _ := h.run(dsl.Query{Metrics: []string{"inflow", "power", "pac", "carbon"}, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "this_month"}}, ids)
	ydMap := map[uint]map[string]any{}
	if ydRes != nil {
		for _, r := range ydRes.Rows {
			if pid, ok := r["plantId"].(uint); ok {
				ydMap[pid] = r
			}
		}
	}
	ckUseCompleteYesterday(h.DB, ids, ydMap, ckNow())
	monMap := map[uint]map[string]any{}
	if monRes != nil {
		for _, r := range monRes.Rows {
			if pid, ok := r["plantId"].(uint); ok {
				monMap[pid] = r
			}
		}
	}

	// 计划表
	var plans []CkRegionPlan
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND month = ?", ids, ym).Find(&plans)
	}
	planByPlant := map[uint]CkRegionPlan{}
	for _, pl := range plans {
		planByPlant[pl.PlantID] = pl
	}

	// 一级预警与超期工单按厂统计
	lv1Map := map[uint]int{}
	openAlmMap := map[uint]int{}
	var alms []model.Alarm
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND status <> 'closed'", ids).Find(&alms)
	}
	for _, a := range alms {
		openAlmMap[a.PlantID]++
		if a.Level == 1 {
			lv1Map[a.PlantID]++
		}
	}
	overdueWoMap := map[uint]int{}
	var wos []model.WorkOrder
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND status <> 'done' AND due_at IS NOT NULL AND due_at < ?", ids, now).Find(&wos)
	}
	for _, w := range wos {
		overdueWoMap[w.PlantID]++
	}

	// 按区域分组聚合
	type regAcc struct {
		org             model.Org
		plants          []gin.H
		plantIDs        []uint
		cap             float64
		inflowYd        float64
		inflowMonth     float64
		powerMonth      float64
		drugMonth       float64
		planFlowToDate  float64
		planKwhWeighted float64
		planDrugW       float64
		planCompW       float64
		planCollW       float64
		compSum         float64
		instOver        int
		lv1Alarms       int
		openAlarms      int
		overdueWo       int
		livingTot       float64
		collTot         float64
		oneCount        int
		lngSum, latSum  float64
		geoN            int
	}
	regOrder := []uint{}
	regMap := map[uint]*regAcc{}
	for _, p := range plants {
		reg := regByPlant[p.ID]
		rid := reg.ID
		if rid == 0 {
			rid = p.OrgID
			reg = orgMap[p.OrgID]
		}
		acc := regMap[rid]
		if acc == nil {
			acc = &regAcc{org: reg}
			regMap[rid] = acc
			regOrder = append(regOrder, rid)
		}
		po := orgMap[p.OrgID]
		if po.Lng > 0 && po.Lat > 0 {
			acc.lngSum += po.Lng
			acc.latSum += po.Lat
			acc.geoN++
		}
		yd := ydMap[p.ID]
		mon := monMap[p.ID]
		inYd, _ := yd["inflow"].(float64)
		inMon, _ := mon["inflow"].(float64)
		pwMon, _ := mon["power"].(float64)
		pacMon, _ := mon["pac"].(float64)
		cbMon, _ := mon["carbon"].(float64)
		drugMon := pacMon + cbMon
		kwhT := 0.0
		drugT := 0.0
		if inMon > 0 {
			kwhT = r1(pwMon/inMon*1000) / 1000
			drugT = r1(drugMon / inMon * 1000)
		}
		loadRate := 0.0
		if p.Capacity > 0 && inYd > 0 {
			loadRate = r1(mdLoadPct(inYd/24, p.Capacity))
		}
		cp := compByPlant[p.ID]
		compRate, _ := cp["dailyRate30d"].(float64)
		instO, _ := cp["instantOverToday"].(int)
		ef := effMap[p.ID]
		pl := planByPlant[p.ID]
		planToDate := pl.PlanInflow * (elapsedDays / daysInM)
		planExec := 0.0
		if planToDate > 0 {
			planExec = r1((inMon / 1e4) / planToDate * 100)
		}

		acc.cap += p.Capacity
		acc.inflowYd += inYd
		acc.inflowMonth += inMon
		acc.powerMonth += pwMon
		acc.drugMonth += drugMon
		acc.planFlowToDate += planToDate
		acc.planKwhWeighted += pl.PlanKwhT * p.Capacity
		acc.planDrugW += pl.PlanDrugT * p.Capacity
		acc.planCompW += pl.PlanCompRate * p.Capacity
		acc.planCollW += pl.PlanCollectRate * p.Capacity
		acc.compSum += compRate
		acc.instOver += instO
		acc.lv1Alarms += lv1Map[p.ID]
		acc.openAlarms += openAlmMap[p.ID]
		acc.overdueWo += overdueWoMap[p.ID]
		acc.livingTot += ef.LivingGenM3
		acc.collTot += ef.CollectedM3
		if ef.OnePlantPolicy {
			acc.oneCount++
		}
		acc.plantIDs = append(acc.plantIDs, p.ID)
		acc.plants = append(acc.plants, gin.H{
			"plantId": p.ID, "orgId": p.OrgID, "name": p.Name, "shortName": p.ShortName,
			"capacity": p.Capacity, "processCode": p.Process, "processName": seed.ProcessName[p.Process],
			"lng": po.Lng, "lat": po.Lat,
			"inflowYesterday": r1(inYd / 1e4), "inflowMonth": r1(inMon / 1e4),
			"loadRate": loadRate, "kwhT": kwhT, "drugT": drugT,
			"dailyCompRate": compRate, "instantOver": instO,
			"collectionRate": ef.CollectionRate, "bodInAvg": ef.BodInAvg,
			"foreignWaterPct": ef.ForeignWaterPct, "onePlantPolicy": ef.OnePlantPolicy,
			"openLv1Alarms": lv1Map[p.ID], "overdueWorkOrders": overdueWoMap[p.ID],
			"planInflowToDate": r1(planToDate), "planExecRate": planExec,
			"planKwhT": pl.PlanKwhT, "planDrugT": pl.PlanDrugT,
		})
	}
	sort.Slice(regOrder, func(i, j int) bool { return regMap[regOrder[i]].org.Sort < regMap[regOrder[j]].org.Sort })

	reqRegionID, _ := strconv.Atoi(c.Query("regionId"))
	var selectedRID uint
	if reqRegionID > 0 {
		if _, ok := regMap[uint(reqRegionID)]; !ok {
			resp.Fail(c, 403, "无权访问该区域公司")
			return
		}
		selectedRID = uint(reqRegionID)
	} else if len(regOrder) > 0 {
		selectedRID = regOrder[0]
	}

	regionsOut := make([]gin.H, 0, len(regOrder))
	for _, rid := range regOrder {
		acc := regMap[rid]
		n := math.Max(1, float64(len(acc.plants)))
		kwhT, drugT, loadRate, collRate, execRate := 0.0, 0.0, 0.0, 0.0, 0.0
		if acc.inflowMonth > 0 {
			kwhT = r1(acc.powerMonth/acc.inflowMonth*1000) / 1000
			drugT = r1(acc.drugMonth / acc.inflowMonth * 1000)
		}
		if acc.cap > 0 {
			loadRate = r1(mdLoadPct(acc.inflowYd/24, acc.cap))
		}
		if acc.livingTot > 0 {
			collRate = r1(acc.collTot / acc.livingTot * 100)
		}
		if acc.planFlowToDate > 0 {
			execRate = r1((acc.inflowMonth / 1e4) / acc.planFlowToDate * 100)
		}
		lng, lat := 120.62, 31.30
		if acc.geoN > 0 {
			lng, lat = acc.lngSum/float64(acc.geoN), acc.latSum/float64(acc.geoN)
		}
		regionsOut = append(regionsOut, gin.H{
			"regionId": rid, "name": acc.org.Name, "code": acc.org.Code,
			"lng": r2(lng*100) / 100, "lat": r2(lat*100) / 100,
			"plantCount": len(acc.plants), "capacity": r1(acc.cap),
			"inflowYesterday": r1(acc.inflowYd / 1e4), "inflowMonth": r1(acc.inflowMonth / 1e4),
			"loadRate": loadRate, "dailyCompRate": r2(acc.compSum / n), "instantOver": acc.instOver,
			"kwhT": kwhT, "drugT": drugT, "openLv1Alarms": acc.lv1Alarms, "openAlarms": acc.openAlarms,
			"collectionRate": collRate, "onePlantCount": acc.oneCount,
			"overdueWorkOrders": acc.overdueWo, "planExecRate": execRate,
		})
	}

	// X31：选中区域的计划偏差 + 共性问题归纳
	var planDeviations []gin.H
	var commonIssues []gin.H
	var selPlants []gin.H
	var selSummary gin.H
	if acc := regMap[selectedRID]; acc != nil {
		selPlants = acc.plants
		for _, r := range regionsOut {
			if r["regionId"] == selectedRID {
				selSummary = r
				break
			}
		}
		capDen := math.Max(1, acc.cap)
		actFlow := r1(acc.inflowMonth / 1e4)
		planFlow := r1(acc.planFlowToDate)
		actKwh, actDrug, actColl := 0.0, 0.0, 0.0
		if acc.inflowMonth > 0 {
			actKwh = r1(acc.powerMonth/acc.inflowMonth*1000) / 1000
			actDrug = r1(acc.drugMonth / acc.inflowMonth * 1000)
		}
		if acc.livingTot > 0 {
			actColl = r1(acc.collTot / acc.livingTot * 100)
		}
		actComp := r2(acc.compSum / math.Max(1, float64(len(acc.plants))))
		planKwh := r1(acc.planKwhWeighted/capDen*1000) / 1000
		planDrug := r1(acc.planDrugW / capDen)
		planComp := r2(acc.planCompW / capDen)
		planColl := r1(acc.planCollW / capDen)

		mkDev := func(key, name, unit string, planV, actV float64, lowerBetter bool, note string) gin.H {
			diff := math.Round((actV-planV)*1000) / 1000
			pct := 0.0
			if planV != 0 {
				pct = r1((actV - planV) / planV * 100)
			}
			st := "正常"
			if lowerBetter {
				if pct > 8 {
					st = "超耗偏高"
				} else if pct > 3 {
					st = "轻度偏高"
				} else if pct < -3 {
					st = "优于计划"
				}
			} else {
				if pct < -8 {
					st = "滞后预警"
				} else if pct < -3 {
					st = "轻度滞后"
				} else if pct > 3 {
					st = "超额完成"
				}
			}
			return gin.H{"key": key, "name": name, "unit": unit, "planValue": planV, "actualValue": actV,
				"diffValue": diff, "diffPct": pct, "status": st, "note": note}
		}
		planDeviations = []gin.H{
			mkDev("inflow", "月累计处理水量", "万m³", planFlow, actFlow, false, fmt.Sprintf("计划按本月已过 %.1f/%.0f 天折算", elapsedDays, daysInM)),
			mkDev("kwh_t", "吨水电耗", "kWh/m³", planKwh, actKwh, true, "区域加权实测 vs 月度控制目标"),
			mkDev("drug_t", "吨水药耗", "g/m³", planDrug, actDrug, true, "(PAC+碳源)/处理水量"),
			mkDev("comp", "许可日均达标率", "%", planComp, actComp, false, "近30天未超标日/应测日"),
			mkDev("collect", "污水集中收集率", "%", planColl, actColl, false, "区域生活污水收集效能"),
		}

		// 共性问题归纳（跨厂规则识别）
		var lowBodPs, highFwPs, highKwhPs, highDrugPs, woPs, instPs []string
		for _, row := range selPlants {
			nm := row["shortName"].(string)
			if row["onePlantPolicy"] == true {
				lowBodPs = append(lowBodPs, fmt.Sprintf("%s(BOD %.0f)", nm, row["bodInAvg"]))
			}
			if row["foreignWaterPct"].(float64) >= 25 {
				highFwPs = append(highFwPs, fmt.Sprintf("%s(%.0f%%)", nm, row["foreignWaterPct"]))
			}
			if pk, k := row["planKwhT"].(float64), row["kwhT"].(float64); pk > 0 && k > pk*1.03 {
				highKwhPs = append(highKwhPs, fmt.Sprintf("%s(+%.1f%%)", nm, (k-pk)/pk*100))
			}
			if pd, d := row["planDrugT"].(float64), row["drugT"].(float64); pd > 0 && d > pd*1.05 {
				highDrugPs = append(highDrugPs, fmt.Sprintf("%s(+%.1f%%)", nm, (d-pd)/pd*100))
			}
			if row["overdueWorkOrders"].(int) > 0 || row["openLv1Alarms"].(int) > 0 {
				woPs = append(woPs, nm)
			}
			if row["instantOver"].(int) > 0 {
				instPs = append(instPs, fmt.Sprintf("%s(%d次)", nm, row["instantOver"]))
			}
		}
		if len(lowBodPs) > 0 {
			commonIssues = append(commonIssues, gin.H{
				"code": "LOW_BOD", "title": "进水浓度偏低（一厂一策共性）", "category": "提质增效",
				"severity": func() string {
					if len(lowBodPs) >= 2 {
						return "高"
					}
					return "中"
				}(),
				"affectedCount": len(lowBodPs), "affectedPlants": lowBodPs,
				"metricSummary": fmt.Sprintf("涉及 %d 座厂，进水 BOD5 低于 100 mg/L", len(lowBodPs)),
				"suggestion":    "联合排水管网板块核查片区高外水比例与晴天出流排口，推进混错接销号整改",
			})
		}
		if len(highFwPs) > 0 {
			commonIssues = append(commonIssues, gin.H{
				"code": "HIGH_FW", "title": "管网外水入流入渗偏高", "category": "管网收集",
				"severity": "中", "affectedCount": len(highFwPs), "affectedPlants": highFwPs,
				"metricSummary": fmt.Sprintf("涉及 %d 座厂片区外水比例 ≥ 25%%", len(highFwPs)),
				"suggestion":    "结合管网晴雨比与充满度监测定位入渗高风险区段，纳入区域年度管网修复计划",
			})
		}
		if len(highKwhPs) > 0 {
			commonIssues = append(commonIssues, gin.H{
				"code": "HIGH_KWH", "title": "吨水电耗高于月度计划指标", "category": "能耗管控",
				"severity": "中", "affectedCount": len(highKwhPs), "affectedPlants": highKwhPs,
				"metricSummary": fmt.Sprintf("%d 座厂吨水电耗超计划 >3%%", len(highKwhPs)),
				"suggestion":    "检查生物池精准曝气 DO 设定及鼓风机运行台数/频率匹配度，推进峰谷错峰",
			})
		}
		if len(highDrugPs) > 0 {
			commonIssues = append(commonIssues, gin.H{
				"code": "HIGH_DRUG", "title": "药剂单耗超计划偏差", "category": "药耗控制",
				"severity": "中", "affectedCount": len(highDrugPs), "affectedPlants": highDrugPs,
				"metricSummary": fmt.Sprintf("%d 座厂吨水药耗超计划 >5%%", len(highDrugPs)),
				"suggestion":    "启用 PAC/碳源前馈控制并核对在线仪表与化验比对偏差，防止过量投加",
			})
		}
		if len(instPs) > 0 {
			commonIssues = append(commonIssues, gin.H{
				"code": "INST_OVER", "title": "出水瞬时值存在超限波动", "category": "达标合规",
				"severity": "高", "affectedCount": len(instPs), "affectedPlants": instPs,
				"metricSummary": fmt.Sprintf("%d 座厂出现小时值超修改单瞬时限值", len(instPs)),
				"suggestion":    "核查进水冲击负荷时段，确保总氮/总磷控制目标保持在限值 80% 安全余量以内",
			})
		}
		if len(woPs) > 0 {
			commonIssues = append(commonIssues, gin.H{
				"code": "WO_DELAY", "title": "工单超期或一级预警待督办", "category": "运维执行",
				"severity": "中", "affectedCount": len(woPs), "affectedPlants": woPs,
				"metricSummary": fmt.Sprintf("%d 座厂存在超期工单或一级未闭环预警", len(woPs)),
				"suggestion":    "到业务系统「我的工作 / 超时督办」推动闭环，跟踪责任班组时效",
			})
		}
	}

	resp.OK(c, gin.H{
		"month": ym, "regions": regionsOut, "selectedRegionId": selectedRID,
		"selectedSummary": selSummary, "plants": selPlants,
		"planDeviations": planDeviations, "commonIssues": commonIssues,
		"caliberNote": "区域汇总严格按当前登录账号 PlantIDs 数据权限过滤；计划进度按本月已过天数折算；" + mdLoadBasis,
	})
}

// ckUseCompleteYesterday replaces partial yesterday aggregates with the latest
// earlier natural day that has at least 20 hourly inflow samples for that plant.
func ckUseCompleteYesterday(db *gorm.DB, ids []uint, out map[uint]map[string]any, now time.Time) {
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&model.MetricPoint{}) {
		return
	}
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ckCST).AddDate(0, 0, -1)
	end := yesterday.AddDate(0, 0, 1)
	var rows []struct {
		PlantID uint
		N       int64
	}
	if db.Model(&model.MetricPoint{}).Select("plant_id, count(*) as n").Where("plant_id IN ? AND code = ? AND ts >= ? AND ts < ?", ids, "inflow", yesterday, end).Group("plant_id").Scan(&rows).Error != nil {
		return
	}
	for _, row := range rows {
		if row.N >= 20 {
			continue
		}
		var prior []model.MetricPoint
		if db.Select("ts").Where("plant_id = ? AND code = ? AND ts < ? AND ts >= ?", row.PlantID, "inflow", yesterday, yesterday.AddDate(0, 0, -14)).Find(&prior).Error != nil {
			continue
		}
		dayCounts := map[string]int{}
		for _, point := range prior {
			dayCounts[point.TS.In(ckCST).Format("2006-01-02")]++
		}
		var completeDay time.Time
		for day, count := range dayCounts {
			if count < 20 {
				continue
			}
			parsed, err := time.ParseInLocation("2006-01-02", day, ckCST)
			if err == nil && parsed.After(completeDay) {
				completeDay = parsed
			}
		}
		if completeDay.IsZero() {
			continue
		}
		dayEnd := completeDay.AddDate(0, 0, 1)
		var sums []struct {
			Code  string
			Total float64
		}
		if db.Model(&model.MetricPoint{}).Select("code, sum(value) as total").Where("plant_id = ? AND code IN ? AND ts >= ? AND ts < ?", row.PlantID, []string{"inflow", "power", "pac", "carbon"}, completeDay, dayEnd).Group("code").Scan(&sums).Error != nil {
			continue
		}
		m := out[row.PlantID]
		if m == nil {
			m = map[string]any{"plantId": row.PlantID}
			out[row.PlantID] = m
		}
		for _, s := range sums {
			m[s.Code] = s.Total
		}
	}
}

// ckTwinEvents 城市数字孪生可三维定位事件 + 关联摄像头弹窗数据（G04）。
func (h *H) ckTwinEvents(c *gin.Context) {
	sc := mw.Get(c)
	ids := sc.PlantIDs
	names := h.plantNames(ids)
	if len(ids) == 0 {
		resp.OK(c, gin.H{"events": []any{}})
		return
	}
	var plants []model.Plant
	h.DB.Where("id IN ?", ids).Find(&plants)
	var orgs []model.Org
	h.DB.Find(&orgs)
	orgMap := map[uint]model.Org{}
	for _, o := range orgs {
		orgMap[o.ID] = o
	}
	plantGeoMap := map[uint][2]float64{}
	for _, p := range plants {
		o := orgMap[p.OrgID]
		plantGeoMap[p.ID] = [2]float64{o.Lng, o.Lat}
	}

	var cams []AICamera
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, id").Find(&cams)
	camByID := map[uint]AICamera{}
	camsByPlant := map[uint][]AICamera{}
	for _, cm := range cams {
		camByID[cm.ID] = cm
		camsByPlant[cm.PlantID] = append(camsByPlant[cm.PlantID], cm)
	}
	var algos []AIVisionAlgo
	h.DB.Find(&algos)
	algoName := map[string]string{}
	for _, a := range algos {
		algoName[a.Code] = a.Name
	}
	streamMap := map[uint]string{}
	if h.DB.Migrator().HasColumn(&twinCamStream{}, "stream_url") && len(cams) > 0 {
		var streams []twinCamStream
		h.DB.Find(&streams)
		for _, s := range streams {
			if s.StreamURL != nil {
				streamMap[s.ID] = strings.TrimSpace(*s.StreamURL)
			}
		}
	}

	var pumps []model.PumpStation
	h.DB.Where("plant_id IN ?", ids).Find(&pumps)
	pumpByPlant := map[uint][]model.PumpStation{}
	for _, pm := range pumps {
		pumpByPlant[pm.PlantID] = append(pumpByPlant[pm.PlantID], pm)
	}
	var outfalls []model.Outfall
	h.DB.Where("plant_id IN ?", ids).Find(&outfalls)
	outByPlant := map[uint][]model.Outfall{}
	for _, o := range outfalls {
		outByPlant[o.PlantID] = append(outByPlant[o.PlantID], o)
	}

	mkCamObj := func(cm AICamera) gin.H {
		var aNames []string
		for _, a := range strings.Split(cm.Algos, ",") {
			a = strings.TrimSpace(a)
			if n, ok := algoName[a]; ok {
				aNames = append(aNames, n)
			} else if a != "" {
				aNames = append(aNames, a)
			}
		}
		return gin.H{
			"id": cm.ID, "code": cm.Code, "name": cm.Name, "location": cm.Location,
			"online": cm.Online, "algoNames": aNames, "streamUrl": streamMap[cm.ID],
		}
	}

	pickCam := func(pid uint, loc string) (AICamera, bool) {
		list := camsByPlant[pid]
		for _, cm := range list {
			if loc != "" && strings.Contains(cm.Location, loc) {
				return cm, true
			}
		}
		if len(list) > 0 {
			return list[0], true
		}
		return AICamera{}, false
	}

	var events []gin.H
	// 1) 未关闭告警
	var alarms []model.Alarm
	h.DB.Where("plant_id IN ? AND status <> 'closed'", ids).Order("level, created_at desc").Limit(18).Find(&alarms)
	for i, al := range alarms {
		base := plantGeoMap[al.PlantID]
		lng, lat := base[0]+float64((i%5)-2)*0.0028, base[1]+float64((i%3)-1)*0.0022
		locHint := "厂区"
		if al.Category == "管网" || al.Category == "排口" {
			if os := outByPlant[al.PlantID]; len(os) > 0 {
				o := os[i%len(os)]
				lng, lat = o.Lng, o.Lat
				locHint = "排口"
			}
		} else if strings.Contains(al.Title, "泵") {
			if ps := pumpByPlant[al.PlantID]; len(ps) > 0 {
				pm := ps[i%len(ps)]
				lng, lat = pm.Lng, pm.Lat
				locHint = "泵站"
			}
		}
		var camObj gin.H
		if cm, ok := pickCam(al.PlantID, locHint); ok {
			camObj = mkCamObj(cm)
		}
		events = append(events, gin.H{
			"id": fmt.Sprintf("alarm-%d", al.ID), "rawId": al.ID, "eventType": "alarm",
			"plantId": al.PlantID, "plantName": names[al.PlantID], "level": al.Level,
			"category": al.Category, "source": al.Source, "title": al.Title, "desc": al.Content,
			"status": al.Status, "lng": lng, "lat": lat, "location": locHint, "createdAt": al.CreatedAt,
			"camera": camObj,
		})
	}
	// 2) 待处理视觉 AI 事件
	var vis []AIVisionEvent
	h.DB.Where("plant_id IN ? AND status = ?", ids, "pending").Order("level, created_at desc").Limit(12).Find(&vis)
	for i, v := range vis {
		base := plantGeoMap[v.PlantID]
		lng, lat := base[0]+float64((i%4)-1)*0.0024, base[1]-float64((i%3)-1)*0.0018
		if v.Location == "排口" && len(outByPlant[v.PlantID]) > 0 {
			o := outByPlant[v.PlantID][i%len(outByPlant[v.PlantID])]
			lng, lat = o.Lng, o.Lat
		} else if v.Location == "泵站" && len(pumpByPlant[v.PlantID]) > 0 {
			pm := pumpByPlant[v.PlantID][i%len(pumpByPlant[v.PlantID])]
			lng, lat = pm.Lng, pm.Lat
		}
		var camObj gin.H
		if cm, ok := camByID[v.CameraID]; ok {
			camObj = mkCamObj(cm)
			camObj["bbox"] = v.BBox
			camObj["algoName"] = v.AlgoName
			camObj["confidence"] = v.Confidence
		}
		events = append(events, gin.H{
			"id": fmt.Sprintf("vision-%d", v.ID), "rawId": v.ID, "eventType": "vision",
			"plantId": v.PlantID, "plantName": names[v.PlantID], "level": v.Level,
			"category": "视频AI", "source": "video", "title": fmt.Sprintf("%s · %s", v.AlgoName, v.CameraName),
			"desc":   fmt.Sprintf("置信度 %.0f%% · 区域：%s", v.Confidence*100, v.Location),
			"status": v.Status, "lng": lng, "lat": lat, "location": v.Location, "createdAt": v.CreatedAt,
			"camera": camObj,
		})
	}
	// 3) 旱天出流排口异常
	var dryOuts []model.Outfall
	h.DB.Where("plant_id IN ? AND dry_flow = ?", ids, true).Order("id").Limit(8).Find(&dryOuts)
	for _, o := range dryOuts {
		var camObj gin.H
		if cm, ok := pickCam(o.PlantID, "排口"); ok {
			camObj = mkCamObj(cm)
		}
		events = append(events, gin.H{
			"id": fmt.Sprintf("outfall-%d", o.ID), "rawId": o.ID, "eventType": "outfall",
			"plantId": o.PlantID, "plantName": names[o.PlantID], "level": 2,
			"category": "旱天排水", "source": "rule", "title": fmt.Sprintf("排口 %s 旱天异常出流", o.Code),
			"desc":   fmt.Sprintf("受纳水体：%s · 状态：%s", o.River, o.Status),
			"status": "open", "lng": o.Lng, "lat": o.Lat, "location": o.River, "createdAt": o.UpdatedAt,
			"camera": camObj,
		})
	}
	resp.OK(c, gin.H{"events": events})
}

// ckBenchmarkExt 对标考核扩展接口：按规模/工艺分组对标（G06）、同环比与累计（G07）、正式考核排名（biz_assess_*）。
func (h *H) ckBenchmarkExt(c *gin.Context) {
	if h.DemoSeedEnabled() {
		h.ckEnsureT25Seeds()
		h.bizSeedAssess()
	}
	sc := mw.Get(c)
	ids := sc.PlantIDs
	preset := c.DefaultQuery("preset", "last_30d")
	groupBy := c.DefaultQuery("groupBy", "process") // process|scale
	if groupBy != "scale" {
		groupBy = "process"
	}
	metric := c.DefaultQuery("metric", "inflow") // inflow|power|drug|sludge
	if metric != "power" && metric != "drug" && metric != "sludge" {
		metric = "inflow"
	}

	var plants []model.Plant
	if len(ids) > 0 {
		h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	}
	now := ckNow()
	st, en, err := dsl.TimeRange{Preset: preset}.Resolve(now)
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	days := math.Max(1, en.Sub(st).Hours()/24)

	qRes, _ := h.run(dsl.Query{
		Metrics:   []string{"inflow", "power", "pac", "carbon", "sludge", "cod_in", "cod_out", "nh3_out", "tn_out", "tp_out"},
		GroupBy:   "plant",
		TimeRange: dsl.TimeRange{Preset: preset},
	}, ids)
	mByPlant := map[uint]map[string]any{}
	if qRes != nil {
		for _, r := range qRes.Rows {
			if pid, ok := r["plantId"].(uint); ok {
				mByPlant[pid] = r
			}
		}
	}
	_, compByPlant := h.ckEvalCompliance(plants, now)

	scaleGroupOf := func(capWan float64) string {
		switch {
		case capWan >= 15:
			return "大型(≥15万m³/d)"
		case capWan >= 8:
			return "中型(8-15万m³/d)"
		default:
			return "小型(<8万m³/d)"
		}
	}

	type benchItem struct {
		PlantID       uint    `json:"plantId"`
		Name          string  `json:"name"`
		FullName      string  `json:"fullName"`
		Capacity      float64 `json:"capacity"`
		ScaleGroup    string  `json:"scaleGroup"`
		ProcessCode   string  `json:"processCode"`
		ProcessName   string  `json:"processName"`
		GroupKey      string  `json:"groupKey"`
		Inflow        float64 `json:"inflow"`
		Power         float64 `json:"power"`
		Drug          float64 `json:"drug"`
		Sludge        float64 `json:"sludge"`
		LoadRate      float64 `json:"loadRate"`
		KwhT          float64 `json:"kwhT"`
		DrugT         float64 `json:"drugT"`
		SludgeT       float64 `json:"sludgeT"`
		KwhPerKgCod   float64 `json:"kwhPerKgCod"`
		DailyCompRate float64 `json:"dailyCompRate"`
		InstantOver   int     `json:"instantOver"`
		GroupAvgKwhT  float64 `json:"groupAvgKwhT"`
		GroupAvgDrugT float64 `json:"groupAvgDrugT"`
		GroupAvgCodK  float64 `json:"groupAvgCodK"`
		GroupRank     int     `json:"groupRank"`
	}

	items := make([]benchItem, 0, len(plants))
	groupSums := map[string]struct {
		kwh, drug, codk float64
		n               int
	}{}
	for _, p := range plants {
		m := mByPlant[p.ID]
		inflow, _ := m["inflow"].(float64)
		power, _ := m["power"].(float64)
		pac, _ := m["pac"].(float64)
		carb, _ := m["carbon"].(float64)
		sludge, _ := m["sludge"].(float64)
		codIn, _ := m["cod_in"].(float64)
		codOut, _ := m["cod_out"].(float64)
		drug := pac + carb

		kwhT, drugT, sludgeT, loadRate, kwhPerKgCod := 0.0, 0.0, 0.0, 0.0, 0.0
		if inflow > 0 {
			kwhT = r1(power/inflow*1000) / 1000
			drugT = r1(drug / inflow * 1000)
			sludgeT = r2(sludge / inflow * 1e4)
			codRemovedKg := inflow * math.Max(10, codIn-codOut) / 1000.0
			kwhPerKgCod = r2(power / math.Max(1, codRemovedKg))
		}
		if p.Capacity > 0 {
			loadRate = r1(mdLoadPct(inflow/days/24, p.Capacity))
		}
		sg := scaleGroupOf(p.Capacity)
		pn := seed.ProcessName[p.Process]
		if pn == "" {
			pn = p.Process
		}
		gk := pn
		if groupBy == "scale" {
			gk = sg
		}
		cp := compByPlant[p.ID]
		compRate, _ := cp["dailyRate30d"].(float64)
		instO, _ := cp["instantOver30d"].(int)

		items = append(items, benchItem{
			PlantID: p.ID, Name: p.ShortName, FullName: p.Name, Capacity: p.Capacity,
			ScaleGroup: sg, ProcessCode: p.Process, ProcessName: pn, GroupKey: gk,
			Inflow: r1(inflow), Power: r1(power), Drug: r1(drug), Sludge: r1(sludge),
			LoadRate: loadRate, KwhT: kwhT, DrugT: drugT, SludgeT: sludgeT,
			KwhPerKgCod: kwhPerKgCod, DailyCompRate: compRate, InstantOver: instO,
		})
		gs := groupSums[gk]
		gs.kwh += kwhT
		gs.drug += drugT
		gs.codk += kwhPerKgCod
		gs.n++
		groupSums[gk] = gs
	}

	// 同组均值与组内排名（按单位 COD 去除电耗 + 吨水电耗综合升序，高达成优先）
	byGroupIdx := map[string][]int{}
	for i := range items {
		gs := groupSums[items[i].GroupKey]
		if gs.n > 0 {
			items[i].GroupAvgKwhT = r1(gs.kwh/float64(gs.n)*1000) / 1000
			items[i].GroupAvgDrugT = r1(gs.drug / float64(gs.n))
			items[i].GroupAvgCodK = r2(gs.codk / float64(gs.n))
		}
		byGroupIdx[items[i].GroupKey] = append(byGroupIdx[items[i].GroupKey], i)
	}
	var groupsOut []gin.H
	for gk, idxs := range byGroupIdx {
		sort.Slice(idxs, func(a, b int) bool {
			ia, ib := items[idxs[a]], items[idxs[b]]
			if ia.DailyCompRate != ib.DailyCompRate {
				return ia.DailyCompRate > ib.DailyCompRate
			}
			return ia.KwhPerKgCod < ib.KwhPerKgCod
		})
		for r, idx := range idxs {
			items[idx].GroupRank = r + 1
		}
		gs := groupSums[gk]
		groupsOut = append(groupsOut, gin.H{
			"groupKey": gk, "count": gs.n,
			"avgKwhT":     r1(gs.kwh/float64(gs.n)*1000) / 1000,
			"avgDrugT":    r1(gs.drug / float64(gs.n)),
			"avgKwhCodKg": r2(gs.codk / float64(gs.n)),
		})
	}
	sort.Slice(groupsOut, func(i, j int) bool { return groupsOut[i]["count"].(int) > groupsOut[j]["count"].(int) })

	// 正式绩效考核排名（读 biz_assess_scores）
	var scores []BizAssessScore
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("month desc, total desc").Find(&scores)
	}
	var contracts []BizContract
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Find(&contracts)
	}
	ctName := map[uint]string{}
	for _, ct := range contracts {
		ctName[ct.ID] = ct.Name
	}
	names := h.plantNames(ids)
	latestByPlant := map[uint]BizAssessScore{}
	histSum := map[uint]float64{}
	histN := map[uint]int{}
	for _, s := range scores {
		histSum[s.PlantID] += s.Total
		histN[s.PlantID]++
		if prev, ok := latestByPlant[s.PlantID]; !ok || s.Month > prev.Month {
			latestByPlant[s.PlantID] = s
		}
	}
	var assessRanking []gin.H
	for pid, s := range latestByPlant {
		avgScore := s.Total
		if histN[pid] > 0 {
			avgScore = r2(histSum[pid] / float64(histN[pid]))
		}
		pct := 0.0
		if s.FullScore > 0 {
			pct = r1(s.Total / s.FullScore * 100)
		}
		assessRanking = append(assessRanking, gin.H{
			"plantId": pid, "plantName": names[pid], "contractId": s.ContractID,
			"contractName": ctName[s.ContractID], "vendor": s.Vendor,
			"month": s.Month, "total": s.Total, "fullScore": s.FullScore,
			"scorePct": pct, "grade": s.Grade, "avgScore": avgScore, "periods": histN[pid],
		})
	}
	sort.Slice(assessRanking, func(i, j int) bool {
		return assessRanking[i]["total"].(float64) > assessRanking[j]["total"].(float64)
	})
	for i := range assessRanking {
		assessRanking[i]["rank"] = i + 1
	}

	// G07 同环比与年累计
	var mStats []CkMonthlyStat
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("month").Find(&mStats)
	}
	// 用实时 metric_points 覆盖最近两个月（若有数据）
	mLiveRes, _ := h.run(dsl.Query{
		Metrics:     []string{"inflow", "power", "pac", "carbon", "sludge"},
		GroupBy:     "time",
		Granularity: "month",
		TimeRange:   dsl.TimeRange{Start: now.AddDate(0, -1, -now.Day()+1), End: now},
	}, ids)
	liveByM := map[string]map[string]float64{}
	if mLiveRes != nil {
		for _, r := range mLiveRes.Rows {
			dim, _ := r["dim"].(string)
			if dim == "" {
				continue
			}
			inflow, _ := r["inflow"].(float64)
			power, _ := r["power"].(float64)
			pac, _ := r["pac"].(float64)
			carb, _ := r["carbon"].(float64)
			sludge, _ := r["sludge"].(float64)
			liveByM[dim] = map[string]float64{"inflow": inflow, "power": power, "drug": pac + carb, "sludge": sludge}
		}
	}

	totByM := map[string]map[string]float64{}
	for _, s := range mStats {
		mm := totByM[s.Month]
		if mm == nil {
			mm = map[string]float64{}
			totByM[s.Month] = mm
		}
		mm["inflow"] += s.Inflow
		mm["power"] += s.Power
		mm["drug"] += s.Drug
		mm["sludge"] += s.Sludge
	}
	for m, lv := range liveByM {
		if lv["inflow"] > 0 {
			totByM[m] = lv
		}
	}
	curM := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, ckCST)
	yoySeries := make([]gin.H, 0, 12)
	var ytdCur, ytdLast float64
	curYearStr := fmt.Sprintf("%04d-", now.Year())
	lastYearStr := fmt.Sprintf("%04d-", now.Year()-1)
	curMonthNum := fmt.Sprintf("%02d", int(now.Month()))

	for i := -11; i <= 0; i++ {
		mt := curM.AddDate(0, i, 0)
		mk := mt.Format("2006-01")
		pmk := mt.AddDate(0, -1, 0).Format("2006-01")
		lymk := mt.AddDate(-1, 0, 0).Format("2006-01")
		curV := totByM[mk][metric]
		prevV := totByM[pmk][metric]
		lyV := totByM[lymk][metric]
		momPct, yoyPct := 0.0, 0.0
		if prevV > 0 {
			momPct = r1((curV - prevV) / prevV * 100)
		}
		if lyV > 0 {
			yoyPct = r1((curV - lyV) / lyV * 100)
		}
		yoySeries = append(yoySeries, gin.H{
			"month": mk, "current": r1(curV), "prevMonth": r1(prevV), "momPct": momPct,
			"lastYear": r1(lyV), "yoyPct": yoyPct,
		})
	}
	for mk, vals := range totByM {
		if strings.HasPrefix(mk, curYearStr) {
			ytdCur += vals[metric]
		} else if strings.HasPrefix(mk, lastYearStr) && mk[5:] <= curMonthNum {
			ytdLast += vals[metric]
		}
	}
	ytdYoy := 0.0
	if ytdLast > 0 {
		ytdYoy = r1((ytdCur - ytdLast) / ytdLast * 100)
	}
	unitMap := map[string]string{"inflow": "m³", "power": "kWh", "drug": "kg", "sludge": "t"}
	dataSource, adsAssessSummary := h.ckLoadAdsAssessSummary(c.Request.Context(), ids)

	resp.OK(c, gin.H{
		"dataSource":       dataSource,
		"adsAssessSummary": adsAssessSummary,
		"preset":           preset, "groupBy": groupBy, "groups": groupsOut, "plants": items,
		"assessRanking": assessRanking,
		"yoyMom": gin.H{
			"metric": metric, "unit": unitMap[metric], "series": yoySeries,
			"ytdCurrent": r1(ytdCur), "ytdLastYear": r1(ytdLast), "ytdYoyPct": ytdYoy,
			"note": "当月数据优先来自 metric_points 实时汇总，去年同期与历史月份来自 ck_monthly_stats（ext 种子基线）",
		},
		"caliber": gin.H{
			"demoScoreNote": mdBenchmarkCaliber + "（非考核）：综合得分=电耗30+药耗20+出水水质40+负荷率10",
			"loadBasis":     mdLoadBasis,
			"rateBasis":     mdRateBasis,
			"assessSource":  "biz_assess_scores（外委运营月度正式绩效考核）",
		},
	})
}

// ckBusinessDetail 经营管理扩展：G09 按效结算差额、biz_contracts 履约提醒、X30 成本与设备故障率统一口径。
func (h *H) ckBusinessDetail(c *gin.Context) {
	if h.DemoSeedEnabled() {
		h.ckEnsureT25Seeds()
		h.bizSeedAssess()
	}
	sc := mw.Get(c)
	ids := sc.PlantIDs
	preset := c.DefaultQuery("preset", "this_month")
	now := ckNow()
	st, en, err := dsl.TimeRange{Preset: preset}.Resolve(now)
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	days := math.Max(1, en.Sub(st).Hours()/24)

	var plants []model.Plant
	if len(ids) > 0 {
		h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	}
	names := h.plantNames(ids)

	// 运行数据
	qRes, _ := h.run(dsl.Query{
		Metrics:   []string{"inflow", "power", "pac", "carbon", "sludge", "cod_in", "cod_out", "nh3_in", "nh3_out"},
		GroupBy:   "plant",
		TimeRange: dsl.TimeRange{Preset: preset},
	}, ids)
	mMap := map[uint]map[string]any{}
	if qRes != nil {
		for _, r := range qRes.Rows {
			if pid, ok := r["plantId"].(uint); ok {
				mMap[pid] = r
			}
		}
	}
	// 结算规则
	var rules []CkSettlementRule
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Find(&rules)
	}
	ruleMap := map[uint]CkSettlementRule{}
	for _, ru := range rules {
		ruleMap[ru.PlantID] = ru
	}
	// 合同与最新考核成绩
	var contracts []BizContract
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("status, end_day, id").Find(&contracts)
	}
	var scores []BizAssessScore
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("month").Find(&scores)
	}
	scoreByCt := map[uint]BizAssessScore{}
	scoreByPlant := map[uint]BizAssessScore{}
	for _, s := range scores {
		scoreByCt[s.ContractID] = s
		scoreByPlant[s.PlantID] = s
	}

	_, compByPlant := h.ckEvalCompliance(plants, now)

	// G09 按效结算
	var setRows []gin.H
	var totBaseRev, totEffRev float64
	var totOverDays int
	assessFactorOf := func(grade string) float64 {
		switch grade {
		case "优秀":
			return 1.02
		case "良好":
			return 1.00
		case "合格":
			return 0.96
		case "不合格":
			return 0.90
		default:
			return 1.00
		}
	}
	for _, p := range plants {
		m := mMap[p.ID]
		inflow, _ := m["inflow"].(float64)
		codIn, _ := m["cod_in"].(float64)
		codOut, _ := m["cod_out"].(float64)
		nh3In, _ := m["nh3_in"].(float64)
		nh3Out, _ := m["nh3_out"].(float64)

		ru := ruleMap[p.ID]
		if ru.BasePrice <= 0 {
			ru.BasePrice = 1.2
			ru.Mode = "按达标水量"
			ru.PenaltyPerOverDay = 5000
		}
		cp := compByPlant[p.ID]
		measDays, _ := cp["measuredDays30d"].(int)
		passDays, _ := cp["passDays30d"].(int)
		overDays := max(0, measDays-passDays)
		totOverDays += overDays
		// 折合区间达标水量比例
		passRatio := 1.0
		if measDays > 0 {
			passRatio = float64(passDays) / float64(measDays)
		}
		scRow := scoreByPlant[p.ID]
		grade := scRow.Grade
		if grade == "" {
			grade = "良好"
		}
		factor := assessFactorOf(grade)

		// 对比基准：按原固定水价 1.20 元/m³ × 全部处理水量（对应 Business.jsx 原 TARIFF）
		baseRev := inflow * 1.20
		codKg := inflow * math.Max(0, codIn-codOut) / 1000.0
		nh3Kg := inflow * math.Max(0, nh3In-nh3Out) / 1000.0

		var effRev float64
		switch ru.Mode {
		case "按污染物削减量":
			effRev = (inflow*passRatio*ru.BasePrice*0.7 + codKg*ru.CodReducePrice*0.25 + nh3Kg*ru.Nh3ReducePrice*0.18) * factor
		case "基本水量+绩效考核":
			billFlow := math.Max(inflow*passRatio, ru.GuaranteedFlow*1e4*days*0.85)
			effRev = billFlow*ru.BasePrice*factor - float64(overDays)*ru.PenaltyPerOverDay
		default: // 按达标水量
			effRev = inflow*passRatio*ru.BasePrice*factor - float64(overDays)*ru.PenaltyPerOverDay
		}
		if effRev < 0 {
			effRev = 0
		}
		diff := effRev - baseRev
		diffPct := 0.0
		if baseRev > 0 {
			diffPct = r1(diff / baseRev * 100)
		}
		totBaseRev += baseRev
		totEffRev += effRev
		setRows = append(setRows, gin.H{
			"plantId": p.ID, "plantName": p.ShortName, "contractCode": ru.ContractCode,
			"mode": ru.Mode, "basePrice": ru.BasePrice, "inflow": r1(inflow),
			"guaranteedFlow": ru.GuaranteedFlow, "baseRevenue": r1(baseRev), "effectRevenue": r1(effRev),
			"diff": r1(diff), "diffPct": diffPct, "overDays": overDays,
			"assessGrade": grade, "assessFactor": factor,
			"codReducedKg": r1(codKg), "nh3ReducedKg": r1(nh3Kg),
		})
	}
	totDiff := totEffRev - totBaseRev
	totDiffPct := 0.0
	if totBaseRev > 0 {
		totDiffPct = r1(totDiff / totBaseRev * 100)
	}

	// 合同履约提醒（biz_contracts）
	var ctOut []gin.H
	var activeN, expiringN, expiredN int
	var ctAmount float64
	todayDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ckCST)
	for _, ct := range contracts {
		daysLeft := 0
		if endT, err := time.ParseInLocation("2006-01-02", ct.EndDay, ckCST); err == nil {
			daysLeft = int(math.Round(endT.Sub(todayDay).Hours() / 24))
		}
		alertLv := "正常"
		stName := "履约中"
		if ct.Status == "terminated" {
			stName = "已终止"
			alertLv = "已终止"
		} else {
			activeN++
			ctAmount += ct.Amount
			if daysLeft < 0 {
				stName = "已到期"
				alertLv = "已过期"
				expiredN++
			} else if daysLeft <= 60 {
				stName = "即将到期"
				alertLv = "临期提醒"
				expiringN++
			}
		}
		var lastTotal *float64
		var lastMonth, lastGrade string
		if s, ok := scoreByCt[ct.ID]; ok {
			v := s.Total
			lastTotal, lastMonth, lastGrade = &v, s.Month, s.Grade
		}
		ctOut = append(ctOut, gin.H{
			"id": ct.ID, "code": ct.Code, "name": ct.Name, "plantId": ct.PlantID, "plantName": names[ct.PlantID],
			"vendor": ct.Vendor, "amount": ct.Amount, "startDay": ct.StartDay, "endDay": ct.EndDay,
			"daysLeft": daysLeft, "status": ct.Status, "statusName": stName, "alertLevel": alertLv,
			"lastMonth": lastMonth, "lastTotal": lastTotal, "lastGrade": lastGrade,
		})
	}

	// X30 统一口径与设备故障率
	var devAgg []struct {
		PlantID uint
		Status  string
		N       int64
	}
	if len(ids) > 0 {
		h.DB.Model(&model.Device{}).Select("plant_id, status, count(*) as n").
			Where("plant_id IN ?", ids).Group("plant_id, status").Scan(&devAgg)
	}
	type devAcc struct {
		total, running, stopped, maintain, fault int64
	}
	dMap := map[uint]*devAcc{}
	for _, d := range devAgg {
		a := dMap[d.PlantID]
		if a == nil {
			a = &devAcc{}
			dMap[d.PlantID] = a
		}
		a.total += d.N
		switch d.Status {
		case "running":
			a.running += d.N
		case "stopped":
			a.stopped += d.N
		case "maintain":
			a.maintain += d.N
		case "fault":
			a.fault += d.N
		}
	}
	var repairAgg []struct {
		PlantID uint
		Cost    float64
	}
	if len(ids) > 0 {
		h.DB.Model(&model.MaintRecord{}).Select("plant_id, coalesce(sum(cost),0) as cost").
			Where("plant_id IN ? AND kind IN ? AND done_at >= ? AND done_at < ?", ids, []string{"维修", "大修"}, st, en).
			Group("plant_id").Scan(&repairAgg)
	}
	repMap := map[uint]float64{}
	for _, r := range repairAgg {
		repMap[r.PlantID] = r.Cost
	}

	var eqRows []gin.H
	var gTot, gRun, gStop, gMaint, gFault int64
	var gRepCost float64
	for _, p := range plants {
		a := dMap[p.ID]
		if a == nil {
			a = &devAcc{}
		}
		intactRate, faultRate := 0.0, 0.0
		if a.total > 0 {
			intactRate = r2(float64(a.total-a.fault) / float64(a.total) * 100)
			faultRate = r2(float64(a.fault) / float64(a.total) * 100)
		}
		rc := repMap[p.ID]
		costPerFault := 0.0
		if a.fault > 0 {
			costPerFault = r1(rc / float64(a.fault))
		}
		gTot += a.total
		gRun += a.running
		gStop += a.stopped
		gMaint += a.maintain
		gFault += a.fault
		gRepCost += rc
		eqRows = append(eqRows, gin.H{
			"plantId": p.ID, "plantName": p.ShortName, "total": a.total,
			"running": a.running, "stopped": a.stopped, "maintain": a.maintain, "fault": a.fault,
			"intactRate": intactRate, "faultRate": faultRate,
			"repairCost": r1(rc), "costPerFault": costPerFault,
		})
	}
	gIntact, gFaultRate, gCostPerFault := 0.0, 0.0, 0.0
	if gTot > 0 {
		gIntact = r2(float64(gTot-gFault) / float64(gTot) * 100)
		gFaultRate = r2(float64(gFault) / float64(gTot) * 100)
	}
	if gFault > 0 {
		gCostPerFault = r1(gRepCost / float64(gFault))
	}

	dataSource, adsAssessSummary := h.ckLoadAdsAssessSummary(c.Request.Context(), ids)

	resp.OK(c, gin.H{
		"dataSource":       dataSource,
		"adsAssessSummary": adsAssessSummary,
		"preset":           preset,
		"settlement": gin.H{
			"summary": gin.H{
				"baseRevenue": r1(totBaseRev), "effectRevenue": r1(totEffRev),
				"diff": r1(totDiff), "diffPct": totDiffPct, "overDaysTotal": totOverDays,
				"formula": "按效结算差额 = 按效结算金额(达标水量/削减量×绩效系数−超标扣款) − 原水量基准水费(1.20元/m³)；考核系数：优秀1.02 / 良好1.00 / 合格0.96 / 不合格0.90",
			},
			"plants": setRows,
		},
		"contracts": gin.H{
			"summary": gin.H{"total": len(contracts), "active": activeN, "expiring": expiringN, "expired": expiredN, "amount": r1(ctAmount)},
			"list":    ctOut,
		},
		"equipFault": gin.H{
			"summary": gin.H{
				"total": gTot, "running": gRun, "stopped": gStop, "maintain": gMaint, "fault": gFault,
				"intactRate": gIntact, "faultRate": gFaultRate, "repairCost": r1(gRepCost), "costPerFault": gCostPerFault,
			},
			"plants": eqRows,
			"caliber": gin.H{
				"intactRateFormula": "设备完好率 = (设备总数 − 故障台数) ÷ 设备总数 × 100%（与集团总览一致）",
				"faultRateFormula":  "设备故障率 = 故障台数 ÷ 设备总数 × 100%（与完好率互补，消除二义性）",
				"costFormula":       "吨水全成本 = (电费 + 药剂费 + 污泥处置费 + 人工保养费 + 维修大修费) ÷ 处理水量",
			},
		},
	})
}

// ckLoadAdsAssessSummary 从数据中台 ADS 考核与驾驶舱宽表加载经营对标汇总，未命中时优雅回退。
func (h *H) ckLoadAdsAssessSummary(ctx context.Context, ids []uint) (string, gin.H) {
	empty := gin.H{
		"day":               "",
		"plantCount":        0,
		"avgCompositeScore": 0.0,
		"avgComplianceRate": 0.0,
		"avgDeviceRunRate":  0.0,
		"avgQualityScore":   0.0,
		"rankings":          []gin.H{},
	}
	if h.DB == nil || len(ids) == 0 {
		return "ods_fallback", empty
	}

	var assessRows []dataplatform.AdsAssessScore
	if h.DB.Migrator().HasTable(&dataplatform.AdsAssessScore{}) {
		if rows, err := dataplatform.LoadAdsAssess(ctx, h.DB, h.Cache, ids); err == nil {
			assessRows = rows
		}
	}

	var cockpitRows []dataplatform.AdsCockpitKpi
	if h.DB.Migrator().HasTable(&dataplatform.AdsCockpitKpi{}) {
		if rows, err := dataplatform.LoadAdsCockpit(ctx, h.DB, h.Cache, ids); err == nil {
			cockpitRows = rows
		}
	}

	if len(assessRows) == 0 && len(cockpitRows) == 0 {
		return "ods_fallback", empty
	}

	// LoadAdsAssess 按 day DESC 排序，按厂站取最新一条评分。
	latestAssess := make(map[uint]dataplatform.AdsAssessScore, len(ids))
	for _, r := range assessRows {
		if _, exists := latestAssess[r.PlantID]; !exists {
			latestAssess[r.PlantID] = r
		}
	}

	cockpitByPlant := make(map[uint]dataplatform.AdsCockpitKpi, len(cockpitRows))
	var qualitySum float64
	for _, r := range cockpitRows {
		cockpitByPlant[r.PlantID] = r
		qualitySum += r.DataQualityScore
	}

	names := h.plantNames(ids)
	plantSet := make(map[uint]struct{}, len(ids))
	for pid := range latestAssess {
		plantSet[pid] = struct{}{}
	}
	for pid := range cockpitByPlant {
		plantSet[pid] = struct{}{}
	}

	type rankItem struct {
		plantID        uint
		plantName      string
		day            string
		compositeScore float64
		complianceRate float64
		deviceRunRate  float64
		qualityScore   float64
	}

	var (
		latestDay     string
		compSum       float64
		complianceSum float64
		devRunSum     float64
		assessCnt     int
		complianceCnt int
		devRunCnt     int
		rankItems     = make([]rankItem, 0, len(plantSet))
	)
	for pid := range plantSet {
		as, hasAs := latestAssess[pid]
		ck, hasCk := cockpitByPlant[pid]
		name := names[pid]
		if name == "" && hasCk {
			name = ck.PlantName
		}
		item := rankItem{
			plantID:      pid,
			plantName:    name,
			qualityScore: ck.DataQualityScore,
		}
		if hasAs {
			item.day = as.Day
			item.compositeScore = as.CompositeScore
			item.complianceRate = as.ComplianceRate
			item.deviceRunRate = as.DeviceRunRate
			compSum += as.CompositeScore
			assessCnt++
			complianceSum += as.ComplianceRate
			complianceCnt++
			devRunSum += as.DeviceRunRate
			devRunCnt++
		} else if hasCk {
			item.day = ck.StatDay
			item.complianceRate = ck.CompliantRate
			item.deviceRunRate = ck.DeviceOnlineRate
			complianceSum += ck.CompliantRate
			complianceCnt++
			devRunSum += ck.DeviceOnlineRate
			devRunCnt++
		}
		if item.day > latestDay {
			latestDay = item.day
		}
		rankItems = append(rankItems, item)
	}

	sort.Slice(rankItems, func(i, j int) bool {
		if rankItems[i].compositeScore != rankItems[j].compositeScore {
			return rankItems[i].compositeScore > rankItems[j].compositeScore
		}
		if rankItems[i].complianceRate != rankItems[j].complianceRate {
			return rankItems[i].complianceRate > rankItems[j].complianceRate
		}
		if rankItems[i].deviceRunRate != rankItems[j].deviceRunRate {
			return rankItems[i].deviceRunRate > rankItems[j].deviceRunRate
		}
		return rankItems[i].plantID < rankItems[j].plantID
	})

	limit := len(rankItems)
	if limit > 10 {
		limit = 10
	}
	rankings := make([]gin.H, 0, limit)
	for i := 0; i < limit; i++ {
		it := rankItems[i]
		rankings = append(rankings, gin.H{
			"rank":           i + 1,
			"plantId":        it.plantID,
			"plantName":      it.plantName,
			"day":            it.day,
			"compositeScore": r2(it.compositeScore),
			"complianceRate": r2(it.complianceRate),
			"deviceRunRate":  r2(it.deviceRunRate),
			"qualityScore":   r2(it.qualityScore),
		})
	}

	avgComposite, avgCompliance, avgDevRun, avgQuality := 0.0, 0.0, 0.0, 0.0
	if assessCnt > 0 {
		avgComposite = r2(compSum / float64(assessCnt))
	}
	if complianceCnt > 0 {
		avgCompliance = r2(complianceSum / float64(complianceCnt))
	}
	if devRunCnt > 0 {
		avgDevRun = r2(devRunSum / float64(devRunCnt))
	}
	if len(cockpitRows) > 0 {
		avgQuality = r2(qualitySum / float64(len(cockpitRows)))
	}

	return "ads", gin.H{
		"day":               latestDay,
		"plantCount":        len(plantSet),
		"avgCompositeScore": avgComposite,
		"avgComplianceRate": avgCompliance,
		"avgDeviceRunRate":  avgDevRun,
		"avgQualityScore":   avgQuality,
		"rankings":          rankings,
	}
}

// ckSafetyMap 重大危险源一张图数据（G11）。
func (h *H) ckSafetyMap(c *gin.Context) {
	if h.DemoSeedEnabled() {
		h.ckEnsureT25Seeds()
		var hzCnt int64
		if h.DB.Model(&SafetyHazard{}).Count(&hzCnt); hzCnt == 0 {
			h.genSafety()
		}
	}
	sc := mw.Get(c)
	ids := sc.PlantIDs
	names := h.plantNames(ids)
	now := ckNow()

	var plants []model.Plant
	if len(ids) > 0 {
		h.DB.Where("id IN ?", ids).Order("id").Find(&plants)
	}
	var orgs []model.Org
	h.DB.Find(&orgs)
	orgMap := map[uint]model.Org{}
	for _, o := range orgs {
		orgMap[o.ID] = o
	}

	var majors []CkMajorHazard
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Order("level, id").Find(&majors)
	}
	var gasPts []model.MonitorPoint
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND kind = ?", ids, "gas").Order("last desc").Find(&gasPts)
	}
	peak := h.pointPeakRatio(gasPts, 24)
	gasByID := map[uint]model.MonitorPoint{}
	gasAlarmByP := map[uint]int{}
	gasWarnByP := map[uint]int{}
	gasOut := make([]gin.H, 0, len(gasPts))
	for _, g := range gasPts {
		gasByID[g.ID] = g
		pk := r2(peak[g.ID])
		st := "正常"
		if pk >= 1.0 {
			st = "报警"
			gasAlarmByP[g.PlantID]++
		} else if pk >= 0.8 {
			st = "预警"
			gasWarnByP[g.PlantID]++
		}
		gasOut = append(gasOut, gin.H{
			"id": g.ID, "plantId": g.PlantID, "plantName": names[g.PlantID],
			"name": g.Name, "unit": g.Unit, "limit": g.Limit, "last": g.Last,
			"peak24": pk, "status": st, "lng": g.Lng, "lat": g.Lat, "online": g.Online,
		})
	}

	byKind := map[string]int{"biogas": 0, "chemical": 0, "confined": 0}
	majorByP := map[uint]int{}
	majorOut := make([]gin.H, 0, len(majors))
	for _, m := range majors {
		majorByP[m.PlantID]++
		switch m.Kind {
		case "沼气":
			byKind["biogas"]++
		case "危化品":
			byKind["chemical"]++
		default:
			byKind["confined"]++
		}
		var gasVal, gasLim, gasPeak float64
		var gasUnit string
		st := m.Status
		if gp, ok := gasByID[m.MonitorPointID]; ok {
			gasVal, gasLim, gasUnit = gp.Last, gp.Limit, gp.Unit
			gasPeak = r2(peak[gp.ID])
			if gasPeak >= 1.0 {
				st = "报警"
			} else if gasPeak >= 0.8 && st == "正常" {
				st = "预警"
			}
		}
		majorOut = append(majorOut, gin.H{
			"id": m.ID, "code": m.Code, "plantId": m.PlantID, "plantName": names[m.PlantID],
			"name": m.Name, "kind": m.Kind, "level": m.Level, "location": m.Location,
			"lng": m.Lng, "lat": m.Lat, "substance": m.Substance, "threshold": m.Threshold,
			"currentQty": m.CurrentQty, "unit": m.Unit, "status": st, "owner": m.Owner,
			"gasValue": gasVal, "gasLimit": gasLim, "gasUnit": gasUnit, "gasPeak24": gasPeak,
		})
	}

	var permits []SafetyPermit
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND status = ?", ids, "作业中").Find(&permits)
	}
	permByP := map[uint]int{}
	for _, pm := range permits {
		permByP[pm.PlantID]++
	}
	var hazards []SafetyHazard
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ? AND status <> ?", ids, "已闭环").Find(&hazards)
	}
	overByP := map[uint]int{}
	overTot := 0
	for _, hz := range hazards {
		if now.After(hz.Deadline) {
			overByP[hz.PlantID]++
			overTot++
		}
	}

	plantAgg := make([]gin.H, 0, len(plants))
	var gasAlarmTot, gasWarnTot int
	for _, p := range plants {
		o := orgMap[p.OrgID]
		ga, gw := gasAlarmByP[p.ID], gasWarnByP[p.ID]
		gasAlarmTot += ga
		gasWarnTot += gw
		score := majorByP[p.ID]*10 + ga*25 + gw*10 + permByP[p.ID]*8 + overByP[p.ID]*15
		plantAgg = append(plantAgg, gin.H{
			"plantId": p.ID, "plantName": p.ShortName, "lng": o.Lng, "lat": o.Lat,
			"majorCount": majorByP[p.ID], "gasAlarmCount": ga, "gasWarnCount": gw,
			"activePermits": permByP[p.ID], "overdueHazards": overByP[p.ID],
			"riskScore": score,
		})
	}
	sort.Slice(plantAgg, func(i, j int) bool { return plantAgg[i]["riskScore"].(int) > plantAgg[j]["riskScore"].(int) })

	resp.OK(c, gin.H{
		"summary": gin.H{
			"hazardTotal":        len(majors),
			"byKind":             byKind,
			"gasAlarmCount":      gasAlarmTot,
			"gasWarnCount":       gasWarnTot,
			"activePermitCount":  len(permits),
			"overdueHazardCount": overTot,
		},
		"hazards":   majorOut,
		"gasPoints": gasOut,
		"plantAgg":  plantAgg,
	})
}
