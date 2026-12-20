package handler

// T42-04 供水管网真实工程画像校准与外部 GIS CSV 质检工作台
// 1. 外部 GIS CSV 质检引擎（RFC 4180 解析、deleted=1 软删过滤、WKT 包围盒解析、跨省坐标防污染 HTTP 400 硬门禁）
// 2. 苏州现网 sup_pipes 工程画像扩展台账与老旧/高风险管段一键派发改造工单
// 3. 安全校准函数 PolishT42PipeGisDemoData（空库守卫 + 严禁改动 PathJSON/FromNode/ToNode 坐标与拓扑 + 标杆基线对照）

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() { AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT42PipeGis(a) }) }

const (
	t42PipeSuzhouLonMin = 119.8
	t42PipeSuzhouLonMax = 121.5
	t42PipeSuzhouLatMin = 30.7
	t42PipeSuzhouLatMax = 32.1
)

var (
	t42PipeSeq uint32

	t42PipeMaterialMap = map[string]string{
		"1":  "PE管",
		"2":  "PVC管",
		"3":  "混凝土管",
		"4":  "镀锌钢管",
		"5":  "铸铁管",
		"6":  "钢管",
		"7":  "PPR管",
		"8":  "玻璃钢管",
		"11": "球墨铸铁管",
	}

	t42PipeLayWayMap = map[string]string{
		"1": "管沟",
		"2": "直埋",
		"3": "顶管",
		"4": "架空",
	}

	t42PipeErrAlreadyDispatched = errors.New("该管段已派发改造工单，不可重复生单")
)

// ---------------------------------------------------------------- GORM 模型

// T42PipeGisBatch 外部 GIS CSV 质检审计与标杆基线批次
type T42PipeGisBatch struct {
	model.Base
	BatchCode        string  `gorm:"size:64;uniqueIndex" json:"batchCode"`
	SourceName       string  `gorm:"size:128" json:"sourceName"`
	TotalRows        int     `json:"totalRows"`
	DeletedRows      int     `json:"deletedRows"`
	ActiveRows       int     `json:"activeRows"`
	TotalLengthKm    float64 `json:"totalLengthKm"`
	UniqueNodeCount  int     `json:"uniqueNodeCount"`
	DnDistJson       string  `gorm:"type:text" json:"dnDistJson"`
	MaterialDistJson string  `gorm:"type:text" json:"materialDistJson"`
	LayWayDistJson   string  `gorm:"type:text" json:"layWayDistJson"`
	MedianLengthM    float64 `json:"medianLengthM"`
	P90LengthM       float64 `json:"p90LengthM"`
	DepthP50M        float64 `json:"depthP50M"`
	DepthP90M        float64 `json:"depthP90M"`
	LonMin           float64 `json:"lonMin"`
	LonMax           float64 `json:"lonMax"`
	LatMin           float64 `json:"latMin"`
	LatMax           float64 `json:"latMax"`
	InSuzhouBbox     bool    `json:"inSuzhouBbox"`
	Mode             string  `gorm:"size:24;index" json:"mode"` // audit|blocked|benchmark
	AuditNote        string  `gorm:"size:512" json:"auditNote"`
	Creator          string  `gorm:"size:64" json:"creator"`
}

func (T42PipeGisBatch) TableName() string { return "t42_pipe_gis_batches" }

// T42PipeGisProfile 苏州现网 sup_pipes 扩展 GIS 工程画像
type T42PipeGisProfile struct {
	model.Base
	PipeID          uint    `gorm:"uniqueIndex" json:"pipeId"`
	PipeCode        string  `gorm:"size:64;index" json:"pipeCode"`
	PipeName        string  `gorm:"size:128" json:"pipeName"`
	PlantID         uint    `gorm:"index" json:"plantId"`
	Diameter        int     `json:"diameter"`
	Material        string  `gorm:"size:48" json:"material"`
	BuiltYear       int     `json:"builtYear"`
	LayWay          string  `gorm:"size:32" json:"layWay"` // 直埋|管沟|顶管
	BurialDepthM    float64 `json:"burialDepthM"`
	LengthM         float64 `json:"lengthM"`
	PressZone       string  `gorm:"size:24" json:"pressZone"`
	IsOldPipe       bool    `json:"isOldPipe"`
	HealthRiskScore float64 `json:"healthRiskScore"`
	RenovateAdvice  string  `gorm:"size:255" json:"renovateAdvice"`
	WorkOrderID     uint    `gorm:"index" json:"workOrderId"`
	WorkOrderCode   string  `gorm:"size:48" json:"workOrderCode"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T42PipeGisProfile) TableName() string { return "t42_pipe_gis_profiles" }

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT42PipeGis(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		_ = h.DB.AutoMigrate(&T42PipeGisBatch{}, &T42PipeGisProfile{})
	}
	g := a.Group("/biz/t42-pipe-gis", h.bizAudit(), h.bizLoad(), bizMenuGuard("archive"))
	needWrite := bizNeedAny("archive.household.edit", "data.quality.fix")
	bizR(g, "GET", "/batches", "GIS质检批次台账", h.t42PipeBatches)
	bizR(g, "POST", "/inspect-csv", "外部GIS CSV质检与防污染校验", needWrite, h.t42PipeInspectCSV)
	bizR(g, "GET", "/profiles", "现网管道GIS工程画像台账", h.t42PipeProfiles)
	bizR(g, "PUT", "/profiles/:id", "维护管道GIS工程画像", needWrite, h.t42PipeProfileUpdate)
	bizR(g, "POST", "/profiles/:id/to-wo", "高风险管道一键派发改造工单", needWrite, h.t42PipeProfileToWO)
	bizR(g, "POST", "/calibrate", "执行现网管道工程画像校准", needWrite, h.t42PipeCalibrate)
}

// ---------------------------------------------------------------- 基础辅助

func t42PipeID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		t42PipeErr(c, http.StatusBadRequest, "参数 ID 无效")
		return 0, false
	}
	return uint(v), true
}

func t42PipeBind(c *gin.Context, v any) bool {
	return c.ShouldBindJSON(v) == nil
}

func t42PipeErr(c *gin.Context, code int, msg string) {
	resp.Fail(c, code, msg)
}

func t42PipePlantOK(c *gin.Context, pid uint) bool {
	return bizHasPlant(mw.Get(c), pid)
}

func t42PipeTrunc(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t42PipeRound(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t42PipeNextCode(prefix string) string {
	n := atomic.AddUint32(&t42PipeSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t42PipeActorName(b *bizCtx) string {
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	return "系统"
}

func t42PipePlantOrgPath(tx *gorm.DB, pid uint) string {
	var o model.Org
	tx.Joins("JOIN plants ON plants.org_id = orgs.id").Where("plants.id = ?", pid).Limit(1).Find(&o)
	return o.Path
}

// ---------------------------------------------------------------- CSV / WKT 质检核心引擎

type t42PipePoint struct {
	Lon float64
	Lat float64
}

func t42PipeParseWKT(wkt string) []t42PipePoint {
	s := strings.TrimSpace(wkt)
	if s == "" {
		return nil
	}
	upper := strings.ToUpper(s)
	if !strings.Contains(upper, "LINESTRING") && !strings.Contains(upper, "POINT") {
		return nil
	}
	start := strings.IndexByte(s, '(')
	end := strings.LastIndexByte(s, ')')
	if start < 0 || end <= start {
		return nil
	}
	body := s[start+1 : end]
	body = strings.ReplaceAll(body, "(", " ")
	body = strings.ReplaceAll(body, ")", " ")
	parts := strings.Split(body, ",")
	pts := make([]t42PipePoint, 0, len(parts))
	for _, seg := range parts {
		fields := strings.Fields(strings.TrimSpace(seg))
		if len(fields) < 2 {
			continue
		}
		lon, err1 := strconv.ParseFloat(fields[0], 64)
		lat, err2 := strconv.ParseFloat(fields[1], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if math.IsNaN(lon) || math.IsNaN(lat) || lon < -180 || lon > 180 || lat < -90 || lat > 90 {
			continue
		}
		pts = append(pts, t42PipePoint{Lon: lon, Lat: lat})
	}
	return pts
}

func t42PipeQuantile(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	if q <= 0 {
		return sorted[0]
	}
	if q >= 1 {
		return sorted[n-1]
	}
	pos := q * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func t42PipeTranslateMaterial(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "未知材质"
	}
	if mapped, ok := t42PipeMaterialMap[v]; ok {
		return mapped
	}
	return t42PipeTrunc(v, 32)
}

func t42PipeTranslateLayWay(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "未知"
	}
	if mapped, ok := t42PipeLayWayMap[v]; ok {
		return mapped
	}
	return t42PipeTrunc(v, 24)
}

func t42PipeNormalizeDN(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "未知管径"
	}
	upper := strings.ToUpper(v)
	if strings.HasPrefix(upper, "DN") {
		numStr := strings.TrimSpace(upper[2:])
		if f, err := strconv.ParseFloat(numStr, 64); err == nil && f > 0 {
			return fmt.Sprintf("DN%d", int(math.Round(f)))
		}
		return t42PipeTrunc(upper, 24)
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
		return fmt.Sprintf("DN%d", int(math.Round(f)))
	}
	return t42PipeTrunc(v, 24)
}

func t42PipeCol(rec []string, idx map[string]int, names ...string) string {
	for _, name := range names {
		if i, ok := idx[name]; ok && i >= 0 && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
	}
	return ""
}

func t42PipeParsePositiveFloat(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return v, true
}

func t42PipeExtractDepths(rec []string, idx map[string]int) []float64 {
	var out []float64
	hasWellCol := false
	for _, k := range []string{"start_well_deep", "end_well_deep", "burial_depth", "burial_depth_m", "depth"} {
		if _, ok := idx[k]; ok {
			hasWellCol = true
			if v, ok := t42PipeParsePositiveFloat(t42PipeCol(rec, idx, k)); ok && v <= 20 {
				out = append(out, v)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	// 若 well_deep 为空但有地面高程 start_z / end_z 与管底高程 start_deep / end_deep，取高程差作为埋深
	if sz, ok1 := t42PipeParsePositiveFloat(t42PipeCol(rec, idx, "start_z", "startz")); ok1 {
		if sd, ok2 := t42PipeParsePositiveFloat(t42PipeCol(rec, idx, "start_deep")); ok2 {
			if diff := sz - sd; diff > 0 && diff <= 20 {
				out = append(out, diff)
			}
		}
	}
	if ez, ok1 := t42PipeParsePositiveFloat(t42PipeCol(rec, idx, "end_z", "endz")); ok1 {
		if ed, ok2 := t42PipeParsePositiveFloat(t42PipeCol(rec, idx, "end_deep")); ok2 {
			if diff := ez - ed; diff > 0 && diff <= 20 {
				out = append(out, diff)
			}
		}
	}
	if len(out) > 0 || hasWellCol {
		return out
	}
	// 精简 CSV 若直接用 start_deep / end_deep 表示埋深（无 start_z 且值 <= 15m）
	for _, k := range []string{"start_deep", "end_deep"} {
		if v, ok := t42PipeParsePositiveFloat(t42PipeCol(rec, idx, k)); ok && v <= 15 {
			out = append(out, v)
		}
	}
	return out
}

type t42PipeDistItem struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`
	Pct   float64 `json:"pct"`
}

type t42PipeCsvStats struct {
	Batch             T42PipeGisBatch
	DnDist            []t42PipeDistItem
	MaterialDist      []t42PipeDistItem
	LayWayDist        []t42PipeDistItem
	SoftDeleteRatePct float64
}

func t42PipeDistItems(m map[string]int, total int) []t42PipeDistItem {
	items := make([]t42PipeDistItem, 0, len(m))
	for k, v := range m {
		pct := 0.0
		if total > 0 {
			pct = t42PipeRound(float64(v)*100/float64(total), 2)
		}
		items = append(items, t42PipeDistItem{Name: k, Count: v, Pct: pct})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Name < items[j].Name
	})
	return items
}

func t42PipeInspectCSVData(sourceName, csvContent, creator string) (*t42PipeCsvStats, error) {
	cleaned := strings.TrimPrefix(csvContent, "\uFEFF")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return nil, errors.New("CSV 内容不能为空")
	}
	reader := csv.NewReader(strings.NewReader(cleaned))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("解析 CSV 表头失败: %w", err)
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		k := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
		if k != "" {
			if _, exists := colIdx[k]; !exists {
				colIdx[k] = i
			}
		}
	}
	if len(colIdx) == 0 {
		return nil, errors.New("CSV 表头为空")
	}

	var (
		totalRows   int
		deletedRows int
		activeRows  int
		totalLenM   float64
		lengthsM    []float64
		depthsM     []float64
		nodes       = make(map[string]struct{})
		dnDist      = make(map[string]int)
		matDist     = make(map[string]int)
		layDist     = make(map[string]int)
		hasCoords   bool
		lonMin      = math.MaxFloat64
		lonMax      = -math.MaxFloat64
		latMin      = math.MaxFloat64
		latMax      = -math.MaxFloat64
	)

	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("RFC 4180 CSV 解析失败（第 %d 条附近）: %w", totalRows+1, err)
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		totalRows++

		delVal := t42PipeCol(rec, colIdx, "deleted", "is_deleted")
		if delVal == "1" || strings.EqualFold(delVal, "true") || delVal == "是" {
			deletedRows++
			continue
		}
		activeRows++

		if sp := t42PipeCol(rec, colIdx, "start_point", "from_node"); sp != "" {
			nodes[sp] = struct{}{}
		}
		if ep := t42PipeCol(rec, colIdx, "end_point", "to_node"); ep != "" {
			nodes[ep] = struct{}{}
		}

		dn := t42PipeNormalizeDN(t42PipeCol(rec, colIdx, "ds", "diameter", "dn", "pipe_dn"))
		dnDist[dn]++

		mat := t42PipeTranslateMaterial(t42PipeCol(rec, colIdx, "line_texture", "material", "texture"))
		matDist[mat]++

		lay := t42PipeTranslateLayWay(t42PipeCol(rec, colIdx, "lay_way", "layway"))
		layDist[lay]++

		if lm, ok := t42PipeParsePositiveFloat(t42PipeCol(rec, colIdx, "line_length", "length_m", "length")); ok {
			totalLenM += lm
			lengthsM = append(lengthsM, lm)
		}
		depthsM = append(depthsM, t42PipeExtractDepths(rec, colIdx)...)

		pts := t42PipeParseWKT(t42PipeCol(rec, colIdx, "location", "wkt", "geom", "geometry"))
		for _, pt := range pts {
			hasCoords = true
			if pt.Lon < lonMin {
				lonMin = pt.Lon
			}
			if pt.Lon > lonMax {
				lonMax = pt.Lon
			}
			if pt.Lat < latMin {
				latMin = pt.Lat
			}
			if pt.Lat > latMax {
				latMax = pt.Lat
			}
		}
	}

	if totalRows == 0 {
		return nil, errors.New("CSV 中未包含任何数据行")
	}

	sort.Float64s(lengthsM)
	sort.Float64s(depthsM)

	if !hasCoords {
		lonMin, lonMax, latMin, latMax = 0, 0, 0, 0
	} else {
		lonMin = t42PipeRound(lonMin, 6)
		lonMax = t42PipeRound(lonMax, 6)
		latMin = t42PipeRound(latMin, 6)
		latMax = t42PipeRound(latMax, 6)
	}

	inSuzhou := hasCoords &&
		lonMin >= t42PipeSuzhouLonMin && lonMax <= t42PipeSuzhouLonMax &&
		latMin >= t42PipeSuzhouLatMin && latMax <= t42PipeSuzhouLatMax

	dnJSON, _ := json.Marshal(dnDist)
	matJSON, _ := json.Marshal(matDist)
	layJSON, _ := json.Marshal(layDist)

	if strings.TrimSpace(sourceName) == "" {
		sourceName = "外部供水管网GIS.csv"
	}

	softDelPct := 0.0
	if totalRows > 0 {
		softDelPct = t42PipeRound(float64(deletedRows)*100/float64(totalRows), 2)
	}

	batch := T42PipeGisBatch{
		BatchCode:        t42PipeNextCode("GIS"),
		SourceName:       t42PipeTrunc(sourceName, 128),
		TotalRows:        totalRows,
		DeletedRows:      deletedRows,
		ActiveRows:       activeRows,
		TotalLengthKm:    t42PipeRound(totalLenM/1000.0, 3),
		UniqueNodeCount:  len(nodes),
		DnDistJson:       string(dnJSON),
		MaterialDistJson: string(matJSON),
		LayWayDistJson:   string(layJSON),
		MedianLengthM:    t42PipeRound(t42PipeQuantile(lengthsM, 0.50), 2),
		P90LengthM:       t42PipeRound(t42PipeQuantile(lengthsM, 0.90), 2),
		DepthP50M:        t42PipeRound(t42PipeQuantile(depthsM, 0.50), 2),
		DepthP90M:        t42PipeRound(t42PipeQuantile(depthsM, 0.90), 2),
		LonMin:           lonMin,
		LonMax:           lonMax,
		LatMin:           latMin,
		LatMax:           latMax,
		InSuzhouBbox:     inSuzhou,
		Mode:             "audit",
		Creator:          t42PipeTrunc(creator, 64),
	}

	return &t42PipeCsvStats{
		Batch:             batch,
		DnDist:            t42PipeDistItems(dnDist, activeRows),
		MaterialDist:      t42PipeDistItems(matDist, activeRows),
		LayWayDist:        t42PipeDistItems(layDist, activeRows),
		SoftDeleteRatePct: softDelPct,
	}, nil
}

// ---------------------------------------------------------------- HTTP 接口实现

type t42PipeInspectIn struct {
	SourceName  string `json:"sourceName"`
	CsvContent  string `json:"csvContent"`
	ImportToMap bool   `json:"importToMap"`
	AuditNote   string `json:"auditNote"`
}

func (h *H) t42PipeBatches(c *gin.Context) {
	mode := strings.TrimSpace(c.Query("mode"))
	q := h.DB.Model(&T42PipeGisBatch{})
	if mode != "" {
		q = q.Where("mode = ?", mode)
	}
	var total int64
	_ = q.Count(&total).Error

	page, size := bizPageArgs(c)
	var rows []T42PipeGisBatch
	if err := q.Order("id desc").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		t42PipeErr(c, http.StatusInternalServerError, "查询 GIS 质检批次失败")
		return
	}

	var auditCount, blockedCount, benchmarkCount int64
	h.DB.Model(&T42PipeGisBatch{}).Where("mode = ?", "audit").Count(&auditCount)
	h.DB.Model(&T42PipeGisBatch{}).Where("mode = ?", "blocked").Count(&blockedCount)
	h.DB.Model(&T42PipeGisBatch{}).Where("mode = ?", "benchmark").Count(&benchmarkCount)

	var benchmark T42PipeGisBatch
	h.DB.Where("mode = ?", "benchmark").Order("id desc").Limit(1).Find(&benchmark)

	resp.OK(c, gin.H{
		"list":  rows,
		"total": total,
		"page":  page,
		"size":  size,
		"summary": gin.H{
			"total":          total,
			"auditCount":     auditCount,
			"blockedCount":   blockedCount,
			"benchmarkCount": benchmarkCount,
			"suzhouBbox": gin.H{
				"lonMin": t42PipeSuzhouLonMin,
				"lonMax": t42PipeSuzhouLonMax,
				"latMin": t42PipeSuzhouLatMin,
				"latMax": t42PipeSuzhouLatMax,
			},
			"benchmark": benchmark,
		},
	})
}

func (h *H) t42PipeInspectCSV(c *gin.Context) {
	b := bizGet(c)
	var in t42PipeInspectIn
	if !t42PipeBind(c, &in) {
		t42PipeErr(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	stats, err := t42PipeInspectCSVData(in.SourceName, in.CsvContent, t42PipeActorName(b))
	if err != nil {
		t42PipeErr(c, http.StatusBadRequest, err.Error())
		return
	}

	batch := &stats.Batch
	if in.ImportToMap && !batch.InSuzhouBbox {
		batch.Mode = "blocked"
		batch.AuditNote = t42PipeTrunc(
			fmt.Sprintf("跨省坐标拦截：空间包络 (%.4f~%.4f°E, %.4f~%.4f°N) 超出苏州服务范围 (119.8~121.5°E, 30.7~32.1°N)，已拒绝导入现网地图",
				batch.LonMin, batch.LonMax, batch.LatMin, batch.LatMax),
			512,
		)
		_ = h.DB.Create(batch).Error
		t42PipeErr(c, http.StatusBadRequest, "坐标不在苏州服务范围，禁止导入现网地图，仅允许使用质检对标模式")
		return
	}

	if strings.TrimSpace(in.AuditNote) != "" {
		batch.AuditNote = t42PipeTrunc(in.AuditNote, 512)
	} else if in.ImportToMap && batch.InSuzhouBbox {
		batch.AuditNote = "已通过苏州服务范围包络校验（只读质检模式入库，保护既有现网拓扑不被覆盖）"
	} else if batch.InSuzhouBbox {
		batch.AuditNote = "质检对标完成：坐标位于苏州服务范围包络内"
	} else {
		batch.AuditNote = t42PipeTrunc(
			fmt.Sprintf("质检对标完成：外部区域包络 (%.4f~%.4f°E, %.4f~%.4f°N)，已按只读模式归档对照批次",
				batch.LonMin, batch.LonMax, batch.LatMin, batch.LatMax),
			512,
		)
	}

	if err := h.DB.Create(batch).Error; err != nil {
		t42PipeErr(c, http.StatusInternalServerError, "保存 GIS 质检批次失败")
		return
	}

	resp.OK(c, gin.H{
		"batch":             batch,
		"dnDist":            stats.DnDist,
		"materialDist":      stats.MaterialDist,
		"layWayDist":        stats.LayWayDist,
		"softDeleteRatePct": stats.SoftDeleteRatePct,
	})
}

func (h *H) t42PipeProfiles(c *gin.Context) {
	b := bizGet(c)
	ids := b.sc.PlantIDs
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []T42PipeGisProfile{}, "total": 0, "summary": gin.H{}})
		return
	}

	q := h.DB.Model(&T42PipeGisProfile{}).Where("plant_id IN ?", ids)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.ParseUint(pidStr, 10, 32)
		if err != nil || pid == 0 || !t42PipePlantOK(c, uint(pid)) {
			t42PipeErr(c, http.StatusForbidden, "无权访问该厂站管道画像")
			return
		}
		q = q.Where("plant_id = ?", uint(pid))
	}
	if mat := strings.TrimSpace(c.Query("material")); mat != "" {
		q = q.Where("material LIKE ?", "%"+mat+"%")
	}
	if oldFlag := strings.TrimSpace(c.Query("isOldPipe")); oldFlag == "true" || oldFlag == "1" {
		q = q.Where("is_old_pipe = ?", true)
	} else if oldFlag == "false" || oldFlag == "0" {
		q = q.Where("is_old_pipe = ?", false)
	}
	if riskLevel := strings.TrimSpace(c.Query("riskLevel")); riskLevel == "high" {
		q = q.Where("health_risk_score >= ?", 70)
	} else if riskLevel == "medium" {
		q = q.Where("health_risk_score >= ? AND health_risk_score < ?", 45, 70)
	} else if riskLevel == "low" {
		q = q.Where("health_risk_score < ?", 45)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("(pipe_code LIKE ? OR pipe_name LIKE ? OR renovate_advice LIKE ?)", like, like, like)
	}

	var total int64
	_ = q.Count(&total).Error

	page, size := bizPageArgs(c)
	var rows []T42PipeGisProfile
	if err := q.Order("health_risk_score desc, id asc").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		t42PipeErr(c, http.StatusInternalServerError, "查询现网管道工程画像失败")
		return
	}

	pNames := h.plantNames(ids)
	for i := range rows {
		rows[i].PlantName = pNames[rows[i].PlantID]
	}

	// 汇总当前视角内全量画像指标与年代/材质分布
	var allRows []T42PipeGisProfile
	h.DB.Where("plant_id IN ?", ids).Find(&allRows)
	var oldCount, highRiskCount, dispatchedCount int
	var depthSum float64
	matCounts := map[string]int{}
	eraCounts := map[string]int{}
	for _, r := range allRows {
		if r.IsOldPipe {
			oldCount++
		}
		if r.HealthRiskScore >= 70 {
			highRiskCount++
		}
		if r.WorkOrderID > 0 {
			dispatchedCount++
		}
		depthSum += r.BurialDepthM
		matCounts[r.Material]++
		era := "未知"
		switch {
		case r.BuiltYear > 0 && r.BuiltYear <= 2010:
			era = "2010及以前"
		case r.BuiltYear >= 2011 && r.BuiltYear <= 2015:
			era = "2011-2015"
		case r.BuiltYear >= 2016 && r.BuiltYear <= 2019:
			era = "2016-2019"
		case r.BuiltYear >= 2020:
			era = "2020及以后"
		}
		eraCounts[era]++
	}
	avgDepth := 0.0
	if len(allRows) > 0 {
		avgDepth = t42PipeRound(depthSum/float64(len(allRows)), 2)
	}

	resp.OK(c, gin.H{
		"list":  rows,
		"total": total,
		"page":  page,
		"size":  size,
		"summary": gin.H{
			"totalProfiles":   len(allRows),
			"oldPipeCount":    oldCount,
			"highRiskCount":   highRiskCount,
			"dispatchedCount": dispatchedCount,
			"avgBurialDepthM": avgDepth,
			"materialDist":    t42PipeDistItems(matCounts, len(allRows)),
			"eraDist":         t42PipeDistItems(eraCounts, len(allRows)),
		},
	})
}

type t42PipeProfileUpdateIn struct {
	LayWay         string   `json:"layWay"`
	BurialDepthM   *float64 `json:"burialDepthM"`
	RenovateAdvice string   `json:"renovateAdvice"`
}

func (h *H) t42PipeProfileUpdate(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42PipeID(c)
	if !ok {
		return
	}
	var rec T42PipeGisProfile
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		t42PipeErr(c, http.StatusNotFound, "管道画像记录不存在")
		return
	}
	if !t42PipePlantOK(c, rec.PlantID) {
		t42PipeErr(c, http.StatusForbidden, "无权操作该厂站管道画像")
		return
	}
	var in t42PipeProfileUpdateIn
	if !t42PipeBind(c, &in) {
		t42PipeErr(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if lw := strings.TrimSpace(in.LayWay); lw != "" {
		if lw != "直埋" && lw != "管沟" && lw != "顶管" {
			t42PipeErr(c, http.StatusBadRequest, "敷设方式仅支持：直埋、管沟、顶管")
			return
		}
		rec.LayWay = lw
	}
	if in.BurialDepthM != nil {
		if math.IsNaN(*in.BurialDepthM) || *in.BurialDepthM <= 0 || *in.BurialDepthM > 15 {
			t42PipeErr(c, http.StatusBadRequest, "有效埋深须在 (0, 15] 米范围内")
			return
		}
		rec.BurialDepthM = t42PipeRound(*in.BurialDepthM, 2)
	}
	rec.IsOldPipe, rec.HealthRiskScore, _ = t42PipeCalcProfileRisk(rec.Diameter, rec.Material, rec.BuiltYear, rec.BurialDepthM, rec.PressZone, rec.Diameter >= 400)
	if adv := strings.TrimSpace(in.RenovateAdvice); adv != "" {
		rec.RenovateAdvice = t42PipeTrunc(adv, 255)
	}
	if err := h.DB.Save(&rec).Error; err != nil {
		t42PipeErr(c, http.StatusInternalServerError, "更新管道画像失败")
		return
	}
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, rec)
}

func (h *H) t42PipeProfileToWO(c *gin.Context) {
	b := bizGet(c)
	id, ok := t42PipeID(c)
	if !ok {
		return
	}
	var rec T42PipeGisProfile
	if h.DB.Limit(1).Find(&rec, id); rec.ID == 0 {
		t42PipeErr(c, http.StatusNotFound, "管道画像记录不存在")
		return
	}
	if !t42PipePlantOK(c, rec.PlantID) {
		t42PipeErr(c, http.StatusForbidden, "无权操作该厂站管道画像")
		return
	}
	if rec.WorkOrderID != 0 {
		t42PipeErr(c, http.StatusBadRequest, "该管段已派发改造工单，不可重复生单")
		return
	}

	actor := t42PipeActorName(b)
	now := bizNow()
	due := now.Add(7 * 24 * time.Hour)
	prio := 2
	if rec.HealthRiskScore >= 75 {
		prio = 1
	}

	var wo model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		wo = model.WorkOrder{
			Code:     t42PipeNextCode("WO-GIS"),
			PlantID:  rec.PlantID,
			OrgPath:  t42PipePlantOrgPath(tx, rec.PlantID),
			Type:     "维修",
			Title:    t42PipeTrunc(fmt.Sprintf("老旧供水管段改造：%s (%s DN%d)", rec.PipeName, rec.PipeCode, rec.Diameter), 255),
			Content:  fmt.Sprintf("管段编码 %s；管径 DN%d；材质 %s；建成年份 %d；敷设方式 %s；埋深 %.2fm；工程风险分 %.1f。改造建议：%s", rec.PipeCode, rec.Diameter, rec.Material, rec.BuiltYear, rec.LayWay, rec.BurialDepthM, rec.HealthRiskScore, rec.RenovateAdvice),
			Priority: prio,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		res := tx.Model(&T42PipeGisProfile{}).
			Where("id = ? AND work_order_id = 0", rec.ID).
			Updates(map[string]any{"work_order_id": wo.ID, "work_order_code": wo.Code})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t42PipeErrAlreadyDispatched
		}
		if tx.Migrator().HasTable(&BizWoLog{}) {
			_ = tx.Create(&BizWoLog{
				WorkOrderID: wo.ID,
				PlantID:     rec.PlantID,
				WoCode:      wo.Code,
				WoTitle:     wo.Title,
				Action:      "create",
				ToStatus:    "pending",
				ActorID:     b.User.ID,
				Actor:       actor,
				Opinion:     fmt.Sprintf("供水管网工程画像派发改造工单（风险分 %.1f）", rec.HealthRiskScore),
			}).Error
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, t42PipeErrAlreadyDispatched) {
			t42PipeErr(c, http.StatusBadRequest, err.Error())
			return
		}
		t42PipeErr(c, http.StatusInternalServerError, "派发改造工单失败")
		return
	}

	rec.WorkOrderID = wo.ID
	rec.WorkOrderCode = wo.Code
	rec.PlantName = h.plantNames(b.sc.PlantIDs)[rec.PlantID]
	resp.OK(c, gin.H{"profile": rec, "workOrder": wo})
}

func (h *H) t42PipeCalibrate(c *gin.Context) {
	if !h.DemoSeedEnabled() {
		t42PipeErr(c, http.StatusForbidden, "当前环境已禁用演示数据校准（SW_SEED_DEMO=false）")
		return
	}
	if err := PolishT42PipeGisDemoData(h.DB); err != nil {
		t42PipeErr(c, http.StatusInternalServerError, "执行现网工程画像校准失败: "+err.Error())
		return
	}
	var pCnt, bCnt int64
	h.DB.Model(&T42PipeGisProfile{}).Count(&pCnt)
	h.DB.Model(&T42PipeGisBatch{}).Count(&bCnt)
	resp.OK(c, gin.H{"profiles": pCnt, "batches": bCnt})
}

// ---------------------------------------------------------------- 安全校准函数

func t42PipeSuggestMaterial(diameter, idx int) string {
	switch {
	case diameter >= 600:
		if idx%5 == 0 {
			return "钢管"
		}
		return "球墨铸铁"
	case diameter >= 400:
		if idx%6 == 0 {
			return "钢管"
		}
		return "球墨铸铁"
	default:
		if idx%10 < 7 {
			return "PE100"
		}
		return "球墨铸铁"
	}
}

func t42PipeSuggestBuiltYear(diameter int, isTrunk bool, idx int) int {
	if isTrunk || diameter >= 400 {
		years := []int{2004, 2007, 2010, 2014, 2018, 2018, 2020, 2022}
		return years[idx%len(years)]
	}
	years := []int{2006, 2009, 2013, 2016, 2018, 2018, 2019, 2021, 2023}
	return years[idx%len(years)]
}

func t42PipeSuggestLayWay(diameter int, isTrunk bool, idx int) string {
	if diameter >= 800 && idx%4 == 0 {
		return "顶管"
	}
	if isTrunk && idx%5 == 1 {
		return "管沟"
	}
	return "直埋"
}

func t42PipeSuggestDepth(material string, diameter int, layWay string, idx int) float64 {
	if strings.Contains(strings.ToUpper(material), "PE") {
		return t42PipeRound(0.60+float64(idx%4)*0.08, 2)
	}
	if diameter >= 600 || layWay == "顶管" {
		return t42PipeRound(1.15+float64(idx%5)*0.12, 2)
	}
	return t42PipeRound(0.72+float64(idx%5)*0.14, 2)
}

func t42PipeCalcProfileRisk(diameter int, material string, builtYear int, depthM float64, pressZone string, isTrunk bool) (bool, float64, string) {
	nowYear := bizNow().Year()
	age := 0
	if builtYear > 0 && nowYear >= builtYear {
		age = nowYear - builtYear
	}
	isOld := builtYear > 0 && age >= 15

	score := 8.0
	switch {
	case age >= 20:
		score += 42
	case age >= 15:
		score += 30
	case age >= 10:
		score += 18
	default:
		score += 6
	}

	matUpper := strings.ToUpper(material)
	switch {
	case strings.Contains(material, "铸铁"):
		score += 14
	case strings.Contains(material, "钢"):
		score += 12
	case strings.Contains(matUpper, "PE"):
		score += 6
	default:
		score += 10
	}

	if isTrunk || diameter >= 400 {
		score += 14
	} else if diameter >= 200 {
		score += 8
	} else {
		score += 4
	}

	if depthM > 0 && depthM < 0.65 {
		score += 14
	} else if depthM > 1.50 {
		score += 6
	} else {
		score += 2
	}

	switch pressZone {
	case "高压区":
		score += 10
	case "中压区":
		score += 5
	default:
		score += 2
	}

	if score > 98 {
		score = 98
	}
	if score < 10 {
		score = 10
	}
	score = t42PipeRound(score, 1)

	advice := "工程状态良好，维持常规压力监测与周期巡检"
	if score >= 75 {
		advice = "老旧高风险管段：建议纳入年度更新改造，优先开展壁厚超声检测与非开挖内衬修复"
	} else if score >= 55 {
		advice = "关注管段：加强夜间 MNF 听漏排查与浅埋/接口防渗巡检"
	}
	return isOld, score, advice
}

// PolishT42PipeGisDemoData 安全校准苏州 sup_pipes 工程画像并预置长丰县标杆基线对照批次。
// 空库守卫：无 plants 或无 sup_pipes 表或 plants 为 0 时不建表直接返回 nil；
// 严禁修改 sup_pipes 的 PathJSON、FromNode、ToNode 坐标与拓扑。
func PolishT42PipeGisDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) || !db.Migrator().HasTable(&SupPipe{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}

	if err := db.AutoMigrate(&T42PipeGisBatch{}, &T42PipeGisProfile{}); err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var pipes []SupPipe
		if err := tx.Order("id asc").Find(&pipes).Error; err != nil {
			return err
		}

		all2018 := len(pipes) > 0
		for _, p := range pipes {
			if p.BuiltYear != 2018 {
				all2018 = false
				break
			}
		}

		for idx, p := range pipes {
			mat := strings.TrimSpace(p.Material)
			year := p.BuiltYear
			updates := map[string]any{}

			if mat == "" {
				mat = t42PipeSuggestMaterial(p.Diameter, idx)
				updates["material"] = mat
			}
			if all2018 || year == 0 {
				year = t42PipeSuggestBuiltYear(p.Diameter, p.IsTrunk, idx)
				updates["built_year"] = year
			}
			if len(updates) > 0 {
				// 仅安全更新 material / built_year，绝不触碰 PathJSON / FromNode / ToNode
				if err := tx.Model(&SupPipe{}).Where("id = ?", p.ID).Updates(updates).Error; err != nil {
					return err
				}
			}

			var profCnt int64
			if err := tx.Model(&T42PipeGisProfile{}).Where("pipe_id = ?", p.ID).Count(&profCnt).Error; err != nil {
				return err
			}
			if profCnt == 0 {
				pid := p.PlantID
				if pid == 0 {
					pid = p.SupPlantID
				}
				lay := t42PipeSuggestLayWay(p.Diameter, p.IsTrunk, idx)
				depth := t42PipeSuggestDepth(mat, p.Diameter, lay, idx)
				isOld, risk, advice := t42PipeCalcProfileRisk(p.Diameter, mat, year, depth, p.PressZone, p.IsTrunk)
				prof := T42PipeGisProfile{
					PipeID:          p.ID,
					PipeCode:        t42PipeTrunc(p.Code, 64),
					PipeName:        t42PipeTrunc(p.Name, 128),
					PlantID:         pid,
					Diameter:        p.Diameter,
					Material:        t42PipeTrunc(mat, 48),
					BuiltYear:       year,
					LayWay:          lay,
					BurialDepthM:    depth,
					LengthM:         p.LengthM,
					PressZone:       t42PipeTrunc(p.PressZone, 24),
					IsOldPipe:       isOld,
					HealthRiskScore: risk,
					RenovateAdvice:  advice,
				}
				if err := tx.Create(&prof).Error; err != nil {
					return err
				}
			}
		}

		// 幂等预置 1 条长丰县供水管网 GIS 标杆基线对照批次
		const benchmarkCode = "BENCHMARK-CHANGFENG-2026"
		var bCnt int64
		if err := tx.Model(&T42PipeGisBatch{}).Where("batch_code = ?", benchmarkCode).Count(&bCnt).Error; err != nil {
			return err
		}
		if bCnt == 0 {
			dnJSON, _ := json.Marshal(map[string]int{
				"DN110": 17069,
				"DN200": 6311,
				"DN300": 4437,
				"DN160": 2544,
				"DN400": 2458,
				"DN600": 1244,
				"DN100": 1015,
				"DN800": 532,
				"其他":    672,
			})
			matJSON, _ := json.Marshal(map[string]int{
				"PE管":    24531,
				"球墨铸铁管": 11065,
				"钢管":    558,
				"其他":    128,
			})
			layJSON, _ := json.Marshal(map[string]int{
				"直埋": 36282,
			})
			bench := T42PipeGisBatch{
				BatchCode:        benchmarkCode,
				SourceName:       "长丰县供水管网 GIS 标杆基线对照（36,282 有效段 / 1,842.1 km）",
				TotalRows:        108915,
				DeletedRows:      72633,
				ActiveRows:       36282,
				TotalLengthKm:    1842.1,
				UniqueNodeCount:  36134,
				DnDistJson:       string(dnJSON),
				MaterialDistJson: string(matJSON),
				LayWayDistJson:   string(layJSON),
				MedianLengthM:    23.7,
				P90LengthM:       130.4,
				DepthP50M:        0.70,
				DepthP90M:        1.50,
				LonMin:           117.00,
				LonMax:           117.44,
				LatMin:           31.94,
				LatMax:           32.54,
				InSuzhouBbox:     false,
				Mode:             "benchmark",
				AuditNote:        "离线测绘标杆基线（49列/108,915行），用于管径谱系、材质比例与埋深分位对标，禁止导入苏州现网地图",
				Creator:          "系统标杆校准",
			}
			if err := tx.Create(&bench).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
