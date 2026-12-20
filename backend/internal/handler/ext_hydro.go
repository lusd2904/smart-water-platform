package handler

// ext_hydro.go 水利板块（T21）：模型、路由注册、建表与幂等造数、角色能力、水雨情推算模型。
// 接口实现见 ext_hydro_api.go。数据范围、角色级别、确定性伪随机等工具复用 ext_supply_common.go（sup* 前缀）。
//
// 角色能力（后端校验，前端按 /hydro/perm 控制按钮）：
//   防汛应急响应  区域级及以上在本级视角启动Ⅳ/Ⅲ级、升降级、解除；启动或调整Ⅱ/Ⅰ级须集团级；上级启动的响应下级不可调整
//   堤防险情      厂站级及以上上报 reported →(开始处置：厂站级) handling →(销号：区域级及以上) closed

import (
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/hydro")
		g.GET("/perm", h.hydPerm)
		g.GET("/rain/overview", h.hydRainOverview)
		g.GET("/rain/stations/:id/series", h.hydStationSeries)
		g.GET("/reservoir/overview", h.hydReservoirOverview)
		g.GET("/reservoir/reservoirs/:id/series", h.hydReservoirSeries)
		g.GET("/levee/overview", h.hydLeveeOverview)
		g.GET("/levee/levees/:id/series", h.hydLeveeSeries)
		g.GET("/levee/hazards", h.hydHazards)
		g.POST("/levee/hazards", mw.RequirePerm(h.DB, "workorder.create"), h.hydHazardCreate)
		g.PATCH("/levee/hazards/:id", mw.RequirePerm(h.DB, "workorder.create"), h.hydHazardUpdate)
		g.GET("/flood/overview", h.hydFloodOverview)
		g.POST("/flood/responses", mw.RequirePerm(h.DB, "workorder.approve"), h.hydFloodLaunch)
		g.PATCH("/flood/responses/:id", mw.RequirePerm(h.DB, "workorder.approve"), h.hydFloodUpdate)
		g.GET("/project/overview", h.hydProjectOverview)
		hydMigrate(h)
	})
}

// ---------------- 模型 ----------------

// HydStation 雨量站 / 水文站
type HydStation struct {
	model.Base
	SupOrgRef
	Code   string  `gorm:"size:32" json:"code"`
	Name   string  `gorm:"size:64" json:"name"`
	Kind   string  `gorm:"size:16" json:"kind"` // 雨量站|水文站
	Factor float64 `json:"factor"`              // 降雨空间系数
	Lng    float64 `json:"lng"`
	Lat    float64 `json:"lat"`
}

func (HydStation) TableName() string { return "hyd_stations" }

// HydReservoir 水库（特征水位 m，库容 万m³）
type HydReservoir struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Scale      string  `gorm:"size:16" json:"scale"` // 中型|小(1)型|小(2)型
	StationID  uint    `json:"stationId"`
	Area       float64 `json:"area"`     // 集雨面积 km²
	Capacity   float64 `json:"capacity"` // 正常蓄水位对应库容 万m³
	Dead       float64 `json:"dead"`
	BaseLv     float64 `json:"baseLv"` // 无雨时运行水位
	FloodLimit float64 `json:"floodLimit"`
	Normal     float64 `json:"normal"`
	Design     float64 `json:"design"`
	Check      float64 `json:"check"`
	Crest      float64 `json:"crest"`
	Rise       float64 `json:"rise"` // 单位有效雨量水位响应 m/mm
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
}

func (HydReservoir) TableName() string { return "hyd_reservoirs" }

// HydGate 闸站 / 排涝泵站
type HydGate struct {
	model.Base
	SupOrgRef
	Code      string  `gorm:"size:32" json:"code"`
	Name      string  `gorm:"size:64" json:"name"`
	Kind      string  `gorm:"size:16" json:"kind"` // 排涝泵站|节制闸
	River     string  `gorm:"size:32" json:"river"`
	Units     int     `json:"units"`   // 机组台数 / 闸孔数
	CapFlow   float64 `json:"capFlow"` // 设计流量 m³/s
	StationID uint    `json:"stationId"`
	InnerBase float64 `json:"innerBase"`             // 内河（闸上）常水位 m
	Target    float64 `json:"target"`                // 控制水位 m，超过即开机/开闸
	OuterBase float64 `json:"outerBase"`             // 外河（闸下）常水位 m
	Status    string  `gorm:"size:16" json:"status"` // normal|fault|maint
	Lng       float64 `json:"lng"`
	Lat       float64 `json:"lat"`
}

func (HydGate) TableName() string { return "hyd_gates" }

// HydLevee 堤防段（水位 m，吴淞高程）
type HydLevee struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	River      string  `gorm:"size:32" json:"river"`
	Grade      int     `json:"grade"` // 堤防级别
	LengthKm   float64 `json:"lengthKm"`
	StationID  uint    `json:"stationId"`
	BaseLv     float64 `json:"baseLv"` // 常水位
	Warn       float64 `json:"warn"`   // 警戒水位
	Guard      float64 `json:"guard"`  // 保证水位
	Crest      float64 `json:"crest"`  // 堤顶高程
	Rise       float64 `json:"rise"`
	RiskPoints int     `json:"riskPoints"`                // 险工险段
	LastPatrol string  `gorm:"size:10" json:"lastPatrol"` // 最近巡查日期
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
	Lng2       float64 `json:"lng2"`
	Lat2       float64 `json:"lat2"`
}

func (HydLevee) TableName() string { return "hyd_levees" }

// HydHazard 堤防险情
type HydHazard struct {
	model.Base
	SupOrgRef
	Code      string     `gorm:"size:32;uniqueIndex" json:"code"`
	LeveeID   uint       `gorm:"index" json:"leveeId"`
	LeveeName string     `gorm:"size:64" json:"leveeName"`
	Kind      string     `gorm:"size:16" json:"kind"`         // 渗水|管涌|裂缝|跌窝|滑坡|漫溢
	Location  string     `gorm:"size:64" json:"location"`     // 桩号
	Grade     string     `gorm:"size:8" json:"grade"`         // 一般|较大|重大
	Status    string     `gorm:"size:16;index" json:"status"` // reported|handling|closed
	Remark    string     `gorm:"size:255" json:"remark"`
	Reporter  string     `gorm:"size:64" json:"reporter"`
	Handler   string     `gorm:"size:64" json:"handler"`
	Closer    string     `gorm:"size:64" json:"closer"`
	LastBy    string     `gorm:"size:64" json:"lastBy"`
	LastAt    *time.Time `json:"lastAt"`
}

func (HydHazard) TableName() string { return "hyd_hazards" }

// HydResource 防汛队伍与物资
type HydResource struct {
	model.Base
	SupOrgRef
	Kind string  `gorm:"size:16" json:"kind"` // 抢险队伍|物资仓库|移动泵车
	Name string  `gorm:"size:64" json:"name"`
	Qty  float64 `json:"qty"`
	Unit string  `gorm:"size:8" json:"unit"`
	Lng  float64 `json:"lng"`
	Lat  float64 `json:"lat"`
}

func (HydResource) TableName() string { return "hyd_resources" }

// HydFloodResponse 防汛应急响应（org_path = 启动时的视角组织，覆盖其整个子树）
type HydFloodResponse struct {
	model.Base
	SupOrgRef
	Code     string     `gorm:"size:32;uniqueIndex" json:"code"`
	OrgName  string     `gorm:"size:128" json:"orgName"`
	Level    int        `json:"level"`                       // 4=Ⅳ级 … 1=Ⅰ级
	Status   string     `gorm:"size:16;index" json:"status"` // active|lifted
	Reason   string     `gorm:"size:255" json:"reason"`
	Launcher string     `gorm:"size:64" json:"launcher"`
	LaunchLv int        `json:"launchLv"` // 启动人角色级别：级别更低者不可调整
	LiftedBy string     `gorm:"size:64" json:"liftedBy"`
	LiftedAt *time.Time `json:"liftedAt"`
}

func (HydFloodResponse) TableName() string { return "hyd_flood_responses" }

// HydFloodLog 应急响应过程记录
type HydFloodLog struct {
	model.Base
	ResponseID uint   `gorm:"index" json:"responseId"`
	Action     string `gorm:"size:16" json:"action"` // launch|upgrade|downgrade|lift
	FromLv     int    `json:"fromLv"`
	ToLv       int    `json:"toLv"`
	By         string `gorm:"size:64" json:"by"`
	Reason     string `gorm:"size:255" json:"reason"`
}

func (HydFloodLog) TableName() string { return "hyd_flood_logs" }

// HydProject 水利工程运行管理台账
type HydProject struct {
	model.Base
	SupOrgRef
	Code          string  `gorm:"size:32" json:"code"`
	Name          string  `gorm:"size:64" json:"name"`
	Kind          string  `gorm:"size:16" json:"kind"` // 水库|水闸|泵站|堤防
	Grade         string  `gorm:"size:16" json:"grade"`
	BuiltYear     int     `json:"builtYear"`
	SafetyClass   int     `json:"safetyClass"`   // 安全鉴定 1 一类 2 二类 3 三类
	AppraisalYear int     `json:"appraisalYear"` // 最近安全鉴定年份
	InspectPlan   int     `json:"inspectPlan"`   // 本月计划巡检次数
	InspectDone   int     `json:"inspectDone"`
	Defects       int     `json:"defects"` // 未消缺陷
	Budget        float64 `json:"budget"`  // 年度维养经费 万元
	Used          float64 `json:"used"`
	Lng           float64 `json:"lng"`
	Lat           float64 `json:"lat"`
}

func (HydProject) TableName() string { return "hyd_projects" }

// ---------------- 角色能力 ----------------

var hydLvName = map[int]string{1: "Ⅰ级", 2: "Ⅱ级", 3: "Ⅲ级", 4: "Ⅳ级"}

// hydCaps 水利写操作能力
func hydCaps(h *H, c *gin.Context) map[string]bool {
	lv := supLevel(c)
	create, approve := supHasPerm(h, c, "workorder.create"), supHasPerm(h, c, "workorder.approve")
	plantLv := lv == supLvPlant || lv == supLvAdmin
	return map[string]bool{
		"floodLaunch": approve && lv >= supLvRegion,
		"floodHigh":   approve && lv >= supLvGroup,
		"floodLift":   approve && lv >= supLvRegion,
		"hazReport":   create && lv >= supLvPlant,
		"hazHandle":   create && plantLv,
		"hazClose":    approve && lv >= supLvRegion,
	}
}

func (h *H) hydPerm(c *gin.Context) {
	lv := supLevel(c)
	out := supPermBase(c, lv)
	out["caps"] = hydCaps(h, c)
	out["rules"] = []string{
		"防汛应急响应：区域级及以上在本级启动Ⅳ/Ⅲ级、升降级与解除；Ⅱ/Ⅰ级须集团级；上级启动的响应下级不可调整",
		"堤防险情：厂站级及以上上报，厂站级处置，区域级及以上销号",
		"数据范围：水利资产按当前视角 PlantIDs 与组织路径共同过滤；应急响应按授权厂站覆盖范围过滤；空厂站范围拒绝访问",
	}
	resp.OK(c, out)
}

var errHydConflict = errors.New("conflict")

// ---------------- 建表与造数 ----------------

func hydMigrate(h *H) {
	if err := h.DB.AutoMigrate(&HydStation{}, &HydReservoir{}, &HydGate{}, &HydLevee{}, &HydHazard{}, &HydResource{},
		&HydFloodResponse{}, &HydFloodLog{}, &HydProject{}); err != nil {
		log.Printf("[hydro] automigrate: %v", err)
		return
	}
	if !h.DemoSeedEnabled() {
		return
	}
	var n int64
	h.DB.Model(&HydStation{}).Count(&n)
	if n > 0 {
		return
	}
	units := h.supUnits()
	if len(units) == 0 {
		return
	}
	t0 := time.Now()
	if err := h.DB.Transaction(func(tx *gorm.DB) error { return hydSeed(tx, units) }); err != nil {
		log.Printf("[hydro] seed: %v", err)
		return
	}
	log.Printf("[hydro] demo data for %d units (%s)", len(units), time.Since(t0).Round(time.Millisecond))
}

var (
	hydPlaces   = []string{"东山", "西山", "光福", "木渎", "胥口", "临湖", "甪直", "车坊", "唯亭", "胜浦", "斜塘", "娄葑", "浒关", "通安", "东桥", "黄埭"}
	hydResNames = []string{"上山", "横山", "灵岩", "穹窿山", "七子山", "尧峰", "渔洋山", "阳山", "大阳山", "花山", "天平", "玉屏"}
	hydRivers   = []string{"京杭运河", "胥江", "娄江", "吴淞江", "元和塘", "外塘河", "西塘河", "青秋浦", "斜港", "澄湖", "独墅湖", "金鸡湖"}
	hydHazKinds = []string{"渗水", "管涌", "裂缝", "跌窝", "滑坡", "漫溢"}
	hydGrades   = []string{"一般", "较大", "重大"}
)

func hydSeed(tx *gorm.DB, units []supUnit) error {
	r := rand.New(rand.NewSource(20261210))
	now := time.Now()
	jit := func(v, d float64) float64 { return supR(v+(r.Float64()*2-1)*d, 5) }
	addProj := func(ref SupOrgRef, code, name, kind, grade string, lng, lat float64) error {
		safety := 1
		if x := r.Float64(); x < 0.08 {
			safety = 3
		} else if x < 0.3 {
			safety = 2
		}
		plan := 4 + r.Intn(9)
		budget := 20 + r.Float64()*180
		p := HydProject{SupOrgRef: ref, Code: "GC-" + code, Name: name, Kind: kind, Grade: grade, BuiltYear: 1958 + r.Intn(60), SafetyClass: safety,
			AppraisalYear: now.Year() - r.Intn(13), InspectPlan: plan, InspectDone: plan - r.Intn(4), Defects: r.Intn(5),
			Budget: supR(budget, 1), Used: supR(budget*(0.35+r.Float64()*0.6), 1), Lng: lng, Lat: lat}
		return tx.Create(&p).Error
	}
	hz := 0
	for _, u := range units {
		ref := SupOrgRef{PlantID: u.PlantID, OrgPath: u.Path}
		// 本单元是否已有「已上报」险情；没有则在堤防循环后补一条（不消耗随机数），保证厂站视角有可处置的险情
		uRep, uLevee := false, (*HydLevee)(nil)
		// 雨量 / 水文站：每单元 4 个
		var sts []HydStation
		for k, kind := range []string{"雨量站", "雨量站", "水文站", "雨量站"} {
			s := HydStation{SupOrgRef: ref, Code: fmt.Sprintf("ST-%s-%02d", u.Code, k+1), Name: hydPlaces[(u.Idx*4+k)%len(hydPlaces)] + kind, Kind: kind,
				Factor: supR(0.7+r.Float64()*0.7, 2), Lng: jit(u.Lng, 0.08), Lat: jit(u.Lat, 0.06)}
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
			sts = append(sts, s)
		}
		pick := func() uint { return sts[r.Intn(len(sts))].ID }
		// 水库：每单元 1–2 座
		for k := 0; k < 1+(u.Idx+1)%2; k++ {
			scale := []string{"小(1)型", "中型", "小(2)型"}[(u.Idx+k)%3]
			capv := map[string]float64{"中型": 1200 + r.Float64()*2800, "小(1)型": 150 + r.Float64()*700, "小(2)型": 20 + r.Float64()*70}[scale]
			base := 12 + r.Float64()*30
			fl := base + 0.5 + r.Float64()*0.8
			nl := fl + 0.6 + r.Float64()*0.6
			ds := nl + 1.2 + r.Float64()*0.8
			ck := ds + 0.6 + r.Float64()*0.5
			res := HydReservoir{SupOrgRef: ref, Code: fmt.Sprintf("SK-%s-%02d", u.Code, k+1), Name: hydResNames[(u.Idx*2+k)%len(hydResNames)] + "水库", Scale: scale,
				StationID: pick(), Area: supR(3+capv/60+r.Float64()*8, 1), Capacity: supR(capv, 0), Dead: supR(base-4-r.Float64()*3, 2), BaseLv: supR(base, 2),
				FloodLimit: supR(fl, 2), Normal: supR(nl, 2), Design: supR(ds, 2), Check: supR(ck, 2), Crest: supR(ck+1+r.Float64()*0.6, 2),
				Rise: supR(0.018+r.Float64()*0.014, 4), Lng: jit(u.Lng, 0.1), Lat: jit(u.Lat, 0.07)}
			if err := tx.Create(&res).Error; err != nil {
				return err
			}
			if err := addProj(ref, res.Code, res.Name, "水库", scale, res.Lng, res.Lat); err != nil {
				return err
			}
		}
		// 闸站 / 泵站：每单元 2 座
		for k, kind := range []string{"排涝泵站", "节制闸"} {
			n := 3 + r.Intn(4)
			capf := float64(n) * (2 + r.Float64()*3)
			if kind == "节制闸" {
				capf = 30 + r.Float64()*90
			}
			ib := 2.7 + r.Float64()*0.3
			st := "normal"
			if (u.Idx+k)%7 == 3 {
				st = "fault"
			} else if (u.Idx+k)%9 == 5 {
				st = "maint"
			}
			g := HydGate{SupOrgRef: ref, Code: fmt.Sprintf("ZB-%s-%02d", u.Code, k+1), Name: hydPlaces[(u.Idx*4+k+2)%len(hydPlaces)] + kind, Kind: kind,
				River: hydRivers[(u.Idx*2+k)%len(hydRivers)], Units: n, CapFlow: supR(capf, 1), StationID: pick(), InnerBase: supR(ib, 2),
				Target: supR(ib+0.22+r.Float64()*0.15, 2), OuterBase: supR(2.9+r.Float64()*0.4, 2), Status: st, Lng: jit(u.Lng, 0.06), Lat: jit(u.Lat, 0.05)}
			if err := tx.Create(&g).Error; err != nil {
				return err
			}
			pk, grade := "水闸", "中型"
			if kind == "排涝泵站" {
				pk = "泵站"
			}
			if g.CapFlow < 20 {
				grade = "小型"
			}
			if err := addProj(ref, g.Code, g.Name, pk, grade, g.Lng, g.Lat); err != nil {
				return err
			}
		}
		// 堤防：每单元 2 段，部分有历史险情
		for k := 0; k < 2; k++ {
			lk := 3 + r.Float64()*15
			base := 2.9 + r.Float64()*0.4
			warn := base + 0.35 + r.Float64()*0.5
			guard := warn + 0.45 + r.Float64()*0.3
			ang := r.Float64() * math.Pi
			lng, lat := jit(u.Lng, 0.07), jit(u.Lat, 0.05)
			d := lk / 111 * 0.8
			river := hydRivers[(u.Idx*2+k+5)%len(hydRivers)]
			lv := HydLevee{SupOrgRef: ref, Code: fmt.Sprintf("DF-%s-%02d", u.Code, k+1), Name: river + u.Short + "段堤防", River: river, Grade: 2 + r.Intn(3),
				LengthKm: supR(lk, 1), StationID: pick(), BaseLv: supR(base, 2), Warn: supR(warn, 2), Guard: supR(guard, 2), Crest: supR(guard+1+r.Float64()*0.6, 2),
				Rise: supR(0.005+r.Float64()*0.006, 4), RiskPoints: r.Intn(5), LastPatrol: now.AddDate(0, 0, -r.Intn(12)).Format("2006-01-02"),
				Lng: lng, Lat: lat, Lng2: supR(lng+d*math.Cos(ang), 5), Lat2: supR(lat+d*math.Sin(ang)*0.8, 5)}
			if err := tx.Create(&lv).Error; err != nil {
				return err
			}
			if uLevee == nil {
				l := lv
				uLevee = &l
			}
			if err := addProj(ref, lv.Code, lv.Name, "堤防", fmt.Sprintf("%d级", lv.Grade), lv.Lng, lv.Lat); err != nil {
				return err
			}
			if r.Float64() < 0.6 {
				hz++
				at := now.AddDate(0, 0, -1-r.Intn(40)).Add(-time.Duration(r.Intn(20)) * time.Hour)
				st := []string{"closed", "closed", "handling", "reported"}[r.Intn(4)]
				if st == "reported" {
					uRep = true
				}
				staff := supStaff[r.Intn(len(supStaff))]
				o := HydHazard{SupOrgRef: ref, Code: fmt.Sprintf("XQ%s%03d", at.Format("060102"), hz), LeveeID: lv.ID, LeveeName: lv.Name,
					Kind: hydHazKinds[r.Intn(4)], Location: fmt.Sprintf("K%d+%03d", r.Intn(int(lk)+1), r.Intn(1000)), Grade: hydGrades[r.Intn(2)],
					Status: st, Remark: "巡堤查险发现", Reporter: staff, LastBy: staff, LastAt: &at}
				if st != "reported" {
					o.Handler = supStaff[(r.Intn(len(supStaff)))]
				}
				if st == "closed" {
					o.Closer = supStaff[0]
				}
				o.CreatedAt = at
				if err := tx.Create(&o).Error; err != nil {
					return err
				}
			}
		}
		if !uRep && uLevee != nil {
			hz++
			at := now.Add(-time.Duration(3+u.Idx%5) * time.Hour)
			staff := supStaff[u.Idx%len(supStaff)]
			o := HydHazard{SupOrgRef: ref, Code: fmt.Sprintf("XQ%s%03d", at.Format("060102"), hz), LeveeID: uLevee.ID, LeveeName: uLevee.Name,
				Kind: hydHazKinds[u.Idx%4], Location: fmt.Sprintf("K%d+%03d", u.Idx%3, (u.Idx*137+60)%1000), Grade: hydGrades[0],
				Status: "reported", Remark: "汛期巡堤新发现，待厂站处置", Reporter: staff, LastBy: staff, LastAt: &at}
			o.CreatedAt = at
			if err := tx.Create(&o).Error; err != nil {
				return err
			}
		}
		// 防汛队伍与物资
		for _, x := range []HydResource{
			{Kind: "抢险队伍", Name: u.Short + "防汛抢险队", Qty: float64(20 + r.Intn(40)), Unit: "人"},
			{Kind: "物资仓库", Name: u.Short + "防汛物资仓库", Qty: supR(0.8+r.Float64()*2.7, 1), Unit: "万件"},
			{Kind: "移动泵车", Name: u.Short + "移动排涝泵车", Qty: float64(2 + r.Intn(5)), Unit: "台"},
		} {
			x.SupOrgRef, x.Lng, x.Lat = ref, jit(u.Lng, 0.04), jit(u.Lat, 0.03)
			if err := tx.Create(&x).Error; err != nil {
				return err
			}
		}
	}
	// 历史应急响应：集团Ⅳ级、首个区域Ⅳ→Ⅲ级，均已解除（今年主汛期）
	seg := strings.Split(strings.Trim(units[0].Path, "/"), "/")
	var paths []string
	if len(seg) >= 1 {
		paths = append(paths, "/"+seg[0]+"/")
	}
	if len(seg) >= 3 {
		paths = append(paths, "/"+seg[0]+"/"+seg[1]+"/")
	}
	for i, p := range paths {
		var o model.Org
		if tx.Where("path = ?", p).Limit(1).Find(&o); o.ID == 0 {
			continue
		}
		start := now.AddDate(0, -5+i, -3*i).Truncate(time.Hour)
		lift := start.Add(time.Duration(30+20*i) * time.Hour)
		by := supStaff[i]
		fr := HydFloodResponse{SupOrgRef: SupOrgRef{OrgPath: p}, Code: fmt.Sprintf("FX%s%02d", start.Format("060102"), i+1), OrgName: o.Name, Level: 4 - i,
			Status: "lifted", Reason: "梅雨期强降雨，太湖水位超警戒", Launcher: by, LaunchLv: []int{supLvGroup, supLvRegion}[i], LiftedBy: by, LiftedAt: &lift}
		fr.CreatedAt = start
		if err := tx.Create(&fr).Error; err != nil {
			return err
		}
		logs := []HydFloodLog{{ResponseID: fr.ID, Action: "launch", ToLv: 4, By: by, Reason: fr.Reason}}
		logs[0].CreatedAt = start
		if i == 1 {
			up := HydFloodLog{ResponseID: fr.ID, Action: "upgrade", FromLv: 4, ToLv: 3, By: by, Reason: "内河水位持续上涨"}
			up.CreatedAt = start.Add(8 * time.Hour)
			logs = append(logs, up)
		}
		end := HydFloodLog{ResponseID: fr.ID, Action: "lift", FromLv: fr.Level, By: by, Reason: "降雨结束，水位回落至警戒以下"}
		end.CreatedAt = lift
		logs = append(logs, end)
		if err := tx.Create(&logs).Error; err != nil {
			return err
		}
	}
	return nil
}

// ---------------- 水雨情推算模型（确定性演示算法） ----------------

// hydRainAt 站点逐时雨量 mm：每 3 天一场单峰型降雨（峰值、峰现时间、历时按日确定性生成，站点按空间系数缩放），
// 其余时段为零星小雨。t 为未来时刻时即作为数值预报使用。
func hydRainAt(st HydStation, t time.Time) float64 {
	t = t.Truncate(time.Hour)
	hi, day := uint64(supHourIdx(t)), supDayIdx(t)
	v := 0.0
	if day%3 == 0 {
		d := uint64(day)
		peak := 2.5 + 6*supU01(d, 11)
		ph := 8 + 8*supU01(d, 12)
		sig := 3 + 2*supU01(d, 13)
		x := float64(t.Hour()) - ph
		f := st.Factor * (0.75 + 0.5*supU01(uint64(st.ID)*7+1, d))
		v = peak * f * math.Exp(-x*x/(2*sig*sig)) * (0.7 + 0.6*supU01(uint64(st.ID)*13+2, hi))
	} else if supU01(uint64(st.ID)+31, hi) < 0.12 {
		v = 0.5 * supU01(uint64(st.ID)+37, hi)
	}
	if v < 0.1 {
		return 0
	}
	return supR(v, 1)
}

// hydWet 前期有效雨量：近 n 小时雨量按 decay 逐时衰减加权
func hydWet(st HydStation, t time.Time, n int, decay float64) float64 {
	s, w := 0.0, 1.0
	for i := 0; i < n; i++ {
		s += hydRainAt(st, t.Add(-time.Duration(i)*time.Hour)) * w
		w *= decay
	}
	return s
}

// hydRainStandard 降雨等级来源。小于 0.1 mm 按本系统记为无雨。
const hydRainStandard = "GB/T 28592-2012"

// hydRainClass24 24 h 降水量等级（GB/T 28592-2012）。
func hydRainClass24(v float64) string {
	switch {
	case v < 0.1:
		return "无雨"
	case v < 10:
		return "小雨"
	case v < 25:
		return "中雨"
	case v < 50:
		return "大雨"
	case v < 100:
		return "暴雨"
	case v < 250:
		return "大暴雨"
	}
	return "特大暴雨"
}

// hydRainClass12 12 h 降水量等级（GB/T 28592-2012）。
func hydRainClass12(v float64) string {
	switch {
	case v < 0.1:
		return "无雨"
	case v < 5:
		return "小雨"
	case v < 15:
		return "中雨"
	case v < 30:
		return "大雨"
	case v < 70:
		return "暴雨"
	case v < 140:
		return "大暴雨"
	}
	return "特大暴雨"
}

// hydRainClass 保持原调用语义：按 24 h 等级划分。
func hydRainClass(v float64) string { return hydRainClass24(v) }

var hydRainClasses = []string{"无雨", "小雨", "中雨", "大雨", "暴雨", "大暴雨", "特大暴雨"}

// hydRainColor 与前端 HYD_RAIN 一致，供接口直接返回着色。
var hydRainColor = map[string]string{
	"无雨":   "#5b7a99",
	"小雨":   "#34d399",
	"中雨":   "#38bdf8",
	"大雨":   "#60a5fa",
	"暴雨":   "#a78bfa",
	"大暴雨":  "#f87171",
	"特大暴雨": "#b91c1c",
}

func hydRainColorOf(class string) string {
	if c, ok := hydRainColor[class]; ok {
		return c
	}
	return hydRainColor["无雨"]
}

// hydResAt 水库：水位 m、入库/出库流量 m³/s、蓄水量 万m³。超汛限部分按 45% 泄洪削减。
func hydResAt(r HydReservoir, st HydStation, t time.Time) (level, inflow, outflow, storage float64) {
	raw := r.BaseLv + r.Rise*hydWet(st, t, 96, 0.975) + 0.01*supNoise(uint64(r.ID)+501, uint64(supHourIdx(t)))
	level = raw
	if raw > r.FloodLimit {
		level = r.FloodLimit + (raw-r.FloodLimit)*0.55
	}
	inflow = r.Area*0.01 + 0.278*0.6*r.Area*hydWet(st, t, 6, 0.7)/3
	outflow = r.Area * 0.008
	if level > r.FloodLimit {
		outflow += (level - r.FloodLimit) * r.Area * 1.2
	}
	ratio := (level - r.Dead) / math.Max(r.Normal-r.Dead, 0.1)
	storage = r.Capacity * math.Max(0, math.Min(1.4, ratio))
	return supR(level, 2), supR(inflow, 1), supR(outflow, 1), supR(storage, 0)
}

// hydGateAt 闸站：内/外河水位 m、开机台数或开孔数、过闸（抽排）流量 m³/s
func hydGateAt(g HydGate, st HydStation, t time.Time) (inner, outer float64, on int, flow float64) {
	inner = g.InnerBase + 0.018*hydWet(st, t, 24, 0.88)
	outer = g.OuterBase + 0.012*hydWet(st, t, 48, 0.94)
	avail := g.Units
	switch g.Status {
	case "fault":
		avail = 0
	case "maint":
		avail = g.Units - 1
	}
	if inner > g.Target && avail > 0 {
		on = int(math.Ceil(float64(g.Units) * math.Min(1, (inner-g.Target)/0.35)))
		if on > avail {
			on = avail
		}
		flow = g.CapFlow * float64(on) / float64(g.Units)
	}
	return supR(inner, 2), supR(outer, 2), on, supR(flow, 1)
}

// hydLeveeAt 堤防段河湖水位 m
func hydLeveeAt(l HydLevee, st HydStation, t time.Time) float64 {
	return supR(l.BaseLv+l.Rise*hydWet(st, t, 96, 0.97)+0.01*supNoise(uint64(l.ID)+701, uint64(supHourIdx(t))), 2)
}

// hydSuggest 汛情综合研判：返回建议响应级别（0 为不启动）与依据
func hydSuggest(f24Max, h24Max float64, overLimit, overWarn, overGuard int) int {
	n := overLimit + overWarn
	switch {
	case f24Max >= 100 || overGuard >= 2:
		return 1
	case (f24Max >= 50 && n >= 3) || overGuard >= 1:
		return 2
	case f24Max >= 50 || n >= 2:
		return 3
	case f24Max >= 25 || n >= 1 || h24Max >= 50:
		return 4
	}
	return 0
}

var hydLvAction = map[int]string{
	0: "常规巡查值守，队伍与物资按汛期标准备勤",
	1: "全员 24h 值守，转移低洼区群众，水库按设计调度泄洪，抢险队伍全部前置",
	2: "防指领导坐镇指挥，抢险队伍前置待命，水库预泄、排涝泵站满负荷预降",
	3: "加密会商与巡堤查险，抢险队伍集结待命，排涝泵站预降内河水位",
	4: "值班人员到岗，加密雨水情监视与巡堤频次，水库预泄至汛限水位以下",
}

func hydIn(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
