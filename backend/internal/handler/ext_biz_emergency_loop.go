package handler

// T29-B6 应急闭环：应急预案 CRUD/版本修订/生效下发、应急演练计划/签到/过程/评分评估、
// 跨厂站应急物资标准调拨单（调出出库 -> 在途 -> 调入确认入库）、应急救援队伍与值守力量管理。
// 路由通过 init() 挂在 /api/biz/{safety|material|assess} 下，复用 h.bizAudit() + h.bizLoad() + bizMenuGuard(...)。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- 按钮与权限

var t29b6BtnDefs = []bizBtnDef{
	{Code: "safety.plan.edit", Name: "应急预案维护/修订/下发", Menu: "safety", Level: ""},
	{Code: "safety.drill.edit", Name: "应急演练计划/签到/评估", Menu: "safety", Level: ""},
	{Code: "material.transfer.edit", Name: "跨厂站应急调拨", Menu: "material", Level: ""},
	{Code: "assess.team.edit", Name: "应急队伍与值守管理", Menu: "assess", Level: ""},
}

var t29b6BtnGrants = map[string][]string{
	"group_mgr": {"safety.plan.edit", "safety.drill.edit", "material.transfer.edit", "assess.team.edit"},
	"plant_mgr": {"safety.plan.edit", "safety.drill.edit", "material.transfer.edit", "assess.team.edit"},
	"operator":  {"material.transfer.edit"},
}

func init() {
	haveBtn := map[string]bool{}
	for _, b := range bizButtons {
		haveBtn[b.Code] = true
	}
	for _, b := range t29b6BtnDefs {
		if !haveBtn[b.Code] {
			bizButtons = append(bizButtons, b)
			haveBtn[b.Code] = true
		}
	}
	for role, add := range t29b6BtnGrants {
		if d, ok := bizDefaultPerms[role]; ok {
			have := map[string]bool{}
			for _, x := range d.buttons {
				have[x] = true
			}
			next := append([]string{}, d.buttons...)
			for _, x := range add {
				if !have[x] {
					next = append(next, x)
					have[x] = true
				}
			}
			d.buttons = next
			bizDefaultPerms[role] = d
		}
	}
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29b6Register(a) })
}

// ---------------------------------------------------------------- 数据模型

// t29b6PlanRevision 应急预案版本修订与生效下发记录
type t29b6PlanRevision struct {
	model.Base
	PlanID      uint       `gorm:"index" json:"planId"`
	PlantID     uint       `gorm:"index" json:"plantId"`
	Version     string     `gorm:"size:24" json:"version"`
	Status      string     `gorm:"size:16;index" json:"status"` // draft|active|archived
	ChangeLog   string     `gorm:"type:text" json:"changeLog"`
	OperatorID  uint       `json:"operatorId"`
	Operator    string     `gorm:"size:64" json:"operator"`
	PublishedAt *time.Time `json:"publishedAt"`
	PublishedBy string     `gorm:"size:64" json:"publishedBy"`
	Snapshot    string     `gorm:"type:text" json:"snapshot"`
}

func (t29b6PlanRevision) TableName() string { return "t29b6_plan_revisions" }

type t29b6DrillSignInItem struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Team     string `json:"team"`
	SignedAt string `json:"signedAt"`
}

type t29b6DrillScoreDetail struct {
	ResponseTime float64 `json:"responseTime"` // 响应速度 (0-25)
	Coordination float64 `json:"coordination"` // 协同联动 (0-25)
	Equipment    float64 `json:"equipment"`    // 装备到位 (0-25)
	Disposal     float64 `json:"disposal"`     // 现场处置 (0-25)
}

// t29b6DrillRecord 应急演练签到、过程记录与评估扩展
type t29b6DrillRecord struct {
	model.Base
	DrillID         uint                   `gorm:"uniqueIndex" json:"drillId"`
	PlantID         uint                   `gorm:"index" json:"plantId"`
	Leader          string                 `gorm:"size:64" json:"leader"`
	Location        string                 `gorm:"size:128" json:"location"`
	SignInsJSON     string                 `gorm:"type:text" json:"-"`
	ProcessLog      string                 `gorm:"type:text" json:"processLog"`
	ScoreDetailJSON string                 `gorm:"type:text" json:"-"`
	EvalSummary     string                 `gorm:"type:text" json:"evalSummary"`
	Evaluator       string                 `gorm:"size:64" json:"evaluator"`
	EvaluatedAt     *time.Time             `json:"evaluatedAt"`
	SignIns         []t29b6DrillSignInItem `gorm:"-" json:"signIns"`
	ScoreDetail     *t29b6DrillScoreDetail `gorm:"-" json:"scoreDetail,omitempty"`
}

func (t29b6DrillRecord) TableName() string { return "t29b6_drill_records" }

// t29b6MaterialTransfer 跨厂站应急物资标准调拨单（待调出 -> 在途 -> 已收货入库 / 已取消）
type t29b6MaterialTransfer struct {
	model.Base
	Code           string     `gorm:"size:32;uniqueIndex" json:"code"`
	FromPlantID    uint       `gorm:"index" json:"fromPlantId"`
	ToPlantID      uint       `gorm:"index" json:"toPlantId"`
	FromMaterialID uint       `gorm:"index" json:"fromMaterialId"`
	ToMaterialID   uint       `gorm:"index" json:"toMaterialId"`
	MaterialCode   string     `gorm:"size:32" json:"materialCode"`
	MaterialName   string     `gorm:"size:128" json:"materialName"`
	Spec           string     `gorm:"size:128" json:"spec"`
	Unit           string     `gorm:"size:16" json:"unit"`
	Category       string     `gorm:"size:16" json:"category"`
	Qty            float64    `json:"qty"`
	Price          float64    `json:"price"`
	Reason         string     `gorm:"type:text" json:"reason"`
	Status         string     `gorm:"size:20;index" json:"status"` // pending_out|in_transit|received|cancelled
	CreatorID      uint       `json:"creatorId"`
	Creator        string     `gorm:"size:64" json:"creator"`
	DispatchBy     string     `gorm:"size:64" json:"dispatchBy"`
	DispatchAt     *time.Time `json:"dispatchAt"`
	DispatchTxnID  uint       `json:"dispatchTxnId"`
	DispatchRemark string     `gorm:"size:255" json:"dispatchRemark"`
	ReceiveBy      string     `gorm:"size:64" json:"receiveBy"`
	ReceiveAt      *time.Time `json:"receiveAt"`
	ReceiveTxnID   uint       `json:"receiveTxnId"`
	ReceiveRemark  string     `gorm:"size:255" json:"receiveRemark"`
	CancelReason   string     `gorm:"size:255" json:"cancelReason"`
	FromPlantName  string     `gorm:"-" json:"fromPlantName"`
	ToPlantName    string     `gorm:"-" json:"toPlantName"`
	StatusName     string     `gorm:"-" json:"statusName"`
	CanDispatch    bool       `gorm:"-" json:"canDispatch"`
	CanReceive     bool       `gorm:"-" json:"canReceive"`
	CanCancel      bool       `gorm:"-" json:"canCancel"`
}

func (t29b6MaterialTransfer) TableName() string { return "t29b6_material_transfers" }

type t29b6TeamMember struct {
	StaffID  uint   `json:"staffId"`
	Name     string `json:"name"`
	Role     string `json:"role"` // 队长|副队长|抢修骨干|安全员|通讯联络|驾驶员|队员
	Post     string `json:"post"`
	Phone    string `json:"phone"`
	Cert     string `json:"cert"`
	DutyRole string `json:"dutyRole"`
}

type t29b6TeamEquip struct {
	Name   string  `json:"name"`
	Spec   string  `json:"spec"`
	Qty    float64 `json:"qty"`
	Unit   string  `json:"unit"`
	Status string  `json:"status"` // 完好|备勤|检修|已出动
}

// t29b6EmergencyTeam 应急救援队伍与值守力量
type t29b6EmergencyTeam struct {
	model.Base
	PlantID         uint              `gorm:"index" json:"plantId"`
	Code            string            `gorm:"size:32;uniqueIndex" json:"code"`
	Name            string            `gorm:"size:64" json:"name"`
	Specialty       string            `gorm:"size:32;index" json:"specialty"` // 综合抢险|防汛排涝|管网抢修|水质应急|危化处置|供电保障
	Leader          string            `gorm:"size:32" json:"leader"`
	LeaderPhone     string            `gorm:"size:32" json:"leaderPhone"`
	DutyPhone       string            `gorm:"size:32" json:"dutyPhone"`
	DutyStatus      string            `gorm:"size:16;index" json:"dutyStatus"` // 待命|值守中|出动中|休整
	ShiftWindow     string            `gorm:"size:64" json:"shiftWindow"`
	BaseLocation    string            `gorm:"size:128" json:"baseLocation"`
	AssemblyMinutes int               `json:"assemblyMinutes"`
	MembersJSON     string            `gorm:"type:text" json:"-"`
	EquipmentJSON   string            `gorm:"type:text" json:"-"`
	Remark          string            `gorm:"type:text" json:"remark"`
	PlantName       string            `gorm:"-" json:"plantName"`
	Members         []t29b6TeamMember `gorm:"-" json:"members"`
	Equipment       []t29b6TeamEquip  `gorm:"-" json:"equipment"`
	MemberCount     int               `gorm:"-" json:"memberCount"`
	EquipCount      int               `gorm:"-" json:"equipCount"`
}

func (t29b6EmergencyTeam) TableName() string { return "t29b6_emergency_teams" }

// ---------------------------------------------------------------- 常量与编码生成

var (
	t29b6PlanKinds          = []string{"综合预案", "专项预案", "现场处置方案"}
	t29b6PlanLevels         = []string{"Ⅰ级", "Ⅱ级", "Ⅲ级", "Ⅳ级"}
	t29b6DrillKinds         = []string{"桌面推演", "实战演练"}
	t29b6TransferStatusName = map[string]string{
		"pending_out": "待调出",
		"in_transit":  "在途",
		"received":    "已收货入库",
		"cancelled":   "已取消",
	}
	t29b6TeamSpecialties = []string{"综合抢险", "防汛排涝", "管网抢修", "水质应急", "危化处置", "供电保障"}
	t29b6TeamStatuses    = []string{"待命", "值守中", "出动中", "休整"}
	t29b6Seq             atomic.Int64
)

func t29b6GenCode(prefix string) string {
	n := t29b6Seq.Add(1) % 1000
	return fmt.Sprintf("%s%s%03d", prefix, bizNow().Format("060102150405"), n)
}

func t29b6InList(v string, list []string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- 路由注册与初始化

func (h *H) t29b6EnsureTables() error {
	return h.DB.AutoMigrate(&t29b6PlanRevision{}, &t29b6DrillRecord{}, &t29b6MaterialTransfer{}, &t29b6EmergencyTeam{})
}

func (h *H) t29b6Register(a *gin.RouterGroup) {
	if err := h.t29b6EnsureTables(); err != nil {
		fmt.Println("t29b6 automigrate:", err)
	}
	if _, err := h.migrateOnce("t29b6_emergency_btns_v1", func(tx *gorm.DB) error {
		return bizAppendDefaultButtons(tx, []string{"safety.plan.edit", "safety.drill.edit", "material.transfer.edit", "assess.team.edit"})
	}); err != nil {
		fmt.Println("t29b6 migrate btns:", err)
	}

	b := a.Group("/biz", h.bizAudit(), h.bizLoad())

	sf := b.Group("/safety", bizMenuGuard("safety"))
	bizR(sf, "GET", "/plans-ext", "应急预案与演练扩展信息", h.t29b6PlanExt)
	bizR(sf, "POST", "/plans", "新增应急预案", bizNeed("safety.plan.edit"), h.t29b6PlanCreate)
	bizR(sf, "PUT", "/plans/:id", "编辑应急预案", bizNeed("safety.plan.edit"), h.t29b6PlanUpdate)
	bizR(sf, "DELETE", "/plans/:id", "删除应急预案", bizNeed("safety.plan.edit"), h.t29b6PlanDelete)
	bizR(sf, "POST", "/plans/:id/revise", "修订应急预案", bizNeed("safety.plan.edit"), h.t29b6PlanRevise)
	bizR(sf, "POST", "/plans/:id/publish", "生效下发应急预案", bizNeed("safety.plan.edit"), h.t29b6PlanPublish)
	bizR(sf, "GET", "/plans/:id/revisions", "应急预案修订历史", h.t29b6PlanRevisions)

	bizR(sf, "GET", "/drills/:id", "应急演练详情", h.t29b6DrillDetail)
	bizR(sf, "POST", "/drills", "制定应急演练计划", bizNeed("safety.drill.edit"), h.t29b6DrillCreate)
	bizR(sf, "PUT", "/drills/:id", "编辑应急演练", bizNeed("safety.drill.edit"), h.t29b6DrillUpdate)
	bizR(sf, "DELETE", "/drills/:id", "删除应急演练", bizNeed("safety.drill.edit"), h.t29b6DrillDelete)
	bizR(sf, "POST", "/drills/:id/checkin", "演练签到与过程记录", bizNeed("safety.drill.edit"), h.t29b6DrillCheckin)
	bizR(sf, "POST", "/drills/:id/evaluate", "演练评估与评分", bizNeed("safety.drill.edit"), h.t29b6DrillEvaluate)

	mt := b.Group("/material", bizMenuGuard("material"))
	bizR(mt, "GET", "/transfers", "跨厂站调拨单列表", h.t29b6TransferList)
	bizR(mt, "GET", "/transfers/:id", "跨厂站调拨单详情", h.t29b6TransferDetail)
	bizR(mt, "POST", "/transfers", "发起跨厂站调拨单", bizNeed("material.transfer.edit"), h.t29b6TransferCreate)
	bizR(mt, "POST", "/transfers/:id/dispatch", "调拨单确认调出", bizNeed("material.transfer.edit"), h.t29b6TransferDispatch)
	bizR(mt, "POST", "/transfers/:id/receive", "调拨单确认收货入库", bizNeed("material.transfer.edit"), h.t29b6TransferReceive)
	bizR(mt, "POST", "/transfers/:id/cancel", "取消调拨单", bizNeed("material.transfer.edit"), h.t29b6TransferCancel)

	as := b.Group("/assess", bizMenuGuard("assess"))
	bizR(as, "GET", "/emergency-teams", "应急救援队伍列表", h.t29b6TeamList)
	bizR(as, "GET", "/emergency-team-staff", "应急队员候选人员", h.t29b6TeamStaffOptions)
	bizR(as, "GET", "/emergency-teams/:id", "应急救援队伍详情", h.t29b6TeamDetail)
	bizR(as, "POST", "/emergency-teams", "新增应急救援队伍", bizNeed("assess.team.edit"), h.t29b6TeamCreate)
	bizR(as, "PUT", "/emergency-teams/:id", "编辑应急救援队伍", bizNeed("assess.team.edit"), h.t29b6TeamUpdate)
	bizR(as, "DELETE", "/emergency-teams/:id", "删除应急救援队伍", bizNeed("assess.team.edit"), h.t29b6TeamDelete)
	bizR(as, "POST", "/emergency-teams/:id/duty", "切换应急队伍值守状态", bizNeed("assess.team.edit"), h.t29b6TeamDuty)

	h.t29b6SeedOnce()
}

// t29b6SeedOnce 仅在表为空时一次性写入初始应急队伍与示例调拨单，不定时写入
func (h *H) t29b6SeedOnce() {
	// 关闭演示数据开关时跳过播种，且不写入 sw_migrations 键（保留 RBAC 按钮迁移）。
	if !h.DemoSeedEnabled() {
		return
	}
	if _, err := h.migrateOnce("t29b6_seed_teams_v1", func(tx *gorm.DB) error {
		var cnt int64
		tx.Model(&t29b6EmergencyTeam{}).Count(&cnt)
		if cnt > 0 {
			return nil
		}
		var plants []model.Plant
		tx.Order("id").Find(&plants)
		if len(plants) == 0 {
			return nil
		}
		specs := []struct {
			name, spec, status, shift, loc string
			mins                           int
			eq                             []t29b6TeamEquip
		}{
			{"防汛排涝突击队", "防汛排涝", "值守中", "24小时应急值守", "厂区应急物资库前坪", 15, []t29b6TeamEquip{
				{Name: "龙吸水排涝泵车", Spec: "1500m³/h", Qty: 1, Unit: "台", Status: "备勤"},
				{Name: "防汛沙袋", Spec: "25kg/袋", Qty: 200, Unit: "袋", Status: "完好"},
				{Name: "应急发电车", Spec: "200kW", Qty: 1, Unit: "台", Status: "备勤"},
			}},
			{"管网设备抢修分队", "管网抢修", "待命", "白班主值 + 夜间备勤", "机电维修车间", 20, []t29b6TeamEquip{
				{Name: "多功能气体检测仪", Spec: "四合一 O2/LEL/H2S/CO", Qty: 4, Unit: "台", Status: "完好"},
				{Name: "正压式空气呼吸器", Spec: "6.8L 碳纤维", Qty: 4, Unit: "套", Status: "完好"},
				{Name: "便携式潜水泵", Spec: "100m³/h", Qty: 3, Unit: "台", Status: "完好"},
			}},
		}
		for pi, p := range plants {
			var staff []WwStaff
			tx.Where("plant_id = ?", p.ID).Order("id").Limit(8).Find(&staff)
			for ti, sp := range specs {
				leader := fmt.Sprintf("第%d抢险队长", pi+1)
				lPhone := fmt.Sprintf("138%04d%04d", 1000+p.ID, 100+ti)
				var members []t29b6TeamMember
				roles := []string{"队长", "副队长", "安全员", "抢修骨干"}
				for mi := 0; mi < 4 && (ti*4+mi) < len(staff); mi++ {
					s := staff[ti*4+mi]
					if mi == 0 {
						leader = s.Name
						if s.Phone != "" {
							lPhone = s.Phone
						}
					}
					members = append(members, t29b6TeamMember{
						StaffID:  s.ID,
						Name:     s.Name,
						Role:     roles[mi],
						Post:     s.Post,
						Phone:    s.Phone,
						Cert:     s.Cert,
						DutyRole: roles[mi],
					})
				}
				if len(members) == 0 {
					members = []t29b6TeamMember{{Name: leader, Role: "队长", Post: "安全", Phone: lPhone, DutyRole: "现场指挥"}}
				}
				team := t29b6EmergencyTeam{
					PlantID:         p.ID,
					Code:            fmt.Sprintf("ET%02d-%02d", p.ID, ti+1),
					Name:            p.ShortName + sp.name,
					Specialty:       sp.spec,
					Leader:          leader,
					LeaderPhone:     lPhone,
					DutyPhone:       fmt.Sprintf("0517-88%02d%02d00", p.ID%100, ti+1),
					DutyStatus:      sp.status,
					ShiftWindow:     sp.shift,
					BaseLocation:    sp.loc,
					AssemblyMinutes: sp.mins,
					MembersJSON:     bizJSON(members),
					EquipmentJSON:   bizJSON(sp.eq),
					Remark:          "按应急预案联动编组，接受调度中心统一拉动",
				}
				tx.Create(&team)
			}
		}
		return nil
	}); err != nil {
		fmt.Println("t29b6 seed teams:", err)
	}
}

// ---------------------------------------------------------------- 应急预案 CRUD + 修订 + 生效下发

type t29b6PlanInput struct {
	PlantID   uint     `json:"plantId"`
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Level     string   `json:"level"`
	Owner     string   `json:"owner"`
	Summary   string   `json:"summary"`
	Steps     string   `json:"steps"`
	StepList  []string `json:"stepList"`
	Resources string   `json:"resources"`
	Version   string   `json:"version"`
	ChangeLog string   `json:"changeLog"`
	Publish   bool     `json:"publish"`
}

func t29b6NormalizeSteps(steps string, list []string) string {
	if len(list) > 0 {
		var clean []string
		for _, s := range list {
			if s = strings.TrimSpace(s); s != "" {
				clean = append(clean, s)
			}
		}
		if len(clean) > 0 {
			return strings.Join(clean, "；")
		}
	}
	parts := strings.FieldsFunc(steps, func(r rune) bool { return r == '\n' || r == '；' || r == ';' })
	var clean []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			clean = append(clean, p)
		}
	}
	return strings.Join(clean, "；")
}

func t29b6NextVersion(cur string) string {
	cur = strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(cur), "V"))
	var major, minor int
	if _, err := fmt.Sscanf(cur, "%d.%d", &major, &minor); err == nil && major >= 1 {
		return fmt.Sprintf("V%d.%d", major, minor+1)
	}
	return "V1.1"
}

func t29b6PlanSnapshot(p WwEmergencyPlan) string {
	return bizJSON(gin.H{
		"code":      p.Code,
		"name":      p.Name,
		"kind":      p.Kind,
		"level":     p.Level,
		"owner":     p.Owner,
		"summary":   p.Summary,
		"steps":     p.Steps,
		"resources": p.Resources,
	})
}

// t29b6PlanExt GET /api/biz/safety/plans-ext?plantId=
func (h *H) t29b6PlanExt(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	var plans []WwEmergencyPlan
	h.DB.Where("plant_id IN ?", ids).Find(&plans)
	var revs []t29b6PlanRevision
	h.DB.Where("plant_id IN ?", ids).Order("id desc").Find(&revs)

	revsByPlan := map[uint][]t29b6PlanRevision{}
	for _, r := range revs {
		revsByPlan[r.PlanID] = append(revsByPlan[r.PlanID], r)
	}
	planMeta := map[uint]gin.H{}
	for _, p := range plans {
		rs := revsByPlan[p.ID]
		if len(rs) == 0 {
			planMeta[p.ID] = gin.H{
				"version":       "V1.0",
				"status":        "active",
				"statusName":    "已生效下发",
				"revisionCount": 1,
				"publishedAt":   p.RevisedAt,
				"publishedBy":   p.Owner,
			}
			continue
		}
		latest := rs[0]
		active := latest
		for _, r := range rs {
			if r.Status == "active" {
				active = r
				break
			}
		}
		stName := "草稿"
		if latest.Status == "active" {
			stName = "已生效下发"
		} else if latest.Status == "archived" {
			stName = "已归档"
		}
		planMeta[p.ID] = gin.H{
			"version":       latest.Version,
			"activeVersion": active.Version,
			"status":        latest.Status,
			"statusName":    stName,
			"revisionCount": len(rs),
			"changeLog":     latest.ChangeLog,
			"publishedAt":   active.PublishedAt,
			"publishedBy":   active.PublishedBy,
		}
	}

	var drills []WwDrill
	h.DB.Where("plant_id IN ?", ids).Find(&drills)
	var recs []t29b6DrillRecord
	h.DB.Where("plant_id IN ?", ids).Find(&recs)
	drillMeta := map[uint]t29b6DrillRecord{}
	for i := range recs {
		t29b6HydrateDrillRecord(&recs[i])
		drillMeta[recs[i].DrillID] = recs[i]
	}
	for _, d := range drills {
		if _, exists := drillMeta[d.ID]; !exists {
			drillMeta[d.ID] = t29b6DrillRecord{
				DrillID: d.ID,
				PlantID: d.PlantID,
				SignIns: []t29b6DrillSignInItem{},
			}
		}
	}

	resp.OK(c, gin.H{"planMeta": planMeta, "drillMeta": drillMeta})
}

func (h *H) t29b6PlanCreate(c *gin.Context) {
	b := bizGet(c)
	var in t29b6PlanInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "预案名称必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站创建应急预案")
		return
	}
	if !t29b6InList(in.Kind, t29b6PlanKinds) {
		in.Kind = "专项预案"
	}
	if strings.TrimSpace(in.Level) == "" {
		in.Level = "Ⅲ级"
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = fmt.Sprintf("YA%02d-%s", in.PlantID, bizNow().Format("01021504"))
	}
	now := time.Now()
	plan := WwEmergencyPlan{
		PlantID:   in.PlantID,
		Code:      code,
		Name:      strings.TrimSpace(in.Name),
		Kind:      in.Kind,
		Level:     strings.TrimSpace(in.Level),
		Owner:     strings.TrimSpace(in.Owner),
		RevisedAt: now,
		Summary:   strings.TrimSpace(in.Summary),
		Steps:     t29b6NormalizeSteps(in.Steps, in.StepList),
		Resources: strings.TrimSpace(in.Resources),
	}
	if plan.Owner == "" {
		plan.Owner = b.User.Name
	}
	ver := strings.TrimSpace(in.Version)
	if ver == "" {
		ver = "V1.0"
	}
	status := "draft"
	var pubAt *time.Time
	var pubBy string
	if in.Publish {
		status = "active"
		pubAt = &now
		pubBy = b.User.Name
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&plan).Error; err != nil {
			return err
		}
		rev := t29b6PlanRevision{
			PlanID:      plan.ID,
			PlantID:     plan.PlantID,
			Version:     ver,
			Status:      status,
			ChangeLog:   strings.TrimSpace(in.ChangeLog),
			OperatorID:  b.User.ID,
			Operator:    b.User.Name,
			PublishedAt: pubAt,
			PublishedBy: pubBy,
			Snapshot:    t29b6PlanSnapshot(plan),
		}
		if rev.ChangeLog == "" {
			rev.ChangeLog = "新建预案初始版本"
		}
		return tx.Create(&rev).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if in.Publish {
		h.bizNotify(h.bizPlantOrgPath(plan.PlantID), b.User.ID, "system",
			fmt.Sprintf("应急预案已生效下发：%s（%s）", plan.Name, ver),
			fmt.Sprintf("由 %s 生效下发，响应级别 %s，请相关岗位及时学习演练。", b.User.Name, plan.Level),
			fmt.Sprintf("/biz/safety/plans?id=%d", plan.ID), b.User.Name)
	}
	resp.OK(c, gin.H{"plan": plan, "version": ver, "status": status})
}

func (h *H) t29b6PlanUpdate(c *gin.Context) {
	b := bizGet(c)
	var plan WwEmergencyPlan
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan); plan.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急预案不存在或无权操作")
		return
	}
	var in t29b6PlanInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "预案名称必填")
		return
	}
	if in.Kind != "" && t29b6InList(in.Kind, t29b6PlanKinds) {
		plan.Kind = in.Kind
	}
	if strings.TrimSpace(in.Code) != "" {
		plan.Code = strings.TrimSpace(in.Code)
	}
	plan.Name = strings.TrimSpace(in.Name)
	if strings.TrimSpace(in.Level) != "" {
		plan.Level = strings.TrimSpace(in.Level)
	}
	if strings.TrimSpace(in.Owner) != "" {
		plan.Owner = strings.TrimSpace(in.Owner)
	}
	plan.Summary = strings.TrimSpace(in.Summary)
	if s := t29b6NormalizeSteps(in.Steps, in.StepList); s != "" || in.Steps != "" || len(in.StepList) > 0 {
		plan.Steps = s
	}
	plan.Resources = strings.TrimSpace(in.Resources)
	if err := h.DB.Save(&plan).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	// 若最新一条仍为草稿，同步更新草稿快照
	var latest t29b6PlanRevision
	if h.DB.Where("plan_id = ?", plan.ID).Order("id desc").Limit(1).Find(&latest); latest.ID > 0 && latest.Status == "draft" {
		h.DB.Model(&t29b6PlanRevision{}).Where("id = ?", latest.ID).Update("snapshot", t29b6PlanSnapshot(plan))
	}
	resp.OK(c, plan)
}

func (h *H) t29b6PlanDelete(c *gin.Context) {
	b := bizGet(c)
	var plan WwEmergencyPlan
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan); plan.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急预案不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&WwDrill{}).Where("plan_id = ?", plan.ID).Update("plan_id", 0).Error; err != nil {
			return err
		}
		if err := tx.Where("plan_id = ?", plan.ID).Delete(&t29b6PlanRevision{}).Error; err != nil {
			return err
		}
		return tx.Delete(&plan).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": plan.ID})
}

func (h *H) t29b6PlanRevise(c *gin.Context) {
	b := bizGet(c)
	var plan WwEmergencyPlan
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan); plan.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急预案不存在或无权操作")
		return
	}
	var in t29b6PlanInput
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	if strings.TrimSpace(in.ChangeLog) == "" {
		resp.Fail(c, 400, "请填写修订说明")
		return
	}
	if strings.TrimSpace(in.Name) != "" {
		plan.Name = strings.TrimSpace(in.Name)
	}
	if t29b6InList(in.Kind, t29b6PlanKinds) {
		plan.Kind = in.Kind
	}
	if strings.TrimSpace(in.Level) != "" {
		plan.Level = strings.TrimSpace(in.Level)
	}
	if strings.TrimSpace(in.Owner) != "" {
		plan.Owner = strings.TrimSpace(in.Owner)
	}
	if strings.TrimSpace(in.Summary) != "" {
		plan.Summary = strings.TrimSpace(in.Summary)
	}
	if s := t29b6NormalizeSteps(in.Steps, in.StepList); s != "" {
		plan.Steps = s
	}
	if strings.TrimSpace(in.Resources) != "" {
		plan.Resources = strings.TrimSpace(in.Resources)
	}
	now := time.Now()
	plan.RevisedAt = now

	var last t29b6PlanRevision
	h.DB.Where("plan_id = ?", plan.ID).Order("id desc").Limit(1).Find(&last)
	ver := strings.TrimSpace(in.Version)
	if ver == "" {
		if last.ID == 0 {
			ver = "V1.1"
		} else {
			ver = t29b6NextVersion(last.Version)
		}
	}
	status := "draft"
	var pubAt *time.Time
	var pubBy string
	if in.Publish {
		status = "active"
		pubAt = &now
		pubBy = b.User.Name
	}

	var rev t29b6PlanRevision
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&plan).Error; err != nil {
			return err
		}
		if last.ID == 0 {
			// 为历史种子预案补齐基线 V1.0 归档记录
			baseStatus := "active"
			if in.Publish {
				baseStatus = "archived"
			}
			tx.Create(&t29b6PlanRevision{
				PlanID:    plan.ID,
				PlantID:   plan.PlantID,
				Version:   "V1.0",
				Status:    baseStatus,
				ChangeLog: "初始基线版本",
				Operator:  plan.Owner,
				Snapshot:  t29b6PlanSnapshot(plan),
			})
		} else if in.Publish {
			if err := tx.Model(&t29b6PlanRevision{}).Where("plan_id = ? AND status = ?", plan.ID, "active").Update("status", "archived").Error; err != nil {
				return err
			}
		}
		rev = t29b6PlanRevision{
			PlanID:      plan.ID,
			PlantID:     plan.PlantID,
			Version:     ver,
			Status:      status,
			ChangeLog:   strings.TrimSpace(in.ChangeLog),
			OperatorID:  b.User.ID,
			Operator:    b.User.Name,
			PublishedAt: pubAt,
			PublishedBy: pubBy,
			Snapshot:    t29b6PlanSnapshot(plan),
		}
		return tx.Create(&rev).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	if in.Publish {
		h.bizNotify(h.bizPlantOrgPath(plan.PlantID), b.User.ID, "system",
			fmt.Sprintf("应急预案修订生效下发：%s（%s）", plan.Name, ver),
			fmt.Sprintf("修订说明：%s", rev.ChangeLog),
			fmt.Sprintf("/biz/safety/plans?id=%d", plan.ID), b.User.Name)
	}
	resp.OK(c, gin.H{"plan": plan, "revision": rev})
}

func (h *H) t29b6PlanPublish(c *gin.Context) {
	b := bizGet(c)
	var plan WwEmergencyPlan
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan); plan.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急预案不存在或无权操作")
		return
	}
	now := time.Now()
	var rev t29b6PlanRevision
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		h.DB.Where("plan_id = ?", plan.ID).Order("id desc").Limit(1).Find(&rev)
		if err := tx.Model(&t29b6PlanRevision{}).Where("plan_id = ? AND status = ?", plan.ID, "active").Update("status", "archived").Error; err != nil {
			return err
		}
		if rev.ID == 0 {
			rev = t29b6PlanRevision{
				PlanID:      plan.ID,
				PlantID:     plan.PlantID,
				Version:     "V1.0",
				Status:      "active",
				ChangeLog:   "生效下发",
				OperatorID:  b.User.ID,
				Operator:    b.User.Name,
				PublishedAt: &now,
				PublishedBy: b.User.Name,
				Snapshot:    t29b6PlanSnapshot(plan),
			}
			return tx.Create(&rev).Error
		}
		return tx.Model(&t29b6PlanRevision{}).Where("id = ?", rev.ID).Updates(map[string]any{
			"status":       "active",
			"published_at": now,
			"published_by": b.User.Name,
		}).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.First(&rev, rev.ID)
	h.bizNotify(h.bizPlantOrgPath(plan.PlantID), b.User.ID, "system",
		fmt.Sprintf("应急预案已生效下发：%s（%s）", plan.Name, rev.Version),
		fmt.Sprintf("由 %s 正式下发执行。", b.User.Name),
		fmt.Sprintf("/biz/safety/plans?id=%d", plan.ID), b.User.Name)
	resp.OK(c, rev)
}

func (h *H) t29b6PlanRevisions(c *gin.Context) {
	b := bizGet(c)
	var plan WwEmergencyPlan
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&plan); plan.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急预案不存在或无权访问")
		return
	}
	var revs []t29b6PlanRevision
	h.DB.Where("plan_id = ?", plan.ID).Order("id desc").Find(&revs)
	if len(revs) == 0 {
		revs = []t29b6PlanRevision{{
			PlanID:      plan.ID,
			PlantID:     plan.PlantID,
			Version:     "V1.0",
			Status:      "active",
			ChangeLog:   "初始生效版本",
			Operator:    plan.Owner,
			PublishedAt: &plan.RevisedAt,
			PublishedBy: plan.Owner,
			Snapshot:    t29b6PlanSnapshot(plan),
		}}
	}
	resp.OK(c, gin.H{"plan": plan, "revisions": revs})
}

// ---------------------------------------------------------------- 应急演练计划、签到、过程记录与评分闭环

func t29b6HydrateDrillRecord(r *t29b6DrillRecord) {
	r.SignIns = []t29b6DrillSignInItem{}
	if strings.TrimSpace(r.SignInsJSON) != "" {
		_ = json.Unmarshal([]byte(r.SignInsJSON), &r.SignIns)
	}
	if strings.TrimSpace(r.ScoreDetailJSON) != "" {
		var sd t29b6DrillScoreDetail
		if json.Unmarshal([]byte(r.ScoreDetailJSON), &sd) == nil {
			r.ScoreDetail = &sd
		}
	}
}

func t29b6ParseDay(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		return time.ParseInLocation("2006-01-02", s[:10], bizLoc)
	}
	return time.Time{}, fmt.Errorf("invalid date")
}

type t29b6DrillInput struct {
	PlantID      uint   `json:"plantId"`
	PlanID       uint   `json:"planId"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Date         string `json:"date"`
	Participants int    `json:"participants"`
	Leader       string `json:"leader"`
	Location     string `json:"location"`
	ProcessLog   string `json:"processLog"`
}

func (h *H) t29b6DrillDetail(c *gin.Context) {
	b := bizGet(c)
	var d WwDrill
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&d); d.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "演练记录不存在或无权访问")
		return
	}
	var rec t29b6DrillRecord
	h.DB.Where("drill_id = ?", d.ID).Limit(1).Find(&rec)
	rec.DrillID = d.ID
	rec.PlantID = d.PlantID
	t29b6HydrateDrillRecord(&rec)
	var plan WwEmergencyPlan
	if d.PlanID > 0 {
		h.DB.Limit(1).Find(&plan, d.PlanID)
	}
	resp.OK(c, gin.H{
		"drill":     d,
		"record":    rec,
		"planName":  plan.Name,
		"plantName": h.plantNames([]uint{d.PlantID})[d.PlantID],
	})
}

func (h *H) t29b6DrillCreate(c *gin.Context) {
	b := bizGet(c)
	var in t29b6DrillInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "演练名称必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站制定演练计划")
		return
	}
	if in.PlanID > 0 {
		var p WwEmergencyPlan
		if h.DB.Where("id = ? AND plant_id IN ?", in.PlanID, b.sc.PlantIDs).Limit(1).Find(&p); p.ID == 0 {
			resp.Fail(c, 400, "所选应急预案不存在或无权关联")
			return
		}
	}
	if !t29b6InList(in.Kind, t29b6DrillKinds) {
		in.Kind = "实战演练"
	}
	dt, err := t29b6ParseDay(in.Date)
	if err != nil {
		resp.Fail(c, 400, "演练日期格式须为 YYYY-MM-DD")
		return
	}
	if in.Participants < 0 {
		resp.Fail(c, 400, "参演人数不能为负")
		return
	}
	drill := WwDrill{
		PlantID:      in.PlantID,
		PlanID:       in.PlanID,
		Name:         strings.TrimSpace(in.Name),
		Kind:         in.Kind,
		Date:         dt,
		Participants: in.Participants,
		Status:       "计划中",
	}
	leader := strings.TrimSpace(in.Leader)
	if leader == "" {
		leader = b.User.Name
	}
	rec := t29b6DrillRecord{
		PlantID:     in.PlantID,
		Leader:      leader,
		Location:    strings.TrimSpace(in.Location),
		SignInsJSON: "[]",
		ProcessLog:  strings.TrimSpace(in.ProcessLog),
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&drill).Error; err != nil {
			return err
		}
		rec.DrillID = drill.ID
		return tx.Create(&rec).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	t29b6HydrateDrillRecord(&rec)
	resp.OK(c, gin.H{"drill": drill, "record": rec})
}

func (h *H) t29b6DrillUpdate(c *gin.Context) {
	b := bizGet(c)
	var drill WwDrill
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&drill); drill.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "演练记录不存在或无权操作")
		return
	}
	var in t29b6DrillInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" {
		resp.Fail(c, 400, "演练名称必填")
		return
	}
	if in.PlanID > 0 {
		var p WwEmergencyPlan
		if h.DB.Where("id = ? AND plant_id IN ?", in.PlanID, b.sc.PlantIDs).Limit(1).Find(&p); p.ID == 0 {
			resp.Fail(c, 400, "所选应急预案不存在或无权关联")
			return
		}
	}
	if in.Date != "" {
		dt, err := t29b6ParseDay(in.Date)
		if err != nil {
			resp.Fail(c, 400, "演练日期格式须为 YYYY-MM-DD")
			return
		}
		drill.Date = dt
	}
	drill.PlanID = in.PlanID
	drill.Name = strings.TrimSpace(in.Name)
	if t29b6InList(in.Kind, t29b6DrillKinds) {
		drill.Kind = in.Kind
	}
	if in.Participants >= 0 {
		drill.Participants = in.Participants
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&drill).Error; err != nil {
			return err
		}
		var rec t29b6DrillRecord
		tx.Where("drill_id = ?", drill.ID).Limit(1).Find(&rec)
		if rec.ID == 0 {
			rec = t29b6DrillRecord{DrillID: drill.ID, PlantID: drill.PlantID, SignInsJSON: "[]"}
		}
		rec.Leader = strings.TrimSpace(in.Leader)
		rec.Location = strings.TrimSpace(in.Location)
		if in.ProcessLog != "" {
			rec.ProcessLog = strings.TrimSpace(in.ProcessLog)
		}
		return tx.Save(&rec).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, drill)
}

func (h *H) t29b6DrillDelete(c *gin.Context) {
	b := bizGet(c)
	var drill WwDrill
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&drill); drill.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "演练记录不存在或无权操作")
		return
	}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("drill_id = ?", drill.ID).Delete(&t29b6DrillRecord{}).Error; err != nil {
			return err
		}
		return tx.Delete(&drill).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": drill.ID})
}

// t29b6DrillCheckin 参演人员签到与过程记录
func (h *H) t29b6DrillCheckin(c *gin.Context) {
	b := bizGet(c)
	var drill WwDrill
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&drill); drill.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "演练记录不存在或无权操作")
		return
	}
	var in struct {
		SignIns    []t29b6DrillSignInItem `json:"signIns"`
		ProcessLog string                 `json:"processLog"`
		Leader     string                 `json:"leader"`
		Location   string                 `json:"location"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	nowStr := bizNow().Format("2006-01-02 15:04")
	clean := make([]t29b6DrillSignInItem, 0, len(in.SignIns))
	seen := map[string]bool{}
	for _, s := range in.SignIns {
		name := strings.TrimSpace(s.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if strings.TrimSpace(s.SignedAt) == "" {
			s.SignedAt = nowStr
		}
		s.Name = name
		s.Role = strings.TrimSpace(s.Role)
		s.Team = strings.TrimSpace(s.Team)
		clean = append(clean, s)
	}

	var rec t29b6DrillRecord
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("drill_id = ?", drill.ID).Limit(1).Find(&rec)
		if rec.ID == 0 {
			rec = t29b6DrillRecord{DrillID: drill.ID, PlantID: drill.PlantID}
		}
		rec.SignInsJSON = bizJSON(clean)
		rec.ProcessLog = strings.TrimSpace(in.ProcessLog)
		if strings.TrimSpace(in.Leader) != "" {
			rec.Leader = strings.TrimSpace(in.Leader)
		}
		if strings.TrimSpace(in.Location) != "" {
			rec.Location = strings.TrimSpace(in.Location)
		}
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		if len(clean) > 0 {
			return tx.Model(&WwDrill{}).Where("id = ?", drill.ID).Update("participants", len(clean)).Error
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	t29b6HydrateDrillRecord(&rec)
	h.DB.First(&drill, drill.ID)
	resp.OK(c, gin.H{"drill": drill, "record": rec})
}

// t29b6DrillEvaluate 演练评估与评分闭环（将演练状态置为「已完成」）
func (h *H) t29b6DrillEvaluate(c *gin.Context) {
	b := bizGet(c)
	var drill WwDrill
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&drill); drill.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "演练记录不存在或无权操作")
		return
	}
	var in struct {
		Score       *float64               `json:"score"`
		ScoreDetail *t29b6DrillScoreDetail `json:"scoreDetail"`
		Issues      string                 `json:"issues"`
		EvalSummary string                 `json:"evalSummary"`
		ProcessLog  string                 `json:"processLog"`
		SignIns     []t29b6DrillSignInItem `json:"signIns"`
	}
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, 400, "参数错误")
		return
	}
	var score float64
	if in.ScoreDetail != nil {
		d := in.ScoreDetail
		if d.ResponseTime < 0 || d.ResponseTime > 25 || d.Coordination < 0 || d.Coordination > 25 ||
			d.Equipment < 0 || d.Equipment > 25 || d.Disposal < 0 || d.Disposal > 25 {
			resp.Fail(c, 400, "分项评分每项须在 0~25 分之间")
			return
		}
		score = d.ResponseTime + d.Coordination + d.Equipment + d.Disposal
	}
	if in.Score != nil {
		if *in.Score < 0 || *in.Score > 100 {
			resp.Fail(c, 400, "演练总分须在 0~100 之间")
			return
		}
		score = *in.Score
	}
	if score <= 0 && in.Score == nil && in.ScoreDetail == nil {
		resp.Fail(c, 400, "请填写演练评分（0~100）")
		return
	}

	now := time.Now()
	nowStr := bizNow().Format("2006-01-02 15:04")
	var rec t29b6DrillRecord
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		tx.Where("drill_id = ?", drill.ID).Limit(1).Find(&rec)
		if rec.ID == 0 {
			rec = t29b6DrillRecord{DrillID: drill.ID, PlantID: drill.PlantID, SignInsJSON: "[]"}
		}
		if in.SignIns != nil {
			clean := make([]t29b6DrillSignInItem, 0, len(in.SignIns))
			for _, s := range in.SignIns {
				if strings.TrimSpace(s.Name) == "" {
					continue
				}
				if strings.TrimSpace(s.SignedAt) == "" {
					s.SignedAt = nowStr
				}
				s.Name = strings.TrimSpace(s.Name)
				clean = append(clean, s)
			}
			rec.SignInsJSON = bizJSON(clean)
			if len(clean) > 0 {
				drill.Participants = len(clean)
			}
		}
		if in.ScoreDetail != nil {
			rec.ScoreDetailJSON = bizJSON(in.ScoreDetail)
		}
		if strings.TrimSpace(in.ProcessLog) != "" {
			rec.ProcessLog = strings.TrimSpace(in.ProcessLog)
		}
		rec.EvalSummary = strings.TrimSpace(in.EvalSummary)
		rec.Evaluator = b.User.Name
		rec.EvaluatedAt = &now
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		drill.Score = round(score, 1)
		drill.Issues = strings.TrimSpace(in.Issues)
		drill.Status = "已完成"
		return tx.Save(&drill).Error
	})
	if err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	t29b6HydrateDrillRecord(&rec)
	if drill.Issues != "" || drill.Score < 75 {
		h.bizNotify(h.bizPlantOrgPath(drill.PlantID), b.User.ID, "system",
			fmt.Sprintf("应急演练评估完成：%s（%.1f 分）", drill.Name, drill.Score),
			fmt.Sprintf("评估发现问题：%s", drill.Issues),
			"/biz/safety/plans", b.User.Name)
	}
	resp.OK(c, gin.H{"drill": drill, "record": rec})
}

// ---------------------------------------------------------------- 跨厂站应急物资调拨单

func (h *H) t29b6AllPlantNames() map[uint]string {
	var ps []model.Plant
	h.DB.Select("id, name, short_name").Find(&ps)
	m := make(map[uint]string, len(ps))
	for _, p := range ps {
		if p.ShortName != "" {
			m[p.ID] = p.ShortName
		} else {
			m[p.ID] = p.Name
		}
	}
	return m
}

func (h *H) t29b6FillTransfer(tr *t29b6MaterialTransfer, names map[uint]string, b *bizCtx) {
	tr.FromPlantName = names[tr.FromPlantID]
	tr.ToPlantName = names[tr.ToPlantID]
	tr.StatusName = t29b6TransferStatusName[tr.Status]
	canEdit := b.can("material.transfer.edit")
	tr.CanDispatch = canEdit && tr.Status == "pending_out" && bizHasPlant(b.sc, tr.FromPlantID)
	tr.CanReceive = canEdit && tr.Status == "in_transit" && bizHasPlant(b.sc, tr.ToPlantID)
	tr.CanCancel = canEdit && (tr.Status == "pending_out" || tr.Status == "in_transit") &&
		(bizHasPlant(b.sc, tr.FromPlantID) || b.admin() || b.Root.Type == "group")
}

// t29b6TransferList GET /api/biz/material/transfers?status=&plantId=&kw=
func (h *H) t29b6TransferList(c *gin.Context) {
	b := bizGet(c)
	ids := b.sc.PlantIDs
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []t29b6MaterialTransfer{}, "stats": gin.H{}, "targetPlants": []gin.H{}})
		return
	}
	q := h.DB.Model(&t29b6MaterialTransfer{}).Where("from_plant_id IN ? OR to_plant_id IN ?", ids, ids)
	if pid := strings.TrimSpace(c.Query("plantId")); pid != "" {
		q = q.Where("from_plant_id = ? OR to_plant_id = ?", pid, pid)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(code LIKE ? OR material_name LIKE ? OR reason LIKE ?)", lk, lk, lk)
	}

	var allRows []t29b6MaterialTransfer
	q.Order("created_at desc, id desc").Find(&allRows)
	names := h.t29b6AllPlantNames()

	stats := map[string]int{"total": len(allRows), "pending_out": 0, "in_transit": 0, "received": 0, "cancelled": 0, "todoReceive": 0}
	statusFilter := strings.TrimSpace(c.Query("status"))
	list := make([]t29b6MaterialTransfer, 0, len(allRows))
	for i := range allRows {
		h.t29b6FillTransfer(&allRows[i], names, b)
		stats[allRows[i].Status]++
		if allRows[i].CanReceive {
			stats["todoReceive"]++
		}
		if statusFilter != "" && allRows[i].Status != statusFilter {
			continue
		}
		list = append(list, allRows[i])
	}

	var plants []model.Plant
	h.DB.Select("id, name, short_name").Order("id").Find(&plants)
	targetPlants := make([]gin.H, 0, len(plants))
	for _, p := range plants {
		n := p.ShortName
		if n == "" {
			n = p.Name
		}
		targetPlants = append(targetPlants, gin.H{"id": p.ID, "name": n, "fullName": p.Name})
	}
	resp.OK(c, gin.H{"list": list, "stats": stats, "targetPlants": targetPlants})
}

func (h *H) t29b6TransferDetail(c *gin.Context) {
	b := bizGet(c)
	var tr t29b6MaterialTransfer
	h.DB.Where("id = ? AND (from_plant_id IN ? OR to_plant_id IN ?)", c.Param("id"), b.sc.PlantIDs, b.sc.PlantIDs).Limit(1).Find(&tr)
	if tr.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "调拨单不存在或无权访问")
		return
	}
	h.t29b6FillTransfer(&tr, h.t29b6AllPlantNames(), b)
	resp.OK(c, tr)
}

func (h *H) t29b6TransferCreate(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		FromMaterialID uint    `json:"fromMaterialId"`
		ToPlantID      uint    `json:"toPlantId"`
		Qty            float64 `json:"qty"`
		Reason         string  `json:"reason"`
		AutoDispatch   bool    `json:"autoDispatch"`
	}
	if c.ShouldBindJSON(&in) != nil || in.FromMaterialID == 0 || in.ToPlantID == 0 || in.Qty <= 0 {
		resp.Fail(c, 400, "请选择调出物资、目标厂站并填写大于 0 的调拨数量")
		return
	}
	if strings.TrimSpace(in.Reason) == "" {
		resp.Fail(c, 400, "请填写应急调拨事由")
		return
	}
	var fromMat BizMaterial
	h.DB.Where("id = ? AND plant_id IN ?", in.FromMaterialID, b.sc.PlantIDs).Limit(1).Find(&fromMat)
	if fromMat.ID == 0 {
		resp.Fail(c, 404, "调出物资不存在或无权操作")
		return
	}
	if fromMat.PlantID == in.ToPlantID {
		resp.Fail(c, 400, "调入厂站不能与调出厂站相同")
		return
	}
	var toPlant model.Plant
	if h.DB.Select("id, name, short_name").Limit(1).Find(&toPlant, in.ToPlantID); toPlant.ID == 0 {
		resp.Fail(c, 400, "目标厂站不存在")
		return
	}
	if fromMat.Stock < in.Qty {
		resp.Fail(c, 400, fmt.Sprintf("「%s」当前库存 %.2f %s，不足调拨数量 %.2f %s", fromMat.Name, fromMat.Stock, fromMat.Unit, in.Qty, fromMat.Unit))
		return
	}

	names := h.t29b6AllPlantNames()
	tr := t29b6MaterialTransfer{
		Code:           t29b6GenCode("DB"),
		FromPlantID:    fromMat.PlantID,
		ToPlantID:      in.ToPlantID,
		FromMaterialID: fromMat.ID,
		MaterialCode:   fromMat.Code,
		MaterialName:   fromMat.Name,
		Spec:           fromMat.Spec,
		Unit:           fromMat.Unit,
		Category:       fromMat.Category,
		Qty:            in.Qty,
		Price:          fromMat.Price,
		Reason:         strings.TrimSpace(in.Reason),
		Status:         "pending_out",
		CreatorID:      b.User.ID,
		Creator:        b.User.Name,
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&tr).Error; err != nil {
			return err
		}
		if !in.AutoDispatch {
			return nil
		}
		purpose := fmt.Sprintf("跨厂站调拨出库（%s → %s）：%s", tr.Code, names[tr.ToPlantID], tr.Reason)
		txn, err := bizTxnApply(tx, fromMat, "out", tr.Qty, tr.Price, purpose, 0, b)
		if err != nil {
			return err
		}
		now := time.Now()
		return tx.Model(&t29b6MaterialTransfer{}).Where("id = ?", tr.ID).Updates(map[string]any{
			"status":          "in_transit",
			"dispatch_by":     b.User.Name,
			"dispatch_at":     now,
			"dispatch_txn_id": txn.ID,
			"dispatch_remark": "建单同步调出出库",
		}).Error
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	h.DB.First(&tr, tr.ID)
	h.t29b6FillTransfer(&tr, names, b)
	if tr.Status == "in_transit" {
		h.bizNotify(h.bizPlantOrgPath(tr.ToPlantID), b.User.ID, "system",
			fmt.Sprintf("跨厂站应急物资在途待收：%s %g%s", tr.MaterialName, tr.Qty, tr.Unit),
			fmt.Sprintf("由 %s 调出（单号 %s），请及时确认收货入库。", names[tr.FromPlantID], tr.Code),
			"/biz/material/stock", b.User.Name)
	}
	resp.OK(c, tr)
}

func (h *H) t29b6TransferDispatch(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Remark string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&in)

	var tr t29b6MaterialTransfer
	if h.DB.Limit(1).Find(&tr, c.Param("id")); tr.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "调拨单不存在")
		return
	}
	if !bizHasPlant(b.sc, tr.FromPlantID) {
		resp.Fail(c, 403, "仅调出厂站或上级权限可确认调出")
		return
	}
	if tr.Status != "pending_out" {
		resp.Fail(c, 400, fmt.Sprintf("当前状态「%s」不可执行调出", t29b6TransferStatusName[tr.Status]))
		return
	}
	names := h.t29b6AllPlantNames()
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur t29b6MaterialTransfer
		if err := tx.Where("id = ? AND status = ?", tr.ID, "pending_out").First(&cur).Error; err != nil {
			return fmt.Errorf("调拨单状态已变更，请刷新重试")
		}
		var fromMat BizMaterial
		if err := tx.Where("id = ?", cur.FromMaterialID).First(&fromMat).Error; err != nil {
			return fmt.Errorf("调出物资档案不存在")
		}
		purpose := fmt.Sprintf("跨厂站调拨出库（%s → %s）：%s", cur.Code, names[cur.ToPlantID], cur.Reason)
		txn, err := bizTxnApply(tx, fromMat, "out", cur.Qty, cur.Price, purpose, 0, b)
		if err != nil {
			return err
		}
		now := time.Now()
		res := tx.Model(&t29b6MaterialTransfer{}).Where("id = ? AND status = ?", cur.ID, "pending_out").Updates(map[string]any{
			"status":          "in_transit",
			"dispatch_by":     b.User.Name,
			"dispatch_at":     now,
			"dispatch_txn_id": txn.ID,
			"dispatch_remark": strings.TrimSpace(in.Remark),
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("调拨单已被并发处理")
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	h.DB.First(&tr, tr.ID)
	h.t29b6FillTransfer(&tr, names, b)
	h.bizNotify(h.bizPlantOrgPath(tr.ToPlantID), b.User.ID, "system",
		fmt.Sprintf("跨厂站应急物资在途待收：%s %g%s", tr.MaterialName, tr.Qty, tr.Unit),
		fmt.Sprintf("由 %s 调出（单号 %s），请调入厂站确认收货入库。", names[tr.FromPlantID], tr.Code),
		"/biz/material/stock", b.User.Name)
	resp.OK(c, tr)
}

func (h *H) t29b6TransferReceive(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		ToMaterialID uint   `json:"toMaterialId"`
		Remark       string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&in)

	var tr t29b6MaterialTransfer
	if h.DB.Limit(1).Find(&tr, c.Param("id")); tr.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "调拨单不存在")
		return
	}
	if !bizHasPlant(b.sc, tr.ToPlantID) {
		resp.Fail(c, 403, "仅调入厂站或上级权限可确认收货入库")
		return
	}
	if tr.Status != "in_transit" {
		resp.Fail(c, 400, fmt.Sprintf("当前状态「%s」不可确认收货", t29b6TransferStatusName[tr.Status]))
		return
	}
	names := h.t29b6AllPlantNames()
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur t29b6MaterialTransfer
		if err := tx.Where("id = ? AND status = ?", tr.ID, "in_transit").First(&cur).Error; err != nil {
			return fmt.Errorf("调拨单状态已变更，请刷新重试")
		}
		var toMat BizMaterial
		if in.ToMaterialID > 0 {
			tx.Where("id = ? AND plant_id = ?", in.ToMaterialID, cur.ToPlantID).Limit(1).Find(&toMat)
		}
		if toMat.ID == 0 && cur.MaterialCode != "" {
			tx.Where("plant_id = ? AND code = ?", cur.ToPlantID, cur.MaterialCode).Limit(1).Find(&toMat)
		}
		if toMat.ID == 0 {
			tx.Where("plant_id = ? AND name = ?", cur.ToPlantID, cur.MaterialName).Limit(1).Find(&toMat)
		}
		if toMat.ID == 0 {
			var srcMat BizMaterial
			tx.Limit(1).Find(&srcMat, cur.FromMaterialID)
			code := cur.MaterialCode
			if code == "" {
				code = "M" + bizNow().Format("0102150405")
			}
			toMat = BizMaterial{
				PlantID:   cur.ToPlantID,
				Code:      code,
				Name:      cur.MaterialName,
				Spec:      cur.Spec,
				Unit:      cur.Unit,
				Category:  cur.Category,
				Stock:     0,
				SafeStock: srcMat.SafeStock,
				Price:     cur.Price,
				Location:  "应急物资区",
				Remark:    "跨厂站调拨自动建档",
			}
			if err := tx.Create(&toMat).Error; err != nil {
				return err
			}
		}
		purpose := fmt.Sprintf("跨厂站调拨入库（%s ← %s）：%s", cur.Code, names[cur.FromPlantID], cur.Reason)
		txn, err := bizTxnApply(tx, toMat, "in", cur.Qty, cur.Price, purpose, 0, b)
		if err != nil {
			return err
		}
		now := time.Now()
		res := tx.Model(&t29b6MaterialTransfer{}).Where("id = ? AND status = ?", cur.ID, "in_transit").Updates(map[string]any{
			"status":         "received",
			"to_material_id": toMat.ID,
			"receive_by":     b.User.Name,
			"receive_at":     now,
			"receive_txn_id": txn.ID,
			"receive_remark": strings.TrimSpace(in.Remark),
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("调拨单已被并发处理")
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	h.DB.First(&tr, tr.ID)
	h.t29b6FillTransfer(&tr, names, b)
	h.bizNotify(h.bizPlantOrgPath(tr.FromPlantID), b.User.ID, "system",
		fmt.Sprintf("跨厂站调拨已收货入库：%s（%s）", tr.Code, tr.MaterialName),
		fmt.Sprintf("%s 已确认收货 %g %s 并完成入库。", names[tr.ToPlantID], tr.Qty, tr.Unit),
		"/biz/material/stock", b.User.Name)
	resp.OK(c, tr)
}

func (h *H) t29b6TransferCancel(c *gin.Context) {
	b := bizGet(c)
	var in struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&in)

	var tr t29b6MaterialTransfer
	if h.DB.Limit(1).Find(&tr, c.Param("id")); tr.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "调拨单不存在")
		return
	}
	if !bizHasPlant(b.sc, tr.FromPlantID) && !b.admin() && b.Root.Type != "group" {
		resp.Fail(c, 403, "无权取消该调拨单")
		return
	}
	if tr.Status != "pending_out" && tr.Status != "in_transit" {
		resp.Fail(c, 400, fmt.Sprintf("当前状态「%s」不可取消", t29b6TransferStatusName[tr.Status]))
		return
	}
	names := h.t29b6AllPlantNames()
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var cur t29b6MaterialTransfer
		if err := tx.Where("id = ? AND status IN ?", tr.ID, []string{"pending_out", "in_transit"}).First(&cur).Error; err != nil {
			return fmt.Errorf("调拨单状态已变更")
		}
		if cur.Status == "in_transit" {
			var fromMat BizMaterial
			if err := tx.Where("id = ?", cur.FromMaterialID).First(&fromMat).Error; err != nil {
				return fmt.Errorf("调出物资不存在，无法退库")
			}
			purpose := fmt.Sprintf("调拨取消退库（%s）：%s", cur.Code, strings.TrimSpace(in.Reason))
			if _, err := bizTxnApply(tx, fromMat, "in", cur.Qty, cur.Price, purpose, 0, b); err != nil {
				return err
			}
		}
		res := tx.Model(&t29b6MaterialTransfer{}).Where("id = ? AND status = ?", cur.ID, cur.Status).Updates(map[string]any{
			"status":        "cancelled",
			"cancel_reason": strings.TrimSpace(in.Reason),
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("调拨单已被并发处理")
		}
		return nil
	})
	if err != nil {
		resp.Fail(c, 400, err.Error())
		return
	}
	h.DB.First(&tr, tr.ID)
	h.t29b6FillTransfer(&tr, names, b)
	resp.OK(c, tr)
}

// ---------------------------------------------------------------- 应急救援队伍与值守力量管理

func t29b6HydrateTeam(t *t29b6EmergencyTeam, names map[uint]string) {
	t.PlantName = names[t.PlantID]
	t.Members = []t29b6TeamMember{}
	if strings.TrimSpace(t.MembersJSON) != "" {
		_ = json.Unmarshal([]byte(t.MembersJSON), &t.Members)
	}
	t.Equipment = []t29b6TeamEquip{}
	if strings.TrimSpace(t.EquipmentJSON) != "" {
		_ = json.Unmarshal([]byte(t.EquipmentJSON), &t.Equipment)
	}
	t.MemberCount = len(t.Members)
	t.EquipCount = len(t.Equipment)
}

type t29b6TeamInput struct {
	PlantID         uint              `json:"plantId"`
	Code            string            `json:"code"`
	Name            string            `json:"name"`
	Specialty       string            `json:"specialty"`
	Leader          string            `json:"leader"`
	LeaderPhone     string            `json:"leaderPhone"`
	DutyPhone       string            `json:"dutyPhone"`
	DutyStatus      string            `json:"dutyStatus"`
	ShiftWindow     string            `json:"shiftWindow"`
	BaseLocation    string            `json:"baseLocation"`
	AssemblyMinutes int               `json:"assemblyMinutes"`
	Members         []t29b6TeamMember `json:"members"`
	Equipment       []t29b6TeamEquip  `json:"equipment"`
	Remark          string            `json:"remark"`
}

// t29b6TeamList GET /api/biz/assess/emergency-teams?plantId=&specialty=&dutyStatus=&kw=
func (h *H) t29b6TeamList(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	q := h.DB.Model(&t29b6EmergencyTeam{}).Where("plant_id IN ?", ids)
	if sp := strings.TrimSpace(c.Query("specialty")); sp != "" {
		q = q.Where("specialty = ?", sp)
	}
	if ds := strings.TrimSpace(c.Query("dutyStatus")); ds != "" {
		q = q.Where("duty_status = ?", ds)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(code LIKE ? OR name LIKE ? OR leader LIKE ? OR leader_phone LIKE ? OR duty_phone LIKE ? OR base_location LIKE ?)", lk, lk, lk, lk, lk, lk)
	}
	var rows []t29b6EmergencyTeam
	q.Order("plant_id, id").Find(&rows)
	names := h.plantNames(ids)
	stats := map[string]int{"total": len(rows), "onDuty": 0, "standby": 0, "dispatched": 0, "members": 0, "equips": 0}
	for i := range rows {
		t29b6HydrateTeam(&rows[i], names)
		switch rows[i].DutyStatus {
		case "值守中":
			stats["onDuty"]++
		case "待命":
			stats["standby"]++
		case "出动中":
			stats["dispatched"]++
		}
		stats["members"] += rows[i].MemberCount
		stats["equips"] += rows[i].EquipCount
	}
	resp.OK(c, gin.H{
		"list":        rows,
		"stats":       stats,
		"specialties": t29b6TeamSpecialties,
		"statuses":    t29b6TeamStatuses,
	})
}

func (h *H) t29b6TeamStaffOptions(c *gin.Context) {
	ids, ok := eqScope(c)
	if !ok {
		return
	}
	var rows []WwStaff
	h.DB.Where("plant_id IN ?", ids).Order("plant_id, post, id").Find(&rows)
	resp.OK(c, rows)
}

func (h *H) t29b6TeamDetail(c *gin.Context) {
	b := bizGet(c)
	var team t29b6EmergencyTeam
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&team); team.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急队伍不存在或无权访问")
		return
	}
	t29b6HydrateTeam(&team, h.plantNames([]uint{team.PlantID}))
	resp.OK(c, team)
}

func t29b6ApplyTeamInput(team *t29b6EmergencyTeam, in t29b6TeamInput) {
	team.Name = strings.TrimSpace(in.Name)
	if t29b6InList(in.Specialty, t29b6TeamSpecialties) {
		team.Specialty = in.Specialty
	} else if team.Specialty == "" {
		team.Specialty = "综合抢险"
	}
	team.Leader = strings.TrimSpace(in.Leader)
	team.LeaderPhone = strings.TrimSpace(in.LeaderPhone)
	team.DutyPhone = strings.TrimSpace(in.DutyPhone)
	if t29b6InList(in.DutyStatus, t29b6TeamStatuses) {
		team.DutyStatus = in.DutyStatus
	} else if team.DutyStatus == "" {
		team.DutyStatus = "待命"
	}
	team.ShiftWindow = strings.TrimSpace(in.ShiftWindow)
	team.BaseLocation = strings.TrimSpace(in.BaseLocation)
	if in.AssemblyMinutes > 0 {
		team.AssemblyMinutes = in.AssemblyMinutes
	} else if team.AssemblyMinutes <= 0 {
		team.AssemblyMinutes = 20
	}
	members := make([]t29b6TeamMember, 0, len(in.Members))
	for _, m := range in.Members {
		if strings.TrimSpace(m.Name) == "" {
			continue
		}
		m.Name = strings.TrimSpace(m.Name)
		m.Role = strings.TrimSpace(m.Role)
		m.Post = strings.TrimSpace(m.Post)
		m.Phone = strings.TrimSpace(m.Phone)
		m.Cert = strings.TrimSpace(m.Cert)
		m.DutyRole = strings.TrimSpace(m.DutyRole)
		members = append(members, m)
	}
	equips := make([]t29b6TeamEquip, 0, len(in.Equipment))
	for _, e := range in.Equipment {
		if strings.TrimSpace(e.Name) == "" {
			continue
		}
		e.Name = strings.TrimSpace(e.Name)
		e.Spec = strings.TrimSpace(e.Spec)
		e.Unit = strings.TrimSpace(e.Unit)
		if e.Qty <= 0 {
			e.Qty = 1
		}
		if e.Status == "" {
			e.Status = "完好"
		}
		equips = append(equips, e)
	}
	team.MembersJSON = bizJSON(members)
	team.EquipmentJSON = bizJSON(equips)
	team.Remark = strings.TrimSpace(in.Remark)
}

func (h *H) t29b6TeamCreate(c *gin.Context) {
	b := bizGet(c)
	var in t29b6TeamInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Leader) == "" {
		resp.Fail(c, 400, "队伍名称与队长必填")
		return
	}
	if !bizHasPlant(b.sc, in.PlantID) {
		resp.Fail(c, 403, "无权在该厂站新增应急队伍")
		return
	}
	if in.AssemblyMinutes < 0 || in.AssemblyMinutes > 240 {
		resp.Fail(c, 400, "集结响应时间须在 1~240 分钟内")
		return
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = t29b6GenCode("ET")
	}
	team := t29b6EmergencyTeam{PlantID: in.PlantID, Code: code}
	t29b6ApplyTeamInput(&team, in)
	if err := h.DB.Create(&team).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	t29b6HydrateTeam(&team, h.plantNames([]uint{team.PlantID}))
	resp.OK(c, team)
}

func (h *H) t29b6TeamUpdate(c *gin.Context) {
	b := bizGet(c)
	var team t29b6EmergencyTeam
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&team); team.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急队伍不存在或无权操作")
		return
	}
	var in t29b6TeamInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Leader) == "" {
		resp.Fail(c, 400, "队伍名称与队长必填")
		return
	}
	if in.AssemblyMinutes < 0 || in.AssemblyMinutes > 240 {
		resp.Fail(c, 400, "集结响应时间须在 1~240 分钟内")
		return
	}
	if strings.TrimSpace(in.Code) != "" {
		team.Code = strings.TrimSpace(in.Code)
	}
	t29b6ApplyTeamInput(&team, in)
	if err := h.DB.Save(&team).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	t29b6HydrateTeam(&team, h.plantNames([]uint{team.PlantID}))
	resp.OK(c, team)
}

func (h *H) t29b6TeamDelete(c *gin.Context) {
	b := bizGet(c)
	var team t29b6EmergencyTeam
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&team); team.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急队伍不存在或无权操作")
		return
	}
	if err := h.DB.Delete(&team).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	resp.OK(c, gin.H{"deleted": team.ID})
}

func (h *H) t29b6TeamDuty(c *gin.Context) {
	b := bizGet(c)
	var team t29b6EmergencyTeam
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), b.sc.PlantIDs).Limit(1).Find(&team); team.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "应急队伍不存在或无权操作")
		return
	}
	var in struct {
		DutyStatus  string `json:"dutyStatus"`
		ShiftWindow string `json:"shiftWindow"`
		Remark      string `json:"remark"`
	}
	if c.ShouldBindJSON(&in) != nil || !t29b6InList(in.DutyStatus, t29b6TeamStatuses) {
		resp.Fail(c, 400, "无效的值守状态")
		return
	}
	upd := map[string]any{"duty_status": in.DutyStatus}
	if strings.TrimSpace(in.ShiftWindow) != "" {
		upd["shift_window"] = strings.TrimSpace(in.ShiftWindow)
	}
	if strings.TrimSpace(in.Remark) != "" {
		upd["remark"] = strings.TrimSpace(in.Remark)
	}
	if err := h.DB.Model(&t29b6EmergencyTeam{}).Where("id = ?", team.ID).Updates(upd).Error; err != nil {
		resp.Fail(c, 500, err.Error())
		return
	}
	h.DB.First(&team, team.ID)
	t29b6HydrateTeam(&team, h.plantNames([]uint{team.PlantID}))
	if team.DutyStatus == "出动中" {
		h.bizNotify(h.bizPlantOrgPath(team.PlantID), b.User.ID, "system",
			fmt.Sprintf("应急救援队伍已拉动出动：%s", team.Name),
			fmt.Sprintf("队长 %s（%s），集结地点 %s。", team.Leader, team.LeaderPhone, team.BaseLocation),
			"/biz/assess/shifts?tab=teams", b.User.Name)
	}
	resp.OK(c, team)
}
