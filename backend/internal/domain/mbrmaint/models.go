package mbrmaint

import (
	"swplatform/internal/model"
	"time"
)

const (
	MembranePvdfHollow = "PVDF中空纤维"
	MembranePtfeFlat   = "PTFE平板膜"
	MembraneCeramicUf  = "陶瓷超滤膜"

	StatusTrainNormal = "正常运行"
	StatusTrainLocked = "TMP超限锁列"
	StatusTrainScrap  = "待更换报废"

	ChemNaClOCitric  = "次氯酸钠+柠檬酸"
	ChemOxalicAlkali = "草酸+碱洗"
	ChemNaClOMaint   = "次氯酸钠维护洗"

	StatusCipPending      = "待核验"
	StatusCipPassed       = "清洗达标"
	StatusCipIrreversible = "通量不可逆衰减"

	DecisionResume = "恢复运行"
	DecisionScrap  = "转入报废更换"

	StatusResumePending  = "待审批"
	StatusResumeApproved = "已核准"
	StatusResumeRejected = "已驳回"
)

// MbrTrain 污水厂 MBR/UF 膜列台账。
type MbrTrain struct {
	model.Base
	PlantID            uint       `gorm:"index" json:"plantId"`
	TrainCode          string     `gorm:"size:64;uniqueIndex" json:"trainCode"`
	TrainName          string     `gorm:"size:128" json:"trainName"`
	MembraneType       string     `gorm:"size:32;index" json:"membraneType"`
	DesignFluxLmh      float64    `json:"designFluxLmh"`
	MaxTmpKpa          float64    `json:"maxTmpKpa"`
	MinFluxRecoveryPct float64    `json:"minFluxRecoveryPct"`
	InstallAt          *time.Time `json:"installAt"`
	Status             string     `gorm:"size:24;index" json:"status"`
	LastLockID         uint       `gorm:"index" json:"lastLockId"`
	LastLockAt         *time.Time `json:"lastLockAt"`
	LastLocker         string     `gorm:"size:64" json:"lastLocker"`
	LastLockerUserID   uint       `gorm:"index" json:"lastLockerUserId"`
	Creator            string     `gorm:"size:64" json:"creator"`
	CreatorUserID      uint       `gorm:"index" json:"creatorUserId"`
}

func (MbrTrain) TableName() string { return "t86_mm_trains" }

// TmpFluxLog 膜列跨膜压差 TMP、产水通量与产水浊度监测记录。
type TmpFluxLog struct {
	model.Base
	PlantID         uint       `gorm:"index" json:"plantId"`
	TrainID         uint       `gorm:"index" json:"trainId"`
	LogNo           string     `gorm:"size:64;uniqueIndex" json:"logNo"`
	TmpKpa          float64    `json:"tmpKpa"`
	FluxLmh         float64    `json:"fluxLmh"`
	PermeateTurbNtu float64    `json:"permeateTurbNtu"`
	Abnormal        bool       `gorm:"index" json:"abnormal"`
	LoggedAt        *time.Time `json:"loggedAt"`
	Operator        string     `gorm:"size:64" json:"operator"`
	OperatorUserID  uint       `gorm:"index" json:"operatorUserId"`
	Remark          string     `gorm:"size:255" json:"remark"`
}

func (TmpFluxLog) TableName() string { return "t86_mm_logs" }

// MbrCipOrder 离线化学清洗（CIP）与通量恢复核验单。
type MbrCipOrder struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TrainID        uint       `gorm:"index" json:"trainId"`
	CipNo          string     `gorm:"size:64;uniqueIndex" json:"cipNo"`
	ChemFormula    string     `gorm:"size:32;index" json:"chemFormula"`
	PreFluxLmh     float64    `json:"preFluxLmh"`
	PostFluxLmh    float64    `json:"postFluxLmh"`
	RecoveryPct    float64    `json:"recoveryPct"`
	Passed         bool       `gorm:"index" json:"passed"`
	CleanedAt      *time.Time `json:"cleanedAt"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Verifier       string     `gorm:"size:64" json:"verifier"`
	VerifierUserID uint       `gorm:"index" json:"verifierUserId"`
	VerifiedAt     *time.Time `json:"verifiedAt"`
	VerifyNote     string     `gorm:"size:255" json:"verifyNote"`
}

func (MbrCipOrder) TableName() string { return "t86_mm_cips" }

// MbrResumeReq 膜列复运解锁或报废更换审批单。
type MbrResumeReq struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	TrainID        uint       `gorm:"index" json:"trainId"`
	ReqNo          string     `gorm:"size:64;uniqueIndex" json:"reqNo"`
	DecisionType   string     `gorm:"size:24;index" json:"decisionType"`
	Reason         string     `gorm:"size:500" json:"reason"`
	Status         string     `gorm:"size:24;index" json:"status"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Approver       string     `gorm:"size:64" json:"approver"`
	ApproverUserID uint       `gorm:"index" json:"approverUserId"`
	ApprovedAt     *time.Time `json:"approvedAt"`
	ApproveNote    string     `gorm:"size:255" json:"approveNote"`
}

func (MbrResumeReq) TableName() string { return "t86_mm_resumes" }
