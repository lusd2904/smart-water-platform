package groupgov

import (
	"time"

	"gorm.io/gorm"
)

// PolishDemoData 为每张领域表独立补齐 3~4 条演示记录；没有真实厂站时保持空库。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plantIDs []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&plantIDs).Error; err != nil {
		return err
	}
	if len(plantIDs) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	pid := func(i int) uint { return plantIDs[i%len(plantIDs)] }
	now := time.Now()
	seed := func(model any, rows any) error {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		return db.Create(rows).Error
	}
	if err := seed(&TreasuryAccount{}, []TreasuryAccount{
		{PlantID: pid(0), LegalEntity: "东江水务集团有限公司", BankName: "中国建设银行东江支行", AccountMasked: "6222 **** **** 1024", Balance: 1200000, MinimumReserve: 300000, PoolCode: "集团资金池A", Enabled: true},
		{PlantID: pid(1), LegalEntity: "东江南部水厂有限公司", BankName: "中国银行南部支行", AccountMasked: "6217 **** **** 2188", Balance: 860000, MinimumReserve: 240000, PoolCode: "集团资金池A", Enabled: true},
		{PlantID: pid(2), LegalEntity: "东江污水处理有限公司", BankName: "招商银行滨江支行", AccountMasked: "6225 **** **** 7601", Balance: 510000, MinimumReserve: 180000, PoolCode: "环保专项池", Enabled: true},
	}); err != nil {
		return err
	}
	if err := seed(&PaymentOrder{}, []PaymentOrder{
		{PlantID: pid(0), OrderNo: "PAY-DEMO-001", IdempotencyKey: "IDEM-DEMO-001", ContractNo: "HT-2026-001", PayeeName: "华东建设集团", PayeeAccount: "6222000000001024", Amount: 128000, BudgetAvailable: 300000, Maker: "张财务", Approver: "李总监", Status: "approved"},
		{PlantID: pid(1), OrderNo: "PAY-DEMO-002", IdempotencyKey: "IDEM-DEMO-002", ContractNo: "HT-2026-017", PayeeName: "南方机电安装", PayeeAccount: "6217000000002188", Amount: 76000, BudgetAvailable: 120000, Maker: "周会计", Approver: "陈经理", Status: "pending"},
		{PlantID: pid(2), OrderNo: "PAY-DEMO-003", IdempotencyKey: "IDEM-DEMO-003", ContractNo: "HT-2026-023", PayeeName: "清源环保科技", PayeeAccount: "6225000000007601", Amount: 96000, BudgetAvailable: 96000, Maker: "王出纳", Approver: "赵总工", Status: "rejected"},
	}); err != nil {
		return err
	}
	if err := seed(&SiteWBS{}, []SiteWBS{
		{PlantID: pid(0), WBSCode: "WBS-01", Name: "取水泵房主体", BIMElementID: "BIM-PUMP-01", PlannedProgress: 68, ActualProgress: 61, Critical: true, StartDate: "2026-04-01", EndDate: "2026-09-30"},
		{PlantID: pid(1), WBSCode: "WBS-02", Name: "沉淀池及加药间", BIMElementID: "BIM-SED-02", PlannedProgress: 45, ActualProgress: 48, Critical: false, StartDate: "2026-05-10", EndDate: "2026-10-20"},
		{PlantID: pid(2), WBSCode: "WBS-03", Name: "污泥脱水车间", BIMElementID: "BIM-SLUDGE-03", PlannedProgress: 82, ActualProgress: 76, Critical: true, StartDate: "2026-02-15", EndDate: "2026-08-31"},
	}); err != nil {
		return err
	}
	if err := seed(&SiteWorker{}, []SiteWorker{
		{PlantID: pid(0), WorkerNo: "WORKER-001", Name: "陈建国", IDMasked: "320***********1234", Verified: true, TrainingLevel: 3, AttendanceDays: 18, EntryAllowed: true},
		{PlantID: pid(1), WorkerNo: "WORKER-002", Name: "王海峰", IDMasked: "330***********6789", Verified: true, TrainingLevel: 2, AttendanceDays: 11, EntryAllowed: false},
		{PlantID: pid(2), WorkerNo: "WORKER-003", Name: "刘晓梅", IDMasked: "440***********2468", Verified: false, TrainingLevel: 3, AttendanceDays: 7, EntryAllowed: false},
	}); err != nil {
		return err
	}
	if err := seed(&ChemLot{}, []ChemLot{
		{PlantID: pid(0), LotNo: "CHEM-001", Name: "次氯酸钠", CASNo: "7681-52-9", UNNo: "1791", SDSExpiresAt: now.AddDate(1, 0, 0), HazardLevel: "一般危化品", ZoneCode: "OX-01", Quantity: 500, SDSFile: "SDS-CHEM-001.pdf", OneBookIssued: true, OneLabelIssued: true},
		{PlantID: pid(1), LotNo: "CHEM-002", Name: "浓硫酸", CASNo: "7664-93-9", UNNo: "1830", SDSExpiresAt: now.AddDate(0, 8, 0), HazardLevel: "易制毒化学品", PoliceFilingNo: "公安备字-2026-002", ZoneCode: "ACID-01", Quantity: 320, SDSFile: "SDS-CHEM-002.pdf", OneBookIssued: true, OneLabelIssued: true},
		{PlantID: pid(2), LotNo: "CHEM-003", Name: "氰化钠（化验用）", CASNo: "143-33-9", UNNo: "1689", SDSExpiresAt: now.AddDate(0, 5, 0), HazardLevel: "剧毒化学品", PoliceFilingNo: "公安备字-2026-003", ZoneCode: "TOX-01", Quantity: 86, SDSFile: "SDS-CHEM-003.pdf", OneBookIssued: true, OneLabelIssued: true},
	}); err != nil {
		return err
	}
	if err := seed(&ChemTxn{}, []ChemTxn{
		{PlantID: pid(0), LotNo: "CHEM-001", TxnType: "inbound", Quantity: 200, ZoneCode: "OX-01", OperatorOne: "李仓管", OperatorTwo: "周安全", Note: "到货验收，SDS 有效"},
		{PlantID: pid(1), LotNo: "CHEM-002", TxnType: "outbound", Quantity: 20, ZoneCode: "ACID-01", OperatorOne: "赵班长", OperatorTwo: "钱监护", Note: "污泥脱水加药"},
		{PlantID: pid(2), LotNo: "CHEM-003", TxnType: "outbound", Quantity: 5, ZoneCode: "TOX-01", OperatorOne: "孙领料", OperatorTwo: "吴复核", Note: "双人双签领用"},
	}); err != nil {
		return err
	}
	if err := seed(&ChemCompatibility{}, []ChemCompatibility{
		{PlantID: pid(0), ZoneCode: "OX-01", CASNoA: "7681-52-9", CASNoB: "7778-54-3", Compatible: true, Basis: "氧化剂专用储区同类兼容"},
		{PlantID: pid(1), ZoneCode: "ACID-01", CASNoA: "7664-93-9", CASNoB: "7697-37-2", Compatible: false, Basis: "酸类与硝酸禁忌混存"},
		{PlantID: pid(2), ZoneCode: "TOX-01", CASNoA: "143-33-9", CASNoB: "7664-93-9", Compatible: false, Basis: "氰化物严禁与酸类混存"},
	}); err != nil {
		return err
	}
	if err := seed(&XCMatrix{}, []XCMatrix{
		{PlantID: pid(0), Platform: "银河麒麟 V10", Database: "达梦 DM8", Version: "验收批次一", Status: "testing"},
		{PlantID: pid(1), Platform: "统信 UOS 20", Database: "人大金仓 KingbaseES", Version: "V008R006", Status: "passed", ReportFile: "XC-REPORT-002.pdf", ReportSigned: true, AcceptanceNote: "已完成兼容性回归"},
		{PlantID: pid(2), Platform: "麒麟 V10", Database: "OceanBase", Version: "4.2.1", Status: "blocked", AcceptanceNote: "驱动存在已知缺陷"},
	}); err != nil {
		return err
	}
	return seed(&ComplianceCheck{}, []ComplianceCheck{
		{PlantID: pid(0), Framework: "GB/T 22239", ControlCode: "三级-访问控制", ControlName: "身份鉴别与访问控制", GapLevel: "medium", BlockRelease: true, Status: "open", Owner: "安全管理员", DueDate: "2026-12-31", Remediation: "补齐多因素认证策略"},
		{PlantID: pid(1), Framework: "GB/T 22239", ControlCode: "三级-安全审计", ControlName: "日志留存与审计", GapLevel: "low", BlockRelease: false, Status: "整改中", Owner: "运维负责人", DueDate: "2027-01-15", Remediation: "扩容集中日志存储"},
		{PlantID: pid(2), Framework: "GM/T 0054", ControlCode: "商密-密码应用", ControlName: "密码设备密钥轮换", GapLevel: "high", BlockRelease: true, Status: "closed", Owner: "密码管理员", DueDate: "2026-11-30", Remediation: "已完成密钥轮换并留证"},
	})
}
