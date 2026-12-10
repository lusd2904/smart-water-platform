// 污水厂板块扩展接口（T08）：孪生单元设备统计、水质合规分析、分类预警
package handler

import (
	"math"
	"sort"
	"strconv"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/wwtp/plants/:id/unit-stats", h.wwtpUnitStats)
		a.GET("/wwtp/compliance", h.wwtpCompliance)
		a.GET("/wwtp/alarms", h.wwtpAlarms)
	})
}

// wwtpUnitStats 每个工艺单元的设备状态分布与健康度，用于孪生单元标注
func (h *H) wwtpUnitStats(c *gin.Context) {
	id, ok := h.plantID(c)
	if !ok {
		return
	}
	var rows []struct {
		UnitID uint
		Status string
		N      int64
		AvgH   float64
		MinH   float64
		Crit   int64
	}
	h.DB.Model(&model.Device{}).
		Select("unit_id, status, count(*) as n, avg(health) as avg_h, min(health) as min_h, sum(case when critical then 1 else 0 end) as crit").
		Where("plant_id = ? AND station_type = ?", id, "plant").Group("unit_id, status").Scan(&rows)
	type st struct {
		UnitID    uint             `json:"unitId"`
		Total     int64            `json:"total"`
		Status    map[string]int64 `json:"status"`
		AvgHealth float64          `json:"avgHealth"`
		MinHealth float64          `json:"minHealth"`
		Critical  int64            `json:"critical"`
	}
	m := map[uint]*st{}
	for _, r := range rows {
		s := m[r.UnitID]
		if s == nil {
			s = &st{UnitID: r.UnitID, Status: map[string]int64{}, MinHealth: 100}
			m[r.UnitID] = s
		}
		s.AvgHealth += r.AvgH * float64(r.N)
		s.Total += r.N
		s.Status[r.Status] += r.N
		s.Critical += r.Crit
		if r.MinH < s.MinHealth {
			s.MinHealth = r.MinH
		}
	}
	out := []*st{}
	for _, s := range m {
		if s.Total > 0 {
			s.AvgHealth = math.Round(s.AvgHealth/float64(s.Total)*10) / 10
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UnitID < out[j].UnitID })
	resp.OK(c, out)
}

var complianceCodes = []string{"cod_out", "nh3_out", "tn_out", "tp_out"}

// wwtpCompliance 出水四项合规分析。
// 达标率 = 未超标日 / 应测日：日均值对照该厂 wwtp_permit_limits.daily_limit（没有许可证行时回退指标语义层限值）。
// 小时超限、预警时段仍按日均限值统计，瞬时超标次数另记 instantOver。预警线 = 日均限值 × warn（默认 0.8）。
func (h *H) wwtpCompliance(c *gin.Context) {
	sc := mw.Get(c)
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 || days > 90 {
		days = 30
	}
	warn, _ := strconv.ParseFloat(c.DefaultQuery("warn", "0.8"), 64)
	if warn <= 0 || warn >= 1 {
		warn = 0.8
	}
	ids := sc.PlantIDs
	if p := c.Query("plantId"); p != "" {
		pid, _ := strconv.Atoi(p)
		ok := false
		for _, x := range sc.PlantIDs {
			ok = ok || x == uint(pid)
		}
		if !ok {
			resp.Fail(c, 403, "无权访问该厂站")
			return
		}
		ids = []uint{uint(pid)}
	}
	var defs []model.MetricDef
	h.DB.Where("code IN ?", complianceCodes).Find(&defs)
	limit, name := map[string]float64{}, map[string]string{}
	for _, d := range defs {
		limit[d.Code], name[d.Code] = d.Limit, d.Name
	}
	end := time.Now()
	start := end.AddDate(0, 0, -days)
	var pts []model.MetricPoint
	h.DB.Where("plant_id IN ? AND code IN ? AND ts >= ? AND ts < ?", ids, complianceCodes, start, end).Order("plant_id, code, ts").Find(&pts)
	names := h.plantNames(ids)

	type item struct {
		Code         string  `json:"code"`
		Name         string  `json:"name"`
		Limit        float64 `json:"limit"`        // 日均限值，与 dailyLimit 相同，供原热力与表格继续使用
		DailyLimit   float64 `json:"dailyLimit"`   // 许可证日均限值
		InstantLimit float64 `json:"instantLimit"` // 许可证瞬时限值，0 表示未配置
		Total        int     `json:"total"`
		Over         int     `json:"over"`
		Near         int     `json:"near"`
		Max          float64 `json:"max"`
		Avg          float64 `json:"avg"`
		Rate         float64 `json:"rate"` // 达标率 %：未超标日 / 应测日
		MeasuredDays int     `json:"measuredDays"`
		PassDays     int     `json:"passDays"`
		InstantOver  int     `json:"instantOver"` // 小时值超过瞬时限值的次数
	}
	type plantRow struct {
		PlantID      uint             `json:"plantId"`
		Name         string           `json:"name"`
		Items        map[string]*item `json:"items"`
		Rate         float64          `json:"rate"` // 四项综合：未超标日 / 应测日
		MeasuredDays int              `json:"measuredDays"`
		PassDays     int              `json:"passDays"`
		InstantOver  int              `json:"instantOver"`
	}
	type period struct {
		PlantID   uint    `json:"plantId"`
		PlantName string  `json:"plantName"`
		Code      string  `json:"code"`
		Name      string  `json:"name"`
		Start     string  `json:"start"`
		End       string  `json:"end"`
		Hours     int     `json:"hours"`
		Peak      float64 `json:"peak"`
		Ratio     float64 `json:"ratio"`
		Level     string  `json:"level"` // over|near
	}
	plants := map[uint]*plantRow{}
	heat := map[uint]map[string]map[string]float64{} // plant → code → day → max ratio
	hourDist := map[string][]int{}                   // code → 24 小时预警/超限次数
	type dayAcc struct {
		sum float64
		n   int
	}
	dayStat := map[uint]map[string]map[string]*dayAcc{} // plant → code → day → 日累计
	var permits []WwtpPermitLimit
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Find(&permits)
	}
	permitBy := map[uint]map[string]WwtpPermitLimit{}
	for _, row := range permits {
		if permitBy[row.PlantID] == nil {
			permitBy[row.PlantID] = map[string]WwtpPermitLimit{}
		}
		permitBy[row.PlantID][row.Factor] = row
	}
	for _, cd := range complianceCodes {
		hourDist[cd] = make([]int, 24)
	}
	var periods []period
	var cur *period
	flush := func() {
		if cur != nil {
			periods = append(periods, *cur)
			cur = nil
		}
	}
	var lastTS time.Time
	for _, p := range pts {
		dailyLim, instantLim := mdPermitDailyInstant(permitBy, p.PlantID, p.Code, limit[p.Code])
		lim := dailyLim
		if lim <= 0 {
			continue
		}
		pr := plants[p.PlantID]
		if pr == nil {
			pr = &plantRow{PlantID: p.PlantID, Name: names[p.PlantID], Items: map[string]*item{}}
			plants[p.PlantID] = pr
			heat[p.PlantID] = map[string]map[string]float64{}
			dayStat[p.PlantID] = map[string]map[string]*dayAcc{}
		}
		it := pr.Items[p.Code]
		if it == nil {
			it = &item{Code: p.Code, Name: name[p.Code], Limit: lim, DailyLimit: dailyLim, InstantLimit: instantLim}
			pr.Items[p.Code] = it
			heat[p.PlantID][p.Code] = map[string]float64{}
			dayStat[p.PlantID][p.Code] = map[string]*dayAcc{}
		}
		it.Total++
		it.Avg += p.Value
		if p.Value > it.Max {
			it.Max = p.Value
		}
		ratio := p.Value / lim
		day := p.TS.Local().Format("01-02")
		acc := dayStat[p.PlantID][p.Code][day]
		if acc == nil {
			acc = &dayAcc{}
			dayStat[p.PlantID][p.Code][day] = acc
		}
		acc.sum += p.Value
		acc.n++
		if instantLim > 0 && p.Value > instantLim {
			it.InstantOver++
		}
		if ratio > heat[p.PlantID][p.Code][day] {
			heat[p.PlantID][p.Code][day] = math.Round(ratio*1000) / 1000
		}
		lv := ""
		if p.Value > lim {
			it.Over++
			lv = "over"
		} else if ratio >= warn {
			it.Near++
			lv = "near"
		}
		if lv != "" {
			hourDist[p.Code][p.TS.Local().Hour()]++
			contiguous := cur != nil && cur.PlantID == p.PlantID && cur.Code == p.Code && p.TS.Sub(lastTS) <= time.Hour
			if !contiguous {
				flush()
				cur = &period{PlantID: p.PlantID, PlantName: names[p.PlantID], Code: p.Code, Name: name[p.Code], Start: p.TS.Local().Format("2006-01-02 15:04"), Level: lv}
			}
			cur.Hours++
			cur.End = p.TS.Local().Add(time.Hour).Format("2006-01-02 15:04")
			if p.Value > cur.Peak {
				cur.Peak = p.Value
				cur.Ratio = math.Round(ratio*1000) / 1000
			}
			if lv == "over" {
				cur.Level = "over"
			}
			lastTS = p.TS
		} else {
			flush()
		}
	}
	flush()

	var rows []*plantRow
	sum := map[string]*item{}
	instantTotal := 0
	for _, pr := range plants {
		plantDay := map[string]bool{} // 日 → 该日已测因子是否全部未超日均限值
		for code, it := range pr.Items {
			if it.Total > 0 {
				it.Avg = math.Round(it.Avg/float64(it.Total)*1000) / 1000
			}
			measured, passN := 0, 0
			for day, acc := range dayStat[pr.PlantID][code] {
				if acc.n == 0 {
					continue
				}
				measured++
				okDay := acc.sum/float64(acc.n) <= it.DailyLimit
				if okDay {
					passN++
				}
				if prev, seen := plantDay[day]; seen {
					plantDay[day] = prev && okDay
				} else {
					plantDay[day] = okDay
				}
			}
			it.MeasuredDays, it.PassDays = measured, passN
			it.Rate = mdDayRate(passN, measured)
			pr.InstantOver += it.InstantOver
			s := sum[it.Code]
			if s == nil {
				s = &item{Code: it.Code, Name: it.Name, Limit: it.Limit, DailyLimit: it.DailyLimit, InstantLimit: it.InstantLimit}
				sum[it.Code] = s
			}
			s.Total += it.Total
			s.Over += it.Over
			s.Near += it.Near
			s.Avg += it.Avg * float64(it.Total)
			s.Max = math.Max(s.Max, it.Max)
			s.MeasuredDays += measured
			s.PassDays += passN
			s.InstantOver += it.InstantOver
		}
		for _, okDay := range plantDay {
			pr.MeasuredDays++
			if okDay {
				pr.PassDays++
			}
		}
		pr.Rate = mdDayRate(pr.PassDays, pr.MeasuredDays)
		instantTotal += pr.InstantOver
		rows = append(rows, pr)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].PlantID < rows[j].PlantID })
	var summary []*item
	for _, cd := range complianceCodes {
		if s := sum[cd]; s != nil {
			if s.Total > 0 {
				s.Avg = math.Round(s.Avg/float64(s.Total)*1000) / 1000
			}
			s.Rate = mdDayRate(s.PassDays, s.MeasuredDays)
			summary = append(summary, s)
		}
	}
	sort.Slice(periods, func(i, j int) bool { return periods[i].Start > periods[j].Start })
	periodsTotal := len(periods)
	if len(periods) > 200 {
		periods = periods[:200]
	}
	var dayList []string
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		dayList = append(dayList, d.Local().Format("01-02"))
	}
	resp.OK(c, gin.H{"days": dayList, "warn": warn, "summary": summary, "plants": rows, "heat": heat, "periods": periods, "periodsTotal": periodsTotal, "hourDist": hourDist,
		"rateBasis": mdRateBasis, "instantOver": instantTotal})
}

// wwtpAlarms 按分类过滤的预警列表（数据权限内）
func (h *H) wwtpAlarms(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&model.Alarm{}).Where("plant_id IN ?", sc.PlantIDs)
	if s := c.Query("category"); s != "" {
		q = q.Where("category = ?", s)
	}
	if s := c.Query("status"); s == "active" {
		q = q.Where("status <> 'closed'")
	} else if s != "" {
		q = q.Where("status = ?", s)
	}
	if p := c.Query("plantId"); p != "" {
		q = q.Where("plant_id = ?", p)
	}
	var total int64
	q.Count(&total)
	var list []model.Alarm
	q.Order("level, created_at desc").Limit(200).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	for i := range list {
		list[i].PlantName = names[list[i].PlantID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}
