package groupgov

import (
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// Models in this package deliberately use portable column types for MySQL and SQLite.
type TreasuryAccount struct {
	model.Base
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	LegalEntity    string  `gorm:"column:legal_entity;size:120" json:"legalEntity"`
	BankName       string  `gorm:"column:bank_name;size:120" json:"bankName"`
	AccountNo      string  `gorm:"column:account_no;size:80" json:"-"`
	AccountMasked  string  `gorm:"column:account_masked;size:80" json:"accountMasked"`
	Balance        float64 `gorm:"column:balance" json:"balance"`
	MinimumReserve float64 `gorm:"column:minimum_reserve" json:"minimumReserve"`
	PoolCode       string  `gorm:"column:pool_code;size:64;index" json:"poolCode"`
	Enabled        bool    `gorm:"column:enabled" json:"enabled"`
}

func (TreasuryAccount) TableName() string { return "t60_grp_treasury_accounts" }

type PaymentOrder struct {
	model.Base
	PlantID         uint    `gorm:"column:plant_id;index;uniqueIndex:idx_grp_payment_order_plant;uniqueIndex:idx_grp_payment_idem_plant" json:"plantId"`
	OrderNo         string  `gorm:"column:order_no;size:64;uniqueIndex:idx_grp_payment_order_plant" json:"orderNo"`
	IdempotencyKey  string  `gorm:"column:idempotency_key;size:100;uniqueIndex:idx_grp_payment_idem_plant" json:"idempotencyKey"`
	ContractNo      string  `gorm:"column:contract_no;size:100;index" json:"contractNo"`
	PayeeName       string  `gorm:"column:payee_name;size:120" json:"payeeName"`
	PayeeAccount    string  `gorm:"column:payee_account;size:80" json:"-"`
	Amount          float64 `gorm:"column:amount" json:"amount"`
	BudgetAvailable float64 `gorm:"column:budget_available" json:"budgetAvailable"`
	Maker           string  `gorm:"column:maker;size:64" json:"maker"`
	Approver        string  `gorm:"column:approver;size:64" json:"approver"`
	Status          string  `gorm:"column:status;size:24;index" json:"status"`
}

func (PaymentOrder) TableName() string { return "t60_grp_payment_orders" }

type SiteWBS struct {
	model.Base
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	WBSCode         string  `gorm:"column:wbs_code;size:64;uniqueIndex" json:"wbsCode"`
	Name            string  `gorm:"column:name;size:160" json:"name"`
	ParentCode      string  `gorm:"column:parent_code;size:64" json:"parentCode"`
	BIMElementID    string  `gorm:"column:bim_element_id;size:100" json:"bimElementId"`
	PlannedProgress float64 `gorm:"column:planned_progress" json:"plannedProgress"`
	ActualProgress  float64 `gorm:"column:actual_progress" json:"actualProgress"`
	Critical        bool    `gorm:"column:critical" json:"critical"`
	StartDate       string  `gorm:"column:start_date;size:20" json:"startDate"`
	EndDate         string  `gorm:"column:end_date;size:20" json:"endDate"`
}

func (SiteWBS) TableName() string { return "t60_grp_site_wbs" }

type SiteWorker struct {
	model.Base
	PlantID        uint   `gorm:"column:plant_id;index" json:"plantId"`
	WorkerNo       string `gorm:"column:worker_no;size:64;uniqueIndex" json:"workerNo"`
	Name           string `gorm:"column:name;size:80" json:"name"`
	IDMasked       string `gorm:"column:id_masked;size:40" json:"idMasked"`
	Verified       bool   `gorm:"column:verified" json:"verified"`
	TrainingLevel  int    `gorm:"column:training_level" json:"trainingLevel"`
	AttendanceDays int    `gorm:"column:attendance_days" json:"attendanceDays"`
	EntryAllowed   bool   `gorm:"column:entry_allowed" json:"entryAllowed"`
}

func (SiteWorker) TableName() string { return "t60_grp_site_workers" }

type ChemLot struct {
	model.Base
	PlantID        uint      `gorm:"column:plant_id;index" json:"plantId"`
	LotNo          string    `gorm:"column:lot_no;size:64;uniqueIndex" json:"lotNo"`
	Name           string    `gorm:"column:name;size:120" json:"name"`
	CASNo          string    `gorm:"column:cas_no;size:32;index" json:"casNo"`
	UNNo           string    `gorm:"column:un_no;size:24" json:"unNo"`
	SDSExpiresAt   time.Time `gorm:"column:sds_expires_at" json:"sdsExpiresAt"`
	HazardLevel    string    `gorm:"column:hazard_level;size:24;index" json:"hazardLevel"`
	PoliceFilingNo string    `gorm:"column:police_filing_no;size:100" json:"policeFilingNo"`
	ZoneCode       string    `gorm:"column:zone_code;size:64;index" json:"zoneCode"`
	Quantity       float64   `gorm:"column:quantity" json:"quantity"`
	SDSFile        string    `gorm:"column:sds_file;size:255" json:"sdsFile"`
	OneBookIssued  bool      `gorm:"column:one_book_issued" json:"oneBookIssued"`
	OneLabelIssued bool      `gorm:"column:one_label_issued" json:"oneLabelIssued"`
}

func (ChemLot) TableName() string { return "t60_hse_chem_lots" }

type ChemTxn struct {
	model.Base
	PlantID     uint    `gorm:"column:plant_id;index" json:"plantId"`
	LotNo       string  `gorm:"column:lot_no;size:64;index" json:"lotNo"`
	TxnType     string  `gorm:"column:txn_type;size:24;index" json:"txnType"`
	Quantity    float64 `gorm:"column:quantity" json:"quantity"`
	ZoneCode    string  `gorm:"column:zone_code;size:64" json:"zoneCode"`
	OperatorOne string  `gorm:"column:operator_one;size:64" json:"operatorOne"`
	OperatorTwo string  `gorm:"column:operator_two;size:64" json:"operatorTwo"`
	Note        string  `gorm:"column:note;size:512" json:"note"`
}

func (ChemTxn) TableName() string { return "t60_hse_chem_txns" }

// ChemCompatibility stores the approved CAS-pair rules for a storage zone.
type ChemCompatibility struct {
	model.Base
	PlantID    uint   `gorm:"column:plant_id;index" json:"plantId"`
	ZoneCode   string `gorm:"column:zone_code;size:64;index" json:"zoneCode"`
	CASNoA     string `gorm:"column:cas_no_a;size:32;index" json:"casNoA"`
	CASNoB     string `gorm:"column:cas_no_b;size:32;index" json:"casNoB"`
	Compatible bool   `gorm:"column:compatible" json:"compatible"`
	Basis      string `gorm:"column:basis;type:text" json:"basis"`
}

func (ChemCompatibility) TableName() string { return "t60_hse_chem_compatibility" }

type XCMatrix struct {
	model.Base
	PlantID        uint   `gorm:"column:plant_id;index" json:"plantId"`
	Platform       string `gorm:"column:platform;size:80;index" json:"platform"`
	Database       string `gorm:"column:database;size:80;index" json:"database"`
	Version        string `gorm:"column:version;size:64" json:"version"`
	Status         string `gorm:"column:status;size:24;index" json:"status"`
	ReportFile     string `gorm:"column:report_file;size:255" json:"reportFile"`
	ReportSigned   bool   `gorm:"column:report_signed" json:"reportSigned"`
	AcceptanceNote string `gorm:"column:acceptance_note;type:text" json:"acceptanceNote"`
}

func (XCMatrix) TableName() string { return "t60_sys_xc_matrix" }

type ComplianceCheck struct {
	model.Base
	PlantID      uint   `gorm:"column:plant_id;index" json:"plantId"`
	ControlCode  string `gorm:"column:control_code;size:80;index" json:"controlCode"`
	Framework    string `gorm:"column:framework;size:40;index" json:"framework"`
	ControlName  string `gorm:"column:control_name;size:160" json:"controlName"`
	GapLevel     string `gorm:"column:gap_level;size:24;index" json:"gapLevel"`
	BlockRelease bool   `gorm:"column:block_release" json:"blockRelease"`
	Status       string `gorm:"column:status;size:24;index" json:"status"`
	Owner        string `gorm:"column:owner;size:64" json:"owner"`
	DueDate      string `gorm:"column:due_date;size:20" json:"dueDate"`
	Evidence     string `gorm:"column:evidence;type:text" json:"evidence"`
	Remediation  string `gorm:"column:remediation;type:text" json:"remediation"`
}

func (ComplianceCheck) TableName() string { return "t60_sys_compliance_checks" }

// EnsureSchema is explicit so the adapter can remain free of migrations.
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	return db.AutoMigrate(&TreasuryAccount{}, &PaymentOrder{}, &SiteWBS{}, &SiteWorker{}, &ChemLot{}, &ChemTxn{}, &ChemCompatibility{}, &XCMatrix{}, &ComplianceCheck{})
}
