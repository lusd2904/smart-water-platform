// T29-D1 调度规则配置（审计 A02-2、A02-8，任务 T1）。
//
// 厂负荷、前池液位、调蓄可用率、雨量、截流倍数、预降目标液位和防汛分级按厂保存为
// 草稿 / 生效 / 停用版本。调度总览、进厂预测和防汛判定仍读代码常量，本文件不改那些读路径。
// 截流倍数在代码里没有常量，未填写时保持缺测，不用固定倍数回填。
//
// 写操作认 config.dispatch.edit。该按钮由主线程登记进 bizButtons 之前，已有的 config.edit 也可写。
package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	t29d1StatusDraft   = "draft"
	t29d1StatusActive  = "active"
	t29d1StatusRetired = "retired"

	t29d1CalcPath = "code_constants"
	t29d1Note     = "调度总览、进厂预测和防汛分级仍按代码常量计算。本接口只保存按厂版本，生效版本供后续任务读取。source 为 seed 的阈值不是测点实测，不得进入达标率分母、告警事实和考核汇总。截流倍数在代码中没有常量，未填写时为缺测。"

	// 调度合取里的可用率、雨量是字面量，没有独立常量名（ext_drainage_dispatch_quality.go）。
	t29d1StorageAvailPct = 20.0
	t29d1RainMm          = 5.0
	// 雨前预降目标写在泵站接口的局部变量里（ext_drainage_pump.go）：调蓄 0.9 m，前池 1.5 m。
	t29d1PrelowerStorageM = 0.9
	t29d1PrelowerPumpM    = 1.5
)

var (
	t29d1ErrNotFound = errors.New("t29d1 not found")
	t29d1ErrState    = errors.New("t29d1 state")
)

// t29d1Num 一条阈值。source 只取 measured 以外的约定值：种子常量是 seed，没填是 missing。
// 人工改过的数仍标 seed，并把 isDemo 设为 false、origin 设为 operator，表示它是维护值而不是测点。
type t29d1Num struct {
	Value  *float64   `json:"value"`
	Unit   string     `json:"unit"`
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	Origin string     `json:"origin"`
	Code   string     `json:"code,omitempty"`
}

type t29d1FloodGrade struct {
	Level         int      `json:"level"`
	Name          string   `json:"name"`
	Rain1hMm      t29d1Num `json:"rain1hMm"`
	PondingPoints t29d1Num `json:"pondingPoints"`
	DepthCm       t29d1Num `json:"depthCm"`
	Action        string   `json:"action"`
}

type t29d1Body struct {
	LoadPct          t29d1Num          `json:"loadPct"`
	LoadLowPct       t29d1Num          `json:"loadLowPct"`
	LoadSparePct     t29d1Num          `json:"loadSparePct"`
	LevelM           t29d1Num          `json:"levelM"`
	LevelAlertM      t29d1Num          `json:"levelAlertM"`
	StorageAvailPct  t29d1Num          `json:"storageAvailPct"`
	RainMm           t29d1Num          `json:"rainMm"`
	InterceptN0      t29d1Num          `json:"interceptN0"`
	PrelowerStorageM t29d1Num          `json:"prelowerStorageM"`
	PrelowerPumpM    t29d1Num          `json:"prelowerPumpM"`
	FloodGrades      []t29d1FloodGrade `json:"floodGrades"`
}

type t29d1InGrade struct {
	Level         int             `json:"level"`
	Name          string          `json:"name"`
	Action        string          `json:"action"`
	Rain1hMm      json.RawMessage `json:"rain1hMm"`
	PondingPoints json.RawMessage `json:"pondingPoints"`
	DepthCm       json.RawMessage `json:"depthCm"`
}

type t29d1InBody struct {
	LoadPct          json.RawMessage `json:"loadPct"`
	LoadLowPct       json.RawMessage `json:"loadLowPct"`
	LoadSparePct     json.RawMessage `json:"loadSparePct"`
	LevelM           json.RawMessage `json:"levelM"`
	LevelAlertM      json.RawMessage `json:"levelAlertM"`
	StorageAvailPct  json.RawMessage `json:"storageAvailPct"`
	RainMm           json.RawMessage `json:"rainMm"`
	InterceptN0      json.RawMessage `json:"interceptN0"`
	PrelowerStorageM json.RawMessage `json:"prelowerStorageM"`
	PrelowerPumpM    json.RawMessage `json:"prelowerPumpM"`
	FloodGrades      []t29d1InGrade  `json:"floodGrades"`
}

type t29d1SaveIn struct {
	PlantID      uint            `json:"plantId"`
	Remark       string          `json:"remark"`
	AdoptCatalog bool            `json:"adoptCatalog"`
	Publish      bool            `json:"publish"`
	Body         json.RawMessage `json:"body"`
}

// t29d1RuleVersion 一个厂的一条不可变规则版本。再次保存会新建版本，不改旧行。
type t29d1RuleVersion struct {
	model.Base
	PlantID       uint       `gorm:"uniqueIndex:uk_t29d1_plant_ver,priority:1;index:idx_t29d1_plant_status,priority:1" json:"plantId"`
	Version       int        `gorm:"uniqueIndex:uk_t29d1_plant_ver,priority:2" json:"version"`
	Status        string     `gorm:"size:16;index:idx_t29d1_plant_status,priority:2" json:"status"`
	Source        string     `gorm:"size:16" json:"source"`
	IsDemo        bool       `json:"isDemo"`
	Origin        string     `gorm:"size:16" json:"origin"`
	AsOf          *time.Time `json:"asOf"`
	EffectiveFrom *time.Time `json:"effectiveFrom"`
	EffectiveTo   *time.Time `json:"effectiveTo"`
	Remark        string     `gorm:"size:500" json:"remark"`
	Updater       string     `gorm:"size:64" json:"updater"`
	BodyJSON      string     `gorm:"type:text" json:"-"`
	Body          t29d1Body  `gorm:"-" json:"body"`
	PlantName     string     `gorm:"-" json:"plantName,omitempty"`
}

type t29d1Catalog struct {
	Source string     `json:"source"`
	IsDemo bool       `json:"isDemo"`
	AsOf   *time.Time `json:"asOf"`
	Origin string     `json:"origin"`
	Note   string     `json:"note"`
	Body   t29d1Body  `json:"body"`
}

type t29d1Page struct {
	AppliedToCalc bool               `json:"appliedToCalc"`
	CalcPath      string             `json:"calcPath"`
	Note          string             `json:"note"`
	Rules         string             `json:"rules"`
	PlantID       uint               `json:"plantId,omitempty"`
	Catalog       t29d1Catalog       `json:"catalog"`
	Active        *t29d1RuleVersion  `json:"active"`
	Versions      []t29d1RuleVersion `json:"versions"`
}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) { h.t29d1Register(a) })
}

func (h *H) t29d1Register(a *gin.RouterGroup) {
	if h.DB != nil {
		if err := h.DB.AutoMigrate(&t29d1RuleVersion{}); err != nil {
			fmt.Println("t29d1 automigrate:", err)
		}
	}
	b := a.Group("/biz", h.bizAudit(), h.bizLoad())
	g := b.Group("/config", bizMenuGuard("config"))
	bizR(g, "GET", "/dispatch-rules", "调度规则版本列表", h.t29d1List)
	bizR(g, "GET", "/dispatch-rules/catalog", "调度规则代码常量目录", h.t29d1Catalog)
	bizR(g, "GET", "/dispatch-rules/active", "当前生效调度规则", h.t29d1Active)
	bizR(g, "POST", "/dispatch-rules", "保存调度规则版本", t29d1NeedEdit, h.t29d1Save)
	bizR(g, "GET", "/dispatch-rules/:id", "调度规则版本详情", h.t29d1Detail)
	bizR(g, "POST", "/dispatch-rules/:id/publish", "发布调度规则版本", t29d1NeedEdit, h.t29d1Publish)
	bizR(g, "POST", "/dispatch-rules/:id/retire", "停用调度规则版本", t29d1NeedEdit, h.t29d1Retire)
}

func t29d1NeedEdit(c *gin.Context) {
	if !t29d1CanEdit(c) {
		resp.Fail(c, http.StatusForbidden, "无操作权限：调度规则版本维护")
		return
	}
	c.Next()
}

func t29d1CanEdit(c *gin.Context) bool {
	b := bizGet(c)
	return b.can("config.dispatch.edit") || b.can("config.edit")
}

func t29d1CodeNum(v float64, unit, code string) t29d1Num {
	v = t29d1Round(v)
	return t29d1Num{Value: &v, Unit: unit, Source: "seed", IsDemo: true, Origin: "catalog", Code: code}
}

func t29d1MissingNum(unit, code string) t29d1Num {
	return t29d1Num{Unit: unit, Source: "missing", IsDemo: false, Origin: "absent", Code: code}
}

func t29d1AsFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func t29d1PlanNum(v any, unit string) t29d1Num {
	f, ok := t29d1AsFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return t29d1MissingNum(unit, "drPlans")
	}
	return t29d1CodeNum(f, unit, "drPlans")
}

// t29d1CatalogBody 当前代码常量的只读目录。负荷和液位直接引用调度常量，防汛分级读取 drPlans。
func t29d1CatalogBody() t29d1Body {
	grades := make([]t29d1FloodGrade, 0, len(drPlans))
	for _, p := range drPlans {
		level, ok := t29d1AsFloat(p["level"])
		name, _ := p["name"].(string)
		action, _ := p["action"].(string)
		if !ok {
			continue
		}
		grades = append(grades, t29d1FloodGrade{
			Level: int(level), Name: name, Action: action,
			Rain1hMm: t29d1PlanNum(p["rain"], "mm"), PondingPoints: t29d1PlanNum(p["points"], "处"), DepthCm: t29d1PlanNum(p["depth"], "cm"),
		})
	}
	return t29d1Body{
		LoadPct: t29d1CodeNum(dispOverloadLoad, "%", "dispOverloadLoad"), LoadLowPct: t29d1CodeNum(dispLowLoad, "%", "dispLowLoad"),
		LoadSparePct: t29d1CodeNum(dispSpareLoad, "%", "dispSpareLoad"), LevelM: t29d1CodeNum(dispLevelWarn, "m", "dispLevelWarn"),
		LevelAlertM: t29d1CodeNum(dispLevelAlert, "m", "dispLevelAlert"), StorageAvailPct: t29d1CodeNum(t29d1StorageAvailPct, "%", "D01.storageAvailPct"),
		RainMm: t29d1CodeNum(t29d1RainMm, "mm", "D01.rainMm"), InterceptN0: t29d1MissingNum("倍", ""),
		PrelowerStorageM: t29d1CodeNum(t29d1PrelowerStorageM, "m", "pump.prelower.storage"), PrelowerPumpM: t29d1CodeNum(t29d1PrelowerPumpM, "m", "pump.prelower.pump"),
		FloodGrades: grades,
	}
}

func t29d1CatalogDoc() t29d1Catalog {
	return t29d1Catalog{
		Source: "seed", IsDemo: true, Origin: "catalog",
		Note: "目录来自当前代码常量，属于演示种子。截流倍数没有常量，保持缺测。",
		Body: t29d1CatalogBody(),
	}
}

func t29d1Round(v float64) float64 { return math.Round(v*10000) / 10000 }

func t29d1Same(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func t29d1ReadNum(raw json.RawMessage) (*float64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] == '{' {
		var obj struct {
			Value *float64 `json:"value"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		if obj.Value != nil && (math.IsNaN(*obj.Value) || math.IsInf(*obj.Value, 0)) {
			return nil, fmt.Errorf("nan")
		}
		return obj.Value, nil
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, fmt.Errorf("nan")
	}
	return &v, nil
}

func t29d1Norm(raw json.RawMessage, unit, code string, catalog *float64, now time.Time) (t29d1Num, error) {
	v, err := t29d1ReadNum(raw)
	if err != nil {
		return t29d1Num{}, fmt.Errorf("数值无效")
	}
	if v == nil {
		return t29d1MissingNum(unit, code), nil
	}
	rounded := t29d1Round(*v)
	if catalog != nil && t29d1Same(rounded, *catalog) {
		return t29d1CodeNum(rounded, unit, code), nil
	}
	asOf := now
	return t29d1Num{Value: &rounded, Unit: unit, Source: "seed", IsDemo: false, AsOf: &asOf, Origin: "operator", Code: code}, nil
}

func t29d1Must(n t29d1Num, label string) error {
	if n.Value == nil || n.Source == "missing" {
		return fmt.Errorf("%s不能为空", label)
	}
	if n.Source == "measured" {
		return fmt.Errorf("%s不能标成实测", label)
	}
	return nil
}

func t29d1Between(v, lo, hi float64) bool { return v >= lo && v <= hi }

func t29d1IsInt(v float64) bool { return t29d1Same(v, math.Trunc(v)) }

func t29d1Normalize(in t29d1InBody, now time.Time) (t29d1Body, error) {
	cat := t29d1CatalogBody()
	var body t29d1Body
	var err error
	pair := func(dst *t29d1Num, raw json.RawMessage, unit, code string, catalog *float64) error {
		n, e := t29d1Norm(raw, unit, code, catalog, now)
		if e != nil {
			return e
		}
		*dst = n
		return nil
	}
	if err = pair(&body.LoadPct, in.LoadPct, "%", "dispOverloadLoad", cat.LoadPct.Value); err != nil {
		return body, fmt.Errorf("厂负荷越限%s", err.Error())
	}
	if err = pair(&body.LoadLowPct, in.LoadLowPct, "%", "dispLowLoad", cat.LoadLowPct.Value); err != nil {
		return body, fmt.Errorf("负荷富余提示%s", err.Error())
	}
	if err = pair(&body.LoadSparePct, in.LoadSparePct, "%", "dispSpareLoad", cat.LoadSparePct.Value); err != nil {
		return body, fmt.Errorf("可承接分流上限%s", err.Error())
	}
	if err = pair(&body.LevelM, in.LevelM, "m", "dispLevelWarn", cat.LevelM.Value); err != nil {
		return body, fmt.Errorf("前池关注液位%s", err.Error())
	}
	if err = pair(&body.LevelAlertM, in.LevelAlertM, "m", "dispLevelAlert", cat.LevelAlertM.Value); err != nil {
		return body, fmt.Errorf("前池预警液位%s", err.Error())
	}
	if err = pair(&body.StorageAvailPct, in.StorageAvailPct, "%", "D01.storageAvailPct", cat.StorageAvailPct.Value); err != nil {
		return body, fmt.Errorf("调蓄可用率%s", err.Error())
	}
	if err = pair(&body.RainMm, in.RainMm, "mm", "D01.rainMm", cat.RainMm.Value); err != nil {
		return body, fmt.Errorf("雨量%s", err.Error())
	}
	if err = pair(&body.InterceptN0, in.InterceptN0, "倍", "", nil); err != nil {
		return body, fmt.Errorf("截流倍数%s", err.Error())
	}
	if err = pair(&body.PrelowerStorageM, in.PrelowerStorageM, "m", "pump.prelower.storage", cat.PrelowerStorageM.Value); err != nil {
		return body, fmt.Errorf("调蓄预降目标液位%s", err.Error())
	}
	if err = pair(&body.PrelowerPumpM, in.PrelowerPumpM, "m", "pump.prelower.pump", cat.PrelowerPumpM.Value); err != nil {
		return body, fmt.Errorf("泵站预降目标液位%s", err.Error())
	}
	if len(in.FloodGrades) != 4 {
		return body, fmt.Errorf("防汛分级须包含Ⅰ至Ⅳ共四级")
	}
	by := map[int]t29d1FloodGrade{}
	for _, g := range in.FloodGrades {
		if g.Level < 1 || g.Level > 4 {
			return body, fmt.Errorf("防汛级别只接受 1 到 4")
		}
		if _, dup := by[g.Level]; dup {
			return body, fmt.Errorf("防汛级别 %d 重复", g.Level)
		}
		name, action := strings.TrimSpace(g.Name), strings.TrimSpace(g.Action)
		if name == "" || action == "" {
			return body, fmt.Errorf("%s的名称和行动要求不能为空", t29d1LevelName(g.Level))
		}
		if len([]rune(name)) > 64 || len([]rune(action)) > 200 {
			return body, fmt.Errorf("%s的名称或行动要求过长", t29d1LevelName(g.Level))
		}
		var catGrade *t29d1FloodGrade
		for i := range cat.FloodGrades {
			if cat.FloodGrades[i].Level == g.Level {
				catGrade = &cat.FloodGrades[i]
				break
			}
		}
		grade := t29d1FloodGrade{Level: g.Level, Name: name, Action: action}
		var rainCat, pointCat, depthCat *float64
		if catGrade != nil {
			rainCat, pointCat, depthCat = catGrade.Rain1hMm.Value, catGrade.PondingPoints.Value, catGrade.DepthCm.Value
		}
		if err = pair(&grade.Rain1hMm, g.Rain1hMm, "mm", "drPlans", rainCat); err != nil {
			return body, fmt.Errorf("%s雨强%s", t29d1LevelName(g.Level), err.Error())
		}
		if err = pair(&grade.PondingPoints, g.PondingPoints, "处", "drPlans", pointCat); err != nil {
			return body, fmt.Errorf("%s积水点数%s", t29d1LevelName(g.Level), err.Error())
		}
		if err = pair(&grade.DepthCm, g.DepthCm, "cm", "drPlans", depthCat); err != nil {
			return body, fmt.Errorf("%s积水水深%s", t29d1LevelName(g.Level), err.Error())
		}
		by[g.Level] = grade
	}
	body.FloodGrades = []t29d1FloodGrade{by[4], by[3], by[2], by[1]}
	if err = t29d1Validate(body); err != nil {
		return body, err
	}
	return body, nil
}

func t29d1LevelName(level int) string {
	return map[int]string{1: "Ⅰ级", 2: "Ⅱ级", 3: "Ⅲ级", 4: "Ⅳ级"}[level]
}

func t29d1Validate(body t29d1Body) error {
	required := []struct {
		n     t29d1Num
		label string
	}{
		{body.LoadPct, "厂负荷越限"}, {body.LoadLowPct, "负荷富余提示"}, {body.LoadSparePct, "可承接分流上限"},
		{body.LevelM, "前池关注液位"}, {body.LevelAlertM, "前池预警液位"}, {body.StorageAvailPct, "调蓄可用率"},
		{body.RainMm, "雨量"}, {body.PrelowerStorageM, "调蓄预降目标液位"}, {body.PrelowerPumpM, "泵站预降目标液位"},
	}
	for _, item := range required {
		if err := t29d1Must(item.n, item.label); err != nil {
			return err
		}
	}
	if body.InterceptN0.Value != nil {
		if body.InterceptN0.Source == "measured" {
			return fmt.Errorf("截流倍数不能标成实测")
		}
		if !t29d1Between(*body.InterceptN0.Value, 0.0001, 20) {
			return fmt.Errorf("截流倍数须大于 0 且不超过 20")
		}
	}
	load, low, spare := *body.LoadPct.Value, *body.LoadLowPct.Value, *body.LoadSparePct.Value
	if !t29d1Between(load, 0.0001, 100) || !t29d1Between(low, 0.0001, 100) || !t29d1Between(spare, 0.0001, 100) {
		return fmt.Errorf("负荷阈值须大于 0 且不超过 100")
	}
	if !(low < spare && spare < load) {
		return fmt.Errorf("负荷富余线必须低于可承接分流上限，分流上限必须低于越限线")
	}
	level, alert := *body.LevelM.Value, *body.LevelAlertM.Value
	if !t29d1Between(level, 0.0001, 20) || !t29d1Between(alert, 0.0001, 30) || !(alert > level) {
		return fmt.Errorf("预警液位必须高于关注液位，且都处于可维护范围")
	}
	if !t29d1Between(*body.StorageAvailPct.Value, 0, 100) {
		return fmt.Errorf("调蓄可用率须在 0 到 100 之间")
	}
	if !t29d1Between(*body.RainMm.Value, 0, 500) {
		return fmt.Errorf("雨量须在 0 到 500 毫米之间")
	}
	if !t29d1Between(*body.PrelowerPumpM.Value, 0.0001, 10) || !(*body.PrelowerPumpM.Value < level) {
		return fmt.Errorf("泵站预降目标必须低于前池关注液位")
	}
	if !t29d1Between(*body.PrelowerStorageM.Value, 0.0001, 10) || !(*body.PrelowerStorageM.Value < alert) {
		return fmt.Errorf("调蓄预降目标必须低于前池预警液位")
	}
	if len(body.FloodGrades) != 4 {
		return fmt.Errorf("防汛分级须包含Ⅰ至Ⅳ共四级")
	}
	by := map[int]t29d1FloodGrade{}
	for _, g := range body.FloodGrades {
		if _, ok := by[g.Level]; ok || g.Level < 1 || g.Level > 4 {
			return fmt.Errorf("防汛级别须是不重复的 1 到 4")
		}
		if err := t29d1Must(g.Rain1hMm, t29d1LevelName(g.Level)+"雨强"); err != nil {
			return err
		}
		if err := t29d1Must(g.PondingPoints, t29d1LevelName(g.Level)+"积水点数"); err != nil {
			return err
		}
		if err := t29d1Must(g.DepthCm, t29d1LevelName(g.Level)+"积水水深"); err != nil {
			return err
		}
		if strings.TrimSpace(g.Name) == "" || strings.TrimSpace(g.Action) == "" {
			return fmt.Errorf("%s的名称和行动要求不能为空", t29d1LevelName(g.Level))
		}
		if !t29d1Between(*g.Rain1hMm.Value, 0.0001, 500) || !t29d1IsInt(*g.PondingPoints.Value) || !t29d1Between(*g.PondingPoints.Value, 0, 10000) || !t29d1Between(*g.DepthCm.Value, 0.0001, 500) {
			return fmt.Errorf("%s的雨强、积水点数或水深超出可维护范围", t29d1LevelName(g.Level))
		}
		by[g.Level] = g
	}
	if !(by[4].Rain1hMm.Value != nil && *by[4].Rain1hMm.Value < *by[3].Rain1hMm.Value && *by[3].Rain1hMm.Value < *by[2].Rain1hMm.Value && *by[2].Rain1hMm.Value < *by[1].Rain1hMm.Value) {
		return fmt.Errorf("Ⅰ级雨强必须大于Ⅱ级，Ⅱ级大于Ⅲ级，Ⅲ级大于Ⅳ级")
	}
	if *by[4].PondingPoints.Value > *by[3].PondingPoints.Value || *by[3].PondingPoints.Value > *by[2].PondingPoints.Value || *by[2].PondingPoints.Value > *by[1].PondingPoints.Value {
		return fmt.Errorf("积水点数须随预警级别升高而不减少")
	}
	if *by[4].DepthCm.Value > *by[3].DepthCm.Value || *by[3].DepthCm.Value > *by[2].DepthCm.Value || *by[2].DepthCm.Value > *by[1].DepthCm.Value {
		return fmt.Errorf("积水水深须随预警级别升高而不减少")
	}
	return nil
}

func t29d1Stamp(body t29d1Body) (source string, isDemo bool, origin string) {
	operator := body.LoadPct.Origin == "operator" || body.LoadLowPct.Origin == "operator" || body.LoadSparePct.Origin == "operator" ||
		body.LevelM.Origin == "operator" || body.LevelAlertM.Origin == "operator" || body.StorageAvailPct.Origin == "operator" ||
		body.RainMm.Origin == "operator" || body.InterceptN0.Origin == "operator" || body.PrelowerStorageM.Origin == "operator" || body.PrelowerPumpM.Origin == "operator"
	for _, g := range body.FloodGrades {
		if g.Rain1hMm.Origin == "operator" || g.PondingPoints.Origin == "operator" || g.DepthCm.Origin == "operator" {
			operator = true
		}
	}
	if operator {
		return "seed", false, "operator"
	}
	return "seed", true, "catalog"
}

func (row *t29d1RuleVersion) t29d1Encode(body t29d1Body) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	row.BodyJSON = string(raw)
	row.Body = body
	row.Source, row.IsDemo, row.Origin = t29d1Stamp(body)
	return nil
}

func (row *t29d1RuleVersion) t29d1Decode() error {
	row.Body = t29d1Body{}
	if row.BodyJSON == "" {
		row.Source, row.Origin = "missing", "absent"
		row.IsDemo = false
		return nil
	}
	if err := json.Unmarshal([]byte(row.BodyJSON), &row.Body); err != nil {
		row.Source, row.Origin = "missing", "absent"
		row.IsDemo = false
		return err
	}
	return nil
}

func t29d1Updater(c *gin.Context) string {
	b := bizGet(c)
	name := strings.TrimSpace(b.User.Name)
	if name == "" {
		name = strings.TrimSpace(b.User.Username)
	}
	if name == "" {
		return "未知"
	}
	if len([]rune(name)) > 64 {
		return string([]rune(name)[:64])
	}
	return name
}

func t29d1ScopeIDs(c *gin.Context) []uint {
	sc := mw.Get(c)
	if sc == nil || len(sc.PlantIDs) == 0 {
		return nil
	}
	return append([]uint(nil), sc.PlantIDs...)
}

func t29d1Remark(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 500 {
		return "", fmt.Errorf("说明请控制在 500 字以内")
	}
	return s, nil
}

func (h *H) t29d1Names(ids []uint) map[uint]string {
	out := map[uint]string{}
	if h.DB == nil || len(ids) == 0 {
		return out
	}
	var ps []model.Plant
	if err := h.DB.Select("id", "name", "short_name").Where("id IN ?", ids).Find(&ps).Error; err != nil {
		return out
	}
	for _, p := range ps {
		if p.ShortName != "" {
			out[p.ID] = p.ShortName
		} else {
			out[p.ID] = p.Name
		}
	}
	return out
}

func (h *H) t29d1Decorate(rows []t29d1RuleVersion) []t29d1RuleVersion {
	if rows == nil {
		rows = []t29d1RuleVersion{}
	}
	ids := make([]uint, 0, len(rows))
	seen := map[uint]bool{}
	for _, row := range rows {
		if !seen[row.PlantID] {
			seen[row.PlantID] = true
			ids = append(ids, row.PlantID)
		}
	}
	names := h.t29d1Names(ids)
	for i := range rows {
		_ = rows[i].t29d1Decode()
		rows[i].PlantName = names[rows[i].PlantID]
	}
	return rows
}

func t29d1BlankPage() t29d1Page {
	return t29d1Page{AppliedToCalc: false, CalcPath: t29d1CalcPath, Note: t29d1Note, Rules: "ok", Catalog: t29d1CatalogDoc(), Versions: []t29d1RuleVersion{}}
}

func (h *H) t29d1List(c *gin.Context) {
	page := t29d1BlankPage()
	ids := t29d1ScopeIDs(c)
	if len(ids) == 0 {
		resp.OK(c, page)
		return
	}
	q := h.DB.Where("plant_id IN ?", ids)
	if raw := c.Query("plantId"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 || !bizHasPlant(mw.Get(c), uint(id)) {
			resp.Fail(c, http.StatusForbidden, "厂站不在当前范围内")
			return
		}
		page.PlantID = uint(id)
		q = q.Where("plant_id = ?", id)
	}
	if st := c.Query("status"); st != "" {
		if st != t29d1StatusDraft && st != t29d1StatusActive && st != t29d1StatusRetired {
			resp.Fail(c, http.StatusBadRequest, "状态只接受草稿、生效或停用")
			return
		}
		q = q.Where("status = ?", st)
	}
	var rows []t29d1RuleVersion
	if err := q.Order("plant_id, version desc").Find(&rows).Error; err != nil {
		page.Rules = "missing"
		page.Note = t29d1Note + " 规则表当前不可读，版本按缺测处理。"
		resp.OK(c, page)
		return
	}
	page.Versions = h.t29d1Decorate(rows)
	if page.PlantID > 0 {
		for i := range page.Versions {
			if page.Versions[i].Status == t29d1StatusActive {
				item := page.Versions[i]
				page.Active = &item
				break
			}
		}
	}
	resp.OK(c, page)
}

func (h *H) t29d1Catalog(c *gin.Context) {
	page := t29d1BlankPage()
	resp.OK(c, page)
}

func (h *H) t29d1Active(c *gin.Context) {
	page := t29d1BlankPage()
	id, ok := bizPlantIDArg(c, c.Query("plantId"))
	if !ok {
		resp.Fail(c, http.StatusForbidden, "厂站不在当前范围内")
		return
	}
	page.PlantID = id
	var row t29d1RuleVersion
	err := h.DB.Where("plant_id = ? AND status = ?", id, t29d1StatusActive).Limit(1).Find(&row).Error
	if err != nil {
		page.Rules = "missing"
		page.Note = t29d1Note + " 规则表当前不可读，生效版本按缺测处理。"
		resp.OK(c, page)
		return
	}
	if row.ID > 0 {
		rows := h.t29d1Decorate([]t29d1RuleVersion{row})
		page.Active = &rows[0]
		page.Versions = rows
	}
	resp.OK(c, page)
}

func (h *H) t29d1Find(c *gin.Context) (t29d1RuleVersion, bool) {
	var row t29d1RuleVersion
	ids := t29d1ScopeIDs(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 || len(ids) == 0 {
		return row, false
	}
	if h.DB.Where("id = ? AND plant_id IN ?", id, ids).Limit(1).Find(&row).Error != nil || row.ID == 0 {
		return row, false
	}
	_ = row.t29d1Decode()
	row.PlantName = h.t29d1Names([]uint{row.PlantID})[row.PlantID]
	return row, true
}

func (h *H) t29d1Detail(c *gin.Context) {
	row, ok := h.t29d1Find(c)
	if !ok {
		resp.Fail(c, http.StatusNotFound, "规则版本不存在")
		return
	}
	page := t29d1BlankPage()
	page.PlantID = row.PlantID
	page.Versions = []t29d1RuleVersion{row}
	if row.Status == t29d1StatusActive {
		page.Active = &row
	}
	resp.OK(c, page)
}

func (h *H) t29d1Save(c *gin.Context) {
	var in t29d1SaveIn
	if c.ShouldBindJSON(&in) != nil {
		resp.Fail(c, http.StatusBadRequest, "参数错误")
		return
	}
	if !bizHasPlant(mw.Get(c), in.PlantID) {
		resp.Fail(c, http.StatusForbidden, "厂站不在当前范围内")
		return
	}
	remark, err := t29d1Remark(in.Remark)
	if err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now()
	var body t29d1Body
	if in.AdoptCatalog {
		body = t29d1CatalogBody()
		if err = t29d1Validate(body); err != nil {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		if len(in.Body) == 0 || string(in.Body) == "null" {
			resp.Fail(c, http.StatusBadRequest, "请给出规则内容")
			return
		}
		var loose t29d1InBody
		if json.Unmarshal(in.Body, &loose) != nil {
			resp.Fail(c, http.StatusBadRequest, "规则内容无法解析")
			return
		}
		body, err = t29d1Normalize(loose, now)
		if err != nil {
			resp.Fail(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	row := t29d1RuleVersion{PlantID: in.PlantID, Status: t29d1StatusDraft, Remark: remark, Updater: t29d1Updater(c), AsOf: &now}
	if err = row.t29d1Encode(body); err != nil {
		resp.Fail(c, http.StatusBadRequest, "规则内容无法保存")
		return
	}
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		var maxV int
		if err := tx.Model(&t29d1RuleVersion{}).Where("plant_id = ?", in.PlantID).Select("COALESCE(MAX(version),0)").Scan(&maxV).Error; err != nil {
			return err
		}
		row.Version = maxV + 1
		if in.Publish {
			pub := now
			if err := tx.Model(&t29d1RuleVersion{}).Where("plant_id = ? AND status = ?", in.PlantID, t29d1StatusActive).Updates(t29d1RuleVersion{Status: t29d1StatusRetired, EffectiveTo: &pub}).Error; err != nil {
				return err
			}
			row.Status = t29d1StatusActive
			row.EffectiveFrom = &pub
			row.AsOf = &pub
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		h.t29d1WriteErr(c, err)
		return
	}
	saved, ok := h.t29d1ByID(c, row.ID)
	if !ok {
		resp.Fail(c, http.StatusServiceUnavailable, "规则版本已写入但读取失败")
		return
	}
	h.t29d1OKVersion(c, saved)
}

func (h *H) t29d1Publish(c *gin.Context) {
	row, ok := h.t29d1Find(c)
	if !ok {
		resp.Fail(c, http.StatusNotFound, "规则版本不存在")
		return
	}
	if row.Status != t29d1StatusDraft {
		resp.Fail(c, http.StatusBadRequest, "只有草稿可以发布")
		return
	}
	if err := t29d1Validate(row.Body); err != nil {
		resp.Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now()
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&t29d1RuleVersion{}).Where("plant_id = ? AND status = ? AND id <> ?", row.PlantID, t29d1StatusActive, row.ID).Updates(t29d1RuleVersion{Status: t29d1StatusRetired, EffectiveTo: &now}).Error; err != nil {
			return err
		}
		row.Status = t29d1StatusActive
		row.EffectiveFrom = &now
		row.EffectiveTo = nil
		row.AsOf = &now
		return tx.Save(&row).Error
	})
	if err != nil {
		h.t29d1WriteErr(c, err)
		return
	}
	saved, ok := h.t29d1ByID(c, row.ID)
	if !ok {
		resp.Fail(c, http.StatusServiceUnavailable, "规则版本已发布但读取失败")
		return
	}
	h.t29d1OKVersion(c, saved)
}

func (h *H) t29d1Retire(c *gin.Context) {
	row, ok := h.t29d1Find(c)
	if !ok {
		resp.Fail(c, http.StatusNotFound, "规则版本不存在")
		return
	}
	if row.Status == t29d1StatusRetired {
		resp.Fail(c, http.StatusBadRequest, "该版本已经停用")
		return
	}
	now := time.Now()
	row.Status = t29d1StatusRetired
	row.EffectiveTo = &now
	if err := h.DB.Save(&row).Error; err != nil {
		h.t29d1WriteErr(c, err)
		return
	}
	saved, ok := h.t29d1ByID(c, row.ID)
	if !ok {
		resp.Fail(c, http.StatusServiceUnavailable, "规则版本已停用但读取失败")
		return
	}
	h.t29d1OKVersion(c, saved)
}

func (h *H) t29d1ByID(c *gin.Context, id uint) (t29d1RuleVersion, bool) {
	var row t29d1RuleVersion
	ids := t29d1ScopeIDs(c)
	if len(ids) == 0 || h.DB.Where("id = ? AND plant_id IN ?", id, ids).Limit(1).Find(&row).Error != nil || row.ID == 0 {
		return row, false
	}
	rows := h.t29d1Decorate([]t29d1RuleVersion{row})
	return rows[0], true
}

func (h *H) t29d1OKVersion(c *gin.Context, row t29d1RuleVersion) {
	page := t29d1BlankPage()
	page.PlantID = row.PlantID
	page.Versions = []t29d1RuleVersion{row}
	if row.Status == t29d1StatusActive {
		page.Active = &row
	}
	resp.OK(c, page)
}

func (h *H) t29d1WriteErr(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if strings.Contains(strings.ToLower(err.Error()), "unique") {
		resp.Fail(c, http.StatusConflict, "版本号冲突，请重试")
		return
	}
	resp.Fail(c, http.StatusServiceUnavailable, "规则版本保存失败")
}
