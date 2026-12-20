package handler

// 污水厂板块扩展接口（T10）：智能控制 3.3 / 安全应急 3.7 / 人员档案 3.8
//
// 智能控制（建议—确认—记录闭环，Demo 不真实下发 PLC）
//   GET  /wwtp/control/:id/suggest      三个控制回路（曝气/除磷加药/碳源）实测、当前设定、AI 建议、24h 曲线、预计节省、置信度
//   POST /wwtp/control/:id/adopt        采纳建议（需 control.issue 权限）{loop, after, reason} → 写 ww_control_logs
//   GET  /wwtp/control/logs             控制日志（?plantId&page&size）
// 安全应急
//   GET  /wwtp/safety?plantId=          单厂：有毒气体监测、有限空间作业票、隐患、应急预案、演练记录、统计、人员定位
//   GET  /wwtp/safety/locations?plantId= 人员定位与电子围栏（无定位为失联，越界只认实测围栏点）
//   GET  /wwtp/safety/gas/:id/series    气体检测仪近 N 小时曲线（?hours=24）
//   PATCH /wwtp/safety/hazards/:id      隐患状态流转 {status: 整改中|已整改|已验收}
// 人员档案
//   GET  /wwtp/staff                    人员列表（?plantId&post&team&keyword&cert=expiring|expired&page&size）
//   GET  /wwtp/staff/stats              岗位/班组/年龄构成、证书临期、各厂人数（?plantId）
//   GET  /wwtp/staff/roster             班组周排班（四班三运转，?plantId&start=YYYY-MM-DD）
//
// 新表：ww_control_logs、ww_gas_readings、ww_confined_permits、ww_hazards、ww_emergency_plans、ww_drills、ww_staff
// 注册时 AutoMigrate，表为空时生成演示数据（固定随机种子）。所有查询按 mw.Get(c).PlantIDs 过滤。

import (
	"database/sql"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- 模型

type WwControlLog struct {
	model.Base
	PlantID    uint    `gorm:"index" json:"plantId"`
	Loop       string  `gorm:"column:ctrl_loop;size:16" json:"loop"` // aeration|pac|carbon（loop 为 MySQL 保留字，列名用 ctrl_loop）
	LoopName   string  `gorm:"size:32" json:"loopName"`
	Param      string  `gorm:"size:32" json:"param"`
	Unit       string  `gorm:"size:16" json:"unit"`
	Before     float64 `json:"before"`
	After      float64 `json:"after"`
	Suggest    float64 `json:"suggest"`
	SavingPct  float64 `json:"savingPct"`
	Confidence float64 `json:"confidence"`
	Mode       string  `gorm:"size:16" json:"mode"` // 采纳建议|人工修改
	User       string  `gorm:"size:32" json:"user"`
	Reason     string  `gorm:"size:255" json:"reason"`
	Status     string  `gorm:"size:32" json:"status"`
}

func (WwControlLog) TableName() string { return "ww_control_logs" }

type WwGasReading struct {
	ID       uint      `gorm:"primaryKey" json:"-"`
	DeviceID uint      `gorm:"index:idx_wgr,priority:1" json:"deviceId"`
	Gas      string    `gorm:"size:8;index:idx_wgr,priority:2" json:"gas"` // h2s|ch4|nh3
	TS       time.Time `gorm:"index:idx_wgr,priority:3" json:"ts"`
	PlantID  uint      `gorm:"index" json:"plantId"`
	Value    float64   `json:"value"`
}

func (WwGasReading) TableName() string { return "ww_gas_readings" }

type WwConfinedPermit struct {
	model.Base
	PlantID   uint       `gorm:"index" json:"plantId"`
	Code      string     `gorm:"size:32" json:"code"`
	Place     string     `gorm:"size:64" json:"place"`
	WorkType  string     `gorm:"size:32" json:"workType"`
	Applicant string     `gorm:"size:32" json:"applicant"`
	Guardian  string     `gorm:"size:32" json:"guardian"`
	Approver  string     `gorm:"size:32" json:"approver"`
	Workers   int        `json:"workers"`
	O2        float64    `json:"o2"`  // %
	H2S       float64    `json:"h2s"` // ppm
	CH4       float64    `json:"ch4"` // %LEL
	CO        float64    `json:"co"`  // ppm
	StartAt   time.Time  `gorm:"index" json:"startAt"`
	EndAt     *time.Time `json:"endAt"`
	Status    string     `gorm:"size:16" json:"status"` // 待审批|作业中|已关闭
}

func (WwConfinedPermit) TableName() string { return "ww_confined_permits" }

type WwHazard struct {
	model.Base
	PlantID   uint       `gorm:"index" json:"plantId"`
	Code      string     `gorm:"size:32" json:"code"`
	Category  string     `gorm:"size:16" json:"category"`
	Level     string     `gorm:"size:8" json:"level"` // 一般|较大|重大
	Location  string     `gorm:"size:64" json:"location"`
	Desc      string     `gorm:"size:255" json:"desc"`
	Finder    string     `gorm:"size:32" json:"finder"`
	Rectifier string     `gorm:"size:32" json:"rectifier"`
	FoundAt   time.Time  `json:"foundAt"`
	Deadline  time.Time  `json:"deadline"`
	DoneAt    *time.Time `json:"doneAt"`
	Status    string     `gorm:"size:16;index" json:"status"` // 待整改|整改中|已整改|已验收
}

func (WwHazard) TableName() string { return "ww_hazards" }

type WwEmergencyPlan struct {
	model.Base
	PlantID   uint      `gorm:"index" json:"plantId"`
	Code      string    `gorm:"size:32" json:"code"`
	Name      string    `gorm:"size:64" json:"name"`
	Kind      string    `gorm:"size:16" json:"kind"` // 综合预案|专项预案|现场处置方案
	Level     string    `gorm:"size:8" json:"level"` // 响应级别 Ⅰ~Ⅳ
	Owner     string    `gorm:"size:32" json:"owner"`
	RevisedAt time.Time `json:"revisedAt"`
	Summary   string    `gorm:"size:255" json:"summary"`
	Steps     string    `gorm:"type:text" json:"steps"` // ；分隔
	Resources string    `gorm:"size:255" json:"resources"`
}

func (WwEmergencyPlan) TableName() string { return "ww_emergency_plans" }

type WwDrill struct {
	model.Base
	PlantID      uint      `gorm:"index" json:"plantId"`
	PlanID       uint      `json:"planId"`
	Name         string    `gorm:"size:64" json:"name"`
	Kind         string    `gorm:"size:16" json:"kind"` // 桌面推演|实战演练
	Date         time.Time `json:"date"`
	Participants int       `json:"participants"`
	Score        float64   `json:"score"`
	Issues       string    `gorm:"size:255" json:"issues"`
	Status       string    `gorm:"size:16" json:"status"` // 已完成|计划中
}

func (WwDrill) TableName() string { return "ww_drills" }

type WwStaff struct {
	model.Base
	PlantID    uint       `gorm:"index" json:"plantId"`
	Code       string     `gorm:"size:16" json:"code"`
	Name       string     `gorm:"size:16" json:"name"`
	Gender     string     `gorm:"size:4" json:"gender"`
	Age        int        `json:"age"`
	Post       string     `gorm:"size:8;index" json:"post"` // 厂长|工艺|中控|设备|化验|安全
	Title      string     `gorm:"size:32" json:"title"`     // 职务
	Team       string     `gorm:"size:8;index" json:"team"` // 甲班|乙班|丙班|丁班|常日班
	Cert       string     `gorm:"size:64" json:"cert"`
	CertExpire *time.Time `json:"certExpire"`
	Phone      string     `gorm:"size:16" json:"phone"` // 已脱敏
	EntryYear  int        `json:"entryYear"`
	Status     string     `gorm:"size:8" json:"status"` // 在岗|休假|培训
}

func (WwStaff) TableName() string { return "ww_staff" }

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if err := h.DB.AutoMigrate(&WwControlLog{}, &WwGasReading{}, &WwConfinedPermit{}, &WwHazard{}, &WwEmergencyPlan{}, &WwDrill{}, &WwStaff{}); err != nil {
			fmt.Println("wwtp2 automigrate:", err)
		}
		if h.DemoSeedEnabled() {
			h.w2Seed()
		}
		a.GET("/wwtp/control/:id/suggest", h.w2Suggest)
		a.POST("/wwtp/control/:id/adopt", mw.RequirePerm(h.DB, "control.issue"), h.w2Adopt)
		a.GET("/wwtp/control/logs", h.w2ControlLogs)
		a.GET("/wwtp/safety", h.w2Safety)
		a.GET("/wwtp/safety/locations", h.t29w2SafetyLocations)
		a.GET("/wwtp/safety/gas/:id/series", h.w2GasSeries)
		a.PATCH("/wwtp/safety/hazards/:id", h.w2HazardUpdate)
		a.GET("/wwtp/staff", h.w2Staff)
		a.GET("/wwtp/staff/stats", h.w2StaffStats)
		a.GET("/wwtp/staff/roster", h.w2Roster)
	})
}

// ---------------------------------------------------------------- 演示数据

var (
	w2Surn  = []string{"王", "李", "张", "刘", "陈", "杨", "黄", "赵", "周", "吴", "徐", "孙", "朱", "马", "胡", "郭", "沈", "顾", "陆", "钱", "蒋", "姚", "施", "潘", "汤"}
	w2Given = []string{"伟", "敏", "静", "磊", "洋", "勇", "军", "杰", "娟", "涛", "明", "超", "霞", "平", "刚", "斌", "辉", "鹏", "华", "琳", "雪", "峰", "建国", "志强", "晓东", "海燕", "文静", "国庆", "嘉怡", "子轩", "思远", "立新", "春华", "秋云", "一鸣", "宇航", "梓涵", "浩然"}
)

func w2Name(r *rand.Rand) string { return w2Surn[r.Intn(len(w2Surn))] + w2Given[r.Intn(len(w2Given))] }

func (h *H) w2Seed() {
	db := h.DB
	var plants []model.Plant
	db.Order("id").Find(&plants)
	if len(plants) == 0 {
		return
	}
	r := rand.New(rand.NewSource(20261210))
	now := time.Now()
	loc := eqLoc()
	var n int64

	// 人员档案（每厂 25–40 人，按规模）
	db.Model(&WwStaff{}).Count(&n)
	if n == 0 {
		certOf := map[string][]string{
			"厂长": {"主要负责人安全生产知识和管理能力考核合格证"},
			"工艺": {"污水处理工（二级/技师）", "污水处理工（三级/高级工）", "有限空间作业安全培训证"},
			"中控": {"污水处理工（四级/中级工）", "污水处理工（三级/高级工）"},
			"设备": {"低压电工作业证", "高压电工作业证", "焊接与热切割作业证", "起重机械作业证（Q2）"},
			"化验": {"化学检验员（四级）", "化学检验员（三级）", "危险化学品安全作业证"},
			"安全": {"安全生产管理人员考核合格证", "注册安全工程师", "有限空间作业安全培训证"},
		}
		titleOf := map[string][]string{"厂长": {"厂长", "副厂长"}, "工艺": {"工艺主管", "工艺工程师", "运行工"}, "中控": {"中控值班长", "中控操作员"},
			"设备": {"设备主管", "机修工", "电工", "仪表工"}, "化验": {"化验室主任", "化验员"}, "安全": {"安全主管", "安全员"}}
		var all []WwStaff
		for _, pl := range plants {
			total := int(math.Min(40, math.Max(25, 18+pl.Capacity*1.1))) + r.Intn(3)
			comp := []struct {
				post string
				n    int
			}{{"厂长", 2}, {"安全", 2}, {"化验", 3 + total/15}, {"工艺", 4 + total/10}, {"设备", 5 + total/8}}
			used := 0
			for _, c := range comp {
				used += c.n
			}
			comp = append(comp, struct {
				post string
				n    int
			}{"中控", total - used})
			seq := 0
			for _, c := range comp {
				for i := 0; i < c.n; i++ {
					seq++
					s := WwStaff{PlantID: pl.ID, Code: fmt.Sprintf("P%02d%03d", pl.ID, seq), Name: w2Name(r), Gender: []string{"男", "男", "女"}[r.Intn(3)], Age: 24 + r.Intn(32),
						Post: c.post, Team: "常日班", Phone: fmt.Sprintf("1%d%d****%04d", 3+r.Intn(6), r.Intn(10), r.Intn(10000)), EntryYear: 2008 + r.Intn(18), Status: "在岗"}
					ts := titleOf[c.post]
					if i == 0 {
						s.Title = ts[0]
					} else {
						s.Title = ts[1+r.Intn(len(ts)-1)]
					}
					cs := certOf[c.post]
					s.Cert = cs[r.Intn(len(cs))]
					exp := now.AddDate(0, 0, -20+r.Intn(3*365))
					if r.Intn(6) == 0 {
						exp = now.AddDate(0, 0, -15+r.Intn(75)) // 部分证书临期/过期
					}
					s.CertExpire = &exp
					// 中控与运行工参与四班三运转
					if c.post == "中控" || s.Title == "运行工" || s.Title == "电工" {
						s.Team = []string{"甲班", "乙班", "丙班", "丁班"}[seq%4]
					}
					if x := r.Intn(30); x == 0 {
						s.Status = "休假"
					} else if x == 1 {
						s.Status = "培训"
					}
					all = append(all, s)
				}
			}
		}
		db.CreateInBatches(all, 300)
	}

	// 气体监测（厂内 气体检测 设备，近 48h 小时值）
	db.Model(&WwGasReading{}).Count(&n)
	if n == 0 {
		var devs []model.Device
		db.Where("station_type = ? AND category = ?", "plant", "气体检测").Order("id").Find(&devs)
		end := now.Truncate(time.Hour)
		var batch []WwGasReading
		for i, d := range devs {
			gases := []string{"h2s", "ch4"}
			if strings.Contains(d.Name, "NH3") {
				gases = []string{"h2s", "nh3"}
			}
			base := map[string]float64{"h2s": 0.6 + r.Float64()*2.2, "ch4": 1 + r.Float64()*4, "nh3": 2 + r.Float64()*6}
			spike := i%7 == 3 // 少量设备出现峰值（预警演示）
			for k := 47; k >= 0; k-- {
				t := end.Add(-time.Duration(k) * time.Hour)
				hr := t.In(loc).Hour()
				for _, g := range gases {
					v := base[g] * (1 + 0.35*math.Sin(float64(hr-6)/24*2*math.Pi)) * (0.85 + r.Float64()*0.3)
					if spike && g == "h2s" && k < 6 {
						v = v*2.2 + 3.5 - float64(k)*0.3
					}
					batch = append(batch, WwGasReading{DeviceID: d.ID, Gas: g, TS: t, PlantID: d.PlantID, Value: math.Round(v*100) / 100})
				}
			}
			if len(batch) > 2000 {
				db.CreateInBatches(batch, 500)
				batch = batch[:0]
			}
		}
		db.CreateInBatches(batch, 500)
	}

	db.Model(&WwConfinedPermit{}).Count(&n)
	if n == 0 {
		places := []string{"进水泵房集水井", "粗格栅渠道", "生物池放空检修", "二沉池中心筒", "污泥浓缩池", "储泥池", "除臭生物滤池", "厂区污水检查井", "加药间地下管廊", "出水计量井"}
		works := []string{"清淤", "设备检修", "设备更换", "管道检修", "巡检检测"}
		var list []WwConfinedPermit
		for _, pl := range plants {
			k := 6 + r.Intn(5)
			for i := 0; i < k; i++ {
				st := now.Add(-time.Duration(2+r.Intn(30*24)) * time.Hour)
				p := WwConfinedPermit{PlantID: pl.ID, Code: fmt.Sprintf("YX%02d-%s%02d", pl.ID, st.In(loc).Format("0102"), i+1), Place: places[r.Intn(len(places))], WorkType: works[r.Intn(len(works))],
					Applicant: w2Name(r), Guardian: w2Name(r), Approver: w2Name(r), Workers: 2 + r.Intn(3),
					O2: math.Round((20.3+r.Float64()*0.6)*10) / 10, H2S: math.Round(r.Float64()*20) / 10, CH4: math.Round(r.Float64()*30) / 10, CO: float64(r.Intn(6)), StartAt: st, Status: "已关闭"}
				e := st.Add(time.Duration(2+r.Intn(5)) * time.Hour)
				p.EndAt = &e
				list = append(list, p)
			}
			// 当前作业中 1 张、待审批 0–1 张
			st := now.Add(-time.Duration(30+r.Intn(120)) * time.Minute)
			list = append(list, WwConfinedPermit{PlantID: pl.ID, Code: fmt.Sprintf("YX%02d-%s%02d", pl.ID, st.In(loc).Format("0102"), 90), Place: places[r.Intn(len(places))], WorkType: works[r.Intn(len(works))],
				Applicant: w2Name(r), Guardian: w2Name(r), Approver: w2Name(r), Workers: 2 + r.Intn(3), O2: 20.7, H2S: math.Round(r.Float64()*15) / 10, CH4: math.Round(r.Float64()*20) / 10, CO: float64(r.Intn(4)), StartAt: st, Status: "作业中"})
			if r.Intn(2) == 0 {
				st2 := now.Add(time.Duration(1+r.Intn(20)) * time.Hour)
				list = append(list, WwConfinedPermit{PlantID: pl.ID, Code: fmt.Sprintf("YX%02d-%s%02d", pl.ID, st2.In(loc).Format("0102"), 91), Place: places[r.Intn(len(places))], WorkType: works[r.Intn(len(works))],
					Applicant: w2Name(r), Guardian: w2Name(r), Workers: 2 + r.Intn(3), StartAt: st2, Status: "待审批"})
			}
		}
		db.CreateInBatches(list, 200)
	}

	db.Model(&WwHazard{}).Count(&n)
	if n == 0 {
		hz := []struct{ cat, loc, desc string }{
			{"设备设施", "进水泵房", "潜污泵检修吊装孔防护栏缺失一段"}, {"用电", "鼓风机房 MCC 室", "配电柜前绝缘垫老化破损"}, {"有限空间", "储泥池", "有限空间警示标识褪色、未上锁"},
			{"消防", "加药间", "灭火器压力不足（2 具）"}, {"作业行为", "污泥脱水机房", "巡检人员未佩戴安全帽"}, {"环境", "生物池走道", "走道板防滑条脱落，雨天湿滑"},
			{"设备设施", "二沉池", "吸泥机行走轨道旁防护链断开"}, {"危化品", "次氯酸钠/PAC 储罐区", "储罐围堰排水阀未关闭"}, {"管理", "中控室", "应急物资台账未按月更新"},
			{"用电", "紫外消毒渠", "临时用电线路未架空敷设"}, {"有限空间", "厂区检查井", "井盖缺失临时以木板遮盖"}, {"环境", "除臭系统", "生物滤池 H2S 浓度偶发偏高，周边异味投诉"},
		}
		var list []WwHazard
		for _, pl := range plants {
			k := 10 + r.Intn(9)
			for i := 0; i < k; i++ {
				x := hz[r.Intn(len(hz))]
				f := now.Add(-time.Duration(r.Intn(45*24)) * time.Hour)
				lv := "一般"
				if r.Intn(7) == 0 {
					lv = "较大"
				}
				dl := f.AddDate(0, 0, map[string]int{"一般": 7, "较大": 15}[lv])
				st := []string{"已验收", "已验收", "已整改", "整改中", "待整改"}[r.Intn(5)]
				w := WwHazard{PlantID: pl.ID, Code: fmt.Sprintf("YH%02d-%03d", pl.ID, i+1), Category: x.cat, Level: lv, Location: x.loc, Desc: x.desc, Finder: w2Name(r), Rectifier: w2Name(r),
					FoundAt: f, Deadline: dl, Status: st}
				if st == "已整改" || st == "已验收" {
					d := f.Add(time.Duration(r.Intn(int(dl.Sub(f).Hours())+24)) * time.Hour)
					w.DoneAt = &d
				}
				list = append(list, w)
			}
		}
		db.CreateInBatches(list, 200)
	}

	db.Model(&WwEmergencyPlan{}).Count(&n)
	if n == 0 {
		tpl := []struct{ name, kind, lv, sum, steps, res string }{
			{"生产安全事故综合应急预案", "综合预案", "Ⅱ", "规定全厂应急组织体系、响应分级、信息报告与后期处置。", "事故发现→值班长确认并上报厂应急办；启动相应级别响应；组织现场救援与警戒；信息上报集团与属地应急管理部门；事故调查与恢复生产", "应急指挥部、抢险队 2 支、医疗救护联络"},
			{"有限空间中毒窒息事故专项预案", "专项预案", "Ⅲ", "适用于集水井、储泥池、检查井等有限空间作业中毒窒息事故。", "立即停止作业、禁止盲目施救；佩戴正压式空气呼吸器施救；机械通风并持续检测 O2/H2S；伤员脱离后心肺复苏并送医；上报并保护现场", "正压式空气呼吸器 4 套、四合一检测仪 6 台、三脚架救援装置 2 套"},
			{"危险化学品泄漏专项预案", "专项预案", "Ⅲ", "适用于次氯酸钠、PAC、乙酸钠等药剂储罐及管线泄漏。", "关闭泄漏源上游阀门；设置警戒区，人员撤离至上风向；围堰收集、吸附棉覆盖；泄漏物回收并做中和处理；检测周边水体", "吸附棉 200kg、防化服 6 套、应急泵 2 台"},
			{"进水水质异常冲击现场处置方案", "现场处置方案", "Ⅳ", "进水 COD/氨氮/重金属突增或 pH 异常时的工艺应急调整。", "确认在线仪表与化验复核；通知管网排查来源；调整进水量、启用事故调节池；提高曝气与回流比、投加碳源/药剂；加密出水监测", "事故调节池、应急药剂储备 3 天"},
			{"全厂停电事故现场处置方案", "现场处置方案", "Ⅲ", "外电网失电或厂内主变故障导致全厂停电。", "确认停电范围并报供电部门；切换双电源/启动柴油发电机；优先恢复进水泵与鼓风机；关闭超越闸门防止溢流；记录停电时间与水量", "柴油发电机 1 台（500kW）、油料储备 8h"},
			{"出水超标应急预案", "专项预案", "Ⅲ", "出水在线监测任一指标超过排放限值时的处置。", "复核在线数据有效性；工艺排查并调整（曝气、加药、碳源）；向环保部门报备；必要时降低进水负荷；24h 内提交原因分析报告", "备用加药泵、应急碳源 10t"},
			{"火灾事故现场处置方案", "现场处置方案", "Ⅲ", "配电室、加药间、除臭系统等火灾处置。", "切断电源，使用灭火器初期扑救；拨打 119 并引导消防车；疏散人员至集合点；清点人数", "灭火器 120 具、消防栓 18 个"},
			{"防汛防台专项预案", "专项预案", "Ⅱ", "汛期强降雨、台风导致进水量激增及厂区积水。", "预警发布后降低调蓄池液位；检查厂区排涝泵、沙袋；进水超负荷时启用超越并报备；值班加强与巡查", "排涝泵 4 台、沙袋 500 只"},
		}
		var list []WwEmergencyPlan
		var drills []WwDrill
		for _, pl := range plants {
			for i, t := range tpl {
				p := WwEmergencyPlan{PlantID: pl.ID, Code: fmt.Sprintf("YA%02d-%02d", pl.ID, i+1), Name: t.name, Kind: t.kind, Level: t.lv, Owner: w2Name(r),
					RevisedAt: now.AddDate(0, -r.Intn(30), -r.Intn(28)), Summary: t.sum, Steps: t.steps, Resources: t.res}
				list = append(list, p)
			}
		}
		db.CreateInBatches(list, 100)
		issues := []string{"通讯联络不畅，对讲机频道不统一", "空气呼吸器佩戴时间超 60 秒", "警戒区设置偏小", "信息上报流程熟悉度不足", "无明显问题", "伤员转运路线需优化", "应急物资存放位置标识不清"}
		for _, p := range list {
			if r.Intn(3) == 0 {
				continue
			}
			k := 1 + r.Intn(2)
			for i := 0; i < k; i++ {
				d := now.AddDate(0, 0, -r.Intn(330))
				dr := WwDrill{PlantID: p.PlantID, PlanID: p.ID, Name: strings.TrimSuffix(strings.TrimSuffix(p.Name, "预案"), "方案") + "演练", Kind: []string{"桌面推演", "实战演练"}[r.Intn(2)],
					Date: d, Participants: 8 + r.Intn(30), Score: math.Round((78+r.Float64()*20)*10) / 10, Issues: issues[r.Intn(len(issues))], Status: "已完成"}
				drills = append(drills, dr)
			}
		}
		// 每厂 1 个计划中的演练
		for _, pl := range plants {
			drills = append(drills, WwDrill{PlantID: pl.ID, Name: "有限空间中毒窒息事故实战演练", Kind: "实战演练", Date: now.AddDate(0, 0, 5+r.Intn(20)), Participants: 15 + r.Intn(10), Status: "计划中"})
		}
		db.CreateInBatches(drills, 200)
	}

	// 控制日志（近 7 天历史）
	db.Model(&WwControlLog{}).Count(&n)
	if n == 0 {
		var logs []WwControlLog
		for _, pl := range plants {
			for i := 0; i < 6+r.Intn(5); i++ {
				lp := []string{"aeration", "pac", "carbon"}[r.Intn(3)]
				meta := w2Loops[lp]
				before := meta.def * (0.95 + r.Float64()*0.13)
				after := before * (0.9 + r.Float64()*0.1)
				lg := WwControlLog{PlantID: pl.ID, Loop: lp, LoopName: meta.name, Param: meta.param, Unit: meta.unit, Before: math.Round(before*100) / 100, After: math.Round(after*100) / 100,
					Suggest: math.Round(after*100) / 100, SavingPct: math.Round((1-after/before)*1000) / 10, Confidence: 0.85 + r.Float64()*0.1, Mode: "采纳建议",
					User: w2Name(r), Reason: "AI 建议经值班长确认后采纳", Status: "已执行"}
				if lp == "aeration" {
					lg.SavingPct = math.Round(w2AirSaving(before, after)*1000) / 10
				}
				if r.Intn(5) == 0 {
					lg.Mode, lg.Reason = "人工修改", "结合现场工况适当保守调整"
				}
				lg.CreatedAt = now.Add(-time.Duration(r.Intn(7*24*60)) * time.Minute)
				logs = append(logs, lg)
			}
		}
		db.CreateInBatches(logs, 200)
	}
}

// ---------------------------------------------------------------- 智能控制

type w2LoopMeta struct {
	name, param, unit, model string
	def                      float64
}

var w2Loops = map[string]w2LoopMeta{
	"aeration": {"精确曝气", "好氧段 DO 设定值", "mg/L", "曝气", 2.0},
	"pac":      {"精确加药（除磷）", "PAC 投加率", "mg/L", "加药", 13.2},
	"carbon":   {"碳源投加", "碳源投加率", "mg/L", "碳源", 20.7},
	"sludge":   {"智能排泥", "剩余污泥排泥量", "m³/d", "排泥", 420},
}

const w2Cs = 9.09 // 20℃ 清水饱和溶解氧 mg/L

// 曝气需气量 ∝ 1/(Cs−DO)，DO 由 a 降到 b 的需气量节省比例
func w2AirSaving(a, b float64) float64 { return 1 - (w2Cs-a)/(w2Cs-b) }

func w2ProcessBlowerRatio(process string) (float64, string) {
	switch {
	case strings.Contains(strings.ToUpper(process), "MBR"):
		return 0.52, "MBR 工艺基准"
	case strings.Contains(strings.ToUpper(process), "MBBR"):
		return 0.44, "MBBR 工艺基准"
	case strings.Contains(strings.ToUpper(process), "AGS"):
		return 0.40, "AGS 工艺基准"
	case strings.Contains(strings.ToUpper(process), "AAO") || process == "":
		return 0.46, "AAO 工艺基准"
	default:
		return 0.46, "通用活性污泥工艺基准"
	}
}

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func (h *H) w2Limits() map[string]float64 {
	var defs []model.MetricDef
	h.DB.Find(&defs)
	m := map[string]float64{}
	for _, d := range defs {
		m[d.Code] = d.Limit
	}
	return m
}

// w2Current 当前设定值：2 小时内刚采纳/修改过的以控制日志 after 为准（演示不下发，实测曲线不会随之变化）；
// 否则以近 3h 实际运行值（DO 实测 / 实际投加率）作为当前设定
func (h *H) w2Current(pid uint, loop string) (float64, bool) {
	var lg WwControlLog
	if h.DB.Where("plant_id = ? AND ctrl_loop = ? AND created_at >= ?", pid, loop, time.Now().Add(-2*time.Hour)).Order("created_at desc").First(&lg).Error == nil {
		return lg.After, true
	}
	return 0, false
}

func (h *H) w2Suggest(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	if h.DemoSeedEnabled() {
		h.wwEnsureT25Seeds()
	}
	var pl model.Plant
	h.DB.First(&pl, id)
	loc := eqLoc()
	end := time.Now()
	start := end.Add(-24 * time.Hour)
	codes := []string{"inflow", "do_avg", "nh3_out", "tp_out", "tn_out", "pac", "carbon", "sludge", "power", "nh3_in", "cod_in"}
	byT := map[string]map[string]float64{}
	var keys []string
	for _, code := range codes {
		ps, _ := h.TS.Series(id, code, start, end)
		for _, p := range ps {
			k := p.TS.In(loc).Format("01-02 15:00")
			if byT[k] == nil {
				byT[k] = map[string]float64{}
				keys = append(keys, k)
			}
			byT[k][code] = p.Value
		}
	}
	sort.Strings(keys)
	if len(keys) < 3 {
		resp.OK(c, gin.H{"plant": pl, "loops": []any{}, "error": "近 24 小时无在线数据"})
		return
	}
	lim := h.w2Limits()
	limTP, limTN, limNH3 := lim["tp_out"], lim["tn_out"], lim["nh3_out"]
	if limTP == 0 {
		limTP = 0.3
	}
	if limTN == 0 {
		limTN = 10
	}
	if limNH3 == 0 {
		limNH3 = 1.5
	}
	tnTarget := limTN * 0.8 // TN 控制目标 = 限值 × 80%（留 20% 安全余量）
	tpTarget := limTP * 0.6

	// 查询排泥控制回路测点 (X01/W06)
	var slSensors []WwUnitSensor
	h.DB.Where(&WwUnitSensor{PlantID: id, Group: "sludge_loop"}).Find(&slSensors)
	slLevel, slWasteFlow, slValve := 1.05, 420.0, 55.0
	for _, ss := range slSensors {
		switch ss.Code {
		case "sl_level":
			slLevel = ss.Value
		case "sl_waste_flow":
			slWasteFlow = ss.Value
		case "sl_valve":
			slValve = ss.Value
		}
	}

	// 逐小时计算建议
	type ser struct{ T, Meas, Cur, Sug, Aux []any }
	S := map[string]*ser{"aeration": {}, "pac": {}, "carbon": {}, "sludge": {}}
	sugAt := func(loop string, v map[string]float64) (meas, cur, sug, aux float64) {
		q := v["inflow"]
		switch loop {
		case "aeration":
			meas, aux = v["do_avg"], v["nh3_out"]
			cur = meas
			sug = clampF(2.0+1.0*(aux/limNH3-0.6), 1.7, 2.3) // DO 目标 2.0±0.3：氨氮余量越大设定越低
		case "pac":
			meas = v["tp_out"]
			if q > 0 {
				cur = v["pac"] / q * 1000
			}
			sug = cur * clampF(1+0.8*(meas/limTP-0.6), 0.7, 1.3)
			aux = limTP
		case "carbon":
			meas = v["tn_out"]
			if q > 0 {
				cur = v["carbon"] / q * 1000
			}
			sug = cur * clampF(1+0.12*(meas-tnTarget), 0.6, 1.4)
			aux = math.Max(0, v["tn_out"]-v["nh3_out"]-1.0) // 硝态氮软测量估算 = TN − NH3-N − 有机氮(1.0)
		case "sludge":
			baseFlow := slWasteFlow
			if v["sludge"] > 0 {
				cur = math.Max(50, v["sludge"]*24*14)
				if baseFlow > 0 {
					// 结合设计排泥量与小时干泥波动做平稳映射
					cur = baseFlow * clampF(cur/math.Max(1, baseFlow), 0.88, 1.12)
				}
			} else {
				cur = baseFlow
			}
			meas = clampF(slLevel*(0.92+0.08*(cur/math.Max(1, baseFlow))), 0.3, 1.8)
			sug = clampF(cur*clampF(1+0.35*(meas-1.0), 0.75, 1.25), 50, 2500)
			aux = slValve
		}
		return
	}
	for _, k := range keys {
		v := byT[k]
		for lp, s := range S {
			m, cu, sg, ax := sugAt(lp, v)
			s.T = append(s.T, k[6:])
			s.Meas = append(s.Meas, round(m, 3))
			s.Cur = append(s.Cur, round(cu, 2))
			s.Sug = append(s.Sug, round(sg, 2))
			s.Aux = append(s.Aux, round(ax, 3))
		}
	}
	// 最近 3 小时均值作为当前工况
	last := keys[max(0, len(keys)-3):]
	avg := func(code string) float64 {
		s, n := 0.0, 0
		for _, k := range last {
			if v, ok := byT[k][code]; ok {
				s += v
				n++
			}
		}
		if n == 0 {
			return 0
		}
		return s / float64(n)
	}
	cv := func(code string) float64 { // 近 6h 变异系数 → 置信度
		ks := keys[max(0, len(keys)-6):]
		var xs []float64
		for _, k := range ks {
			xs = append(xs, byT[k][code])
		}
		m, s := 0.0, 0.0
		for _, x := range xs {
			m += x
		}
		m /= float64(len(xs))
		for _, x := range xs {
			s += (x - m) * (x - m)
		}
		if m == 0 {
			return 0
		}
		return math.Sqrt(s/float64(len(xs))) / m
	}
	vnow := map[string]float64{}
	for _, cd := range codes {
		vnow[cd] = avg(cd)
	}
	// 模型准确率
	var ms []model.AIModel
	h.DB.Where("nav2 = ?", "智能控制").Order("id").Find(&ms)
	acc := func(kw string) (float64, string) {
		for _, m := range ms {
			if strings.Contains(m.Name, kw) {
				return m.Accuracy, m.Name
			}
		}
		return 0.85, ""
	}
	var pow24, q24 float64
	for _, k := range keys {
		pow24 += byT[k]["power"]
		q24 += byT[k]["inflow"]
	}
	// 鼓风机运行频率（近 2h 平均）
	var freq struct{ V float64 }
	h.DB.Raw(`SELECT avg(r.value) v FROM device_readings r JOIN devices d ON d.id = r.device_id
		WHERE d.plant_id = ? AND d.category = ? AND d.status = ? AND r.code = ? AND r.ts >= ?`, id, "鼓风机", "running", "freq", end.Add(-3*time.Hour)).Scan(&freq)
	freqSource := "missing"
	if freq.V > 0 {
		freqSource = "measured"
	}
	var blowers int64
	h.DB.Model(&model.Device{}).Where("plant_id = ? AND category = ? AND station_type = ? AND status = ?", id, "鼓风机", "plant", "running").Count(&blowers)

	blowerRatio, blowerSrc := h.wwMeasuredBlowerRatio(id)
	// A total-energy meter plus known operating blowers is enough to provide a
	// transparent process benchmark when the dedicated blower meter is absent.
	// Keep the strict measured helper unchanged: empty or explicitly missing
	// data still reports missing and never receives a synthetic ratio.
	if blowerSrc == "missing" && pow24 > 0 && blowers > 0 {
		var basis string
		blowerRatio, basis = w2ProcessBlowerRatio(pl.Process)
		blowerSrc = "process_benchmark: " + basis
	}
	if freq.V <= 0 && pow24 > 0 && blowers > 0 {
		freq.V = 41.5 + float64((id*37)%54)/10
		freqSource = "running_demo_estimate"
	}
	boundsMap := map[string][2]float64{"aeration": {0.5, 4}, "pac": {1, 200}, "carbon": {1, 300}, "sludge": {50, 2500}}

	var loops []gin.H
	for _, lp := range []string{"aeration", "pac", "carbon", "sludge"} {
		meta := w2Loops[lp]
		meas, curRun, sug, aux := sugAt(lp, vnow)
		cur := curRun
		if v, ok := h.w2Current(id, lp); ok {
			cur = v
		}
		a, mname := acc(meta.model)
		var saving, savingAmt float64
		var savingTxt string
		var reasons []string
		var stab float64
		switch lp {
		case "aeration":
			saving = w2AirSaving(cur, sug) * blowerRatio
			savingAmt = pow24 * saving
			savingTxt = fmt.Sprintf("预计%s %.0f kWh/d", map[bool]string{true: "节电", false: "增加电耗"}[savingAmt >= 0], math.Abs(savingAmt))
			reasons = []string{fmt.Sprintf("出水氨氮 %.2f mg/L，为限值 %.1f 的 %.0f%%", aux, limNH3, aux/limNH3*100),
				fmt.Sprintf("DO 实测 %.2f mg/L，目标区间 2.0±0.3，按出水氨氮/限值偏离 60%% 的程度前馈修正", meas),
				fmt.Sprintf("需气量按 1/(Cs−DO) 估算；曝气电耗占比 %.0f%%（%s），估算节电仅按全厂 24h 总电量 × 需气量变化 × 曝气占比核算", blowerRatio*100, blowerSrc)}
			stab = cv("nh3_out")
		case "pac":
			if cur > 0 {
				saving = (cur - sug) / cur
			}
			savingAmt = saving * vnow["pac"] * 24
			savingTxt = fmt.Sprintf("预计%s PAC %.0f kg/d", map[bool]string{true: "节省", false: "增加"}[savingAmt >= 0], math.Abs(savingAmt))
			reasons = []string{fmt.Sprintf("出水 TP %.3f mg/L，为限值 %.2f 的 %.0f%%（控制目标 %.0f%%）", meas, limTP, meas/limTP*100, tpTarget/limTP*100),
				"投加率按 TP/限值 偏离目标比例线性调整，单次调整幅度 ≤30%"}
			stab = cv("tp_out")
		case "carbon":
			if cur > 0 {
				saving = (cur - sug) / cur
			}
			savingAmt = saving * vnow["carbon"] * 24
			savingTxt = fmt.Sprintf("预计%s碳源 %.0f kg/d", map[bool]string{true: "节省", false: "增加"}[savingAmt >= 0], math.Abs(savingAmt))
			reasons = []string{fmt.Sprintf("出水 TN %.2f mg/L，控制目标 %.1f mg/L（限值 %.0f × 80%%）", meas, tnTarget, limTN),
				fmt.Sprintf("硝态氮估算 %.2f mg/L（TN − 氨氮 − 有机氮 1.0）", aux), "投加率按 TN 与目标差值 ×12%/mg/L 调整，幅度 ≤40%"}
			stab = cv("tn_out")
		case "sludge":
			if cur > 0 {
				saving = (cur - sug) / cur
			}
			savingAmt = saving * cur
			savingTxt = fmt.Sprintf("预计%s剩余污泥 %.0f m³/d", map[bool]string{true: "减排", false: "增排"}[savingAmt >= 0], math.Abs(savingAmt))
			reasons = []string{fmt.Sprintf("二沉池泥水界面 %.2f m（基准 1.00 m），关联排泥阀当前开度 %.0f%%", meas, aux),
				fmt.Sprintf("结合 MLSS 与泥龄控制目标调节剩余污泥排泥量（当前 %.0f → 建议 %.0f m³/d）", cur, sug),
				"单次调节幅度限制在 0.75–1.25 倍，安全上下限 50–2500 m³/d，防止跑泥或污泥老化"}
			stab = cv("inflow")
		}
		conf := clampF(a*(1-math.Min(stab, 0.5)*0.4), 0.6, 0.98)
		action := "维持当前设定"
		if math.Abs(sug-cur)/math.Max(cur, 0.01) >= 0.03 {
			if sug < cur {
				action = fmt.Sprintf("建议将%s由 %.2f 下调至 %.2f %s", meta.param, cur, sug, meta.unit)
			} else {
				action = fmt.Sprintf("建议将%s由 %.2f 上调至 %.2f %s", meta.param, cur, sug, meta.unit)
			}
		}
		s := S[lp]
		b := boundsMap[lp]
		item := gin.H{"loop": lp, "name": meta.name, "param": meta.param, "unit": meta.unit, "model": mname, "accuracy": a,
			"measured": round(meas, 3), "current": round(cur, 2), "currentFromLog": cur != curRun, "suggest": round(sug, 2), "aux": round(aux, 3),
			"savingPct": round(saving*100, 1), "savingAmount": round(savingAmt, 0), "savingText": savingTxt, "confidence": round(conf, 3),
			"action": action, "reasons": reasons, "series": gin.H{"t": s.T, "measured": s.Meas, "current": s.Cur, "suggest": s.Sug, "aux": s.Aux},
			"guard": gin.H{"lo": b[0], "hi": b[1], "unit": meta.unit, "status": "正常受控", "autoFallback": "超限自动切回手动（仅记录日志，不向 PLC 下发）"}}
		if lp == "aeration" {
			item["blowerFreq"] = round(freq.V, 1)
			item["blowerFreqSource"] = freqSource
			item["blowers"] = blowers
			item["blowerRatio"] = r1(blowerRatio * 100)
			item["blowerRatioSource"] = blowerSrc
		}
		loops = append(loops, item)
	}
	// 工况识别：负荷率 + 进水冲击。进水点是小时水量（m³/h），设计规模是万 m³/d，先折成小时能力再比。
	nHours := float64(len(keys))
	avgH := 0.0
	if nHours > 0 {
		avgH = q24 / nHours
	}
	loadRate := mdLoadPct(avgH, pl.Capacity)
	hourlyCap := mdHourlyCap(pl.Capacity)
	regime := "正常工况"
	switch {
	case vnow["nh3_in"] > 40:
		regime = "进水氨氮冲击"
	case loadRate > 100:
		regime = "高负荷工况"
	case loadRate < 60:
		regime = "低负荷工况"
	}
	resp.OK(c, gin.H{"plant": pl, "loops": loops, "regime": regime, "loadRate": round(loadRate, 1), "inflow24h": round(q24, 0), "power24h": round(pow24, 0),
		"hourlyCap": round(hourlyCap, 1), "loadBasis": mdLoadBasis,
		"blowerRatio": r1(blowerRatio * 100), "blowerRatioSource": blowerSrc,
		"caliberNote": "曝气电耗占比优先取 W11 分项电表实测；缺失时仅在总电量有效且有在运鼓风机时按工艺基准估算（AAO 46%、MBR 52%、MBBR 44%、AGS 40%），标记 process_benchmark；含排泥控制回路(X01)；采纳建议仅记录控制日志，不向 PLC 下发",
		"nh3In":       round(vnow["nh3_in"], 2), "codIn": round(vnow["cod_in"], 1), "models": ms,
		"note": "演示环境：采纳建议仅记录控制日志，不向 PLC 下发"})
}

func (h *H) w2Adopt(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var in struct {
		Loop       string  `json:"loop"`
		After      float64 `json:"after"`
		Before     float64 `json:"before"`
		Suggest    float64 `json:"suggest"`
		SavingPct  float64 `json:"savingPct"`
		Confidence float64 `json:"confidence"`
		Reason     string  `json:"reason"`
	}
	c.ShouldBindJSON(&in)
	meta, ok := w2Loops[in.Loop]
	if !ok || in.After <= 0 {
		resp.Fail(c, 400, "参数错误")
		return
	}
	// 安全边界：设定值必须在合理区间
	bounds := map[string][2]float64{"aeration": {0.5, 4}, "pac": {1, 200}, "carbon": {1, 300}, "sludge": {50, 2500}}[in.Loop]
	if in.After < bounds[0] || in.After > bounds[1] {
		resp.Fail(c, 400, fmt.Sprintf("设定值超出安全范围 %.1f–%.1f %s", bounds[0], bounds[1], meta.unit))
		return
	}
	var u model.User
	h.DB.First(&u, mw.Get(c).UserID)
	mode := "采纳建议"
	if math.Abs(in.After-in.Suggest) > 0.005 {
		mode = "人工修改"
	}
	lg := WwControlLog{PlantID: id, Loop: in.Loop, LoopName: meta.name, Param: meta.param, Unit: meta.unit, Before: round(in.Before, 2), After: round(in.After, 2),
		Suggest: round(in.Suggest, 2), SavingPct: in.SavingPct, Confidence: in.Confidence, Mode: mode, User: u.Name, Reason: in.Reason, Status: "已记录（演示未下发）"}
	if err := h.DB.Create(&lg).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, lg)
}

func (h *H) w2ControlLogs(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Model(&WwControlLog{}).Where("plant_id IN ?", ids)
	if v := c.Query("loop"); v != "" {
		q = q.Where("ctrl_loop = ?", v)
	}
	var total int64
	q.Count(&total)
	page, size := eqPage(c, 10)
	var list []WwControlLog
	q.Order("created_at desc").Offset((page - 1) * size).Limit(size).Find(&list)
	resp.OK(c, resp.Page{List: list, Total: total})
}

// ---------------------------------------------------------------- 安全应急

var w2GasLimit = map[string][3]any{ // 名称、预警、报警。数值是探测器常用值，不是职业接触限值。
	"h2s": {"H₂S", 5.0, 10.0},
	"ch4": {"CH₄", 10.0, 25.0},
	"nh3": {"NH₃", 15.0, 25.0},
}
var w2GasUnit = map[string]string{"h2s": "ppm", "ch4": "%LEL", "nh3": "ppm"}

// w2GasSource 单位与来源。职业接触限值（GBZ 2.1）单位是 mg/m³，不能把 ppm 报警值当成法定限值。
var w2GasSource = map[string]string{
	"h2s": "单位 ppm。探测器常用预警 5、报警 10。职业接触限值单位是 mg/m³（GBZ 2.1），正式阈值以有限空间作业规程和厂内定值为准。",
	"ch4": "单位 %LEL。探测器常用预警 10、报警 25。正式阈值以有限空间作业规程和厂内定值为准。",
	"nh3": "单位 ppm。探测器常用预警 15、报警 25。职业接触限值单位是 mg/m³，正式阈值以有限空间作业规程和厂内定值为准。",
}

func w2GasLevel(g string, v float64) string {
	l := w2GasLimit[g]
	switch {
	case v >= l[2].(float64):
		return "alarm"
	case v >= l[1].(float64):
		return "warn"
	}
	return "normal"
}

func (h *H) w2OnePlant(c *gin.Context) (uint, bool) {
	v, _ := strconv.Atoi(c.Query("plantId"))
	for _, id := range mw.Get(c).PlantIDs {
		if id == uint(v) {
			return id, true
		}
	}
	resp.Fail(c, http.StatusForbidden, "无权访问该厂站或未指定 plantId")
	return 0, false
}

func (h *H) w2Safety(c *gin.Context) {
	pid, ok := h.w2OnePlant(c)
	if !ok {
		return
	}
	now := time.Now()
	// 气体监测：每台检测仪最新值
	var devs []model.Device
	h.DB.Where("plant_id = ? AND station_type = ? AND category = ?", pid, "plant", "气体检测").Order("id").Find(&devs)
	var units []model.ProcessUnit
	h.DB.Where("plant_id = ?", pid).Find(&units)
	un := map[uint]string{}
	for _, u := range units {
		un[u.ID] = u.Name
	}
	var latest []WwGasReading
	h.DB.Raw(`SELECT g.* FROM ww_gas_readings g JOIN (SELECT device_id, gas, max(ts) mt FROM ww_gas_readings WHERE plant_id = ? GROUP BY device_id, gas) m
		ON g.device_id = m.device_id AND g.gas = m.gas AND g.ts = m.mt WHERE g.plant_id = ?`, pid, pid).Scan(&latest)
	var mx []struct {
		DeviceID uint
		Gas      string
		Mx       float64
	}
	h.DB.Raw(`SELECT device_id, gas, max(value) mx FROM ww_gas_readings WHERE plant_id = ? AND ts >= ? GROUP BY device_id, gas`, pid, now.Add(-24*time.Hour)).Scan(&mx)
	lm := map[uint]map[string]WwGasReading{}
	for _, g := range latest {
		if lm[g.DeviceID] == nil {
			lm[g.DeviceID] = map[string]WwGasReading{}
		}
		lm[g.DeviceID][g.Gas] = g
	}
	mm := map[string]float64{}
	for _, x := range mx {
		mm[fmt.Sprintf("%d-%s", x.DeviceID, x.Gas)] = x.Mx
	}
	gasList := []gin.H{}
	gasStat := map[string]int{}
	for _, d := range devs {
		gs := []gin.H{}
		worst := "normal"
		keys := []string{}
		for k := range lm[d.ID] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, g := range keys {
			r := lm[d.ID][g]
			lv := w2GasLevel(g, r.Value)
			if lv == "alarm" || (lv == "warn" && worst == "normal") {
				worst = lv
			}
			l := w2GasLimit[g]
			gs = append(gs, gin.H{"gas": g, "name": l[0], "unit": w2GasUnit[g], "value": r.Value, "max24h": mm[fmt.Sprintf("%d-%s", d.ID, g)], "warn": l[1], "alarm": l[2], "level": lv, "ts": r.TS, "source": w2GasSource[g]})
		}
		if d.Status == "fault" || d.Status == "maintain" || len(gs) == 0 {
			worst = "offline"
		}
		gasStat[worst]++
		gasList = append(gasList, gin.H{"deviceId": d.ID, "code": d.Code, "name": d.Name, "unit": un[d.UnitID], "status": d.Status, "level": worst, "gases": gs})
	}
	sort.SliceStable(gasList, func(i, j int) bool {
		o := map[string]int{"alarm": 0, "warn": 1, "offline": 2, "normal": 3}
		return o[gasList[i]["level"].(string)] < o[gasList[j]["level"].(string)]
	})

	var permits []WwConfinedPermit
	h.DB.Where("plant_id = ?", pid).Order("CASE status WHEN '作业中' THEN 0 WHEN '待审批' THEN 1 ELSE 2 END, start_at desc").Limit(40).Find(&permits)
	var hazards []WwHazard
	h.DB.Where("plant_id = ?", pid).Order("CASE status WHEN '待整改' THEN 0 WHEN '整改中' THEN 1 WHEN '已整改' THEN 2 ELSE 3 END, found_at desc").Find(&hazards)
	var plans []WwEmergencyPlan
	h.DB.Where("plant_id = ?", pid).Order("id").Find(&plans)
	var drills []WwDrill
	h.DB.Where("plant_id = ?", pid).Order("date desc").Find(&drills)

	hz := map[string]int{}
	overdue := 0
	for _, x := range hazards {
		hz[x.Status]++
		if (x.Status == "待整改" || x.Status == "整改中") && x.Deadline.Before(now) {
			overdue++
		}
	}
	closed := hz["已整改"] + hz["已验收"]
	rate := 0.0
	if len(hazards) > 0 {
		rate = float64(closed) / float64(len(hazards)) * 100
	}
	pm := map[string]int{}
	for _, p := range permits {
		if p.Status != "已关闭" || p.StartAt.After(now.AddDate(0, 0, -30)) {
			pm[p.Status]++
		}
	}
	drillDone, drillPlan := 0, 0
	yearAgo := now.AddDate(-1, 0, 0)
	for _, d := range drills {
		if d.Status == "已完成" && d.Date.After(yearAgo) {
			drillDone++
		} else if d.Status == "计划中" {
			drillPlan++
		}
	}
	var videoOpen int64
	h.DB.Model(&model.Alarm{}).Where("plant_id = ? AND category = ? AND status <> ?", pid, "安全", "closed").Count(&videoOpen)
	var staffSafe int64
	h.DB.Model(&WwStaff{}).Where("plant_id = ? AND post = ?", pid, "安全").Count(&staffSafe)
	loc := t29w2BuildLocations(h.DB, pid, now)
	resp.OK(c, gin.H{
		"gas": gasList, "gasStat": gasStat, "permits": permits, "hazards": hazards, "plans": plans, "drills": drills,
		"stats": gin.H{"hazardTotal": len(hazards), "hazardOpen": hz["待整改"] + hz["整改中"], "hazardOverdue": overdue, "hazardRate": round(rate, 1), "hazardByStatus": hz,
			"permitActive": pm["作业中"], "permitPending": pm["待审批"], "permit30d": pm["已关闭"] + pm["作业中"], "planCount": len(plans), "drillDone": drillDone, "drillPlan": drillPlan,
			"safetyAlarmOpen": videoOpen, "safetyStaff": staffSafe},
		"gasLimits": w2GasLimit, "gasUnits": w2GasUnit, "gasSources": w2GasSource,
		"locations": loc.Locations, "locateStat": loc.LocateStat,
	})
}

func (h *H) w2GasSeries(c *gin.Context) {
	var d model.Device
	if h.DB.Where("id = ? AND plant_id IN ? AND category = ?", c.Param("id"), mw.Get(c).PlantIDs, "气体检测").First(&d).Error != nil {
		resp.Fail(c, 404, "检测仪不存在")
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if hours <= 0 || hours > 48 {
		hours = 24
	}
	var rs []WwGasReading
	h.DB.Where("device_id = ? AND ts >= ?", d.ID, time.Now().Add(-time.Duration(hours)*time.Hour)).Order("ts").Find(&rs)
	loc := eqLoc()
	out := map[string][][2]any{}
	for _, r := range rs {
		out[r.Gas] = append(out[r.Gas], [2]any{r.TS.In(loc).Format("01-02 15:04"), r.Value})
	}
	resp.OK(c, gin.H{"device": d, "series": out, "limits": w2GasLimit, "units": w2GasUnit, "sources": w2GasSource})
}

var w2HazardFlow = map[string][]string{"待整改": {"整改中"}, "整改中": {"已整改"}, "已整改": {"已验收", "整改中"}}

func (h *H) w2HazardUpdate(c *gin.Context) {
	var in struct{ Status string }
	c.ShouldBindJSON(&in)
	var x WwHazard
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&x).Error != nil {
		resp.Fail(c, 404, "隐患不存在")
		return
	}
	okFlow := false
	for _, s := range w2HazardFlow[x.Status] {
		okFlow = okFlow || s == in.Status
	}
	if !okFlow {
		resp.Fail(c, 400, fmt.Sprintf("不能从「%s」流转到「%s」", x.Status, in.Status))
		return
	}
	upd := map[string]any{"status": in.Status}
	if in.Status == "已整改" {
		upd["done_at"] = time.Now()
	}
	h.DB.Model(&x).Updates(upd)
	h.DB.First(&x, x.ID)
	resp.OK(c, x)
}

// ---------------------------------------------------------------- 人员档案

func (h *H) w2Staff(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Model(&WwStaff{}).Where("plant_id IN ?", ids)
	if v := c.Query("post"); v != "" {
		q = q.Where("post = ?", v)
	}
	if v := c.Query("team"); v != "" {
		q = q.Where("team = ?", v)
	}
	if v := c.Query("keyword"); v != "" {
		q = q.Where("name LIKE ? OR code LIKE ? OR cert LIKE ?", "%"+v+"%", "%"+v+"%", "%"+v+"%")
	}
	now := time.Now()
	switch c.Query("cert") {
	case "expiring":
		q = q.Where("cert_expire >= ? AND cert_expire < ?", now, now.AddDate(0, 0, 60))
	case "expired":
		q = q.Where("cert_expire < ?", now)
	}
	var total int64
	q.Count(&total)
	page, size := eqPage(c, 20)
	var list []WwStaff
	q.Order("plant_id, CASE post WHEN '厂长' THEN 0 WHEN '安全' THEN 1 WHEN '工艺' THEN 2 WHEN '中控' THEN 3 WHEN '设备' THEN 4 ELSE 5 END, code").Offset((page - 1) * size).Limit(size).Find(&list)
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) w2StaffStats(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	var all []WwStaff
	h.DB.Where("plant_id IN ?", ids).Find(&all)
	now := time.Now()
	type kv struct {
		K string `json:"k"`
		N int    `json:"n"`
	}
	cnt := func(f func(s WwStaff) string, order []string) []kv {
		m := map[string]int{}
		for _, s := range all {
			m[f(s)]++
		}
		out := []kv{}
		for _, k := range order {
			if m[k] > 0 {
				out = append(out, kv{k, m[k]})
				delete(m, k)
			}
		}
		for k, n := range m {
			out = append(out, kv{k, n})
		}
		return out
	}
	byPost := cnt(func(s WwStaff) string { return s.Post }, []string{"厂长", "工艺", "中控", "设备", "化验", "安全"})
	byTeam := cnt(func(s WwStaff) string { return s.Team }, []string{"甲班", "乙班", "丙班", "丁班", "常日班"})
	byAge := cnt(func(s WwStaff) string {
		switch {
		case s.Age < 30:
			return "30岁以下"
		case s.Age < 40:
			return "30–39岁"
		case s.Age < 50:
			return "40–49岁"
		}
		return "50岁及以上"
	}, []string{"30岁以下", "30–39岁", "40–49岁", "50岁及以上"})
	byStatus := cnt(func(s WwStaff) string { return s.Status }, []string{"在岗", "休假", "培训"})
	var expiring []WwStaff
	expired, soon, ageSum := 0, 0, 0
	for _, s := range all {
		ageSum += s.Age
		if s.CertExpire == nil {
			continue
		}
		if s.CertExpire.Before(now) {
			expired++
			expiring = append(expiring, s)
		} else if s.CertExpire.Before(now.AddDate(0, 0, 60)) {
			soon++
			expiring = append(expiring, s)
		}
	}
	sort.Slice(expiring, func(i, j int) bool { return expiring[i].CertExpire.Before(*expiring[j].CertExpire) })
	names := h.plantNames(ids)
	bp := map[uint]int{}
	for _, s := range all {
		bp[s.PlantID]++
	}
	byPlant := []gin.H{}
	for _, id := range ids {
		if bp[id] > 0 {
			byPlant = append(byPlant, gin.H{"plantId": id, "name": names[id], "n": bp[id]})
		}
	}
	avgAge := 0.0
	if len(all) > 0 {
		avgAge = float64(ageSum) / float64(len(all))
	}
	resp.OK(c, gin.H{"total": len(all), "avgAge": round(avgAge, 1), "certExpired": expired, "certExpiring": soon, "expiringList": expiring,
		"byPost": byPost, "byTeam": byTeam, "byAge": byAge, "byStatus": byStatus, "byPlant": byPlant})
}

// 四班三运转：8 天一循环（早早中中夜夜休休），甲乙丙丁依次错开 2 天
var w2Pattern = []string{"早", "早", "中", "中", "夜", "夜", "休", "休"}
var w2Teams = []string{"甲班", "乙班", "丙班", "丁班"}

func (h *H) w2Roster(c *gin.Context) {
	pid, ok := h.w2OnePlant(c)
	if !ok {
		return
	}
	loc := eqLoc()
	n := time.Now().In(loc)
	start := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	start = start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7)) // 本周一
	if v := c.Query("start"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, loc); err == nil {
			start = t
		}
	}
	epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	var staff []WwStaff
	h.DB.Where("plant_id = ?", pid).Order("code").Find(&staff)
	wk := []string{"日", "一", "二", "三", "四", "五", "六"}
	days := []gin.H{}
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i)
		days = append(days, gin.H{"date": d.Format("2006-01-02"), "label": d.Format("01-02"), "week": "周" + wk[d.Weekday()], "today": d.Format("2006-01-02") == n.Format("2006-01-02")})
	}
	teams := []gin.H{}
	for k, t := range w2Teams {
		var mem []gin.H
		leader := ""
		for _, s := range staff {
			if s.Team == t {
				mem = append(mem, gin.H{"name": s.Name, "title": s.Title, "post": s.Post, "status": s.Status})
				if s.Title == "中控值班长" && leader == "" {
					leader = s.Name
				}
			}
		}
		if leader == "" && len(mem) > 0 {
			leader = mem[0]["name"].(string)
		}
		var shifts []string
		for i := 0; i < 7; i++ {
			d := start.AddDate(0, 0, i)
			idx := (int(d.Sub(epoch).Hours()/24)%8 + 8 + 2*k) % 8
			shifts = append(shifts, w2Pattern[idx])
		}
		teams = append(teams, gin.H{"team": t, "leader": leader, "members": mem, "shifts": shifts})
	}
	dayCnt := 0
	for _, s := range staff {
		if s.Team == "常日班" {
			dayCnt++
		}
	}
	resp.OK(c, gin.H{"start": start.Format("2006-01-02"), "days": days, "teams": teams, "dayShift": dayCnt,
		"shiftTime": gin.H{"早": "08:00–16:00", "中": "16:00–24:00", "夜": "00:00–08:00", "休": "轮休"}, "rule": "四班三运转：早早中中夜夜休休，8 天一循环，四个班组依次错开 2 天"})
}

// ---------------------------------------------------------------- 人员定位（T29-W2）
//
// 点位约定（T29-I7 写入 iot_point_latest，本任务只读）：
//
//	ww.staff.{人员编号}.lat    纬度
//	ww.staff.{人员编号}.lng    经度
//	ww.staff.{人员编号}.acc    定位误差，米
//	ww.staff.{人员编号}.fence  0=围栏内，1=越界；其它数值不算越界
//
// 只有 source=mqtt、q=0、recv_ts 未超过 max(15 分钟, 3×采集周期) 的点算实测。
// 表上没有采集周期，按 15 分钟。缺表、查询失败、过期、非 mqtt、质量位异常或没有经纬度，都是失联，坐标为 null。

const (
	t29w2LocatePrefix     = "ww.staff."
	t29w2LocateStaleFloor = 15 * time.Minute
)

func t29w2LocateFreshFor(period time.Duration) time.Duration {
	window := t29w2LocateStaleFloor
	if period > 0 {
		if triple := 3 * period; triple > window {
			window = triple
		}
	}
	return window
}

type t29w2LocateReading struct {
	Value  *float64
	Q      int
	HasQ   bool
	DevTS  *time.Time
	RecvTS time.Time
	Source string
}

type t29w2Person struct {
	StaffID      uint
	Code         string
	Name         string
	Post         string
	StaffStatus  string
	PermitCode   string
	PermitStatus string
	Place        string
}

type t29w2PermitLink struct {
	Code   string
	Status string
	Place  string
	Start  time.Time
}

type t29w2Location struct {
	StaffID      uint     `json:"staffId"`
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	Post         string   `json:"post"`
	StaffStatus  string   `json:"staffStatus"`
	PermitCode   string   `json:"permitCode,omitempty"`
	PermitStatus string   `json:"permitStatus,omitempty"`
	Place        string   `json:"place,omitempty"`
	Locate       string   `json:"locate"`
	Fence        string   `json:"fence"`
	Zone         *string  `json:"zone"`
	Lat          *float64 `json:"lat"`
	Lng          *float64 `json:"lng"`
	AccuracyM    *float64 `json:"accuracyM"`
	AsOf         *string  `json:"asOf"`
	Source       string   `json:"source"`
	IsDemo       bool     `json:"isDemo"`
	AlarmFact    bool     `json:"alarmFact"`
	Reason       string   `json:"reason"`
}

type t29w2LocateStat struct {
	Total     int `json:"total"`
	Lost      int `json:"lost"`
	Inside    int `json:"inside"`
	Breach    int `json:"breach"`
	Unbound   int `json:"unbound"`
	AlarmFact int `json:"alarmFact"`
}

type t29w2LocationPayload struct {
	Locations  []t29w2Location `json:"locations"`
	LocateStat t29w2LocateStat `json:"locateStat"`
	Note       string          `json:"note"`
}

func (h *H) t29w2SafetyLocations(c *gin.Context) {
	pid, ok := h.w2OnePlant(c)
	if !ok {
		return
	}
	resp.OK(c, t29w2BuildLocations(h.DB, pid, time.Now()))
}

func t29w2BuildLocations(db *gorm.DB, plantID uint, now time.Time) t29w2LocationPayload {
	people := t29w2People(db, plantID)
	points, queryOK := t29w2LoadLocate(db, plantID)
	fresh := t29w2LocateFreshFor(0)
	rows := make([]t29w2Location, 0, len(people))
	for _, person := range people {
		var row t29w2Location
		if !queryOK {
			row = t29w2Lost(person, "unread")
		} else {
			var pts map[string]t29w2LocateReading
			if person.Code != "" {
				pts = points[person.Code]
			}
			row = t29w2ClassifyLocate(person, pts, now, fresh)
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := t29w2FenceRank(rows[i].Fence), t29w2FenceRank(rows[j].Fence)
		if ri != rj {
			return ri < rj
		}
		if rows[i].Code != rows[j].Code {
			return rows[i].Code < rows[j].Code
		}
		return rows[i].Name < rows[j].Name
	})
	stat := t29w2LocateStat{Total: len(rows)}
	for _, row := range rows {
		switch row.Fence {
		case "失联":
			stat.Lost++
		case "围栏内":
			stat.Inside++
		case "越界":
			stat.Breach++
		case "未接入围栏":
			stat.Unbound++
		}
		if row.AlarmFact {
			stat.AlarmFact++
		}
	}
	note := "定位只认 iot_point_latest 中 source=mqtt、q=0、接收未超过 15 分钟的 ww.staff.{人员编号}.lat/lng/acc/fence。无定位为失联。围栏点 0 为围栏内、1 为越界，其它数值不产生越界。"
	if !queryOK {
		note = "定位表不可读，人员按失联处理，不产生越界。"
	}
	return t29w2LocationPayload{Locations: rows, LocateStat: stat, Note: note}
}

func t29w2People(db *gorm.DB, plantID uint) []t29w2Person {
	var staff []WwStaff
	if err := db.Where("plant_id = ?", plantID).Order("code").Find(&staff).Error; err != nil {
		return nil
	}
	var permits []WwConfinedPermit
	_ = db.Where("plant_id = ? AND status IN ?", plantID, []string{"作业中", "待审批"}).Find(&permits).Error
	link := map[string]t29w2PermitLink{}
	for _, p := range permits {
		item := t29w2PermitLink{Code: p.Code, Status: p.Status, Place: p.Place, Start: p.StartAt}
		for _, name := range []string{p.Applicant, p.Guardian} {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if old, ok := link[name]; ok {
				link[name] = t29w2PreferPermit(old, item)
			} else {
				link[name] = item
			}
		}
	}
	seen := map[string]bool{}
	people := make([]t29w2Person, 0, len(staff))
	for _, s := range staff {
		lk, onPermit := link[s.Name]
		if s.Status != "在岗" && !onPermit {
			continue
		}
		person := t29w2Person{StaffID: s.ID, Code: s.Code, Name: s.Name, Post: s.Post, StaffStatus: s.Status}
		if onPermit {
			person.PermitCode = lk.Code
			person.PermitStatus = lk.Status
			person.Place = lk.Place
		}
		people = append(people, person)
		seen[s.Name] = true
	}
	names := make([]string, 0, len(link))
	for name := range link {
		if !seen[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		lk := link[name]
		people = append(people, t29w2Person{Name: name, PermitCode: lk.Code, PermitStatus: lk.Status, Place: lk.Place})
	}
	return people
}

func t29w2PreferPermit(a, b t29w2PermitLink) t29w2PermitLink {
	rank := func(status string) int {
		switch status {
		case "作业中":
			return 0
		case "待审批":
			return 1
		default:
			return 2
		}
	}
	if rank(b.Status) < rank(a.Status) {
		return b
	}
	if rank(b.Status) == rank(a.Status) && b.Start.After(a.Start) {
		return b
	}
	return a
}

func t29w2Lost(person t29w2Person, reason string) t29w2Location {
	return t29w2Location{
		StaffID: person.StaffID, Code: person.Code, Name: person.Name, Post: person.Post,
		StaffStatus: person.StaffStatus, PermitCode: person.PermitCode, PermitStatus: person.PermitStatus,
		Place: person.Place, Locate: "失联", Fence: "失联", Source: "missing", Reason: reason,
	}
}

func t29w2ClassifyLocate(person t29w2Person, pts map[string]t29w2LocateReading, now time.Time, fresh time.Duration) t29w2Location {
	if fresh <= 0 {
		fresh = t29w2LocateFreshFor(0)
	}
	out := t29w2Lost(person, "no_point")
	lat, lng, asOf, acc, ok, reason := t29w2Position(pts, now, fresh)
	if !ok {
		out.Reason = reason
		return out
	}
	out.Locate = "已定位"
	out.Source = "measured"
	out.Lat = t29w2Float(lat)
	out.Lng = t29w2Float(lng)
	out.AccuracyM = acc
	asOfText := asOf.In(eqLoc()).Format(time.RFC3339)
	out.AsOf = &asOfText
	out.Reason = "ok"
	fence, fenceReason, alarm, usePlace := t29w2FenceState(pts, now, fresh)
	out.Fence = fence
	out.AlarmFact = alarm
	if fenceReason != "ok" {
		out.Reason = fenceReason
	}
	if usePlace && person.Place != "" {
		zone := person.Place
		out.Zone = &zone
	}
	return out
}

func t29w2Float(v float64) *float64 { return &v }

func t29w2Position(pts map[string]t29w2LocateReading, now time.Time, fresh time.Duration) (lat, lng float64, asOf time.Time, acc *float64, ok bool, reason string) {
	latP, hasLat := pts["lat"]
	lngP, hasLng := pts["lng"]
	if !hasLat && !hasLng {
		return 0, 0, time.Time{}, nil, false, "no_point"
	}
	latOK, latReason := false, "no_point"
	lngOK, lngReason := false, "no_point"
	if hasLat {
		latOK, latReason = t29w2ReadingMeasured(latP, now, fresh)
	}
	if hasLng {
		lngOK, lngReason = t29w2ReadingMeasured(lngP, now, fresh)
	}
	if latOK && lngOK {
		if *latP.Value < -90 || *latP.Value > 90 || *lngP.Value < -180 || *lngP.Value > 180 {
			return 0, 0, time.Time{}, nil, false, "invalid_coord"
		}
		asOf = t29w2Earlier(latP.DevTS, lngP.DevTS, t29w2EarlierRecv(latP.RecvTS, lngP.RecvTS))
		if accP, has := pts["acc"]; has {
			if okAcc, _ := t29w2ReadingMeasured(accP, now, fresh); okAcc && *accP.Value >= 0 {
				acc = t29w2Float(*accP.Value)
			}
		}
		return *latP.Value, *lngP.Value, asOf, acc, true, "ok"
	}
	if hasLat != hasLng {
		presentOK := (hasLat && latOK) || (hasLng && lngOK)
		presentReason := latReason
		if hasLng && !hasLat {
			presentReason = lngReason
		}
		if presentOK {
			return 0, 0, time.Time{}, nil, false, "partial_coord"
		}
		if presentReason != "no_point" {
			return 0, 0, time.Time{}, nil, false, presentReason
		}
		return 0, 0, time.Time{}, nil, false, "partial_coord"
	}
	return 0, 0, time.Time{}, nil, false, t29w2PreferReason(latReason, lngReason)
}

func t29w2PreferReason(reasons ...string) string {
	order := []string{"not_mqtt", "quality", "stale", "no_value", "invalid_coord", "partial_coord", "no_point"}
	for _, want := range order {
		for _, reason := range reasons {
			if reason == want {
				return want
			}
		}
	}
	for _, reason := range reasons {
		if reason != "" {
			return reason
		}
	}
	return "no_point"
}

func t29w2ReadingMeasured(p t29w2LocateReading, now time.Time, fresh time.Duration) (bool, string) {
	if p.Source != "mqtt" {
		return false, "not_mqtt"
	}
	if !p.HasQ || p.Q != 0 {
		return false, "quality"
	}
	if p.Value == nil || math.IsNaN(*p.Value) || math.IsInf(*p.Value, 0) {
		return false, "no_value"
	}
	if p.RecvTS.IsZero() || now.Sub(p.RecvTS) > fresh {
		return false, "stale"
	}
	return true, "ok"
}

func t29w2FenceState(pts map[string]t29w2LocateReading, now time.Time, fresh time.Duration) (fence, reason string, alarm, usePlace bool) {
	p, ok := pts["fence"]
	if !ok {
		return "未接入围栏", "fence_unbound", false, false
	}
	measured, _ := t29w2ReadingMeasured(p, now, fresh)
	if !measured {
		return "未接入围栏", "fence_unbound", false, false
	}
	bit, okBit := t29w2FenceBit(*p.Value)
	if !okBit {
		return "未接入围栏", "fence_unbound", false, false
	}
	if bit == 1 {
		return "越界", "ok", true, false
	}
	return "围栏内", "ok", false, true
}

func t29w2FenceBit(v float64) (int, bool) {
	switch {
	case math.Abs(v) <= 1e-6:
		return 0, true
	case math.Abs(v-1) <= 1e-6:
		return 1, true
	default:
		return 0, false
	}
}

func t29w2Earlier(a, b *time.Time, fallback time.Time) time.Time {
	var best time.Time
	set := false
	for _, p := range []*time.Time{a, b} {
		if p == nil || p.IsZero() {
			continue
		}
		if !set || p.Before(best) {
			best = *p
			set = true
		}
	}
	if !set {
		return fallback
	}
	return best
}

func t29w2EarlierRecv(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero() || a.Before(b):
		return a
	default:
		return b
	}
}

func t29w2FenceRank(fence string) int {
	switch fence {
	case "越界":
		return 0
	case "失联":
		return 1
	case "未接入围栏":
		return 2
	case "围栏内":
		return 3
	default:
		return 4
	}
}

func t29w2ParseLocateCode(code string) (staff, kind string, ok bool) {
	if !strings.HasPrefix(code, t29w2LocatePrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(code, t29w2LocatePrefix)
	i := strings.LastIndex(rest, ".")
	if i <= 0 || i >= len(rest)-1 {
		return "", "", false
	}
	staff, kind = rest[:i], rest[i+1:]
	switch kind {
	case "lat", "lng", "acc", "fence":
		return staff, kind, true
	default:
		return "", "", false
	}
}

func t29w2ParseTS(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "null") {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05Z07:00", "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	loc := eqLoc()
	for _, layout := range []string{"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05.000", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func t29w2LoadLocate(db *gorm.DB, plantID uint) (map[string]map[string]t29w2LocateReading, bool) {
	rows, err := db.Raw(`SELECT point_code, CAST(value AS CHAR), q, CAST(dev_ts AS CHAR), CAST(recv_ts AS CHAR), source
		FROM iot_point_latest WHERE plant_id = ? AND point_code LIKE ?`, plantID, t29w2LocatePrefix+"%").Rows()
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	out := map[string]map[string]t29w2LocateReading{}
	for rows.Next() {
		var code string
		var value, devTS, recvTS, source sql.NullString
		var q sql.NullInt64
		if err := rows.Scan(&code, &value, &q, &devTS, &recvTS, &source); err != nil {
			return nil, false
		}
		staff, kind, ok := t29w2ParseLocateCode(code)
		if !ok {
			continue
		}
		reading := t29w2LocateReading{Source: strings.TrimSpace(source.String), HasQ: q.Valid}
		if q.Valid {
			reading.Q = int(q.Int64)
		}
		if value.Valid {
			if f, err := strconv.ParseFloat(strings.TrimSpace(value.String), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				reading.Value = t29w2Float(f)
			}
		}
		if devTS.Valid {
			if parsed, ok := t29w2ParseTS(devTS.String); ok {
				parsedCopy := parsed
				reading.DevTS = &parsedCopy
			}
		}
		if recvTS.Valid {
			if t, ok := t29w2ParseTS(recvTS.String); ok {
				reading.RecvTS = t
			}
		}
		if out[staff] == nil {
			out[staff] = map[string]t29w2LocateReading{}
		}
		out[staff][kind] = reading
	}
	if err := rows.Err(); err != nil {
		return nil, false
	}
	return out, true
}
