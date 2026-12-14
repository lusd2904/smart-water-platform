// T25 P5A：仅检定台账落库。分表估算、转运批次和工艺值均在查询时生成。
package handler

import (
	"fmt"
	"math"
	"strings"
	"time"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const p5aCaliber = "演示口径，非考核"
const p5aMigKey = "t25_p5_wwtp_ck_seed"

type p5aInspection struct {
	ID      uint      `gorm:"primaryKey" json:"id"`
	PlantID uint      `gorm:"index" json:"plantId"`
	Asset   string    `gorm:"size:64" json:"asset"`
	Due     time.Time `json:"due"`
}

func (p5aInspection) TableName() string { return "p5_ww_inspections" }

func (h *H) p5aMigrate() error {
	if err := h.DB.AutoMigrate(&p5aInspection{}); err != nil {
		return err
	}
	_, err := h.migrateOnce(p5aMigKey, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&p5aInspection{}).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		var ids []uint
		if err := tx.Model(&model.Plant{}).Order("id").Limit(250).Pluck("id", &ids).Error; err != nil {
			return err
		}
		now := time.Now().In(ckCST)
		rows := make([]p5aInspection, 0, 2*len(ids))
		for _, id := range ids {
			for i, name := range []string{"压力容器 · 空压储气罐", "起重机械 · 泵房桥吊"} {
				rows = append(rows, p5aInspection{PlantID: id, Asset: name, Due: now.AddDate(0, 0, int(id%6)*7-9+i*80)})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.CreateInBatches(rows, 100).Error
	})
	return err
}

func p5aRound(v float64) float64 { return math.Round(v*1000) / 1000 }

// 固定分钟桶保证相同对象在相同采样窗口内跨页面、跨请求一致。
func p5aWave(id uint, t time.Time) float64 {
	return math.Sin(float64(t.Unix()/60)/19 + float64(id)*1.7)
}

// 先用 W11 分项电表，分表不齐才按期末日期与厂站分摊。保留总表与分表的差异供核查。
func p5aResource(p model.Plant, m map[string]any, end time.Time) gin.H {
	get := func(k string) float64 { v, _ := m[k].(float64); return v }
	flow, power, wet := get("inflow"), get("power"), get("sludge")
	digestion := strings.Contains(p.SludgeRoute, "厌氧消化") || strings.Contains(p.SludgeRoute, "沼气发电")
	row := gin.H{
		"plantId": p.ID, "name": p.ShortName, "digestion": digestion, "trips": []gin.H{},
		"inflow": m["inflow"], "power": m["power"], "sludge": m["sludge"],
		"pac": m["pac"], "carbon": m["carbon"], "pv_gen": m["pv_gen"],
	}
	wave := p5aWave(p.ID, end.Truncate(24*time.Hour))
	moisture := r1(77 + wave*2)
	dry := wet * (1 - moisture/100)
	gas, gen := 0., 0.
	if digestion {
		gas = p5aRound(dry * 260)
		gen = p5aRound(gas * 1.8)
	}
	if m["sludge"] != nil {
		row["moisture"], row["dry"] = moisture, p5aRound(dry)
		row["gas"], row["gen"], row["avoidedKg"] = gas, gen, p5aRound(gen*.5703)
		if flow > 0 {
			row["yield"] = p5aRound(dry * 1000 / flow)
		}
	}
	if m["power"] != nil {
		net := math.Max(0, power-get("pv_gen")-gen) * .5703
		row["grossKg"], row["netKg"] = p5aRound(power*.5703), p5aRound(net)
		if flow > 0 {
			row["intensity"] = p5aRound(net / flow)
		}
		blow, lift, dewater, dose := get("power_blower"), get("power_lift"), get("power_dewater"), get("power_dose")
		if m["power_blower"] == nil || m["power_lift"] == nil || m["power_dewater"] == nil || m["power_dose"] == nil {
			row["estimatedPower"] = true
			blow, lift, dewater, dose = p5aRound(power*(.51+.03*wave)), p5aRound(power*.21), p5aRound(power*.12), p5aRound(power*.08)
		}
		other := p5aRound(power - blow - lift - dewater - dose)
		row["electric"] = []float64{blow, lift, dewater, dose, math.Max(0, other)}
		if other < -.001 {
			row["exception"] = "分表合计超总表"
		} else if flow > 0 && power/flow > .33 {
			row["exception"] = "吨水电耗偏高"
		}
	}
	if flow > 0 {
		pac, carbon := get("pac")*1000/flow, get("carbon")*1000/flow
		pam, naclo := get("pam")*1000/flow, get("naclo")*1000/flow
		if m["pam"] == nil {
			pam = wet * 5.2 * 1000 / flow
			row["estimatedDrugs"] = true
		}
		if m["naclo"] == nil {
			naclo = 4 + .7*wave
			row["estimatedDrugs"] = true
		}
		row["drugs"] = []float64{p5aRound(pac), p5aRound(carbon), p5aRound(pam), p5aRound(naclo)}
		if row["exception"] == nil && pac+carbon+pam+naclo > 43 {
			row["exception"] = "吨水药耗偏高"
		}
	}
	if wet > 0 {
		scada := p5aRound(wet * (1 + .018*wave))
		row["scada"] = scada
		row["delta"] = p5aRound(wet - scada)
		var trips []gin.H
		closed := 0
		remaining := wet
		for i, dest := range []string{"园区热电厂 · 焚烧", "建材厂 · 协同处置", "园区热电厂 · 焚烧"} {
			weight := p5aRound(wet * []float64{.43, .35, 0}[i])
			if i == 2 {
				weight = p5aRound(remaining)
			}
			remaining -= weight
			state := "出厂 → 到厂 → 已签收"
			if i == 2 && (int(p.ID)+end.YearDay())%3 != 0 {
				state = "出厂 → 在途"
			} else {
				closed++
			}
			trips = append(trips, gin.H{
				"code":        fmt.Sprintf("LN-%d-%s-%d", p.ID, end.Format("060102"), i+1),
				"destination": dest, "weight": weight, "state": state,
				"time": end.Add(-time.Duration(9-i*4) * time.Hour).Format("01-02 15:04"),
			})
		}
		row["trips"] = trips
		row["closed"] = r1(float64(closed) * 100 / float64(len(trips)))
	}
	return row
}

func p5aProject(p CockpitProject, now time.Time) gin.H {
	end := now
	if p.ActEnd != nil {
		end = *p.ActEnd
	}
	done, lag := 0, 0
	var milestones []gin.H
	for i, label := range []string{"立项", "设计", "施工", "联调", "验收"} {
		threshold := []int{5, 20, 70, 90, 100}[i]
		date := p.Start.Add(p.PlanEnd.Sub(p.Start) / 100 * time.Duration(threshold))
		status := "待完成"
		if p.Progress >= float64(threshold) {
			status = "完成"
			done++
		} else if end.After(date) {
			status = "滞后"
			lag = max(lag, int(math.Ceil(end.Sub(date).Hours()/24)))
		}
		milestones = append(milestones, gin.H{"label": label, "due": date.In(ckCST).Format("2006-01-02"), "status": status})
	}
	if p.ActEnd != nil {
		lag = max(0, int(math.Ceil(end.Sub(p.PlanEnd).Hours()/24)))
	}
	var files []string
	for _, threshold := range []float64{20, 70, 90, 100} {
		switch {
		case p.Progress >= threshold:
			files = append(files, "已入库")
		case p.Progress >= threshold-10:
			files = append(files, "待验收")
		default:
			files = append(files, "未移交")
		}
	}
	return gin.H{"plantId": p.PlantID, "id": p.ID, "name": p.Name, "rate": done * 20, "lag": lag, "milestones": milestones, "files": files}
}

func p5aControl(id uint, now time.Time) []gin.H {
	wave := p5aWave(id, now)
	var rows []gin.H
	for _, loop := range []struct {
		name, unit            string
		lower, upper, suggest float64
	}{
		{"次氯酸钠投加", "mg/L", 1, 6, 3 + wave},
		{"紫外消毒剂量", "mJ/cm²", 20, 60, 40 + 6*wave},
		{"内回流比", "%", 100, 350, 220 + 30*wave},
		{"进水泵组合 · 并联台数", "台", 1, 4, math.Round(2 + wave)},
	} {
		rows = append(rows, gin.H{
			"name": loop.name, "unit": loop.unit, "lower": loop.lower, "upper": loop.upper,
			"suggest": r1(loop.suggest), "persisted": false, "caliber": p5aCaliber,
			"note": "控制日志草稿，仅供复核；不落库、不下发 PLC",
		})
	}
	return rows
}

// 沿用既有按效付费规则的示例系数。缺合同、水量或有效日时不以零元冒充结算。
func p5aBill(p model.Plant, rule CkSettlementRule, grade string, m map[string]any, measured, over int) gin.H {
	factor := map[string]float64{"优秀": 1.02, "良好": 1, "合格": .96, "不合格": .90}[grade]
	if factor == 0 {
		factor = 1
	}
	row := gin.H{"plantId": p.ID, "plantName": p.ShortName, "mode": rule.Mode, "contract": rule.ContractCode, "assessGrade": grade, "assessFactor": factor, "overDays": over, "measuredDays": measured}
	flow, _ := m["inflow"].(float64)
	if flow <= 0 || measured == 0 || rule.BasePrice <= 0 {
		return row
	}
	qualified := flow * float64(measured-over) / float64(measured)
	penalty := float64(over) * rule.PenaltyPerOverDay
	revenue := qualified*rule.BasePrice*factor - penalty
	switch rule.Mode {
	case "按污染物削减量":
		codIn, ok1 := m["cod_in"].(float64)
		codOut, ok2 := m["cod_out"].(float64)
		nIn, ok3 := m["nh3_in"].(float64)
		nOut, ok4 := m["nh3_out"].(float64)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return row
		}
		cod := flow * math.Max(0, codIn-codOut) / 1000
		nh := flow * math.Max(0, nIn-nOut) / 1000
		revenue = (qualified*rule.BasePrice*.7 + cod*rule.CodReducePrice*.25 + nh*rule.Nh3ReducePrice*.18) * factor
	case "基本水量+绩效考核":
		revenue = math.Max(qualified, rule.GuaranteedFlow*1e4*float64(measured)*.85)*rule.BasePrice*factor - penalty
	}
	base := r1(flow * 1.2)
	revenue = r1(math.Max(0, revenue))
	row["baseRevenue"], row["effectRevenue"], row["diff"] = base, revenue, r1(revenue-base)
	return row
}
