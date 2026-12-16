package handler

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ============================================================================
// T22-3 业务系统 · 运行填报（/api/biz/report/...）：农污抽检登记、农污站故障登记与响应/修复
//
// 来源：驾驶舱 排水 › 农村污水（抽检、故障记录只读展示）。表沿用 dr_rural_samples / dr_rural_faults。
// 人工登记的抽检来源标为 lab；抽检合格按 COD≤60、氨氮≤8、总磷≤1.5（mg/L）计算；故障运维单位按 drVendorOf(镇街)。
// 数据一律按 mw.Get(c).PlantIDs 过滤（站点 plant_id 即运维归属厂）。原 /api/drainage/rural/* 保留不动。
// ============================================================================

var (
	bizRuralAgencies = []string{"区环境监测站", "第三方检测（演示）"}
	bizFaultKinds    = []string{"提升泵故障", "风机故障", "电控故障", "通讯中断", "出水超标"}
)

const bizRuralCOD, bizRuralNH3, bizRuralTP = 60.0, 8.0, 1.5

func bizRuralPass(cod, nh3, tp float64) bool {
	return cod <= bizRuralCOD && nh3 <= bizRuralNH3 && tp <= bizRuralTP
}

func (h *H) bizRegReportT223(g *gin.RouterGroup) {
	rural, fault := bizNeed("report.rural.edit"), bizNeed("report.fault.edit")
	bizR(g, "GET", "/rural/meta", "农污填报基础数据", h.bizRuralMeta)
	bizR(g, "GET", "/rural/stations", "农污站点清单", h.bizRuralStations)
	bizR(g, "GET", "/rural/samples", "农污抽检记录", h.bizRuralSamples)
	bizR(g, "POST", "/rural/samples", "农污抽检登记", rural, h.bizRuralSampleCreate)
	bizR(g, "GET", "/faults", "故障登记列表", h.bizFaultList)
	bizR(g, "POST", "/faults", "故障登记", fault, h.bizFaultCreate)
	bizR(g, "POST", "/faults/:id/respond", "故障响应", fault, h.bizFaultRespond)
	bizR(g, "POST", "/faults/:id/fix", "故障修复", fault, h.bizFaultFix)
}

// bizParseTS 支持 2006-01-02T15:04 / 2006-01-02 15:04 / 2006-01-02T15:04:05 / 2006-01-02（本地时区）
func bizParseTS(s string) (time.Time, bool) {
	for _, f := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, strings.TrimSpace(s), time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// bizTimeArg 登记时间：空 = 现在；不得晚于现在 5 分钟、不得早于一年前
func bizTimeArg(s string) (time.Time, string) {
	now := time.Now()
	if strings.TrimSpace(s) == "" {
		return now, ""
	}
	t, ok := bizParseTS(s)
	if !ok {
		return t, "时间格式错误"
	}
	if t.After(now.Add(5 * time.Minute)) {
		return t, "时间不能晚于现在"
	}
	if t.Before(now.AddDate(-1, 0, 0)) {
		return t, "只能补登一年内的记录"
	}
	return t, ""
}

// bizDateRange ?from=YYYY-MM-DD&to=YYYY-MM-DD（含当天）
func bizDateRange(c *gin.Context, q *gorm.DB, col string) *gorm.DB {
	if t, err := time.ParseInLocation("2006-01-02", c.Query("from"), time.Local); err == nil {
		q = q.Where(col+" >= ?", t)
	}
	if t, err := time.ParseInLocation("2006-01-02", c.Query("to"), time.Local); err == nil {
		q = q.Where(col+" < ?", t.AddDate(0, 0, 1))
	}
	return q
}

func (h *H) bizStationGet(c *gin.Context, id uint) (model.RuralStation, bool) {
	var st model.RuralStation
	if id == 0 {
		return st, false
	}
	h.DB.Where("id = ? AND plant_id IN ?", id, mw.Get(c).PlantIDs).Limit(1).Find(&st)
	return st, st.ID != 0
}

func (h *H) bizStationMap(ids []uint) map[uint]model.RuralStation {
	out := map[uint]model.RuralStation{}
	if len(ids) == 0 {
		return out
	}
	var list []model.RuralStation
	h.DB.Where("id IN ?", ids).Find(&list)
	for _, s := range list {
		out[s.ID] = s
	}
	return out
}

type bizStationRef struct {
	StationCode string `json:"stationCode"`
	StationName string `json:"stationName"`
	Town        string `json:"town"`
	PlantName   string `json:"plantName"`
}

func bizStRef(st model.RuralStation, names map[uint]string) bizStationRef {
	return bizStationRef{st.Code, st.Name, st.Town, names[st.PlantID]}
}

func (h *H) bizRuralMeta(c *gin.Context) {
	resp.OK(c, gin.H{"agencies": bizRuralAgencies, "kinds": bizFaultKinds, "vendors": drVendors,
		"limits": gin.H{"cod": bizRuralCOD, "nh3": bizRuralNH3, "tp": bizRuralTP}})
}

// bizRuralStations 站点下拉：?plantId &kw（编号/名称/镇街）
func (h *H) bizRuralStations(c *gin.Context) {
	q, ok := bizPlantScope(c, h.DB.Model(&model.RuralStation{}))
	if !ok {
		return
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		q = q.Where("(code LIKE ? OR name LIKE ? OR town LIKE ?)", bizLike(kw), bizLike(kw), bizLike(kw))
	}
	var list []model.RuralStation
	q.Order("town, code").Limit(1000).Find(&list)
	names := h.plantNames(mw.Get(c).PlantIDs)
	out := make([]gin.H, 0, len(list))
	for _, s := range list {
		out = append(out, gin.H{"id": s.ID, "code": s.Code, "name": s.Name, "town": s.Town, "plantId": s.PlantID, "plantName": names[s.PlantID],
			"status": s.Status, "vendor": drVendorOf(s.Town)})
	}
	resp.OK(c, out)
}

// ---------------------------------------------------------------- 抽检

type bizSampleRow struct {
	DrRuralSample
	bizStationRef
}

// bizRuralSamples ?stationId &plantId &pass=1|0 &agency &from &to &page &size；passN 为筛选范围内（不含 pass 条件）合格数
func (h *H) bizRuralSamples(c *gin.Context) {
	q, ok := bizPlantScope(c, h.DB.Model(&DrRuralSample{}))
	if !ok {
		return
	}
	if v := c.Query("stationId"); v != "" {
		q = q.Where("station_id = ?", v)
	}
	if v := c.Query("agency"); v != "" {
		q = q.Where("agency = ?", v)
	}
	q = bizDateRange(c, q, "sampled_at").Session(&gorm.Session{})
	var all, passN int64
	q.Count(&all)
	q.Where("pass = ?", true).Count(&passN)
	switch c.Query("pass") {
	case "1":
		q = q.Where("pass = ?", true)
	case "0":
		q = q.Where("pass = ?", false)
	}
	q = q.Session(&gorm.Session{})
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []DrRuralSample
	q.Order("sampled_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	sids := make([]uint, 0, len(list))
	for _, x := range list {
		sids = append(sids, x.StationID)
	}
	sm, names := h.bizStationMap(sids), h.plantNames(mw.Get(c).PlantIDs)
	out := make([]bizSampleRow, 0, len(list))
	for _, x := range list {
		out = append(out, bizSampleRow{x, bizStRef(sm[x.StationID], names)})
	}
	resp.OK(c, gin.H{"list": out, "total": total, "all": all, "passN": passN})
}

func bizR1(v float64) float64 { return math.Round(v*100) / 100 }

// bizRuralSampleCreate {stationId, sampledAt, cod, nh3, tp, agency}：合格判定后端计算
func (h *H) bizRuralSampleCreate(c *gin.Context) {
	var in struct {
		StationID uint    `json:"stationId"`
		SampledAt string  `json:"sampledAt"`
		COD       float64 `json:"cod"`
		NH3       float64 `json:"nh3"`
		TP        float64 `json:"tp"`
		Agency    string  `json:"agency"`
	}
	if c.ShouldBindJSON(&in) != nil || !bizIn(in.Agency, bizRuralAgencies) ||
		in.COD < 0 || in.COD > 2000 || in.NH3 < 0 || in.NH3 > 300 || in.TP < 0 || in.TP > 50 {
		resp.Fail(c, http.StatusBadRequest, "参数错误（COD 0–2000、氨氮 0–300、总磷 0–50 mg/L）")
		return
	}
	st, ok := h.bizStationGet(c, in.StationID)
	if !ok {
		resp.Fail(c, http.StatusForbidden, "站点不存在或不在权限范围内")
		return
	}
	t, msg := bizTimeArg(in.SampledAt)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, "抽检"+msg)
		return
	}
	x := DrRuralSample{PlantID: st.PlantID, StationID: st.ID, SampledAt: t, Source: "lab", COD: bizR1(in.COD), NH3: bizR1(in.NH3), TP: bizR1(in.TP), Agency: in.Agency}
	x.Pass = bizRuralPass(x.COD, x.NH3, x.TP)
	if err := h.DB.Create(&x).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, bizSampleRow{x, bizStRef(st, h.plantNames(mw.Get(c).PlantIDs))})
}

// ---------------------------------------------------------------- 故障

type bizFaultRow struct {
	DrRuralFault
	bizStationRef
	State string   `json:"state"` // open 待响应 | responded 处理中 | fixed 已修复
	RespH *float64 `json:"respH"` // 响应用时（小时）
	FixH  *float64 `json:"fixH"`  // 修复用时（小时，自登记起）
}

func bizHours(a time.Time, b *time.Time) *float64 {
	if b == nil {
		return nil
	}
	v := math.Round(b.Sub(a).Hours()*10) / 10
	return &v
}

func bizFaultOf(f DrRuralFault, ref bizStationRef) bizFaultRow {
	st := "open"
	if f.FixedAt != nil {
		st = "fixed"
	} else if f.RespondedAt != nil {
		st = "responded"
	}
	return bizFaultRow{f, ref, st, bizHours(f.ReportedAt, f.RespondedAt), bizHours(f.ReportedAt, f.FixedAt)}
}

var bizFaultStateSQL = map[string]string{
	"open":      "responded_at IS NULL AND fixed_at IS NULL",
	"responded": "responded_at IS NOT NULL AND fixed_at IS NULL",
	"fixed":     "fixed_at IS NOT NULL",
	"active":    "fixed_at IS NULL",
}

// bizFaultList ?state=open|responded|fixed|active &stationId &plantId &vendor &kind &from &to &page &size；counts 为三种状态计数（不含 state 条件）
func (h *H) bizFaultList(c *gin.Context) {
	q, ok := bizPlantScope(c, h.DB.Model(&DrRuralFault{}))
	if !ok {
		return
	}
	for k, col := range map[string]string{"stationId": "station_id", "vendor": "vendor", "kind": "kind"} {
		if v := c.Query(k); v != "" {
			q = q.Where(col+" = ?", v)
		}
	}
	q = bizDateRange(c, q, "reported_at").Session(&gorm.Session{})
	counts := map[string]int64{}
	for _, k := range []string{"open", "responded", "fixed"} {
		var n int64
		q.Where(bizFaultStateSQL[k]).Count(&n)
		counts[k] = n
	}
	if w, ok := bizFaultStateSQL[c.Query("state")]; ok {
		q = q.Where(w)
	}
	q = q.Session(&gorm.Session{})
	var total int64
	q.Count(&total)
	p, s := bizPageArgs(c)
	var list []DrRuralFault
	q.Order("fixed_at IS NOT NULL, reported_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&list)
	sids := make([]uint, 0, len(list))
	for _, x := range list {
		sids = append(sids, x.StationID)
	}
	sm, names := h.bizStationMap(sids), h.plantNames(mw.Get(c).PlantIDs)
	out := make([]bizFaultRow, 0, len(list))
	for _, x := range list {
		out = append(out, bizFaultOf(x, bizStRef(sm[x.StationID], names)))
	}
	resp.OK(c, gin.H{"list": out, "total": total, "counts": counts})
}

// bizFaultCreate {stationId, kind, reportedAt}：运维单位按站点镇街自动带出
func (h *H) bizFaultCreate(c *gin.Context) {
	var in struct {
		StationID  uint   `json:"stationId"`
		Kind       string `json:"kind"`
		ReportedAt string `json:"reportedAt"`
	}
	if c.ShouldBindJSON(&in) != nil || !bizIn(in.Kind, bizFaultKinds) {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	st, ok := h.bizStationGet(c, in.StationID)
	if !ok {
		resp.Fail(c, http.StatusForbidden, "站点不存在或不在权限范围内")
		return
	}
	t, msg := bizTimeArg(in.ReportedAt)
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, "报修"+msg)
		return
	}
	var dup int64
	h.DB.Model(&DrRuralFault{}).Where("station_id = ? AND kind = ? AND fixed_at IS NULL", st.ID, in.Kind).Count(&dup)
	if dup > 0 {
		resp.Fail(c, http.StatusConflict, fmt.Sprintf("%s 已有未修复的「%s」记录", st.Name, in.Kind))
		return
	}
	f := DrRuralFault{PlantID: st.PlantID, StationID: st.ID, Vendor: drVendorOf(st.Town), Kind: in.Kind, ReportedAt: t}
	if err := h.DB.Create(&f).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.OK(c, bizFaultOf(f, bizStRef(st, h.plantNames(mw.Get(c).PlantIDs))))
}

// bizFaultStep 响应 / 修复：乐观更新（WHERE 对应时间为空），修复时若未响应则同时记响应时间
func (h *H) bizFaultStep(c *gin.Context, fix bool) {
	ids := mw.Get(c).PlantIDs
	var f DrRuralFault
	if h.DB.Where("id = ? AND plant_id IN ?", c.Param("id"), ids).Limit(1).Find(&f); f.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "故障记录不存在或无权访问")
		return
	}
	now := time.Now()
	upd, where := map[string]any{}, ""
	switch {
	case f.FixedAt != nil:
		resp.Fail(c, http.StatusConflict, "该故障已修复")
		return
	case fix:
		upd["fixed_at"], where = now, "fixed_at IS NULL"
		if f.RespondedAt == nil {
			upd["responded_at"] = now
		}
	case f.RespondedAt != nil:
		resp.Fail(c, http.StatusConflict, "该故障已响应")
		return
	default:
		upd["responded_at"], where = now, "responded_at IS NULL AND fixed_at IS NULL"
	}
	r := h.DB.Model(&DrRuralFault{}).Where("id = ?", f.ID).Where(where).Updates(upd)
	if r.Error != nil {
		resp.Fail(c, http.StatusInternalServerError, r.Error.Error())
		return
	}
	if r.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "记录状态已变化，请刷新")
		return
	}
	h.DB.Limit(1).Find(&f, f.ID)
	st, _ := h.bizStationGet(c, f.StationID)
	resp.OK(c, bizFaultOf(f, bizStRef(st, h.plantNames(ids))))
}

func (h *H) bizFaultRespond(c *gin.Context) { h.bizFaultStep(c, false) }
func (h *H) bizFaultFix(c *gin.Context)     { h.bizFaultStep(c, true) }

// ---------------------------------------------------------------- 迁移

// bizButtonsT223 T22-3 新增按钮码（已在 bizButtons / bizDefaultPerms 中登记）
var bizButtonsT223 = []string{"report.rural.edit", "report.fault.edit", "order.leak.handle", "order.leak.verify",
	"order.dispatch.edit", "order.dispatch.exec", "archive.household.edit",
	"public.appeal.handle", "public.appeal.visit", "public.disclose.edit", "public.openday.edit"}

// bizMigrateT223 已有库一次性追加 T22-3 新按钮码：每个角色行只追加默认矩阵里有、该行还没有的新码，
// 不删、不改已有按钮（* 行跳过）；sw_migrations 标记 t22_3_biz_buttons，之后人工去掉的按钮不会被加回。
func (h *H) bizMigrateT223() {
	isNew := map[string]bool{}
	for _, b := range bizButtonsT223 {
		isNew[b] = true
	}
	ok, err := h.migrateOnce("t22_3_biz_buttons", func(tx *gorm.DB) error {
		var rows []BizRolePerm
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			d, ok := bizDefaultPerms[r.RoleCode]
			if !ok || strings.TrimSpace(r.Buttons) == "*" {
				continue
			}
			cur := bizSplit(r.Buttons)
			have := map[string]bool{}
			for _, b := range cur {
				have[b] = true
			}
			added := false
			for _, b := range d.buttons {
				if isNew[b] && !have[b] {
					cur, have[b], added = append(cur, b), true, true
				}
			}
			if !added {
				continue
			}
			if err := tx.Model(&BizRolePerm{}).Where("id = ?", r.ID).Update("buttons", strings.Join(cur, ",")).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fmt.Println("biz migrate t22-3:", err)
	} else if ok {
		fmt.Println("biz migrate: t22-3 buttons applied")
	}
}
