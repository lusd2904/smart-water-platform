package handler

// ext_iot_api.go 物联网后台接口（T25 第 0 批 0-C）。
//
// 读接口挂在 /api/iot，按当前视角 PlantIDs 过滤；集团视角额外看见 plant_id=0 的适配器。
// 三个率取 iot_device.last_seen 与 iot_stats_hour，不读随机种子。
// 映射与阈值写接口校验业务按钮 iot.bind.edit，并写入 biz_audit_logs。
// 设备密钥摘要 SecretHash 不进入任何响应。

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		g := a.Group("/iot")
		g.GET("/overview", h.iotOverview)
		g.GET("/products", h.iotProducts)
		g.GET("/devices", h.iotDevices)
		g.GET("/devices/:code", h.iotDeviceDetail)
		g.GET("/binds", h.iotBinds)
		g.GET("/adapters", h.iotAdapters)
		g.POST("/binds", h.iotBindCreate)
		g.PUT("/binds/:id", h.iotBindUpdate)
		g.DELETE("/binds/:id", h.iotBindDelete)
		g.PUT("/devices/:code/desired", h.iotDesiredUpdate)
	})
}

// iotModeFields 在业务数据顶层透传运行模式，沿用现有响应信封与字段类型。
func iotModeFields(out gin.H) {
	enabled := iotEnabled()
	out["iotEnabled"] = enabled
	out["iotModeNote"] = ""
	if !enabled {
		out["iotModeNote"] = "实时物联网模拟链路未开启（轻量演示模式），当前展示静态台账与历史快照；需实时上报请启用 iot profile"
	}
}

const iotRateCaliber = "online_rate=在线监测点数/应在线监测点数×100%；arrival_rate=实收属性点数(received)/应收属性点数(expected)×100%；valid_rate=有效属性点数(valid)/实收属性点数(received)×100%。分母为0时比率为空或按既有接口定义返回0。"
const iotBasisNote = "统一口径来源：调研 6.4 与计划 3.6 指标字典 online_rate / arrival_rate / valid_rate。演示环境数据来自模拟器，演示口径，非考核。"

func iotBasis(window string) gin.H {
	w := "统计窗口为自然日（Asia/Shanghai 0 点至次日 0 点）。"
	if window == "24h" {
		w = "统计窗口为滚动 24 小时。"
	}
	return gin.H{
		"window":      w + "驾驶舱可传 window=24h。",
		"rateCaliber": iotRateCaliber,
		"onlineRate":  "在线监测点数/应在线监测点数×100%。在线 = 设备标记 online 且距 last_seen 不超过 3 个采集周期（周期取该产品属性最小 sample_sec，缺省 60 秒）。计划 3.6 online_rate；超过 3 个周期无报文记离线见调研 6.4。",
		"arrivalRate": "实收属性点数(received)/应收属性点数(expected)×100%（iot_stats_hour.received/expected）。补传计入实收，重复报文不重复计。调研 6.4 与计划 3.6 arrival_rate。",
		"validRate":   "有效属性点数(valid)/实收属性点数(received)×100%（iot_stats_hour.valid/received，valid 为 q=0）。超量程、恒值、突变、缺测、维护、故障不计通过，缺测不补 0。调研 6.4 与计划 3.6 valid_rate。",
		"hourly":      "单设备 24 小时曲线：到报率、有效率按该小时统计。该小时在线率在 received>0 时记 100，否则记 0；当前小时若 last_seen 仍在 3 个周期内记 100。没有逐秒在线时长。",
		"note":        iotBasisNote,
	}
}

var iotCategoryName = map[string]string{
	"wwtp": "污水厂", "drainage": "排水", "supply": "供水", "hydro": "水利", "video": "视频", "common": "公共",
}

func iotCatName(cat string) string {
	if n := iotCategoryName[cat]; n != "" {
		return n
	}
	if cat == "" {
		return "未分类"
	}
	return cat
}

func iotProtocolKind(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "opcua", "s7":
		return "SCADA"
	case "gb28181":
		return "视频"
	case "http":
		return "外部"
	default:
		return "IoT"
	}
}

func iotMustScope(c *gin.Context) (*mw.Scope, bool) {
	v, ok := c.Get("sw.scope")
	if !ok || v == nil {
		resp.Fail(c, http.StatusUnauthorized, "未登录")
		return nil, false
	}
	sc, ok := v.(*mw.Scope)
	if !ok || sc == nil {
		resp.Fail(c, http.StatusUnauthorized, "未登录")
		return nil, false
	}
	return sc, true
}

func iotHasPlants(sc *mw.Scope) bool { return sc != nil && len(sc.PlantIDs) > 0 }

func iotIsGroup(sc *mw.Scope) bool { return sc != nil && sc.Org.Type == "group" }

func iotApplyPlant(db *gorm.DB, sc *mw.Scope, col string) *gorm.DB {
	if iotIsGroup(sc) {
		return db.Where(col+" IN ? OR "+col+" = 0", sc.PlantIDs)
	}
	return db.Where(col+" IN ?", sc.PlantIDs)
}

func iotWindow(now time.Time, window string) (start, end time.Time, label string) {
	now = now.In(bizLoc)
	if window == "24h" {
		return now.Add(-24 * time.Hour), now, "24h"
	}
	start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, bizLoc)
	return start, start.Add(24 * time.Hour), "day"
}

func iotPage(c *gin.Context, def, max int) (int, int) {
	p, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	s, _ := strconv.Atoi(c.DefaultQuery("size", strconv.Itoa(def)))
	if p < 1 {
		p = 1
	}
	if s < 1 || s > max {
		s = def
	}
	return p, s
}

func iotCut(n, page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	start := (page - 1) * size
	if start > n {
		start = n
	}
	end := start + size
	if end > n {
		end = n
	}
	return start, end
}

type iotStatSum struct {
	IotCode  string
	Expected int
	Received int
	Valid    int
}

type iotDevCalc struct {
	Dev         IotDevice
	SampleSec   int
	Online      bool
	OfflineSec  int64
	ProductName string
	Category    string
	Protocol    string
	PlantName   string
	Expected    int
	Received    int
	Valid       int
}

type iotAdpCalc struct {
	Row       IotAdapter
	Status    string // online|delay|offline，给数据中台沿用
	Effective string // online|offline|idle
	DelaySec  float64
	LastAt    *time.Time
	PlantName string
	Expected  int64
	Received  int64
	Valid     int64
	Kind      string
}

type iotScope struct {
	Now                time.Time
	Window             string
	From, To           time.Time
	Devs               []iotDevCalc
	Adapters           []iotAdpCalc
	Products           []IotProduct
	Props              []IotProperty
	Names              map[uint]string
	Expected, Received int
	Valid              int
	OnlineN            int
}

func (h *H) iotLoad(sc *mw.Scope, now time.Time, window string) *iotScope {
	start, end, label := iotWindow(now, window)
	out := &iotScope{Now: now, Window: label, From: start, To: end, Names: map[uint]string{0: "集团"}}
	if !iotHasPlants(sc) || !h.DB.Migrator().HasTable("iot_device") {
		return out
	}
	names := h.plantNames(sc.PlantIDs)
	for id, n := range names {
		out.Names[id] = n
	}
	var prods []IotProduct
	h.DB.Find(&prods)
	out.Products = prods
	prod := map[string]IotProduct{}
	for _, p := range prods {
		prod[p.Key] = p
	}
	var props []IotProperty
	h.DB.Select("product_key, code, name, unit, range_lo, range_hi, sample_sec, kind").Find(&props)
	out.Props = props
	secOf := map[string]int{}
	for _, p := range props {
		if p.SampleSec <= 0 {
			continue
		}
		if secOf[p.ProductKey] == 0 || p.SampleSec < secOf[p.ProductKey] {
			secOf[p.ProductKey] = p.SampleSec
		}
	}
	var devs []IotDevice
	iotApplyPlant(h.DB.Model(&IotDevice{}).Omit("SecretHash"), sc, "plant_id").Order("iot_code").Find(&devs)
	codes := make([]string, 0, len(devs))
	for _, d := range devs {
		codes = append(codes, d.IotCode)
	}
	stat := map[string]iotStatSum{}
	if len(codes) > 0 && h.DB.Migrator().HasTable("iot_stats_hour") {
		var sums []iotStatSum
		h.DB.Model(&IotStatsHour{}).
			Select("iot_code, SUM(expected) as expected, SUM(received) as received, SUM(valid) as valid").
			Where("hour >= ? AND hour < ? AND iot_code IN ?", start, end, codes).
			Group("iot_code").Scan(&sums)
		for _, s := range sums {
			stat[s.IotCode] = s
		}
	}
	out.Devs = make([]iotDevCalc, 0, len(devs))
	for _, d := range devs {
		sec := secOf[d.ProductKey]
		on := iotDeviceOnline(d, sec, now)
		off := iotOfflineSec(d, on, now)
		p := prod[d.ProductKey]
		sm := stat[d.IotCode]
		out.Devs = append(out.Devs, iotDevCalc{
			Dev: d, SampleSec: sec, Online: on, OfflineSec: off,
			ProductName: p.Name, Category: p.Category, Protocol: p.Protocol,
			PlantName: out.Names[d.PlantID],
			Expected:  sm.Expected, Received: sm.Received, Valid: sm.Valid,
		})
		out.Expected += sm.Expected
		out.Received += sm.Received
		out.Valid += sm.Valid
		if on {
			out.OnlineN++
		}
	}
	if h.DB.Migrator().HasTable("iot_adapter") {
		var ads []IotAdapter
		iotApplyPlant(h.DB.Model(&IotAdapter{}), sc, "plant_id").Order("plant_id, protocol, id").Find(&ads)
		perPP := map[string]iotStatSum{}
		perP := map[string]iotStatSum{}
		for _, d := range out.Devs {
			k := strconv.FormatUint(uint64(d.Dev.PlantID), 10) + "\x00" + d.Protocol
			a := perPP[k]
			a.Expected += d.Expected
			a.Received += d.Received
			a.Valid += d.Valid
			perPP[k] = a
			b := perP[d.Protocol]
			b.Expected += d.Expected
			b.Received += d.Received
			b.Valid += d.Valid
			perP[d.Protocol] = b
		}
		for _, ad := range ads {
			st, delay, last := iotAdapterLink(ad, now)
			var sm iotStatSum
			if ad.PlantID == 0 {
				sm = perP[ad.Protocol]
			} else {
				sm = perPP[strconv.FormatUint(uint64(ad.PlantID), 10)+"\x00"+ad.Protocol]
			}
			out.Adapters = append(out.Adapters, iotAdpCalc{
				Row: ad, Status: st, Effective: iotAdapterEffectiveStatus(ad, now),
				DelaySec: delay, LastAt: last, PlantName: out.Names[ad.PlantID],
				Expected: int64(sm.Expected), Received: int64(sm.Received), Valid: int64(sm.Valid),
				Kind: iotProtocolKind(ad.Protocol),
			})
		}
	}
	return out
}

func iotOfflineSec(dev IotDevice, online bool, now time.Time) int64 {
	if online {
		return 0
	}
	if dev.LastSeen == nil {
		return -1
	}
	s := int64(now.Sub(*dev.LastSeen).Seconds())
	if s < 0 {
		return 0
	}
	return s
}

// iotAdapterLink 把适配器折成数据中台沿用的 online|delay|offline。
// 超过 1 个周期未到心跳记延迟，超过 3 个周期记离线。
func iotAdapterLink(adp IotAdapter, now time.Time) (status string, delaySec float64, last *time.Time) {
	last = adp.LastHeartbeatAt
	if adp.LastMsgAt != nil && (last == nil || adp.LastMsgAt.After(*last)) {
		last = adp.LastMsgAt
	}
	eff := iotAdapterEffectiveStatus(adp, now)
	if last == nil {
		if eff == "online" {
			return "online", 0, nil
		}
		return "offline", 0, nil
	}
	delaySec = now.Sub(*last).Seconds()
	if delaySec < 0 {
		delaySec = 0
	}
	if eff != "online" {
		return "offline", dataRound(delaySec, 1), last
	}
	one := iotTimeoutDuration(adp.SampleSec) / time.Duration(iotOfflinePeriods)
	if one <= 0 {
		one = time.Duration(iotDefaultSampleSec) * time.Second
	}
	if now.Sub(*last) > one {
		return "delay", dataRound(delaySec, 1), last
	}
	return "online", dataRound(delaySec, 1), last
}

func iotRatePtr(num, den int) *float64 {
	if den <= 0 {
		return nil
	}
	v := iotRate(int64(num), int64(den), false)
	return &v
}

type iotGroupRow struct {
	K           string  `json:"k"`
	Name        string  `json:"name"`
	Devices     int     `json:"devices"`
	Online      int     `json:"online"`
	OnlineRate  float64 `json:"onlineRate"`
	Expected    int     `json:"expected"`
	Received    int     `json:"received"`
	Valid       int     `json:"valid"`
	ArrivalRate float64 `json:"arrivalRate"`
	ValidRate   float64 `json:"validRate"`
}

func iotGroup(devs []iotDevCalc, key func(iotDevCalc) (string, string)) []iotGroupRow {
	type acc struct {
		k, name               string
		devices, online       int
		expected, recv, valid int
	}
	m := map[string]*acc{}
	order := []string{}
	for _, d := range devs {
		k, name := key(d)
		a := m[k]
		if a == nil {
			a = &acc{k: k, name: name}
			m[k] = a
			order = append(order, k)
		}
		a.devices++
		if d.Online {
			a.online++
		}
		a.expected += d.Expected
		a.recv += d.Received
		a.valid += d.Valid
	}
	out := make([]iotGroupRow, 0, len(order))
	for _, k := range order {
		a := m[k]
		out = append(out, iotGroupRow{
			K: k, Name: a.name, Devices: a.devices, Online: a.online,
			OnlineRate: iotRate(int64(a.online), int64(a.devices), true),
			Expected:   a.expected, Received: a.recv, Valid: a.valid,
			ArrivalRate: iotRate(int64(a.recv), int64(a.expected), false),
			ValidRate:   iotRate(int64(a.valid), int64(a.recv), true),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *iotScope) overview(top int) gin.H {
	if top < 1 || top > 50 {
		top = 10
	}
	off := make([]iotDevCalc, 0)
	for _, d := range s.Devs {
		if !d.Online {
			off = append(off, d)
		}
	}
	sort.Slice(off, func(i, j int) bool {
		if off[i].OfflineSec < 0 || off[j].OfflineSec < 0 {
			return off[i].OfflineSec < 0 && off[j].OfflineSec >= 0
		}
		return off[i].OfflineSec > off[j].OfflineSec
	})
	if len(off) > top {
		off = off[:top]
	}
	topRows := make([]gin.H, 0, len(off))
	for _, d := range off {
		topRows = append(topRows, gin.H{
			"iotCode": d.Dev.IotCode, "name": d.Dev.Name,
			"productKey": d.Dev.ProductKey, "productName": d.ProductName,
			"plantId": d.Dev.PlantID, "plantName": d.PlantName,
			"lastSeen": d.Dev.LastSeen, "offlineSec": d.OfflineSec,
		})
	}
	ads := make([]gin.H, 0, len(s.Adapters))
	for _, a := range s.Adapters {
		ads = append(ads, iotAdapterJSON(a))
	}
	return gin.H{
		"window": s.Window, "from": s.From, "to": s.To,
		"basis":   iotBasis(s.Window),
		"devices": len(s.Devs), "online": s.OnlineN,
		"onlineRate":  iotRate(int64(s.OnlineN), int64(len(s.Devs)), true),
		"arrivalRate": iotRate(int64(s.Received), int64(s.Expected), false),
		"validRate":   iotRate(int64(s.Valid), int64(s.Received), true),
		"expected":    s.Expected, "received": s.Received, "valid": s.Valid,
		"byProduct": iotGroup(s.Devs, func(d iotDevCalc) (string, string) {
			name := d.ProductName
			if name == "" {
				name = d.Dev.ProductKey
			}
			return d.Dev.ProductKey, name
		}),
		"byCategory": iotGroup(s.Devs, func(d iotDevCalc) (string, string) {
			return d.Category, iotCatName(d.Category)
		}),
		"offlineTop": topRows,
		"adapters":   ads,
	}
}

func iotAdapterJSON(a iotAdpCalc) gin.H {
	return gin.H{
		"id": a.Row.ID, "name": a.Row.Name, "protocol": a.Row.Protocol,
		"plantId": a.Row.PlantID, "plantName": a.PlantName,
		"pointCount": a.Row.PointCount, "sampleSec": a.Row.SampleSec,
		"lastMsgAt": a.Row.LastMsgAt, "lastHeartbeatAt": a.Row.LastHeartbeatAt,
		"status": a.Row.Status, "effectiveStatus": a.Effective, "linkStatus": a.Status,
		"delaySec": a.DelaySec, "lastAt": a.LastAt,
		"kind": a.Kind, "expected": a.Expected, "received": a.Received, "valid": a.Valid,
		"arrivalRate": iotRate(a.Received, a.Expected, false),
	}
}

func iotDeviceJSON(d iotDevCalc) gin.H {
	return gin.H{
		"id": d.Dev.ID, "iotCode": d.Dev.IotCode, "name": d.Dev.Name,
		"productKey": d.Dev.ProductKey, "productName": d.ProductName,
		"category": d.Category, "categoryName": iotCatName(d.Category),
		"protocol": d.Protocol, "plantId": d.Dev.PlantID, "plantName": d.PlantName,
		"targetType": d.Dev.TargetType, "targetId": d.Dev.TargetID,
		"lng": d.Dev.Lng, "lat": d.Dev.Lat, "battery": d.Dev.Battery,
		"lastSeen": d.Dev.LastSeen, "online": d.Online, "storedOnline": d.Dev.Online,
		"offlineSec": d.OfflineSec, "sampleSec": d.SampleSec,
		"expected": d.Expected, "received": d.Received, "valid": d.Valid,
		"arrivalRate": iotRate(int64(d.Received), int64(d.Expected), false),
		"validRate":   iotRate(int64(d.Valid), int64(d.Received), true),
	}
}

func (h *H) iotOverview(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	win := c.Query("window")
	if win != "24h" {
		win = "day"
	}
	top, _ := strconv.Atoi(c.DefaultQuery("top", "10"))
	s := h.iotLoad(sc, time.Now(), win)
	out := s.overview(top)
	iotModeFields(out)
	resp.OK(c, out)
}

func (h *H) iotProducts(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	s := h.iotLoad(sc, time.Now(), "day")
	props := map[string][]gin.H{}
	for _, p := range s.Props {
		props[p.ProductKey] = append(props[p.ProductKey], gin.H{
			"code": p.Code, "name": p.Name, "unit": p.Unit,
			"rangeLo": p.RangeLo, "rangeHi": p.RangeHi, "sampleSec": p.SampleSec, "kind": p.Kind,
		})
	}
	g := iotGroup(s.Devs, func(d iotDevCalc) (string, string) {
		return d.Dev.ProductKey, d.ProductName
	})
	by := map[string]iotGroupRow{}
	for _, x := range g {
		by[x.K] = x
	}
	list := make([]gin.H, 0, len(s.Products))
	for _, p := range s.Products {
		st := by[p.Key]
		list = append(list, gin.H{
			"key": p.Key, "name": p.Name, "protocol": p.Protocol, "category": p.Category,
			"categoryName": iotCatName(p.Category),
			"properties":   props[p.Key], "propCount": len(props[p.Key]),
			"devices": st.Devices, "online": st.Online, "onlineRate": st.OnlineRate,
			"arrivalRate": st.ArrivalRate, "validRate": st.ValidRate,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["key"].(string) < list[j]["key"].(string) })
	resp.OK(c, gin.H{"list": list, "basis": iotBasis("day")})
}

func (h *H) iotDevices(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	s := h.iotLoad(sc, time.Now(), "day")
	product := strings.TrimSpace(c.Query("product"))
	plantQ := strings.TrimSpace(c.Query("plantId"))
	var plantID uint
	if plantQ != "" {
		n, _ := strconv.Atoi(plantQ)
		plantID = uint(n)
	}
	onlineQ := strings.TrimSpace(c.Query("online"))
	kw := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
	rows := make([]gin.H, 0)
	for _, d := range s.Devs {
		if product != "" && d.Dev.ProductKey != product {
			continue
		}
		if plantQ != "" && d.Dev.PlantID != plantID {
			continue
		}
		if onlineQ == "1" || onlineQ == "online" || onlineQ == "true" {
			if !d.Online {
				continue
			}
		}
		if onlineQ == "0" || onlineQ == "offline" || onlineQ == "false" {
			if d.Online {
				continue
			}
		}
		if kw != "" && !strings.Contains(strings.ToLower(d.Dev.IotCode), kw) && !strings.Contains(strings.ToLower(d.Dev.Name), kw) {
			continue
		}
		rows = append(rows, iotDeviceJSON(d))
	}
	page, size := iotPage(c, 20, 100)
	a, b := iotCut(len(rows), page, size)
	resp.OK(c, gin.H{"list": rows[a:b], "total": len(rows), "page": page, "size": size})
}

func (h *H) iotDeviceDetail(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	if code == "" || !iotHasPlants(sc) {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		return
	}
	var dev IotDevice
	if err := iotApplyPlant(h.DB.Omit("SecretHash").Where("iot_code = ?", code), sc, "plant_id").Limit(1).Find(&dev).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "读取设备失败")
		return
	}
	if dev.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		return
	}
	var prod IotProduct
	h.DB.Where("key = ?", dev.ProductKey).Limit(1).Find(&prod)
	var props []IotProperty
	h.DB.Where("product_key = ?", dev.ProductKey).Find(&props)
	sec := 0
	for _, p := range props {
		if p.SampleSec > 0 && (sec == 0 || p.SampleSec < sec) {
			sec = p.SampleSec
		}
	}
	now := time.Now()
	on := iotDeviceOnline(dev, sec, now)
	names := h.plantNames([]uint{dev.PlantID})
	n := 20
	if v := c.Query("n"); v != "" {
		if x, err := strconv.Atoi(v); err == nil && x > 0 && x <= 200 {
			n = x
		}
	}
	var shadow IotShadow
	h.DB.Where("iot_code = ?", code).Limit(1).Find(&shadow)
	out := gin.H{
		"device": gin.H{
			"id": dev.ID, "iotCode": dev.IotCode, "name": dev.Name,
			"productKey": dev.ProductKey, "productName": prod.Name,
			"category": prod.Category, "categoryName": iotCatName(prod.Category),
			"protocol": prod.Protocol, "plantId": dev.PlantID, "plantName": names[dev.PlantID],
			"targetType": dev.TargetType, "targetId": dev.TargetID,
			"lng": dev.Lng, "lat": dev.Lat, "battery": dev.Battery,
			"lastSeen": dev.LastSeen, "online": on, "storedOnline": dev.Online,
			"offlineSec": iotOfflineSec(dev, on, now), "sampleSec": sec,
		},
		"shadow": gin.H{
			"reported": iotJSONAny(shadow.Reported), "desired": iotJSONAny(shadow.Desired),
			"version": shadow.Version, "updatedAt": shadow.UpdatedAt,
		},
		"readings":   iotRecentReadings(h.DB, code, dev.PlantID, n),
		"hours":      iotDeviceHours(h.DB, code, sec, dev, now),
		"basis":      iotBasis("24h"),
		"iotEnabled": iotEnabled(),
	}
	if iotPlatformBaseURL() != "" {
		if ps, err := iotPlatformGetShadow(code); err == nil && ps != nil {
			out["platformShadow"] = iotScrub(ps)
		}
	}
	resp.OK(c, out)
}

func iotJSONAny(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return map[string]any{}
	}
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return map[string]any{}
	}
	return iotScrub(v)
}

func iotScrub(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, vv := range x {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "secret") || strings.Contains(lk, "password") || lk == "secrethash" {
				delete(x, k)
				continue
			}
			x[k] = iotScrub(vv)
		}
		return x
	case []any:
		for i := range x {
			x[i] = iotScrub(x[i])
		}
		return x
	default:
		return v
	}
}

type iotReadingRow struct {
	Prop   string    `json:"prop"`
	Target string    `json:"target"`
	Code   string    `json:"code"`
	TS     time.Time `json:"ts"`
	Value  float64   `json:"value"`
	Q      int       `json:"q"`
}

func iotRecentReadings(db *gorm.DB, code string, plantID uint, n int) []iotReadingRow {
	out := []iotReadingRow{}
	if db == nil || !db.Migrator().HasTable("iot_bind") {
		return out
	}
	take := func(table, join, targetJoin, extra string) {
		if !db.Migrator().HasTable(table) || !db.Migrator().HasColumn(table, "q") {
			return
		}
		var rows []iotReadingRow
		q := `SELECT b.prop_code AS prop, b.target AS target, b.target_code AS code, r.ts AS ts, r.value AS value, r.q AS q
FROM iot_bind b
JOIN iot_device src ON src.iot_code = b.iot_code AND src.plant_id = ?
JOIN ` + table + ` r ON ` + join + `
JOIN ` + targetJoin + `
WHERE b.iot_code = ? AND b.target = ? ORDER BY r.ts DESC LIMIT ?`
		db.Raw(q, plantID, code, extra, n).Scan(&rows)
		out = append(out, rows...)
	}
	take("monitor_readings", "r.point_id = b.target_id", "monitor_points target ON target.id = b.target_id AND target.plant_id = src.plant_id AND target.code = b.target_code", "monitor")
	take("device_readings", "r.device_id = b.target_id AND r.code = b.target_code", "devices target ON target.id = b.target_id AND target.plant_id = src.plant_id", "device")
	sort.Slice(out, func(i, j int) bool { return out[i].TS.After(out[j].TS) })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func iotDeviceHours(db *gorm.DB, code string, sampleSec int, dev IotDevice, now time.Time) []gin.H {
	end := now.In(bizLoc).Truncate(time.Hour)
	start := end.Add(-23 * time.Hour)
	by := map[string]IotStatsHour{}
	if db != nil && db.Migrator().HasTable("iot_stats_hour") {
		var rows []IotStatsHour
		db.Where("iot_code = ? AND hour >= ? AND hour <= ?", code, start.Add(-time.Hour), end.Add(time.Hour)).Find(&rows)
		for _, r := range rows {
			by[r.Hour.In(bizLoc).Format("2006-01-02 15:00")] = r
		}
	}
	onNow := iotDeviceOnline(dev, sampleSec, now)
	out := make([]gin.H, 0, 24)
	for i := 0; i < 24; i++ {
		h := start.Add(time.Duration(i) * time.Hour)
		key := h.Format("2006-01-02 15:00")
		st := by[key]
		online := 0.0
		if st.Received > 0 || (i == 23 && onNow) {
			online = 100
		}
		item := gin.H{
			"hour": key, "expected": st.Expected, "received": st.Received, "valid": st.Valid,
			"onlineRate": online,
		}
		if st.Expected > 0 {
			item["arrivalRate"] = iotRate(int64(st.Received), int64(st.Expected), false)
		} else {
			item["arrivalRate"] = nil
		}
		if st.Received > 0 {
			item["validRate"] = iotRate(int64(st.Valid), int64(st.Received), true)
		} else {
			item["validRate"] = nil
		}
		out = append(out, item)
	}
	return out
}

func (h *H) iotBinds(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	if !iotHasPlants(sc) || !h.DB.Migrator().HasTable("iot_bind") {
		resp.OK(c, gin.H{"list": []gin.H{}, "total": 0})
		return
	}
	page, size := iotPage(c, 20, 100)
	q := h.DB.Table("iot_bind b").
		Joins("JOIN iot_device d ON d.iot_code = b.iot_code").
		Where(iotPlantSQL(sc, "d.plant_id"), iotPlantArgs(sc)...)
	if v := strings.TrimSpace(c.Query("device")); v != "" {
		q = q.Where("b.iot_code = ?", v)
	}
	if v := strings.TrimSpace(c.Query("target")); v != "" {
		q = q.Where("b.target = ?", v)
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		like := "%" + v + "%"
		q = q.Where("b.iot_code LIKE ? OR b.prop_code LIKE ? OR b.target_code LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	type row struct {
		IotBind
		PlantID   uint
		PlantName string
	}
	var list []IotBind
	q.Select("b.*").Order("b.iot_code, b.prop_code, b.id").Offset((page - 1) * size).Limit(size).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	devPlant := map[string]uint{}
	if len(list) > 0 {
		codes := make([]string, 0, len(list))
		for _, b := range list {
			codes = append(codes, b.IotCode)
		}
		var devs []IotDevice
		h.DB.Select("iot_code, plant_id").Where("iot_code IN ?", codes).Find(&devs)
		for _, d := range devs {
			devPlant[d.IotCode] = d.PlantID
		}
	}
	out := make([]gin.H, 0, len(list))
	for _, b := range list {
		pid := devPlant[b.IotCode]
		out = append(out, gin.H{
			"id": b.ID, "productKey": b.ProductKey, "propCode": b.PropCode, "iotCode": b.IotCode,
			"target": b.Target, "targetId": b.TargetID, "targetCode": b.TargetCode, "agg": b.Agg,
			"plantId": pid, "plantName": names[pid],
		})
	}
	resp.OK(c, gin.H{"list": out, "total": total, "page": page, "size": size})
}

func iotPlantSQL(sc *mw.Scope, col string) string {
	if iotIsGroup(sc) {
		return "(" + col + " IN ? OR " + col + " = 0)"
	}
	return col + " IN ?"
}

func iotPlantArgs(sc *mw.Scope) []any { return []any{sc.PlantIDs} }

func (h *H) iotAdapters(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	s := h.iotLoad(sc, time.Now(), "day")
	list := make([]gin.H, 0, len(s.Adapters))
	for _, a := range s.Adapters {
		list = append(list, iotAdapterJSON(a))
	}
	resp.OK(c, gin.H{"list": list, "basis": iotBasis("day")})
}

// ---------- 写接口 ----------

type iotBindIn struct {
	ProductKey string `json:"productKey"`
	PropCode   string `json:"propCode"`
	IotCode    string `json:"iotCode"`
	Target     string `json:"target"`
	TargetID   uint   `json:"targetId"`
	TargetCode string `json:"targetCode"`
	Agg        string `json:"agg"`
}

func (in *iotBindIn) norm() string {
	in.ProductKey = strings.TrimSpace(in.ProductKey)
	in.PropCode = strings.TrimSpace(in.PropCode)
	in.IotCode = strings.TrimSpace(in.IotCode)
	in.Target = strings.TrimSpace(in.Target)
	in.TargetCode = strings.TrimSpace(in.TargetCode)
	in.Agg = strings.TrimSpace(in.Agg)
	if in.Agg == "" {
		in.Agg = "last"
	}
	switch in.Target {
	case "monitor", "device", "metric":
	default:
		return "目标类型只能是 monitor、device 或 metric"
	}
	switch in.Agg {
	case "avg", "sum", "last", "integral":
	default:
		return "聚合只能是 avg、sum、last 或 integral"
	}
	if in.PropCode == "" || in.IotCode == "" || in.TargetCode == "" {
		return "设备、属性、目标编码必填"
	}
	return ""
}

func (h *H) iotDeviceInScope(sc *mw.Scope, code string) (IotDevice, bool) {
	return h.t29i6DeviceInScope(sc, code)
}

// iotBindTargetError confirms that a mapping points to a real target owned by
// the source IoT device's plant. The caller returns this safe message to clients.
func (h *H) iotBindTargetError(dev IotDevice, in iotBindIn) string {
	switch in.Target {
	case "monitor":
		var target model.MonitorPoint
		if h.DB == nil || !h.DB.Migrator().HasTable(&model.MonitorPoint{}) || in.TargetID == 0 || in.TargetCode == "" {
			return "监测点目标无效或不存在"
		}
		err := h.DB.Select("id, plant_id, code").Where("id = ? AND code = ?", in.TargetID, in.TargetCode).Take(&target).Error
		if err != nil {
			return "监测点目标无效或不存在"
		}
		if target.PlantID != dev.PlantID {
			return "监测点目标与物联网设备不属于同一厂站"
		}
	case "device":
		var target model.Device
		if h.DB == nil || !h.DB.Migrator().HasTable(&model.Device{}) || in.TargetID == 0 || in.TargetCode == "" {
			return "设备读数目标无效或不存在"
		}
		if err := h.DB.Select("id, plant_id").Where("id = ?", in.TargetID).Take(&target).Error; err != nil {
			return "设备读数目标无效或不存在"
		}
		if target.PlantID != dev.PlantID {
			return "设备读数目标与物联网设备不属于同一厂站"
		}
	case "metric":
		if in.TargetID == 0 || in.TargetID != dev.PlantID {
			return "厂级指标目标必须属于物联网设备所在厂站"
		}
		var metric model.MetricDef
		if h.DB == nil || !h.DB.Migrator().HasTable(&model.MetricDef{}) || in.TargetCode == "" || h.DB.Where("code = ?", in.TargetCode).Take(&metric).Error != nil {
			return "厂级指标编码无效或不存在"
		}
	default:
		return "目标类型无效"
	}
	return ""
}

func (h *H) iotBindCreate(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	var in iotBindIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是 JSON")
		h.iotWriteAudit(c, "新增物联映射", nil)
		return
	}
	if msg := in.norm(); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		h.iotWriteAudit(c, "新增物联映射", in)
		return
	}
	if !h.iotCanEdit(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：物联网映射与阈值维护")
		h.iotWriteAudit(c, "新增物联映射", in)
		return
	}
	dev, okDev := h.iotDeviceInScope(sc, in.IotCode)
	if !okDev {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		h.iotWriteAudit(c, "新增物联映射", in)
		return
	}
	if msg := h.iotBindTargetError(dev, in); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		h.iotWriteAudit(c, "新增物联映射", in)
		return
	}
	if in.ProductKey == "" {
		in.ProductKey = dev.ProductKey
	}
	row := IotBind{
		ProductKey: in.ProductKey, PropCode: in.PropCode, IotCode: in.IotCode,
		Target: in.Target, TargetID: in.TargetID, TargetCode: in.TargetCode, Agg: in.Agg,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "映射未写入，可能与已有目标或设备属性重复")
		h.iotWriteAudit(c, "新增物联映射", in)
		return
	}
	resp.OK(c, gin.H{
		"id": row.ID, "productKey": row.ProductKey, "propCode": row.PropCode, "iotCode": row.IotCode,
		"target": row.Target, "targetId": row.TargetID, "targetCode": row.TargetCode, "agg": row.Agg,
	})
	h.iotWriteAudit(c, "新增物联映射", in)
}

func (h *H) iotBindUpdate(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	var in iotBindIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是 JSON")
		h.iotWriteAudit(c, "修改物联映射", nil)
		return
	}
	if msg := in.norm(); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	if !h.iotCanEdit(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：物联网映射与阈值维护")
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	var row IotBind
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "映射不存在")
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	if _, okDev := h.iotDeviceInScope(sc, row.IotCode); !okDev {
		resp.Fail(c, http.StatusNotFound, "映射不存在或无权访问")
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	dev, okDev := h.iotDeviceInScope(sc, in.IotCode)
	if !okDev {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	if msg := h.iotBindTargetError(dev, in); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	err := h.DB.Model(&row).Updates(map[string]any{
		"product_key": in.ProductKey, "prop_code": in.PropCode, "iot_code": in.IotCode,
		"target": in.Target, "target_id": in.TargetID, "target_code": in.TargetCode, "agg": in.Agg,
	}).Error
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, "映射未更新，可能与已有目标重复")
		h.iotWriteAudit(c, "修改物联映射", in)
		return
	}
	resp.OK(c, gin.H{"id": row.ID})
	h.iotWriteAudit(c, "修改物联映射", in)
}

func (h *H) iotBindDelete(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	if !h.iotCanEdit(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：物联网映射与阈值维护")
		h.iotWriteAudit(c, "删除物联映射", gin.H{"id": c.Param("id")})
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	var row IotBind
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "映射不存在")
		h.iotWriteAudit(c, "删除物联映射", gin.H{"id": id})
		return
	}
	if _, okDev := h.iotDeviceInScope(sc, row.IotCode); !okDev {
		resp.Fail(c, http.StatusNotFound, "映射不存在或无权访问")
		h.iotWriteAudit(c, "删除物联映射", gin.H{"id": id})
		return
	}
	if err := h.DB.Delete(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "删除失败")
		h.iotWriteAudit(c, "删除物联映射", gin.H{"id": id})
		return
	}
	resp.OK(c, gin.H{"id": row.ID})
	h.iotWriteAudit(c, "删除物联映射", gin.H{"id": row.ID, "iotCode": row.IotCode, "propCode": row.PropCode})
}

func (h *H) iotDesiredUpdate(c *gin.Context) {
	sc, ok := iotMustScope(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	raw, readErr := c.GetRawData()
	if readErr != nil {
		resp.Fail(c, http.StatusRequestEntityTooLarge, "请求内容过大或无法读取")
		return
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是 JSON")
		h.iotWriteAudit(c, "修改设备阈值", nil)
		return
	}
	if len(body) == 0 {
		resp.Fail(c, http.StatusBadRequest, "请至少提交一个期望项")
		h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
		return
	}
	for key := range body {
		if key != "sampleSec" && key != "alarmLimit" {
			resp.Fail(c, http.StatusBadRequest, "期望项仅支持 sampleSec 和 alarmLimit")
			h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
			return
		}
	}
	if !h.iotCanEdit(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：物联网映射与阈值维护")
		h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	dev, okDev := h.iotDeviceInScope(sc, code)
	if !okDev {
		resp.Fail(c, http.StatusNotFound, "设备不存在或无权访问")
		h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
		return
	}
	patch := map[string]any{}
	if b, ok := body["sampleSec"]; ok {
		var sec int
		if json.Unmarshal(b, &sec) != nil || sec <= 0 || sec > 86400 {
			resp.Fail(c, http.StatusBadRequest, "采集周期需为 1 到 86400 秒")
			h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
			return
		}
		patch["sampleSec"] = sec
	}
	if b, ok := body["alarmLimit"]; ok {
		var values map[string]*float64
		if json.Unmarshal(b, &values) != nil || len(values) == 0 {
			resp.Fail(c, http.StatusBadRequest, "报警阈值需为属性到数值的对象")
			h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
			return
		}
		limits := make(map[string]float64, len(values))
		for prop, value := range values {
			if value == nil {
				resp.Fail(c, http.StatusBadRequest, "报警阈值必须为数值，0 表示关闭告警")
				h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
				return
			}
			limits[prop] = *value
		}
		var properties []IotProperty
		if err := h.DB.Where("product_key = ?", dev.ProductKey).Find(&properties).Error; err != nil {
			resp.Fail(c, http.StatusInternalServerError, "读取物模型属性失败")
			h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
			return
		}
		byCode := make(map[string]IotProperty, len(properties))
		for _, prop := range properties {
			byCode[prop.Code] = prop
		}
		for propCode, limit := range limits {
			prop, exists := byCode[propCode]
			if !exists || math.IsNaN(limit) || math.IsInf(limit, 0) || limit < 0 || (limit > 0 && (limit < prop.RangeLo || limit > prop.RangeHi)) {
				resp.Fail(c, http.StatusBadRequest, "报警阈值属性不存在或超出有效量程")
				h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
				return
			}
		}
		patch["alarmLimit"] = limits
	}
	var buf []byte
	now := time.Now()
	ver := 1
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var locked IotDevice
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, plant_id, product_key").Where("iot_code = ? AND plant_id IN ?", code, sc.PlantIDs).Take(&locked).Error; err != nil {
			return err
		}
		var current IotShadow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("iot_code = ?", code).Limit(1).Find(&current).Error; err != nil {
			return err
		}
		cur := map[string]any{}
		if strings.TrimSpace(current.Desired) != "" && json.Unmarshal([]byte(current.Desired), &cur) != nil {
			return errors.New("已存期望值格式无效")
		}
		if cur == nil {
			cur = map[string]any{}
		}
		if sec, ok := patch["sampleSec"]; ok {
			cur["sampleSec"] = sec
		}
		if changed, ok := patch["alarmLimit"].(map[string]float64); ok {
			limits := map[string]float64{}
			if old, ok := cur["alarmLimit"]; ok {
				encoded, err := json.Marshal(old)
				if err != nil || json.Unmarshal(encoded, &limits) != nil {
					return errors.New("已存阈值格式无效")
				}
			}
			if limits == nil {
				limits = map[string]float64{}
			}
			for prop, value := range changed {
				limits[prop] = value
			}
			cur["alarmLimit"] = limits
		}
		var err error
		buf, err = json.Marshal(cur)
		if err != nil {
			return err
		}
		ver = current.Version + 1
		if current.ID == 0 {
			current = IotShadow{IotCode: code, Reported: "{}", Desired: string(buf), Version: ver, UpdatedAt: now, DesiredAt: &now}
			if err := tx.Create(&current).Error; err != nil {
				return err
			}
		} else if err := tx.Model(&current).Updates(map[string]any{
			"desired": string(buf), "version": ver, "updated_at": now, "desired_at": now,
		}).Error; err != nil {
			return err
		}
		if changed, ok := body["alarmLimit"]; ok {
			var limits map[string]float64
			if err := json.Unmarshal(changed, &limits); err != nil {
				return err
			}
			for propCode, limit := range limits {
				var binds []IotBind
				if err := tx.Where("iot_code = ? AND prop_code = ? AND target = ?", code, propCode, "monitor").Find(&binds).Error; err != nil {
					return err
				}
				for _, bind := range binds {
					r := tx.Model(&model.MonitorPoint{}).Where("id = ? AND plant_id = ? AND code = ?", bind.TargetID, dev.PlantID, bind.TargetCode).Update("limit", limit)
					if r.Error != nil {
						return r.Error
					}
					if r.RowsAffected == 0 {
						var count int64
						if err := tx.Model(&model.MonitorPoint{}).Where("id = ? AND plant_id = ? AND code = ?", bind.TargetID, dev.PlantID, bind.TargetCode).Count(&count).Error; err != nil {
							return err
						}
						if count > 0 {
							continue // SQLite may report zero changed rows when the stored threshold already matches.
						}
						return errors.New("绑定的监测点不存在或不属于设备厂站")
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存期望值或监测点阈值失败")
		h.iotWriteAudit(c, "修改设备阈值", json.RawMessage(raw))
		return
	}
	if iotPlatformBaseURL() != "" {
		var desiredMap map[string]any
		if json.Unmarshal(buf, &desiredMap) == nil && desiredMap != nil {
			if syncErr := iotPlatformPutDesired(code, desiredMap); syncErr != nil {
				log.Printf("[iot] 同步期望值至 Rust 物联网平台失败（code=%s）: %v", code, syncErr)
			}
		}
	}
	delivery := "disabled"
	deliveryMessage := "未接入，不可下发"
	if iotEnabled() {
		if err := t29i6PublishConfig(dev, string(buf), ver); err != nil {
			delivery, deliveryMessage = "failed", err.Error()
		} else {
			delivery, deliveryMessage = "sent", "config 已发布，等待设备回报"
		}
	}
	resp.OK(c, gin.H{
		"iotCode": code, "desired": iotJSONAny(string(buf)), "version": ver,
		"saved": true, "delivered": delivery == "sent", "deliveryStatus": delivery, "deliveryMessage": deliveryMessage,
	})
	h.iotWriteAudit(c, "修改设备阈值", gin.H{"request": json.RawMessage(raw), "deliveryStatus": delivery})
}

func t29i6PublishConfig(dev IotDevice, desired string, version int) error {
	if !iotEnabled() {
		return errors.New("未接入，不可下发")
	}
	topic, body, err := t29i6ConfigMessage(dev, desired, version)
	if err != nil {
		return err
	}
	rawURL := strings.TrimSpace(os.Getenv("SW_IOT_MQTT_URL"))
	if rawURL == "" {
		return errors.New("物联网通道未配置 MQTT 地址")
	}
	options := mqtt.NewClientOptions().AddBroker(rawURL)
	options.SetClientID(fmt.Sprintf("sw-platform-config-%d-%d", os.Getpid(), time.Now().UnixNano()))
	options.SetAutoReconnect(false)
	options.SetConnectRetry(false)
	options.SetWriteTimeout(5 * time.Second)
	options.SetConnectTimeout(10 * time.Second)
	options.SetKeepAlive(30 * time.Second)
	user := strings.TrimSpace(os.Getenv("SW_IOT_MQTT_USER"))
	password := os.Getenv("SW_IOT_MQTT_PASSWORD")
	if password == "" {
		password = os.Getenv("SW_IOT_MQTT_PASS")
	}
	if user == "" || strings.TrimSpace(password) == "" {
		return errors.New("物联网通道未配置 MQTT 认证")
	}
	options.SetUsername(user)
	options.SetPassword(password)
	client := mqtt.NewClient(options)
	defer client.Disconnect(250)
	connect := client.Connect()
	if !connect.WaitTimeout(10 * time.Second) {
		return errors.New("MQTT 连接超时")
	}
	if err := connect.Error(); err != nil {
		return errors.New("MQTT 连接失败，请检查通道配置")
	}
	token := client.Publish(topic, 1, false, body)
	if !token.WaitTimeout(5 * time.Second) {
		return errors.New("MQTT config 发布超时")
	}
	if err := token.Error(); err != nil {
		return errors.New("MQTT config 发布失败，请检查通道与 ACL")
	}
	return nil
}

func t29i6ConfigMessage(dev IotDevice, desired string, version int) (string, []byte, error) {
	var value map[string]any
	if json.Unmarshal([]byte(desired), &value) != nil || value == nil {
		return "", nil, errors.New("期望值格式无效")
	}
	body, err := json.Marshal(gin.H{"iotCode": dev.IotCode, "plantCode": iotPlantCode(dev.PlantID), "productKey": dev.ProductKey, "version": version, "desired": value})
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("sw/v1/%s/%s/%s/config", iotPlantCode(dev.PlantID), dev.ProductKey, dev.IotCode), body, nil
}

// t29i6AlarmLimit reads the device/property threshold from the shadow. Ingest callers may
// use this as the source of truth: ok=true with limit=0 explicitly disables the alarm.
// Missing, corrupt or unavailable configuration returns ok=false.
func t29i6AlarmLimit(db *gorm.DB, iotCode, propCode string) (float64, bool) {
	if db == nil || strings.TrimSpace(iotCode) == "" || strings.TrimSpace(propCode) == "" {
		return 0, false
	}
	var shadow IotShadow
	if err := db.Select("desired").Where("iot_code = ?", iotCode).Limit(1).Take(&shadow).Error; err != nil {
		return 0, false
	}
	var desired struct {
		AlarmLimit map[string]*float64 `json:"alarmLimit"`
	}
	if json.Unmarshal([]byte(shadow.Desired), &desired) != nil {
		return 0, false
	}
	limit, ok := desired.AlarmLimit[propCode]
	if !ok || limit == nil || *limit < 0 || math.IsNaN(*limit) || math.IsInf(*limit, 0) {
		return 0, false
	}
	return *limit, true
}

func (h *H) t29i6PropertyUpdate(c *gin.Context) {
	if !h.iotCanEdit(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：物联网映射与阈值维护")
		h.iotWriteAudit(c, "编辑物模型属性", nil)
		return
	}
	var body struct {
		Name      string  `json:"name"`
		Unit      string  `json:"unit"`
		RangeLo   float64 `json:"rangeLo"`
		RangeHi   float64 `json:"rangeHi"`
		SampleSec int     `json:"sampleSec"`
	}
	if c.ShouldBindJSON(&body) != nil || strings.TrimSpace(body.Name) == "" || len([]rune(strings.TrimSpace(body.Name))) > 64 || len([]rune(strings.TrimSpace(body.Unit))) > 16 || math.IsNaN(body.RangeLo) || math.IsInf(body.RangeLo, 0) || math.IsNaN(body.RangeHi) || math.IsInf(body.RangeHi, 0) || body.RangeHi <= body.RangeLo || body.SampleSec < 1 || body.SampleSec > 86400 {
		resp.Fail(c, http.StatusBadRequest, "属性名称、有效量程及 1 到 86400 秒采集周期必填")
		h.iotWriteAudit(c, "编辑物模型属性", nil)
		return
	}
	var prop IotProperty
	if err := h.DB.Where("product_key = ? AND code = ?", c.Param("key"), c.Param("code")).Take(&prop).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "物模型属性不存在")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	sc := mw.Get(c)
	if sc == nil || len(sc.PlantIDs) == 0 {
		resp.Fail(c, http.StatusForbidden, "当前组织没有可维护厂站")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	var assigned, outside int64
	if err := h.DB.Model(&IotDevice{}).Where("product_key = ?", prop.ProductKey).Count(&assigned).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查物模型设备范围失败")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	var inScope int64
	if err := h.DB.Model(&IotDevice{}).Where("product_key = ? AND plant_id IN ?", prop.ProductKey, sc.PlantIDs).Count(&inScope).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查物模型设备范围失败")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	if assigned == 0 || inScope == 0 {
		resp.Fail(c, http.StatusForbidden, "物模型尚无当前厂站范围内的关联设备")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	if err := h.DB.Model(&IotDevice{}).Where("product_key = ? AND plant_id NOT IN ?", prop.ProductKey, sc.PlantIDs).Count(&outside).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "检查物模型设备范围失败")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	if outside > 0 {
		resp.Fail(c, http.StatusForbidden, "共享物模型仅可由覆盖全部关联厂站的授权组织维护")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	if err := h.DB.Model(&prop).Updates(map[string]any{
		"name": strings.TrimSpace(body.Name), "unit": strings.TrimSpace(body.Unit),
		"range_lo": body.RangeLo, "range_hi": body.RangeHi, "sample_sec": body.SampleSec,
	}).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "物模型属性保存失败")
		h.iotWriteAudit(c, "编辑物模型属性", body)
		return
	}
	resp.OK(c, gin.H{"productKey": prop.ProductKey, "code": prop.Code})
	h.iotWriteAudit(c, "编辑物模型属性", gin.H{"productKey": prop.ProductKey, "code": prop.Code})
}

func (h *H) iotCanEdit(c *gin.Context) bool {
	sc, ok := iotMustScope(c)
	if !ok {
		return false
	}
	if sc.Role == "admin" {
		return true
	}
	menus, buttons := "", ""
	foundPerm := false
	if h.DB.Migrator().HasTable("biz_role_perms") {
		var p BizRolePerm
		if err := h.DB.Where("role_code = ?", sc.Role).Limit(1).Find(&p).Error; err != nil {
			return false
		}
		if p.ID > 0 {
			foundPerm = true
			menus, buttons = p.Menus, p.Buttons
		}
	}
	if !foundPerm {
		if d, ok := bizDefaultPerms[sc.Role]; ok {
			menus = strings.Join(d.menus, ",")
			buttons = strings.Join(d.buttons, ",")
		}
	}
	if !iotCSVHas(menus, "iot") {
		return false
	}
	return buttons == "*" || iotCSVHas(buttons, "iot.bind.edit")
}

func iotCSVHas(s, item string) bool {
	for _, x := range bizSplit(s) {
		if x == item {
			return true
		}
	}
	return false
}

func (h *H) iotWriteAudit(c *gin.Context, action string, body any) {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable("biz_audit_logs") {
		return
	}
	sc, ok := c.Get("sw.scope")
	if !ok || sc == nil {
		return
	}
	scope := sc.(*mw.Scope)
	var u model.User
	if h.DB.Migrator().HasTable("users") || h.DB.Migrator().HasTable(&model.User{}) {
		h.DB.Limit(1).Find(&u, scope.UserID)
	}
	var raw []byte
	switch b := body.(type) {
	case nil:
	case json.RawMessage:
		raw = b
	default:
		raw, _ = json.Marshal(b)
	}
	h.DB.Create(&BizAuditLog{
		TS: time.Now(), UserID: scope.UserID, Username: u.Username, Name: u.Name, Role: scope.Role,
		OrgPath: scope.Org.Path, OrgName: scope.Org.Name, Method: c.Request.Method, Path: c.Request.URL.Path,
		Action: action, Status: c.Writer.Status(), IP: c.ClientIP(), Body: bizMaskBody(raw),
	})
}

// iotEnsureBizMenu 给已有角色行补上物联网菜单和映射维护按钮。只追加，不覆盖人工删掉之后的结果（migrateOnce）。
func iotEnsureBizMenu(h *H) {
	if h == nil || h.DB == nil || !h.DB.Migrator().HasTable("biz_role_perms") {
		return
	}
	if _, err := h.migrateOnce("t25_0c_iot_menu", func(tx *gorm.DB) error {
		var rows []BizRolePerm
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			d, ok := bizDefaultPerms[r.RoleCode]
			if !ok {
				continue
			}
			wantM, wantB := map[string]bool{}, map[string]bool{}
			for _, m := range d.menus {
				wantM[m] = true
			}
			for _, b := range d.buttons {
				wantB[b] = true
			}
			menus := bizSplit(r.Menus)
			haveM := map[string]bool{}
			for _, m := range menus {
				haveM[m] = true
			}
			changed := false
			if wantM["iot"] && !haveM["iot"] {
				menus = append(menus, "iot")
				changed = true
			}
			buttons := r.Buttons
			if strings.TrimSpace(buttons) != "*" {
				bs := bizSplit(buttons)
				haveB := map[string]bool{}
				for _, b := range bs {
					haveB[b] = true
				}
				if wantB["iot.bind.edit"] && !haveB["iot.bind.edit"] {
					bs = append(bs, "iot.bind.edit")
					buttons = strings.Join(bs, ",")
					changed = true
				}
			}
			if !changed {
				continue
			}
			if err := tx.Model(&BizRolePerm{}).Where("id = ?", r.ID).Updates(map[string]any{
				"menus": strings.Join(menus, ","), "buttons": buttons,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		// 菜单补齐失败不阻断订阅；交付说明里登记
		_ = err
	}
}

// ---------- 数据中台复用 ----------

// iotSourceRow 适配器投影成数据中台接入源字段，原页面不用改字段名。
type iotSourceRow struct {
	ID        uint       `json:"id"`
	PlantID   uint       `json:"plantId"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Kind      string     `json:"kind"`
	Protocol  string     `json:"protocol"`
	Points    int        `json:"points"`
	Freq      int        `json:"freq"`
	Expected  int64      `json:"expected"`
	Received  int64      `json:"received"`
	Valid     int64      `json:"valid"`
	Delay     float64    `json:"delay"`
	Status    string     `json:"status"`
	LastAt    *time.Time `json:"lastAt"`
	PlantName string     `json:"plantName,omitempty"`
}

func (a iotAdpCalc) sourceRow() iotSourceRow {
	code := a.Row.Name
	if code == "" {
		code = strconv.FormatUint(uint64(a.Row.ID), 10)
	}
	return iotSourceRow{
		ID: a.Row.ID, PlantID: a.Row.PlantID, Code: code, Name: a.Row.Name,
		Kind: a.Kind, Protocol: a.Row.Protocol, Points: a.Row.PointCount, Freq: a.Row.SampleSec,
		Expected: a.Expected, Received: a.Received, Valid: a.Valid,
		Delay: a.DelaySec, Status: a.Status, LastAt: a.LastAt, PlantName: a.PlantName,
	}
}

const iotDataCaliber = "接入源改读 iot_adapter，到报改读 iot_stats_hour（自然日）。不再使用 dp_sources 随机种子。总到报率按设备计一次。演示口径，非考核。"

func (h *H) iotDataIntegration(c *gin.Context, sc *mw.Scope) {
	s := h.iotLoad(sc, time.Now(), "day")
	srcs := make([]iotSourceRow, 0, len(s.Adapters))
	byKind := newAggs("SCADA", "IoT", "视频", "化验", "外部")
	byProto := newAggs()
	byPlant := newAggs()
	st := map[string]int64{}
	var pts int64
	var delay float64
	abnormal := []iotSourceRow{}
	plantDev := map[uint]*dataAgg{}
	for _, d := range s.Devs {
		a := plantDev[d.Dev.PlantID]
		if a == nil {
			name := d.PlantName
			if name == "" {
				name = "厂站"
			}
			a = &dataAgg{K: name}
			plantDev[d.Dev.PlantID] = a
		}
		a.Expected += int64(d.Expected)
		a.Received += int64(d.Received)
	}
	for _, ad := range s.Adapters {
		row := ad.sourceRow()
		srcs = append(srcs, row)
		st[row.Status]++
		pts += int64(row.Points)
		delay += row.Delay
		for _, a := range []*dataAgg{byKind.get(row.Kind), byProto.get(row.Protocol)} {
			a.N++
			a.V += float64(row.Points)
			a.Expected += row.Expected
			a.Received += row.Received
		}
		if row.Status != "online" {
			abnormal = append(abnormal, row)
		}
	}
	for id, a := range plantDev {
		name := s.Names[id]
		if name == "" {
			name = a.K
		}
		g := byPlant.get(name)
		g.N++
		g.Expected += a.Expected
		g.Received += a.Received
	}
	// 厂站行的 N 用适配器个数，到报率仍按该厂设备合计
	adpN := map[string]int64{}
	for _, ad := range s.Adapters {
		name := ad.PlantName
		if name == "" {
			name = "集团"
		}
		adpN[name]++
	}
	plants := byPlant.list(false)
	for i := range plants {
		if n := adpN[plants[i].K]; n > 0 {
			plants[i].N = n
		}
	}
	sort.SliceStable(plants, func(i, j int) bool { return plants[i].Rate < plants[j].Rate })
	sort.SliceStable(abnormal, func(i, j int) bool { return abnormal[i].Status > abnormal[j].Status })
	if len(abnormal) > 10 {
		abnormal = abnormal[:10]
	}
	trend := h.iotArrivalTrend(sc, 14)
	avgDelay := 0.0
	if len(srcs) > 0 {
		avgDelay = dataRound(delay/float64(len(srcs)), 1)
	}
	out := gin.H{
		"kpi": gin.H{"sources": len(srcs), "online": st["online"], "delay": st["delay"], "offline": st["offline"],
			"points": pts, "expected": s.Expected, "received": s.Received, "valid": s.Valid,
			"rate": iotRate(int64(s.Received), int64(s.Expected), false), "avgDelay": avgDelay},
		"byKind": byKind.list(false), "byProtocol": byProto.list(true), "plants": plants, "trend": trend, "abnormal": abnormal,
		"caliber": iotDataCaliber,
	}
	iotModeFields(out)
	resp.OK(c, out)
}

func (h *H) iotArrivalTrend(sc *mw.Scope, days int) []dataAgg {
	out := []dataAgg{}
	if !iotHasPlants(sc) || !h.DB.Migrator().HasTable("iot_stats_hour") {
		return out
	}
	end := time.Now().In(bizLoc)
	start := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, bizLoc).AddDate(0, 0, -(days - 1))
	type row struct {
		Hour     time.Time
		Expected int
		Received int
	}
	var rows []row
	q := h.DB.Table("iot_stats_hour s").
		Select("s.hour as hour, s.expected as expected, s.received as received").
		Joins("JOIN iot_device d ON d.iot_code = s.iot_code").
		Where("s.hour >= ? AND s.hour < ?", start, end.Add(time.Hour)).
		Where(iotPlantSQL(sc, "d.plant_id"), iotPlantArgs(sc)...)
	q.Scan(&rows)
	by := map[string]*dataAgg{}
	order := []string{}
	for _, r := range rows {
		k := r.Hour.In(bizLoc).Format("2006-01-02")
		a := by[k]
		if a == nil {
			a = &dataAgg{K: k}
			by[k] = a
			order = append(order, k)
		}
		a.Expected += int64(r.Expected)
		a.Received += int64(r.Received)
	}
	sort.Strings(order)
	if len(order) > days {
		order = order[len(order)-days:]
	}
	for _, k := range order {
		a := *by[k]
		a.K = dayLabel(k)
		a.V = float64(a.Received)
		if a.Expected > 0 {
			a.Rate = dataRate(a.Received, a.Expected)
		}
		out = append(out, a)
	}
	return out
}

func (h *H) iotDataSources(c *gin.Context, sc *mw.Scope) {
	s := h.iotLoad(sc, time.Now(), "day")
	kind := c.Query("kind")
	status := c.Query("status")
	kw := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
	rows := make([]iotSourceRow, 0)
	for _, ad := range s.Adapters {
		row := ad.sourceRow()
		if kind != "" && row.Kind != kind {
			continue
		}
		if status != "" && row.Status != status {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(row.Name), kw) {
			continue
		}
		rows = append(rows, row)
	}
	page, size := dataPage(c, 10)
	a, b := iotCut(len(rows), page, size)
	resp.OK(c, resp.Page{List: rows[a:b], Total: int64(len(rows))})
}

type iotDevAgg struct {
	K       string  `json:"k"`
	N       int64   `json:"n"`
	Online  int64   `json:"online"`
	Running int64   `json:"running"`
	Fault   int64   `json:"fault"`
	Rate    float64 `json:"rate"`
}

// iotOpsAccess 运维页的接入统计：设备在线来自 last_seen，链路来自适配器，有效率来自小时统计。
func (h *H) iotOpsAccess(sc *mw.Scope) (kpi gin.H, links []dataAgg, types, plants []iotDevAgg, status []dataAgg) {
	s := h.iotLoad(sc, time.Now(), "day")
	link := newAggs("SCADA", "IoT", "视频", "化验", "外部")
	linkSt := map[string]int64{}
	for _, ad := range s.Adapters {
		a := link.get(ad.Kind)
		a.N++
		if ad.Status == "online" {
			a.V++
		}
		linkSt[ad.Status]++
	}
	links = link.list(false)
	for i := range links {
		links[i].Rate = dataRate(int64(links[i].V), links[i].N)
	}
	type acc struct{ n, online, running, fault int64 }
	byCat := map[string]*acc{}
	byPlant := map[string]*acc{}
	var tot acc
	var stOnline, stOffline int64
	for _, d := range s.Devs {
		cat := iotCatName(d.Category)
		if byCat[cat] == nil {
			byCat[cat] = &acc{}
		}
		name := d.PlantName
		if name == "" {
			name = "未挂厂站"
		}
		if byPlant[name] == nil {
			byPlant[name] = &acc{}
		}
		running := int64(0)
		if d.Received > 0 {
			running = 1
		}
		fault := int64(0)
		if !d.Online {
			fault = 1
			stOffline++
		} else {
			stOnline++
		}
		for _, a := range []*acc{byCat[cat], byPlant[name], &tot} {
			a.n++
			if d.Online {
				a.online++
			}
			a.running += running
			a.fault += fault
		}
	}
	fin := func(m map[string]*acc) []iotDevAgg {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]iotDevAgg, 0, len(keys))
		for _, k := range keys {
			a := m[k]
			out = append(out, iotDevAgg{K: k, N: a.n, Online: a.online, Running: a.running, Fault: a.fault, Rate: dataRate(a.online, a.n)})
		}
		return out
	}
	types = fin(byCat)
	plants = fin(byPlant)
	sort.Slice(plants, func(i, j int) bool {
		if plants[i].Rate != plants[j].Rate {
			return plants[i].Rate < plants[j].Rate
		}
		return plants[i].K < plants[j].K
	})
	if stOnline > 0 {
		status = append(status, dataAgg{K: "online", N: stOnline})
	}
	if stOffline > 0 {
		status = append(status, dataAgg{K: "offline", N: stOffline})
	}
	kpi = gin.H{
		"devices": tot.n, "online": tot.online, "running": tot.running, "fault": tot.fault,
		"onlineRate": dataRate(tot.online, tot.n), "runRate": iotRate(int64(s.Valid), int64(s.Received), true),
		"received": s.Received, "valid": s.Valid,
		"links": len(s.Adapters), "linkOnline": linkSt["online"], "linkDelay": linkSt["delay"], "linkOffline": linkSt["offline"],
		"linkRate": dataRate(linkSt["online"], int64(len(s.Adapters))),
	}
	return kpi, links, types, plants, status
}

// iotCatOnline 取某板块物联网设备的在线与三率（口径同 /api/iot/overview 的 byCategory，自然日窗口）。
// ids 为调用方已按 PlantIDs（及 plantId 参数）收窄的厂站，传 nil 取当前视角全部厂站；
// 收窄到部分厂站时不再计入集团级 plant_id=0 设备。该板块没有设备时 ok=false，由调用方回退原口径。
func (h *H) iotCatOnline(c *gin.Context, ids []uint, cat string) (iotGroupRow, bool) {
	v, ok := c.Get("sw.scope")
	sc, _ := v.(*mw.Scope)
	if !ok || sc == nil {
		return iotGroupRow{}, false
	}
	cp := *sc
	if ids != nil {
		if len(ids) != len(sc.PlantIDs) {
			cp.Org.Type = ""
		}
		cp.PlantIDs = ids
	}
	if len(cp.PlantIDs) == 0 {
		return iotGroupRow{}, false
	}
	s := h.iotLoad(&cp, time.Now(), "day")
	for _, g := range iotGroup(s.Devs, func(d iotDevCalc) (string, string) { return d.Category, iotCatName(d.Category) }) {
		if g.K == cat && g.Devices > 0 {
			return g, true
		}
	}
	return iotGroupRow{}, false
}
