package handler

import (
	"log"
	"math"
	"slices"
	"strconv"
	"time"

	"swplatform/internal/dsl"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func init() { AddRoutes(p5aRoutes) }

func p5aRoutes(h *H, a *gin.RouterGroup) {
	// 关闭演示数据开关时仅保留建表迁移，不调用 p5aMigrate 以免写入检定台账演示行与 sw_migrations 键。
	if h.DemoSeedEnabled() {
		if err := h.p5aMigrate(); err != nil {
			log.Printf("P5A 检定台账初始化失败: %v", err)
		}
	} else {
		if err := h.DB.AutoMigrate(&p5aInspection{}); err != nil {
			log.Printf("P5A 检定台账建表失败: %v", err)
		}
	}
	h.t29p5wMigrate()
	g := a.Group("/p5")
	g.GET("/cockpit/resources", h.p5aRead(h.p5aResources))
	g.GET("/cockpit/settlement", h.p5aRead(h.p5aSettlement))
	g.GET("/cockpit/projects", h.p5aRead(h.p5aProjects))
	g.GET("/wwtp/sludge", h.p5aRead(h.p5aResources))
	g.GET("/wwtp/equipment", h.p5aRead(h.p5aEquipment))
	g.GET("/wwtp/safety", h.p5aRead(h.p5aSafety))
	g.GET("/wwtp/production", h.p5aRead(h.p5aProduction))
	g.GET("/wwtp/shift", h.p5aRead(h.p5aShift))
	g.GET("/wwtp/control", h.p5aRead(func(q p5aQuery) ([]gin.H, error) {
		var rows []gin.H
		for _, p := range q.plants {
			rows = append(rows, gin.H{"plantId": p.ID, "name": p.ShortName, "loops": p5aControl(p.ID, q.now), "persisted": false})
		}
		return rows, nil
	}))
}

type p5aQuery struct {
	ids    []uint
	plants []model.Plant
	now    time.Time
	period dsl.TimeRange
}

// 全部读路由共用权限交集。空范围在执行 DSL 或 SQL 之前短路，不能回退到全集团。
func (h *H) p5aRead(read func(p5aQuery) ([]gin.H, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := mw.Get(c).PlantIDs
		if len(ids) == 0 {
			resp.OK(c, gin.H{"rows": []gin.H{}, "caliber": p5aCaliber})
			return
		}
		if raw := c.Query("plantId"); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 {
				resp.Fail(c, 400, "厂站参数无效")
				return
			}
			if !slices.Contains(ids, uint(id)) {
				resp.Fail(c, 403, "无权访问该厂站")
				return
			}
			ids = []uint{uint(id)}
		}
		now := time.Now().In(ckCST)
		start, end, err := (dsl.TimeRange{Preset: c.DefaultQuery("preset", "last_7d")}).Resolve(now)
		if err != nil {
			resp.Fail(c, 400, "统计周期无效")
			return
		}
		q := p5aQuery{ids: ids, now: now, period: dsl.TimeRange{Start: start, End: end}}
		if err := h.DB.Where("id IN ?", ids).Order("id").Find(&q.plants).Error; err != nil {
			resp.Fail(c, 500, "厂站读取失败")
			return
		}
		rows, err := read(q)
		if err != nil {
			resp.Fail(c, 500, "态势数据读取失败")
			return
		}
		if rows == nil {
			rows = []gin.H{}
		}
		resp.OK(c, gin.H{"rows": rows, "caliber": p5aCaliber, "asOf": now.Format("01-02 15:04")})
	}
}

// 语义层每次最多六项；同一时间窗分两次汇总，按厂站 ID 而不是返回顺序合并。
func (h *H) p5aTotals(ids []uint, period dsl.TimeRange, groups ...[]string) (map[uint]map[string]any, error) {
	byID := map[uint]map[string]any{}
	for _, metrics := range groups {
		result, err := h.run(dsl.Query{GroupBy: "plant", Metrics: metrics, TimeRange: period}, ids)
		if err != nil {
			return nil, err
		}
		for _, r := range result.Rows {
			id, ok := r["plantId"].(uint)
			if !ok {
				continue
			}
			if byID[id] == nil {
				byID[id] = map[string]any{}
			}
			for _, key := range metrics {
				byID[id][key] = r[key]
			}
		}
	}
	return byID, nil
}

func (h *H) p5aResources(q p5aQuery) ([]gin.H, error) {
	byID, err := h.p5aTotals(q.ids, q.period,
		[]string{"inflow", "power", "sludge", "pac", "carbon", "pv_gen"},
		[]string{"power_blower", "power_lift", "power_dewater", "power_dose", "pam", "naclo"},
	)
	if err != nil {
		return nil, err
	}
	var rows []gin.H
	for _, p := range q.plants {
		rows = append(rows, p5aResource(p, byID[p.ID], q.period.End))
	}
	h.t29p5wOverlayResources(q, rows)
	return rows, nil
}

func (h *H) p5aProjects(q p5aQuery) ([]gin.H, error) {
	var projects []CockpitProject
	if err := h.DB.Where("plant_id IN ?", q.ids).Order("plan_end, id").Find(&projects).Error; err != nil {
		return nil, err
	}
	var rows []gin.H
	for _, p := range projects {
		rows = append(rows, p5aProject(p, q.now))
	}
	return rows, nil
}

func (h *H) p5aEquipment(q p5aQuery) ([]gin.H, error) {
	var assets []p5aInspection
	if err := h.DB.Where("plant_id IN ?", q.ids).Order("due").Find(&assets).Error; err != nil {
		return nil, err
	}
	grouped := map[uint][]gin.H{}
	for _, a := range assets {
		due := a.Due.In(ckCST)
		today := time.Date(q.now.Year(), q.now.Month(), q.now.Day(), 0, 0, 0, 0, ckCST)
		days := int(time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, ckCST).Sub(today).Hours() / 24)
		grouped[a.PlantID] = append(grouped[a.PlantID], gin.H{"asset": a.Asset, "due": due.Format("2006-01-02"), "days": days})
	}
	var rows []gin.H
	for _, p := range q.plants {
		wave := p5aWave(p.ID, q.now)
		kw := p.Capacity * (103 + wave*6)
		pf := .94 + .02*wave
		hv, lv := 10.1+.1*wave, 388+6*wave
		rows = append(rows, gin.H{"plantId": p.ID, "name": p.ShortName, "assets": grouped[p.ID],
			"hv": p5aRound(hv), "lv": r1(lv), "highA": r1(kw / math.Sqrt(3) / hv / pf),
			"lowA": r1(kw * 1000 / math.Sqrt(3) / lv / pf), "kw": r1(kw), "pf": p5aRound(pf)})
	}
	return rows, nil
}

func (h *H) p5aSafety(q p5aQuery) ([]gin.H, error) {
	var permits []WwConfinedPermit
	if err := h.DB.Where("plant_id IN ? AND status IN ?", q.ids, []string{"作业中", "待审批"}).Order("start_at desc").Find(&permits).Error; err != nil {
		return nil, err
	}
	var certs []struct {
		PlantID uint
		N       int64
	}
	if err := h.DB.Model(&WwStaff{}).Select("plant_id, count(*) AS n").Where("plant_id IN ? AND cert_expire >= ? AND cert_expire < ?", q.ids, q.now, q.now.AddDate(0, 0, 60)).Group("plant_id").Scan(&certs).Error; err != nil {
		return nil, err
	}
	counts := map[uint]int64{}
	for _, c := range certs {
		counts[c.PlantID] = c.N
	}
	tickets := map[uint][]gin.H{}
	for _, t := range permits {
		wave := p5aWave(t.ID, q.now)
		zone := "入口等候区"
		fence := "待入场"
		if t.Status == "作业中" {
			zone = t.Place
			fence = "围栏内"
			if wave > .65 {
				zone = "相邻设备区"
				fence = "越界告警"
			}
		}
		tickets[t.PlantID] = append(tickets[t.PlantID], gin.H{"code": t.Code, "status": t.Status, "place": t.Place,
			"worker": t.Applicant, "guardian": t.Guardian, "zone": zone, "fence": fence,
			"o2": r1(20.6 + .2*wave), "h2s": r1(2 + wave), "ch4": r1(3 + 2*wave), "co": r1(5 + wave)})
	}
	var rows []gin.H
	for _, p := range q.plants {
		var points []gin.H
		for i := 59; i >= 0; i-- {
			t := q.now.Add(-time.Duration(i) * time.Minute)
			w := p5aWave(p.ID, t)
			points = append(points, gin.H{"time": t.Format("15:04"), "h2s": p5aRound(.031 + .012*w), "nh3": p5aRound(.65 + .17*p5aWave(p.ID+1, t))})
		}
		fan := "1# 运行 · 2# 备用"
		if p5aWave(p.ID, q.now) > .5 {
			fan = "1#、2# 运行"
		}
		rows = append(rows, gin.H{"plantId": p.ID, "name": p.ShortName, "points": points, "fan": fan, "expiring": counts[p.ID], "tickets": tickets[p.ID]})
	}
	return rows, nil
}

func (h *H) p5aProduction(q p5aQuery) ([]gin.H, error) {
	// 24h 回用与现有 W07 水量平衡采用相同系数。周报取滚动七天。
	day, err := h.p5aTotals(q.ids, dsl.TimeRange{Start: q.now.Add(-24 * time.Hour), End: q.now}, []string{"inflow"})
	if err != nil {
		return nil, err
	}
	week, err := h.p5aTotals(q.ids, dsl.TimeRange{Start: q.now.Add(-168 * time.Hour), End: q.now}, []string{"inflow", "pac", "carbon"})
	if err != nil {
		return nil, err
	}
	var rows []gin.H
	for _, p := range q.plants {
		wave := p5aWave(p.ID, q.now)
		in, _ := day[p.ID]["inflow"].(float64)
		reuse := math.Round(in * .028)
		a, b := math.Round(reuse*.52), math.Round(reuse*.31)
		r := gin.H{"plantId": p.ID, "name": p.ShortName, "process": p.Process, "reuse": reuse,
			"turbidity": r1(1.6 + .4*wave), "chlorine": p5aRound(.42 + .08*wave),
			"industrial": a, "landscape": b, "street": reuse - a - b}
		flow, _ := week[p.ID]["inflow"].(float64)
		if flow > 0 {
			pac, _ := week[p.ID]["pac"].(float64)
			carbon, _ := week[p.ID]["carbon"].(float64)
			powder := r1(5 + 1.5*p5aWave(p.ID, q.now.Truncate(24*time.Hour)))
			r["powder"] = powder
			r["powderKg"] = r1(powder * flow / 1000)
			r["pac"] = r1(pac * 1000 / flow)
			r["carbon"] = r1(carbon * 1000 / flow)
			r["diagnosis"] = "投加平稳，维持烧杯试验复核"
			if powder > 6 || (pac+carbon)*1000/flow > 40 {
				r["diagnosis"] = "单耗偏高，复核原水负荷、计量泵标定及吸附试验"
			}
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func (h *H) p5aShift(q p5aQuery) ([]gin.H, error) {
	start := time.Date(q.now.Year(), q.now.Month(), q.now.Day(), q.now.Hour()/8*8, 0, 0, 0, ckCST)
	rows := make([]gin.H, len(q.plants))
	for i, p := range q.plants {
		rows[i] = gin.H{"plantId": p.ID, "name": p.ShortName, "from": start.Format("15:04"), "to": start.Add(8 * time.Hour).Format("15:04")}
	}
	for _, s := range []struct {
		key    string
		model  any
		filter string
		args   []any
	}{
		{"exceptions", &model.Alarm{}, "created_at BETWEEN ? AND ?", []any{start, q.now}},
		{"open", &model.Alarm{}, "status <> ?", []any{"closed"}},
		{"adopted", &WwControlLog{}, "mode = ? AND created_at BETWEEN ? AND ?", []any{"采纳建议", start, q.now}},
		{"pending", &model.WorkOrder{}, "status IN ?", []any{[]string{"pending", "processing", "review"}}},
	} {
		var groups []struct {
			PlantID uint
			N       int64
		}
		if err := h.DB.Model(s.model).Select("plant_id, count(*) AS n").Where("plant_id IN ?", q.ids).Where(s.filter, s.args...).Group("plant_id").Scan(&groups).Error; err != nil {
			return nil, err
		}
		byID := map[uint]int64{}
		for _, g := range groups {
			byID[g.PlantID] = g.N
		}
		for i, p := range q.plants {
			rows[i][s.key] = byID[p.ID]
		}
	}
	return rows, nil
}

// 结算仅取同一统计期的水量和污染物。按日校核出水四项，避免超出 DSL 单次六指标上限。
func (h *H) p5aSettlement(q p5aQuery) ([]gin.H, error) {
	totals, err := h.p5aTotals(q.ids, q.period, []string{"inflow", "cod_in", "cod_out", "nh3_in", "nh3_out"})
	if err != nil {
		return nil, err
	}
	var rules []CkSettlementRule
	if err := h.DB.Where("plant_id IN ?", q.ids).Find(&rules).Error; err != nil {
		return nil, err
	}
	byID := map[uint]CkSettlementRule{}
	for _, rule := range rules {
		byID[rule.PlantID] = rule
	}
	var scores []BizAssessScore
	if err := h.DB.Where("plant_id IN ? AND month <= ?", q.ids, q.period.End.Add(-time.Nanosecond).Format("2006-01")).Order("month, id").Find(&scores).Error; err != nil {
		return nil, err
	}
	grades := map[uint]string{}
	for _, s := range scores {
		grades[s.PlantID] = s.Grade
	}
	permits, limits := h.ckPermitsByPlant(q.ids), h.ckMetricDefLimits()
	var rows []gin.H
	for _, p := range q.plants {
		daily, err := h.run(dsl.Query{Metrics: complianceCodes, GroupBy: "time", Granularity: "day", TimeRange: q.period}, []uint{p.ID})
		if err != nil {
			return nil, err
		}
		over, measured := 0, 0
		for _, d := range daily.Rows {
			valid, exceeded := true, false
			for _, code := range complianceCodes {
				limit, _ := mdPermitDailyInstant(permits, p.ID, code, limits[code])
				v, ok := d[code].(float64)
				if !ok || limit <= 0 {
					valid = false
					break
				}
				if v > limit {
					exceeded = true
				}
			}
			if valid {
				measured++
				if exceeded {
					over++
				}
			}
		}
		rows = append(rows, p5aBill(p, byID[p.ID], grades[p.ID], totals[p.ID], measured, over))
	}
	return rows, nil
}
