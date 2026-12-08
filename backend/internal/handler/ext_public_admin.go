package handler

// T19 公众服务 · 内部大屏接口（/api/public/*，需登录）
// 按钮权限沿用现有权限码：受理登记/转工单/处置反馈 workorder.create；回访、信息公开配置与发布撤回、开放日场次/审核/科普 workorder.approve。
// 诉求人、预约人的姓名与手机号在所有内部接口中一律打码输出。

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *H) pubRegisterAdmin(a *gin.RouterGroup) {
	g := a.Group("/public")
	create := mw.RequirePerm(h.DB, "workorder.create")
	approve := mw.RequirePerm(h.DB, "workorder.approve")
	g.GET("/meta", h.pubMeta)
	// 公众诉求
	g.GET("/appeal/stats", h.pubAppealStats)
	g.GET("/appeals", h.pubAppealList)
	g.GET("/appeals/:id", h.pubAppealDetail)
	g.POST("/appeals", create, h.pubAppealCreate)
	g.POST("/appeals/:id/dispatch", create, h.pubAppealDispatch)
	g.POST("/appeals/:id/handle", create, h.pubAppealHandle)
	g.POST("/appeals/:id/visit", approve, h.pubAppealVisit)
	// 信息公开管理
	g.GET("/disclose/items", h.pubDiscloseItems)
	g.PUT("/disclose/items", approve, h.pubDiscloseItemSave)
	g.GET("/disclose/records", h.pubDiscloseRecords)
	g.POST("/disclose/records", approve, h.pubDisclosePublish)
	g.POST("/disclose/records/:id/revoke", approve, h.pubDiscloseRevoke)
	// 开放日
	g.GET("/openday/stats", h.pubOpendayStats)
	g.GET("/openday/sessions", h.pubSessionList)
	g.POST("/openday/sessions", approve, h.pubSessionCreate)
	g.PATCH("/openday/sessions/:id", approve, h.pubSessionUpdate)
	g.GET("/openday/bookings", h.pubBookingList)
	g.POST("/openday/bookings/:id/review", approve, h.pubBookingReview)
	g.GET("/openday/science", h.pubScienceList)
	g.POST("/openday/science", approve, h.pubScienceSave)
	g.PUT("/openday/science/:id", approve, h.pubScienceSave)
}

// ---------- 公共 ----------

func pubAtoi(s string, def, min, max int) int {
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return int(math.Max(float64(min), math.Min(float64(max), float64(v))))
}

func pubParamID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || v == 0 {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return 0, false
	}
	return uint(v), true
}

func pubBind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		resp.Fail(c, http.StatusBadRequest, "参数格式错误")
		return false
	}
	return true
}

func pubDayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// pubAppealScope 诉求数据权限：本视角厂站，或未分派厂站且挂在用户权限子树下
func pubAppealScope(db *gorm.DB, sc *mw.Scope) *gorm.DB {
	return db.Model(&PubAppeal{}).Where("(plant_id IN ? OR (plant_id = 0 AND org_path LIKE ?))", sc.PlantIDs, sc.RootPath+"%")
}

// pubCanEditPath 只能改自己权限子树内的对象
func pubCanEditPath(sc *mw.Scope, path string) bool { return strings.HasPrefix(path, sc.RootPath) }

// pubAncestors 用户根路径的所有祖先（含自身），用于“上级发布的科普内容下级可见”
func pubAncestors(root string) []string {
	var out []string
	parts := strings.Split(strings.Trim(root, "/"), "/")
	p := "/"
	for _, s := range parts {
		if s == "" {
			continue
		}
		p += s + "/"
		out = append(out, p)
	}
	return append(out, "/")
}

func (h *H) pubMeta(c *gin.Context) {
	cats := make([]gin.H, 0, len(pubCategories))
	for _, x := range pubCategories {
		cats = append(cats, gin.H{"name": x.Name, "hours": x.Hours, "woType": x.WoType})
	}
	defs := h.pubMetricDefs()
	ms := []gin.H{}
	for _, code := range pubOutMetrics {
		d := defs[code]
		ms = append(ms, gin.H{"code": code, "name": d.Name, "unit": d.Unit, "limit": d.Limit})
	}
	resp.OK(c, gin.H{"categories": cats, "sources": pubSourceName, "statuses": pubAppealStatusName, "woTypes": pubWoTypes,
		"metrics": ms, "freqs": pubFreqName, "scienceCats": pubScienceCats, "plants": h.pubPlantList(mw.Get(c).PlantIDs)})
}

// ---------- 公众诉求 ----------

type pubAppealView struct {
	PubAppeal
	NameMask   string `json:"name"`
	PhoneMask  string `json:"phone"`
	PlantName  string `json:"plantName"`
	SourceName string `json:"sourceName"`
	StatusName string `json:"statusName"`
	Overdue    bool   `json:"overdue"`
	WoCode     string `json:"woCode,omitempty"`
	WoStatus   string `json:"woStatus,omitempty"`
	WoAssignee string `json:"woAssignee,omitempty"`
}

func pubOverdue(a *PubAppeal, now time.Time) bool {
	if a.HandledAt != nil {
		return a.HandledAt.After(a.DeadlineAt)
	}
	return now.After(a.DeadlineAt)
}

func (h *H) pubViews(list []PubAppeal) []pubAppealView {
	now := time.Now()
	var pids, wids []uint
	for _, a := range list {
		if a.PlantID > 0 {
			pids = append(pids, a.PlantID)
		}
		if a.WorkOrderID > 0 {
			wids = append(wids, a.WorkOrderID)
		}
	}
	names := map[uint]string{}
	if len(pids) > 0 {
		names = h.plantNames(pids)
	}
	wos := map[uint]model.WorkOrder{}
	if len(wids) > 0 {
		var ws []model.WorkOrder
		h.DB.Where("id IN ?", wids).Find(&ws)
		for _, w := range ws {
			wos[w.ID] = w
		}
	}
	out := make([]pubAppealView, 0, len(list))
	for _, a := range list {
		v := pubAppealView{PubAppeal: a, NameMask: pubMaskName(a.Name), PhoneMask: pubMaskPhone(a.Phone), PlantName: names[a.PlantID],
			SourceName: pubSourceName[a.Source], StatusName: pubAppealStatusName[a.Status], Overdue: pubOverdue(&a, now)}
		if w, ok := wos[a.WorkOrderID]; ok {
			v.WoCode, v.WoStatus, v.WoAssignee = w.Code, w.Status, w.Assignee
		}
		out = append(out, v)
	}
	return out
}

func pubAvg(s []float64) float64 {
	if len(s) == 0 {
		return 0
	}
	t := 0.0
	for _, v := range s {
		t += v
	}
	return math.Round(t/float64(len(s))*10) / 10
}

func pubRate(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return math.Round(float64(a)/float64(b)*1000) / 10
}

// pubAppealStats 统计周期内的分类/来源/趋势/时效 + 当前在办积压 + 热力点
func (h *H) pubAppealStats(c *gin.Context) {
	sc := mw.Get(c)
	days := pubAtoi(c.Query("days"), 30, 7, 180)
	now := time.Now()
	today := pubDayStart(now)
	since := today.AddDate(0, 0, -(days - 1))
	var rows []PubAppeal
	pubAppealScope(h.DB, sc).Where("accepted_at >= ?", since).Order("accepted_at").Find(&rows)
	var open []PubAppeal
	pubAppealScope(h.DB, sc).Where("status IN ?", []string{"accepted", "dispatched", "handled"}).Find(&open)

	backlog := map[string]int{"accepted": 0, "dispatched": 0, "handled": 0}
	overdueOpen := 0
	for i := range open {
		backlog[open[i].Status]++
		if open[i].Status != "handled" && now.After(open[i].DeadlineAt) {
			overdueOpen++
		}
	}
	type catAgg struct {
		n, handled, onTime int
		hours              []float64
	}
	cats := map[string]*catAgg{}
	src := map[string]int{}
	trendN := make([]int, days)
	trendDone := make([]int, days)
	var dispH, handH []float64
	handled, onTime, todayN, visited, satisfied := 0, 0, 0, 0, 0
	scoreSum := 0
	heat := make([][3]float64, 0, len(rows))
	plantN := map[uint]int{}
	for i := range rows {
		a := &rows[i]
		ca := cats[a.Category]
		if ca == nil {
			ca = &catAgg{}
			cats[a.Category] = ca
		}
		ca.n++
		src[a.Source]++
		if di := int(pubDayStart(a.AcceptedAt).Sub(since).Hours() / 24); di >= 0 && di < days {
			trendN[di]++
		}
		if !a.AcceptedAt.Before(today) {
			todayN++
		}
		if a.DispatchedAt != nil {
			dispH = append(dispH, a.DispatchedAt.Sub(a.AcceptedAt).Hours())
		}
		if a.HandledAt != nil {
			handled++
			ca.handled++
			h := a.HandledAt.Sub(a.AcceptedAt).Hours()
			handH = append(handH, h)
			ca.hours = append(ca.hours, h)
			if !a.HandledAt.After(a.DeadlineAt) {
				onTime++
				ca.onTime++
			}
			if di := int(pubDayStart(*a.HandledAt).Sub(since).Hours() / 24); di >= 0 && di < days {
				trendDone[di]++
			}
		}
		if a.Satisfaction > 0 {
			visited++
			scoreSum += a.Satisfaction
			if a.Satisfaction >= 4 {
				satisfied++
			}
		}
		if a.Lat != 0 && a.Lng != 0 {
			heat = append(heat, [3]float64{math.Round(a.Lat*1e5) / 1e5, math.Round(a.Lng*1e5) / 1e5, float64(pubCatIndex(a.Category))})
		}
		if a.PlantID > 0 {
			plantN[a.PlantID]++
		}
	}
	byCat := []gin.H{}
	for _, x := range pubCategories {
		ca := cats[x.Name]
		if ca == nil {
			ca = &catAgg{}
		}
		byCat = append(byCat, gin.H{"name": x.Name, "n": ca.n, "handled": ca.handled, "onTimeRate": pubRate(ca.onTime, ca.handled),
			"avgHours": pubAvg(ca.hours), "limitHours": x.Hours})
	}
	bySrc := []gin.H{}
	for _, k := range []string{"12345", "hotline", "open"} {
		bySrc = append(bySrc, gin.H{"k": k, "name": pubSourceName[k], "n": src[k]})
	}
	trend := make([]gin.H, days)
	for i := 0; i < days; i++ {
		trend[i] = gin.H{"d": since.AddDate(0, 0, i).Format("01-02"), "n": trendN[i], "done": trendDone[i]}
	}
	type pc struct {
		id uint
		n  int
	}
	var pcs []pc
	for id, n := range plantN {
		pcs = append(pcs, pc{id, n})
	}
	sort.Slice(pcs, func(i, j int) bool { return pcs[i].n > pcs[j].n || (pcs[i].n == pcs[j].n && pcs[i].id < pcs[j].id) })
	if len(pcs) > 8 {
		pcs = pcs[:8]
	}
	names := h.plantNames(sc.PlantIDs)
	byPlant := []gin.H{}
	for _, x := range pcs {
		byPlant = append(byPlant, gin.H{"name": names[x.id], "n": x.n})
	}
	avgScore := 0.0
	if visited > 0 {
		avgScore = math.Round(float64(scoreSum)/float64(visited)*10) / 10
	}
	resp.OK(c, gin.H{"days": days,
		"kpi": gin.H{"total": len(rows), "today": todayN, "accepted": backlog["accepted"], "dispatched": backlog["dispatched"], "handled": backlog["handled"],
			"overdue": overdueOpen, "doneRate": pubRate(handled, len(rows)), "onTimeRate": pubRate(onTime, handled), "avgDispatchHours": pubAvg(dispH),
			"avgHandleHours": pubAvg(handH), "satisfiedRate": pubRate(satisfied, visited), "avgScore": avgScore},
		"byCategory": byCat, "bySource": bySrc, "trend": trend, "heat": heat, "byPlant": byPlant,
		"center": []float64{sc.Org.Lat, sc.Org.Lng}})
}

func pubCatIndex(name string) int {
	for i, c := range pubCategories {
		if c.Name == name {
			return i
		}
	}
	return len(pubCategories) - 1
}

func (h *H) pubAppealList(c *gin.Context) {
	sc := mw.Get(c)
	q := pubAppealScope(h.DB, sc)
	switch s := c.Query("status"); s {
	case "accepted", "dispatched", "handled", "visited":
		q = q.Where("status = ?", s)
	case "overdue":
		q = q.Where("status IN ? AND deadline_at < ?", []string{"accepted", "dispatched"}, time.Now())
	}
	if s := c.Query("source"); pubSourceName[s] != "" {
		q = q.Where("source = ?", s)
	}
	if s := c.Query("category"); s != "" {
		if _, _, ok := pubCat(s); ok {
			q = q.Where("category = ?", s)
		}
	}
	if s := pubClean(c.Query("q"), false); s != "" && pubLen(s) <= 40 {
		like := "%" + s + "%"
		q = q.Where("(code LIKE ? OR location LIKE ? OR content LIKE ?)", like, like, like)
	}
	page, size := pubAtoi(c.Query("page"), 1, 1, 100000), pubAtoi(c.Query("size"), 10, 1, 50)
	var total int64
	q.Count(&total)
	var list []PubAppeal
	q.Order("accepted_at desc").Offset((page - 1) * size).Limit(size).Find(&list)
	resp.OK(c, resp.Page{List: h.pubViews(list), Total: total})
}

func (h *H) pubAppealGet(c *gin.Context) (*PubAppeal, bool) {
	id, ok := pubParamID(c)
	if !ok {
		return nil, false
	}
	var a PubAppeal
	if pubAppealScope(h.DB, mw.Get(c)).Where("id = ?", id).Limit(1).Find(&a).Error != nil || a.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "诉求不存在")
		return nil, false
	}
	return &a, true
}

func (h *H) pubAppealOut(c *gin.Context, id uint) {
	var a PubAppeal
	h.DB.First(&a, id)
	resp.OK(c, h.pubViews([]PubAppeal{a})[0])
}

func (h *H) pubAppealDetail(c *gin.Context) {
	if a, ok := h.pubAppealGet(c); ok {
		resp.OK(c, h.pubViews([]PubAppeal{*a})[0])
	}
}

// pubInsertAppeal 生成受理编号写入（编号冲突时重试）
func (h *H) pubInsertAppeal(a *PubAppeal) error {
	var err error
	for i := 0; i < 3; i++ {
		a.Code = pubNewCode("GS", a.AcceptedAt)
		if err = h.DB.Create(a).Error; err == nil {
			return nil
		}
		a.ID = 0
	}
	return err
}

// pubJitter 在厂站坐标附近散布诉求点位（±约 3km），仅用于热力展示
func pubJitter() (float64, float64) {
	n := time.Now().UnixNano()
	return (float64(n%997)/997 - 0.5) * 0.06, (float64(n/997%991)/991 - 0.5) * 0.05
}

// pubAppealCreate 内部受理登记（12345 转办 / 服务热线来电）
func (h *H) pubAppealCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Source   string `json:"source"`
		Category string `json:"category"`
		PlantID  uint   `json:"plantId"`
		Location string `json:"location"`
		Content  string `json:"content"`
		Name     string `json:"name"`
		Phone    string `json:"phone"`
		Urgent   bool   `json:"urgent"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Location, in.Content, in.Name, in.Phone = pubClean(in.Location, false), pubClean(in.Content, true), pubClean(in.Name, false), strings.TrimSpace(in.Phone)
	hours, _, catOK := pubCat(in.Category)
	msg := ""
	switch {
	case in.Source != "12345" && in.Source != "hotline":
		msg = "受理来源只能是 12345 或服务热线"
	case !catOK:
		msg = "诉求分类不正确"
	case !pubLenOK(in.Location, 2, 100):
		msg = "问题位置需 2–100 字"
	case !pubLenOK(in.Content, 5, 500):
		msg = "诉求内容需 5–500 字"
	case in.Name != "" && !pubNameRe.MatchString(in.Name):
		msg = "姓名格式不正确"
	case !pubPhoneRe.MatchString(in.Phone):
		msg = "手机号格式不正确"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	if in.PlantID == 0 && len(sc.PlantIDs) == 1 {
		in.PlantID = sc.PlantIDs[0]
	}
	now := time.Now()
	dx, dy := pubJitter()
	a := PubAppeal{Source: in.Source, Category: in.Category, Location: in.Location, Content: in.Content, Name: in.Name, Phone: in.Phone,
		Status: "accepted", Urgent: in.Urgent, Operator: h.pubUserName(sc.UserID), AcceptedAt: now, DeadlineAt: now.Add(time.Duration(hours) * time.Hour),
		OrgPath: sc.Org.Path, Lng: sc.Org.Lng + dx, Lat: sc.Org.Lat + dy}
	if a.Name == "" {
		a.Name = "市民"
	}
	if in.PlantID != 0 {
		p, ok := h.pubPlantOne(in.PlantID)
		if !ok || !pubInScope(sc.PlantIDs, in.PlantID) {
			resp.Fail(c, http.StatusForbidden, "无权在该厂站受理")
			return
		}
		a.PlantID, a.OrgPath, a.Area, a.Lng, a.Lat = p.ID, p.OrgPath, p.District, p.Lng+dx, p.Lat+dy
	}
	if err := h.pubInsertAppeal(&a); err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存失败")
		return
	}
	h.pubAppealOut(c, a.ID)
}

var pubErrConflict = fmt.Errorf("status conflict")

// pubAppealDispatch 转工单：在 work_orders 真实建单（plant_id/org_path，status=pending），诉求进入“处置中”
func (h *H) pubAppealDispatch(c *gin.Context) {
	sc := mw.Get(c)
	a, ok := h.pubAppealGet(c)
	if !ok {
		return
	}
	var in struct {
		PlantID  uint   `json:"plantId"`
		Type     string `json:"type"`
		Priority int    `json:"priority"`
		Assignee string `json:"assignee"`
		Note     string `json:"note"`
	}
	if !pubBind(c, &in) {
		return
	}
	if a.Status != "accepted" {
		resp.Fail(c, http.StatusConflict, "该诉求已转工单")
		return
	}
	pid := in.PlantID
	if pid == 0 {
		pid = a.PlantID
	}
	if pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择处置厂站")
		return
	}
	if !pubInScope(sc.PlantIDs, pid) {
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建工单")
		return
	}
	p, ok := h.pubPlantOne(pid)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "厂站不存在")
		return
	}
	hours, woType, _ := pubCat(a.Category)
	if in.Type != "" {
		if !pubIn(pubWoTypes, in.Type) {
			resp.Fail(c, http.StatusBadRequest, "工单类型不正确")
			return
		}
		woType = in.Type
	}
	prio := in.Priority
	if prio == 0 {
		prio = 2
		if a.Urgent {
			prio = 1
		}
	}
	in.Assignee, in.Note = pubClean(in.Assignee, false), pubClean(in.Note, true)
	if prio < 1 || prio > 3 || pubLen(in.Assignee) > 32 || pubLen(in.Note) > 200 {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	now := time.Now()
	due := a.DeadlineAt
	area := a.Area
	if area == "" {
		area = p.District
	}
	content := pubWOContent(a, hours)
	if in.Note != "" {
		content += "\n转办说明：" + in.Note
	}
	wo := model.WorkOrder{Code: pubWOCode(now), PlantID: pid, OrgPath: p.OrgPath, Type: woType, Title: pubWOTitle(a), Content: content,
		Priority: prio, Status: "pending", Assignee: in.Assignee, Creator: h.pubUserName(sc.UserID), DueAt: &due}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&wo).Error; err != nil {
			return err
		}
		r := tx.Model(&PubAppeal{}).Where("id = ? AND status = ?", a.ID, "accepted").
			Updates(map[string]any{"status": "dispatched", "dispatched_at": now, "work_order_id": wo.ID, "plant_id": pid, "org_path": p.OrgPath, "area": area})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return pubErrConflict
		}
		return nil
	})
	if err == pubErrConflict {
		resp.Fail(c, http.StatusConflict, "该诉求已被他人转工单")
		return
	} else if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "建单失败")
		return
	}
	h.pubAppealOut(c, a.ID)
}

func (h *H) pubAppealHandle(c *gin.Context) {
	a, ok := h.pubAppealGet(c)
	if !ok {
		return
	}
	var in struct {
		Feedback string `json:"feedback"`
	}
	if !pubBind(c, &in) {
		return
	}
	fb := pubClean(in.Feedback, true)
	if !pubLenOK(fb, 2, 300) {
		resp.Fail(c, http.StatusBadRequest, "处置结果需 2–300 字")
		return
	}
	r := h.DB.Model(&PubAppeal{}).Where("id = ? AND status = ?", a.ID, "dispatched").
		Updates(map[string]any{"status": "handled", "handled_at": time.Now(), "feedback": fb})
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "只有处置中的诉求可以填写处置结果")
		return
	}
	// 关联工单按 woFlow 推进：处理中 → 待审核；其余状态不动，由工单办理页继续流转
	if a.WorkOrderID > 0 {
		var wo model.WorkOrder
		if h.DB.Where("id = ? AND plant_id IN ?", a.WorkOrderID, mw.Get(c).PlantIDs).Limit(1).Find(&wo); wo.ID > 0 && pubWoCan(wo.Status, "review") {
			h.DB.Model(&wo).Update("status", "review")
		}
	}
	h.pubAppealOut(c, a.ID)
}

func (h *H) pubAppealVisit(c *gin.Context) {
	a, ok := h.pubAppealGet(c)
	if !ok {
		return
	}
	var in struct {
		Satisfaction int    `json:"satisfaction"`
		Note         string `json:"note"`
	}
	if !pubBind(c, &in) {
		return
	}
	note := pubClean(in.Note, true)
	if in.Satisfaction < 1 || in.Satisfaction > 5 || pubLen(note) > 200 {
		resp.Fail(c, http.StatusBadRequest, "满意度为 1–5，回访记录不超过 200 字")
		return
	}
	r := h.DB.Model(&PubAppeal{}).Where("id = ? AND status = ?", a.ID, "handled").
		Updates(map[string]any{"status": "visited", "visited_at": time.Now(), "satisfaction": in.Satisfaction, "visit_note": note})
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "只有已处置的诉求可以回访")
		return
	}
	h.pubAppealOut(c, a.ID)
}

// ---------- 信息公开管理 ----------

func (h *H) pubDiscloseItems(c *gin.Context) {
	sc := mw.Get(c)
	plants := h.pubPlantList(sc.PlantIDs)
	ids := make([]uint, 0, len(plants))
	for _, p := range plants {
		ids = append(ids, p.ID)
	}
	var items []PubDiscloseItem
	var recs []PubDiscloseRecord
	if len(ids) > 0 {
		h.DB.Where("plant_id IN ?", ids).Find(&items)
		h.DB.Where("plant_id IN ?", ids).Order("published_at desc").Limit(2000).Find(&recs)
	}
	byPlant := map[uint]map[string]PubDiscloseItem{}
	for _, it := range items {
		if byPlant[it.PlantID] == nil {
			byPlant[it.PlantID] = map[string]PubDiscloseItem{}
		}
		byPlant[it.PlantID][it.MetricCode] = it
	}
	last := map[uint]PubDiscloseRecord{}
	now := time.Now()
	pub30, enabledTotal, publicPlants := 0, 0, 0
	var lastAt *time.Time
	for _, r := range recs {
		if _, ok := last[r.PlantID]; !ok {
			last[r.PlantID] = r
		}
		if now.Sub(r.PublishedAt) < 30*24*time.Hour {
			pub30++
		}
		if lastAt == nil || r.PublishedAt.After(*lastAt) {
			t := r.PublishedAt
			lastAt = &t
		}
	}
	defs := h.pubMetricDefs()
	out := []gin.H{}
	for _, p := range plants {
		freq := map[string]string{}
		its := gin.H{}
		n := 0
		for _, code := range pubOutMetrics {
			it, ok := byPlant[p.ID][code]
			if !ok {
				it = PubDiscloseItem{PlantID: p.ID, MetricCode: code, Freq: "daily"}
			}
			freq[code] = it.Freq
			if it.Enabled {
				n++
			}
			its[code] = gin.H{"enabled": it.Enabled, "freq": it.Freq}
		}
		enabledTotal += n
		var lr any
		public := false
		if r, ok := last[p.ID]; ok {
			lr = r
			public = r.Status == "published"
		}
		if public {
			publicPlants++
		}
		out = append(out, gin.H{"plant": p, "items": its, "enabled": n, "values": h.pubValues(p.ID, freq, pubOutMetrics, defs), "last": lr, "public": public})
	}
	resp.OK(c, gin.H{"kpi": gin.H{"plants": len(plants), "publicPlants": publicPlants, "enabledItems": enabledTotal, "published30": pub30, "lastAt": lastAt},
		"plants": out})
}

func (h *H) pubDiscloseItemSave(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID    uint   `json:"plantId"`
		MetricCode string `json:"metricCode"`
		Enabled    bool   `json:"enabled"`
		Freq       string `json:"freq"`
	}
	if !pubBind(c, &in) {
		return
	}
	if !pubIn(pubOutMetrics, in.MetricCode) || pubFreqName[in.Freq] == "" {
		resp.Fail(c, http.StatusBadRequest, "指标或更新频次不正确")
		return
	}
	if !pubInScope(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权配置该厂站")
		return
	}
	var it PubDiscloseItem
	h.DB.Where("plant_id = ? AND metric_code = ?", in.PlantID, in.MetricCode).Limit(1).Find(&it)
	var err error
	if it.ID == 0 {
		it = PubDiscloseItem{PlantID: in.PlantID, MetricCode: in.MetricCode, Enabled: in.Enabled, Freq: in.Freq}
		err = h.DB.Create(&it).Error
	} else {
		err = h.DB.Model(&it).Updates(map[string]any{"enabled": in.Enabled, "freq": in.Freq}).Error
		it.Enabled, it.Freq = in.Enabled, in.Freq
	}
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存失败")
		return
	}
	pubQualityVer.Add(1)
	resp.OK(c, it)
}

type pubRecordView struct {
	PubDiscloseRecord
	PlantName   string         `json:"plantName"`
	MetricNames []string       `json:"metricNames"`
	Values      []pubMetricVal `json:"values"`
}

func (h *H) pubDiscloseRecords(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&PubDiscloseRecord{}).Where("plant_id IN ?", sc.PlantIDs)
	if pid := pubAtoi(c.Query("plantId"), 0, 0, math.MaxInt32); pid > 0 {
		q = q.Where("plant_id = ?", pid)
	}
	var total int64
	q.Count(&total)
	var list []PubDiscloseRecord
	q.Order("published_at desc").Limit(100).Find(&list)
	names := h.plantNames(sc.PlantIDs)
	defs := h.pubMetricDefs()
	out := make([]pubRecordView, 0, len(list))
	for _, r := range list {
		v := pubRecordView{PubDiscloseRecord: r, PlantName: names[r.PlantID], MetricNames: []string{}}
		for _, code := range strings.Split(r.Metrics, ",") {
			if d, ok := defs[code]; ok {
				v.MetricNames = append(v.MetricNames, d.Name)
			}
		}
		_ = json.Unmarshal([]byte(r.Snapshot), &v.Values)
		v.Snapshot = ""
		out = append(out, v)
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

// pubDisclosePublish 按当前启用的公开项发布：同厂上一条生效记录置为 superseded，快照发布时数值
func (h *H) pubDisclosePublish(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID uint   `json:"plantId"`
		Note    string `json:"note"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Note = pubClean(in.Note, false)
	if pubLen(in.Note) > 100 {
		resp.Fail(c, http.StatusBadRequest, "发布说明不超过 100 字")
		return
	}
	if !pubInScope(sc.PlantIDs, in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "无权发布该厂站")
		return
	}
	p, ok := h.pubPlantOne(in.PlantID)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "厂站不存在")
		return
	}
	var items []PubDiscloseItem
	h.DB.Where("plant_id = ? AND enabled = ?", p.ID, true).Find(&items)
	freq := map[string]string{}
	for _, it := range items {
		freq[it.MetricCode] = it.Freq
	}
	var codes []string
	for _, code := range pubOutMetrics {
		if _, ok := freq[code]; ok {
			codes = append(codes, code)
		}
	}
	if len(codes) == 0 {
		resp.Fail(c, http.StatusBadRequest, "该厂未启用任何公开指标，请先配置公开项")
		return
	}
	if in.Note == "" {
		in.Note = "例行发布"
	}
	rec := PubDiscloseRecord{PlantID: p.ID, OrgPath: p.OrgPath, Metrics: strings.Join(codes, ","), Snapshot: h.pubSnapshot(p.ID, codes, freq, h.pubMetricDefs()),
		Status: "published", Operator: h.pubUserName(sc.UserID), Note: in.Note, PublishedAt: time.Now()}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&PubDiscloseRecord{}).Where("plant_id = ? AND status = ?", p.ID, "published").Update("status", "superseded").Error; err != nil {
			return err
		}
		return tx.Create(&rec).Error
	})
	if err != nil {
		resp.Fail(c, http.StatusInternalServerError, "发布失败")
		return
	}
	pubQualityVer.Add(1)
	resp.OK(c, rec)
}

func (h *H) pubDiscloseRevoke(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := pubParamID(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !pubBind(c, &in) {
		return
	}
	reason := pubClean(in.Reason, false)
	if !pubLenOK(reason, 2, 100) {
		resp.Fail(c, http.StatusBadRequest, "撤回原因需 2–100 字")
		return
	}
	var rec PubDiscloseRecord
	if h.DB.Where("id = ? AND plant_id IN ?", id, sc.PlantIDs).Limit(1).Find(&rec); rec.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "发布记录不存在")
		return
	}
	r := h.DB.Model(&PubDiscloseRecord{}).Where("id = ? AND status = ?", id, "published").
		Updates(map[string]any{"status": "revoked", "revoked_at": time.Now(), "revoke_reason": reason})
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "只有当前生效的发布可以撤回")
		return
	}
	pubQualityVer.Add(1)
	h.DB.First(&rec, id)
	resp.OK(c, rec)
}

// ---------- 开放日 ----------

type pubSessCnt struct {
	Pending, PendingPeople, Approved, ApprovedPeople, Rejected int
}

func (h *H) pubSessionCounts(ids []uint) map[uint]*pubSessCnt {
	out := map[uint]*pubSessCnt{}
	if len(ids) == 0 {
		return out
	}
	var rows []struct {
		SessionID uint
		Status    string
		N         int
		P         int
	}
	h.DB.Model(&PubBooking{}).Select("session_id, status, count(*) AS n, coalesce(sum(people),0) AS p").
		Where("session_id IN ?", ids).Group("session_id, status").Scan(&rows)
	for _, r := range rows {
		x := out[r.SessionID]
		if x == nil {
			x = &pubSessCnt{}
			out[r.SessionID] = x
		}
		switch r.Status {
		case "pending":
			x.Pending, x.PendingPeople = r.N, r.P
		case "approved":
			x.Approved, x.ApprovedPeople = r.N, r.P
		case "rejected":
			x.Rejected = r.N
		}
	}
	return out
}

type pubSessionView struct {
	PubSession
	PlantName      string `json:"plantName"`
	Pending        int    `json:"pending"`
	PendingPeople  int    `json:"pendingPeople"`
	Approved       int    `json:"approved"`
	ApprovedPeople int    `json:"approvedPeople"`
	Rejected       int    `json:"rejected"`
	Remain         int    `json:"remain"`
	Finished       bool   `json:"finished"`
}

func (h *H) pubSessionViews(ss []PubSession, names map[uint]string) []pubSessionView {
	ids := make([]uint, 0, len(ss))
	for _, s := range ss {
		ids = append(ids, s.ID)
	}
	cnt := h.pubSessionCounts(ids)
	now := time.Now()
	out := make([]pubSessionView, 0, len(ss))
	for _, s := range ss {
		x := cnt[s.ID]
		if x == nil {
			x = &pubSessCnt{}
		}
		remain := s.Capacity - x.ApprovedPeople - x.PendingPeople
		if remain < 0 {
			remain = 0
		}
		out = append(out, pubSessionView{PubSession: s, PlantName: names[s.PlantID], Pending: x.Pending, PendingPeople: x.PendingPeople,
			Approved: x.Approved, ApprovedPeople: x.ApprovedPeople, Rejected: x.Rejected, Remain: remain, Finished: s.EndAt.Before(now)})
	}
	return out
}

func (h *H) pubOpendayStats(c *gin.Context) {
	sc := mw.Get(c)
	now := time.Now()
	var ss []PubSession
	h.DB.Where("plant_id IN ? AND start_at >= ?", sc.PlantIDs, now.AddDate(0, -6, 0)).Order("start_at").Find(&ss)
	views := h.pubSessionViews(ss, map[uint]string{})
	upcoming, visitors, sessionsDone := 0, 0, 0
	monthly := []gin.H{}
	mIdx := map[string]int{}
	for i := 5; i >= 0; i-- {
		m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).AddDate(0, -i, 0).Format("2006-01")
		mIdx[m] = len(monthly)
		monthly = append(monthly, gin.H{"m": m, "people": 0, "sessions": 0})
	}
	for _, v := range views {
		if v.Status == "open" && v.StartAt.After(now) {
			upcoming++
		}
		if v.Finished && v.Status != "cancelled" {
			visitors += v.ApprovedPeople
			sessionsDone++
			if i, ok := mIdx[v.StartAt.Format("2006-01")]; ok {
				monthly[i]["people"] = monthly[i]["people"].(int) + v.ApprovedPeople
				monthly[i]["sessions"] = monthly[i]["sessions"].(int) + 1
			}
		}
	}
	var pending, science int64
	h.DB.Model(&PubBooking{}).Where("plant_id IN ? AND status = ?", sc.PlantIDs, "pending").Count(&pending)
	h.DB.Model(&PubScience{}).Where("status = ? AND (org_path LIKE ? OR org_path IN ?)", "published", sc.RootPath+"%", pubAncestors(sc.RootPath)).Count(&science)
	resp.OK(c, gin.H{"kpi": gin.H{"upcoming": upcoming, "pending": pending, "visitors": visitors, "sessionsDone": sessionsDone, "science": science},
		"monthly": monthly})
}

func (h *H) pubSessionList(c *gin.Context) {
	sc := mw.Get(c)
	var ss []PubSession
	h.DB.Where("plant_id IN ?", sc.PlantIDs).Order("start_at desc").Limit(100).Find(&ss)
	resp.OK(c, h.pubSessionViews(ss, h.plantNames(sc.PlantIDs)))
}

func pubParseTime(s string) (time.Time, bool) {
	for _, l := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Local(), true
	}
	return time.Time{}, false
}

func (h *H) pubSessionCreate(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		PlantID  uint    `json:"plantId"`
		Title    string  `json:"title"`
		StartAt  string  `json:"startAt"`
		Hours    float64 `json:"hours"`
		Capacity int     `json:"capacity"`
		Address  string  `json:"address"`
		Note     string  `json:"note"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Title, in.Address, in.Note = pubClean(in.Title, false), pubClean(in.Address, false), pubClean(in.Note, true)
	if in.Hours == 0 {
		in.Hours = 2
	}
	now := time.Now()
	t, tok := pubParseTime(strings.TrimSpace(in.StartAt))
	msg := ""
	switch {
	case !pubInScope(sc.PlantIDs, in.PlantID):
		resp.Fail(c, http.StatusForbidden, "无权在该厂站创建场次")
		return
	case !pubLenOK(in.Title, 4, 40):
		msg = "场次名称需 4–40 字"
	case !tok || !t.After(now) || t.After(now.AddDate(0, 6, 0)):
		msg = "开始时间需为未来 6 个月内"
	case in.Hours < 0.5 || in.Hours > 8:
		msg = "时长需 0.5–8 小时"
	case in.Capacity < 5 || in.Capacity > 200:
		msg = "名额需 5–200 人"
	case pubLen(in.Address) > 60 || pubLen(in.Note) > 300:
		msg = "集合地点不超过 60 字，参观须知不超过 300 字"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	p, _ := h.pubPlantOne(in.PlantID)
	if in.Address == "" {
		in.Address = p.District + " " + p.Name
	}
	s := PubSession{PlantID: p.ID, OrgPath: p.OrgPath, Title: in.Title, StartAt: t, EndAt: t.Add(time.Duration(in.Hours * float64(time.Hour))),
		Capacity: in.Capacity, Address: in.Address, Note: in.Note, Status: "open"}
	if err := h.DB.Create(&s).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存失败")
		return
	}
	resp.OK(c, s)
}

func (h *H) pubSessionUpdate(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := pubParamID(c)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !pubBind(c, &in) {
		return
	}
	if !pubIn([]string{"open", "closed", "cancelled"}, in.Status) {
		resp.Fail(c, http.StatusBadRequest, "状态不正确")
		return
	}
	r := h.DB.Model(&PubSession{}).Where("id = ? AND plant_id IN ?", id, sc.PlantIDs).Update("status", in.Status)
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, http.StatusNotFound, "场次不存在")
		return
	}
	var s PubSession
	h.DB.First(&s, id)
	resp.OK(c, s)
}

type pubBookingView struct {
	PubBooking
	NameMask     string    `json:"name"`
	PhoneMask    string    `json:"phone"`
	StatusName   string    `json:"statusName"`
	SessionTitle string    `json:"sessionTitle"`
	SessionStart time.Time `json:"sessionStart"`
}

func (h *H) pubBookingList(c *gin.Context) {
	sc := mw.Get(c)
	q := h.DB.Model(&PubBooking{}).Where("plant_id IN ?", sc.PlantIDs)
	if sid := pubAtoi(c.Query("sessionId"), 0, 0, math.MaxInt32); sid > 0 {
		q = q.Where("session_id = ?", sid)
	}
	if s := c.Query("status"); pubBookingStatusName[s] != "" {
		q = q.Where("status = ?", s)
	}
	page, size := pubAtoi(c.Query("page"), 1, 1, 100000), pubAtoi(c.Query("size"), 10, 1, 50)
	var total int64
	q.Count(&total)
	var list []PubBooking
	q.Order("created_at desc").Offset((page - 1) * size).Limit(size).Find(&list)
	sids := []uint{}
	for _, b := range list {
		sids = append(sids, b.SessionID)
	}
	ss := map[uint]PubSession{}
	if len(sids) > 0 {
		var sl []PubSession
		h.DB.Where("id IN ?", sids).Find(&sl)
		for _, s := range sl {
			ss[s.ID] = s
		}
	}
	out := make([]pubBookingView, 0, len(list))
	for _, b := range list {
		s := ss[b.SessionID]
		out = append(out, pubBookingView{PubBooking: b, NameMask: pubMaskName(b.Name), PhoneMask: pubMaskPhone(b.Phone),
			StatusName: pubBookingStatusName[b.Status], SessionTitle: s.Title, SessionStart: s.StartAt})
	}
	resp.OK(c, resp.Page{List: out, Total: total})
}

func (h *H) pubBookingReview(c *gin.Context) {
	sc := mw.Get(c)
	id, ok := pubParamID(c)
	if !ok {
		return
	}
	var in struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if !pubBind(c, &in) {
		return
	}
	note := pubClean(in.Note, false)
	if pubLen(note) > 100 {
		resp.Fail(c, http.StatusBadRequest, "审核意见不超过 100 字")
		return
	}
	var b PubBooking
	if h.DB.Where("id = ? AND plant_id IN ?", id, sc.PlantIDs).Limit(1).Find(&b); b.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "预约不存在")
		return
	}
	if b.Status != "pending" {
		resp.Fail(c, http.StatusConflict, "该预约已审核")
		return
	}
	st := "rejected"
	if in.Approve {
		st = "approved"
		var s PubSession
		h.DB.First(&s, b.SessionID)
		var used int64
		h.DB.Model(&PubBooking{}).Where("session_id = ? AND status = ?", b.SessionID, "approved").Select("coalesce(sum(people),0)").Scan(&used)
		if int(used)+b.People > s.Capacity {
			resp.Fail(c, http.StatusBadRequest, "超出场次剩余名额")
			return
		}
	} else if note == "" {
		note = "名额已满或预约信息不完整"
	}
	r := h.DB.Model(&PubBooking{}).Where("id = ? AND status = ?", id, "pending").
		Updates(map[string]any{"status": st, "review_note": note, "reviewer": h.pubUserName(sc.UserID), "reviewed_at": time.Now()})
	if r.Error != nil || r.RowsAffected == 0 {
		resp.Fail(c, http.StatusConflict, "该预约已审核")
		return
	}
	h.DB.First(&b, id)
	resp.OK(c, pubBookingView{PubBooking: b, NameMask: pubMaskName(b.Name), PhoneMask: pubMaskPhone(b.Phone), StatusName: pubBookingStatusName[b.Status]})
}

func pubScienceVisible(db *gorm.DB, sc *mw.Scope) *gorm.DB {
	return db.Model(&PubScience{}).Where("(org_path LIKE ? OR org_path IN ?)", sc.RootPath+"%", pubAncestors(sc.RootPath))
}

func (h *H) pubScienceList(c *gin.Context) {
	sc := mw.Get(c)
	var list []PubScience
	pubScienceVisible(h.DB, sc).Order("updated_at desc").Limit(100).Find(&list)
	out := make([]gin.H, 0, len(list))
	for _, s := range list {
		out = append(out, gin.H{"item": s, "editable": pubCanEditPath(sc, s.OrgPath)})
	}
	resp.OK(c, out)
}

func (h *H) pubScienceSave(c *gin.Context) {
	sc := mw.Get(c)
	var in struct {
		Title    string `json:"title"`
		Category string `json:"category"`
		Summary  string `json:"summary"`
		Content  string `json:"content"`
		Status   string `json:"status"`
	}
	if !pubBind(c, &in) {
		return
	}
	in.Title, in.Summary, in.Content = pubClean(in.Title, false), pubClean(in.Summary, false), pubClean(in.Content, true)
	msg := ""
	switch {
	case !pubLenOK(in.Title, 4, 60):
		msg = "标题需 4–60 字"
	case !pubIn(pubScienceCats, in.Category):
		msg = "栏目不正确"
	case pubLen(in.Summary) > 120:
		msg = "摘要不超过 120 字"
	case !pubLenOK(in.Content, 10, 5000):
		msg = "正文需 10–5000 字"
	case in.Status != "draft" && in.Status != "published":
		msg = "状态不正确"
	}
	if msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	var s PubScience
	if c.Param("id") != "" {
		id, ok := pubParamID(c)
		if !ok {
			return
		}
		if pubScienceVisible(h.DB, sc).Where("id = ?", id).Limit(1).Find(&s); s.ID == 0 {
			resp.Fail(c, http.StatusNotFound, "内容不存在")
			return
		}
		if !pubCanEditPath(sc, s.OrgPath) {
			resp.Fail(c, http.StatusForbidden, "上级发布的内容不能修改")
			return
		}
	} else {
		s = PubScience{OrgPath: sc.Org.Path, Author: h.pubUserName(sc.UserID)}
	}
	if in.Status == "published" && (s.Status != "published" || s.PublishedAt == nil) {
		s.PublishedAt = pubTP(time.Now())
	}
	s.Title, s.Category, s.Summary, s.Content, s.Status = in.Title, in.Category, in.Summary, in.Content, in.Status
	if err := h.DB.Save(&s).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存失败")
		return
	}
	resp.OK(c, gin.H{"item": s, "editable": true})
}
