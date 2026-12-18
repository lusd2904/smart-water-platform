package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "swplatform/internal/middleware"
	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type t45EnvTestCtx struct {
	h      *H
	r      *gin.Engine
	userID uint
	plants []uint
}

func t45EnvSetupTest(t *testing.T, withExternalTables bool, seedDemo bool) *t45EnvTestCtx {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t45env_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	if withExternalTables {
		models = append(models,
			&T29b4MonthlyReport{},
			&BizDailyReport{},
			&BizLabRecord{},
			&T41LimsSample{},
			&T41LimsWorksheet{},
		)
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "苏州水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "吴中城南水质净化厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "相城北水质净化厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "吴中城南水质净化厂", ShortName: "吴中城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "相城北水质净化厂", ShortName: "相城北厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "环保主管", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "chenzhiyuan", Name: "陈志远", RoleID: 1, OrgID: 2})
	db.Create(&model.User{Base: model.Base{ID: 11}, Username: "linxiaomei", Name: "林晓梅", RoleID: 1, OrgID: 1})

	ctx := &t45EnvTestCtx{
		h:      &H{DB: db},
		r:      gin.New(),
		userID: 10,
		plants: []uint{1},
	}
	api := ctx.r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   ctx.userID,
			Role:     "plant_mgr",
			Org:      orgs[1],
			RootPath: "/1/2/",
			PlantIDs: ctx.plants,
		})
		c.Next()
	})
	if err := db.AutoMigrate(&T45EnvPermit{}, &T45EnvOnlineMark{}, &T45EnvExecReport{}, &T45EnvInspection{}); err != nil {
		t.Fatal(err)
	}
	ctx.h.registerT45EnvPermit(api)
	if !seedDemo {
		db.Where("1 = 1").Delete(&T45EnvInspection{})
		db.Where("1 = 1").Delete(&T45EnvExecReport{})
		db.Where("1 = 1").Delete(&T45EnvOnlineMark{})
		db.Where("1 = 1").Delete(&T45EnvPermit{})
	}
	return ctx
}

func t45EnvDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func t45EnvDataMap(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	m, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 data 对象: %v", out)
	}
	return m
}

func TestT45EnvPermitCRUDAndOverview(t *testing.T) {
	ctx := t45EnvSetupTest(t, false, false)

	// 跨厂新增返回 403
	code, _ := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/permits", map[string]any{
		"permitNo":     "91320500CROSS001",
		"plantId":      2,
		"standardName": "GB 18918-2002 一级A",
		"validFrom":    "2024-01-01",
		"validTo":      "2029-01-01",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新增许可证应返回 403，实际 %d", code)
	}

	// 非法日期范围返回 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/permits", map[string]any{
		"permitNo":     "91320500BADDATE",
		"plantId":      1,
		"standardName": "GB 18918-2002 一级A",
		"validFrom":    "2028-06-01",
		"validTo":      "2027-06-01",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("有效期止早于起应返回 400，实际 %d", code)
	}

	// 正常新增
	code, res := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/permits", map[string]any{
		"permitNo":        "91320500TEST001",
		"plantId":         1,
		"issuerOrg":       "苏州市生态环境局",
		"standardName":    "GB 18918-2002 一级A + 2025第24号修改单",
		"validFrom":       "2023-07-01",
		"validTo":         "2028-06-30",
		"annualCodLimitT": 2190,
		"annualNh3LimitT": 109.5,
		"annualTnLimitT":  730,
		"annualTpLimitT":  21.9,
		"codDailyLimit":   30,
		"codInstantLimit": 40,
		"nh3DailyLimit":   1.5,
		"nh3InstantLimit": 3.0,
		"tnDailyLimit":    10,
		"tpDailyLimit":    0.3,
		"selfMonitorPlan": "总排口 24h 自动在线监测",
	})
	if code != http.StatusOK {
		t.Fatalf("新增许可证应返回 200，实际 %d: %v", code, res)
	}
	pid := uint(t45EnvDataMap(t, res)["id"].(float64))

	// 重复编号返回 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/permits", map[string]any{
		"permitNo":     "91320500TEST001",
		"plantId":      1,
		"standardName": "GB 18918-2002 一级A",
		"validFrom":    "2023-07-01",
		"validTo":      "2028-06-30",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("重复许可证号应返回 400，实际 %d", code)
	}

	// 更新许可证（改为 30 天后到期，应自动置为 expiring）
	expDate := bizNow().AddDate(0, 0, 30).Format("2006-01-02")
	code, res = t45EnvDoJSON(t, ctx.r, http.MethodPut, fmt.Sprintf("/api/biz/t45-env/permits/%d", pid), map[string]any{
		"permitNo":        "91320500TEST001",
		"plantId":         1,
		"issuerOrg":       "苏州市生态环境局",
		"standardName":    "GB 18918-2002 一级A + 2025第24号修改单",
		"validFrom":       "2023-07-01",
		"validTo":         expDate,
		"annualCodLimitT": 2190,
		"annualNh3LimitT": 109.5,
		"annualTnLimitT":  730,
		"annualTpLimitT":  21.9,
	})
	if code != http.StatusOK {
		t.Fatalf("更新许可证失败 (%d): %v", code, res)
	}
	if got := t45EnvDataMap(t, res)["status"]; got != "expiring" {
		t.Fatalf("30天内到期许可证应自动标记为 expiring，实际 %v", got)
	}

	// 跨厂查询返回 403
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-env/overview?plantId=2", nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂查看总览应返回 403，实际 %d", code)
	}

	// 正常总览
	code, ov := t45EnvDoJSON(t, ctx.r, http.MethodGet, "/api/biz/t45-env/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("查看总览失败 (%d): %v", code, ov)
	}
	ovData := t45EnvDataMap(t, ov)
	if ovData["permitCount"].(float64) != 1 || ovData["expiringCount"].(float64) != 1 {
		t.Fatalf("总览统计异常: %v", ovData)
	}
}

func TestT45EnvOnlineMarkHardGates(t *testing.T) {
	ctx := t45EnvSetupTest(t, false, false)
	now := bizNow()
	s1 := now.Add(-40 * time.Hour).Format(time.RFC3339)
	e1 := now.Add(-34 * time.Hour).Format(time.RFC3339) // 延迟 34h > 24h

	// 缺凭证号 -> 400
	code, _ := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/online-marks", map[string]any{
		"plantId": 1, "pointName": "总排口DW001", "metricCode": "cod_out", "markType": "fault",
		"startAt": s1, "endAt": e1, "voucherNo": "", "reason": "泵管故障",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺凭证号应返回 400，实际 %d", code)
	}

	// 缺原因 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/online-marks", map[string]any{
		"plantId": 1, "pointName": "总排口DW001", "metricCode": "cod_out", "markType": "fault",
		"startAt": s1, "endAt": e1, "voucherNo": "PZ-001", "reason": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺原因应返回 400，实际 %d", code)
	}

	// endAt <= startAt -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/online-marks", map[string]any{
		"plantId": 1, "pointName": "总排口DW001", "metricCode": "cod_out", "markType": "fault",
		"startAt": e1, "endAt": s1, "voucherNo": "PZ-001", "reason": "时间颠倒",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("结束早于开始应返回 400，实际 %d", code)
	}

	// 跨厂新增 -> 403
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/online-marks", map[string]any{
		"plantId": 2, "pointName": "总排口DW002", "metricCode": "cod_out", "markType": "fault",
		"startAt": s1, "endAt": e1, "voucherNo": "PZ-002", "reason": "越权测试",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂新增标记应返回 403，实际 %d", code)
	}

	// 补标延迟超过 24h -> 自动置 NeedsDualReview = true
	code, res := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/online-marks", map[string]any{
		"plantId": 1, "pointName": "总排口DW001", "metricCode": "cod_out", "markType": "fault",
		"startAt": s1, "endAt": e1, "voucherNo": "PZ-001", "reason": "分析仪消解管故障更换",
	})
	if code != http.StatusOK {
		t.Fatalf("新增合法标记失败 (%d): %v", code, res)
	}
	m1 := t45EnvDataMap(t, res)
	mid1 := uint(m1["id"].(float64))
	if m1["needsDualReview"] != true {
		t.Fatalf("补标延迟>24h 应自动置 needsDualReview=true，实际 %v", m1["needsDualReview"])
	}

	// 当月累计时长超过 72h（无延迟）也应自动置 NeedsDualReview = true
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, bizLoc)
	s2 := monthStart.Add(2 * time.Hour)
	e2 := s2.Add(75 * time.Hour)
	ctx.h.DB.Create(&T45EnvOnlineMark{
		MarkCode: "MRK-SEED-70H", PlantID: 1, PointName: "总排口DW001", MetricCode: "nh3_out",
		MarkType: "maintenance", StartAt: s2, EndAt: e2, DurationHours: 70,
		VoucherNo: "PZ-70H", Reason: "历史大修", Status: "approved", SubmittedBy: "林晓梅",
	})
	s3 := now.Add(-4 * time.Hour).Format(time.RFC3339)
	e3 := now.Add(-1 * time.Hour).Format(time.RFC3339)
	code, res3 := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/online-marks", map[string]any{
		"plantId": 1, "pointName": "总排口DW001", "metricCode": "tn_out", "markType": "calibration",
		"startAt": s3, "endAt": e3, "voucherNo": "PZ-003", "reason": "季度校准",
	})
	if code != http.StatusOK {
		t.Fatalf("新增累计超72h标记失败 (%d): %v", code, res3)
	}
	if t45EnvDataMap(t, res3)["needsDualReview"] != true {
		t.Fatalf("当月累计>72h 应自动置 needsDualReview=true，实际 %v", res3)
	}

	// 同人自申自批 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/online-marks/%d/review", mid1), map[string]any{
		"pass": true, "reviewNote": "自批测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同人自申自批应返回 400，实际 %d", code)
	}

	// 切换审核人林晓梅，驳回不填意见 -> 400
	ctx.userID = 11
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/online-marks/%d/review", mid1), map[string]any{
		"pass": false, "reviewNote": "",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("驳回未填意见应返回 400，实际 %d", code)
	}

	// 跨厂审核 -> 403
	ctx.plants = []uint{2}
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/online-marks/%d/review", mid1), map[string]any{
		"pass": true, "reviewNote": "越权审核",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂审核应返回 403，实际 %d", code)
	}

	// 异人正常审核通过
	ctx.plants = []uint{1}
	code, rev := t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/online-marks/%d/review", mid1), map[string]any{
		"pass": true, "reviewNote": "凭证核实无误",
	})
	if code != http.StatusOK {
		t.Fatalf("异人审核应返回 200，实际 %d: %v", code, rev)
	}
	if t45EnvDataMap(t, rev)["status"] != "approved" {
		t.Fatalf("审核通过后状态应为 approved")
	}

	// 已审结单重复审核 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/online-marks/%d/review", mid1), map[string]any{
		"pass": false, "reviewNote": "重复审核拦截",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("重复审核已审结单应返回 400，实际 %d", code)
	}
}

func TestT45EnvExecReportAggregationAndArchiveGates(t *testing.T) {
	ctx := t45EnvSetupTest(t, true, false)

	// 准备许可证
	permit := T45EnvPermit{
		PermitNo: "91320500RPT001", PlantID: 1, IssuerOrg: "苏州市生态环境局",
		StandardName: "GB 18918-2002 一级A", ValidFrom: "2024-01-01", ValidTo: "2029-01-01",
		AnnualCodLimitT: 1200, AnnualNh3LimitT: 60, AnnualTnLimitT: 360, AnnualTpLimitT: 12,
		Status: "active",
	}
	ctx.h.DB.Create(&permit)

	// 准备月报水量（100000 m³ = 10 万m³）+ 化验数据（cod_out=20, nh3_out=1.0）+ LIMS 补充 tn_out=8.0, tp_out=0.2
	inflow := 100000.0
	ctx.h.DB.Create(&T29b4MonthlyReport{PlantID: 1, Month: "2026-11", InflowTotal: &inflow, Status: "approved"})
	ctx.h.DB.Create(&BizLabRecord{PlantID: 1, Day: "2026-11-10", Code: "cod_out", Value: 20})
	ctx.h.DB.Create(&BizLabRecord{PlantID: 1, Day: "2026-11-12", Code: "nh3_out", Value: 1.0})
	sampledAt := time.Date(2026, 11, 15, 9, 0, 0, 0, bizLoc)
	smp := T41LimsSample{Barcode: "SMP-T45-01", PlantID: 1, SampleType: "wwtp_out", PointName: "总排口", SampledAt: &sampledAt, Status: "done"}
	ctx.h.DB.Create(&smp)
	ctx.h.DB.Create(&T41LimsWorksheet{SampleID: smp.ID, PlantID: 1, ItemCode: "tn_out", CalcResult: 8.0, Status: "approved"})
	ctx.h.DB.Create(&T41LimsWorksheet{SampleID: smp.ID, PlantID: 1, ItemCode: "tp_out", CalcResult: 0.2, Status: "approved"})

	// 生成 2026-11 月报
	code, genRes := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/exec-reports/generate", map[string]any{
		"plantId": 1, "permitId": permit.ID, "periodType": "monthly", "periodLabel": "2026-11",
	})
	if code != http.StatusOK {
		t.Fatalf("生成执行报告失败 (%d): %v", code, genRes)
	}
	rp := t45EnvDataMap(t, genRes)
	rid := uint(rp["id"].(float64))
	// cod: 20 mg/L * 100000 m3 / 1e6 = 2.0 t
	if math.Abs(rp["inflowWanM3"].(float64)-10.0) > 1e-4 {
		t.Fatalf("预期水量 10 万m³，实际 %v", rp["inflowWanM3"])
	}
	if math.Abs(rp["actualCodT"].(float64)-2.0) > 1e-4 || math.Abs(rp["actualTnT"].(float64)-0.8) > 1e-4 {
		t.Fatalf("污染物总量核算异常: cod=%v tn=%v", rp["actualCodT"], rp["actualTnT"])
	}

	// 未提交直接归档 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/archive", rid), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("草稿直接归档应返回 400，实际 %d", code)
	}

	// 跨厂提交 -> 403
	ctx.plants = []uint{2}
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/submit", rid), nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂提交报告应返回 403，实际 %d", code)
	}
	ctx.plants = []uint{1}

	// 陈志远提交
	ctx.userID = 10
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/submit", rid), nil)
	if code != http.StatusOK {
		t.Fatalf("提交执行报告失败 (%d)", code)
	}

	// 同人自提自归 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/archive", rid), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("同人自提自归应返回 400，实际 %d", code)
	}

	// 切换审核人林晓梅；插入 pending 异常标记 + 未闭环 major 督察问题 -> 归档必须被阻塞并列出明细
	ctx.userID = 11
	blkMark := T45EnvOnlineMark{
		MarkCode: "MRK-BLK-01", PlantID: 1, PointName: "总排口", MetricCode: "cod_out",
		MarkType: "fault", StartAt: sampledAt, EndAt: sampledAt.Add(time.Hour), DurationHours: 1,
		VoucherNo: "PZ-BLK", Reason: "阻塞测试", Status: "pending", SubmittedBy: "陈志远",
	}
	blkIns := T45EnvInspection{
		InspectCode: "INS-BLK-01", PlantID: 1, SourceOrg: "苏州市生态环境局", Severity: "major",
		IssueDesc: "重大未闭环问题", Deadline: "2026-12-30", Status: "open",
	}
	ctx.h.DB.Create(&blkMark)
	ctx.h.DB.Create(&blkIns)

	code, blkRes := t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/archive", rid), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("存在阻塞项时归档应返回 400，实际 %d", code)
	}
	msg := fmt.Sprint(blkRes["msg"])
	if !strings.Contains(msg, "MRK-BLK-01") || !strings.Contains(msg, "INS-BLK-01") {
		t.Fatalf("归档阻塞提示应包含具体阻塞单号，实际: %s", msg)
	}

	// 解除阻塞项后归档成功
	ctx.h.DB.Model(&blkMark).Update("status", "approved")
	ctx.h.DB.Model(&blkIns).Update("status", "closed")
	code, archRes := t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/archive", rid), nil)
	if code != http.StatusOK {
		t.Fatalf("解除阻塞后归档应成功，实际 %d: %v", code, archRes)
	}
	if t45EnvDataMap(t, archRes)["status"] != "archived" {
		t.Fatalf("归档后状态应为 archived")
	}

	// 已归档报告禁止重新生成 / 再次提交 / 再次归档 -> 全部 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/exec-reports/generate", map[string]any{
		"plantId": 1, "permitId": permit.ID, "periodType": "monthly", "periodLabel": "2026-11",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("已归档报告重新生成应返回 400，实际 %d", code)
	}
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/submit", rid), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("已归档报告再次提交应返回 400，实际 %d", code)
	}
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/exec-reports/%d/archive", rid), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("已归档报告再次归档应返回 400，实际 %d", code)
	}
}

func TestT45EnvExecReportMinimalDBNoExternalTables(t *testing.T) {
	// 无 T29b4MonthlyReport / BizDailyReport / BizLabRecord / T41Lims* 表时也不得报错
	ctx := t45EnvSetupTest(t, false, false)
	permit := T45EnvPermit{
		PermitNo: "91320500MIN001", PlantID: 1, StandardName: "GB 18918-2002 一级A",
		ValidFrom: "2024-01-01", ValidTo: "2029-01-01", AnnualCodLimitT: 1000, Status: "active",
	}
	ctx.h.DB.Create(&permit)
	code, res := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/exec-reports/generate", map[string]any{
		"plantId": 1, "periodType": "quarterly", "periodLabel": "2026-Q4",
	})
	if code != http.StatusOK {
		t.Fatalf("精简库无外部表时生成报告不得报错，实际 %d: %v", code, res)
	}
	if !strings.Contains(fmt.Sprint(t45EnvDataMap(t, res)["complianceSummary"]), "缺测") {
		t.Fatalf("无数据时应在合规说明中如实标注缺测")
	}
}

func TestT45EnvInspectionDispatchAndCloseGates(t *testing.T) {
	ctx := t45EnvSetupTest(t, false, false)

	// 跨厂新增 -> 403
	code, _ := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/inspections", map[string]any{
		"plantId": 2, "sourceOrg": "苏州市生态环境局", "severity": "major", "issueDesc": "越权问题", "deadline": "2026-12-31",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂登记督察问题应返回 403，实际 %d", code)
	}

	// 正常登记
	code, res := t45EnvDoJSON(t, ctx.r, http.MethodPost, "/api/biz/t45-env/inspections", map[string]any{
		"plantId": 1, "sourceOrg": "生态环境部督察组", "severity": "major",
		"issueDesc": "排口标识牌与采样平台规范性整改", "deadline": "2026-12-31", "rectifyPlan": "更换标识牌并加装防护栏",
	})
	if code != http.StatusOK {
		t.Fatalf("登记督察问题失败 (%d): %v", code, res)
	}
	insID := uint(t45EnvDataMap(t, res)["id"].(float64))

	// 从 open 跳过整改直接销号 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/inspections/%d/close", insID), map[string]any{
		"evidenceNote": "未派单强行销号",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("open 状态直接销号应返回 400，实际 %d", code)
	}

	// 事务派工单
	code, dispRes := t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/inspections/%d/dispatch", insID), map[string]any{
		"assignee": "王建国",
	})
	if code != http.StatusOK {
		t.Fatalf("派发整改工单失败 (%d): %v", code, dispRes)
	}
	dData := t45EnvDataMap(t, dispRes)
	insMap := dData["inspection"].(map[string]any)
	woMap := dData["workOrder"].(map[string]any)
	if insMap["status"] != "rectifying" || insMap["workOrderCode"] == "" || woMap["code"] != insMap["workOrderCode"] {
		t.Fatalf("派单回写异常: %v", dData)
	}
	var woCnt int64
	ctx.h.DB.Model(&model.WorkOrder{}).Where("id = ?", uint(woMap["id"].(float64))).Count(&woCnt)
	if woCnt != 1 {
		t.Fatalf("应事务写入 1 条 WorkOrder，实际 %d", woCnt)
	}

	// 重复派单 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/inspections/%d/dispatch", insID), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("重复派单应返回 400，实际 %d", code)
	}

	// 缺佐证材料销号 -> 400
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/inspections/%d/close", insID), map[string]any{
		"evidenceNote": "   ",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("缺少佐证材料销号应返回 400，实际 %d", code)
	}

	// 跨厂销号 -> 403
	ctx.plants = []uint{2}
	code, _ = t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/inspections/%d/close", insID), map[string]any{
		"evidenceNote": "越权销号",
	})
	if code != http.StatusForbidden {
		t.Fatalf("跨厂销号应返回 403，实际 %d", code)
	}

	// 正常销号
	ctx.plants = []uint{1}
	code, closeRes := t45EnvDoJSON(t, ctx.r, http.MethodPost, fmt.Sprintf("/api/biz/t45-env/inspections/%d/close", insID), map[string]any{
		"evidenceNote": "已完成整改并附现场照片及复核签字单",
	})
	if code != http.StatusOK {
		t.Fatalf("正常销号失败 (%d): %v", code, closeRes)
	}
	if t45EnvDataMap(t, closeRes)["status"] != "closed" {
		t.Fatalf("销号后状态应为 closed")
	}
}

func TestT45EnvDemoDataEmptyGuardAndIdempotency(t *testing.T) {
	// 1. 空库（甚至无 plants 表）守卫
	dbEmpty, err := gorm.Open(sqlite.Open("file:t45env_empty?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := PolishT45EnvPermitDemoData(dbEmpty); err != nil {
		t.Fatalf("无 plants 表时应直接 return nil，实际 %v", err)
	}

	// 2. 有 plants 表但 0 行守卫
	if err := dbEmpty.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT45EnvPermitDemoData(dbEmpty); err != nil {
		t.Fatalf("0 厂站时应直接 return nil，实际 %v", err)
	}
	if dbEmpty.Migrator().HasTable(&T45EnvPermit{}) {
		t.Fatalf("0 厂站空库守卫不应建表或写入数据")
	}

	// 3. 正常厂站幂等写入两次不重复
	dbFull, err := gorm.Open(sqlite.Open("file:t45env_idem?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := dbFull.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		dbFull.Create(&model.Plant{Base: model.Base{ID: uint(i)}, OrgID: uint(i + 10), Name: fmt.Sprintf("苏州水厂%d", i), ShortName: fmt.Sprintf("水厂%d", i)})
	}
	for run := 0; run < 2; run++ {
		if err := PolishT45EnvPermitDemoData(dbFull); err != nil {
			t.Fatalf("第 %d 次初始化失败: %v", run+1, err)
		}
	}
	var c1, c2, c3, c4 int64
	dbFull.Model(&T45EnvPermit{}).Count(&c1)
	dbFull.Model(&T45EnvOnlineMark{}).Count(&c2)
	dbFull.Model(&T45EnvExecReport{}).Count(&c3)
	dbFull.Model(&T45EnvInspection{}).Count(&c4)
	if c1 != 4 || c2 != 4 || c3 != 3 || c4 != 4 {
		t.Fatalf("幂等演示数据条数异常: permits=%d marks=%d reports=%d inspects=%d", c1, c2, c3, c4)
	}
}
