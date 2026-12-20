// Package seed 苏州地区演示数据（厂站名称、地址均为脱敏虚构）
package seed

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"swplatform/internal/auth"
	"swplatform/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type plantSeed struct {
	region, code, name, short, district, process, standard, sludge string
	cap, lng, lat                                                  float64
	year                                                           int
}

var regions = []struct{ code, name string }{
	{"R-GS", "姑苏-相城区域"}, {"R-YQ", "园区-吴中区域"}, {"R-WJ", "吴江-高新区域"},
}

// 苏州演示厂站（虚构名称，坐标为区域大致位置）
var plants = []plantSeed{
	{"R-GS", "P-PJ", "平江水质净化厂", "平江厂", "姑苏区", "AAO_DEEP", "苏州特别排放限值", "板框压滤+外运焚烧", 12, 120.640, 31.330, 2009},
	{"R-GS", "P-YC", "阳澄水质净化厂", "阳澄厂", "相城区", "MBR", "苏州特别排放限值", "离心脱水+干化", 8, 120.640, 31.430, 2016},
	{"R-GS", "P-HQ", "虎丘净水厂", "虎丘厂", "姑苏区", "AAO_DEEP", "一级A", "板框压滤", 5, 120.580, 31.335, 2004},
	{"R-YQ", "P-JH", "金湖水质净化厂", "金湖厂", "工业园区", "AAO_DEEP", "苏州特别排放限值", "THP+厌氧消化+沼气发电", 20, 120.730, 31.320, 2012},
	{"R-YQ", "P-DH", "东湖水质净化厂", "东湖厂", "工业园区", "MBBR_IFAS", "苏州特别排放限值", "离心脱水+干化", 10, 120.790, 31.300, 2018},
	{"R-YQ", "P-TH", "太湖湾净水厂", "太湖湾厂", "吴中区", "AGS", "苏州特别排放限值", "板框压滤", 6, 120.520, 31.200, 2021},
	{"R-WJ", "P-YH", "运河南水质净化厂", "运河南厂", "吴江区", "AAO_DEEP", "一级A", "离心脱水+外运", 10, 120.650, 31.100, 2010},
	{"R-WJ", "P-SS", "狮山净水厂", "狮山厂", "高新区", "MBR", "苏州特别排放限值", "板框压滤+干化", 8, 120.540, 31.300, 2015},
}

var ProcessName = map[string]string{"AAO_DEEP": "改良AAO+深度处理", "MBR": "AAO+MBR", "MBBR_IFAS": "MBBR/IFAS", "AGS": "好氧颗粒污泥AGS"}

// 指标语义层（code, 名称, 单位, 分类, 默认聚合, 同义词, 限值）
var metrics = []struct {
	code, name, unit, cat, agg, syn string
	limit                           float64
}{
	{"inflow", "处理水量", "m³", "水量", "sum", "进水量,处理量,水量", 0},
	{"cod_in", "进水COD", "mg/L", "进水水质", "avg", "进水化学需氧量", 0},
	{"nh3_in", "进水氨氮", "mg/L", "进水水质", "avg", "进水NH3-N", 0},
	{"tn_in", "进水总氮", "mg/L", "进水水质", "avg", "进水TN", 0},
	{"tp_in", "进水总磷", "mg/L", "进水水质", "avg", "进水TP", 0},
	{"cod_out", "出水COD", "mg/L", "出水水质", "avg", "出水化学需氧量", 30},
	{"nh3_out", "出水氨氮", "mg/L", "出水水质", "avg", "出水NH3-N", 1.5},
	{"tn_out", "出水总氮", "mg/L", "出水水质", "avg", "出水TN", 10},
	{"tp_out", "出水总磷", "mg/L", "出水水质", "avg", "出水TP", 0.3},
	{"do_avg", "生物池平均DO", "mg/L", "工艺", "avg", "溶解氧,DO", 0},
	{"mlss", "MLSS", "mg/L", "工艺", "avg", "污泥浓度", 0},
	{"power", "用电量", "kWh", "能耗", "sum", "电耗,耗电量", 0},
	{"pac", "除磷剂投加量", "kg", "药耗", "sum", "PAC,除磷药剂", 0},
	{"carbon", "碳源投加量", "kg", "药耗", "sum", "乙酸钠,碳源", 0},
	{"sludge", "污泥产量", "t", "污泥", "sum", "泥量,泥饼", 0},
}

type navSeed struct {
	code, name, en, icon, status, desc string
	ai                                 int
	children                           [][4]string // code, name, icon, desc
}

var navs = []navSeed{
	{"cockpit", "驾驶舱", "COCKPIT", "cockpit", "enabled", "集团综合管控", 5, [][4]string{
		{"overview", "综合驾驶舱", "chart", "集团运营全景、厂站排名、经营与安全总览"}, {"city-twin", "城市数字孪生", "twin", "户网站厂河三维总览，点击厂站进入厂级孪生"},
		{"benchmark", "对标考核", "trend", "同类厂站对标、绩效考核"}, {"business", "经营管理", "report", "成本、收入、预算"},
		{"project", "项目建设", "layout", "在建项目进度与投资"}, {"safety", "安全监管", "shield", "集团安全风险一张图"}}},
	{"supply", "供水", "WATER SUPPLY", "water", "reserved", "预留扩展", 1, nil},
	{"drainage", "排水", "DRAINAGE", "drain", "enabled", "户网站厂河一体化", 14, [][4]string{
		{"twin", "排水孪生", "twin", "地下管网三维、泵站孪生、内涝推演"}, {"household", "排水户", "house", "排水许可、重点户监管、偷排画像"},
		{"network", "管网", "pipe", "管网GIS、水力模型、外水分析、CCTV缺陷"}, {"pump", "泵站调蓄", "pump", "泵站监控、智能调度、调蓄池管理"},
		{"outfall", "排口河道", "river", "排口监管、河道水质、污染溯源"}, {"rural", "农村污水", "village", "农污站点运维、运行评估"},
		{"flood", "防汛排涝", "rain", "积水监测、内涝预警、应急调度"}, {"dispatch", "一体化调度", "dispatch", "厂网河联合调度、溢流控制"}}},
	{"wwtp", "污水厂", "WWTP", "plant", "enabled", "污水厂智慧运营", 21, [][4]string{
		{"twin", "孪生总览", "twin", "厂区·工艺单元·设备三级3D孪生，虚拟巡检"}, {"production", "生产运行", "chart", "工艺监控、生产调度、运营报表"},
		{"control", "智能控制", "gear", "精确曝气、智能加药、碳源投加、回流优化"}, {"quality", "水质合规", "flask", "化验管理、在线监测、环保合规"},
		{"equipment", "设备运维", "tool", "设备资产、预测性维护、巡检、视频AI"}, {"sludge", "污泥能源", "leaf", "污泥处置、沼气能源、双碳核算"},
		{"safety", "安全应急", "shield", "安全生产、隐患排查、应急预案"}, {"staff", "人员档案", "user", "班组排班、人员绩效、档案资料"}}},
	{"hydro", "水利", "HYDRAULICS", "hydro", "reserved", "预留扩展", 1, nil},
	{"ai", "AI中枢", "AI HUB", "ai", "enabled", "模型·智能体·知识", 8, [][4]string{
		{"models", "模型与知识", "brain", "模型仓库、水务行业知识库"}, {"ask", "智能问数", "chat", "一句话查指标，自动出图"},
		{"report", "智能报表", "report", "自然语言生成报表并保存模板"}, {"page", "页面生成", "layout", "一句话生成业务页面配置"},
		{"agent", "智能体研判", "robot", "运行研判、工单派发，结论带证据"}, {"vision", "视觉算法", "eye", "安全帽、闯入、漂泥、CCTV缺陷识别"},
		{"predict", "预测优化", "trend", "进水预测、软测量、优化控制"}, {"assistant", "AI 助手", "chat", "全局随身助手，任意页面唤起"}}},
}

// 每个工艺路线的工艺单元
var units = map[string][]string{
	"AAO_DEEP":  {"粗格栅及进水泵房", "细格栅及曝气沉砂池", "初沉池", "AAO生物池", "二沉池", "高效沉淀池", "深床滤池", "紫外消毒", "污泥脱水机房", "除臭系统"},
	"MBR":       {"粗格栅及进水泵房", "细格栅及曝气沉砂池", "膜格栅", "AAO生物池", "MBR膜池", "紫外消毒", "污泥脱水机房", "除臭系统"},
	"MBBR_IFAS": {"粗格栅及进水泵房", "细格栅及曝气沉砂池", "初沉池", "IFAS生物池", "二沉池", "磁混凝沉淀池", "反硝化滤池", "次氯酸钠消毒", "污泥脱水机房"},
	"AGS":       {"粗格栅及进水泵房", "细格栅及曝气沉砂池", "AGS反应池", "缓冲池", "高效沉淀池", "紫外消毒", "污泥脱水机房"},
}

func Run(db *gorm.DB) error {
	var n int64
	if err := db.Model(&model.Org{}).Count(&n).Error; err != nil {
		return fmt.Errorf("检查组织数据失败: %w", err)
	}
	if n > 0 {
		return nil
	}
	r := rand.New(rand.NewSource(2026))
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Error)}) // 批量造数时关闭慢 SQL 日志

	// 阶段 1：基础主数据与认证模型（原子事务提交）
	plantList, created, err := seedBaseWithRand(db, r)
	if err != nil {
		return fmt.Errorf("阶段1基础主数据初始化失败: %w", err)
	}
	if !created {
		return nil
	}

	// 阶段 2：工艺单元、设备、排水管网与农污拓扑（独立事务）
	var allDev []model.Device
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, pl := range plantList {
			var us []model.ProcessUnit
			for k, u := range units[pl.Process] {
				us = append(us, model.ProcessUnit{PlantID: pl.ID, Code: fmt.Sprintf("U%02d", k+1), Name: u, Stage: stage(u), ModelRef: fmt.Sprintf("unit_%02d", k+1), Sort: k})
			}
			if err := tx.Create(&us).Error; err != nil {
				return fmt.Errorf("创建工艺单元失败(%s): %w", pl.Name, err)
			}
			ds, err := genDevices(tx, pl, us, r)
			if err != nil {
				return fmt.Errorf("创建设备失败(%s): %w", pl.Name, err)
			}
			allDev = append(allDev, ds...)
		}
		// 排水管网、泵站、排口、排水户、监测点
		seq := 0
		for _, pl := range plantList {
			var ps plantSeed
			for _, x := range plants {
				if x.name == pl.Name {
					ps = x
				}
			}
			if err := genNetwork(tx, pl, ps, &seq, r); err != nil {
				return fmt.Errorf("管网数据: %w", err)
			}
		}
		if err := genRural(tx, plantList, r); err != nil {
			return fmt.Errorf("农污数据: %w", err)
		}
		var pumpDev []model.Device
		if err := tx.Where("station_type = ?", "pump").Find(&pumpDev).Error; err != nil {
			return fmt.Errorf("查询泵站设备失败: %w", err)
		}
		allDev = append(allDev, pumpDev...)
		return nil
	}); err != nil {
		return fmt.Errorf("阶段2工艺设备与管网拓扑初始化失败: %w", err)
	}

	// 阶段 3：分步独立事务（设备读数 → 维护记录 → 厂级指标时序点 → 告警/工单事件）
	steps := []struct {
		name string
		fn   func(*gorm.DB) error
	}{
		{"设备读数", func(tx *gorm.DB) error { return genDeviceReadings(tx, allDev, r) }},
		{"维护记录", func(tx *gorm.DB) error { return genMaint(tx, allDev, r) }},
		{"厂级指标时序点", func(tx *gorm.DB) error { return genPoints(tx, plantList, r) }},
		{"告警与工单事件", func(tx *gorm.DB) error { return genEvents(tx, plantList, r) }},
	}
	for _, s := range steps {
		if err := db.Transaction(s.fn); err != nil {
			return fmt.Errorf("阶段3[%s]初始化失败: %w", s.name, err)
		}
	}
	return nil
}

// seedBase 初始化阶段 1 基础主数据（组织树、厂站、角色、用户、导航、指标定义、AI 模型），
// 供单元测试独立验证事务原子性与幂等性。
func seedBase(db *gorm.DB) ([]model.Plant, error) {
	r := rand.New(rand.NewSource(2026))
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Error)})
	plantList, _, err := seedBaseWithRand(db, r)
	return plantList, err
}

func seedBaseWithRand(db *gorm.DB, r *rand.Rand) ([]model.Plant, bool, error) {
	var n int64
	if err := db.Model(&model.Org{}).Count(&n).Error; err != nil {
		return nil, false, fmt.Errorf("检查组织数据失败: %w", err)
	}
	if n > 0 {
		var existing []model.Plant
		if err := db.Order("id").Find(&existing).Error; err != nil {
			return nil, false, fmt.Errorf("读取既有厂站数据失败: %w", err)
		}
		return existing, false, nil
	}
	var plantList []model.Plant
	err := db.Transaction(func(tx *gorm.DB) error {
		grp := model.Org{Code: "G-SZ", Name: "苏水环境集团（演示）", Type: "group", Lng: 120.62, Lat: 31.30}
		if err := tx.Create(&grp).Error; err != nil {
			return fmt.Errorf("创建集团组织失败: %w", err)
		}
		grp.Path = fmt.Sprintf("/%d/", grp.ID)
		if err := tx.Model(&grp).Update("path", grp.Path).Error; err != nil {
			return fmt.Errorf("更新集团组织路径失败: %w", err)
		}
		rg := map[string]model.Org{}
		for i, x := range regions {
			o := model.Org{ParentID: grp.ID, Code: x.code, Name: x.name, Type: "region", Sort: i}
			if err := tx.Create(&o).Error; err != nil {
				return fmt.Errorf("创建区域组织失败(%s): %w", x.code, err)
			}
			o.Path = fmt.Sprintf("%s%d/", grp.Path, o.ID)
			if err := tx.Model(&o).Update("path", o.Path).Error; err != nil {
				return fmt.Errorf("更新区域组织路径失败(%s): %w", x.code, err)
			}
			rg[x.code] = o
		}
		for i, p := range plants {
			par := rg[p.region]
			o := model.Org{ParentID: par.ID, Code: p.code, Name: p.name, Type: "plant", Lng: p.lng, Lat: p.lat, Sort: i}
			if err := tx.Create(&o).Error; err != nil {
				return fmt.Errorf("创建厂站组织失败(%s): %w", p.code, err)
			}
			o.Path = fmt.Sprintf("%s%d/", par.Path, o.ID)
			if err := tx.Model(&o).Update("path", o.Path).Error; err != nil {
				return fmt.Errorf("更新厂站组织路径失败(%s): %w", p.code, err)
			}
			pl := model.Plant{OrgID: o.ID, Name: p.name, ShortName: p.short, Capacity: p.cap, Process: p.process, Standard: p.standard,
				District: "苏州市" + p.district, BuiltYear: p.year, Status: "running", SludgeRoute: p.sludge}
			if err := tx.Create(&pl).Error; err != nil {
				return fmt.Errorf("创建厂站记录失败(%s): %w", p.code, err)
			}
			plantList = append(plantList, pl)
		}
		// 角色与用户
		roles := []model.Role{
			{Code: "admin", Name: "系统管理员", Perms: "*"},
			{Code: "group_mgr", Name: "集团管理", Perms: "nav.*,workorder.create,workorder.approve,ai.use,report.save"},
			{Code: "plant_mgr", Name: "厂长", Perms: "nav.*,workorder.create,workorder.approve,control.issue,ai.use,report.save"},
			{Code: "operator", Name: "运行班组", Perms: "nav.wwtp,workorder.create,workorder.handle,ai.use"},
		}
		if err := tx.Create(&roles).Error; err != nil {
			return fmt.Errorf("创建角色失败: %w", err)
		}
		var jh, ph model.Org
		if err := tx.Where("code = ?", "P-JH").First(&jh).Error; err != nil {
			return fmt.Errorf("查询金湖厂组织失败: %w", err)
		}
		if err := tx.Where("code = ?", "R-YQ").First(&ph).Error; err != nil {
			return fmt.Errorf("查询园区-吴中区域组织失败: %w", err)
		}
		users := []model.User{
			{Username: "admin", Password: auth.Hash("Sw@2026"), Name: "系统管理员", RoleID: roles[0].ID, OrgID: grp.ID},
			{Username: "jituan", Password: auth.Hash("Sw@2026"), Name: "集团调度中心", RoleID: roles[1].ID, OrgID: grp.ID},
			{Username: "quyu", Password: auth.Hash("Sw@2026"), Name: "园区-吴中区域经理", RoleID: roles[1].ID, OrgID: ph.ID},
			{Username: "jinhu", Password: auth.Hash("Sw@2026"), Name: "金湖厂厂长", RoleID: roles[2].ID, OrgID: jh.ID},
		}
		if err := tx.Create(&users).Error; err != nil {
			return fmt.Errorf("创建用户失败: %w", err)
		}
		// 导航
		for i, nv := range navs {
			p := model.NavItem{Code: nv.code, Name: nv.name, NameEn: nv.en, Icon: nv.icon, Status: nv.status, Desc: nv.desc, AIModels: nv.ai, Level: 1, Sort: i, Path: "/nav/" + nv.code}
			if err := tx.Create(&p).Error; err != nil {
				return fmt.Errorf("创建一级导航失败(%s): %w", nv.code, err)
			}
			for j, c := range nv.children {
				cnt := 0
				for _, m := range aiModels {
					if m[0] == nv.name && m[1] == c[1] {
						cnt++
					}
				}
				if err := tx.Create(&model.NavItem{ParentID: p.ID, Code: nv.code + "." + c[0], Name: c[1], Icon: c[2], Desc: c[3], Level: 2, Sort: j,
					Status: "enabled", AIModels: cnt, Path: "/" + nv.code + "/" + c[0]}).Error; err != nil {
					return fmt.Errorf("创建二级导航失败(%s.%s): %w", nv.code, c[0], err)
				}
			}
		}
		for _, m := range metrics {
			if err := tx.Create(&model.MetricDef{Code: m.code, Name: m.name, Unit: m.unit, Category: m.cat, Agg: m.agg, Synonyms: m.syn, Limit: m.limit}).Error; err != nil {
				return fmt.Errorf("创建指标定义失败(%s): %w", m.code, err)
			}
		}
		for i, m := range aiModels {
			st := map[string]string{"Demo一期": "online", "Demo二期": "training"}[m[8]]
			if st == "" {
				st = "planned"
			}
			acc := 0.0
			if st == "online" {
				acc = round2(0.86 + r.Float64()*0.1)
			}
			if err := tx.Create(&model.AIModel{Code: fmt.Sprintf("M%03d", i+1), Nav1: m[0], Nav2: m[1], Name: m[2], Type: m[3], Algorithm: m[4],
				Inputs: m[5], Outputs: m[6], Scene: m[7], Phase: m[8], Status: st, Accuracy: acc}).Error; err != nil {
				return fmt.Errorf("创建 AI 模型失败(M%03d): %w", i+1, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return plantList, true, nil
}

func stage(u string) string {
	switch {
	case strings.Contains(u, "格栅"), strings.Contains(u, "沉砂"), strings.Contains(u, "初沉"):
		return "预处理"
	case strings.Contains(u, "生物"), strings.Contains(u, "AGS"), strings.Contains(u, "MBR"), strings.Contains(u, "二沉"):
		return "生物处理"
	case strings.Contains(u, "污泥"):
		return "污泥处理"
	case strings.Contains(u, "消毒"):
		return "消毒"
	case strings.Contains(u, "除臭"):
		return "除臭"
	}
	return "深度处理"
}

// genPoints 生成近 30 天小时级时序：日内水量双峰、雨天冲击、出水随进水负荷波动
func genPoints(tx *gorm.DB, pls []model.Plant, r *rand.Rand) error {
	now := time.Now().Truncate(time.Hour)
	start := now.AddDate(0, 0, -30)
	var batch []model.MetricPoint
	for _, pl := range pls {
		capH := pl.Capacity * 10000 / 24 // m³/h
		eff := map[string]float64{"MBR": 0.75, "AGS": 0.85, "MBBR_IFAS": 0.9}[pl.Process]
		if eff == 0 {
			eff = 1
		}
		for t := start; t.Before(now); t = t.Add(time.Hour) {
			h := float64(t.Hour())
			diurnal := 1 + 0.18*math.Sin((h-8)/24*2*math.Pi) + 0.08*math.Sin((h-19)/12*2*math.Pi)
			rain := 1.0
			if d := t.YearDay() % 9; d == 3 {
				rain = 1.25
			}
			load := (0.85 + r.Float64()*0.08) * diurnal * rain
			q := capH * load
			cod := (280 + r.Float64()*60) / rain
			nh3 := (28 + r.Float64()*6) / rain
			tn := nh3 * 1.35
			tp := (3.6 + r.Float64()*0.8) / rain
			doV := 1.6 + r.Float64()*0.8
			v := map[string]float64{
				"inflow": q, "cod_in": cod, "nh3_in": nh3, "tn_in": tn, "tp_in": tp,
				"cod_out": 12 + r.Float64()*6 + (load-1)*10, "nh3_out": math.Max(0.08, 0.25+r.Float64()*0.35+(load-1)*1.2),
				"tn_out": 6.2 + r.Float64()*1.8 + (load-1)*4, "tp_out": math.Max(0.03, 0.11+r.Float64()*0.08+(load-1)*0.2),
				"do_avg": doV, "mlss": 3800 + r.Float64()*600,
				"power": q * (0.26 + r.Float64()*0.04) * eff * (1 + (doV-2)*0.08), "pac": q * 0.012 * (1 + r.Float64()*0.2),
				"carbon": q * 0.018 * (1 + r.Float64()*0.3), "sludge": q * 0.00072 * (1 + r.Float64()*0.1),
			}
			for k, val := range v {
				batch = append(batch, model.MetricPoint{PlantID: pl.ID, Code: k, TS: t, Value: math.Round(val*1000) / 1000})
			}
			if len(batch) >= 2000 {
				if err := tx.CreateInBatches(batch, 500).Error; err != nil {
					return err
				}
				batch = batch[:0]
			}
		}
	}
	if len(batch) == 0 {
		return nil
	}
	return tx.CreateInBatches(batch, 500).Error
}

func genEvents(tx *gorm.DB, pls []model.Plant, r *rand.Rand) error {
	type ev struct {
		lv             int
		cat, src, t, c string
	}
	evs := []ev{
		{2, "水质", "ai", "出水总氮超标风险", "软测量模型预测未来6小时出水TN将升至9.4mg/L（限值10），建议提高碳源投加15%。"},
		{1, "设备", "ai", "2#鼓风机轴承振动异常", "振动速度有效值 7.2mm/s 超过报警线 4.5mm/s，PHM模型预测剩余寿命约 21 天。"},
		{3, "工艺", "rule", "生物池DO偏低", "AAO生物池好氧段DO 0.8mg/L 持续 40 分钟低于设定值 1.5mg/L。"},
		{2, "能耗", "ai", "吨水电耗偏高", "本周吨水电耗 0.312kWh，较同类厂站均值高 11%，主要来自曝气系统。"},
		{3, "安全", "video", "未佩戴安全帽", "污泥脱水机房摄像头识别到人员未佩戴安全帽。"},
		{2, "水质", "rule", "进水氨氮冲击", "进水氨氮 46mg/L，超过设计值 35mg/L。"},
		{3, "设备", "rule", "加药泵通讯中断", "1#除磷加药泵 PLC 通讯中断 5 分钟。"},
		{1, "管网", "ai", "检查井满溢风险", "降雨期间该井液位距地面 0.3m，管网水力模型预测 40 分钟后满溢。"},
		{2, "管网", "rule", "泵站前池高液位", "前池液位 4.3m 超过高液位报警值 4.2m，3 台泵全开。"},
		{2, "排水户", "ai", "疑似偷排", "重点排水户出口 COD 夜间突升至 780mg/L，与日常曲线偏离 3.1σ。"},
		{3, "排口", "ai", "旱天排口出流", "连续 3 个晴天排口有出流，疑似雨污混接，建议溯源排查。"},
		{2, "安全", "rule", "泵站H2S超标", "泵站格栅间 H2S 浓度 18ppm，超过 10ppm 报警值。"},
		{3, "管网", "ai", "管段淤积加重", "管段淤积占比 32%，建议纳入下月疏通计划。"},
	}
	assignees := []string{"王工", "李班长", "张工", "陈工", "周师傅"}
	n := 0
	for _, pl := range pls {
		var org model.Org
		if err := tx.First(&org, pl.OrgID).Error; err != nil {
			return err
		}
		for i := 0; i < 8+r.Intn(8); i++ {
			e := evs[r.Intn(len(evs))]
			st := []string{"open", "open", "ack", "closed"}[r.Intn(4)]
			a := model.Alarm{PlantID: pl.ID, OrgPath: org.Path, Level: e.lv, Category: e.cat, Source: e.src, Title: e.t, Content: e.c, Status: st}
			if e.src == "ai" {
				a.Evidence = `[{"type":"metric","ref":"nh3_in","desc":"近24h进水氨氮趋势"},{"type":"model","ref":"M008","desc":"出水水质软测量模型"},{"type":"doc","ref":"运行规程4.3.2","desc":"生物池DO控制范围"}]`
			}
			a.CreatedAt = time.Now().Add(-time.Duration(r.Intn(72*60)) * time.Minute)
			if err := tx.Create(&a).Error; err != nil {
				return err
			}
			if st != "open" || r.Intn(2) == 0 {
				n++
				wst := []string{"pending", "processing", "review", "done"}[r.Intn(4)]
				if err := tx.Create(&model.WorkOrder{Code: fmt.Sprintf("WO%s%04d", time.Now().Format("0601"), n), PlantID: pl.ID, OrgPath: org.Path, AlarmID: a.ID,
					Type:  map[string]string{"设备": "维修", "管网": "养护", "排水户": "执法检查", "排口": "溯源排查", "水质": "工艺调整", "工艺": "工艺调整", "安全": "安全", "能耗": "工艺调整"}[e.cat],
					Title: "处置：" + e.t, Content: e.c, Priority: e.lv, Status: wst, Assignee: assignees[r.Intn(len(assignees))], Creator: "系统", FromAI: e.src == "ai"}).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}
