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
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t41SupplyTestEnv(t *testing.T, withPubNotice bool) (*H, *gin.Engine, uint, uint) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t41_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		&T41DmaBalance{}, &T41SupplyBurstValve{}, &T41SupplyBigMeter{}, &T41SecTankClean{},
	)
	if withPubNotice {
		models = append(models, &PubServiceNotice{})
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "金湖供水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "外区水厂", Type: "plant"},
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
	h.registerT41SupplyOps(api)
	return h, r, 1, 2
}

func t41SupplyDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func TestT41SupplyOpsCjj92AndMnfMath(t *testing.T) {
	h, r, p1, p2 := t41SupplyTestEnv(t, true)

	// 1. 新增 DMA 水平衡：Input=10000, AuthBilled=8500, AuthUnbilled=300, Apparent=200
	//    NRW = (10000-8500)/10000 = 15.0%
	//    RWL = (10000-8800)/10000 = 12.0%
	//    Rn  = 1.2 + 0.8 + 0.7 + 0.4 = 3.1%
	//    RBL = 12.0 - 3.1 = 8.9% <= 9.0% -> 一级(<=10%) 且 PolicyTargetMet=true
	//    MNF: 120 - 84.5 = 35.5 m3/h
	code, res := t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/dma-balances", map[string]any{
		"plantId": p1, "dmaCode": "DMA-T41-A", "dmaName": "姑苏古城DMA", "periodMonth": "2026-12",
		"inputM3": 10000, "authBilledM3": 8500, "authUnbilledM3": 300, "apparentLossM3": 200,
		"corrMeterPct": 1.2, "corrPipePct": 0.8, "corrPressurePct": 0.7, "corrFrostPct": 0.4,
		"mnfGrossM3h": 120.0, "mnfLegalNightM3h": 84.5,
	})
	if code != 200 {
		t.Fatalf("create dma balance failed: %d %v", code, res)
	}
	d := res["data"].(map[string]any)
	id := uint(d["id"].(float64))
	if math.Abs(d["rawLossPct"].(float64)-15.0) > 0.01 {
		t.Fatalf("NRW mismatch: got %v, want 15.0", d["rawLossPct"])
	}
	if math.Abs(d["basicLeakPct"].(float64)-12.0) > 0.01 {
		t.Fatalf("RWL mismatch: got %v, want 12.0", d["basicLeakPct"])
	}
	if math.Abs(d["totalCorrPct"].(float64)-3.1) > 0.01 {
		t.Fatalf("Rn mismatch: got %v, want 3.1", d["totalCorrPct"])
	}
	if math.Abs(d["correctedRblPct"].(float64)-8.9) > 0.01 {
		t.Fatalf("RBL mismatch: got %v, want 8.9", d["correctedRblPct"])
	}
	if d["cjjGrade"] != "一级(<=10%)" || d["policyTargetMet"] != true {
		t.Fatalf("unexpected grade/policy: %v / %v", d["cjjGrade"], d["policyTargetMet"])
	}
	if math.Abs(d["realLossM3"].(float64)-1000.0) > 0.01 {
		t.Fatalf("RealLoss mismatch: got %v, want 1000.0", d["realLossM3"])
	}
	if math.Abs(d["mnfSuspectLeakM3h"].(float64)-35.5) > 0.01 {
		t.Fatalf("MNF suspect mismatch: got %v, want 35.5", d["mnfSuspectLeakM3h"])
	}

	// 2. PUT 调整修正参数至 Rn=1.0% -> RBL=11.0% (二级(<=12%), PolicyTargetMet=false), MNF<合法基线时截断为 0
	code, res = t41SupplyDoJSON(t, r, http.MethodPut, "/api/biz/t41-supply/dma-balances/"+strconv.Itoa(int(id)), map[string]any{
		"inputM3": 10000, "authBilledM3": 8500, "authUnbilledM3": 300, "apparentLossM3": 200,
		"corrMeterPct": 0.4, "corrPipePct": 0.3, "corrPressurePct": 0.3, "corrFrostPct": 0.0,
		"mnfGrossM3h": 60.0, "mnfLegalNightM3h": 75.0,
	})
	if code != 200 {
		t.Fatalf("update dma balance failed: %d %v", code, res)
	}
	d = res["data"].(map[string]any)
	if math.Abs(d["correctedRblPct"].(float64)-11.0) > 0.01 || d["cjjGrade"] != "二级(<=12%)" || d["policyTargetMet"] != false {
		t.Fatalf("unexpected updated grade/policy: rbl=%v grade=%v policy=%v", d["correctedRblPct"], d["cjjGrade"], d["policyTargetMet"])
	}
	if math.Abs(d["mnfSuspectLeakM3h"].(float64)-0.0) > 0.01 {
		t.Fatalf("MNF suspect should clamp to 0, got %v", d["mnfSuspectLeakM3h"])
	}

	// 3. 触发 MNF 检漏任务生成工单
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/dma-balances/"+strconv.Itoa(int(id))+"/trigger-leak", map[string]any{})
	if code != 200 {
		t.Fatalf("trigger leak failed: %d %v", code, res)
	}
	var woCnt int64
	h.DB.Model(&model.WorkOrder{}).Where("plant_id = ?", p1).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("expected 1 work order created, got %d", woCnt)
	}

	// 4. 越权厂站访问拦截 403
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/dma-balances", map[string]any{
		"plantId": p2, "dmaCode": "DMA-OUT", "dmaName": "越权分区", "inputM3": 1000, "authBilledM3": 900,
	})
	if code != 403 {
		t.Fatalf("expected 403 for unauthorized plant, got %d", code)
	}
}

func TestT41SupplyOpsBurstCloseAndReopenGate(t *testing.T) {
	h, r, p1, _ := t41SupplyTestEnv(t, true)

	// 1. 登记爆管事件
	code, res := t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts", map[string]any{
		"plantId": p1, "location": "人民路DN400主管", "pipeDnMm": 400,
		"valveList": "V-01,V-02,V-03", "affectedHouseholds": 1200, "outageHours": 6.0,
	})
	if code != 200 {
		t.Fatalf("create burst failed: %d %v", code, res)
	}
	id := strconv.Itoa(int(res["data"].(map[string]any)["id"].(float64)))

	// 2. 确认关阀：事务内推进状态、创建 WorkOrder 与 PubServiceNotice
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/close-valves", map[string]any{})
	if code != 200 {
		t.Fatalf("close-valves failed: %d %v", code, res)
	}
	data := res["data"].(map[string]any)
	burst := data["burst"].(map[string]any)
	if burst["status"] != "valves_closed" {
		t.Fatalf("expected valves_closed, got %v", burst["status"])
	}
	if burst["workOrderId"].(float64) == 0 || burst["workOrderCode"] == "" {
		t.Fatalf("missing linked workorder: %v", burst)
	}
	if burst["noticeId"].(float64) == 0 || burst["noticeCode"] == "" {
		t.Fatalf("missing linked notice: %v", burst)
	}
	var wo model.WorkOrder
	if err := h.DB.First(&wo, uint(burst["workOrderId"].(float64))).Error; err != nil {
		t.Fatalf("workorder not found in db: %v", err)
	}
	var notice PubServiceNotice
	if err := h.DB.First(&notice, uint(burst["noticeId"].(float64))).Error; err != nil {
		t.Fatalf("notice not found in db: %v", err)
	}
	if notice.Status != "ongoing" || !notice.Published {
		t.Fatalf("unexpected notice state: %+v", notice)
	}

	// 3. 复水前硬门禁测试：未冲洗确认 -> 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/reopen", map[string]any{
		"flushedConfirmed": false, "reopenTurbidityNtu": 0.3, "reopenChlorineMgL": 0.25,
	})
	if code != 400 {
		t.Fatalf("expected 400 when flushedConfirmed=false, got %d", code)
	}

	// 4. 浊度 > 1.0 NTU -> 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/reopen", map[string]any{
		"flushedConfirmed": true, "reopenTurbidityNtu": 1.25, "reopenChlorineMgL": 0.25,
	})
	if code != 400 {
		t.Fatalf("expected 400 when turbidity > 1.0, got %d", code)
	}

	// 5. 余氯 < 0.05 mg/L -> 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/reopen", map[string]any{
		"flushedConfirmed": true, "reopenTurbidityNtu": 0.45, "reopenChlorineMgL": 0.03,
	})
	if code != 400 {
		t.Fatalf("expected 400 when chlorine < 0.05, got %d", code)
	}

	// 6. 先走冲洗与合格复检，再复水成功
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/flush-test", map[string]any{
		"flushedConfirmed": true, "reopenTurbidityNtu": 0.35, "reopenChlorineMgL": 0.22, "tester": "张化验",
	})
	if code != 200 || res["data"].(map[string]any)["gb5749Pass"] != true {
		t.Fatalf("flush-test failed: %d %v", code, res)
	}
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/reopen", map[string]any{})
	if code != 200 {
		t.Fatalf("reopen failed after passing test: %d %v", code, res)
	}
	if res["data"].(map[string]any)["status"] != "reopened" {
		t.Fatalf("expected status reopened, got %v", res["data"].(map[string]any)["status"])
	}
	h.DB.First(&notice, notice.ID)
	if notice.Status != "restored" {
		t.Fatalf("expected linked notice restored after reopen, got %s", notice.Status)
	}
}

func TestT41SupplyOpsBurstCloseWithoutNoticeTable(t *testing.T) {
	_, r, p1, _ := t41SupplyTestEnv(t, false)
	code, res := t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts", map[string]any{
		"plantId": p1, "location": "无公告表分支测试段", "pipeDnMm": 200, "valveList": "V-99",
	})
	if code != 200 {
		t.Fatalf("create burst failed: %d %v", code, res)
	}
	id := strconv.Itoa(int(res["data"].(map[string]any)["id"].(float64)))
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/bursts/"+id+"/close-valves", map[string]any{})
	if code != 200 {
		t.Fatalf("close-valves without pub_service_notices table should succeed safely: %d %v", code, res)
	}
	if res["data"].(map[string]any)["burst"].(map[string]any)["workOrderId"].(float64) == 0 {
		t.Fatal("expected workOrderId created even without notice table")
	}
}

func TestT41SupplyOpsBigMeterAndTankCleanGate(t *testing.T) {
	_, r, p1, _ := t41SupplyTestEnv(t, true)

	// 1. 大口径水表强检与更换
	overdueDate := time.Now().AddDate(-2, -1, 0).Format("2006-01-02")
	code, res := t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/big-meters", map[string]any{
		"plantId": p1, "meterCode": "BM-TEST-01", "userName": "市第一中学",
		"dnMm": 150, "meterType": "电磁", "lastVerifyAt": overdueDate, "verifyCycleYears": 2, "deviationPct": 2.4,
	})
	if code != 200 {
		t.Fatalf("create big meter failed: %d %v", code, res)
	}
	m := res["data"].(map[string]any)
	if m["isDueSoon"] != true || m["status"] != "due_verify" {
		t.Fatalf("expected overdue meter due_verify & isDueSoon=true, got %v / %v", m["status"], m["isDueSoon"])
	}
	mid := strconv.Itoa(int(m["id"].(float64)))
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/big-meters/"+mid+"/verify", map[string]any{
		"deviationPct": 0.35, "verifyCycleYears": 2,
	})
	if code != 200 || res["data"].(map[string]any)["withinTolerance"] != true {
		t.Fatalf("verify big meter failed: %d %v", code, res)
	}
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/big-meters/"+mid+"/replace", map[string]any{
		"reason": "升级超声远传水表", "newMeterCode": "BM-TEST-02", "newMeterType": "超声",
	})
	if code != 200 || res["data"].(map[string]any)["newMeter"] == nil {
		t.Fatalf("replace big meter failed: %d %v", code, res)
	}

	// 2. 二供水箱半年清洗与 GB 5749 结案硬门禁
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans", map[string]any{
		"plantId": p1, "pumpRoomName": "锦绣苑二供泵房", "tankCode": "TK-TEST-01",
		"volumeM3": 100, "cleanCompany": "专业清洗队",
	})
	if code != 200 {
		t.Fatalf("create tank clean failed: %d %v", code, res)
	}
	tid := strconv.Itoa(int(res["data"].(map[string]any)["id"].(float64)))

	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/start", map[string]any{})
	if code != 200 {
		t.Fatalf("start tank clean failed: %d", code)
	}
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/finish-clean", map[string]any{})
	if code != 200 {
		t.Fatalf("finish tank clean failed: %d", code)
	}

	// 无复检结案拦截 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/close", map[string]any{})
	if code != 400 {
		t.Fatalf("expected 400 closing without lab test, got %d", code)
	}
	// 浊度超标拦截 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/close", map[string]any{
		"turbidityNtu": 1.3, "freeChlorineMgL": 0.25, "microbialPass": true,
	})
	if code != 400 {
		t.Fatalf("expected 400 closing with turbidity > 1.0, got %d", code)
	}
	// 余氯不足拦截 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/close", map[string]any{
		"turbidityNtu": 0.3, "freeChlorineMgL": 0.02, "microbialPass": true,
	})
	if code != 400 {
		t.Fatalf("expected 400 closing with chlorine < 0.05, got %d", code)
	}
	// 微生物未合格拦截 400
	code, _ = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/close", map[string]any{
		"turbidityNtu": 0.3, "freeChlorineMgL": 0.25, "microbialPass": false,
	})
	if code != 400 {
		t.Fatalf("expected 400 closing with microbialPass=false, got %d", code)
	}
	// 合格复检成功结案
	code, res = t41SupplyDoJSON(t, r, http.MethodPost, "/api/biz/t41-supply/tank-cleans/"+tid+"/close", map[string]any{
		"turbidityNtu": 0.28, "freeChlorineMgL": 0.26, "microbialPass": true, "labReportNo": "LAB-998",
	})
	if code != 200 {
		t.Fatalf("close with valid lab test failed: %d %v", code, res)
	}
	closed := res["data"].(map[string]any)
	if closed["status"] != "closed" || closed["labPass"] != true {
		t.Fatalf("unexpected closed tank clean state: %v", closed)
	}
}

func TestT41SupplyOpsPolishDemoDataIdempotentAndEmptyGuard(t *testing.T) {
	if err := PolishT41SupplyOpsDemoData(nil); err != nil {
		t.Fatalf("nil db should be no-op: %v", err)
	}

	// 空库（无 Plant 表/无 Plant 行）守卫
	emptyDB, err := gorm.Open(sqlite.Open("file:t41_empty_guard?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := emptyDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT41SupplyOpsDemoData(emptyDB); err != nil {
		t.Fatalf("empty db should be no-op: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T41DmaBalance{}) {
		t.Fatal("empty db guard must skip migrating demo tables when no plants exist")
	}

	// 有厂站库：首次写入 + 二次幂等
	h, _, _, _ := t41SupplyTestEnv(t, true)
	if err := PolishT41SupplyOpsDemoData(h.DB); err != nil {
		t.Fatalf("first polish failed: %v", err)
	}
	countAll := func() [4]int64 {
		var c [4]int64
		h.DB.Model(&T41DmaBalance{}).Count(&c[0])
		h.DB.Model(&T41SupplyBurstValve{}).Count(&c[1])
		h.DB.Model(&T41SupplyBigMeter{}).Count(&c[2])
		h.DB.Model(&T41SecTankClean{}).Count(&c[3])
		return c
	}
	first := countAll()
	for i, n := range first {
		if n == 0 {
			t.Fatalf("table %d should have demo rows after first polish", i)
		}
	}
	if err := PolishT41SupplyOpsDemoData(h.DB); err != nil {
		t.Fatalf("second polish failed: %v", err)
	}
	second := countAll()
	if first != second {
		t.Fatalf("PolishT41SupplyOpsDemoData not idempotent: %v -> %v", first, second)
	}
}
