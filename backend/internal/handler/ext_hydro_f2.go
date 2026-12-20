package handler

// ext_hydro_f2.go 水利 T25 第 4 批 F2：堤防警戒/保证、四预、演进剖面、生态流量。
// 路由在本文件 init 自注册，不改 hydMigrate。静态台账一次性写入 hyd_f2_*（sw_migrations: t25_hydro_f2_seed）；
// 水位、流量、洪量、预演与达标率读时按对象 ID + 时间推算，不落时序库。

import (
	"fmt"
	"log"
	"math/rand"
	"sort"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	hydF2MigKey   = "t25_hydro_f2_seed"
	hydF2Caliber  = "演示口径，非考核"
	hydF2Note     = "演示口径，非考核。警戒、保证、堤顶、断面里程、预案条款和生态流量批准值是固定台账；水位、流量、洪量、预演和达标率按对象与时间读时推算，不作为考核。险情上报在业务系统，确认启动沿用已有应急响应接口，草稿不写库。"
	hydF2WarnRule = "预警等级与防汛总览同一套规则：Ⅰ级为未来 24 h 雨量≥100 mm 或超保证≥2 段；Ⅱ级为暴雨且超限对象≥3，或超保证≥1 段；Ⅲ级为暴雨或超限对象≥2；Ⅳ级为大雨、有超限对象，或近 24 h 暴雨。超限取实况与未来 24 h 最高水位的并集，一段超保证只计入超保证、不重复计入超警戒。"
	hydF2EcoRule  = "瞬时达标率 = 近 24 小时逐时流量不低于批准下限的小时占比；日均达标率 = 近 7 日日均流量不低于批准下限的天数占比。批准下限来自台账，流量为读时推算。"
	hydF2ProfRule = "当前水位是所选时刻的读时水位，预报最高水位是该时刻之后 24 小时内的最高水位。警戒水位与堤顶高程来自断面台账。里程沿河道自上游向下游增加。"
	hydF2DefRule  = "距警戒 = 警戒水位 − 当前水位（m），正值表示尚未到达，负值表示已经超出；距保证同理。当前水位为读时推算。"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/hydro")
		g.GET("/levee/defense", h.hydF2LeveeDefense)
		g.GET("/flood/forecast", h.hydF2Forecast)
		g.GET("/flood/rehearsal", h.hydF2Rehearsal)
		g.POST("/flood/draft", h.hydF2Draft)
		g.GET("/flood/profile", h.hydF2Profile)
		g.GET("/flood/eco", h.hydF2Eco)
		hydF2Migrate(h)
	})
}

// HydF2LeveeFeat 堤段警戒、保证与堤顶（不改 hyd_levees）
type HydF2LeveeFeat struct {
	model.Base
	SupOrgRef
	LeveeID   uint    `gorm:"uniqueIndex" json:"leveeId"`
	Code      string  `gorm:"size:32" json:"code"`
	Name      string  `gorm:"size:64" json:"name"`
	River     string  `gorm:"size:32" json:"river"`
	LengthKm  float64 `json:"lengthKm"`
	StationID uint    `json:"stationId"`
	BaseLv    float64 `json:"baseLv"`
	Warn      float64 `json:"warn"`
	Guard     float64 `json:"guard"`
	Crest     float64 `json:"crest"`
	Rise      float64 `json:"rise"`
}

func (HydF2LeveeFeat) TableName() string { return "hyd_f2_levee_feats" }

// HydF2Section 河道断面（里程、警戒、堤顶）
type HydF2Section struct {
	model.Base
	SupOrgRef
	LeveeID   uint    `gorm:"index" json:"leveeId"`
	Code      string  `gorm:"size:32" json:"code"`
	Name      string  `gorm:"size:128" json:"name"`
	River     string  `gorm:"size:32;index" json:"river"`
	Chainage  float64 `json:"chainage"`
	StationID uint    `json:"stationId"`
	BaseLv    float64 `json:"baseLv"`
	Rise      float64 `json:"rise"`
	Warn      float64 `json:"warn"`
	Crest     float64 `json:"crest"`
}

func (HydF2Section) TableName() string { return "hyd_f2_sections" }

// HydF2Plan 预演方案模板。Drop 为从预报过程水位上减去的米数，三者严格递增，保证方案结果单调。
type HydF2Plan struct {
	model.Base
	SupOrgRef
	Code  string  `gorm:"size:16;index" json:"code"`
	Name  string  `gorm:"size:32" json:"name"`
	Works string  `gorm:"size:128" json:"works"`
	Drop  float64 `json:"drop"`
	Sort  int     `json:"sort"`
}

func (HydF2Plan) TableName() string { return "hyd_f2_plans" }

// HydF2PlanClause 预案条款。Level=0 表示各级都适用，Scheme 为空表示各方案都适用。
type HydF2PlanClause struct {
	model.Base
	SupOrgRef
	Scheme string `gorm:"size:16;index" json:"scheme"`
	Level  int    `json:"level"`
	No     string `gorm:"size:16" json:"no"`
	Title  string `gorm:"size:64" json:"title"`
	Body   string `gorm:"size:512" json:"body"`
	Sort   int    `json:"sort"`
}

func (HydF2PlanClause) TableName() string { return "hyd_f2_plan_clauses" }

// HydF2EcoLimit 控制断面批准生态流量下限
type HydF2EcoLimit struct {
	model.Base
	SupOrgRef
	SectionID uint    `gorm:"index" json:"sectionId"`
	Code      string  `gorm:"size:32" json:"code"`
	Name      string  `gorm:"size:128" json:"name"`
	River     string  `gorm:"size:32" json:"river"`
	Chainage  float64 `json:"chainage"`
	LimitQ    float64 `json:"limitQ"`
	BaseQ     float64 `json:"baseQ"`
	Gain      float64 `json:"gain"`
	StationID uint    `json:"stationId"`
}

func (HydF2EcoLimit) TableName() string { return "hyd_f2_eco_limits" }

type hydF2SchemeDef struct {
	Code, Name, Works string
	Drop              float64
	Sort              int
}

// 削减值严格递增：维持现状 < 预泄腾库 < 启用蓄滞（水位更低、超警更短）。
var hydF2SchemeDefs = []hydF2SchemeDef{
	{"keep", "维持现状", "不新增工程，维持现有闸门与水库调度", 0, 1},
	{"pre", "预泄腾库", "水库泄洪闸预泄腾库", 0.25, 2},
	{"store", "启用蓄滞", "分洪闸与蓄滞洪区", 0.45, 3},
}

var hydF2ClauseTpls = []struct {
	Scheme, No, Title, Body string
	Level, Sort             int
}{
	{"", "YJ-4.1", "Ⅳ级监视", "未来 24 小时降雨或水位接近警戒时，值班到岗，巡堤每 4 小时一次，水库按汛限控制。", 4, 1},
	{"", "YJ-3.1", "Ⅲ级加强", "出现超警戒堤段或预报暴雨时，巡堤每 2 小时一次，抢险队伍集结，排涝泵站预降内河。", 3, 2},
	{"", "YJ-2.1", "Ⅱ级坐镇", "出现超保证堤段或预报大暴雨时，防指领导坐镇，低洼区做好转移准备，水库按设计标准预泄。", 2, 3},
	{"", "YJ-1.1", "Ⅰ级全员", "多段超保证或特大暴雨时全员 24 小时值守，必要时启用蓄滞洪区并组织转移。", 1, 4},
	{"keep", "YA-1.1", "维持现状", "不新开闸门、不启用蓄滞，按现有水库和闸门调度执行，并加密监视关键断面。", 0, 5},
	{"pre", "YA-2.1", "预泄腾库", "洪峰前将水库降至汛限以下，下游节制闸配合预排，以降低关键断面最高水位、缩短超警时间。", 0, 6},
	{"store", "YA-3.1", "启用蓄滞", "开启分洪闸向蓄滞洪区进洪，控制关键断面水位，优先保护已经或即将超保证的堤段。", 0, 7},
	{"", "YA-5.1", "报送与边界", "水位与险情每小时报送防指。险情上报、处置和销号仍在业务系统，驾驶舱只展示态势。", 0, 8},
}

func hydF2Migrate(h *H) {
	if err := h.DB.AutoMigrate(&HydF2LeveeFeat{}, &HydF2Section{}, &HydF2Plan{}, &HydF2PlanClause{}, &HydF2EcoLimit{}); err != nil {
		log.Printf("[hydro-f2] automigrate: %v", err)
		return
	}
	if err := h.DB.AutoMigrate(&SwMigration{}); err != nil {
		log.Printf("[hydro-f2] migration table: %v", err)
		return
	}
	// 关闭演示数据开关时跳过播种，且不写入 sw_migrations 键。
	if !h.DemoSeedEnabled() {
		return
	}
	var n int64
	if err := h.DB.Model(&HydLevee{}).Count(&n).Error; err != nil {
		log.Printf("[hydro-f2] levees: %v", err)
		return
	}
	if n == 0 {
		log.Printf("[hydro-f2] skip seed until levees exist")
		return
	}
	if _, err := h.migrateOnce(hydF2MigKey, hydF2Seed); err != nil {
		log.Printf("[hydro-f2] seed: %v", err)
	}
}

func hydF2Seed(tx *gorm.DB) error {
	var exist int64
	if err := tx.Model(&HydF2LeveeFeat{}).Count(&exist).Error; err != nil {
		return err
	}
	if exist > 0 {
		return nil
	}
	var lvs []HydLevee
	if err := tx.Order("id").Find(&lvs).Error; err != nil {
		return err
	}
	if len(lvs) > 40 {
		log.Printf("[hydro-f2] cap levees %d -> 40", len(lvs))
		lvs = lvs[:40]
	}
	r := rand.New(rand.NewSource(20261212))
	seenPlant := map[uint]bool{}
	cursor := map[string]float64{}
	for _, lv := range lvs {
		if err := tx.Create(&HydF2LeveeFeat{
			SupOrgRef: lv.SupOrgRef, LeveeID: lv.ID, Code: lv.Code, Name: lv.Name, River: lv.River,
			LengthKm: lv.LengthKm, StationID: lv.StationID, BaseLv: lv.BaseLv, Warn: lv.Warn, Guard: lv.Guard, Crest: lv.Crest, Rise: lv.Rise,
		}).Error; err != nil {
			return err
		}
		span := lv.LengthKm
		if span < 1 {
			span = 1
		}
		start := cursor[lv.River]
		shift := r.Float64() * 0.05
		limit := supR(1.5+r.Float64()*4, 2)
		base := supR(limit*(0.55+r.Float64()*0.7), 2)
		gain := supR(0.015+r.Float64()*0.04, 3)
		var last HydF2Section
		for i := 0; i < 4; i++ {
			ch := supR(start+shift+span*float64(i)/3, 2)
			sec := HydF2Section{
				SupOrgRef: lv.SupOrgRef, LeveeID: lv.ID, Code: fmt.Sprintf("DM-%d-%d", lv.ID, i+1),
				Name: fmt.Sprintf("%s K%.2f", lv.Name, ch), River: lv.River, Chainage: ch, StationID: lv.StationID,
				BaseLv: supR(lv.BaseLv-0.04*float64(i), 2), Rise: lv.Rise, Warn: lv.Warn, Crest: lv.Crest,
			}
			if err := tx.Create(&sec).Error; err != nil {
				return err
			}
			last = sec
		}
		cursor[lv.River] = supR(start+span+0.2, 2)
		if err := tx.Create(&HydF2EcoLimit{
			SupOrgRef: lv.SupOrgRef, SectionID: last.ID, Code: fmt.Sprintf("STQ-%d", lv.ID),
			Name: lv.Name + "控制断面", River: lv.River, Chainage: last.Chainage, LimitQ: limit, BaseQ: base, Gain: gain, StationID: lv.StationID,
		}).Error; err != nil {
			return err
		}
		if seenPlant[lv.PlantID] {
			continue
		}
		seenPlant[lv.PlantID] = true
		for _, d := range hydF2SchemeDefs {
			if err := tx.Create(&HydF2Plan{
				SupOrgRef: lv.SupOrgRef, Code: d.Code, Name: d.Name, Works: d.Works, Drop: d.Drop, Sort: d.Sort,
			}).Error; err != nil {
				return err
			}
		}
		for _, c := range hydF2ClauseTpls {
			if err := tx.Create(&HydF2PlanClause{
				SupOrgRef: lv.SupOrgRef, Scheme: c.Scheme, Level: c.Level, No: c.No, Title: c.Title, Body: c.Body, Sort: c.Sort,
			}).Error; err != nil {
				return err
			}
		}
	}
	var nFeat, nSec, nPlan, nClause, nEco int64
	tx.Model(&HydF2LeveeFeat{}).Count(&nFeat)
	tx.Model(&HydF2Section{}).Count(&nSec)
	tx.Model(&HydF2Plan{}).Count(&nPlan)
	tx.Model(&HydF2PlanClause{}).Count(&nClause)
	tx.Model(&HydF2EcoLimit{}).Count(&nEco)
	sum := nFeat + nSec + nPlan + nClause + nEco
	if sum > 1000 {
		return fmt.Errorf("t25 hydro f2 rows %d exceed 1000", sum)
	}
	log.Printf("[hydro-f2] seeded feats=%d sections=%d plans=%d clauses=%d eco=%d", nFeat, nSec, nPlan, nClause, nEco)
	return nil
}

func hydF2Scope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	ids := sc.PlantIDs
	p := sc.Org.Path
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 || p == "" {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ? AND org_path LIKE ?", ids, p+"%")
	}
}

func (h *H) hydF2Duty(c *gin.Context, feats []HydF2LeveeFeat) []string {
	child := h.supChildNamer(mw.Get(c).Org)
	seen := map[string]bool{}
	out := []string{}
	for _, f := range feats {
		n := strings.TrimSpace(child(f.OrgPath))
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	if len(out) == 0 {
		return []string{"属地堤防管理单位"}
	}
	return out
}

func hydF2Clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n])
	}
	return string(r)
}

func hydF2Margins(level, warn, guard float64) (marginWarn, marginGuard float64, overWarn, overGuard bool, state string) {
	marginWarn = supR(warn-level, 2)
	marginGuard = supR(guard-level, 2)
	overWarn = marginWarn < 0
	overGuard = marginGuard < 0
	state = "低于警戒"
	if overGuard {
		state = "超保证"
	} else if overWarn {
		state = "超警戒"
	}
	return
}

func hydF2CountKinds(rows []HydHazard) []gin.H {
	type acc struct{ n, open int }
	m := map[string]*acc{}
	for _, k := range hydHazKinds {
		m[k] = &acc{}
	}
	for _, row := range rows {
		a := m[row.Kind]
		if a == nil {
			continue
		}
		a.n++
		if row.Status != "closed" {
			a.open++
		}
	}
	out := make([]gin.H, 0, len(hydHazKinds))
	for _, k := range hydHazKinds {
		a := m[k]
		out = append(out, gin.H{"kind": k, "n": a.n, "open": a.open})
	}
	return out
}

func hydF2ByLevee(rows []HydHazard, names map[uint]string) []gin.H {
	type acc struct {
		name    string
		n, open int
		kinds   map[string]int
	}
	order := []uint{}
	m := map[uint]*acc{}
	for _, row := range rows {
		if !hydIn(hydHazKinds, row.Kind) {
			continue
		}
		a := m[row.LeveeID]
		if a == nil {
			name := names[row.LeveeID]
			if name == "" {
				name = row.LeveeName
			}
			a = &acc{name: name, kinds: map[string]int{}}
			m[row.LeveeID] = a
			order = append(order, row.LeveeID)
		}
		a.n++
		a.kinds[row.Kind]++
		if row.Status != "closed" {
			a.open++
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		if m[order[i]].n != m[order[j]].n {
			return m[order[i]].n > m[order[j]].n
		}
		return order[i] < order[j]
	})
	out := []gin.H{}
	for _, id := range order {
		a := m[id]
		ks := []gin.H{}
		for _, k := range hydHazKinds {
			if a.kinds[k] == 0 {
				continue
			}
			ks = append(ks, gin.H{"kind": k, "n": a.kinds[k]})
		}
		out = append(out, gin.H{"leveeId": id, "name": a.name, "n": a.n, "open": a.open, "kinds": ks})
	}
	return out
}

func hydF2LeveeLevel(f HydF2LeveeFeat, st HydStation, t time.Time) float64 {
	lv := HydLevee{Base: model.Base{ID: f.LeveeID}, BaseLv: f.BaseLv, Rise: f.Rise}
	return hydLeveeAt(lv, st, t)
}

func hydF2SectionLevel(s HydF2Section, st HydStation, t time.Time) float64 {
	lv := HydLevee{Base: model.Base{ID: s.ID}, BaseLv: s.BaseLv, Rise: s.Rise}
	return hydLeveeAt(lv, st, t)
}

func hydF2Window(s HydF2Section, st HydStation, t time.Time, n int) (nowLv, peak float64, levels []float64) {
	nowLv = hydF2SectionLevel(s, st, t)
	if n < 1 {
		return nowLv, nowLv, []float64{}
	}
	levels = make([]float64, n)
	peak = levels[0]
	for i := 1; i <= n; i++ {
		lv := hydF2SectionLevel(s, st, t.Add(time.Duration(i)*time.Hour))
		levels[i-1] = lv
		if i == 1 || lv > peak {
			peak = lv
		}
	}
	return nowLv, supR(peak, 2), levels
}

func hydF2EvalScheme(levels []float64, warn, drop float64) (maxLevel float64, hours int) {
	if len(levels) == 0 {
		return 0, 0
	}
	maxLevel = levels[0] - drop
	for _, lv := range levels {
		adj := lv - drop
		if adj > maxLevel {
			maxLevel = adj
		}
		if adj > warn {
			hours++
		}
	}
	return supR(maxLevel, 2), hours
}

func hydF2MatchClauses(rows []HydF2PlanClause, level int, scheme string) []HydF2PlanClause {
	seen := map[string]bool{}
	out := []HydF2PlanClause{}
	for _, c := range rows {
		if c.Level != 0 && c.Level != level {
			continue
		}
		if c.Scheme != "" && c.Scheme != scheme {
			continue
		}
		if c.No == "" || seen[c.No] {
			continue
		}
		seen[c.No] = true
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Sort != out[j].Sort {
			return out[i].Sort < out[j].Sort
		}
		return out[i].No < out[j].No
	})
	return out
}

func hydF2Rate(qs []float64, limit float64) float64 {
	if len(qs) == 0 {
		return 0
	}
	ok := 0
	for _, q := range qs {
		if q >= limit-1e-6 {
			ok++
		}
	}
	return supR(float64(ok)*100/float64(len(qs)), 1)
}

func hydF2ClampHour(n int) int {
	if n < -24 {
		return -24
	}
	if n > 72 {
		return 72
	}
	return n
}

func hydF2FlowAt(e HydF2EcoLimit, st HydStation, t time.Time) float64 {
	q := e.BaseQ + e.Gain*hydWet(st, t, 24, 0.9) + 0.08*supNoise(uint64(e.ID)+1201, uint64(supHourIdx(t)))
	if q < 0.05 {
		q = 0.05
	}
	return supR(q, 2)
}

func hydF2UniquePlans(plans []HydF2Plan) []HydF2Plan {
	sort.SliceStable(plans, func(i, j int) bool {
		if plans[i].Sort != plans[j].Sort {
			return plans[i].Sort < plans[j].Sort
		}
		return plans[i].ID < plans[j].ID
	})
	seen := map[string]bool{}
	out := []HydF2Plan{}
	for _, p := range plans {
		if p.Code == "" || seen[p.Code] {
			continue
		}
		seen[p.Code] = true
		out = append(out, p)
	}
	return out
}

func hydF2Models() []gin.H {
	return []gin.H{
		{"code": "cnn", "name": "CNN+Transformer 降雨径流预报", "role": "把降雨过程译成水库和河道的来水过程", "input": "数值降雨预报、前期雨量、当前水位与出库", "output": "未来 24 h / 72 h 入流过程、洪量与峰值", "demo": "演示回代 NSE 0.81", "caliber": hydF2Caliber},
		{"code": "hd", "name": "一二维水动力演进", "role": "把入流沿着河道断面演进出水位", "input": "预报入流、断面里程与堤顶高程、闸门边界", "output": "沿程水位剖面、预报最高水位与超警时长", "demo": "演示回代水位平均绝对误差 0.06 m", "caliber": hydF2Caliber},
		{"code": "rl", "name": "强化学习调度", "role": "在预报和工程约束下比较调度方案", "input": "预报入流、汛限与警戒、可启用工程", "output": "维持现状、预泄腾库、启用蓄滞三类方案的水位与启用工程", "demo": "演示回代可缩短超警历时（示意约三成）", "caliber": hydF2Caliber},
	}
}

func hydF2LvText(level int) string {
	if level <= 0 {
		return "不启动"
	}
	if s, ok := hydLvName[level]; ok {
		return s
	}
	return "不启动"
}
