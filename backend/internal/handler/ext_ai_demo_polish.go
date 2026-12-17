package handler

import (
	"encoding/json"
	"fmt"
	"sync"

	"swplatform/internal/ai"
	"swplatform/internal/dsl"
	"swplatform/internal/model"

	"gorm.io/gorm"
)

var aiDemoPolishMu sync.Mutex

// PolishAIDemoData creates the small, permission-safe AI catalog used by the
// first-run demonstration. It is deliberately empty when there are no plants.
func PolishAIDemoData(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("nil database")
	}
	aiDemoPolishMu.Lock()
	defer aiDemoPolishMu.Unlock()
	if err := db.AutoMigrate(&AIGenPage{}, &AIAgentReport{}); err != nil {
		return err
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}

	if err := seedAIDemoPages(db, plants); err != nil {
		return err
	}
	return seedAIDemoReports(db, plants)
}

func seedAIDemoPages(db *gorm.DB, plants []model.Plant) error {
	var n int64
	if err := db.Model(&AIGenPage{}).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	plantIDs := make([]uint, 0, len(plants))
	for _, p := range plants {
		plantIDs = append(plantIDs, p.ID)
	}
	creator, orgID := "系统演示", uint(0)
	var user model.User
	if db.Where("org_id IN ?", plantOrgIDs(plants)).Order("id asc").First(&user).Error == nil {
		creator, orgID = user.Name, user.OrgID
	} else if plants[0].OrgID != 0 {
		orgID = plants[0].OrgID
	}
	pages := []struct {
		name, prompt string
		metrics      []string
		title        string
		desc         string
	}{
		{"全集团吨水电耗药耗双控分析页", "全集团吨水电耗与药耗双控分析", []string{"power", "inflow", "pac", "carbon"}, "全集团吨水电耗药耗双控分析", "集团各厂吨水电耗、除磷剂与碳源单耗对比，支持按当前权限实时取数。"},
		{"汛期厂网河溢流联防监控专题页", "汛期厂网河溢流联防监控", []string{"inflow", "cod_in", "cod_out"}, "汛期厂网河溢流联防监控", "联动查看来水、水质与出水趋势，辅助汛期厂网河联合研判。"},
		{"供水 DMA 夜间最小流量跟踪看板", "供水 DMA 夜间最小流量跟踪", []string{"inflow", "power"}, "供水 DMA 夜间最小流量跟踪看板", "跟踪当前视角厂站流量与运行负荷，支持夜间最小流量核查。"},
		{"四工艺出水达标与单耗对比看板", "四工艺出水达标与单耗对比", []string{"cod_out", "nh3_out", "tn_out", "power", "inflow"}, "四工艺出水达标与单耗对比看板", "对比出水达标指标与吨水电耗，服务四类工艺路线运行复盘。"},
	}
	for _, p := range pages {
		sp := ai.PageSpec{Title: p.title, Desc: p.desc, Cols: 2, Rows: 2, Components: []ai.PageComp{
			pageComp("c1", "kpi", "昨日关键指标", 0, 0, dsl.Query{Metrics: p.metrics, PlantIDs: plantIDs, GroupBy: "none", TimeRange: dsl.TimeRange{Preset: "yesterday"}, Chart: "kpi"}),
			pageComp("c2", "line", "近24小时趋势", 1, 0, dsl.Query{Metrics: p.metrics[:aiDemoMin(2, len(p.metrics))], PlantIDs: plantIDs, GroupBy: "time", Granularity: "hour", TimeRange: dsl.TimeRange{Preset: "last_24h"}, Chart: "line"}),
			pageComp("c3", "rank", "近7天各厂对比", 0, 1, dsl.Query{Metrics: []string{p.metrics[0]}, PlantIDs: plantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Order: &dsl.Order{By: p.metrics[0], Desc: true}, Chart: "rank"}),
			pageComp("c4", "table", "近7天明细", 1, 1, dsl.Query{Metrics: p.metrics, PlantIDs: plantIDs, GroupBy: "plant", TimeRange: dsl.TimeRange{Preset: "last_7d"}, Chart: "table"}),
		}}
		raw, err := json.Marshal(sp)
		if err != nil {
			return err
		}
		if err := db.Create(&AIGenPage{Name: p.name, Prompt: p.prompt, Spec: string(raw), Creator: creator, CreatorID: user.ID, OrgID: orgID, IsPublic: true, Comps: len(sp.Components)}).Error; err != nil {
			return err
		}
	}
	return nil
}

func plantOrgIDs(plants []model.Plant) []uint {
	ids := make([]uint, 0, len(plants))
	for _, p := range plants {
		if p.OrgID != 0 {
			ids = append(ids, p.OrgID)
		}
	}
	if len(ids) == 0 {
		ids = append(ids, 0)
	}
	return ids
}

func pageComp(id, typ, title string, x, y int, q dsl.Query) ai.PageComp {
	return ai.PageComp{ID: id, Type: typ, Title: title, X: x, Y: y, W: 1, H: 1, DSL: q}
}

func seedAIDemoReports(db *gorm.DB, plants []model.Plant) error {
	var n int64
	if err := db.Model(&AIAgentReport{}).Count(&n).Error; err != nil {
		return err
	}
	if n >= 6 {
		return nil
	}
	alarms := []model.Alarm{}
	if db.Migrator().HasTable(&model.Alarm{}) {
		if err := db.Order("id asc").Find(&alarms).Error; err != nil {
			return err
		}
	}
	plantName := map[uint]string{}
	for _, p := range plants {
		plantName[p.ID] = p.Name
	}
	templates := []struct {
		agent, category, title, conclusion, opinion, verdict string
		confidence                                           float64
	}{
		{"水质研判智能体", "水质", "出水总氮波动研判", "进水负荷变化叠加碳源投加不足，出水总氮存在接近控制线的风险。", "建议按处置方案复测并核验在线仪表。", "agree", 0.93},
		{"能耗诊断智能体", "能耗", "吨水电耗异常研判", "处理水量基本平稳而用电量抬升，初步判断曝气设定偏高或设备效率下降。", "同意先复核鼓风机工况与 DO 设定。", "agree", 0.89},
		{"设备健康智能体", "设备", "关键设备健康度预警", "振动与运行负荷特征接近历史故障样本，建议切换备用设备并安排点检。", "已纳入设备巡检计划。", "revise", 0.86},
		{"排水户溯源智能体", "排水户", "进水 COD 异常溯源", "夜间进水 COD 偏离日常曲线，需结合排水户在线记录和采样结果核查。", "补充现场取样后再定责。", "revise", 0.81},
		{"管网运行智能体", "管网", "管段过流能力下降研判", "液位持续偏高且流速下降，疑似淤积造成过流能力下降。", "同意安排 CCTV 与清疏复核。", "agree", 0.88},
		{"排口合规智能体", "排口", "旱天排口出流研判", "旱天持续出流需要沿上游管网溯源，优先排查雨污混接和渗漏。", "转巡检组现场核验。", "agree", 0.84},
	}
	for i := int(n); i < len(templates); i++ {
		t := templates[i]
		p := plants[i%len(plants)]
		r := AIAgentReport{PlantID: p.ID, Agent: t.agent, Title: t.title, Conclusion: t.conclusion, Confidence: t.confidence, Opinion: t.opinion, Verdict: t.verdict, Reviewer: "系统演示复核", PlantName: plantName[p.ID]}
		if len(alarms) > 0 {
			a := alarms[i%len(alarms)]
			r.AlarmID, r.PlantID = a.ID, a.PlantID
			if name := plantName[a.PlantID]; name != "" {
				r.PlantName = name
			}
		}
		if err := db.Create(&r).Error; err != nil {
			return err
		}
	}
	return nil
}

func aiDemoMin(a, b int) int {
	if a < b {
		return a
	}
	return b
}
