package citizenplus

import "swplatform/internal/model"

type Subscription struct {
	model.Base
	PlantID     uint   `gorm:"index;uniqueIndex:ux_t61_sub" json:"plantId"`
	Channel     string `gorm:"size:16;index;uniqueIndex:ux_t61_sub" json:"channel"`
	ContactMask string `gorm:"size:64" json:"contactMask"`
	ContactHash string `gorm:"size:64;uniqueIndex:ux_t61_sub" json:"-"`
	Topics      string `gorm:"size:128" json:"topics"`
	Status      string `gorm:"size:16;index" json:"status"`
}

func (Subscription) TableName() string { return "t61_cz_subscriptions" }

type Outage struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	Title       string  `gorm:"size:128" json:"title"`
	Longitude   float64 `json:"longitude"`
	Latitude    float64 `json:"latitude"`
	StartsAt    string  `gorm:"size:32;index" json:"startsAt"`
	EndsAt      string  `gorm:"size:32;index" json:"endsAt"`
	Areas       string  `gorm:"size:512" json:"areas"`
	WaterPoints string  `gorm:"type:text" json:"waterPoints"`
	Status      string  `gorm:"size:16;index" json:"status"`
}

func (Outage) TableName() string { return "t61_cz_outages" }

type Bill struct {
	PointsSettled bool `json:"pointsSettled"`
	model.Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	AccountNo string  `gorm:"size:48;uniqueIndex:ux_t61_bill_period" json:"accountNo"`
	Period    string  `gorm:"size:16;uniqueIndex:ux_t61_bill_period" json:"period"`
	PhoneMask string  `gorm:"size:32" json:"phoneMask"`
	PhoneHash string  `gorm:"size:64;index" json:"-"`
	Amount    float64 `json:"amount"`
	UsageM3   float64 `json:"usageM3"`
	Status    string  `gorm:"size:16;index" json:"status"`
}

func (Bill) TableName() string { return "t61_cz_bills" }

type Payment struct {
	model.Base
	PlantID        uint    `gorm:"index" json:"plantId"`
	BillID         uint    `gorm:"uniqueIndex" json:"billId"`
	AccountNo      string  `gorm:"size:48;uniqueIndex:ux_t61_payment_idem" json:"accountNo"`
	Period         string  `gorm:"size:16;uniqueIndex:ux_t61_payment_idem" json:"period"`
	IdempotencyKey string  `gorm:"size:64;uniqueIndex:ux_t61_payment_idem" json:"-"`
	Channel        string  `gorm:"size:16" json:"channel"`
	Amount         float64 `json:"amount"`
	Status         string  `gorm:"size:16;index" json:"status"`
}

func (Payment) TableName() string { return "t61_cz_payments" }

type HearingOpinion struct {
	model.Base
	PlantID  uint   `gorm:"index" json:"plantId"`
	Hearing  string `gorm:"size:128;index" json:"hearing"`
	NameMask string `gorm:"size:32" json:"nameMask"`
	Opinion  string `gorm:"type:text" json:"opinion"`
	Reply    string `gorm:"type:text" json:"reply"`
	Status   string `gorm:"size:16;index" json:"status"`
}

func (HearingOpinion) TableName() string { return "t61_cz_hearing_opinions" }

type PointAccount struct {
	model.Base
	PlantID   uint    `gorm:"index;uniqueIndex:ux_t61_points" json:"plantId"`
	AccountNo string  `gorm:"size:48;uniqueIndex:ux_t61_points" json:"accountNo"`
	Balance   int     `json:"balance"`
	SavedM3   float64 `json:"savedM3"`
}

func (PointAccount) TableName() string { return "t61_cz_point_accounts" }

type Redemption struct {
	model.Base
	PlantID   uint   `gorm:"index" json:"plantId"`
	AccountNo string `gorm:"size:48;index" json:"accountNo"`
	Points    int    `json:"points"`
	Item      string `gorm:"size:128" json:"item"`
}

func (Redemption) TableName() string { return "t61_cz_redemptions" }
