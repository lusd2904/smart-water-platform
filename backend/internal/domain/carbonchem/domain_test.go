package carbonchem

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:carbonchem_%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.User{}); err != nil {
		t.Fatalf("迁移基础表失败: %v", err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("迁移领域表失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		sqlDB.SetMaxOpenConns(4)
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func seedBase(t *testing.T, db *gorm.DB) (p1, p2 model.Plant, u1, u2, u3 model.User) {
	t.Helper()
	org1 := model.Org{Path: "/1/11/", Code: "ORG-CC-1", Name: "城东污水厂", Type: "plant"}
	org2 := model.Org{Path: "/1/12/", Code: "ORG-CC-2", Name: "城西污水厂", Type: "plant"}
	if err := db.Create(&org1).Error; err != nil {
		t.Fatalf("创建组织1失败: %v", err)
	}
	if err := db.Create(&org2).Error; err != nil {
		t.Fatalf("创建组织2失败: %v", err)
	}
	p1 = model.Plant{OrgID: org1.ID, BizType: "wwtp", Name: "城东污水处理厂", ShortName: "城东污水厂"}
	p2 = model.Plant{OrgID: org2.ID, BizType: "wwtp", Name: "城西污水处理厂", ShortName: "城西污水厂"}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatalf("创建厂站1失败: %v", err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatalf("创建厂站2失败: %v", err)
	}
	u1 = model.User{Username: "alice", Name: "Alice", OrgID: org1.ID}
	u2 = model.User{Username: "bob", Name: "Bob", OrgID: org1.ID}
	u3 = model.User{Username: "alice_dup", Name: " alice ", OrgID: org1.ID}
	for _, u := range []*model.User{&u1, &u2, &u3} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	return
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	g := r.Group("/api/biz/t77-carbon-chem")
	Register(g, db)
	return r
}

type apiResp struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func doReq(t *testing.T, r *gin.Engine, method, path string, body any) (int, apiResp) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("序列化请求失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var out apiResp
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// 1. 并发投加防超扣库存
func TestConcurrentDosagePreventOverdraw(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, _, _ := seedBase(t, db)

	now := time.Now()
	batch := ChemBatch{
		PlantID:         p1.ID,
		BatchNo:         "CC-CONC-001",
		ChemType:        ChemTypeSodiumAcetate,
		MinPurityPct:    25,
		ActualPurityPct: 26,
		StockTon:        1.0, // 仅 1.0 吨 = 1000kg
		Inspector:       u1.Name,
		InspectorUserID: u1.ID,
		TestedAt:        &now,
	}
	if err := createBatch(db, &batch); err != nil {
		t.Fatalf("创建批次失败: %v", err)
	}

	const workers = 10
	var okCount int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			ts := time.Now()
			d := ChemDosage{
				PlantID:        p1.ID,
				BatchID:        batch.ID,
				DosageNo:       fmt.Sprintf("DS-CONC-%02d", i),
				PeriodMonth:    "2026-11",
				InflowM3:       4000,
				TargetDoseMgL:  50,
				ActualKg:       200, // 0.2 吨，最多允许成功 5 次
				DosedAt:        &ts,
				Operator:       u1.Name,
				OperatorUserID: u1.ID,
			}
			if err := createDosage(db, &d); err == nil {
				atomic.AddInt32(&okCount, 1)
			}
		}()
	}
	wg.Wait()

	if okCount != 5 {
		t.Fatalf("期望并发投加恰好成功 5 次，实际成功 %d 次", okCount)
	}
	var fresh ChemBatch
	if err := db.First(&fresh, batch.ID).Error; err != nil {
		t.Fatalf("查询批次失败: %v", err)
	}
	if fresh.StockTon != 0 {
		t.Fatalf("期望剩余库存精确归 0，实际 %.4f", fresh.StockTon)
	}
	if fresh.Status != StatusBatchDepleted {
		t.Fatalf("期望库存归 0 后批次状态为耗尽，实际 %s", fresh.Status)
	}
}

// 2. 拒收锁批禁投加
func TestRejectedBatchCannotDose(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, _, _ := seedBase(t, db)
	r := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	code, res := doReq(t, r, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId":         p1.ID,
		"batchNo":         "CC-REJ-001",
		"chemType":        ChemTypeGlucose,
		"minPurityPct":    60,
		"actualPurityPct": 54.5,
		"stockTon":        10,
	})
	if code != http.StatusOK || res.Code != 0 {
		t.Fatalf("创建不合格批次应落库拒收锁批，实际 status=%d resp=%+v", code, res)
	}
	var batch ChemBatch
	if err := json.Unmarshal(res.Data, &batch); err != nil {
		t.Fatalf("解析批次失败: %v", err)
	}
	if batch.Status != StatusBatchRejected {
		t.Fatalf("期望实测纯度低于标准自动置为拒收锁批，实际 %s", batch.Status)
	}

	code, _ = doReq(t, r, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId":       p1.ID,
		"batchId":       batch.ID,
		"dosageNo":      "DS-REJ-001",
		"periodMonth":   "2026-11",
		"inflowM3":      10000,
		"targetDoseMgL": 50,
		"actualKg":      500,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("拒收锁批批次投加应返回 400，实际 %d", code)
	}
}

// 3 & 4 & 5. 未复核超耗禁锁月报、异人双签（含 UserID 与 trim+EqualFold 兜底）、锁定月报禁补投加
func TestOverAlertReviewAndAuditLockWorkflow(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3 := seedBase(t, db)

	rUser1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rUser2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "manager", PlantIDs: []uint{p1.ID}})
	rUser3SameName := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "manager", PlantIDs: []uint{p1.ID}})

	// 先创建合格批次
	code, res := doReq(t, rUser1, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId":         p1.ID,
		"batchNo":         "CC-OK-001",
		"chemType":        ChemTypeSodiumAcetate,
		"minPurityPct":    25,
		"actualPurityPct": 26.5,
		"stockTon":        5.0,
	})
	if code != http.StatusOK {
		t.Fatalf("创建合格批次失败: %d %+v", code, res)
	}
	var batch ChemBatch
	_ = json.Unmarshal(res.Data, &batch)

	// 投加超耗：进水 10000m3，实际 600kg => 60 mg/L，目标 50 mg/L => 偏差 +20% (>15%)
	code, res = doReq(t, rUser1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId":       p1.ID,
		"batchId":       batch.ID,
		"dosageNo":      "DS-OVER-001",
		"periodMonth":   "2026-10",
		"inflowM3":      10000,
		"targetDoseMgL": 50,
		"actualKg":      600,
	})
	if code != http.StatusOK {
		t.Fatalf("超耗投加登记失败: %d %+v", code, res)
	}
	var dosage ChemDosage
	_ = json.Unmarshal(res.Data, &dosage)
	if dosage.ActualDoseMgL != 60 || dosage.DeviationPct != 20 || !dosage.OverAlert || dosage.Status != StatusDosagePendingReview {
		t.Fatalf("超耗计算异常: %+v", dosage)
	}

	// 生成月报（由 u1 发起）
	code, res = doReq(t, rUser1, http.MethodPost, "/api/biz/t77-carbon-chem/audits", map[string]any{
		"plantId":     p1.ID,
		"periodMonth": "2026-10",
	})
	if code != http.StatusOK {
		t.Fatalf("生成月度考核失败: %d %+v", code, res)
	}
	var audit ChemMonthAudit
	_ = json.Unmarshal(res.Data, &audit)
	if audit.OpenAlertCount != 1 {
		t.Fatalf("期望未复核超耗数为 1，实际 %d", audit.OpenAlertCount)
	}

	// 未复核超耗期间，即使异人 u2 尝试锁定月报也必须拒绝
	code, _ = doReq(t, rUser2, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/audits/%d/lock", audit.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("当月仍有未复核超耗告警时应禁止锁定月报，实际 %d", code)
	}

	// 异人复核校验：本人 (同 UserID) 拒绝
	code, _ = doReq(t, rUser1, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/dosages/%d/review", dosage.ID), map[string]any{
		"reviewNote": "自审测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("同 UserID 本人复核超耗应返回 400，实际 %d", code)
	}

	// 异人复核校验：不同 UserID 但姓名 trim+EqualFold 相同 (" alice " vs "Alice") 仍须拦截
	code, _ = doReq(t, rUser3SameName, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/dosages/%d/review", dosage.ID), map[string]any{
		"reviewNote": "同名兜底测试",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("不同 UserID 但 trim+EqualFold 同名复核应返回 400，实际 %d", code)
	}

	// 异人 u2 复核归因通过
	code, res = doReq(t, rUser2, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/dosages/%d/review", dosage.ID), map[string]any{
		"reviewNote": "进水碳氮比偏低，工艺核定临时补碳",
	})
	if code != http.StatusOK {
		t.Fatalf("异人复核归因应成功，实际 %d %+v", code, res)
	}
	var reviewed ChemDosage
	_ = json.Unmarshal(res.Data, &reviewed)
	if reviewed.Status != StatusDosageReviewed || reviewed.ReviewerUserID != u2.ID {
		t.Fatalf("复核后状态或复核人异常: %+v", reviewed)
	}

	// 月报锁定异人双签：创建人 u1 与同名 u3 均应拒绝
	code, _ = doReq(t, rUser1, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/audits/%d/lock", audit.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("创建人本人锁定月报应返回 400，实际 %d", code)
	}
	code, _ = doReq(t, rUser3SameName, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/audits/%d/lock", audit.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("同名兜底锁定月报应返回 400，实际 %d", code)
	}

	// 异人 u2 锁定月报成功
	code, res = doReq(t, rUser2, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/audits/%d/lock", audit.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("异人锁定月报应成功，实际 %d %+v", code, res)
	}
	var locked ChemMonthAudit
	_ = json.Unmarshal(res.Data, &locked)
	if locked.Status != StatusAuditLocked || locked.LockedAt == nil || locked.ApproverUserID != u2.ID {
		t.Fatalf("锁定月报结果异常: %+v", locked)
	}

	// 锁定月报后，严禁向该月补录投加，且批次库存不得减少
	var beforeBatch ChemBatch
	_ = db.First(&beforeBatch, batch.ID).Error
	code, _ = doReq(t, rUser1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId":       p1.ID,
		"batchId":       batch.ID,
		"dosageNo":      "DS-AFTER-LOCK",
		"periodMonth":   "2026-10",
		"inflowM3":      10000,
		"targetDoseMgL": 50,
		"actualKg":      500,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("锁定月报后补录投加应返回 400，实际 %d", code)
	}
	var afterBatch ChemBatch
	_ = db.First(&afterBatch, batch.ID).Error
	if afterBatch.StockTon != beforeBatch.StockTon {
		t.Fatalf("被拦截投加不得扣减库存: before=%.4f after=%.4f", beforeBatch.StockTon, afterBatch.StockTon)
	}
}

// 6. 伪造未来时间戳拦截与 DTO 防伪造输入
func TestRejectFutureTimestampsAndForgedDTOFields(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, _ := seedBase(t, db)
	future := time.Now().Add(10 * time.Minute)

	// Engine 层直接校验未来时间
	err := createBatch(db, &ChemBatch{
		PlantID:         p1.ID,
		BatchNo:         "CC-FUT-001",
		ChemType:        ChemTypePAC,
		MinPurityPct:    10,
		ActualPurityPct: 11,
		StockTon:        3,
		Inspector:       u1.Name,
		InspectorUserID: u1.ID,
		TestedAt:        &future,
	})
	if err == nil {
		t.Fatalf("engine 应拦截未来化验时间")
	}

	now := time.Now()
	validBatch := ChemBatch{
		PlantID:         p1.ID,
		BatchNo:         "CC-DTO-001",
		ChemType:        ChemTypePAC,
		MinPurityPct:    10,
		ActualPurityPct: 11,
		StockTon:        10,
		Inspector:       u1.Name,
		InspectorUserID: u1.ID,
		TestedAt:        &now,
	}
	if err := createBatch(db, &validBatch); err != nil {
		t.Fatalf("创建有效批次失败: %v", err)
	}

	err = createDosage(db, &ChemDosage{
		PlantID:        p1.ID,
		BatchID:        validBatch.ID,
		DosageNo:       "DS-FUT-001",
		PeriodMonth:    "2026-11",
		InflowM3:       10000,
		TargetDoseMgL:  30,
		ActualKg:       300,
		DosedAt:        &future,
		Operator:       u1.Name,
		OperatorUserID: u1.ID,
	})
	if err == nil {
		t.Fatalf("engine 应拦截未来投加时间")
	}

	audit, err := createOrRefreshAudit(db, p1.ID, "2026-09", u1.Name, u1.ID)
	if err != nil {
		t.Fatalf("创建月报失败: %v", err)
	}
	if _, err := lockAudit(db, audit.ID, []uint{p1.ID}, u2.Name, u2.ID, future); err == nil {
		t.Fatalf("engine 应拦截未来定稿时间")
	}

	// HTTP 层注入伪造字段与未来时间：服务端必须全部忽略并按真实规则计算
	r := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	code, res := doReq(t, r, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"id":              9999,
		"plantId":         p1.ID,
		"batchNo":         "CC-FORGE-001",
		"chemType":        ChemTypePFS,
		"minPurityPct":    18,
		"actualPurityPct": 12,
		"stockTon":        5,
		"status":          StatusBatchQualified,
		"inspector":       "伪造化验员",
		"testedAt":        "2099-01-01T00:00:00Z",
	})
	if code != http.StatusOK {
		t.Fatalf("批次创建失败: %d %+v", code, res)
	}
	var forgedBatch ChemBatch
	_ = json.Unmarshal(res.Data, &forgedBatch)
	if forgedBatch.ID == 9999 || forgedBatch.Status != StatusBatchRejected || forgedBatch.Inspector != u1.Name || forgedBatch.TestedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("HTTP 未屏蔽伪造批次字段: %+v", forgedBatch)
	}

	code, res = doReq(t, r, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"id":            8888,
		"plantId":       p1.ID,
		"batchId":       validBatch.ID,
		"dosageNo":      "DS-FORGE-001",
		"periodMonth":   "2026-11",
		"inflowM3":      10000,
		"targetDoseMgL": 30,
		"actualKg":      400, // 实际 40 mg/L，偏差 +33.33%，必须触发超耗
		"actualDoseMgL": 10,
		"deviationPct":  0,
		"overAlert":     false,
		"status":        StatusDosageNormal,
		"approver":      "伪造审批人",
		"dosedAt":       "2099-01-01T00:00:00Z",
	})
	if code != http.StatusOK {
		t.Fatalf("投加创建失败: %d %+v", code, res)
	}
	var forgedDosage ChemDosage
	_ = json.Unmarshal(res.Data, &forgedDosage)
	if forgedDosage.ID == 8888 || !forgedDosage.OverAlert || forgedDosage.Status != StatusDosagePendingReview || forgedDosage.ActualDoseMgL != 40 || forgedDosage.DosedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("HTTP 未屏蔽伪造投加字段: %+v", forgedDosage)
	}
}

// 7. 空范围越权拦截与跨厂站隔离
func TestEmptyScopeAndCrossPlantIsolation(t *testing.T) {
	db := openTestDB(t)
	p1, p2, u1, u2, _ := seedBase(t, db)

	rEmpty := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{}})
	rP1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rP2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p2.ID}})

	// 非 admin 空范围所有接口必须返回 403
	for _, path := range []string{"/batches", "/dosages", "/benchmarks", "/audits"} {
		code, _ := doReq(t, rEmpty, http.MethodGet, "/api/biz/t77-carbon-chem"+path, nil)
		if code != http.StatusForbidden {
			t.Fatalf("空范围 GET %s 应返回 403，实际 %d", path, code)
		}
	}
	code, _ := doReq(t, rEmpty, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId": p1.ID, "batchNo": "CC-EMPTY-1", "chemType": ChemTypePAC, "minPurityPct": 10, "actualPurityPct": 11, "stockTon": 2,
	})
	if code != http.StatusForbidden {
		t.Fatalf("空范围 POST /batches 应返回 403，实际 %d", code)
	}

	// 在 Plant 2 创建合格批次
	code, res := doReq(t, rP2, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId": p2.ID, "batchNo": "CC-P2-001", "chemType": ChemTypePAC, "minPurityPct": 10, "actualPurityPct": 11, "stockTon": 5,
	})
	if code != http.StatusOK {
		t.Fatalf("Plant 2 创建批次失败: %d %+v", code, res)
	}
	var p2Batch ChemBatch
	_ = json.Unmarshal(res.Data, &p2Batch)

	// Plant 1 用户越权查 Plant 2 必须 403
	code, _ = doReq(t, rP1, http.MethodGet, fmt.Sprintf("/api/biz/t77-carbon-chem/batches?plantId=%d", p2.ID), nil)
	if code != http.StatusForbidden {
		t.Fatalf("跨厂站查询应返回 403，实际 %d", code)
	}

	// Plant 1 用户尝试在 Plant 1 投加单中借用 Plant 2 的 BatchID 必须被拦截
	code, _ = doReq(t, rP1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId":       p1.ID,
		"batchId":       p2Batch.ID,
		"dosageNo":      "DS-CROSS-001",
		"periodMonth":   "2026-11",
		"inflowM3":      10000,
		"targetDoseMgL": 30,
		"actualKg":      300,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨厂站借用 BatchID 投加应返回 400，实际 %d", code)
	}
}

// 8. 演示数据幂等性
func TestPolishDemoDataIdempotent(t *testing.T) {
	db := openTestDB(t)
	_, _, _, _, _ = seedBase(t, db)

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("首次灌入演示数据失败: %v", err)
	}
	counts1 := countAllTables(t, db)
	for i, c := range counts1 {
		if c == 0 {
			t.Fatalf("首次灌入后第 %d 张演示表为空", i)
		}
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("二次灌入演示数据失败: %v", err)
	}
	counts2 := countAllTables(t, db)
	if counts1 != counts2 {
		t.Fatalf("演示数据不幂等: first=%v second=%v", counts1, counts2)
	}
}

// 9. 单耗基准配置与投加联动 + 并发投加与锁定月报协调一致性
func TestBenchmarkAndConcurrentLockCoordination(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, _ := seedBase(t, db)
	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	// 创建与更新单耗基准
	code, res := doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/benchmarks", map[string]any{
		"plantId":    p1.ID,
		"chemType":   ChemTypeSodiumAcetate,
		"stdDoseMgL": 40,
		"maxOverPct": 15,
		"status":     StatusBenchmarkActive,
	})
	if code != http.StatusOK || res.Code != 0 {
		t.Fatalf("创建基准失败: %d %+v", code, res)
	}
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/benchmarks", map[string]any{
		"plantId":    p1.ID,
		"chemType":   ChemTypeSodiumAcetate,
		"stdDoseMgL": 50,
		"maxOverPct": 15,
		"status":     StatusBenchmarkActive,
	})
	if code != http.StatusOK || res.Code != 0 {
		t.Fatalf("更新基准失败: %d %+v", code, res)
	}

	// 创建合格批次并验证 targetDoseMgL=0 自动匹配基准 50 mg/L
	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId":         p1.ID,
		"batchNo":         "CC-BM-001",
		"chemType":        ChemTypeSodiumAcetate,
		"minPurityPct":    25,
		"actualPurityPct": 27,
		"stockTon":        10,
	})
	if code != http.StatusOK {
		t.Fatalf("创建批次失败: %d", code)
	}
	var batch ChemBatch
	_ = json.Unmarshal(res.Data, &batch)

	code, res = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId":       p1.ID,
		"batchId":       batch.ID,
		"dosageNo":      "DS-BM-001",
		"periodMonth":   "2026-08",
		"inflowM3":      10000,
		"targetDoseMgL": 0,
		"actualKg":      520, // 52 mg/L vs 基准 50 => +4% 正常
	})
	if code != http.StatusOK {
		t.Fatalf("自动匹配基准投加失败: %d %+v", code, res)
	}
	var dosage ChemDosage
	_ = json.Unmarshal(res.Data, &dosage)
	if dosage.TargetDoseMgL != 50 || dosage.OverAlert || dosage.Status != StatusDosageNormal {
		t.Fatalf("未正确联动基准单耗: %+v", dosage)
	}

	// 并发测试：同时发起“超耗投加”与“异人锁定月报”，必须满足强一致性不变式：
	// 若月报锁定成功，则绝不允许当月残留超耗待复核记录！
	audit, err := createOrRefreshAudit(db, p1.ID, "2026-08", u1.Name, u1.ID)
	if err != nil {
		t.Fatalf("创建月报草稿失败: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	var lockErr, doseErr error
	go func() {
		defer wg.Done()
		ts := time.Now()
		d := ChemDosage{
			PlantID:        p1.ID,
			BatchID:        batch.ID,
			DosageNo:       "DS-RACE-OVER",
			PeriodMonth:    "2026-08",
			InflowM3:       10000,
			TargetDoseMgL:  50,
			ActualKg:       700, // 70 mg/L => +40% 超耗待复核
			DosedAt:        &ts,
			Operator:       u1.Name,
			OperatorUserID: u1.ID,
		}
		doseErr = createDosage(db, &d)
	}()
	go func() {
		defer wg.Done()
		_, lockErr = lockAudit(db, audit.ID, []uint{p1.ID}, u2.Name, u2.ID, time.Now())
	}()
	wg.Wait()

	if lockErr == nil && doseErr == nil {
		t.Fatalf("并发超耗投加与锁定月报不得同时成功")
	}
	var finalAudit ChemMonthAudit
	_ = db.First(&finalAudit, audit.ID).Error
	var openCnt int64
	db.Model(&ChemDosage{}).Where("plant_id = ? AND period_month = ? AND status = ?", p1.ID, "2026-08", StatusDosagePendingReview).Count(&openCnt)
	if finalAudit.Status == StatusAuditLocked && openCnt > 0 {
		t.Fatalf("一致性被破坏：月报已锁定但仍存在 %d 条未复核超耗记录", openCnt)
	}
}

func countAllTables(t *testing.T, db *gorm.DB) [4]int64 {
	t.Helper()
	var c [4]int64
	db.Model(&ChemBatch{}).Count(&c[0])
	db.Model(&ChemDosage{}).Count(&c[1])
	db.Model(&ChemBenchmark{}).Count(&c[2])
	db.Model(&ChemMonthAudit{}).Count(&c[3])
	return c
}

// 10. T77 红队整改回归：0.001 除零拦截、超基准极大目标拦截、刷新月报不覆写创建人、409 冲突与空列表 []
func TestT77AuditRegressions(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, _ := seedBase(t, db)
	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	r2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "manager", PlantIDs: []uint{p1.ID}})

	// 空列表必须返回 JSON 数组 [] 而非 null
	for _, path := range []string{"/batches", "/dosages", "/benchmarks", "/audits"} {
		req := httptest.NewRequest(http.MethodGet, "/api/biz/t77-carbon-chem"+path, nil)
		rec := httptest.NewRecorder()
		r1.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s 失败: %d %s", path, rec.Code, rec.Body.String())
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(`"list":[]`)) {
			t.Fatalf("GET %s 空结果期望 list:[], 实际 %s", path, rec.Body.String())
		}
	}

	// 创建合格批次，重复批次号返回 409
	code, res := doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId": p1.ID, "batchNo": "CC-T77-001", "chemType": ChemTypeSodiumAcetate,
		"minPurityPct": 25, "actualPurityPct": 26.5, "stockTon": 10,
	})
	if code != http.StatusOK {
		t.Fatalf("创建批次失败: %d %+v", code, res)
	}
	var batch ChemBatch
	_ = json.Unmarshal(res.Data, &batch)

	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/batches", map[string]any{
		"plantId": p1.ID, "batchNo": "CC-T77-001", "chemType": ChemTypeSodiumAcetate,
		"minPurityPct": 25, "actualPurityPct": 26.5, "stockTon": 10,
	})
	if code != http.StatusConflict {
		t.Fatalf("重复批次号应返回 409，实际 %d", code)
	}

	// 0.001 舍入为 0 的除零场景必须拦截返回 400（无论 targetDoseMgL / inflowM3 / actualKg）
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"targetDoseMgL=0.001", map[string]any{"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-Z1", "periodMonth": "2026-12", "inflowM3": 10000, "targetDoseMgL": 0.001, "actualKg": 500}},
		{"inflowM3=0.001", map[string]any{"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-Z2", "periodMonth": "2026-12", "inflowM3": 0.001, "targetDoseMgL": 50, "actualKg": 500}},
		{"actualKg=0.001", map[string]any{"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-Z3", "periodMonth": "2026-12", "inflowM3": 10000, "targetDoseMgL": 50, "actualKg": 0.001}},
	} {
		code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", tc.body)
		if code != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，实际 %d", tc.name, code)
		}
	}

	// 配置生效基准 50 mg/L 后，传入极大目标单耗（如 9999）必须拦截，防止规避超耗告警；即使有生效基准，0.001 也不得落入自动填基准分支
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/benchmarks", map[string]any{
		"plantId": p1.ID, "chemType": ChemTypeSodiumAcetate, "stdDoseMgL": 50, "maxOverPct": 15, "status": StatusBenchmarkActive,
	})
	if code != http.StatusOK {
		t.Fatalf("创建生效基准失败: %d", code)
	}
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-HUGE-T", "periodMonth": "2026-12",
		"inflowM3": 10000, "targetDoseMgL": 9999, "actualKg": 900,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("超生效基准目标单耗应返回 400，实际 %d", code)
	}
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-TINY-BM", "periodMonth": "2026-12",
		"inflowM3": 10000, "targetDoseMgL": 0.001, "actualKg": 500,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("生效基准下 targetDoseMgL=0.001 仍应返回 400，实际 %d", code)
	}

	// 正常投加触发月报占位行（创建人为 u1）
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-OK-REF", "periodMonth": "2026-12",
		"inflowM3": 10000, "targetDoseMgL": 50, "actualKg": 500,
	})
	if code != http.StatusOK {
		t.Fatalf("正常投加失败: %d", code)
	}
	// 重复投加单号返回 409
	code, _ = doReq(t, r1, http.MethodPost, "/api/biz/t77-carbon-chem/dosages", map[string]any{
		"plantId": p1.ID, "batchId": batch.ID, "dosageNo": "DS-OK-REF", "periodMonth": "2026-12",
		"inflowM3": 10000, "targetDoseMgL": 50, "actualKg": 500,
	})
	if code != http.StatusConflict {
		t.Fatalf("重复投加单号应返回 409，实际 %d", code)
	}

	// 异人 u2 刷新月报草稿时严禁覆写原创建人 u1，原创建人 u1 仍不得自锁月报
	code, res = doReq(t, r2, http.MethodPost, "/api/biz/t77-carbon-chem/audits", map[string]any{
		"plantId": p1.ID, "periodMonth": "2026-12",
	})
	if code != http.StatusOK {
		t.Fatalf("刷新月报失败: %d %+v", code, res)
	}
	var refreshed ChemMonthAudit
	_ = json.Unmarshal(res.Data, &refreshed)
	if refreshed.CreatorUserID != u1.ID || refreshed.Creator != u1.Name {
		t.Fatalf("刷新月报不得覆写原创建人: got=(%d,%s) want=(%d,%s)", refreshed.CreatorUserID, refreshed.Creator, u1.ID, u1.Name)
	}
	code, _ = doReq(t, r1, http.MethodPut, fmt.Sprintf("/api/biz/t77-carbon-chem/audits/%d/lock", refreshed.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("刷新月报后原创建人自锁仍应被拒返回 400，实际 %d", code)
	}

	// 若历史草稿 creator 与 creator_user_id 均为空/0，刷新时可补填
	emptyAudit := ChemMonthAudit{PlantID: p1.ID, PeriodMonth: "2026-07", Status: StatusAuditDraft}
	if err := db.Create(&emptyAudit).Error; err != nil {
		t.Fatalf("构造空创建人月报失败: %v", err)
	}
	backfilled, err := createOrRefreshAudit(db, p1.ID, "2026-07", u2.Name, u2.ID)
	if err != nil {
		t.Fatalf("补填创建人失败: %v", err)
	}
	if backfilled.CreatorUserID != u2.ID || backfilled.Creator != u2.Name {
		t.Fatalf("空创建人月报刷新未补填创建人: %+v", backfilled)
	}
}
