package handler

// 降雨预报产品（T29-D2，审计 A02-2）。
//
// 外部系统推送预报网格和汇水分区面雨量，本服务只保存和按厂站权限查询。
// 不读 dispRainWindow，不定时生成，也不用衰减、同一钟点均值、Z-R 关系或固定比例补雨量。
//
// 表（启动时 AutoMigrate 一次）：
//   - t29d2_forecast_grids：一格一个有效时刻。唯一键 plant_id+run_id+product+valid_unix+i+j。
//   - t29d2_areal_rains：一个汇水分区一个有效时刻。唯一键 plant_id+zone_id+run_id+product+valid_unix。
//
// product：measured 实测 / nwp 数值预报 / radar 雷达短临。
// source：measured 实测 / estimated 预报产品 / seed 演示 / missing 缺测。
// 数值预报和雷达短临即使带数，source 也是 estimated，isDemo 或 source=seed 不得当实测。
// 缺测的 value 为 null。未推送的时次不补数；只有 fillMissing=1 才把缺测时次列成 null。
// valid_unix、issued_unix 是 UTC 秒，查询按这两个整数比较，避免各库时间类型不一致。

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	t29d2ProductMeasured = "measured"
	t29d2ProductNWP      = "nwp"
	t29d2ProductRadar    = "radar"

	t29d2SourceMeasured  = "measured"
	t29d2SourceEstimated = "estimated"
	t29d2SourceSeed      = "seed"
	t29d2SourceMissing   = "missing"

	t29d2LabelMeasured = "实测"
	t29d2LabelNWP      = "数值预报"
	t29d2LabelRadar    = "雷达短临"
	t29d2LabelMissing  = "缺测"

	t29d2UnitMM  = "mm"
	t29d2UnitMMH = "mm/h"

	t29d2GapNone = "none"
	t29d2GapSlot = "slot"

	t29d2GridTable  = "t29d2_forecast_grids"
	t29d2ArealTable = "t29d2_areal_rains"

	t29d2MaxBatch   = 5000
	t29d2MaxRead    = 20000
	t29d2MaxSlots   = 1000
	t29d2MaxRejects = 50
	t29d2MaxWindow  = 72 * time.Hour
	t29d2MaxLeadMin = 20160
)

var (
	t29d2RunIDRe    = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	t29d2SchemaOnce sync.Once
	t29d2ErrTooMany = errors.New("t29d2 too many rows")
)

// t29d2GridCell 预报或实测格点。Value、Dbz 为空表示这一格没有对应的数。
type t29d2GridCell struct {
	ID         uint      `gorm:"primaryKey"`
	PlantID    uint      `gorm:"not null;uniqueIndex:ux_t29d2_grid,priority:1;index:ix_t29d2_grid_q,priority:1"`
	RunID      string    `gorm:"size:64;not null;uniqueIndex:ux_t29d2_grid,priority:2"`
	Product    string    `gorm:"size:16;not null;uniqueIndex:ux_t29d2_grid,priority:3;index:ix_t29d2_grid_q,priority:2"`
	ValidUnix  int64     `gorm:"not null;uniqueIndex:ux_t29d2_grid,priority:4;index:ix_t29d2_grid_q,priority:3"`
	I          int       `gorm:"not null;uniqueIndex:ux_t29d2_grid,priority:5"`
	J          int       `gorm:"not null;uniqueIndex:ux_t29d2_grid,priority:6"`
	ValidTime  time.Time `gorm:"not null"`
	IssuedAt   time.Time
	IssuedUnix int64  `gorm:"not null;index"`
	Source     string `gorm:"size:16;not null"`
	IsDemo     bool
	Provider   string `gorm:"size:64"`
	LeadMin    int
	Lng        float64
	Lat        float64
	Value      *float64
	Unit       string `gorm:"size:8;not null"`
	Dbz        *float64
	CreatedAt  time.Time
}

// t29d2ArealRain 汇水分区面雨量。只存外部推送的分区值，不由格点现算。
type t29d2ArealRain struct {
	ID         uint      `gorm:"primaryKey"`
	PlantID    uint      `gorm:"not null;uniqueIndex:ux_t29d2_areal,priority:1;index:ix_t29d2_areal_q,priority:1"`
	ZoneID     uint      `gorm:"not null;uniqueIndex:ux_t29d2_areal,priority:2"`
	RunID      string    `gorm:"size:64;not null;uniqueIndex:ux_t29d2_areal,priority:3"`
	Product    string    `gorm:"size:16;not null;uniqueIndex:ux_t29d2_areal,priority:4;index:ix_t29d2_areal_q,priority:2"`
	ValidUnix  int64     `gorm:"not null;uniqueIndex:ux_t29d2_areal,priority:5;index:ix_t29d2_areal_q,priority:3"`
	ZoneCode   string    `gorm:"size:32"`
	ValidTime  time.Time `gorm:"not null"`
	IssuedAt   time.Time
	IssuedUnix int64  `gorm:"not null;index"`
	Source     string `gorm:"size:16;not null"`
	IsDemo     bool
	Provider   string `gorm:"size:64"`
	LeadMin    int
	StepMin    int
	Value      *float64
	Unit       string `gorm:"size:8;not null"`
	Gauges     *int
	CreatedAt  time.Time
}

type t29d2PointMeta struct {
	Product    string
	Source     string
	Label      string
	IsDemo     bool
	Assessable bool
	Value      *float64
	AsOf       *time.Time
}

type t29d2RunHead struct {
	PlantID    uint   `gorm:"column:plant_id"`
	RunID      string `gorm:"column:run_id"`
	IssuedUnix int64  `gorm:"column:issued_unix"`
	IsDemo     bool   `gorm:"column:is_demo"`
}

type t29d2Reject struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

type t29d2PushResult struct {
	Accepted int           `json:"accepted"`
	Missing  int           `json:"missing"`
	Rejected int           `json:"rejected"`
	RunID    string        `json:"runId"`
	Product  string        `json:"product"`
	Source   string        `json:"source"`
	Label    string        `json:"label"`
	IsDemo   bool          `json:"isDemo"`
	AsOf     *time.Time    `json:"asOf"`
	Errors   []t29d2Reject `json:"errors,omitempty"`
}

type t29d2GridIn struct {
	PlantID   uint      `json:"plantId"`
	ValidTime time.Time `json:"validTime"`
	LeadMin   *int      `json:"leadMin"`
	I         int       `json:"i"`
	J         int       `json:"j"`
	Lng       float64   `json:"lng"`
	Lat       float64   `json:"lat"`
	Value     *float64  `json:"value"`
	Dbz       *float64  `json:"dbz"`
}

type t29d2GridPush struct {
	RunID    string        `json:"runId"`
	Product  string        `json:"product"`
	Provider string        `json:"provider"`
	IssuedAt time.Time     `json:"issuedAt"`
	Unit     string        `json:"unit"`
	IsDemo   bool          `json:"isDemo"`
	Cells    []t29d2GridIn `json:"cells"`
}

type t29d2ArealIn struct {
	PlantID   uint      `json:"plantId"`
	ZoneID    uint      `json:"zoneId"`
	ZoneCode  string    `json:"zoneCode"`
	ValidTime time.Time `json:"validTime"`
	LeadMin   *int      `json:"leadMin"`
	Value     *float64  `json:"value"`
	Gauges    *int      `json:"gauges"`
}

type t29d2ArealPush struct {
	RunID    string         `json:"runId"`
	Product  string         `json:"product"`
	Provider string         `json:"provider"`
	IssuedAt time.Time      `json:"issuedAt"`
	Unit     string         `json:"unit"`
	StepMin  int            `json:"stepMin"`
	IsDemo   bool           `json:"isDemo"`
	Rows     []t29d2ArealIn `json:"rows"`
}

type t29d2GridOut struct {
	PlantID    uint       `json:"plantId"`
	RunID      string     `json:"runId"`
	Provider   string     `json:"provider"`
	I          int        `json:"i"`
	J          int        `json:"j"`
	Lng        *float64   `json:"lng"`
	Lat        *float64   `json:"lat"`
	ValidTime  time.Time  `json:"validTime"`
	LeadMin    int        `json:"leadMin"`
	Value      *float64   `json:"value"`
	Dbz        *float64   `json:"dbz"`
	Unit       string     `json:"unit"`
	Product    string     `json:"product"`
	Source     string     `json:"source"`
	Label      string     `json:"label"`
	IsDemo     bool       `json:"isDemo"`
	AsOf       *time.Time `json:"asOf"`
	Assessable bool       `json:"assessable"`
}

type t29d2GridResult struct {
	Product    string         `json:"product"`
	Label      string         `json:"label"`
	Source     string         `json:"source"`
	IsDemo     bool           `json:"isDemo"`
	AsOf       *time.Time     `json:"asOf"`
	Assessable bool           `json:"assessable"`
	Unit       string         `json:"unit"`
	GapFill    string         `json:"gapFill"`
	Note       string         `json:"note"`
	Count      int            `json:"count"`
	Missing    int            `json:"missing"`
	Valued     int            `json:"valued"`
	Cells      []t29d2GridOut `json:"cells"`
}

type t29d2ArealPoint struct {
	ValidTime  time.Time  `json:"validTime"`
	LeadMin    int        `json:"leadMin"`
	StepMin    int        `json:"stepMin"`
	Value      *float64   `json:"value"`
	Gauges     *int       `json:"gauges"`
	Unit       string     `json:"unit"`
	Product    string     `json:"product"`
	Source     string     `json:"source"`
	Label      string     `json:"label"`
	IsDemo     bool       `json:"isDemo"`
	AsOf       *time.Time `json:"asOf"`
	Assessable bool       `json:"assessable"`
	RunID      string     `json:"runId"`
	Provider   string     `json:"provider"`
}

type t29d2ArealZone struct {
	PlantID  uint              `json:"plantId"`
	ZoneID   uint              `json:"zoneId"`
	ZoneCode string            `json:"zoneCode"`
	RunID    string            `json:"runId"`
	Provider string            `json:"provider"`
	Points   []t29d2ArealPoint `json:"points"`
}

type t29d2ArealResult struct {
	Product    string           `json:"product"`
	Label      string           `json:"label"`
	Source     string           `json:"source"`
	IsDemo     bool             `json:"isDemo"`
	AsOf       *time.Time       `json:"asOf"`
	Assessable bool             `json:"assessable"`
	Unit       string           `json:"unit"`
	GapFill    string           `json:"gapFill"`
	Note       string           `json:"note"`
	Count      int              `json:"count"`
	Missing    int              `json:"missing"`
	Valued     int              `json:"valued"`
	Zones      []t29d2ArealZone `json:"zones"`
}

type t29d2Batch struct {
	RunID      string
	Product    string
	Provider   string
	Unit       string
	StepMin    int
	IsDemo     bool
	IssuedAt   time.Time
	IssuedUnix int64
}

type t29d2FoldRow struct {
	Source     string
	IsDemo     bool
	Assessable bool
	AsOf       *time.Time
	Unit       string
}

type t29d2Query struct {
	Product  string
	From     time.Time
	To       time.Time
	FromUnix int64
	ToUnix   int64
	RunID    string
	Plants   []uint
	I        *int
	J        *int
	ZoneID   *uint
	Fill     bool
	StepMin  int
	NoScope  bool
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		t29d2Register(a, h)
		t29d2Migrate(h)
	})
}

func t29d2Register(a *gin.RouterGroup, h *H) {
	g := a.Group("/drainage/dispatch/forecast")
	g.GET("/grids", h.t29d2GetGrids)
	g.POST("/grids", h.t29d2PostGrids)
	g.GET("/areal", h.t29d2GetAreal)
	g.POST("/areal", h.t29d2PostAreal)
}

// t29d2Migrate 只在进程启动注册路由时跑一次。测试直接调 t29d2EnsureSchema，避免 Once 绑到别的库。
func t29d2Migrate(h *H) {
	if h == nil || h.DB == nil {
		return
	}
	t29d2SchemaOnce.Do(func() {
		if err := t29d2EnsureSchema(h.DB); err != nil {
			log.Printf("[t29d2] forecast schema: %v", err)
		}
	})
}

func t29d2EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("nil db")
	}
	if err := db.Table(t29d2GridTable).AutoMigrate(&t29d2GridCell{}); err != nil {
		return err
	}
	return db.Table(t29d2ArealTable).AutoMigrate(&t29d2ArealRain{})
}

func t29d2ProductLabel(product string) string {
	switch product {
	case t29d2ProductMeasured:
		return t29d2LabelMeasured
	case t29d2ProductNWP:
		return t29d2LabelNWP
	case t29d2ProductRadar:
		return t29d2LabelRadar
	default:
		return t29d2LabelMissing
	}
}

func t29d2KnownProduct(product string) bool {
	switch product {
	case t29d2ProductMeasured, t29d2ProductNWP, t29d2ProductRadar:
		return true
	default:
		return false
	}
}

func t29d2Clock(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.UTC().Truncate(time.Second)
}

func t29d2CopyFloat(v *float64) *float64 {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

func t29d2CopyInt(v *int) *int {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

// t29d2FromStored 读出时重新核定来源。数值预报和雷达短临不能因为库里写成 measured 就变成实测。
func t29d2FromStored(product, source string, isDemo bool, value *float64, issued time.Time) t29d2PointMeta {
	meta := t29d2PointMeta{Product: product, IsDemo: isDemo, Assessable: false}
	if !t29d2KnownProduct(product) {
		meta.Product = t29d2SourceMissing
		meta.Source = t29d2SourceMissing
		meta.Label = t29d2LabelMissing
		return meta
	}
	if value == nil || source == t29d2SourceMissing {
		meta.Source = t29d2SourceMissing
		meta.Label = t29d2LabelMissing
		return meta
	}
	v := *value
	meta.Value = &v
	if !issued.IsZero() {
		at := issued.UTC()
		meta.AsOf = &at
	}
	if isDemo || source == t29d2SourceSeed {
		meta.IsDemo = true
		meta.Source = t29d2SourceSeed
		meta.Label = t29d2ProductLabel(product)
		return meta
	}
	switch product {
	case t29d2ProductMeasured:
		if source == t29d2SourceMeasured {
			meta.Source = t29d2SourceMeasured
			meta.Label = t29d2LabelMeasured
			meta.Assessable = true
			return meta
		}
		meta.Source = t29d2SourceEstimated
		meta.Label = t29d2LabelMeasured
	case t29d2ProductNWP:
		meta.Source = t29d2SourceEstimated
		meta.Label = t29d2LabelNWP
	case t29d2ProductRadar:
		meta.Source = t29d2SourceEstimated
		meta.Label = t29d2LabelRadar
	}
	return meta
}

func t29d2CleanValue(v *float64) (*float64, string) {
	if v == nil {
		return nil, ""
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
		return nil, "雨量不能为负或非数值"
	}
	return t29d2CopyFloat(v), ""
}

func t29d2CleanDbz(product string, v *float64) (*float64, string) {
	if product != t29d2ProductRadar || v == nil {
		return nil, ""
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < -40 || *v > 100 {
		return nil, "dbz 超出范围"
	}
	return t29d2CopyFloat(v), ""
}

func t29d2Lead(issued, valid time.Time, given *int) (int, string) {
	if given != nil {
		if *given < 0 || *given > t29d2MaxLeadMin {
			return 0, "leadMin 超出范围"
		}
		return *given, ""
	}
	mins := int(valid.Sub(issued) / time.Minute)
	if mins < 0 {
		return 0, ""
	}
	return mins, ""
}

func t29d2StepOK(step int) bool {
	switch step {
	case 5, 10, 15, 30, 60, 180, 360:
		return true
	default:
		return false
	}
}

func t29d2CleanName(raw string, max int) (string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) > max {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return s, true
}

func t29d2NormalizeBatch(runID, product, provider, unit string, issued time.Time, isDemo bool, step int, withStep bool) (t29d2Batch, string) {
	if !t29d2RunIDRe.MatchString(strings.TrimSpace(runID)) {
		return t29d2Batch{}, "runId 不合法"
	}
	if !t29d2KnownProduct(product) {
		return t29d2Batch{}, "product 必须是 measured、nwp 或 radar"
	}
	name, ok := t29d2CleanName(provider, 64)
	if !ok {
		return t29d2Batch{}, "provider 不合法"
	}
	unit = strings.TrimSpace(unit)
	if unit == "" {
		unit = t29d2UnitMM
	}
	if unit != t29d2UnitMM && unit != t29d2UnitMMH {
		return t29d2Batch{}, "unit 必须是 mm 或 mm/h"
	}
	issued = t29d2Clock(issued)
	if issued.IsZero() {
		return t29d2Batch{}, "issuedAt 不能为空"
	}
	if withStep && step != 0 && !t29d2StepOK(step) {
		return t29d2Batch{}, "stepMin 不支持"
	}
	return t29d2Batch{
		RunID:      strings.TrimSpace(runID),
		Product:    product,
		Provider:   name,
		Unit:       unit,
		StepMin:    step,
		IsDemo:     isDemo,
		IssuedAt:   issued,
		IssuedUnix: issued.Unix(),
	}, ""
}

func t29d2BatchView(batch t29d2Batch, valued int) (string, string) {
	if valued == 0 {
		return t29d2SourceMissing, t29d2LabelMissing
	}
	if batch.IsDemo {
		return t29d2SourceSeed, t29d2ProductLabel(batch.Product)
	}
	if batch.Product == t29d2ProductMeasured {
		return t29d2SourceMeasured, t29d2LabelMeasured
	}
	return t29d2SourceEstimated, t29d2ProductLabel(batch.Product)
}

func t29d2WriteIDs(c *gin.Context) []uint {
	src := mw.Get(c).PlantIDs
	out := make([]uint, 0, len(src))
	seen := map[uint]struct{}{}
	for _, id := range src {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func t29d2IDSet(ids []uint) map[uint]struct{} {
	m := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	return m
}

func t29d2FailData(c *gin.Context, status int, msg string, data any) {
	c.AbortWithStatusJSON(status, gin.H{"code": status, "msg": msg, "data": data})
}

func t29d2FailDB(c *gin.Context, err error) {
	if errors.Is(err, t29d2ErrTooMany) {
		resp.Fail(c, http.StatusBadRequest, "结果过多，请缩小时间范围或指定 runId")
		return
	}
	log.Printf("[t29d2] %v", err)
	resp.Fail(c, http.StatusServiceUnavailable, "预报库不可用")
}

func t29d2DB(h *H, c *gin.Context) (*gorm.DB, bool) {
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusServiceUnavailable, "预报库不可用")
		return nil, false
	}
	return h.DB, true
}

func (h *H) t29d2PostGrids(c *gin.Context) {
	db, ok := t29d2DB(h, c)
	if !ok {
		return
	}
	scope := t29d2WriteIDs(c)
	if len(scope) == 0 {
		resp.Fail(c, http.StatusForbidden, "没有厂站数据权限")
		return
	}
	var in t29d2GridPush
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	batch, msg := t29d2NormalizeBatch(in.RunID, in.Product, in.Provider, in.Unit, in.IssuedAt, in.IsDemo, 0, false)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if len(in.Cells) == 0 {
		resp.Fail(c, http.StatusBadRequest, "没有可写入的格点")
		return
	}
	if len(in.Cells) > t29d2MaxBatch {
		resp.Fail(c, http.StatusBadRequest, "单次最多写入 5000 条")
		return
	}
	allow := t29d2IDSet(scope)
	pending := make(map[string]t29d2GridCell, len(in.Cells))
	order := make([]string, 0, len(in.Cells))
	var rejects []t29d2Reject
	rejected := 0
	for i, cell := range in.Cells {
		row, reason := t29d2BuildGrid(batch, cell, allow)
		if reason != "" {
			rejected++
			if len(rejects) < t29d2MaxRejects {
				rejects = append(rejects, t29d2Reject{Index: i, Reason: reason})
			}
			continue
		}
		key := t29d2GridKey(row)
		if _, exists := pending[key]; !exists {
			order = append(order, key)
		}
		pending[key] = row
	}
	result := t29d2PushShell(batch, len(pending), rejected, rejects, t29d2PendingGridMissing(pending))
	if len(pending) == 0 {
		t29d2FailData(c, http.StatusBadRequest, "没有写入任何数据", result)
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		for _, key := range order {
			row := pending[key]
			if err := t29d2UpsertGrid(tx, &row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	resp.OK(c, result)
}

func t29d2PendingGridMissing(rows map[string]t29d2GridCell) int {
	n := 0
	for _, row := range rows {
		if row.Source == t29d2SourceMissing {
			n++
		}
	}
	return n
}

func t29d2PushShell(batch t29d2Batch, accepted, rejected int, rejects []t29d2Reject, missing int) t29d2PushResult {
	source, label := t29d2BatchView(batch, accepted-missing)
	asOf := batch.IssuedAt
	return t29d2PushResult{
		Accepted: accepted,
		Missing:  missing,
		Rejected: rejected,
		RunID:    batch.RunID,
		Product:  batch.Product,
		Source:   source,
		Label:    label,
		IsDemo:   batch.IsDemo,
		AsOf:     &asOf,
		Errors:   rejects,
	}
}

func t29d2GridKey(row t29d2GridCell) string {
	return fmt.Sprintf("%d|%s|%s|%d|%d|%d", row.PlantID, row.RunID, row.Product, row.ValidUnix, row.I, row.J)
}

func t29d2BuildGrid(batch t29d2Batch, cell t29d2GridIn, allow map[uint]struct{}) (t29d2GridCell, string) {
	if _, ok := allow[cell.PlantID]; !ok || cell.PlantID == 0 {
		return t29d2GridCell{}, "厂站不在权限范围"
	}
	valid := t29d2Clock(cell.ValidTime)
	if valid.IsZero() {
		return t29d2GridCell{}, "validTime 不能为空"
	}
	if cell.I < -1000000 || cell.I > 1000000 || cell.J < -1000000 || cell.J > 1000000 {
		return t29d2GridCell{}, "格点行列超出范围"
	}
	if math.IsNaN(cell.Lng) || math.IsInf(cell.Lng, 0) || math.IsNaN(cell.Lat) || math.IsInf(cell.Lat, 0) ||
		cell.Lng < -180 || cell.Lng > 180 || cell.Lat < -90 || cell.Lat > 90 {
		return t29d2GridCell{}, "经纬度超出范围"
	}
	value, msg := t29d2CleanValue(cell.Value)
	if msg != "" {
		return t29d2GridCell{}, msg
	}
	dbz, msg := t29d2CleanDbz(batch.Product, cell.Dbz)
	if msg != "" {
		return t29d2GridCell{}, msg
	}
	lead, msg := t29d2Lead(batch.IssuedAt, valid, cell.LeadMin)
	if msg != "" {
		return t29d2GridCell{}, msg
	}
	meta := t29d2FromStored(batch.Product, "", batch.IsDemo, value, batch.IssuedAt)
	if value == nil {
		meta = t29d2FromStored(batch.Product, t29d2SourceMissing, batch.IsDemo, nil, batch.IssuedAt)
	} else if batch.IsDemo {
		meta = t29d2FromStored(batch.Product, t29d2SourceSeed, true, value, batch.IssuedAt)
	} else if batch.Product == t29d2ProductMeasured {
		meta = t29d2FromStored(batch.Product, t29d2SourceMeasured, false, value, batch.IssuedAt)
	} else {
		meta = t29d2FromStored(batch.Product, t29d2SourceEstimated, false, value, batch.IssuedAt)
	}
	return t29d2GridCell{
		PlantID:    cell.PlantID,
		RunID:      batch.RunID,
		Product:    batch.Product,
		ValidUnix:  valid.Unix(),
		ValidTime:  valid,
		IssuedAt:   batch.IssuedAt,
		IssuedUnix: batch.IssuedUnix,
		I:          cell.I,
		J:          cell.J,
		Lng:        cell.Lng,
		Lat:        cell.Lat,
		Value:      meta.Value,
		Dbz:        dbz,
		Unit:       batch.Unit,
		Source:     meta.Source,
		IsDemo:     meta.IsDemo,
		Provider:   batch.Provider,
		LeadMin:    lead,
	}, ""
}

func t29d2UpsertGrid(tx *gorm.DB, row *t29d2GridCell) error {
	var existing t29d2GridCell
	err := tx.Table(t29d2GridTable).Where(
		"plant_id = ? AND run_id = ? AND product = ? AND valid_unix = ? AND i = ? AND j = ?",
		row.PlantID, row.RunID, row.Product, row.ValidUnix, row.I, row.J,
	).Limit(1).Find(&existing).Error
	if err != nil {
		return err
	}
	if existing.ID == 0 {
		return tx.Table(t29d2GridTable).Create(row).Error
	}
	res := tx.Exec(
		`UPDATE t29d2_forecast_grids SET source = ?, is_demo = ?, provider = ?, issued_at = ?, issued_unix = ?, lead_min = ?, lng = ?, lat = ?, value = ?, unit = ?, dbz = ? WHERE id = ?`,
		row.Source, row.IsDemo, row.Provider, row.IssuedAt, row.IssuedUnix, row.LeadMin, row.Lng, row.Lat, row.Value, row.Unit, row.Dbz, existing.ID,
	)
	// 是否存在由上面的查询确定；MySQL 对内容未变的 UPDATE 返回 0 行仍是成功。
	return res.Error
}

func (h *H) t29d2PostAreal(c *gin.Context) {
	db, ok := t29d2DB(h, c)
	if !ok {
		return
	}
	scope := t29d2WriteIDs(c)
	if len(scope) == 0 {
		resp.Fail(c, http.StatusForbidden, "没有厂站数据权限")
		return
	}
	var in t29d2ArealPush
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	batch, msg := t29d2NormalizeBatch(in.RunID, in.Product, in.Provider, in.Unit, in.IssuedAt, in.IsDemo, in.StepMin, true)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if len(in.Rows) == 0 {
		resp.Fail(c, http.StatusBadRequest, "没有可写入的面雨量")
		return
	}
	if len(in.Rows) > t29d2MaxBatch {
		resp.Fail(c, http.StatusBadRequest, "单次最多写入 5000 条")
		return
	}
	allow := t29d2IDSet(scope)
	zoneIDs := make([]uint, 0, len(in.Rows))
	seenZone := map[uint]struct{}{}
	for _, row := range in.Rows {
		if row.ZoneID == 0 {
			continue
		}
		if _, ok := seenZone[row.ZoneID]; ok {
			continue
		}
		seenZone[row.ZoneID] = struct{}{}
		zoneIDs = append(zoneIDs, row.ZoneID)
	}
	zones, err := t29d2LoadZones(db, zoneIDs, scope)
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	pending := make(map[string]t29d2ArealRain, len(in.Rows))
	order := make([]string, 0, len(in.Rows))
	var rejects []t29d2Reject
	rejected := 0
	for i, row := range in.Rows {
		built, reason := t29d2BuildAreal(batch, row, allow, zones)
		if reason != "" {
			rejected++
			if len(rejects) < t29d2MaxRejects {
				rejects = append(rejects, t29d2Reject{Index: i, Reason: reason})
			}
			continue
		}
		key := t29d2ArealKey(built)
		if _, exists := pending[key]; !exists {
			order = append(order, key)
		}
		pending[key] = built
	}
	missing := 0
	for _, row := range pending {
		if row.Source == t29d2SourceMissing {
			missing++
		}
	}
	result := t29d2PushShell(batch, len(pending), rejected, rejects, missing)
	if len(pending) == 0 {
		t29d2FailData(c, http.StatusBadRequest, "没有写入任何数据", result)
		return
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, key := range order {
			row := pending[key]
			if err := t29d2UpsertAreal(tx, &row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	resp.OK(c, result)
}

func t29d2LoadZones(db *gorm.DB, ids, plants []uint) (map[uint]model.DrainZone, error) {
	out := map[uint]model.DrainZone{}
	if len(ids) == 0 || len(plants) == 0 {
		return out, nil
	}
	var rows []model.DrainZone
	err := db.Select("id", "plant_id", "code").Where("id IN ? AND plant_id IN ?", ids, plants).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

func t29d2ArealKey(row t29d2ArealRain) string {
	return fmt.Sprintf("%d|%d|%s|%s|%d", row.PlantID, row.ZoneID, row.RunID, row.Product, row.ValidUnix)
}

func t29d2BuildAreal(batch t29d2Batch, in t29d2ArealIn, allow map[uint]struct{}, zones map[uint]model.DrainZone) (t29d2ArealRain, string) {
	if _, ok := allow[in.PlantID]; !ok || in.PlantID == 0 {
		return t29d2ArealRain{}, "厂站不在权限范围"
	}
	zone, ok := zones[in.ZoneID]
	if !ok || zone.PlantID != in.PlantID {
		return t29d2ArealRain{}, "分区不在权限范围或不属于该厂"
	}
	code := strings.TrimSpace(in.ZoneCode)
	if code != "" && code != zone.Code {
		return t29d2ArealRain{}, "分区编码与台账不一致"
	}
	if in.Gauges != nil && (*in.Gauges < 0 || *in.Gauges > 100000) {
		return t29d2ArealRain{}, "gauges 超出范围"
	}
	valid := t29d2Clock(in.ValidTime)
	if valid.IsZero() {
		return t29d2ArealRain{}, "validTime 不能为空"
	}
	value, msg := t29d2CleanValue(in.Value)
	if msg != "" {
		return t29d2ArealRain{}, msg
	}
	lead, msg := t29d2Lead(batch.IssuedAt, valid, in.LeadMin)
	if msg != "" {
		return t29d2ArealRain{}, msg
	}
	var meta t29d2PointMeta
	if value == nil {
		meta = t29d2FromStored(batch.Product, t29d2SourceMissing, batch.IsDemo, nil, batch.IssuedAt)
	} else if batch.IsDemo {
		meta = t29d2FromStored(batch.Product, t29d2SourceSeed, true, value, batch.IssuedAt)
	} else if batch.Product == t29d2ProductMeasured {
		meta = t29d2FromStored(batch.Product, t29d2SourceMeasured, false, value, batch.IssuedAt)
	} else {
		meta = t29d2FromStored(batch.Product, t29d2SourceEstimated, false, value, batch.IssuedAt)
	}
	return t29d2ArealRain{
		PlantID:    in.PlantID,
		ZoneID:     zone.ID,
		ZoneCode:   zone.Code,
		RunID:      batch.RunID,
		Product:    batch.Product,
		ValidUnix:  valid.Unix(),
		ValidTime:  valid,
		IssuedAt:   batch.IssuedAt,
		IssuedUnix: batch.IssuedUnix,
		Source:     meta.Source,
		IsDemo:     meta.IsDemo,
		Provider:   batch.Provider,
		LeadMin:    lead,
		StepMin:    batch.StepMin,
		Value:      meta.Value,
		Unit:       batch.Unit,
		Gauges:     t29d2CopyInt(in.Gauges),
	}, ""
}

func t29d2UpsertAreal(tx *gorm.DB, row *t29d2ArealRain) error {
	var existing t29d2ArealRain
	err := tx.Table(t29d2ArealTable).Where(
		"plant_id = ? AND zone_id = ? AND run_id = ? AND product = ? AND valid_unix = ?",
		row.PlantID, row.ZoneID, row.RunID, row.Product, row.ValidUnix,
	).Limit(1).Find(&existing).Error
	if err != nil {
		return err
	}
	if existing.ID == 0 {
		return tx.Table(t29d2ArealTable).Create(row).Error
	}
	res := tx.Exec(
		`UPDATE t29d2_areal_rains SET zone_code = ?, source = ?, is_demo = ?, provider = ?, issued_at = ?, issued_unix = ?, lead_min = ?, step_min = ?, value = ?, unit = ?, gauges = ? WHERE id = ?`,
		row.ZoneCode, row.Source, row.IsDemo, row.Provider, row.IssuedAt, row.IssuedUnix, row.LeadMin, row.StepMin, row.Value, row.Unit, row.Gauges, existing.ID,
	)
	// 不以 RowsAffected 判断未找到，重复推送的无变化更新也是成功。
	return res.Error
}

func t29d2ParseQuery(c *gin.Context, areal bool) (t29d2Query, string) {
	product := strings.TrimSpace(c.Query("product"))
	if !t29d2KnownProduct(product) {
		return t29d2Query{}, "product 必须是 measured、nwp 或 radar"
	}
	from, err := time.Parse(time.RFC3339, strings.TrimSpace(c.Query("from")))
	if err != nil {
		return t29d2Query{}, "from 和 to 需要 RFC3339 时间"
	}
	to, err := time.Parse(time.RFC3339, strings.TrimSpace(c.Query("to")))
	if err != nil {
		return t29d2Query{}, "from 和 to 需要 RFC3339 时间"
	}
	from, to = t29d2Clock(from), t29d2Clock(to)
	if !to.After(from) {
		return t29d2Query{}, "to 必须晚于 from"
	}
	if to.Sub(from) > t29d2MaxWindow {
		return t29d2Query{}, "查询跨度不能超过 72 小时"
	}
	runID := strings.TrimSpace(c.Query("runId"))
	if runID != "" && !t29d2RunIDRe.MatchString(runID) {
		return t29d2Query{}, "runId 不合法"
	}
	fill := c.Query("fillMissing") == "1" || strings.EqualFold(c.Query("fillMissing"), "true")
	step := 0
	if fill {
		step, err = strconv.Atoi(strings.TrimSpace(c.Query("stepMin")))
		if err != nil || !t29d2StepOK(step) {
			return t29d2Query{}, "stepMin 不支持"
		}
		if t29d2SlotCount(from, to, step) > t29d2MaxSlots {
			return t29d2Query{}, "时次过多"
		}
	}
	q := t29d2Query{
		Product:  product,
		From:     from,
		To:       to,
		FromUnix: from.Unix(),
		ToUnix:   to.Unix(),
		RunID:    runID,
		Fill:     fill,
		StepMin:  step,
	}
	if !areal {
		i, iOK, iErr := t29d2QueryInt(c, "i")
		j, jOK, jErr := t29d2QueryInt(c, "j")
		if iErr != nil || jErr != nil {
			return t29d2Query{}, "i 或 j 不合法"
		}
		if iOK {
			q.I = &i
		}
		if jOK {
			q.J = &j
		}
		if fill && (q.I == nil || q.J == nil) {
			return t29d2Query{}, "补缺测时次需要指定 i 和 j"
		}
	} else {
		raw := strings.TrimSpace(c.Query("zoneId"))
		if raw != "" {
			v, err := strconv.ParseUint(raw, 10, 64)
			if err != nil || v == 0 {
				return t29d2Query{}, "zoneId 不合法"
			}
			id := uint(v)
			q.ZoneID = &id
		}
		if fill && q.ZoneID == nil {
			return t29d2Query{}, "补缺测时次需要指定 zoneId"
		}
	}
	plants, bad := t29d2ReadPlants(c)
	if bad {
		return t29d2Query{}, "plantId 不合法"
	}
	q.Plants = plants
	q.NoScope = len(plants) == 0
	if fill && !q.NoScope && len(plants) != 1 {
		return t29d2Query{}, "补缺测时次需要指定一个 plantId"
	}
	return q, ""
}

func t29d2QueryInt(c *gin.Context, name string) (int, bool, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return 0, false, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false, err
	}
	return v, true, nil
}

func t29d2ReadPlants(c *gin.Context) ([]uint, bool) {
	all := t29d2WriteIDs(c)
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return all, false
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || v == 0 {
		return nil, true
	}
	pid := uint(v)
	for _, id := range all {
		if id == pid {
			return []uint{pid}, false
		}
	}
	return nil, false
}

func t29d2SlotCount(from, to time.Time, stepMin int) int {
	step := time.Duration(stepMin) * time.Minute
	n := 0
	for t := from; t.Before(to); t = t.Add(step) {
		n++
		if n > t29d2MaxSlots {
			return n
		}
	}
	return n
}

func t29d2EmptyNote(product string) string {
	return fmt.Sprintf("该时段没有外部推送的%s。缺测保持为空，不用衰减、外推、固定比例或常量回填。", t29d2ProductLabel(product))
}

func t29d2DataNote(demo bool, gap string) string {
	note := "雨量由外部系统推送，本服务不定时生成，也不把数值预报或雷达短临换算成实测。source 为 estimated、seed 或 isDemo 的值不得进入达标率、告警事实和考核汇总。列表以外的时次和格点是缺测，不补值。"
	if demo {
		note += "本响应含演示批次（isDemo=true，source=seed）。"
	}
	if gap == t29d2GapSlot {
		note += "已按 stepMin 列出缺测时次，缺测值为空。"
	}
	return note
}

func t29d2Fold(product, gap string, rows []t29d2FoldRow) (source, label, unit, note string, isDemo, assessable bool, asOf *time.Time, missing, valued int) {
	assessable = len(rows) > 0
	units := map[string]struct{}{}
	var issued []time.Time
	allMeasured := true
	anySeed := false
	anyEstimated := false
	for _, row := range rows {
		if row.Source == t29d2SourceMissing {
			missing++
			assessable = false
		} else {
			valued++
			switch row.Source {
			case t29d2SourceMeasured:
			case t29d2SourceSeed:
				anySeed = true
				allMeasured = false
			default:
				anyEstimated = true
				allMeasured = false
			}
		}
		if !row.Assessable {
			assessable = false
		}
		if row.IsDemo {
			isDemo = true
		}
		if row.Unit != "" {
			units[row.Unit] = struct{}{}
		}
		if row.AsOf != nil {
			issued = append(issued, row.AsOf.UTC())
		}
	}
	switch {
	case valued == 0:
		source, label = t29d2SourceMissing, t29d2LabelMissing
	case anySeed || isDemo:
		source, label = t29d2SourceSeed, t29d2ProductLabel(product)
	case anyEstimated:
		source, label = t29d2SourceEstimated, t29d2ProductLabel(product)
	case allMeasured:
		source, label = t29d2SourceMeasured, t29d2LabelMeasured
	default:
		source, label = t29d2SourceMissing, t29d2LabelMissing
	}
	if source != t29d2SourceMeasured || isDemo || valued == 0 {
		assessable = false
	}
	if len(units) == 1 {
		for u := range units {
			unit = u
		}
	}
	if len(issued) > 0 {
		same := true
		for _, at := range issued[1:] {
			if !at.Equal(issued[0]) {
				same = false
				break
			}
		}
		if same {
			at := issued[0]
			asOf = &at
		}
	}
	if valued == 0 {
		note = t29d2EmptyNote(product)
	} else {
		note = t29d2DataNote(isDemo, gap)
	}
	if gap == t29d2GapSlot && valued == 0 {
		note += "已按 stepMin 列出缺测时次，缺测值为空。"
	}
	return source, label, unit, note, isDemo, assessable, asOf, missing, valued
}

func t29d2PickRuns(heads []t29d2RunHead, onlyRun string) map[uint]t29d2RunHead {
	real := map[uint]t29d2RunHead{}
	demo := map[uint]t29d2RunHead{}
	for _, head := range heads {
		if onlyRun != "" && head.RunID != onlyRun {
			continue
		}
		dst := real
		if head.IsDemo {
			dst = demo
		}
		prev, ok := dst[head.PlantID]
		if !ok || head.IssuedUnix > prev.IssuedUnix || (head.IssuedUnix == prev.IssuedUnix && head.RunID > prev.RunID) {
			dst[head.PlantID] = head
		}
	}
	out := map[uint]t29d2RunHead{}
	for pid, head := range real {
		out[pid] = head
	}
	for pid, head := range demo {
		if _, ok := out[pid]; ok {
			continue
		}
		out[pid] = head
	}
	return out
}

func t29d2GridHeads(db *gorm.DB, q t29d2Query) ([]t29d2RunHead, error) {
	qry := db.Table(t29d2GridTable).
		Select("plant_id, run_id, issued_unix, is_demo").
		Where("plant_id IN ? AND product = ? AND valid_unix >= ? AND valid_unix < ?", q.Plants, q.Product, q.FromUnix, q.ToUnix)
	if q.RunID != "" {
		qry = qry.Where("run_id = ?", q.RunID)
	}
	if q.I != nil {
		qry = qry.Where("i = ?", *q.I)
	}
	if q.J != nil {
		qry = qry.Where("j = ?", *q.J)
	}
	var heads []t29d2RunHead
	err := qry.Group("plant_id, run_id, issued_unix, is_demo").Find(&heads).Error
	return heads, err
}

func t29d2ArealHeads(db *gorm.DB, q t29d2Query) ([]t29d2RunHead, error) {
	qry := db.Table(t29d2ArealTable).
		Select("plant_id, run_id, issued_unix, is_demo").
		Where("plant_id IN ? AND product = ? AND valid_unix >= ? AND valid_unix < ?", q.Plants, q.Product, q.FromUnix, q.ToUnix)
	if q.RunID != "" {
		qry = qry.Where("run_id = ?", q.RunID)
	}
	if q.ZoneID != nil {
		qry = qry.Where("zone_id = ?", *q.ZoneID)
	}
	var heads []t29d2RunHead
	err := qry.Group("plant_id, run_id, issued_unix, is_demo").Find(&heads).Error
	return heads, err
}

func t29d2LoadGridRows(db *gorm.DB, q t29d2Query, picked map[uint]t29d2RunHead) ([]t29d2GridCell, error) {
	out := make([]t29d2GridCell, 0)
	allow := t29d2IDSet(q.Plants)
	for pid, head := range picked {
		if _, ok := allow[pid]; !ok {
			continue
		}
		var part []t29d2GridCell
		qry := db.Table(t29d2GridTable).Where(
			"plant_id = ? AND run_id = ? AND product = ? AND valid_unix >= ? AND valid_unix < ?",
			pid, head.RunID, q.Product, q.FromUnix, q.ToUnix,
		)
		if q.I != nil {
			qry = qry.Where("i = ?", *q.I)
		}
		if q.J != nil {
			qry = qry.Where("j = ?", *q.J)
		}
		if err := qry.Limit(t29d2MaxRead - len(out) + 1).Find(&part).Error; err != nil {
			return nil, err
		}
		out = append(out, part...)
		if len(out) > t29d2MaxRead {
			return nil, t29d2ErrTooMany
		}
	}
	return out, nil
}

func t29d2LoadArealRows(db *gorm.DB, q t29d2Query, picked map[uint]t29d2RunHead) ([]t29d2ArealRain, error) {
	out := make([]t29d2ArealRain, 0)
	allow := t29d2IDSet(q.Plants)
	for pid, head := range picked {
		if _, ok := allow[pid]; !ok {
			continue
		}
		var part []t29d2ArealRain
		qry := db.Table(t29d2ArealTable).Where(
			"plant_id = ? AND run_id = ? AND product = ? AND valid_unix >= ? AND valid_unix < ?",
			pid, head.RunID, q.Product, q.FromUnix, q.ToUnix,
		)
		if q.ZoneID != nil {
			qry = qry.Where("zone_id = ?", *q.ZoneID)
		}
		if err := qry.Limit(t29d2MaxRead - len(out) + 1).Find(&part).Error; err != nil {
			return nil, err
		}
		out = append(out, part...)
		if len(out) > t29d2MaxRead {
			return nil, t29d2ErrTooMany
		}
	}
	return out, nil
}

func t29d2GridView(row t29d2GridCell) t29d2GridOut {
	meta := t29d2FromStored(row.Product, row.Source, row.IsDemo, row.Value, row.IssuedAt)
	lng, lat := row.Lng, row.Lat
	var dbz *float64
	if row.Product == t29d2ProductRadar {
		dbz = t29d2CopyFloat(row.Dbz)
	}
	return t29d2GridOut{
		PlantID:    row.PlantID,
		RunID:      row.RunID,
		Provider:   row.Provider,
		I:          row.I,
		J:          row.J,
		Lng:        &lng,
		Lat:        &lat,
		ValidTime:  t29d2Clock(row.ValidTime),
		LeadMin:    row.LeadMin,
		Value:      meta.Value,
		Dbz:        dbz,
		Unit:       row.Unit,
		Product:    meta.Product,
		Source:     meta.Source,
		Label:      meta.Label,
		IsDemo:     meta.IsDemo,
		AsOf:       meta.AsOf,
		Assessable: meta.Assessable,
	}
}

func t29d2MissingGrid(product string, at time.Time, i, j int, sample *t29d2GridCell) t29d2GridOut {
	out := t29d2GridOut{
		I:         i,
		J:         j,
		ValidTime: at.UTC(),
		Product:   product,
		Source:    t29d2SourceMissing,
		Label:     t29d2LabelMissing,
	}
	if sample != nil {
		out.PlantID = sample.PlantID
		out.RunID = sample.RunID
		out.Provider = sample.Provider
		out.Unit = sample.Unit
		lng, lat := sample.Lng, sample.Lat
		out.Lng = &lng
		out.Lat = &lat
	}
	return out
}

func t29d2SortGrids(cells []t29d2GridOut) {
	sort.Slice(cells, func(i, j int) bool { return t29d2GridLess(cells[i], cells[j]) })
}

func t29d2GridLess(a, b t29d2GridOut) bool {
	if a.PlantID != b.PlantID {
		return a.PlantID < b.PlantID
	}
	if !a.ValidTime.Equal(b.ValidTime) {
		return a.ValidTime.Before(b.ValidTime)
	}
	if a.I != b.I {
		return a.I < b.I
	}
	return a.J < b.J
}

func t29d2GridFold(cells []t29d2GridOut) []t29d2FoldRow {
	rows := make([]t29d2FoldRow, 0, len(cells))
	for _, cell := range cells {
		rows = append(rows, t29d2FoldRow{
			Source: cell.Source, IsDemo: cell.IsDemo, Assessable: cell.Assessable, AsOf: cell.AsOf, Unit: cell.Unit,
		})
	}
	return rows
}

func t29d2FinishGrid(product, gap string, cells []t29d2GridOut) t29d2GridResult {
	if cells == nil {
		cells = []t29d2GridOut{}
	}
	source, label, unit, note, isDemo, assessable, asOf, missing, valued := t29d2Fold(product, gap, t29d2GridFold(cells))
	return t29d2GridResult{
		Product:    product,
		Label:      label,
		Source:     source,
		IsDemo:     isDemo,
		AsOf:       asOf,
		Assessable: assessable,
		Unit:       unit,
		GapFill:    gap,
		Note:       note,
		Count:      len(cells),
		Missing:    missing,
		Valued:     valued,
		Cells:      cells,
	}
}

func (h *H) t29d2GetGrids(c *gin.Context) {
	db, ok := t29d2DB(h, c)
	if !ok {
		return
	}
	q, msg := t29d2ParseQuery(c, false)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if q.NoScope {
		out := t29d2FinishGrid(q.Product, t29d2GapNone, nil)
		out.Note = "没有可查看的厂站，按缺测返回。"
		out.Source = t29d2SourceMissing
		out.Label = t29d2LabelMissing
		resp.OK(c, out)
		return
	}
	heads, err := t29d2GridHeads(db, q)
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	picked := t29d2PickRuns(heads, q.RunID)
	rows, err := t29d2LoadGridRows(db, q, picked)
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	if !q.Fill {
		cells := make([]t29d2GridOut, 0, len(rows))
		for _, row := range rows {
			cells = append(cells, t29d2GridView(row))
		}
		t29d2SortGrids(cells)
		resp.OK(c, t29d2FinishGrid(q.Product, t29d2GapNone, cells))
		return
	}
	cells := t29d2FillGrid(q, rows)
	resp.OK(c, t29d2FinishGrid(q.Product, t29d2GapSlot, cells))
}

func t29d2FillGrid(q t29d2Query, rows []t29d2GridCell) []t29d2GridOut {
	if len(q.Plants) != 1 || q.I == nil || q.J == nil || !t29d2StepOK(q.StepMin) {
		return nil
	}
	bySlot := map[int64]t29d2GridCell{}
	var sample *t29d2GridCell
	for i := range rows {
		row := &rows[i]
		if row.PlantID != q.Plants[0] || row.Product != q.Product || row.I != *q.I || row.J != *q.J ||
			row.ValidUnix < q.FromUnix || row.ValidUnix >= q.ToUnix || (q.RunID != "" && row.RunID != q.RunID) {
			continue
		}
		if sample == nil || rows[i].IssuedUnix > sample.IssuedUnix {
			sample = &rows[i]
		}
		bySlot[rows[i].ValidUnix] = rows[i]
	}
	step := time.Duration(q.StepMin) * time.Minute
	out := make([]t29d2GridOut, 0)
	for at := q.From; at.Before(q.To); at = at.Add(step) {
		if row, ok := bySlot[at.Unix()]; ok {
			out = append(out, t29d2GridView(row))
			delete(bySlot, at.Unix())
			continue
		}
		missing := t29d2MissingGrid(q.Product, at, *q.I, *q.J, sample)
		missing.PlantID = q.Plants[0]
		out = append(out, missing)
	}
	for _, row := range bySlot {
		out = append(out, t29d2GridView(row))
	}
	t29d2SortGrids(out)
	return out
}

func t29d2ArealView(row t29d2ArealRain) t29d2ArealPoint {
	meta := t29d2FromStored(row.Product, row.Source, row.IsDemo, row.Value, row.IssuedAt)
	return t29d2ArealPoint{
		ValidTime:  t29d2Clock(row.ValidTime),
		LeadMin:    row.LeadMin,
		StepMin:    row.StepMin,
		Value:      meta.Value,
		Gauges:     t29d2CopyInt(row.Gauges),
		Unit:       row.Unit,
		Product:    meta.Product,
		Source:     meta.Source,
		Label:      meta.Label,
		IsDemo:     meta.IsDemo,
		AsOf:       meta.AsOf,
		Assessable: meta.Assessable,
		RunID:      row.RunID,
		Provider:   row.Provider,
	}
}

func t29d2MissingAreal(product string, at time.Time, step int, sample *t29d2ArealRain) t29d2ArealPoint {
	out := t29d2ArealPoint{
		ValidTime: at.UTC(),
		StepMin:   step,
		Product:   product,
		Source:    t29d2SourceMissing,
		Label:     t29d2LabelMissing,
	}
	if sample != nil {
		out.RunID = sample.RunID
		out.Provider = sample.Provider
		out.Unit = sample.Unit
		out.StepMin = sample.StepMin
		if step > 0 {
			out.StepMin = step
		}
	}
	return out
}

func t29d2FindZone(db *gorm.DB, id uint, plants []uint) (model.DrainZone, bool, error) {
	var zone model.DrainZone
	err := db.Select("id", "plant_id", "code").Where("id = ? AND plant_id IN ?", id, plants).Limit(1).Find(&zone).Error
	if err != nil {
		return zone, false, err
	}
	return zone, zone.ID != 0, nil
}

func (h *H) t29d2GetAreal(c *gin.Context) {
	db, ok := t29d2DB(h, c)
	if !ok {
		return
	}
	q, msg := t29d2ParseQuery(c, true)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if q.NoScope {
		out := t29d2FinishAreal(q.Product, t29d2GapNone, nil)
		out.Note = "没有可查看的厂站，按缺测返回。"
		out.Source = t29d2SourceMissing
		out.Label = t29d2LabelMissing
		resp.OK(c, out)
		return
	}
	var zone model.DrainZone
	if q.ZoneID != nil {
		found, okZone, err := t29d2FindZone(db, *q.ZoneID, q.Plants)
		if err != nil {
			t29d2FailDB(c, err)
			return
		}
		if !okZone {
			out := t29d2FinishAreal(q.Product, t29d2GapNone, nil)
			out.Note = "分区不在权限范围或没有台账，按缺测返回。"
			out.Source = t29d2SourceMissing
			out.Label = t29d2LabelMissing
			resp.OK(c, out)
			return
		}
		zone = found
		// 分区台账先按 PlantIDs 授权，再把产品查询收窄到该分区所属的单厂站。
		q.Plants = []uint{zone.PlantID}
	}
	heads, err := t29d2ArealHeads(db, q)
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	picked := t29d2PickRuns(heads, q.RunID)
	rows, err := t29d2LoadArealRows(db, q, picked)
	if err != nil {
		t29d2FailDB(c, err)
		return
	}
	zones := t29d2GroupAreal(q, zone, rows)
	gap := t29d2GapNone
	if q.Fill {
		gap = t29d2GapSlot
	}
	resp.OK(c, t29d2FinishAreal(q.Product, gap, zones))
}

func t29d2GroupAreal(q t29d2Query, zone model.DrainZone, rows []t29d2ArealRain) []t29d2ArealZone {
	if q.Fill {
		points := t29d2FillAreal(q, rows)
		runID, provider := "", ""
		if len(rows) > 0 {
			runID, provider = rows[0].RunID, rows[0].Provider
		}
		code, plant := zone.Code, zone.PlantID
		if code == "" && len(rows) > 0 {
			code, plant = rows[0].ZoneCode, rows[0].PlantID
		}
		return []t29d2ArealZone{{
			PlantID:  plant,
			ZoneID:   *q.ZoneID,
			ZoneCode: code,
			RunID:    runID,
			Provider: provider,
			Points:   points,
		}}
	}
	grouped := map[uint]*t29d2ArealZone{}
	order := make([]uint, 0)
	for _, row := range rows {
		slot, ok := grouped[row.ZoneID]
		if !ok {
			slot = &t29d2ArealZone{
				PlantID:  row.PlantID,
				ZoneID:   row.ZoneID,
				ZoneCode: row.ZoneCode,
				RunID:    row.RunID,
				Provider: row.Provider,
				Points:   []t29d2ArealPoint{},
			}
			grouped[row.ZoneID] = slot
			order = append(order, row.ZoneID)
		}
		slot.Points = append(slot.Points, t29d2ArealView(row))
	}
	if q.ZoneID != nil {
		if _, ok := grouped[*q.ZoneID]; !ok {
			return []t29d2ArealZone{{
				PlantID:  zone.PlantID,
				ZoneID:   zone.ID,
				ZoneCode: zone.Code,
				Points:   []t29d2ArealPoint{},
			}}
		}
	}
	out := make([]t29d2ArealZone, 0, len(order))
	for _, id := range order {
		slot := grouped[id]
		t29d2SortAreal(slot.Points)
		out = append(out, *slot)
	}
	t29d2SortZones(out)
	return out
}

func t29d2FillAreal(q t29d2Query, rows []t29d2ArealRain) []t29d2ArealPoint {
	if len(q.Plants) != 1 || q.ZoneID == nil || !t29d2StepOK(q.StepMin) {
		return nil
	}
	bySlot := map[int64]t29d2ArealRain{}
	var sample *t29d2ArealRain
	for i := range rows {
		row := &rows[i]
		if row.PlantID != q.Plants[0] || row.ZoneID != *q.ZoneID || row.Product != q.Product ||
			row.ValidUnix < q.FromUnix || row.ValidUnix >= q.ToUnix || (q.RunID != "" && row.RunID != q.RunID) {
			continue
		}
		if sample == nil || rows[i].IssuedUnix > sample.IssuedUnix {
			sample = &rows[i]
		}
		bySlot[rows[i].ValidUnix] = rows[i]
	}
	step := time.Duration(q.StepMin) * time.Minute
	out := make([]t29d2ArealPoint, 0)
	for at := q.From; at.Before(q.To); at = at.Add(step) {
		if row, ok := bySlot[at.Unix()]; ok {
			out = append(out, t29d2ArealView(row))
			delete(bySlot, at.Unix())
			continue
		}
		out = append(out, t29d2MissingAreal(q.Product, at, q.StepMin, sample))
	}
	for _, row := range bySlot {
		out = append(out, t29d2ArealView(row))
	}
	t29d2SortAreal(out)
	return out
}

func t29d2SortAreal(points []t29d2ArealPoint) {
	sort.Slice(points, func(i, j int) bool { return points[i].ValidTime.Before(points[j].ValidTime) })
}

func t29d2SortZones(zones []t29d2ArealZone) {
	sort.Slice(zones, func(i, j int) bool {
		if zones[i].PlantID != zones[j].PlantID {
			return zones[i].PlantID < zones[j].PlantID
		}
		return zones[i].ZoneID < zones[j].ZoneID
	})
}

func t29d2ArealFold(zones []t29d2ArealZone) []t29d2FoldRow {
	rows := []t29d2FoldRow{}
	for _, zone := range zones {
		for _, point := range zone.Points {
			rows = append(rows, t29d2FoldRow{
				Source: point.Source, IsDemo: point.IsDemo, Assessable: point.Assessable, AsOf: point.AsOf, Unit: point.Unit,
			})
		}
	}
	return rows
}

func t29d2FinishAreal(product, gap string, zones []t29d2ArealZone) t29d2ArealResult {
	if zones == nil {
		zones = []t29d2ArealZone{}
	}
	source, label, unit, note, isDemo, assessable, asOf, missing, valued := t29d2Fold(product, gap, t29d2ArealFold(zones))
	return t29d2ArealResult{
		Product:    product,
		Label:      label,
		Source:     source,
		IsDemo:     isDemo,
		AsOf:       asOf,
		Assessable: assessable,
		Unit:       unit,
		GapFill:    gap,
		Note:       note,
		Count:      len(t29d2ArealFold(zones)),
		Missing:    missing,
		Valued:     valued,
		Zones:      zones,
	}
}
