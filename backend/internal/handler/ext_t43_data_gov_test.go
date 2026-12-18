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

func t43DataTestEnv(t *testing.T) (*H, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:t43data_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
		&DpAsset{}, &DpRule{}, &DpScore{}, &DpIssue{}, &DpMetricJob{},
		&T43DataMetricVersion{}, &T43DataQualityRun{}, &T43DataQualityLock{}, &T43DataLineageImpact{},
	)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}

	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Path: "/1/", Code: "GRP", Name: "水务集团", Type: "group"},
		{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南净水厂", Type: "plant"},
		{Base: model.Base{ID: 3}, Path: "/1/3/", Code: "P2", Name: "城北污水厂", Type: "plant"},
	}
	for _, o := range orgs {
		if err := db.Create(&o).Error; err != nil {
			t.Fatal(err)
		}
	}
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 2, Name: "城南净水厂", ShortName: "城南厂", Capacity: 20},
		{Base: model.Base{ID: 2}, OrgID: 3, Name: "城北污水厂", ShortName: "城北厂", Capacity: 15},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Role{Base: model.Base{ID: 1}, Code: "plant_mgr", Name: "厂长", Perms: "*"})
	db.Create(&model.User{Base: model.Base{ID: 10}, Username: "chengnan", Name: "城南厂长", RoleID: 1, OrgID: 2})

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
	h.registerT43DataGov(api)
	return h, r
}

func t43DataDoJSON(t *testing.T, r *gin.Engine, method, url string, body any) (int, map[string]any) {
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

func TestT43DataLineageDagAndCycleProtection(t *testing.T) {
	h, r := t43DataTestEnv(t)

	// 构造多级 DAG：ods_scada -> dwd_quality -> dws_quality -> ads_report，并制造环路 ads_report -> ods_scada
	assets := []DpAsset{
		{PlantID: 1, Code: "P1.ods_scada", Name: "SCADA实时点位", Tbl: "ods_scada_point_rt", Layer: "ODS", Topic: "水质", Owner: "数据组", Upstream: "P1.ads_report"},
		{PlantID: 1, Code: "P1.dwd_quality", Name: "水质小时明细", Tbl: "dwd_wq_hour", Layer: "DWD", Topic: "水质", Owner: "工艺部", Upstream: "P1.ods_scada"},
		{PlantID: 1, Code: "P1.dws_quality", Name: "水质日汇总", Tbl: "dws_wq_day", Layer: "DWS", Topic: "水质", Owner: "工艺部", Upstream: "P1.dwd_quality"},
		{PlantID: 1, Code: "P1.ads_report", Name: "主管部门上报数据集", Tbl: "ads_gov_report", Layer: "ADS", Topic: "水质", Owner: "数据组", Upstream: "P1.dws_quality"},
		{PlantID: 2, Code: "P2.ods_scada", Name: "外厂SCADA", Tbl: "ods_scada_point_rt", Layer: "ODS", Topic: "水质", Owner: "数据组", Upstream: ""},
	}
	for _, a := range assets {
		if err := h.DB.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DB.Create(&model.MetricDef{Code: "effluent_cod", Name: "出水COD", Unit: "mg/L", Category: "水质", Agg: "avg"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&DpMetricJob{MetricCode: "effluent_cod", Mode: "月", Published: true, Version: "v1.0", Status: "success"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Create(&T43DataMetricVersion{
		MetricCode: "effluent_cod", MetricName: "出水COD", VersionTag: "v1.0",
		FormulaSql: "SELECT AVG(cod) FROM dws_wq_day", CaliberDesc: "出水COD月均", Status: "locked",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 执行环路存在时的血缘 BFS 影响分析（必须安全终止且返回 cycleDetected=true）
	code, res := t43DataDoJSON(t, r, http.MethodGet, "/api/biz/t43-data/lineage/impact?assetCode=P1.dwd_quality", nil)
	if code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %v", code, res)
	}
	data := res["data"].(map[string]any)
	if !data["cycleDetected"].(bool) {
		t.Fatalf("存在人工环路时应检测到 cycleDetected=true")
	}
	if data["riskLevel"].(string) != "high" {
		t.Fatalf("波及 ADS 上报宽表应判定 high 风险，实际 %v", data["riskLevel"])
	}
	up := data["upstream"].([]any)
	down := data["downstream"].([]any)
	if len(up) < 1 || len(down) < 2 {
		t.Fatalf("上下游节点数量异常: up=%d down=%d", len(up), len(down))
	}
	metrics := data["affectedMetrics"].([]any)
	if len(metrics) == 0 {
		t.Fatalf("应匹配到关联指标 effluent_cod")
	}

	// 2. 保存血缘影响评审单并检查入库与审计
	code, assessRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/lineage/assess", map[string]any{
		"assetCode":  "P1.dwd_quality",
		"changeDesc": "新增氨氮异常值标记列",
	})
	if code != http.StatusOK {
		t.Fatalf("保存评审单期望 200，实际 %d: %v", code, assessRes)
	}
	var impCnt int64
	h.DB.Model(&T43DataLineageImpact{}).Count(&impCnt)
	if impCnt != 1 {
		t.Fatalf("期望评审单落库 1 条，实际 %d", impCnt)
	}

	// 3. 越权分析其他厂站资产应返回 403
	code, _ = t43DataDoJSON(t, r, http.MethodGet, "/api/biz/t43-data/lineage/impact?assetCode=P2.ods_scada", nil)
	if code != http.StatusForbidden {
		t.Fatalf("越权分析 P2 资产期望 403，实际 %d", code)
	}
}

func TestT43DataMetricVersionHardGateAndLockFlow(t *testing.T) {
	h, r := t43DataTestEnv(t)

	if err := h.DB.Create(&DpMetricJob{
		MetricCode: "inflow_total", Mode: "日", Published: false, Version: "v0.9", Status: "success",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 新建草稿 v1.0
	code, createRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/metric-versions", map[string]any{
		"metricCode":  "inflow_total",
		"metricName":  "进水总流量",
		"versionTag":  "v1.0",
		"formulaSql":  "SELECT SUM(inflow) FROM dws_ops_day",
		"caliberDesc": "初版进水流量口径",
	})
	if code != http.StatusOK {
		t.Fatalf("创建草稿失败 (%d): %v", code, createRes)
	}
	v1 := createRes["data"].(map[string]any)
	v1ID := int(v1["id"].(float64))

	// 2. 编辑草稿成功
	code, _ = t43DataDoJSON(t, r, http.MethodPut, "/api/biz/t43-data/metric-versions/"+strconv.Itoa(v1ID), map[string]any{
		"caliberDesc": "完善后的进水总流量口径",
	})
	if code != http.StatusOK {
		t.Fatalf("草稿态应允许编辑，实际 %d", code)
	}

	// 3. 锁定发布 v1.0 并同步更新 dp_metric_jobs
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/metric-versions/"+strconv.Itoa(v1ID)+"/lock", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("锁定发布失败: %d", code)
	}
	var job DpMetricJob
	h.DB.Where("metric_code = ?", "inflow_total").First(&job)
	if job.Version != "v1.0" || !job.Published {
		t.Fatalf("锁定后应同步 dp_metric_jobs: %+v", job)
	}

	// 4. 硬门禁：对已锁定的 v1.0 执行 PUT 必须返回 400，且内容不得被篡改
	code, _ = t43DataDoJSON(t, r, http.MethodPut, "/api/biz/t43-data/metric-versions/"+strconv.Itoa(v1ID), map[string]any{
		"formulaSql": "SELECT 0",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("修改已锁定版本期望 HTTP 400，实际 %d", code)
	}
	var v1Row T43DataMetricVersion
	h.DB.First(&v1Row, v1ID)
	if v1Row.FormulaSql != "SELECT SUM(inflow) FROM dws_ops_day" {
		t.Fatalf("已锁定版本 SQL 被篡改: %s", v1Row.FormulaSql)
	}

	// 5. 从 v1.0 派生草稿 v1.1 并锁定，验证 v1.0 自动变为 deprecated 且不可编辑
	code, forkRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/metric-versions/"+strconv.Itoa(v1ID)+"/fork", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("派生草稿失败 (%d): %v", code, forkRes)
	}
	v2 := forkRes["data"].(map[string]any)
	v2ID := int(v2["id"].(float64))
	if v2["status"].(string) != "draft" || v2["versionTag"].(string) != "v1.1" {
		t.Fatalf("派生草稿状态或版本号异常: %+v", v2)
	}

	code, lock2Res := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/metric-versions/"+strconv.Itoa(v2ID)+"/lock", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("锁定 v1.1 失败 (%d): %v", code, lock2Res)
	}
	h.DB.First(&v1Row, v1ID)
	if v1Row.Status != "deprecated" {
		t.Fatalf("锁定新版本后旧版本应自动变为 deprecated，实际 %s", v1Row.Status)
	}
	code, _ = t43DataDoJSON(t, r, http.MethodPut, "/api/biz/t43-data/metric-versions/"+strconv.Itoa(v1ID), map[string]any{
		"caliberDesc": "尝试修改已废止版本",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("修改已废止版本期望 HTTP 400，实际 %d", code)
	}
	h.DB.Where("metric_code = ?", "inflow_total").First(&job)
	if job.Version != "v1.1" {
		t.Fatalf("dp_metric_jobs 应同步升级为 v1.1，实际 %s", job.Version)
	}
}

func TestT43DataQualityRunLockAndOverrideGate(t *testing.T) {
	h, r := t43DataTestEnv(t)
	curMonth := bizNow().Format("2006-01")
	day := curMonth + "-10"

	// 1. 无评分且无 issue 时，巡检应清晰标记待评估并建立锁定
	code, emptyRunRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/quality/run", map[string]any{
		"plantId": 1,
		"month":   curMonth,
	})
	if code != http.StatusOK {
		t.Fatalf("空质量库巡检期望 200，实际 %d: %v", code, emptyRunRes)
	}
	emptyData := emptyRunRes["data"].(map[string]any)
	if emptyData["evalStatus"].(string) != "pending" {
		t.Fatalf("无分且无 issue 应标记 pending，实际 %v", emptyData["evalStatus"])
	}
	emptyRun := emptyData["run"].(map[string]any)
	if !strings.Contains(emptyRun["summary"].(string), "待评估") {
		t.Fatalf("summary 应清晰包含待评估说明: %v", emptyRun["summary"])
	}

	// 2. 注入质量评分（均分 86.0）与 1 条严重问题（level=1，扣 8 分 -> 78.0 < 85.0）
	h.DB.Create(&DpScore{PlantID: 1, Day: day, Dimension: "完整性", Score: 86.0})
	h.DB.Create(&DpScore{PlantID: 1, Day: day, Dimension: "准确性", Score: 86.0})
	sevIssue := DpIssue{
		PlantID: 1, RuleID: 1, Code: "DQ-T43-01", Title: "进水COD点位断报",
		Dimension: "完整性", Asset: "ods_scada_point_rt", Level: 1, Count: 25, Status: "open", FoundAt: time.Now(),
	}
	if err := h.DB.Create(&sevIssue).Error; err != nil {
		t.Fatal(err)
	}

	code, runRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/quality/run", map[string]any{
		"plantId":        1,
		"month":          curMonth,
		"thresholdScore": 85.0,
	})
	if code != http.StatusOK {
		t.Fatalf("质量巡检失败 (%d): %v", code, runRes)
	}
	runData := runRes["data"].(map[string]any)
	runObj := runData["run"].(map[string]any)
	lockObj := runData["lock"].(map[string]any)
	lockID := int(lockObj["id"].(float64))

	if math.Abs(runObj["compositeScore"].(float64)-78.0) > 1e-6 {
		t.Fatalf("综合得分期望 78.0 (86-8)，实际 %v", runObj["compositeScore"])
	}
	if runObj["gateResult"].(string) != "blocked" || lockObj["status"].(string) != "locked" {
		t.Fatalf("不达标时应阻塞并建立锁: run=%v lock=%v", runObj, lockObj)
	}

	// 3. 验证跨模块联锁函数 t43DataMonthlyUnlockBlock
	blockMsg := h.t43DataMonthlyUnlockBlock(1, curMonth)
	if blockMsg == "" || !strings.Contains(blockMsg, "78.0") || !strings.Contains(blockMsg, "1") {
		t.Fatalf("联锁阻塞提示应包含得分与未闭环严重问题数，实际: %q", blockMsg)
	}

	// 4. 不达标且无特批文号/说明直接解锁 -> 必须返回 HTTP 400
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/locks/"+strconv.Itoa(lockID)+"/unlock", map[string]any{
		"approvalDocNo":  "JT-2026-01",
		"overrideReason": "", // 缺少特批说明
	})
	if code != http.StatusBadRequest {
		t.Fatalf("不达标且缺少完整特批信息解锁期望 HTTP 400，实际 %d", code)
	}
	if h.t43DataMonthlyUnlockBlock(1, curMonth) == "" {
		t.Fatalf("拒绝解锁后锁应继续生效")
	}

	// 5. 填写完整集团特批文号与特批说明 -> 放行解锁，且联锁提示清空
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/locks/"+strconv.Itoa(lockID)+"/unlock", map[string]any{
		"approvalDocNo":  "JT-TP-2026-088",
		"overrideReason": "省厅环保平台临时维护导致断报，经集团质控会特批放行月报",
	})
	if code != http.StatusOK {
		t.Fatalf("特批放行解锁期望 200，实际 %d", code)
	}
	if msg := h.t43DataMonthlyUnlockBlock(1, curMonth); msg != "" {
		t.Fatalf("特批解锁后联锁应放行，实际返回: %q", msg)
	}

	// 6. 重新巡检恢复锁定后，闭环严重问题再正常解锁（无需特批）
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/quality/run", map[string]any{
		"plantId": 1, "month": curMonth, "thresholdScore": 85.0,
	})
	if code != http.StatusOK {
		t.Fatalf("重新巡检失败: %d", code)
	}
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/issues/"+strconv.Itoa(int(sevIssue.ID))+"/resolve", map[string]any{
		"status": "closed",
	})
	if code != http.StatusOK {
		t.Fatalf("闭环问题失败: %d", code)
	}
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/locks/"+strconv.Itoa(lockID)+"/unlock", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("问题全部闭环且分数达标(86.0>=85.0)后应可直接解锁，实际 %d", code)
	}
}

func TestT43DataIssueToWoIdempotent(t *testing.T) {
	h, r := t43DataTestEnv(t)

	openIss := DpIssue{
		PlantID: 1, RuleID: 1, Code: "DQ-WO-01", Title: "在线仪表零值卡死",
		Dimension: "准确性", Asset: "ods_iot_msg", Level: 1, Count: 42, Status: "open", FoundAt: time.Now(),
	}
	closedIss := DpIssue{
		PlantID: 1, RuleID: 2, Code: "DQ-WO-02", Title: "已处理历史问题",
		Dimension: "完整性", Asset: "ods_lims_sample", Level: 2, Count: 5, Status: "closed", FoundAt: time.Now(),
	}
	h.DB.Create(&openIss)
	h.DB.Create(&closedIss)

	// 1. 首次派单成功
	code, woRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/issues/"+strconv.Itoa(int(openIss.ID))+"/to-wo", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("首次派发整改工单期望 200，实际 %d: %v", code, woRes)
	}
	woData := woRes["data"].(map[string]any)
	woObj := woData["workOrder"].(map[string]any)
	if woObj["type"].(string) != "维修" || int(woObj["priority"].(float64)) != 1 {
		t.Fatalf("生成工单类型或优先级异常: %+v", woObj)
	}

	// 2. 重复派单返回 HTTP 400
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/issues/"+strconv.Itoa(int(openIss.ID))+"/to-wo", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同一质量问题重复派单期望 HTTP 400，实际 %d", code)
	}

	// 3. 已闭环问题派单返回 HTTP 400
	code, _ = t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/issues/"+strconv.Itoa(int(closedIss.ID))+"/to-wo", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("已闭环质量问题派单期望 HTTP 400，实际 %d", code)
	}

	// 4. 确认写操作均落入 biz_audit_logs
	var auditCnt int64
	h.DB.Model(&BizAuditLog{}).Count(&auditCnt)
	if auditCnt == 0 {
		t.Fatalf("写操作应通过 bizAudit 记录审计日志")
	}
}

func TestT43DataDemoPolishEmptyGuardAndIdempotency(t *testing.T) {
	dsn := "file:t43data_polish?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)

	// 1. 无 plants 表时：空库守卫直接返回 nil 且不建表
	if err := PolishT43DataGovDemoData(db); err != nil {
		t.Fatalf("无 plants 表时应返回 nil: %v", err)
	}
	if db.Migrator().HasTable(&T43DataMetricVersion{}) || db.Migrator().HasTable(&T43DataQualityLock{}) {
		t.Fatalf("空库守卫触发时不应对新表执行 AutoMigrate")
	}

	// 2. 有 plants 表但 count == 0：仍不建表
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishT43DataGovDemoData(db); err != nil {
		t.Fatalf("plants 为空时应返回 nil: %v", err)
	}
	if db.Migrator().HasTable(&T43DataQualityRun{}) {
		t.Fatalf("plants count=0 时不应建表")
	}

	// 3. 写入厂站后两次执行 PolishT43DataGovDemoData，验证写入数量与绝对幂等
	db.Create(&model.Plant{Base: model.Base{ID: 1}, OrgID: 2, Name: "姑苏水厂", ShortName: "姑苏厂"})
	db.Create(&model.Plant{Base: model.Base{ID: 2}, OrgID: 3, Name: "吴中水厂", ShortName: "吴中厂"})

	if err := PolishT43DataGovDemoData(db); err != nil {
		t.Fatalf("首次校准失败: %v", err)
	}
	if err := PolishT43DataGovDemoData(db); err != nil {
		t.Fatalf("二次校准失败: %v", err)
	}

	var vCnt, rCnt, lCnt, iCnt, lockedCnt, unlockedCnt int64
	db.Model(&T43DataMetricVersion{}).Count(&vCnt)
	db.Model(&T43DataQualityRun{}).Count(&rCnt)
	db.Model(&T43DataQualityLock{}).Count(&lCnt)
	db.Model(&T43DataQualityLock{}).Where("status = ?", "locked").Count(&lockedCnt)
	db.Model(&T43DataQualityLock{}).Where("status = ?", "unlocked").Count(&unlockedCnt)
	db.Model(&T43DataLineageImpact{}).Count(&iCnt)

	if vCnt != 4 || rCnt != 2 || lCnt != 2 || lockedCnt != 1 || unlockedCnt != 1 || iCnt != 2 {
		t.Fatalf("演示校准数量异常: versions=%d runs=%d locks=%d(locked=%d,unlocked=%d) impacts=%d",
			vCnt, rCnt, lCnt, lockedCnt, unlockedCnt, iCnt)
	}
}

func TestT43DataLockBlocksMonthlyReportApprove(t *testing.T) {
	h, _ := t43DataTestEnv(t)
	if err := h.DB.AutoMigrate(&BizLabRecord{}, &BizDailyReport{}, &BizInspection{}, &BizInspectItem{}, &T29b4MonthlyReport{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{
			UserID:   10,
			Role:     "plant_mgr",
			Org:      model.Org{Base: model.Base{ID: 2}, Path: "/1/2/", Code: "P1", Name: "城南净水厂", Type: "plant"},
			RootPath: "/1/2/",
			PlantIDs: []uint{1},
		})
		c.Next()
	})
	h.registerT43DataGov(api)
	h.t29b4Register(api)

	curMonth := bizNow().Format("2006-01")
	mr := T29b4MonthlyReport{
		PlantID: 1,
		Month:   curMonth,
		Status:  "submitted",
	}
	if err := h.DB.Create(&mr).Error; err != nil {
		t.Fatal(err)
	}
	lk := T43DataQualityLock{
		PlantID:         1,
		Month:           curMonth,
		CompositeScore:  76.5,
		ThresholdScore:  85.0,
		OpenSevereCount: 2,
		Status:          "locked",
		LockReason:      "存在未闭环严重数据质量问题",
	}
	if err := h.DB.Create(&lk).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 存在生效质量锁时，审核通过月报必须返回 HTTP 400 拦截
	code, res := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/report/ops/monthly/"+strconv.Itoa(int(mr.ID))+"/approve", map[string]any{
		"pass":    true,
		"opinion": "尝试直接审核通过",
	})
	if code != http.StatusBadRequest || !strings.Contains(res["msg"].(string), "月报审核已被数据质量反向锁定") {
		t.Fatalf("期望数据质量反向锁定返回 400，实际 %d: %v", code, res)
	}

	// 2. 提交集团特批解锁后，再次审核通过月报成功放行并变为 approved
	code, uRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/t43-data/locks/"+strconv.Itoa(int(lk.ID))+"/unlock", map[string]any{
		"approvalDocNo":  "JT-TP-2026-T43",
		"overrideReason": "临时传感维护已记录在案，集团质量委员会特批解锁月报",
	})
	if code != http.StatusOK {
		t.Fatalf("特批解锁月报锁期望 200，实际 %d: %v", code, uRes)
	}

	code, okRes := t43DataDoJSON(t, r, http.MethodPost, "/api/biz/report/ops/monthly/"+strconv.Itoa(int(mr.ID))+"/approve", map[string]any{
		"pass":    true,
		"opinion": "特批解锁后审核通过",
	})
	if code != http.StatusOK {
		t.Fatalf("解锁后审核月报期望 200，实际 %d: %v", code, okRes)
	}
	var saved T29b4MonthlyReport
	h.DB.First(&saved, mr.ID)
	if saved.Status != "approved" {
		t.Fatalf("解锁后月报应变为 approved，实际 %s", saved.Status)
	}
}
