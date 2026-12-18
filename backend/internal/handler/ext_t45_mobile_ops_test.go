package handler

import (
	"bytes"
	"encoding/json"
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

type t45MobileTestEnvCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	orgs   []model.Org
}

func t45MobileTestEnv(t *testing.T, withFlashTable bool, withMountainTable bool) *t45MobileTestEnvCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t45mobile_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	if withMountainTable {
		models = append(models, &T41HydroMountainAlert{})
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	if withFlashTable {
		err = db.Exec(`CREATE TABLE t41_hydro_flash_alerts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			alert_code TEXT,
			org_path TEXT,
			town_name TEXT,
			village_name TEXT,
			rainfall_mm REAL,
			who_organize TEXT,
			who_evacuate TEXT,
			where_to_go TEXT,
			response_deadline_min INTEGER,
			status TEXT,
			is_timeout INTEGER,
			issued_at DATETIME
		)`).Error
		if err != nil {
			t.Fatal(err)
		}
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北污水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南水厂", ShortName: "城南厂", Capacity: 20, Status: "normal"},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北污水厂", ShortName: "城北厂", Capacity: 15, Status: "normal"},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Base: model.Base{ID: 10}, Username: "zhangwei", Name: "张伟", RoleID: 1, OrgID: 2}).Error; err != nil {
		t.Fatal(err)
	}

	// 设备与告警种子（含跨厂设备供越权测试）
	if err := db.Create(&model.Device{
		Base: model.Base{ID: 1}, PlantID: 1, Code: "DEV-P1-001", Name: "1#提升泵", Category: "水泵", Status: "running", Health: 92.5, RunHours: 1420,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Device{
		Base: model.Base{ID: 2}, PlantID: 2, Code: "DEV-P2-001", Name: "2#鼓风机", Category: "鼓风机", Status: "running", Health: 88.0, RunHours: 2100,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Alarm{
		Base: model.Base{ID: 1}, PlantID: 1, OrgPath: "/1/2/", Level: 1, Category: "设备", Source: "rule", Title: "1#提升泵振动偏高", Status: "open",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Alarm{
		Base: model.Base{ID: 2}, PlantID: 2, OrgPath: "/1/3/", Level: 1, Category: "水质", Source: "rule", Title: "城北出水氨氮预警", Status: "open",
	}).Error; err != nil {
		t.Fatal(err)
	}

	ctx := &t45MobileTestEnvCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		orgs:   orgs,
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	ctx.h.registerT45MobileOps(api)
	return ctx
}

func t45MobileDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func TestT45MobileSummaryAndFlashAlertGuards(t *testing.T) {
	t.Run("no_flash_tables", func(t *testing.T) {
		ctxA := t45MobileTestEnv(t, false, false)
		code, resp := t45MobileDoJSON(t, ctxA.r, http.MethodGet, "/api/biz/t45-mobile/summary", nil)
		if code != http.StatusOK {
			t.Fatalf("summary(无山洪表) 期望 200，实际 %d: %v", code, resp)
		}
		dataA := resp["data"].(map[string]any)
		plants := dataA["plants"].([]any)
		if len(plants) != 1 {
			t.Fatalf("期望仅可见 1 座厂站，实际 %d", len(plants))
		}
		alarms := dataA["alarms"].([]any)
		if len(alarms) != 1 {
			t.Fatalf("期望仅可见 1 条未确认告警，实际 %d", len(alarms))
		}
		flashA := dataA["flashAlerts"].([]any)
		if len(flashA) != 0 {
			t.Fatalf("无山洪表时 flashAlerts 应为空，实际 %d", len(flashA))
		}
		recDevs := dataA["recommendedDevices"].([]any)
		if len(recDevs) != 1 {
			t.Fatalf("期望推荐 1 台当前厂区设备，实际 %d", len(recDevs))
		}
	})

	t.Run("with_flash_alerts_table", func(t *testing.T) {
		ctxB := t45MobileTestEnv(t, true, false)
		now := time.Now()
		if err := ctxB.h.DB.Exec(
			`INSERT INTO t41_hydro_flash_alerts (alert_code, org_path, town_name, village_name, rainfall_mm, who_organize, who_evacuate, where_to_go, response_deadline_min, status, is_timeout, issued_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"FL-001", "/1/2/", "青龙镇", "河口村", 78.5, "王镇长", "沿河低洼户 12 户", "镇中学安置点", 30, "issued", 0, now,
		).Error; err != nil {
			t.Fatal(err)
		}
		codeB, respB := t45MobileDoJSON(t, ctxB.r, http.MethodGet, "/api/biz/t45-mobile/summary", nil)
		if codeB != http.StatusOK {
			t.Fatalf("summary(有 t41_hydro_flash_alerts) 期望 200，实际 %d: %v", codeB, respB)
		}
		flashB := respB["data"].(map[string]any)["flashAlerts"].([]any)
		if len(flashB) != 1 {
			t.Fatalf("期望查到 1 条山洪叫应，实际 %d", len(flashB))
		}
		if flashB[0].(map[string]any)["sourceTable"] != "t41_hydro_flash_alerts" {
			t.Fatalf("期望 sourceTable=t41_hydro_flash_alerts，实际 %v", flashB[0])
		}
	})

	t.Run("with_mountain_alerts_fallback", func(t *testing.T) {
		ctxC := t45MobileTestEnv(t, false, true)
		now := time.Now()
		if err := ctxC.h.DB.Create(&T41HydroMountainAlert{
			OrgPath:             "/1/2/",
			AlertCode:           "MTN-001",
			TownName:            "白沙镇",
			VillageName:         "上湾村",
			RainfallMm:          65.0,
			WhoOrganize:         "李支书",
			WhoEvacuate:         "临溪住户 8 户",
			WhenEvacuate:        "立即转移",
			WhereToGo:           "村文化礼堂",
			NoReturnRule:        "解除前严禁擅返",
			ResponseDeadlineMin: 20,
			IssuedAt:            &now,
			Status:              "issued",
		}).Error; err != nil {
			t.Fatal(err)
		}
		codeC, respC := t45MobileDoJSON(t, ctxC.r, http.MethodGet, "/api/biz/t45-mobile/summary", nil)
		if codeC != http.StatusOK {
			t.Fatalf("summary(有 t41_hydro_mountain_alerts) 期望 200，实际 %d: %v", codeC, respC)
		}
		flashC := respC["data"].(map[string]any)["flashAlerts"].([]any)
		if len(flashC) != 1 || flashC[0].(map[string]any)["alertCode"] != "MTN-001" {
			t.Fatalf("期望回退读取到 MTN-001，实际 %v", flashC)
		}
	})
}

func TestT45MobileCheckinAndIdempotency(t *testing.T) {
	ctx := t45MobileTestEnv(t, false, false)

	// 1. 跨厂打卡必须 403
	code, _ := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/checkin", map[string]any{
		"clientTxnId": "TXN-FORBID-1",
		"plantId":     2,
		"deviceCode":  "DEV-P2-001",
		"scanMode":    "qr",
		"condition":   "normal",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂打卡期望 403，实际 %d", code)
	}

	// 2. 非法 condition 必须 400
	code, _ = t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/checkin", map[string]any{
		"clientTxnId": "TXN-BAD-1",
		"plantId":     1,
		"deviceCode":  "DEV-P1-001",
		"scanMode":    "qr",
		"condition":   "broken",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("非法 condition 期望 400，实际 %d", code)
	}

	// 3. 异常打卡 + createWorkOrder=true 自动创建工单
	payload := map[string]any{
		"clientTxnId":     "TXN-ABN-001",
		"plantId":         1,
		"deviceCode":      "DEV-P1-001",
		"pointLabel":      "1#提升泵房",
		"scanMode":        "qr",
		"lat":             30.657,
		"lng":             104.065,
		"condition":       "abnormal",
		"note":            "轴承异响明显",
		"photoTag":        "异响记录",
		"createWorkOrder": true,
	}
	code, resp1 := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/checkin", payload)
	if code != http.StatusOK {
		t.Fatalf("异常打卡建单期望 200，实际 %d: %v", code, resp1)
	}
	data1 := resp1["data"].(map[string]any)
	if data1["duplicateSkipped"] != false {
		t.Fatalf("首次提交不应跳过: %v", data1)
	}
	woCode1, _ := data1["workOrderCode"].(string)
	if woCode1 == "" {
		t.Fatalf("异常打卡 createWorkOrder=true 应返回 workOrderCode: %v", data1)
	}

	// 4. 重复 ClientTxnID 幂等去重，不重复建单
	code, resp2 := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/checkin", payload)
	if code != http.StatusOK {
		t.Fatalf("幂等重放期望 200，实际 %d: %v", code, resp2)
	}
	data2 := resp2["data"].(map[string]any)
	if data2["duplicateSkipped"] != true {
		t.Fatalf("重复 ClientTxnID 应标记 duplicateSkipped=true: %v", data2)
	}
	if data2["workOrderCode"] != woCode1 {
		t.Fatalf("重复提交应返回原工单号 %s，实际 %v", woCode1, data2["workOrderCode"])
	}

	var woCnt int64
	ctx.h.DB.Model(&model.WorkOrder{}).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("重复提交不得重复建单，期望 1 条工单，实际 %d", woCnt)
	}

	// 5. 查询打卡列表（含 1 条演示异常打卡 DEMO-T45-CHK-002 + 1 条新建 TXN-ABN-001）
	code, listResp := t45MobileDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-mobile/checkins?plantId=1&condition=abnormal", nil)
	if code != http.StatusOK {
		t.Fatalf("打卡列表期望 200，实际 %d", code)
	}
	listData := listResp["data"].(map[string]any)
	if int(listData["total"].(float64)) != 2 {
		t.Fatalf("期望异常打卡 2 条（含演示 1 条），实际 %v", listResp)
	}
	if listData["list"].([]any)[0].(map[string]any)["clientTxnId"] != "TXN-ABN-001" {
		t.Fatalf("最新异常打卡应为 TXN-ABN-001，实际 %v", listData["list"].([]any)[0])
	}

	// 6. 随手拍快报自动建单与幂等
	rptPayload := map[string]any{
		"clientTxnId":   "TXN-RPT-001",
		"plantId":       1,
		"category":      "设备故障",
		"severity":      "urgent",
		"location":      "1#提升泵电机侧",
		"description":   "电机温升偏高",
		"autoWorkOrder": true,
	}
	code, rpt1 := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/quick-report", rptPayload)
	if code != http.StatusOK {
		t.Fatalf("快报创建期望 200，实际 %d: %v", code, rpt1)
	}
	if rpt1["data"].(map[string]any)["report"].(map[string]any)["status"] != "dispatched" {
		t.Fatalf("autoWorkOrder=true 时状态应为 dispatched: %v", rpt1)
	}
	code, rpt2 := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/quick-report", rptPayload)
	if code != http.StatusOK || rpt2["data"].(map[string]any)["duplicateSkipped"] != true {
		t.Fatalf("快报重复提交应幂等跳过: %d %v", code, rpt2)
	}
	ctx.h.DB.Model(&model.WorkOrder{}).Count(&woCnt)
	if woCnt != 2 {
		t.Fatalf("期望累计工单 2 条（打卡1+快报1），实际 %d", woCnt)
	}
}

func TestT45MobileDeviceScanAndQuickAction(t *testing.T) {
	ctx := t45MobileTestEnv(t, false, false)

	// 先创建一条该设备的异常打卡并建单
	code, chkResp := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/checkin", map[string]any{
		"clientTxnId":     "TXN-SCAN-001",
		"plantId":         1,
		"deviceCode":      "DEV-P1-001",
		"condition":       "abnormal",
		"note":            "振动超限",
		"createWorkOrder": true,
	})
	if code != http.StatusOK {
		t.Fatalf("建单失败: %d %v", code, chkResp)
	}
	woID := uint(chkResp["data"].(map[string]any)["workOrderId"].(float64))
	woIDStr := strconv.Itoa(int(woID))

	// 1. 扫码直查本厂设备成功
	code, scanResp := t45MobileDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-mobile/device-scan/DEV-P1-001", nil)
	if code != http.StatusOK {
		t.Fatalf("扫码本厂设备期望 200，实际 %d: %v", code, scanResp)
	}
	sData := scanResp["data"].(map[string]any)
	recentChecks := sData["recentCheckins"].([]any)
	if len(recentChecks) != 2 {
		t.Fatalf("应返回最近打卡 2 条（含演示绑定 1 条）：%v", sData)
	}
	if recentChecks[0].(map[string]any)["clientTxnId"] != "TXN-SCAN-001" {
		t.Fatalf("最新一条打卡应为 TXN-SCAN-001：%v", recentChecks[0])
	}
	if len(sData["relatedWorkOrders"].([]any)) != 1 {
		t.Fatalf("应返回关联工单 1 条: %v", sData)
	}

	// 2. 扫码不存在设备返回 404
	code, _ = t45MobileDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-mobile/device-scan/NO-SUCH-CODE", nil)
	if code != http.StatusNotFound {
		t.Fatalf("不存在设备期望 404，实际 %d", code)
	}

	// 3. 扫码跨厂设备返回 403
	code, _ = t45MobileDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-mobile/device-scan/DEV-P2-001", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂设备扫码期望 403，实际 %d", code)
	}

	// 4. 工单快捷流转：pending 不能直接 finish -> 400
	code, _ = t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/workorders/"+woIDStr+"/quick-action", map[string]any{
		"action": "finish",
		"remark": "跳过接单直接完工",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("pending 直接 finish 期望 400，实际 %d", code)
	}

	// 5. 工单快捷流转：accept (pending -> processing)
	code, accResp := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/workorders/"+woIDStr+"/quick-action", map[string]any{
		"action": "accept",
	})
	if code != http.StatusOK {
		t.Fatalf("accept 期望 200，实际 %d: %v", code, accResp)
	}
	if accResp["data"].(map[string]any)["toStatus"] != "processing" {
		t.Fatalf("期望流转到 processing: %v", accResp)
	}

	// 6. processing 下 finish 缺少 remark -> 400
	code, _ = t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/workorders/"+woIDStr+"/quick-action", map[string]any{
		"action": "finish",
		"remark": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("finish 空说明期望 400，实际 %d", code)
	}

	// 7. processing 下 finish 填写 remark -> review
	code, finResp := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/workorders/"+woIDStr+"/quick-action", map[string]any{
		"action": "finish",
		"remark": "已紧固地脚螺栓并复测振动恢复正常",
	})
	if code != http.StatusOK {
		t.Fatalf("finish 期望 200，实际 %d: %v", code, finResp)
	}
	if finResp["data"].(map[string]any)["toStatus"] != "review" {
		t.Fatalf("期望流转到 review: %v", finResp)
	}

	// 8. 跨厂工单操作 -> 403
	woP2 := model.WorkOrder{
		Code: "WO-P2-999", PlantID: 2, OrgPath: "/1/3/", Type: "维修", Title: "城北水泵故障", Status: "pending", Priority: 2,
	}
	if err := ctx.h.DB.Create(&woP2).Error; err != nil {
		t.Fatal(err)
	}
	code, _ = t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/workorders/"+strconv.Itoa(int(woP2.ID))+"/quick-action", map[string]any{
		"action": "accept",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂工单操作期望 403，实际 %d", code)
	}
}

func TestT45MobileOfflineBatchSyncPartialFailureAndDedup(t *testing.T) {
	ctx := t45MobileTestEnv(t, false, false)

	// 预先入库一条打卡用于测试批量同步里的 duplicate_skipped
	code, _ := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/checkin", map[string]any{
		"clientTxnId": "OFF-DUP-001",
		"plantId":     1,
		"deviceCode":  "DEV-P1-001",
		"scanMode":    "nfc",
		"condition":   "normal",
		"note":        "已存在的记录",
	})
	if code != http.StatusOK {
		t.Fatalf("预置打卡失败: %d", code)
	}

	// 混合队列：1条合法打卡(自动派单) + 1条合法随手拍快报 + 1条重复打卡 + 1条跨厂越权(failed) + 1条非法类别(failed) + 1条未知kind(failed)
	code, syncResp := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/offline-sync", map[string]any{
		"items": []map[string]any{
			{
				"kind":        "checkin",
				"clientTxnId": "OFF-NEW-CHK-001",
				"payload": map[string]any{
					"plantId":         1,
					"deviceCode":      "DEV-P1-001",
					"pointLabel":      "离线补传点位",
					"scanMode":        "gps",
					"lat":             30.658,
					"lng":             104.066,
					"condition":       "abnormal",
					"note":            "弱网时发现轻微渗漏",
					"createWorkOrder": true,
				},
			},
			{
				"kind":        "report",
				"clientTxnId": "OFF-NEW-RPT-001",
				"payload": map[string]any{
					"plantId":       1,
					"category":      "管网漏损",
					"severity":      "urgent",
					"location":      "东门 DN300 阀井",
					"description":   "发现地面冒水",
					"photoSummary":  "现场照片 2 张",
					"autoWorkOrder": true,
				},
			},
			{
				"kind":        "checkin",
				"clientTxnId": "OFF-DUP-001",
				"payload": map[string]any{
					"plantId":    1,
					"deviceCode": "DEV-P1-001",
					"condition":  "normal",
				},
			},
			{
				"kind":        "checkin",
				"clientTxnId": "OFF-CROSS-PLANT-001",
				"payload": map[string]any{
					"plantId":    2,
					"deviceCode": "DEV-P2-001",
					"condition":  "normal",
				},
			},
			{
				"kind":        "report",
				"clientTxnId": "OFF-BAD-CAT-001",
				"payload": map[string]any{
					"plantId":     1,
					"category":    "非法类别",
					"location":    "某处",
					"description": "描述",
				},
			},
			{
				"kind":        "unknown_kind",
				"clientTxnId": "OFF-UNKNOWN-001",
				"payload":     map[string]any{},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("offline-sync 期望 200，实际 %d: %v", code, syncResp)
	}
	d := syncResp["data"].(map[string]any)
	if int(d["accepted"].(float64)) != 2 {
		t.Fatalf("期望 accepted=2，实际 %v", d)
	}
	if int(d["duplicateSkipped"].(float64)) != 1 {
		t.Fatalf("期望 duplicateSkipped=1，实际 %v", d)
	}
	if int(d["failed"].(float64)) != 3 {
		t.Fatalf("期望 failed=3，实际 %v", d)
	}
	results := d["results"].([]any)
	if len(results) != 6 {
		t.Fatalf("期望返回 6 条结果明细，实际 %d", len(results))
	}
	if results[2].(map[string]any)["status"] != "duplicate_skipped" {
		t.Fatalf("第 3 条应为 duplicate_skipped，实际 %v", results[2])
	}

	// 验证合法条目确实入库且自动建了 2 张工单
	var woCnt int64
	ctx.h.DB.Model(&model.WorkOrder{}).Count(&woCnt)
	if woCnt != 2 {
		t.Fatalf("期望自动生成 2 张工单，实际 %d", woCnt)
	}

	// 再次整批重放：新增 0，duplicateSkipped=3（2条上次成功+1条预置），failed=3
	code, replayResp := t45MobileDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-mobile/offline-sync", map[string]any{
		"items": []map[string]any{
			{"kind": "checkin", "clientTxnId": "OFF-NEW-CHK-001", "payload": map[string]any{"plantId": 1, "deviceCode": "DEV-P1-001", "condition": "abnormal", "createWorkOrder": true}},
			{"kind": "report", "clientTxnId": "OFF-NEW-RPT-001", "payload": map[string]any{"plantId": 1, "category": "管网漏损", "location": "东门 DN300 阀井", "description": "发现地面冒水", "autoWorkOrder": true}},
			{"kind": "checkin", "clientTxnId": "OFF-DUP-001", "payload": map[string]any{"plantId": 1, "deviceCode": "DEV-P1-001", "condition": "normal"}},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("重放失败: %d", code)
	}
	rd := replayResp["data"].(map[string]any)
	if int(rd["accepted"].(float64)) != 0 || int(rd["duplicateSkipped"].(float64)) != 3 || int(rd["failed"].(float64)) != 0 {
		t.Fatalf("二次重放应全部幂等跳过: %v", rd)
	}
}

func TestT45MobilePolishDemoDataGuardAndIdempotency(t *testing.T) {
	// 1. 无 plants 表的完全空库：必须返回 nil 且不创建任何表
	emptyDB, err := gorm.Open(sqlite.Open("file:t45mobile_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT45MobileDemoData(emptyDB); err != nil {
		t.Fatalf("空库执行应返回 nil: %v", err)
	}
	for _, tbl := range []string{"t45_mobile_checkins", "t45_mobile_reports"} {
		if emptyDB.Migrator().HasTable(tbl) {
			t.Fatalf("空库守卫失效，不应创建表 %s", tbl)
		}
	}

	// 2. 有 plants 表但 0 行厂站：同样不建表
	zeroDB, err := gorm.Open(sqlite.Open("file:t45mobile_zero?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := zeroDB.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT45MobileDemoData(zeroDB); err != nil {
		t.Fatalf("0 行 plants 应返回 nil: %v", err)
	}
	for _, tbl := range []string{"t45_mobile_checkins", "t45_mobile_reports"} {
		if zeroDB.Migrator().HasTable(tbl) {
			t.Fatalf("0 厂站守卫失效，不应创建表 %s", tbl)
		}
	}

	// 3. 有厂站库连续执行 2 次，验证数量与幂等性
	ctx := t45MobileTestEnv(t, false, false)
	if err := PolishT45MobileDemoData(ctx.h.DB); err != nil {
		t.Fatalf("首次 PolishT45MobileDemoData 失败: %v", err)
	}
	counts := func() (int64, int64) {
		var c1, c2 int64
		ctx.h.DB.Model(&T45MobileCheckin{}).Count(&c1)
		ctx.h.DB.Model(&T45MobileReport{}).Count(&c2)
		return c1, c2
	}
	c1, c2 := counts()
	if c1 != 3 || c2 != 3 {
		t.Fatalf("期望生成 (3, 3) 条演示数据，实际 (%d, %d)", c1, c2)
	}
	if err := PolishT45MobileDemoData(ctx.h.DB); err != nil {
		t.Fatalf("二次 PolishT45MobileDemoData 失败: %v", err)
	}
	n1, n2 := counts()
	if n1 != c1 || n2 != c2 {
		t.Fatalf("PolishT45MobileDemoData 非幂等：(%d,%d) -> (%d,%d)", c1, c2, n1, n2)
	}
}
