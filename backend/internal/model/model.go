// Package model 核心数据模型（MySQL 为主库）
package model

import "time"

type Base struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Org 组织树：集团 → 区域 → 厂站
type Org struct {
	Base
	ParentID uint    `gorm:"index" json:"parentId"`
	Path     string  `gorm:"size:255;index" json:"path"` // 物化路径 /1/3/12/，用于数据权限范围查询
	Code     string  `gorm:"size:64;uniqueIndex" json:"code"`
	Name     string  `gorm:"size:128" json:"name"`
	Type     string  `gorm:"size:16" json:"type"` // group|region|plant|station
	Lng      float64 `json:"lng"`
	Lat      float64 `json:"lat"`
	Sort     int     `json:"sort"`
	Children []*Org  `gorm:"-" json:"children,omitempty"`
}

// Plant 污水厂档案
type Plant struct {
	Base
	OrgID       uint    `gorm:"uniqueIndex" json:"orgId"`
	BizType     string  `gorm:"size:24;index" json:"bizType"` // 业务类型：wwtp|water_supply|hydro|rural（空值兼容按 wwtp）
	Name        string  `gorm:"size:128" json:"name"`
	ShortName   string  `gorm:"size:64" json:"shortName"`
	Capacity    float64 `json:"capacity"`                // 设计规模 万m³/d
	Process     string  `gorm:"size:64" json:"process"`  // 工艺路线：AAO_DEEP|MBR|MBBR_IFAS|AGS
	Standard    string  `gorm:"size:64" json:"standard"` // 排放标准
	District    string  `gorm:"size:64" json:"district"`
	BuiltYear   int     `json:"builtYear"`
	Status      string  `gorm:"size:16" json:"status"`
	SludgeRoute string  `gorm:"size:64" json:"sludgeRoute"`
}

// ProcessUnit 工艺单元（孪生模型挂接点）
type ProcessUnit struct {
	Base
	PlantID  uint   `gorm:"index" json:"plantId"`
	Code     string `gorm:"size:64" json:"code"`
	Name     string `gorm:"size:64" json:"name"`
	Stage    string `gorm:"size:32" json:"stage"`     // 预处理|生物处理|深度处理|消毒|污泥|除臭
	ModelRef string `gorm:"size:128" json:"modelRef"` // glTF 节点名
	Sort     int    `json:"sort"`
}

type Device struct {
	Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	UnitID      uint    `gorm:"index" json:"unitId"`
	Code        string  `gorm:"size:64;index" json:"code"`
	Name        string  `gorm:"size:128" json:"name"`
	StationID   uint    `gorm:"index" json:"stationId"`        // 非 0 表示属于泵站/农污站
	StationType string  `gorm:"size:16" json:"stationType"`    // plant|pump|rural
	Category    string  `gorm:"size:32;index" json:"category"` // 鼓风机|水泵|搅拌器|加药泵|离心机|仪表...
	Model       string  `gorm:"size:64" json:"model"`
	Maker       string  `gorm:"size:64" json:"maker"`
	PowerKW     float64 `json:"powerKw"`
	InstallYear int     `json:"installYear"`
	Critical    bool    `json:"critical"`
	Status      string  `gorm:"size:16" json:"status"` // running|stopped|fault|maintain
	Health      float64 `json:"health"`
	RunHours    float64 `json:"runHours"`
}

type Role struct {
	Base
	Code  string `gorm:"size:32;uniqueIndex" json:"code"`
	Name  string `gorm:"size:64" json:"name"`
	Perms string `gorm:"type:text" json:"perms"` // 逗号分隔的导航/操作权限码，* 表示全部
}

type User struct {
	Base
	Username     string `gorm:"size:64;uniqueIndex" json:"username"`
	Password     string `gorm:"size:128" json:"-"`
	Name         string `gorm:"size:64" json:"name"`
	RoleID       uint   `json:"roleId"`
	OrgID        uint   `json:"orgId"` // 数据权限根节点
	TokenVersion uint   `gorm:"not null;default:0" json:"-"`
	Role         *Role  `gorm:"-" json:"role,omitempty"`
}

// NavItem 一级/二级导航，status=reserved 表示预留（供水/水利）
type NavItem struct {
	Base
	ParentID uint       `gorm:"index" json:"parentId"`
	Code     string     `gorm:"size:64;uniqueIndex" json:"code"`
	Name     string     `gorm:"size:64" json:"name"`
	NameEn   string     `gorm:"size:64" json:"nameEn"`
	Desc     string     `gorm:"size:255" json:"desc"`
	Icon     string     `gorm:"size:32" json:"icon"`
	Path     string     `gorm:"size:128" json:"path"`
	Level    int        `json:"level"`
	Status   string     `gorm:"size:16" json:"status"` // enabled|reserved|building
	AIModels int        `json:"aiModels"`
	Sort     int        `json:"sort"`
	Children []*NavItem `gorm:"-" json:"children,omitempty"`
}

// MetricDef 指标语义层：AI 只能引用这里登记的指标
type MetricDef struct {
	Base
	Code     string  `gorm:"size:64;uniqueIndex" json:"code"`
	Name     string  `gorm:"size:64" json:"name"`
	Unit     string  `gorm:"size:16" json:"unit"`
	Category string  `gorm:"size:32" json:"category"`
	Agg      string  `gorm:"size:8" json:"agg"` // 默认聚合 sum|avg|max|min
	Synonyms string  `gorm:"size:255" json:"synonyms"`
	Limit    float64 `json:"limit"` // 标准限值（0 表示无）
}

// MetricPoint 时序点（演示存 MySQL；生产走 TDengine，见 internal/ts）
type MetricPoint struct {
	ID      uint      `gorm:"primaryKey" json:"-"`
	PlantID uint      `gorm:"index:idx_mp,priority:1" json:"plantId"`
	Code    string    `gorm:"size:64;index:idx_mp,priority:2" json:"code"`
	TS      time.Time `gorm:"index:idx_mp,priority:3" json:"ts"`
	Value   float64   `json:"value"`
}

type Alarm struct {
	Base
	PlantID   uint       `gorm:"index" json:"plantId"`
	OrgPath   string     `gorm:"size:255;index" json:"-"`
	Level     int        `json:"level"`                   // 1 紧急 2 重要 3 一般
	Category  string     `gorm:"size:32" json:"category"` // 水质|设备|工艺|安全|能耗
	Source    string     `gorm:"size:16" json:"source"`   // rule|ai|video
	Title     string     `gorm:"size:255" json:"title"`
	Content   string     `gorm:"type:text" json:"content"`
	Evidence  string     `gorm:"type:text" json:"evidence"` // AI 证据引用（JSON）
	Status    string     `gorm:"size:16" json:"status"`     // open|ack|closed
	ClosedAt  *time.Time `json:"closedAt"`
	PlantName string     `gorm:"-" json:"plantName,omitempty"`
}

type WorkOrder struct {
	Base
	Code      string     `gorm:"size:32;uniqueIndex" json:"code"`
	PlantID   uint       `gorm:"index" json:"plantId"`
	OrgPath   string     `gorm:"size:255;index" json:"-"`
	AlarmID   uint       `json:"alarmId"`
	Type      string     `gorm:"size:32" json:"type"` // 维修|巡检|保养|工艺调整|安全
	Title     string     `gorm:"size:255" json:"title"`
	Content   string     `gorm:"type:text" json:"content"`
	Priority  int        `json:"priority"`
	Status    string     `gorm:"size:16" json:"status"` // draft|pending|processing|review|done
	Assignee  string     `gorm:"size:64" json:"assignee"`
	Creator   string     `gorm:"size:64" json:"creator"`
	FromAI    bool       `json:"fromAi"`
	DueAt     *time.Time `json:"dueAt"`
	PlantName string     `gorm:"-" json:"plantName,omitempty"`
}

type AIModel struct {
	Base
	Code      string  `gorm:"size:64;uniqueIndex" json:"code"`
	Name      string  `gorm:"size:128" json:"name"`
	Nav1      string  `gorm:"size:32" json:"nav1"`
	Nav2      string  `gorm:"size:32" json:"nav2"`
	Type      string  `gorm:"size:32" json:"type"`
	Algorithm string  `gorm:"size:255" json:"algorithm"`
	Inputs    string  `gorm:"size:255" json:"inputs"`
	Outputs   string  `gorm:"size:255" json:"outputs"`
	Scene     string  `gorm:"size:255" json:"scene"`
	Phase     string  `gorm:"size:16" json:"phase"`
	Status    string  `gorm:"size:16" json:"status"` // online|training|planned
	Accuracy  float64 `json:"accuracy"`
}

// ReportTemplate AI 自定义报表模板（保存的是 DSL，而非 SQL）
type ReportTemplate struct {
	Base
	Name    string `gorm:"size:128" json:"name"`
	Prompt  string `gorm:"type:text" json:"prompt"`
	DSL     string `gorm:"type:text" json:"dsl"`
	Creator string `gorm:"size:64" json:"creator"`
}

func All() []any {
	return append([]any{&Org{}, &Plant{}, &ProcessUnit{}, &Device{}, &Role{}, &User{}, &NavItem{}, &MetricDef{}, &MetricPoint{}, &Alarm{}, &WorkOrder{}, &AIModel{}, &ReportTemplate{}}, NetworkModels()...)
}
