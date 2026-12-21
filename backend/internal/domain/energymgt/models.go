package energymgt

import "time"

type PumpPlan struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	PlantID           uint      `gorm:"index;not null" json:"plantId"`
	Name              string    `gorm:"size:120;not null" json:"name"`
	PeakPrice         float64   `json:"peakPrice"`
	FlatPrice         float64   `json:"flatPrice"`
	ValleyPrice       float64   `json:"valleyPrice"`
	PlannedVolume     float64   `json:"plannedVolume"`
	PredictedMinLevel float64   `json:"predictedMinLevel"`
	SafetyLevel       float64   `json:"safetyLevel"`
	WorstPressure     float64   `json:"worstPressure"`
	SavingEstimate    float64   `json:"savingEstimate"`
	Status            string    `gorm:"size:24;index" json:"status"`
	CreatedAt         time.Time `json:"createdAt"`
}

func (PumpPlan) TableName() string { return "t62_em_pump_plans" }

type DemandRecord struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	PlantID     uint      `gorm:"index;not null" json:"plantId"`
	Period      string    `gorm:"size:80;not null" json:"period"`
	ContractKW  float64   `json:"contractKw"`
	MeasuredKW  float64   `json:"measuredKw"`
	LoadRate    float64   `json:"loadRate"`
	Status      string    `gorm:"size:24;index" json:"status"`
	PeakShaving string    `gorm:"type:text" json:"peakShaving"`
	Archived    bool      `json:"archived"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (DemandRecord) TableName() string { return "t62_em_demand_records" }

type VPPResponse struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	PlantID         uint      `gorm:"index;not null" json:"plantId"`
	EventName       string    `gorm:"size:120;not null" json:"eventName"`
	DeclaredKW      float64   `json:"declaredKw"`
	DurationHours   float64   `json:"durationHours"`
	SubsidyRate     float64   `json:"subsidyRate"`
	MeasuredKW      float64   `json:"measuredKw"`
	AchievementRate float64   `json:"achievementRate"`
	SubsidyAmount   float64   `json:"subsidyAmount"`
	Status          string    `gorm:"size:24;index" json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (VPPResponse) TableName() string { return "t62_em_vpp_responses" }

type EnPIReview struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	PlantID        uint      `gorm:"index;not null" json:"plantId"`
	ProcessSection string    `gorm:"size:120;not null" json:"processSection"`
	Baseline       float64   `json:"baseline"`
	Measured       float64   `json:"measured"`
	DeviationRate  float64   `json:"deviationRate"`
	Cause          string    `gorm:"type:text" json:"cause"`
	Improvement    string    `gorm:"type:text" json:"improvement"`
	Status         string    `gorm:"size:24;index" json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (EnPIReview) TableName() string { return "t62_em_enpi_reviews" }
