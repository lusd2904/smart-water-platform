package emergencycmd

import (
	"swplatform/internal/model"
	"time"
)

type Incident struct {
	model.Base
	PlantID    uint       `gorm:"index" json:"plantId"`
	IncidentNo string     `gorm:"size:64;index" json:"incidentNo"`
	Title      string     `gorm:"size:160" json:"title"`
	Category   string     `gorm:"size:48" json:"category"`
	Level      string     `gorm:"size:8" json:"level"`
	Reporter   string     `gorm:"size:64" json:"reporter"`
	Commander  string     `gorm:"size:64" json:"commander"`
	Status     string     `gorm:"size:16;index" json:"status"`
	Summary    string     `gorm:"type:text" json:"summary"`
	StartedAt  time.Time  `json:"startedAt"`
	ClosedAt   *time.Time `json:"closedAt"`
}

func (Incident) TableName() string { return "t63_em_incidents" }

type WarehouseItem struct {
	model.Base
	PlantID      uint   `gorm:"index" json:"plantId"`
	ItemCode     string `gorm:"size:64;index" json:"itemCode"`
	ItemName     string `gorm:"size:128" json:"itemName"`
	Category     string `gorm:"size:48" json:"category"`
	Unit         string `gorm:"size:24" json:"unit"`
	TotalQty     int    `json:"totalQty"`
	AvailableQty int    `json:"availableQty"`
	Location     string `gorm:"size:128" json:"location"`
	Status       string `gorm:"size:24" json:"status"`
}

func (WarehouseItem) TableName() string { return "t63_em_warehouses" }

type TransferOrder struct {
	model.Base
	PlantID      uint       `gorm:"index" json:"plantId"`
	ToPlantID    uint       `gorm:"index" json:"toPlantId"`
	ItemID       uint       `gorm:"index" json:"itemId"`
	IncidentID   uint       `gorm:"index" json:"incidentId"`
	TransferNo   string     `gorm:"size:64;index" json:"transferNo"`
	Qty          int        `json:"qty"`
	Dispatcher   string     `gorm:"size:64" json:"dispatcher"`
	Receiver     string     `gorm:"size:64" json:"receiver"`
	Status       string     `gorm:"size:16;index" json:"status"`
	DispatchedAt time.Time  `json:"dispatchedAt"`
	ReturnedAt   *time.Time `json:"returnedAt"`
	Remark       string     `gorm:"type:text" json:"remark"`
}

func (TransferOrder) TableName() string { return "t63_em_transfers" }

type AfterAction struct {
	model.Base
	PlantID    uint       `gorm:"index" json:"plantId"`
	IncidentID uint       `gorm:"index" json:"incidentId"`
	Author     string     `gorm:"size:64" json:"author"`
	Reviewer   string     `gorm:"size:64" json:"reviewer"`
	RootCause  string     `gorm:"type:text" json:"rootCause"`
	Measures   string     `gorm:"type:text" json:"measures"`
	Archived   bool       `json:"archived"`
	ArchivedAt *time.Time `json:"archivedAt"`
}

func (AfterAction) TableName() string { return "t63_em_after_actions" }
