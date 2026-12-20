package handler

// ext_supply.go 供水板块（T20）：模型、路由注册、建表与幂等造数、角色能力。
// 接口实现见 ext_supply_api.go。所有业务对象带 org_path，按授权 PlantIDs 过滤（见 ext_supply_common.go）。
//
// 角色能力（后端校验，前端按 /supply/perm 控制按钮）：
//   漏损工单  pending →(确认/驳回：厂站级及以上) confirmed →(开始抢修：厂站级) repairing →(修复完成：厂站级) done →(核销：区域级及以上，同步扣减 DMA 漏失流量) closed
//   调度指令  区域级及以上起草 → 集团级审核下发/驳回 → 厂站级执行 → 完成

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/supply")
		g.GET("/perm", h.supPerm)
		g.GET("/overview", h.supOverview)
		g.GET("/source/overview", h.supSourceOverview)
		g.GET("/source/plants/:id/series", h.supPlantSeries)
		g.GET("/leak/overview", h.supLeakOverview)
		g.GET("/leak/dmas/:id", h.supDmaDetail)
		g.GET("/leak/orders", h.supLeakOrders)
		g.POST("/leak/orders", mw.RequirePerm(h.DB, "workorder.create"), h.supLeakCreate)
		g.PATCH("/leak/orders/:id", mw.RequirePerm(h.DB, "workorder.create"), h.supLeakUpdate)
		g.GET("/secondary/overview", h.supSecondaryOverview)
		g.GET("/secondary/pumphouses/:id/series", h.supPumphouseSeries)
		g.GET("/quality/overview", h.supQualityOverview)
		g.GET("/quality/points/:id/series", h.supQualitySeries)
		g.GET("/dispatch/overview", h.supDispatchOverview)
		g.GET("/dispatch/orders", h.supDispatchOrders)
		g.POST("/dispatch/orders", mw.RequirePerm(h.DB, "workorder.create"), h.supDispatchCreate)
		g.PATCH("/dispatch/orders/:id", mw.RequirePerm(h.DB, "workorder.create"), h.supDispatchUpdate)
		supMigrate(h)
	})
}

// ---------------- 模型 ----------------

// SupSource 水源地
type SupSource struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Kind       string  `gorm:"size:16" json:"kind"` // 湖库|河道|应急备用
	Capacity   float64 `json:"capacity"`            // 取水规模 万m³/d
	Level      float64 `json:"level"`               // 基准水位 m
	LowLevel   float64 `json:"lowLevel"`            // 取水口最低运行水位 m
	WaterClass int     `json:"waterClass"`          // 地表水环境质量类别
	NH3        float64 `json:"nh3"`                 // 氨氮 mg/L
	CODMn      float64 `json:"codMn"`               // 高锰酸盐指数 mg/L
	Algae      float64 `json:"algae"`               // 藻密度 万个/L
	ProtectKm2 float64 `json:"protectKm2"`          // 一级保护区面积
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
}

func (SupSource) TableName() string { return "sup_sources" }

// SupPlant 供水水厂
type SupPlant struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	SourceID   uint    `json:"sourceId"`
	SourceName string  `gorm:"size:64" json:"sourceName"`
	Capacity   float64 `json:"capacity"` // 设计规模 万m³/d
	Process    string  `gorm:"size:128" json:"process"`
	OutTurb    float64 `json:"outTurb"`  // 出厂浊度基准 NTU
	OutCl      float64 `json:"outCl"`    // 出厂余氯基准 mg/L
	OutPH      float64 `json:"outPh"`    // 出厂 pH
	OutPress   float64 `json:"outPress"` // 出厂压力设定 MPa
	TankM3     float64 `json:"tankM3"`   // 清水池容积
	Pumps      int     `json:"pumps"`    // 送水泵台数
	PumpsOn    int     `json:"pumpsOn"`  // 运行台数
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
}

func (SupPlant) TableName() string { return "sup_plants" }

// SupDma DMA 计量分区（日售水基数、漏失流量等为模型参数，时序由此推算）
type SupDma struct {
	model.Base
	SupOrgRef
	Code     string  `gorm:"size:32" json:"code"`
	Name     string  `gorm:"size:64" json:"name"`
	Grade    int     `json:"grade"` // 分区级别 2/3
	SupPlant uint    `json:"supPlantId"`
	Users    int     `json:"users"`
	PipeKm   float64 `json:"pipeKm"`
	Legit    float64 `json:"legit"`    // 合法用水基数 m³/d
	Leak     float64 `json:"leak"`     // 漏失流量 m³/h（漏损工单核销后扣减）
	Apparent float64 `json:"apparent"` // 表观漏损率（计量误差等）
	Press    float64 `json:"press"`    // 平均服务压力 MPa
	Lng      float64 `json:"lng"`
	Lat      float64 `json:"lat"`
}

func (SupDma) TableName() string { return "sup_dmas" }

// SupLeakOrder 漏损工单
type SupLeakOrder struct {
	model.Base
	SupOrgRef
	Code     string     `gorm:"size:32;uniqueIndex" json:"code"`
	DmaID    uint       `gorm:"index" json:"dmaId"`
	DmaName  string     `gorm:"size:64" json:"dmaName"`
	Location string     `gorm:"size:128" json:"location"`
	Kind     string     `gorm:"size:16" json:"kind"`   // 明漏|暗漏|爆管|表计异常
	Loss     float64    `json:"loss"`                  // 估算漏失 m³/h
	Source   string     `gorm:"size:16" json:"source"` // 夜间流量分析|听漏|巡检|热线
	Status   string     `gorm:"size:16;index" json:"status"`
	Finder   string     `gorm:"size:64" json:"finder"`
	Handler  string     `gorm:"size:64" json:"handler"`
	Remark   string     `gorm:"size:500" json:"remark"`
	LastBy   string     `gorm:"size:64" json:"lastBy"`
	LastAt   *time.Time `json:"lastAt"`
}

func (SupLeakOrder) TableName() string { return "sup_leak_orders" }

// SupPumphouse 二次供水泵房
type SupPumphouse struct {
	model.Base
	SupOrgRef
	Code       string  `gorm:"size:32" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Mode       string  `gorm:"size:16" json:"mode"` // 变频|叠压|水箱+变频
	Households int     `json:"households"`
	Status     string  `gorm:"size:16" json:"status"` // running|standby|fault|offline
	InP        float64 `json:"inP"`                   // 进水压力 MPa
	SetP       float64 `json:"setP"`                  // 出水设定压力 MPa
	Tank       float64 `json:"tank"`                  // 水箱液位基准 %
	Cl         float64 `json:"cl"`                    // 余氯基准 mg/L
	Turb       float64 `json:"turb"`
	LastClean  string  `gorm:"size:10" json:"lastClean"` // 上次水箱清洗日期
	Door       string  `gorm:"size:8" json:"door"`       // closed|open
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
}

func (SupPumphouse) TableName() string { return "sup_pumphouses" }

// SupQualityPoint 水质监测点（出厂/管网/末梢）
type SupQualityPoint struct {
	model.Base
	SupOrgRef
	Code string  `gorm:"size:32" json:"code"`
	Name string  `gorm:"size:64" json:"name"`
	Kind string  `gorm:"size:16" json:"kind"` // factory|network|tap
	Cl   float64 `json:"cl"`                  // 余氯基准
	Turb float64 `json:"turb"`
	PH   float64 `json:"ph"`
	Lng  float64 `json:"lng"`
	Lat  float64 `json:"lat"`
}

func (SupQualityPoint) TableName() string { return "sup_quality_points" }

// SupDispatchOrder 供水调度指令
type SupDispatchOrder struct {
	model.Base
	SupOrgRef
	Code       string `gorm:"size:32;uniqueIndex" json:"code"`
	TargetType string `gorm:"size:16" json:"targetType"` // plant|pumphouse
	TargetID   uint   `json:"targetId"`
	TargetName string `gorm:"size:64" json:"targetName"`
	Command    string `gorm:"size:255" json:"command"`
	Reason     string `gorm:"size:255" json:"reason"`
	Issuer     string `gorm:"size:64" json:"issuer"`
	Approver   string `gorm:"size:64" json:"approver"`
	Executor   string `gorm:"size:64" json:"executor"`
	Status     string `gorm:"size:16;index" json:"status"` // draft|issued|executing|done|rejected
	FromAI     bool   `json:"fromAi"`
}

func (SupDispatchOrder) TableName() string { return "sup_dispatch_orders" }

// ---------------- 角色能力 ----------------

// supCaps 供水写操作能力
func supCaps(h *H, c *gin.Context) map[string]bool {
	lv := supLevel(c)
	create, approve, ctrl := supHasPerm(h, c, "workorder.create"), supHasPerm(h, c, "workorder.approve"), supHasPerm(h, c, "control.issue")
	plantLv := lv == supLvPlant || lv == supLvAdmin
	return map[string]bool{
		"leakCreate":  create && lv >= supLvPlant,
		"leakConfirm": create && lv >= supLvPlant,
		"leakRepair":  create && plantLv,
		"leakVerify":  approve && lv >= supLvRegion,
		"dispCreate":  create && lv >= supLvRegion,
		"dispIssue":   approve && lv >= supLvGroup,
		"dispExec":    ctrl && plantLv,
	}
}

func (h *H) supPerm(c *gin.Context) {
	lv := supLevel(c)
	out := supPermBase(c, lv)
	out["caps"] = supCaps(h, c)
	out["rules"] = []string{
		"漏损工单：厂站级及以上确认/驳回，厂站级抢修与完工，区域级及以上核销（核销同步扣减 DMA 漏失流量）",
		"调度指令：区域级及以上起草，集团级审核下发，厂站级执行",
		"数据范围：按当前视角组织路径过滤，集团看全部、区域看本区域、厂站看本厂",
	}
	resp.OK(c, out)
}

// ---------------- 建表与造数 ----------------

func supMigrate(h *H) {
	if err := h.DB.AutoMigrate(&SupSource{}, &SupPlant{}, &SupDma{}, &SupLeakOrder{}, &SupPumphouse{}, &SupQualityPoint{}, &SupDispatchOrder{}); err != nil {
		log.Printf("[supply] automigrate: %v", err)
		return
	}
	if !h.DemoSeedEnabled() {
		return
	}
	var n int64
	h.DB.Model(&SupPlant{}).Count(&n)
	if n > 0 {
		return
	}
	units := h.supUnits()
	if len(units) == 0 {
		return
	}
	t0 := time.Now()
	if err := h.DB.Transaction(func(tx *gorm.DB) error { return supSeed(tx, units) }); err != nil {
		log.Printf("[supply] seed: %v", err)
		return
	}
	log.Printf("[supply] demo data for %d units (%s)", len(units), time.Since(t0).Round(time.Millisecond))
}

var (
	supSrcNames  = []string{"阳澄湖西湖区水源地", "阳澄湖中湖区水源地", "太湖金墅港水源地", "独墅湖备用水源地", "太湖浦庄水源地", "太湖渔洋山水源地", "太浦河水源地", "太湖镇湖水源地"}
	supProcesses = []string{"常规处理+臭氧活性炭", "常规处理+臭氧活性炭+超滤", "预臭氧+常规+深度处理", "超滤+纳滤双膜"}
	supDmaNames  = []string{"老城", "新城", "滨湖", "产业园", "高铁新城", "大学城", "科技园", "商贸区"}
	supRoads     = []string{"人民路", "干将路", "星湖街", "现代大道", "东环路", "苏州大道", "长江路", "运河路", "友新路", "独墅湖大道", "金枫路", "吴中大道"}
	supComm1     = []string{"锦绣", "星海", "翰林", "湖畔", "东方", "天域", "海德", "枫桥", "水岸", "金色", "嘉园", "东港"}
	supComm2     = []string{"花园", "苑", "家园", "名邸", "新村", "公寓"}
	supStaff     = []string{"王建华", "李明", "张磊", "陈伟", "刘洋", "周强", "吴斌", "徐涛"}
)

func supSeed(tx *gorm.DB, units []supUnit) error {
	r := rand.New(rand.NewSource(20261209))
	now := time.Now()
	jit := func(v, d float64) float64 { return v + (r.Float64()*2-1)*d }
	for _, u := range units {
		ref := SupOrgRef{PlantID: u.PlantID, OrgPath: u.Path}
		// 水源地：每单元 1 个，部分单元另有应急备用
		src := SupSource{SupOrgRef: ref, Code: fmt.Sprintf("SY-%s-01", u.Code), Name: supSrcNames[u.Idx%len(supSrcNames)], Kind: []string{"湖库", "湖库", "河道"}[u.Idx%3],
			Capacity: supR(20+r.Float64()*40, 0), Level: supR(3.0+r.Float64()*0.6, 2), LowLevel: 2.2, WaterClass: 2 + r.Intn(2),
			NH3: supR(0.08+r.Float64()*0.35, 2), CODMn: supR(2.6+r.Float64()*2.2, 1), Algae: supR(200+r.Float64()*1800, 0), ProtectKm2: supR(2+r.Float64()*8, 1),
			Lng: supR(jit(u.Lng, 0.06), 5), Lat: supR(jit(u.Lat, 0.05), 5)}
		if err := tx.Create(&src).Error; err != nil {
			return err
		}
		if u.Idx%3 == 0 {
			bak := SupSource{SupOrgRef: ref, Code: fmt.Sprintf("SY-%s-02", u.Code), Name: u.Short + "应急备用水源地", Kind: "应急备用", Capacity: supR(5+r.Float64()*8, 0),
				Level: supR(2.8+r.Float64()*0.5, 2), LowLevel: 2.0, WaterClass: 3, NH3: supR(0.2+r.Float64()*0.4, 2), CODMn: supR(3.5+r.Float64()*2, 1),
				Algae: supR(600+r.Float64()*2400, 0), ProtectKm2: supR(1+r.Float64()*3, 1), Lng: supR(jit(u.Lng, 0.05), 5), Lat: supR(jit(u.Lat, 0.05), 5)}
			if err := tx.Create(&bak).Error; err != nil {
				return err
			}
		}
		// 水厂
		cap := supR(15+r.Float64()*30, 0)
		pumps := 4 + r.Intn(3)
		pl := SupPlant{SupOrgRef: ref, Code: fmt.Sprintf("SC-%s", u.Code), Name: u.Short + "水厂", SourceID: src.ID, SourceName: src.Name, Capacity: cap,
			Process: supProcesses[r.Intn(len(supProcesses))], OutTurb: supR(0.08+r.Float64()*0.15, 2), OutCl: supR(0.55+r.Float64()*0.3, 2), OutPH: supR(7.2+r.Float64()*0.5, 2),
			OutPress: supR(0.38+r.Float64()*0.06, 3), TankM3: supR(cap*1e4*0.12, -2), Pumps: pumps, PumpsOn: pumps - 1 - r.Intn(2),
			Lng: supR(jit(u.Lng, 0.02), 5), Lat: supR(jit(u.Lat, 0.02), 5)}
		if err := tx.Create(&pl).Error; err != nil {
			return err
		}
		// DMA 分区：合法用水基数之和约为水厂规模的 75%
		nd := 4 + r.Intn(3)
		var dmas []SupDma
		for k := 0; k < nd; k++ {
			base := cap * 1e4 * 0.75 / float64(nd) * (0.7 + r.Float64()*0.6)
			leakRate := 0.04 + r.Float64()*0.1
			if r.Float64() < 0.3 {
				leakRate += 0.08 + r.Float64()*0.08 // 少数高漏损分区
			}
			d := SupDma{SupOrgRef: ref, Code: fmt.Sprintf("DMA-%s-%02d", u.Code, k+1), Name: u.Short + "·" + supDmaNames[(u.Idx+k)%len(supDmaNames)],
				Grade: 2 + k%2, SupPlant: pl.ID, Users: int(base / 0.9), PipeKm: supR(base/400*(0.8+r.Float64()*0.4), 1),
				Legit: supR(base, 0), Leak: supR(base/24*leakRate, 1), Apparent: supR(0.015+r.Float64()*0.025, 3), Press: supR(0.27+r.Float64()*0.12, 3),
				Lng: supR(jit(u.Lng, 0.045), 5), Lat: supR(jit(u.Lat, 0.035), 5)}
			dmas = append(dmas, d)
		}
		if err := tx.Create(&dmas).Error; err != nil {
			return err
		}
		// 漏损工单：漏失最大的 3 个分区，状态覆盖完整流程
		idx := make([]int, len(dmas))
		for i := range idx {
			idx[i] = i
		}
		for i := 0; i < len(idx); i++ {
			for j := i + 1; j < len(idx); j++ {
				if dmas[idx[j]].Leak > dmas[idx[i]].Leak {
					idx[i], idx[j] = idx[j], idx[i]
				}
			}
		}
		sts := []string{"pending", "confirmed", "repairing", "done", "closed", "pending"}
		kinds := []string{"暗漏", "明漏", "暗漏", "爆管", "表计异常"}
		srcs := []string{"夜间流量分析", "听漏", "巡检", "热线"}
		for k := 0; k < 3 && k < len(idx); k++ {
			d := dmas[idx[k]]
			st := sts[(u.Idx+k)%len(sts)]
			at := now.Add(-time.Duration(6+r.Intn(110)) * time.Hour)
			o := SupLeakOrder{SupOrgRef: ref, Code: fmt.Sprintf("LK%s%s%02d", at.Format("060102"), u.Code, k+1), DmaID: d.ID, DmaName: d.Name,
				Location: fmt.Sprintf("%s与%s交叉口 DN%d", supRoads[r.Intn(len(supRoads))], supRoads[r.Intn(len(supRoads))], []int{200, 300, 400, 600}[r.Intn(4)]),
				Kind:     kinds[r.Intn(len(kinds))], Loss: supR(d.Leak*(0.3+r.Float64()*0.3), 1), Source: srcs[r.Intn(len(srcs))], Status: st, Finder: supStaff[r.Intn(len(supStaff))]}
			if st != "pending" {
				o.Handler = u.Short + "抢修队"
				o.LastBy = "演示数据"
				la := at.Add(time.Duration(2+r.Intn(20)) * time.Hour)
				o.LastAt = &la
			}
			o.CreatedAt = at
			if err := tx.Create(&o).Error; err != nil {
				return err
			}
		}
		// 二次供水泵房
		np := 6 + r.Intn(4)
		var phs []SupPumphouse
		for k := 0; k < np; k++ {
			st := "running"
			switch x := r.Float64(); {
			case x < 0.07:
				st = "fault"
			case x < 0.13:
				st = "offline"
			case x < 0.25:
				st = "standby"
			}
			cl := 0.12 + r.Float64()*0.35
			if r.Float64() < 0.1 {
				cl = 0.02 + r.Float64()*0.03 // 余氯偏低
			}
			door := "closed"
			if r.Float64() < 0.08 {
				door = "open"
			}
			comm := supComm1[(u.Idx*3+k)%len(supComm1)] + supComm2[r.Intn(len(supComm2))]
			phs = append(phs, SupPumphouse{SupOrgRef: ref, Code: fmt.Sprintf("EG-%s-%02d", u.Code, k+1), Name: comm + "二供泵房",
				Mode: []string{"变频", "叠压", "水箱+变频"}[r.Intn(3)], Households: 300 + r.Intn(2200), Status: st,
				InP: supR(0.18+r.Float64()*0.1, 3), SetP: supR(0.42+r.Float64()*0.2, 2), Tank: supR(55+r.Float64()*35, 0), Cl: supR(cl, 2), Turb: supR(0.1+r.Float64()*0.4, 2),
				LastClean: now.AddDate(0, 0, -(20 + r.Intn(200))).Format("2006-01-02"), Door: door,
				Lng: supR(jit(u.Lng, 0.045), 5), Lat: supR(jit(u.Lat, 0.035), 5)})
		}
		if err := tx.Create(&phs).Error; err != nil {
			return err
		}
		// 水质监测点：出厂 1 + 管网 3 + 末梢 2
		var qps []SupQualityPoint
		qps = append(qps, SupQualityPoint{SupOrgRef: ref, Code: fmt.Sprintf("SZ-%s-01", u.Code), Name: pl.Name + "出厂水", Kind: "factory",
			Cl: pl.OutCl, Turb: pl.OutTurb, PH: pl.OutPH, Lng: pl.Lng, Lat: pl.Lat})
		for k := 0; k < 5; k++ {
			kind, cl, turb := "network", 0.2+r.Float64()*0.3, 0.15+r.Float64()*0.35
			name := supRoads[(u.Idx*2+k)%len(supRoads)] + "管网监测点"
			if k >= 3 {
				kind, cl = "tap", 0.07+r.Float64()*0.2
				name = supComm1[(u.Idx+k*5)%len(supComm1)] + supComm2[k%len(supComm2)] + "末梢点"
				if r.Float64() < 0.25 {
					cl = 0.035 + r.Float64()*0.015 // 末梢余氯不足
				}
			}
			if r.Float64() < 0.06 {
				turb = 1.05 + r.Float64()*0.4 // 浊度超标
			}
			qps = append(qps, SupQualityPoint{SupOrgRef: ref, Code: fmt.Sprintf("SZ-%s-%02d", u.Code, k+2), Name: name, Kind: kind,
				Cl: supR(cl, 3), Turb: supR(turb, 2), PH: supR(7.1+r.Float64()*0.7, 2), Lng: supR(jit(u.Lng, 0.045), 5), Lat: supR(jit(u.Lat, 0.035), 5)})
		}
		if err := tx.Create(&qps).Error; err != nil {
			return err
		}
		// 历史调度指令（已完成）
		od := SupDispatchOrder{SupOrgRef: ref, Code: fmt.Sprintf("GD%s%s01", now.AddDate(0, 0, -2).Format("060102"), u.Code), TargetType: "plant", TargetID: pl.ID,
			TargetName: pl.Name, Command: fmt.Sprintf("早高峰前出厂压力由 %.2f 提升至 %.2f MPa", pl.OutPress, pl.OutPress+0.02), Reason: "早高峰末梢压力偏低",
			Issuer: "集团调度中心", Approver: "集团调度中心", Executor: u.Short + "水厂值班", Status: "done", FromAI: u.Idx%2 == 0}
		od.CreatedAt = now.AddDate(0, 0, -2).Add(time.Duration(u.Idx*7) * time.Minute)
		if err := tx.Create(&od).Error; err != nil {
			return err
		}
	}
	return nil
}

// ---------------- 推算模型（确定性） ----------------

// supCurve 日内用水系数（均值为 1）
var supCurve = func() [24]float64 {
	raw := [24]float64{0.55, 0.5, 0.46, 0.45, 0.47, 0.6, 0.9, 1.25, 1.3, 1.15, 1.05, 1.05, 1.1, 1.0, 0.95, 0.95, 1.0, 1.1, 1.25, 1.3, 1.2, 1.0, 0.8, 0.65}
	s := 0.0
	for _, v := range raw {
		s += v
	}
	for i := range raw {
		raw[i] *= 24 / s
	}
	return raw
}()

// supDayFactor 日用水系数（周周期 + 扰动）
func supDayFactor(id uint, day int64) float64 {
	return 1 + 0.05*math.Sin(2*math.Pi*float64(day%7)/7) + 0.03*supNoise(uint64(id), uint64(day))
}

// supDmaDay 仅供一次性演示种子使用的合成日水量，实时与考核接口禁止调用。
func supDmaDay(d SupDma, day time.Time) (supply, sales float64) {
	legit := d.Legit * supDayFactor(d.ID, supDayIdx(day))
	return legit + d.Leak*24, legit * (1 - d.Apparent)
}

// supDmaFlow 某小时入口流量 m³/h
func supDmaFlow(d SupDma, t time.Time) float64 {
	legit := d.Legit * supDayFactor(d.ID, supDayIdx(t)) / 24 * supCurve[t.Hour()] * (1 + 0.04*supNoise(uint64(d.ID)+7, uint64(supHourIdx(t))))
	return legit + d.Leak
}

// supDmaPress 某小时平均压力 MPa（用水高峰压力下降）
func supDmaPress(d SupDma, t time.Time) float64 {
	return d.Press - 0.05*(supCurve[t.Hour()]-1) + 0.004*supNoise(uint64(d.ID)+11, uint64(supHourIdx(t)))
}

// supDmaMnf 演示模型的夜间最小流量；保留现有签名，实时接口不使用该模型值。
func supDmaMnf(d SupDma, day time.Time) float64 {
	m := math.MaxFloat64
	for hr := 2; hr <= 4; hr++ {
		m = math.Min(m, supDmaFlow(d, day.Add(time.Duration(hr)*time.Hour)))
	}
	return m
}

// 水质限值（GB 5749-2022）
const (
	supClFactoryMin = 0.3  // 出厂水游离氯 ≥0.3
	supClTapMin     = 0.05 // 管网末梢 ≥0.05
	supTurbMax      = 1.0  // 浊度 ≤1 NTU
	supPressMin     = 0.28 // 服务压力合格下限 MPa（演示口径）
)

// supQpAt 监测点某小时读数
func supQpAt(q SupQualityPoint, t time.Time) (cl, turb, ph float64) {
	hi := uint64(supHourIdx(t))
	cl = math.Max(0.01, q.Cl*(1+0.08*supNoise(uint64(q.ID)*3+1, hi)-0.04*(supCurve[t.Hour()]-1)))
	turb = math.Max(0.03, q.Turb*(1+0.12*supNoise(uint64(q.ID)*3+2, hi)))
	ph = q.PH + 0.05*supNoise(uint64(q.ID)*3+3, hi)
	return supR(cl, 3), supR(turb, 2), supR(ph, 2)
}

func supClMin(kind string) float64 {
	if kind == "factory" {
		return supClFactoryMin
	}
	return supClTapMin
}

// supQpIssues 返回超限项
func supQpIssues(kind string, cl, turb, ph float64) []string {
	var out []string
	if cl < supClMin(kind) {
		out = append(out, "余氯不足")
	}
	if turb > supTurbMax {
		out = append(out, "浊度超标")
	}
	if ph < 6.5 || ph > 8.5 {
		out = append(out, "pH 超限")
	}
	return out
}

// supPhAt 泵房某小时读数：出水压力、水箱液位、余氯
func supPhAt(p SupPumphouse, t time.Time) (outP, tank, cl float64) {
	hi := uint64(supHourIdx(t))
	if p.Status == "offline" {
		return 0, 0, 0
	}
	outP = p.SetP + 0.01*supNoise(uint64(p.ID)*5+1, hi)
	if p.Status == "fault" || p.Status == "standby" {
		outP = p.InP + 0.01*supNoise(uint64(p.ID)*5+1, hi)
	}
	tank = math.Max(15, math.Min(98, p.Tank-12*(supCurve[t.Hour()]-1)+3*supNoise(uint64(p.ID)*5+2, hi)))
	cl = math.Max(0.01, p.Cl*(1+0.08*supNoise(uint64(p.ID)*5+3, hi)))
	return supR(outP, 3), supR(tank, 0), supR(cl, 3)
}
