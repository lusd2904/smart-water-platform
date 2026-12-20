package handler

// ============================================================================
// T45-04：安全培训考试/消防设施点检/电子围栏 SOS 闭环 + 工程图纸/规程数字化移交档案库
//
// 零冲突自注册设计：
//   - 通过 init() 调用 AddRoutes 自注册到 /api/biz/t45-safety-doc/*，挂载 h.bizAudit() 与 h.bizLoad()；
//   - 全接口仅使用 GET / POST / PUT，遵循 mw.Get(c) / bizGet(c) 与 bizHasPlant 数据权限控制；
//   - 文件内所有非导出符号均以 t45SafDoc 为前缀；
//   - 导出 PolishT45SafetyDocDemoData(db *gorm.DB) error 供幂等初始化与空库守卫校验。
// ============================================================================

import (
	"fmt"
	"math"
	"net/http"
	"regexp"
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
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT45SafetyDoc(a) })
}

// ---------------------------------------------------------------- GORM 模型定义（兼容 MySQL 8.0 与 SQLite）

// T45SafetyTraining 安全培训与在线考核台账
type T45SafetyTraining struct {
	model.Base
	TrainCode   string  `gorm:"size:48;uniqueIndex" json:"trainCode"`
	PlantID     uint    `gorm:"index" json:"plantId"`
	Topic       string  `gorm:"size:128" json:"topic"`
	Category    string  `gorm:"size:32;index" json:"category"` // 有限空间|危化品|防汛应急|电气安全|新员工三级
	TraineeName string  `gorm:"size:64" json:"traineeName"`
	TeamName    string  `gorm:"size:64" json:"teamName"`
	TrainDate   string  `gorm:"size:10" json:"trainDate"`
	ExamScore   float64 `json:"examScore"`
	PassLine    float64 `json:"passLine"`
	CertNo      string  `gorm:"size:64" json:"certNo"`
	ValidUntil  string  `gorm:"size:10" json:"validUntil"`
	Status      string  `gorm:"size:16;index" json:"status"` // scheduled|passed|failed
	Examiner    string  `gorm:"size:64" json:"examiner"`
	PlantName   string  `gorm:"-" json:"plantName,omitempty"`
}

func (T45SafetyTraining) TableName() string { return "t45_safety_trainings" }

// T45FireFacility 消防设施与月度点检台账
type T45FireFacility struct {
	model.Base
	FacCode       string     `gorm:"size:48;uniqueIndex" json:"facCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	Name          string     `gorm:"size:128" json:"name"`
	FacType       string     `gorm:"size:32;index" json:"facType"` // 干粉灭火器|室内消火栓|可燃气体报警器|应急照明|防毒面具
	Location      string     `gorm:"size:128" json:"location"`
	ExpireDate    string     `gorm:"size:10" json:"expireDate"`
	LastInspectAt *time.Time `json:"lastInspectAt"`
	PressureOk    bool       `json:"pressureOk"`
	Status        string     `gorm:"size:16;index" json:"status"` // normal|overdue|fault
	WorkOrderID   uint       `json:"workOrderId"`
	WorkOrderCode string     `gorm:"size:32" json:"workOrderCode"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
}

func (T45FireFacility) TableName() string { return "t45_fire_facilities" }

// T45FenceSosEvent 厂区电子围栏越界与人员定位 SOS 告警闭环
type T45FenceSosEvent struct {
	model.Base
	EventCode   string     `gorm:"size:48;uniqueIndex" json:"eventCode"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	EventType   string     `gorm:"size:24;index" json:"eventType"` // fence_intrusion|sos_help|stay_timeout
	ZoneName    string     `gorm:"size:128" json:"zoneName"`
	PersonName  string     `gorm:"size:64" json:"personName"`
	BadgeNo     string     `gorm:"size:32" json:"badgeNo"`
	TriggeredAt time.Time  `json:"triggeredAt"`
	AckBy       string     `gorm:"size:64" json:"ackBy"`
	AckAt       *time.Time `json:"ackAt"`
	HandleNote  string     `gorm:"size:512" json:"handleNote"`
	Status      string     `gorm:"size:16;index" json:"status"` // open|acked|closed
	ClosedBy    string     `gorm:"size:64" json:"closedBy"`
	ClosedAt    *time.Time `json:"closedAt"`
	PlantName   string     `gorm:"-" json:"plantName,omitempty"`
}

func (T45FenceSosEvent) TableName() string { return "t45_fence_sos_events" }

// T45TechDoc 工程竣工图纸与工艺规程 SOP 版本库
type T45TechDoc struct {
	model.Base
	DocCode     string     `gorm:"size:48;index" json:"docCode"`
	VersionTag  string     `gorm:"size:24" json:"versionTag"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	Title       string     `gorm:"size:128" json:"title"`
	Category    string     `gorm:"size:32;index" json:"category"` // 工艺规程|设备手册|竣工图纸|应急预案|安全制度
	Author      string     `gorm:"size:64" json:"author"`
	Summary     string     `gorm:"size:512" json:"summary"`
	FileRef     string     `gorm:"size:255" json:"fileRef"`
	Status      string     `gorm:"size:16;index" json:"status"` // draft|published|superseded
	PublishedBy string     `gorm:"size:64" json:"publishedBy"`
	PublishedAt *time.Time `json:"publishedAt"`
	PlantName   string     `gorm:"-" json:"plantName,omitempty"`
}

func (T45TechDoc) TableName() string { return "t45_tech_docs" }

// T45DigitalHandover 工程数字化移交清单与四项齐套验收归档
type T45DigitalHandover struct {
	model.Base
	HandoverCode       string     `gorm:"size:48;uniqueIndex" json:"handoverCode"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	ProjectCode        string     `gorm:"size:64" json:"projectCode"`
	ProjectName        string     `gorm:"size:128" json:"projectName"`
	HasAsBuiltDrawings bool       `json:"hasAsBuiltDrawings"`
	HasEquipLedger     bool       `json:"hasEquipLedger"`
	HasIoPointTable    bool       `json:"hasIoPointTable"`
	HasTwin3dModel     bool       `json:"hasTwin3dModel"`
	ChecklistNote      string     `gorm:"size:512" json:"checklistNote"`
	Status             string     `gorm:"size:16;index" json:"status"` // preparing|submitted|archived
	SubmittedBy        string     `gorm:"size:64" json:"submittedBy"`
	AcceptedBy         string     `gorm:"size:64" json:"acceptedBy"`
	AcceptedAt         *time.Time `json:"acceptedAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
}

func (T45DigitalHandover) TableName() string { return "t45_digital_handovers" }

// ---------------------------------------------------------------- 常量与基础工具

var (
	t45SafDocSeq        uint32
	t45SafDocVerPattern = regexp.MustCompile(`^([vV]?)(\d+)\.(\d+)$`)

	t45SafDocTrainCats = map[string]bool{
		"有限空间":  true,
		"危化品":   true,
		"防汛应急":  true,
		"电气安全":  true,
		"新员工三级": true,
	}

	t45SafDocFireTypes = map[string]bool{
		"干粉灭火器":   true,
		"室内消火栓":   true,
		"可燃气体报警器": true,
		"应急照明":    true,
		"防毒面具":    true,
	}

	t45SafDocSosTypes = map[string]bool{
		"fence_intrusion": true,
		"sos_help":        true,
		"stay_timeout":    true,
	}

	t45SafDocDocCats = map[string]bool{
		"工艺规程": true,
		"设备手册": true,
		"竣工图纸": true,
		"应急预案": true,
		"安全制度": true,
	}
)

func t45SafDocRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t45SafDocClip(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}

func t45SafDocNextCode(prefix string) string {
	n := atomic.AddUint32(&t45SafDocSeq, 1) % 10000
	return fmt.Sprintf("%s-%s-%04d", prefix, bizNow().Format("20060102150405"), n)
}

func t45SafDocNextWoCode() string {
	n := atomic.AddUint32(&t45SafDocSeq, 1) % 10000
	return fmt.Sprintf("WO-SF-%s-%04d", bizNow().Format("060102150405"), n)
}

func t45SafDocID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(v), true
}

func t45SafDocActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if n := strings.TrimSpace(b.User.Name); n != "" {
			return n
		}
		if u := strings.TrimSpace(b.User.Username); u != "" {
			return u
		}
	}
	return "系统操作员"
}

func t45SafDocTodayStr() string {
	return bizNow().Format("2006-01-02")
}

func t45SafDocValidDate(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 10 {
		return false
	}
	_, err := time.ParseInLocation("2006-01-02", s, bizLoc)
	return err == nil
}

func t45SafDocPlantMap(db *gorm.DB, ids []uint) map[uint]string {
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

func t45SafDocOrgPath(db *gorm.DB, plantID uint) string {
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

func t45SafDocCheckPlantQuery(c *gin.Context, sc *mw.Scope, q *gorm.DB, label string) (*gorm.DB, bool) {
	pid := strings.TrimSpace(c.Query("plantId"))
	if pid == "" {
		return q, true
	}
	v, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || !bizHasPlant(sc, uint(v)) {
		resp.Fail(c, http.StatusForbidden, "无权访问该厂站"+label)
		return nil, false
	}
	return q.Where("plant_id = ?", v), true
}

func t45SafDocNextVersion(tx *gorm.DB, docCode, curVer string) string {
	candidate := ""
	if m := t45SafDocVerPattern.FindStringSubmatch(strings.TrimSpace(curVer)); len(m) == 4 {
		prefix := m[1]
		if prefix == "" {
			prefix = "v"
		}
		major, _ := strconv.Atoi(m[2])
		minor, _ := strconv.Atoi(m[3])
		for step := 1; step <= 200; step++ {
			tryVer := fmt.Sprintf("%s%d.%d", strings.ToLower(prefix), major, minor+step)
			var cnt int64
			tx.Model(&T45TechDoc{}).Where("doc_code = ? AND version_tag = ?", docCode, tryVer).Count(&cnt)
			if cnt == 0 {
				candidate = tryVer
				break
			}
		}
	}
	if candidate == "" {
		base := strings.TrimSpace(curVer)
		if base == "" {
			base = "v1.0"
		}
		for step := 1; step <= 200; step++ {
			tryVer := fmt.Sprintf("%s-r%d", base, step)
			var cnt int64
			tx.Model(&T45TechDoc{}).Where("doc_code = ? AND version_tag = ?", docCode, tryVer).Count(&cnt)
			if cnt == 0 {
				candidate = tryVer
				break
			}
		}
	}
	if candidate == "" {
		candidate = fmt.Sprintf("v-%s", bizNow().Format("01021504"))
	}
	return t45SafDocClip(candidate, 24)
}

func t45SafDocMissingHandoverItems(h T45DigitalHandover) []string {
	var missing []string
	if !h.HasAsBuiltDrawings {
		missing = append(missing, "竣工图纸")
	}
	if !h.HasEquipLedger {
		missing = append(missing, "设备台账")
	}
	if !h.HasIoPointTable {
		missing = append(missing, "点位表")
	}
	if !h.HasTwin3dModel {
		missing = append(missing, "3D/BIM模型")
	}
	return missing
}

func t45SafDocPageSlice[T any](all []T, page, size int) []T {
	start := (page - 1) * size
	if start >= len(all) {
		return []T{}
	}
	end := start + size
	if end > len(all) {
		end = len(all)
	}
	out := make([]T, 0, end-start)
	return append(out, all[start:end]...)
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT45SafetyDoc(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(
			&T45SafetyTraining{},
			&T45FireFacility{},
			&T45FenceSosEvent{},
			&T45TechDoc{},
			&T45DigitalHandover{},
		); err != nil {
			fmt.Println("t45safdoc automigrate:", err)
		}
		_ = PolishT45SafetyDocDemoData(h.DB)
	}

	g := a.Group("/biz/t45-safety-doc", h.bizAudit(), h.bizLoad())

	// 汇总驾驶舱（按 safety / archive 权限放行并裁剪返回段）
	bizR(g, "GET", "/overview", "安全防护与移交档案总览", bizMenuGuardAny("safety", "archive"), h.t45SafDocOverview)

	// 安全防护子组（safety 菜单）
	gs := g.Group("", bizMenuGuard("safety"))
	needSafWrite := bizNeedAny("safety.hazard.handle", "safety.hazard.accept")
	needSafApprove := bizNeedAny("safety.hazard.accept", "safety.permit.approve")

	// 1. 安全培训与在线考核
	bizR(gs, "GET", "/trainings", "查询安全培训考核台账", h.t45SafDocTrainingList)
	bizR(gs, "POST", "/trainings", "新建安全培训考核记录", needSafApprove, h.t45SafDocTrainingCreate)
	bizR(gs, "POST", "/trainings/:id/score", "录入安全培训考核成绩", needSafApprove, h.t45SafDocTrainingScore)

	// 2. 消防设施与月度点检
	bizR(gs, "GET", "/fire-facilities", "查询消防设施点检台账", h.t45SafDocFireList)
	bizR(gs, "POST", "/fire-facilities", "新增消防设施台账", needSafApprove, h.t45SafDocFireCreate)
	bizR(gs, "POST", "/fire-facilities/:id/inspect", "消防设施点检与一键报修", needSafWrite, h.t45SafDocFireInspect)

	// 3. 电子围栏与人员定位 SOS
	bizR(gs, "GET", "/sos-events", "查询电子围栏与SOS告警", h.t45SafDocSosList)
	bizR(gs, "POST", "/sos-events", "登记电子围栏与SOS告警", needSafWrite, h.t45SafDocSosCreate)
	bizR(gs, "POST", "/sos-events/:id/ack", "确认响应电子围栏与SOS告警", needSafWrite, h.t45SafDocSosAck)
	bizR(gs, "POST", "/sos-events/:id/close", "闭环处置电子围栏与SOS告警", needSafApprove, h.t45SafDocSosClose)

	// 档案移交子组（archive 菜单，operator 403）
	ga := g.Group("", bizMenuGuard("archive"))
	needArchWrite := bizNeedAny("archive.household.edit", "config.edit")

	// 4. 工艺规程与竣工图纸版本库
	bizR(ga, "GET", "/tech-docs", "查询技术文档版本库", h.t45SafDocDocList)
	bizR(ga, "POST", "/tech-docs", "新建技术文档草稿", needArchWrite, h.t45SafDocDocCreate)
	bizR(ga, "PUT", "/tech-docs/:id", "更新技术文档草稿", needArchWrite, h.t45SafDocDocUpdate)
	bizR(ga, "POST", "/tech-docs/:id/publish", "发布技术文档并替代旧版", needArchWrite, h.t45SafDocDocPublish)
	bizR(ga, "POST", "/tech-docs/:id/fork", "派生技术文档新版本草稿", needArchWrite, h.t45SafDocDocFork)

	// 5. 工程数字化移交四项齐套验收归档
	bizR(ga, "GET", "/handovers", "查询工程数字化移交清单", h.t45SafDocHandoverList)
	bizR(ga, "POST", "/handovers", "新建工程数字化移交清单", needArchWrite, h.t45SafDocHandoverCreate)
	bizR(ga, "PUT", "/handovers/:id", "编辑工程数字化移交清单", needArchWrite, h.t45SafDocHandoverUpdate)
	bizR(ga, "POST", "/handovers/:id/submit", "提交工程数字化移交验收", needArchWrite, h.t45SafDocHandoverSubmit)
	bizR(ga, "POST", "/handovers/:id/archive", "终验归档工程数字化移交", needArchWrite, h.t45SafDocHandoverArchive)
}

// ---------------------------------------------------------------- 总览统计

func (h *H) t45SafDocOverview(c *gin.Context) {
	sc := mw.Get(c)
	b := bizGet(c)
	canSafety := b.admin() || b.menus["safety"]
	canArchive := b.admin() || b.menus["archive"]

	charts := gin.H{}
	out := gin.H{"charts": charts}
	if canSafety {
		out["training"] = gin.H{"total": 0, "passed": 0, "failed": 0, "scheduled": 0, "passRatePct": nil}
		out["fire"] = gin.H{"total": 0, "normal": 0, "overdue": 0, "fault": 0}
		out["sos"] = gin.H{"total": 0, "open": 0, "acked": 0, "unclosed": 0, "closed": 0}
		charts["trainingByCategory"] = []gin.H{}
	}
	if canArchive {
		out["docs"] = gin.H{"total": 0, "draft": 0, "published": 0, "superseded": 0}
		out["handover"] = gin.H{"total": 0, "preparing": 0, "submitted": 0, "archived": 0}
		charts["docsByCategory"] = []gin.H{}
	}
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, out)
		return
	}

	plantIDs := sc.PlantIDs
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		v, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !bizHasPlant(sc, uint(v)) {
			resp.Fail(c, http.StatusForbidden, "无权访问该厂站安全与档案总览")
			return
		}
		plantIDs = []uint{uint(v)}
	}

	if canSafety {
		// 1. 培训统计
		var trainings []T45SafetyTraining
		h.DB.Where("plant_id IN ?", plantIDs).Find(&trainings)
		var tPassed, tFailed, tSched int
		catStat := map[string]*struct{ passed, failed, scheduled int }{}
		for _, r := range trainings {
			if _, ok := catStat[r.Category]; !ok {
				catStat[r.Category] = &struct{ passed, failed, scheduled int }{}
			}
			switch r.Status {
			case "passed":
				tPassed++
				catStat[r.Category].passed++
			case "failed":
				tFailed++
				catStat[r.Category].failed++
			default:
				tSched++
				catStat[r.Category].scheduled++
			}
		}
		var passRate any
		if tPassed+tFailed > 0 {
			passRate = t45SafDocRound2(float64(tPassed) * 100.0 / float64(tPassed+tFailed))
		}
		trainCats := make([]gin.H, 0, len(catStat))
		for _, cat := range []string{"有限空间", "危化品", "防汛应急", "电气安全", "新员工三级"} {
			if s, ok := catStat[cat]; ok {
				trainCats = append(trainCats, gin.H{"category": cat, "passed": s.passed, "failed": s.failed, "scheduled": s.scheduled})
			}
		}

		// 2. 消防统计
		var fires []T45FireFacility
		h.DB.Where("plant_id IN ?", plantIDs).Find(&fires)
		var fNormal, fOverdue, fFault int
		for _, r := range fires {
			switch r.Status {
			case "normal":
				fNormal++
			case "overdue":
				fOverdue++
			case "fault":
				fFault++
			}
		}

		// 3. 围栏 SOS 统计
		var events []T45FenceSosEvent
		h.DB.Where("plant_id IN ?", plantIDs).Find(&events)
		var sOpen, sAcked, sClosed int
		for _, r := range events {
			switch r.Status {
			case "open":
				sOpen++
			case "acked":
				sAcked++
			case "closed":
				sClosed++
			}
		}

		out["training"] = gin.H{
			"total":       len(trainings),
			"passed":      tPassed,
			"failed":      tFailed,
			"scheduled":   tSched,
			"passRatePct": passRate,
		}
		out["fire"] = gin.H{
			"total":   len(fires),
			"normal":  fNormal,
			"overdue": fOverdue,
			"fault":   fFault,
		}
		out["sos"] = gin.H{
			"total":    len(events),
			"open":     sOpen,
			"acked":    sAcked,
			"unclosed": sOpen + sAcked,
			"closed":   sClosed,
		}
		charts["trainingByCategory"] = trainCats
	}

	if canArchive {
		// 4. 技术文档统计
		var docs []T45TechDoc
		h.DB.Where("plant_id IN ?", plantIDs).Find(&docs)
		var dDraft, dPub, dSup int
		docCatMap := map[string]int{}
		for _, r := range docs {
			docCatMap[r.Category]++
			switch r.Status {
			case "draft":
				dDraft++
			case "published":
				dPub++
			case "superseded":
				dSup++
			}
		}
		docCats := make([]gin.H, 0, len(docCatMap))
		for _, cat := range []string{"工艺规程", "设备手册", "竣工图纸", "应急预案", "安全制度"} {
			if cnt, ok := docCatMap[cat]; ok {
				docCats = append(docCats, gin.H{"category": cat, "count": cnt})
			}
		}

		// 5. 数字化移交统计
		var handovers []T45DigitalHandover
		h.DB.Where("plant_id IN ?", plantIDs).Find(&handovers)
		var hPrep, hSub, hArch int
		for _, r := range handovers {
			switch r.Status {
			case "preparing":
				hPrep++
			case "submitted":
				hSub++
			case "archived":
				hArch++
			}
		}

		out["docs"] = gin.H{
			"total":      len(docs),
			"draft":      dDraft,
			"published":  dPub,
			"superseded": dSup,
		}
		out["handover"] = gin.H{
			"total":     len(handovers),
			"preparing": hPrep,
			"submitted": hSub,
			"archived":  hArch,
		}
		charts["docsByCategory"] = docCats
	}

	resp.OK(c, out)
}

// ---------------------------------------------------------------- 1. 安全培训与考核准入

func (h *H) t45SafDocTrainingList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45SafetyTraining{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45SafetyTraining{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t45SafDocCheckPlantQuery(c, sc, q, "安全培训记录")
	if !ok {
		return
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(train_code LIKE ? OR topic LIKE ? OR trainee_name LIKE ? OR team_name LIKE ? OR cert_no LIKE ?)", lk, lk, lk, lk, lk)
	}

	var all []T45SafetyTraining
	q.Order("train_date DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t45SafDocPageSlice(all, page, size)
	names := t45SafDocPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t45SafDocTrainingCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID     uint    `json:"plantId"`
		Topic       string  `json:"topic"`
		Category    string  `json:"category"`
		TraineeName string  `json:"traineeName"`
		TeamName    string  `json:"teamName"`
		TrainDate   string  `json:"trainDate"`
		PassLine    float64 `json:"passLine"`
		Examiner    string  `json:"examiner"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建安全培训记录")
		return
	}
	topic := t45SafDocClip(in.Topic, 128)
	trainee := t45SafDocClip(in.TraineeName, 64)
	if topic == "" || trainee == "" {
		resp.Fail(c, http.StatusBadRequest, "培训主题与参训人员不能为空")
		return
	}
	cat := strings.TrimSpace(in.Category)
	if !t45SafDocTrainCats[cat] {
		resp.Fail(c, http.StatusBadRequest, "培训类别不合法，须为：有限空间、危化品、防汛应急、电气安全、新员工三级")
		return
	}
	trainDate := strings.TrimSpace(in.TrainDate)
	if trainDate == "" {
		trainDate = t45SafDocTodayStr()
	} else if !t45SafDocValidDate(trainDate) {
		resp.Fail(c, http.StatusBadRequest, "培训日期格式须为 YYYY-MM-DD")
		return
	}
	passLine := in.PassLine
	if passLine == 0 {
		passLine = 80
	}
	if passLine < 1 || passLine > 100 {
		resp.Fail(c, http.StatusBadRequest, "考核合格线须在 1~100 之间")
		return
	}
	examiner := t45SafDocClip(in.Examiner, 64)
	if examiner == "" {
		examiner = t45SafDocActor(c)
	}

	row := T45SafetyTraining{
		TrainCode:   t45SafDocNextCode("TRN"),
		PlantID:     in.PlantID,
		Topic:       topic,
		Category:    cat,
		TraineeName: trainee,
		TeamName:    t45SafDocClip(in.TeamName, 64),
		TrainDate:   trainDate,
		ExamScore:   0,
		PassLine:    t45SafDocRound2(passLine),
		Status:      "scheduled",
		Examiner:    examiner,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "创建培训记录失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocTrainingScore(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45SafetyTraining
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "安全培训记录不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站安全培训记录")
		return
	}

	var in struct {
		ExamScore  *float64 `json:"examScore"`
		PassLine   float64  `json:"passLine"`
		Status     string   `json:"status"`
		CertNo     string   `json:"certNo"`
		ValidUntil string   `json:"validUntil"`
		IssueCert  bool     `json:"issueCert"`
		Examiner   string   `json:"examiner"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.ExamScore == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写有效的考核成绩 examScore")
		return
	}
	score := *in.ExamScore
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 100 {
		resp.Fail(c, http.StatusBadRequest, "考核成绩须在 0~100 之间")
		return
	}
	passLine := row.PassLine
	if in.PassLine > 0 {
		if in.PassLine < 1 || in.PassLine > 100 {
			resp.Fail(c, http.StatusBadRequest, "考核合格线须在 1~100 之间")
			return
		}
		passLine = in.PassLine
	}
	if passLine <= 0 {
		passLine = 80
	}

	reqStatus := strings.ToLower(strings.TrimSpace(in.Status))
	reqCert := t45SafDocClip(in.CertNo, 64)
	if score < passLine && (reqStatus == "passed" || in.IssueCert || reqCert != "") {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("考核成绩 %.1f 低于合格线 %.1f，严禁判定合格或颁发证书", score, passLine))
		return
	}

	row.ExamScore = t45SafDocRound2(score)
	row.PassLine = t45SafDocRound2(passLine)
	if ex := t45SafDocClip(in.Examiner, 64); ex != "" {
		row.Examiner = ex
	} else if strings.TrimSpace(row.Examiner) == "" {
		row.Examiner = t45SafDocActor(c)
	}

	if score >= passLine {
		row.Status = "passed"
		if reqCert != "" {
			row.CertNo = reqCert
		} else if strings.TrimSpace(row.CertNo) == "" {
			row.CertNo = t45SafDocNextCode("CERT")
		}
		validUntil := strings.TrimSpace(in.ValidUntil)
		if validUntil != "" {
			if !t45SafDocValidDate(validUntil) {
				resp.Fail(c, http.StatusBadRequest, "证书有效期格式须为 YYYY-MM-DD")
				return
			}
			row.ValidUntil = validUntil
		} else if strings.TrimSpace(row.ValidUntil) == "" {
			row.ValidUntil = bizNow().AddDate(1, 0, 0).Format("2006-01-02")
		}
	} else {
		row.Status = "failed"
		row.CertNo = ""
		row.ValidUntil = ""
	}

	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "录入考核成绩失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 2. 消防设施与月度点检

func (h *H) t45SafDocFireList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45FireFacility{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45FireFacility{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t45SafDocCheckPlantQuery(c, sc, q, "消防设施台账")
	if !ok {
		return
	}
	if ft := strings.TrimSpace(c.Query("facType")); ft != "" {
		q = q.Where("fac_type = ?", ft)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(fac_code LIKE ? OR name LIKE ? OR location LIKE ? OR work_order_code LIKE ?)", lk, lk, lk, lk)
	}

	var all []T45FireFacility
	q.Order("status ASC, expire_date ASC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t45SafDocPageSlice(all, page, size)
	names := t45SafDocPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t45SafDocFireCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID    uint   `json:"plantId"`
		Name       string `json:"name"`
		FacType    string `json:"facType"`
		Location   string `json:"location"`
		ExpireDate string `json:"expireDate"`
		PressureOk *bool  `json:"pressureOk"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新增消防设施")
		return
	}
	name := t45SafDocClip(in.Name, 128)
	loc := t45SafDocClip(in.Location, 128)
	if name == "" || loc == "" {
		resp.Fail(c, http.StatusBadRequest, "设施名称与安装位置不能为空")
		return
	}
	ft := strings.TrimSpace(in.FacType)
	if !t45SafDocFireTypes[ft] {
		resp.Fail(c, http.StatusBadRequest, "消防设施类型不合法")
		return
	}
	exp := strings.TrimSpace(in.ExpireDate)
	if exp == "" {
		exp = bizNow().AddDate(1, 0, 0).Format("2006-01-02")
	} else if !t45SafDocValidDate(exp) {
		resp.Fail(c, http.StatusBadRequest, "有效期至格式须为 YYYY-MM-DD")
		return
	}
	pressureOk := true
	if in.PressureOk != nil {
		pressureOk = *in.PressureOk
	}
	status := "normal"
	if !pressureOk {
		status = "fault"
	} else if exp < t45SafDocTodayStr() {
		status = "overdue"
	}

	row := T45FireFacility{
		FacCode:    t45SafDocNextCode("FIRE"),
		PlantID:    in.PlantID,
		Name:       name,
		FacType:    ft,
		Location:   loc,
		ExpireDate: exp,
		PressureOk: pressureOk,
		Status:     status,
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新增消防设施失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocFireInspect(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45FireFacility
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "消防设施不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权点检该厂站消防设施")
		return
	}

	var in struct {
		PressureOk      *bool  `json:"pressureOk"`
		FaultDesc       string `json:"faultDesc"`
		CreateWorkOrder bool   `json:"createWorkOrder"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "点检参数格式不正确")
		return
	}
	pressureOk := true
	if in.PressureOk != nil {
		pressureOk = *in.PressureOk
	}
	faultDesc := t45SafDocClip(in.FaultDesc, 255)
	isFault := !pressureOk || faultDesc != ""
	now := bizNow()
	actor := t45SafDocActor(c)

	var createdWO *model.WorkOrder
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		row.LastInspectAt = &now
		row.PressureOk = pressureOk
		if isFault {
			row.Status = "fault"
			if in.CreateWorkOrder && tx.Migrator().HasTable(&model.WorkOrder{}) {
				desc := faultDesc
				if desc == "" {
					desc = "压力/外观状态异常，需立即安排检维修"
				}
				due := now.Add(24 * time.Hour)
				wo := model.WorkOrder{
					Code:     t45SafDocNextWoCode(),
					PlantID:  row.PlantID,
					OrgPath:  t45SafDocOrgPath(tx, row.PlantID),
					Type:     "安全",
					Title:    t45SafDocClip(fmt.Sprintf("消防设施异常报修：%s（%s）", row.Name, row.FacCode), 255),
					Content:  fmt.Sprintf("设施编码：%s\n安装位置：%s\n设施类型：%s\n点检结论：异常（压力正常=%v）\n故障描述：%s\n点检人：%s", row.FacCode, row.Location, row.FacType, pressureOk, desc, actor),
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
		} else {
			if row.ExpireDate != "" && row.ExpireDate < t45SafDocTodayStr() {
				row.Status = "overdue"
			} else {
				row.Status = "normal"
			}
		}
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "消防设施点检保存失败："+err.Error())
		return
	}

	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{"facility": row, "workOrder": createdWO})
}

// ---------------------------------------------------------------- 3. 电子围栏与人员定位 SOS

func (h *H) t45SafDocSosList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45FenceSosEvent{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45FenceSosEvent{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t45SafDocCheckPlantQuery(c, sc, q, "电子围栏告警")
	if !ok {
		return
	}
	if et := strings.TrimSpace(c.Query("eventType")); et != "" {
		q = q.Where("event_type = ?", et)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(event_code LIKE ? OR zone_name LIKE ? OR person_name LIKE ? OR badge_no LIKE ?)", lk, lk, lk, lk)
	}

	var all []T45FenceSosEvent
	q.Order("triggered_at DESC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t45SafDocPageSlice(all, page, size)
	names := t45SafDocPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t45SafDocSosCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID    uint   `json:"plantId"`
		EventType  string `json:"eventType"`
		ZoneName   string `json:"zoneName"`
		PersonName string `json:"personName"`
		BadgeNo    string `json:"badgeNo"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站登记电子围栏/SOS 告警")
		return
	}
	et := strings.TrimSpace(in.EventType)
	if !t45SafDocSosTypes[et] {
		resp.Fail(c, http.StatusBadRequest, "告警类型不合法，须为：fence_intrusion、sos_help、stay_timeout")
		return
	}
	zone := t45SafDocClip(in.ZoneName, 128)
	person := t45SafDocClip(in.PersonName, 64)
	if zone == "" || person == "" {
		resp.Fail(c, http.StatusBadRequest, "告警区域与涉事人员不能为空")
		return
	}

	row := T45FenceSosEvent{
		EventCode:   t45SafDocNextCode("SOS"),
		PlantID:     in.PlantID,
		EventType:   et,
		ZoneName:    zone,
		PersonName:  person,
		BadgeNo:     t45SafDocClip(in.BadgeNo, 32),
		TriggeredAt: bizNow(),
		Status:      "open",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "登记告警事件失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocSosAck(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45FenceSosEvent
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电子围栏/SOS 告警不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权确认该厂站电子围栏/SOS 告警")
		return
	}
	if row.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该告警已闭环，禁止重复确认")
		return
	}
	if row.Status == "acked" {
		resp.Fail(c, http.StatusBadRequest, "该告警已确认响应，请直接录入现场处置并闭环")
		return
	}

	now := bizNow()
	row.Status = "acked"
	row.AckBy = t45SafDocActor(c)
	row.AckAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "确认响应失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocSosClose(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45FenceSosEvent
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "电子围栏/SOS 告警不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权闭环该厂站电子围栏/SOS 告警")
		return
	}
	if row.Status == "closed" {
		resp.Fail(c, http.StatusBadRequest, "该告警已完成闭环，禁止重复操作")
		return
	}
	if row.Status != "acked" {
		resp.Fail(c, http.StatusBadRequest, "必须先确认响应（ack）后才允许执行现场处置闭环")
		return
	}

	var in struct {
		HandleNote string `json:"handleNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "闭环参数格式不正确")
		return
	}
	note := t45SafDocClip(in.HandleNote, 512)
	if note == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写非空的现场处置说明 handleNote")
		return
	}

	now := bizNow()
	row.Status = "closed"
	row.HandleNote = note
	row.ClosedBy = t45SafDocActor(c)
	row.ClosedAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "闭环处置失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 4. 工艺规程与竣工图纸版本库

func (h *H) t45SafDocDocList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45TechDoc{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45TechDoc{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t45SafDocCheckPlantQuery(c, sc, q, "技术文档")
	if !ok {
		return
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		q = q.Where("category = ?", cat)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if dc := strings.TrimSpace(c.Query("docCode")); dc != "" {
		q = q.Where("doc_code = ?", dc)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(doc_code LIKE ? OR title LIKE ? OR author LIKE ? OR version_tag LIKE ? OR summary LIKE ?)", lk, lk, lk, lk, lk)
	}

	var all []T45TechDoc
	q.Order("doc_code ASC, id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t45SafDocPageSlice(all, page, size)
	names := t45SafDocPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t45SafDocDocCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		DocCode    string `json:"docCode"`
		VersionTag string `json:"versionTag"`
		PlantID    uint   `json:"plantId"`
		Title      string `json:"title"`
		Category   string `json:"category"`
		Author     string `json:"author"`
		Summary    string `json:"summary"`
		FileRef    string `json:"fileRef"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建技术文档")
		return
	}
	title := t45SafDocClip(in.Title, 128)
	if title == "" {
		resp.Fail(c, http.StatusBadRequest, "文档标题不能为空")
		return
	}
	cat := strings.TrimSpace(in.Category)
	if !t45SafDocDocCats[cat] {
		resp.Fail(c, http.StatusBadRequest, "文档分类不合法，须为：工艺规程、设备手册、竣工图纸、应急预案、安全制度")
		return
	}
	docCode := t45SafDocClip(in.DocCode, 48)
	if docCode == "" {
		docCode = t45SafDocNextCode("DOC")
	}
	ver := t45SafDocClip(in.VersionTag, 24)
	if ver == "" {
		ver = "v1.0"
	}
	var dup int64
	h.DB.Model(&T45TechDoc{}).Where("doc_code = ? AND version_tag = ?", docCode, ver).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("文档编码 %s 的版本 %s 已存在", docCode, ver))
		return
	}
	author := t45SafDocClip(in.Author, 64)
	if author == "" {
		author = t45SafDocActor(c)
	}

	row := T45TechDoc{
		DocCode:    docCode,
		VersionTag: ver,
		PlantID:    in.PlantID,
		Title:      title,
		Category:   cat,
		Author:     author,
		Summary:    t45SafDocClip(in.Summary, 512),
		FileRef:    t45SafDocClip(in.FileRef, 255),
		Status:     "draft",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新建技术文档失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocDocUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45TechDoc
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "技术文档不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权编辑该厂站技术文档")
		return
	}
	if row.Status == "published" || row.Status == "superseded" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("当前版本状态为 %s，已发布或已替代文档严禁直接修改，请先派生（fork）新版本草稿", row.Status))
		return
	}

	var in struct {
		Title    *string `json:"title"`
		Category *string `json:"category"`
		Author   *string `json:"author"`
		Summary  *string `json:"summary"`
		FileRef  *string `json:"fileRef"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "更新参数格式不正确")
		return
	}
	if in.Title != nil {
		t := t45SafDocClip(*in.Title, 128)
		if t == "" {
			resp.Fail(c, http.StatusBadRequest, "文档标题不能为空")
			return
		}
		row.Title = t
	}
	if in.Category != nil {
		cat := strings.TrimSpace(*in.Category)
		if !t45SafDocDocCats[cat] {
			resp.Fail(c, http.StatusBadRequest, "文档分类不合法")
			return
		}
		row.Category = cat
	}
	if in.Author != nil {
		row.Author = t45SafDocClip(*in.Author, 64)
	}
	if in.Summary != nil {
		row.Summary = t45SafDocClip(*in.Summary, 512)
	}
	if in.FileRef != nil {
		row.FileRef = t45SafDocClip(*in.FileRef, 255)
	}

	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新技术文档草稿失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocDocPublish(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45TechDoc
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "技术文档不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权发布该厂站技术文档")
		return
	}
	if row.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("仅草稿状态允许发布，当前状态为 %s", row.Status))
		return
	}

	now := bizNow()
	actor := t45SafDocActor(c)
	var supersededCount int64
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&T45TechDoc{}).
			Where("doc_code = ? AND status = ? AND id <> ?", row.DocCode, "published", row.ID).
			Update("status", "superseded")
		if res.Error != nil {
			return res.Error
		}
		supersededCount = res.RowsAffected

		row.Status = "published"
		row.PublishedBy = actor
		row.PublishedAt = &now
		return tx.Save(&row).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "发布技术文档失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, gin.H{"doc": row, "supersededCount": supersededCount})
}

func (h *H) t45SafDocDocFork(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var src T45TechDoc
	if h.DB.Limit(1).Find(&src, id); src.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "源技术文档不存在")
		return
	}
	if !bizHasPlant(sc, src.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权派生该厂站技术文档")
		return
	}

	var in struct {
		VersionTag string `json:"versionTag"`
		Summary    string `json:"summary"`
		FileRef    string `json:"fileRef"`
	}
	_ = c.ShouldBindJSON(&in)

	var forked T45TechDoc
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		ver := t45SafDocClip(in.VersionTag, 24)
		if ver == "" {
			ver = t45SafDocNextVersion(tx, src.DocCode, src.VersionTag)
		} else {
			var dup int64
			tx.Model(&T45TechDoc{}).Where("doc_code = ? AND version_tag = ?", src.DocCode, ver).Count(&dup)
			if dup > 0 {
				return fmt.Errorf("DUP_VER:%s", ver)
			}
		}
		summary := src.Summary
		if s := t45SafDocClip(in.Summary, 512); s != "" {
			summary = s
		}
		fileRef := src.FileRef
		if f := t45SafDocClip(in.FileRef, 255); f != "" {
			fileRef = f
		}
		forked = T45TechDoc{
			DocCode:    src.DocCode,
			VersionTag: ver,
			PlantID:    src.PlantID,
			Title:      src.Title,
			Category:   src.Category,
			Author:     t45SafDocActor(c),
			Summary:    summary,
			FileRef:    fileRef,
			Status:     "draft",
		}
		return tx.Create(&forked).Error
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "DUP_VER:") {
			resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("目标版本号 %s 已存在", strings.TrimPrefix(err.Error(), "DUP_VER:")))
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "派生新版本草稿失败："+err.Error())
		return
	}
	forked.PlantName = t45SafDocPlantMap(h.DB, []uint{forked.PlantID})[forked.PlantID]
	resp.OK(c, forked)
}

// ---------------------------------------------------------------- 5. 工程数字化移交四项齐套验收归档

func (h *H) t45SafDocHandoverList(c *gin.Context) {
	sc := mw.Get(c)
	if len(sc.PlantIDs) == 0 {
		resp.OK(c, gin.H{"list": []T45DigitalHandover{}, "total": 0})
		return
	}
	q := h.DB.Model(&T45DigitalHandover{}).Where("plant_id IN ?", sc.PlantIDs)
	q, ok := t45SafDocCheckPlantQuery(c, sc, q, "数字化移交清单")
	if !ok {
		return
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(handover_code LIKE ? OR project_code LIKE ? OR project_name LIKE ? OR submitted_by LIKE ?)", lk, lk, lk, lk)
	}

	var all []T45DigitalHandover
	q.Order("id DESC").Find(&all)
	page, size := bizPageArgs(c)
	rows := t45SafDocPageSlice(all, page, size)
	names := t45SafDocPlantMap(h.DB, sc.PlantIDs)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
	}
	resp.OK(c, gin.H{"list": rows, "total": len(all)})
}

func (h *H) t45SafDocHandoverCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID            uint   `json:"plantId"`
		ProjectCode        string `json:"projectCode"`
		ProjectName        string `json:"projectName"`
		HasAsBuiltDrawings bool   `json:"hasAsBuiltDrawings"`
		HasEquipLedger     bool   `json:"hasEquipLedger"`
		HasIoPointTable    bool   `json:"hasIoPointTable"`
		HasTwin3dModel     bool   `json:"hasTwin3dModel"`
		ChecklistNote      string `json:"checklistNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	if in.PlantID == 0 || !bizHasPlant(sc, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站新建数字化移交清单")
		return
	}
	projCode := t45SafDocClip(in.ProjectCode, 64)
	projName := t45SafDocClip(in.ProjectName, 128)
	if projCode == "" || projName == "" {
		resp.Fail(c, http.StatusBadRequest, "关联工程编码与工程名称不能为空")
		return
	}

	row := T45DigitalHandover{
		HandoverCode:       t45SafDocNextCode("HO"),
		PlantID:            in.PlantID,
		ProjectCode:        projCode,
		ProjectName:        projName,
		HasAsBuiltDrawings: in.HasAsBuiltDrawings,
		HasEquipLedger:     in.HasEquipLedger,
		HasIoPointTable:    in.HasIoPointTable,
		HasTwin3dModel:     in.HasTwin3dModel,
		ChecklistNote:      t45SafDocClip(in.ChecklistNote, 512),
		Status:             "preparing",
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "新建移交清单失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocHandoverUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45DigitalHandover
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "数字化移交清单不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权编辑该厂站数字化移交清单")
		return
	}
	if row.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "该移交清单已终验归档，禁止修改")
		return
	}

	var in struct {
		ProjectCode        *string `json:"projectCode"`
		ProjectName        *string `json:"projectName"`
		HasAsBuiltDrawings *bool   `json:"hasAsBuiltDrawings"`
		HasEquipLedger     *bool   `json:"hasEquipLedger"`
		HasIoPointTable    *bool   `json:"hasIoPointTable"`
		HasTwin3dModel     *bool   `json:"hasTwin3dModel"`
		ChecklistNote      *string `json:"checklistNote"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, http.StatusBadRequest, "更新参数格式不正确")
		return
	}
	if in.ProjectCode != nil {
		pc := t45SafDocClip(*in.ProjectCode, 64)
		if pc == "" {
			resp.Fail(c, http.StatusBadRequest, "工程编码不能为空")
			return
		}
		row.ProjectCode = pc
	}
	if in.ProjectName != nil {
		pn := t45SafDocClip(*in.ProjectName, 128)
		if pn == "" {
			resp.Fail(c, http.StatusBadRequest, "工程名称不能为空")
			return
		}
		row.ProjectName = pn
	}
	if in.HasAsBuiltDrawings != nil {
		row.HasAsBuiltDrawings = *in.HasAsBuiltDrawings
	}
	if in.HasEquipLedger != nil {
		row.HasEquipLedger = *in.HasEquipLedger
	}
	if in.HasIoPointTable != nil {
		row.HasIoPointTable = *in.HasIoPointTable
	}
	if in.HasTwin3dModel != nil {
		row.HasTwin3dModel = *in.HasTwin3dModel
	}
	if in.ChecklistNote != nil {
		row.ChecklistNote = t45SafDocClip(*in.ChecklistNote, 512)
	}

	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新移交清单失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocHandoverSubmit(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45DigitalHandover
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "数字化移交清单不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权提交该厂站数字化移交清单")
		return
	}
	if row.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "该移交清单已终验归档，禁止重复提交")
		return
	}
	if row.Status == "submitted" {
		resp.Fail(c, http.StatusBadRequest, "该移交清单已提交待验收，请勿重复提交")
		return
	}

	row.Status = "submitted"
	row.SubmittedBy = t45SafDocActor(c)
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交移交验收失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

func (h *H) t45SafDocHandoverArchive(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := t45SafDocID(c)
	if !ok {
		return
	}
	var row T45DigitalHandover
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "数字化移交清单不存在")
		return
	}
	if !bizHasPlant(sc, row.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权终验归档该厂站数字化移交清单")
		return
	}
	if row.Status == "archived" {
		resp.Fail(c, http.StatusBadRequest, "该移交清单已终验归档，禁止重复归档")
		return
	}
	if row.Status != "submitted" {
		resp.Fail(c, http.StatusBadRequest, "必须先提交验收（submitted）后才允许终验归档")
		return
	}

	if missing := t45SafDocMissingHandoverItems(row); len(missing) > 0 {
		resp.Fail(c, http.StatusBadRequest, "四项必交件未齐套，禁止终验归档，缺少："+strings.Join(missing, "、"))
		return
	}

	actor := t45SafDocActor(c)
	if strings.TrimSpace(row.SubmittedBy) != "" && strings.TrimSpace(row.SubmittedBy) == strings.TrimSpace(actor) {
		resp.Fail(c, http.StatusBadRequest, "严禁同人自提自验：提交人与终验归档人不得为同一人")
		return
	}

	now := bizNow()
	row.Status = "archived"
	row.AcceptedBy = actor
	row.AcceptedAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "终验归档失败："+err.Error())
		return
	}
	row.PlantName = t45SafDocPlantMap(h.DB, []uint{row.PlantID})[row.PlantID]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 幂等演示初始化（含空库守卫）

// PolishT45SafetyDocDemoData 在存在厂站数据时幂等写入苏州水务安全防护与工程数字化移交演示数据。
// 空库守卫：db 为 nil、无 plants 表或 plants 为 0 行时直接返回 nil 且不建表。
func PolishT45SafetyDocDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}

	if err := db.AutoMigrate(
		&T45SafetyTraining{},
		&T45FireFacility{},
		&T45FenceSosEvent{},
		&T45TechDoc{},
		&T45DigitalHandover{},
	); err != nil {
		return err
	}

	var plants []model.Plant
	if err := db.Order("id ASC").Limit(4).Find(&plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	pAt := func(idx int) model.Plant {
		return plants[idx%len(plants)]
	}

	now := bizNow()
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	lastWeek := now.AddDate(0, 0, -7).Format("2006-01-02")
	nextYear := now.AddDate(1, 0, 0).Format("2006-01-02")
	soonExpire := now.AddDate(0, 0, 18).Format("2006-01-02")
	pastExpire := now.AddDate(0, 0, -12).Format("2006-01-02")
	tInsp1 := now.Add(-48 * time.Hour)
	tInsp2 := now.Add(-120 * time.Hour)
	tSos1 := now.Add(-25 * time.Minute)
	tSos2 := now.Add(-90 * time.Minute)
	tSos2Ack := now.Add(-82 * time.Minute)
	tSos3 := now.Add(-20 * time.Hour)
	tSos3Ack := now.Add(-19 * time.Hour)
	tSos3Close := now.Add(-18 * time.Hour)
	tPub1 := now.AddDate(0, -3, 0)
	tPub2 := now.AddDate(0, -1, 0)
	tPub3 := now.AddDate(0, 0, -15)
	tAcc := now.AddDate(0, 0, -5)

	return db.Transaction(func(tx *gorm.DB) error {
		// 1. 安全培训考核记录（已通过、待补考、待考核）
		trainSeeds := []T45SafetyTraining{
			{
				TrainCode: "TRN-T45-DEMO-01", PlantID: pAt(0).ID,
				Topic: "有限空间作业与气体检测实操考核", Category: "有限空间",
				TraineeName: "沈建国", TeamName: "运行一班", TrainDate: lastWeek,
				ExamScore: 94, PassLine: 80, CertNo: "SF-YXKJ-2026-001", ValidUntil: nextYear,
				Status: "passed", Examiner: "陈安监",
			},
			{
				TrainCode: "TRN-T45-DEMO-02", PlantID: pAt(0).ID,
				Topic: "次氯酸钠与PAC危化品泄漏应急处置", Category: "危化品",
				TraineeName: "陆明华", TeamName: "化验加药组", TrainDate: lastWeek,
				ExamScore: 88, PassLine: 80, CertNo: "SF-WHP-2026-002", ValidUntil: nextYear,
				Status: "passed", Examiner: "陈安监",
			},
			{
				TrainCode: "TRN-T45-DEMO-03", PlantID: pAt(1).ID,
				Topic: "汛期防倒灌与应急抽排联调演练考核", Category: "防汛应急",
				TraineeName: "顾志强", TeamName: "泵站巡检组", TrainDate: yesterday,
				ExamScore: 68, PassLine: 80, CertNo: "", ValidUntil: "",
				Status: "failed", Examiner: "周安全",
			},
			{
				TrainCode: "TRN-T45-DEMO-04", PlantID: pAt(2).ID,
				Topic: "10kV 配电房倒闸与触电急救培训", Category: "电气安全",
				TraineeName: "王海涛", TeamName: "电气维修班", TrainDate: yesterday,
				ExamScore: 74, PassLine: 80, CertNo: "", ValidUntil: "",
				Status: "failed", Examiner: "周安全",
			},
			{
				TrainCode: "TRN-T45-DEMO-05", PlantID: pAt(3).ID,
				Topic: "2026年新入职运维人员厂级三级安全教育", Category: "新员工三级",
				TraineeName: "徐思远", TeamName: "综合运维组", TrainDate: today,
				ExamScore: 0, PassLine: 80, CertNo: "", ValidUntil: "",
				Status: "scheduled", Examiner: "陈安监",
			},
		}
		for _, r := range trainSeeds {
			var cnt int64
			if err := tx.Model(&T45SafetyTraining{}).Where("train_code = ?", r.TrainCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 2. 消防设施点检台账（正常 / 临期 / 超期 / 故障）
		fireSeeds := []T45FireFacility{
			{
				FacCode: "FIRE-T45-DEMO-01", PlantID: pAt(0).ID,
				Name: "4kg ABC 干粉灭火器 #01", FacType: "干粉灭火器",
				Location: "综合楼一层中控大厅东侧", ExpireDate: nextYear,
				LastInspectAt: &tInsp1, PressureOk: true, Status: "normal",
			},
			{
				FacCode: "FIRE-T45-DEMO-02", PlantID: pAt(0).ID,
				Name: "室内消火栓箱 FH-02", FacType: "室内消火栓",
				Location: "鼓风机房西门通道", ExpireDate: soonExpire,
				LastInspectAt: &tInsp1, PressureOk: true, Status: "normal",
			},
			{
				FacCode: "FIRE-T45-DEMO-03", PlantID: pAt(1).ID,
				Name: "沼气/可燃气体报警器 GD-03", FacType: "可燃气体报警器",
				Location: "污泥浓缩脱水间南侧", ExpireDate: nextYear,
				LastInspectAt: &tInsp2, PressureOk: false, Status: "fault",
			},
			{
				FacCode: "FIRE-T45-DEMO-04", PlantID: pAt(1).ID,
				Name: "消防应急照明双头灯 EL-04", FacType: "应急照明",
				Location: "高压配电室安全出口", ExpireDate: pastExpire,
				LastInspectAt: &tInsp2, PressureOk: true, Status: "overdue",
			},
			{
				FacCode: "FIRE-T45-DEMO-05", PlantID: pAt(2).ID,
				Name: "正压式防毒呼吸面具 AM-05", FacType: "防毒面具",
				Location: "加药间应急器材柜", ExpireDate: pastExpire,
				LastInspectAt: &tInsp2, PressureOk: true, Status: "overdue",
			},
			{
				FacCode: "FIRE-T45-DEMO-06", PlantID: pAt(3).ID,
				Name: "8kg 推车式干粉灭火器 #06", FacType: "干粉灭火器",
				Location: "次氯酸钠储罐区防溢堤外", ExpireDate: nextYear,
				LastInspectAt: &tInsp1, PressureOk: true, Status: "normal",
			},
		}
		for _, r := range fireSeeds {
			var cnt int64
			if err := tx.Model(&T45FireFacility{}).Where("fac_code = ?", r.FacCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 3. 电子围栏与人员定位 SOS 事件（open / acked / closed）
		sosSeeds := []T45FenceSosEvent{
			{
				EventCode: "SOS-T45-DEMO-01", PlantID: pAt(0).ID,
				EventType: "fence_intrusion", ZoneName: "进水泵房深井禁入区",
				PersonName: "赵伟（外委）", BadgeNo: "UWB-2041",
				TriggeredAt: tSos1, Status: "open",
			},
			{
				EventCode: "SOS-T45-DEMO-02", PlantID: pAt(1).ID,
				EventType: "sos_help", ZoneName: "污泥储仓地下管廊 B 区",
				PersonName: "钱亮", BadgeNo: "UWB-1082",
				TriggeredAt: tSos2, AckBy: "中控值班长-林芳", AckAt: &tSos2Ack,
				Status: "acked",
			},
			{
				EventCode: "SOS-T45-DEMO-03", PlantID: pAt(2).ID,
				EventType: "stay_timeout", ZoneName: "生物反应池好氧段栈桥",
				PersonName: "孙敏", BadgeNo: "UWB-1105",
				TriggeredAt: tSos3, AckBy: "中控值班长-林芳", AckAt: &tSos3Ack,
				HandleNote: "经视频复核与对讲联系，确认人员在栈桥校验 DO 探头超时，已安全撤离至值班室。",
				Status:     "closed", ClosedBy: "安全总监-陈安监", ClosedAt: &tSos3Close,
			},
			{
				EventCode: "SOS-T45-DEMO-04", PlantID: pAt(0).ID,
				EventType: "fence_intrusion", ZoneName: "10kV 变压器围栏北侧",
				PersonName: "吴强（访客）", BadgeNo: "UWB-9012",
				TriggeredAt: now.Add(-10 * time.Minute), Status: "open",
			},
		}
		for _, r := range sosSeeds {
			var cnt int64
			if err := tx.Model(&T45FenceSosEvent{}).Where("event_code = ?", r.EventCode).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 4. 技术文档版本库（含同一 SOP 多版本：superseded / published / draft）
		docSeeds := []T45TechDoc{
			{
				DocCode: "SOP-AAO-001", VersionTag: "v1.0", PlantID: pAt(0).ID,
				Title: "AAO 生物池精确曝气与内回流控制规程", Category: "工艺规程",
				Author: "李工", Summary: "2025 版初版工艺运行规程，涵盖 DO 设定与冬季低水温调整要求。",
				FileRef: "/docs/sop/SOP-AAO-001_v1.0.pdf", Status: "superseded",
				PublishedBy: "总工程师", PublishedAt: &tPub1,
			},
			{
				DocCode: "SOP-AAO-001", VersionTag: "v2.0", PlantID: pAt(0).ID,
				Title: "AAO 生物池精确曝气与内回流控制规程", Category: "工艺规程",
				Author: "李工", Summary: "新增智能精准加药联动与 TN<12mg/L 内控预警阈值，替代 v1.0。",
				FileRef: "/docs/sop/SOP-AAO-001_v2.0.pdf", Status: "published",
				PublishedBy: "总工程师", PublishedAt: &tPub2,
			},
			{
				DocCode: "SOP-AAO-001", VersionTag: "v2.1", PlantID: pAt(0).ID,
				Title: "AAO 生物池精确曝气与内回流控制规程", Category: "工艺规程",
				Author: "张工", Summary: "拟补充暴雨冲击负荷下的旁通及应急排泥 SOP，待评审发布。",
				FileRef: "/docs/sop/SOP-AAO-001_v2.1_draft.pdf", Status: "draft",
			},
			{
				DocCode: "DWG-SZ-2026-01", VersionTag: "v1.0", PlantID: pAt(1).ID,
				Title: "深度处理高效沉淀池及滤布滤池竣工总图", Category: "竣工图纸",
				Author: "市政设计院", Summary: "含工艺管道平剖面图、构筑物结构标高及防渗做法说明。",
				FileRef: "/docs/dwg/DWG-SZ-2026-01_asbuilt.dwg", Status: "published",
				PublishedBy: "工程管理部", PublishedAt: &tPub3,
			},
			{
				DocCode: "EMG-FLOOD-003", VersionTag: "v1.2", PlantID: pAt(2).ID,
				Title: "极端暴雨汛期厂区防涝与应急抢险预案", Category: "应急预案",
				Author: "安环部", Summary: "明确Ⅰ~Ⅳ级响应启动条件、应急发电车与沙袋封堵点位清单。",
				FileRef: "/docs/emg/EMG-FLOOD-003_v1.2.pdf", Status: "published",
				PublishedBy: "厂长室", PublishedAt: &tPub2,
			},
		}
		for _, r := range docSeeds {
			var cnt int64
			if err := tx.Model(&T45TechDoc{}).Where("doc_code = ? AND version_tag = ?", r.DocCode, r.VersionTag).Count(&cnt).Error; err != nil {
				return err
			}
			if cnt == 0 {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 5. 工程数字化移交清单（preparing 缺件 / submitted 待验收 / archived 已归档）
		hoSeeds := []T45DigitalHandover{
			{
				HandoverCode: "HO-T45-DEMO-01", PlantID: pAt(0).ID,
				ProjectCode: "GC-2026-SZ01", ProjectName: "吴中城南污水厂三期扩建工程",
				HasAsBuiltDrawings: true, HasEquipLedger: true,
				HasIoPointTable: true, HasTwin3dModel: true,
				ChecklistNote: "四项数字化移交成果已通过设计院与运维部联合校核，完成入库归档。",
				Status:        "archived", SubmittedBy: "工程项目经理-周峰",
				AcceptedBy: "档案中心主任-马洁", AcceptedAt: &tAcc,
			},
			{
				HandoverCode: "HO-T45-DEMO-02", PlantID: pAt(1).ID,
				ProjectCode: "GC-2026-SZ02", ProjectName: "园区东部泵站提标与除臭改造工程",
				HasAsBuiltDrawings: true, HasEquipLedger: true,
				HasIoPointTable: true, HasTwin3dModel: false,
				ChecklistNote: "已完成图纸、设备台账及 SCADA 点表上传；BIM 轻量化模型尚在收尾建模中。",
				Status:        "submitted", SubmittedBy: "施工总包-郑凯",
			},
			{
				HandoverCode: "HO-T45-DEMO-03", PlantID: pAt(2).ID,
				ProjectCode: "GC-2026-SZ03", ProjectName: "高新再生水厂膜车间二期更新项目",
				HasAsBuiltDrawings: true, HasEquipLedger: false,
				HasIoPointTable: false, HasTwin3dModel: false,
				ChecklistNote: "竣工图纸初稿已上传，待补充 MBR 膜组设备台账与 PLC 通讯点位表。",
				Status:        "preparing",
			},
		}
		for _, r := range hoSeeds {
			var cnt int64
			if err := tx.Model(&T45DigitalHandover{}).Where("handover_code = ?", r.HandoverCode).Count(&cnt).Error; err != nil {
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
