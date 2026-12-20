package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/pkg/resp"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func t41GroupDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func t41Engine(t *testing.T, db *gorm.DB) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID: 1, Role: "admin", RootPath: "/1/", PlantIDs: []uint{1, 2},
			Org: model.Org{Path: "/1/", Name: "集团"},
		})
		c.Next()
	})
	h.registerT41GroupCore(api)
	return r
}

func t41GroupCall(t *testing.T, h http.Handler, method, path, raw string) (int, resp.Body) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var body resp.Body
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s %s 响应不是 JSON：%v body=%s", method, path, err, w.Body.String())
	}
	return w.Code, body
}

func t41Recode(t *testing.T, data any, out any) {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatalf("重解码失败：%v json=%s", err, b)
	}
}

func t41ProjectID(t *testing.T, data any) uint {
	t.Helper()
	var view struct {
		Project T41WaterProject `json:"project"`
	}
	t41Recode(t, data, &view)
	if view.Project.ID == 0 {
		t.Fatalf("未返回工程 id：%#v", data)
	}
	return view.Project.ID
}

func TestT41GroupCoreChangeBudgetGate(t *testing.T) {
	db := t41GroupDB(t, "t41_gate")
	r := t41Engine(t, db)

	code, body := t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects", `{
		"projCode":"YL-95","projName":"金湖提标","plantId":1,"projType":"提标改造",
		"budgetWan":100,"contractWan":80,"status":"building"
	}`)
	if code != 200 {
		t.Fatalf("黄灯工程创建失败 %d %s", code, body.Msg)
	}
	yellowID := t41ProjectID(t, body.Data)

	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/changes", `{
		"projectId":`+strconv.FormatUint(uint64(yellowID), 10)+`,"reason":"工艺段调整","amountWan":15,"applicant":"项目经理"
	}`)
	if code != 200 {
		t.Fatalf("登记 95%% 变更失败 %d %s", code, body.Msg)
	}
	var created struct {
		Change T41ProjectChange `json:"change"`
	}
	t41Recode(t, body.Data, &created)
	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/changes/"+strconv.FormatUint(uint64(created.Change.ID), 10)+"/approve", `{}`)
	if code != 200 {
		t.Fatalf("95%% 变更应批准，实际 %d %s", code, body.Msg)
	}
	var yellow T41WaterProject
	if err := db.First(&yellow, yellowID).Error; err != nil {
		t.Fatal(err)
	}
	if yellow.BudgetLight != "yellow" || yellow.ChangeAccumWan != 15 {
		t.Fatalf("95%% 应置黄灯并累计变更，实际 light=%s accum=%v", yellow.BudgetLight, yellow.ChangeAccumWan)
	}

	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects", `{
		"projCode":"RD-105","projName":"城南扩建","plantId":1,"projType":"水厂扩建",
		"budgetWan":100,"contractWan":90,"status":"building"
	}`)
	if code != 200 {
		t.Fatalf("超概工程创建失败 %d %s", code, body.Msg)
	}
	redID := t41ProjectID(t, body.Data)
	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/changes", `{
		"projectId":`+strconv.FormatUint(uint64(redID), 10)+`,"reason":"地基处理","amountWan":15,"applicant":"项目经理"
	}`)
	if code != 200 {
		t.Fatalf("登记超概变更失败 %d %s", code, body.Msg)
	}
	t41Recode(t, body.Data, &created)
	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/changes/"+strconv.FormatUint(uint64(created.Change.ID), 10)+"/approve", `{}`)
	if code != http.StatusForbidden && code != http.StatusBadRequest {
		t.Fatalf("无集团批复的超概变更应拒绝，实际 %d %s", code, body.Msg)
	}
	var blocked T41WaterProject
	var blockedChange T41ProjectChange
	if err := db.First(&blocked, redID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&blockedChange, created.Change.ID).Error; err != nil {
		t.Fatal(err)
	}
	if blocked.BudgetLight != "red" || blocked.ChangeAccumWan != 0 || blockedChange.Status != "pending" {
		t.Fatalf("超概拒绝后应标红且不累计，light=%s accum=%v status=%s", blocked.BudgetLight, blocked.ChangeAccumWan, blockedChange.Status)
	}

	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/changes", `{
		"projectId":`+strconv.FormatUint(uint64(redID), 10)+`,"reason":"地基处理集团已批复","amountWan":15,
		"groupApproved":true,"groupApproveRef":"集团〔2026〕12号","applicant":"项目经理"
	}`)
	if code != 200 {
		t.Fatalf("登记带批复变更失败 %d %s", code, body.Msg)
	}
	t41Recode(t, body.Data, &created)
	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/changes/"+strconv.FormatUint(uint64(created.Change.ID), 10)+"/approve", `{
		"groupApproved":true,"groupApproveRef":"集团〔2026〕12号","approver":"集团计划部"
	}`)
	if code != 200 {
		t.Fatalf("带集团批复的超概变更应成功，实际 %d %s", code, body.Msg)
	}
	var passed T41ProjectChange
	if err := db.First(&blocked, redID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&passed, created.Change.ID).Error; err != nil {
		t.Fatal(err)
	}
	if passed.Status != "approved" || !passed.GroupApproved || blocked.ChangeAccumWan != 15 {
		t.Fatalf("批复后应批准并累计，status=%s approved=%v accum=%v", passed.Status, passed.GroupApproved, blocked.ChangeAccumWan)
	}
}

func TestT41GroupCoreTransferAssets(t *testing.T) {
	db := t41GroupDB(t, "t41_transfer")
	if err := db.AutoMigrate(&model.Device{}); err != nil {
		t.Fatal(err)
	}
	r := t41Engine(t, db)
	code, body := t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects", `{
		"projCode":"ZG-01","projName":"泵站新建工程","plantId":1,"projType":"泵站新建",
		"budgetWan":200,"contractWan":160,"status":"building",
		"assetEquipSpec":[{"code":"BLOWER-01","name":"离心鼓风机","category":"鼓风机","model":"C80","maker":"沈鼓","powerKw":90,"critical":true},{"code":"PUMP-01","name":"提升泵","category":"水泵","model":"WQ300","maker":"凯泉","powerKw":45,"critical":true}]
	}`)
	if code != 200 {
		t.Fatalf("创建待转固工程失败 %d %s", code, body.Msg)
	}
	id := t41ProjectID(t, body.Data)
	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects/"+strconv.FormatUint(uint64(id), 10)+"/transfer-assets", `{}`)
	if code != http.StatusBadRequest {
		t.Fatalf("未验收转固应返回 400，实际 %d %s", code, body.Msg)
	}
	var n int64
	db.Model(&model.Device{}).Count(&n)
	if n != 0 {
		t.Fatalf("未验收不应写入设备，实际 %d", n)
	}

	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects/"+strconv.FormatUint(uint64(id), 10)+"/accept", `{}`)
	if code != 200 {
		t.Fatalf("竣工验收失败 %d %s", code, body.Msg)
	}
	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects/"+strconv.FormatUint(uint64(id), 10)+"/transfer-assets", `{}`)
	if code != 200 {
		t.Fatalf("竣工转固失败 %d %s", code, body.Msg)
	}
	var view struct {
		Count int `json:"count"`
	}
	t41Recode(t, body.Data, &view)
	if view.Count != 2 {
		t.Fatalf("应按清单生成 2 台设备，实际 %d", view.Count)
	}
	var devs []model.Device
	if err := db.Where("plant_id = ?", 1).Order("code").Find(&devs).Error; err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("设备表应有 2 行，实际 %d", len(devs))
	}
	foundBlower := false
	for _, d := range devs {
		if strings.Contains(d.Code, "BLOWER-01") && d.Name == "离心鼓风机" && d.Critical && d.Category == "鼓风机" {
			foundBlower = true
		}
	}
	if !foundBlower {
		t.Fatalf("转固设备未按清单落库：%+v", devs)
	}
	var project T41WaterProject
	if err := db.First(&project, id).Error; err != nil {
		t.Fatal(err)
	}
	if !project.TransferredToAsset || project.Status != "transferred" || project.TransferredCount != 2 {
		t.Fatalf("转固标志不正确：%+v", project)
	}

	code, body = t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/projects/"+strconv.FormatUint(uint64(id), 10)+"/transfer-assets", `{}`)
	if code != http.StatusBadRequest {
		t.Fatalf("二次转固应返回 400，实际 %d %s", code, body.Msg)
	}
	db.Model(&model.Device{}).Count(&n)
	if n != 2 {
		t.Fatalf("二次转固不应新增设备，实际 %d", n)
	}
}

func TestT41GroupCoreAssessAutofill(t *testing.T) {
	db := t41GroupDB(t, "t41_assess")
	if err := db.AutoMigrate(&model.WorkOrder{}, &model.Alarm{}, &BizLabRecord{}, &model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "金湖水质净化厂", ShortName: "金湖"}).Error; err != nil {
		t.Fatal(err)
	}
	orders := []model.WorkOrder{
		{Code: "WO-1", PlantID: 1, Type: "维修", Title: "已闭环1", Status: "done"},
		{Code: "WO-2", PlantID: 1, Type: "维修", Title: "已闭环2", Status: "done"},
		{Code: "WO-3", PlantID: 1, Type: "巡检", Title: "已闭环3", Status: "done"},
		{Code: "WO-4", PlantID: 1, Type: "维修", Title: "处理中", Status: "processing"},
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	alarms := []model.Alarm{
		{PlantID: 1, Title: "未响应", Status: "open", Category: "设备"},
		{PlantID: 1, Title: "已响应", Status: "ack", Category: "设备"},
		{PlantID: 1, Title: "已关闭1", Status: "closed", Category: "水质"},
		{PlantID: 1, Title: "已关闭2", Status: "closed", Category: "水质"},
	}
	if err := db.Create(&alarms).Error; err != nil {
		t.Fatal(err)
	}
	labs := []BizLabRecord{
		{PlantID: 1, Day: "2026-12-01", Code: "cod_out", Value: 20},
		{PlantID: 1, Day: "2026-12-02", Code: "cod_out", Value: 40},
		{PlantID: 1, Day: "2026-12-01", Code: "nh3_out", Value: 1},
		{PlantID: 1, Day: "2026-12-01", Code: "cod_in", Value: 280},
	}
	if err := db.Create(&labs).Error; err != nil {
		t.Fatal(err)
	}
	r := t41Engine(t, db)
	code, body := t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/power-bills", `{
		"plantId":1,"periodMonth":"2026-11","peakKwh":3000,"flatKwh":4000,"valleyKwh":1000,
		"peakFeeYuan":3000,"flatFeeYuan":2000,"valleyFeeYuan":500,"waterVolumeWanT":2
	}`)
	if code != 200 {
		t.Fatalf("登记电费失败 %d %s", code, body.Msg)
	}
	var bill struct {
		Bill T41FinancePowerBill `json:"bill"`
	}
	t41Recode(t, body.Data, &bill)
	if bill.Bill.TotalKwh != 8000 || bill.Bill.UnitKwhPerT != 0.4 || bill.Bill.UnitCostYuanPerT != 0.275 {
		t.Fatalf("电费服务端核算不正确：%+v", bill.Bill)
	}

	assertAssess := func(method string) {
		t.Helper()
		code, body := t41GroupCall(t, r, method, "/api/biz/t41-group/assess-autofill", `{}`)
		if code != 200 {
			t.Fatalf("%s 取数失败 %d %s", method, code, body.Msg)
		}
		var out struct {
			Plants []struct {
				PlantID    uint   `json:"plantId"`
				PlantName  string `json:"plantName"`
				WorkOrders struct {
					Total     int      `json:"total"`
					Closed    int      `json:"closed"`
					CloseRate *float64 `json:"closeRate"`
				} `json:"workOrders"`
				Alarms struct {
					Total        int      `json:"total"`
					Responded    int      `json:"responded"`
					Closed       int      `json:"closed"`
					ResponseRate *float64 `json:"responseRate"`
					CloseRate    *float64 `json:"closeRate"`
				} `json:"alarms"`
				Lab struct {
					Assessable int      `json:"assessable"`
					Passed     int      `json:"passed"`
					PassRate   *float64 `json:"passRate"`
				} `json:"lab"`
				Power struct {
					BillCount   int      `json:"billCount"`
					AvgUnitKwh  *float64 `json:"avgUnitKwhPerT"`
					AvgUnitCost *float64 `json:"avgUnitCostYuanPerT"`
					Score       *float64 `json:"score"`
				} `json:"power"`
				Score *float64 `json:"score"`
			} `json:"plants"`
		}
		t41Recode(t, body.Data, &out)
		byID := map[uint]int{}
		for i := range out.Plants {
			byID[out.Plants[i].PlantID] = i
		}
		i1, ok := byID[1]
		if !ok {
			t.Fatalf("取数结果缺少厂站 1：%+v", out.Plants)
		}
		p := out.Plants[i1]
		if p.WorkOrders.Total != 4 || p.WorkOrders.Closed != 3 || p.WorkOrders.CloseRate == nil || *p.WorkOrders.CloseRate != 75 {
			t.Fatalf("工单闭环率不正确：%+v", p.WorkOrders)
		}
		if p.Alarms.Total != 4 || p.Alarms.Responded != 3 || p.Alarms.Closed != 2 || p.Alarms.ResponseRate == nil || *p.Alarms.ResponseRate != 75 || p.Alarms.CloseRate == nil || *p.Alarms.CloseRate != 50 {
			t.Fatalf("报警率不正确：%+v", p.Alarms)
		}
		if p.Lab.Assessable != 3 || p.Lab.Passed != 2 || p.Lab.PassRate == nil || *p.Lab.PassRate != 66.67 {
			t.Fatalf("水质合格率不正确：%+v", p.Lab)
		}
		if p.Power.BillCount != 1 || p.Power.AvgUnitKwh == nil || *p.Power.AvgUnitKwh != 0.4 || p.Power.Score == nil || *p.Power.Score != 88 {
			t.Fatalf("吨水电耗不正确：%+v", p.Power)
		}
		if p.Score == nil || *p.Score != 70.47 {
			t.Fatalf("综合得分应为 70.47，实际 %v", p.Score)
		}
		i2, ok := byID[2]
		if !ok {
			t.Fatal("取数结果缺少无数据厂站 2")
		}
		empty := out.Plants[i2]
		if empty.WorkOrders.CloseRate != nil || empty.Alarms.ResponseRate != nil || empty.Lab.PassRate != nil || empty.Power.AvgUnitKwh != nil || empty.Score != nil {
			t.Fatalf("无数据厂站不应把缺测写成 0：%+v", empty)
		}
	}
	assertAssess(http.MethodGet)
	assertAssess(http.MethodPost)
}

func TestT41GroupCorePMScanIdempotent(t *testing.T) {
	db := t41GroupDB(t, "t41_pm")
	if err := db.AutoMigrate(&model.Device{}, &model.WorkOrder{}, &T29b4MaintPlan{}); err != nil {
		t.Fatal(err)
	}
	r := t41Engine(t, db)
	past := time.Now().Add(-24 * time.Hour)
	futureEquip := time.Now().Add(400 * 24 * time.Hour)
	if err := db.Create(&[]T41EamSpecialEquip{
		{PlantID: 1, EquipCode: "PV-001", EquipName: "储气罐", SpecCategory: "压力容器", CertNo: "TS-001", NextInspectAt: past, Status: "expired"},
		{PlantID: 1, EquipCode: "QC-OK", EquipName: "桥式行车", SpecCategory: "起重机械", NextInspectAt: futureEquip, Status: "valid"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.Device{
		{PlantID: 1, Code: "CR-1", Name: "关键风机", Category: "鼓风机", Critical: true, RunHours: 4200, Status: "running"},
		{PlantID: 1, Code: "CR-LOW", Name: "新风机", Category: "鼓风机", Critical: true, RunHours: 100, Status: "running"},
		{PlantID: 1, Code: "NC-1", Name: "普通泵", Category: "水泵", Critical: false, RunHours: 9000, Status: "running"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]T29b4MaintPlan{
		{Code: "MP-DUE", PlantID: 1, DeviceCode: "CR-1", DeviceName: "关键风机", Kind: "保养", Title: "季度保养", CycleDays: 90, Status: "enabled", Owner: "设备班", NextDueAt: past},
		{Code: "MP-FUT", PlantID: 1, DeviceName: "未来保养", Kind: "保养", Title: "明年保养", Status: "enabled", NextDueAt: time.Now().Add(60 * 24 * time.Hour)},
	}).Error; err != nil {
		t.Fatal(err)
	}

	scan := func() (int, int) {
		t.Helper()
		code, body := t41GroupCall(t, r, http.MethodPost, "/api/biz/t41-group/pm-scan", `{}`)
		if code != 200 {
			t.Fatalf("PM 扫描失败 %d %s", code, body.Msg)
		}
		var out struct {
			CreatedCount int `json:"createdCount"`
			SkippedCount int `json:"skippedCount"`
			Created      []struct {
				Kind string `json:"kind"`
			} `json:"created"`
		}
		t41Recode(t, body.Data, &out)
		return out.CreatedCount, out.SkippedCount
	}
	created, skipped := scan()
	if created != 3 || skipped != 0 {
		t.Fatalf("首次扫描应生成 3 张保养工单，实际 created=%d skipped=%d", created, skipped)
	}
	var n int64
	if err := db.Model(&model.WorkOrder{}).Where("type = ?", "保养").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("保养工单应为 3 张，实际 %d", n)
	}
	var orders []model.WorkOrder
	db.Where("type = ?", "保养").Find(&orders)
	for _, w := range orders {
		if w.Status != "pending" || !strings.Contains(w.Content, "t41pm:") {
			t.Fatalf("工单不是进行中的 PM 单：%+v", w)
		}
	}
	created, skipped = scan()
	if created != 0 || skipped != 3 {
		t.Fatalf("重复扫描不应再生单，实际 created=%d skipped=%d", created, skipped)
	}
	if err := db.Model(&model.WorkOrder{}).Where("type = ?", "保养").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("重复扫描后保养工单仍应为 3 张，实际 %d", n)
	}
}

func TestT41GroupCorePolishEmptyAndIdempotent(t *testing.T) {
	empty := t41GroupDB(t, "t41_polish_empty")
	before := t41TableNames(t, empty)
	if err := PolishT41GroupCoreDemoData(empty); err != nil {
		t.Fatal(err)
	}
	after := t41TableNames(t, empty)
	if strings.Join(before, ",") != strings.Join(after, ",") || strings.Contains(strings.Join(after, ","), "iot_device") {
		t.Fatalf("空库不应建表 before=%v after=%v", before, after)
	}

	zero := t41GroupDB(t, "t41_polish_zero")
	if err := zero.AutoMigrate(&IotDevice{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT41GroupCoreDemoData(zero); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := zero.Model(&IotDevice{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("0 行库不应插入设备，实际 %d", n)
	}
	if err := PolishT41GroupCoreDemoData(zero); err != nil {
		t.Fatal(err)
	}

	db := t41GroupDB(t, "t41_polish_rows")
	if err := db.AutoMigrate(&IotDevice{}); err != nil {
		t.Fatal(err)
	}
	staleAt := time.Now().Add(-40 * 24 * time.Hour).UTC().Truncate(time.Second)
	freshAt := time.Now().Add(-20 * time.Second).UTC().Truncate(time.Second)
	recentOff := time.Now().Add(-30 * time.Minute).UTC().Truncate(time.Second)
	rows := make([]IotDevice, 0, 27)
	for i := 0; i < 25; i++ {
		seen := staleAt
		rows = append(rows, IotDevice{
			IotCode: "STALE-" + strconv.Itoa(i+1), Name: "过期演示终端", ProductKey: "flow_meter",
			PlantID: 1, Online: false, LastSeen: &seen,
		})
	}
	rows = append(rows, IotDevice{
		IotCode: "KEEP-ONLINE", Name: "近期在线", ProductKey: "flow_meter", PlantID: 1, Online: true, LastSeen: &freshAt,
	})
	rows = append(rows, IotDevice{
		IotCode: "RECENT-OFF", Name: "近半小时离线", ProductKey: "flow_meter", PlantID: 1, Online: false, LastSeen: &recentOff,
	})
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT41GroupCoreDemoData(db); err != nil {
		t.Fatal(err)
	}
	on, total := t41OnlineRate(t, db)
	if total != 27 || float64(on)/float64(total) < 0.95 {
		t.Fatalf("校准后在线率应不低于 95%%，实际 %d/%d", on, total)
	}
	var keep, off IotDevice
	if err := db.Where("iot_code = ?", "KEEP-ONLINE").First(&keep).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("iot_code = ?", "RECENT-OFF").First(&off).Error; err != nil {
		t.Fatal(err)
	}
	if !keep.Online || keep.LastSeen == nil || keep.LastSeen.UTC().Unix() != freshAt.Unix() {
		t.Fatalf("已在线设备不应被改写：%+v", keep)
	}
	if off.Online || off.LastSeen == nil || off.LastSeen.UTC().Unix() != recentOff.Unix() {
		t.Fatalf("1 小时内离线设备不应被刷成在线：%+v", off)
	}
	var refreshed IotDevice
	if err := db.Where("iot_code = ?", "STALE-1").First(&refreshed).Error; err != nil {
		t.Fatal(err)
	}
	if !refreshed.Online || refreshed.LastSeen == nil || time.Since(*refreshed.LastSeen) > 2*time.Minute {
		t.Fatalf("长期过期心跳应被校准为在线：%+v", refreshed)
	}
	stamp := refreshed.LastSeen.UTC().Unix()
	if err := db.Model(&IotDevice{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishT41GroupCoreDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n2 int64
	if err := db.Model(&IotDevice{}).Count(&n2).Error; err != nil {
		t.Fatal(err)
	}
	if n2 != n {
		t.Fatalf("重复校准不应增行 %d -> %d", n, n2)
	}
	if err := db.Where("iot_code = ?", "STALE-1").First(&refreshed).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.LastSeen == nil || refreshed.LastSeen.UTC().Unix() != stamp {
		t.Fatalf("重复校准不应改写已恢复的心跳：%v", refreshed.LastSeen)
	}
	on2, total2 := t41OnlineRate(t, db)
	if on2 != on || total2 != total {
		t.Fatalf("重复校准改变了在线率 %d/%d -> %d/%d", on, total, on2, total2)
	}
}

func TestT41SettleFeeUnitConversion(t *testing.T) {
	if got := t41SettleFee(100, 2.0, 1.0, 50000); got != 195.0 {
		t.Fatalf("100万t*2.0*1.0 - 50000元 应为 195.0 万元，实际 %v", got)
	}
	if got := t41SettleFee(200, 1.85, 1.0, 8000); got != 369.2 {
		t.Fatalf("200万t*1.85*1.0 - 8000元 应为 369.2 万元，实际 %v", got)
	}
	if got := t41SettleFee(10, 1.0, 1.0, 500000); got != 0 {
		t.Fatalf("扣款超出应收时实付应钳制为 0，实际 %v", got)
	}
}

func t41OnlineRate(t *testing.T, db *gorm.DB) (int, int) {
	t.Helper()
	var devs []IotDevice
	if err := db.Find(&devs).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	on := 0
	for _, d := range devs {
		if iotDeviceOnline(d, 60, now) {
			on++
		}
	}
	return on, len(devs)
}

func t41TableNames(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var names []string
	if err := db.Raw("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name").Scan(&names).Error; err != nil {
		t.Fatal(err)
	}
	return names
}
