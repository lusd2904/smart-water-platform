package handler

// ext_data_seed.go 数据中台（T18）建表与演示数据。
// 每张表独立判断：表为空才造数（幂等），已有库（含云上 MySQL）重启即可生效；
// 指标调度 dp_metric_jobs 按 metric_defs 的 code 逐条补齐，以后新增的指标也会自动补上调度记录。

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"strings"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

func dataMigrate(h *H) {
	if err := h.DB.AutoMigrate(&DpSource{}, &DpArrival{}, &DpAsset{}, &DpRule{}, &DpScore{}, &DpIssue{},
		&DpMetricJob{}, &DpAPI{}, &DpAPICall{}, &DpApply{}, &DpReport{}, &DpJob{}, &DpBackup{}); err != nil {
		log.Printf("[data] automigrate: %v", err)
		return
	}
	// 关闭演示数据开关时仅保留建表迁移，跳过 12 步演示造数与指标调度播种。
	if !h.DemoSeedEnabled() {
		return
	}
	var plants []model.Plant
	h.DB.Order("id").Find(&plants)
	now := time.Now().Truncate(time.Minute)
	steps := []struct {
		name string
		m    any
		f    func(tx *gorm.DB, r *rand.Rand) error
	}{
		{"sources", &DpSource{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedSources(tx, r, plants, now) }},
		{"arrivals", &DpArrival{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedArrivals(tx, r, plants, now) }},
		{"assets", &DpAsset{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedAssets(tx, r, plants, now) }},
		{"rules", &DpRule{}, func(tx *gorm.DB, r *rand.Rand) error { return tx.Create(&dataRuleTpl).Error }},
		{"scores", &DpScore{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedScores(tx, r, plants, now) }},
		{"issues", &DpIssue{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedIssues(tx, r, plants, now) }},
		{"apis", &DpAPI{}, func(tx *gorm.DB, r *rand.Rand) error { return tx.Create(&dataAPITpl).Error }},
		{"api calls", &DpAPICall{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedCalls(tx, r, plants, now) }},
		{"applies", &DpApply{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedApplies(tx, r, plants, now) }},
		{"reports", &DpReport{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedReports(tx, r, plants, now) }},
		{"jobs", &DpJob{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedJobs(tx, r, plants, now) }},
		{"backups", &DpBackup{}, func(tx *gorm.DB, r *rand.Rand) error { return dataSeedBackups(tx, r, now) }},
	}
	for i, s := range steps {
		var n int64
		h.DB.Model(s.m).Count(&n)
		if n > 0 {
			continue
		}
		r := rand.New(rand.NewSource(int64(20261209 + i)))
		if err := h.DB.Transaction(func(tx *gorm.DB) error { return s.f(tx, r) }); err != nil {
			log.Printf("[data] seed %s: %v", s.name, err)
		}
	}
	if err := dataSyncMetricJobs(h.DB, now); err != nil {
		log.Printf("[data] seed metric jobs: %v", err)
	}
}

func dataDay(t time.Time, d int) string { return t.AddDate(0, 0, -d).Format("2006-01-02") }

func dataBetween(r *rand.Rand, a, b float64) float64 { return a + r.Float64()*(b-a) }

// dataScale 按厂站规模放大数据量
func dataScale(p model.Plant) float64 {
	c := p.Capacity
	if c <= 0 {
		c = 5
	}
	return 0.5 + math.Min(c, 60)/20
}

func dataPlantName(p model.Plant) string {
	if p.ShortName != "" {
		return p.ShortName
	}
	return p.Name
}

// ---------- 数据集成 ----------

var dataSrcTpl = []struct {
	kind, proto, name string
	pts, freq         int
}{
	{"SCADA", "OPC UA", "中控 SCADA 主站", 360, 10},
	{"SCADA", "Modbus TCP", "鼓风机房 PLC", 96, 10},
	{"SCADA", "Modbus TCP", "加药间 PLC", 64, 10},
	{"IoT", "MQTT", "在线水质仪表", 48, 60},
	{"IoT", "MQTT", "智能电表", 36, 300},
	{"视频", "GB/T 28181", "视频监控平台", 32, 600},
	{"化验", "HTTP/LIMS", "化验室 LIMS", 28, 3600},
	{"外部", "HTTP API", "气象降雨预报", 6, 3600},
	{"外部", "SFTP", "环保在线监控平台", 12, 3600},
}

func dataSeedSources(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var out []DpSource
	for _, p := range plants {
		for j, t := range dataSrcTpl {
			pts := int(float64(t.pts) * dataScale(p) * dataBetween(r, 0.8, 1.2))
			if pts < 1 {
				pts = 1
			}
			exp := int64(pts) * int64(86400/t.freq)
			s := DpSource{PlantID: p.ID, Code: fmt.Sprintf("DS-%03d-%02d", p.ID, j+1), Name: dataPlantName(p) + t.name,
				Kind: t.kind, Protocol: t.proto, Points: pts, Freq: t.freq, Expected: exp}
			switch x := r.Float64(); {
			case x < 0.06:
				s.Status, s.Delay = "offline", dataBetween(r, 900, 7200)
				s.Received = int64(float64(exp) * dataBetween(r, 0.35, 0.75))
				s.LastAt = now.Add(-time.Duration(s.Delay) * time.Second)
			case x < 0.16:
				s.Status, s.Delay = "delay", dataBetween(r, 40, 240)
				s.Received = int64(float64(exp) * dataBetween(r, 0.88, 0.96))
				s.LastAt = now.Add(-time.Duration(s.Delay) * time.Second)
			default:
				s.Status, s.Delay = "online", dataBetween(r, 0.6, 4.5)
				s.Received = int64(float64(exp) * dataBetween(r, 0.975, 0.999))
				s.LastAt = now.Add(-time.Duration(r.Intn(t.freq)+1) * time.Second)
			}
			s.Delay = dataRound(s.Delay, 1)
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 200).Error
}

func dataSeedArrivals(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var out []DpArrival
	for _, p := range plants {
		kindExp := map[string]int64{}
		var kinds []string
		for _, t := range dataSrcTpl {
			if _, ok := kindExp[t.kind]; !ok {
				kinds = append(kinds, t.kind)
			}
			kindExp[t.kind] += int64(float64(t.pts)*dataScale(p)) * int64(86400/t.freq)
		}
		for d := 29; d >= 0; d-- {
			for _, k := range kinds {
				rate := dataBetween(r, 0.955, 0.998)
				if r.Float64() < 0.04 {
					rate = dataBetween(r, 0.78, 0.9) // 偶发链路中断
				}
				e := kindExp[k]
				out = append(out, DpArrival{PlantID: p.ID, Day: dataDay(now, d), Kind: k, Expected: e, Received: int64(float64(e) * rate)})
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 500).Error
}

// ---------- 数据资产 ----------

var dataAssetTpl = []struct {
	key, layer, topic, name, tbl, sec, owner string
	fields                                   int
	rows                                     float64
	up                                       string
}{
	{"ods_scada", "ODS", "运营", "SCADA 实时点位原始数据", "ods_scada_point_rt", "内部", "数据组", 12, 8.6e7, ""},
	{"ods_iot", "ODS", "设备", "IoT 仪表原始报文", "ods_iot_msg", "内部", "数据组", 9, 2.1e7, ""},
	{"ods_lims", "ODS", "水质", "化验 LIMS 原始记录", "ods_lims_sample", "内部", "化验室", 26, 3.2e5, ""},
	{"ods_video", "ODS", "安全", "视频 AI 告警事件", "ods_video_event", "敏感", "安保部", 14, 4.6e4, ""},
	{"ods_weather", "ODS", "气象", "气象降雨预报", "ods_ext_weather", "公开", "数据组", 8, 1.8e5, ""},
	{"dwd_quality", "DWD", "水质", "进出水水质小时明细", "dwd_wq_hour", "内部", "工艺部", 32, 2.6e6, "ods_scada,ods_iot,ods_lims"},
	{"dwd_device", "DWD", "设备", "设备运行状态明细", "dwd_dev_status", "内部", "设备部", 24, 9.8e6, "ods_scada,ods_iot"},
	{"dwd_energy", "DWD", "能耗", "电耗药耗小时明细", "dwd_energy_hour", "内部", "运营部", 18, 1.4e6, "ods_scada,ods_iot"},
	{"dwd_alarm", "DWD", "安全", "告警事件明细", "dwd_alarm_event", "内部", "安保部", 20, 1.2e5, "ods_scada,ods_video"},
	{"dws_quality", "DWS", "水质", "水质日汇总", "dws_wq_day", "内部", "工艺部", 40, 1.1e5, "dwd_quality,ods_weather"},
	{"dws_device", "DWS", "设备", "设备健康日汇总", "dws_dev_health_day", "内部", "设备部", 22, 4.2e5, "dwd_device,dwd_alarm"},
	{"dws_energy", "DWS", "能耗", "能耗药耗日汇总", "dws_energy_day", "内部", "运营部", 16, 6.5e4, "dwd_energy"},
	{"dws_ops", "DWS", "运营", "运营综合日汇总", "dws_ops_day", "内部", "运营部", 48, 3.6e4, "dws_quality,dws_energy,dws_device"},
	{"ads_cockpit", "ADS", "运营", "驾驶舱指标宽表", "ads_cockpit_kpi", "内部", "数据组", 64, 1.2e4, "dws_ops,dws_device"},
	{"ads_report", "ADS", "水质", "主管部门上报数据集", "ads_gov_report", "公开", "数据组", 36, 8.8e3, "dws_quality,dws_ops"},
	{"ads_assess", "ADS", "运营", "运维考核评分数据集", "ads_assess_score", "内部", "运营部", 28, 2.4e3, "dws_ops,dws_device,dwd_alarm"},
}

func dataSeedAssets(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var out []DpAsset
	lag := map[string]time.Duration{"ODS": time.Minute, "DWD": 20 * time.Minute, "DWS": 3 * time.Hour, "ADS": 5 * time.Hour}
	for _, p := range plants {
		code := func(k string) string { return fmt.Sprintf("P%d.%s", p.ID, k) }
		for _, t := range dataAssetTpl {
			rows := int64(t.rows * dataScale(p) * dataBetween(r, 0.75, 1.25))
			var ups []string
			for _, u := range strings.Split(t.up, ",") {
				if u != "" {
					ups = append(ups, code(u))
				}
			}
			out = append(out, DpAsset{PlantID: p.ID, Code: code(t.key), Name: t.name, Tbl: t.tbl, Layer: t.layer, Topic: t.topic,
				Security: t.sec, Fields: t.fields, Rows: rows, SizeMB: dataRound(float64(rows)*float64(t.fields)*8/1048576, 1),
				Owner: t.owner, Upstream: strings.Join(ups, ","),
				UpdatedAt: now.Add(-time.Duration(float64(lag[t.layer]) * dataBetween(r, 0.3, 1.5)))})
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 200).Error
}

// ---------- 数据质量 ----------

var dataRuleTpl = []DpRule{
	{Code: "QR-01", Name: "点位数据完整率", Dimension: "完整性", Target: "ods_scada_point_rt", Expr: "实到条数 / 应到条数 ≥ 98%", Level: 1, Enabled: true},
	{Code: "QR-02", Name: "化验必填项非空", Dimension: "完整性", Target: "ods_lims_sample", Expr: "COD、氨氮、总磷、总氮均不为空", Level: 2, Enabled: true},
	{Code: "QR-03", Name: "水质值域校验", Dimension: "准确性", Target: "dwd_wq_hour", Expr: "0 ≤ COD ≤ 800 mg/L，0 ≤ 氨氮 ≤ 100 mg/L", Level: 1, Enabled: true},
	{Code: "QR-04", Name: "流量非负与跳变", Dimension: "准确性", Target: "dwd_wq_hour", Expr: "流量 ≥ 0 且环比跳变 ≤ 300%", Level: 2, Enabled: true},
	{Code: "QR-05", Name: "仪表零值/恒值检测", Dimension: "准确性", Target: "ods_iot_msg", Expr: "连续 2 小时为 0 或数值不变", Level: 2, Enabled: true},
	{Code: "QR-06", Name: "实时数据到报时延", Dimension: "及时性", Target: "ods_scada_point_rt", Expr: "入库时延 ≤ 5 分钟", Level: 1, Enabled: true},
	{Code: "QR-07", Name: "化验数据 T+1 入库", Dimension: "及时性", Target: "ods_lims_sample", Expr: "采样后 24 小时内入库", Level: 3, Enabled: true},
	{Code: "QR-08", Name: "进出水量平衡", Dimension: "一致性", Target: "dws_ops_day", Expr: "|进水量 - 出水量| / 进水量 ≤ 10%", Level: 2, Enabled: true},
	{Code: "QR-09", Name: "设备编码与台账一致", Dimension: "一致性", Target: "dwd_dev_status", Expr: "设备编码存在于设备台账", Level: 2, Enabled: true},
	{Code: "QR-10", Name: "在线与化验比对", Dimension: "一致性", Target: "dws_wq_day", Expr: "在线仪表与化验结果偏差 ≤ 15%", Level: 2, Enabled: true},
	{Code: "QR-11", Name: "时序主键去重", Dimension: "唯一性", Target: "ods_scada_point_rt", Expr: "(点位, 时间) 唯一", Level: 3, Enabled: true},
	{Code: "QR-12", Name: "告警事件去重", Dimension: "唯一性", Target: "dwd_alarm_event", Expr: "同源同类告警 5 分钟内合并", Level: 3, Enabled: false},
}

func dataSeedScores(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	off := map[string]float64{"完整性": 2, "准确性": 0, "及时性": -1.5, "一致性": -4, "唯一性": 5}
	var out []DpScore
	for _, p := range plants {
		base := dataBetween(r, 84, 94)
		for d := 29; d >= 0; d-- {
			for _, dim := range dataDims {
				v := base + off[dim] + dataBetween(r, -2.5, 2.5) + float64(29-d)*0.06 // 整改见效，缓慢上升
				out = append(out, DpScore{PlantID: p.ID, Day: dataDay(now, d), Dimension: dim, Score: dataRound(math.Max(55, math.Min(100, v)), 1)})
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 500).Error
}

var dataIssueFmt = map[string]string{
	"完整性": "缺数 %d 条", "准确性": "超值域或跳变 %d 条", "及时性": "到报超时 %d 次", "一致性": "比对偏差超限 %d 次", "唯一性": "重复记录 %d 条",
}

var dataPeople = []string{"王工", "李工", "张工", "陈工", "刘工", "周工"}

func dataSeedIssues(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var rules []DpRule
	tx.Where("enabled = ?", true).Order("id").Find(&rules)
	if len(rules) == 0 {
		return nil
	}
	var out []DpIssue
	for _, p := range plants {
		n := 5 + r.Intn(6)
		for k := 0; k < n; k++ {
			ru := rules[r.Intn(len(rules))]
			cnt := 1 + r.Intn(180)
			age := time.Duration(r.Intn(20*24)+1) * time.Hour
			is := DpIssue{PlantID: p.ID, RuleID: ru.ID, Code: fmt.Sprintf("DQ-%03d%02d", p.ID, k+1),
				Title: dataPlantName(p) + " " + ru.Name + "：" + fmt.Sprintf(dataIssueFmt[ru.Dimension], cnt), Dimension: ru.Dimension,
				Asset: ru.Target, Level: ru.Level, Count: cnt, FoundAt: now.Add(-age)}
			switch x := r.Float64(); {
			case age > 10*24*time.Hour && x < 0.8, x < 0.3:
				is.Status = "closed"
				t := is.FoundAt.Add(time.Duration(r.Intn(72)+2) * time.Hour)
				if t.After(now) {
					t = now
				}
				is.ClosedAt = &t
				is.Assignee = dataPeople[r.Intn(len(dataPeople))]
			case x < 0.6:
				is.Status = "fixing"
				is.Assignee = dataPeople[r.Intn(len(dataPeople))]
			default:
				is.Status = "open"
			}
			out = append(out, is)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 200).Error
}

// ---------- 指标调度 ----------

var dataModeCron = map[string]string{"实时": "*/1 * * * *", "小时": "5 * * * *", "日": "30 1 * * *", "月": "0 3 1 * *"}

// dataSyncMetricJobs 为 metric_defs 中尚无调度记录的指标补一条（按 code 幂等）
func dataSyncMetricJobs(db *gorm.DB, now time.Time) error {
	var defs []model.MetricDef
	db.Order("id").Find(&defs)
	var have []string
	db.Model(&DpMetricJob{}).Pluck("metric_code", &have)
	has := map[string]bool{}
	for _, c := range have {
		has[c] = true
	}
	r := rand.New(rand.NewSource(20261209))
	modes := []string{"实时", "小时", "小时", "日", "日", "月"}
	var out []DpMetricJob
	for _, d := range defs {
		if has[d.Code] {
			continue
		}
		m := modes[r.Intn(len(modes))]
		back := map[string]time.Duration{"实时": time.Minute, "小时": time.Hour, "日": 20 * time.Hour, "月": 7 * 24 * time.Hour}[m]
		j := DpMetricJob{MetricCode: d.Code, Mode: m, Cron: dataModeCron[m], Published: r.Float64() < 0.85,
			Version: fmt.Sprintf("v1.%d", r.Intn(5)), LastRun: now.Add(-time.Duration(float64(back) * dataBetween(r, 0.1, 1))),
			CostMs: dataRound(dataBetween(r, 30, 2400), 0), Status: "success"}
		switch x := r.Float64(); {
		case x < 0.06:
			j.Status = "failed"
		case x < 0.1:
			j.Status = "running"
		}
		out = append(out, j)
	}
	if len(out) == 0 {
		return nil
	}
	return db.CreateInBatches(out, 200).Error
}

// ---------- 数据共享 ----------

var dataAPITpl = []DpAPI{
	{Code: "API-01", Name: "出水水质实时数据", Method: "GET", Path: "/open/v1/wq/effluent", Topic: "水质", Auth: "AppKey", Status: "online", AvgMs: 46},
	{Code: "API-02", Name: "进水水质与水量", Method: "GET", Path: "/open/v1/wq/influent", Topic: "水质", Auth: "AppKey", Status: "online", AvgMs: 52},
	{Code: "API-03", Name: "化验日报", Method: "GET", Path: "/open/v1/lims/daily", Topic: "水质", Auth: "签名", Status: "online", AvgMs: 88},
	{Code: "API-04", Name: "设备运行状态", Method: "GET", Path: "/open/v1/device/status", Topic: "设备", Auth: "AppKey", Status: "online", AvgMs: 61},
	{Code: "API-05", Name: "能耗药耗日汇总", Method: "GET", Path: "/open/v1/energy/daily", Topic: "能耗", Auth: "签名", Status: "online", AvgMs: 73},
	{Code: "API-06", Name: "运营综合日报", Method: "GET", Path: "/open/v1/ops/daily", Topic: "运营", Auth: "签名", Status: "online", AvgMs: 95},
	{Code: "API-07", Name: "告警事件推送", Method: "POST", Path: "/open/v1/alarm/push", Topic: "安全", Auth: "Token", Status: "online", AvgMs: 38},
	{Code: "API-08", Name: "主管部门上报数据集", Method: "GET", Path: "/open/v1/gov/report", Topic: "运营", Auth: "签名", Status: "online", AvgMs: 120},
	{Code: "API-09", Name: "降雨预报订阅", Method: "GET", Path: "/open/v1/weather/forecast", Topic: "气象", Auth: "AppKey", Status: "online", AvgMs: 41},
	{Code: "API-10", Name: "污泥处置台账", Method: "GET", Path: "/open/v1/sludge/ledger", Topic: "运营", Auth: "签名", Status: "offline", AvgMs: 0},
}

func dataSeedCalls(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var apis []DpAPI
	tx.Where("status = ?", "online").Order("id").Find(&apis)
	var out []DpAPICall
	for _, p := range plants {
		for _, a := range apis {
			base := dataBetween(r, 80, 2400) * dataScale(p)
			errRate := dataBetween(r, 0.0005, 0.012)
			for d := 29; d >= 0; d-- {
				calls := int64(base * dataBetween(r, 0.7, 1.3))
				out = append(out, DpAPICall{PlantID: p.ID, APIID: a.ID, Day: dataDay(now, d), Calls: calls, Errors: int64(float64(calls) * errRate * dataBetween(r, 0.3, 1.8))})
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 500).Error
}

var dataApplicants = []string{"市生态环境局", "市水务局", "区城市管理局", "集团运营管理部", "集团财务部", "第三方运维单位", "高校科研合作单位"}
var dataPurposes = []string{"污染源在线监控数据比对", "排水防涝联合调度", "运营绩效考核", "成本核算与碳排放统计", "工艺优化联合研究", "运维服务质量考核"}

func dataSeedApplies(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var apis []DpAPI
	tx.Where("status = ?", "online").Order("id").Find(&apis)
	if len(apis) == 0 {
		return nil
	}
	var out []DpApply
	for _, p := range plants {
		n := 4 + r.Intn(3)
		for k := 0; k < n; k++ {
			created := now.Add(-time.Duration(r.Intn(25*24)+k*3+1) * time.Hour)
			ap := DpApply{PlantID: p.ID, Code: fmt.Sprintf("SA-%03d%02d", p.ID, k+1), APIID: apis[r.Intn(len(apis))].ID,
				Applicant: dataApplicants[r.Intn(len(dataApplicants))], Purpose: dataPurposes[r.Intn(len(dataPurposes))],
				Days: []int{90, 180, 365}[r.Intn(3)], CreatedAt: created, Status: "pending"}
			if k >= 2 || r.Float64() < 0.3 {
				dec := created.Add(time.Duration(r.Intn(48)+2) * time.Hour)
				if dec.After(now) {
					dec = now
				}
				ap.DecidedAt = &dec
				ap.Approver = []string{"集团数据管理员", "厂长"}[r.Intn(2)]
				if r.Float64() < 0.2 {
					ap.Status, ap.Opinion = "rejected", "申请范围超出用途，请缩小字段后重新申请"
				} else {
					ap.Status, ap.Opinion = "approved", "同意共享，按最小必要原则使用"
				}
			}
			out = append(out, ap)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return tx.CreateInBatches(out, 200).Error
}

func dataSeedReports(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	next := map[string]time.Duration{"日": 24 * time.Hour, "月": 30 * 24 * time.Hour, "季": 90 * 24 * time.Hour}
	mk := func(pid uint, name, target, cycle string) DpReport {
		last := now.Add(-time.Duration(float64(next[cycle]) * dataBetween(r, 0.05, 0.6)))
		rp := DpReport{PlantID: pid, Name: name, Target: target, Cycle: cycle, LastAt: last, NextAt: last.Add(next[cycle]),
			Records: int64(dataBetween(r, 40, 2400)), Status: "success"}
		switch x := r.Float64(); {
		case x < 0.1:
			rp.Status = "failed"
		case x < 0.18:
			rp.Status = "pending"
		}
		return rp
	}
	var out []DpReport
	for _, p := range plants {
		out = append(out, mk(p.ID, dataPlantName(p)+"出水水质日报", "区水务局", "日"), mk(p.ID, dataPlantName(p)+"自动监控月度报表", "市生态环境局", "月"))
	}
	out = append(out,
		mk(0, "城镇污水处理管理信息系统月报", "省住房和城乡建设厅", "月"),
		mk(0, "全市污水处理运行日报汇总", "市水务局", "日"),
		mk(0, "集团 ESG 环境数据季报", "集团董事会办公室", "季"))
	return tx.CreateInBatches(out, 200).Error
}

// ---------- 数据运维 ----------

var dataJobFail = map[string]string{
	"采集": "3 个点位连接超时，已自动重连", "清洗": "源表分区缺失，重试 3 次后失败", "计算": "上游 DWD 表未就绪",
	"同步": "LIMS 接口返回 502", "上报": "上报平台签名校验失败", "备份": "备份目录空间不足",
}

func dataSeedJobs(tx *gorm.DB, r *rand.Rand, plants []model.Plant, now time.Time) error {
	var out []DpJob
	base := now.Truncate(time.Hour)
	add := func(pid uint, name, kind string, t time.Time, secA, secB float64, rows int64, latest bool) {
		j := DpJob{PlantID: pid, Name: name, Kind: kind, StartAt: t.Add(time.Duration(r.Intn(300)) * time.Second),
			Seconds: dataRound(dataBetween(r, secA, secB), 1), Rows: int64(float64(rows) * dataBetween(r, 0.7, 1.3)), Status: "success", Msg: "完成"}
		switch x := r.Float64(); {
		case latest && x < 0.4:
			j.Status, j.Seconds, j.Rows, j.Msg = "running", 0, 0, "执行中"
		case x < 0.05:
			j.Status, j.Rows, j.Msg = "failed", 0, dataJobFail[kind]
		}
		out = append(out, j)
	}
	for hh := 71; hh >= 0; hh-- {
		t := base.Add(-time.Duration(hh) * time.Hour)
		latest := hh == 0
		hr := t.Hour()
		for _, p := range plants {
			n := dataPlantName(p)
			sc := int64(dataScale(p) * 1000)
			if hr%6 == 0 {
				add(p.ID, n+" 化验 LIMS 增量同步", "同步", t, 4, 30, sc/4, latest)
			}
			switch hr {
			case 1:
				add(p.ID, n+" ODS→DWD 水质明细清洗", "清洗", t, 60, 420, sc*80, latest)
			case 2:
				add(p.ID, n+" DWS 日汇总计算", "计算", t, 30, 260, sc*5, latest)
			case 8:
				add(p.ID, n+" 出水水质日报上报", "上报", t, 2, 15, 96, latest)
			}
		}
		add(0, "全量点位采集健康巡检", "采集", t, 8, 40, int64(len(plants))*800, latest)
		if hr%2 == 0 {
			add(0, "驾驶舱指标宽表刷新", "计算", t, 20, 180, int64(len(plants))*120, latest)
		}
		switch hr {
		case 3:
			add(0, "MySQL 主库备份", "备份", t, 600, 2400, 0, latest)
		case 4:
			add(0, "时序库冷数据归档同步", "同步", t, 300, 1500, int64(len(plants))*50000, latest)
		}
	}
	return tx.CreateInBatches(out, 500).Error
}

func dataSeedBackups(tx *gorm.DB, r *rand.Rand, now time.Time) error {
	var out []DpBackup
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
	if day0.After(now) {
		day0 = day0.AddDate(0, 0, -1)
	}
	mk := func(name, kind, target string, at time.Time, gbA, gbB, secA, secB float64, keep int) {
		b := DpBackup{Name: name, Kind: kind, Target: target, At: at.Add(time.Duration(r.Intn(600)) * time.Second),
			SizeGB: dataRound(dataBetween(r, gbA, gbB), 2), Seconds: dataRound(dataBetween(r, secA, secB), 0), KeepDays: keep, Status: "success"}
		if r.Float64() < 0.04 {
			b.Status, b.SizeGB = "failed", 0
		}
		out = append(out, b)
	}
	for d := 13; d >= 0; d-- {
		at := day0.AddDate(0, 0, -d)
		if at.Weekday() == time.Sunday {
			mk("MySQL 主库全量备份", "全量", "MySQL 主库", at, 38, 42, 1500, 2400, 90)
			mk("文件存储全量备份", "全量", "对象存储", at.Add(2*time.Hour), 110, 130, 3000, 5200, 90)
		} else {
			mk("MySQL 主库增量备份", "增量", "MySQL 主库", at, 1.2, 3.2, 120, 420, 30)
		}
		mk("时序库增量备份", "增量", "时序库", at.Add(time.Hour), 5, 8.5, 400, 900, 30)
	}
	return tx.CreateInBatches(out, 200).Error
}
