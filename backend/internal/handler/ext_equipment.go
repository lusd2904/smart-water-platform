package handler

// 设备运维扩展接口（T10）：预测性维护 PHM —— 基于振动趋势线性外推估算剩余寿命
//   GET /devices/:id/phm      单台设备 PHM 结论（剩余寿命、建议、拟合与外推线）
//   GET /devices/phm/rank     数据范围内振动趋势风险排行（按距该机型停机阈值天数升序）
//   GET /devices/vibration-profiles  已配置机型的振动烈度分区（带来源标准）
// 分区只使用已配置的机型标准（ISO 10816-3 / GB/T 29531-2013 刚性支承）。
// 功率或类别对不上配置档的设备不套用 2.3/4.5/7.1 示例区界，也不进入全厂排序。

import (
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	t29eqStdCode = "ISO 10816-3"
	t29eqStdGB   = "GB/T 29531-2013"
	// ISO 10816-3:2009 表 1 / GB/T 29531-2013《泵的振动测量与评价方法》：刚性支承速度有效值区界（mm/s）。
	t29eqGroup1Cite = "ISO 10816-3:2009 / GB/T 29531-2013 表1，第1组（额定功率大于 300 kW），刚性支承，非旋转部件振动速度有效值（mm/s）。区界 A/B=2.3、B/C=4.5、C/D=7.1。柔性支承未配置，不套用 3.5/7.1/11.0。"
	t29eqGroup2Cite = "ISO 10816-3:2009 / GB/T 29531-2013 表1，第2组（15 kW 至 300 kW），刚性支承，非旋转部件振动速度有效值（mm/s）。区界 A/B=1.4、B/C=2.8、C/D=4.5。柔性支承未配置，不套用 2.3/4.5/7.1。"
	t29eqFresh      = 15 * time.Minute
)

type vibrationProfile struct {
	standardCode, machineGroup string
	inspectionStandard         string
	zoneThresholds             gin.H
	tripThreshold              float64
	t29eqConfigured            bool
	t29eqAlarm                 float64
	t29eqCitation              string
}

// t29eqRotatingClass 是已列入 ISO 10816-3 配置档的转动设备类别。
// 关键字与原分组一致；功率不在 15 kW 以上的不视为已配置。
func t29eqRotatingClass(d *model.Device) bool {
	if d == nil {
		return false
	}
	category := strings.ToLower(d.Category + " " + d.Name)
	switch {
	case strings.Contains(category, "blower") || strings.Contains(category, "鼓风") || strings.Contains(category, "centrifuge") || strings.Contains(category, "离心"):
		return true
	case strings.Contains(category, "pump") || strings.Contains(category, "泵"):
		return true
	case strings.Contains(category, "mixer") || strings.Contains(category, "搅拌"):
		return true
	default:
		return false
	}
}

func t29eqUnconfiguredModel() vibrationProfile {
	return vibrationProfile{
		machineGroup:    "非 ISO 10816-3 机型 / 采用专项点检",
		zoneThresholds:  gin.H{"aMax": nil, "bMax": nil, "cMax": nil},
		t29eqConfigured: false,
	}
}

func t29eqRigidProfile(group string, a, b, c float64, citation string) vibrationProfile {
	label := "Group 2 / rigid foundation (power-based profile)"
	if group == "1" {
		label = "Group 1 / rigid foundation (power-based profile)"
	}
	return vibrationProfile{
		standardCode: t29eqStdCode, machineGroup: label,
		zoneThresholds: gin.H{"aMax": a, "bMax": b, "cMax": c}, tripThreshold: c,
		t29eqConfigured: true, t29eqAlarm: b, t29eqCitation: citation,
	}
}

// deviceVibrationProfile 按机型功率给出已配置的烈度区界。
// 类别不识别，或额定功率低于 ISO 10816-3 第 2 组下限（15 kW），视为无配置：
// 不回填示例区界。恰好 300 kW 属于第 2 组，大于 300 kW 属于第 1 组。
func deviceVibrationProfile(d *model.Device) vibrationProfile {
	if !t29eqRotatingClass(d) || d.PowerKW < 15 {
		p := t29eqUnconfiguredModel()
		p.inspectionStandard = deviceInspectionStandard(d)
		return p
	}
	if d.PowerKW > 300 {
		return t29eqRigidProfile("1", 2.3, 4.5, 7.1, t29eqGroup1Cite)
	}
	return t29eqRigidProfile("2", 1.4, 2.8, 4.5, t29eqGroup2Cite)
}

func deviceInspectionStandard(d *model.Device) string {
	if d == nil {
		return "专项点检标准待配置"
	}
	t := strings.ToLower(d.Category + " " + d.Name)
	switch {
	case strings.Contains(t, "仪表") || strings.Contains(t, "液位") || strings.Contains(t, "气体") || strings.Contains(t, "检测") || strings.Contains(t, "流量计"):
		return "在线仪表 · 零点/量程周期校准"
	case strings.Contains(t, "阀") || strings.Contains(t, "控制柜") || strings.Contains(t, "电控"):
		return "电控与执行机构 · 动作响应点检"
	case strings.Contains(t, "格栅") || strings.Contains(t, "输送") || strings.Contains(t, "搅拌") || strings.Contains(t, "推流"):
		return "低速传动 · 电流/扭矩与温升巡检"
	default:
		return "专项点检 · 电流、温升、紧固与动作状态巡检"
	}
}

// deviceHealthGradient spreads legacy demo plateaus into operational bands.
// It only adjusts the two known seed plateaus, leaving measured/custom scores intact.
func deviceHealthGradient(d *model.Device) float64 {
	if d == nil {
		return 0
	}
	seed := uint32(d.ID * 2654435761)
	switch {
	case d.Status == "fault" && d.Health == 65:
		return 58 + float64(seed%101)/10
	case (d.Status == "running" || d.Status == "stopped") && d.Health == 97.5:
		return 88 + float64(seed%101)/10
	case (d.Status == "maintain" || d.Status == "running" || d.Status == "stopped") && d.Health == 65:
		return 72 + float64(seed%121)/10
	default:
		return d.Health
	}
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/devices/:id/phm", h.devicePHM)
		a.GET("/devices/phm/rank", h.devicePHMRank)
		a.GET("/devices/vibration-profiles", h.deviceVibrationProfiles)
		h.eqRegister(a) // 备品备件 / 巡检计划与记录 / 设备 BOM（本文件下半部分）
	})
}

func vibrationProfileView(d model.Device) gin.H {
	p := deviceVibrationProfile(&d)
	if !p.t29eqConfigured {
		return t29eqUnconfiguredView(d)
	}
	return gin.H{
		"deviceId": d.ID, "standardCode": p.standardCode, "machineGroup": p.machineGroup,
		"inspectionStandard": p.inspectionStandard,
		"zoneThresholds":     p.zoneThresholds, "alarmThreshold": p.t29eqAlarm, "tripThreshold": p.tripThreshold,
		"thresholdSource": "standard_profile", "configured": true,
		"standardCitation": p.t29eqCitation, "gbStandard": t29eqStdGB,
		"evaluationQuantity": "velocity_rms", "support": "rigid",
		"isDemo": false, "asOf": nil,
	}
}

func t29eqUnconfiguredView(d model.Device) gin.H {
	return gin.H{
		"deviceId": d.ID, "standardCode": "", "machineGroup": "专项点检（不适用 ISO 10816-3）",
		"inspectionStandard": deviceInspectionStandard(&d),
		"zoneThresholds":     gin.H{"aMax": nil, "bMax": nil, "cMax": nil},
		"alarmThreshold":     nil, "tripThreshold": nil,
		"thresholdSource": "missing", "configured": false,
		"standardCitation": "", "gbStandard": "",
		"source": "missing", "isDemo": false, "asOf": nil,
		"countsAsAlarm": false,
	}
}

func vibrationZoneFor(value float64, profile vibrationProfile) string {
	a, _ := profile.zoneThresholds["aMax"].(float64)
	b, _ := profile.zoneThresholds["bMax"].(float64)
	c, _ := profile.zoneThresholds["cMax"].(float64)
	switch {
	case value <= a:
		return "A"
	case value <= b:
		return "B"
	case value <= c:
		return "C"
	default:
		return "D"
	}
}

// deviceVibrationProfiles returns profiles only for devices in the caller's plant scope.
func (h *H) deviceVibrationProfiles(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	var devices []model.Device
	q := h.DB.Where("plant_id IN ?", ids)
	if raw := c.Query("ids"); raw != "" {
		var deviceIDs []uint
		for _, part := range strings.Split(raw, ",") {
			id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
			if err != nil || id == 0 {
				continue
			}
			deviceIDs = append(deviceIDs, uint(id))
		}
		if len(deviceIDs) == 0 {
			resp.OK(c, gin.H{"list": []gin.H{}})
			return
		}
		q = q.Where("id IN ?", deviceIDs)
	}
	q.Order("id").Limit(500).Find(&devices)
	out := make([]gin.H, 0, len(devices))
	unconfigured := make([]gin.H, 0)
	for _, d := range devices {
		if !deviceVibrationProfile(&d).t29eqConfigured {
			unconfigured = append(unconfigured, t29eqUnconfiguredView(d))
			continue
		}
		out = append(out, vibrationProfileView(d))
	}
	resp.OK(c, gin.H{"list": out, "unconfigured": unconfigured})
}

// linFit 最小二乘：x 为小时偏移，返回斜率、截距、R²
func linFit(xs, ys []float64) (k, b, r2 float64) {
	n := float64(len(xs))
	if n < 2 {
		return 0, 0, 0
	}
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return 0, sy / n, 0
	}
	k = (n*sxy - sx*sy) / den
	b = (sy - k*sx) / n
	my := sy / n
	var ssr, sst float64
	for i := range xs {
		f := k*xs[i] + b
		ssr += (ys[i] - f) * (ys[i] - f)
		sst += (ys[i] - my) * (ys[i] - my)
	}
	if sst > 0 {
		r2 = 1 - ssr/sst
	}
	return
}

func round(v float64, n int) float64 { return httputil.Round(v, n) }

func (h *H) devicePHM(c *gin.Context) {
	d, ok := h.device(c) // 已按 PlantIDs 做数据权限校验
	if !ok {
		return
	}
	resp.OK(c, h.phmCalc(d))
}

// phmCalc 单台设备预测性维护结论
func (h *H) phmCalc(d *model.Device) gin.H {
	profile := deviceVibrationProfile(d)
	if !profile.t29eqConfigured {
		return h.t29eqPhmUnconfigured(d)
	}
	alarmThreshold, tripThreshold := profile.t29eqAlarm, profile.tripThreshold
	var rs []model.DeviceReading
	h.DB.Where("device_id = ? AND code IN ?", d.ID, []string{"vibration", "bearing_temp"}).Order("ts").Find(&rs)
	var vib, tmp []model.DeviceReading
	for _, r := range rs {
		if r.Code == "vibration" {
			vib = append(vib, r)
		} else {
			tmp = append(tmp, r)
		}
	}
	out := gin.H{"deviceId": d.ID, "code": d.Code, "name": d.Name, "health": deviceHealthGradient(d),
		"alarmThreshold": alarmThreshold, "tripThreshold": tripThreshold, "standardCode": profile.standardCode, "machineGroup": profile.machineGroup, "zoneThresholds": profile.zoneThresholds, "thresholdSource": "standard_profile", "configured": true, "standardCitation": profile.t29eqCitation, "gbStandard": t29eqStdGB, "evaluationQuantity": "velocity_rms", "support": "rigid", "isDemo": false, "source": "missing", "asOf": nil, "countsAsAlarm": false, "method": "振动速度有效值 7 天最小二乘线性回归外推。" + profile.t29eqCitation}
	t29eqAttachLatest(out, h.DB, d)
	if len(vib) < 24 {
		// 无在线振动监测：按健康度给出定性结论
		lvl, adv := "normal", []string{"该设备未接入振动在线监测，按健康度与维保周期管理", "建议纳入月度点检，补测振动/温度"}
		if d.Health < 75 {
			lvl = "attention"
			adv = append([]string{fmt.Sprintf("健康度 %.1f 偏低，建议 7 天内安排一次专项点检", d.Health)}, adv...)
		}
		out["hasData"] = false
		out["level"] = lvl
		out["conclusion"] = "无振动在线数据，无法做趋势外推"
		out["advice"] = adv
		return out
	}
	t0 := vib[0].TS
	xs, ys := make([]float64, len(vib)), make([]float64, len(vib))
	for i, r := range vib {
		xs[i] = r.TS.Sub(t0).Hours()
		ys[i] = r.Value
	}
	k, b, r2 := linFit(xs, ys)
	lastX := xs[len(xs)-1]
	cur := k*lastX + b // 拟合当前值（平滑噪声）
	// 近 24h 均值与峰值
	var s24, max24 float64
	n24 := 0
	for i := len(vib) - 1; i >= 0 && xs[i] >= lastX-24; i-- {
		s24 += ys[i]
		n24++
		max24 = math.Max(max24, ys[i])
	}
	avg24 := s24 / float64(n24)
	level := math.Max(cur, avg24)
	slopeDay := k * 24

	// 剩余寿命：外推至停机阈值的天数
	daysTo := func(th float64) float64 {
		if level >= th {
			return 0
		}
		if slopeDay <= 0.001 {
			return -1 // 无上升趋势
		}
		return (th - level) / slopeDay
	}
	dAlarm, dTrip := daysTo(alarmThreshold), daysTo(tripThreshold)

	// 温升趋势作为辅助证据
	var tSlope, tLast float64
	if len(tmp) > 2 {
		tx, ty := make([]float64, len(tmp)), make([]float64, len(tmp))
		for i, r := range tmp {
			tx[i] = r.TS.Sub(t0).Hours()
			ty[i] = r.Value
		}
		tk, tb, _ := linFit(tx, ty)
		tSlope, tLast = tk*24, tk*tx[len(tx)-1]+tb
	}

	lv, concl := "normal", ""
	var adv []string
	switch {
	case level >= tripThreshold:
		lv, concl = "danger", fmt.Sprintf("振动 %.2f mm/s 已超停机阈值 %.1f，存在突发损坏风险", level, tripThreshold)
		adv = []string{"立即切换备用设备并停机检查", "重点检查轴承、联轴器对中、叶轮动平衡", "生成紧急维修工单，24 小时内完成"}
	case level >= alarmThreshold:
		lv, concl = "warning", fmt.Sprintf("振动 %.2f mm/s 已超报警阈值 %.1f", level, alarmThreshold)
		if dTrip > 0 {
			concl += fmt.Sprintf("，按当前趋势约 %.0f 天达到停机阈值", dTrip)
		}
		adv = []string{"72 小时内安排停机检修窗口", "复测振动频谱，排查轴承磨损/不对中/松动", "准备备件（轴承、机封）"}
	case dTrip >= 0 && dTrip < 30:
		lv, concl = "warning", fmt.Sprintf("振动呈上升趋势（+%.3f mm/s/天），预计 %.0f 天后达报警阈值、%.0f 天后达停机阈值", slopeDay, dAlarm, dTrip)
		adv = []string{"本周内安排预防性维修", "加密巡检至每班一次，关注轴承温度", "提前申领备件"}
	case dTrip >= 0 && dTrip < 90:
		lv, concl = "attention", fmt.Sprintf("振动缓慢上升（+%.3f mm/s/天），预计剩余寿命约 %.0f 天", slopeDay, dTrip)
		adv = []string{"纳入下月保养计划", "检查润滑状况，按周跟踪振动趋势"}
	default:
		concl = fmt.Sprintf("振动 %.2f mm/s 处于良好区间，趋势平稳", level)
		if dTrip > 0 {
			concl += fmt.Sprintf("，外推剩余寿命 %.0f 天以上", math.Min(dTrip, 365))
		}
		adv = []string{"保持常规巡检与润滑周期"}
	}
	seriesSource, seriesDemo, seriesAsOf := t29eqSeriesMeta(vib[len(vib)-1].TS)
	if seriesDemo {
		concl += "。振动序列未证明为实测（source=seed），不作为告警事实"
	}
	if tSlope > 0.5 {
		adv = append(adv, fmt.Sprintf("轴承温度上升 %.1f ℃/天，注意润滑与散热", tSlope))
	}
	if r2 < 0.3 && lv != "danger" {
		adv = append(adv, fmt.Sprintf("趋势拟合度 R²=%.2f 偏低，结论置信度一般，建议结合频谱分析", r2))
	}

	// 拟合线与外推线（供曲线叠加），外推最多 30 天
	fit := [][2]any{
		{vib[0].TS.Format("01-02 15:04"), round(b, 3)},
		{vib[len(vib)-1].TS.Format("01-02 15:04"), round(cur, 3)},
	}
	proj := [][2]any{}
	horizon := 30.0
	if dTrip > 0 && dTrip < horizon {
		horizon = math.Ceil(dTrip)
	}
	if slopeDay > 0.001 {
		lt := vib[len(vib)-1].TS
		for dd := 0.0; dd <= horizon; dd++ {
			proj = append(proj, [2]any{lt.Add(time.Duration(dd*24) * time.Hour).Format("01-02"), round(level+slopeDay*dd, 3)})
		}
	}
	rul := dTrip
	if rul > 365 {
		rul = 365
	}
	out["hasData"] = true
	out["source"] = seriesSource
	out["isDemo"] = seriesDemo
	out["asOf"] = seriesAsOf
	out["countsAsAlarm"] = seriesSource == "measured"
	out["zone"] = vibrationZoneFor(level, profile)
	out["level"] = lv
	out["conclusion"] = concl
	out["advice"] = adv
	out["current"] = round(level, 3)
	out["avg24h"] = round(avg24, 3)
	out["max24h"] = round(max24, 3)
	out["slopePerDay"] = round(slopeDay, 4)
	out["r2"] = round(r2, 3)
	out["daysToAlarm"] = round(dAlarm, 1)
	out["daysToTrip"] = round(dTrip, 1)
	out["rulDays"] = round(rul, 1)
	out["tempNow"] = round(tLast, 1)
	out["tempSlopePerDay"] = round(tSlope, 2)
	out["fit"] = fit
	out["projection"] = proj
	out["samples"] = len(vib)
	return out
}

// devicePHMRank 振动趋势风险排行：SQL 内做分组最小二乘预筛，再对前 N 台用 phmCalc 精算，保证与详情结论一致
func (h *H) devicePHMRank(c *gin.Context) {
	ids := mw.Get(c).PlantIDs
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	type agg struct {
		DeviceID                uint
		N, Sx, Sy, Sxx, Sxy, Mx float64
	}
	var rows []agg
	// x = 距固定基准的小时数（sqlite 用 julianday，MySQL 用 TIMESTAMPDIFF）
	xExpr := "(julianday(ts)-2461000)*24"
	if h.DB.Dialector.Name() == "mysql" {
		xExpr = "TIMESTAMPDIFF(SECOND,'2026-01-01',ts)/3600.0"
	}
	h.DB.Raw(`SELECT r.device_id, count(*) n, sum(x) sx, sum(value) sy, sum(x*x) sxx, sum(x*value) sxy, max(x) mx FROM
		(SELECT device_id, value, `+xExpr+` x FROM device_readings WHERE code='vibration') r
		JOIN devices d ON d.id = r.device_id WHERE d.plant_id IN ? GROUP BY r.device_id`, ids).Scan(&rows)
	type cand struct {
		id   uint
		days float64
	}
	var cs []cand
	excludedUnconfigured := 0
	for _, r := range rows {
		var d model.Device
		if h.DB.Where("id = ? AND plant_id IN ?", r.DeviceID, ids).First(&d).Error != nil {
			continue
		}
		profile := deviceVibrationProfile(&d)
		if !profile.t29eqConfigured {
			excludedUnconfigured++
			continue
		}
		trip := profile.tripThreshold
		den := r.N*r.Sxx - r.Sx*r.Sx
		if r.N < 24 || den == 0 {
			continue
		}
		k := (r.N*r.Sxy - r.Sx*r.Sy) / den
		b := (r.Sy - k*r.Sx) / r.N
		cur, sd := k*r.Mx+b, k*24
		days := 9999.0
		if cur >= trip {
			days = 0
		} else if sd > 0.001 {
			days = (trip - cur) / sd
		}
		cs = append(cs, cand{r.DeviceID, days})
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].days < cs[j].days })
	eligible := len(cs)
	if len(cs) > limit {
		cs = cs[:limit]
	}
	out := []gin.H{}
	for _, cd := range cs {
		var d model.Device
		if h.DB.First(&d, cd.id).Error != nil {
			continue
		}
		r := h.phmCalc(&d)
		r["device"] = d
		delete(r, "fit")
		delete(r, "projection")
		out = append(out, r)
	}
	resp.OK(c, gin.H{"monitored": len(rows), "eligible": eligible, "excludedUnconfigured": excludedUnconfigured, "list": out, "rankBasis": "iso10816_configured_only"})
}

// t29eqPhmUnconfigured 无机型标准时不套用示例区界，也不给出可进入全厂排序的剩余寿命。
func (h *H) t29eqPhmUnconfigured(d *model.Device) gin.H {
	var n int64
	h.DB.Model(&model.DeviceReading{}).Where("device_id = ? AND code = ?", d.ID, "vibration").Count(&n)
	conclusion := "未配置适用的机型振动标准（ISO 10816-3 / GB/T 29531-2013），不划分 A/B/C/D 区，不参与全厂排序"
	if n > 0 {
		conclusion = fmt.Sprintf("已有 %d 条振动读数，但未配置适用的机型振动标准（ISO 10816-3 / GB/T 29531-2013），不划分 A/B/C/D 区，不参与全厂排序", n)
	}
	out := gin.H{
		"deviceId": d.ID, "code": d.Code, "name": d.Name, "health": d.Health,
		"hasData": false, "configured": false, "level": "normal",
		"conclusion": conclusion,
		"advice": []string{
			"该机型未列入 ISO 10816-3 / GB/T 29531-2013 刚性支承配置档（类别未识别，或额定功率低于 15 kW）",
			"未配置前不使用 2.3/4.5/7.1 mm/s 示例区界外推剩余寿命，也不进入全厂排序",
		},
		"method":          "无适用振动烈度标准，不做分区与外推",
		"standardCode":    "",
		"machineGroup":    "unclassified / no standard configured",
		"zoneThresholds":  gin.H{"aMax": nil, "bMax": nil, "cMax": nil},
		"thresholdSource": "missing",
		"alarmThreshold":  nil, "tripThreshold": nil, "zone": nil,
		"standardCitation": "", "gbStandard": "",
		"source": "missing", "isDemo": false, "asOf": nil,
		"countsAsAlarm": false, "samples": n,
	}
	t29eqAttachLatest(out, h.DB, d)
	return out
}

// t29eqSeriesMeta 标注外推所用 device_readings 的来源。
// 这些行没有报文来源列，不能当成 mqtt 实测。
func t29eqSeriesMeta(last time.Time) (string, bool, string) {
	if last.IsZero() {
		return "missing", false, ""
	}
	return "seed", true, last.Format(time.RFC3339)
}

// t29eqAttachLatest 只读 iot_point_latest。表不存在或查询失败时不附加，也不返回 500。
func t29eqAttachLatest(out gin.H, db *gorm.DB, d *model.Device) {
	val, asOf, ok := t29eqLatestMeasured(db, d)
	if !ok {
		return
	}
	out["latest"] = gin.H{"value": val, "source": "measured", "isDemo": false, "asOf": asOf, "q": 0}
}

func t29eqLatestMeasured(db *gorm.DB, d *model.Device) (float64, string, bool) {
	if db == nil || d == nil || d.ID == 0 {
		return 0, "", false
	}
	if !db.Migrator().HasTable("iot_point_latest") || !db.Migrator().HasTable("iot_bind") {
		return 0, "", false
	}
	type row struct {
		Value  *float64 `gorm:"column:value"`
		Q      int      `gorm:"column:q"`
		DevTS  *string  `gorm:"column:dev_ts"`
		RecvTS *string  `gorm:"column:recv_ts"`
		Source string   `gorm:"column:source"`
	}
	var rows []row
	err := db.Raw(`SELECT l.value AS value, l.q AS q, l.dev_ts AS dev_ts, l.recv_ts AS recv_ts, l.source AS source
		FROM iot_point_latest l
		JOIN iot_bind b ON b.target = 'device' AND b.target_id = ? AND b.target_code = 'vibration'
			AND (l.point_code = b.prop_code OR l.point_code = b.iot_code)
		WHERE l.plant_id = ?`, d.ID, d.PlantID).Scan(&rows).Error
	if err != nil {
		return 0, "", false
	}
	var best *row
	var bestAt time.Time
	for i := range rows {
		r := &rows[i]
		recv, ok := t29eqParseTS(r.RecvTS)
		if r.Value == nil || r.Source != "mqtt" || r.Q != 0 || !ok {
			continue
		}
		if time.Since(recv) > t29eqFresh {
			continue
		}
		if best == nil || recv.After(bestAt) {
			best, bestAt = r, recv
		}
	}
	if best == nil {
		return 0, "", false
	}
	asOf := bestAt
	if dev, ok := t29eqParseTS(best.DevTS); ok {
		asOf = dev
	}
	return *best.Value, asOf.Format(time.RFC3339), true
}

func t29eqParseTS(raw *string) (time.Time, bool) {
	if raw == nil {
		return time.Time{}, false
	}
	text := strings.TrimSpace(*raw)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04:05.000", "2006-01-02T15:04:05"} {
		if ts, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return ts, true
		}
	}
	return time.Time{}, false
}

// =====================================================================
// 设备运维补充（T10 收尾，详细设计 3.5）：备品备件、巡检计划/记录、设备 BOM
//   GET  /equipment/spares                 备件台账（分页，?plantId&category&keyword&low=1）
//   GET  /equipment/spares/stats           备件统计（品类、库存金额、低于安全库存、近期出入库）
//   GET  /equipment/spares/:id/txns        单个备件出入库流水
//   POST /equipment/spares/:id/txn         领用出库/采购入库 {kind:in|out, qty, deviceId, remark}
//   GET  /devices/:id/bom                  设备 BOM（按设备类别的标准部件清单 + 寿命消耗 + 本厂备件库存）
//   GET  /equipment/inspect/plans          巡检计划（?plantId）
//   PATCH /equipment/inspect/plans/:id     启用/暂停计划 {status}
//   GET  /equipment/inspect/records        巡检记录（分页，?plantId&planId&status）
//   GET  /equipment/inspect/stats          巡检统计（?days=14：完成率/漏检/异常、按日、按厂）
//   POST /equipment/inspect/records/:id/workorder  巡检异常转维修工单（pending，人工派发）
// 新表：eq_spare_parts、eq_spare_txns、eq_bom_items、eq_inspect_plans、eq_inspect_records（注册时 AutoMigrate，空表时生成演示数据）
// =====================================================================

type EqSparePart struct {
	model.Base
	PlantID   uint       `gorm:"index" json:"plantId"`
	Code      string     `gorm:"size:32;index" json:"code"`
	Name      string     `gorm:"size:64" json:"name"`
	Spec      string     `gorm:"size:64" json:"spec"`
	Category  string     `gorm:"size:32;index" json:"category"`  // 备件分类：密封件|轴承|易损件|电气|仪表耗材|膜/灯管|润滑油品
	DeviceCat string     `gorm:"size:32;index" json:"deviceCat"` // 适用设备类别（与 devices.category 对应）
	Unit      string     `gorm:"size:8" json:"unit"`
	Stock     float64    `json:"stock"`
	SafeStock float64    `json:"safeStock"`
	Price     float64    `json:"price"` // 单价 元
	Location  string     `gorm:"size:32" json:"location"`
	Supplier  string     `gorm:"size:64" json:"supplier"`
	LeadDays  int        `json:"leadDays"` // 采购周期 天
	LastIn    *time.Time `json:"lastIn"`
	LastOut   *time.Time `json:"lastOut"`
}

func (EqSparePart) TableName() string { return "eq_spare_parts" }

type EqSpareTxn struct {
	model.Base
	PartID   uint      `gorm:"index" json:"partId"`
	PlantID  uint      `gorm:"index" json:"plantId"`
	Kind     string    `gorm:"size:8" json:"kind"` // in|out
	Qty      float64   `json:"qty"`
	DeviceID uint      `json:"deviceId"`
	Operator string    `gorm:"size:32" json:"operator"`
	Remark   string    `gorm:"size:255" json:"remark"`
	TS       time.Time `gorm:"index" json:"ts"`
	PartName string    `gorm:"-" json:"partName,omitempty"`
}

func (EqSpareTxn) TableName() string { return "eq_spare_txns" }

// EqBomItem 设备类别标准 BOM（集团级标准库，不分厂）
type EqBomItem struct {
	model.Base
	DeviceCat string  `gorm:"size:32;index" json:"deviceCat"`
	PartName  string  `gorm:"size:64" json:"partName"`
	Spec      string  `gorm:"size:64" json:"spec"`
	PartCat   string  `gorm:"size:32" json:"partCat"`
	Qty       float64 `json:"qty"`
	Unit      string  `gorm:"size:8" json:"unit"`
	LifeHours float64 `json:"lifeHours"` // 设计更换周期（运行小时），0 = 按状态更换
	Price     float64 `json:"price"`
}

func (EqBomItem) TableName() string { return "eq_bom_items" }

type EqInspectPlan struct {
	model.Base
	PlantID uint       `gorm:"index" json:"plantId"`
	Code    string     `gorm:"size:32" json:"code"`
	Name    string     `gorm:"size:64" json:"name"`
	Kind    string     `gorm:"size:16" json:"kind"` // 日常巡检|专项巡检|点检
	UnitID  uint       `json:"unitId"`
	Route   string     `gorm:"size:255" json:"route"` // 巡检路线（覆盖单元）
	Cycle   string     `gorm:"size:8" json:"cycle"`   // 每班|每日|每周|每月
	Points  int        `json:"points"`                // 巡检点（设备）数
	Items   string     `gorm:"type:text" json:"items"`
	Team    string     `gorm:"size:16" json:"team"`
	Owner   string     `gorm:"size:32" json:"owner"`
	Status  string     `gorm:"size:16" json:"status"` // enabled|paused
	LastAt  *time.Time `json:"lastAt"`
	NextAt  *time.Time `json:"nextAt"`
}

func (EqInspectPlan) TableName() string { return "eq_inspect_plans" }

type EqInspectRecord struct {
	model.Base
	PlanID      uint       `gorm:"index" json:"planId"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	Executor    string     `gorm:"size:32" json:"executor"`
	StartAt     time.Time  `gorm:"index" json:"startAt"`
	EndAt       *time.Time `json:"endAt"`
	Status      string     `gorm:"size:16;index" json:"status"` // done|abnormal|missed|doing
	Points      int        `json:"points"`
	Checked     int        `json:"checked"`
	Abnormal    int        `json:"abnormal"`
	Findings    string     `gorm:"type:text" json:"findings"`
	DeviceID    uint       `json:"deviceId"` // 异常关联设备
	WorkOrderID uint       `json:"workOrderId"`
	PlanName    string     `gorm:"-" json:"planName,omitempty"`
}

func (EqInspectRecord) TableName() string { return "eq_inspect_records" }

// bom 标准件库：设备类别 → 部件（名称、规格、分类、数量、单位、寿命h、单价）
type bomTpl struct {
	name, spec, cat string
	qty             float64
	unit            string
	life, price     float64
}

var eqBomLib = map[string][]bomTpl{
	"水泵":    {{"机械密封", "集装式 Φ45", "密封件", 1, "套", 8000, 2600}, {"深沟球轴承", "6309-2Z", "轴承", 2, "个", 16000, 380}, {"叶轮", "铸铁/双流道", "易损件", 1, "个", 30000, 6800}, {"耐磨环", "QT500", "易损件", 1, "个", 12000, 450}, {"电缆", "YCW 3×25+1×10", "电气", 10, "m", 0, 85}, {"润滑脂", "SKF LGHP2", "润滑油品", 0.5, "kg", 4000, 160}},
	"鼓风机":   {{"进风过滤棉", "G4/F7 复合", "易损件", 4, "片", 2000, 220}, {"空气轴承组件", "箔片式", "轴承", 1, "套", 40000, 28000}, {"变频器功率模块", "IGBT 1200V", "电气", 1, "个", 0, 9500}, {"消声器填料", "离心玻璃棉", "易损件", 2, "包", 20000, 600}},
	"风机":    {{"轴承", "6312-2RS", "轴承", 2, "个", 16000, 520}, {"三角皮带", "SPB-2240", "易损件", 3, "根", 6000, 120}, {"润滑脂", "SKF LGHP2", "润滑油品", 0.5, "kg", 4000, 160}},
	"搅拌器":   {{"机械密封", "双端面 Φ35", "密封件", 1, "套", 10000, 1900}, {"轴承", "7308BEP", "轴承", 2, "个", 16000, 420}, {"螺旋桨叶", "不锈钢 304", "易损件", 1, "套", 30000, 3200}, {"齿轮油", "VG220", "润滑油品", 1.5, "L", 8000, 65}},
	"离心机":   {{"主轴承", "23222 CC/W33", "轴承", 2, "个", 20000, 5600}, {"螺旋耐磨合金片", "碳化钨", "易损件", 1, "套", 15000, 42000}, {"传动皮带", "SPC-3550", "易损件", 4, "根", 8000, 380}, {"差速器油", "VG320", "润滑油品", 5, "L", 6000, 90}},
	"脱水机":   {{"滤布", "丙纶 750B", "易损件", 1, "套", 6000, 15600}, {"液压油", "L-HM46", "润滑油品", 40, "L", 8000, 28}, {"密封圈", "丁腈 Φ200", "密封件", 4, "个", 8000, 160}},
	"格栅机":   {{"耙齿", "尼龙66 / 不锈钢", "易损件", 40, "片", 15000, 35}, {"牵引链条", "不锈钢 2" + "\"", "易损件", 2, "条", 20000, 2800}, {"减速机", "摆线针轮 BWD", "电气", 1, "台", 0, 5200}},
	"加药泵":   {{"隔膜", "PTFE Φ120", "易损件", 1, "片", 4000, 680}, {"单向阀组件", "PVDF", "易损件", 2, "套", 4000, 420}, {"泵头", "PVDF", "易损件", 1, "个", 20000, 2300}},
	"仪表":    {{"电极探头", "原厂配套", "仪表耗材", 1, "支", 8760, 4800}, {"试剂包", "原厂配套", "仪表耗材", 1, "套", 720, 980}, {"标准液", "原厂配套", "仪表耗材", 1, "瓶", 2160, 260}},
	"紫外模块":  {{"紫外灯管", "低压高强汞齐灯 320W", "膜/灯管", 8, "支", 12000, 1500}, {"石英套管", "Φ32×1600", "膜/灯管", 8, "支", 30000, 420}, {"电子镇流器", "320W", "电气", 8, "个", 30000, 1100}},
	"膜组器":   {{"中空纤维膜元件", "PVDF 0.04μm", "膜/灯管", 50, "片", 50000, 2400}, {"集水管密封圈", "EPDM", "密封件", 50, "个", 20000, 25}},
	"阀门":    {{"电动执行器", "多回转 AUMA SA", "电气", 1, "台", 0, 8600}, {"阀板密封", "EPDM", "密封件", 1, "个", 20000, 360}},
	"刮泥机":   {{"驱动减速机", "行星齿轮", "电气", 1, "台", 0, 9800}, {"刮板胶条", "聚氨酯", "易损件", 6, "m", 15000, 180}},
	"吸泥机":   {{"驱动减速机", "行星齿轮", "电气", 1, "台", 0, 9800}, {"吸泥管密封", "橡胶", "密封件", 4, "个", 15000, 120}},
	"吸砂机":   {{"砂泵机械密封", "Φ30", "密封件", 1, "套", 8000, 1200}, {"行走轮", "聚氨酯包胶", "易损件", 4, "个", 20000, 650}},
	"气体检测":  {{"H2S 传感器模组", "电化学 0–100ppm", "仪表耗材", 1, "个", 17520, 1800}, {"标定气", "H2S 25ppm", "仪表耗材", 1, "瓶", 4380, 600}},
	"螺旋输送机": {{"无轴螺旋体", "16Mn", "易损件", 1, "根", 25000, 8800}, {"尼龙衬板", "UHMWPE", "易损件", 6, "块", 12000, 240}},
	"砂水分离器": {{"螺旋叶片", "16Mn", "易损件", 1, "根", 25000, 3600}},
	"冲洗泵":   {{"机械密封", "Φ25", "密封件", 1, "套", 8000, 980}},
	"加药装置":  {{"计量泵隔膜", "PTFE", "易损件", 1, "片", 4000, 520}, {"搅拌机减速机", "摆线针轮", "电气", 1, "台", 0, 3200}},
	"储泥仓":   {{"滑架液压油缸密封", "进口组件", "密封件", 1, "套", 10000, 4600}},
}

var eqSuppliers = []string{"苏州恒通机电", "上海埃森物资", "江苏蓝源环保", "原厂授权服务商", "无锡华东轴承"}
var eqPeople = []string{"王工", "李工", "张工", "陈工", "周工", "吴工", "孙工", "徐工"}

func (h *H) eqRegister(a *gin.RouterGroup) {
	if err := h.DB.AutoMigrate(&EqSparePart{}, &EqSpareTxn{}, &EqBomItem{}, &EqInspectPlan{}, &EqInspectRecord{}); err != nil {
		fmt.Println("eq automigrate:", err)
	}
	if h.DemoSeedEnabled() {
		h.eqSeed()
	}
	a.GET("/equipment/spares", h.eqSpares)
	a.GET("/equipment/spares/stats", h.eqSpareStats)
	a.GET("/equipment/spares/:id/txns", h.eqSpareTxns)
	a.POST("/equipment/spares/:id/txn", mw.RequirePerm(h.DB, "workorder.create"), h.eqSpareTxn)
	a.GET("/devices/:id/bom", h.eqDeviceBom)
	a.GET("/equipment/inspect/plans", h.eqInspectPlans)
	a.PATCH("/equipment/inspect/plans/:id", h.eqInspectPlanUpdate)
	a.GET("/equipment/inspect/records", h.eqInspectRecords)
	a.GET("/equipment/inspect/stats", h.eqInspectStats)
	a.POST("/equipment/inspect/records/:id/workorder", mw.RequirePerm(h.DB, "workorder.create"), h.eqInspectToWO)
}

// eqSeed 演示数据（各表为空时生成；固定随机种子，可重复）
func (h *H) eqSeed() {
	db := h.DB
	r := rand.New(rand.NewSource(20261208))
	now := time.Now()
	var n int64
	db.Model(&EqBomItem{}).Count(&n)
	if n == 0 {
		var items []EqBomItem
		cats := make([]string, 0, len(eqBomLib))
		for k := range eqBomLib {
			cats = append(cats, k)
		}
		sort.Strings(cats)
		for _, cat := range cats {
			for _, b := range eqBomLib[cat] {
				items = append(items, EqBomItem{DeviceCat: cat, PartName: b.name, Spec: b.spec, PartCat: b.cat, Qty: b.qty, Unit: b.unit, LifeHours: b.life, Price: b.price})
			}
		}
		db.CreateInBatches(items, 200)
	}
	var plants []model.Plant
	db.Order("id").Find(&plants)

	db.Model(&EqSparePart{}).Count(&n)
	if n == 0 {
		for _, pl := range plants {
			var cats []string
			db.Model(&model.Device{}).Where("plant_id = ?", pl.ID).Distinct().Pluck("category", &cats)
			sort.Strings(cats)
			seq := 0
			var parts []EqSparePart
			for _, cat := range cats {
				var devN int64
				db.Model(&model.Device{}).Where("plant_id = ? AND category = ?", pl.ID, cat).Count(&devN)
				for _, b := range eqBomLib[cat] {
					seq++
					safe := math.Max(1, math.Round(b.qty*math.Min(float64(devN), 20)*0.15))
					stock := math.Round(safe * (0.8 + r.Float64()*2.0))
					if r.Intn(14) == 0 {
						stock = 0
					}
					li := now.AddDate(0, 0, -5-r.Intn(80))
					lo := now.AddDate(0, 0, -r.Intn(30))
					parts = append(parts, EqSparePart{PlantID: pl.ID, Code: fmt.Sprintf("SP%02d-%03d", pl.ID, seq), Name: b.name, Spec: b.spec, Category: b.cat, DeviceCat: cat,
						Unit: b.unit, Stock: stock, SafeStock: safe, Price: b.price, Location: fmt.Sprintf("%s-%02d-%d", []string{"A", "B", "C"}[seq%3], 1+seq/6, 1+seq%5),
						Supplier: eqSuppliers[r.Intn(len(eqSuppliers))], LeadDays: 7 + r.Intn(40), LastIn: &li, LastOut: &lo})
				}
			}
			db.CreateInBatches(parts, 200)
			// 出入库流水：每个备件 1–4 条（近 90 天）
			var devs []model.Device
			db.Where("plant_id = ? AND station_type = ?", pl.ID, "plant").Find(&devs)
			byCat := map[string][]model.Device{}
			for _, d := range devs {
				byCat[d.Category] = append(byCat[d.Category], d)
			}
			var txns []EqSpareTxn
			for _, p := range parts {
				for k := 0; k < 1+r.Intn(4); k++ {
					t := EqSpareTxn{PartID: p.ID, PlantID: pl.ID, Operator: eqPeople[r.Intn(len(eqPeople))], TS: now.Add(-time.Duration(r.Intn(90*24)) * time.Hour)}
					if r.Intn(3) == 0 {
						t.Kind, t.Qty, t.Remark = "in", math.Max(1, math.Round(p.SafeStock*(0.5+r.Float64()))), "采购入库"
					} else {
						t.Kind, t.Qty = "out", math.Max(1, math.Round(p.SafeStock*0.3*r.Float64()))
						if ds := byCat[p.DeviceCat]; len(ds) > 0 {
							d := ds[r.Intn(len(ds))]
							t.DeviceID, t.Remark = d.ID, "维修领用："+d.Name
						} else {
							t.Remark = "维修领用"
						}
					}
					txns = append(txns, t)
				}
			}
			db.CreateInBatches(txns, 500)
		}
	}

	db.Model(&EqInspectPlan{}).Count(&n)
	if n == 0 {
		loc := eqLoc()
		today := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
		for _, pl := range plants {
			var units []model.ProcessUnit
			db.Where("plant_id = ?", pl.ID).Order("sort").Find(&units)
			var plans []EqInspectPlan
			seq := 0
			for _, u := range units {
				var cnt int64
				db.Model(&model.Device{}).Where("unit_id = ? AND station_type = ?", u.ID, "plant").Count(&cnt)
				seq++
				cycle, kind := "每日", "日常巡检"
				if strings.Contains(u.Name, "生物池") || strings.Contains(u.Name, "MBR") || strings.Contains(u.Name, "AGS") || strings.Contains(u.Name, "进水泵房") {
					cycle = "每班"
				}
				plans = append(plans, EqInspectPlan{PlantID: pl.ID, Code: fmt.Sprintf("XJ%02d-%02d", pl.ID, seq), Name: u.Name + kind, Kind: kind, UnitID: u.ID, Route: u.Name,
					Cycle: cycle, Points: int(cnt), Items: "设备运行声音/振动；温度；跑冒滴漏；仪表读数与中控一致；现场卫生与安全标识", Team: []string{"甲班", "乙班", "丙班", "丁班"}[seq%4],
					Owner: eqPeople[r.Intn(len(eqPeople))], Status: "enabled"})
			}
			var crit int64
			db.Model(&model.Device{}).Where("plant_id = ? AND station_type = ? AND critical = ?", pl.ID, "plant", true).Count(&crit)
			plans = append(plans,
				EqInspectPlan{PlantID: pl.ID, Code: fmt.Sprintf("XJ%02d-%02d", pl.ID, seq+1), Name: "关键设备点检（振动/温度测量）", Kind: "点检", Route: "全厂关键设备", Cycle: "每周", Points: int(crit),
					Items: "振动速度有效值；轴承温度；电流三相平衡；润滑油位", Team: "设备组", Owner: eqPeople[r.Intn(len(eqPeople))], Status: "enabled"},
				EqInspectPlan{PlantID: pl.ID, Code: fmt.Sprintf("XJ%02d-%02d", pl.ID, seq+2), Name: "高低压配电专项巡检", Kind: "专项巡检", Route: "变配电所、各 MCC 室", Cycle: "每月", Points: 12 + r.Intn(10),
					Items: "开关柜温升红外测温；电容补偿；直流屏；绝缘垫与安全工器具", Team: "电工组", Owner: eqPeople[r.Intn(len(eqPeople))], Status: "enabled"})
			db.Create(&plans)
			// 巡检记录：近 14 天
			var devs []model.Device
			db.Where("plant_id = ? AND station_type = ?", pl.ID, "plant").Find(&devs)
			byUnit := map[uint][]model.Device{}
			for _, d := range devs {
				byUnit[d.UnitID] = append(byUnit[d.UnitID], d)
			}
			findings := []string{"轴承异响，温度偏高 %d℃", "机封渗漏，滴水约 %d 滴/分", "振动偏大，现场测得 %d.%d mm/s", "仪表读数与中控偏差 %d%%", "电机接线盒温升异常", "格栅栅渣堆积，需清理", "曝气不均，池面局部翻腾异常"}
			var recs []EqInspectRecord
			for pi := range plans {
				p := &plans[pi]
				var slots []time.Time
				for d := 13; d >= 0; d-- {
					day := today.AddDate(0, 0, -d)
					switch p.Cycle {
					case "每班":
						slots = append(slots, day.Add(8*time.Hour+30*time.Minute), day.Add(15*time.Hour+30*time.Minute), day.Add(22*time.Hour+30*time.Minute))
					case "每日":
						slots = append(slots, day.Add(9*time.Hour+time.Duration(r.Intn(60))*time.Minute))
					case "每周":
						if day.Weekday() == time.Tuesday {
							slots = append(slots, day.Add(9*time.Hour))
						}
					case "每月":
						if day.Day() == 1 || d == 13 {
							slots = append(slots, day.Add(9*time.Hour))
						}
					}
				}
				for _, st := range slots {
					if st.After(now) {
						continue
					}
					rec := EqInspectRecord{PlanID: p.ID, PlantID: pl.ID, Executor: eqPeople[r.Intn(len(eqPeople))], StartAt: st, Points: p.Points}
					x := r.Intn(100)
					switch {
					case now.Sub(st) < 50*time.Minute:
						rec.Status, rec.Checked = "doing", p.Points/2
					case x < 4:
						rec.Status, rec.Executor = "missed", ""
					case x < 16:
						rec.Status, rec.Checked, rec.Abnormal = "abnormal", p.Points, 1+r.Intn(2)
						f := findings[r.Intn(len(findings))]
						cnt := strings.Count(f, "%d")
						args := make([]any, cnt)
						for i := range args {
							args[i] = 2 + r.Intn(9)
						}
						if cnt > 0 {
							f = fmt.Sprintf(f, args...)
						}
						if ds := byUnit[p.UnitID]; len(ds) > 0 {
							d := ds[r.Intn(len(ds))]
							rec.DeviceID = d.ID
							f = d.Name + "：" + f
						}
						rec.Findings = f
					default:
						rec.Status, rec.Checked = "done", p.Points
					}
					if rec.Status != "missed" && rec.Status != "doing" {
						e := st.Add(time.Duration(25+r.Intn(60)) * time.Minute)
						rec.EndAt = &e
					}
					recs = append(recs, rec)
					if rec.Status != "missed" {
						t := st
						p.LastAt = &t
					}
				}
				nx := eqNextAt(p.Cycle, now, loc)
				p.NextAt = &nx
				db.Model(p).Updates(map[string]any{"last_at": p.LastAt, "next_at": p.NextAt})
			}
			db.CreateInBatches(recs, 500)
		}
	}
}

func eqLoc() *time.Location {
	if l, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return l
	}
	return time.FixedZone("CST", 8*3600)
}

func eqNextAt(cycle string, now time.Time, loc *time.Location) time.Time {
	n := now.In(loc)
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	switch cycle {
	case "每班":
		for _, hh := range []float64{8.5, 15.5, 22.5, 32.5} {
			t := day.Add(time.Duration(hh * float64(time.Hour)))
			if t.After(now) {
				return t
			}
		}
	case "每日":
		return day.AddDate(0, 0, 1).Add(9 * time.Hour)
	case "每周":
		d := (int(time.Tuesday) - int(n.Weekday()) + 7) % 7
		if d == 0 {
			d = 7
		}
		return day.AddDate(0, 0, d).Add(9 * time.Hour)
	}
	return time.Date(n.Year(), n.Month()+1, 1, 9, 0, 0, 0, loc)
}

// eqScope 解析 ?plantId（须在权限内），返回过滤用厂站集合
func eqScope(c *gin.Context) ([]uint, bool) {
	ids := mw.Get(c).PlantIDs
	if p := c.Query("plantId"); p != "" {
		v, _ := strconv.Atoi(p)
		for _, id := range ids {
			if id == uint(v) {
				return []uint{id}, true
			}
		}
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站")
		return nil, false
	}
	return ids, true
}

func eqPage(c *gin.Context, def int) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", strconv.Itoa(def)))
	if size <= 0 || size > 200 {
		size = def
	}
	if page < 1 {
		page = 1
	}
	return page, size
}

func (h *H) eqSpares(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Model(&EqSparePart{}).Where("plant_id IN ?", ids)
	if v := c.Query("category"); v != "" {
		q = q.Where("category = ?", v)
	}
	if v := c.Query("deviceCat"); v != "" {
		q = q.Where("device_cat = ?", v)
	}
	if v := c.Query("keyword"); v != "" {
		q = q.Where("name LIKE ? OR code LIKE ? OR spec LIKE ?", "%"+v+"%", "%"+v+"%", "%"+v+"%")
	}
	if c.Query("low") == "1" {
		q = q.Where("stock < safe_stock")
	}
	var total int64
	q.Count(&total)
	page, size := eqPage(c, 20)
	var list []EqSparePart
	q.Order("CASE WHEN stock < safe_stock THEN 0 ELSE 1 END, plant_id, code").Offset((page - 1) * size).Limit(size).Find(&list)
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) eqSpareStats(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	type catRow struct {
		Category string  `json:"category"`
		Kinds    int64   `json:"kinds"`
		Value    float64 `json:"value"`
		Low      int64   `json:"low"`
	}
	var cats []catRow
	h.DB.Model(&EqSparePart{}).Select("category, count(*) kinds, sum(stock*price) value, sum(CASE WHEN stock < safe_stock THEN 1 ELSE 0 END) low").
		Where("plant_id IN ?", ids).Group("category").Order("value desc").Scan(&cats)
	var tot struct {
		Kinds, Low, Zero int64
		Value            float64
	}
	h.DB.Model(&EqSparePart{}).Select("count(*) kinds, sum(stock*price) value, sum(CASE WHEN stock < safe_stock THEN 1 ELSE 0 END) low, sum(CASE WHEN stock = 0 THEN 1 ELSE 0 END) zero").
		Where("plant_id IN ?", ids).Scan(&tot)
	var low []EqSparePart
	h.DB.Where("plant_id IN ? AND stock < safe_stock", ids).Order("stock/safe_stock, price desc").Limit(30).Find(&low)
	since := time.Now().AddDate(0, 0, -30)
	var flow struct{ InAmt, OutAmt float64 }
	h.DB.Model(&EqSpareTxn{}).Select("sum(CASE WHEN eq_spare_txns.kind='in' THEN qty*p.price ELSE 0 END) in_amt, sum(CASE WHEN eq_spare_txns.kind='out' THEN qty*p.price ELSE 0 END) out_amt").
		Joins("JOIN eq_spare_parts p ON p.id = eq_spare_txns.part_id").Where("eq_spare_txns.plant_id IN ? AND eq_spare_txns.ts >= ?", ids, since).Scan(&flow)
	var recent []EqSpareTxn
	h.DB.Where("plant_id IN ?", ids).Order("ts desc").Limit(30).Find(&recent)
	h.eqFillPartNames(recent)
	resp.OK(c, gin.H{"kinds": tot.Kinds, "value": round(tot.Value, 0), "low": tot.Low, "zero": tot.Zero, "in30": round(flow.InAmt, 0), "out30": round(flow.OutAmt, 0),
		"byCategory": cats, "lowList": low, "recent": recent})
}

func (h *H) eqFillPartNames(ts []EqSpareTxn) {
	pids := []uint{}
	for _, t := range ts {
		pids = append(pids, t.PartID)
	}
	var ps []EqSparePart
	h.DB.Where("id IN ?", pids).Find(&ps)
	m := map[uint]string{}
	for _, p := range ps {
		m[p.ID] = p.Name + " " + p.Spec
	}
	for i := range ts {
		ts[i].PartName = m[ts[i].PartID]
	}
}

func (h *H) eqPart(c *gin.Context) (*EqSparePart, bool) {
	var p EqSparePart
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&p).Error != nil {
		resp.Fail(c, 404, "备件不存在")
		return nil, false
	}
	return &p, true
}

func (h *H) eqSpareTxns(c *gin.Context) {
	p, ok := h.eqPart(c)
	if !ok {
		return
	}
	var list []EqSpareTxn
	h.DB.Where("part_id = ?", p.ID).Order("ts desc").Limit(100).Find(&list)
	resp.OK(c, gin.H{"part": p, "list": list})
}

func (h *H) eqSpareTxn(c *gin.Context) {
	p, ok := h.eqPart(c)
	if !ok {
		return
	}
	var in struct {
		Kind     string  `json:"kind"`
		Qty      float64 `json:"qty"`
		DeviceID uint    `json:"deviceId"`
		Remark   string  `json:"remark"`
	}
	c.ShouldBindJSON(&in)
	if (in.Kind != "in" && in.Kind != "out") || in.Qty <= 0 || in.Qty > 10000 {
		resp.Fail(c, 400, "参数错误：kind 须为 in/out，数量须大于 0")
		return
	}
	if in.Kind == "out" && in.Qty > p.Stock {
		resp.Fail(c, 400, fmt.Sprintf("库存不足：当前 %.0f %s", p.Stock, p.Unit))
		return
	}
	if in.DeviceID > 0 {
		var d model.Device
		if h.DB.Where("id = ? AND plant_id = ?", in.DeviceID, p.PlantID).First(&d).Error != nil {
			resp.Fail(c, 400, "领用设备不属于该厂")
			return
		}
	}
	var u model.User
	h.DB.First(&u, mw.Get(c).UserID)
	now := time.Now()
	t := EqSpareTxn{PartID: p.ID, PlantID: p.PlantID, Kind: in.Kind, Qty: in.Qty, DeviceID: in.DeviceID, Operator: u.Name, Remark: in.Remark, TS: now}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&t).Error; err != nil {
			return err
		}
		upd := map[string]any{}
		if in.Kind == "in" {
			upd["stock"], upd["last_in"] = gorm.Expr("stock + ?", in.Qty), now
		} else {
			upd["stock"], upd["last_out"] = gorm.Expr("stock - ?", in.Qty), now
		}
		return tx.Model(&EqSparePart{}).Where("id = ?", p.ID).Updates(upd).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.First(p, p.ID)
	resp.OK(c, gin.H{"part": p, "txn": t})
}

func (h *H) eqDeviceBom(c *gin.Context) {
	d, ok := h.device(c)
	if !ok {
		return
	}
	var items []EqBomItem
	h.DB.Where("device_cat = ?", d.Category).Order("id").Find(&items)
	var spares []EqSparePart
	h.DB.Where("plant_id = ? AND device_cat = ?", d.PlantID, d.Category).Find(&spares)
	sp := map[string]EqSparePart{}
	for _, s := range spares {
		sp[s.Name] = s
	}
	out := []gin.H{}
	var due int
	for _, it := range items {
		row := gin.H{"item": it}
		if it.LifeHours > 0 {
			used := math.Mod(d.RunHours+float64((d.ID*997+it.ID*131)%uint(it.LifeHours)), it.LifeHours) // 自上次更换以来运行小时（演示：累计运行小时按更换周期取余，按设备/部件错峰）
			remain := it.LifeHours - used
			row["usedHours"], row["remainHours"], row["remainPct"] = round(used, 0), round(remain, 0), round(remain/it.LifeHours*100, 1)
			if remain/it.LifeHours < 0.15 {
				due++
				row["due"] = true
			}
		}
		if s, ok := sp[it.PartName]; ok {
			row["spare"] = gin.H{"id": s.ID, "code": s.Code, "stock": s.Stock, "safeStock": s.SafeStock, "unit": s.Unit, "location": s.Location}
		}
		out = append(out, row)
	}
	resp.OK(c, gin.H{"device": d, "items": out, "dueCount": due, "method": "部件寿命 = 设计更换周期（运行小时）− 自上次更换累计运行小时；剩余 <15% 提示备件准备"})
}

func (h *H) eqInspectPlans(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	var list []EqInspectPlan
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, id").Find(&list)
	// 近 14 天各计划完成率
	type st struct {
		PlanID uint
		Status string
		N      int64
	}
	var rows []st
	h.DB.Model(&EqInspectRecord{}).Select("plan_id, status, count(*) n").Where("plant_id IN ? AND start_at >= ?", ids, time.Now().AddDate(0, 0, -14)).Group("plan_id, status").Scan(&rows)
	agg := map[uint]map[string]int64{}
	for _, r := range rows {
		if agg[r.PlanID] == nil {
			agg[r.PlanID] = map[string]int64{}
		}
		agg[r.PlanID][r.Status] = r.N
	}
	out := []gin.H{}
	for _, p := range list {
		a := agg[p.ID]
		tot := a["done"] + a["abnormal"] + a["missed"]
		rate := 0.0
		if tot > 0 {
			rate = float64(a["done"]+a["abnormal"]) / float64(tot) * 100
		}
		out = append(out, gin.H{"plan": p, "count14": tot, "missed14": a["missed"], "abnormal14": a["abnormal"], "rate14": round(rate, 1)})
	}
	resp.OK(c, out)
}

func (h *H) eqInspectPlanUpdate(c *gin.Context) {
	var in struct{ Status string }
	c.ShouldBindJSON(&in)
	if in.Status != "enabled" && in.Status != "paused" {
		resp.Fail(c, 400, "状态非法")
		return
	}
	res := h.DB.Model(&EqInspectPlan{}).Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).Update("status", in.Status)
	if res.RowsAffected == 0 {
		resp.Fail(c, 404, "计划不存在")
		return
	}
	resp.OK(c, nil)
}

func (h *H) eqInspectRecords(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Model(&EqInspectRecord{}).Where("plant_id IN ?", ids)
	if v := c.Query("planId"); v != "" {
		q = q.Where("plan_id = ?", v)
	}
	if v := c.Query("status"); v != "" {
		q = q.Where("status = ?", v)
	}
	var total int64
	q.Count(&total)
	page, size := eqPage(c, 20)
	var list []EqInspectRecord
	q.Order("start_at desc, id desc").Offset((page - 1) * size).Limit(size).Find(&list)
	pids := []uint{}
	for _, r := range list {
		pids = append(pids, r.PlanID)
	}
	var ps []EqInspectPlan
	h.DB.Where("id IN ?", pids).Find(&ps)
	pm := map[uint]string{}
	for _, p := range ps {
		pm[p.ID] = p.Name
	}
	for i := range list {
		list[i].PlanName = pm[list[i].PlanID]
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) eqInspectStats(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "14"))
	if days <= 0 || days > 60 {
		days = 14
	}
	loc := eqLoc()
	n := time.Now().In(loc)
	start := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
	var recs []EqInspectRecord
	h.DB.Select("plant_id, status, start_at, abnormal").Where("plant_id IN ? AND start_at >= ?", ids, start).Find(&recs)
	type day struct {
		Date     string `json:"date"`
		Done     int    `json:"done"`
		Abnormal int    `json:"abnormal"`
		Missed   int    `json:"missed"`
		Doing    int    `json:"doing"`
	}
	dl := make([]*day, days)
	for i := range dl {
		dl[i] = &day{Date: start.AddDate(0, 0, i).Format("01-02")}
	}
	byPlant := map[uint]*[3]int{} // done+abnormal, missed, abnormal
	tot := map[string]int{}
	issues := 0
	for _, r := range recs {
		i := int(r.StartAt.In(loc).Sub(start).Hours() / 24)
		if i < 0 || i >= days {
			continue
		}
		tot[r.Status]++
		switch r.Status {
		case "done":
			dl[i].Done++
		case "abnormal":
			dl[i].Abnormal++
			issues += r.Abnormal
		case "missed":
			dl[i].Missed++
		case "doing":
			dl[i].Doing++
		}
		bp := byPlant[r.PlantID]
		if bp == nil {
			bp = &[3]int{}
			byPlant[r.PlantID] = bp
		}
		if r.Status == "done" || r.Status == "abnormal" {
			bp[0]++
		}
		if r.Status == "missed" {
			bp[1]++
		}
		if r.Status == "abnormal" {
			bp[2]++
		}
	}
	names := h.plantNames(ids)
	pl := []gin.H{}
	for _, id := range ids {
		if bp := byPlant[id]; bp != nil {
			rate := 0.0
			if bp[0]+bp[1] > 0 {
				rate = float64(bp[0]) / float64(bp[0]+bp[1]) * 100
			}
			pl = append(pl, gin.H{"plantId": id, "name": names[id], "done": bp[0], "missed": bp[1], "abnormal": bp[2], "rate": round(rate, 1)})
		}
	}
	fin := tot["done"] + tot["abnormal"]
	rate := 0.0
	if fin+tot["missed"] > 0 {
		rate = float64(fin) / float64(fin+tot["missed"]) * 100
	}
	var plans, enabled, pendingWO int64
	h.DB.Model(&EqInspectPlan{}).Where("plant_id IN ?", ids).Count(&plans)
	h.DB.Model(&EqInspectPlan{}).Where("plant_id IN ? AND status = ?", ids, "enabled").Count(&enabled)
	h.DB.Model(&EqInspectRecord{}).Where("plant_id IN ? AND status = ? AND work_order_id = 0", ids, "abnormal").Count(&pendingWO)
	resp.OK(c, gin.H{"days": days, "plans": plans, "enabled": enabled, "total": len(recs), "finished": fin, "missed": tot["missed"], "abnormal": tot["abnormal"],
		"doing": tot["doing"], "issues": issues, "rate": round(rate, 1), "unhandled": pendingWO, "byDay": dl, "byPlant": pl})
}

func (h *H) eqInspectToWO(c *gin.Context) {
	var r EqInspectRecord
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), mw.Get(c).PlantIDs).First(&r).Error != nil {
		resp.Fail(c, 404, "巡检记录不存在")
		return
	}
	if r.Status != "abnormal" {
		resp.Fail(c, 400, "仅异常巡检记录可转工单")
		return
	}
	if r.WorkOrderID > 0 {
		var w model.WorkOrder
		h.DB.First(&w, r.WorkOrderID)
		resp.Fail(c, 400, "已转工单 "+w.Code)
		return
	}
	var p EqInspectPlan
	h.DB.First(&p, r.PlanID)
	var o model.Org
	h.DB.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", r.PlantID).First(&o)
	var u model.User
	h.DB.First(&u, mw.Get(c).UserID)
	w := model.WorkOrder{Code: fmt.Sprintf("WO%s%03d", time.Now().Format("060102150405"), r.ID%1000), PlantID: r.PlantID, OrgPath: o.Path, Type: "维修", Priority: 2, Status: "pending",
		Title: "巡检异常：" + p.Name, Content: fmt.Sprintf("巡检计划：%s（%s）\n巡检人：%s，时间：%s\n发现问题：%s", p.Name, p.Code, r.Executor, r.StartAt.In(eqLoc()).Format("2006-01-02 15:04"), r.Findings),
		Creator: u.Name}
	if err := h.DB.Create(&w).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.Model(&r).Update("work_order_id", w.ID)
	resp.OK(c, w)
}
