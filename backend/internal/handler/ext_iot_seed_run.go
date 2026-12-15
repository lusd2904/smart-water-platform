package handler

import (
	"fmt"
	"log"
	"sort"
	"strings"

	"swplatform/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func (s *iotSeeder) loadBase() error {
	var pts []model.MonitorPoint
	if err := s.db.Select("id", "code").Find(&pts).Error; err != nil {
		return fmt.Errorf("读监测点: %w", err)
	}
	for _, p := range pts {
		s.mp[p.Code] = p.ID
	}
	var codes []string
	if err := s.db.Model(&IotDevice{}).Pluck("iot_code", &codes).Error; err != nil {
		return fmt.Errorf("读设备: %w", err)
	}
	for _, c := range codes {
		s.haveDev[c] = true
	}
	var binds []IotBind
	if err := s.db.Select("iot_code", "prop_code", "target", "target_id", "target_code").Find(&binds).Error; err != nil {
		return fmt.Errorf("读绑定: %w", err)
	}
	for _, b := range binds {
		s.haveBind[iotBindKey(b)] = true
		if b.Target != "metric" {
			s.occ[iotOccKey(b)] = b.IotCode
		}
	}
	return nil
}

func iotBindKey(b IotBind) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s", b.IotCode, b.PropCode, b.Target, b.TargetID, b.TargetCode)
}

func iotOccKey(b IotBind) string {
	return fmt.Sprintf("%s\x00%d\x00%s", b.Target, b.TargetID, b.TargetCode)
}

func (s *iotSeeder) ensureProducts(defs []iotProdDef) error {
	var have []IotProduct
	if err := s.db.Select("key").Find(&have).Error; err != nil {
		return fmt.Errorf("读产品: %w", err)
	}
	got := map[string]bool{}
	for _, p := range have {
		got[p.Key] = true
	}
	var haveP []IotProperty
	if err := s.db.Select("product_key", "code").Find(&haveP).Error; err != nil {
		return fmt.Errorf("读属性: %w", err)
	}
	gotP := map[string]bool{}
	for _, p := range haveP {
		gotP[p.ProductKey+"\x00"+p.Code] = true
	}
	var ps []IotProduct
	var rs []IotProperty
	for _, d := range defs {
		s.proto[d.Key] = d.Proto
		if !got[d.Key] {
			ps = append(ps, IotProduct{Key: d.Key, Name: d.Name, Protocol: d.Proto, Category: d.Cat})
		}
		for _, r := range d.Props {
			s.sampleSec[d.Key+"\x00"+r.Code] = r.Sec
			if !gotP[d.Key+"\x00"+r.Code] {
				rs = append(rs, IotProperty{
					ProductKey: d.Key, Code: r.Code, Name: r.Name, Unit: r.Unit,
					RangeLo: r.Lo, RangeHi: r.Hi, SampleSec: r.Sec, Kind: r.Kind,
				})
			}
		}
	}
	if len(ps) > 0 {
		if err := s.db.CreateInBatches(&ps, 50).Error; err != nil {
			return fmt.Errorf("写产品: %w", err)
		}
	}
	if len(rs) > 0 {
		if err := s.db.CreateInBatches(&rs, 200).Error; err != nil {
			return fmt.Errorf("写属性: %w", err)
		}
	}
	return nil
}

func (s *iotSeeder) loadSrc() (*iotSrc, error) {
	src := &iotSrc{
		orgs: map[uint]iotOrg{}, byUnit: map[uint][]iotDevRow{}, byPlant: map[uint][]iotDevRow{},
		station: map[uint]*iotGear{}, rural: map[uint]*iotRuralGear{},
		pumpLevel: map[uint]iotPt{}, outQual: map[uint][]iotPt{}, metrics: map[string]bool{},
	}
	var orgs []struct {
		ID   uint
		Path string
		Lng  float64
		Lat  float64
	}
	if err := s.db.Raw(`SELECT p.id, o.path, o.lng, o.lat FROM plants p JOIN orgs o ON o.id = p.org_id`).Scan(&orgs).Error; err != nil {
		return nil, fmt.Errorf("读厂站坐标: %w", err)
	}
	for _, o := range orgs {
		src.orgs[o.ID] = iotOrg{Lng: o.Lng, Lat: o.Lat, Path: o.Path}
	}
	if err := s.db.Select("id", "plant_id", "code", "name").Order("id").Find(&src.units).Error; err != nil {
		return nil, fmt.Errorf("读工艺单元: %w", err)
	}
	if err := s.db.Select("id", "plant_id", "code", "name", "kind", "lng", "lat").Order("id").Find(&src.stations).Error; err != nil {
		return nil, fmt.Errorf("读泵站: %w", err)
	}
	if err := s.db.Select("id", "plant_id", "kind", "road", "lng", "lat").Order("id").Find(&src.manholes).Error; err != nil {
		return nil, fmt.Errorf("读检查井: %w", err)
	}
	if err := s.db.Select("id", "plant_id", "code", "kind", "river", "lng", "lat").Order("id").Find(&src.outfalls).Error; err != nil {
		return nil, fmt.Errorf("读排口: %w", err)
	}
	if err := s.db.Select("id", "plant_id", "code", "name", "lng", "lat").Order("id").Find(&src.ruralSt).Error; err != nil {
		return nil, fmt.Errorf("读农污站: %w", err)
	}
	if err := s.db.Order("id").Find(&src.water).Error; err != nil {
		return nil, fmt.Errorf("读易涝点: %w", err)
	}
	if err := s.db.Order("id").Find(&src.rivers).Error; err != nil {
		return nil, fmt.Errorf("读断面: %w", err)
	}
	if err := s.db.Order("id").Find(&src.sources).Error; err != nil {
		return nil, fmt.Errorf("读水源: %w", err)
	}
	if err := s.db.Order("id").Find(&src.splants).Error; err != nil {
		return nil, fmt.Errorf("读水厂: %w", err)
	}
	if err := s.db.Order("id").Find(&src.dmas).Error; err != nil {
		return nil, fmt.Errorf("读DMA: %w", err)
	}
	if err := s.db.Order("id").Find(&src.houses).Error; err != nil {
		return nil, fmt.Errorf("读二供泵房: %w", err)
	}
	if err := s.db.Order("id").Find(&src.qps).Error; err != nil {
		return nil, fmt.Errorf("读供水水质点: %w", err)
	}
	if err := s.db.Order("id").Find(&src.reservoirs).Error; err != nil {
		return nil, fmt.Errorf("读水库: %w", err)
	}
	if err := s.db.Order("id").Find(&src.gates).Error; err != nil {
		return nil, fmt.Errorf("读闸站: %w", err)
	}
	if err := s.db.Order("id").Find(&src.levees).Error; err != nil {
		return nil, fmt.Errorf("读堤防: %w", err)
	}
	if err := s.db.Order("id").Find(&src.cams).Error; err != nil {
		return nil, fmt.Errorf("读摄像头: %w", err)
	}
	var mcodes []string
	if err := s.db.Model(&model.MetricDef{}).Pluck("code", &mcodes).Error; err != nil {
		return nil, fmt.Errorf("读指标: %w", err)
	}
	for _, c := range mcodes {
		src.metrics[c] = true
	}
	var devs []iotDevRow
	if err := s.db.Model(&model.Device{}).Select("id", "plant_id", "unit_id", "station_id", "name", "category", "station_type").Order("id").Find(&devs).Error; err != nil {
		return nil, fmt.Errorf("读设备资产: %w", err)
	}
	devByID := map[uint]iotDevRow{}
	for _, d := range devs {
		devByID[d.ID] = d
		src.byPlant[d.PlantID] = append(src.byPlant[d.PlantID], d)
		if d.UnitID > 0 {
			src.byUnit[d.UnitID] = append(src.byUnit[d.UnitID], d)
		}
		if d.StationType == "pump" {
			g := src.station[d.StationID]
			if g == nil {
				g = &iotGear{}
				src.station[d.StationID] = g
			}
			switch {
			case d.Category == "水泵":
				g.Pumps = append(g.Pumps, d)
			case d.Category == "阀门":
				g.Valves = append(g.Valves, d)
			case d.Category == "控制柜":
				g.Cabs = append(g.Cabs, d)
			case d.Category == "仪表" && strings.Contains(d.Name, "流量"):
				g.Flows = append(g.Flows, d)
			}
		}
		if d.StationType == "rural" && d.Category == "仪表" {
			if _, ok := src.rural[d.StationID]; !ok {
				src.rural[d.StationID] = &iotRuralGear{Meter: d, OK: true}
			}
		}
	}
	var vibIDs []uint
	if err := s.db.Raw("SELECT DISTINCT device_id FROM device_readings WHERE code = ? ORDER BY device_id", "vibration").Scan(&vibIDs).Error; err != nil {
		return nil, fmt.Errorf("读振动测点: %w", err)
	}
	for _, id := range vibIDs {
		if d, ok := devByID[id]; ok {
			src.vib = append(src.vib, d)
		}
	}
	var pts []model.MonitorPoint
	if err := s.db.Order("id").Find(&pts).Error; err != nil {
		return nil, fmt.Errorf("读监测点明细: %w", err)
	}
	for _, p := range pts {
		if !iotLegacyPoint(p.Code) {
			continue
		}
		pt := iotPt{ID: p.ID, PlantID: p.PlantID, TargetID: p.TargetID, Code: p.Code, Name: p.Name, Kind: p.Kind, Target: p.Target, Unit: p.Unit, Limit: p.Limit, Lng: p.Lng, Lat: p.Lat}
		switch {
		case p.Kind == "level" && p.Target == "manhole":
			src.mhLevel = append(src.mhLevel, pt)
		case p.Kind == "flow" && p.Target == "manhole":
			src.mhFlow = append(src.mhFlow, pt)
		case p.Kind == "level" && p.Target == "pump":
			if _, ok := src.pumpLevel[p.TargetID]; !ok {
				src.pumpLevel[p.TargetID] = pt
			}
		case p.Kind == "gas":
			src.gasPts = append(src.gasPts, pt)
		case p.Kind == "quality" && p.Target == "outfall":
			src.outQual[p.TargetID] = append(src.outQual[p.TargetID], pt)
		case p.Kind == "quality" && p.Target == "household":
			src.hhQual = append(src.hhQual, pt)
		case p.Kind == "rain":
			src.rainPts = append(src.rainPts, pt)
		}
	}
	return src, nil
}

func (s *iotSeeder) prepare(src *iotSrc) {
	var ws []model.Manhole
	for _, m := range src.manholes {
		if m.Kind == "WS" {
			ws = append(ws, m)
		}
	}
	s.mq = pickManholes(ws, 120, nil)
	excl := make([]bool, len(ws))
	mqSet := map[uint]bool{}
	for _, m := range s.mq {
		mqSet[m.ID] = true
	}
	for i, m := range ws {
		if mqSet[m.ID] {
			excl[i] = true
		}
	}
	s.pg = pickManholes(ws, 80, excl)
	s.mc = pickManholes(src.manholes, 300, nil)
	var rain []model.Outfall
	for _, o := range src.outfalls {
		if o.Kind == "rain" {
			rain = append(rain, o)
		}
	}
	for _, i := range iotPickIndex(len(rain), 60, nil) {
		s.flowOF = append(s.flowOF, rain[i])
	}
}

func pickManholes(all []model.Manhole, want int, excl []bool) []model.Manhole {
	idx := iotPickIndex(len(all), want, excl)
	out := make([]model.Manhole, 0, len(idx))
	for _, i := range idx {
		out = append(out, all[i])
	}
	return out
}

func (s *iotSeeder) ll(plant uint, lng, lat float64) (float64, float64) {
	if lng != 0 || lat != 0 {
		return lng, lat
	}
	o := s.orgs[plant]
	return o.Lng, o.Lat
}

func (s *iotSeeder) regPoint(code, name, target, unit string, plant, targetID uint, limit, lng, lat float64) {
	if code == "" {
		return
	}
	if _, ok := s.mp[code]; ok {
		return
	}
	if _, ok := s.want[code]; ok {
		return
	}
	lng, lat = s.ll(plant, lng, lat)
	s.want[code] = model.MonitorPoint{
		PlantID: plant, Code: code, Name: iotClip(name, 60), Kind: "iot", Target: iotClip(target, 16),
		TargetID: targetID, Unit: unit, Limit: limit, Lng: lng, Lat: lat, Online: false,
	}
	s.wantOrd = append(s.wantOrd, code)
}

func (s *iotSeeder) planPoints(src *iotSrc) {
	for _, m := range s.mq {
		for _, p := range iotMHQualityProps() {
			s.regPoint(iotPtCode("Q", m.ID, p.Code), mhName(m)+p.Name, "manhole", p.Unit, m.PlantID, m.ID, iotQLimit(p.Code), m.Lng, m.Lat)
		}
	}
	for _, m := range s.mc {
		s.regPoint(iotPtCode("C", m.ID, "disp"), mhName(m)+"位移", "manhole", "mm", m.PlantID, m.ID, 50, m.Lng, m.Lat)
		s.regPoint(iotPtCode("C", m.ID, "full"), mhName(m)+"满溢", "manhole", "", m.PlantID, m.ID, 0.5, m.Lng, m.Lat)
	}
	for _, m := range s.pg {
		for _, p := range iotGasProps() {
			s.regPoint(iotPtCode("G", m.ID, p.Code), mhName(m)+p.Name, "manhole", p.Unit, m.PlantID, m.ID, iotGasLimit(p.Code), m.Lng, m.Lat)
		}
	}
	for _, o := range s.flowOF {
		s.regPoint(iotPtCode("F", o.ID, "flow"), o.River+"雨水口流量", "outfall", "m³/h", o.PlantID, o.ID, 0, o.Lng, o.Lat)
	}
	for _, o := range src.outfalls {
		if o.Kind != "cso" {
			continue
		}
		s.regPoint(iotPtCode("S", o.ID, "lv"), o.River+"截流井液位", "outfall", "m", o.PlantID, o.ID, 3, o.Lng, o.Lat)
		s.regPoint(iotPtCode("S", o.ID, "gt"), o.River+"截流闸开度", "outfall", "%", o.PlantID, o.ID, 0, o.Lng, o.Lat)
		s.regPoint(iotPtCode("S", o.ID, "ov"), o.River+"溢流状态", "outfall", "", o.PlantID, o.ID, 0.5, o.Lng, o.Lat)
		s.regPoint(iotPtCode("S", o.ID, "fl"), o.River+"溢流流量", "outfall", "m³/h", o.PlantID, o.ID, 0, o.Lng, o.Lat)
	}
	for _, r := range src.rivers {
		for _, p := range []struct {
			suf, name, unit string
			lim             float64
		}{
			{"do", "溶解氧", "mg/L", 0}, {"cod", "COD", "mg/L", 40}, {"nh3", "氨氮", "mg/L", 2},
			{"tp", "总磷", "mg/L", 0.4}, {"tr", "透明度", "m", 0}, {"orp", "ORP", "mV", 0}, {"lv", "水位", "m", 0},
		} {
			s.regPoint(iotPtCode("R", r.ID, p.suf), r.River+r.Name+p.name, "river", p.unit, r.PlantID, r.ID, p.lim, r.Lng, r.Lat)
		}
	}
	for _, w := range src.water {
		lim := w.HistMax
		if lim <= 0 {
			lim = 30
		}
		s.regPoint(iotPtCode("W", w.ID, "d"), w.Name+"积水", "waterlog", "cm", w.PlantID, w.ID, lim, w.Lng, w.Lat)
	}
	s.planSupplyHydroPoints(src)
	for _, c := range src.cams {
		lng, lat := s.ll(c.PlantID, 0, 0)
		lng += float64(int(c.ID)%10) * 0.0008
		lat += float64(int(c.ID)/10%10) * 0.0008
		s.regPoint(iotPtCode("V", c.ID, "on"), c.Name+"在线", "camera", "", c.PlantID, c.ID, 0, lng, lat)
	}
}

func mhName(m model.Manhole) string {
	if m.Road != "" {
		return m.Road + "检查井"
	}
	return fmt.Sprintf("检查井%d", m.ID)
}

func iotQLimit(code string) float64 {
	return map[string]float64{"cod": 500, "nh3": 45, "tn": 70, "tp": 8, "tss": 500}[code]
}

func iotGasLimit(code string) float64 {
	return map[string]float64{"h2s": 10, "ch4": 25, "co": 50, "tvoc": 40}[code]
}

func (s *iotSeeder) planSupplyHydroPoints(src *iotSrc) {
	reg := func(prefix string, id, plant uint, lng, lat float64, target, base string, items []struct {
		suf, name, unit string
		lim             float64
	}) {
		for _, it := range items {
			s.regPoint(iotPtCode(prefix, id, it.suf), base+it.name, target, it.unit, plant, id, it.lim, lng, lat)
		}
	}
	fp := []struct {
		suf, name, unit string
		lim             float64
	}{{"fl", "流量", "m³/h", 0}, {"pr", "压力", "MPa", 0}}
	for _, d := range src.dmas {
		items := fp
		if d.Grade == 2 {
			reg("X", d.ID, d.PlantID, d.Lng, d.Lat, "sup_dma", d.Name, items)
		} else {
			reg("D", d.ID, d.PlantID, d.Lng, d.Lat, "sup_dma", d.Name, items)
		}
		reg("N", d.ID, d.PlantID, d.Lng, d.Lat, "sup_dma", d.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"n", "噪声", "dB", 90}})
	}
	for _, q := range src.qps {
		reg("U", q.ID, q.PlantID, q.Lng, q.Lat, "sup_quality", q.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"cl", "余氯", "mg/L", 0}, {"tb", "浊度", "NTU", 1}})
	}
	for _, h := range src.houses {
		reg("K", h.ID, h.PlantID, h.Lng, h.Lat, "sup_pumphouse", h.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"lv", "液位", "%", 0}, {"cl", "余氯", "mg/L", 0}})
	}
	for _, p := range src.splants {
		reg("P", p.ID, p.PlantID, p.Lng, p.Lat, "sup_plant", p.Name, []struct {
			suf, name, unit string
			lim             float64
		}{
			{"tb", "沉淀池浊度", "NTU", 0}, {"hl", "水头损失", "m", 0}, {"ct", "接触时间", "min", 0},
			{"lv", "清水池液位", "m", 0}, {"fq", "送水泵频率", "Hz", 0}, {"kwh", "电量", "kWh", 0},
		})
	}
	for _, r := range src.sources {
		reg("A", r.ID, r.PlantID, r.Lng, r.Lat, "sup_source", r.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"tb", "浊度", "NTU", 0}, {"cl", "余氯", "mg/L", 0}, {"ph", "pH", "", 0}, {"tp", "水温", "℃", 0}})
	}
	for _, r := range src.reservoirs {
		reg("H", r.ID, r.PlantID, r.Lng, r.Lat, "hyd_reservoir", r.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"lv", "水位", "m", r.FloodLimit}, {"in", "入库", "m³/s", 0}, {"ou", "出库", "m³/s", 0}})
	}
	for _, g := range src.gates {
		reg("J", g.ID, g.PlantID, g.Lng, g.Lat, "hyd_gate", g.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"op", "开度", "%", 0}, {"fl", "流量", "m³/s", 0}})
	}
	for _, v := range src.levees {
		reg("L", v.ID, v.PlantID, v.Lng, v.Lat, "hyd_levee", v.Name, []struct {
			suf, name, unit string
			lim             float64
		}{{"lv", "水位", "m", v.Warn}, {"sp", "渗压", "kPa", 0}, {"dp", "位移", "mm", 0}})
	}
}

func (s *iotSeeder) flushPoints() error {
	if len(s.wantOrd) == 0 {
		return nil
	}
	batch := make([]model.MonitorPoint, 0, len(s.wantOrd))
	for _, c := range s.wantOrd {
		batch = append(batch, s.want[c])
	}
	if err := s.db.CreateInBatches(&batch, 300).Error; err != nil {
		return fmt.Errorf("写监测点: %w", err)
	}
	s.addedPts = len(batch)
	codes := make([]string, len(batch))
	for i := range batch {
		codes[i] = batch[i].Code
	}
	for i := 0; i < len(codes); i += 400 {
		j := i + 400
		if j > len(codes) {
			j = len(codes)
		}
		var part []model.MonitorPoint
		if err := s.db.Select("id", "code").Where("code IN ?", codes[i:j]).Find(&part).Error; err != nil {
			return fmt.Errorf("回读监测点: %w", err)
		}
		for _, p := range part {
			s.mp[p.Code] = p.ID
		}
	}
	for _, c := range codes {
		if s.mp[c] == 0 {
			return fmt.Errorf("监测点 %s 写入后没有 id", c)
		}
	}
	return nil
}

func (s *iotSeeder) mustPt(code string) (uint, string, bool) {
	id := s.mp[code]
	return id, code, id > 0
}

func (s *iotSeeder) planDevices(src *iotSrc) {
	s.planPlants(src)
	s.planStations(src)
	s.planManholes(src)
	s.planOutfalls(src)
	s.planRainRiver(src)
	s.planHouseholdRural(src)
	s.planSupplyHydro(src)
	s.planVideoWQVib(src)
}

func (s *iotSeeder) add(code, name, product string, plant uint, typ string, id uint, lng, lat float64, bat bool, binds []IotBind) {
	if code == "" || plant == 0 || product == "" || s.queued[code] {
		return
	}
	s.queued[code] = true
	s.nDev[product]++
	lng, lat = s.ll(plant, lng, lat)
	d := IotDevice{
		IotCode: code, Name: iotClip(name, 90), ProductKey: product, PlantID: plant,
		TargetType: iotClip(typ, 16), TargetID: id, Lng: lng, Lat: lat, Battery: bat,
	}
	if !s.haveDev[code] {
		s.insertDev = append(s.insertDev, d)
	}
	s.touchAdp(plant, product)
	for _, b := range binds {
		s.noteBind(d, b)
	}
}

func (s *iotSeeder) noteBind(d IotDevice, b IotBind) {
	if b.PropCode == "" || b.Target == "" || b.TargetID == 0 {
		return
	}
	if b.Target == "device" {
		b.TargetCode = iotReadingCode(b.TargetCode)
		if b.TargetCode == "" || len(b.TargetCode) > 16 {
			return
		}
	}
	if b.Target == "metric" && !s.metrics[b.TargetCode] {
		s.skipMetric++
		return
	}
	b.IotCode = d.IotCode
	b.ProductKey = d.ProductKey
	if b.Agg == "" {
		b.Agg = "last"
	}
	key := iotBindKey(b)
	if s.haveBind[key] || s.queuedB[key] {
		return
	}
	if b.Target != "metric" {
		occ := iotOccKey(b)
		if owner, ok := s.occ[occ]; ok && owner != d.IotCode {
			s.skipOcc++
			return
		}
		s.occ[occ] = d.IotCode
	}
	s.queuedB[key] = true
	s.insertBind = append(s.insertBind, b)
	s.nBind[d.ProductKey]++
	s.bumpSample(d.PlantID, d.ProductKey, b.PropCode)
}

func (s *iotSeeder) touchAdp(plant uint, product string) {
	proto := s.proto[product]
	if proto == "" || plant == 0 {
		return
	}
	k := fmt.Sprintf("%d\x00%s", plant, proto)
	a := s.adp[k]
	if a == nil {
		a = &iotAdpAcc{Plant: int(plant), Proto: proto, Sample: 60}
		s.adp[k] = a
	}
}

func (s *iotSeeder) bumpSample(plant uint, product, prop string) {
	s.touchAdp(plant, product)
	k := fmt.Sprintf("%d\x00%s", plant, s.proto[product])
	a := s.adp[k]
	a.Points++
	if sec := s.sampleSec[product+"\x00"+prop]; sec > 0 && (a.Sample == 0 || sec < a.Sample) {
		a.Sample = sec
	}
}

func (s *iotSeeder) mon(prop, code string) (IotBind, bool) {
	id, c, ok := s.mustPt(code)
	if !ok {
		return IotBind{}, false
	}
	return monBind(prop, id, c), true
}

func (s *iotSeeder) mons(pairs [][2]string) []IotBind {
	var out []IotBind
	for _, p := range pairs {
		if b, ok := s.mon(p[0], p[1]); ok {
			out = append(out, b)
		}
	}
	return out
}

func iotFirst(devs []iotDevRow, pred func(iotDevRow) bool) (iotDevRow, bool) {
	for _, d := range devs {
		if pred(d) {
			return d, true
		}
	}
	return iotDevRow{}, false
}

func (s *iotSeeder) planPlants(src *iotSrc) {
	inMeter := map[uint]iotDevRow{}
	outMeter := map[uint]iotDevRow{}
	for _, list := range src.byPlant {
		for _, d := range list {
			if strings.Contains(d.Name, "进水COD") {
				if _, ok := inMeter[d.PlantID]; !ok {
					inMeter[d.PlantID] = d
				}
			}
			if strings.Contains(d.Name, "出水五参数") {
				if _, ok := outMeter[d.PlantID]; !ok {
					outMeter[d.PlantID] = d
				}
			}
		}
	}
	seenPlant := map[uint]bool{}
	for _, u := range src.units {
		if seenPlant[u.PlantID] {
			continue
		}
		seenPlant[u.PlantID] = true
		plant := u.PlantID
		var binds []IotBind
		for _, m := range []struct{ prop, metric, agg string }{
			{"flow_in", "inflow", "integral"},
			{"cod_in", "cod_in", "avg"}, {"nh3_in", "nh3_in", "avg"}, {"tn_in", "tn_in", "avg"}, {"tp_in", "tp_in", "avg"},
			{"cod_out", "cod_out", "avg"}, {"nh3_out", "nh3_out", "avg"}, {"tn_out", "tn_out", "avg"}, {"tp_out", "tp_out", "avg"},
		} {
			binds = append(binds, metBind(m.prop, m.agg, m.metric, plant))
		}
		if d, ok := inMeter[plant]; ok {
			for _, p := range []string{"ss_in", "ph_in", "bod_in"} {
				binds = append(binds, devBind(p, d.ID, p))
			}
		}
		if d, ok := outMeter[plant]; ok {
			for _, p := range []string{"ss_out", "ph_out", "bod_out"} {
				binds = append(binds, devBind(p, d.ID, p))
			}
		}
		s.add(iotCode(plant, "WI", plant), fmt.Sprintf("%s进出水", iotPlantCode(plant)), "wwtp_inout", plant, "plant", plant, 0, 0, false, binds)
	}
	for _, u := range src.units {
		binds := iotUnitBinds(u, src.byUnit[u.ID])
		s.add(iotCode(u.PlantID, "WU", u.ID), u.Name, "wwtp_unit", u.PlantID, "plant_unit", u.ID, 0, 0, false, binds)
	}
	for plant, list := range src.byPlant {
		binds := iotMeterBinds(plant, list, src.metrics)
		s.add(iotCode(plant, "WM", plant), fmt.Sprintf("%s分项计量", iotPlantCode(plant)), "wwtp_meter", plant, "plant", plant, 0, 0, false, binds)
	}
}

func iotUnitBinds(u model.ProcessUnit, devs []iotDevRow) []IotBind {
	n := u.Name
	has := func(s string) bool { return strings.Contains(n, s) }
	bio := has("生物") || has("IFAS") || has("AGS")
	var out []IotBind
	add := func(prop string, pred func(iotDevRow) bool) {
		if d, ok := iotFirst(devs, pred); ok && d.ID > 0 {
			out = append(out, devBind(prop, d.ID, prop))
		}
	}
	if has("格栅") || has("缓冲") {
		add("level", func(d iotDevRow) bool {
			return d.Category == "仪表" && strings.Contains(d.Name, "液位") && !strings.Contains(d.Name, "泥位")
		})
	}
	if has("格栅") {
		add("flow", func(d iotDevRow) bool {
			return d.Category == "仪表" && strings.Contains(d.Name, "电磁流量")
		})
	}
	if bio {
		add("air_flow", func(d iotDevRow) bool { return strings.Contains(d.Name, "气体流量") })
		add("air_press", func(d iotDevRow) bool { return d.Category == "鼓风机" })
		add("valve_open", func(d iotDevRow) bool {
			return d.Category == "阀门" && strings.Contains(d.Name, "调节阀")
		})
		add("ras_flow", func(d iotDevRow) bool {
			return d.Category == "水泵" && (strings.Contains(d.Name, "内回流") || strings.Contains(d.Name, "外回流"))
		})
	}
	if has("二沉") || has("初沉") || has("MBR") {
		add("sludge_level", func(d iotDevRow) bool { return strings.Contains(d.Name, "泥位") })
	}
	if has("二沉") || has("MBR") {
		add("was_flow", func(d iotDevRow) bool { return strings.Contains(d.Name, "剩余污泥") })
	}
	if has("MBR") {
		add("tmp", func(d iotDevRow) bool { return strings.Contains(d.Name, "跨膜压差") })
		add("flux", func(d iotDevRow) bool { return strings.Contains(d.Name, "产水泵") })
	}
	if has("AGS") {
		add("cycle_stage", func(d iotDevRow) bool { return d.Category == "仪表" })
		add("svi", func(d iotDevRow) bool { return d.Category == "仪表" })
	}
	if has("紫外") {
		add("uv", func(d iotDevRow) bool { return d.Category == "紫外模块" })
	}
	if has("消毒") || has("紫外") || has("次氯") {
		add("reuse_flow", func(d iotDevRow) bool {
			return strings.Contains(d.Name, "流量")
		})
		add("naclo_flow", func(d iotDevRow) bool { return strings.Contains(d.Name, "次氯酸钠") })
	}
	if has("除臭") {
		add("h2s", func(d iotDevRow) bool { return d.Category == "气体检测" })
		add("nh3", func(d iotDevRow) bool { return d.Category == "气体检测" })
	}
	if has("污泥") {
		add("sludge_tank_level", func(d iotDevRow) bool { return d.Category == "储泥仓" })
		add("sludge_valve", func(d iotDevRow) bool { return d.Category == "阀门" })
	}
	return out
}

func iotMeterBinds(plant uint, devs []iotDevRow, metrics map[string]bool) []IotBind {
	find := func(pred func(iotDevRow) bool) (iotDevRow, bool) { return iotFirst(devs, pred) }
	var out []IotBind
	link := func(prop, metric, agg string, pred func(iotDevRow) bool) {
		if d, ok := find(pred); ok {
			out = append(out, devBind(prop, d.ID, prop))
		}
		if metric != "" && metrics[metric] {
			out = append(out, metBind(prop, agg, metric, plant))
		}
	}
	link("power_blow", "power", "sum", func(d iotDevRow) bool { return d.Category == "鼓风机" })
	link("power_lift", "power", "sum", func(d iotDevRow) bool {
		return d.Category == "水泵" && strings.Contains(d.Name, "进水潜污泵")
	})
	link("power_dewater", "power", "sum", func(d iotDevRow) bool {
		return d.Category == "离心机" || d.Category == "脱水机"
	})
	link("power_dose", "power", "sum", func(d iotDevRow) bool { return d.Category == "加药泵" })
	link("flow_pac", "pac", "sum", func(d iotDevRow) bool { return strings.Contains(d.Name, "PAC") })
	link("flow_carbon", "carbon", "sum", func(d iotDevRow) bool { return strings.Contains(d.Name, "碳源") })
	link("flow_pam", "", "", func(d iotDevRow) bool { return strings.Contains(d.Name, "PAM") })
	link("flow_naclo", "", "", func(d iotDevRow) bool { return strings.Contains(d.Name, "次氯酸钠") })
	link("air_flow", "", "", func(d iotDevRow) bool { return d.Category == "鼓风机" })
	link("air_press", "", "", func(d iotDevRow) bool { return d.Category == "鼓风机" })
	return out
}

func (s *iotSeeder) planStations(src *iotSrc) {
	for _, st := range src.stations {
		g := src.station[st.ID]
		if g == nil {
			g = &iotGear{}
		}
		if st.Kind == "storage" {
			var binds []IotBind
			if p, ok := src.pumpLevel[st.ID]; ok {
				binds = append(binds, monBind("level", p.ID, p.Code))
			}
			if len(g.Flows) > 0 {
				binds = append(binds, devBind("flow_in", g.Flows[0].ID, "flow_in"), devBind("flow_out", g.Flows[0].ID, "flow_out"))
			}
			if len(g.Valves) > 0 {
				binds = append(binds, devBind("flush", g.Valves[0].ID, "flush"), devBind("drain", g.Valves[0].ID, "drain"))
			}
			s.add(iotCode(st.PlantID, "ST", st.ID), st.Name, "storage_tank", st.PlantID, "storage", st.ID, st.Lng, st.Lat, false, binds)
			continue
		}
		var binds []IotBind
		if p, ok := src.pumpLevel[st.ID]; ok {
			binds = append(binds, monBind("forebay_level", p.ID, p.Code))
		}
		if len(g.Pumps) > 0 {
			id := g.Pumps[0].ID
			binds = append(binds, devBind("current", id, "current"), devBind("freq", id, "freq"), devBind("pump_run", id, "run"))
		}
		if len(g.Flows) > 0 {
			binds = append(binds, devBind("out_flow", g.Flows[0].ID, "flow"))
		}
		if len(g.Valves) > 0 {
			binds = append(binds, devBind("gate_open", g.Valves[0].ID, "gate"))
		}
		if len(g.Cabs) > 0 {
			id := g.Cabs[0].ID
			for _, p := range []string{"run_mode", "room_temp", "room_hum", "smoke", "flood", "fan_state"} {
				code := p
				if p == "run_mode" {
					code = "mode"
				}
				binds = append(binds, devBind(p, id, code))
			}
		}
		s.add(iotCode(st.PlantID, "PU", st.ID), st.Name, "pump_rtu", st.PlantID, "pump", st.ID, st.Lng, st.Lat, false, binds)
	}
}

func (s *iotSeeder) planManholes(src *iotSrc) {
	for _, p := range src.mhLevel {
		s.add(iotCode(p.PlantID, "ML", p.ID), p.Name, "manhole_level", p.PlantID, "manhole", p.TargetID, p.Lng, p.Lat, true, []IotBind{monBind("level", p.ID, p.Code)})
	}
	for _, p := range src.mhFlow {
		s.add(iotCode(p.PlantID, "MF", p.ID), p.Name, "manhole_flow", p.PlantID, "manhole", p.TargetID, p.Lng, p.Lat, true, []IotBind{monBind("flow", p.ID, p.Code)})
	}
	for _, m := range s.mq {
		var pairs [][2]string
		for _, p := range iotMHQualityProps() {
			pairs = append(pairs, [2]string{p.Code, iotPtCode("Q", m.ID, p.Code)})
		}
		s.add(iotCode(m.PlantID, "MQ", m.ID), mhName(m)+"水质", "manhole_quality", m.PlantID, "manhole", m.ID, m.Lng, m.Lat, true, s.mons(pairs))
	}
	for _, m := range s.mc {
		s.add(iotCode(m.PlantID, "MC", m.ID), mhName(m)+"井盖", "manhole_cover", m.PlantID, "manhole", m.ID, m.Lng, m.Lat, true, s.mons([][2]string{
			{"disp", iotPtCode("C", m.ID, "disp")}, {"full", iotPtCode("C", m.ID, "full")},
		}))
	}
	for _, p := range src.gasPts {
		s.add(iotCode(p.PlantID, "PGP", p.ID), p.Name, "pipe_gas", p.PlantID, "pump", p.TargetID, p.Lng, p.Lat, false, []IotBind{monBind("h2s", p.ID, p.Code)})
	}
	for _, m := range s.pg {
		var pairs [][2]string
		for _, p := range iotGasProps() {
			pairs = append(pairs, [2]string{p.Code, iotPtCode("G", m.ID, p.Code)})
		}
		s.add(iotCode(m.PlantID, "PGM", m.ID), mhName(m)+"气体", "pipe_gas", m.PlantID, "manhole", m.ID, m.Lng, m.Lat, true, s.mons(pairs))
	}
}

func (s *iotSeeder) planOutfalls(src *iotSrc) {
	want := map[uint]model.Outfall{}
	for _, o := range src.outfalls {
		if _, ok := src.outQual[o.ID]; ok {
			want[o.ID] = o
		}
	}
	flow := map[uint]bool{}
	for _, o := range s.flowOF {
		want[o.ID] = o
		flow[o.ID] = true
	}
	ids := make([]uint, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		o := want[id]
		var binds []IotBind
		for _, p := range src.outQual[id] {
			prop := "cod"
			if strings.Contains(p.Name, "氨氮") {
				prop = "nh3"
			} else if strings.Contains(p.Name, "总磷") || strings.Contains(p.Name, "TP") {
				prop = "tp"
			}
			binds = append(binds, monBind(prop, p.ID, p.Code))
		}
		if flow[id] {
			if b, ok := s.mon("flow", iotPtCode("F", id, "flow")); ok {
				binds = append(binds, b)
			}
		}
		s.add(iotCode(o.PlantID, "OF", o.ID), o.River+"排口", "outfall_monitor", o.PlantID, "outfall", o.ID, o.Lng, o.Lat, true, binds)
	}
	for _, o := range src.outfalls {
		if o.Kind != "cso" {
			continue
		}
		s.add(iotCode(o.PlantID, "CO", o.ID), o.River+"截流井", "cso_well", o.PlantID, "cso", o.ID, o.Lng, o.Lat, false, s.mons([][2]string{
			{"level", iotPtCode("S", o.ID, "lv")}, {"gate_open", iotPtCode("S", o.ID, "gt")},
			{"overflow", iotPtCode("S", o.ID, "ov")}, {"overflow_flow", iotPtCode("S", o.ID, "fl")},
		}))
	}
}

func (s *iotSeeder) planRainRiver(src *iotSrc) {
	for _, p := range src.rainPts {
		s.add(iotCode(p.PlantID, "RN", p.ID), p.Name, "rain_gauge", p.PlantID, "rain", p.ID, p.Lng, p.Lat, true, []IotBind{monBind("rain", p.ID, p.Code)})
	}
	for _, w := range src.water {
		s.add(iotCode(w.PlantID, "WL", w.ID), w.Name, "waterlog", w.PlantID, "waterlog", w.ID, w.Lng, w.Lat, true, s.mons([][2]string{
			{"depth", iotPtCode("W", w.ID, "d")},
		}))
	}
	props := [][2]string{{"do", "do"}, {"cod", "cod"}, {"nh3", "nh3"}, {"tp", "tp"}, {"trans", "tr"}, {"orp", "orp"}, {"level", "lv"}}
	for _, r := range src.rivers {
		var pairs [][2]string
		for _, p := range props {
			pairs = append(pairs, [2]string{p[0], iotPtCode("R", r.ID, p[1])})
		}
		s.add(iotCode(r.PlantID, "RV", r.ID), r.River+r.Name, "river_section", r.PlantID, "river", r.ID, r.Lng, r.Lat, true, s.mons(pairs))
	}
}

func (s *iotSeeder) planHouseholdRural(src *iotSrc) {
	for _, p := range src.hhQual {
		s.add(iotCode(p.PlantID, "HH", p.ID), p.Name, "household_outlet", p.PlantID, "household", p.TargetID, p.Lng, p.Lat, true, []IotBind{monBind("cod", p.ID, p.Code)})
	}
	for _, r := range src.ruralSt {
		var binds []IotBind
		if g := src.rural[r.ID]; g != nil && g.OK {
			for _, p := range []string{"heartbeat", "energy", "cod", "nh3", "tp"} {
				code := p
				if p == "heartbeat" {
					code = "hb"
				}
				if p == "energy" {
					code = "kwh"
				}
				binds = append(binds, devBind(p, g.Meter.ID, code))
			}
		}
		s.add(iotCode(r.PlantID, "RU", r.ID), r.Name, "rural_station", r.PlantID, "rural", r.ID, r.Lng, r.Lat, true, binds)
	}
}

func (s *iotSeeder) planSupplyHydro(src *iotSrc) {
	for _, d := range src.dmas {
		prefix, prod, kind := "D", "supply_dma", "SD"
		if d.Grade == 2 {
			prefix, prod, kind = "X", "supply_trunk", "SX"
		}
		s.add(iotCode(d.PlantID, kind, d.ID), d.Name, prod, d.PlantID, "sup_dma", d.ID, d.Lng, d.Lat, false, s.mons([][2]string{
			{"flow", iotPtCode(prefix, d.ID, "fl")}, {"press", iotPtCode(prefix, d.ID, "pr")},
		}))
		s.add(iotCode(d.PlantID, "SN", d.ID), d.Name+"噪声", "supply_noise", d.PlantID, "sup_dma", d.ID, d.Lng, d.Lat, true, s.mons([][2]string{
			{"noise", iotPtCode("N", d.ID, "n")},
		}))
	}
	for _, q := range src.qps {
		s.add(iotCode(q.PlantID, "SQ", q.ID), q.Name, "supply_quality", q.PlantID, "sup_quality", q.ID, q.Lng, q.Lat, false, s.mons([][2]string{
			{"cl", iotPtCode("U", q.ID, "cl")}, {"turb", iotPtCode("U", q.ID, "tb")},
		}))
	}
	for _, h := range src.houses {
		s.add(iotCode(h.PlantID, "SK", h.ID), h.Name, "supply_tank", h.PlantID, "sup_pumphouse", h.ID, h.Lng, h.Lat, false, s.mons([][2]string{
			{"level", iotPtCode("K", h.ID, "lv")}, {"cl", iotPtCode("K", h.ID, "cl")},
		}))
	}
	for _, p := range src.splants {
		s.add(iotCode(p.PlantID, "SP", p.ID), p.Name+"过程", "supply_process", p.PlantID, "sup_plant", p.ID, p.Lng, p.Lat, false, s.mons([][2]string{
			{"sed_turb", iotPtCode("P", p.ID, "tb")}, {"headloss", iotPtCode("P", p.ID, "hl")},
			{"contact_min", iotPtCode("P", p.ID, "ct")}, {"clear_level", iotPtCode("P", p.ID, "lv")},
			{"pump_freq", iotPtCode("P", p.ID, "fq")},
		}))
		s.add(iotCode(p.PlantID, "SE", p.ID), p.Name+"电表", "supply_power", p.PlantID, "sup_plant", p.ID, p.Lng, p.Lat, false, s.mons([][2]string{
			{"kwh", iotPtCode("P", p.ID, "kwh")},
		}))
	}
	for _, r := range src.sources {
		s.add(iotCode(r.PlantID, "SS", r.ID), r.Name, "supply_source", r.PlantID, "sup_source", r.ID, r.Lng, r.Lat, false, s.mons([][2]string{
			{"turb", iotPtCode("A", r.ID, "tb")}, {"cl", iotPtCode("A", r.ID, "cl")},
			{"ph", iotPtCode("A", r.ID, "ph")}, {"temp", iotPtCode("A", r.ID, "tp")},
		}))
	}
	for _, r := range src.reservoirs {
		s.add(iotCode(r.PlantID, "HR", r.ID), r.Name, "hydro_reservoir", r.PlantID, "hyd_reservoir", r.ID, r.Lng, r.Lat, false, s.mons([][2]string{
			{"level", iotPtCode("H", r.ID, "lv")}, {"inflow", iotPtCode("H", r.ID, "in")}, {"outflow", iotPtCode("H", r.ID, "ou")},
		}))
	}
	for _, g := range src.gates {
		s.add(iotCode(g.PlantID, "HG", g.ID), g.Name, "hydro_gate", g.PlantID, "hyd_gate", g.ID, g.Lng, g.Lat, false, s.mons([][2]string{
			{"opening", iotPtCode("J", g.ID, "op")}, {"flow", iotPtCode("J", g.ID, "fl")},
		}))
	}
	for _, v := range src.levees {
		s.add(iotCode(v.PlantID, "HV", v.ID), v.Name, "hydro_levee", v.PlantID, "hyd_levee", v.ID, v.Lng, v.Lat, true, s.mons([][2]string{
			{"level", iotPtCode("L", v.ID, "lv")}, {"seep", iotPtCode("L", v.ID, "sp")}, {"disp", iotPtCode("L", v.ID, "dp")},
		}))
	}
}

func (s *iotSeeder) planVideoWQVib(src *iotSrc) {
	for _, c := range src.cams {
		lng, lat := s.ll(c.PlantID, 0, 0)
		lng += float64(int(c.ID)%10) * 0.0008
		lat += float64(int(c.ID)/10%10) * 0.0008
		s.add(iotCode(c.PlantID, "VC", c.ID), c.Name, "video_status", c.PlantID, "camera", c.ID, lng, lat, false, s.mons([][2]string{
			{"online", iotPtCode("V", c.ID, "on")},
		}))
	}
	bio := map[uint]bool{}
	for _, u := range src.units {
		if strings.Contains(u.Name, "生物") || strings.Contains(u.Name, "IFAS") || strings.Contains(u.Name, "AGS") {
			bio[u.ID] = true
		}
	}
	doPlant := map[uint]bool{}
	mlssPlant := map[uint]bool{}
	for _, list := range src.byPlant {
		for _, d := range list {
			if d.StationType != "plant" || d.Category != "仪表" {
				continue
			}
			cls, props := iotWQProps(d.Name)
			if cls == "" {
				continue
			}
			var binds []IotBind
			for _, p := range props {
				binds = append(binds, devBind(p, d.ID, p))
			}
			prod, kind := "wq_electrode", "QE"
			if cls == "chem" {
				prod, kind = "wq_chem", "QC"
			}
			if cls == "electrode" && strings.Contains(d.Name, "溶解氧") && bio[d.UnitID] && !doPlant[d.PlantID] {
				doPlant[d.PlantID] = true
				binds = append(binds, metBind("do", "avg", "do_avg", d.PlantID))
			}
			if cls == "chem" && strings.Contains(d.Name, "MLSS") && !mlssPlant[d.PlantID] {
				mlssPlant[d.PlantID] = true
				binds = append(binds, metBind("mlss", "avg", "mlss", d.PlantID))
			}
			s.add(iotCode(d.PlantID, kind, d.ID), d.Name, prod, d.PlantID, "plant_device", d.ID, 0, 0, false, binds)
		}
	}
	for _, d := range src.vib {
		s.add(iotCode(d.PlantID, "VB", d.ID), d.Name+"振动", "device_vib", d.PlantID, "plant_device", d.ID, 0, 0, false, []IotBind{
			devBind("vib_de", d.ID, "vibration"), devBind("temp_de", d.ID, "bearing_temp"),
			devBind("vib_nde", d.ID, "vib_nde"), devBind("temp_nde", d.ID, "temp_nde"),
		})
	}
}

func iotWQProps(name string) (string, []string) {
	switch {
	case strings.Contains(name, "五参数"):
		return "electrode", []string{"ph", "do", "cond", "turb", "temp"}
	case strings.Contains(name, "COD"):
		ps := []string{"cod"}
		if strings.Contains(name, "氨氮") {
			ps = append(ps, "nh3")
		}
		return "chem", ps
	case strings.Contains(name, "氨氮") && strings.Contains(name, "硝氮"):
		return "chem", []string{"nh3", "no3n"}
	case strings.Contains(name, "氨氮"):
		return "chem", []string{"nh3"}
	case strings.Contains(name, "总磷"):
		return "chem", []string{"tp"}
	case strings.Contains(name, "MLSS"):
		return "chem", []string{"mlss"}
	case strings.Contains(name, "硝氮"):
		return "chem", []string{"no3n"}
	case strings.Contains(name, "溶解氧"):
		return "electrode", []string{"do"}
	case strings.Contains(name, "ORP"):
		return "electrode", []string{"orp"}
	case strings.Contains(name, "余氯"):
		return "electrode", []string{"cl"}
	case strings.Contains(name, "UVT"):
		return "electrode", []string{"uvt"}
	case strings.Contains(name, "浊度"):
		return "electrode", []string{"turb"}
	case strings.Contains(name, "pH") || strings.Contains(name, "PH"):
		return "electrode", []string{"ph"}
	default:
		return "", nil
	}
}

func (s *iotSeeder) flushDevices() error {
	// Prepare every credential before changing any database verifier. Existing
	// legacy rows are migrated at startup, while existing key files are reused.
	codes := make(map[string]bool, len(s.haveDev)+len(s.insertDev))
	for code := range s.haveDev {
		codes[code] = true
	}
	for _, d := range s.insertDev {
		codes[d.IotCode] = true
	}
	verifiers := make(map[string]string, len(codes))
	for code := range codes {
		credential, err := t29i3DeviceKey(code, true)
		if err != nil {
			return err
		}
		verifier, err := t29i3KeyVerifier(code, credential)
		if err != nil {
			return err
		}
		verifiers[code] = verifier
	}
	for i := range s.insertDev {
		s.insertDev[i].SecretHash = verifiers[s.insertDev[i].IotCode]
	}
	// Credential SQL is kept out of logger output, including on failures.
	return s.db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		for code := range s.haveDev {
			if err := tx.Model(&IotDevice{}).Where("iot_code = ? AND (secret_hash IS NULL OR secret_hash <> ?)", code, verifiers[code]).
				Update("secret_hash", verifiers[code]).Error; err != nil {
				return fmt.Errorf("cannot migrate device verifier")
			}
		}
		if len(s.insertDev) > 0 {
			if err := tx.CreateInBatches(&s.insertDev, 300).Error; err != nil {
				return fmt.Errorf("cannot write device verifiers")
			}
		}
		if len(s.insertBind) > 0 {
			if err := tx.CreateInBatches(&s.insertBind, 300).Error; err != nil {
				return fmt.Errorf("写绑定失败")
			}
		}
		return nil
	})
}

func (s *iotSeeder) flushAdapters() error {
	var have []IotAdapter
	if err := s.db.Select("plant_id", "protocol").Find(&have).Error; err != nil {
		return fmt.Errorf("读适配器: %w", err)
	}
	got := map[string]bool{}
	for _, a := range have {
		got[fmt.Sprintf("%d\x00%s", a.PlantID, a.Protocol)] = true
	}
	var rows []IotAdapter
	for k, a := range s.adp {
		if got[k] || a.Plant == 0 || a.Proto == "" {
			continue
		}
		sec := a.Sample
		if sec <= 0 {
			sec = 60
		}
		rows = append(rows, IotAdapter{
			Name:     fmt.Sprintf("%s %s", iotPlantCode(uint(a.Plant)), strings.ToUpper(a.Proto)),
			Protocol: a.Proto, PlantID: uint(a.Plant), ProductKey: a.Proto,
			PointCount: a.Points, SampleSec: sec, Status: "idle",
		})
	}
	if len(rows) == 0 {
		return nil
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].PlantID != rows[j].PlantID {
			return rows[i].PlantID < rows[j].PlantID
		}
		return rows[i].Protocol < rows[j].Protocol
	})
	if err := s.db.CreateInBatches(&rows, 100).Error; err != nil {
		return fmt.Errorf("写适配器: %w", err)
	}
	s.addedAdp = len(rows)
	return nil
}

func (s *iotSeeder) logDone() {
	keys := make([]string, 0, len(s.nDev))
	for k := range s.nDev {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var devs int
	for _, k := range keys {
		devs += s.nDev[k]
		log.Printf("[iot] seed %-18s 设备 %4d 本次绑定 %4d", k, s.nDev[k], s.nBind[k])
	}
	log.Printf("[iot] seed 合计设备 %d，本次新增监测点 %d、设备 %d、绑定 %d、适配器 %d，跳过冲突绑定 %d、缺指标 %d",
		devs, s.addedPts, len(s.insertDev), len(s.insertBind), s.addedAdp, s.skipOcc, s.skipMetric)
}
