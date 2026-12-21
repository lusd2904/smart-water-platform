package supplymodel

import (
	"swplatform/internal/model"
	"time"
)

type HydModel struct {
	model.Base
	PlantID            uint       `gorm:"column:plant_id;index" json:"plantId"`
	ModelCode          string     `gorm:"column:model_code;size:64;index" json:"modelCode"`
	ModelName          string     `gorm:"column:model_name;size:160" json:"modelName"`
	GISSnapshotVersion string     `gorm:"column:gis_snapshot_version;size:64" json:"gisSnapshotVersion"`
	EngineType         string     `gorm:"column:engine_type;size:32" json:"engineType"`
	CalibrationStatus  string     `gorm:"column:calibration_status;size:24;index" json:"calibrationStatus"`
	CalibrationRMSE    float64    `gorm:"column:calibration_rmse" json:"calibrationRmse"`
	RMSELimit          float64    `gorm:"column:rmse_limit" json:"rmseLimit"`
	OnlineStatus       string     `gorm:"column:online_status;size:24;index" json:"onlineStatus"`
	LastCalibratedAt   *time.Time `gorm:"column:last_calibrated_at" json:"lastCalibratedAt"`
	Note               string     `gorm:"column:note;size:512" json:"note"`
}

func (HydModel) TableName() string { return "t60_sup_hyd_models" }

type HydNode struct {
	model.Base
	PlantID         uint     `gorm:"column:plant_id;index" json:"plantId"`
	HydModelID      uint     `gorm:"column:hyd_model_id;index" json:"hydModelId"`
	NodeCode        string   `gorm:"column:node_code;size:64;index" json:"nodeCode"`
	NodeName        string   `gorm:"column:node_name;size:160" json:"nodeName"`
	ElevationM      float64  `gorm:"column:elevation_m" json:"elevationM"`
	BaseDemandM3S   float64  `gorm:"column:base_demand_m3s" json:"baseDemandM3s"`
	ObservedHeadM   *float64 `gorm:"column:observed_head_m" json:"observedHeadM"`
	CalculatedHeadM float64  `gorm:"column:calculated_head_m" json:"calculatedHeadM"`
	IsSource        bool     `gorm:"column:is_source" json:"isSource"`
}

func (HydNode) TableName() string { return "t60_sup_hyd_nodes" }

type HydPipe struct {
	model.Base
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	HydModelID     uint    `gorm:"column:hyd_model_id;index" json:"hydModelId"`
	PipeCode       string  `gorm:"column:pipe_code;size:64;index" json:"pipeCode"`
	PipeName       string  `gorm:"column:pipe_name;size:160" json:"pipeName"`
	UpstreamNode   string  `gorm:"column:upstream_node;size:64;index" json:"upstreamNode"`
	DownstreamNode string  `gorm:"column:downstream_node;size:64;index" json:"downstreamNode"`
	LengthM        float64 `gorm:"column:length_m" json:"lengthM"`
	DiameterMM     float64 `gorm:"column:diameter_mm" json:"diameterMm"`
	FlowM3S        float64 `gorm:"column:flow_m3s" json:"flowM3s"`
	Roughness      float64 `gorm:"column:roughness" json:"roughness"`
	Status         string  `gorm:"column:status;size:20;index" json:"status"`
}

func (HydPipe) TableName() string { return "t60_sup_hyd_pipes" }

type HydRun struct {
	model.Base
	PlantID       uint       `gorm:"column:plant_id;index" json:"plantId"`
	HydModelID    uint       `gorm:"column:hyd_model_id;index" json:"hydModelId"`
	RunCode       string     `gorm:"column:run_code;size:64;uniqueIndex" json:"runCode"`
	RunType       string     `gorm:"column:run_type;size:24;index" json:"runType"`
	Scenario      string     `gorm:"column:scenario;size:255" json:"scenario"`
	RMSE          float64    `gorm:"column:rmse" json:"rmse"`
	PressureDropM float64    `gorm:"column:pressure_drop_m" json:"pressureDropM"`
	AffectedNodes int        `gorm:"column:affected_nodes" json:"affectedNodes"`
	ResultStatus  string     `gorm:"column:result_status;size:24;index" json:"resultStatus"`
	PressureJSON  string     `gorm:"column:pressure_json;type:text" json:"pressureJson"`
	StartedAt     *time.Time `gorm:"column:started_at" json:"startedAt"`
	FinishedAt    *time.Time `gorm:"column:finished_at" json:"finishedAt"`
	Operator      string     `gorm:"column:operator;size:64" json:"operator"`
}

func (HydRun) TableName() string { return "t60_sup_hyd_runs" }

type DQNetwork struct {
	model.Base
	PlantID         uint       `gorm:"column:plant_id;index" json:"plantId"`
	NetworkCode     string     `gorm:"column:network_code;size:64;index" json:"networkCode"`
	NetworkName     string     `gorm:"column:network_name;size:160" json:"networkName"`
	PipeSegment     string     `gorm:"column:pipe_segment;size:255" json:"pipeSegment"`
	FlushCycleDays  int        `gorm:"column:flush_cycle_days" json:"flushCycleDays"`
	SampleCycleDays int        `gorm:"column:sample_cycle_days" json:"sampleCycleDays"`
	FlushCompleted  bool       `gorm:"column:flush_completed" json:"flushCompleted"`
	LastFlushAt     *time.Time `gorm:"column:last_flush_at" json:"lastFlushAt"`
	QualityStatus   string     `gorm:"column:quality_status;size:24;index" json:"qualityStatus"`
	PublishedStatus string     `gorm:"column:published_status;size:24;index" json:"publishedStatus"`
	Note            string     `gorm:"column:note;size:512" json:"note"`
}

func (DQNetwork) TableName() string { return "t60_sup_dq_networks" }

type DQSample struct {
	model.Base
	PlantID             uint      `gorm:"column:plant_id;index" json:"plantId"`
	NetworkID           uint      `gorm:"column:network_id;index" json:"networkId"`
	SampleCode          string    `gorm:"column:sample_code;size:64;uniqueIndex" json:"sampleCode"`
	SampledAt           time.Time `gorm:"column:sampled_at;index" json:"sampledAt"`
	ColonyCFU           float64   `gorm:"column:colony_cfu" json:"colonyCfu"`
	TurbidityNTU        float64   `gorm:"column:turbidity_ntu" json:"turbidityNtu"`
	OxygenDemandMgL     float64   `gorm:"column:oxygen_demand_mg_l" json:"oxygenDemandMgL"`
	ResidualChlorineMgL float64   `gorm:"column:residual_chlorine_mg_l" json:"residualChlorineMgL"`
	Pass                bool      `gorm:"column:pass" json:"pass"`
	LabStatus           string    `gorm:"column:lab_status;size:24;index" json:"labStatus"`
	FailureReason       string    `gorm:"column:failure_reason;size:255" json:"failureReason"`
}

func (DQSample) TableName() string { return "t60_sup_dq_samples" }

type DQSubscription struct {
	model.Base
	PlantID        uint       `gorm:"column:plant_id;index" json:"plantId"`
	NetworkID      uint       `gorm:"column:network_id;index" json:"networkId"`
	SubscriptionNo string     `gorm:"column:subscription_no;size:64;uniqueIndex" json:"subscriptionNo"`
	CustomerName   string     `gorm:"column:customer_name;size:160" json:"customerName"`
	CustomerCode   string     `gorm:"column:customer_code;size:64;index" json:"customerCode"`
	BillingStatus  string     `gorm:"column:billing_status;size:24;index" json:"billingStatus"`
	Status         string     `gorm:"column:status;size:24;index" json:"status"`
	BlockedReason  string     `gorm:"column:blocked_reason;size:255" json:"blockedReason"`
	StartedAt      *time.Time `gorm:"column:started_at" json:"startedAt"`
}

func (DQSubscription) TableName() string { return "t60_sup_dq_subscriptions" }
