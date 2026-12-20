// ext_t48_polish_clean.go T48-01 存量业务数据幂等纠偏清洗器。
//
// 用于对已运行过 T41~T47 历史种子的存量库（MySQL/SQLite）执行幂等校准：
//  1. 修正 t41_finance_settlements 单位错误、产能倒挂及旧 STL-T41-* 编号；
//  2. 校准 t41_finance_power_bills 中三厂雷同 540,000 kWh 电费行；
//  3. 校准 wwtp_permit_limits 与 t45_env_permits 一本账对齐、消除冬季氨氮 15 及「待许可证核对」；
//  4. 升级 metric_defs 中 leak_rate_rbl 控制上限 12 -> 9（建办城〔2022〕2号）；
//  5. 补齐 t41_hse_permits 中 working/suspended/closed 但缺审批的违章记录并清洗历史 DEMO/演示* 字样；
//  6. 清洗 t41_lims_*、t42_hotline_tickets、t45_env_*、t45_carbon_*、t45_green_energy_ledger 遗留 DEMO 编码。
//
// 严格遵守空库守卫：db == nil 或无 plants 表或 plants 为 0 行时直接 return nil，绝不 AutoMigrate、绝不写数。
package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"swplatform/internal/model"

	"gorm.io/gorm"
)

// PolishT48BizCleanData 对存量库执行全部 6 类业务硬伤与测试占位字样的幂等纠偏清洗。
func PolishT48BizCleanData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id ASC").Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	plantByID := make(map[uint]model.Plant, len(plants))
	plantIdx := make(map[uint]int, len(plants))
	for i, p := range plants {
		plantByID[p.ID] = p
		plantIdx[p.ID] = i
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := t48CleanSettlements(tx, plantByID, plantIdx); err != nil {
			return err
		}
		if err := t48CleanPowerBills(tx, plantByID, plantIdx); err != nil {
			return err
		}
		if err := t48CleanPermitLimits(tx, plantByID); err != nil {
			return err
		}
		if err := t48CleanMetricDefs(tx); err != nil {
			return err
		}
		if err := t48CleanHseOps(tx); err != nil {
			return err
		}
		if err := t48CleanLims(tx); err != nil {
			return err
		}
		if err := t48CleanCis(tx); err != nil {
			return err
		}
		if err := t48CleanEnvAndCarbon(tx); err != nil {
			return err
		}
		return nil
	})
}

// t48RenameUniqueKey 安全地把存在唯一索引的旧编码更新为新编码：若新编码已存在则删除旧重复行，确保绝对幂等。
func t48RenameUniqueKey(tx *gorm.DB, table, col, oldVal, newVal string) error {
	if oldVal == newVal || !tx.Migrator().HasTable(table) {
		return nil
	}
	var oldCnt int64
	if err := tx.Table(table).Where(col+" = ?", oldVal).Count(&oldCnt).Error; err != nil {
		return err
	}
	if oldCnt == 0 {
		return nil
	}
	var newCnt int64
	if err := tx.Table(table).Where(col+" = ?", newVal).Count(&newCnt).Error; err != nil {
		return err
	}
	if newCnt > 0 {
		return tx.Table(table).Where(col+" = ?", oldVal).Delete(map[string]any{}).Error
	}
	return tx.Table(table).Where(col+" = ?", oldVal).Update(col, newVal).Error
}

func t48CleanSettlements(tx *gorm.DB, plantByID map[uint]model.Plant, plantIdx map[uint]int) error {
	if !tx.Migrator().HasTable("t41_finance_settlements") {
		return nil
	}
	var rows []T41FinanceSettlement
	if err := tx.Order("id ASC").Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		isLegacy := strings.HasPrefix(r.SettleCode, "STL-T41-")
		p, ok := plantByID[r.PlantID]
		upd := map[string]any{}

		// 处理旧编号 STL-T41-YYYYMM-ID -> JS-YYYYMM-P01（若目标号已存在则删旧留新）
		targetCode := r.SettleCode
		if isLegacy {
			ym := strings.ReplaceAll(r.PeriodMonth, "-", "")
			if ym == "" {
				parts := strings.Split(r.SettleCode, "-")
				if len(parts) >= 3 {
					ym = parts[2]
				}
			}
			targetCode = fmt.Sprintf("JS-%s-P%02d", ym, r.PlantID)
			var dup int64
			if err := tx.Model(&T41FinanceSettlement{}).Where("settle_code = ? AND id <> ?", targetCode, r.ID).Count(&dup).Error; err != nil {
				return err
			}
			if dup > 0 {
				if err := tx.Delete(&T41FinanceSettlement{}, r.ID).Error; err != nil {
					return err
				}
				continue
			}
			upd["settle_code"] = targetCode
		}

		// 检查是否产能倒挂或旧算式误差（历史 STL-T41-* 行、超过设计月产能 105%、或实付额与修复公式偏差 > 0.05 万元）
		vol := r.VolumeWanT
		penalty := r.PenaltyYuan
		if ok {
			maxMonthlyCap := p.Capacity * float64(t41DaysInMonth(r.PeriodMonth))
			if isLegacy || (p.Capacity > 0 && vol > maxMonthlyCap*1.05) {
				idx := plantIdx[r.PlantID]
				loadFactor := 0.82 - float64(idx%3)*0.01
				vol = t41ResolvePlantVolume(tx, p, r.PeriodMonth, loadFactor)
				upd["volume_wan_t"] = vol
			}
		}
		if isLegacy && penalty > 0 && penalty < 100 {
			// 旧种子把万元误存成 penalty_yuan（如 0.8 / 1.6），统一纠正为合理元数（8000 / 5000）
			idx := plantIdx[r.PlantID]
			switch idx % 3 {
			case 1:
				penalty = 8000
			case 2:
				penalty = 5000
			default:
				penalty = 0
			}
			upd["penalty_yuan"] = penalty
		}
		wantFee := t41SettleFee(vol, r.BasePriceYuan, r.QualityFactor, penalty)
		if math.Abs(r.TotalFeeWan-wantFee) > 0.01 {
			upd["total_fee_wan"] = wantFee
		}
		if r.Creator == "业财核算" || strings.Contains(r.Creator, "演示") {
			upd["creator"] = "林晓峰"
		}
		if r.Confirmer == "财务复核" || strings.Contains(r.Confirmer, "演示") {
			upd["confirmer"] = "赵雪梅"
		}
		if len(upd) > 0 {
			if err := tx.Model(&T41FinanceSettlement{}).Where("id = ?", r.ID).Updates(upd).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func t48CleanPowerBills(tx *gorm.DB, plantByID map[uint]model.Plant, plantIdx map[uint]int) error {
	if !tx.Migrator().HasTable("t41_finance_power_bills") {
		return nil
	}
	var rows []T41FinancePowerBill
	if err := tx.Order("id ASC").Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		// 识别历史复制粘贴电费行：peak=185000, flat=210000, valley=145000 (total=540000)
		isCopyPaste := math.Abs(r.TotalKwh-540000) < 1 &&
			math.Abs(r.PeakKwh-185000) < 1 &&
			math.Abs(r.FlatKwh-210000) < 1 &&
			math.Abs(r.ValleyKwh-145000) < 1
		if !isCopyPaste {
			continue
		}
		p, ok := plantByID[r.PlantID]
		if !ok {
			continue
		}
		idx := plantIdx[r.PlantID]
		loadFactor := 0.82 - float64(idx%3)*0.01
		vol := t41ResolvePlantVolume(tx, p, r.PeriodMonth, loadFactor)
		peak, flat, valley, totKwh, pFee, fFee, vFee, totFee, unitKwh, unitCost := t41CalcPowerBillByCap(p.Capacity, vol)
		if err := tx.Model(&T41FinancePowerBill{}).Where("id = ?", r.ID).Updates(map[string]any{
			"peak_kwh":             peak,
			"flat_kwh":             flat,
			"valley_kwh":           valley,
			"total_kwh":            totKwh,
			"peak_fee_yuan":        pFee,
			"flat_fee_yuan":        fFee,
			"valley_fee_yuan":      vFee,
			"total_fee_yuan":       totFee,
			"water_volume_wan_t":   vol,
			"unit_kwh_per_t":       unitKwh,
			"unit_cost_yuan_per_t": unitCost,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

func t48CleanPermitLimits(tx *gorm.DB, plantByID map[uint]model.Plant) error {
	if tx.Migrator().HasTable("wwtp_permit_limits") {
		var rows []WwtpPermitLimit
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			p, ok := plantByID[r.PlantID]
			if !ok {
				continue
			}
			prof := resolveWwtpStdProfile(p)
			var daily, instant, winter, winterTemp float64
			match := true
			switch r.Factor {
			case "cod":
				daily, instant, winter, winterTemp = prof.codDaily, prof.codInstant, 0, 0
			case "nh3":
				daily, instant, winter, winterTemp = prof.nh3Daily, prof.nh3Instant, prof.nh3Winter, prof.nh3WinterTmp
			case "tn":
				daily, instant, winter, winterTemp = prof.tnDaily, prof.tnInstant, 0, 0
			case "tp":
				daily, instant, winter, winterTemp = prof.tpDaily, prof.tpInstant, 0, 0
			default:
				match = false
			}
			if !match {
				if strings.Contains(r.Source, "待许可证核对") {
					if err := tx.Model(&WwtpPermitLimit{}).Where("id = ?", r.ID).Update("source", prof.source).Error; err != nil {
						return err
					}
				}
				continue
			}
			if r.DailyLimit != daily || r.InstantLimit != instant || r.WinterLimit != winter || r.WinterTempC != winterTemp ||
				r.Source != prof.source || strings.Contains(r.Source, "待许可证核对") {
				if err := tx.Model(&WwtpPermitLimit{}).Where("id = ?", r.ID).Updates(map[string]any{
					"daily_limit":   daily,
					"instant_limit": instant,
					"winter_limit":  winter,
					"winter_temp_c": winterTemp,
					"source":        prof.source,
				}).Error; err != nil {
					return err
				}
			}
		}
	}

	if tx.Migrator().HasTable("t45_env_permits") {
		var permits []T45EnvPermit
		if err := tx.Find(&permits).Error; err != nil {
			return err
		}
		for _, pm := range permits {
			p, ok := plantByID[pm.PlantID]
			if !ok {
				continue
			}
			prof := resolveWwtpStdProfile(p)
			capWan := p.Capacity
			if capWan <= 0 {
				capWan = 10.0
			}
			annCod := math.Round(capWan*3.65*prof.codDaily*10) / 10
			annNh3 := math.Round(capWan*3.65*prof.nh3Daily*10) / 10
			annTn := math.Round(capWan*3.65*prof.tnDaily*10) / 10
			annTp := math.Round(capWan*3.65*prof.tpDaily*100) / 100
			if pm.StandardName != prof.stdName ||
				pm.CodDailyLimit != prof.codDaily || pm.CodInstantLimit != prof.codInstant ||
				pm.Nh3DailyLimit != prof.nh3Daily || pm.Nh3InstantLimit != prof.nh3Instant ||
				pm.TnDailyLimit != prof.tnDaily || pm.TpDailyLimit != prof.tpDaily ||
				math.Abs(pm.AnnualCodLimitT-annCod) > 0.1 ||
				math.Abs(pm.AnnualNh3LimitT-annNh3) > 0.1 ||
				math.Abs(pm.AnnualTnLimitT-annTn) > 0.1 ||
				math.Abs(pm.AnnualTpLimitT-annTp) > 0.05 {
				if err := tx.Model(&T45EnvPermit{}).Where("id = ?", pm.ID).Updates(map[string]any{
					"standard_name":      prof.stdName,
					"annual_cod_limit_t": annCod,
					"annual_nh3_limit_t": annNh3,
					"annual_tn_limit_t":  annTn,
					"annual_tp_limit_t":  annTp,
					"cod_daily_limit":    prof.codDaily,
					"cod_instant_limit":  prof.codInstant,
					"nh3_daily_limit":    prof.nh3Daily,
					"nh3_instant_limit":  prof.nh3Instant,
					"tn_daily_limit":     prof.tnDaily,
					"tp_daily_limit":     prof.tpDaily,
				}).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func t48CleanMetricDefs(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("metric_defs") {
		return nil
	}
	const newSyn = "口径：CJJ 92漏损率RBL=RWL-修正值（抄表到户、管长、压力、冻土）。限值来源：建办城〔2022〕2号要求2025年控制在9%以内。"
	return tx.Table("metric_defs").
		Where("code = ? AND `limit` = ?", "leak_rate_rbl", 12).
		Updates(map[string]any{"limit": 9, "synonyms": newSyn}).Error
}

var t48HseNameMap = map[string]string{
	"演示申请人": "陈志远",
	"演示监护人": "林晓峰",
	"演示作业人": "陈志远",
	"过期焊工":  "孙明辉",
	"演示审批人": "沈建国",
	"演示检测员": "王海涛",
	"演示夜班长": "王海涛",
	"演示早班长": "赵雪梅",
	"演示中班长": "林晓峰",
	"演示工艺员": "赵雪梅",
	"演示环保员": "孙明辉",
}

func t48CleanPerson(name, fallback string) string {
	if v, ok := t48HseNameMap[strings.TrimSpace(name)]; ok {
		return v
	}
	if strings.Contains(name, "演示") {
		return fallback
	}
	return name
}

func t48CleanHseOps(tx *gorm.DB) error {
	now := time.Now()
	if tx.Migrator().HasTable("t41_hse_worker_certs") {
		var certs []T41HseWorkerCert
		if err := tx.Find(&certs).Error; err != nil {
			return err
		}
		for _, c := range certs {
			nn := t48CleanPerson(c.PersonName, "林晓峰")
			if nn != c.PersonName {
				if err := tx.Model(&T41HseWorkerCert{}).Where("id = ?", c.ID).Update("person_name", nn).Error; err != nil {
					return err
				}
			}
		}
	}

	if tx.Migrator().HasTable("t41_hse_permits") {
		permitCodeMap := [][2]string{
			{"T41-DEMO-CS-OK", "HSE-CS-202612-01"},
			{"T41-DEMO-CS-TIMEOUT", "HSE-CS-202612-02"},
			{"T41-DEMO-HW-OK", "HSE-HW-202612-03"},
			{"T41-DEMO-HW-RETEST", "HSE-HW-202612-04"},
			{"T41-DEMO-CS-SUSPEND", "HSE-CS-202612-05"},
			{"T41-DEMO-CS-CERT", "HSE-CS-202612-06"},
		}
		for _, pair := range permitCodeMap {
			if err := t48RenameUniqueKey(tx, "t41_hse_permits", "code", pair[0], pair[1]); err != nil {
				return err
			}
		}
		var permits []T41HsePermit
		if err := tx.Find(&permits).Error; err != nil {
			return err
		}
		for _, pm := range permits {
			upd := map[string]any{}
			app := t48CleanPerson(pm.Applicant, "陈志远")
			if app != pm.Applicant {
				upd["applicant"] = app
			}
			gua := t48CleanPerson(pm.Guardian, "林晓峰")
			if gua != pm.Guardian {
				upd["guardian"] = gua
			}
			apb := t48CleanPerson(pm.ApprovedBy, "沈建国")
			needApprove := pm.Status == "working" || pm.Status == "suspended" || pm.Status == "closed"
			if needApprove && strings.TrimSpace(apb) == "" {
				apb = "沈建国"
				if apb == app {
					apb = "周文杰"
				}
			}
			if apb != pm.ApprovedBy {
				upd["approved_by"] = apb
			}
			if needApprove && pm.ApprovedAt == nil {
				var approvedAt time.Time
				switch {
				case pm.SuspendedAt != nil:
					approvedAt = pm.SuspendedAt.Add(-5 * time.Minute)
				case pm.LastGasAt != nil:
					approvedAt = pm.LastGasAt.Add(-10 * time.Minute)
				default:
					approvedAt = now.Add(-30 * time.Minute)
				}
				upd["approved_at"] = approvedAt
			}
			if len(upd) > 0 {
				if err := tx.Model(&T41HsePermit{}).Where("id = ?", pm.ID).Updates(upd).Error; err != nil {
					return err
				}
			}
		}
	}

	if tx.Migrator().HasTable("t41_hse_gas_logs") {
		var logs []T41HseGasLog
		if err := tx.Find(&logs).Error; err != nil {
			return err
		}
		for _, l := range logs {
			upd := map[string]any{}
			tester := t48CleanPerson(l.Tester, "王海涛")
			if tester != l.Tester {
				upd["tester"] = tester
			}
			remark := l.Remark
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-T41-DEMO-CS-OK", "GAS-HSE-CS-202612-01")
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-T41-DEMO-CS-TIMEOUT", "GAS-HSE-CS-202612-02")
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-T41-DEMO-HW-OK", "GAS-HSE-HW-202612-03")
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-T41-DEMO-HW-RETEST", "GAS-HSE-HW-202612-04")
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-T41-DEMO-CS-SUSPEND", "GAS-HSE-CS-202612-05")
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-T41-DEMO-CS-CERT", "GAS-HSE-CS-202612-06")
			remark = strings.ReplaceAll(remark, "T41-DEMO-GAS-", "GAS-")
			remark = strings.ReplaceAll(remark, "DEMO", "OPS")
			if remark != l.Remark {
				upd["remark"] = remark
			}
			if len(upd) > 0 {
				if err := tx.Model(&T41HseGasLog{}).Where("id = ?", l.ID).Updates(upd).Error; err != nil {
					return err
				}
			}
		}
	}

	if tx.Migrator().HasTable("t41_ops_handovers") {
		var rows []T41OpsHandover
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			upd := map[string]any{}
			if nf := t48CleanPerson(r.HandoverFrom, "赵雪梅"); nf != r.HandoverFrom {
				upd["handover_from"] = nf
			}
			if nt := t48CleanPerson(r.HandoverTo, "林晓峰"); nt != r.HandoverTo {
				upd["handover_to"] = nt
			}
			ke := strings.ReplaceAll(r.KeyEvents, "T41-DEMO-HANDOVER-PREV", "HB-202612-PREV")
			ke = strings.ReplaceAll(ke, "T41-DEMO-HANDOVER-NOW", "HB-202612-NOW")
			ke = strings.ReplaceAll(ke, "T41-DEMO", "HB")
			if ke != r.KeyEvents {
				upd["key_events"] = ke
			}
			if len(upd) > 0 {
				if err := tx.Model(&T41OpsHandover{}).Where("id = ?", r.ID).Updates(upd).Error; err != nil {
					return err
				}
			}
		}
	}

	if tx.Migrator().HasTable("t41_ops_process_adjusts") {
		var rows []T41OpsProcessAdjust
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			upd := map[string]any{}
			if op := t48CleanPerson(r.Operator, "赵雪梅"); op != r.Operator {
				upd["operator"] = op
			}
			rs := strings.TrimSpace(strings.ReplaceAll(r.Reason, "T41-DEMO", ""))
			if rs != r.Reason {
				upd["reason"] = rs
			}
			if len(upd) > 0 {
				if err := tx.Model(&T41OpsProcessAdjust{}).Where("id = ?", r.ID).Updates(upd).Error; err != nil {
					return err
				}
			}
		}
	}

	if tx.Migrator().HasTable("t41_ops_env_reports") {
		for _, pair := range [][2]string{
			{"T41-ENV-DEMO-001", "ENV-202612-001"},
			{"T41-ENV-DEMO-002", "ENV-202612-002"},
		} {
			if err := t48RenameUniqueKey(tx, "t41_ops_env_reports", "report_code", pair[0], pair[1]); err != nil {
				return err
			}
		}
		var rows []T41OpsEnvReport
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if rp := t48CleanPerson(r.Reporter, "孙明辉"); rp != r.Reporter {
				if err := tx.Model(&T41OpsEnvReport{}).Where("id = ?", r.ID).Update("reporter", rp).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func t48CleanLims(tx *gorm.DB) error {
	if tx.Migrator().HasTable("t41_lims_samples") {
		var rows []T41LimsSample
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if strings.HasPrefix(r.Barcode, "T41-DEMO-") {
				target := fmt.Sprintf("LAB-202612-P%02d", r.PlantID)
				if err := t48RenameUniqueKey(tx, "t41_lims_samples", "barcode", r.Barcode, target); err != nil {
					return err
				}
			}
		}
	}
	if tx.Migrator().HasTable("t41_lims_worksheets") {
		var rows []T41LimsWorksheet
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			var target string
			switch {
			case strings.HasPrefix(r.ItemCode, "T41-DEMO-ITEM-"):
				target = fmt.Sprintf("WQ-TURB-P%02d", r.PlantID)
			case strings.HasPrefix(r.ItemCode, "T41-DEMO-DRAFT-"):
				target = fmt.Sprintf("WQ-COD-P%02d", r.PlantID)
			default:
				continue
			}
			if err := tx.Model(&T41LimsWorksheet{}).Where("id = ?", r.ID).Update("item_code", target).Error; err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable("t41_lims_compare") {
		var rows []T41LimsCompare
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if strings.HasPrefix(r.InstrumentName, "T41-DEMO-CMP-") {
				target := fmt.Sprintf("COD在线分析仪-P%02d", r.PlantID)
				if err := tx.Model(&T41LimsCompare{}).Where("id = ?", r.ID).Update("instrument_name", target).Error; err != nil {
					return err
				}
			}
		}
	}
	if tx.Migrator().HasTable("t41_lims_hazwastes") {
		var rows []T41LimsHazwaste
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if strings.HasPrefix(r.BatchNo, "T41-DEMO-HW49-") {
				target := fmt.Sprintf("HW49-202612-P%02d", r.PlantID)
				if err := t48RenameUniqueKey(tx, "t41_lims_hazwastes", "batch_no", r.BatchNo, target); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func t48CleanCis(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("t42_hotline_tickets") {
		return nil
	}
	return tx.Table("t42_hotline_tickets").
		Where("work_order_code = ?", "WO-DEMO-9602").
		Update("work_order_code", "WO-CS-9602").Error
}

func t48CleanEnvAndCarbon(tx *gorm.DB) error {
	markPairs := [][2]string{
		{"MRK-T45-DEMO-01", "MRK-202612-01"},
		{"MRK-T45-DEMO-02", "MRK-202612-02"},
		{"MRK-T45-DEMO-03", "MRK-202612-03"},
		{"MRK-T45-DEMO-04", "MRK-202612-04"},
	}
	for _, pair := range markPairs {
		if err := t48RenameUniqueKey(tx, "t45_env_online_marks", "mark_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	rptPairs := [][2]string{
		{"RPT-T45-DEMO-01", "RPT-202611-PJ"},
		{"RPT-T45-DEMO-02", "RPT-202612-02"},
		{"RPT-T45-DEMO-03", "RPT-2026Q4-03"},
	}
	for _, pair := range rptPairs {
		if err := t48RenameUniqueKey(tx, "t45_env_exec_reports", "report_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	insPairs := [][2]string{
		{"INS-T45-DEMO-01", "INS-202612-01"},
		{"INS-T45-DEMO-02", "INS-202612-02"},
		{"INS-T45-DEMO-03", "INS-202612-03"},
		{"INS-T45-DEMO-04", "INS-202612-04"},
	}
	for _, pair := range insPairs {
		if err := t48RenameUniqueKey(tx, "t45_env_inspections", "inspect_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	grnPairs := [][2]string{
		{"GRN-T45-DEMO-01", "GRN-202612-01"},
		{"GRN-T45-DEMO-02", "GRN-202612-02"},
		{"GRN-T45-DEMO-03", "GRN-202612-03"},
		{"GRN-T45-DEMO-04", "GRN-202612-04"},
		{"GRN-T45-DEMO-05", "GRN-202611-05"},
		{"GRN-T45-DEMO-06", "GRN-202611-06"},
	}
	for _, pair := range grnPairs {
		if err := t48RenameUniqueKey(tx, "t45_green_energy_ledger", "ledger_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	invPairs := [][2]string{
		{"INV-T45-DEMO-01", "INV-202612-PJ"},
		{"INV-T45-DEMO-02", "INV-202612-02"},
		{"INV-T45-DEMO-03", "INV-202612-03"},
		{"INV-T45-DEMO-04", "INV-202611-PJ"},
		{"INV-T45-DEMO-05", "INV-202611-02"},
		{"INV-T45-DEMO-06", "INV-202610-PJ"},
	}
	for _, pair := range invPairs {
		if err := t48RenameUniqueKey(tx, "t45_carbon_inventories", "inv_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	prjPairs := [][2]string{
		{"PRJ-T45-DEMO-01", "PRJ-ES-2026-01"},
		{"PRJ-T45-DEMO-02", "PRJ-ES-2026-02"},
		{"PRJ-T45-DEMO-03", "PRJ-ES-2026-03"},
		{"PRJ-T45-DEMO-04", "PRJ-ES-2026-04"},
		{"PRJ-T45-DEMO-05", "PRJ-ES-2026-05"},
	}
	for _, pair := range prjPairs {
		if err := t48RenameUniqueKey(tx, "t45_energy_saving_projects", "proj_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	// T45 安全培训/消防设施/电子围栏 SOS/工程数字化移交 清洗 T45-DEMO 编号
	trnPairs := [][2]string{
		{"TRN-T45-DEMO-01", "TRN-202612-01"},
		{"TRN-T45-DEMO-02", "TRN-202612-02"},
		{"TRN-T45-DEMO-03", "TRN-202612-03"},
		{"TRN-T45-DEMO-04", "TRN-202612-04"},
		{"TRN-T45-DEMO-05", "TRN-202612-05"},
	}
	for _, pair := range trnPairs {
		if err := t48RenameUniqueKey(tx, "t45_safety_trainings", "train_code", pair[0], pair[1]); err != nil {
			return err
		}
	}
	firePairs := [][2]string{
		{"FIRE-T45-DEMO-01", "FIRE-202612-01"},
		{"FIRE-T45-DEMO-02", "FIRE-202612-02"},
		{"FIRE-T45-DEMO-03", "FIRE-202612-03"},
		{"FIRE-T45-DEMO-04", "FIRE-202612-04"},
		{"FIRE-T45-DEMO-05", "FIRE-202612-05"},
		{"FIRE-T45-DEMO-06", "FIRE-202612-06"},
	}
	for _, pair := range firePairs {
		if err := t48RenameUniqueKey(tx, "t45_fire_facilities", "fac_code", pair[0], pair[1]); err != nil {
			return err
		}
	}
	sosPairs := [][2]string{
		{"SOS-T45-DEMO-01", "SOS-202612-01"},
		{"SOS-T45-DEMO-02", "SOS-202612-02"},
		{"SOS-T45-DEMO-03", "SOS-202612-03"},
		{"SOS-T45-DEMO-04", "SOS-202612-04"},
	}
	for _, pair := range sosPairs {
		if err := t48RenameUniqueKey(tx, "t45_fence_sos_events", "event_code", pair[0], pair[1]); err != nil {
			return err
		}
	}
	hoPairs := [][2]string{
		{"HO-T45-DEMO-01", "HO-202612-01"},
		{"HO-T45-DEMO-02", "HO-202612-02"},
		{"HO-T45-DEMO-03", "HO-202612-03"},
	}
	for _, pair := range hoPairs {
		if err := t48RenameUniqueKey(tx, "t45_digital_handovers", "handover_code", pair[0], pair[1]); err != nil {
			return err
		}
	}

	// 清洗 t45_carbon_inventories.factor_snapshot_json 中残留的历史 GRN-T45-DEMO-* 快照重复项
	if tx.Migrator().HasTable("t45_carbon_inventories") {
		var invs []struct {
			ID                 uint
			FactorSnapshotJson string
		}
		if err := tx.Table("t45_carbon_inventories").
			Select("id, factor_snapshot_json").
			Where("factor_snapshot_json LIKE ?", "%T45-DEMO%").
			Scan(&invs).Error; err != nil {
			return err
		}
		for _, inv := range invs {
			var snap map[string]any
			if err := json.Unmarshal([]byte(inv.FactorSnapshotJson), &snap); err != nil {
				continue
			}
			if raw, ok := snap["greenLedgers"].([]any); ok {
				cleaned := make([]any, 0, len(raw))
				seen := map[string]bool{}
				for _, item := range raw {
					m, ok := item.(map[string]any)
					if !ok {
						cleaned = append(cleaned, item)
						continue
					}
					code, _ := m["ledgerCode"].(string)
					if strings.Contains(code, "T45-DEMO") {
						continue
					}
					if code != "" && seen[code] {
						continue
					}
					seen[code] = true
					cleaned = append(cleaned, m)
				}
				snap["greenLedgers"] = cleaned
			}
			if b, err := json.Marshal(snap); err == nil {
				if err := tx.Table("t45_carbon_inventories").
					Where("id = ?", inv.ID).
					Update("factor_snapshot_json", string(b)).Error; err != nil {
					return err
				}
			}
		}
	}

	// 校准存量 t48_reclaimed_supply_logs 中违背水量守恒（产水 > 同期处理量或回用率 > 100%）的历史演示行
	if tx.Migrator().HasTable("t48_reclaimed_supply_logs") {
		var logRow struct {
			ID               uint
			WwtpTreatedWanM3 float64
			ProducedWanM3    float64
			SuppliedWanM3    float64
			SelfUsedWanM3    float64
			UnitPriceYuan    float64
		}
		err := tx.Table("t48_reclaimed_supply_logs").
			Select("id, wwtp_treated_wan_m3, produced_wan_m3, supplied_wan_m3, self_used_wan_m3, unit_price_yuan").
			Where("log_code = ? AND (produced_wan_m3 > wwtp_treated_wan_m3 OR reuse_rate_pct > 100)", "RL-202612-HQ").
			Limit(1).Scan(&logRow).Error
		if err == nil && logRow.ID > 0 && logRow.WwtpTreatedWanM3 > 0 {
			prod := math.Round(math.Min(38.0, logRow.WwtpTreatedWanM3*0.50)*100) / 100
			sup := math.Round(prod*0.75*100) / 100
			self := math.Round(prod*0.16*100) / 100
			reusePct := math.Round((sup+self)/logRow.WwtpTreatedWanM3*10000) / 100
			rev := math.Round(sup*logRow.UnitPriceYuan*100) / 100
			saved := math.Round((sup*4.10+self*4.10-rev)*100) / 100
			if saved < 0 {
				saved = 0
			}
			if err := tx.Table("t48_reclaimed_supply_logs").
				Where("id = ?", logRow.ID).
				Updates(map[string]any{
					"produced_wan_m3":       prod,
					"supplied_wan_m3":       sup,
					"self_used_wan_m3":      self,
					"reuse_rate_pct":        reusePct,
					"revenue_wan":           rev,
					"fresh_water_saved_wan": saved,
				}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
