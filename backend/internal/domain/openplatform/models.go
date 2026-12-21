package openplatform

import "time"

type AssetRegister struct {
	ID                    uint      `gorm:"primaryKey" json:"id"`
	PlantID               uint      `gorm:"index;not null" json:"plantId"`
	Name                  string    `gorm:"size:160;not null" json:"name"`
	Source                string    `gorm:"size:160;not null" json:"source"`
	OwnershipBasis        string    `gorm:"size:500;not null" json:"ownershipBasis"`
	CostVoucher           string    `gorm:"size:100;not null" json:"costVoucher"`
	CostReviewed          bool      `gorm:"not null;default:false" json:"costReviewed"`
	Classification        string    `gorm:"size:80" json:"classification"`
	SensitiveRiskReviewed bool      `gorm:"not null;default:false" json:"sensitiveRiskReviewed"`
	Status                string    `gorm:"size:24;index;not null;default:draft" json:"status"`
	CreatedAt             time.Time `json:"createdAt"`
	UpdatedAt             time.Time `json:"updatedAt"`
}

func (AssetRegister) TableName() string { return "t60_dp_asset_registers" }

type AssetCost struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PlantID   uint      `gorm:"index;not null" json:"plantId"`
	AssetID   uint      `gorm:"index;not null" json:"assetId"`
	VoucherNo string    `gorm:"size:100;not null" json:"voucherNo"`
	Amount    float64   `gorm:"not null" json:"amount"`
	Reviewed  bool      `gorm:"not null;default:false" json:"reviewed"`
	Memo      string    `gorm:"type:text" json:"memo"`
	CreatedAt time.Time `json:"createdAt"`
}

func (AssetCost) TableName() string { return "t60_dp_asset_costs" }

type DataProduct struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	PlantID     uint      `gorm:"index;not null" json:"plantId"`
	AssetID     uint      `gorm:"index;not null" json:"assetId"`
	Name        string    `gorm:"size:160;not null" json:"name"`
	ContractNo  string    `gorm:"size:100;not null" json:"contractNo"`
	BillingMode string    `gorm:"size:40;not null" json:"billingMode"`
	Quota       int       `gorm:"not null;default:0" json:"quota"`
	Status      string    `gorm:"size:24;index;not null;default:draft" json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (DataProduct) TableName() string { return "t60_dp_data_products" }

type OpenConsumer struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:160;not null" json:"name"`
	Industry    string    `gorm:"size:40;not null" json:"industry"`
	KeyHash     string    `gorm:"size:64;uniqueIndex;not null" json:"-"`
	KeyPrefix   string    `gorm:"size:12;not null" json:"keyPrefix"`
	IPAllowlist string    `gorm:"type:text" json:"ipAllowlist"`
	Quota       int       `gorm:"not null;default:1000" json:"quota"`
	Used        int       `gorm:"not null;default:0" json:"used"`
	Status      string    `gorm:"size:24;index;not null;default:active" json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (OpenConsumer) TableName() string { return "t60_open_consumers" }

type OpenWebhook struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ConsumerID      uint      `gorm:"index;not null" json:"consumerId"`
	TargetURL       string    `gorm:"size:500;not null" json:"targetUrl"`
	SecretHash      string    `gorm:"size:64;not null" json:"-"`
	Status          string    `gorm:"size:24;index;not null;default:active" json:"status"`
	DeadLetterState string    `gorm:"size:24;not null;default:ready" json:"deadLetterState"`
	LastError       string    `gorm:"type:text" json:"lastError"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (OpenWebhook) TableName() string { return "t60_open_webhooks" }

type AIModel struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	Name            string    `gorm:"size:160;not null" json:"name"`
	Version         string    `gorm:"size:80;not null" json:"version"`
	BenchmarkScore  float64   `gorm:"not null;default:0" json:"benchmarkScore"`
	SafetyScore     float64   `gorm:"not null;default:0" json:"safetyScore"`
	TrafficPercent  int       `gorm:"not null;default:0" json:"trafficPercent"`
	Status          string    `gorm:"size:24;index;not null;default:draft" json:"status"`
	PreviousVersion string    `gorm:"size:80" json:"previousVersion"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (AIModel) TableName() string { return "t60_ai_model_registry" }

type AIEdgeNode struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	Name          string    `gorm:"size:160;not null" json:"name"`
	PlantID       uint      `gorm:"index;not null" json:"plantId"`
	HeartbeatAt   time.Time `gorm:"index" json:"heartbeatAt"`
	AlgorithmHash string    `gorm:"size:64;not null" json:"algorithmHash"`
	ExpectedHash  string    `gorm:"size:64;not null" json:"expectedHash"`
	UpgradeStatus string    `gorm:"size:24;index;not null;default:idle" json:"upgradeStatus"`
	GrayPercent   int       `gorm:"not null;default:0" json:"grayPercent"`
}

func (AIEdgeNode) TableName() string { return "t60_ai_edge_nodes" }

type AIKGRelation struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	PlantID        uint      `gorm:"index;not null" json:"plantId"`
	FromNode       string    `gorm:"size:160;index;not null" json:"fromNode"`
	Relation       string    `gorm:"size:80;not null" json:"relation"`
	ToNode         string    `gorm:"size:160;index;not null" json:"toNode"`
	CriticalAction bool      `gorm:"not null;default:false" json:"criticalAction"`
	HumanSigned    bool      `gorm:"not null;default:false" json:"humanSigned"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (AIKGRelation) TableName() string { return "t60_ai_kg_relations" }
