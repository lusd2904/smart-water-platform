package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var t44OpenDBSeq atomic.Uint64

func t44OpenNewDB(t *testing.T, withTables bool) *gorm.DB {
	t.Helper()
	name := strings.ReplaceAll(t.Name(), "/", "_")
	dsn := fmt.Sprintf("file:t44open_%s_%d?mode=memory&cache=shared", name, t44OpenDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if withTables {
		if err := db.AutoMigrate(&T42CisInstallApp{}, &T42HotlineTicket{}); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func t44OpenNewRouter(t *testing.T, db *gorm.DB) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &H{DB: db}
	open := r.Group("/api/open")
	h.registerT44OpenProgress(open)
	return r
}

func t44OpenDoGet(t *testing.T, r *gin.Engine, url, clientIP string) (int, map[string]any, string, http.Header) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	if clientIP != "" {
		req.RemoteAddr = clientIP + ":23456"
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	raw := w.Body.String()
	var parsed map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	return w.Code, parsed, raw, w.Header()
}

// TestT44OpenInstallQueryAndMasking 验证报装进度查询 200 响应、7 步流程映射与严格脱敏断言
func TestT44OpenInstallQueryAndMasking(t *testing.T) {
	db := t44OpenNewDB(t, true)
	now := time.Now().Add(-48 * time.Hour)
	acceptedAt := time.Now().Add(-6 * time.Hour)
	apps := []T42CisInstallApp{
		{
			AppCode:         "T44-BZ-001",
			PlantID:         1,
			ApplicantName:   "苏水餐饮管理中心",
			CustomerType:    "商业",
			Phone:           "13805128802",
			ProjectAddr:     "人民路268号内部涉密门牌地址",
			PipeDnMm:        50,
			ExpectedFlowTpd: 45,
			SurveyNote:      "内部勘察纪要",
			BudgetYuan:      98765.43,
			ContractNo:      "HT-INTERNAL-9988",
			ConstructTeam:   "内部一队",
			MeterCode:       "WM-INTERNAL-01",
			AccountID:       101,
			AccountCode:     "KH-0001",
			Status:          "meter_installed",
			Handler:         "王内部经办人",
			AppliedAt:       &now,
		},
		{
			AppCode:       "T44-BZ-002",
			PlantID:       1,
			ApplicantName: "张三",
			CustomerType:  "居民",
			Phone:         "13913501122",
			ProjectAddr:   "湖畔路18号",
			PipeDnMm:      20,
			Status:        "accepted",
			Handler:       "李内部经办人",
			AppliedAt:     &now,
			AcceptedAt:    &acceptedAt,
		},
	}
	if err := db.Create(&apps).Error; err != nil {
		t.Fatal(err)
	}

	r := t44OpenNewRouter(t, db)
	code, body, raw, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=T44-BZ-001&phone4=8802", "10.10.1.1")
	if code != http.StatusOK {
		t.Fatalf("期望 HTTP 200，实际 %d: %s", code, raw)
	}
	if body["code"] != float64(0) {
		t.Fatalf("期望业务码 0，实际 %v", body["code"])
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("data 字段类型异常: %T", body["data"])
	}
	if data["appCode"] != "T44-BZ-001" {
		t.Fatalf("appCode 异常: %v", data["appCode"])
	}
	if data["applicantMasked"] != "苏******心" {
		t.Fatalf("申请人脱敏异常，实际 %v", data["applicantMasked"])
	}
	if data["status"] != "meter_installed" || data["statusLabel"] != "装表接水" {
		t.Fatalf("状态映射异常: status=%v label=%v", data["status"], data["statusLabel"])
	}
	if data["stepIndex"] != float64(5) {
		t.Fatalf("期望 stepIndex=5，实际 %v", data["stepIndex"])
	}
	steps, ok := data["steps"].([]any)
	if !ok || len(steps) != 7 || steps[0] != "报装申请" || steps[6] != "验收通水" {
		t.Fatalf("7 步流程数组异常: %v", data["steps"])
	}

	// 严格脱敏断言：绝不能包含完整手机号、地址明细、合同号、内部经办人、预算金额或 orgPath
	forbidden := []string{
		"13805128802",
		"人民路268号内部涉密门牌地址",
		"HT-INTERNAL-9988",
		"王内部经办人",
		"98765.43",
		"内部勘察纪要",
		"内部一队",
		"WM-INTERNAL-01",
		"orgPath",
		"contractNo",
		"budgetYuan",
		"projectAddr",
		"handler",
	}
	for _, s := range forbidden {
		if strings.Contains(raw, s) {
			t.Fatalf("脱敏失败：响应中泄露了敏感字段或内容 %q，响应体=%s", s, raw)
		}
	}
	if _, hasPhone := data["phone"]; hasPhone {
		t.Fatalf("脱敏失败：DTO 不应包含 phone 字段")
	}

	// 验证已验收节点 stepIndex = 6
	code2, body2, raw2, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=T44-BZ-002&phone4=1122", "10.10.1.2")
	if code2 != http.StatusOK {
		t.Fatalf("期望 HTTP 200，实际 %d: %s", code2, raw2)
	}
	data2 := body2["data"].(map[string]any)
	if data2["stepIndex"] != float64(6) || data2["statusLabel"] != "验收通水" || data2["applicantMasked"] != "张*" {
		t.Fatalf("已验收单据返回异常: %v", data2)
	}
}

// TestT44OpenAntiEnumerationAndValidation 验证防枚举字节级一致响应与入参格式校验
func TestT44OpenAntiEnumerationAndValidation(t *testing.T) {
	db := t44OpenNewDB(t, true)
	if err := db.Create(&T42CisInstallApp{
		AppCode:       "T44-BZ-ENUM",
		PlantID:       1,
		ApplicantName: "测试用户",
		CustomerType:  "居民",
		Phone:         "13812345678",
		ProjectAddr:   "保密地址",
		PipeDnMm:      20,
		Status:        "applied",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T42CisInstallApp{
		AppCode:       "T44-BZ-SHORT",
		PlantID:       1,
		ApplicantName: "无号用户",
		CustomerType:  "居民",
		Phone:         "123",
		ProjectAddr:   "保密地址",
		PipeDnMm:      20,
		Status:        "applied",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&T42HotlineTicket{
		TicketCode:  "T44-RX-ENUM",
		PlantID:     1,
		CallerName:  "陈女士",
		CallerPhone: "13900004321",
		Category:    "水压偏低",
		Status:      "open",
	}).Error; err != nil {
		t.Fatal(err)
	}

	r := t44OpenNewRouter(t, db)

	// 1. 报装防枚举：不存在编号 vs 存在编号但后4位错误 vs 预留手机号不足4位，HTTP 状态码与响应体必须字节级完全一致
	c1, _, raw1, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=NOT-EXIST-999&phone4=5678", "10.10.2.1")
	c2, _, raw2, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=T44-BZ-ENUM&phone4=9999", "10.10.2.2")
	c3, _, raw3, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=T44-BZ-SHORT&phone4=0123", "10.10.2.3")
	if c1 != http.StatusNotFound || c2 != http.StatusNotFound || c3 != http.StatusNotFound {
		t.Fatalf("防枚举状态码异常: %d / %d / %d", c1, c2, c3)
	}
	if raw1 != raw2 || raw1 != raw3 {
		t.Fatalf("防枚举失败：不同失败原因的响应体未保持字节级一致:\nraw1=%s\nraw2=%s\nraw3=%s", raw1, raw2, raw3)
	}
	if !strings.Contains(raw1, t44OpenNotFoundMsg) {
		t.Fatalf("统一未命中提示文案不符: %s", raw1)
	}

	// 2. 热线防枚举：不存在编号 vs 存在编号但后4位错误，字节级一致
	h1, _, hraw1, _ := t44OpenDoGet(t, r, "/api/open/t44/hotline/query?code=NOT-EXIST-RX&phone4=4321", "10.10.2.4")
	h2, _, hraw2, _ := t44OpenDoGet(t, r, "/api/open/t44/hotline/query?code=T44-RX-ENUM&phone4=0000", "10.10.2.5")
	if h1 != http.StatusNotFound || h2 != http.StatusNotFound || hraw1 != hraw2 {
		t.Fatalf("热线防枚举失败: %d/%d\nhraw1=%s\nhraw2=%s", h1, h2, hraw1, hraw2)
	}

	// 3. 入参校验：空编号或非4位数字返回 400
	badURLs := []string{
		"/api/open/t44/install/query?code=&phone4=1234",
		"/api/open/t44/install/query?code=T44-BZ-ENUM&phone4=12a4",
		"/api/open/t44/hotline/query?code=T44-RX-ENUM&phone4=123",
	}
	for _, u := range badURLs {
		bc, _, braw, _ := t44OpenDoGet(t, r, u, "10.10.2.6")
		if bc != http.StatusBadRequest {
			t.Fatalf("期望非法参数 %s 返回 400，实际 %d: %s", u, bc, braw)
		}
	}
}

// TestT44OpenHotlineQueryAndServiceStats 验证 96xxx 热线脱敏查询与便民服务统计汇总
func TestT44OpenHotlineQueryAndServiceStats(t *testing.T) {
	db := t44OpenNewDB(t, true)
	closedAt := time.Now().Add(-2 * time.Hour)
	apps := []T42CisInstallApp{
		{AppCode: "T44-S-1", PlantID: 1, ApplicantName: "甲公司", CustomerType: "商业", Phone: "13800001111", PipeDnMm: 50, Status: "accepted"},
		{AppCode: "T44-S-2", PlantID: 1, ApplicantName: "乙公司", CustomerType: "工业", Phone: "13800002222", PipeDnMm: 80, Status: "surveyed"},
		{AppCode: "T44-S-3", PlantID: 1, ApplicantName: "丙用户", CustomerType: "居民", Phone: "13800003333", PipeDnMm: 20, Status: "accepted"},
	}
	if err := db.Create(&apps).Error; err != nil {
		t.Fatal(err)
	}
	tickets := []T42HotlineTicket{
		{
			TicketCode:    "T44-RX-001",
			PlantID:       1,
			HotlineNo:     "96011",
			CallerName:    "钱先生",
			CallerPhone:   "13584802277",
			Category:      "水质异味",
			Address:       "东港新村5幢保密门牌",
			Content:       "早间放水略有氯味",
			Urgency:       "紧急",
			WorkOrderCode: "WO-INNER-001",
			SatisfyScore:  5,
			VisitNote:     "[张内部坐席] 已上门检测余氯浊度达标，居民回访非常满意",
			Status:        "closed",
			Creator:       "张内部坐席",
			ClosedAt:      &closedAt,
		},
		{
			TicketCode:   "T44-RX-002",
			PlantID:      1,
			HotlineNo:    "96011",
			CallerName:   "李女士",
			CallerPhone:  "13600008899",
			Category:     "水压偏低",
			Urgency:      "普通",
			SatisfyScore: 4,
			Status:       "handled",
			Creator:      "王坐席",
		},
	}
	if err := db.Create(&tickets).Error; err != nil {
		t.Fatal(err)
	}

	r := t44OpenNewRouter(t, db)
	code, body, raw, _ := t44OpenDoGet(t, r, "/api/open/t44/hotline/query?code=T44-RX-001&phone4=2277", "10.10.3.1")
	if code != http.StatusOK {
		t.Fatalf("期望 HTTP 200，实际 %d: %s", code, raw)
	}
	data := body["data"].(map[string]any)
	if data["ticketCode"] != "T44-RX-001" || data["callerMasked"] != "钱*生" {
		t.Fatalf("热线基础字段异常: %v", data)
	}
	if data["status"] != "closed" || data["statusLabel"] != "已回访结案" {
		t.Fatalf("热线状态标签异常: %v", data)
	}
	if data["satisfaction"] != float64(5) {
		t.Fatalf("满意度评分异常: %v", data["satisfaction"])
	}
	if data["slaDeadline"] == nil || data["slaDeadline"] == "" {
		t.Fatalf("期望返回 slaDeadline")
	}
	if data["handleResult"] != "已上门检测余氯浊度达标，居民回访非常满意" {
		t.Fatalf("期望剥离内部经办人前缀，实际 handleResult=%q", data["handleResult"])
	}
	for _, s := range []string{"13584802277", "东港新村5幢保密门牌", "张内部坐席", "WO-INNER-001", "orgPath", "callerPhone", "creator"} {
		if strings.Contains(raw, s) {
			t.Fatalf("热线脱敏失败，泄露了 %q: %s", s, raw)
		}
	}

	// 验证未反馈工单返回空 handleResult
	code2, body2, _, _ := t44OpenDoGet(t, r, "/api/open/t44/hotline/query?code=T44-RX-002&phone4=8899", "10.10.3.2")
	if code2 != http.StatusOK {
		t.Fatalf("期望 HTTP 200，实际 %d", code2)
	}
	if body2["data"].(map[string]any)["handleResult"] != "" {
		t.Fatalf("未反馈工单 handleResult 应为空，实际 %v", body2["data"])
	}

	// 验证聚合看板统计
	sc, sbody, sraw, _ := t44OpenDoGet(t, r, "/api/open/t44/service-stats", "10.10.3.3")
	if sc != http.StatusOK {
		t.Fatalf("service-stats 期望 200，实际 %d: %s", sc, sraw)
	}
	sdata := sbody["data"].(map[string]any)
	if sdata["installTotal"] != float64(3) || sdata["installAccepted"] != float64(2) {
		t.Fatalf("报装统计异常: %v", sdata)
	}
	if sdata["hotlineTotal"] != float64(2) || sdata["hotlineClosedRatePct"] != float64(50) || sdata["avgSatisfaction"] != float64(4.5) {
		t.Fatalf("热线统计异常: %v", sdata)
	}
}

// TestT44OpenMissingTablesAndRateLimit 验证缺表安全降级与 IP 每分钟 20 次限流触发 429
func TestT44OpenMissingTablesAndRateLimit(t *testing.T) {
	// 1. 缺表安全降级
	emptyDB := t44OpenNewDB(t, false)
	r := t44OpenNewRouter(t, emptyDB)

	ic, _, iraw, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=T44-BZ-001&phone4=8802", "10.10.4.1")
	hc, _, hraw, _ := t44OpenDoGet(t, r, "/api/open/t44/hotline/query?code=T44-RX-001&phone4=9988", "10.10.4.2")
	if ic != http.StatusNotFound || hc != http.StatusNotFound || iraw != hraw {
		t.Fatalf("缺表降级未统一返回 404: ic=%d hc=%d iraw=%s hraw=%s", ic, hc, iraw, hraw)
	}

	sc, sbody, sraw, _ := t44OpenDoGet(t, r, "/api/open/t44/service-stats", "10.10.4.3")
	if sc != http.StatusOK {
		t.Fatalf("缺表时 service-stats 应返回 200 零值，实际 %d: %s", sc, sraw)
	}
	sdata := sbody["data"].(map[string]any)
	if sdata["installTotal"] != float64(0) || sdata["installAccepted"] != float64(0) || sdata["hotlineTotal"] != float64(0) {
		t.Fatalf("缺表统计零值异常: %v", sdata)
	}
	if sdata["hotlineClosedRatePct"] != nil || sdata["avgSatisfaction"] != nil {
		t.Fatalf("分母或评分数为 0 时应返回 null，实际: %v", sdata)
	}

	// 2. 限流测试：同 IP 连续请求 20 次放行，第 21 次返回 429
	ip := "198.51.100.44"
	for i := 1; i <= pubQueryPerMin; i++ {
		code, _, bodyRaw, _ := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=ANY&phone4=1234", ip)
		if code == http.StatusTooManyRequests {
			t.Fatalf("第 %d 次请求不应触发限流 (上限 %d): %s", i, pubQueryPerMin, bodyRaw)
		}
	}
	code21, _, raw21, hdr21 := t44OpenDoGet(t, r, "/api/open/t44/install/query?code=ANY&phone4=1234", ip)
	if code21 != http.StatusTooManyRequests {
		t.Fatalf("第 21 次请求期望触发 429 限流，实际 %d: %s", code21, raw21)
	}
	if hdr21.Get("Retry-After") == "" {
		t.Fatalf("429 响应缺少 Retry-After 头")
	}

	// 另一 IP 不受影响
	otherCode, _, _, _ := t44OpenDoGet(t, r, "/api/open/t44/service-stats", "198.51.100.45")
	if otherCode != http.StatusOK {
		t.Fatalf("不同 IP 不应受限流影响，实际 %d", otherCode)
	}
}
