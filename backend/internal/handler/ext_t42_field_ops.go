package handler

// ============================================================================
// T42-03 移动外勤巡检清疏留痕 + 防汛移动泵车物资领还 + 汛后灾情自动复盘
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t42-field/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 所有接口严格仅使用 GET / POST / PUT，严禁 PATCH / DELETE；
//   - 文件内所有非导出符号均以 t42Field 开头，防止同包符号冲突；
//   - 导出 PolishT42FieldDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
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

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT42FieldOps(a) })
}

// ---------------------------------------------------------------- 数据模型（兼容 MySQL 8.0 与 SQLite）

// T42FieldPatrol 外勤巡检/清疏车轨迹留痕台账
type T42FieldPatrol struct {
	model.Base
	PatrolCode    string     `gorm:"size:64;uniqueIndex" json:"patrolCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	TeamName      string     `gorm:"size:64" json:"teamName"`
	PatrolType    string     `gorm:"size:32;index" json:"patrolType"` // 管网巡检|高压冲洗|淤泥清疏|应急排查
	VehiclePlate  string     `gorm:"size:32" json:"vehiclePlate"`
	ZoneName      string     `gorm:"size:128" json:"zoneName"`
	TrackJson     string     `gorm:"type:text" json:"trackJson"`
	DistanceKm    float64    `json:"distanceKm"`
	DesiltM3      float64    `json:"desiltM3"`
	DefectFound   int        `json:"defectFound"`
	Summary       string     `gorm:"size:512" json:"summary"`
	WorkOrderID   uint       `gorm:"index" json:"workOrderId"`
	WorkOrderCode string     `gorm:"size:32" json:"workOrderCode"`
	Status        string     `gorm:"size:24;index" json:"status"` // in_progress|completed|dispatched
	Operator      string     `gorm:"size:64" json:"operator"`
	StartedAt     *time.Time `json:"startedAt"`
	EndedAt       *time.Time `json:"endedAt"`
}

func (T42FieldPatrol) TableName() string { return "t42_field_patrols" }

// T42FloodEquipAsset 防汛移动装备与物资台账
type T42FloodEquipAsset struct {
	model.Base
	AssetCode     string `gorm:"size:64;uniqueIndex" json:"assetCode"`
	PlantID       uint   `gorm:"index" json:"plantId"`
	EquipName     string `gorm:"size:128" json:"equipName"`
	Category      string `gorm:"size:32;index" json:"category"` // 移动泵车|发电照明车|便携排水泵|防汛挡水板|救生沙袋
	SpecModel     string `gorm:"size:128" json:"specModel"`
	TotalQty      int    `json:"totalQty"`
	AvailQty      int    `json:"availQty"`
	Unit          string `gorm:"size:16" json:"unit"`
	DepotLocation string `gorm:"size:128" json:"depotLocation"`
	Status        string `gorm:"size:24;index" json:"status"` // standby|partial_out|all_out|maint
}

func (T42FloodEquipAsset) TableName() string { return "t42_flood_equip_assets" }

// T42FloodEquipLoan 防汛装备领用与归还流水
type T42FloodEquipLoan struct {
	model.Base
	LoanCode      string     `gorm:"size:64;uniqueIndex" json:"loanCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	AssetID       uint       `gorm:"index" json:"assetId"`
	AssetName     string     `gorm:"size:128" json:"assetName"`
	EventName     string     `gorm:"size:128" json:"eventName"`
	BorrowedQty   int        `json:"borrowedQty"`
	ReturnedQty   int        `json:"returnedQty"`
	Borrower      string     `gorm:"size:64" json:"borrower"`
	BorrowerPhone string     `gorm:"size:32" json:"borrowerPhone"`
	TargetSpot    string     `gorm:"size:128" json:"targetSpot"`
	DispatchNote  string     `gorm:"size:255" json:"dispatchNote"`
	ReturnNote    string     `gorm:"size:255" json:"returnNote"`
	Status        string     `gorm:"size:24;index" json:"status"` // borrowed|partial_returned|returned
	BorrowedAt    *time.Time `json:"borrowedAt"`
	ReturnedAt    *time.Time `json:"returnedAt"`
}

func (T42FloodEquipLoan) TableName() string { return "t42_flood_equip_loans" }

// T42FloodReview 汛后灾情自动复盘报告
type T42FloodReview struct {
	model.Base
	ReviewCode       string     `gorm:"size:64;uniqueIndex" json:"reviewCode"`
	PlantID          uint       `gorm:"index" json:"plantId"`
	EventName        string     `gorm:"size:128" json:"eventName"`
	WindowStart      *time.Time `json:"windowStart"`
	WindowEnd        *time.Time `json:"windowEnd"`
	MaxRainMm        float64    `json:"maxRainMm"`
	PumpDispatchCnt  int        `json:"pumpDispatchCnt"`
	HydroOrderCnt    int        `json:"hydroOrderCnt"`
	MountainAlertCnt int        `json:"mountainAlertCnt"`
	AlarmTotal       int        `json:"alarmTotal"`
	WorkOrderTotal   int        `json:"workOrderTotal"`
	ClosedOrderRate  float64    `json:"closedOrderRate"`
	LessonsSummary   string     `gorm:"type:text" json:"lessonsSummary"`
	RecommendActions string     `gorm:"type:text" json:"recommendActions"`
	Status           string     `gorm:"size:24;index" json:"status"` // draft|archived
	Author           string     `gorm:"size:64" json:"author"`
	GeneratedAt      *time.Time `json:"generatedAt"`
}

func (T42FloodReview) TableName() string { return "t42_flood_reviews" }

// ---------------------------------------------------------------- 常量与基础辅助（全 t42Field 前缀）

var (
	t42FieldSeq         atomic.Int64
	t42FieldPatrolTypes = map[string]bool{
		"管网巡检": true,
		"高压冲洗": true,
		"淤泥清疏": true,
		"应急排查": true,
	}
	t42FieldPatrolStatuses = map[string]bool{
		"in_progress": true,
		"completed":   true,
		"dispatched":  true,
	}
	t42FieldEquipCats = map[string]bool{
		"移动泵车":  true,
		"发电照明车": true,
		"便携排水泵": true,
		"防汛挡水板": true,
		"救生沙袋":  true,
	}
	t42FieldReviewStatuses = map[string]bool{
		"draft":    true,
		"archived": true,
	}
)

type t42FieldUserErr struct{ msg string }

func (e t42FieldUserErr) Error() string { return e.msg }

func t42FieldBad(msg string) error { return t42FieldUserErr{msg: msg} }

func t42FieldErr(c *gin.Context, err error) {
	var ue t42FieldUserErr
	if errors.As(err, &ue) {
		resp.Fail(c, http.StatusBadRequest, ue.Error())
		return
	}
	resp.Fail(c, http.StatusInternalServerError, "操作失败："+err.Error())
}

func t42FieldID(c *gin.Context, param string) (uint, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(c.Param(param)))
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "无效的记录编号")
		return 0, false
	}
	return uint(n), true
}

func t42FieldBind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式错误")
		return false
	}
	return true
}

func t42FieldActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if s := strings.TrimSpace(b.User.Name); s != "" {
			return s
		}
		if s := strings.TrimSpace(b.User.Username); s != "" {
			return s
		}
	}
	return "外勤专员"
}

func t42FieldNextCode(prefix string) string {
	n := t42FieldSeq.Add(1)
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n%10000)
}

func t42FieldRound(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func t42FieldPtrTime(t time.Time) *time.Time {
	x := t
	return &x
}

func t42FieldParseTime(raw string) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if layout == time.RFC3339 {
			if t, err := time.Parse(layout, s); err == nil {
				return &t, nil
			}
			continue
		}
		if t, err := time.ParseInLocation(layout, s, bizLoc); err == nil {
			return &t, nil
		}
	}
	return nil, t42FieldBad("时间格式无效，请使用 YYYY-MM-DD HH:mm:ss 或 RFC3339 格式")
}

func t42FieldCalcAssetStatus(avail, total int, currentStatus string) string {
	if currentStatus == "maint" {
		return "maint"
	}
	if avail <= 0 {
		return "all_out"
	}
	if avail < total {
		return "partial_out"
	}
	return "standby"
}

func t42FieldCheckRead(c *gin.Context) (*bizCtx, bool) {
	b := bizGet(c)
	if b == nil || b.sc == nil {
		resp.Fail(c, http.StatusUnauthorized, "未获取到业务登录态")
		return nil, false
	}
	return b, true
}

func (h *H) t42FieldCanPlant(c *gin.Context, pid uint) bool {
	if pid == 0 {
		return false
	}
	sc := mw.Get(c)
	if bizHasPlant(sc, pid) {
		return true
	}
	b := bizGet(c)
	if b == nil {
		return false
	}
	if b.admin() {
		return true
	}
	if b.Root.Type != "region" && b.Root.Type != "group" {
		return false
	}
	path := h.bizPlantOrgPath(pid)
	return path != "" && strings.HasPrefix(path, sc.RootPath)
}

func (h *H) t42FieldAllowPlant(c *gin.Context, pid uint) bool {
	if h.t42FieldCanPlant(c, pid) {
		return true
	}
	resp.Fail(c, http.StatusForbidden, "无权操作该厂站外勤防汛数据")
	return false
}

func (h *H) t42FieldVisiblePlants(c *gin.Context) []uint {
	seen := map[uint]bool{}
	var out []uint
	add := func(id uint) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	sc := mw.Get(c)
	for _, id := range sc.PlantIDs {
		add(id)
	}
	b := bizGet(c)
	if b != nil && (b.admin() || b.Root.Type == "region" || b.Root.Type == "group") {
		var extra []uint
		q := h.DB.Model(&model.Plant{})
		if !b.admin() && sc.RootPath != "" {
			q = q.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", sc.RootPath+"%")
		}
		_ = q.Pluck("plants.id", &extra).Error
		for _, id := range extra {
			add(id)
		}
	}
	return out
}

func (h *H) t42FieldResolvePlantID(c *gin.Context, reqPID uint, allowZero bool) (uint, bool) {
	if reqPID > 0 {
		if !h.t42FieldAllowPlant(c, reqPID) {
			return 0, false
		}
		return reqPID, true
	}
	if allowZero {
		return 0, true
	}
	vis := h.t42FieldVisiblePlants(c)
	if len(vis) == 0 {
		resp.Fail(c, http.StatusBadRequest, "请指定有效的所属厂站")
		return 0, false
	}
	return vis[0], true
}

func (h *H) t42FieldFilterPlant(c *gin.Context) (uint, bool, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		return 0, false, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "厂站编号无效")
		return 0, false, false
	}
	if !h.t42FieldAllowPlant(c, uint(n)) {
		return 0, false, false
	}
	return uint(n), true, true
}

func (h *H) t42FieldScopePlantQuery(q *gorm.DB, c *gin.Context, pid uint, filtered bool, includeGlobal bool) *gorm.DB {
	if filtered {
		return q.Where("plant_id = ?", pid)
	}
	b := bizGet(c)
	if b != nil && b.admin() {
		return q
	}
	vis := h.t42FieldVisiblePlants(c)
	if len(vis) == 0 {
		if includeGlobal {
			return q.Where("plant_id = 0")
		}
		return q.Where("1 = 0")
	}
	if includeGlobal {
		return q.Where("plant_id IN ? OR plant_id = 0", vis)
	}
	return q.Where("plant_id IN ?", vis)
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT42FieldOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T42FieldPatrol{},
			&T42FloodEquipAsset{},
			&T42FloodEquipLoan{},
			&T42FloodReview{},
		); err != nil {
			fmt.Println("t42-field automigrate:", err)
		}
	}
	if a == nil {
		return
	}
	g := a.Group("/biz/t42-field", h.bizAudit(), h.bizLoad(), bizMenuGuard("safety"))
	needWrite := bizNeedAny("safety.hazard.handle", "safety.hazard.accept")
	needClose := bizNeedAny("safety.hazard.accept", "safety.levee.close")

	bizR(g, http.MethodGet, "/overview", "外勤防汛复盘总览", h.t42FieldOverview)

	// Tab 1: 外勤巡检与清疏轨迹留痕
	bizR(g, http.MethodGet, "/patrols", "外勤巡检清疏列表", h.t42FieldPatrolList)
	bizR(g, http.MethodPost, "/patrols", "登记外勤巡检清疏", needWrite, h.t42FieldPatrolCreate)
	bizR(g, http.MethodPut, "/patrols/:id", "更新外勤巡检清疏", needWrite, h.t42FieldPatrolUpdate)
	bizR(g, http.MethodPost, "/patrols/:id/to-wo", "巡检异常一键派修工单", needWrite, h.t42FieldPatrolToWO)

	// Tab 2: 防汛移动泵车与物资领还
	bizR(g, http.MethodGet, "/assets", "防汛移动装备台账列表", h.t42FieldAssetList)
	bizR(g, http.MethodPost, "/assets", "新增防汛移动装备", needWrite, h.t42FieldAssetCreate)
	bizR(g, http.MethodPut, "/assets/:id", "更新防汛移动装备", needWrite, h.t42FieldAssetUpdate)
	bizR(g, http.MethodGet, "/loans", "防汛物资领还流水列表", h.t42FieldLoanList)
	bizR(g, http.MethodPost, "/loans", "防汛物资领用出库", needWrite, h.t42FieldLoanBorrow)
	bizR(g, http.MethodPost, "/loans/:id/return", "防汛物资归还入库", needWrite, h.t42FieldLoanReturn)

	// Tab 3: 汛后灾情自动复盘报告
	bizR(g, http.MethodGet, "/reviews", "汛后灾情复盘报告列表", h.t42FieldReviewList)
	bizR(g, http.MethodPost, "/reviews/generate", "聚合生成汛后复盘报告", needClose, h.t42FieldReviewGenerate)
	bizR(g, http.MethodPut, "/reviews/:id", "审阅归档汛后复盘报告", needClose, h.t42FieldReviewUpdate)
}

// ---------------------------------------------------------------- 总览

func (h *H) t42FieldOverview(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	pid, filtered, ok := h.t42FieldFilterPlant(c)
	if !ok {
		return
	}

	var patrols []T42FieldPatrol
	h.t42FieldScopePlantQuery(h.DB.Model(&T42FieldPatrol{}), c, pid, filtered, false).Find(&patrols)
	var totalDist, totalDesilt float64
	var defectTotal, dispatchedCnt int
	for _, p := range patrols {
		totalDist += p.DistanceKm
		totalDesilt += p.DesiltM3
		defectTotal += p.DefectFound
		if p.Status == "dispatched" {
			dispatchedCnt++
		}
	}

	var assets []T42FloodEquipAsset
	h.t42FieldScopePlantQuery(h.DB.Model(&T42FloodEquipAsset{}), c, pid, filtered, false).Find(&assets)
	var equipTotalQty, equipAvailQty int
	for _, a := range assets {
		equipTotalQty += a.TotalQty
		equipAvailQty += a.AvailQty
	}

	var loans []T42FloodEquipLoan
	h.t42FieldScopePlantQuery(h.DB.Model(&T42FloodEquipLoan{}), c, pid, filtered, false).Find(&loans)
	var activeLoanCnt int
	for _, l := range loans {
		if l.Status != "returned" {
			activeLoanCnt++
		}
	}

	var reviews []T42FloodReview
	h.t42FieldScopePlantQuery(h.DB.Model(&T42FloodReview{}), c, pid, filtered, true).Find(&reviews)
	var archivedReviewCnt int
	for _, r := range reviews {
		if r.Status == "archived" {
			archivedReviewCnt++
		}
	}

	resp.OK(c, gin.H{
		"patrolTotal":       len(patrols),
		"patrolDistanceKm":  t42FieldRound(totalDist, 2),
		"patrolDesiltM3":    t42FieldRound(totalDesilt, 2),
		"patrolDefectTotal": defectTotal,
		"patrolDispatched":  dispatchedCnt,
		"assetTypes":        len(assets),
		"equipTotalQty":     equipTotalQty,
		"equipAvailQty":     equipAvailQty,
		"equipOutQty":       equipTotalQty - equipAvailQty,
		"loanTotal":         len(loans),
		"activeLoanCount":   activeLoanCnt,
		"reviewTotal":       len(reviews),
		"archivedReviews":   archivedReviewCnt,
	})
}

// ---------------------------------------------------------------- Tab 1：外勤巡检与清疏轨迹

func (h *H) t42FieldPatrolList(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	pid, filtered, ok := h.t42FieldFilterPlant(c)
	if !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.t42FieldScopePlantQuery(h.DB.Model(&T42FieldPatrol{}), c, pid, filtered, false)
	if pt := strings.TrimSpace(c.Query("patrolType")); pt != "" {
		q = q.Where("patrol_type = ?", pt)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("patrol_code LIKE ? OR team_name LIKE ? OR vehicle_plate LIKE ? OR zone_name LIKE ? OR operator LIKE ?", like, like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	var list []T42FieldPatrol
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func t42FieldNormalizeTrack(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "[]", nil
	}
	var arr []any
	if err := json.Unmarshal([]byte(s), &arr); err != nil {
		return "", t42FieldBad("轨迹坐标 trackJson 必须为合法 JSON 数组")
	}
	b, _ := json.Marshal(arr)
	return string(b), nil
}

func (h *H) t42FieldPatrolCreate(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	var req struct {
		PatrolCode   string  `json:"patrolCode"`
		PlantID      uint    `json:"plantId"`
		TeamName     string  `json:"teamName"`
		PatrolType   string  `json:"patrolType"`
		VehiclePlate string  `json:"vehiclePlate"`
		ZoneName     string  `json:"zoneName"`
		TrackJson    string  `json:"trackJson"`
		DistanceKm   float64 `json:"distanceKm"`
		DesiltM3     float64 `json:"desiltM3"`
		DefectFound  int     `json:"defectFound"`
		Summary      string  `json:"summary"`
		Status       string  `json:"status"`
		Operator     string  `json:"operator"`
		StartedAt    string  `json:"startedAt"`
		EndedAt      string  `json:"endedAt"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	pid, ok := h.t42FieldResolvePlantID(c, req.PlantID, false)
	if !ok {
		return
	}
	team := strings.TrimSpace(req.TeamName)
	zone := strings.TrimSpace(req.ZoneName)
	pt := strings.TrimSpace(req.PatrolType)
	if pt == "" {
		pt = "管网巡检"
	}
	if !t42FieldPatrolTypes[pt] {
		resp.Fail(c, http.StatusBadRequest, "作业类型须为：管网巡检|高压冲洗|淤泥清疏|应急排查")
		return
	}
	if team == "" || zone == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写巡检班组与作业片区")
		return
	}
	if req.DistanceKm < 0 || req.DesiltM3 < 0 || req.DefectFound < 0 {
		resp.Fail(c, http.StatusBadRequest, "里程、清淤方量与发现异常数不能为负数")
		return
	}
	track, err := t42FieldNormalizeTrack(req.TrackJson)
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	st := strings.TrimSpace(req.Status)
	if st == "" {
		st = "in_progress"
	}
	if st != "in_progress" && st != "completed" {
		resp.Fail(c, http.StatusBadRequest, "新建巡检状态仅允许 in_progress 或 completed")
		return
	}
	startedAt, err := t42FieldParseTime(req.StartedAt)
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	if startedAt == nil {
		startedAt = t42FieldPtrTime(bizNow())
	}
	endedAt, err := t42FieldParseTime(req.EndedAt)
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	if st == "completed" && endedAt == nil {
		endedAt = t42FieldPtrTime(bizNow())
	}
	code := strings.TrimSpace(req.PatrolCode)
	if code == "" {
		code = t42FieldNextCode("T42-PAT")
	}
	op := strings.TrimSpace(req.Operator)
	if op == "" {
		op = t42FieldActor(c)
	}
	row := T42FieldPatrol{
		PatrolCode:   code,
		PlantID:      pid,
		TeamName:     team,
		PatrolType:   pt,
		VehiclePlate: strings.TrimSpace(req.VehiclePlate),
		ZoneName:     zone,
		TrackJson:    track,
		DistanceKm:   t42FieldRound(req.DistanceKm, 2),
		DesiltM3:     t42FieldRound(req.DesiltM3, 2),
		DefectFound:  req.DefectFound,
		Summary:      strings.TrimSpace(req.Summary),
		Status:       st,
		Operator:     op,
		StartedAt:    startedAt,
		EndedAt:      endedAt,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			resp.Fail(c, http.StatusBadRequest, "巡检单号已存在，请更换")
			return
		}
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t42FieldPatrolUpdate(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	id, ok := t42FieldID(c, "id")
	if !ok {
		return
	}
	var row T42FieldPatrol
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "巡检记录不存在")
		return
	}
	if !h.t42FieldAllowPlant(c, row.PlantID) {
		return
	}
	var req struct {
		TrackJson   *string  `json:"trackJson"`
		DistanceKm  *float64 `json:"distanceKm"`
		DesiltM3    *float64 `json:"desiltM3"`
		DefectFound *int     `json:"defectFound"`
		Summary     *string  `json:"summary"`
		Status      string   `json:"status"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	if req.TrackJson != nil {
		norm, err := t42FieldNormalizeTrack(*req.TrackJson)
		if err != nil {
			t42FieldErr(c, err)
			return
		}
		row.TrackJson = norm
	}
	if req.DistanceKm != nil {
		if *req.DistanceKm < 0 {
			resp.Fail(c, http.StatusBadRequest, "巡检里程不能为负数")
			return
		}
		row.DistanceKm = t42FieldRound(*req.DistanceKm, 2)
	}
	if req.DesiltM3 != nil {
		if *req.DesiltM3 < 0 {
			resp.Fail(c, http.StatusBadRequest, "清淤方量不能为负数")
			return
		}
		row.DesiltM3 = t42FieldRound(*req.DesiltM3, 2)
	}
	if req.DefectFound != nil {
		if *req.DefectFound < 0 {
			resp.Fail(c, http.StatusBadRequest, "发现异常数不能为负数")
			return
		}
		row.DefectFound = *req.DefectFound
	}
	if req.Summary != nil {
		row.Summary = strings.TrimSpace(*req.Summary)
	}
	if st := strings.TrimSpace(req.Status); st != "" {
		if !t42FieldPatrolStatuses[st] || st == "dispatched" {
			resp.Fail(c, http.StatusBadRequest, "状态仅允许更新为 in_progress 或 completed；派修请走专有派单接口")
			return
		}
		if row.Status == "dispatched" && st != "dispatched" {
			resp.Fail(c, http.StatusBadRequest, "已关联维修工单的巡检单不可退回状态")
			return
		}
		row.Status = st
		if st == "completed" && row.EndedAt == nil {
			row.EndedAt = t42FieldPtrTime(bizNow())
		}
	}
	if err := h.DB.Save(&row).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t42FieldPatrolToWO(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	id, ok := t42FieldID(c, "id")
	if !ok {
		return
	}
	var row T42FieldPatrol
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "巡检记录不存在")
		return
	}
	if !h.t42FieldAllowPlant(c, row.PlantID) {
		return
	}
	orgPath := h.bizPlantOrgPath(row.PlantID)
	actor := t42FieldActor(c)

	var wo model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T42FieldPatrol
		if err := tx.Limit(1).Find(&cur, id).Error; err != nil {
			return err
		}
		if cur.ID == 0 {
			return t42FieldBad("巡检记录不存在")
		}
		if cur.DefectFound <= 0 {
			return t42FieldBad("未发现异常（defectFound <= 0），禁止派发维修工单")
		}
		if cur.WorkOrderID != 0 || cur.Status == "dispatched" {
			return t42FieldBad("该巡检记录已关联维修工单，禁止重复派单")
		}
		prio := 2
		days := 7
		if cur.DefectFound >= 3 || cur.PatrolType == "应急排查" {
			prio = 1
			days = 3
		}
		due := bizNow().AddDate(0, 0, days)
		content := fmt.Sprintf("巡检单号：%s；作业班组：%s（%s）；类型：%s；发现异常 %d 处；清淤 %.2f m³；作业摘要：%s",
			cur.PatrolCode, cur.TeamName, cur.VehiclePlate, cur.PatrolType, cur.DefectFound, cur.DesiltM3, cur.Summary)
		wo = model.WorkOrder{
			Code:     fmt.Sprintf("T42W%06d", cur.ID),
			PlantID:  cur.PlantID,
			OrgPath:  orgPath,
			Type:     "维修",
			Title:    fmt.Sprintf("外勤巡检异常整改 · %s（%d处异常）", cur.ZoneName, cur.DefectFound),
			Content:  content,
			Priority: prio,
			Status:   "pending",
			Creator:  actor,
			DueAt:    &due,
		}
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		res := tx.Model(&T42FieldPatrol{}).
			Where("id = ? AND work_order_id = 0", cur.ID).
			Updates(map[string]any{
				"work_order_id":   wo.ID,
				"work_order_code": wo.Code,
				"status":          "dispatched",
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t42FieldBad("该巡检记录已关联维修工单，禁止重复派单")
		}
		return nil
	})
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	h.DB.Limit(1).Find(&row, id)
	resp.OK(c, gin.H{"patrol": row, "workOrder": wo})
}

// ---------------------------------------------------------------- Tab 2：防汛移动泵车与物资领还

func (h *H) t42FieldAssetList(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	pid, filtered, ok := h.t42FieldFilterPlant(c)
	if !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.t42FieldScopePlantQuery(h.DB.Model(&T42FloodEquipAsset{}), c, pid, filtered, false)
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("asset_code LIKE ? OR equip_name LIKE ? OR spec_model LIKE ? OR depot_location LIKE ?", like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	var list []T42FloodEquipAsset
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) t42FieldAssetCreate(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	var req struct {
		AssetCode     string `json:"assetCode"`
		PlantID       uint   `json:"plantId"`
		EquipName     string `json:"equipName"`
		Category      string `json:"category"`
		SpecModel     string `json:"specModel"`
		TotalQty      int    `json:"totalQty"`
		AvailQty      *int   `json:"availQty"`
		Unit          string `json:"unit"`
		DepotLocation string `json:"depotLocation"`
		Status        string `json:"status"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	pid, ok := h.t42FieldResolvePlantID(c, req.PlantID, false)
	if !ok {
		return
	}
	name := strings.TrimSpace(req.EquipName)
	cat := strings.TrimSpace(req.Category)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写装备或物资名称")
		return
	}
	if !t42FieldEquipCats[cat] {
		resp.Fail(c, http.StatusBadRequest, "装备类别须为：移动泵车|发电照明车|便携排水泵|防汛挡水板|救生沙袋")
		return
	}
	if req.TotalQty <= 0 {
		resp.Fail(c, http.StatusBadRequest, "配备总数量必须大于 0")
		return
	}
	avail := req.TotalQty
	if req.AvailQty != nil {
		avail = *req.AvailQty
	}
	if avail < 0 || avail > req.TotalQty {
		resp.Fail(c, http.StatusBadRequest, "可用数量必须在 0 与配备总数之间")
		return
	}
	unit := strings.TrimSpace(req.Unit)
	if unit == "" {
		unit = "台"
	}
	st := t42FieldCalcAssetStatus(avail, req.TotalQty, strings.TrimSpace(req.Status))
	code := strings.TrimSpace(req.AssetCode)
	if code == "" {
		code = t42FieldNextCode("T42-EQ")
	}
	row := T42FloodEquipAsset{
		AssetCode:     code,
		PlantID:       pid,
		EquipName:     name,
		Category:      cat,
		SpecModel:     strings.TrimSpace(req.SpecModel),
		TotalQty:      req.TotalQty,
		AvailQty:      avail,
		Unit:          unit,
		DepotLocation: strings.TrimSpace(req.DepotLocation),
		Status:        st,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			resp.Fail(c, http.StatusBadRequest, "装备资产编码已存在")
			return
		}
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t42FieldAssetUpdate(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	id, ok := t42FieldID(c, "id")
	if !ok {
		return
	}
	var row T42FloodEquipAsset
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "防汛装备记录不存在")
		return
	}
	if !h.t42FieldAllowPlant(c, row.PlantID) {
		return
	}
	var req struct {
		EquipName     *string `json:"equipName"`
		SpecModel     *string `json:"specModel"`
		DepotLocation *string `json:"depotLocation"`
		TotalQty      *int    `json:"totalQty"`
		Status        string  `json:"status"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	if req.EquipName != nil && strings.TrimSpace(*req.EquipName) != "" {
		row.EquipName = strings.TrimSpace(*req.EquipName)
	}
	if req.SpecModel != nil {
		row.SpecModel = strings.TrimSpace(*req.SpecModel)
	}
	if req.DepotLocation != nil {
		row.DepotLocation = strings.TrimSpace(*req.DepotLocation)
	}
	outQty := row.TotalQty - row.AvailQty
	if req.TotalQty != nil {
		if *req.TotalQty <= 0 || *req.TotalQty < outQty {
			resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("配备总数不得小于当前在借数量（%d）", outQty))
			return
		}
		row.TotalQty = *req.TotalQty
		row.AvailQty = *req.TotalQty - outQty
	}
	st := strings.TrimSpace(req.Status)
	if st == "maint" {
		row.Status = "maint"
	} else if st != "" {
		row.Status = t42FieldCalcAssetStatus(row.AvailQty, row.TotalQty, "")
	} else {
		row.Status = t42FieldCalcAssetStatus(row.AvailQty, row.TotalQty, row.Status)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, row)
}

func (h *H) t42FieldLoanList(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	pid, filtered, ok := h.t42FieldFilterPlant(c)
	if !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.t42FieldScopePlantQuery(h.DB.Model(&T42FloodEquipLoan{}), c, pid, filtered, false)
	if aidStr := strings.TrimSpace(c.Query("assetId")); aidStr != "" {
		if aid, err := strconv.Atoi(aidStr); err == nil && aid > 0 {
			q = q.Where("asset_id = ?", aid)
		}
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("loan_code LIKE ? OR asset_name LIKE ? OR event_name LIKE ? OR borrower LIKE ? OR target_spot LIKE ?", like, like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	var list []T42FloodEquipLoan
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) t42FieldLoanBorrow(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	var req struct {
		LoanCode      string `json:"loanCode"`
		AssetID       uint   `json:"assetId"`
		Qty           int    `json:"qty"`
		BorrowedQty   int    `json:"borrowedQty"`
		EventName     string `json:"eventName"`
		Borrower      string `json:"borrower"`
		BorrowerPhone string `json:"borrowerPhone"`
		TargetSpot    string `json:"targetSpot"`
		DispatchNote  string `json:"dispatchNote"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	qty := req.Qty
	if qty <= 0 {
		qty = req.BorrowedQty
	}
	if req.AssetID == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择领用的防汛装备")
		return
	}
	if qty <= 0 {
		resp.Fail(c, http.StatusBadRequest, "领用数量必须大于 0")
		return
	}
	eventName := strings.TrimSpace(req.EventName)
	borrower := strings.TrimSpace(req.Borrower)
	spot := strings.TrimSpace(req.TargetSpot)
	if eventName == "" || borrower == "" || spot == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写汛情场次、领用人与布防点位")
		return
	}

	var asset T42FloodEquipAsset
	if err := h.DB.Limit(1).Find(&asset, req.AssetID).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	if asset.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "目标防汛装备不存在")
		return
	}
	if !h.t42FieldAllowPlant(c, asset.PlantID) {
		return
	}

	var loan T42FloodEquipLoan
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur T42FloodEquipAsset
		if err := tx.Limit(1).Find(&cur, req.AssetID).Error; err != nil {
			return err
		}
		if cur.ID == 0 {
			return t42FieldBad("目标防汛装备不存在")
		}
		if cur.Status == "maint" {
			return t42FieldBad("该装备正处于检修维护状态，不可领用出库")
		}
		if qty <= 0 || cur.AvailQty < qty {
			return t42FieldBad(fmt.Sprintf("可用库存不足：当前可用 %d %s，请求领用 %d %s", cur.AvailQty, cur.Unit, qty, cur.Unit))
		}
		newAvail := cur.AvailQty - qty
		newStatus := t42FieldCalcAssetStatus(newAvail, cur.TotalQty, "")
		res := tx.Model(&T42FloodEquipAsset{}).
			Where("id = ? AND avail_qty >= ? AND status <> ?", cur.ID, qty, "maint").
			Updates(map[string]any{
				"avail_qty": newAvail,
				"status":    newStatus,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return t42FieldBad("可用库存不足或装备状态已变更，领用出库失败")
		}

		now := bizNow()
		code := strings.TrimSpace(req.LoanCode)
		if code == "" {
			code = t42FieldNextCode("T42-LN")
		}
		loan = T42FloodEquipLoan{
			LoanCode:      code,
			PlantID:       cur.PlantID,
			AssetID:       cur.ID,
			AssetName:     cur.EquipName,
			EventName:     eventName,
			BorrowedQty:   qty,
			ReturnedQty:   0,
			Borrower:      borrower,
			BorrowerPhone: strings.TrimSpace(req.BorrowerPhone),
			TargetSpot:    spot,
			DispatchNote:  strings.TrimSpace(req.DispatchNote),
			Status:        "borrowed",
			BorrowedAt:    &now,
		}
		if err := tx.Create(&loan).Error; err != nil {
			return err
		}
		asset = cur
		asset.AvailQty = newAvail
		asset.Status = newStatus
		return nil
	})
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, gin.H{"loan": loan, "asset": asset})
}

func (h *H) t42FieldLoanReturn(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	id, ok := t42FieldID(c, "id")
	if !ok {
		return
	}
	var req struct {
		ReturnQty  int    `json:"returnQty"`
		ReturnNote string `json:"returnNote"`
	}
	if !t42FieldBind(c, &req) {
		return
	}

	var preLoan T42FloodEquipLoan
	if err := h.DB.Limit(1).Find(&preLoan, id).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	if preLoan.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "领用流水不存在")
		return
	}
	if !h.t42FieldAllowPlant(c, preLoan.PlantID) {
		return
	}

	var loan T42FloodEquipLoan
	var asset T42FloodEquipAsset
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Limit(1).Find(&loan, id).Error; err != nil {
			return err
		}
		if loan.ID == 0 {
			return t42FieldBad("领用流水不存在")
		}
		remaining := loan.BorrowedQty - loan.ReturnedQty
		if loan.Status == "returned" || remaining <= 0 {
			return t42FieldBad("该领用单已全额归还结清，严禁重复归还")
		}
		if req.ReturnQty <= 0 || req.ReturnQty > remaining {
			return t42FieldBad(fmt.Sprintf("归还数量超限或无效：待还 %d，请求归还 %d", remaining, req.ReturnQty))
		}

		newReturned := loan.ReturnedQty + req.ReturnQty
		newLoanStatus := "partial_returned"
		var returnedAt *time.Time
		if newReturned == loan.BorrowedQty {
			newLoanStatus = "returned"
			returnedAt = t42FieldPtrTime(bizNow())
		}
		note := strings.TrimSpace(req.ReturnNote)
		if note == "" {
			note = loan.ReturnNote
		} else if loan.ReturnNote != "" {
			note = loan.ReturnNote + "；" + note
		}

		resLoan := tx.Model(&T42FloodEquipLoan{}).
			Where("id = ? AND returned_qty = ? AND status <> ?", loan.ID, loan.ReturnedQty, "returned").
			Updates(map[string]any{
				"returned_qty": newReturned,
				"return_note":  note,
				"status":       newLoanStatus,
				"returned_at":  returnedAt,
			})
		if resLoan.Error != nil {
			return resLoan.Error
		}
		if resLoan.RowsAffected == 0 {
			return t42FieldBad("领用单归还状态已变化，请刷新后重试")
		}

		if err := tx.Limit(1).Find(&asset, loan.AssetID).Error; err != nil {
			return err
		}
		if asset.ID == 0 {
			return t42FieldBad("关联防汛装备不存在")
		}
		newAvail := asset.AvailQty + req.ReturnQty
		if newAvail > asset.TotalQty {
			return t42FieldBad("归还回补后可用库存超过总库存，请核对台账")
		}
		newAssetStatus := t42FieldCalcAssetStatus(newAvail, asset.TotalQty, asset.Status)
		if err := tx.Model(&T42FloodEquipAsset{}).
			Where("id = ?", asset.ID).
			Updates(map[string]any{
				"avail_qty": newAvail,
				"status":    newAssetStatus,
			}).Error; err != nil {
			return err
		}

		loan.ReturnedQty = newReturned
		loan.ReturnNote = note
		loan.Status = newLoanStatus
		loan.ReturnedAt = returnedAt
		asset.AvailQty = newAvail
		asset.Status = newAssetStatus
		return nil
	})
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, gin.H{"loan": loan, "asset": asset})
}

// ---------------------------------------------------------------- Tab 3：汛后灾情自动复盘报告

func (h *H) t42FieldReviewList(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	pid, filtered, ok := h.t42FieldFilterPlant(c)
	if !ok {
		return
	}
	page, size := bizPageArgs(c)
	q := h.t42FieldScopePlantQuery(h.DB.Model(&T42FloodReview{}), c, pid, filtered, true)
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("review_code LIKE ? OR event_name LIKE ? OR author LIKE ? OR lessons_summary LIKE ?", like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	var list []T42FloodReview
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&list).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, resp.Page{List: list, Total: total})
}

func (h *H) t42FieldReviewGenerate(c *gin.Context) {
	b, ok := t42FieldCheckRead(c)
	if !ok {
		return
	}
	var req struct {
		PlantID     uint    `json:"plantId"`
		EventName   string  `json:"eventName"`
		WindowStart string  `json:"windowStart"`
		WindowEnd   string  `json:"windowEnd"`
		MaxRainMm   float64 `json:"maxRainMm"`
		Author      string  `json:"author"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	eventName := strings.TrimSpace(req.EventName)
	if eventName == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写汛情场次名称")
		return
	}
	if req.MaxRainMm < 0 {
		resp.Fail(c, http.StatusBadRequest, "最大降雨量不能为负数")
		return
	}
	winStart, err := t42FieldParseTime(req.WindowStart)
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	winEnd, err := t42FieldParseTime(req.WindowEnd)
	if err != nil {
		t42FieldErr(c, err)
		return
	}
	if winStart == nil || winEnd == nil {
		resp.Fail(c, http.StatusBadRequest, "请指定完整的汛情起止时间窗（windowStart / windowEnd）")
		return
	}
	if winEnd.Before(*winStart) {
		resp.Fail(c, http.StatusBadRequest, "复盘结束时间不得早于开始时间")
		return
	}

	pid, ok := h.t42FieldResolvePlantID(c, req.PlantID, true)
	if !ok {
		return
	}
	// 当仅传入日期 YYYY-MM-DD（无时分秒）且两时间刚好同一天 00:00:00 时，若原字符串长度为 10 自动延展结束时刻到当日 23:59:59
	if len(strings.TrimSpace(req.WindowEnd)) == 10 {
		endOfDay := winEnd.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		winEnd = &endOfDay
	}

	vis := h.t42FieldVisiblePlants(c)
	applyPlantScope := func(q *gorm.DB) *gorm.DB {
		if pid > 0 {
			return q.Where("plant_id = ?", pid)
		}
		if b != nil && b.admin() {
			return q
		}
		if len(vis) == 0 {
			return q.Where("1 = 0")
		}
		return q.Where("plant_id IN ?", vis)
	}

	// 1. 聚合防汛装备与泵车出动流水（t42_flood_equip_loans）
	var pumpDispatchCnt64 int64
	var loanRows []T42FloodEquipLoan
	if h.DB.Migrator().HasTable(&T42FloodEquipLoan{}) {
		lq := applyPlantScope(h.DB.Model(&T42FloodEquipLoan{})).
			Where("(borrowed_at >= ? AND borrowed_at <= ?) OR (borrowed_at IS NULL AND created_at >= ? AND created_at <= ?)",
				*winStart, *winEnd, *winStart, *winEnd)
		_ = lq.Count(&pumpDispatchCnt64).Error
		_ = lq.Find(&loanRows).Error
	}
	var dispatchedQty, unreturnedQty int
	for _, l := range loanRows {
		dispatchedQty += l.BorrowedQty
		if l.BorrowedQty > l.ReturnedQty {
			unreturnedQty += l.BorrowedQty - l.ReturnedQty
		}
	}

	// 2. 聚合抢险/维修工单数与闭环率（work_orders）
	var woTotal64, woDone64 int64
	if h.DB.Migrator().HasTable(&model.WorkOrder{}) {
		woQ := applyPlantScope(h.DB.Model(&model.WorkOrder{})).
			Where("created_at >= ? AND created_at <= ? AND type IN ?", *winStart, *winEnd, []string{"维修", "抢险"})
		_ = woQ.Count(&woTotal64).Error
		_ = applyPlantScope(h.DB.Model(&model.WorkOrder{})).
			Where("created_at >= ? AND created_at <= ? AND type IN ? AND status = ?", *winStart, *winEnd, []string{"维修", "抢险"}, "done").
			Count(&woDone64).Error
	}
	closedRate := 0.0
	if woTotal64 > 0 {
		closedRate = t42FieldRound(float64(woDone64)*100.0/float64(woTotal64), 1)
	}

	// 3. 聚合告警数（alarms）
	var alarmTotal64, alarmOpen64 int64
	if h.DB.Migrator().HasTable(&model.Alarm{}) {
		_ = applyPlantScope(h.DB.Model(&model.Alarm{})).
			Where("created_at >= ? AND created_at <= ?", *winStart, *winEnd).
			Count(&alarmTotal64).Error
		_ = applyPlantScope(h.DB.Model(&model.Alarm{})).
			Where("created_at >= ? AND created_at <= ? AND status <> ?", *winStart, *winEnd, "closed").
			Count(&alarmOpen64).Error
	}

	// 4. 安全检查 HasTable 后统计水利防洪调度令（t41_hydro_dispatch_orders）
	var hydroOrderCnt64 int64
	if h.DB.Migrator().HasTable("t41_hydro_dispatch_orders") {
		hq := h.DB.Table("t41_hydro_dispatch_orders").
			Where("(issued_at >= ? AND issued_at <= ?) OR (issued_at IS NULL AND created_at >= ? AND created_at <= ?)",
				*winStart, *winEnd, *winStart, *winEnd)
		_ = hq.Count(&hydroOrderCnt64).Error
	}

	// 5. 安全检查 HasTable 后统计山洪灾害叫应单（t41_hydro_mountain_alerts）
	var mtnAlertCnt64, mtnTimeoutCnt64 int64
	if h.DB.Migrator().HasTable("t41_hydro_mountain_alerts") {
		mq := h.DB.Table("t41_hydro_mountain_alerts").
			Where("(issued_at >= ? AND issued_at <= ?) OR (issued_at IS NULL AND created_at >= ? AND created_at <= ?)",
				*winStart, *winEnd, *winStart, *winEnd)
		_ = mq.Count(&mtnAlertCnt64).Error
		_ = h.DB.Table("t41_hydro_mountain_alerts").
			Where("((issued_at >= ? AND issued_at <= ?) OR (issued_at IS NULL AND created_at >= ? AND created_at <= ?)) AND is_timeout = ?",
				*winStart, *winEnd, *winStart, *winEnd, true).
			Count(&mtnTimeoutCnt64).Error
	}

	// 6. 顺带统计同一时间窗内巡检清疏单（用于丰富复盘客观细节）
	var patrolCnt64 int64
	var patrolDesiltSum float64
	if h.DB.Migrator().HasTable(&T42FieldPatrol{}) {
		var pRows []T42FieldPatrol
		pq := applyPlantScope(h.DB.Model(&T42FieldPatrol{})).
			Where("(started_at >= ? AND started_at <= ?) OR (started_at IS NULL AND created_at >= ? AND created_at <= ?)",
				*winStart, *winEnd, *winStart, *winEnd)
		_ = pq.Count(&patrolCnt64).Error
		_ = pq.Find(&pRows).Error
		for _, p := range pRows {
			patrolDesiltSum += p.DesiltM3
		}
	}

	// 7. 基于真实聚合结果拼接客观中文复盘结论与改进建议
	scopeLabel := "全网管辖范围"
	if pid > 0 {
		var pl model.Plant
		if h.DB.Limit(1).Find(&pl, pid).Error == nil && pl.ID > 0 {
			scopeLabel = pl.Name
		} else {
			scopeLabel = fmt.Sprintf("厂站 #%d", pid)
		}
	}
	rainText := "未填报实测峰值雨量"
	if req.MaxRainMm > 0 {
		rainText = fmt.Sprintf("过程最大降雨量 %.1f mm", req.MaxRainMm)
	}
	lessons := fmt.Sprintf(
		"【%s · %s】复盘时间窗 %s 至 %s（%s）。期间共出动防汛移动装备及物资 %d 批次（累计调拨 %d 台/件），发出防洪调度令 %d 份、山洪叫应单 %d 单；业务系统共触发监测告警 %d 条，下派抢险/维修工单 %d 宗，工单闭环率 %.1f%%（已办结 %d 宗）；外勤巡检清疏出勤 %d 班次（累计清淤 %.1f m³）。",
		scopeLabel, eventName,
		winStart.In(bizLoc).Format("2006-01-02 15:04"),
		winEnd.In(bizLoc).Format("2006-01-02 15:04"),
		rainText,
		pumpDispatchCnt64, dispatchedQty,
		hydroOrderCnt64, mtnAlertCnt64,
		alarmTotal64, woTotal64, closedRate, woDone64,
		patrolCnt64, t42FieldRound(patrolDesiltSum, 1),
	)

	var adviceList []string
	if woTotal64 > 0 && closedRate < 90 {
		adviceList = append(adviceList, fmt.Sprintf("当前抢险/维修工单闭环率为 %.1f%%（仍有 %d 宗待办或处理中），应督促运维班组限期销号并复核整改质量。", closedRate, woTotal64-woDone64))
	} else if woTotal64 > 0 {
		adviceList = append(adviceList, fmt.Sprintf("抢险/维修工单闭环率达 %.1f%%，整体处置响应较及时，建议归档典型案例经验。", closedRate))
	} else {
		adviceList = append(adviceList, "时间窗内未产生抢险/维修工单，应结合管网液位曲线核查是否存在漏报或感知盲区。")
	}
	if unreturnedQty > 0 {
		adviceList = append(adviceList, fmt.Sprintf("仍有 %d 台/件防汛应急装备物资尚未归还入库，需立即清点回库并完成泵车保养消杀。", unreturnedQty))
	} else if pumpDispatchCnt64 > 0 {
		adviceList = append(adviceList, "已出动防汛装备均已核验归还，建议补充易耗品备库并检查移动泵车燃油及蓄电池状态。")
	}
	if alarmOpen64 > 0 {
		adviceList = append(adviceList, fmt.Sprintf("存在 %d 条未关闭告警记录，应在汛后 48 小时内完成现场复核与告警闭环。", alarmOpen64))
	}
	if mtnTimeoutCnt64 > 0 {
		adviceList = append(adviceList, fmt.Sprintf("山洪叫应中有 %d 单曾触发应答超时，需优化镇村“叫应”联络备选链路并开展复盘演练。", mtnTimeoutCnt64))
	}

	author := strings.TrimSpace(req.Author)
	if author == "" {
		author = t42FieldActor(c)
	}
	now := bizNow()
	review := T42FloodReview{
		ReviewCode:       t42FieldNextCode("T42-REV"),
		PlantID:          pid,
		EventName:        eventName,
		WindowStart:      winStart,
		WindowEnd:        winEnd,
		MaxRainMm:        t42FieldRound(req.MaxRainMm, 1),
		PumpDispatchCnt:  int(pumpDispatchCnt64),
		HydroOrderCnt:    int(hydroOrderCnt64),
		MountainAlertCnt: int(mtnAlertCnt64),
		AlarmTotal:       int(alarmTotal64),
		WorkOrderTotal:   int(woTotal64),
		ClosedOrderRate:  closedRate,
		LessonsSummary:   lessons,
		RecommendActions: strings.Join(adviceList, "\n"),
		Status:           "draft",
		Author:           author,
		GeneratedAt:      &now,
	}
	if err := h.DB.Create(&review).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, review)
}

func (h *H) t42FieldReviewUpdate(c *gin.Context) {
	if _, ok := t42FieldCheckRead(c); !ok {
		return
	}
	id, ok := t42FieldID(c, "id")
	if !ok {
		return
	}
	var row T42FloodReview
	if err := h.DB.Limit(1).Find(&row, id).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	if row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "复盘报告不存在")
		return
	}
	if row.PlantID > 0 && !h.t42FieldAllowPlant(c, row.PlantID) {
		return
	}
	if row.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "已归档的汛后复盘报告不可修改")
		return
	}
	var req struct {
		MaxRainMm        *float64 `json:"maxRainMm"`
		LessonsSummary   *string  `json:"lessonsSummary"`
		RecommendActions *string  `json:"recommendActions"`
		Status           string   `json:"status"`
	}
	if !t42FieldBind(c, &req) {
		return
	}
	if req.MaxRainMm != nil {
		if *req.MaxRainMm < 0 {
			resp.Fail(c, http.StatusBadRequest, "最大降雨量不能为负数")
			return
		}
		row.MaxRainMm = t42FieldRound(*req.MaxRainMm, 1)
	}
	if req.LessonsSummary != nil {
		row.LessonsSummary = strings.TrimSpace(*req.LessonsSummary)
	}
	if req.RecommendActions != nil {
		row.RecommendActions = strings.TrimSpace(*req.RecommendActions)
	}
	if st := strings.TrimSpace(req.Status); st != "" {
		if !t42FieldReviewStatuses[st] {
			resp.Fail(c, http.StatusBadRequest, "报告状态须为 draft 或 archived")
			return
		}
		row.Status = st
	}
	if err := h.DB.Save(&row).Error; err != nil {
		t42FieldErr(c, err)
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 幂等演示数据校准函数

// PolishT42FieldDemoData 幂等写入 T42-03 外勤巡检清疏、防汛泵车物资领还及汛后复盘演示数据：
// - 空库守卫：若不存在 plants 表或 0 行记录，不执行建表并直接返回 nil；
// - 100% 幂等：按唯一业务编号校验存在性，重复执行不产生重复行。
func PolishT42FieldDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil || plantCount == 0 {
		return err
	}
	if err := db.AutoMigrate(
		&T42FieldPatrol{},
		&T42FloodEquipAsset{},
		&T42FloodEquipLoan{},
		&T42FloodReview{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id ASC").Limit(2).Find(&plants).Error; err != nil || len(plants) == 0 {
		return err
	}
	p1 := plants[0]
	p2 := p1
	if len(plants) > 1 {
		p2 = plants[1]
	}

	now := bizNow()
	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 典型清疏与巡检轨迹单
		patrols := []T42FieldPatrol{
			{
				PatrolCode:   "T42-PAT-DEMO-01",
				PlantID:      p1.ID,
				TeamName:     "姑苏清疏一队",
				PatrolType:   "淤泥清疏",
				VehiclePlate: "苏E·8821D",
				ZoneName:     "护城河西线 DN800 雨水主干管",
				TrackJson: `[{"lng":120.5853,"lat":31.3125,"ts":"08:15","note":"起点下井检查"},{"lng":120.5881,"lat":31.3112,"ts":"08:42","note":"发现检查井淤积 45cm"},{"lng":120.5914,"lat":31.3098,"ts":"09:20","note":"吸污车清疏完成 18.5m³"},{"lng":120.5946,"lat":31.3084,"ts":"10:05","note":"发现下游支管接口渗漏及井盖破损"}]`,
				DistanceKm:   6.8,
				DesiltM3:     18.5,
				DefectFound:  2,
				Summary:      "完成西线 6.8 km 干管清疏作业 18.5 m³，发现 2 处结构隐患（井盖破损及支管接口渗漏），待派发维修工单",
				Status:       "completed",
				Operator:     "张海涛",
				StartedAt:    t42FieldPtrTime(now.Add(-5 * time.Hour)),
				EndedAt:      t42FieldPtrTime(now.Add(-3 * time.Hour)),
			},
			{
				PatrolCode:   "T42-PAT-DEMO-02",
				PlantID:      p1.ID,
				TeamName:     "园区高压冲洗班",
				PatrolType:   "高压冲洗",
				VehiclePlate: "苏E·3095F",
				ZoneName:     "星湖街下穿立交雨水收水支管",
				TrackJson: `[{"lng":120.7281,"lat":31.3189,"ts":"13:10","note":"下穿立交北泵池进水口"},{"lng":120.7294,"lat":31.3175,"ts":"13:45","note":"高压水枪冲洗 4.2km，通水顺畅"},{"lng":120.7310,"lat":31.3160,"ts":"14:30","note":"格栅杂物清理完毕"}]`,
				DistanceKm:   4.2,
				DesiltM3:     7.4,
				DefectFound:  0,
				Summary:      "汛前完成立交低洼段高压疏通，过水断面畅通无异常",
				Status:       "completed",
				Operator:     "李建华",
				StartedAt:    t42FieldPtrTime(now.Add(-28 * time.Hour)),
				EndedAt:      t42FieldPtrTime(now.Add(-26 * time.Hour)),
			},
			{
				PatrolCode:   "T42-PAT-DEMO-03",
				PlantID:      p2.ID,
				TeamName:     "城南应急排查组",
				PatrolType:   "应急排查",
				VehiclePlate: "苏E·6172A",
				ZoneName:     "南环高架下易涝积水监测片区",
				TrackJson: `[{"lng":120.6142,"lat":31.2815,"ts":"15:00","note":"到达1号积水点巡视"},{"lng":120.6168,"lat":31.2801,"ts":"15:28","note":"发现雨水篦子防坠网堵塞1处"}]`,
				DistanceKm:   3.6,
				DesiltM3:     1.2,
				DefectFound:  1,
				Summary:      "雨中应急巡查中，已现场清理部分落叶，发现1处雨水井盖沉降需后续修复",
				Status:       "in_progress",
				Operator:     "王志刚",
				StartedAt:    t42FieldPtrTime(now.Add(-90 * time.Minute)),
			},
		}
		for _, item := range patrols {
			var existing T42FieldPatrol
			if err := tx.Where("patrol_code = ?", item.PatrolCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 2. 防汛移动装备与物资台账（确保 TotalQty / AvailQty 与下方领用单净借出严密一致）
		assets := []T42FloodEquipAsset{
			{
				AssetCode:     "T42-EQ-DEMO-PUMP01",
				PlantID:       p1.ID,
				EquipName:     "大流量子母式防汛移动泵车 (3000m³/h)",
				Category:      "移动泵车",
				SpecModel:     "3000m³/h · 扬程 18m · 柴油自吸",
				TotalQty:      4,
				AvailQty:      2, // 2 台在借
				Unit:          "台",
				DepotLocation: "城西防汛应急物资总库 1 号车位",
				Status:        "partial_out",
			},
			{
				AssetCode:     "T42-EQ-DEMO-GEN01",
				PlantID:       p1.ID,
				EquipName:     "移动静音应急发电照明车 (150kW)",
				Category:      "发电照明车",
				SpecModel:     "150kW · 6m 液压升降照明灯塔",
				TotalQty:      3,
				AvailQty:      3,
				Unit:          "台",
				DepotLocation: "城西防汛应急物资总库 2 号车位",
				Status:        "standby",
			},
			{
				AssetCode:     "T42-EQ-DEMO-PORT01",
				PlantID:       p2.ID,
				EquipName:     "高扬程便携式液压潜水排涝泵",
				Category:      "便携排水泵",
				SpecModel:     "450m³/h · DN200 快速接扣",
				TotalQty:      12,
				AvailQty:      8, // 借出 6 台已还 2 台，净在借 4 台
				Unit:          "台",
				DepotLocation: "高新应急抢险分库 B 区货架",
				Status:        "partial_out",
			},
			{
				AssetCode:     "T42-EQ-DEMO-BOARD01",
				PlantID:       p1.ID,
				EquipName:     "ABS 组合式防汛挡水板",
				Category:      "防汛挡水板",
				SpecModel:     "700×680×500mm · L型卡扣",
				TotalQty:      200,
				AvailQty:      200, // 80 块已全部归还
				Unit:          "块",
				DepotLocation: "园区立交前置备勤库房",
				Status:        "standby",
			},
		}
		assetByCode := map[string]T42FloodEquipAsset{}
		for _, item := range assets {
			var existing T42FloodEquipAsset
			if err := tx.Where("asset_code = ?", item.AssetCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				existing = item
			}
			assetByCode[item.AssetCode] = existing
		}

		// 3. 防汛领用与归还流水（在借、部分归还、已全还）
		eqPump := assetByCode["T42-EQ-DEMO-PUMP01"]
		eqPort := assetByCode["T42-EQ-DEMO-PORT01"]
		eqBoard := assetByCode["T42-EQ-DEMO-BOARD01"]
		loans := []T42FloodEquipLoan{
			{
				LoanCode:      "T42-LN-DEMO-01",
				PlantID:       eqPump.PlantID,
				AssetID:       eqPump.ID,
				AssetName:     eqPump.EquipName,
				EventName:     "台风外围强降雨应急排涝抢险",
				BorrowedQty:   2,
				ReturnedQty:   0,
				Borrower:      "陈强（抢险一队队长）",
				BorrowerPhone: "13812604511",
				TargetSpot:    "桐泾路下穿铁路立交积水点",
				DispatchNote:  "双泵并联预置抽排，每2小时回传液位",
				Status:        "borrowed",
				BorrowedAt:    t42FieldPtrTime(now.Add(-6 * time.Hour)),
			},
			{
				LoanCode:      "T42-LN-DEMO-02",
				PlantID:       eqPort.PlantID,
				AssetID:       eqPort.ID,
				AssetName:     eqPort.EquipName,
				EventName:     "台风外围强降雨应急排涝抢险",
				BorrowedQty:   6,
				ReturnedQty:   2,
				Borrower:      "周敏（园区排涝班长）",
				BorrowerPhone: "13915528830",
				TargetSpot:    "东环路隧道南口辅道",
				DispatchNote:  "隧道两侧雨水泵坑应急增援",
				ReturnNote:    "北侧辅道退水后已先行归还 2 台",
				Status:        "partial_returned",
				BorrowedAt:    t42FieldPtrTime(now.Add(-12 * time.Hour)),
			},
			{
				LoanCode:      "T42-LN-DEMO-03",
				PlantID:       eqBoard.PlantID,
				AssetID:       eqBoard.ID,
				AssetName:     eqBoard.EquipName,
				EventName:     "梅雨锋面强降水地铁口前置封堵",
				BorrowedQty:   80,
				ReturnedQty:   80,
				Borrower:      "吴亮（轨交值守组）",
				BorrowerPhone: "13606127709",
				TargetSpot:    "轨交 1 号线塔园路站 3 号口",
				DispatchNote:  "车站出入口二级阶梯防倒灌封堵",
				ReturnNote:    "汛情解除后 80 块全部清洗清点入库",
				Status:        "returned",
				BorrowedAt:    t42FieldPtrTime(now.Add(-96 * time.Hour)),
				ReturnedAt:    t42FieldPtrTime(now.Add(-72 * time.Hour)),
			},
		}
		for _, item := range loans {
			var existing T42FloodEquipLoan
			if err := tx.Where("loan_code = ?", item.LoanCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		// 4. 汛后灾情自动复盘报告
		winStart := now.Add(-100 * time.Hour)
		winEnd := now.Add(-68 * time.Hour)
		reviews := []T42FloodReview{
			{
				ReviewCode:       "T42-REV-DEMO-01",
				PlantID:          p1.ID,
				EventName:        "梅雨锋面强降水地铁口及立交防汛复盘",
				WindowStart:      &winStart,
				WindowEnd:        &winEnd,
				MaxRainMm:        118.4,
				PumpDispatchCnt:  1,
				HydroOrderCnt:    2,
				MountainAlertCnt: 1,
				AlarmTotal:       4,
				WorkOrderTotal:   3,
				ClosedOrderRate:  100.0,
				LessonsSummary:   "梅雨锋面过程最大雨量 118.4 mm，期间完成 80 块防汛挡水板前置封堵与轨交出入口联防，抢险维修工单全部闭环，未发生地下空间倒灌事件。",
				RecommendActions: "1. 持续巩固雨前 2 小时易涝点位挡水板预置机制；\n2. 对立交雨水收水篦子加密巡检清疏频次。",
				Status:           "archived",
				Author:           "防汛应急指挥专班",
				GeneratedAt:      t42FieldPtrTime(now.Add(-60 * time.Hour)),
			},
		}
		for _, item := range reviews {
			var existing T42FloodReview
			if err := tx.Where("review_code = ?", item.ReviewCode).Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
