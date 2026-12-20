package handler

// ============================================================================
// T48-05：排水管网清淤/第三方施工保护/雨污混错接/调蓄池与黑臭水体治理
//        + 水利取水权/生态基流保障/河湖长巡河与闸泵维养
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t48-drain-hydro/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 不硬挂尚未在 ext_biz.go 注册的新菜单码，菜单守卫留待主仓总装统一挂载；
//   - 文件内所有非导出符号均以 t48DrHy 为前缀避免包内冲突；
//   - 全部接口仅使用 GET / POST，跨厂越权返 HTTP 403，业务门禁拦截返 HTTP 400；
//   - 导出 PolishT48DrainHydroDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT48DrainHydro(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 & SQLite）

// T48DrainDesiltingOrder 排水管网、检查井、雨水口清淤养护计划与量化验收台账
type T48DrainDesiltingOrder struct {
	model.Base
	OrderCode       string  `gorm:"column:order_code;size:48;uniqueIndex" json:"orderCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	RoadSection     string  `gorm:"column:road_area;size:128" json:"roadSection"`
	FacilityType    string  `gorm:"column:facility_type;size:24;index" json:"facilityType"` // sewer_pipe|rain_pipe|manhole|gully
	PipeDn          string  `gorm:"column:pipe_dn;size:32" json:"pipeDn"`
	PlanLengthM     float64 `gorm:"column:plan_length_m" json:"planLengthM"`
	ActualLengthM   float64 `gorm:"column:actual_length_m" json:"actualLengthM"`
	SludgeM3        float64 `gorm:"column:sludge_m3" json:"sludgeM3"`
	DisposalVoucher string  `gorm:"column:disposal_voucher;size:64" json:"disposalVoucher"`
	TeamName        string  `gorm:"column:team_name;size:64" json:"teamName"`
	PlannedDate     string  `gorm:"column:planned_date;size:10" json:"plannedDate"`
	CompletedDate   string  `gorm:"column:completed_date;size:10" json:"completedDate"`
	Status          string  `gorm:"column:rec_status;size:24;index" json:"status"` // planned|executing|verified
	VerifierName    string  `gorm:"column:verifier_name;size:64" json:"verifierName"`
	Note            string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainDesiltingOrder) TableName() string { return "t48_drain_desilting_orders" }

// T48DrainThirdPartyProt 排水设施第三方施工保护四步受控审批与现场监护单（对接《城镇排水与污水处理条例》第43条）
type T48DrainThirdPartyProt struct {
	model.Base
	ProtCode         string  `gorm:"column:prot_code;size:48;uniqueIndex" json:"protCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	ProjectName      string  `gorm:"column:project_name;size:128" json:"projectName"`
	ConstructorOrg   string  `gorm:"column:constructor_org;size:128" json:"constructorOrg"`
	AffectedPipeDesc string  `gorm:"column:affected_pipe_desc;size:255" json:"affectedPipeDesc"`
	DistanceToPipeM  float64 `gorm:"column:distance_to_pipe_m" json:"distanceToPipeM"`
	RiskLevel        string  `gorm:"column:risk_level;size:16;index" json:"riskLevel"` // high|medium|low
	ProtSchemeNo     string  `gorm:"column:prot_scheme_no;size:64" json:"protSchemeNo"`
	BriefingRecord   string  `gorm:"column:briefing_record;size:512" json:"briefingRecord"`
	GuardianName     string  `gorm:"column:guardian_name;size:64" json:"guardianName"`
	CheckinCount     int     `gorm:"column:checkin_count" json:"checkinCount"`
	SettlementMm     float64 `gorm:"column:settlement_mm" json:"settlementMm"`
	ApplicantName    string  `gorm:"column:applicant_name;size:64" json:"applicantName"`
	ApproverName     string  `gorm:"column:approver_name;size:64" json:"approverName"`
	Stage            string  `gorm:"column:prot_stage;size:24;index" json:"stage"` // reported|scheme_approved|guardian_on_site|accepted|suspended
	SuspendReason    string  `gorm:"column:suspend_reason;size:512" json:"suspendReason"`
	WorkOrderID      uint    `gorm:"column:work_order_id;index" json:"workOrderId"`
	WorkOrderCode    string  `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	Note             string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainThirdPartyProt) TableName() string { return "t48_drain_third_party_prots" }

// T48DrainMisconnection 雨污混错接排查溯源与工程改造闭环台账
type T48DrainMisconnection struct {
	model.Base
	CaseCode        string  `gorm:"column:case_code;size:48;uniqueIndex" json:"caseCode"`
	PlantID         uint    `gorm:"column:plant_id;index" json:"plantId"`
	DistrictName    string  `gorm:"column:district_name;size:64" json:"districtName"`
	AddressDesc     string  `gorm:"column:address_desc;size:255" json:"addressDesc"`
	MisconnType     string  `gorm:"column:misconn_type;size:24;index" json:"misconnType"` // sewage_to_rain|rain_to_sewage|illegal_direct
	SourceUnit      string  `gorm:"column:source_unit;size:128" json:"sourceUnit"`
	EstLeakM3D      float64 `gorm:"column:est_leak_m3d" json:"estLeakM3D"`
	EstCodReduceKgD float64 `gorm:"column:est_cod_reduce_kgd" json:"estCodReduceKgD"`
	DesignPlan      string  `gorm:"column:design_plan;size:512" json:"designPlan"`
	RectifyUnit     string  `gorm:"column:rectify_unit;size:128" json:"rectifyUnit"`
	WaterTestPassed bool    `gorm:"column:water_test_passed" json:"waterTestPassed"`
	Status          string  `gorm:"column:rec_status;size:24;index" json:"status"` // found|rectifying|verified
	VerifierName    string  `gorm:"column:verifier_name;size:64" json:"verifierName"`
	Note            string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName       string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainMisconnection) TableName() string { return "t48_drain_misconnections" }

// T48DrainStorageRiver 调蓄池三态运行调度 + 城市黑臭水体长制久清监测评估台账
type T48DrainStorageRiver struct {
	model.Base
	RecordCode     string  `gorm:"column:record_code;size:48;uniqueIndex" json:"recordCode"`
	PlantID        uint    `gorm:"column:plant_id;index" json:"plantId"`
	RecordKind     string  `gorm:"column:record_kind;size:24;index" json:"recordKind"` // storage_tank|black_odorous_river
	AssetName      string  `gorm:"column:asset_name;size:128" json:"assetName"`
	DesignVolM3    float64 `gorm:"column:design_vol_m3" json:"designVolM3"`
	CurrentVolM3   float64 `gorm:"column:current_vol_m3" json:"currentVolM3"`
	StorageMode    string  `gorm:"column:storage_mode;size:24;index" json:"storageMode"` // dry_standby|rain_capture|post_drain_flush
	FlushCompleted bool    `gorm:"column:flush_completed" json:"flushCompleted"`
	TransparencyCm float64 `gorm:"column:transparency_cm" json:"transparencyCm"`
	DoMgL          float64 `gorm:"column:do_mg_l" json:"doMgL"`
	Nh3nMgL        float64 `gorm:"column:nh3n_mg_l" json:"nh3nMgL"`
	OrpMv          float64 `gorm:"column:orp_mv" json:"orpMv"`
	BlackOdorGrade string  `gorm:"column:bo_grade;size:16;index" json:"blackOdorGrade"` // severe|mild|clear
	SampleDate     string  `gorm:"column:sample_date;size:10" json:"sampleDate"`
	OperatorName   string  `gorm:"column:operator_name;size:64" json:"operatorName"`
	Note           string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName      string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48DrainStorageRiver) TableName() string { return "t48_drain_storage_rivers" }

// T48HydroEcoFlow 流域取水权台账与生态基流下泄保障考核
type T48HydroEcoFlow struct {
	model.Base
	FlowCode         string  `gorm:"column:flow_code;size:48;uniqueIndex" json:"flowCode"`
	PlantID          uint    `gorm:"column:plant_id;index" json:"plantId"`
	BasinOrRiver     string  `gorm:"column:basin_or_river;size:128" json:"basinOrRiver"`
	ControlSection   string  `gorm:"column:ctrl_point;size:128" json:"controlSection"`
	WaterRightWanM3  float64 `gorm:"column:water_right_wan_m3" json:"waterRightWanM3"`
	ActualUseWanM3   float64 `gorm:"column:actual_use_wan_m3" json:"actualUseWanM3"`
	MinEcoFlowM3S    float64 `gorm:"column:min_eco_flow_m3s" json:"minEcoFlowM3S"`
	ActualFlowM3S    float64 `gorm:"column:actual_flow_m3s" json:"actualFlowM3S"`
	GuaranteeRatePct float64 `gorm:"column:guarantee_rate_pct" json:"guaranteeRatePct"`
	EcoStatus        string  `gorm:"column:eco_status;size:16;index" json:"ecoStatus"` // compliant|warning|breach
	DispatchMeasure  string  `gorm:"column:dispatch_measure;size:512" json:"dispatchMeasure"`
	Period           string  `gorm:"column:stat_period;size:16;index" json:"period"`
	RecorderName     string  `gorm:"column:recorder_name;size:64" json:"recorderName"`
	Note             string  `gorm:"column:remark_note;size:512" json:"note"`
	PlantName        string  `gorm:"-" json:"plantName,omitempty"`
}

func (T48HydroEcoFlow) TableName() string { return "t48_hydro_eco_flows" }

// T48HydroRiverGate 河湖长日常巡河交办闭环 + 闸泵站启闭机/机电维养台账
type T48HydroRiverGate struct {
	model.Base
	ItemCode           string `gorm:"column:item_code;size:48;uniqueIndex" json:"itemCode"`
	PlantID            uint   `gorm:"column:plant_id;index" json:"plantId"`
	ItemKind           string `gorm:"column:item_kind;size:24;index" json:"itemKind"` // river_patrol|gate_maint
	RiverOrStationName string `gorm:"column:river_or_station;size:128" json:"riverOrStationName"`
	ChiefOrMaintainer  string `gorm:"column:chief_or_maintainer;size:64" json:"chiefOrMaintainer"`
	IssueOrTaskTitle   string `gorm:"column:issue_or_task_title;size:255" json:"issueOrTaskTitle"`
	Severity           string `gorm:"column:severity_level;size:16;index" json:"severity"` // high|medium|low
	PatrolOrMaintDate  string `gorm:"column:patrol_or_maint_date;size:10" json:"patrolOrMaintDate"`
	DueDate            string `gorm:"column:due_date;size:10" json:"dueDate"`
	RectifyMeasure     string `gorm:"column:rectify_measure;size:512" json:"rectifyMeasure"`
	PhotoVoucherNo     string `gorm:"column:photo_voucher_no;size:64" json:"photoVoucherNo"`
	WorkOrderID        uint   `gorm:"column:work_order_id;index" json:"workOrderId"`
	WorkOrderCode      string `gorm:"column:work_order_code;size:48" json:"workOrderCode"`
	Status             string `gorm:"column:rec_status;size:24;index" json:"status"` // open|processing|closed
	VerifierName       string `gorm:"column:verifier_name;size:64" json:"verifierName"`
	PlantName          string `gorm:"-" json:"plantName,omitempty"`
}

func (T48HydroRiverGate) TableName() string { return "t48_hydro_river_gates" }

// ---------------------------------------------------------------- 常量与基础工具

var (
	t48DrHySeq uint32

	t48DrHyFacilityTypes = map[string]bool{
		"sewer_pipe": true,
		"rain_pipe":  true,
		"manhole":    true,
		"gully":      true,
	}

	t48DrHyRiskLevels = map[string]bool{
		"high":   true,
		"medium": true,
		"low":    true,
	}

	t48DrHyMisconnTypes = map[string]bool{
		"sewage_to_rain": true,
		"rain_to_sewage": true,
		"illegal_direct": true,
	}

	t48DrHyRecordKinds = map[string]bool{
		"storage_tank":        true,
		"black_odorous_river": true,
	}

	t48DrHyStorageModes = map[string]bool{
		"dry_standby":      true,
		"rain_capture":     true,
		"post_drain_flush": true,
	}

	t48DrHyItemKinds = map[string]bool{
		"river_patrol": true,
		"gate_maint":   true,
	}
)

func t48DrHyRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t48DrHyClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t48DrHyNextCode(prefix string) string {
	n := atomic.AddUint32(&t48DrHySeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t48DrHyNextWoCode(tag string) string {
	n := atomic.AddUint32(&t48DrHySeq, 1) % 10000
	return fmt.Sprintf("WO-%s-%s-%04d", tag, bizNow().Format("060102150405"), n)
}

func t48DrHyID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录编号格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t48DrHyActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "值班管理员"
}

func t48DrHyTodayStr() string {
	return bizNow().Format("2006-01-02")
}

func t48DrHyMonthStr() string {
	return bizNow().Format("2006-01")
}

func t48DrHyPlantMap(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if db == nil || len(ids) == 0 || !db.Migrator().HasTable(&model.Plant{}) {
		return out
	}
	var ps []model.Plant
	db.Where("id IN ?", ids).Find(&ps)
	for _, p := range ps {
		name := strings.TrimSpace(p.ShortName)
		if name == "" {
			name = strings.TrimSpace(p.Name)
		}
		out[p.ID] = name
	}
	return out
}

func t48DrHyOrgPath(db *gorm.DB, plantID uint) string {
	if db == nil || plantID == 0 || !db.Migrator().HasTable(&model.Plant{}) || !db.Migrator().HasTable(&model.Org{}) {
		return ""
	}
	var p model.Plant
	if db.Select("id, org_id").Limit(1).Find(&p, plantID); p.ID == 0 || p.OrgID == 0 {
		return ""
	}
	var o model.Org
	if db.Select("id, path").Limit(1).Find(&o, p.OrgID); o.ID == 0 {
		return ""
	}
	return o.Path
}

func t48DrHyAllowPlant(c *gin.Context, sc *mw.Scope, pid uint, label string) bool {
	if pid == 0 || !bizHasPlant(sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站"+label)
		return false
	}
	return true
}

func t48DrHyFilterPlant(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
	raw := strings.TrimSpace(c.Query("plantId"))
	if raw == "" {
		if len(sc.PlantIDs) == 0 {
			return q.Where("1 = 0"), true
		}
		return q.Where("plant_id IN ?", sc.PlantIDs), true
	}
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站"+label)
		return nil, false
	}
	return q.Where("plant_id = ?", uint(v)), true
}

func t48DrHyPickPlant(c *gin.Context, sc *mw.Scope, requested uint, label string) (uint, bool) {
	if requested == 0 {
		if len(sc.PlantIDs) == 0 {
			resp.Fail(c, http.StatusForbidden, "当前账号无可用厂站"+label)
			return 0, false
		}
		return sc.PlantIDs[0], true
	}
	if !bizHasPlant(sc, requested) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站"+label)
		return 0, false
	}
	return requested, true
}

func t48DrHyBind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return false
	}
	return true
}

// t48DrHyCalcBlackOdorGrade 按住建部《城市黑臭水体整治工作指南》严格判定黑臭等级
// severe：透明度 < 10 cm 或 DO < 0.2 mg/L 或 NH3-N > 15 mg/L 或 ORP < -200 mV
// mild：透明度 < 25 cm 或 DO < 2.0 mg/L 或 NH3-N > 8.0 mg/L 或 ORP < 50 mV
// clear：全部指标达标（消除黑臭长制久清）
func t48DrHyCalcBlackOdorGrade(transparencyCm, doMgL, nh3nMgL, orpMv float64) string {
	if transparencyCm < 10 || doMgL < 0.2 || nh3nMgL > 15 || orpMv < -200 {
		return "severe"
	}
	if transparencyCm < 25 || doMgL < 2.0 || nh3nMgL > 8.0 || orpMv < 50 {
		return "mild"
	}
	return "clear"
}

// t48DrHyCalcEcoStatus 计算生态基流下泄保障状态与瞬时达标率
func t48DrHyCalcEcoStatus(minFlow, actualFlow float64) (status string, ratePct float64) {
	if minFlow > 0 {
		r := (actualFlow / minFlow) * 100.0
		if r > 100 {
			r = 100
		}
		if r < 0 {
			r = 0
		}
		ratePct = t48DrHyRound2(r)
	}
	if actualFlow < minFlow {
		return "breach", ratePct
	}
	if actualFlow < minFlow*1.1 {
		return "warning", ratePct
	}
	return "compliant", ratePct
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT48DrainHydro(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T48DrainDesiltingOrder{},
			&T48DrainThirdPartyProt{},
			&T48DrainMisconnection{},
			&T48DrainStorageRiver{},
			&T48HydroEcoFlow{},
			&T48HydroRiverGate{},
		); err != nil {
			fmt.Println("t48-drain-hydro automigrate:", err)
		}
		_ = PolishT48DrainHydroDemoData(h.DB)
	}
	if a == nil {
		return
	}

	g := a.Group("/biz/t48-drain-hydro", h.bizAudit(), h.bizLoad(), bizMenuGuardAny("drainage", "hydro"))
	needDrainWrite := bizNeedAny("archive.household.edit", "safety.hazard.handle", "safety.hazard.accept")
	needDrainAccept := bizNeedAny("safety.hazard.accept", "archive.household.edit")
	needHydroWrite := bizNeedAny("order.dispatch.edit", "safety.levee.close", "safety.hazard.handle", "safety.hazard.accept")

	// 总览
	bizR(g, http.MethodGet, "/overview", "排水管网生态水利总览", h.t48DrHyOverview)

	// 1. 排水管网清淤养护
	bizR(g, http.MethodGet, "/desilting", "查询排水清淤养护台账", h.t48DrHyDesiltingList)
	bizR(g, http.MethodPost, "/desilting", "新建排水清淤养护计划", needDrainWrite, h.t48DrHyDesiltingCreate)
	bizR(g, http.MethodPost, "/desilting/:id/verify", "验收排水清淤养护与处置联单", needDrainAccept, h.t48DrHyDesiltingVerify)

	// 2. 第三方施工保护四步受控审批
	bizR(g, http.MethodGet, "/third-party", "查询第三方施工保护台账", h.t48DrHyThirdPartyList)
	bizR(g, http.MethodPost, "/third-party", "申报第三方施工保护", needDrainWrite, h.t48DrHyThirdPartyCreate)
	bizR(g, http.MethodPost, "/third-party/:id/approve-scheme", "审批第三方施工保护方案", needDrainAccept, h.t48DrHyThirdPartyApproveScheme)
	bizR(g, http.MethodPost, "/third-party/:id/start-guard", "登记第三方施工进场旁站监护", needDrainWrite, h.t48DrHyThirdPartyStartGuard)
	bizR(g, http.MethodPost, "/third-party/:id/checkin", "现场监护签到", needDrainWrite, h.t48DrHyThirdPartyCheckin)
	bizR(g, http.MethodPost, "/third-party/:id/accept", "第三方施工完工复测验收", needDrainAccept, h.t48DrHyThirdPartyAccept)
	bizR(g, http.MethodPost, "/third-party/:id/suspend", "责令第三方施工停工整改", needDrainAccept, h.t48DrHyThirdPartySuspend)

	// 3. 雨污混错接排查溯源改造
	bizR(g, http.MethodGet, "/misconnections", "查询雨污混错接台账", h.t48DrHyMisconnList)
	bizR(g, http.MethodPost, "/misconnections", "登记雨污混错接问题", needDrainWrite, h.t48DrHyMisconnCreate)
	bizR(g, http.MethodPost, "/misconnections/:id/start-rectify", "启动雨污混错接工程改造", needDrainWrite, h.t48DrHyMisconnStartRectify)
	bizR(g, http.MethodPost, "/misconnections/:id/verify", "验收销号雨污混错接", needDrainAccept, h.t48DrHyMisconnVerify)

	// 4. 调蓄池三态调度与黑臭水体治理评估
	bizR(g, http.MethodGet, "/storage-rivers", "查询调蓄池与黑臭水体台账", h.t48DrHyStorageRiverList)
	bizR(g, http.MethodPost, "/storage-rivers", "登记调蓄池或黑臭水体监测", needDrainWrite, h.t48DrHyStorageRiverCreate)
	bizR(g, http.MethodPost, "/storage-rivers/:id/switch-mode", "切换调蓄池运行模式", needDrainWrite, h.t48DrHyStorageSwitchMode)
	bizR(g, http.MethodPost, "/storage-rivers/:id/sample", "录入黑臭水体监测采样", needDrainWrite, h.t48DrHyRiverSample)

	// 5. 流域取水权与生态基流保障
	bizR(g, http.MethodGet, "/eco-flows", "查询取水权与生态基流台账", h.t48DrHyEcoFlowList)
	bizR(g, http.MethodPost, "/eco-flows", "登记取水权与生态基流监测", needHydroWrite, h.t48DrHyEcoFlowCreate)
	bizR(g, http.MethodPost, "/eco-flows/:id/dispatch", "执行生态补水调度措施", needHydroWrite, h.t48DrHyEcoFlowDispatch)

	// 6. 河湖长巡河与闸泵维养
	bizR(g, http.MethodGet, "/river-gates", "查询河湖长巡河与闸泵维养台账", h.t48DrHyRiverGateList)
	bizR(g, http.MethodPost, "/river-gates", "登记巡河问题或闸泵维养任务", needHydroWrite, h.t48DrHyRiverGateCreate)
	bizR(g, http.MethodPost, "/river-gates/:id/dispatch", "交办派单并联动工单", needHydroWrite, h.t48DrHyRiverGateDispatch)
	bizR(g, http.MethodPost, "/river-gates/:id/close", "巡河销号或闸泵维养验收", needHydroWrite, h.t48DrHyRiverGateClose)
}

// ---------------------------------------------------------------- 总览统计

func (h *H) t48DrHyOverview(c *gin.Context) {
	sc := mw.Get(c)
	out := gin.H{
		"desilting": gin.H{
			"total": 0, "verified": 0, "executing": 0, "planned": 0,
			"planLengthM": 0.0, "actualLengthM": 0.0, "sludgeM3": 0.0, "completePct": nil,
		},
		"thirdParty": gin.H{
			"total": 0, "reported": 0, "schemeApproved": 0, "activeGuard": 0, "accepted": 0, "suspended": 0, "highRisk": 0,
		},
		"misconnections": gin.H{
			"total": 0, "found": 0, "rectifying": 0, "verified": 0, "closePct": nil, "codReduceKgD": 0.0,
		},
		"storageRivers": gin.H{
			"tankTotal": 0, "tankStandby": 0, "tankCapture": 0, "tankFlush": 0,
			"riverTotal": 0, "riverClear": 0, "riverMild": 0, "riverSevere": 0, "riverClearPct": nil,
		},
		"ecoFlows": gin.H{
			"total": 0, "compliant": 0, "warning": 0, "breach": 0, "passRatePct": nil,
			"waterRightWanM3": 0.0, "actualUseWanM3": 0.0,
		},
		"riverGates": gin.H{
			"total": 0, "open": 0, "processing": 0, "closed": 0,
			"patrolPending": 0, "gateMaintPending": 0,
		},
		"charts": gin.H{
			"drainProgress": []gin.H{},
			"riverQuality":  []gin.H{},
			"ecoCompare":    []gin.H{},
			"riverGateStat": []gin.H{},
		},
	}

	plantIDs := sc.PlantIDs
	if raw := strings.TrimSpace(c.Query("plantId")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站总览数据")
			return
		}
		plantIDs = []uint{uint(v)}
	}
	if len(plantIDs) == 0 {
		resp.OK(c, out)
		return
	}

	// 1. 清淤养护
	var desilts []T48DrainDesiltingOrder
	h.DB.Where("plant_id IN ?", plantIDs).Find(&desilts)
	var dVerified, dExec, dPlan int
	var dPlanLen, dActLen, dSludge float64
	for _, r := range desilts {
		dPlanLen += r.PlanLengthM
		dActLen += r.ActualLengthM
		dSludge += r.SludgeM3
		switch r.Status {
		case "verified":
			dVerified++
		case "executing":
			dExec++
		default:
			dPlan++
		}
	}
	var dCompletePct any
	if dPlanLen > 0 {
		pct := dActLen * 100.0 / dPlanLen
		if pct > 100 {
			pct = 100
		}
		dCompletePct = t48DrHyRound2(pct)
	}
	out["desilting"] = gin.H{
		"total": len(desilts), "verified": dVerified, "executing": dExec, "planned": dPlan,
		"planLengthM": t48DrHyRound2(dPlanLen), "actualLengthM": t48DrHyRound2(dActLen),
		"sludgeM3": t48DrHyRound2(dSludge), "completePct": dCompletePct,
	}

	// 2. 第三方施工保护
	var prots []T48DrainThirdPartyProt
	h.DB.Where("plant_id IN ?", plantIDs).Find(&prots)
	var tpRep, tpApp, tpGuard, tpAcc, tpSusp, tpHigh int
	for _, r := range prots {
		if r.RiskLevel == "high" {
			tpHigh++
		}
		switch r.Stage {
		case "reported":
			tpRep++
		case "scheme_approved":
			tpApp++
		case "guardian_on_site":
			tpGuard++
		case "accepted":
			tpAcc++
		case "suspended":
			tpSusp++
		}
	}
	out["thirdParty"] = gin.H{
		"total": len(prots), "reported": tpRep, "schemeApproved": tpApp,
		"activeGuard": tpGuard, "accepted": tpAcc, "suspended": tpSusp, "highRisk": tpHigh,
	}

	// 3. 雨污混错接
	var mcs []T48DrainMisconnection
	h.DB.Where("plant_id IN ?", plantIDs).Find(&mcs)
	var mcFound, mcRect, mcVer int
	var mcCod float64
	for _, r := range mcs {
		switch r.Status {
		case "verified":
			mcVer++
			mcCod += r.EstCodReduceKgD
		case "rectifying":
			mcRect++
		default:
			mcFound++
		}
	}
	var mcClosePct any
	if len(mcs) > 0 {
		mcClosePct = t48DrHyRound2(float64(mcVer) * 100.0 / float64(len(mcs)))
	}
	out["misconnections"] = gin.H{
		"total": len(mcs), "found": mcFound, "rectifying": mcRect, "verified": mcVer,
		"closePct": mcClosePct, "codReduceKgD": t48DrHyRound2(mcCod),
	}

	// 4. 调蓄池与黑臭水体
	var srs []T48DrainStorageRiver
	h.DB.Where("plant_id IN ?", plantIDs).Find(&srs)
	var tTotal, tStandby, tCapture, tFlush int
	var rTotal, rClear, rMild, rSevere int
	riverQuality := make([]gin.H, 0)
	for _, r := range srs {
		if r.RecordKind == "storage_tank" {
			tTotal++
			switch r.StorageMode {
			case "rain_capture":
				tCapture++
			case "post_drain_flush":
				tFlush++
			default:
				tStandby++
			}
		} else {
			rTotal++
			switch r.BlackOdorGrade {
			case "severe":
				rSevere++
			case "mild":
				rMild++
			default:
				rClear++
			}
			riverQuality = append(riverQuality, gin.H{
				"name":           r.AssetName,
				"transparencyCm": r.TransparencyCm,
				"doMgL":          r.DoMgL,
				"nh3nMgL":        r.Nh3nMgL,
				"orpMv":          r.OrpMv,
				"grade":          r.BlackOdorGrade,
			})
		}
	}
	var rClearPct any
	if rTotal > 0 {
		rClearPct = t48DrHyRound2(float64(rClear) * 100.0 / float64(rTotal))
	}
	out["storageRivers"] = gin.H{
		"tankTotal": tTotal, "tankStandby": tStandby, "tankCapture": tCapture, "tankFlush": tFlush,
		"riverTotal": rTotal, "riverClear": rClear, "riverMild": rMild, "riverSevere": rSevere, "riverClearPct": rClearPct,
	}

	// 5. 生态基流
	var ecos []T48HydroEcoFlow
	h.DB.Where("plant_id IN ?", plantIDs).Find(&ecos)
	var eComp, eWarn, eBreach int
	var eRight, eUse float64
	ecoCompare := make([]gin.H, 0, len(ecos))
	for _, r := range ecos {
		eRight += r.WaterRightWanM3
		eUse += r.ActualUseWanM3
		switch r.EcoStatus {
		case "breach":
			eBreach++
		case "warning":
			eWarn++
		default:
			eComp++
		}
		ecoCompare = append(ecoCompare, gin.H{
			"name":       r.ControlSection,
			"minFlow":    r.MinEcoFlowM3S,
			"actualFlow": r.ActualFlowM3S,
			"status":     r.EcoStatus,
		})
	}
	var ePassPct any
	if len(ecos) > 0 {
		ePassPct = t48DrHyRound2(float64(eComp+eWarn) * 100.0 / float64(len(ecos)))
	}
	out["ecoFlows"] = gin.H{
		"total": len(ecos), "compliant": eComp, "warning": eWarn, "breach": eBreach,
		"passRatePct": ePassPct, "waterRightWanM3": t48DrHyRound2(eRight), "actualUseWanM3": t48DrHyRound2(eUse),
	}

	// 6. 巡河与闸泵维养
	var rgs []T48HydroRiverGate
	h.DB.Where("plant_id IN ?", plantIDs).Find(&rgs)
	var rgOpen, rgProc, rgClosed, patrolPend, gatePend int
	var pOpen, pProc, pClosed, gOpen, gProc, gClosed int
	for _, r := range rgs {
		isPatrol := r.ItemKind == "river_patrol"
		switch r.Status {
		case "closed":
			rgClosed++
			if isPatrol {
				pClosed++
			} else {
				gClosed++
			}
		case "processing":
			rgProc++
			if isPatrol {
				pProc++
				patrolPend++
			} else {
				gProc++
				gatePend++
			}
		default:
			rgOpen++
			if isPatrol {
				pOpen++
				patrolPend++
			} else {
				gOpen++
				gatePend++
			}
		}
	}
	out["riverGates"] = gin.H{
		"total": len(rgs), "open": rgOpen, "processing": rgProc, "closed": rgClosed,
		"patrolPending": patrolPend, "gateMaintPending": gatePend,
	}

	out["charts"] = gin.H{
		"drainProgress": []gin.H{
			{"name": "清淤养护", "done": dVerified, "doing": dExec, "todo": dPlan},
			{"name": "混错接改造", "done": mcVer, "doing": mcRect, "todo": mcFound},
			{"name": "施工保护", "done": tpAcc, "doing": tpGuard + tpApp, "todo": tpRep + tpSusp},
		},
		"riverQuality": riverQuality,
		"ecoCompare":   ecoCompare,
		"riverGateStat": []gin.H{
			{"name": "河湖长巡河", "open": pOpen, "processing": pProc, "closed": pClosed},
			{"name": "闸泵机电维养", "open": gOpen, "processing": gProc, "closed": gClosed},
		},
	}
	resp.OK(c, out)
}

// ---------------------------------------------------------------- 1. 排水管网清淤养护

func (h *H) t48DrHyDesiltingList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainDesiltingOrder{}), "清淤养护台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("rec_status = ?", st)
	}
	if ft := strings.TrimSpace(c.Query("facilityType")); ft != "" {
		q = q.Where("facility_type = ?", ft)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("order_code LIKE ? OR road_area LIKE ? OR team_name LIKE ?", like, like, like)
	}
	var list []T48DrainDesiltingOrder
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyDesiltingCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID      uint    `json:"plantId"`
		OrderCode    string  `json:"orderCode"`
		RoadSection  string  `json:"roadSection"`
		FacilityType string  `json:"facilityType"`
		PipeDn       string  `json:"pipeDn"`
		PlanLengthM  float64 `json:"planLengthM"`
		TeamName     string  `json:"teamName"`
		PlannedDate  string  `json:"plannedDate"`
		Status       string  `json:"status"`
		Note         string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "清淤养护计划")
	if !ok {
		return
	}
	road := strings.TrimSpace(in.RoadSection)
	if road == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写清淤路段或片区名称")
		return
	}
	ft := strings.TrimSpace(in.FacilityType)
	if !t48DrHyFacilityTypes[ft] {
		resp.Fail(c, http.StatusBadRequest, "设施类型必须为 sewer_pipe、rain_pipe、manhole 或 gully")
		return
	}
	if in.PlanLengthM <= 0 {
		resp.Fail(c, http.StatusBadRequest, "计划清淤长度必须大于 0 m")
		return
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "planned"
	}
	if status != "planned" && status != "executing" {
		resp.Fail(c, http.StatusBadRequest, "新建清淤计划初始状态仅允许 planned 或 executing")
		return
	}
	code := strings.TrimSpace(in.OrderCode)
	if code == "" {
		code = t48DrHyNextCode("DS")
	}
	plannedDate := strings.TrimSpace(in.PlannedDate)
	if plannedDate == "" {
		plannedDate = t48DrHyTodayStr()
	}
	row := T48DrainDesiltingOrder{
		OrderCode:    t48DrHyClip(code, 48),
		PlantID:      pid,
		RoadSection:  t48DrHyClip(road, 128),
		FacilityType: ft,
		PipeDn:       t48DrHyClip(in.PipeDn, 32),
		PlanLengthM:  t48DrHyRound2(in.PlanLengthM),
		TeamName:     t48DrHyClip(in.TeamName, 64),
		PlannedDate:  t48DrHyClip(plannedDate, 10),
		Status:       status,
		Note:         t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "清淤计划编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyDesiltingVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		ActualLengthM   *float64 `json:"actualLengthM"`
		SludgeM3        *float64 `json:"sludgeM3"`
		DisposalVoucher string   `json:"disposalVoucher"`
		CompletedDate   string   `json:"completedDate"`
		VerifierName    string   `json:"verifierName"`
		Note            string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainDesiltingOrder
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到清淤养护单据")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "清淤养护单据") {
		return
	}
	if row.Status == "verified" {
		resp.Fail(c, http.StatusBadRequest, "该清淤养护单据已完成验收，请勿重复操作")
		return
	}
	if in.ActualLengthM == nil || *in.ActualLengthM <= 0 {
		resp.Fail(c, http.StatusBadRequest, "验收时实清长度必须大于 0 m")
		return
	}
	if in.SludgeM3 == nil || *in.SludgeM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写有效清出淤泥量（不小于 0 m³）")
		return
	}
	voucher := strings.TrimSpace(in.DisposalVoucher)
	if voucher == "" {
		resp.Fail(c, http.StatusBadRequest, "必须填写合规淤泥外运处置联单号，严禁清淤淤泥无联单偷排")
		return
	}
	verifier := strings.TrimSpace(in.VerifierName)
	if verifier == "" {
		resp.Fail(c, http.StatusBadRequest, "验收人姓名不能为空")
		return
	}
	doneDate := strings.TrimSpace(in.CompletedDate)
	if doneDate == "" {
		doneDate = t48DrHyTodayStr()
	}
	row.ActualLengthM = t48DrHyRound2(*in.ActualLengthM)
	row.SludgeM3 = t48DrHyRound2(*in.SludgeM3)
	row.DisposalVoucher = t48DrHyClip(voucher, 64)
	row.CompletedDate = t48DrHyClip(doneDate, 10)
	row.VerifierName = t48DrHyClip(verifier, 64)
	row.Status = "verified"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "清淤验收保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 2. 第三方施工保护四步受控审批

func (h *H) t48DrHyThirdPartyList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainThirdPartyProt{}), "第三方施工保护台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("stage")); st != "" {
		q = q.Where("prot_stage = ?", st)
	}
	if rl := strings.TrimSpace(c.Query("riskLevel")); rl != "" {
		q = q.Where("risk_level = ?", rl)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("prot_code LIKE ? OR project_name LIKE ? OR constructor_org LIKE ?", like, like, like)
	}
	var list []T48DrainThirdPartyProt
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyThirdPartyCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID          uint    `json:"plantId"`
		ProtCode         string  `json:"protCode"`
		ProjectName      string  `json:"projectName"`
		ConstructorOrg   string  `json:"constructorOrg"`
		AffectedPipeDesc string  `json:"affectedPipeDesc"`
		DistanceToPipeM  float64 `json:"distanceToPipeM"`
		RiskLevel        string  `json:"riskLevel"`
		ApplicantName    string  `json:"applicantName"`
		Note             string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "第三方施工保护申报")
	if !ok {
		return
	}
	proj := strings.TrimSpace(in.ProjectName)
	org := strings.TrimSpace(in.ConstructorOrg)
	pipeDesc := strings.TrimSpace(in.AffectedPipeDesc)
	if proj == "" || org == "" || pipeDesc == "" {
		resp.Fail(c, http.StatusBadRequest, "工程名称、施工单位及受影响管线说明均为必填项")
		return
	}
	if in.DistanceToPipeM < 0 {
		resp.Fail(c, http.StatusBadRequest, "距管线净距不能为负数")
		return
	}
	risk := strings.TrimSpace(in.RiskLevel)
	if risk == "" {
		risk = "medium"
	}
	if !t48DrHyRiskLevels[risk] {
		resp.Fail(c, http.StatusBadRequest, "风险等级必须为 high、medium 或 low")
		return
	}
	applicant := strings.TrimSpace(in.ApplicantName)
	if applicant == "" {
		applicant = t48DrHyActor(c)
	}
	code := strings.TrimSpace(in.ProtCode)
	if code == "" {
		code = t48DrHyNextCode("TP")
	}
	row := T48DrainThirdPartyProt{
		ProtCode:         t48DrHyClip(code, 48),
		PlantID:          pid,
		ProjectName:      t48DrHyClip(proj, 128),
		ConstructorOrg:   t48DrHyClip(org, 128),
		AffectedPipeDesc: t48DrHyClip(pipeDesc, 255),
		DistanceToPipeM:  t48DrHyRound2(in.DistanceToPipeM),
		RiskLevel:        risk,
		ApplicantName:    t48DrHyClip(applicant, 64),
		Stage:            "reported",
		Note:             t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "第三方施工保护编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyApproveScheme(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		ProtSchemeNo   string `json:"protSchemeNo"`
		BriefingRecord string `json:"briefingRecord"`
		ApproverName   string `json:"approverName"`
		Note           string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "reported" {
		resp.Fail(c, http.StatusBadRequest, "仅允许对已申报（reported）单据执行保护方案审批，严禁跳步")
		return
	}
	schemeNo := strings.TrimSpace(in.ProtSchemeNo)
	brief := strings.TrimSpace(in.BriefingRecord)
	if schemeNo == "" || brief == "" {
		resp.Fail(c, http.StatusBadRequest, "保护方案编号与管线现场交底确认记录均为必填项")
		return
	}
	approver := strings.TrimSpace(in.ApproverName)
	if approver == "" {
		approver = t48DrHyActor(c)
	}
	if strings.EqualFold(approver, strings.TrimSpace(row.ApplicantName)) {
		resp.Fail(c, http.StatusBadRequest, "保护方案审批人与申报人不得为同一人")
		return
	}
	row.ProtSchemeNo = t48DrHyClip(schemeNo, 64)
	row.BriefingRecord = t48DrHyClip(brief, 512)
	row.ApproverName = t48DrHyClip(approver, 64)
	row.Stage = "scheme_approved"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "方案审批保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyStartGuard(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		GuardianName string `json:"guardianName"`
		Note         string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "scheme_approved" {
		resp.Fail(c, http.StatusBadRequest, "须先完成保护方案审批（scheme_approved），方可进入进场监护")
		return
	}
	guardian := strings.TrimSpace(in.GuardianName)
	if guardian == "" {
		resp.Fail(c, http.StatusBadRequest, "现场旁站监护人姓名不能为空")
		return
	}
	row.GuardianName = t48DrHyClip(guardian, 64)
	row.Stage = "guardian_on_site"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "进场监护登记失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyCheckin(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		GuardianName string `json:"guardianName"`
		Note         string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "guardian_on_site" {
		resp.Fail(c, http.StatusBadRequest, "仅进场监护中（guardian_on_site）的施工单可执行现场签到")
		return
	}
	if g := strings.TrimSpace(in.GuardianName); g != "" {
		row.GuardianName = t48DrHyClip(g, 64)
	}
	row.CheckinCount++
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "监护签到保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartyAccept(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		SettlementMm *float64 `json:"settlementMm"`
		Note         string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage != "guardian_on_site" {
		resp.Fail(c, http.StatusBadRequest, "须处于进场监护中（guardian_on_site）方可办理完工复测验收")
		return
	}
	if row.CheckinCount < 1 {
		resp.Fail(c, http.StatusBadRequest, "无现场旁站监护签到记录，禁止直接验收")
		return
	}
	if in.SettlementMm == nil || *in.SettlementMm < 0 {
		resp.Fail(c, http.StatusBadRequest, "请填写有效完工复测管线沉降量（不小于 0 mm）")
		return
	}
	if *in.SettlementMm > 20 {
		resp.Fail(c, http.StatusBadRequest, "完工复测管线沉降量超过 20mm 安全限值，须先整改或责令停工，不可直接通过验收")
		return
	}
	row.SettlementMm = t48DrHyRound2(*in.SettlementMm)
	row.Stage = "accepted"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "完工复测验收保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyThirdPartySuspend(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		SuspendReason   string `json:"suspendReason"`
		CreateWorkOrder *bool  `json:"createWorkOrder"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainThirdPartyProt
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到第三方施工保护单")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "第三方施工保护单") {
		return
	}
	if row.Stage == "accepted" {
		resp.Fail(c, http.StatusBadRequest, "已完工验收单据不可责令停工")
		return
	}
	reason := strings.TrimSpace(in.SuspendReason)
	if reason == "" {
		resp.Fail(c, http.StatusBadRequest, "责令停工必须填写具体停工整改原因")
		return
	}
	createWO := true
	if in.CreateWorkOrder != nil {
		createWO = *in.CreateWorkOrder
	}
	actor := t48DrHyActor(c)
	var createdWO *model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		row.Stage = "suspended"
		row.SuspendReason = t48DrHyClip(reason, 512)
		if createWO && tx.Migrator().HasTable(&model.WorkOrder{}) {
			due := bizNow().Add(24 * time.Hour)
			wo := model.WorkOrder{
				Code:     t48DrHyNextWoCode("TP"),
				PlantID:  row.PlantID,
				OrgPath:  t48DrHyOrgPath(tx, row.PlantID),
				Type:     "巡检",
				Title:    t48DrHyClip(fmt.Sprintf("第三方施工停工执法巡查：%s（%s）", row.ProjectName, row.ProtCode), 255),
				Content:  fmt.Sprintf("保护单号：%s\n施工单位：%s\n受影响管线：%s\n停工原因：%s\n下达人：%s", row.ProtCode, row.ConstructorOrg, row.AffectedPipeDesc, reason, actor),
				Priority: 1,
				Status:   "pending",
				Creator:  actor,
				DueAt:    &due,
			}
			if err := tx.Create(&wo).Error; err != nil {
				return err
			}
			row.WorkOrderID = wo.ID
			row.WorkOrderCode = wo.Code
			createdWO = &wo
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "停工整改指令下达失败")
		return
	}
	resp.OK(c, gin.H{"record": row, "workOrder": createdWO})
}

// ---------------------------------------------------------------- 3. 雨污混错接排查溯源改造

func (h *H) t48DrHyMisconnList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainMisconnection{}), "雨污混错接台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("rec_status = ?", st)
	}
	if mt := strings.TrimSpace(c.Query("misconnType")); mt != "" {
		q = q.Where("misconn_type = ?", mt)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("case_code LIKE ? OR source_unit LIKE ? OR address_desc LIKE ?", like, like, like)
	}
	var list []T48DrainMisconnection
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyMisconnCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID         uint    `json:"plantId"`
		CaseCode        string  `json:"caseCode"`
		DistrictName    string  `json:"districtName"`
		AddressDesc     string  `json:"addressDesc"`
		MisconnType     string  `json:"misconnType"`
		SourceUnit      string  `json:"sourceUnit"`
		EstLeakM3D      float64 `json:"estLeakM3D"`
		EstCodReduceKgD float64 `json:"estCodReduceKgD"`
		DesignPlan      string  `json:"designPlan"`
		RectifyUnit     string  `json:"rectifyUnit"`
		Note            string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "雨污混错接问题")
	if !ok {
		return
	}
	addr := strings.TrimSpace(in.AddressDesc)
	unit := strings.TrimSpace(in.SourceUnit)
	if addr == "" || unit == "" {
		resp.Fail(c, http.StatusBadRequest, "错接位置描述及涉事单位均为必填项")
		return
	}
	mt := strings.TrimSpace(in.MisconnType)
	if !t48DrHyMisconnTypes[mt] {
		resp.Fail(c, http.StatusBadRequest, "混错接类型必须为 sewage_to_rain、rain_to_sewage 或 illegal_direct")
		return
	}
	if in.EstLeakM3D < 0 || in.EstCodReduceKgD < 0 {
		resp.Fail(c, http.StatusBadRequest, "错接水量与 COD 削减量不能为负数")
		return
	}
	code := strings.TrimSpace(in.CaseCode)
	if code == "" {
		code = t48DrHyNextCode("MC")
	}
	row := T48DrainMisconnection{
		CaseCode:        t48DrHyClip(code, 48),
		PlantID:         pid,
		DistrictName:    t48DrHyClip(in.DistrictName, 64),
		AddressDesc:     t48DrHyClip(addr, 255),
		MisconnType:     mt,
		SourceUnit:      t48DrHyClip(unit, 128),
		EstLeakM3D:      t48DrHyRound2(in.EstLeakM3D),
		EstCodReduceKgD: t48DrHyRound2(in.EstCodReduceKgD),
		DesignPlan:      t48DrHyClip(in.DesignPlan, 512),
		RectifyUnit:     t48DrHyClip(in.RectifyUnit, 128),
		WaterTestPassed: false,
		Status:          "found",
		Note:            t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "混错接案件编号已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyMisconnStartRectify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		DesignPlan  string `json:"designPlan"`
		RectifyUnit string `json:"rectifyUnit"`
		Note        string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainMisconnection
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到雨污混错接记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "雨污混错接记录") {
		return
	}
	if row.Status != "found" {
		resp.Fail(c, http.StatusBadRequest, "仅已排查发现（found）的记录可启动工程改造")
		return
	}
	if dp := strings.TrimSpace(in.DesignPlan); dp != "" {
		row.DesignPlan = t48DrHyClip(dp, 512)
	}
	if ru := strings.TrimSpace(in.RectifyUnit); ru != "" {
		row.RectifyUnit = t48DrHyClip(ru, 128)
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	row.Status = "rectifying"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "启动改造保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyMisconnVerify(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		WaterTestPassed *bool  `json:"waterTestPassed"`
		VerifierName    string `json:"verifierName"`
		Note            string `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainMisconnection
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到雨污混错接记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "雨污混错接记录") {
		return
	}
	if row.Status != "rectifying" {
		resp.Fail(c, http.StatusBadRequest, "混错接记录须处于改造中（rectifying）方可验收销号，严禁跳步")
		return
	}
	passed := row.WaterTestPassed
	if in.WaterTestPassed != nil {
		passed = *in.WaterTestPassed
	}
	if !passed {
		resp.Fail(c, http.StatusBadRequest, "未通过通水/闭水试验，禁止验收销号")
		return
	}
	verifier := strings.TrimSpace(in.VerifierName)
	if verifier == "" {
		resp.Fail(c, http.StatusBadRequest, "验收销号人姓名不能为空")
		return
	}
	row.WaterTestPassed = true
	row.VerifierName = t48DrHyClip(verifier, 64)
	row.Status = "verified"
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "混错接销号保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 4. 调蓄池三态调度与黑臭水体治理评估

func (h *H) t48DrHyStorageRiverList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48DrainStorageRiver{}), "调蓄池与黑臭水体台账")
	if !ok {
		return
	}
	if rk := strings.TrimSpace(c.Query("recordKind")); rk != "" {
		q = q.Where("record_kind = ?", rk)
	}
	if gr := strings.TrimSpace(c.Query("grade")); gr != "" {
		q = q.Where("bo_grade = ?", gr)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("record_code LIKE ? OR asset_name LIKE ?", like, like)
	}
	var list []T48DrainStorageRiver
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyStorageRiverCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID        uint    `json:"plantId"`
		RecordCode     string  `json:"recordCode"`
		RecordKind     string  `json:"recordKind"`
		AssetName      string  `json:"assetName"`
		DesignVolM3    float64 `json:"designVolM3"`
		CurrentVolM3   float64 `json:"currentVolM3"`
		StorageMode    string  `json:"storageMode"`
		FlushCompleted bool    `json:"flushCompleted"`
		TransparencyCm float64 `json:"transparencyCm"`
		DoMgL          float64 `json:"doMgL"`
		Nh3nMgL        float64 `json:"nh3nMgL"`
		OrpMv          float64 `json:"orpMv"`
		SampleDate     string  `json:"sampleDate"`
		OperatorName   string  `json:"operatorName"`
		Note           string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "调蓄池或河道断面")
	if !ok {
		return
	}
	rk := strings.TrimSpace(in.RecordKind)
	if !t48DrHyRecordKinds[rk] {
		resp.Fail(c, http.StatusBadRequest, "记录类型必须为 storage_tank 或 black_odorous_river")
		return
	}
	name := strings.TrimSpace(in.AssetName)
	if name == "" {
		resp.Fail(c, http.StatusBadRequest, "调蓄池或河道断面名称不能为空")
		return
	}
	code := strings.TrimSpace(in.RecordCode)
	if code == "" {
		code = t48DrHyNextCode("SR")
	}
	sampleDate := strings.TrimSpace(in.SampleDate)
	if sampleDate == "" {
		sampleDate = t48DrHyTodayStr()
	}
	op := strings.TrimSpace(in.OperatorName)
	if op == "" {
		op = t48DrHyActor(c)
	}
	row := T48DrainStorageRiver{
		RecordCode:   t48DrHyClip(code, 48),
		PlantID:      pid,
		RecordKind:   rk,
		AssetName:    t48DrHyClip(name, 128),
		SampleDate:   t48DrHyClip(sampleDate, 10),
		OperatorName: t48DrHyClip(op, 64),
		Note:         t48DrHyClip(in.Note, 512),
	}
	if rk == "storage_tank" {
		if in.DesignVolM3 <= 0 {
			resp.Fail(c, http.StatusBadRequest, "调蓄池有效容积必须大于 0 m³")
			return
		}
		if in.CurrentVolM3 < 0 || in.CurrentVolM3 > in.DesignVolM3 {
			resp.Fail(c, http.StatusBadRequest, "当前蓄水量须介于 0 与设计有效容积之间")
			return
		}
		mode := strings.TrimSpace(in.StorageMode)
		if mode == "" {
			mode = "dry_standby"
		}
		if !t48DrHyStorageModes[mode] {
			resp.Fail(c, http.StatusBadRequest, "调蓄池运行模式必须为 dry_standby、rain_capture 或 post_drain_flush")
			return
		}
		if mode == "dry_standby" && in.CurrentVolM3 > in.DesignVolM3*0.05+1e-9 {
			resp.Fail(c, http.StatusBadRequest, "旱季空池待命状态下当前蓄水量不得超过设计容积的 5%")
			return
		}
		row.DesignVolM3 = t48DrHyRound2(in.DesignVolM3)
		row.CurrentVolM3 = t48DrHyRound2(in.CurrentVolM3)
		row.StorageMode = mode
		row.FlushCompleted = in.FlushCompleted
		if mode == "dry_standby" {
			row.FlushCompleted = true
		}
	} else {
		if in.TransparencyCm < 0 || in.DoMgL < 0 || in.Nh3nMgL < 0 {
			resp.Fail(c, http.StatusBadRequest, "透明度、溶解氧及氨氮实测值不能为负数")
			return
		}
		row.TransparencyCm = t48DrHyRound2(in.TransparencyCm)
		row.DoMgL = t48DrHyRound2(in.DoMgL)
		row.Nh3nMgL = t48DrHyRound2(in.Nh3nMgL)
		row.OrpMv = t48DrHyRound2(in.OrpMv)
		// 严格由服务端按住建部标准自动判定，绝不采信前端传入等级
		row.BlackOdorGrade = t48DrHyCalcBlackOdorGrade(row.TransparencyCm, row.DoMgL, row.Nh3nMgL, row.OrpMv)
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "调蓄池/河道记录编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyStorageSwitchMode(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		StorageMode    string   `json:"storageMode"`
		CurrentVolM3   *float64 `json:"currentVolM3"`
		FlushCompleted *bool    `json:"flushCompleted"`
		OperatorName   string   `json:"operatorName"`
		Note           string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainStorageRiver
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到调蓄池记录")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "调蓄池记录") {
		return
	}
	if row.RecordKind != "storage_tank" {
		resp.Fail(c, http.StatusBadRequest, "该记录不是调蓄池设施，不支持模式切换")
		return
	}
	target := strings.TrimSpace(in.StorageMode)
	if !t48DrHyStorageModes[target] {
		resp.Fail(c, http.StatusBadRequest, "目标模式必须为 dry_standby、rain_capture 或 post_drain_flush")
		return
	}
	curVol := row.CurrentVolM3
	if in.CurrentVolM3 != nil {
		curVol = *in.CurrentVolM3
	}
	if curVol < 0 || curVol > row.DesignVolM3 {
		resp.Fail(c, http.StatusBadRequest, "当前蓄水量不得为负且不得超过设计有效容积")
		return
	}
	flushDone := row.FlushCompleted
	if in.FlushCompleted != nil {
		flushDone = *in.FlushCompleted
	}
	// 硬门禁：严禁从 rain_capture 跳过 post_drain_flush 直接切回 dry_standby
	if row.StorageMode == "rain_capture" && target == "dry_standby" {
		resp.Fail(c, http.StatusBadRequest, "严禁从降雨截流蓄水跳过雨后抽排冲洗直接切回旱季空池待命")
		return
	}
	// 硬门禁：切回 dry_standby 须满足冲洗完成且余水 ≤ 5% 设计容积
	if target == "dry_standby" {
		if !flushDone {
			resp.Fail(c, http.StatusBadRequest, "须完成雨后清淤冲洗后方可恢复旱季空池待命")
			return
		}
		if curVol > row.DesignVolM3*0.05+1e-9 {
			resp.Fail(c, http.StatusBadRequest, "当前余水量超过设计容积 5%，未抽空待命禁止切回旱季空池待命")
			return
		}
	}
	if target == "rain_capture" && row.StorageMode != "rain_capture" {
		flushDone = false
	}
	row.StorageMode = target
	row.CurrentVolM3 = t48DrHyRound2(curVol)
	row.FlushCompleted = flushDone
	if op := strings.TrimSpace(in.OperatorName); op != "" {
		row.OperatorName = t48DrHyClip(op, 64)
	} else {
		row.OperatorName = t48DrHyActor(c)
	}
	row.SampleDate = t48DrHyTodayStr()
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "调蓄池模式切换失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyRiverSample(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		TransparencyCm *float64 `json:"transparencyCm"`
		DoMgL          *float64 `json:"doMgL"`
		Nh3nMgL        *float64 `json:"nh3nMgL"`
		OrpMv          *float64 `json:"orpMv"`
		SampleDate     string   `json:"sampleDate"`
		OperatorName   string   `json:"operatorName"`
		Note           string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48DrainStorageRiver
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到黑臭水体监测断面")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "黑臭水体监测断面") {
		return
	}
	if row.RecordKind != "black_odorous_river" {
		resp.Fail(c, http.StatusBadRequest, "该记录不是河道水质断面，不支持黑臭水体采样评估")
		return
	}
	if in.TransparencyCm == nil || in.DoMgL == nil || in.Nh3nMgL == nil || in.OrpMv == nil {
		resp.Fail(c, http.StatusBadRequest, "透明度、溶解氧、氨氮与 ORP 四项实测指标必须齐全")
		return
	}
	if *in.TransparencyCm < 0 || *in.DoMgL < 0 || *in.Nh3nMgL < 0 {
		resp.Fail(c, http.StatusBadRequest, "透明度、溶解氧与氨氮实测值不能为负数")
		return
	}
	row.TransparencyCm = t48DrHyRound2(*in.TransparencyCm)
	row.DoMgL = t48DrHyRound2(*in.DoMgL)
	row.Nh3nMgL = t48DrHyRound2(*in.Nh3nMgL)
	row.OrpMv = t48DrHyRound2(*in.OrpMv)
	row.BlackOdorGrade = t48DrHyCalcBlackOdorGrade(row.TransparencyCm, row.DoMgL, row.Nh3nMgL, row.OrpMv)
	if sd := strings.TrimSpace(in.SampleDate); sd != "" {
		row.SampleDate = t48DrHyClip(sd, 10)
	} else {
		row.SampleDate = t48DrHyTodayStr()
	}
	if op := strings.TrimSpace(in.OperatorName); op != "" {
		row.OperatorName = t48DrHyClip(op, 64)
	} else {
		row.OperatorName = t48DrHyActor(c)
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "黑臭水体采样评估保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 5. 流域取水权与生态基流保障

func (h *H) t48DrHyEcoFlowList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48HydroEcoFlow{}), "取水权与生态基流台账")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("ecoStatus")); st != "" {
		q = q.Where("eco_status = ?", st)
	}
	if pd := strings.TrimSpace(c.Query("period")); pd != "" {
		q = q.Where("stat_period = ?", pd)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("flow_code LIKE ? OR basin_or_river LIKE ? OR ctrl_point LIKE ?", like, like, like)
	}
	var list []T48HydroEcoFlow
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyEcoFlowCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID         uint    `json:"plantId"`
		FlowCode        string  `json:"flowCode"`
		BasinOrRiver    string  `json:"basinOrRiver"`
		ControlSection  string  `json:"controlSection"`
		WaterRightWanM3 float64 `json:"waterRightWanM3"`
		ActualUseWanM3  float64 `json:"actualUseWanM3"`
		MinEcoFlowM3S   float64 `json:"minEcoFlowM3S"`
		ActualFlowM3S   float64 `json:"actualFlowM3S"`
		DispatchMeasure string  `json:"dispatchMeasure"`
		Period          string  `json:"period"`
		RecorderName    string  `json:"recorderName"`
		Note            string  `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "取水权与生态基流记录")
	if !ok {
		return
	}
	basin := strings.TrimSpace(in.BasinOrRiver)
	ctrl := strings.TrimSpace(in.ControlSection)
	if basin == "" || ctrl == "" {
		resp.Fail(c, http.StatusBadRequest, "流域/河湖名称与考核断面名称均为必填项")
		return
	}
	if in.MinEcoFlowM3S <= 0 || in.ActualFlowM3S < 0 {
		resp.Fail(c, http.StatusBadRequest, "核定生态基流必须大于 0 m³/s，且实测流量不能为负")
		return
	}
	if in.WaterRightWanM3 < 0 || in.ActualUseWanM3 < 0 {
		resp.Fail(c, http.StatusBadRequest, "取水权总量与实际取水量不能为负")
		return
	}
	ecoStatus, ratePct := t48DrHyCalcEcoStatus(in.MinEcoFlowM3S, in.ActualFlowM3S)
	code := strings.TrimSpace(in.FlowCode)
	if code == "" {
		code = t48DrHyNextCode("EF")
	}
	period := strings.TrimSpace(in.Period)
	if period == "" {
		period = t48DrHyMonthStr()
	}
	rec := strings.TrimSpace(in.RecorderName)
	if rec == "" {
		rec = t48DrHyActor(c)
	}
	row := T48HydroEcoFlow{
		FlowCode:         t48DrHyClip(code, 48),
		PlantID:          pid,
		BasinOrRiver:     t48DrHyClip(basin, 128),
		ControlSection:   t48DrHyClip(ctrl, 128),
		WaterRightWanM3:  t48DrHyRound2(in.WaterRightWanM3),
		ActualUseWanM3:   t48DrHyRound2(in.ActualUseWanM3),
		MinEcoFlowM3S:    t48DrHyRound2(in.MinEcoFlowM3S),
		ActualFlowM3S:    t48DrHyRound2(in.ActualFlowM3S),
		GuaranteeRatePct: ratePct,
		EcoStatus:        ecoStatus,
		DispatchMeasure:  t48DrHyClip(in.DispatchMeasure, 512),
		Period:           t48DrHyClip(period, 16),
		RecorderName:     t48DrHyClip(rec, 64),
		Note:             t48DrHyClip(in.Note, 512),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "生态基流记录编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyEcoFlowDispatch(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		DispatchMeasure string   `json:"dispatchMeasure"`
		ActualFlowM3S   *float64 `json:"actualFlowM3S"`
		RecorderName    string   `json:"recorderName"`
		Note            string   `json:"note"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48HydroEcoFlow
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到生态基流考核断面")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "生态基流考核断面") {
		return
	}
	measure := strings.TrimSpace(in.DispatchMeasure)
	if measure == "" {
		resp.Fail(c, http.StatusBadRequest, "执行生态补水调度必须填写具体补水/开闸保障措施")
		return
	}
	if in.ActualFlowM3S != nil {
		if *in.ActualFlowM3S < 0 {
			resp.Fail(c, http.StatusBadRequest, "实测生态下泄流量不能为负数")
			return
		}
		row.ActualFlowM3S = t48DrHyRound2(*in.ActualFlowM3S)
	}
	ecoStatus, ratePct := t48DrHyCalcEcoStatus(row.MinEcoFlowM3S, row.ActualFlowM3S)
	// 已填写补水调度措施时，若实测流量仍未完全恢复，由 breach 缓解为 warning，达标后为 compliant
	if ecoStatus == "breach" {
		ecoStatus = "warning"
	}
	row.GuaranteeRatePct = ratePct
	row.EcoStatus = ecoStatus
	row.DispatchMeasure = t48DrHyClip(measure, 512)
	if rec := strings.TrimSpace(in.RecorderName); rec != "" {
		row.RecorderName = t48DrHyClip(rec, 64)
	} else {
		row.RecorderName = t48DrHyActor(c)
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		row.Note = t48DrHyClip(n, 512)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "生态补水调度保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 6. 河湖长巡河与闸泵维养

func (h *H) t48DrHyRiverGateList(c *gin.Context) {
	sc := mw.Get(c)
	q, ok := t48DrHyFilterPlant(c, sc, h.DB.Model(&T48HydroRiverGate{}), "河湖长巡河与闸泵维养台账")
	if !ok {
		return
	}
	if ik := strings.TrimSpace(c.Query("itemKind")); ik != "" {
		q = q.Where("item_kind = ?", ik)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("rec_status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("item_code LIKE ? OR river_or_station LIKE ? OR issue_or_task_title LIKE ?", like, like, like)
	}
	var list []T48HydroRiverGate
	q.Order("id desc").Find(&list)
	pm := t48DrHyPlantMap(h.DB, sc.PlantIDs)
	for i := range list {
		list[i].PlantName = pm[list[i].PlantID]
	}
	resp.OK(c, gin.H{"list": list, "total": len(list)})
}

func (h *H) t48DrHyRiverGateCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID            uint   `json:"plantId"`
		ItemCode           string `json:"itemCode"`
		ItemKind           string `json:"itemKind"`
		RiverOrStationName string `json:"riverOrStationName"`
		ChiefOrMaintainer  string `json:"chiefOrMaintainer"`
		IssueOrTaskTitle   string `json:"issueOrTaskTitle"`
		Severity           string `json:"severity"`
		PatrolOrMaintDate  string `json:"patrolOrMaintDate"`
		DueDate            string `json:"dueDate"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	pid, ok := t48DrHyPickPlant(c, sc, in.PlantID, "巡河/闸泵任务")
	if !ok {
		return
	}
	ik := strings.TrimSpace(in.ItemKind)
	if !t48DrHyItemKinds[ik] {
		resp.Fail(c, http.StatusBadRequest, "任务类型必须为 river_patrol 或 gate_maint")
		return
	}
	target := strings.TrimSpace(in.RiverOrStationName)
	title := strings.TrimSpace(in.IssueOrTaskTitle)
	if target == "" || title == "" {
		resp.Fail(c, http.StatusBadRequest, "河道/闸泵站名称与问题/维养项目均为必填项")
		return
	}
	sev := strings.TrimSpace(in.Severity)
	if sev == "" {
		sev = "medium"
	}
	if !t48DrHyRiskLevels[sev] {
		resp.Fail(c, http.StatusBadRequest, "严重程度必须为 high、medium 或 low")
		return
	}
	code := strings.TrimSpace(in.ItemCode)
	if code == "" {
		code = t48DrHyNextCode("RG")
	}
	pDate := strings.TrimSpace(in.PatrolOrMaintDate)
	if pDate == "" {
		pDate = t48DrHyTodayStr()
	}
	dueDate := strings.TrimSpace(in.DueDate)
	if dueDate == "" {
		dueDate = bizNow().AddDate(0, 0, 7).Format("2006-01-02")
	}
	row := T48HydroRiverGate{
		ItemCode:           t48DrHyClip(code, 48),
		PlantID:            pid,
		ItemKind:           ik,
		RiverOrStationName: t48DrHyClip(target, 128),
		ChiefOrMaintainer:  t48DrHyClip(in.ChiefOrMaintainer, 64),
		IssueOrTaskTitle:   t48DrHyClip(title, 255),
		Severity:           sev,
		PatrolOrMaintDate:  t48DrHyClip(pDate, 10),
		DueDate:            t48DrHyClip(dueDate, 10),
		Status:             "open",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "巡河/闸泵任务编码已存在或保存失败")
		return
	}
	resp.OK(c, row)
}

func (h *H) t48DrHyRiverGateDispatch(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		Assignee        string `json:"assignee"`
		DueDate         string `json:"dueDate"`
		CreateWorkOrder *bool  `json:"createWorkOrder"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48HydroRiverGate
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到巡河/闸泵任务")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "巡河/闸泵任务") {
		return
	}
	if row.Status != "open" {
		resp.Fail(c, http.StatusBadRequest, "仅待交办（open）任务可派发处置工单")
		return
	}
	createWO := true
	if in.CreateWorkOrder != nil {
		createWO = *in.CreateWorkOrder
	}
	actor := t48DrHyActor(c)
	woType := "巡检"
	if row.ItemKind == "gate_maint" {
		woType = "保养"
	}
	prio := 2
	if row.Severity == "high" {
		prio = 1
	} else if row.Severity == "low" {
		prio = 3
	}
	var createdWO *model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		row.Status = "processing"
		if dd := strings.TrimSpace(in.DueDate); dd != "" {
			row.DueDate = t48DrHyClip(dd, 10)
		}
		if createWO && tx.Migrator().HasTable(&model.WorkOrder{}) {
			due := bizNow().Add(72 * time.Hour)
			assignee := strings.TrimSpace(in.Assignee)
			if assignee == "" {
				assignee = row.ChiefOrMaintainer
			}
			wo := model.WorkOrder{
				Code:     t48DrHyNextWoCode("RG"),
				PlantID:  row.PlantID,
				OrgPath:  t48DrHyOrgPath(tx, row.PlantID),
				Type:     woType,
				Title:    t48DrHyClip(fmt.Sprintf("%s：%s", row.RiverOrStationName, row.IssueOrTaskTitle), 255),
				Content:  fmt.Sprintf("任务编号：%s\n类型：%s\n责任主体：%s\n内容：%s\n派发人：%s", row.ItemCode, woType, assignee, row.IssueOrTaskTitle, actor),
				Priority: prio,
				Status:   "pending",
				Assignee: t48DrHyClip(assignee, 64),
				Creator:  actor,
				DueAt:    &due,
			}
			if err := tx.Create(&wo).Error; err != nil {
				return err
			}
			row.WorkOrderID = wo.ID
			row.WorkOrderCode = wo.Code
			createdWO = &wo
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "交办派单失败")
		return
	}
	resp.OK(c, gin.H{"record": row, "workOrder": createdWO})
}

func (h *H) t48DrHyRiverGateClose(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t48DrHyID(c)
	if !ok {
		return
	}
	var in struct {
		RectifyMeasure string `json:"rectifyMeasure"`
		PhotoVoucherNo string `json:"photoVoucherNo"`
		VerifierName   string `json:"verifierName"`
	}
	if !t48DrHyBind(c, &in) {
		return
	}
	var row T48HydroRiverGate
	if err := h.DB.First(&row, id).Error; err != nil {
		resp.Fail(c, http.StatusNotFound, "未找到巡河/闸泵任务")
		return
	}
	if !t48DrHyAllowPlant(c, sc, row.PlantID, "巡河/闸泵任务") {
		return
	}
	if row.Status != "processing" {
		resp.Fail(c, http.StatusBadRequest, "须先交办进入处置中（processing），严禁从待交办跳步直接销号验收")
		return
	}
	measure := strings.TrimSpace(in.RectifyMeasure)
	photo := strings.TrimSpace(in.PhotoVoucherNo)
	if measure == "" || photo == "" {
		resp.Fail(c, http.StatusBadRequest, "整改/维养记录与现场复核影像编号均为必填项")
		return
	}
	verifier := strings.TrimSpace(in.VerifierName)
	if verifier == "" {
		verifier = t48DrHyActor(c)
	}
	row.RectifyMeasure = t48DrHyClip(measure, 512)
	row.PhotoVoucherNo = t48DrHyClip(photo, 64)
	row.VerifierName = t48DrHyClip(verifier, 64)
	row.Status = "closed"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "销号验收保存失败")
		return
	}
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 幂等业务初始化（含严格空库守卫）

// PolishT48DrainHydroDemoData 按苏州江南水网真实业务场景幂等补齐 6 张表基础台账。
// 严格空库守卫：db == nil、无 plants 表或 0 行厂站时直接 return nil，绝不调用 AutoMigrate 或写数。
func PolishT48DrainHydroDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plants []model.Plant
	if err := db.Order("id asc").Find(&plants).Error; err != nil || len(plants) == 0 {
		return nil
	}
	// 若本模块表尚未迁移则直接跳过，不越权建表
	if !db.Migrator().HasTable(&T48DrainDesiltingOrder{}) ||
		!db.Migrator().HasTable(&T48DrainThirdPartyProt{}) ||
		!db.Migrator().HasTable(&T48DrainMisconnection{}) ||
		!db.Migrator().HasTable(&T48DrainStorageRiver{}) ||
		!db.Migrator().HasTable(&T48HydroEcoFlow{}) ||
		!db.Migrator().HasTable(&T48HydroRiverGate{}) {
		return nil
	}

	pAt := func(idx int) uint {
		return plants[idx%len(plants)].ID
	}
	now := bizNow()
	today := now.Format("2006-01-02")
	prev3 := now.AddDate(0, 0, -3).Format("2006-01-02")
	prev7 := now.AddDate(0, 0, -7).Format("2006-01-02")
	next5 := now.AddDate(0, 0, 5).Format("2006-01-02")
	next10 := now.AddDate(0, 0, 10).Format("2006-01-02")
	month := now.Format("2006-01")

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 排水管网清淤养护台账
		desilts := []T48DrainDesiltingOrder{
			{
				OrderCode: "DS-202612-001", PlantID: pAt(0),
				RoadSection: "姑苏区干将东路（相门桥—临顿路段）", FacilityType: "sewer_pipe",
				PipeDn: "DN800", PlanLengthM: 420, ActualLengthM: 428, SludgeM3: 18.6,
				DisposalVoucher: "SZ-SL-202612-0412", TeamName: "姑苏管网养护一队",
				PlannedDate: prev7, CompletedDate: prev3, Status: "verified", VerifierName: "周宏伟",
				Note: "高压射水配合吸污车作业完成，污泥经密闭罐车运至城南处置中心。",
			},
			{
				OrderCode: "DS-202612-002", PlantID: pAt(0),
				RoadSection: "平江历史街区悬桥巷支管段", FacilityType: "manhole",
				PipeDn: "DN400", PlanLengthM: 180, ActualLengthM: 180, SludgeM3: 6.4,
				DisposalVoucher: "SZ-SL-202612-0419", TeamName: "姑苏管网养护二队",
				PlannedDate: prev7, CompletedDate: prev3, Status: "verified", VerifierName: "顾晓峰",
				Note: "完成 24 座砖砌检查井清掏及防坠网复装。",
			},
			{
				OrderCode: "DS-202612-003", PlantID: pAt(1),
				RoadSection: "工业园区斜塘街道星湖街雨水管", FacilityType: "rain_pipe",
				PipeDn: "DN1200", PlanLengthM: 650, ActualLengthM: 320, SludgeM3: 14.2,
				DisposalVoucher: "", TeamName: "园区市政清淤班",
				PlannedDate: prev3, CompletedDate: "", Status: "executing", VerifierName: "",
				Note: "主干管清淤推进至中段，待全段完工后汇总淤泥转移联单验收。",
			},
			{
				OrderCode: "DS-202612-004", PlantID: pAt(2),
				RoadSection: "观前片区学士街沿街雨水口群", FacilityType: "gully",
				PipeDn: "DN300", PlanLengthM: 260, ActualLengthM: 0, SludgeM3: 0,
				DisposalVoucher: "", TeamName: "姑苏管网养护一队",
				PlannedDate: next5, CompletedDate: "", Status: "planned", VerifierName: "",
				Note: "冬季枯水期专项清掏计划，重点清除落叶与餐饮板结沉泥。",
			},
		}
		for _, r := range desilts {
			var cnt int64
			if err := tx.Model(&T48DrainDesiltingOrder{}).Where("order_code = ?", r.OrderCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 2. 第三方施工保护四步受控台账
		prots := []T48DrainThirdPartyProt{
			{
				ProtCode: "TP-202612-001", PlantID: pAt(0),
				ProjectName: "轨道交通6号线临顿路站出入口围护", ConstructorOrg: "中铁十局姑苏地铁项目部",
				AffectedPipeDesc: "DN1000 污水主干管，埋深 4.2m，位于基坑北侧红线外",
				DistanceToPipeM:  2.8, RiskLevel: "high",
				ProtSchemeNo: "BH-2026-GS018", BriefingRecord: "已完成管线物探标识、钢板桩隔离方案及应急封堵交底签字。",
				GuardianName: "林志强", CheckinCount: 6, SettlementMm: 0,
				ApplicantName: "陆建明", ApproverName: "周宏伟", Stage: "guardian_on_site",
				Note: "基坑开挖阶段实行早晚两次旁站巡护及沉降观测。",
			},
			{
				ProtCode: "TP-202612-002", PlantID: pAt(1),
				ProjectName: "干将东路综合管廊西延段沟槽开挖", ConstructorOrg: "苏州交建市政工程公司",
				AffectedPipeDesc: "DN800 雨水方涵及 DN500 压力污水管并行段",
				DistanceToPipeM:  3.5, RiskLevel: "medium",
				ProtSchemeNo: "BH-2026-YQ009", BriefingRecord: "施工单位已确认悬吊保护节点详图并签收管线迁改须知。",
				GuardianName: "", CheckinCount: 0, SettlementMm: 0,
				ApplicantName: "王慧敏", ApproverName: "顾晓峰", Stage: "scheme_approved",
				Note: "保护方案已批复，待进场前指派旁站监护员。",
			},
			{
				ProtCode: "TP-202612-003", PlantID: pAt(0),
				ProjectName: "外城河相门桥北侧燃气中压管顶管穿越", ConstructorOrg: "苏州燃气输配工程队",
				AffectedPipeDesc: "DN600 沿河截污干管，埋深 3.6m",
				DistanceToPipeM:  2.2, RiskLevel: "high",
				ProtSchemeNo: "", BriefingRecord: "",
				GuardianName: "", CheckinCount: 0, SettlementMm: 0,
				ApplicantName: "陆建明", ApproverName: "", Stage: "reported",
				Note: "已提交施工保护申请，等待审查保护方案与组织现场交底。",
			},
			{
				ProtCode: "TP-202612-004", PlantID: pAt(2),
				ProjectName: "人民路南延段供热管网接驳施工", ConstructorOrg: "吴中市政建设集团",
				AffectedPipeDesc: "DN500 污水支干管，埋深 2.9m",
				DistanceToPipeM:  4.1, RiskLevel: "low",
				ProtSchemeNo: "BH-2026-WZ004", BriefingRecord: "已完成井位交底及路面沉降基准点复核。",
				GuardianName: "顾晓峰", CheckinCount: 5, SettlementMm: 6.8,
				ApplicantName: "王慧敏", ApproverName: "周宏伟", Stage: "accepted",
				Note: "完工复测管线最大沉降量 6.8mm，符合 ≤20mm 控制要求。",
			},
		}
		for _, r := range prots {
			var cnt int64
			if err := tx.Model(&T48DrainThirdPartyProt{}).Where("prot_code = ?", r.ProtCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 3. 雨污混错接排查溯源改造台账
		mcs := []T48DrainMisconnection{
			{
				CaseCode: "MC-202612-001", PlantID: pAt(0),
				DistrictName: "姑苏区", AddressDesc: "十全街南侧临河餐饮排档后院雨水管口",
				MisconnType: "sewage_to_rain", SourceUnit: "南园特色餐饮集中区",
				EstLeakM3D: 36.5, EstCodReduceKgD: 12.8,
				DesignPlan:  "增设隔油池并改接 DN200 污水支管至十全街污水干管。",
				RectifyUnit: "姑苏雨污分流改造项目部", WaterTestPassed: true,
				Status: "verified", VerifierName: "周宏伟",
				Note: "闭水试验及通水复核合格，已完成销号归档。",
			},
			{
				CaseCode: "MC-202612-002", PlantID: pAt(1),
				DistrictName: "工业园区", AddressDesc: "斜塘老镇东市河边地块雨水检查井 YW-18",
				MisconnType: "rain_to_sewage", SourceUnit: "星海商业广场南地块",
				EstLeakM3D: 58.0, EstCodReduceKgD: 9.4,
				DesignPlan:  "封堵错接盲板，重铺 45m 屋面雨水专用管直排市政雨水系统。",
				RectifyUnit: "园区环境工程公司", WaterTestPassed: false,
				Status: "rectifying", VerifierName: "",
				Note: "管道铺设已完成 80%，待雨天通水及闭水试验合格后申请销号。",
			},
			{
				CaseCode: "MC-202612-003", PlantID: pAt(0),
				DistrictName: "姑苏区", AddressDesc: "平江河东岸洗车服务站边沟直排口",
				MisconnType: "illegal_direct", SourceUnit: "平江路快捷汽车养护点",
				EstLeakM3D: 14.2, EstCodReduceKgD: 5.6,
				DesignPlan:  "拟配建三级沉砂隔油设施后接入市政污水管网。",
				RectifyUnit: "", WaterTestPassed: false,
				Status: "found", VerifierName: "",
				Note: "已下达排查告知单并完成溯源取证，待编制改造设计方案。",
			},
		}
		for _, r := range mcs {
			var cnt int64
			if err := tx.Model(&T48DrainMisconnection{}).Where("case_code = ?", r.CaseCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 4. 调蓄池三态调度与黑臭水体监测评估台账
		srs := []T48DrainStorageRiver{
			{
				RecordCode: "SR-202612-001", PlantID: pAt(0),
				RecordKind: "storage_tank", AssetName: "姑苏干将路地下初期雨水调蓄池",
				DesignVolM3: 12000, CurrentVolM3: 320, StorageMode: "dry_standby",
				FlushCompleted: true, SampleDate: today, OperatorName: "林志强",
				Note: "已完成门式冲洗并排空至 2.7%，具备强降雨调蓄库容。",
			},
			{
				RecordCode: "SR-202612-002", PlantID: pAt(1),
				RecordKind: "storage_tank", AssetName: "斜塘河口初期雨水截流调蓄池",
				DesignVolM3: 8500, CurrentVolM3: 5240, StorageMode: "rain_capture",
				FlushCompleted: false, SampleDate: today, OperatorName: "陆建明",
				Note: "截流本轮降雨初期径流，待外网水位回落后启动抽排冲洗。",
			},
			{
				RecordCode: "SR-202612-003", PlantID: pAt(2),
				RecordKind: "storage_tank", AssetName: "外城河相门节点调蓄池",
				DesignVolM3: 6000, CurrentVolM3: 960, StorageMode: "post_drain_flush",
				FlushCompleted: false, SampleDate: today, OperatorName: "顾晓峰",
				Note: "正在执行雨后抽排及池底高压冲洗作业。",
			},
			{
				RecordCode: "SR-202612-004", PlantID: pAt(0),
				RecordKind: "black_odorous_river", AssetName: "平江河中段考核断面",
				TransparencyCm: 48, DoMgL: 5.4, Nh3nMgL: 1.6, OrpMv: 182,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(48, 5.4, 1.6, 182),
				SampleDate:     today, OperatorName: "王慧敏",
				Note: "水质清澈无异味，维持长制久清达标状态。",
			},
			{
				RecordCode: "SR-202612-005", PlantID: pAt(1),
				RecordKind: "black_odorous_river", AssetName: "外城河东支河口断面",
				TransparencyCm: 21, DoMgL: 1.8, Nh3nMgL: 6.2, OrpMv: 68,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(21, 1.8, 6.2, 68),
				SampleDate:     today, OperatorName: "王慧敏",
				Note: "透明度与溶解氧略低于长清阈值，已联动调蓄池及河道活水补给。",
			},
			{
				RecordCode: "SR-202612-006", PlantID: pAt(2),
				RecordKind: "black_odorous_river", AssetName: "斜塘河支浜断头河考核点",
				TransparencyCm: 8, DoMgL: 0.15, Nh3nMgL: 16.4, OrpMv: -215,
				BlackOdorGrade: t48DrHyCalcBlackOdorGrade(8, 0.15, 16.4, -215),
				SampleDate:     today, OperatorName: "陆建明",
				Note: "监测触发重度黑臭预警，已同步派发排口溯源与清淤活水整改。",
			},
		}
		for _, r := range srs {
			var cnt int64
			if err := tx.Model(&T48DrainStorageRiver{}).Where("record_code = ?", r.RecordCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 5. 流域取水权与生态基流保障台账
		ecoSeeds := []struct {
			code, basin, ctrl, period, recorder, measure, note string
			plantIdx                                           int
			right, use, minF, actF                             float64
		}{
			{"EF-202612-001", "阳澄湖水系", "阳澄湖引水闸下泄断面", month, "林志强", "维持双孔闸门常开生态补水", "取水量受控于年度取水许可配额内。", 0, 1800, 1320, 12.0, 15.6},
			{"EF-202612-002", "吴淞江流域", "吴淞江排涝泵站控制断面", month, "陆建明", "按周动态校核引排调度方案", "实测流量接近生态基流上浮 10% 警戒带。", 1, 2400, 1980, 18.0, 18.8},
			{"EF-202612-003", "太湖胥口水系", "胥口节制闸生态考核断面", month, "王慧敏", "", "受枯水期来水偏少影响，当前下泄流量低于核定基流，须立即补水调度。", 0, 1500, 1410, 10.0, 7.6},
			{"EF-202612-004", "京杭大运河苏州段", "枫桥控制断面", month, "顾晓峰", "常态化开启引清调水通道", "生态基流保障率保持 100%。", 2, 3200, 2240, 22.0, 26.5},
		}
		for _, s := range ecoSeeds {
			var cnt int64
			if err := tx.Model(&T48HydroEcoFlow{}).Where("flow_code = ?", s.code).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				st, pct := t48DrHyCalcEcoStatus(s.minF, s.actF)
				rec := T48HydroEcoFlow{
					FlowCode: s.code, PlantID: pAt(s.plantIdx),
					BasinOrRiver: s.basin, ControlSection: s.ctrl,
					WaterRightWanM3: s.right, ActualUseWanM3: s.use,
					MinEcoFlowM3S: s.minF, ActualFlowM3S: s.actF,
					GuaranteeRatePct: pct, EcoStatus: st,
					DispatchMeasure: s.measure, Period: s.period,
					RecorderName: s.recorder, Note: s.note,
				}
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			}
		}

		// 6. 河湖长巡河与闸泵维养台账
		rgs := []T48HydroRiverGate{
			{
				ItemCode: "RG-202612-001", PlantID: pAt(0),
				ItemKind: "river_patrol", RiverOrStationName: "平江河（干将桥—白塔东路段）",
				ChiefOrMaintainer: "周宏伟", IssueOrTaskTitle: "驳岸护坡零星浮萍与枯叶聚集清理",
				Severity: "low", PatrolOrMaintDate: prev3, DueDate: next5,
				RectifyMeasure: "已组织河道保洁船完成打捞清运。", PhotoVoucherNo: "IMG-PJ-20261201",
				Status: "closed", VerifierName: "顾晓峰",
			},
			{
				ItemCode: "RG-202612-002", PlantID: pAt(1),
				ItemKind: "river_patrol", RiverOrStationName: "斜塘河东岸生态缓冲带",
				ChiefOrMaintainer: "王慧敏", IssueOrTaskTitle: "发现疑似施工泥浆水临时漫溢隐患点",
				Severity: "high", PatrolOrMaintDate: today, DueDate: next5,
				RectifyMeasure: "", PhotoVoucherNo: "", Status: "open",
			},
			{
				ItemCode: "RG-202612-003", PlantID: pAt(0),
				ItemKind: "gate_maint", RiverOrStationName: "阳澄湖引水闸",
				ChiefOrMaintainer: "苏州水利闸泵运维中心", IssueOrTaskTitle: "2号孔启闭机钢丝绳防腐涂油与行程限位校验",
				Severity: "medium", PatrolOrMaintDate: prev3, DueDate: next10,
				RectifyMeasure: "已完成钢丝绳去锈涂油，待复测启闭行程零位。", PhotoVoucherNo: "",
				Status: "processing",
			},
			{
				ItemCode: "RG-202612-004", PlantID: pAt(2),
				ItemKind: "gate_maint", RiverOrStationName: "吴淞江排涝泵站",
				ChiefOrMaintainer: "苏州水利闸泵运维中心", IssueOrTaskTitle: "1#、3#轴流泵电机绝缘电阻测试及拍门密封核查",
				Severity: "high", PatrolOrMaintDate: prev7, DueDate: next5,
				RectifyMeasure: "", PhotoVoucherNo: "", Status: "open",
			},
		}
		for _, r := range rgs {
			var cnt int64
			if err := tx.Model(&T48HydroRiverGate{}).Where("item_code = ?", r.ItemCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		return nil
	})
}
