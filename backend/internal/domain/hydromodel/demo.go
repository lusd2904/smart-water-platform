package hydromodel

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

func ptr[T any](value T) *T { return &value }
func timePtr() *time.Time   { value := time.Now(); return &value }

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plantIDs []uint
	if err := db.Table("plants").Select("id").Order("id asc").Limit(4).Scan(&plantIDs).Error; err != nil {
		return err
	}
	if len(plantIDs) == 0 {
		return nil
	}
	plant := func(i int) uint { return plantIDs[i%len(plantIDs)] }
	seed := func(model any, rows any, label string) error {
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		if err := db.Create(rows).Error; err != nil {
			return fmt.Errorf("写入%s演示数据: %w", label, err)
		}
		return nil
	}
	three := []ThreeLineRun{
		{PlantID: plant(0), Name: "上游流域强降雨融合预报", RadarCoverage: .97, RainGaugeOnline: .96, HydroQC: .98, Threshold: .8, RainMM: 62, RunoffCoefficient: .62, RunoffMM: 37.2, Status: "ready"},
		{PlantID: plant(1), Name: "东片区短临滚动预报", RadarCoverage: .54, RainGaugeOnline: .91, HydroQC: .82, Threshold: .8, RainMM: 28, RunoffCoefficient: .48, RunoffMM: 10, Status: "degraded"},
		{PlantID: plant(2), Name: "西河支流夜间预报", RadarCoverage: .91, RainGaugeOnline: .88, HydroQC: .93, Threshold: .75, RainMM: 41, RunoffCoefficient: .55, RunoffMM: 20, Status: "ready", Published: true},
	}
	if err := seed(&ThreeLineRun{}, &three, "三道防线"); err != nil {
		return err
	}
	xaj := []XAJScenario{
		{PlantID: plant(0), Name: "青溪流域常遇洪水", AreaKM2: 18.4, InitialRainMM: 74, EvapMM: 3, StorageMM: 16, RunoffCoefficient: .58, PeakM3S: 39.14, VolumeM3: 587088, InundationKM2: .59, Population: 236, Reviewed: true, ReviewedBy: "县级水文专家组"},
		{PlantID: plant(1), Name: "石桥水库溃坝情景", AreaKM2: 9.8, InitialRainMM: 110, EvapMM: 2, StorageMM: 10, RunoffCoefficient: .72, PeakM3S: 35.28, VolumeM3: 689472, InundationKM2: 1.12, Population: 418},
		{PlantID: plant(2), Name: "南岭极端降雨情景", AreaKM2: 31, InitialRainMM: 136, EvapMM: 4, StorageMM: 22, RunoffCoefficient: .66, PeakM3S: 156.86, VolumeM3: 2246640, InundationKM2: 2.24, Population: 912, Reviewed: true, ReviewedBy: "防汛会商组", EvacuationBasis: true},
	}
	if err := seed(&XAJScenario{}, &xaj, "新安江场景"); err != nil {
		return err
	}
	quotas := []WaterQuota{
		{PlantID: plant(0), Name: "青溪灌区用水户甲", QuotaM3: 18000, BalanceM3: 12300, MeterValid: true, MeterM3: ptr(5700.0)},
		{PlantID: plant(0), Name: "青溪灌区用水户乙", QuotaM3: 16000, BalanceM3: 11000, MeterValid: true, MeterM3: ptr(5000.0)},
		{PlantID: plant(0), Name: "青溪镇公共供水", QuotaM3: 22000, BalanceM3: 20500},
		{PlantID: plant(1), Name: "石桥灌区用水户甲", QuotaM3: 28000, BalanceM3: 19100, MeterValid: true, MeterM3: ptr(8900.0)},
		{PlantID: plant(1), Name: "石桥灌区用水户乙", QuotaM3: 20000, BalanceM3: 17400},
		{PlantID: plant(1), Name: "石桥县公共供水", QuotaM3: 42000, BalanceM3: 28100, MeterValid: true, MeterM3: ptr(13900.0)},
		{PlantID: plant(2), Name: "南岭工业园用水户甲", QuotaM3: 25000, BalanceM3: 18000, MeterValid: true, MeterM3: ptr(7000.0)},
		{PlantID: plant(2), Name: "南岭工业园用水户乙", QuotaM3: 23000, BalanceM3: 20100},
		{PlantID: plant(2), Name: "南岭乡镇公共供水", QuotaM3: 35000, BalanceM3: 29000},
	}
	if err := seed(&WaterQuota{}, &quotas, "水资源额度"); err != nil {
		return err
	}
	var savedQuotas []WaterQuota
	if err := db.Order("id asc").Find(&savedQuotas).Error; err != nil {
		return err
	}
	if len(savedQuotas) >= 9 {
		q := func(i int) WaterQuota { return savedQuotas[i] }
		taxes := []WaterTaxAssessment{{PlantID: q(0).PlantID, QuotaID: q(0).ID, MeterM3: 5700, TaxRate: .12, TaxAmount: 684, Status: "assessed"}, {PlantID: q(3).PlantID, QuotaID: q(3).ID, MeterM3: 8900, TaxRate: .1, TaxAmount: 890, Status: "review"}, {PlantID: q(6).PlantID, QuotaID: q(6).ID, MeterM3: 7000, TaxRate: .1, TaxAmount: 700, Status: "meter_pending"}}
		if err := seed(&WaterTaxAssessment{}, &taxes, "水资源税"); err != nil {
			return err
		}
		trades := []WaterTrade{{PlantID: q(0).PlantID, FromQuotaID: q(0).ID, ToQuotaID: q(1).ID, VolumeM3: 800, Approved: true, Status: "completed"}, {PlantID: q(3).PlantID, FromQuotaID: q(3).ID, ToQuotaID: q(4).ID, VolumeM3: 500, Status: "pending"}, {PlantID: q(6).PlantID, FromQuotaID: q(6).ID, ToQuotaID: q(7).ID, VolumeM3: 1200, Status: "rejected"}}
		if err := seed(&WaterTrade{}, &trades, "水权交易"); err != nil {
			return err
		}
	}
	hazards := []TermiteHazard{{PlantID: plant(0), DamSection: "主坝0+120坝段", AntTrail: "坝坡发现新鲜蚁路，需安排药物灌巢", RiskLevel: "high", Owner: "周巡查", Dispatched: true}, {PlantID: plant(1), DamSection: "副坝2+060坝段", AntTrail: "蚁路干燥，局部有泥被", RiskLevel: "medium", Owner: "陈工"}, {PlantID: plant(2), DamSection: "溢洪道右岸", AntTrail: "暂未发现活动蚁路，列入季度复核", RiskLevel: "low", Owner: "李管理员", Rechecked: true, Closed: true}}
	if err := seed(&TermiteHazard{}, &hazards, "白蚁巡查"); err != nil {
		return err
	}
	areas := []RuralServiceArea{{PlantID: plant(0), County: "青溪县", Name: "青溪镇供水统管片区", Assets: "水源井、加压泵站、消毒设备、村级管网"}, {PlantID: plant(1), County: "石桥县", Name: "石桥灌区农村供水片区", Assets: "取水泵站、蓄水池、主管网"}, {PlantID: plant(2), County: "南岭县", Name: "南岭山区供水服务区", Assets: "山泉取水口、净化设施、入户管线"}}
	if err := seed(&RuralServiceArea{}, &areas, "县域供水服务区"); err != nil {
		return err
	}
	var savedAreas []RuralServiceArea
	if err := db.Order("id asc").Find(&savedAreas).Error; err != nil {
		return err
	}
	if len(savedAreas) > 0 {
		area := func(i int) RuralServiceArea { return savedAreas[i%len(savedAreas)] }
		outages := []RuralOutageCase{{PlantID: area(0).PlantID, AreaID: area(0).ID, Status: "open"}, {PlantID: area(1).PlantID, AreaID: area(1).ID, Status: "restoring"}, {PlantID: area(2).PlantID, AreaID: area(2).ID, Status: "closed", RestoredAt: timePtr(), WaterQualityOK: true}}
		if err := seed(&RuralOutageCase{}, &outages, "停水事件"); err != nil {
			return err
		}
	}
	reuse := []ReuseBatch{{PlantID: plant(0), Name: "青溪镇农田灌溉回用批次", EffluentTest: "出水检测合格：COD 28mg/L", UseLimitOK: true, ReceiverSigned: true, Status: "closed"}, {PlantID: plant(1), Name: "石桥村绿化回用批次", EffluentTest: "检测报告待补", Status: "testing"}, {PlantID: plant(2), Name: "南岭合作社回用批次", EffluentTest: "氨氮、总磷检测合格", UseLimitOK: true, Status: "awaiting_receipt"}}
	if err := seed(&ReuseBatch{}, &reuse, "农污资源化批次"); err != nil {
		return err
	}
	return nil
}
