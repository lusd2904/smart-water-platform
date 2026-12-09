package handler

// ============================================================================
// T22-2 业务系统 · 设备资产组（/api/biz/equip）
//
// 来源：污水厂 › 设备运维（ext_equipment.go 的 eq_* 表与接口、devices 设备表、maint_records 维保记录）。
// 读接口直接复用 eq* / device* 现有 handler（数据范围均按 mw.Get(c).PlantIDs，?plantId 须在权限内）；
// 写接口另挂 bizNeed 按钮码：
//   equip.spare.txn     备件出入库登记
//   equip.inspect.edit  巡检计划启停
//   equip.inspect.towo  巡检异常转工单
// 原 /api/equipment/* 接口保留不动（驾驶舱态势页与 scripts/smoke.py 仍在用）。
// ============================================================================

import (
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
)

func (h *H) bizRegEquip(g *gin.RouterGroup) {
	// 设备台账
	bizR(g, "GET", "/ledger", "设备台账列表", h.bizEqLedger)
	bizR(g, "GET", "/ledger/stats", "设备台账统计", h.bizEqLedgerStats)
	bizR(g, "GET", "/devices/:id", "设备详情", h.bizEqDevice)
	bizR(g, "GET", "/devices/:id/bom", "设备 BOM 与部件寿命", h.eqDeviceBom)
	// 备品备件
	bizR(g, "GET", "/spares", "备件台账", h.eqSpares)
	bizR(g, "GET", "/spares/stats", "备件统计", h.eqSpareStats)
	bizR(g, "GET", "/spares/:id/txns", "备件出入库流水", h.eqSpareTxns)
	bizR(g, "POST", "/spares/:id/txn", "备件出入库登记", bizNeed("equip.spare.txn"), h.eqSpareTxn)
	// 巡检计划
	bizR(g, "GET", "/inspect/plans", "巡检计划列表", h.eqInspectPlans)
	bizR(g, "POST", "/inspect/plans/:id/status", "巡检计划启停", bizNeed("equip.inspect.edit"), h.eqInspectPlanUpdate)
	bizR(g, "GET", "/inspect/records", "巡检记录列表", h.eqInspectRecords)
	bizR(g, "GET", "/inspect/stats", "巡检统计", h.eqInspectStats)
	bizR(g, "POST", "/inspect/records/:id/workorder", "巡检异常转工单", bizNeed("equip.inspect.towo"), h.eqInspectToWO)
	// 设备 BOM 标准库
	bizR(g, "GET", "/bom", "设备 BOM 标准库", h.bizEqBomLib)
}

type bizEqDev struct {
	model.Device
	PlantName string `json:"plantName"`
}

var bizEqStatusOrder = "CASE status WHEN 'fault' THEN 0 WHEN 'maintain' THEN 1 WHEN 'stopped' THEN 2 ELSE 3 END"

// bizEqLedger 设备台账：?plantId&category&status&stationType&critical=1&low=1(健康度<60)&keyword&page&size
func (h *H) bizEqLedger(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Model(&model.Device{}).Where("plant_id IN ?", ids)
	for _, f := range [][2]string{{"category", "category"}, {"status", "status"}, {"stationType", "station_type"}} {
		if v := c.Query(f[0]); v != "" {
			q = q.Where(f[1]+" = ?", v)
		}
	}
	if c.Query("critical") == "1" {
		q = q.Where("critical = ?", true)
	}
	if c.Query("low") == "1" {
		q = q.Where("health < ?", 60)
	}
	if v := c.Query("keyword"); v != "" {
		k := "%" + v + "%"
		q = q.Where("name LIKE ? OR code LIKE ? OR model LIKE ? OR maker LIKE ?", k, k, k, k)
	}
	var total int64
	q.Count(&total)
	page, size := bizPageArgs(c)
	var ds []model.Device
	q.Order(bizEqStatusOrder + ", health, plant_id, code").Offset((page - 1) * size).Limit(size).Find(&ds)
	names := h.plantNames(ids)
	list := make([]bizEqDev, 0, len(ds))
	for _, d := range ds {
		list = append(list, bizEqDev{d, names[d.PlantID]})
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

// bizEqLedgerStats 台账统计：状态分布、关键设备、低健康度、平均健康度、类别 Top、近 30 天维保
func (h *H) bizEqLedgerStats(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	type kv struct {
		K string `json:"k"`
		N int64  `json:"n"`
	}
	var st []kv
	h.DB.Model(&model.Device{}).Select("status k, count(*) n").Where("plant_id IN ?", ids).Group("status").Scan(&st)
	byStatus := map[string]int64{}
	var total int64
	for _, x := range st {
		byStatus[x.K] = x.N
		total += x.N
	}
	var agg struct {
		Critical, Low, CriticalFault int64
		AvgHealth                    float64
	}
	h.DB.Model(&model.Device{}).Select("sum(CASE WHEN critical THEN 1 ELSE 0 END) critical, sum(CASE WHEN health < 60 THEN 1 ELSE 0 END) low, "+
		"sum(CASE WHEN critical AND status = 'fault' THEN 1 ELSE 0 END) critical_fault, avg(health) avg_health").Where("plant_id IN ?", ids).Scan(&agg)
	type catRow struct {
		Category string  `json:"category"`
		N        int64   `json:"n"`
		Fault    int64   `json:"fault"`
		Health   float64 `json:"health"`
	}
	var cats []catRow
	h.DB.Model(&model.Device{}).Select("category, count(*) n, sum(CASE WHEN status = 'fault' THEN 1 ELSE 0 END) fault, avg(health) health").
		Where("plant_id IN ?", ids).Group("category").Order("n desc").Scan(&cats)
	for i := range cats {
		cats[i].Health = round(cats[i].Health, 1)
	}
	var maint30 int64
	h.DB.Model(&model.MaintRecord{}).Where("plant_id IN ? AND done_at >= ?", ids, time.Now().AddDate(0, 0, -30)).Count(&maint30)
	resp.OK(c, gin.H{"total": total, "byStatus": byStatus, "critical": agg.Critical, "criticalFault": agg.CriticalFault, "low": agg.Low,
		"avgHealth": round(agg.AvgHealth, 1), "byCategory": cats, "maint30": maint30})
}

// bizEqDevice 设备详情：基本信息 + PHM 健康评估 + 维保记录
func (h *H) bizEqDevice(c *gin.Context) {
	d, ok := h.device(c)
	if !ok {
		return
	}
	var ms []model.MaintRecord
	h.DB.Where("device_id = ?", d.ID).Order("done_at desc").Limit(50).Find(&ms)
	resp.OK(c, gin.H{"device": bizEqDev{*d, h.plantNames([]uint{d.PlantID})[d.PlantID]}, "phm": h.phmCalc(d), "maint": ms})
}

// bizEqBomLib 设备 BOM 标准库（集团级、不分厂）：类别列表（含本视角设备台数）+ ?deviceCat 的部件清单
func (h *H) bizEqBomLib(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	type catRow struct {
		DeviceCat string  `json:"deviceCat"`
		Items     int64   `json:"items"`
		Value     float64 `json:"value"` // 一套 BOM 金额
		Devices   int64   `json:"devices"`
	}
	var cats []catRow
	h.DB.Model(&EqBomItem{}).Select("device_cat, count(*) items, sum(qty*price) value").Group("device_cat").Order("device_cat").Scan(&cats)
	type dc struct {
		Category string
		N        int64
	}
	var dcs []dc
	h.DB.Model(&model.Device{}).Select("category, count(*) n").Where("plant_id IN ?", ids).Group("category").Scan(&dcs)
	dm := map[string]int64{}
	for _, x := range dcs {
		dm[x.Category] = x.N
	}
	for i := range cats {
		cats[i].Devices, cats[i].Value = dm[cats[i].DeviceCat], round(cats[i].Value, 0)
	}
	var items []EqBomItem
	if v := c.Query("deviceCat"); v != "" {
		h.DB.Where("device_cat = ?", v).Order("id").Find(&items)
	}
	if items == nil {
		items = []EqBomItem{}
	}
	resp.OK(c, gin.H{"categories": cats, "items": items,
		"method": "标准 BOM 按设备类别维护（集团级标准库）；部件寿命按设计更换周期（运行小时）计算，单台设备的剩余寿命见设备详情"})
}
