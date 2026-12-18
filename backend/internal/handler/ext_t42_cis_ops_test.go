package handler

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t42CisTestEnv(t *testing.T) (*H, *gin.Engine, uint, uint) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t42cis_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	models := append(model.All(),
		&BizRolePerm{}, &BizAuditLog{}, &BizMessage{}, &BizWoLog{},
		&T42CisAccount{}, &T42CisMeterReading{}, &T42CisInstallApp{}, &T42HotlineTicket{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "金湖供水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "外区供水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "金湖供水厂", ShortName: "金湖厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "外区供水厂", ShortName: "外区厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "jinhu", Name: "金湖厂长", RoleID: 1, OrgID: 2})

	h := &H{DB: db}
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   10,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	h.registerT42CisOps(api)
	return h, r, 1, 2
}

func t42CisDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, url, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s 非法 JSON 响应 (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestT42CisMeterReadingVerifyAndBillGate(t *testing.T) {
	h, r, p1, p2 := t42CisTestEnv(t)

	// 1. 新建供水户表档案（初始余额 500，上期读数 100）
	code, res := t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/accounts", map[string]any{
		"plantId": p1, "customerName": "湖畔社区测试户", "customerType": "居民",
		"address": "湖畔路 1 号", "meterCode": "WM-T42-01", "meterDnMm": 20,
		"lastReading": 100, "balanceYuan": 500,
	})
	if code != 200 {
		t.Fatalf("create account failed: %d %v", code, res)
	}
	acctID := uint(res["data"].(map[string]any)["id"].(float64))

	// 2. 倒走抄表（CurrIndex=85 < LastIndex=100）-> 强制 NeedVerify=true, Status=pending_verify
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings", map[string]any{
		"accountId": acctID, "periodMonth": "2026-11", "lastIndex": 100, "currIndex": 85, "prevMonthUsageM3": 20,
	})
	if code != 200 {
		t.Fatalf("create reverse reading failed: %d %v", code, res)
	}
	d := res["data"].(map[string]any)
	revID := strconv.Itoa(int(d["id"].(float64)))
	if d["needVerify"] != true || d["status"] != "pending_verify" {
		t.Fatalf("expected pending_verify for reverse reading, got needVerify=%v status=%v", d["needVerify"], d["status"])
	}
	if math.Abs(d["usageM3"].(float64)-(-15)) > 0.01 {
		t.Fatalf("expected usageM3=-15, got %v", d["usageM3"])
	}

	// 3. 未复核直接出账 -> 拦截返回 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings/"+revID+"/bill", map[string]any{})
	if code != 400 {
		t.Fatalf("expected 400 when billing unverified reverse reading, got %d", code)
	}

	// 4. 暴增 > 150% 抄表（PrevMonthUsage=100, LastIndex=100, CurrIndex=360 -> Usage=260, Spike=160% > 150%）
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings", map[string]any{
		"accountId": acctID, "periodMonth": "2026-12", "lastIndex": 100, "currIndex": 360, "prevMonthUsageM3": 100,
	})
	if code != 200 {
		t.Fatalf("create spike reading failed: %d %v", code, res)
	}
	d = res["data"].(map[string]any)
	spikeID := strconv.Itoa(int(d["id"].(float64)))
	if d["needVerify"] != true || d["status"] != "pending_verify" {
		t.Fatalf("expected pending_verify for spike reading, got needVerify=%v status=%v", d["needVerify"], d["status"])
	}
	if math.Abs(d["spikePct"].(float64)-160.0) > 0.01 {
		t.Fatalf("expected spikePct=160, got %v", d["spikePct"])
	}

	// 5. 暴增未复核直接出账 -> 拦截返回 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings/"+spikeID+"/bill", map[string]any{})
	if code != 400 {
		t.Fatalf("expected 400 when billing unverified spike reading, got %d", code)
	}

	// 6. 复核意见为空 -> 拦截返回 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings/"+spikeID+"/verify", map[string]any{
		"verifyNote": "   ",
	})
	if code != 400 {
		t.Fatalf("expected 400 for empty verifyNote, got %d", code)
	}

	// 7. 填写复核意见通过 -> verified，随后出账成功并扣减户表余额
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings/"+spikeID+"/verify", map[string]any{
		"verifyNote": "现场核表表码无误，系花园浇灌集中用水",
	})
	if code != 200 {
		t.Fatalf("verify spike reading failed: %d %v", code, res)
	}
	if res["data"].(map[string]any)["status"] != "verified" {
		t.Fatalf("expected verified status, got %v", res["data"])
	}

	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/readings/"+spikeID+"/bill", map[string]any{})
	if code != 200 {
		t.Fatalf("bill verified reading failed: %d %v", code, res)
	}
	billData := res["data"].(map[string]any)
	readingOut := billData["reading"].(map[string]any)
	acctOut := billData["account"].(map[string]any)
	if readingOut["status"] != "billed" {
		t.Fatalf("expected billed status, got %v", readingOut["status"])
	}
	// 260 * 3.2 = 832.0; 余额 500 - 832 = -332 -> 欠费 arrears
	if math.Abs(readingOut["waterFeeYuan"].(float64)-832.0) > 0.01 {
		t.Fatalf("expected waterFeeYuan=832, got %v", readingOut["waterFeeYuan"])
	}
	if math.Abs(acctOut["balanceYuan"].(float64)-(-332.0)) > 0.01 || acctOut["status"] != "arrears" {
		t.Fatalf("expected account balance=-332 arrears, got %v %v", acctOut["balanceYuan"], acctOut["status"])
	}

	// 8. 越权厂站访问拦截 403
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/accounts", map[string]any{
		"plantId": p2, "customerName": "越权户", "address": "外区路", "meterCode": "WM-OUT",
	})
	if code != 403 {
		t.Fatalf("expected 403 for unauthorized plant, got %d", code)
	}
	var cnt int64
	h.DB.Model(&T42CisAccount{}).Where("plant_id = ?", p2).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("unauthorized plant account should not be created")
	}
}

func TestT42CisInstallAppStateMachineAndAutoAccount(t *testing.T) {
	h, r, p1, _ := t42CisTestEnv(t)

	// 1. 申请报装 -> applied
	code, res := t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps", map[string]any{
		"plantId": p1, "applicantName": "苏城新材料厂", "customerType": "工业",
		"phone": "13800138000", "projectAddr": "高新区科技路 88 号", "pipeDnMm": 100, "expectedFlowTpd": 150,
	})
	if code != 200 {
		t.Fatalf("create install app failed: %d %v", code, res)
	}
	appMap := res["data"].(map[string]any)
	id := strconv.Itoa(int(appMap["id"].(float64)))
	appID := uint(appMap["id"].(float64))

	// 2. 跳步拦截：applied 直接跳 budgeted -> 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps/"+id+"/advance", map[string]any{
		"targetStatus": "budgeted", "budgetYuan": 50000,
	})
	if code != 400 {
		t.Fatalf("expected 400 when jumping applied -> budgeted, got %d", code)
	}

	// 3. 推进到 surveyed
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps/"+id+"/advance", map[string]any{
		"targetStatus": "surveyed", "surveyNote": "干管接驳条件具备",
	})
	if code != 200 {
		t.Fatalf("advance to surveyed failed: %d", code)
	}

	// 4. 逆行拦截：surveyed 退回 applied -> 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps/"+id+"/advance", map[string]any{
		"targetStatus": "applied",
	})
	if code != 400 {
		t.Fatalf("expected 400 when reversing surveyed -> applied, got %d", code)
	}

	// 5. 逐级推进 budgeted -> contracted -> constructed -> meter_installed
	steps := []map[string]any{
		{"targetStatus": "budgeted", "budgetYuan": 68000.0},
		{"targetStatus": "contracted", "contractNo": "HT-2026-8899"},
		{"targetStatus": "constructed", "constructTeam": "管网安装三队"},
		{"targetStatus": "meter_installed", "meterCode": "WM-NEW-10088"},
	}
	for _, st := range steps {
		code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps/"+id+"/advance", st)
		if code != 200 {
			t.Fatalf("advance step %v failed: %d %v", st["targetStatus"], code, res)
		}
	}

	// 6. 推进到 accepted -> 单事务自动在 t42_cis_accounts 新建并绑定户表档案
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps/"+id+"/advance", map[string]any{
		"targetStatus": "accepted",
	})
	if code != 200 {
		t.Fatalf("advance to accepted failed: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	appOut := data["app"].(map[string]any)
	acctOut := data["account"].(map[string]any)
	if appOut["status"] != "accepted" {
		t.Fatalf("expected accepted status, got %v", appOut["status"])
	}
	if appOut["accountId"].(float64) == 0 || appOut["accountCode"] == "" {
		t.Fatalf("expected bound accountId and accountCode, got %v", appOut)
	}
	var dbAcct T42CisAccount
	if err := h.DB.First(&dbAcct, uint(appOut["accountId"].(float64))).Error; err != nil {
		t.Fatalf("auto-created account not found in db: %v", err)
	}
	if dbAcct.InstallAppID != appID || dbAcct.MeterCode != "WM-NEW-10088" || dbAcct.AccountCode != acctOut["accountCode"] {
		t.Fatalf("bound account mismatch: %+v", dbAcct)
	}

	// 7. 已验收后不可重复推进 -> 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/install-apps/"+id+"/advance", map[string]any{
		"targetStatus": "accepted",
	})
	if code != 400 {
		t.Fatalf("expected 400 when re-advancing accepted app, got %d", code)
	}
}

func TestT42CisHotlineTicketWorkOrderAndSatisfyGate(t *testing.T) {
	h, r, p1, _ := t42CisTestEnv(t)

	// 1. 登记 96xxx 热线工单
	code, res := t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets", map[string]any{
		"plantId": p1, "callerName": "孙先生", "callerPhone": "13900139000",
		"category": "停水报修", "address": "文化路 55 号", "content": "楼前阀门井冒水导致停水", "urgency": "紧急",
	})
	if code != 200 {
		t.Fatalf("create ticket failed: %d %v", code, res)
	}
	tMap := res["data"].(map[string]any)
	id := strconv.Itoa(int(tMap["id"].(float64)))
	if tMap["hotlineNo"] != "96011" || tMap["status"] != "open" {
		t.Fatalf("unexpected hotline ticket defaults: %v", tMap)
	}

	// 2. 派发运维工单 -> 创建真实 model.WorkOrder
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/to-wo", map[string]any{})
	if code != 200 {
		t.Fatalf("to-wo failed: %d %v", code, res)
	}
	woData := res["data"].(map[string]any)
	ticketOut := woData["ticket"].(map[string]any)
	woOut := woData["workOrder"].(map[string]any)
	if ticketOut["status"] != "dispatched" || ticketOut["workOrderId"].(float64) == 0 {
		t.Fatalf("expected dispatched ticket with workOrderId, got %v", ticketOut)
	}
	var dbWO model.WorkOrder
	if err := h.DB.First(&dbWO, uint(woOut["id"].(float64))).Error; err != nil {
		t.Fatalf("WorkOrder not found in db: %v", err)
	}
	if dbWO.Priority != 1 {
		t.Fatalf("expected priority 1 for urgent ticket, got %d", dbWO.Priority)
	}

	// 3. 防重复生单 -> 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/to-wo", map[string]any{})
	if code != 400 {
		t.Fatalf("expected 400 on duplicate to-wo, got %d", code)
	}

	// 4. 处置完成 -> handled
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/handle", map[string]any{
		"visitNote": "已完成抢修换阀通水",
	})
	if code != 200 {
		t.Fatalf("handle ticket failed: %d", code)
	}

	// 5. 未评分(0) 与 低满意度(2) 拒绝直接结案 -> 400
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/close", map[string]any{
		"satisfyScore": 0,
	})
	if code != 400 {
		t.Fatalf("expected 400 when closing with score=0, got %d", code)
	}
	code, _ = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/close", map[string]any{
		"satisfyScore": 2, "visitNote": "居民反映恢复后水压偏低",
	})
	if code != 400 {
		t.Fatalf("expected 400 when closing with score=2, got %d", code)
	}

	// 6. 转二次督办 -> supervising
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/supervise", map[string]any{
		"satisfyScore": 2, "visitNote": "转二次督办调节楼栋减压阀",
	})
	if code != 200 || res["data"].(map[string]any)["status"] != "supervising" {
		t.Fatalf("supervise failed: %d %v", code, res)
	}

	// 7. 复查回访满意(5分) -> 结案成功
	code, res = t42CisDoJSON(t, r, http.MethodPost, "/api/biz/t42-cis/tickets/"+id+"/close", map[string]any{
		"satisfyScore": 5, "visitNote": "压力恢复正常，回访满意",
	})
	if code != 200 || res["data"].(map[string]any)["status"] != "closed" {
		t.Fatalf("close after supervise failed: %d %v", code, res)
	}

	// 8. 热线统计接口
	code, res = t42CisDoJSON(t, r, http.MethodGet, "/api/biz/t42-cis/hotline-stats", nil)
	if code != 200 {
		t.Fatalf("hotline-stats failed: %d %v", code, res)
	}
	stats := res["data"].(map[string]any)
	if int(stats["total"].(float64)) != 1 || math.Abs(stats["avgSatisfyScore"].(float64)-5.0) > 0.01 {
		t.Fatalf("unexpected hotline stats: %v", stats)
	}
}

func TestT42CisDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	// 1. 完全空库：不建表且直接返回 nil
	emptyDB, err := gorm.Open(sqlite.Open("file:t42cis_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT42CisDemoData(emptyDB); err != nil {
		t.Fatalf("empty db should return nil: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T42CisAccount{}) ||
		emptyDB.Migrator().HasTable(&T42CisMeterReading{}) ||
		emptyDB.Migrator().HasTable(&T42CisInstallApp{}) ||
		emptyDB.Migrator().HasTable(&T42HotlineTicket{}) {
		t.Fatal("PolishT42CisDemoData must not create tables on empty db")
	}

	// 2. 存在 plants 表但 0 行：仍不建表且返回 nil
	zeroPlantDB, err := gorm.Open(sqlite.Open("file:t42cis_zero_plants?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroPlantDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT42CisDemoData(zeroPlantDB); err != nil {
		t.Fatalf("zero-plant db should return nil: %v", err)
	}
	if zeroPlantDB.Migrator().HasTable(&T42CisAccount{}) {
		t.Fatal("PolishT42CisDemoData must not create tables when plants has 0 rows")
	}

	// 3. 有厂站数据：幂等灌入验证
	h, _, _, _ := t42CisTestEnv(t)
	if err := PolishT42CisDemoData(h.DB); err != nil {
		t.Fatalf("first PolishT42CisDemoData failed: %v", err)
	}
	var acct1, read1, app1, tkt1 int64
	h.DB.Model(&T42CisAccount{}).Count(&acct1)
	h.DB.Model(&T42CisMeterReading{}).Count(&read1)
	h.DB.Model(&T42CisInstallApp{}).Count(&app1)
	h.DB.Model(&T42HotlineTicket{}).Count(&tkt1)
	if acct1 == 0 || read1 == 0 || app1 == 0 || tkt1 == 0 {
		t.Fatalf("expected demo rows seeded, got acct=%d read=%d app=%d tkt=%d", acct1, read1, app1, tkt1)
	}

	// 验证存在待复核抄表记录且可直接触发 400 门禁
	var pendingCnt int64
	h.DB.Model(&T42CisMeterReading{}).Where("need_verify = ? AND status = ?", true, "pending_verify").Count(&pendingCnt)
	if pendingCnt < 2 {
		t.Fatalf("expected >= 2 pending_verify readings (reverse + spike), got %d", pendingCnt)
	}

	// 二次调用 100% 幂等
	if err := PolishT42CisDemoData(h.DB); err != nil {
		t.Fatalf("second PolishT42CisDemoData failed: %v", err)
	}
	var acct2, read2, app2, tkt2 int64
	h.DB.Model(&T42CisAccount{}).Count(&acct2)
	h.DB.Model(&T42CisMeterReading{}).Count(&read2)
	h.DB.Model(&T42CisInstallApp{}).Count(&app2)
	h.DB.Model(&T42HotlineTicket{}).Count(&tkt2)
	if acct1 != acct2 || read1 != read2 || app1 != app2 || tkt1 != tkt2 {
		t.Fatalf("PolishT42CisDemoData is not idempotent: (%d,%d,%d,%d) vs (%d,%d,%d,%d)",
			acct1, read1, app1, tkt1, acct2, read2, app2, tkt2)
	}
}
