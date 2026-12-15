package handler

import (
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const t27WaterValueYuanM3 = 3.0 // 漏损水量边际价值估算值，元/m³

var t27NrwOrgPath = regexp.MustCompile(`^(/[0-9]+)+/$`)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		a.GET("/t27/supply/nrw-audit", h.t27NrwAudit)
	})
}

func t27NrwScope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	sc := mw.Get(c)
	ids := append([]uint(nil), sc.PlantIDs...)
	path := sc.Org.Path
	return func(db *gorm.DB) *gorm.DB {
		if len(ids) == 0 || !t27NrwOrgPath.MatchString(path) {
			return db.Where("1 = 0")
		}
		return db.Where("plant_id IN ? AND org_path LIKE ?", ids, path+"%")
	}
}

func t27NrwRequestedID(c *gin.Context, key string) (uint, bool) {
	raw := c.Query(key)
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || id == 0 {
		resp.Fail(c, http.StatusForbidden, "无权访问请求的数据范围")
		return 0, false
	}
	return uint(id), true
}

func t27NrwHasID(ids []uint, id uint) bool {
	for _, allowed := range ids {
		if allowed == id {
			return true
		}
	}
	return false
}

func (h *H) t27NrwAudit(c *gin.Context) {
	sc := mw.Get(c)
	dmaID, ok := t27NrwRequestedID(c, "dmaId")
	if !ok {
		return
	}
	plantID, ok := t27NrwRequestedID(c, "plantId")
	if !ok {
		return
	}
	orgID, ok := t27NrwRequestedID(c, "orgId")
	if !ok {
		return
	}
	headerOrgID, ok := t27NrwRequestedHeaderID(c, "X-Org-ID")
	if !ok {
		return
	}
	if (plantID != 0 && !t27NrwHasID(sc.PlantIDs, plantID)) ||
		(orgID != 0 && orgID != sc.Org.ID) ||
		(headerOrgID != 0 && headerOrgID != sc.Org.ID) {
		resp.Fail(c, http.StatusForbidden, "无权访问请求的数据范围")
		return
	}
	if raw := c.GetHeader("X-Org-ID"); raw != "" {
		// The authentication middleware resolves X-Org-ID to the active org scope.
		// Direct handler invocations must enforce the same boundary.
		if headerOrgID != sc.Org.ID {
			resp.Fail(c, http.StatusForbidden, "无权访问请求的数据范围")
			return
		}
	}
	day := supToday().AddDate(0, 0, -1)
	if raw := c.Query("date"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, time.Local)
		if err != nil {
			resp.Fail(c, 400, "date 格式应为 YYYY-MM-DD")
			return
		}
		day = parsed
	}

	scope := t27NrwScope(c)
	var dmas []SupDma
	dmaQuery := h.DB.Scopes(scope)
	if plantID != 0 {
		dmaQuery = dmaQuery.Where("plant_id = ?", plantID)
	}
	if dmaID != 0 {
		dmaQuery = dmaQuery.Where("id = ?", dmaID)
	}
	if err := dmaQuery.Order("id").Find(&dmas).Error; err != nil {
		resp.Fail(c, 500, "读取 DMA 失败")
		return
	}
	if dmaID != 0 && len(dmas) == 0 {
		resp.Fail(c, http.StatusForbidden, "无权访问请求的数据范围")
		return
	}
	var exts []SupDmaExt
	if err := h.DB.Scopes(scope).Find(&exts).Error; err != nil {
		resp.Fail(c, 500, "读取水平衡指标失败")
		return
	}
	extMap := make(map[uint]SupDmaExt, len(exts))
	for _, ext := range exts {
		extMap[ext.DmaID] = ext
	}
	var orders []SupLeakOrder
	if err := h.DB.Scopes(scope).Where("status IN ?", []string{"pending", "confirmed", "repairing"}).Find(&orders).Error; err != nil {
		resp.Fail(c, 500, "读取漏损工单失败")
		return
	}
	ordersByDMA := map[uint]int{}
	for _, order := range orders {
		ordersByDMA[order.DmaID]++
	}

	rows := make([]gin.H, 0, len(dmas))
	var totalSupply, totalBilled, totalFreeRegistered, totalApparent, totalFreeUnmetered, totalPhysical, totalGap float64
	for _, dma := range dmas {
		// Invalid legacy parameters must not produce negative water volumes.
		dma.Legit = t27NrwNonnegative(dma.Legit)
		dma.Leak = t27NrwNonnegative(dma.Leak)
		dma.Apparent = math.Min(1, t27NrwNonnegative(dma.Apparent))
		supply, billed := supDmaDay(dma, day)
		ext := extMap[dma.ID]
		freeRegistered := math.Min(supply-billed, t27NrwNonnegative(ext.FreeAuthM3d))
		freeUnmetered := t27NrwNonnegative(ext.FreeUnmeteredM3d)
		appRaw := math.Max(0, ext.ApparentMeterDiffMd+ext.ApparentEstimateMd)
		if appRaw == 0 {
			appRaw = math.Max(0, billed*dma.Apparent)
		}
		remaining := math.Max(0, supply-billed-freeRegistered)
		apparent := math.Min(remaining, appRaw)
		freeUnmetered = math.Min(math.Max(0, remaining-apparent), freeUnmetered)
		physicalBalance := math.Max(0, remaining-apparent-freeUnmetered)

		mnf := supDmaMnf(dma, day)
		nightLegit := ext.NightLegitM3h + ext.NightBigUserM3h
		if nightLegit <= 0 {
			// Use the same dated inlet curve with its physical leak removed,
			// so a fallback does not confuse demand seasonality with leakage.
			noLeak := dma
			noLeak.Leak = 0
			nightLegit = supDmaMnf(noLeak, day)
		}
		physicalMNF := math.Max(0, mnf-nightLegit) * 24
		physical := math.Min(physicalBalance, physicalMNF)
		// Attribute the balance remainder not explained by the MNF estimate to
		// the apparent-loss estimate and disclose that reconciliation explicitly.
		apparent += physicalBalance - physical
		mnfAdjustment := apparent - appRaw
		closure := supply - (billed + freeRegistered + apparent + freeUnmetered + physical)
		cjj92 := calcCjj92(supply, billed, freeRegistered, freeUnmetered, appRaw, 0,
			ext.CorrMeterPct, ext.CorrLenPct, ext.CorrPressPct, ext.CorrFrostPct)
		ratio := physical / math.Max(supply, 0.1) * 100
		grade := "待整治"
		if supply <= 0 {
			grade = "--"
		} else if ratio <= 10 {
			grade = "优"
		} else if ratio <= 12 {
			grade = "良"
		}
		economicLoss := physical * t27WaterValueYuanM3

		rows = append(rows, gin.H{
			"dmaId": dma.ID, "code": dma.Code, "name": dma.Name, "date": day.Format("2006-01-02"),
			"registeredSupplyM3d": supR(supply, 1), "legalBilledM3d": supR(billed, 1),
			"freePublicM3d": supR(freeRegistered, 1), "freeUnmeteredM3d": supR(freeUnmetered, 1),
			"legalUseM3d":     supR(billed+freeRegistered+freeUnmetered, 1),
			"totalLossM3d":    supR(apparent+physical, 1),
			"apparentLossM3d": supR(apparent, 1), "apparentEstimateM3d": supR(appRaw, 1),
			"apparentReconciliationM3d": supR(mnfAdjustment, 1), "physicalLossM3d": supR(physical, 1),
			"mnfM3h": supR(mnf, 2), "nightLegitimateM3h": supR(nightLegit, 2),
			"mnfPhysicalEstimateM3d": supR(physicalMNF, 1), "mnfBalanceDiffM3d": supR(physicalMNF-physical, 1), "closureDiffM3d": supR(closure, 1),
			"physicalLossPct": supR(ratio, 2), "controlGrade": grade, "cjj92": cjj92,
			"dailyEconomicLossYuan": supR(economicLoss, 2), "unitWaterValueYuanM3": t27WaterValueYuanM3,
			"openLeakOrders": ordersByDMA[dma.ID],
			"source": gin.H{
				"registeredSupplyM3d": "estimated_dma_model", "legalBilledM3d": "estimated_dma_model",
				"freePublicM3d":    sourceFor(ext.ID != 0, "estimated_ext_metric", "estimated_default_zero"),
				"freeUnmeteredM3d": sourceFor(ext.ID != 0, "estimated_ext_metric", "estimated_default_zero"),
				"apparentLossM3d":  "estimated_balance_reconciled",
				"mnfM3h":           "estimated_deterministic_dma_flow", "nightLegitimateM3h": sourceFor(ext.NightLegitM3h+ext.NightBigUserM3h > 0, "estimated_ext_metric", "estimated_dma_night_baseline"),
				"physicalLossM3d": "estimated_mnf_net_flow_capped_to_balance", "dailyEconomicLossYuan": "estimated_loss_volume_x_unit_water_value",
				"apparentReconciliationM3d": "estimated_balance_closure_adjustment",
			},
		})
		totalSupply += supply
		totalBilled += billed
		totalFreeRegistered += freeRegistered
		totalApparent += apparent
		totalFreeUnmetered += freeUnmetered
		totalPhysical += physical
		totalGap += closure
	}
	sort.SliceStable(rows, func(i, j int) bool {
		li := rows[i]["dailyEconomicLossYuan"].(float64)
		lj := rows[j]["dailyEconomicLossYuan"].(float64)
		if li == lj {
			return rows[i]["physicalLossPct"].(float64) > rows[j]["physicalLossPct"].(float64)
		}
		return li > lj
	})
	queue := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		if row["dailyEconomicLossYuan"].(float64) <= 0 {
			continue
		}
		queue = append(queue, gin.H{"rank": len(queue) + 1, "dmaId": row["dmaId"], "code": row["code"], "name": row["name"],
			"dailyEconomicLossYuan": row["dailyEconomicLossYuan"], "physicalLossPct": row["physicalLossPct"], "controlGrade": row["controlGrade"],
			"openLeakOrders": row["openLeakOrders"], "recommendation": "按日漏损经济损失优先开展夜间听漏与分段关阀检漏"})
	}
	resp.OK(c, gin.H{
		"date": day.Format("2006-01-02"), "unit": "m³/d", "dmas": rows, "dispatchPriority": queue,
		"source": gin.H{"type": "estimated_iwa_balance", "registeredSupplyM3d": "estimated_dma_model", "legalBilledM3d": "estimated_dma_model", "balance": "estimated_iwa_balance", "physicalLossM3d": "estimated_mnf_net_flow_capped_to_balance"},
		"balance": gin.H{"registeredSupplyM3d": supR(totalSupply, 1), "legalBilledM3d": supR(totalBilled, 1),
			"freePublicM3d": supR(totalFreeRegistered, 1), "apparentLossM3d": supR(totalApparent, 1),
			"freeUnmeteredM3d": supR(totalFreeUnmetered, 1), "physicalLossM3d": supR(totalPhysical, 1), "closureDiffM3d": supR(totalGap, 1),
			"legalUseM3d": supR(totalBilled+totalFreeRegistered+totalFreeUnmetered, 1), "totalLossM3d": supR(totalApparent+totalPhysical, 1)},
		"method":             "IWA 水平衡：供水量=合法用水（收费+免费注册+免费未计量）+表观漏损+真实物理漏损；CJJ 92-2016 评定详见分区结果。MNF 为 02:00–04:00 最小流量扣除夜间合法用水并按 24 小时折算，物理漏损受水平衡剩余量约束。表观漏损含闭合调节量并单独披露，避免伪精确拆分。物理漏损管控阈值按≤10%优、≤12%良、其余待整治，属本接口排序口径。",
		"economicAssumption": gin.H{"unitWaterValueYuanM3": t27WaterValueYuanM3, "source": "estimated_assumption"},
	})
}

func t27NrwRequestedHeaderID(c *gin.Context, key string) (uint, bool) {
	raw := c.GetHeader(key)
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || id == 0 {
		resp.Fail(c, http.StatusForbidden, "无权访问请求的数据范围")
		return 0, false
	}
	return uint(id), true
}

func t27NrwNonnegative(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

func sourceFor(present bool, presentSource, fallbackSource string) string {
	if present {
		return presentSource
	}
	return fallbackSource
}
