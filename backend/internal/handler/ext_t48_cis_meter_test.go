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

type t48CisTestEnvCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	role   string
	plants []uint
}

func t48CisTestEnv(t *testing.T) *t48CisTestEnvCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t48cis_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "SZGRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "GSYY", Name: "姑苏营销分公司", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "YQYY", Name: "园区供水营业所", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "姑苏营业中心", ShortName: "姑苏中心", Capacity: 30},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "园区营业中心", ShortName: "园区中心", Capacity: 25},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "gu_mc", Name: "顾明诚", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "shen_jn", Name: "沈佳宁", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 12}, Username: "lu_wb", Name: "陆文博", RoleID: 1, OrgID: 3})

	ctx := &t48CisTestEnvCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		role:   "plant_mgr",
		plants: []uint{1},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     ctx.role,
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	ctx.h.registerT48CisMeter(api)
	return ctx
}

func t48CisDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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
		t.Fatalf("%s %s 非法 JSON (%d): %s", method, url, w.Code, w.Body.String())
	}
	return w.Code, out
}

func t48CisMustID(t *testing.T, m map[string]any) string {
	t.Helper()
	idFloat, ok := m["id"].(float64)
	if !ok || idFloat <= 0 {
		t.Fatalf("期望有效 id 字段，实际: %v", m)
	}
	return strconv.Itoa(int(idFloat))
}

func t48CisNear(a, b float64) bool {
	return math.Abs(a-b) < 0.011
}

func TestT48CisTariffCalculationAndBillPay(t *testing.T) {
	ctx := t48CisTestEnv(t)

	// 1. 居民三阶梯精准试算：32m³，一阶 18m³@2.15，二阶 7m³@3.23，三阶 7m³@6.45
	//    基本水费 = 18*2.15 + 7*3.23 + 7*6.45 = 38.70 + 22.61 + 45.15 = 106.46
	//    代征污水处理费 = 32*1.45 = 46.40（按总水量统一征收）
	//    水资源税 = 32*0.20 = 6.40（按总水量统一征收）
	//    合计 = 159.26
	code, dryRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"planCode":    "TP-SZ-2026-RES",
		"prevReading": 1000,
		"currReading": 1032,
		"dryRun":      true,
	})
	if code != http.StatusOK {
		t.Fatalf("阶梯试算失败: %d %v", code, dryRes)
	}
	calc := dryRes["data"].(map[string]any)["calculation"].(map[string]any)
	if !t48CisNear(calc["tier1M3"].(float64), 18) || !t48CisNear(calc["tier2M3"].(float64), 7) || !t48CisNear(calc["tier3M3"].(float64), 7) {
		t.Fatalf("阶梯水量拆分错误: %v", calc)
	}
	if !t48CisNear(calc["baseWaterFee"].(float64), 106.46) {
		t.Fatalf("基本水费应为 106.46，实际: %v", calc["baseWaterFee"])
	}
	if !t48CisNear(calc["sewageFee"].(float64), 46.40) || !t48CisNear(calc["resourceFee"].(float64), 6.40) {
		t.Fatalf("代征污水费与水资源税未按总水量线性计收: %v", calc)
	}
	if !t48CisNear(calc["totalAmount"].(float64), 159.26) {
		t.Fatalf("总金额应为 159.26，实际: %v", calc["totalAmount"])
	}

	// 2. 止度小于起度拦截 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"plantId":      1,
		"accountNo":    "KH-TEST-01",
		"customerName": "沧浪街道测试户",
		"planCode":     "TP-SZ-2026-RES",
		"prevReading":  500,
		"currReading":  480,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("止度小于起度应拦截 400，实际 %d", code)
	}

	// 3. 正式生成账单并核销（超额拦 400 -> 部分缴 -> 全额结清自动出票）
	code, billRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"plantId":      1,
		"accountNo":    "KH-GS-882011",
		"customerName": "沧浪区竹辉路桂花苑 3 幢 201",
		"planCode":     "TP-SZ-2026-RES",
		"meterNo":      "WM-DN20-20240511",
		"period":       "2026-12",
		"prevReading":  1000,
		"currReading":  1032,
		"overdueDays":  15,
	})
	if code != http.StatusOK {
		t.Fatalf("生成正式账单失败: %d %v", code, billRes)
	}
	billID := t48CisMustID(t, billRes["data"].(map[string]any))

	// 超额缴费拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/"+billID+"/pay", map[string]any{
		"amount":     200,
		"payChannel": "微信",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超额缴费应拦 400，实际 %d", code)
	}

	// 部分缴费置 partial
	code, partRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/"+billID+"/pay", map[string]any{
		"amount":     59.26,
		"payChannel": "支付宝",
	})
	if code != http.StatusOK {
		t.Fatalf("部分缴费失败: %d %v", code, partRes)
	}
	partData := partRes["data"].(map[string]any)
	if partData["status"] != "partial" || !t48CisNear(partData["unpaidAmount"].(float64), 100.0) {
		t.Fatalf("部分缴费状态或余额异常: %v", partData)
	}

	// 结清余款自动置 paid、overdueDays=0 并出具电子发票号
	code, paidRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/"+billID+"/pay", map[string]any{
		"amount":     100.0,
		"payChannel": "微信",
	})
	if code != http.StatusOK {
		t.Fatalf("全额结清失败: %d %v", code, paidRes)
	}
	paidData := paidRes["data"].(map[string]any)
	if paidData["status"] != "paid" || paidData["overdueDays"].(float64) != 0 || paidData["invoiceNo"] == "" {
		t.Fatalf("结清后应自动置 paid、overdueDays=0 并出票，实际: %v", paidData)
	}
}

func TestT48CisShutoffRedlinesAndRestore(t *testing.T) {
	ctx := t48CisTestEnv(t)

	// 1. 生成逾期 45 天的居民账单 -> 不足 60 天审批停水必须拦 400
	_, billRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"plantId":      1,
		"accountNo":    "KH-GS-990101",
		"customerName": "人民路平桥直街 8 幢 401",
		"planCode":     "TP-SZ-2026-RES",
		"period":       "2026-10",
		"prevReading":  200,
		"currReading":  220,
		"overdueDays":  45,
	})
	b45 := billRes["data"].(map[string]any)
	b45ID := uint(b45["id"].(float64))

	code, soRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs", map[string]any{
		"billId":        b45ID,
		"noticeChannel": "短信+纸质催告单",
		"markNoticed":   true,
		"applicantName": "顾明诚",
	})
	if code != http.StatusOK {
		t.Fatalf("发起停水单失败: %d %v", code, soRes)
	}
	so45ID := t48CisMustID(t, soRes["data"].(map[string]any))

	ctx.userID = 11 // 切换为沈佳宁
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so45ID+"/approve", map[string]any{
		"approverName": "沈佳宁",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("居民逾期不足 60 天审批停水必须拦 400，实际 %d", code)
	}

	// 2. 生成逾期 75 天的居民账单 -> 未催告拦 400、同人自申自批拦 400、异人审批通过并派工单、未结清禁复水拦 400、结清后复水成功
	ctx.userID = 10
	_, bill75Res := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"plantId":      1,
		"accountNo":    "KH-GS-990202",
		"customerName": "养育巷里河新村 5 幢 102",
		"planCode":     "TP-SZ-2026-RES",
		"period":       "2026-09",
		"prevReading":  100,
		"currReading":  110,
		"overdueDays":  75,
	})
	b75 := bill75Res["data"].(map[string]any)
	b75ID := uint(b75["id"].(float64))
	b75Total := b75["totalAmount"].(float64)

	code, so75Res := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs", map[string]any{
		"billId":        b75ID,
		"noticeChannel": "短信+纸质催告单",
		"applicantName": "顾明诚",
	})
	if code != http.StatusOK {
		t.Fatalf("创建停水单失败: %d %v", code, so75Res)
	}
	so75ID := t48CisMustID(t, so75Res["data"].(map[string]any))

	// 未催告审批拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so75ID+"/approve", map[string]any{
		"approverName": "沈佳宁",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("未催告停水审批应拦 400，实际 %d", code)
	}

	// 同人自申自批拦 400（补填催告时间）
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so75ID+"/approve", map[string]any{
		"approverName": "顾明诚",
		"noticeSentAt": "2026-12-01",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人自申自批应拦 400，实际 %d", code)
	}

	// 异人审批通过
	ctx.userID = 11
	code, appRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so75ID+"/approve", map[string]any{
		"approverName": "沈佳宁",
		"noticeSentAt": "2026-12-01",
	})
	if code != http.StatusOK || appRes["data"].(map[string]any)["status"] != "approved" {
		t.Fatalf("异人审批应成功: %d %v", code, appRes)
	}

	// 执行停水 -> 事务生成 model.WorkOrder
	code, execRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so75ID+"/execute-shutoff", map[string]any{
		"executorName": "陆文博",
	})
	if code != http.StatusOK {
		t.Fatalf("执行停水失败: %d %v", code, execRes)
	}
	ord := execRes["data"].(map[string]any)["order"].(map[string]any)
	woCode := ord["workOrderCode"].(string)
	if ord["status"] != "shutoff" || woCode == "" {
		t.Fatalf("停水执行后未生成工单或未置 shutoff: %v", ord)
	}
	var woCnt int64
	ctx.h.DB.Model(&model.WorkOrder{}).Where("code = ? AND plant_id = ?", woCode, 1).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("数据库应存在唯一停水外勤工单，count=%d", woCnt)
	}

	// 未结清且无分期协议禁止复水拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so75ID+"/restore", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("未结清且无分期协议禁复水拦 400，实际 %d", code)
	}

	// 结清账单后复水成功
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/"+strconv.Itoa(int(b75ID))+"/pay", map[string]any{
		"amount":     b75Total,
		"payChannel": "柜面",
	})
	if code != http.StatusOK {
		t.Fatalf("结清账单失败: %d", code)
	}
	code, resRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/shutoffs/"+so75ID+"/restore", map[string]any{})
	if code != http.StatusOK || resRes["data"].(map[string]any)["status"] != "restored" {
		t.Fatalf("结清后复水应成功: %d %v", code, resRes)
	}
}

func TestT48CisAuditCaseGates(t *testing.T) {
	ctx := t48CisTestEnv(t)

	// 1. 登记稽查工单
	code, crRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases", map[string]any{
		"plantId":          1,
		"accountNo":        "KH-GS-771200",
		"customerName":     "观前街某餐饮店",
		"caseType":         "bypass_pipe",
		"discoverChannel":  "DMA 夜间最小流量异常",
		"investigatorName": "陈致远",
	})
	if code != http.StatusOK {
		t.Fatalf("登记稽查工单失败: %d %v", code, crRes)
	}
	id := t48CisMustID(t, crRes["data"].(map[string]any))

	// 2. 缺证据拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/confirm", map[string]any{
		"calcBasis":    "流速法",
		"recoveryM3":   100,
		"recoveryYuan": 490,
		"reviewerName": "沈佳宁",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺取证编号应拦 400，实际 %d", code)
	}

	// 3. 同人复核拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/confirm", map[string]any{
		"evidenceNo":   "EV-202612-0901",
		"calcBasis":    "DN20 旁通管流速法",
		"recoveryM3":   100,
		"recoveryYuan": 490,
		"reviewerName": "陈致远",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人复核应拦 400，实际 %d", code)
	}

	// 4. 正常确认
	code, cfRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/confirm", map[string]any{
		"evidenceNo":   "EV-202612-0901",
		"calcBasis":    "DN20 旁通管流速法",
		"recoveryM3":   100,
		"recoveryYuan": 490,
		"penaltyYuan":  1470,
		"reviewerName": "沈佳宁",
	})
	if code != http.StatusOK || cfRes["data"].(map[string]any)["status"] != "confirmed" {
		t.Fatalf("确认违章应成功: %d %v", code, cfRes)
	}

	// 5. 未追缴且未移交执法禁结案拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/close", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("未追缴且未移交禁结案拦 400，实际 %d", code)
	}

	// 6. 移交执法但缺说明仍拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/close", map[string]any{
		"handoverLaw": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("移交执法缺说明应拦 400，实际 %d", code)
	}

	// 7. 追缴足额后成功结案
	code, recRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/recover", map[string]any{
		"amount": 490,
	})
	if code != http.StatusOK || recRes["data"].(map[string]any)["status"] != "recovered" {
		t.Fatalf("足额追缴应置 recovered: %d %v", code, recRes)
	}
	code, clRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/audit-cases/"+id+"/close", map[string]any{
		"closeNote": "涉案户已足额补缴水费并拆除私接旁通。",
	})
	if code != http.StatusOK || clRes["data"].(map[string]any)["status"] != "closed" {
		t.Fatalf("结案应成功: %d %v", code, clRes)
	}
}

func TestT48CisMeterJJG162Lifecycle(t *testing.T) {
	ctx := t48CisTestEnv(t)

	// 1. 口径自动判定强检周期：DN20=6年 / DN40=4年 / DN100=2年
	cases := []struct {
		dn    int
		cycle int
		due   string
	}{
		{20, 6, "2032-05-01"},
		{40, 4, "2030-05-01"},
		{100, 2, "2028-05-01"},
	}
	for _, tc := range cases {
		code, res := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters", map[string]any{
			"plantId":        1,
			"caliberDn":      tc.dn,
			"meterType":      "nb_ultrasonic",
			"manufacturer":   "宁波水表（集团）",
			"verifyCertNo":   "JJG-SZ-TEST-" + strconv.Itoa(tc.dn),
			"lastVerifyDate": "2026-05-01",
		})
		if code != http.StatusOK {
			t.Fatalf("创建 DN%d 水表失败: %d %v", tc.dn, code, res)
		}
		m := res["data"].(map[string]any)
		if int(m["cycleYears"].(float64)) != tc.cycle || m["nextDueDate"] != tc.due {
			t.Fatalf("DN%d 强检周期判定错误: cycle=%v due=%v", tc.dn, m["cycleYears"], m["nextDueDate"])
		}
	}

	// 2. 超期未强检表禁止装表拦 400
	_, expRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters", map[string]any{
		"meterCode":      "WM-DN20-20190101",
		"plantId":        1,
		"caliberDn":      20,
		"meterType":      "mechanical_wet",
		"manufacturer":   "宁波水表（集团）",
		"verifyCertNo":   "JJG-SZ-2019-001",
		"lastVerifyDate": "2019-01-01",
	})
	expID := t48CisMustID(t, expRes["data"].(map[string]any))
	code, _ := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters/"+expID+"/install", map[string]any{
		"accountNo":    "KH-GS-660101",
		"customerName": "沧浪新村 2 幢 101",
		"lastReading":  10,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超期水表必须禁止装表返 400，实际 %d", code)
	}

	// 3. 检定换证后恢复有效并可装表
	code, verRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters/"+expID+"/verify", map[string]any{
		"verifyCertNo":   "JJG-SZ-2026-8888",
		"lastVerifyDate": "2026-12-01",
	})
	if code != http.StatusOK || verRes["data"].(map[string]any)["nextDueDate"] != "2032-12-01" {
		t.Fatalf("强检复检换证失败: %d %v", code, verRes)
	}
	code, instRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters/"+expID+"/install", map[string]any{
		"accountNo":    "KH-GS-660101",
		"customerName": "沧浪新村 2 幢 101",
		"lastReading":  10,
	})
	if code != http.StatusOK || instRes["data"].(map[string]any)["status"] != "installed" {
		t.Fatalf("复检合格后应允许装表: %d %v", code, instRes)
	}

	// 4. 到期轮换：旧表止度小于上次读数拦 400；正常轮换旧表置 scrapped 并记录 ReplacedByCode
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters/"+expID+"/rotate", map[string]any{
		"oldEndReading": 5,
		"newMeterCode":  "WM-DN20-20261115",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("旧表止度小于上次底度应拦 400，实际 %d", code)
	}
	code, rotRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meters/"+expID+"/rotate", map[string]any{
		"oldEndReading": 125.5,
		"newMeterCode":  "WM-DN20-20261115",
	})
	if code != http.StatusOK {
		t.Fatalf("正常到期轮换失败: %d %v", code, rotRes)
	}
	oldM := rotRes["data"].(map[string]any)["oldMeter"].(map[string]any)
	newM := rotRes["data"].(map[string]any)["newMeter"].(map[string]any)
	if oldM["status"] != "scrapped" || oldM["replacedByCode"] != "WM-DN20-20261115" || newM["status"] != "installed" || newM["accountNo"] != "KH-GS-660101" {
		t.Fatalf("轮换状态交接异常: old=%v new=%v", oldM, newM)
	}
}

func TestT48CisCrossPlantAndDemoDataGuard(t *testing.T) {
	// 1. 空库守卫验证（db == nil / 无 plants 表 / 空 plants 表均不建表不写数据）
	if err := PolishT48CisMeterDemoData(nil); err != nil {
		t.Fatalf("nil db 应直接 return nil: %v", err)
	}
	emptyDB, err := gorm.Open(sqlite.Open("file:t48cis_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT48CisMeterDemoData(emptyDB); err != nil {
		t.Fatalf("无 plants 表应直接 return nil: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T48CisBill{}) || emptyDB.Migrator().HasTable(&T48CisWaterMeter{}) {
		t.Fatalf("空库守卫触发时严禁调用 AutoMigrate")
	}
	if err := emptyDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT48CisMeterDemoData(emptyDB); err != nil {
		t.Fatalf("plants 为空应直接 return nil: %v", err)
	}
	if emptyDB.Migrator().HasTable(&T48CisTariffPlan{}) {
		t.Fatalf("plants 为空时严禁调用 AutoMigrate")
	}

	// 2. 幂等验证与跨厂 403 验证
	ctx := t48CisTestEnv(t)
	var cnt1, cnt2 int64
	ctx.h.DB.Model(&T48CisBill{}).Count(&cnt1)
	if cnt1 == 0 {
		t.Fatalf("有厂站时应写入业务基线数据")
	}
	if err := PolishT48CisMeterDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次幂等调用失败: %v", err)
	}
	ctx.h.DB.Model(&T48CisBill{}).Count(&cnt2)
	if cnt1 != cnt2 {
		t.Fatalf("幂等性破坏: first=%d second=%d", cnt1, cnt2)
	}

	// 跨厂 403
	for _, url := range []string{
		"/api/biz/t48-cis/overview?plantId=2",
		"/api/biz/t48-cis/bills?plantId=2",
		"/api/biz/t48-cis/shutoffs?plantId=2",
		"/api/biz/t48-cis/audit-cases?plantId=2",
		"/api/biz/t48-cis/meters?plantId=2",
		"/api/biz/t48-cis/pop-expansions?plantId=2",
		"/api/biz/t48-cis/bill-adjustments?plantId=2",
		"/api/biz/t48-cis/meter-verifies?plantId=2",
	} {
		code, _ := t48CisDoJSON(t, ctx.r, http.MethodGet, url, nil)
		if code != http.StatusForbidden {
			t.Fatalf("%s 跨厂查询必须返 403，实际 %d", url, code)
		}
	}
}

func TestT49CisPopAdjustAndJjgVerify(t *testing.T) {
	ctx := t48CisTestEnv(t)

	// ==================== 1. 多人口阶梯扩容核定联动计费 ====================
	// 1a. 人口不足 5 人拦 400
	code, _ := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/pop-expansions", map[string]any{
		"plantId":         1,
		"accountNo":       "KH-T49-POP01",
		"customerName":    "十全街测试四口之家",
		"populationCount": 4,
		"idProofVoucher":  "HKB-2026-0001",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("人口不足 5 人应拦 400，实际 %d", code)
	}
	// 1b. 缺凭证编号拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/pop-expansions", map[string]any{
		"plantId":         1,
		"accountNo":       "KH-T49-POP01",
		"customerName":    "十全街测试六口之家",
		"populationCount": 6,
		"idProofVoucher":  "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺户口本/居住证编号应拦 400，实际 %d", code)
	}
	// 1c. 正常提交 6 口之家扩容（月增 (6-4)*5 = 10m³）
	code, popRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/pop-expansions", map[string]any{
		"plantId":         1,
		"accountNo":       "KH-T49-POP01",
		"customerName":    "十全街测试六口之家",
		"populationCount": 6,
		"idProofVoucher":  "HKB-SZ-2026-9901",
		"validFrom":       "2026-01-01",
		"validUntil":      "2028-12-31",
		"applicantName":   "顾明诚",
	})
	if code != http.StatusOK {
		t.Fatalf("申报多人口扩容失败: %d %v", code, popRes)
	}
	popData := popRes["data"].(map[string]any)
	popID := t48CisMustID(t, popData)
	if !t48CisNear(popData["extraM3PerMonth"].(float64), 10.0) || int(popData["extraPeople"].(float64)) != 2 {
		t.Fatalf("服务端扩容计算错误: %v", popData)
	}
	// 1d. 同人审批拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/pop-expansions/"+popID+"/approve", map[string]any{
		"approverName": "顾明诚",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("多人口扩容同人审批应拦 400，实际 %d", code)
	}
	// 1e. 异人审批通过
	code, popAppRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/pop-expansions/"+popID+"/approve", map[string]any{
		"approverName": "沈佳宁",
	})
	if code != http.StatusOK || popAppRes["data"].(map[string]any)["status"] != "approved" {
		t.Fatalf("异人审批多人口扩容失败: %d %v", code, popAppRes)
	}
	// 1f. 试算联动校验：用水量 32m³，无扩容一阶 18/二阶 7/三阶 7；
	//     6 口之家扩容 +10m³ 后一阶上限 28、二阶上限 35 -> 一阶 28m³、二阶 4m³、三阶 0m³！
	code, dryPop := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"accountNo":   "KH-T49-POP01",
		"period":      "2026-12",
		"planCode":    "TP-SZ-2026-RES",
		"prevReading": 100,
		"currReading": 132,
		"dryRun":      true,
	})
	if code != http.StatusOK {
		t.Fatalf("多人口扩容试算失败: %d %v", code, dryPop)
	}
	calcPop := dryPop["data"].(map[string]any)["calculation"].(map[string]any)
	if !t48CisNear(calcPop["popExpandedM3"].(float64), 10) ||
		!t48CisNear(calcPop["tier1M3"].(float64), 28) ||
		!t48CisNear(calcPop["tier2M3"].(float64), 4) ||
		!t48CisNear(calcPop["tier3M3"].(float64), 0) {
		t.Fatalf("多人口扩容未改变阶梯水量拆解: %v", calcPop)
	}

	// ==================== 2. 水费冲红退补调账审批与事务联动 ====================
	code, bRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/calculate", map[string]any{
		"plantId":      1,
		"accountNo":    "KH-T49-POP01",
		"customerName": "十全街测试六口之家",
		"planCode":     "TP-SZ-2026-RES",
		"period":       "2026-12",
		"prevReading":  100,
		"currReading":  132,
		"overdueDays":  18,
	})
	if code != http.StatusOK {
		t.Fatalf("生成测试账单失败: %d %v", code, bRes)
	}
	billData := bRes["data"].(map[string]any)
	billID := uint(billData["id"].(float64))
	billIDStr := strconv.Itoa(int(billID))
	origTotal := billData["totalAmount"].(float64)

	// 2a. 金额<=0 拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments", map[string]any{
		"billId":       billID,
		"adjType":      "credit_reduce",
		"adjustYuan":   0,
		"reasonDetail": "错抄核减",
		"evidenceNo":   "EV-ADJ-001",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("调账金额<=0 应拦 400，实际 %d", code)
	}
	// 2b. 缺原因/佐证拦 400
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments", map[string]any{
		"billId":       billID,
		"adjType":      "leak_waiver",
		"adjustYuan":   20,
		"reasonDetail": "",
		"evidenceNo":   "EV-ADJ-002",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺原因说明应拦 400，实际 %d", code)
	}
	// 2c. 发起部分核减 20 元 -> 同人审批拦 400 -> 异人审批事务冲减账单
	code, adjRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments", map[string]any{
		"billId":        billID,
		"adjType":       "credit_reduce",
		"adjustYuan":    20,
		"reasonDetail":  "复核现场照片多抄 4m³",
		"evidenceNo":    "CB-202612-0091",
		"applicantName": "顾明诚",
	})
	if code != http.StatusOK {
		t.Fatalf("发起调账失败: %d %v", code, adjRes)
	}
	adjID := t48CisMustID(t, adjRes["data"].(map[string]any))
	code, _ = t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments/"+adjID+"/approve", map[string]any{
		"approverName": "顾明诚",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("冲红退补同人审批应拦 400，实际 %d", code)
	}
	code, adjAppRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments/"+adjID+"/approve", map[string]any{
		"approverName": "沈佳宁",
	})
	if code != http.StatusOK {
		t.Fatalf("异人审批调账失败: %d %v", code, adjAppRes)
	}
	updBill := adjAppRes["data"].(map[string]any)["bill"].(map[string]any)
	if !t48CisNear(updBill["totalAmount"].(float64), origTotal-20) || !t48CisNear(updBill["unpaidAmount"].(float64), origTotal-20) {
		t.Fatalf("事务未正确冲减账单金额: orig=%.2f upd=%v", origTotal, updBill)
	}
	// 2d. 整单冲红减至 0 自动置 paid 并清零 OverdueDays
	code, redRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments", map[string]any{
		"billId":        billID,
		"adjType":       "red_reverse",
		"adjustYuan":    origTotal,
		"reasonDetail":  "重复出账整单冲红",
		"evidenceNo":    "CW-RED-202612-001",
		"applicantName": "顾明诚",
	})
	if code != http.StatusOK {
		t.Fatalf("发起整单冲红失败: %d %v", code, redRes)
	}
	redID := t48CisMustID(t, redRes["data"].(map[string]any))
	code, redAppRes := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bill-adjustments/"+redID+"/approve", map[string]any{
		"approverName": "沈佳宁",
	})
	if code != http.StatusOK {
		t.Fatalf("审批整单冲红失败: %d %v", code, redAppRes)
	}
	zeroBill := redAppRes["data"].(map[string]any)["bill"].(map[string]any)
	if zeroBill["status"] != "paid" || zeroBill["totalAmount"].(float64) != 0 || zeroBill["overdueDays"].(float64) != 0 {
		t.Fatalf("冲红减至 0 后未自动置 paid 并清零逾期天数: %v", zeroBill)
	}

	// ==================== 3. JJG 162 三流量点检定超差与合格联动 ====================
	// 选用超期表 WM-DN20-20200418
	var dueMeter T48CisWaterMeter
	ctx.h.DB.Where("meter_code = ?", "WM-DN20-20200418").Limit(1).Find(&dueMeter)
	if dueMeter.ID == 0 {
		t.Fatalf("未找到测试用超期水表 WM-DN20-20200418")
	}
	origCert := dueMeter.VerifyCertNo
	// 3a. Q1 超差 -6.4% -> 自动判不合格，且不刷新主表证书
	code, failV := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meter-verifies", map[string]any{
		"meterId":        dueMeter.ID,
		"verifyDate":     "2026-12-18",
		"verifyOrg":      "苏州市计量测试院",
		"certNo":         "JJG-SZ-2026-FAIL01",
		"sealNo":         "QF-FAIL-01",
		"q1ErrPct":       -6.4,
		"q2ErrPct":       -0.8,
		"q3ErrPct":       0.3,
		"pressureTestOk": true,
	})
	if code != http.StatusOK {
		t.Fatalf("录入超差检定失败: %d %v", code, failV)
	}
	failLog := failV["data"].(map[string]any)["verifyLog"].(map[string]any)
	failMeter := failV["data"].(map[string]any)["meter"].(map[string]any)
	if failLog["qualified"].(bool) != false {
		t.Fatalf("Q1=-6.4%% 超差必须判定不合格: %v", failLog)
	}
	if failMeter["verifyCertNo"].(string) != origCert {
		t.Fatalf("不合格检定严禁刷新主表证书: orig=%s got=%v", origCert, failMeter["verifyCertNo"])
	}
	// 3b. 三点全部合格 + 耐压合格 -> 自动刷新主表证书/到期日并恢复 installed
	code, okV := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/meter-verifies", map[string]any{
		"meterId":        dueMeter.ID,
		"verifyDate":     "2026-12-19",
		"verifyOrg":      "苏州市计量测试院",
		"certNo":         "JJG-SZ-2026-PASS99",
		"sealNo":         "QF-PASS-99",
		"q1ErrPct":       -1.5,
		"q2ErrPct":       0.6,
		"q3ErrPct":       -0.3,
		"pressureTestOk": true,
	})
	if code != http.StatusOK {
		t.Fatalf("录入合格检定失败: %d %v", code, okV)
	}
	okLog := okV["data"].(map[string]any)["verifyLog"].(map[string]any)
	okMeter := okV["data"].(map[string]any)["meter"].(map[string]any)
	if okLog["qualified"].(bool) != true {
		t.Fatalf("三流量点合格应判 qualified=true: %v", okLog)
	}
	if okMeter["verifyCertNo"] != "JJG-SZ-2026-PASS99" || okMeter["nextDueDate"] != "2032-12-19" || okMeter["status"] != "installed" {
		t.Fatalf("检定合格后主表未同步刷新证书/到期日/状态: %v", okMeter)
	}

	// ==================== 4. 详情聚合接口校验 ====================
	code, bdRes := t48CisDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-cis/bills/"+billIDStr+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("账单详情接口失败: %d %v", code, bdRes)
	}
	bd := bdRes["data"].(map[string]any)
	if bd["popExpansion"] == nil || bd["receipt"] == nil || len(bd["adjustments"].([]any)) < 2 {
		t.Fatalf("账单详情聚合字段缺失: %v", bd)
	}

	code, mdRes := t48CisDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-cis/meters/"+strconv.Itoa(int(dueMeter.ID))+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("水表详情接口失败: %d %v", code, mdRes)
	}
	md := mdRes["data"].(map[string]any)
	if len(md["verifyLogs"].([]any)) < 2 || md["jjgLimits"] == nil {
		t.Fatalf("水表详情三流量点检定履历缺失: %v", md)
	}

	var ac T48CisAuditCase
	ctx.h.DB.Where("plant_id = ?", 1).Limit(1).Find(&ac)
	code, adRes := t48CisDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-cis/audit-cases/"+strconv.Itoa(int(ac.ID))+"/detail", nil)
	if code != http.StatusOK {
		t.Fatalf("稽查详情接口失败: %d %v", code, adRes)
	}
	if adRes["data"].(map[string]any)["formulaBreakdown"] == nil {
		t.Fatalf("稽查详情缺少追补算式拆解: %v", adRes)
	}
}

func TestT49CisBatchGenerateAndOverview(t *testing.T) {
	ctx := t48CisTestEnv(t)

	// 1. 首次批量生成 2027-01 账期
	code, b1 := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/batch-generate", map[string]any{
		"period":  "2027-01",
		"plantId": 1,
	})
	if code != http.StatusOK {
		t.Fatalf("首次批量出账失败: %d %v", code, b1)
	}
	d1 := b1["data"].(map[string]any)
	if int(d1["createdCount"].(float64)) == 0 || d1["totalReceivable"].(float64) <= 0 {
		t.Fatalf("批量出账应生成账单: %v", d1)
	}

	// 2. 二次幂等调用应全部跳过不重复生成
	code, b2 := t48CisDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t48-cis/bills/batch-generate", map[string]any{
		"period":  "2027-01",
		"plantId": 1,
	})
	if code != http.StatusOK {
		t.Fatalf("二次幂等批量出账失败: %d %v", code, b2)
	}
	d2 := b2["data"].(map[string]any)
	if int(d2["createdCount"].(float64)) != 0 || int(d2["skippedCount"].(float64)) != int(d1["createdCount"].(float64)) {
		t.Fatalf("批量出账未保持幂等: first=%v second=%v", d1, d2)
	}

	// 3. 总览新增字段校验
	code, ovRes := t48CisDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t48-cis/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("总览接口失败: %d %v", code, ovRes)
	}
	ov := ovRes["data"].(map[string]any)
	trend, ok := ov["monthlyTrend"].([]any)
	if !ok || len(trend) == 0 {
		t.Fatalf("总览缺少 monthlyTrend: %v", ov)
	}
	if ov["popApprovedCount"] == nil || ov["pendingAdjCount"] == nil || ov["jjgPassRatePct"] == nil {
		t.Fatalf("总览缺少 T49 新增指标: %v", ov)
	}
	if int(ov["billing"].(map[string]any)["totalBills"].(float64)) < 8 {
		t.Fatalf("账单数据规模不足: %v", ov["billing"])
	}
}
