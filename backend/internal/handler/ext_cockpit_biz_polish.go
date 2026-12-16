package handler

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/model"
)

// PolishCockpitDemoData normalizes seeded cockpit demo data and is safe to rerun.
func PolishCockpitDemoData(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("nil database")
	}
	if err := db.AutoMigrate(&CockpitProject{}, &SafetyHazard{}, &SafetyPermit{}, &SafetyChemical{}, &HydReservoir{}, &model.Device{}, &model.Alarm{}, &model.MetricPoint{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Find(&plants).Error; err != nil {
			return err
		}
		if len(plants) > 0 {
			var n int64
			if err := tx.Model(&CockpitProject{}).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				(&H{DB: tx}).genProjects()
			}
			if err := tx.Model(&SafetyHazard{}).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				(&H{DB: tx}).genSafety()
			}
		}
		if err := polishMetricPoints(tx, plants); err != nil {
			return err
		}
		if err := polishAlarmsAndDevices(tx); err != nil {
			return err
		}
		if err := polishReservoirs(tx); err != nil {
			return err
		}
		if err := polishHazards(tx, plants); err != nil {
			return err
		}
		return polishProjects(tx)
	})
}

func polishMetricPoints(tx *gorm.DB, plants []model.Plant) error {
	if !tx.Migrator().HasTable(&model.MetricPoint{}) {
		return nil
	}
	now := time.Now().Truncate(time.Hour)
	start := now.AddDate(0, 0, -30)
	var points []model.MetricPoint
	if err := tx.Where("ts >= ? AND ts < ?", start, now.Add(time.Hour)).Find(&points).Error; err != nil {
		return err
	}
	byKey := make(map[string]model.MetricPoint, len(points))
	for _, p := range points {
		byKey[fmt.Sprintf("%d/%s/%d", p.PlantID, p.Code, p.TS.Unix())] = p
	}
	metrics := []string{"inflow", "cod_in", "bod_in", "nh3_in", "tn_in", "tp_in", "cod_out", "nh3_out", "tn_out", "tp_out", "do_avg", "mlss", "power", "pac", "carbon", "sludge"}
	batch := make([]model.MetricPoint, 0, 2000)
	for _, pl := range plants {
		kwh, drug := plantProcessRates(pl)
		for t := start; t.Before(now); t = t.Add(time.Hour) {
			daily := .875
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				daily = .85
			}
			dayIdx := float64(t.YearDay())
			dayWave := 1 + 0.018*math.Sin(dayIdx*0.65+float64(pl.ID)*0.9) + stableNoise(pl.ID, t.Truncate(24*time.Hour), 11)*0.014
			drugWave := 1 + 0.024*math.Cos(dayIdx*0.55+float64(pl.ID)*1.1) + stableNoise(pl.ID, t.Truncate(24*time.Hour), 12)*0.018
			flow := pl.Capacity * 10000 / 24 * (daily + .045*math.Sin(float64(t.Hour())/24*2*math.Pi) + stableNoise(pl.ID, t, 0)*.018)
			cod, nh3 := 300+stableNoise(pl.ID, t, 1)*18, 31+stableNoise(pl.ID, t, 2)*2.4
			codOut, nh3Out := 14+stableNoise(pl.ID, t, 4)*2, .34+stableNoise(pl.ID, t, 5)*.08
			if strings.Contains(strings.ToUpper(pl.Process), "MBR") {
				codOut, nh3Out = 10.8+stableNoise(pl.ID, t, 4)*.6, .24+stableNoise(pl.ID, t, 5)*.05
			}
			vals := map[string]float64{"inflow": flow, "cod_in": cod, "bod_in": cod * 0.48, "nh3_in": nh3, "tn_in": nh3 * 1.35, "tp_in": 4 + stableNoise(pl.ID, t, 3)*.3, "cod_out": codOut, "nh3_out": nh3Out, "tn_out": 6.5 + stableNoise(pl.ID, t, 6)*.5, "tp_out": .12 + stableNoise(pl.ID, t, 7)*.025, "do_avg": 2 + stableNoise(pl.ID, t, 8)*.2, "mlss": 4000 + stableNoise(pl.ID, t, 9)*250, "power": flow * kwh * dayWave, "pac": flow * drug * drugWave / 1000 * .38, "carbon": flow * drug * drugWave / 1000 * .62, "sludge": flow * .00072}
			for _, code := range metrics {
				key := fmt.Sprintf("%d/%s/%d", pl.ID, code, t.Unix())
				point := model.MetricPoint{PlantID: pl.ID, Code: code, TS: t, Value: math.Round(vals[code]*1000) / 1000}
				if old, ok := byKey[key]; ok {
					point.ID = old.ID
				}
				batch = append(batch, point)
			}
		}
	}
	for len(batch) > 0 {
		n := len(batch)
		if n > 1000 {
			n = 1000
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, UpdateAll: true}).Create(batch[:n]).Error; err != nil {
			return err
		}
		batch = batch[n:]
	}
	return nil
}
func plantProcessRates(p model.Plant) (float64, float64) {
	s := strings.ToUpper(p.Process + " " + p.ShortName + " " + p.Name)
	switch {
	case strings.Contains(s, "AGS") || strings.Contains(s, "颗粒"):
		return .212, 30
	case strings.Contains(s, "MBR"):
		return .315, 31
	case strings.Contains(s, "MBBR") || strings.Contains(s, "IFAS"):
		return .252, 33
	case p.Capacity >= 20:
		return .249, 32
	case p.Capacity <= 5:
		return .297, 34
	case strings.Contains(s, "运河南"):
		return .269, 33
	case strings.Contains(s, "平江"):
		return .275, 34
	default:
		return .268, 33
	}
}
func stableNoise(id uint, t time.Time, salt int) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(fmt.Sprintf("%d/%d/%d", id, t.Unix()/3600, salt)))
	return float64(h.Sum32()%10001)/10000 - .5
}

func polishAlarmsAndDevices(tx *gorm.DB) error {
	if tx.Migrator().HasTable(&model.Device{}) {
		var devs []model.Device
		if err := tx.Order("id").Find(&devs).Error; err != nil {
			return err
		}
		for _, d := range devs {
			status := "running"
			health := 97.5 + float64(d.ID%25)/10
			if d.ID%263 == 0 {
				status = "fault"
				health = 65
			} else if d.ID%37 == 0 {
				status = "maintain"
			}
			if err := tx.Model(&model.Device{}).Where("id = ?", d.ID).Updates(map[string]any{"status": status, "health": health}).Error; err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable(&model.Alarm{}) {
		var alarms []model.Alarm
		if err := tx.Order("id").Find(&alarms).Error; err != nil {
			return err
		}
		now := time.Now()
		for i, a := range alarms {
			st := "closed"
			var closed *time.Time
			if i < 24 {
				st = []string{"open", "ack", "open"}[i%3]
			} else {
				v := now.Add(-time.Duration(i%72+1) * time.Hour)
				closed = &v
			}
			if err := tx.Model(&model.Alarm{}).Where("id = ?", a.ID).Updates(map[string]any{"status": st, "closed_at": closed}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
func polishReservoirs(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&HydReservoir{}) {
		return nil
	}
	var rs []HydReservoir
	if err := tx.Order("id").Find(&rs).Error; err != nil {
		return err
	}
	for i, r := range rs {
		gap := .9 + float64(i%8)*.11
		rise := .004 + float64(i%4)*.001
		if i >= 10 {
			gap = -(.18 + float64(i%3)*.06)
			rise = .008
		}
		if err := tx.Model(&HydReservoir{}).Where("id = ?", r.ID).Updates(map[string]any{"base_lv": r.FloodLimit - gap, "rise": rise}).Error; err != nil {
			return err
		}
	}
	return nil
}
func polishHazards(tx *gorm.DB, plants []model.Plant) error {
	if len(plants) == 0 {
		return nil
	}
	var rows []SafetyHazard
	if err := tx.Order("id").Find(&rows).Error; err != nil {
		return err
	}
	now := time.Now()
	topics := []struct{ cat, loc, title, measure string }{{"有限空间", "进水泵房集水井", "集水井作业口气体检测记录未及时更新", "复测氧气、硫化氢和可燃气体并上传作业票附件"}, {"危化品", "次氯酸钠加药间", "储罐围堰排液阀铅封缺失", "恢复铅封并核对围堰防渗及巡检记录"}, {"爆管抢修", "DN800进水干管K2+140", "抢修围挡外侧临时旁通软管防脱卡箍松动", "停泵卸压后更换卡箍并开展压力复核"}, {"城市内涝", "厂区西侧低洼泵站", "强降雨前备用泵自动切换试验未留痕", "完成双电源切换试验并复核备用泵启停液位"}}
	totalHazards := maxInt(36, len(rows))
	openTarget := totalHazards / 10
	if openTarget < 4 {
		openTarget = 4
	}
	if openTarget > 10 {
		openTarget = 10
	}
	for i := 0; i < totalHazards; i++ {
		p := plants[i%len(plants)]
		x := topics[i%len(topics)]
		var row SafetyHazard
		if i < len(rows) {
			row = rows[i]
		} else {
			row.Code = fmt.Sprintf("POLISH-%04d", i+1)
		}
		found := now.AddDate(0, 0, -(i%45 + 1))
		status := "已闭环"
		var closed *time.Time
		deadline := found.AddDate(0, 0, 15)
		if i < 3 {
			status = "整改中"
			deadline = now.AddDate(0, 0, -i-1)
		} else if i < openTarget {
			status = "待整改"
			deadline = now.AddDate(0, 0, 5+(i%5)*2)
		} else {
			v := found.AddDate(0, 0, 2+i%7)
			closed = &v
		}
		updates := map[string]any{"plant_id": p.ID, "category": x.cat, "level": []string{"重大", "较大", "一般", "一般"}[i%4], "location": fmt.Sprintf("%s·%s", p.ShortName, x.loc), "title": fmt.Sprintf("%s：%s（隐患点%02d）", p.ShortName, x.title, i+1), "finder": "运行班长", "owner": "安全专员", "found_at": found, "deadline": deadline, "status": status, "measure": x.measure, "closed_at": closed}
		if row.ID == 0 {
			row.Code = fmt.Sprintf("POLISH-%04d", i+1)
			row.PlantID = p.ID
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if err := tx.Model(&SafetyHazard{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
				return err
			}
		} else if err := tx.Model(&SafetyHazard{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}
func polishProjects(tx *gorm.DB) error {
	var rows []CockpitProject
	if err := tx.Order("id").Find(&rows).Error; err != nil {
		return err
	}
	riskCount := 0
	for i, p := range rows {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = fmt.Sprintf("%s片区管网修复工程", p.Code)
		}
		suffix := fmt.Sprintf("（%s）", p.Code)
		name = strings.TrimSuffix(name, suffix)
		name = strings.TrimSuffix(name, "（二期）")
		name += suffix
		progress := math.Min(99, float64((i*17+35)%95+5))
		status := p.Status
		if status == "" {
			status = "在建"
		}
		start, planEnd, actEnd := p.Start, p.PlanEnd, p.ActEnd
		note := p.Note
		if status == "完工" {
			progress = 100
			if start.IsZero() {
				start = time.Now().AddDate(0, -1, 0)
			}
			planEnd = time.Now().AddDate(0, 0, -7)
			completed := planEnd.AddDate(0, 0, 2)
			actEnd = &completed
		} else if status == "在建" || status == "验收" {
			start, planEnd = time.Now().AddDate(0, 0, -90), time.Now().AddDate(0, 0, 150)
			progress = 50
			if status == "验收" {
				progress = 97
			}
		}
		if (status == "在建" || status == "验收") && riskCount < 3 {
			riskCount++
			note = "关键路径：涉铁路顶管审批，需完成专项方案审查"
			if riskCount%2 == 0 {
				note = "卡点：老旧管线迁改窗口需与道路施工统筹"
			}
			planEnd = time.Now().AddDate(0, 0, -5)
			progress = 20
		}
		if err := tx.Model(&CockpitProject{}).Where("id = ?", p.ID).Updates(map[string]any{"name": name, "progress": progress, "note": note, "status": status, "start": start, "plan_end": planEnd, "act_end": actEnd}).Error; err != nil {
			return err
		}
	}
	return nil
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
