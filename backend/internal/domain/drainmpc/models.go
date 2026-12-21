package drainmpc

import "swplatform/internal/model"

type GasInterlock struct {
	model.Base
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	PointName         string  `gorm:"column:point_name;size:96" json:"pointName"`
	H2S               float64 `gorm:"column:h2s" json:"h2s"`
	CH4               float64 `gorm:"column:ch4" json:"ch4"`
	CO                float64 `gorm:"column:co" json:"co"`
	O2                float64 `gorm:"column:o2" json:"o2"`
	MeasurementValid  bool    `gorm:"column:measurement_valid" json:"measurementValid"`
	Retested          bool    `gorm:"column:retested" json:"retested"`
	VentConfirmed     bool    `gorm:"column:vent_confirmed" json:"ventConfirmed"`
	EvacuationCounted bool    `gorm:"column:evacuation_counted" json:"evacuationCounted"`
	Status            string  `gorm:"column:status;size:24;index" json:"status"`
}

func (GasInterlock) TableName() string { return "t60_dw_gas_interlocks" }

type CSOSchedule struct {
	model.Base
	PlantID              uint    `gorm:"column:plant_id;index" json:"plantId"`
	RainForecastMM       float64 `gorm:"column:rain_forecast_mm" json:"rainForecastMm"`
	StorageCapacityM3    float64 `gorm:"column:storage_capacity_m3" json:"storageCapacityM3"`
	StorageAvailableM3   float64 `gorm:"column:storage_available_m3" json:"storageAvailableM3"`
	RiverLevelM          float64 `gorm:"column:river_level_m" json:"riverLevelM"`
	InfluentWeight       float64 `gorm:"column:influent_weight" json:"influentWeight"`
	SensorsComplete      bool    `gorm:"column:sensors_complete" json:"sensorsComplete"`
	InputsValid          bool    `gorm:"column:inputs_valid" json:"inputsValid"`
	Approved             bool    `gorm:"column:approved" json:"approved"`
	DiversionM3          float64 `gorm:"column:diversion_m3" json:"diversionM3"`
	OverflowReductionPct float64 `gorm:"column:overflow_reduction_pct" json:"overflowReductionPct"`
	Status               string  `gorm:"column:status;size:24;index" json:"status"`
}

func (CSOSchedule) TableName() string { return "t60_dw_cso_schedules" }

type MPCRun struct {
	model.Base
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	COD             float64 `gorm:"column:cod" json:"cod"`
	NH3N            float64 `gorm:"column:nh3_n" json:"nh3N"`
	TN              float64 `gorm:"column:tn" json:"tn"`
	TP              float64 `gorm:"column:tp" json:"tp"`
	DO              float64 `gorm:"column:do" json:"do"`
	MLSS            float64 `gorm:"column:mlss" json:"mlss"`
	BaselineAir     float64 `gorm:"column:baseline_air" json:"baselineAir"`
	TargetAir       float64 `gorm:"column:target_air" json:"targetAir"`
	ChemicalKg      float64 `gorm:"column:chemical_kg" json:"chemicalKg"`
	ReturnRatio     float64 `gorm:"column:return_ratio" json:"returnRatio"`
	EnergySavingPct float64 `gorm:"column:energy_saving_pct" json:"energySavingPct"`
	WithinBounds    bool    `gorm:"column:within_bounds" json:"withinBounds"`
	InputValid      bool    `gorm:"column:input_valid" json:"inputValid"`
	Approved        bool    `gorm:"column:approved" json:"approved"`
	Status          string  `gorm:"column:status;size:24;index" json:"status"`
}

func (MPCRun) TableName() string { return "t60_ww_mpc_runs" }

type InfluentShock struct {
	model.Base
	PlantID           uint    `gorm:"column:plant_id;index" json:"plantId"`
	FlowM3D           float64 `gorm:"column:flow_m3d" json:"flowM3d"`
	COD               float64 `gorm:"column:cod" json:"cod"`
	ToxicityFactor    float64 `gorm:"column:toxicity_factor" json:"toxicityFactor"`
	SensorValid       bool    `gorm:"column:sensor_valid" json:"sensorValid"`
	InputValid        bool    `gorm:"column:input_valid" json:"inputValid"`
	BufferAvailableM3 float64 `gorm:"column:buffer_available_m3" json:"bufferAvailableM3"`
	DiversionHours    float64 `gorm:"column:diversion_hours" json:"diversionHours"`
	AutoBypassAllowed bool    `gorm:"column:auto_bypass_allowed" json:"autoBypassAllowed"`
	ApproverOne       string  `gorm:"column:approver_one;size:64" json:"approverOne"`
	ApproverTwo       string  `gorm:"column:approver_two;size:64" json:"approverTwo"`
	Status            string  `gorm:"column:status;size:24;index" json:"status"`
}

func (InfluentShock) TableName() string { return "t60_ww_influent_shocks" }

type CHPBalance struct {
	model.Base
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	WetSludgeT       float64 `gorm:"column:wet_sludge_t" json:"wetSludgeT"`
	MoisturePct      float64 `gorm:"column:moisture_pct" json:"moisturePct"`
	DrySludgeT       float64 `gorm:"column:dry_sludge_t" json:"drySludgeT"`
	HeatingValueMJkg float64 `gorm:"column:heating_value_mj_kg" json:"heatingValueMjKg"`
	BiogasM3         float64 `gorm:"column:biogas_m3" json:"biogasM3"`
	BiogasUsedM3     float64 `gorm:"column:biogas_used_m3" json:"biogasUsedM3"`
	PowerKWh         float64 `gorm:"column:power_kwh" json:"powerKwh"`
	HeatMJ           float64 `gorm:"column:heat_mj" json:"heatMj"`
	DryingHeatMJ     float64 `gorm:"column:drying_heat_mj" json:"dryingHeatMj"`
	SludgeEnergyMJ   float64 `gorm:"column:sludge_energy_mj" json:"sludgeEnergyMj"`
	DeviationPct     float64 `gorm:"column:deviation_pct" json:"deviationPct"`
	MetersComplete   bool    `gorm:"column:meters_complete" json:"metersComplete"`
	Confirmed        bool    `gorm:"column:confirmed" json:"confirmed"`
	Status           string  `gorm:"column:status;size:24;index" json:"status"`
}

func (CHPBalance) TableName() string { return "t60_ww_chp_balances" }
