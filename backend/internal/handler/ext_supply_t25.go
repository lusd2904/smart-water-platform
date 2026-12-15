package handler

// ext_supply_t25.go 供水板块 T25 第 3 批扩展：模型、幂等建表、ext 种子与数据读取适配层。
// 覆盖缺口：S01–S11、S14(X02)、X03、X42–X49。
// 权限约束：全部业务对象携带 PlantID / OrgPath，T25 查询统一按 mw.Get(c).PlantIDs 过滤。
// 第 0 批衔接：supT25*Live 系列读取函数集中封装数据源，当前读本模块 ext 种子 + 确定性曲线；
// 第 0 批合入后可切换读取 monitor_readings / iot_stats_hour，不改接口返回结构。

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"sort"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/supply/t25")
		g.GET("/overview", h.supT25Overview)
		g.GET("/raw-water", h.supT25RawWater)
		g.GET("/sources/:id/series", h.supT25SourceSeries)
		g.GET("/plants/:id/process", h.supT25PlantProcess)
		g.GET("/leak/cjj92", h.supT25LeakCjj92)
		g.GET("/network", h.supT25Network)
		g.GET("/burst-analysis", h.supT25BurstAnalysis)
		g.GET("/secondary/tanks", h.supT25SecondaryTanks)
		g.GET("/quality/closure", h.supT25QualityClosure)
		g.GET("/dispatch/enhanced", h.supT25DispatchEnhanced)
		g.POST("/dispatch/simulate", h.supT25DispatchSimulate)
		g.GET("/rural-supply", h.supT25RuralSupply)
		g.GET("/rural-supply/:id/series", h.supT25RuralSupplySeries)
		supT25Migrate(h)
	})
}

// supPlantScope 按当前视角 PlantIDs 过滤（空切片返回空集）
func supPlantScope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	ids := mw.Get(c).PlantIDs
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ?", ids)
	}
}

func supPlantIDSet(c *gin.Context) map[uint]bool {
	m := map[uint]bool{}
	for _, id := range mw.Get(c).PlantIDs {
		m[id] = true
	}
	return m
}

// supDataMeta 标注指标数据来源与第 0 批切换点
func supDataMeta(iotProduct, note string) gin.H {
	return gin.H{
		"source":     "ext_seed",
		"iotProduct": iotProduct,
		"switchHint": "第0批物联网接入合入后切换读取 monitor_readings / iot_stats_hour",
		"note":       note,
	}
}

// ---------------- T25 供水扩展模型（16 张表） ----------------

// SupSourcePermit S01/X43/S10 水源取水许可、在线四项基数与备用关联
type SupSourcePermit struct {
	model.Base
	SupOrgRef
	SourceID         uint    `gorm:"uniqueIndex" json:"sourceId"`
	PermitNo         string  `gorm:"size:48" json:"permitNo"`
	StatYear         int     `json:"statYear"`
	AnnualQuotaWanM3 float64 `json:"annualQuotaWanM3"`            // 年许可取水总量 万m³
	YtdIntakeWanM3   float64 `json:"ytdIntakeWanM3"`              // 年累计取水 万m³
	SwitchStatus     string  `gorm:"size:16" json:"switchStatus"` // 主供|备供|切换中|待命
	OdorLevel        int     `json:"odorLevel"`                   // 嗅味等级 0-3
	TurbBase         float64 `json:"turbBase"`                    // X43 原水浊度 NTU
	ClBase           float64 `json:"clBase"`                      // X43 前加氯/余氯 mg/L
	PHBase           float64 `json:"phBase"`                      // X43 原水 pH
	TempBase         float64 `json:"tempBase"`                    // X43 水温 ℃
	BackupForID      uint    `json:"backupForId"`                 // 作为哪座主水源的备用
	BackupAvailWanM3 float64 `json:"backupAvailWanM3"`            // 应急可用库容 万m³
}

func (SupSourcePermit) TableName() string { return "sup_source_permits" }

// SupRawPump X42 原水泵站
type SupRawPump struct {
	model.Base
	SupOrgRef
	Code        string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name        string  `gorm:"size:64" json:"name"`
	SourceID    uint    `gorm:"index" json:"sourceId"`
	SupPlantID  uint    `gorm:"index" json:"supPlantId"`
	CapacityM3h float64 `json:"capacityM3h"`
	PumpsTotal  int     `json:"pumpsTotal"`
	PumpsOn     int     `json:"pumpsOn"`
	HeadM       float64 `json:"headM"`
	FlowM3h     float64 `json:"flowM3h"`
	OutPressMPa float64 `json:"outPressMPa"`
	PowerKw     float64 `json:"powerKw"`
	Status      string  `gorm:"size:16" json:"status"` // running|standby|fault
	Lng         float64 `json:"lng"`
	Lat         float64 `json:"lat"`
}

func (SupRawPump) TableName() string { return "sup_raw_pumps" }

// SupRawPipe X42 原水输水管线
type SupRawPipe struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	SourceID   uint    `gorm:"index" json:"sourceId"`
	RawPumpID  uint    `gorm:"index" json:"rawPumpId"`
	SupPlantID uint    `gorm:"index" json:"supPlantId"`
	Diameter   int     `json:"diameter"`
	LengthKm   float64 `json:"lengthKm"`
	Material   string  `gorm:"size:24" json:"material"`
	FlowM3h    float64 `json:"flowM3h"`
	PressMPa   float64 `json:"pressMPa"`
	Status     string  `gorm:"size:16" json:"status"` // normal|backup|warn
	PathJSON   string  `gorm:"type:text" json:"-"`
}

func (SupRawPipe) TableName() string { return "sup_raw_pipes" }

// SupPlantProcess S02 水厂实时工艺过程基线
type SupPlantProcess struct {
	model.Base
	SupOrgRef
	SupPlantID      uint    `gorm:"uniqueIndex" json:"supPlantId"`
	CoagTurbNTU     float64 `json:"coagTurbNtu"`                 // 沉淀池出水浊度 NTU
	FilterHeadLossM float64 `json:"filterHeadLossM"`             // 滤池水头损失 m
	FilterRunHours  float64 `json:"filterRunHours"`              // 滤池已运行周期 h
	ContactMin      float64 `json:"contactMin"`                  // 消毒接触时间 min (GB 5749 >=30)
	ClearTankPct    float64 `json:"clearTankPct"`                // 清水池液位 %
	PumpFreqHz      float64 `json:"pumpFreqHz"`                  // 送水泵运行频率 Hz
	Disinfectant    string  `gorm:"size:24" json:"disinfectant"` // 游离氯|二氧化氯
	PacDoseMgL      float64 `json:"pacDoseMgL"`                  // PAC 投加单耗 mg/L
}

func (SupPlantProcess) TableName() string { return "sup_plant_processes" }

// SupPlantLabItem S03/X44 出厂水 GB 5749-2022 全项检测记录
type SupPlantLabItem struct {
	model.Base
	SupOrgRef
	SupPlantID  uint      `gorm:"index" json:"supPlantId"`
	ItemCode    string    `gorm:"size:32;index" json:"itemCode"`
	ItemName    string    `gorm:"size:48" json:"itemName"`
	Category    string    `gorm:"size:32" json:"category"`   // 消毒剂|微生物|感官与一般化学|毒理与常规
	SourceType  string    `gorm:"size:16" json:"sourceType"` // online|lab
	Value       float64   `json:"value"`
	Unit        string    `gorm:"size:24" json:"unit"`
	LimitText   string    `gorm:"size:48" json:"limitText"`
	LimitLo     float64   `json:"limitLo"`
	LimitHi     float64   `json:"limitHi"`
	Pass        bool      `json:"pass"`
	SampledAt   time.Time `json:"sampledAt"`
	StandardRef string    `gorm:"size:48" json:"standardRef"`
}

func (SupPlantLabItem) TableName() string { return "sup_plant_lab_items" }

// SupDmaExt S04/S05/S11/X03 DMA CJJ 92 水平衡扩展与 MNF 合法扣减
type SupDmaExt struct {
	model.Base
	SupOrgRef
	DmaID               uint    `gorm:"uniqueIndex" json:"dmaId"`
	StatYear            int     `json:"statYear"`
	FreeAuthM3d         float64 `json:"freeAuthM3d"`         // 免费注册用水（消防/绿化计量）
	FreeUnmeteredM3d    float64 `json:"freeUnmeteredM3d"`    // 免费未计量（冲洗/消防估算）
	ApparentMeterDiffMd float64 `json:"apparentMeterDiffMd"` // 表观漏失：总分表差与计量误差 m³/d
	ApparentEstimateMd  float64 `json:"apparentEstimateMd"`  // 表观漏失：估抄/未计费误差 m³/d
	NightLegitM3h       float64 `json:"nightLegitM3h"`       // 2-4 时居民夜间合法用水基数 m³/h
	NightBigUserM3h     float64 `json:"nightBigUserM3h"`     // 2-4 时大户合法用水 m³/h
	MnfRatioLimit       float64 `json:"mnfRatioLimit"`       // MNF/日均经验阈值 %（默认 25%）
	MeterToHomePct      float64 `json:"meterToHomePct"`      // 抄表到户率 %
	CorrMeterPct        float64 `json:"corrMeterPct"`        // CJJ 92 抄表到户修正 %
	CorrLenPct          float64 `json:"corrLenPct"`          // CJJ 92 单位管长修正 %
	CorrPressPct        float64 `json:"corrPressPct"`        // CJJ 92 出厂压力修正 %
	CorrFrostPct        float64 `json:"corrFrostPct"`        // CJJ 92 冻土修正 %（苏州 0）
	NoiseSensors        int     `json:"noiseSensors"`        // 噪声记录仪数（X18）
	NoiseSuspects       int     `json:"noiseSuspects"`       // 疑似漏点预警数
}

func (SupDmaExt) TableName() string { return "sup_dma_exts" }

// SupZoneTree X45 五级供水计量分区树
type SupZoneTree struct {
	model.Base
	SupOrgRef
	ParentID    uint    `gorm:"index" json:"parentId"`
	Level       int     `gorm:"index" json:"level"` // 1水厂源头 2骨干二级(宜<200m³/h) 3三级DMA 4四级小区总表 5五级单元用户
	Code        string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name        string  `gorm:"size:64" json:"name"`
	DmaID       uint    `gorm:"index" json:"dmaId"`
	SupPlantID  uint    `gorm:"index" json:"supPlantId"`
	AvgFlowM3h  float64 `json:"avgFlowM3h"`
	SupplyM3d   float64 `json:"supplyM3d"`
	SalesM3d    float64 `json:"salesM3d"`
	RwlPct      float64 `json:"rwlPct"`
	RblPct      float64 `json:"rblPct"`
	MetersCount int     `json:"metersCount"`
	UsersCount  int     `json:"usersCount"`
	Over200Flag bool    `json:"over200Flag"` // 二级分区 > 200 m³/h
}

func (SupZoneTree) TableName() string { return "sup_zone_trees" }

// SupPipe S06 连贯供水管网段
type SupPipe struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	SupPlantID uint    `gorm:"index" json:"supPlantId"`
	DmaID      uint    `gorm:"index" json:"dmaId"`
	PressZone  string  `gorm:"size:24" json:"pressZone"` // 高压区|中压区|低压区
	Diameter   int     `json:"diameter"`
	IsTrunk    bool    `json:"isTrunk"` // 主干管 DN>=400
	LengthM    float64 `json:"lengthM"`
	Material   string  `gorm:"size:24" json:"material"` // 球墨铸铁|钢管|PE
	BuiltYear  int     `json:"builtYear"`
	FromNode   string  `gorm:"size:48" json:"fromNode"`
	ToNode     string  `gorm:"size:48" json:"toNode"`
	FlowM3h    float64 `json:"flowM3h"`
	PressMPa   float64 `json:"pressMPa"`
	VelocityMs float64 `json:"velocityMs"`
	PathJSON   string  `gorm:"type:text" json:"-"`
}

func (SupPipe) TableName() string { return "sup_pipes" }

// SupValve S06 供水阀门拓扑
type SupValve struct {
	model.Base
	SupOrgRef
	Code             string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name             string  `gorm:"size:64" json:"name"`
	PipeID           uint    `gorm:"index" json:"pipeId"`
	SupPlantID       uint    `gorm:"index" json:"supPlantId"`
	DmaID            uint    `gorm:"index" json:"dmaId"`
	PressZone        string  `gorm:"size:24" json:"pressZone"`
	Kind             string  `gorm:"size:24" json:"kind"` // 蝶阀|闸阀|减压阀
	Diameter         int     `json:"diameter"`
	Status           string  `gorm:"size:16" json:"status"` // open|closed|fault
	ImpactHouseholds int     `json:"impactHouseholds"`
	ImpactKeyUsers   string  `gorm:"size:128" json:"impactKeyUsers"`
	SecondaryValves  string  `gorm:"size:128" json:"secondaryValves"` // 故障/扩大关阀备用阀编号
	Lng              float64 `json:"lng"`
	Lat              float64 `json:"lat"`
}

func (SupValve) TableName() string { return "sup_valves" }

// SupBigMeter X48 大口径流量与压力监测点
type SupBigMeter struct {
	model.Base
	SupOrgRef
	Code        string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name        string  `gorm:"size:64" json:"name"`
	PipeID      uint    `gorm:"index" json:"pipeId"`
	SupPlantID  uint    `gorm:"index" json:"supPlantId"`
	DmaID       uint    `gorm:"index" json:"dmaId"`
	PressZone   string  `gorm:"size:24" json:"pressZone"`
	Diameter    int     `json:"diameter"`
	FlowM3h     float64 `json:"flowM3h"`
	PressMPa    float64 `json:"pressMPa"`
	PressMinMPa float64 `json:"pressMinMPa"`
	PressMaxMPa float64 `json:"pressMaxMPa"`
	Online      bool    `json:"online"`
	Lng         float64 `json:"lng"`
	Lat         float64 `json:"lat"`
}

func (SupBigMeter) TableName() string { return "sup_big_meters" }

// SupTankCleanLog S07 二供水箱与清洗台账
type SupTankCleanLog struct {
	model.Base
	SupOrgRef
	PumphouseID    uint    `gorm:"uniqueIndex" json:"pumphouseId"`
	TankM3         float64 `json:"tankM3"`
	CleanCycleDays int     `json:"cleanCycleDays"`
	LastCleanDate  string  `gorm:"size:10" json:"lastCleanDate"`
	NextDueDate    string  `gorm:"size:10" json:"nextDueDate"`
	CleanResult    string  `gorm:"size:24" json:"cleanResult"`
	PumpsTotal     int     `json:"pumpsTotal"`
	PumpsRunning   int     `json:"pumpsRunning"`
	PumpsFault     int     `json:"pumpsFault"`
	KwhPerM3       float64 `json:"kwhPerM3"` // S14 二供分项吨水电耗
}

func (SupTankCleanLog) TableName() string { return "sup_tank_clean_logs" }

// SupQualityClosure S08 末梢不合格闭环台账
type SupQualityClosure struct {
	model.Base
	SupOrgRef
	PointID     uint       `gorm:"index" json:"pointId"`
	PointCode   string     `gorm:"size:32" json:"pointCode"`
	PointName   string     `gorm:"size:64" json:"pointName"`
	Kind        string     `gorm:"size:16" json:"kind"` // tap|network|factory
	Factor      string     `gorm:"size:24" json:"factor"`
	InitVal     float64    `json:"initVal"`
	LimitText   string     `gorm:"size:32" json:"limitText"`
	DetectedAt  time.Time  `json:"detectedAt"`
	OrderCode   string     `gorm:"size:32" json:"orderCode"`
	ActionTaken string     `gorm:"size:128" json:"actionTaken"`
	RetestVal   float64    `json:"retestVal"`
	RetestPass  bool       `json:"retestPass"`
	RetestedAt  *time.Time `json:"retestedAt"`
	Status      string     `gorm:"size:16" json:"status"` // open|flushing|retesting|closed
	CloseHours  float64    `json:"closeHours"`
}

func (SupQualityClosure) TableName() string { return "sup_quality_closures" }

// SupForecastEval S09 历史需水预测误差评估
type SupForecastEval struct {
	model.Base
	SupOrgRef
	SupPlantID   uint    `gorm:"index" json:"supPlantId"`
	StatDate     string  `gorm:"size:10;index" json:"statDate"`
	ForecastM3d  float64 `json:"forecastM3d"`
	ActualM3d    float64 `json:"actualM3d"`
	MapePct      float64 `json:"mapePct"`
	MaeM3h       float64 `json:"maeM3h"`
	PeakShiftMin int     `json:"peakShiftMin"`
}

func (SupForecastEval) TableName() string { return "sup_forecast_evals" }

// SupEmergencyPlan S10 应急与备用水源预案资源
type SupEmergencyPlan struct {
	model.Base
	SupOrgRef
	Code              string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name              string  `gorm:"size:64" json:"name"`
	BackupSourceID    uint    `json:"backupSourceId"`
	BackupSourceName  string  `gorm:"size:64" json:"backupSourceName"`
	AvailWanM3        float64 `json:"availWanM3"`
	SupplyDays        float64 `json:"supplyDays"`
	EmergencyBoosters int     `json:"emergencyBoosters"`
	CoverArea         string  `gorm:"size:96" json:"coverArea"`
	CoverPopWan       float64 `json:"coverPopWan"`
	SwitchMin         int     `json:"switchMin"`
	TriggerCond       string  `gorm:"size:96" json:"triggerCond"`
	Lng               float64 `json:"lng"`
	Lat               float64 `json:"lat"`
}

func (SupEmergencyPlan) TableName() string { return "sup_emergency_plans" }

// SupRuralStation X46 农村供水站点（单村/联村水站）
type SupRuralStation struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Town       string  `gorm:"size:32" json:"town"`
	Kind       string  `gorm:"size:16" json:"kind"`       // 单村水站|联村水站
	SourceType string  `gorm:"size:24" json:"sourceType"` // 水厂管网延伸|库塘引水|深井
	DesignM3d  float64 `json:"designM3d"`
	Villages   int     `json:"villages"`
	Households int     `json:"households"`
	Status     string  `gorm:"size:16" json:"status"` // running|warn|offline|fault
	PressMPa   float64 `json:"pressMPa"`
	FlowM3h    float64 `json:"flowM3h"`
	ClMgL      float64 `json:"clMgL"`
	TurbNTU    float64 `json:"turbNtu"`
	Online     bool    `json:"online"`
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
}

func (SupRuralStation) TableName() string { return "sup_rural_stations" }

// SupEnergyStat S14/X02 供水吨水电耗分项（取水/送水/二供）
type SupEnergyStat struct {
	model.Base
	SupOrgRef
	SupPlantID   uint    `gorm:"index" json:"supPlantId"`
	StatDate     string  `gorm:"size:10;index" json:"statDate"`
	IntakeKwh    float64 `json:"intakeKwh"`
	IntakeM3     float64 `json:"intakeM3"`
	DeliveryKwh  float64 `json:"deliveryKwh"`
	DeliveryM3   float64 `json:"deliveryM3"`
	SecondaryKwh float64 `json:"secondaryKwh"`
	SecondaryM3  float64 `json:"secondaryM3"`
}

func (SupEnergyStat) TableName() string { return "sup_energy_stats" }

// ---------------- 建表与幂等种子 ----------------

var supT25Models = []any{
	&SupSourcePermit{}, &SupRawPump{}, &SupRawPipe{}, &SupPlantProcess{},
	&SupPlantLabItem{}, &SupDmaExt{}, &SupZoneTree{}, &SupPipe{},
	&SupValve{}, &SupBigMeter{}, &SupTankCleanLog{}, &SupQualityClosure{},
	&SupForecastEval{}, &SupEmergencyPlan{}, &SupRuralStation{}, &SupEnergyStat{},
}

func supT25Migrate(h *H) {
	if err := h.DB.AutoMigrate(supT25Models...); err != nil {
		log.Printf("[supply-t25] automigrate: %v", err)
		return
	}
	var plN int64
	h.DB.Model(&SupPlant{}).Count(&plN)
	if plN == 0 {
		return
	}
	if err := supT25Seed(h.DB); err != nil {
		log.Printf("[supply-t25] seed: %v", err)
	}
}

func supT25Empty(db *gorm.DB, mdl any) bool {
	var n int64
	db.Model(mdl).Count(&n)
	return n == 0
}

func supPathJSON(pts ...[2]float64) string {
	b, _ := json.Marshal(pts)
	return string(b)
}

func supMidJitter(a, b [2]float64, offset float64) [2]float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l := math.Hypot(dx, dy)
	if l < 1e-9 {
		return a
	}
	return [2]float64{supR((a[0]+b[0])/2-dy/l*offset, 5), supR((a[1]+b[1])/2+dx/l*offset, 5)}
}

func supT25Seed(db *gorm.DB) error {
	var sources []SupSource
	var plants []SupPlant
	var dmas []SupDma
	var phs []SupPumphouse
	var qps []SupQualityPoint
	db.Order("id").Find(&sources)
	db.Order("id").Find(&plants)
	db.Order("id").Find(&dmas)
	db.Order("id").Find(&phs)
	db.Order("id").Find(&qps)
	if len(plants) == 0 {
		return nil
	}
	r := rand.New(rand.NewSource(20261210))
	now := time.Now()
	today := supToday()
	plantByID := map[uint]SupPlant{}
	plantByOrg := map[uint]SupPlant{}
	for _, p := range plants {
		plantByID[p.ID] = p
		plantByOrg[p.PlantID] = p
	}
	srcByID := map[uint]SupSource{}
	mainSrcByPlant := map[uint]SupSource{}
	for _, s := range sources {
		srcByID[s.ID] = s
		if s.Kind != "应急备用" {
			if _, ok := mainSrcByPlant[s.PlantID]; !ok {
				mainSrcByPlant[s.PlantID] = s
			}
		}
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 水源许可 + X43 在线四项
		if supT25Empty(tx, &SupSourcePermit{}) && len(sources) > 0 {
			var rows []SupSourcePermit
			for i, s := range sources {
				quota := supR(s.Capacity*365*0.88, 1)
				ytdRatio := 0.72 + float64(i%5)*0.055
				if s.Kind == "应急备用" {
					ytdRatio = 0.08 + float64(i%3)*0.04
				}
				sw := "主供"
				var backupFor uint
				var backupAvail float64
				if s.Kind == "应急备用" {
					sw = "待命"
					if ms, ok := mainSrcByPlant[s.PlantID]; ok {
						backupFor = ms.ID
					}
					backupAvail = supR(s.Capacity*45, 0)
				} else if i%4 == 2 {
					sw = "主备联供"
				}
				odor := 0
				if s.Algae > 1600 {
					odor = 1
				}
				rows = append(rows, SupSourcePermit{
					SupOrgRef:        s.SupOrgRef,
					SourceID:         s.ID,
					PermitNo:         fmt.Sprintf("苏水许字〔2025〕%03d号", i+1),
					StatYear:         now.Year(),
					AnnualQuotaWanM3: quota,
					YtdIntakeWanM3:   supR(quota*ytdRatio, 1),
					SwitchStatus:     sw,
					OdorLevel:        odor,
					TurbBase:         supR(4.2+r.Float64()*8.5, 2),
					ClBase:           supR(0.05+r.Float64()*0.18, 2),
					PHBase:           supR(7.35+r.Float64()*0.45, 2),
					TempBase:         supR(14.5+r.Float64()*5.5, 1),
					BackupForID:      backupFor,
					BackupAvailWanM3: backupAvail,
				})
			}
			if err := tx.CreateInBatches(&rows, 100).Error; err != nil {
				return err
			}
		}

		// 2. X42 原水泵站 & 连贯原水管线
		if supT25Empty(tx, &SupRawPump{}) && len(sources) > 0 {
			var pumps []SupRawPump
			for i, p := range plants {
				s, ok := srcByID[p.SourceID]
				if !ok {
					continue
				}
				mid := supMidJitter([2]float64{s.Lng, s.Lat}, [2]float64{p.Lng, p.Lat}, 0.004)
				flow := supR(p.Capacity*1e4/24*0.82, 0)
				pumps = append(pumps, SupRawPump{
					SupOrgRef:   p.SupOrgRef,
					Code:        fmt.Sprintf("YSB-%02d", i+1),
					Name:        s.Name + "取水泵站",
					SourceID:    s.ID,
					SupPlantID:  p.ID,
					CapacityM3h: supR(p.Capacity*1e4/24*1.1, 0),
					PumpsTotal:  4,
					PumpsOn:     3,
					HeadM:       supR(22+r.Float64()*8, 1),
					FlowM3h:     flow,
					OutPressMPa: supR(0.24+r.Float64()*0.06, 3),
					PowerKw:     supR(flow*0.145, 0),
					Status:      "running",
					Lng:         mid[0],
					Lat:         mid[1],
				})
			}
			// 为应急备用水源生成待命原水泵站
			for _, s := range sources {
				if s.Kind != "应急备用" {
					continue
				}
				p, ok := plantByOrg[s.PlantID]
				if !ok {
					continue
				}
				mid := supMidJitter([2]float64{s.Lng, s.Lat}, [2]float64{p.Lng, p.Lat}, -0.004)
				pumps = append(pumps, SupRawPump{
					SupOrgRef:   s.SupOrgRef,
					Code:        fmt.Sprintf("YSB-BK-%d", s.ID),
					Name:        s.Name + "应急泵站",
					SourceID:    s.ID,
					SupPlantID:  p.ID,
					CapacityM3h: supR(s.Capacity*1e4/24, 0),
					PumpsTotal:  3,
					PumpsOn:     0,
					HeadM:       24.0,
					FlowM3h:     0,
					OutPressMPa: 0.02,
					PowerKw:     0,
					Status:      "standby",
					Lng:         mid[0],
					Lat:         mid[1],
				})
			}
			if len(pumps) > 0 {
				if err := tx.CreateInBatches(&pumps, 100).Error; err != nil {
					return err
				}
			}
			if supT25Empty(tx, &SupRawPipe{}) && len(pumps) > 0 {
				var pipes []SupRawPipe
				for i, rp := range pumps {
					s, ok1 := srcByID[rp.SourceID]
					p, ok2 := plantByID[rp.SupPlantID]
					if !ok1 || !ok2 {
						continue
					}
					st := "normal"
					if rp.Status == "standby" {
						st = "backup"
					}
					d := 1200
					if rp.CapacityM3h < 6000 {
						d = 900
					} else if rp.CapacityM3h > 12000 {
						d = 1600
					}
					distKm := math.Max(1.2, supR(math.Hypot((p.Lng-s.Lng)*95, (p.Lat-s.Lat)*111), 2))
					j1 := supMidJitter([2]float64{s.Lng, s.Lat}, [2]float64{rp.Lng, rp.Lat}, 0.002)
					j2 := supMidJitter([2]float64{rp.Lng, rp.Lat}, [2]float64{p.Lng, p.Lat}, -0.002)
					pipes = append(pipes, SupRawPipe{
						SupOrgRef:  rp.SupOrgRef,
						Code:       fmt.Sprintf("YSG-%02d", i+1),
						Name:       fmt.Sprintf("%s→%s原水干管", s.Name, p.Name),
						SourceID:   s.ID,
						RawPumpID:  rp.ID,
						SupPlantID: p.ID,
						Diameter:   d,
						LengthKm:   distKm,
						Material:   "PCCP预应力钢筒混凝土管",
						FlowM3h:    rp.FlowM3h,
						PressMPa:   rp.OutPressMPa,
						Status:     st,
						PathJSON:   supPathJSON([2]float64{s.Lng, s.Lat}, j1, [2]float64{rp.Lng, rp.Lat}, j2, [2]float64{p.Lng, p.Lat}),
					})
				}
				if len(pipes) > 0 {
					if err := tx.CreateInBatches(&pipes, 100).Error; err != nil {
						return err
					}
				}
			}
		}

		// 3. S02 水厂工艺过程点
		if supT25Empty(tx, &SupPlantProcess{}) {
			var procs []SupPlantProcess
			for i, p := range plants {
				procs = append(procs, SupPlantProcess{
					SupOrgRef:       p.SupOrgRef,
					SupPlantID:      p.ID,
					CoagTurbNTU:     supR(0.45+r.Float64()*0.55, 2),
					FilterHeadLossM: supR(0.85+r.Float64()*0.95, 2),
					FilterRunHours:  supR(14+r.Float64()*22, 1),
					ContactMin:      supR(34+r.Float64()*14, 1),
					ClearTankPct:    supR(72+r.Float64()*14, 1),
					PumpFreqHz:      supR(44.5+r.Float64()*4.5, 1),
					Disinfectant:    []string{"游离氯", "游离氯", "次氯酸钠"}[i%3],
					PacDoseMgL:      supR(11.5+r.Float64()*4.5, 1),
				})
			}
			if err := tx.CreateInBatches(&procs, 100).Error; err != nil {
				return err
			}
		}

		// 4. S03/X44 出厂水 GB 5749-2022 全项检测
		if supT25Empty(tx, &SupPlantLabItem{}) {
			type labSpec struct {
				code, name, cat, src, unit, limTxt string
				lo, hi, base                       float64
			}
			specs := []labSpec{
				{"turbidity", "浊度", "感官与一般化学", "online", "NTU", "≤ 1.0", 0, 1.0, 0.14},
				{"free_cl", "游离氯(≥30min)", "消毒剂", "online", "mg/L", "0.30 ~ 2.00", 0.30, 2.00, 0.62},
				{"ph", "pH 值", "感官与一般化学", "online", "无量纲", "6.5 ~ 8.5", 6.5, 8.5, 7.38},
				{"color", "色度", "感官与一般化学", "lab", "度", "≤ 15", 0, 15, 3.0},
				{"odor", "臭和味", "感官与一般化学", "lab", "级", "0（无异臭异味）", 0, 0, 0},
				{"colony", "菌落总数", "微生物", "lab", "CFU/mL", "≤ 100", 0, 100, 6},
				{"coliform", "总大肠菌群", "微生物", "lab", "MPN/100mL", "0（不得检出）", 0, 0, 0},
				{"cod_mn", "高锰酸盐指数", "毒理与常规", "lab", "mg/L", "≤ 3.0", 0, 3.0, 1.45},
				{"nh3_n", "氨氮", "感官与一般化学", "lab", "mg/L", "≤ 0.5", 0, 0.5, 0.08},
				{"al", "铝", "感官与一般化学", "lab", "mg/L", "≤ 0.2", 0, 0.2, 0.05},
				{"fe", "铁", "感官与一般化学", "lab", "mg/L", "≤ 0.3", 0, 0.3, 0.04},
				{"mn", "锰", "感官与一般化学", "lab", "mg/L", "≤ 0.1", 0, 0.1, 0.02},
				{"hardness", "总硬度(CaCO₃)", "感官与一般化学", "lab", "mg/L", "≤ 450", 0, 450, 148},
				{"tds", "溶解性总固体", "感官与一般化学", "lab", "mg/L", "≤ 1000", 0, 1000, 265},
			}
			var items []SupPlantLabItem
			for pi, p := range plants {
				for si, sp := range specs {
					val := sp.base
					switch sp.code {
					case "turbidity":
						val = p.OutTurb
					case "free_cl":
						val = p.OutCl
					case "ph":
						val = p.OutPH
					case "odor", "coliform":
						val = 0
					default:
						val = supR(sp.base*(0.82+r.Float64()*0.36), 2)
					}
					// 让第 3 座水厂的铝或浊度有 1 项临近超标演示（方便页面展示超标项告警）
					if pi == 2 && si == 9 {
						val = 0.22
					}
					pass := val >= sp.lo && val <= sp.hi
					stdRef := "GB 5749-2022 表1"
					if sp.cat == "消毒剂" {
						stdRef = "GB 5749-2022 表4"
					}
					items = append(items, SupPlantLabItem{
						SupOrgRef:   p.SupOrgRef,
						SupPlantID:  p.ID,
						ItemCode:    sp.code,
						ItemName:    sp.name,
						Category:    sp.cat,
						SourceType:  sp.src,
						Value:       val,
						Unit:        sp.unit,
						LimitText:   sp.limTxt,
						LimitLo:     sp.lo,
						LimitHi:     sp.hi,
						Pass:        pass,
						SampledAt:   now.Add(-time.Duration(si%4) * time.Hour),
						StandardRef: stdRef,
					})
				}
			}
			if err := tx.CreateInBatches(&items, 200).Error; err != nil {
				return err
			}
		}

		// 5. S04/S05/S11/X03 DMA 水平衡与 CJJ 92 扩展
		if supT25Empty(tx, &SupDmaExt{}) && len(dmas) > 0 {
			var exts []SupDmaExt
			for i, d := range dmas {
				freeAuth := supR(d.Legit*(0.008+r.Float64()*0.007), 1)
				freeUnm := supR(d.Legit*(0.006+r.Float64()*0.008), 1)
				appTot := d.Legit * d.Apparent
				appDiff := supR(appTot*0.65, 1)
				appEst := supR(appTot*0.35, 1)
				nightLegit := supR(d.Legit/24*supCurve[3]*0.88, 2)
				nightBig := supR(d.Legit/24*supCurve[3]*0.12, 2)
				mth := supR(82+float64(i%5)*3.5, 1)
				corrM := supR(math.Max(0, (100-mth)*0.08), 2)
				corrL := supR(0.35+math.Max(0, (d.PipeKm-40)*0.015), 2)
				corrP := supR(math.Max(0, (d.Press-0.25)*6.5), 2)
				ns := 4 + i%6
				suspect := 0
				if d.Leak > 22 {
					suspect = 1 + i%2
				}
				exts = append(exts, SupDmaExt{
					SupOrgRef:           d.SupOrgRef,
					DmaID:               d.ID,
					StatYear:            now.Year(),
					FreeAuthM3d:         freeAuth,
					FreeUnmeteredM3d:    freeUnm,
					ApparentMeterDiffMd: appDiff,
					ApparentEstimateMd:  appEst,
					NightLegitM3h:       nightLegit,
					NightBigUserM3h:     nightBig,
					MnfRatioLimit:       25.0,
					MeterToHomePct:      mth,
					CorrMeterPct:        corrM,
					CorrLenPct:          corrL,
					CorrPressPct:        corrP,
					CorrFrostPct:        0.0,
					NoiseSensors:        ns,
					NoiseSuspects:       suspect,
				})
			}
			if err := tx.CreateInBatches(&exts, 100).Error; err != nil {
				return err
			}
		}

		// 6. X45 五级供水分区层级树
		if supT25Empty(tx, &SupZoneTree{}) && len(dmas) > 0 {
			dmasByPlant := map[uint][]SupDma{}
			for _, d := range dmas {
				dmasByPlant[d.SupPlant] = append(dmasByPlant[d.SupPlant], d)
			}
			for _, p := range plants {
				pDmas := dmasByPlant[p.ID]
				if len(pDmas) == 0 {
					continue
				}
				var pSup, pSal float64
				var pUsers int
				for _, d := range pDmas {
					s, l := supDmaDay(d, today.AddDate(0, 0, -1))
					pSup += s
					pSal += l
					pUsers += d.Users
				}
				l1 := SupZoneTree{
					SupOrgRef: p.SupOrgRef, ParentID: 0, Level: 1,
					Code: fmt.Sprintf("Z1-%s", p.Code), Name: p.Name + "供水片区(一级)",
					SupPlantID: p.ID, AvgFlowM3h: supR(pSup/24, 1), SupplyM3d: supR(pSup, 0), SalesM3d: supR(pSal, 0),
					RwlPct: supR((pSup-pSal)/math.Max(1, pSup)*100, 2), RblPct: supR(math.Max(2, (pSup-pSal)/math.Max(1, pSup)*100-1.4), 2),
					MetersCount: len(pDmas) * 2, UsersCount: pUsers,
				}
				if err := tx.Create(&l1).Error; err != nil {
					return err
				}
				// 二级骨干分区：每 2 个 DMA 归并一个二级区，部分故意超过 200 m³/h 以检验 X45 规则
				for g := 0; g < len(pDmas); g += 2 {
					end := g + 2
					if end > len(pDmas) {
						end = len(pDmas)
					}
					sub := pDmas[g:end]
					var gSup, gSal float64
					var gUsers int
					for _, d := range sub {
						s, l := supDmaDay(d, today.AddDate(0, 0, -1))
						gSup += s
						gSal += l
						gUsers += d.Users
					}
					avgH := supR(gSup/24, 1)
					l2 := SupZoneTree{
						SupOrgRef: p.SupOrgRef, ParentID: l1.ID, Level: 2,
						Code: fmt.Sprintf("Z2-%s-%d", p.Code, g/2+1), Name: fmt.Sprintf("%s骨干%d区(二级)", p.Name, g/2+1),
						SupPlantID: p.ID, AvgFlowM3h: avgH, SupplyM3d: supR(gSup, 0), SalesM3d: supR(gSal, 0),
						RwlPct: supR((gSup-gSal)/math.Max(1, gSup)*100, 2), RblPct: supR(math.Max(2, (gSup-gSal)/math.Max(1, gSup)*100-1.3), 2),
						MetersCount: len(sub) * 2, UsersCount: gUsers, Over200Flag: avgH > 200,
					}
					if err := tx.Create(&l2).Error; err != nil {
						return err
					}
					for di, d := range sub {
						ds, dl := supDmaDay(d, today.AddDate(0, 0, -1))
						l3 := SupZoneTree{
							SupOrgRef: d.SupOrgRef, ParentID: l2.ID, Level: 3, DmaID: d.ID,
							Code: fmt.Sprintf("Z3-%s", d.Code), Name: d.Name + "(三级DMA)",
							SupPlantID: p.ID, AvgFlowM3h: supR(ds/24, 1), SupplyM3d: supR(ds, 0), SalesM3d: supR(dl, 0),
							RwlPct: supR((ds-dl)/math.Max(1, ds)*100, 2), RblPct: supR(math.Max(1.8, (ds-dl)/math.Max(1, ds)*100-1.2), 2),
							MetersCount: 6, UsersCount: d.Users,
						}
						if err := tx.Create(&l3).Error; err != nil {
							return err
						}
						// 四级小区总表 + 五级单元用户表（每 DMA 取代表 2 个小区）
						for ci := 0; ci < 2; ci++ {
							cSup := supR(ds*0.35, 0)
							cSal := supR(dl*0.35, 0)
							comm := supComm1[(int(d.ID)+ci)%len(supComm1)] + supComm2[(di+ci)%len(supComm2)]
							l4 := SupZoneTree{
								SupOrgRef: d.SupOrgRef, ParentID: l3.ID, Level: 4, DmaID: d.ID,
								Code: fmt.Sprintf("Z4-%s-%d", d.Code, ci+1), Name: comm + "总表(四级)",
								SupPlantID: p.ID, AvgFlowM3h: supR(cSup/24, 1), SupplyM3d: cSup, SalesM3d: cSal,
								RwlPct: supR((cSup-cSal)/math.Max(1, cSup)*100, 2), RblPct: supR(math.Max(1.5, (cSup-cSal)/math.Max(1, cSup)*100-1.0), 2),
								MetersCount: 12, UsersCount: d.Users / 3,
							}
							if err := tx.Create(&l4).Error; err != nil {
								return err
							}
							l5 := SupZoneTree{
								SupOrgRef: d.SupOrgRef, ParentID: l4.ID, Level: 5, DmaID: d.ID,
								Code: fmt.Sprintf("Z5-%s-%d", d.Code, ci+1), Name: comm + "户表集群(五级)",
								SupPlantID: p.ID, AvgFlowM3h: supR(cSal/24, 1), SupplyM3d: cSal, SalesM3d: supR(cSal*0.985, 0),
								RwlPct: 1.5, RblPct: 1.2, MetersCount: d.Users / 3, UsersCount: d.Users / 3,
							}
							if err := tx.Create(&l5).Error; err != nil {
								return err
							}
						}
					}
				}
			}
		}

		// 7. S06/X48 连贯供水管网 + 供水阀门 + 大口径流量压力点
		if supT25Empty(tx, &SupPipe{}) && len(dmas) > 0 {
			dmasByPlant := map[uint][]SupDma{}
			for _, d := range dmas {
				dmasByPlant[d.SupPlant] = append(dmasByPlant[d.SupPlant], d)
			}
			phsByOrg := map[uint][]SupPumphouse{}
			for _, ph := range phs {
				phsByOrg[ph.PlantID] = append(phsByOrg[ph.PlantID], ph)
			}
			var pipes []SupPipe
			pIdx := 0
			for _, p := range plants {
				pDmas := dmasByPlant[p.ID]
				// 按角度顺时针排序 DMA，便于生成环网与辐射干管
				sort.Slice(pDmas, func(i, j int) bool {
					ai := math.Atan2(pDmas[i].Lat-p.Lat, pDmas[i].Lng-p.Lng)
					aj := math.Atan2(pDmas[j].Lat-p.Lat, pDmas[j].Lng-p.Lng)
					return ai < aj
				})
				// 1) 水厂 → 每个 DMA 主干管（高压/中压）
				for di, d := range pDmas {
					pIdx++
					pz := "高压区"
					diam := 800
					if di%3 == 1 {
						pz = "中压区"
						diam = 600
					} else if di%3 == 2 {
						pz = "低压区"
						diam = 500
					}
					flow := supR(supDmaFlow(d, now), 1)
					lenM := math.Max(600, supR(math.Hypot((d.Lng-p.Lng)*95000, (d.Lat-p.Lat)*111000), 0))
					j := supMidJitter([2]float64{p.Lng, p.Lat}, [2]float64{d.Lng, d.Lat}, 0.0022)
					pipes = append(pipes, SupPipe{
						SupOrgRef: d.SupOrgRef, Code: fmt.Sprintf("GSG-%03d", pIdx), Name: fmt.Sprintf("%s→%s干管", p.Name, d.Name),
						SupPlantID: p.ID, DmaID: d.ID, PressZone: pz, Diameter: diam, IsTrunk: true,
						LengthM: lenM, Material: "球墨铸铁", BuiltYear: 2016 + di%7,
						FromNode: p.Name, ToNode: d.Name, FlowM3h: flow, PressMPa: supR((p.OutPress+d.Press)/2, 3),
						VelocityMs: supR(flow/3600/(math.Pi*math.Pow(float64(diam)/2000, 2)), 2),
						PathJSON:   supPathJSON([2]float64{p.Lng, p.Lat}, j, [2]float64{d.Lng, d.Lat}),
					})
				}
				// 2) 相邻 DMA 之间形成连贯环形联络管
				for di := 0; di < len(pDmas); di++ {
					a := pDmas[di]
					b := pDmas[(di+1)%len(pDmas)]
					if a.ID == b.ID {
						continue
					}
					pIdx++
					pz := []string{"中压区", "低压区", "高压区"}[di%3]
					diam := 400
					flow := supR((supDmaFlow(a, now)+supDmaFlow(b, now))*0.18, 1)
					lenM := math.Max(450, supR(math.Hypot((b.Lng-a.Lng)*95000, (b.Lat-a.Lat)*111000), 0))
					j := supMidJitter([2]float64{a.Lng, a.Lat}, [2]float64{b.Lng, b.Lat}, 0.0018)
					pipes = append(pipes, SupPipe{
						SupOrgRef: a.SupOrgRef, Code: fmt.Sprintf("GSG-%03d", pIdx), Name: fmt.Sprintf("%s↔%s联络环管", a.Name, b.Name),
						SupPlantID: p.ID, DmaID: a.ID, PressZone: pz, Diameter: diam, IsTrunk: true,
						LengthM: lenM, Material: "球墨铸铁", BuiltYear: 2019 + di%5,
						FromNode: a.Name, ToNode: b.Name, FlowM3h: flow, PressMPa: supR((a.Press+b.Press)/2, 3),
						VelocityMs: supR(flow/3600/(math.Pi*math.Pow(float64(diam)/2000, 2)), 2),
						PathJSON:   supPathJSON([2]float64{a.Lng, a.Lat}, j, [2]float64{b.Lng, b.Lat}),
					})
				}
				// 3) DMA → 辖内二供泵房连贯支管
				for _, ph := range phsByOrg[p.PlantID] {
					if len(pDmas) == 0 {
						continue
					}
					best := pDmas[0]
					bestDist := math.Hypot(ph.Lng-best.Lng, ph.Lat-best.Lat)
					for _, d := range pDmas[1:] {
						if dd := math.Hypot(ph.Lng-d.Lng, ph.Lat-d.Lat); dd < bestDist {
							best, bestDist = d, dd
						}
					}
					pIdx++
					flow := supR(float64(ph.Households)*0.032, 1)
					lenM := math.Max(220, supR(bestDist*102000, 0))
					pipes = append(pipes, SupPipe{
						SupOrgRef: ph.SupOrgRef, Code: fmt.Sprintf("GSG-%03d", pIdx), Name: fmt.Sprintf("%s→%s支管", best.Name, ph.Name),
						SupPlantID: p.ID, DmaID: best.ID, PressZone: "低压区", Diameter: 250, IsTrunk: false,
						LengthM: lenM, Material: "PE100", BuiltYear: 2020,
						FromNode: best.Name, ToNode: ph.Name, FlowM3h: flow, PressMPa: supR(ph.InP+0.08, 3),
						VelocityMs: supR(flow/3600/(math.Pi*math.Pow(0.125, 2)), 2),
						PathJSON:   supPathJSON([2]float64{best.Lng, best.Lat}, [2]float64{ph.Lng, ph.Lat}),
					})
				}
			}
			if len(pipes) > 0 {
				if err := tx.CreateInBatches(&pipes, 150).Error; err != nil {
					return err
				}
				// 在每段干管/环管部署供水阀门，以及主干管部署 X48 大口径监测点
				var valves []SupValve
				var bms []SupBigMeter
				vIdx, bmIdx := 0, 0
				for i, pp := range pipes {
					var pts [][2]float64
					_ = json.Unmarshal([]byte(pp.PathJSON), &pts)
					if len(pts) < 2 {
						continue
					}
					mid := pts[len(pts)/2]
					if pp.IsTrunk || i%2 == 0 {
						vIdx++
						hh := 350 + (vIdx*137)%1800
						if pp.Diameter >= 600 {
							hh += 2400
						}
						st := "open"
						if vIdx%19 == 0 {
							st = "fault"
						}
						kind := "闸阀"
						if pp.Diameter >= 500 {
							kind = "蝶阀"
						} else if pp.PressZone == "低压区" {
							kind = "减压阀"
						}
						valves = append(valves, SupValve{
							SupOrgRef: pp.SupOrgRef, Code: fmt.Sprintf("FM-%03d", vIdx), Name: pp.Name + kind,
							PipeID: pp.ID, SupPlantID: pp.SupPlantID, DmaID: pp.DmaID, PressZone: pp.PressZone,
							Kind: kind, Diameter: pp.Diameter, Status: st, ImpactHouseholds: hh,
							ImpactKeyUsers:  []string{"社区卫生服务中心、小学", "商业综合体、消防栓8座", "住宅区3个、学校"}[vIdx%3],
							SecondaryValves: fmt.Sprintf("FM-%03d、FM-%03d", vIdx+1, vIdx+2),
							Lng:             mid[0], Lat: mid[1],
						})
					}
					if pp.IsTrunk && pp.Diameter >= 500 && i%2 == 0 {
						bmIdx++
						pr := pp.PressMPa
						if bmIdx%7 == 0 {
							pr = 0.255 // 少数低压告警点
						}
						bms = append(bms, SupBigMeter{
							SupOrgRef: pp.SupOrgRef, Code: fmt.Sprintf("DKJ-%03d", bmIdx), Name: fmt.Sprintf("%s DN%d大口径点", pp.ToNode, pp.Diameter),
							PipeID: pp.ID, SupPlantID: pp.SupPlantID, DmaID: pp.DmaID, PressZone: pp.PressZone,
							Diameter: pp.Diameter, FlowM3h: pp.FlowM3h, PressMPa: pr, PressMinMPa: supPressMin, PressMaxMPa: 0.55,
							Online: bmIdx%15 != 0, Lng: supR(mid[0]+0.0008, 5), Lat: supR(mid[1]-0.0006, 5),
						})
					}
				}
				if len(valves) > 0 {
					if err := tx.CreateInBatches(&valves, 150).Error; err != nil {
						return err
					}
				}
				if len(bms) > 0 {
					if err := tx.CreateInBatches(&bms, 150).Error; err != nil {
						return err
					}
				}
			}
		}

		// 8. S07 二供水箱清洗台账
		if supT25Empty(tx, &SupTankCleanLog{}) && len(phs) > 0 {
			var logs []SupTankCleanLog
			for i, ph := range phs {
				lastT, err := time.ParseInLocation("2006-01-02", ph.LastClean, time.Local)
				if err != nil {
					lastT = today.AddDate(0, 0, -90)
				}
				dueT := lastT.AddDate(0, 0, 180)
				pTot := 3 + i%2
				pRun := pTot - 1
				pFault := 0
				if ph.Status == "fault" {
					pFault = 1
					pRun = max(0, pTot-2)
				} else if ph.Status == "offline" || ph.Status == "standby" {
					pRun = 0
				}
				logs = append(logs, SupTankCleanLog{
					SupOrgRef:      ph.SupOrgRef,
					PumphouseID:    ph.ID,
					TankM3:         supR(float64(ph.Households)*0.08, 0),
					CleanCycleDays: 180,
					LastCleanDate:  lastT.Format("2006-01-02"),
					NextDueDate:    dueT.Format("2006-01-02"),
					CleanResult:    "水质复检合格",
					PumpsTotal:     pTot,
					PumpsRunning:   pRun,
					PumpsFault:     pFault,
					KwhPerM3:       supR(0.16+r.Float64()*0.11, 3),
				})
			}
			if err := tx.CreateInBatches(&logs, 150).Error; err != nil {
				return err
			}
		}

		// 9. S08 末梢不合格闭环台账
		if supT25Empty(tx, &SupQualityClosure{}) && len(qps) > 0 {
			var cls []SupQualityClosure
			cIdx := 0
			for _, q := range qps {
				if q.Kind == "factory" {
					continue
				}
				if q.Cl < supClTapMin || q.Turb > supTurbMax || cIdx%5 == 0 {
					cIdx++
					st := []string{"closed", "closed", "retesting", "flushing", "open"}[cIdx%5]
					det := now.Add(-time.Duration(10+cIdx*14) * time.Hour)
					factor := "游离氯"
					initV := math.Min(q.Cl, 0.038)
					limT := "≥ 0.05 mg/L"
					action := "末梢管网末端放水冲洗并排查加氯衰减"
					retV := 0.09
					if q.Turb > supTurbMax {
						factor = "浊度"
						initV = q.Turb
						limT = "≤ 1.0 NTU"
						action = "管段排泥冲洗并复核阀门状态"
						retV = 0.24
					}
					var retAt *time.Time
					var closeH float64
					var retPass bool
					if st == "closed" {
						dur := 3.5 + float64(cIdx%6)*1.4
						t := det.Add(time.Duration(dur * float64(time.Hour)))
						retAt = &t
						closeH = supR(dur, 1)
						retPass = true
					}
					cls = append(cls, SupQualityClosure{
						SupOrgRef: q.SupOrgRef, PointID: q.ID, PointCode: q.Code, PointName: q.Name,
						Kind: q.Kind, Factor: factor, InitVal: supR(initV, 3), LimitText: limT,
						DetectedAt: det, OrderCode: fmt.Sprintf("WQ%s%02d", det.Format("060102"), cIdx),
						ActionTaken: action, RetestVal: retV, RetestPass: retPass, RetestedAt: retAt,
						Status: st, CloseHours: closeH,
					})
				}
			}
			if len(cls) > 0 {
				if err := tx.CreateInBatches(&cls, 100).Error; err != nil {
					return err
				}
			}
		}

		// 10. S09 历史需水预测误差
		if supT25Empty(tx, &SupForecastEval{}) {
			var evals []SupForecastEval
			for _, p := range plants {
				for k := 7; k >= 1; k-- {
					day := today.AddDate(0, 0, -k)
					act := p.Capacity * 1e4 * (0.76 + r.Float64()*0.12)
					errPct := (r.Float64()*2 - 1) * 0.042
					fc := act * (1 + errPct)
					mape := math.Abs(errPct) * 100
					evals = append(evals, SupForecastEval{
						SupOrgRef:    p.SupOrgRef,
						SupPlantID:   p.ID,
						StatDate:     day.Format("2006-01-02"),
						ForecastM3d:  supR(fc, 0),
						ActualM3d:    supR(act, 0),
						MapePct:      supR(mape, 2),
						MaeM3h:       supR(math.Abs(fc-act)/24, 1),
						PeakShiftMin: (r.Intn(3) - 1) * 15,
					})
				}
			}
			if err := tx.CreateInBatches(&evals, 150).Error; err != nil {
				return err
			}
		}

		// 11. S10 应急与备用水源预案
		if supT25Empty(tx, &SupEmergencyPlan{}) && len(sources) > 0 {
			var plans []SupEmergencyPlan
			idx := 0
			for _, p := range plants {
				var bk *SupSource
				for i := range sources {
					if sources[i].PlantID == p.PlantID && sources[i].Kind == "应急备用" {
						bk = &sources[i]
						break
					}
				}
				if bk == nil {
					bk = &sources[0]
				}
				idx++
				plans = append(plans, SupEmergencyPlan{
					SupOrgRef:         p.SupOrgRef,
					Code:              fmt.Sprintf("YJ-%02d", idx),
					Name:              p.Name + "原水突发断供应急预案",
					BackupSourceID:    bk.ID,
					BackupSourceName:  bk.Name,
					AvailWanM3:        supR(bk.Capacity*30, 0),
					SupplyDays:        supR(bk.Capacity*30/math.Max(1, p.Capacity*0.75), 1),
					EmergencyBoosters: 2 + idx%2,
					CoverArea:         p.Name + "主城区及重点医院学校片区",
					CoverPopWan:       supR(p.Capacity*2.4, 1),
					SwitchMin:         25 + (idx%3)*10,
					TriggerCond:       "主水源水质超Ⅲ类/藻暴发或原水干管爆管",
					Lng:               bk.Lng,
					Lat:               bk.Lat,
				})
			}
			if err := tx.CreateInBatches(&plans, 100).Error; err != nil {
				return err
			}
		}

		// 12. X46 农村供水站
		if supT25Empty(tx, &SupRuralStation{}) {
			towns := []string{"阳澄湖镇", "东山镇", "金庭镇", "光福镇", "木渎镇", "临湖镇", "望亭镇", "甪直镇"}
			var stations []SupRuralStation
			idx := 0
			for ui, p := range plants {
				for k := 0; k < 4; k++ {
					idx++
					kind := "单村水站"
					villages := 1
					hh := 180 + r.Intn(320)
					cap := supR(120+r.Float64()*180, 0)
					if k%2 == 1 {
						kind = "联村水站"
						villages = 3 + k%3
						hh = 650 + r.Intn(900)
						cap = supR(480+r.Float64()*420, 0)
					}
					st := "running"
					online := true
					pr := supR(0.26+r.Float64()*0.12, 3)
					cl := supR(0.14+r.Float64()*0.25, 2)
					turb := supR(0.18+r.Float64()*0.35, 2)
					switch {
					case idx%11 == 0:
						st = "offline"
						online = false
					case idx%9 == 0:
						st = "warn"
						pr = 0.21
						cl = 0.04
					case idx%13 == 0:
						st = "fault"
						turb = 1.25
					}
					stations = append(stations, SupRuralStation{
						SupOrgRef:  p.SupOrgRef,
						Code:       fmt.Sprintf("NCS-%03d", idx),
						Name:       fmt.Sprintf("%s%s供水站", towns[(ui+k)%len(towns)], []string{"东湾", "南港", "北舍", "西溪"}[k%4]),
						Town:       towns[(ui+k)%len(towns)],
						Kind:       kind,
						SourceType: []string{"水厂管网延伸", "库塘引水", "水厂管网延伸", "深井"}[k%4],
						DesignM3d:  cap,
						Villages:   villages,
						Households: hh,
						Status:     st,
						PressMPa:   pr,
						FlowM3h:    supR(cap/24*(0.7+r.Float64()*0.3), 1),
						ClMgL:      cl,
						TurbNTU:    turb,
						Online:     online,
						Lng:        supR(p.Lng+(r.Float64()*2-1)*0.075, 5),
						Lat:        supR(p.Lat+(r.Float64()*2-1)*0.055, 5),
					})
				}
			}
			if err := tx.CreateInBatches(&stations, 150).Error; err != nil {
				return err
			}
		}

		// 13. S14/X02 吨水电耗分项（30 天历史：取水 / 送水 / 二供）
		if supT25Empty(tx, &SupEnergyStat{}) {
			var stats []SupEnergyStat
			for _, p := range plants {
				for k := 30; k >= 1; k-- {
					day := today.AddDate(0, 0, -k)
					df := supDayFactor(p.ID, supDayIdx(day))
					delM3 := supR(p.Capacity*1e4*0.76*df, 0)
					inM3 := supR(delM3*1.03, 0)
					secM3 := supR(delM3*0.36, 0)
					inUnit := 0.082 + 0.015*supNoise(uint64(p.ID)*11+1, uint64(k))
					delUnit := 0.215 + 0.025*supNoise(uint64(p.ID)*11+2, uint64(k))
					secUnit := 0.185 + 0.022*supNoise(uint64(p.ID)*11+3, uint64(k))
					stats = append(stats, SupEnergyStat{
						SupOrgRef:    p.SupOrgRef,
						SupPlantID:   p.ID,
						StatDate:     day.Format("2006-01-02"),
						IntakeKwh:    supR(inM3*inUnit, 0),
						IntakeM3:     inM3,
						DeliveryKwh:  supR(delM3*delUnit, 0),
						DeliveryM3:   delM3,
						SecondaryKwh: supR(secM3*secUnit, 0),
						SecondaryM3:  secM3,
					})
				}
			}
			if err := tx.CreateInBatches(&stats, 200).Error; err != nil {
				return err
			}
		}

		return nil
	})
}

// ---------------- 数据读取层（第 0 批切换点预留） ----------------

// supT25SourceLive 读取水源实时四项（X43）；第 0 批合入后从 monitor_readings 切入
func supT25SourceLive(s SupSource, perm SupSourcePermit, t time.Time) (turb, cl, ph, temp, level float64) {
	hi := uint64(supHourIdx(t))
	turb = supR(math.Max(0.8, perm.TurbBase*(1+0.15*supNoise(uint64(s.ID)*13+1, hi))), 2)
	cl = supR(math.Max(0.01, perm.ClBase*(1+0.12*supNoise(uint64(s.ID)*13+2, hi))), 2)
	ph = supR(perm.PHBase+0.08*supNoise(uint64(s.ID)*13+3, hi), 2)
	temp = supR(perm.TempBase+0.9*math.Sin(2*math.Pi*float64(t.Hour())/24)+0.3*supNoise(uint64(s.ID)*13+4, hi), 1)
	level = supR(s.Level+0.05*math.Sin(2*math.Pi*float64(t.Hour())/24)+0.02*supNoise(uint64(s.ID), hi), 2)
	return
}

// supT25PlantProcLive 读取水厂工艺过程点（S02）；第 0 批合入后从 supply_* 切入
func supT25PlantProcLive(p SupPlant, proc SupPlantProcess, t time.Time) (coagTurb, headLoss, contactMin, tankPct, freqHz float64) {
	hi := uint64(supHourIdx(t))
	f := supCurve[t.Hour()]
	coagTurb = supR(math.Max(0.2, proc.CoagTurbNTU*(1+0.12*supNoise(uint64(p.ID)*17+1, hi))), 2)
	headLoss = supR(math.Max(0.3, proc.FilterHeadLossM*(1+0.08*supNoise(uint64(p.ID)*17+2, hi))), 2)
	contactMin = supR(math.Max(22, proc.ContactMin-4*(f-1)+1.2*supNoise(uint64(p.ID)*17+3, hi)), 1)
	tankPct = supR(math.Max(30, math.Min(96, proc.ClearTankPct-10*(f-1)+3*supNoise(uint64(p.ID)*17+4, hi))), 1)
	freqHz = supR(math.Max(35, math.Min(50, proc.PumpFreqHz+2.2*(f-1)+0.4*supNoise(uint64(p.ID)*17+5, hi))), 1)
	return
}

// supT25RuralSupplyLive 读取农村供水站实时读数（X46）；第 0 批合入后切入
func supT25RuralSupplyLive(st SupRuralStation, t time.Time) (press, flow, cl, turb float64) {
	if st.Status == "offline" {
		return 0, 0, 0, 0
	}
	hi := uint64(supHourIdx(t))
	f := supCurve[t.Hour()]
	press = supR(math.Max(0.08, st.PressMPa-0.03*(f-1)+0.008*supNoise(uint64(st.ID)*19+1, hi)), 3)
	flow = supR(math.Max(0.5, st.FlowM3h*f*(1+0.06*supNoise(uint64(st.ID)*19+2, hi))), 1)
	cl = supR(math.Max(0.01, st.ClMgL*(1+0.1*supNoise(uint64(st.ID)*19+3, hi))), 3)
	turb = supR(math.Max(0.05, st.TurbNTU*(1+0.14*supNoise(uint64(st.ID)*19+4, hi))), 2)
	return
}

type supRuralReading struct {
	Value       any        `json:"value"`
	Source      string     `json:"source"`
	Quality     string     `json:"quality"`
	CollectedAt *time.Time `json:"collectedAt"`
}

func supT25RuralSampleState(st SupRuralStation, t time.Time, index uint64) (quality string, sampledAt time.Time) {
	if !st.Online || st.Status == "offline" {
		return "missing", time.Time{}
	}
	// Stable station/metric buckets keep example freshness states reproducible.
	switch (uint64(st.ID)*37 + index*17) % 29 {
	case 0:
		return "missing", time.Time{}
	case 1, 2:
		return "stale", t.Add(-2 * time.Hour).Truncate(time.Minute)
	default:
		return "good", t.Truncate(time.Minute)
	}
}

func supT25RuralReading(value any, source, quality string, sampledAt time.Time) supRuralReading {
	reading := supRuralReading{Value: value, Source: source, Quality: quality}
	if quality != "missing" {
		t := sampledAt
		reading.CollectedAt = &t
	}
	return reading
}

func supT25RuralReadings(st SupRuralStation, t time.Time) map[string]supRuralReading {
	readings := make(map[string]supRuralReading, 4)
	for index, name := range []string{"pressMPa", "flowM3h", "cl", "turb"} {
		quality, sampledAt := supT25RuralSampleState(st, t, uint64(index))
		if quality == "missing" {
			readings[name] = supT25RuralReading(nil, "ext_seed", quality, time.Time{})
			continue
		}
		press, flow, cl, turb := supT25RuralSupplyLive(st, sampledAt)
		values := map[string]float64{"pressMPa": press, "flowM3h": flow, "cl": cl, "turb": turb}
		value := values[name]
		readings[name] = supT25RuralReading(value, "ext_seed", quality, sampledAt)
	}
	return readings
}

func supT25RuralDisinfection(st SupRuralStation, readings map[string]supRuralReading, t time.Time) gin.H {
	status := "运行"
	if st.Status == "offline" || !st.Online {
		status = "离线"
	} else if st.Status == "fault" {
		status = "故障"
	}
	statusReading := supT25RuralReading(status, "ext_seed", "good", t.Truncate(time.Minute))
	quality, sampledAt := supT25RuralSampleState(st, t, 4)
	var dose any
	if quality != "missing" {
		dose = supR(0.55+float64(st.ID%9)*0.06, 2)
	}
	doseReading := supT25RuralReading(dose, "推算", quality, sampledAt)
	return gin.H{
		"equipmentStatus": statusReading,
		"doseMgL":         doseReading,
		"residualMgL":     readings["cl"],
		"note":            "投加量为演示推算，现场设备状态与投加反馈待物联网点位接入",
	}
}

func supT25RuralOffline(st SupRuralStation, t time.Time) gin.H {
	if st.Online && st.Status != "offline" {
		return gin.H{
			"duration":   supT25RuralReading("在线", "推算", "good", t.Truncate(time.Minute)),
			"alertLevel": "none",
		}
	}
	hours := 1 + int(st.ID%17)
	level := "关注"
	if hours >= 8 {
		level = "紧急"
	} else if hours >= 2 {
		level = "预警"
	}
	return gin.H{
		"duration":   supT25RuralReading(hours, "推算", "good", t.Truncate(time.Minute)),
		"alertLevel": level,
	}
}

func supT25RuralLeakZone(st SupRuralStation, t time.Time) gin.H {
	// Rural-only deterministic example zone; it never reads or reuses city DMA rows.
	input := supR(st.DesignM3d*(0.82+float64(st.ID%13)*0.01), 1)
	output := supR(input*(0.89+float64((st.ID*7)%8)*0.01), 1)
	lossRate := 0.0
	if input > 0 {
		lossRate = supR((input-output)/input*100, 1)
	}
	nightFlow := supR(input/24*(0.08+float64((st.ID*11)%10)*0.01), 2)
	stamp := t.Truncate(time.Hour)
	reading := func(value float64) supRuralReading {
		return supT25RuralReading(value, "推算", "good", stamp)
	}
	return gin.H{
		"code":            fmt.Sprintf("RZ-%03d", st.ID),
		"name":            st.Name + "供水分区",
		"inputM3d":        reading(input),
		"outputM3d":       reading(output),
		"lossRatePct":     reading(lossRate),
		"nightMinFlowM3h": reading(nightFlow),
		"abnormal":        lossRate >= 10,
		"caliber":         "分区演示固定量；夜间最小流量按 00:00–04:00 低流量系数推算",
	}
}

// ---------------- 核心计算口径纯函数（单测直接验证） ----------------

type cjj92Result struct {
	SupplyM3d        float64 `json:"supplyM3d"`
	SalesM3d         float64 `json:"salesM3d"`
	FreeAuthM3d      float64 `json:"freeAuthM3d"`
	RegisteredM3d    float64 `json:"registeredM3d"`
	ApparentLossM3d  float64 `json:"apparentLossM3d"`
	FreeUnmeteredM3d float64 `json:"freeUnmeteredM3d"`
	RealLossM3d      float64 `json:"realLossM3d"`
	NrwPct           float64 `json:"nrwPct"`
	RwlPct           float64 `json:"rwlPct"`
	CorrTotalPct     float64 `json:"corrTotalPct"`
	RblPct           float64 `json:"rblPct"`
	Grade            string  `json:"grade"` // 一级(≤10%)|二级(≤12%)|未达标
}

// calcCjj92 严格依据 CJJ 92-2016 口径计算产销差、综合漏损率 RWL、修正漏损率 RBL、评定等级及五分量水平衡
func calcCjj92(supply, sales, freeAuth, freeUnmetered, appDiff, appEst, corrMeter, corrLen, corrPress, corrFrost float64) cjj92Result {
	if supply <= 0 {
		return cjj92Result{Grade: "--"}
	}
	registered := sales + freeAuth
	if registered > supply {
		registered = supply
	}
	nrw := (supply - sales) / supply * 100
	rwl := (supply - registered) / supply * 100
	corrTotal := corrMeter + corrLen + corrPress + corrFrost
	rbl := math.Max(0, rwl-corrTotal)

	gap := math.Max(0, supply-registered)
	apparent := math.Min(gap, math.Max(0, appDiff+appEst))
	freeUnm := math.Min(math.Max(0, gap-apparent), math.Max(0, freeUnmetered))
	realLoss := math.Max(0, gap-apparent-freeUnm)

	grade := "未达标"
	if rbl <= 10.0 {
		grade = "一级"
	} else if rbl <= 12.0 {
		grade = "二级"
	}
	return cjj92Result{
		SupplyM3d:        supR(supply, 1),
		SalesM3d:         supR(sales, 1),
		FreeAuthM3d:      supR(freeAuth, 1),
		RegisteredM3d:    supR(registered, 1),
		ApparentLossM3d:  supR(apparent, 1),
		FreeUnmeteredM3d: supR(freeUnm, 1),
		RealLossM3d:      supR(realLoss, 1),
		NrwPct:           supR(nrw, 2),
		RwlPct:           supR(rwl, 2),
		CorrTotalPct:     supR(corrTotal, 2),
		RblPct:           supR(rbl, 2),
		Grade:            grade,
	}
}

// isGb5749FactoryPass 出厂水 GB 5749-2022 关键控制判定（游离氯 ≥0.30 且接触 ≥30min，浊度 ≤1.0，pH 6.5–8.5）
func isGb5749FactoryPass(cl, contactMin, turb, ph float64) bool {
	return cl >= supClFactoryMin && contactMin >= 30.0 && turb <= supTurbMax && ph >= 6.5 && ph <= 8.5
}
