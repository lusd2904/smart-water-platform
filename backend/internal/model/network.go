package model

import "time"

// ===== 排水管网（按污水厂汇水片区归属，PlantID 用于数据权限）=====

// DrainZone 排水分区 / 汇水片区
type DrainZone struct {
	Base
	PlantID  uint    `gorm:"index" json:"plantId"`
	Code     string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name     string  `gorm:"size:64" json:"name"`
	District string  `gorm:"size:32" json:"district"`
	AreaKm2  float64 `json:"areaKm2"`
	Lng      float64 `json:"lng"`
	Lat      float64 `json:"lat"`
}

// Manhole 检查井 / 节点
type Manhole struct {
	ID       uint    `gorm:"primaryKey" json:"id"`
	PlantID  uint    `gorm:"index" json:"plantId"`
	ZoneID   uint    `gorm:"index" json:"zoneId"`
	Code     string  `gorm:"size:32;index" json:"code"`
	Kind     string  `gorm:"size:8;index" json:"kind"` // WS 污水 | YS 雨水 | HL 合流
	Lng      float64 `gorm:"index" json:"lng"`
	Lat      float64 `gorm:"index" json:"lat"`
	GroundEl float64 `json:"groundEl"` // 地面高程 m
	Depth    float64 `json:"depth"`    // 井深 m
	Material string  `gorm:"size:16" json:"material"`
	Road     string  `gorm:"size:32" json:"road"`
	Status   string  `gorm:"size:16" json:"status"` // normal|damaged|missing_cover|silted
}

// PipeSegment 管段（上游井 → 下游井）
type PipeSegment struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	PlantID      uint       `gorm:"index" json:"plantId"`
	ZoneID       uint       `gorm:"index" json:"zoneId"`
	Code         string     `gorm:"size:32;index" json:"code"`
	Kind         string     `gorm:"size:8;index" json:"kind"`
	UpID         uint       `gorm:"index" json:"upId"`
	DownID       uint       `gorm:"index" json:"downId"`
	Lng1         float64    `json:"lng1"`
	Lat1         float64    `json:"lat1"`
	Lng2         float64    `json:"lng2"`
	Lat2         float64    `json:"lat2"`
	Diameter     int        `json:"diameter"` // mm
	Length       float64    `json:"length"`   // m
	Slope        float64    `json:"slope"`    // ‰
	Material     string     `gorm:"size:16" json:"material"`
	PressureMain bool       `json:"pressureMain"` // 压力管
	BuiltYear    int        `json:"builtYear"`
	Road         string     `gorm:"size:32" json:"road"`
	CCTVGrade    int        `json:"cctvGrade"` // 结构性缺陷等级 0-4
	Defect       string     `gorm:"size:32" json:"defect"`
	SiltRatio    float64    `json:"siltRatio"`         // 淤积占比 %
	Risk         float64    `gorm:"index" json:"risk"` // 0-100 风险评分
	InspectedAt  *time.Time `json:"inspectedAt"`
}

// PumpStation 泵站（污水提升 / 雨水排涝 / 一体化）
type PumpStation struct {
	Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	ZoneID    uint    `json:"zoneId"`
	ManholeID uint    `json:"manholeId"`
	Code      string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name      string  `gorm:"size:64" json:"name"`
	Kind      string  `gorm:"size:16" json:"kind"` // sewage|rain|integrated|storage
	Capacity  float64 `json:"capacity"`            // m³/h 或 调蓄池 m³
	PumpCount int     `json:"pumpCount"`
	Lng       float64 `json:"lng"`
	Lat       float64 `json:"lat"`
	Status    string  `gorm:"size:16" json:"status"`
	Level     float64 `json:"level"` // 前池液位 m
	Unmanned  bool    `json:"unmanned"`
}

// Outfall 排口
type Outfall struct {
	Base
	PlantID   uint    `gorm:"index" json:"plantId"`
	ZoneID    uint    `json:"zoneId"`
	ManholeID uint    `json:"manholeId"`
	Code      string  `gorm:"size:32;uniqueIndex" json:"code"`
	Kind      string  `gorm:"size:16" json:"kind"` // rain|cso|plant
	River     string  `gorm:"size:32" json:"river"`
	Diameter  int     `json:"diameter"`
	Lng       float64 `json:"lng"`
	Lat       float64 `json:"lat"`
	DryFlow   bool    `json:"dryFlow"` // 晴天有水（疑似混接）
	Status    string  `gorm:"size:16" json:"status"`
}

// Household 排水户
type Household struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	PlantID   uint       `gorm:"index" json:"plantId"`
	ZoneID    uint       `json:"zoneId"`
	ManholeID uint       `json:"manholeId"`
	Code      string     `gorm:"size:32;index" json:"code"`
	Name      string     `gorm:"size:64" json:"name"`
	Industry  string     `gorm:"size:16;index" json:"industry"` // 餐饮|洗车|医疗|工业|小区|学校|汽修|农贸...
	Level     string     `gorm:"size:8" json:"level"`           // 重点|一般
	Permit    string     `gorm:"size:16" json:"permit"`         // 有效|临期|过期|未办
	PermitTo  *time.Time `json:"permitTo"`
	DailyFlow float64    `json:"dailyFlow"` // m³/d
	Lng       float64    `json:"lng"`
	Lat       float64    `json:"lat"`
	Risk      string     `gorm:"size:8" json:"risk"` // 高|中|低
}

// RuralStation 农村污水处理设施
type RuralStation struct {
	Base
	PlantID    uint    `gorm:"index" json:"plantId"` // 运维归属
	Code       string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name       string  `gorm:"size:64" json:"name"`
	Town       string  `gorm:"size:32" json:"town"`
	Process    string  `gorm:"size:32" json:"process"`
	Capacity   float64 `json:"capacity"` // m³/d
	Households int     `json:"households"`
	Lng        float64 `json:"lng"`
	Lat        float64 `json:"lat"`
	Status     string  `gorm:"size:16" json:"status"` // running|offline|fault
	LoadRate   float64 `json:"loadRate"`
	Compliant  bool    `json:"compliant"`
}

// MonitorPoint 在线监测点（液位/流量/水质/雨量/有毒气体）
type MonitorPoint struct {
	Base
	PlantID  uint    `gorm:"index" json:"plantId"`
	Code     string  `gorm:"size:32;uniqueIndex" json:"code"`
	Name     string  `gorm:"size:64" json:"name"`
	Kind     string  `gorm:"size:16;index" json:"kind"` // level|flow|quality|rain|gas
	Target   string  `gorm:"size:16" json:"target"`     // manhole|pump|outfall|household|river
	TargetID uint    `json:"targetId"`
	Unit     string  `gorm:"size:16" json:"unit"`
	Limit    float64 `json:"limit"`
	Lng      float64 `json:"lng"`
	Lat      float64 `json:"lat"`
	Online   bool    `json:"online"`
	Last     float64 `json:"last"`
}

type MonitorReading struct {
	ID      uint      `gorm:"primaryKey"`
	PointID uint      `gorm:"index:idx_mr,priority:1" json:"pointId"`
	TS      time.Time `gorm:"index:idx_mr,priority:2" json:"ts"`
	Value   float64   `json:"value"`
}

// DeviceReading 设备运行时序（电流/振动/温度/频率/压力）
type DeviceReading struct {
	ID       uint      `gorm:"primaryKey"`
	DeviceID uint      `gorm:"index:idx_dr,priority:1" json:"deviceId"`
	Code     string    `gorm:"size:16;index:idx_dr,priority:2" json:"code"`
	TS       time.Time `gorm:"index:idx_dr,priority:3" json:"ts"`
	Value    float64   `json:"value"`
}

// MaintRecord 设备维保记录
type MaintRecord struct {
	Base
	DeviceID uint      `gorm:"index" json:"deviceId"`
	PlantID  uint      `gorm:"index" json:"plantId"`
	Kind     string    `gorm:"size:16" json:"kind"` // 巡检|保养|维修|大修
	Content  string    `gorm:"size:255" json:"content"`
	Operator string    `gorm:"size:32" json:"operator"`
	Cost     float64   `json:"cost"`
	DoneAt   time.Time `json:"doneAt"`
}

func NetworkModels() []any {
	return []any{&DrainZone{}, &Manhole{}, &PipeSegment{}, &PumpStation{}, &Outfall{}, &Household{}, &RuralStation{}, &MonitorPoint{}, &MonitorReading{}, &DeviceReading{}, &MaintRecord{}}
}
