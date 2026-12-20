package handler

// T42-02：EAM 大中小修预算决算 + 备件 ABC 盘点 + 特种设备超期锁票联动
//
// 路由自注册至 /api/biz/t42-eam/*，挂载 h.bizAudit() 与 h.bizLoad()，仅使用 GET / POST / PUT。
// 核心硬门禁与事务闭环：
//   1. 特种设备定检超期锁票联动：t42EamSpecialEquipLockMsg 检查指定厂站与作业区域的过期特种设备，
//      在 precheck 与大中小修开工推进到 executing 时触发 HTTP 400 拦截并记录 T42EamSpecialLock 审计日志。
//   2. 大中小修预算决算状态机：严格 draft -> budgeted -> approved -> executing -> accepted -> settled，
//      禁跳步（400）；决算超预算 > 10% 且未超概审批放行（OverBudgetApproved == false）返 HTTP 400 拦截。
//   3. 备件 ABC 盘点过账调库：在单 DB 事务内锁定盘点单与 BizMaterial，校验未重复过账及实盘数量非负，
//      按 ActualQty - BookQty 原子更新 BizMaterial.Stock，写入真实 BizMaterialTxn 并回写 TxnID。

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.registerT42EamOps(a) })
}

// ---------------------------------------------------------------- 模型定义

// T42EamOverhaul 大中小修委外工程预算决算台账。
type T42EamOverhaul struct {
	model.Base
	OrderCode          string     `gorm:"size:64;uniqueIndex" json:"orderCode"`
	PlantID            uint       `gorm:"index" json:"plantId"`
	RepairLevel        string     `gorm:"size:16;index" json:"repairLevel"` // 大修|中修|小修
	Title              string     `gorm:"size:255" json:"title"`
	EquipName          string     `gorm:"size:128" json:"equipName"`
	VendorName         string     `gorm:"size:128" json:"vendorName"`
	BudgetYuan         float64    `json:"budgetYuan"`
	FinalAccountYuan   float64    `json:"finalAccountYuan"`
	OverBudgetApproved bool       `json:"overBudgetApproved"`
	OverApproveRef     string     `gorm:"size:128" json:"overApproveRef"`
	Status             string     `gorm:"size:24;index" json:"status"` // draft|budgeted|approved|executing|accepted|settled
	WorkOrderID        uint       `gorm:"index" json:"workOrderId"`
	Creator            string     `gorm:"size:64" json:"creator"`
	Approver           string     `gorm:"size:64" json:"approver"`
	SettledAt          *time.Time `json:"settledAt"`
	PlantName          string     `gorm:"-" json:"plantName,omitempty"`
	StatusName         string     `gorm:"-" json:"statusName,omitempty"`
	VariancePct        *float64   `gorm:"-" json:"variancePct"`
}

func (T42EamOverhaul) TableName() string { return "t42_eam_overhauls" }

// T42EamSpareAbc 备件 ABC 分类盘点调账单。
type T42EamSpareAbc struct {
	model.Base
	CountCode     string     `gorm:"size:64;uniqueIndex" json:"countCode"`
	PlantID       uint       `gorm:"index" json:"plantId"`
	MaterialID    uint       `gorm:"index" json:"materialId"`
	MaterialCode  string     `gorm:"size:64" json:"materialCode"`
	MaterialName  string     `gorm:"size:128" json:"materialName"`
	AbcClass      string     `gorm:"size:32;index" json:"abcClass"` // A类(核心关键)|B类(常规消耗)|C类(低值易耗)
	BookQty       float64    `json:"bookQty"`
	ActualQty     float64    `json:"actualQty"`
	DiffQty       float64    `json:"diffQty"`
	UnitCostYuan  float64    `json:"unitCostYuan"`
	Reason        string     `gorm:"size:500" json:"reason"`
	TxnID         uint       `gorm:"index" json:"txnId"`
	Status        string     `gorm:"size:24;index" json:"status"` // draft|counted|applied
	Counter       string     `gorm:"size:64" json:"counter"`
	AppliedBy     string     `gorm:"size:64" json:"appliedBy"`
	AppliedAt     *time.Time `json:"appliedAt"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
	StatusName    string     `gorm:"-" json:"statusName,omitempty"`
	DiffValueYuan float64    `gorm:"-" json:"diffValueYuan"`
}

func (T42EamSpareAbc) TableName() string { return "t42_eam_spare_abcs" }

// T42EamSpecialLock 特种设备定检超期锁票联动审计台账。
type T42EamSpecialLock struct {
	model.Base
	LockCode       string    `gorm:"size:64;uniqueIndex" json:"lockCode"`
	PlantID        uint      `gorm:"index" json:"plantId"`
	SpecialEquipID uint      `gorm:"index" json:"specialEquipId"`
	EquipCode      string    `gorm:"size:64" json:"equipCode"`
	EquipName      string    `gorm:"size:128" json:"equipName"`
	WorkArea       string    `gorm:"size:128" json:"workArea"`
	PermitCode     string    `gorm:"size:64;index" json:"permitCode"`
	NextInspectAt  time.Time `json:"nextInspectAt"`
	LockReason     string    `gorm:"size:500" json:"lockReason"`
	Status         string    `gorm:"size:24;index" json:"status"` // locked|unlocked
	TriggeredAt    time.Time `gorm:"index" json:"triggeredAt"`
	PlantName      string    `gorm:"-" json:"plantName,omitempty"`
	StatusName     string    `gorm:"-" json:"statusName,omitempty"`
}

func (T42EamSpecialLock) TableName() string { return "t42_eam_special_locks" }

// ---------------------------------------------------------------- 常量与工具

const t42EamOverBudgetTolerance = 1.10

var (
	t42EamSeq          uint32
	t42EamRepairLevels = map[string]bool{"大修": true, "中修": true, "小修": true}
	t42EamOverhaulNext = map[string]string{
		"draft":     "budgeted",
		"budgeted":  "approved",
		"approved":  "executing",
		"executing": "accepted",
		"accepted":  "settled",
	}
	t42EamOverhaulStatusName = map[string]string{
		"draft":     "草稿",
		"budgeted":  "已编预算",
		"approved":  "已审批",
		"executing": "施工中",
		"accepted":  "已验收",
		"settled":   "已决算",
	}
	t42EamAbcClassAlias = map[string]string{
		"A":         "A类(核心关键)",
		"A类":        "A类(核心关键)",
		"A类(核心关键)": "A类(核心关键)",
		"B":         "B类(常规消耗)",
		"B类":        "B类(常规消耗)",
		"B类(常规消耗)": "B类(常规消耗)",
		"C":         "C类(低值易耗)",
		"C类":        "C类(低值易耗)",
		"C类(低值易耗)": "C类(低值易耗)",
	}
	t42EamAbcStatusName = map[string]string{
		"draft":   "待盘点",
		"counted": "已实盘待调账",
		"applied": "已过账调库",
	}
	t42EamLockStatusName = map[string]string{
		"locked":   "超期锁票中",
		"unlocked": "复检已解锁",
	}
	t42EamSpecAreaKeywords = map[string][]string{
		"压力容器": {"压力容器", "压力", "储罐", "罐", "臭氧", "空压", "气瓶", "加氯"},
		"起重机械": {"起重", "行车", "吊装", "葫芦", "天车", "龙门吊", "刮吸泥"},
		"锅炉管道": {"锅炉", "蒸汽", "压力管道", "热力", "换热"},
		"防爆电气": {"防爆", "沼气", "危险品", "危化"},
	}
	t42EamGenericTokens = map[string]bool{
		"设备": true, "装置": true, "系统": true, "作业": true, "区域": true,
	}
)

type t42EamErr struct {
	Code int
	Msg  string
}

func (e t42EamErr) Error() string { return e.Msg }

func t42EamCode(prefix string) string {
	n := atomic.AddUint32(&t42EamSeq, 1) % 1000
	return fmt.Sprintf("%s%s%03d", prefix, time.Now().Format("060102150405"), n)
}

func t42EamRound2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func t42EamClip(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen])
}

func t42EamID(c *gin.Context) (uint, bool) {
	n, err := strconv.Atoi(c.Param("id"))
	if err != nil || n <= 0 {
		resp.Fail(c, http.StatusBadRequest, "记录 ID 格式不正确")
		return 0, false
	}
	return uint(n), true
}

func t42EamBind(c *gin.Context, out any) bool {
	if c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(out); err != nil {
		resp.Fail(c, http.StatusBadRequest, "请求体不是合法 JSON")
		return false
	}
	return true
}

func t42EamActor(c *gin.Context) string {
	b := bizGet(c)
	if b != nil {
		if name := strings.TrimSpace(b.User.Name); name != "" {
			return name
		}
		if uname := strings.TrimSpace(b.User.Username); uname != "" {
			return uname
		}
	}
	return "系统"
}

func t42EamReady(c *gin.Context, h *H) bool {
	if h == nil || h.DB == nil {
		resp.Fail(c, http.StatusInternalServerError, "数据库未就绪")
		return false
	}
	return true
}

func t42EamAllowPlant(c *gin.Context, pid uint) bool {
	if pid == 0 {
		resp.Fail(c, http.StatusBadRequest, "请选择所属厂站")
		return false
	}
	if !bizHasPlant(bizGet(c).sc, pid) {
		resp.Fail(c, http.StatusForbidden, "无权操作该厂站数据")
		return false
	}
	return true
}

func t42EamPlantMap(h *H, ids []uint) map[uint]string {
	out := map[uint]string{}
	if h == nil || h.DB == nil || len(ids) == 0 || !h.DB.Migrator().HasTable(&model.Plant{}) {
		return out
	}
	var ps []model.Plant
	h.DB.Where("id IN ?", ids).Find(&ps)
	for _, p := range ps {
		if p.ShortName != "" {
			out[p.ID] = p.ShortName
		} else {
			out[p.ID] = p.Name
		}
	}
	return out
}

func t42EamTxLock(tx *gorm.DB) *gorm.DB {
	if tx.Dialector.Name() != "sqlite" {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

// ---------------------------------------------------------------- 路由注册

func (h *H) registerT42EamOps(a *gin.RouterGroup) {
	if h != nil && h.DB != nil {
		if err := h.DB.AutoMigrate(&T42EamOverhaul{}, &T42EamSpareAbc{}, &T42EamSpecialLock{}); err != nil {
			fmt.Println("t42 eam ops automigrate:", err)
		}
	}
	g := a.Group("/biz/t42-eam", h.bizAudit(), h.bizLoad(), bizMenuGuard("equip"))
	needApprove := bizNeedAny("equip.inspect.edit", "finance.approve")
	needWrite := bizNeedAny("equip.spare.txn", "equip.inspect.edit")

	// 大中小修预算决算
	bizR(g, "GET", "/overhauls", "大中小修工程列表", h.t42EamOverhaulList)
	bizR(g, "POST", "/overhauls", "新建大中小修工程", needWrite, h.t42EamOverhaulCreate)
	bizR(g, "PUT", "/overhauls/:id", "更新大中小修工程", needWrite, h.t42EamOverhaulUpdate)
	bizR(g, "POST", "/overhauls/:id/budget", "提交大中小修预算", needWrite, h.t42EamOverhaulBudget)
	bizR(g, "POST", "/overhauls/:id/approve", "审批大中小修预算", needApprove, h.t42EamOverhaulApprove)
	bizR(g, "POST", "/overhauls/:id/start", "大中小修开工（含特检锁票门禁）", needWrite, h.t42EamOverhaulStart)
	bizR(g, "POST", "/overhauls/:id/accept", "大中小修竣工验收", needApprove, h.t42EamOverhaulAccept)
	bizR(g, "POST", "/overhauls/:id/overbudget-approve", "超概决算审批放行", needApprove, h.t42EamOverhaulOverBudgetApprove)
	bizR(g, "POST", "/overhauls/:id/settle", "大中小修决算（含超10%门禁）", needApprove, h.t42EamOverhaulSettle)

	// 备件 ABC 分类盘点调库
	bizR(g, "GET", "/materials", "备件盘点可选物资", h.t42EamMaterialOptions)
	bizR(g, "GET", "/abc-counts", "备件ABC盘点列表", h.t42EamAbcList)
	bizR(g, "POST", "/abc-counts", "新建备件ABC盘点单", needWrite, h.t42EamAbcCreate)
	bizR(g, "PUT", "/abc-counts/:id", "修改备件ABC盘点单", needWrite, h.t42EamAbcUpdate)
	bizR(g, "POST", "/abc-counts/:id/count", "录入ABC实盘数量", needWrite, h.t42EamAbcCount)
	bizR(g, "POST", "/abc-counts/:id/apply", "ABC盘点过账调库", needApprove, h.t42EamAbcApply)

	// 特种设备超期锁票联动
	bizR(g, "POST", "/permits/precheck", "特种设备超期锁票预检", needWrite, h.t42EamPermitPrecheck)
	bizR(g, "GET", "/special-equips", "厂站特种设备定检状态", h.t42EamSpecialEquipSummary)
	bizR(g, "GET", "/locks", "特种设备锁票审计台账", h.t42EamLockList)
	bizR(g, "POST", "/locks/:id/unlock", "特种设备复检后解锁", needApprove, h.t42EamLockUnlock)
}

// ---------------------------------------------------------------- 特种设备超期锁票核心

// t42EamSpecialEquipLockMsg 检查指定厂站和作业区域是否存在定检超期的特种设备。
// 若表不存在或无过期匹配设备，返回 ("", nil)；否则返回中文拦截提示及首个命中的过期设备指针。
func (h *H) t42EamSpecialEquipLockMsg(plantID uint, workArea string, now time.Time) (string, *T41EamSpecialEquip) {
	if h == nil || h.DB == nil || plantID == 0 || !h.DB.Migrator().HasTable(&T41EamSpecialEquip{}) {
		return "", nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	var equips []T41EamSpecialEquip
	if err := h.DB.Where("plant_id = ?", plantID).Order("next_inspect_at asc, id asc").Find(&equips).Error; err != nil {
		return "", nil
	}
	wa := strings.TrimSpace(workArea)
	for i := range equips {
		eq := equips[i]
		expired := eq.Status == "expired" || (!eq.NextInspectAt.IsZero() && eq.NextInspectAt.Before(now))
		if !expired {
			continue
		}
		if t42EamMatchWorkArea(eq, wa) {
			return fmt.Sprintf("特种设备定检超期锁票：%s(%s) 已超检定有效期，禁止作业开工/审批", eq.EquipName, eq.EquipCode), &eq
		}
	}
	return "", nil
}

func t42EamMatchWorkArea(eq T41EamSpecialEquip, workArea string) bool {
	if workArea == "" {
		return true
	}
	waLow := strings.ToLower(workArea)
	for _, field := range []string{eq.EquipName, eq.EquipCode, eq.SpecCategory} {
		fLow := strings.ToLower(strings.TrimSpace(field))
		if fLow != "" && (strings.Contains(waLow, fLow) || strings.Contains(fLow, waLow)) {
			return true
		}
	}
	for _, kw := range t42EamSpecAreaKeywords[eq.SpecCategory] {
		if strings.Contains(waLow, strings.ToLower(kw)) {
			return true
		}
	}
	// 对设备名称提取连续 2 字中文词元匹配作业区域（如“臭氧接触氧化压力储罐”与“臭氧车间”）
	nameRunes := t42EamCjkRunes(eq.EquipName)
	for i := 0; i+1 < len(nameRunes); i++ {
		tok := string(nameRunes[i : i+2])
		if t42EamGenericTokens[tok] {
			continue
		}
		if strings.Contains(workArea, tok) {
			return true
		}
	}
	return false
}

func t42EamCjkRunes(s string) []rune {
	var out []rune
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			out = append(out, r)
		}
	}
	return out
}

func (h *H) t42EamRecordLock(tx *gorm.DB, plantID uint, eq *T41EamSpecialEquip, workArea, permitCode, reason string) (T42EamSpecialLock, error) {
	now := time.Now()
	row := T42EamSpecialLock{
		LockCode:       t42EamCode("LOCK"),
		PlantID:        plantID,
		SpecialEquipID: eq.ID,
		EquipCode:      eq.EquipCode,
		EquipName:      eq.EquipName,
		WorkArea:       t42EamClip(workArea, 128),
		PermitCode:     t42EamClip(permitCode, 64),
		NextInspectAt:  eq.NextInspectAt,
		LockReason:     t42EamClip(reason, 500),
		Status:         "locked",
		TriggeredAt:    now,
	}
	if err := tx.Create(&row).Error; err != nil {
		return T42EamSpecialLock{}, err
	}
	return row, nil
}

func (h *H) t42EamPermitPrecheck(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	var in struct {
		PlantID    uint   `json:"plantId"`
		WorkArea   string `json:"workArea"`
		PermitCode string `json:"permitCode"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if !t42EamAllowPlant(c, in.PlantID) {
		return
	}
	workArea := strings.TrimSpace(in.WorkArea)
	permitCode := strings.TrimSpace(in.PermitCode)
	if msg, eq := h.t42EamSpecialEquipLockMsg(in.PlantID, workArea, time.Now()); msg != "" && eq != nil {
		_, _ = h.t42EamRecordLock(h.DB, in.PlantID, eq, workArea, permitCode, msg)
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	resp.OK(c, gin.H{
		"allowed":    true,
		"plantId":    in.PlantID,
		"workArea":   workArea,
		"permitCode": permitCode,
		"message":    "特种设备定检状态正常，允许作业审批与开工",
	})
}

func (h *H) t42EamSpecialEquipSummary(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	ids := bizGet(c).sc.PlantIDs
	if len(ids) == 0 || !h.DB.Migrator().HasTable(&T41EamSpecialEquip{}) {
		resp.OK(c, gin.H{"list": []T41EamSpecialEquip{}, "expiredCount": 0})
		return
	}
	q := h.DB.Model(&T41EamSpecialEquip{}).Where("plant_id IN ?", ids)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 || !bizHasPlant(bizGet(c).sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站特种设备")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	var rows []T41EamSpecialEquip
	q.Order("next_inspect_at asc, id asc").Limit(300).Find(&rows)
	now := time.Now()
	expiredCount := 0
	for i := range rows {
		if rows[i].Status == "expired" || (!rows[i].NextInspectAt.IsZero() && rows[i].NextInspectAt.Before(now)) {
			rows[i].Status = "expired"
			expiredCount++
		}
	}
	resp.OK(c, gin.H{"list": rows, "expiredCount": expiredCount, "plantNames": t42EamPlantMap(h, ids)})
}

func (h *H) t42EamLockList(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	ids := bizGet(c).sc.PlantIDs
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []T42EamSpecialLock{}, "total": 0, "stats": gin.H{}})
		return
	}
	q := h.DB.Model(&T42EamSpecialLock{}).Where("plant_id IN ?", ids)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 || !bizHasPlant(bizGet(c).sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站锁票日志")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(lock_code LIKE ? OR equip_code LIKE ? OR equip_name LIKE ? OR work_area LIKE ? OR permit_code LIKE ?)", lk, lk, lk, lk, lk)
	}
	var total, lockedN, unlockedN int64
	q.Session(&gorm.Session{}).Count(&total)
	q.Session(&gorm.Session{}).Where("status = ?", "locked").Count(&lockedN)
	q.Session(&gorm.Session{}).Where("status = ?", "unlocked").Count(&unlockedN)

	p, s := bizPageArgs(c)
	var rows []T42EamSpecialLock
	q.Order("triggered_at desc, id desc").Offset((p - 1) * s).Limit(s).Find(&rows)
	names := t42EamPlantMap(h, ids)
	for i := range rows {
		rows[i].PlantName = names[rows[i].PlantID]
		rows[i].StatusName = t42EamLockStatusName[rows[i].Status]
	}
	resp.OK(c, gin.H{
		"list":  rows,
		"total": total,
		"stats": gin.H{"total": total, "locked": lockedN, "unlocked": unlockedN},
	})
}

func (h *H) t42EamLockUnlock(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	id, ok := t42EamID(c)
	if !ok {
		return
	}
	var row T42EamSpecialLock
	if h.DB.Limit(1).Find(&row, id); row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "锁票记录不存在或无权操作")
		return
	}
	if row.Status == "unlocked" {
		resp.Fail(c, http.StatusBadRequest, "该锁票记录已解锁")
		return
	}
	if h.DB.Migrator().HasTable(&T41EamSpecialEquip{}) && row.SpecialEquipID > 0 {
		var eq T41EamSpecialEquip
		if h.DB.Limit(1).Find(&eq, row.SpecialEquipID); eq.ID > 0 {
			now := time.Now()
			if eq.Status == "expired" || (!eq.NextInspectAt.IsZero() && eq.NextInspectAt.Before(now)) {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("关联特种设备 %s(%s) 定检仍处于超期状态，请先完成定检复验后再解锁", eq.EquipName, eq.EquipCode))
				return
			}
		}
	}
	row.Status = "unlocked"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "解锁失败")
		return
	}
	row.PlantName = t42EamPlantMap(h, []uint{row.PlantID})[row.PlantID]
	row.StatusName = t42EamLockStatusName[row.Status]
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 大中小修预算决算

func t42EamDecorateOverhaul(row *T42EamOverhaul, names map[uint]string) {
	row.PlantName = names[row.PlantID]
	row.StatusName = t42EamOverhaulStatusName[row.Status]
	if row.BudgetYuan > 0 && (row.FinalAccountYuan > 0 || row.Status == "accepted" || row.Status == "settled") {
		v := t42EamRound2((row.FinalAccountYuan - row.BudgetYuan) / row.BudgetYuan * 100)
		row.VariancePct = &v
	}
}

func (h *H) t42EamLoadOverhaul(c *gin.Context) (T42EamOverhaul, bool) {
	id, ok := t42EamID(c)
	if !ok {
		return T42EamOverhaul{}, false
	}
	var row T42EamOverhaul
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "大中小修工程不存在或无权操作")
		return T42EamOverhaul{}, false
	}
	return row, true
}

func (h *H) t42EamOverhaulList(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	ids := bizGet(c).sc.PlantIDs
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []T42EamOverhaul{}, "total": 0, "stats": gin.H{}})
		return
	}
	q := h.DB.Model(&T42EamOverhaul{}).Where("plant_id IN ?", ids)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 || !bizHasPlant(bizGet(c).sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站维修工程")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if lv := strings.TrimSpace(c.Query("repairLevel")); lv != "" {
		q = q.Where("repair_level = ?", lv)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(order_code LIKE ? OR title LIKE ? OR equip_name LIKE ? OR vendor_name LIKE ?)", lk, lk, lk, lk)
	}
	var all []T42EamOverhaul
	q.Session(&gorm.Session{}).Order("id desc").Find(&all)
	var totalBudget, totalFinal float64
	var settledN, executingN, overBudgetN int
	for _, r := range all {
		totalBudget += r.BudgetYuan
		totalFinal += r.FinalAccountYuan
		if r.Status == "settled" {
			settledN++
		}
		if r.Status == "executing" || r.Status == "accepted" {
			executingN++
		}
		if r.BudgetYuan > 0 && r.FinalAccountYuan > r.BudgetYuan*t42EamOverBudgetTolerance+1e-6 {
			overBudgetN++
		}
	}

	p, s := bizPageArgs(c)
	var rows []T42EamOverhaul
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&rows)
	names := t42EamPlantMap(h, ids)
	for i := range rows {
		t42EamDecorateOverhaul(&rows[i], names)
	}
	resp.OK(c, gin.H{
		"list":  rows,
		"total": int64(len(all)),
		"stats": gin.H{
			"total":           len(all),
			"settled":         settledN,
			"executing":       executingN,
			"overBudgetCount": overBudgetN,
			"totalBudgetYuan": t42EamRound2(totalBudget),
			"totalFinalYuan":  t42EamRound2(totalFinal),
		},
	})
}

func (h *H) t42EamOverhaulCreate(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	var in struct {
		OrderCode   string  `json:"orderCode"`
		PlantID     uint    `json:"plantId"`
		RepairLevel string  `json:"repairLevel"`
		Title       string  `json:"title"`
		EquipName   string  `json:"equipName"`
		VendorName  string  `json:"vendorName"`
		BudgetYuan  float64 `json:"budgetYuan"`
		WorkOrderID uint    `json:"workOrderId"`
		Status      string  `json:"status"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if !t42EamAllowPlant(c, in.PlantID) {
		return
	}
	if strings.TrimSpace(in.Status) != "" && strings.TrimSpace(in.Status) != "draft" {
		resp.Fail(c, http.StatusBadRequest, "新建大中小修工程必须从草稿(draft)状态发起，严禁跳步")
		return
	}
	lv := strings.TrimSpace(in.RepairLevel)
	if !t42EamRepairLevels[lv] {
		resp.Fail(c, http.StatusBadRequest, "修别仅支持：大修、中修、小修")
		return
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		resp.Fail(c, http.StatusBadRequest, "请填写工程名称")
		return
	}
	if in.BudgetYuan < 0 {
		resp.Fail(c, http.StatusBadRequest, "预算金额不能为负数")
		return
	}
	code := strings.TrimSpace(in.OrderCode)
	if code == "" {
		code = t42EamCode("OH")
	}
	row := T42EamOverhaul{
		OrderCode:   t42EamClip(code, 64),
		PlantID:     in.PlantID,
		RepairLevel: lv,
		Title:       t42EamClip(title, 255),
		EquipName:   t42EamClip(in.EquipName, 128),
		VendorName:  t42EamClip(in.VendorName, 128),
		BudgetYuan:  t42EamRound2(in.BudgetYuan),
		Status:      "draft",
		WorkOrderID: in.WorkOrderID,
		Creator:     t42EamClip(t42EamActor(c), 64),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "维修工程编号重复或保存失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamOverhaulUpdate(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status == "settled" {
		resp.Fail(c, http.StatusBadRequest, "已决算归档的维修工程禁止修改")
		return
	}
	var in struct {
		RepairLevel        *string  `json:"repairLevel"`
		Title              *string  `json:"title"`
		EquipName          *string  `json:"equipName"`
		VendorName         *string  `json:"vendorName"`
		BudgetYuan         *float64 `json:"budgetYuan"`
		FinalAccountYuan   *float64 `json:"finalAccountYuan"`
		OverBudgetApproved *bool    `json:"overBudgetApproved"`
		OverApproveRef     *string  `json:"overApproveRef"`
		Status             *string  `json:"status"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if in.Status != nil {
		next := strings.TrimSpace(*in.Status)
		if next != "" && next != row.Status {
			if t42EamOverhaulNext[row.Status] != next {
				resp.Fail(c, http.StatusBadRequest, fmt.Sprintf("维修状态流转严禁跳步：当前 %s 不能直接跳转至 %s", row.Status, next))
				return
			}
			// 若通过 PUT 请求推进到关键门禁节点，统一复用门禁校验
			if next == "executing" {
				if msg, eq := h.t42EamCheckAndRecordOverhaulLock(row, row.EquipName); msg != "" && eq != nil {
					resp.Fail(c, http.StatusBadRequest, msg)
					return
				}
			}
			if next == "settled" {
				finalAmt := row.FinalAccountYuan
				if in.FinalAccountYuan != nil {
					finalAmt = *in.FinalAccountYuan
				}
				approved := row.OverBudgetApproved
				if in.OverBudgetApproved != nil {
					approved = *in.OverBudgetApproved
				}
				if msg := t42EamOverBudgetErr(row.BudgetYuan, finalAmt, approved); msg != "" {
					resp.Fail(c, http.StatusBadRequest, msg)
					return
				}
				now := time.Now()
				row.SettledAt = &now
			}
			row.Status = next
		}
	}
	if in.RepairLevel != nil {
		lv := strings.TrimSpace(*in.RepairLevel)
		if !t42EamRepairLevels[lv] {
			resp.Fail(c, http.StatusBadRequest, "修别仅支持：大修、中修、小修")
			return
		}
		row.RepairLevel = lv
	}
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			resp.Fail(c, http.StatusBadRequest, "工程名称不能为空")
			return
		}
		row.Title = t42EamClip(t, 255)
	}
	if in.EquipName != nil {
		row.EquipName = t42EamClip(*in.EquipName, 128)
	}
	if in.VendorName != nil {
		row.VendorName = t42EamClip(*in.VendorName, 128)
	}
	if in.BudgetYuan != nil {
		if *in.BudgetYuan < 0 {
			resp.Fail(c, http.StatusBadRequest, "预算金额不能为负数")
			return
		}
		row.BudgetYuan = t42EamRound2(*in.BudgetYuan)
	}
	if in.FinalAccountYuan != nil {
		if *in.FinalAccountYuan < 0 {
			resp.Fail(c, http.StatusBadRequest, "决算金额不能为负数")
			return
		}
		row.FinalAccountYuan = t42EamRound2(*in.FinalAccountYuan)
	}
	if in.OverApproveRef != nil {
		row.OverApproveRef = t42EamClip(*in.OverApproveRef, 128)
	}
	if in.OverBudgetApproved != nil {
		if *in.OverBudgetApproved && strings.TrimSpace(row.OverApproveRef) == "" {
			resp.Fail(c, http.StatusBadRequest, "超概审批放行必须填写审批文号")
			return
		}
		row.OverBudgetApproved = *in.OverBudgetApproved
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新工程台账失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamOverhaulBudget(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status != "draft" {
		resp.Fail(c, http.StatusBadRequest, "仅草稿(draft)状态的工程可提交预算，禁止跳步")
		return
	}
	var in struct {
		BudgetYuan *float64 `json:"budgetYuan"`
		VendorName string   `json:"vendorName"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if in.BudgetYuan != nil {
		row.BudgetYuan = t42EamRound2(*in.BudgetYuan)
	}
	if row.BudgetYuan <= 0 {
		resp.Fail(c, http.StatusBadRequest, "预算金额必须大于 0")
		return
	}
	if v := strings.TrimSpace(in.VendorName); v != "" {
		row.VendorName = t42EamClip(v, 128)
	}
	row.Status = "budgeted"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "提交预算失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamOverhaulApprove(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status != "budgeted" {
		resp.Fail(c, http.StatusBadRequest, "仅已编预算(budgeted)状态的工程可审批，禁止跳步")
		return
	}
	var in struct {
		Approver string `json:"approver"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	approver := strings.TrimSpace(in.Approver)
	if approver == "" {
		approver = t42EamActor(c)
	}
	row.Approver = t42EamClip(approver, 64)
	row.Status = "approved"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "工程审批失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamCheckAndRecordOverhaulLock(row T42EamOverhaul, workArea string) (string, *T41EamSpecialEquip) {
	area := strings.TrimSpace(workArea)
	if area == "" {
		area = strings.TrimSpace(row.EquipName)
	}
	now := time.Now()
	msg, eq := h.t42EamSpecialEquipLockMsg(row.PlantID, area, now)
	if msg == "" && area != "" && strings.TrimSpace(row.Title) != "" {
		msg, eq = h.t42EamSpecialEquipLockMsg(row.PlantID, row.Title, now)
	}
	if msg != "" && eq != nil {
		if area == "" {
			area = eq.EquipName
		}
		_, _ = h.t42EamRecordLock(h.DB, row.PlantID, eq, area, row.OrderCode, msg)
		return msg, eq
	}
	return "", nil
}

func (h *H) t42EamOverhaulStart(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status != "approved" {
		resp.Fail(c, http.StatusBadRequest, "仅已审批(approved)状态的工程可推进开工，禁止跳步")
		return
	}
	var in struct {
		WorkArea string `json:"workArea"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if msg, eq := h.t42EamCheckAndRecordOverhaulLock(row, in.WorkArea); msg != "" && eq != nil {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	row.Status = "executing"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "开工流转失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamOverhaulAccept(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status != "executing" {
		resp.Fail(c, http.StatusBadRequest, "仅施工中(executing)状态的工程可竣工验收，禁止跳步")
		return
	}
	var in struct {
		FinalAccountYuan *float64 `json:"finalAccountYuan"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if in.FinalAccountYuan != nil {
		if *in.FinalAccountYuan < 0 {
			resp.Fail(c, http.StatusBadRequest, "决算金额不能为负数")
			return
		}
		row.FinalAccountYuan = t42EamRound2(*in.FinalAccountYuan)
	}
	row.Status = "accepted"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "竣工验收失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamOverhaulOverBudgetApprove(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status == "settled" {
		resp.Fail(c, http.StatusBadRequest, "工程已决算，无需重复超概放行")
		return
	}
	var in struct {
		OverApproveRef string `json:"overApproveRef"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	ref := strings.TrimSpace(in.OverApproveRef)
	if ref == "" {
		resp.Fail(c, http.StatusBadRequest, "超概审批放行必须填写审批文号")
		return
	}
	row.OverBudgetApproved = true
	row.OverApproveRef = t42EamClip(ref, 128)
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "保存超概放行失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func t42EamOverBudgetErr(budgetYuan, finalYuan float64, approved bool) string {
	limit := t42EamRound2(budgetYuan * t42EamOverBudgetTolerance)
	if finalYuan > budgetYuan*t42EamOverBudgetTolerance+1e-6 && !approved {
		return fmt.Sprintf("决算超预算硬门禁拦截：决算金额 %.2f 元超过预算 %.2f 元的 10%%（上限 %.2f 元），且未取得超概审批放行", finalYuan, budgetYuan, limit)
	}
	return ""
}

func (h *H) t42EamOverhaulSettle(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadOverhaul(c)
	if !ok {
		return
	}
	if row.Status != "accepted" {
		resp.Fail(c, http.StatusBadRequest, "仅已验收(accepted)状态的工程可决算，禁止跳步")
		return
	}
	var in struct {
		FinalAccountYuan   *float64 `json:"finalAccountYuan"`
		OverBudgetApproved *bool    `json:"overBudgetApproved"`
		OverApproveRef     string   `json:"overApproveRef"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	finalAmt := row.FinalAccountYuan
	if in.FinalAccountYuan != nil {
		if *in.FinalAccountYuan < 0 {
			resp.Fail(c, http.StatusBadRequest, "决算金额不能为负数")
			return
		}
		finalAmt = t42EamRound2(*in.FinalAccountYuan)
	}
	overApproved := row.OverBudgetApproved
	overRef := row.OverApproveRef
	if ref := strings.TrimSpace(in.OverApproveRef); ref != "" {
		overRef = t42EamClip(ref, 128)
	}
	if in.OverBudgetApproved != nil {
		if *in.OverBudgetApproved && strings.TrimSpace(overRef) == "" {
			resp.Fail(c, http.StatusBadRequest, "勾选超概放行时必须填写审批文号")
			return
		}
		overApproved = *in.OverBudgetApproved
	}
	if msg := t42EamOverBudgetErr(row.BudgetYuan, finalAmt, overApproved); msg != "" {
		resp.Fail(c, http.StatusBadRequest, msg)
		return
	}
	now := time.Now()
	row.FinalAccountYuan = finalAmt
	row.OverBudgetApproved = overApproved
	row.OverApproveRef = overRef
	row.Status = "settled"
	row.SettledAt = &now
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "决算保存失败")
		return
	}
	t42EamDecorateOverhaul(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

// ---------------------------------------------------------------- 备件 ABC 分类盘点调库

func t42EamNormalizeAbcClass(raw string) (string, bool) {
	v, ok := t42EamAbcClassAlias[strings.TrimSpace(raw)]
	return v, ok
}

func t42EamDecorateAbc(row *T42EamSpareAbc, names map[uint]string) {
	row.PlantName = names[row.PlantID]
	row.StatusName = t42EamAbcStatusName[row.Status]
	row.DiffValueYuan = t42EamRound2(row.DiffQty * row.UnitCostYuan)
}

func (h *H) t42EamMaterialOptions(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	ids := bizGet(c).sc.PlantIDs
	if len(ids) == 0 || !h.DB.Migrator().HasTable(&BizMaterial{}) {
		resp.OK(c, gin.H{"list": []BizMaterial{}})
		return
	}
	q := h.DB.Model(&BizMaterial{}).Where("plant_id IN ?", ids)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 || !bizHasPlant(bizGet(c).sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站备件")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	var mats []BizMaterial
	q.Order("CASE WHEN category = '备品备件' THEN 0 ELSE 1 END, plant_id, id").Limit(300).Find(&mats)
	names := t42EamPlantMap(h, ids)
	for i := range mats {
		mats[i].PlantName = names[mats[i].PlantID]
		mats[i].Warn = mats[i].SafeStock > 0 && mats[i].Stock < mats[i].SafeStock
	}
	resp.OK(c, gin.H{"list": mats})
}

func (h *H) t42EamAbcList(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	ids := bizGet(c).sc.PlantIDs
	if len(ids) == 0 {
		resp.OK(c, gin.H{"list": []T42EamSpareAbc{}, "total": 0, "stats": gin.H{}, "byClass": []gin.H{}})
		return
	}
	q := h.DB.Model(&T42EamSpareAbc{}).Where("plant_id IN ?", ids)
	if pidStr := strings.TrimSpace(c.Query("plantId")); pidStr != "" {
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 || !bizHasPlant(bizGet(c).sc, uint(pid)) {
			resp.Fail(c, http.StatusForbidden, "无权查看该厂站 ABC 盘点单")
			return
		}
		q = q.Where("plant_id = ?", pid)
	}
	if cls := strings.TrimSpace(c.Query("abcClass")); cls != "" {
		if norm, ok := t42EamNormalizeAbcClass(cls); ok {
			cls = norm
		}
		q = q.Where("abc_class = ?", cls)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	if kw := strings.TrimSpace(c.Query("kw")); kw != "" {
		lk := "%" + kw + "%"
		q = q.Where("(count_code LIKE ? OR material_code LIKE ? OR material_name LIKE ? OR reason LIKE ?)", lk, lk, lk, lk)
	}

	var all []T42EamSpareAbc
	q.Session(&gorm.Session{}).Order("id desc").Find(&all)

	classes := []string{"A类(核心关键)", "B类(常规消耗)", "C类(低值易耗)"}
	type classAgg struct {
		Count     int
		Applied   int
		BookVal   float64
		ActualVal float64
		DiffVal   float64
	}
	aggMap := map[string]*classAgg{}
	for _, cls := range classes {
		aggMap[cls] = &classAgg{}
	}
	appliedN := 0
	totalDiffVal := 0.0
	for _, r := range all {
		a := aggMap[r.AbcClass]
		if a == nil {
			a = &classAgg{}
			aggMap[r.AbcClass] = a
		}
		a.Count++
		if r.Status == "applied" {
			appliedN++
			a.Applied++
		}
		a.BookVal += r.BookQty * r.UnitCostYuan
		a.ActualVal += r.ActualQty * r.UnitCostYuan
		dv := r.DiffQty * r.UnitCostYuan
		a.DiffVal += dv
		totalDiffVal += dv
	}
	byClass := make([]gin.H, 0, len(classes))
	for _, cls := range classes {
		a := aggMap[cls]
		byClass = append(byClass, gin.H{
			"abcClass":       cls,
			"count":          a.Count,
			"applied":        a.Applied,
			"bookValueYuan":  t42EamRound2(a.BookVal),
			"actualValueYuan": t42EamRound2(a.ActualVal),
			"diffValueYuan":  t42EamRound2(a.DiffVal),
		})
	}

	p, s := bizPageArgs(c)
	var rows []T42EamSpareAbc
	q.Order("id desc").Offset((p - 1) * s).Limit(s).Find(&rows)
	names := t42EamPlantMap(h, ids)
	for i := range rows {
		t42EamDecorateAbc(&rows[i], names)
	}
	resp.OK(c, gin.H{
		"list":    rows,
		"total":   int64(len(all)),
		"byClass": byClass,
		"stats": gin.H{
			"total":         len(all),
			"applied":       appliedN,
			"pending":       len(all) - appliedN,
			"classA":        aggMap["A类(核心关键)"].Count,
			"classB":        aggMap["B类(常规消耗)"].Count,
			"classC":        aggMap["C类(低值易耗)"].Count,
			"totalDiffYuan": t42EamRound2(totalDiffVal),
		},
	})
}

func (h *H) t42EamAbcCreate(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	var in struct {
		CountCode    string   `json:"countCode"`
		PlantID      uint     `json:"plantId"`
		MaterialID   uint     `json:"materialId"`
		AbcClass     string   `json:"abcClass"`
		ActualQty    *float64 `json:"actualQty"`
		UnitCostYuan *float64 `json:"unitCostYuan"`
		Reason       string   `json:"reason"`
		Counter      string   `json:"counter"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if !t42EamAllowPlant(c, in.PlantID) {
		return
	}
	cls, ok := t42EamNormalizeAbcClass(in.AbcClass)
	if !ok {
		resp.Fail(c, http.StatusBadRequest, "ABC 分类仅支持 A类(核心关键)、B类(常规消耗)、C类(低值易耗)")
		return
	}
	if in.MaterialID == 0 || !h.DB.Migrator().HasTable(&BizMaterial{}) {
		resp.Fail(c, http.StatusBadRequest, "请选择盘点备件物资")
		return
	}
	var mat BizMaterial
	if h.DB.Limit(1).Find(&mat, in.MaterialID); mat.ID == 0 {
		resp.Fail(c, http.StatusNotFound, "备件物资不存在")
		return
	}
	if mat.PlantID != in.PlantID {
		resp.Fail(c, http.StatusBadRequest, "备件物资与所选厂站不匹配")
		return
	}
	status := "draft"
	actualQty := mat.Stock
	diffQty := 0.0
	if in.ActualQty != nil {
		if *in.ActualQty < 0 {
			resp.Fail(c, http.StatusBadRequest, "实盘数量不能为负数")
			return
		}
		actualQty = t42EamRound2(*in.ActualQty)
		diffQty = t42EamRound2(actualQty - mat.Stock)
		status = "counted"
	}
	unitCost := mat.Price
	if in.UnitCostYuan != nil && *in.UnitCostYuan >= 0 {
		unitCost = t42EamRound2(*in.UnitCostYuan)
	}
	counter := strings.TrimSpace(in.Counter)
	if counter == "" {
		counter = t42EamActor(c)
	}
	code := strings.TrimSpace(in.CountCode)
	if code == "" {
		code = t42EamCode("ABC")
	}
	row := T42EamSpareAbc{
		CountCode:    t42EamClip(code, 64),
		PlantID:      in.PlantID,
		MaterialID:   mat.ID,
		MaterialCode: t42EamClip(mat.Code, 64),
		MaterialName: t42EamClip(mat.Name, 128),
		AbcClass:     cls,
		BookQty:      t42EamRound2(mat.Stock),
		ActualQty:    actualQty,
		DiffQty:      diffQty,
		UnitCostYuan: unitCost,
		Reason:       t42EamClip(in.Reason, 500),
		Status:       status,
		Counter:      t42EamClip(counter, 64),
	}
	if err := h.DB.Create(&row).Error; err != nil {
		resp.Fail(c, http.StatusBadRequest, "盘点单号重复或保存失败")
		return
	}
	t42EamDecorateAbc(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamLoadAbc(c *gin.Context) (T42EamSpareAbc, bool) {
	id, ok := t42EamID(c)
	if !ok {
		return T42EamSpareAbc{}, false
	}
	var row T42EamSpareAbc
	h.DB.Limit(1).Find(&row, id)
	if row.ID == 0 || !bizHasPlant(bizGet(c).sc, row.PlantID) {
		resp.Fail(c, http.StatusNotFound, "ABC 盘点单不存在或无权操作")
		return T42EamSpareAbc{}, false
	}
	return row, true
}

func (h *H) t42EamAbcUpdate(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadAbc(c)
	if !ok {
		return
	}
	if row.Status == "applied" {
		resp.Fail(c, http.StatusBadRequest, "已过账调库的盘点单禁止修改")
		return
	}
	var in struct {
		AbcClass     *string  `json:"abcClass"`
		ActualQty    *float64 `json:"actualQty"`
		UnitCostYuan *float64 `json:"unitCostYuan"`
		Reason       *string  `json:"reason"`
		Counter      *string  `json:"counter"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if in.AbcClass != nil {
		cls, ok := t42EamNormalizeAbcClass(*in.AbcClass)
		if !ok {
			resp.Fail(c, http.StatusBadRequest, "ABC 分类无效")
			return
		}
		row.AbcClass = cls
	}
	if in.ActualQty != nil {
		if *in.ActualQty < 0 {
			resp.Fail(c, http.StatusBadRequest, "实盘数量不能为负数")
			return
		}
		row.ActualQty = t42EamRound2(*in.ActualQty)
		row.DiffQty = t42EamRound2(row.ActualQty - row.BookQty)
		row.Status = "counted"
	}
	if in.UnitCostYuan != nil && *in.UnitCostYuan >= 0 {
		row.UnitCostYuan = t42EamRound2(*in.UnitCostYuan)
	}
	if in.Reason != nil {
		row.Reason = t42EamClip(*in.Reason, 500)
	}
	if in.Counter != nil && strings.TrimSpace(*in.Counter) != "" {
		row.Counter = t42EamClip(*in.Counter, 64)
	}
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "更新 ABC 盘点单失败")
		return
	}
	t42EamDecorateAbc(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamAbcCount(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	row, ok := h.t42EamLoadAbc(c)
	if !ok {
		return
	}
	if row.Status == "applied" {
		resp.Fail(c, http.StatusBadRequest, "已过账调库的盘点单不能重新录入实盘")
		return
	}
	var in struct {
		ActualQty *float64 `json:"actualQty"`
		Reason    string   `json:"reason"`
		Counter   string   `json:"counter"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	if in.ActualQty == nil {
		resp.Fail(c, http.StatusBadRequest, "请填写实盘数量")
		return
	}
	if *in.ActualQty < 0 {
		resp.Fail(c, http.StatusBadRequest, "实盘数量不能为负数")
		return
	}
	row.ActualQty = t42EamRound2(*in.ActualQty)
	row.DiffQty = t42EamRound2(row.ActualQty - row.BookQty)
	if r := strings.TrimSpace(in.Reason); r != "" {
		row.Reason = t42EamClip(r, 500)
	}
	if ct := strings.TrimSpace(in.Counter); ct != "" {
		row.Counter = t42EamClip(ct, 64)
	} else if row.Counter == "" {
		row.Counter = t42EamClip(t42EamActor(c), 64)
	}
	row.Status = "counted"
	if err := h.DB.Save(&row).Error; err != nil {
		resp.Fail(c, http.StatusInternalServerError, "录入实盘失败")
		return
	}
	t42EamDecorateAbc(&row, t42EamPlantMap(h, []uint{row.PlantID}))
	resp.OK(c, row)
}

func (h *H) t42EamAbcApply(c *gin.Context) {
	if !t42EamReady(c, h) {
		return
	}
	id, ok := t42EamID(c)
	if !ok {
		return
	}
	var in struct {
		ActualQty *float64 `json:"actualQty"`
		Reason    string   `json:"reason"`
	}
	if !t42EamBind(c, &in) {
		return
	}
	b := bizGet(c)
	actor := t42EamClip(t42EamActor(c), 64)

	var (
		rec     T42EamSpareAbc
		txn     BizMaterialTxn
		afterM  BizMaterial
	)
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := t42EamTxLock(tx).First(&rec, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return t42EamErr{Code: http.StatusNotFound, Msg: "ABC 盘点单不存在"}
			}
			return err
		}
		if !bizHasPlant(b.sc, rec.PlantID) {
			return t42EamErr{Code: http.StatusForbidden, Msg: "无权过账该厂站盘点单"}
		}
		if rec.Status == "applied" {
			return t42EamErr{Code: http.StatusBadRequest, Msg: "该 ABC 盘点单已完成过账调库，禁止重复过账"}
		}
		if in.ActualQty != nil {
			rec.ActualQty = t42EamRound2(*in.ActualQty)
		}
		if rec.ActualQty < 0 {
			return t42EamErr{Code: http.StatusBadRequest, Msg: "实盘数量不能为负数，禁止过账调库"}
		}
		if r := strings.TrimSpace(in.Reason); r != "" {
			rec.Reason = t42EamClip(r, 500)
		}
		if rec.MaterialID == 0 || !tx.Migrator().HasTable(&BizMaterial{}) {
			return t42EamErr{Code: http.StatusBadRequest, Msg: "盘点单未关联有效物资台账"}
		}

		var mat BizMaterial
		if err := t42EamTxLock(tx).First(&mat, rec.MaterialID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return t42EamErr{Code: http.StatusNotFound, Msg: "关联备件物资不存在"}
			}
			return err
		}
		if mat.PlantID != rec.PlantID {
			return t42EamErr{Code: http.StatusBadRequest, Msg: "盘点单与物资所属厂站不一致"}
		}

		diff := t42EamRound2(rec.ActualQty - rec.BookQty)
		kind := "in"
		qty := diff
		if diff < 0 {
			kind = "out"
			qty = -diff
			if mat.Stock < qty {
				return t42EamErr{
					Code: http.StatusBadRequest,
					Msg:  fmt.Sprintf("库存不足无法盘亏调减：「%s」当前库存 %.2f %s，需调减 %.2f %s", mat.Name, mat.Stock, mat.Unit, qty, mat.Unit),
				}
			}
			res := tx.Model(&BizMaterial{}).Where("id = ? AND stock >= ?", mat.ID, qty).Update("stock", gorm.Expr("stock - ?", qty))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return t42EamErr{Code: http.StatusBadRequest, Msg: "并发扣减后库存不足，无法完成盘亏调减"}
			}
		} else if qty > 0 {
			if err := tx.Model(&BizMaterial{}).Where("id = ?", mat.ID).Update("stock", gorm.Expr("stock + ?", qty)).Error; err != nil {
				return err
			}
		}

		if err := tx.First(&afterM, mat.ID).Error; err != nil {
			return err
		}
		price := mat.Price
		if price <= 0 && rec.UnitCostYuan > 0 {
			price = rec.UnitCostYuan
		}
		purpose := fmt.Sprintf("ABC盘点调账 %s（%s）", rec.CountCode, rec.AbcClass)
		if rec.Reason != "" {
			purpose += "：" + rec.Reason
		}
		txn = BizMaterialTxn{
			MaterialID: mat.ID,
			PlantID:    mat.PlantID,
			Name:       mat.Name,
			Unit:       mat.Unit,
			Kind:       kind,
			Qty:        qty,
			Price:      price,
			Amount:     t42EamRound2(qty * price),
			After:      t42EamRound2(afterM.Stock),
			Purpose:    t42EamClip(purpose, 255),
			OperatorID: b.User.ID,
			Operator:   actor,
		}
		if err := tx.Create(&txn).Error; err != nil {
			return err
		}

		now := time.Now()
		rec.DiffQty = diff
		if rec.UnitCostYuan <= 0 && price > 0 {
			rec.UnitCostYuan = price
		}
		rec.TxnID = txn.ID
		rec.Status = "applied"
		rec.AppliedBy = actor
		rec.AppliedAt = &now
		return tx.Save(&rec).Error
	})
	if err != nil {
		var be t42EamErr
		if errors.As(err, &be) {
			resp.Fail(c, be.Code, be.Msg)
			return
		}
		resp.Fail(c, http.StatusInternalServerError, "ABC 盘点过账调库失败")
		return
	}
	t42EamDecorateAbc(&rec, t42EamPlantMap(h, []uint{rec.PlantID}))
	resp.OK(c, gin.H{"record": rec, "txn": txn, "material": afterM})
}

// ---------------------------------------------------------------- 幂等演示数据

// PolishT42EamDemoData 幂等写入 T42-02 大中小修、备件 ABC 盘点及特种设备超期锁票演示数据。
// 空库守卫：无 plants 表或厂站数为 0 时直接返回 nil，且不创建任何表。
func PolishT42EamDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	var plantCount int64
	if err := db.Model(&model.Plant{}).Count(&plantCount).Error; err != nil {
		return err
	}
	if plantCount == 0 {
		return nil
	}
	if err := db.AutoMigrate(&T42EamOverhaul{}, &T42EamSpareAbc{}, &T42EamSpecialLock{}); err != nil {
		return err
	}
	var ps []model.Plant
	if err := db.Order("id asc").Limit(3).Find(&ps).Error; err != nil || len(ps) == 0 {
		return err
	}
	p0 := ps[0]
	p1 := ps[len(ps)-1]
	now := time.Now()

	return db.Transaction(func(tx *gorm.DB) error {
		settledAt := now.AddDate(0, 0, -5)
		overhauls := []T42EamOverhaul{
			{
				OrderCode: "OH-T42-DEMO-01", PlantID: p0.ID, RepairLevel: "大修",
				Title: p0.Name + "离心鼓风机 #1 转子及轴承大修", EquipName: "磁悬浮离心鼓风机 #1", VendorName: "华东精密机电维保公司",
				BudgetYuan: 320000, FinalAccountYuan: 312000, Status: "settled", Creator: "设备主管", Approver: "集团总工", SettledAt: &settledAt,
			},
			{
				OrderCode: "OH-T42-DEMO-02", PlantID: p0.ID, RepairLevel: "中修",
				Title: p0.Name + "脱水机房离心机转鼓动平衡中修", EquipName: "卧螺离心脱水机 #2", VendorName: "苏净环境工程有限公司",
				BudgetYuan: 120000, FinalAccountYuan: 138000, OverBudgetApproved: false, Status: "accepted", Creator: "设备主管", Approver: "厂长",
			},
			{
				OrderCode: "OH-T42-DEMO-03", PlantID: p1.ID, RepairLevel: "小修",
				Title: p1.Name + "臭氧接触氧化压力储罐附属阀门小修", EquipName: "臭氧接触氧化压力储罐 #1", VendorName: "恒泰特种设备工程队",
				BudgetYuan: 45000, Status: "approved", Creator: "运行班长", Approver: "厂长",
			},
		}
		for _, item := range overhauls {
			var exist T42EamOverhaul
			if tx.Where("order_code = ?", item.OrderCode).Limit(1).Find(&exist); exist.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		var mats []BizMaterial
		if tx.Migrator().HasTable(&BizMaterial{}) {
			tx.Where("plant_id IN ?", []uint{p0.ID, p1.ID}).Order("CASE WHEN category = '备品备件' THEN 0 ELSE 1 END, id").Limit(6).Find(&mats)
		}
		matAt := func(idx int, defCode, defName string, defPrice float64) (uint, uint, string, string, float64, float64) {
			if len(mats) > 0 {
				m := mats[idx%len(mats)]
				return m.PlantID, m.ID, m.Code, m.Name, m.Stock, m.Price
			}
			return p0.ID, 0, defCode, defName, 20, defPrice
		}
		appliedAt := now.Add(-24 * time.Hour)
		pA, idA, codeA, nameA, stockA, priceA := matAt(0, "BJ-DEMO-A", "机械密封总成(核心)", 2800)
		pB, idB, codeB, nameB, stockB, priceB := matAt(1, "BJ-DEMO-B", "鼓风机空气过滤棉", 420)
		pC, idC, codeC, nameC, stockC, priceC := matAt(2, "BJ-DEMO-C", "不锈钢紧固螺栓包", 35)
		abcs := []T42EamSpareAbc{
			{
				CountCode: "ABC-T42-DEMO-A", PlantID: pA, MaterialID: idA, MaterialCode: codeA, MaterialName: nameA,
				AbcClass: "A类(核心关键)", BookQty: stockA, ActualQty: stockA + 2, DiffQty: 2, UnitCostYuan: priceA,
				Reason: "年度高价值核心备件复盘盈余入账", Status: "applied", Counter: "仓储主管", AppliedBy: "设备科长", AppliedAt: &appliedAt,
			},
			{
				CountCode: "ABC-T42-DEMO-B", PlantID: pB, MaterialID: idB, MaterialCode: codeB, MaterialName: nameB,
				AbcClass: "B类(常规消耗)", BookQty: stockB, ActualQty: math.Max(0, stockB-1), DiffQty: t42EamRound2(math.Max(0, stockB-1) - stockB), UnitCostYuan: priceB,
				Reason: "季度常规盘点发现应急领用未及时核销", Status: "counted", Counter: "库管员",
			},
			{
				CountCode: "ABC-T42-DEMO-C", PlantID: pC, MaterialID: idC, MaterialCode: codeC, MaterialName: nameC,
				AbcClass: "C类(低值易耗)", BookQty: stockC, ActualQty: stockC, DiffQty: 0, UnitCostYuan: priceC,
				Reason: "月度低值易耗抽盘计划", Status: "draft", Counter: "库管员",
			},
		}
		for _, item := range abcs {
			var exist T42EamSpareAbc
			if tx.Where("count_code = ?", item.CountCode).Limit(1).Find(&exist); exist.ID == 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}

		var expEquipID uint
		expCode := "SPEC-T42-EXP01"
		expName := "二沉池桁车式刮吸泥机起重吊架"
		expNext := now.AddDate(0, 0, -18)
		if tx.Migrator().HasTable(&T41EamSpecialEquip{}) {
			var eq T41EamSpecialEquip
			if tx.Where("equip_code = ?", expCode).Limit(1).Find(&eq); eq.ID == 0 {
				eq = T41EamSpecialEquip{
					PlantID:       p1.ID,
					EquipCode:     expCode,
					EquipName:     expName,
					SpecCategory:  "起重机械",
					CertNo:        "TS413205-2024-T42",
					LastInspectAt: now.AddDate(-1, 0, -18),
					NextInspectAt: expNext,
					InspectOrg:    "市特检院",
					Status:        "expired",
				}
				if err := tx.Create(&eq).Error; err != nil {
					return err
				}
			}
			expEquipID = eq.ID
		}
		lockRow := T42EamSpecialLock{
			LockCode:       "LOCK-T42-DEMO-01",
			PlantID:        p1.ID,
			SpecialEquipID: expEquipID,
			EquipCode:      expCode,
			EquipName:      expName,
			WorkArea:       "二沉池起重吊装区",
			PermitCode:     "PT-T42-DEMO-001",
			NextInspectAt:  expNext,
			LockReason:     fmt.Sprintf("特种设备定检超期锁票：%s(%s) 已超检定有效期，禁止作业开工/审批", expName, expCode),
			Status:         "locked",
			TriggeredAt:    now.Add(-2 * time.Hour),
		}
		var existLock T42EamSpecialLock
		if tx.Where("lock_code = ?", lockRow.LockCode).Limit(1).Find(&existLock); existLock.ID == 0 {
			if err := tx.Create(&lockRow).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
