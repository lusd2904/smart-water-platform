package handler

import (
	"math"
	"strings"
	"testing"
	"time"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t48TestDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestT48SettleFeePrecisionAndClamp(t *testing.T) {
	cases := []struct {
		vol, price, factor, pen, want float64
	}{
		{100, 2.0, 1.0, 50000, 195.0},
		{300, 1.85, 1.02, 0, 566.1},
		{200, 1.85, 1.0, 8000, 369.2},
		{125, 1.85, 0.98, 5000, 226.13},
		{5, 1.0, 1.0, 90000, 0},
	}
	for _, tc := range cases {
		if got := t41SettleFee(tc.vol, tc.price, tc.factor, tc.pen); math.Abs(got-tc.want) > 0.001 {
			t.Fatalf("t41SettleFee(%v,%v,%v,%v) = %v, want %v", tc.vol, tc.price, tc.factor, tc.pen, got, tc.want)
		}
	}
}

func TestT48PolishCleanEmptyGuard(t *testing.T) {
	// 1. nil db
	if err := PolishT48BizCleanData(nil); err != nil {
		t.Fatalf("nil db 应返回 nil，实际 %v", err)
	}
	// 2. 完全空库（无 plants 表）
	empty := t48TestDB(t, "t48_empty")
	if err := PolishT48BizCleanData(empty); err != nil {
		t.Fatalf("完全空库应返回 nil，实际 %v", err)
	}
	if empty.Migrator().HasTable(&model.Plant{}) || empty.Migrator().HasTable(&T41FinanceSettlement{}) {
		t.Fatal("完全空库不应建表")
	}
	// 3. 有 plants 表但 0 行
	zero := t48TestDB(t, "t48_zero")
	if err := zero.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT48BizCleanData(zero); err != nil {
		t.Fatalf("0 厂站库应返回 nil，实际 %v", err)
	}
	if zero.Migrator().HasTable(&T41FinanceSettlement{}) || zero.Migrator().HasTable(&T41HsePermit{}) {
		t.Fatal("0 厂站库不应建业务表")
	}
}

func TestT48PolishCleanDirtyDatabaseAndIdempotent(t *testing.T) {
	db := t48TestDB(t, "t48_dirty")
	if err := db.AutoMigrate(
		&model.Plant{},
		&model.MetricDef{},
		&WwtpPermitLimit{},
		&T45EnvPermit{},
		&T45EnvOnlineMark{},
		&T45EnvExecReport{},
		&T45EnvInspection{},
		&T45GreenEnergyLedger{},
		&T45CarbonInventory{},
		&T45EnergySavingProject{},
		&T41FinanceSettlement{},
		&T41FinancePowerBill{},
		&T41HseWorkerCert{},
		&T41HsePermit{},
		&T41HseGasLog{},
		&T41OpsHandover{},
		&T41OpsProcessAdjust{},
		&T41OpsEnvReport{},
		&T41LimsSample{},
		&T41LimsWorksheet{},
		&T41LimsCompare{},
		&T41LimsHazwaste{},
		&T42HotlineTicket{},
	); err != nil {
		t.Fatal(err)
	}

	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "平江水质净化厂", ShortName: "平江厂", Capacity: 12, Standard: "苏州特别排放限值"},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "阳澄水质净化厂", ShortName: "阳澄厂", Capacity: 8, Standard: "苏州特别排放限值"},
		{Base: model.Base{ID: 3}, OrgID: 4, Name: "虎丘净水厂", ShortName: "虎丘厂", Capacity: 5, Standard: "一级A"},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	month := "2026-12"
	gasAt := now.Add(-100 * time.Minute)
	suspAt := now.Add(-90 * time.Minute)

	// 1. 结算单位错 + 产能倒挂 + STL-T41-*
	db.Create(&[]T41FinanceSettlement{
		{SettleCode: "STL-T41-202612-1", PlantID: 1, PeriodMonth: month, VolumeWanT: 165, BasePriceYuan: 1.85, QualityFactor: 1.02, PenaltyYuan: 0, TotalFeeWan: 311.36, Creator: "业财核算", Confirmer: "财务复核"},
		{SettleCode: "STL-T41-202612-2", PlantID: 2, PeriodMonth: month, VolumeWanT: 200, BasePriceYuan: 1.85, QualityFactor: 1.00, PenaltyYuan: 0.8, TotalFeeWan: 369.2, Creator: "业财核算", Confirmer: "财务复核"},
		{SettleCode: "STL-T41-202612-3", PlantID: 3, PeriodMonth: month, VolumeWanT: 235, BasePriceYuan: 1.85, QualityFactor: 0.98, PenaltyYuan: 1.6, TotalFeeWan: 424.46, Creator: "业财核算", Confirmer: "财务复核"},
		// 同时制造一条重复的旧行验证唯一键去重
	})

	// 2. 三厂复制粘贴电费 540,000 kWh
	for i := 1; i <= 3; i++ {
		db.Create(&T41FinancePowerBill{
			PlantID: uint(i), PeriodMonth: month,
			PeakKwh: 185000, FlatKwh: 210000, ValleyKwh: 145000, TotalKwh: 540000,
			PeakFeeYuan: 199800, FlatFeeYuan: 151200, ValleyFeeYuan: 55100, TotalFeeYuan: 406100,
			WaterVolumeWanT: 165 + float64(i-1)*35, Status: "checked",
		})
	}

	// 3. 排污限值错标 + 冬季氨氮 15 + 待许可证核对 + t45_env_permits 不一致
	db.Create(&[]WwtpPermitLimit{
		{PlantID: 1, Factor: "nh3", DailyLimit: 1.5, InstantLimit: 10, WinterLimit: 15, WinterTempC: 12, Source: "待许可证核对"},
		{PlantID: 3, Factor: "cod", DailyLimit: 30, InstantLimit: 75, Source: "待许可证核对"},
		{PlantID: 3, Factor: "nh3", DailyLimit: 1.5, InstantLimit: 10, WinterLimit: 15, WinterTempC: 12, Source: "待许可证核对"},
		{PlantID: 3, Factor: "tn", DailyLimit: 10, InstantLimit: 20, Source: "待许可证核对"},
		{PlantID: 3, Factor: "tp", DailyLimit: 0.3, InstantLimit: 1, Source: "待许可证核对"},
		{PlantID: 3, Factor: "bod5", DailyLimit: 10, Source: "待许可证核对"},
	})
	db.Create(&[]T45EnvPermit{
		{PermitNo: "91320500MA1T45D001", PlantID: 1, StandardName: "GB 18918-2002 一级A", CodDailyLimit: 30, CodInstantLimit: 75, Nh3DailyLimit: 1.5, Nh3InstantLimit: 10, TnDailyLimit: 10, TpDailyLimit: 0.3},
		{PermitNo: "91320500MA1T45D003", PlantID: 3, StandardName: "GB 18918-2002 一级A + 苏州特别排放限值", CodDailyLimit: 30, CodInstantLimit: 40, Nh3DailyLimit: 1.5, Nh3InstantLimit: 3.0, TnDailyLimit: 10, TpDailyLimit: 0.3},
	})

	// 4. metric_defs 漏损率旧限值 12
	db.Create(&model.MetricDef{Code: "leak_rate_rbl", Name: "漏损率", Unit: "%", Category: "供水", Agg: "avg", Synonyms: "旧限值12", Limit: 12})

	// 5. HSE 未批先干 + 演示人名 + T41-DEMO-*
	db.Create(&T41HseWorkerCert{PlantID: 1, PersonName: "演示监护人", CertType: "监护作业", CertNo: "T41-CERT-VALID", ExpireAt: now.AddDate(1, 0, 0), Status: "valid"})
	db.Create(&[]T41HsePermit{
		{Code: "T41-DEMO-CS-OK", PlantID: 1, PermitType: "confined_space", Title: "集水井清淤", Applicant: "演示申请人", Guardian: "演示监护人", Status: "working", LastGasAt: &now, LastGasPass: true},
		{Code: "T41-DEMO-CS-SUSPEND", PlantID: 1, PermitType: "confined_space", Title: "生物池检修", Applicant: "演示申请人", Guardian: "演示监护人", Status: "suspended", LastGasAt: &gasAt, LastGasPass: true, SuspendedAt: &suspAt},
	})
	db.Create(&T41HseGasLog{PermitID: 1, Phase: "periodic", Tester: "演示检测员", Remark: "T41-DEMO-GAS-T41-DEMO-CS-OK", MeasuredAt: now, Passed: true})
	db.Create(&T41OpsHandover{PlantID: 1, ShiftDate: "2026-12-20", ShiftName: "早班", HandoverFrom: "演示早班长", HandoverTo: "演示中班长", KeyEvents: "T41-DEMO-HANDOVER-NOW 待确认", Status: "pending"})
	db.Create(&T41OpsProcessAdjust{PlantID: 1, UnitName: "好氧池", ParamName: "溶解氧", Reason: "T41-DEMO 溶解氧偏低", Operator: "演示工艺员", Status: "tracking"})
	db.Create(&T41OpsEnvReport{PlantID: 1, ReportCode: "T41-ENV-DEMO-001", Reporter: "演示环保员", Status: "reported"})

	// 6. LIMS / CIS / ENV / CARBON 旧 DEMO 码（含一条目标编码已存在的冲突场景验证幂等删除）
	db.Create(&T41LimsSample{Barcode: "T41-DEMO-1", PlantID: 1})
	db.Create(&T41LimsWorksheet{SampleID: 1, PlantID: 1, ItemCode: "T41-DEMO-ITEM-1"})
	db.Create(&T41LimsCompare{PlantID: 1, InstrumentName: "T41-DEMO-CMP-1"})
	db.Create(&T41LimsHazwaste{PlantID: 1, BatchNo: "T41-DEMO-HW49-1"})
	db.Create(&T42HotlineTicket{TicketCode: "T42-RX-002", PlantID: 1, WorkOrderCode: "WO-DEMO-9602"})
	db.Create(&T45EnvOnlineMark{MarkCode: "MRK-T45-DEMO-01", PlantID: 1})
	db.Create(&T45EnvExecReport{ReportCode: "RPT-T45-DEMO-01", PlantID: 1})
	db.Create(&T45EnvExecReport{ReportCode: "RPT-202611-PJ", PlantID: 1}) // 冲突行：应保留新号并删掉旧 DEMO 行
	db.Create(&T45EnvInspection{InspectCode: "INS-T45-DEMO-01", PlantID: 1})
	db.Create(&T45GreenEnergyLedger{LedgerCode: "GRN-T45-DEMO-01", PlantID: 1})
	db.Create(&T45CarbonInventory{InvCode: "INV-T45-DEMO-04", PlantID: 1})
	db.Create(&T45EnergySavingProject{ProjCode: "PRJ-T45-DEMO-01", PlantID: 1})

	// 首次运行纠偏清洗
	if err := PolishT48BizCleanData(db); err != nil {
		t.Fatalf("首次清洗失败: %v", err)
	}

	// 验证 1：结算产能贴合且编号/金额正确
	var s1, s3 T41FinanceSettlement
	if err := db.Where("settle_code = ?", "JS-202612-P01").First(&s1).Error; err != nil {
		t.Fatalf("缺少清洗后的 JS-202612-P01: %v", err)
	}
	if s1.VolumeWanT < 280 || s1.VolumeWanT > 330 {
		t.Fatalf("12万厂月水量异常: %v", s1.VolumeWanT)
	}
	if err := db.Where("settle_code = ?", "JS-202612-P03").First(&s3).Error; err != nil {
		t.Fatalf("缺少清洗后的 JS-202612-P03: %v", err)
	}
	if s3.VolumeWanT < 110 || s3.VolumeWanT > 140 {
		t.Fatalf("5万厂月水量仍倒挂: %v", s3.VolumeWanT)
	}
	if want := t41SettleFee(s3.VolumeWanT, s3.BasePriceYuan, s3.QualityFactor, s3.PenaltyYuan); math.Abs(s3.TotalFeeWan-want) > 0.01 {
		t.Fatalf("结算金额未按修复公式重算: got %v want %v", s3.TotalFeeWan, want)
	}

	// 验证 2：电费不再三厂相同
	var bills []T41FinancePowerBill
	db.Order("plant_id ASC").Find(&bills)
	if len(bills) != 3 || bills[0].TotalKwh == bills[1].TotalKwh || bills[1].TotalKwh == bills[2].TotalKwh {
		t.Fatalf("电费未按厂站规模 differentiated: %+v", bills)
	}
	if bills[0].TotalKwh <= bills[2].TotalKwh {
		t.Fatalf("12万厂总电量应大于 5万厂: %+v vs %+v", bills[0], bills[2])
	}

	// 验证 3：wwtp_permit_limits 与 t45_env_permits 一本账对齐且无 15 / 无 待许可证核对
	var lims []WwtpPermitLimit
	db.Find(&lims)
	for _, l := range lims {
		if strings.Contains(l.Source, "待许可证核对") {
			t.Fatalf("仍残留待许可证核对: %+v", l)
		}
		if l.Factor == "nh3" && l.WinterLimit == 15 {
			t.Fatalf("冬季氨氮仍为 15: %+v", l)
		}
	}
	var pjNh3, hqCod, hqNh3 WwtpPermitLimit
	db.Where("plant_id = ? AND factor = ?", 1, "nh3").First(&pjNh3)
	db.Where("plant_id = ? AND factor = ?", 3, "cod").First(&hqCod)
	db.Where("plant_id = ? AND factor = ?", 3, "nh3").First(&hqNh3)
	if pjNh3.DailyLimit != 1.5 || pjNh3.InstantLimit != 3.0 || pjNh3.WinterLimit != 3.0 {
		t.Fatalf("平江特标氨氮限值不符: %+v", pjNh3)
	}
	if hqCod.DailyLimit != 50 || hqCod.InstantLimit != 75 || hqNh3.DailyLimit != 5 || hqNh3.WinterLimit != 8 {
		t.Fatalf("虎丘一级A限值不符: cod=%+v nh3=%+v", hqCod, hqNh3)
	}
	var p3 T45EnvPermit
	db.Where("plant_id = ?", 3).First(&p3)
	if p3.CodDailyLimit != hqCod.DailyLimit || p3.CodInstantLimit != hqCod.InstantLimit || p3.Nh3DailyLimit != hqNh3.DailyLimit {
		t.Fatalf("t45_env_permits 与 wwtp_permit_limits 不一致: %+v vs cod=%+v nh3=%+v", p3, hqCod, hqNh3)
	}

	// 验证 4：漏损率限值已更新为 9
	var def model.MetricDef
	db.Where("code = ?", "leak_rate_rbl").First(&def)
	if def.Limit != 9 {
		t.Fatalf("leak_rate_rbl 应已升级为 9，实际 %v", def.Limit)
	}

	// 验证 5：HSE 未批先干已补齐审批人/审批时间且无演示字样
	var hseRows []T41HsePermit
	db.Find(&hseRows)
	for _, r := range hseRows {
		if strings.Contains(r.Code, "DEMO") || strings.Contains(r.Applicant, "演示") || strings.Contains(r.Guardian, "演示") {
			t.Fatalf("HSE 票据仍残留 DEMO/演示: %+v", r)
		}
		if r.ApprovedBy == "" || r.ApprovedAt == nil || r.ApprovedBy == r.Applicant {
			t.Fatalf("HSE 作业票仍未批先干: %+v", r)
		}
	}

	// 验证 6：全表 DEMO 编码已清零且冲突行已幂等去重
	var rptCnt, demoCnt int64
	db.Model(&T45EnvExecReport{}).Count(&rptCnt)
	if rptCnt != 1 {
		t.Fatalf("冲突的旧 DEMO 报告应已删除，剩余应为 1，实际 %d", rptCnt)
	}
	db.Model(&T45EnvExecReport{}).Where("report_code LIKE ?", "%DEMO%").Count(&demoCnt)
	db.Model(&T45EnvOnlineMark{}).Where("mark_code LIKE ?", "%DEMO%").Count(&rptCnt)
	if demoCnt != 0 || rptCnt != 0 {
		t.Fatalf("排污表仍残留 DEMO: rpt=%d mark=%d", demoCnt, rptCnt)
	}
	var ticket T42HotlineTicket
	db.Where("ticket_code = ?", "T42-RX-002").First(&ticket)
	if ticket.WorkOrderCode != "WO-CS-9602" {
		t.Fatalf("热线工单未清洗: %+v", ticket)
	}

	// 二次重复运行：必须完全幂等且不报错、不增行
	if err := PolishT48BizCleanData(db); err != nil {
		t.Fatalf("二次重复清洗失败: %v", err)
	}
	var cntAfter int64
	db.Model(&T41FinanceSettlement{}).Count(&cntAfter)
	if cntAfter != 3 {
		t.Fatalf("二次清洗改变了结算单行数: %d", cntAfter)
	}
	var s3After T41FinanceSettlement
	db.Where("settle_code = ?", "JS-202612-P03").First(&s3After)
	if s3After.TotalFeeWan != s3.TotalFeeWan || s3After.VolumeWanT != s3.VolumeWanT {
		t.Fatalf("二次清洗改变了结算金额: %+v -> %+v", s3, s3After)
	}
}
