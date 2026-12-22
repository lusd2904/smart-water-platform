package mbrmaint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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
	dsn := fmt.Sprintf("file:mbrmaint_%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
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

func seedBase(t *testing.T, db *gorm.DB) (p1, p2 model.Plant, u1, u2, u3, u4, u1Alias, u2Alias, u3Alias model.User) {
	t.Helper()
	org1 := model.Org{Path: "/1/861/", Code: "ORG-MM-1", Name: "城东污水厂", Type: "plant"}
	org2 := model.Org{Path: "/1/862/", Code: "ORG-MM-2", Name: "城西污水厂", Type: "plant"}
	for _, o := range []*model.Org{&org1, &org2} {
		if err := db.Create(o).Error; err != nil {
			t.Fatalf("创建组织失败: %v", err)
		}
	}
	p1 = model.Plant{OrgID: org1.ID, BizType: "wwtp", Name: "城东污水处理厂", ShortName: "城东污水厂"}
	p2 = model.Plant{OrgID: org2.ID, BizType: "wwtp", Name: "城西污水处理厂", ShortName: "城西污水厂"}
	for _, p := range []*model.Plant{&p1, &p2} {
		if err := db.Create(p).Error; err != nil {
			t.Fatalf("创建厂站失败: %v", err)
		}
	}
	u1 = model.User{Username: "alice", Name: "Alice", OrgID: org1.ID}
	u2 = model.User{Username: "bob", Name: "Bob", OrgID: org1.ID}
	u3 = model.User{Username: "charlie", Name: "Charlie", OrgID: org1.ID}
	u4 = model.User{Username: "david", Name: "David", OrgID: org1.ID}
	u1Alias = model.User{Username: "alice_dup", Name: " aLiCe ", OrgID: org1.ID}
	u2Alias = model.User{Username: "bob_dup", Name: " bOb ", OrgID: org1.ID}
	u3Alias = model.User{Username: "charlie_dup", Name: " ChArLiE ", OrgID: org1.ID}
	for _, u := range []*model.User{&u1, &u2, &u3, &u4, &u1Alias, &u2Alias, &u3Alias} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("创建用户失败: %v", err)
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
	g := r.Group("/api/biz/t86-mbr-maint")
	Register(g, db)
	return r
}

type apiResp struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func doReq(t *testing.T, r *gin.Engine, method, path string, body any) (int, apiResp, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var out apiResp
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

// 1. 权限隔离、空 PlantIDs 写 403、空切片 []、跨厂借用拦截与唯一键 409
func TestScopeEmptySliceUniqueConflictAndCrossPlant(t *testing.T) {
	db := openTestDB(t)
	p1, p2, u1, u2, _, _, _, _, _ := seedBase(t, db)

	rNoScope := newTestRouter(db, nil)
	rEmpty := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{}})
	rZeroUIDEmptyScope := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})
	rZeroUIDWithScope := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{p1.ID}})
	rP1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rP2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p2.ID}})

	// 缺失 scope 读写均 403
	code, _, _ := doReq(t, rNoScope, http.MethodGet, "/api/biz/t86-mbr-maint/trains", nil)
	if code != http.StatusForbidden {
		t.Fatalf("缺失 scope GET 应返回 403，实际 %d", code)
	}

	// 空库/空范围 GET 返回 [] 而非 null
	for _, ep := range []string{"/trains", "/logs", "/cips", "/resumes"} {
		for _, r := range []*gin.Engine{rEmpty, rP1} {
			c, res, raw := doReq(t, r, http.MethodGet, "/api/biz/t86-mbr-maint"+ep, nil)
			if c != http.StatusOK || res.Code != 0 {
				t.Fatalf("GET %s 应返回 200，实际 %d %+v", ep, c, res)
			}
			if !strings.Contains(raw, `"list":[]`) {
				t.Fatalf("GET %s 列表为空时必须返回 [] 而非 null，实际 %s", ep, raw)
			}
		}
	}

	// 空 PlantIDs 所有 POST/PUT 一律优先返回 403（即使 uid == 0 也先校验 scope 返回 403）
	for _, r := range []*gin.Engine{rEmpty, rZeroUIDEmptyScope} {
		for _, tc := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{"plantId": p1.ID, "trainCode": "TR-E1", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35}},
			{http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{"plantId": p1.ID, "trainId": 1, "logNo": "L-E1", "tmpKpa": 20, "fluxLmh": 18, "permeateTurbNtu": 0.1}},
			{http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{"plantId": p1.ID, "trainId": 1, "cipNo": "C-E1", "chemFormula": ChemNaClOCitric, "preFluxLmh": 10, "postFluxLmh": 18}},
			{http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{"plantId": p1.ID, "trainId": 1, "reqNo": "R-E1", "decisionType": DecisionResume}},
			{http.MethodPut, "/api/biz/t86-mbr-maint/cips/1/verify", map[string]any{}},
			{http.MethodPut, "/api/biz/t86-mbr-maint/resumes/1/approve", map[string]any{}},
			{http.MethodPut, "/api/biz/t86-mbr-maint/resumes/1/reject", map[string]any{}},
		} {
			c, _, _ := doReq(t, r, tc.method, tc.path, tc.body)
			if c != http.StatusForbidden {
				t.Fatalf("空 PlantIDs %s %s 应优先返回 403，实际 %d", tc.method, tc.path, c)
			}
		}
	}

	// 有权限但 uid == 0 的写操作必须拒绝（400）
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{"plantId": p1.ID, "trainCode": "TR-Z1", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35}},
		{http.MethodPut, "/api/biz/t86-mbr-maint/cips/1/verify", map[string]any{}},
		{http.MethodPut, "/api/biz/t86-mbr-maint/resumes/1/approve", map[string]any{}},
		{http.MethodPut, "/api/biz/t86-mbr-maint/resumes/1/reject", map[string]any{}},
	} {
		c, _, _ := doReq(t, rZeroUIDWithScope, tc.method, tc.path, tc.body)
		if c != http.StatusBadRequest {
			t.Fatalf("uid==0 %s %s 应返回 400，实际 %d", tc.method, tc.path, c)
		}
	}

	// Plant 2 建膜列，测试默认 minFluxRecoveryPct = 85 以及重复 trainCode 返回 409
	code, res, _ := doReq(t, rP2, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p2.ID, "trainCode": "TR-P2-01", "membraneType": MembranePtfeFlat,
		"designFluxLmh": 20, "maxTmpKpa": 35,
	})
	if code != http.StatusOK || res.Code != 0 {
		t.Fatalf("Plant 2 创建膜列失败: %d %+v", code, res)
	}
	var p2Train MbrTrain
	_ = json.Unmarshal(res.Data, &p2Train)
	if p2Train.MinFluxRecoveryPct != 85 || p2Train.Status != StatusTrainNormal {
		t.Fatalf("默认恢复率或状态异常: %+v", p2Train)
	}
	code, _, _ = doReq(t, rP2, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p2.ID, "trainCode": "TR-P2-01", "membraneType": MembranePtfeFlat,
		"designFluxLmh": 20, "maxTmpKpa": 35,
	})
	if code != http.StatusConflict {
		t.Fatalf("重复 trainCode 应返回 409，实际 %d", code)
	}

	// Plant 1 跨厂站借用 Plant 2 的 trainId 必须被拦截
	code, _, _ = doReq(t, rP1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": p2Train.ID, "logNo": "LOG-CROSS-1",
		"tmpKpa": 25, "fluxLmh": 18, "permeateTurbNtu": 0.2,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨厂借用 trainId 录监测应返回 400，实际 %d", code)
	}
	code, _, _ = doReq(t, rP1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": p2Train.ID, "cipNo": "CIP-CROSS-1",
		"chemFormula": ChemNaClOCitric, "preFluxLmh": 10, "postFluxLmh": 18,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨厂借用 trainId 建 CIP 应返回 400，实际 %d", code)
	}
	code, _, _ = doReq(t, rP1, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": p2Train.ID, "reqNo": "REQ-CROSS-1", "decisionType": DecisionResume,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("跨厂借用 trainId 建审批单应返回 400，实际 %d", code)
	}
}

// 2. 数值安全（0.001 除零/舍入防御）与未来时间 > now + 1m 拦截
func TestNumericRoundingZeroDefenseAndFutureTime(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, _, _, _, _, _, _ := seedBase(t, db)
	r1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	future := time.Now().UTC().Add(5 * time.Minute)
	// designFluxLmh = 0.001 舍入后为 0 -> 拒绝防除零
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"designFluxLmh=0.001", map[string]any{"plantId": p1.ID, "trainCode": "TR-N1", "membraneType": MembranePvdfHollow, "designFluxLmh": 0.001, "maxTmpKpa": 35}},
		{"maxTmpKpa=0.001", map[string]any{"plantId": p1.ID, "trainCode": "TR-N2", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 0.001}},
		{"minFluxRecoveryPct=0.001", map[string]any{"plantId": p1.ID, "trainCode": "TR-N3", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35, "minFluxRecoveryPct": 0.001}},
		{"minFluxRecoveryPct=0", map[string]any{"plantId": p1.ID, "trainCode": "TR-N4", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35, "minFluxRecoveryPct": 0}},
		{"minFluxRecoveryPct=100.5", map[string]any{"plantId": p1.ID, "trainCode": "TR-N5", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35, "minFluxRecoveryPct": 100.5}},
		{"installAt未来时间", map[string]any{"plantId": p1.ID, "trainCode": "TR-N6", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35, "installAt": future}},
	} {
		c, _, _ := doReq(t, r1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", tc.body)
		if c != http.StatusBadRequest {
			t.Fatalf("用例 %s 应返回 400，实际 %d", tc.name, c)
		}
	}

	// 正常建膜列
	code, res, _ := doReq(t, r1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p1.ID, "trainCode": "TR-OK-01", "membraneType": MembranePvdfHollow,
		"designFluxLmh": 20, "maxTmpKpa": 35, "minFluxRecoveryPct": 85,
	})
	if code != http.StatusOK {
		t.Fatalf("建膜列失败: %d %+v", code, res)
	}
	var tr MbrTrain
	_ = json.Unmarshal(res.Data, &tr)

	// 监测记录 0.001 舍入防御、负浊度与未来时间
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"tmpKpa=0.001", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "logNo": "L-N1", "tmpKpa": 0.001, "fluxLmh": 18, "permeateTurbNtu": 0.2}},
		{"fluxLmh=0.001", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "logNo": "L-N2", "tmpKpa": 20, "fluxLmh": 0.001, "permeateTurbNtu": 0.2}},
		{"permeateTurbNtu=-0.1", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "logNo": "L-N3", "tmpKpa": 20, "fluxLmh": 18, "permeateTurbNtu": -0.1}},
		{"loggedAt未来时间", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "logNo": "L-N4", "tmpKpa": 20, "fluxLmh": 18, "permeateTurbNtu": 0.2, "loggedAt": future}},
	} {
		c, _, _ := doReq(t, r1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", tc.body)
		if c != http.StatusBadRequest {
			t.Fatalf("监测用例 %s 应返回 400，实际 %d", tc.name, c)
		}
	}

	// CIP 0.001 舍入防御与未来时间
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"postFluxLmh=0.001", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "cipNo": "C-N1", "chemFormula": ChemNaClOCitric, "preFluxLmh": 10, "postFluxLmh": 0.001}},
		{"preFluxLmh=-1", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "cipNo": "C-N2", "chemFormula": ChemNaClOCitric, "preFluxLmh": -1, "postFluxLmh": 18}},
		{"cleanedAt未来时间", map[string]any{"plantId": p1.ID, "trainId": tr.ID, "cipNo": "C-N3", "chemFormula": ChemNaClOCitric, "preFluxLmh": 10, "postFluxLmh": 18, "cleanedAt": future}},
	} {
		c, _, _ := doReq(t, r1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", tc.body)
		if c != http.StatusBadRequest {
			t.Fatalf("CIP用例 %s 应返回 400，实际 %d", tc.name, c)
		}
	}
}

// 3. TMP 超限/浊度超标自动锁列 + 单调基线防倒退 + CIP 恢复率核算与异人核验 + 未达标/再超限拦复运 + 三方异人双签 + ?plantId=abc 写后回读
func TestLockMonotonicBaselineCipVerifyAndThreePartyResume(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3, u4, u1Alias, u2Alias, u3Alias := seedBase(t, db)

	rU1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // Alice: 锁列操作人
	rU2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // Bob: 申请人 & CIP核验人
	rU3 := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // Charlie: 最新合规复测人
	rU4 := newTestRouter(db, &mw.Scope{UserID: u4.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // David: 独立第四方双签审批人
	rU1Alias := newTestRouter(db, &mw.Scope{UserID: u1Alias.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU2Alias := newTestRouter(db, &mw.Scope{UserID: u2Alias.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU3Alias := newTestRouter(db, &mw.Scope{UserID: u3Alias.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	// 建膜列：designFlux=20, maxTmp=35, minRecovery=85
	code, res, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p1.ID, "trainCode": "TR-MAIN-01", "trainName": "一期A列MBR膜组",
		"membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35, "minFluxRecoveryPct": 85,
	})
	if code != http.StatusOK {
		t.Fatalf("建膜列失败: %d %+v", code, res)
	}
	var tr MbrTrain
	_ = json.Unmarshal(res.Data, &tr)

	// 正常膜列禁止提交复运审批单
	code, _, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-NORM-1", "decisionType": DecisionResume,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("正常膜列提交复运单应返回 400，实际 %d", code)
	}

	now := time.Now().UTC()
	tLockNewer := now.Add(-20 * time.Minute)
	tLockOlder := now.Add(-40 * time.Minute)

	// 1) 产水浊度超标（0.55 > 0.5）自动触发 TMP超限锁列（记录持久化不回滚）
	code, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-TURB-LOCK",
		"tmpKpa": 28, "fluxLmh": 18, "permeateTurbNtu": 0.55, "loggedAt": tLockNewer,
	})
	if code != http.StatusOK {
		t.Fatalf("浊度超标记录应正常落库并触发锁列，实际 %d %+v", code, res)
	}
	var logTurb TmpFluxLog
	_ = json.Unmarshal(res.Data, &logTurb)
	if !logTurb.Abnormal {
		t.Fatalf("产水浊度 0.55 > 0.5 必须判定 abnormal=true")
	}

	// 重复 logNo 返回 409
	code, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-TURB-LOCK",
		"tmpKpa": 20, "fluxLmh": 18, "permeateTurbNtu": 0.1,
	})
	if code != http.StatusConflict {
		t.Fatalf("重复 logNo 应返回 409，实际 %d", code)
	}

	// 2) 补录一条更早时间 tLockOlder 的 TMP 超限日志（38 > 35），验证单调基线：last_lock_id 推进、last_lock_at 不倒退！
	code, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-TMP-OLDER",
		"tmpKpa": 38, "fluxLmh": 12, "permeateTurbNtu": 0.2, "loggedAt": tLockOlder,
	})
	if code != http.StatusOK {
		t.Fatalf("补录超限日志失败: %d %+v", code, res)
	}
	var logOlder TmpFluxLog
	_ = json.Unmarshal(res.Data, &logOlder)
	if !logOlder.Abnormal {
		t.Fatalf("TMP 38 > 35 必须判定 abnormal=true")
	}

	var curTrain MbrTrain
	db.First(&curTrain, tr.ID)
	if curTrain.Status != StatusTrainLocked {
		t.Fatalf("膜列应为 TMP超限锁列，实际 %s", curTrain.Status)
	}
	if curTrain.LastLockID != logOlder.ID {
		t.Fatalf("last_lock_id 应推进至最新异常记录 %d，实际 %d", logOlder.ID, curTrain.LastLockID)
	}
	if curTrain.LastLockAt == nil || !curTrain.LastLockAt.Equal(tLockNewer) {
		t.Fatalf("last_lock_at 应保持 max(old, loggedAt)=%v 防倒退，实际 %v", tLockNewer, curTrain.LastLockAt)
	}

	// 3) 提交复运申请单（Bob），并验证同 trainId 重复待审批申请拦截（409）
	code, res, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-RES-01", "decisionType": DecisionResume, "reason": "申请复运",
	})
	if code != http.StatusOK {
		t.Fatalf("提交复运申请失败: %d %+v", code, res)
	}
	var resumeReq MbrResumeReq
	_ = json.Unmarshal(res.Data, &resumeReq)

	code, _, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-RES-DUP", "decisionType": DecisionResume,
	})
	if code != http.StatusConflict {
		t.Fatalf("同膜列重复待审批申请应返回 409，实际 %d", code)
	}

	// 尚无 CIP 清洗单 -> 核准拦截
	code, _, _ = doReq(t, rU4, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", resumeReq.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("无 CIP 记录时核准复运应返回 400，实际 %d", code)
	}

	// 4) 登记一条锁列后的达标 CIP 清洗单（Alice 登记，服务端核算 18/20*100 = 90% >= 85% -> passed=true）
	tCip := now.Add(-15 * time.Minute)
	code, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "cipNo": "CIP-OK-01",
		"chemFormula": ChemNaClOCitric, "preFluxLmh": 11.5, "postFluxLmh": 18, "cleanedAt": tCip,
	})
	if code != http.StatusOK {
		t.Fatalf("登记 CIP 失败: %d %+v", code, res)
	}
	var cip MbrCipOrder
	_ = json.Unmarshal(res.Data, &cip)
	if cip.RecoveryPct != 90.0 || !cip.Passed || cip.Status != StatusCipPending {
		t.Fatalf("CIP 服务端核算结果异常: %+v", cip)
	}
	// 重复 cipNo 返回 409
	code, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "cipNo": "CIP-OK-01",
		"chemFormula": ChemNaClOCitric, "preFluxLmh": 11.5, "postFluxLmh": 18,
	})
	if code != http.StatusConflict {
		t.Fatalf("重复 cipNo 应返回 409，实际 %d", code)
	}

	// CIP 仍为待核验 -> 核准复运拦截
	code, _, _ = doReq(t, rU4, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", resumeReq.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("存在待核验 CIP 时核准复运应返回 400，实际 %d", code)
	}

	// CIP 异人核验：Alice 本人或 trim+大小写同名 Alice 必须拒绝
	for _, rBad := range []*gin.Engine{rU1, rU1Alias} {
		c, _, _ := doReq(t, rBad, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", cip.ID), map[string]any{})
		if c != http.StatusBadRequest {
			t.Fatalf("CIP 同人/大小写同名核验应返回 400，实际 %d", c)
		}
	}

	// Bob 异人核验 CIP，并故意携带 ?plantId=abc 验证写后回读不调用 h.query！
	code, res, _ = doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify?plantId=abc", cip.ID), map[string]any{"verifyNote": "恢复率达标"})
	if code != http.StatusOK {
		t.Fatalf("带 ?plantId=abc 的 CIP 核验应返回 200，实际 %d %+v", code, res)
	}
	_ = json.Unmarshal(res.Data, &cip)
	if cip.Status != StatusCipPassed || cip.VerifierUserID != u2.ID {
		t.Fatalf("CIP 核验后应置为清洗达标，实际 %+v", cip)
	}

	// 尚无锁列后合规复测记录 -> 核准复运拦截
	code, _, _ = doReq(t, rU4, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", resumeReq.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("缺少锁列后合规复测记录时核准复运应返回 400，实际 %d", code)
	}

	// 5) Charlie 录入一条合规复测记录（晚于 last_lock_at）
	tRetest := now.Add(-10 * time.Minute)
	code, _, _ = doReq(t, rU3, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-RETEST-OK-1",
		"tmpKpa": 22, "fluxLmh": 18, "permeateTurbNtu": 0.15, "loggedAt": tRetest,
	})
	if code != http.StatusOK {
		t.Fatalf("录入合规复测失败: %d", code)
	}

	// 6) 复测后再次超限 -> 锁基线推进，立刻阻断复运！
	tLockAgain := now.Add(-8 * time.Minute)
	code, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-TMP-RE-LOCK",
		"tmpKpa": 39, "fluxLmh": 11, "permeateTurbNtu": 0.2, "loggedAt": tLockAgain,
	})
	if code != http.StatusOK {
		t.Fatalf("复测后再次超限落库失败: %d", code)
	}
	// 此时之前的 CIP 和合规复测均早于新的 last_lock_at -> 必须拦截复运！
	code, _, _ = doReq(t, rU4, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", resumeReq.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("复测后再次超限时应拦截复运（400），实际 %d", code)
	}

	// 7) 补齐新一轮锁列后的 CIP（核验达标）+ 合规复测（Charlie）
	tCip2 := now.Add(-5 * time.Minute)
	code, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "cipNo": "CIP-OK-02",
		"chemFormula": ChemOxalicAlkali, "preFluxLmh": 11, "postFluxLmh": 18.4, "cleanedAt": tCip2,
	})
	if code != http.StatusOK {
		t.Fatalf("登记二次 CIP 失败: %d", code)
	}
	var cip2 MbrCipOrder
	_ = json.Unmarshal(res.Data, &cip2)
	code, _, _ = doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", cip2.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("二次 CIP 核验失败: %d", code)
	}
	tRetest2 := now.Add(-2 * time.Minute)
	code, _, _ = doReq(t, rU3, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-RETEST-OK-2",
		"tmpKpa": 21, "fluxLmh": 18.2, "permeateTurbNtu": 0.12, "loggedAt": tRetest2,
	})
	if code != http.StatusOK {
		t.Fatalf("二次合规复测失败: %d", code)
	}

	// 8) 严格三方异人双签校验：
	// - Alice / aLiCe（LastLocker）拒绝
	// - Bob / bOb（Creator）拒绝
	// - Charlie / ChArLiE（latestLog.Operator）拒绝
	for _, tc := range []struct {
		name string
		r    *gin.Engine
	}{
		{"LastLocker(Alice)", rU1},
		{"LastLocker同名大小写(aLiCe)", rU1Alias},
		{"Creator(Bob)", rU2},
		{"Creator同名大小写(bOb)", rU2Alias},
		{"RetestOperator(Charlie)", rU3},
		{"RetestOperator同名大小写(ChArLiE)", rU3Alias},
	} {
		c, _, _ := doReq(t, tc.r, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", resumeReq.ID), map[string]any{})
		if c != http.StatusBadRequest {
			t.Fatalf("三方异人双签 %s 应被拦截返回 400，实际 %d", tc.name, c)
		}
	}

	// 9) 第四方 David 核准复运，故意带 ?plantId=abc 验证写后回读安全
	code, res, _ = doReq(t, rU4, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve?plantId=abc", resumeReq.ID), map[string]any{"approveNote": "三方双签通过复运"})
	if code != http.StatusOK {
		t.Fatalf("第四方带 ?plantId=abc 核准复运应成功，实际 %d %+v", code, res)
	}
	var approved MbrResumeReq
	_ = json.Unmarshal(res.Data, &approved)
	if approved.Status != StatusResumeApproved || approved.ApproverUserID != u4.ID {
		t.Fatalf("复运审批单应为已核准，实际 %+v", approved)
	}
	db.First(&curTrain, tr.ID)
	if curTrain.Status != StatusTrainNormal {
		t.Fatalf("核准复运后膜列应恢复正常运行，实际 %s", curTrain.Status)
	}
}

// 4. 通量不可逆衰减双签转报废 + 报废后禁录监测 + 异人驳回 + ?plantId=abc 写后回读
func TestScrapFlowRejectAndPostScrapBlock(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3, _, u1Alias, u2Alias, _ := seedBase(t, db)
	rU1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // Alice: 锁列人
	rU2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // Bob: 申请人 & CIP核验人
	rU3 := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "operator", PlantIDs: []uint{p1.ID}}) // Charlie: 审批/驳回人
	rU1Alias := newTestRouter(db, &mw.Scope{UserID: u1Alias.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU2Alias := newTestRouter(db, &mw.Scope{UserID: u2Alias.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	code, res, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p1.ID, "trainCode": "TR-SCRAP-01", "membraneType": MembraneCeramicUf,
		"designFluxLmh": 25, "maxTmpKpa": 40, "minFluxRecoveryPct": 85,
	})
	if code != http.StatusOK {
		t.Fatalf("建膜列失败: %d", code)
	}
	var tr MbrTrain
	_ = json.Unmarshal(res.Data, &tr)

	// Alice 录入超限日志触发锁列
	code, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-SCRAP-LOCK",
		"tmpKpa": 46, "fluxLmh": 10, "permeateTurbNtu": 0.3,
	})
	if code != http.StatusOK {
		t.Fatalf("超限锁列失败: %d", code)
	}

	// Bob 提交报废申请 1，测试异人驳回
	code, res, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-SCRAP-01", "decisionType": DecisionScrap,
	})
	if code != http.StatusOK {
		t.Fatalf("提交报废申请失败: %d", code)
	}
	var req1 MbrResumeReq
	_ = json.Unmarshal(res.Data, &req1)

	// 本人及大小写同名驳回拦截
	for _, rBad := range []*gin.Engine{rU2, rU2Alias} {
		c, _, _ := doReq(t, rBad, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/reject", req1.ID), map[string]any{})
		if c != http.StatusBadRequest {
			t.Fatalf("同人驳回申请应返回 400，实际 %d", c)
		}
	}
	// Charlie 异人驳回（带 ?plantId=abc 验证写后回读）
	code, res, _ = doReq(t, rU3, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/reject?plantId=abc", req1.ID), map[string]any{"approveNote": "先补齐离线CIP清洗核验"})
	if code != http.StatusOK {
		t.Fatalf("异人驳回应成功，实际 %d %+v", code, res)
	}
	_ = json.Unmarshal(res.Data, &req1)
	if req1.Status != StatusResumeRejected {
		t.Fatalf("驳回后状态应为已驳回，实际 %s", req1.Status)
	}

	// 驳回后允许重新提交报废申请（校验唯一键 reqNo 冲突仍返回 409）
	code, _, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-SCRAP-01", "decisionType": DecisionScrap,
	})
	if code != http.StatusConflict {
		t.Fatalf("重复 reqNo 应返回 409，实际 %d", code)
	}
	code, res, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-SCRAP-02", "decisionType": DecisionScrap,
	})
	if code != http.StatusOK {
		t.Fatalf("重新提交报废申请失败: %d %+v", code, res)
	}
	var req2 MbrResumeReq
	_ = json.Unmarshal(res.Data, &req2)

	// 登记一条不可逆衰减 CIP：16/25*100 = 64% < 85% -> passed=false
	code, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "cipNo": "CIP-IRR-01",
		"chemFormula": ChemOxalicAlkali, "preFluxLmh": 10, "postFluxLmh": 16,
	})
	if code != http.StatusOK {
		t.Fatalf("登记 CIP 失败: %d", code)
	}
	var cip MbrCipOrder
	_ = json.Unmarshal(res.Data, &cip)
	if cip.RecoveryPct != 64.0 || cip.Passed {
		t.Fatalf("CIP 应判定为未达标 64%%，实际 %+v", cip)
	}
	// 待核验时禁止核准转报废
	code, _, _ = doReq(t, rU3, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", req2.ID), map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("存在待核验 CIP 时应禁止核准转报废，实际 %d", code)
	}
	// Bob 核验 CIP -> 置为 通量不可逆衰减
	code, res, _ = doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", cip.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("核验 CIP 失败: %d", code)
	}
	_ = json.Unmarshal(res.Data, &cip)
	if cip.Status != StatusCipIrreversible {
		t.Fatalf("核验后应置为通量不可逆衰减，实际 %s", cip.Status)
	}

	// 异人双签：Alice(LastLocker)/aLiCe、Bob(Creator)/bOb 均不得核准报废
	for _, rBad := range []*gin.Engine{rU1, rU1Alias, rU2, rU2Alias} {
		c, _, _ := doReq(t, rBad, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", req2.ID), map[string]any{})
		if c != http.StatusBadRequest {
			t.Fatalf("同人/锁列人核准报废应拦截 400，实际 %d", c)
		}
	}

	// Charlie 独立核准转报废
	code, res, _ = doReq(t, rU3, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", req2.ID), map[string]any{"approveNote": "同意报废更换"})
	if code != http.StatusOK {
		t.Fatalf("独立第三方核准转报废失败: %d %+v", code, res)
	}
	var curTrain MbrTrain
	db.First(&curTrain, tr.ID)
	if curTrain.Status != StatusTrainScrap {
		t.Fatalf("核准报废后膜列应置为待更换报废，实际 %s", curTrain.Status)
	}

	// 转入待更换报废后禁止再录入监测运行记录与 CIP
	code, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-AFTER-SCRAP",
		"tmpKpa": 20, "fluxLmh": 15, "permeateTurbNtu": 0.1,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("待更换报废膜列录入监测应返回 400，实际 %d", code)
	}
	code, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "cipNo": "CIP-AFTER-SCRAP",
		"chemFormula": ChemNaClOMaint, "preFluxLmh": 10, "postFluxLmh": 15,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("待更换报废膜列登记 CIP 应返回 400，实际 %d", code)
	}
}

// 5. 并发核准仅成功一次（含 CIP 并发核验与复运审批并发核准）
func TestConcurrentApproveOnlyOnce(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3, u4, _, _, _ := seedBase(t, db)
	rU1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU3 := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU4 := newTestRouter(db, &mw.Scope{UserID: u4.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	_, res, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p1.ID, "trainCode": "TR-CONC-01", "membraneType": MembranePvdfHollow,
		"designFluxLmh": 20, "maxTmpKpa": 35, "minFluxRecoveryPct": 85,
	})
	var tr MbrTrain
	_ = json.Unmarshal(res.Data, &tr)

	now := time.Now().UTC()
	_, _, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-CONC-LOCK",
		"tmpKpa": 40, "fluxLmh": 10, "permeateTurbNtu": 0.2, "loggedAt": now.Add(-15 * time.Minute),
	})
	_, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "cipNo": "CIP-CONC-01",
		"chemFormula": ChemNaClOCitric, "preFluxLmh": 10, "postFluxLmh": 18, "cleanedAt": now.Add(-10 * time.Minute),
	})
	var cip MbrCipOrder
	_ = json.Unmarshal(res.Data, &cip)

	// 并发核验 CIP，仅成功一次
	var cipOK int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _, _ := doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", cip.ID), map[string]any{})
			if c == http.StatusOK {
				atomic.AddInt32(&cipOK, 1)
			}
		}()
	}
	wg.Wait()
	if cipOK != 1 {
		t.Fatalf("并发核验 CIP 应仅成功 1 次，实际 %d 次", cipOK)
	}

	_, _, _ = doReq(t, rU3, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "logNo": "LOG-CONC-OK",
		"tmpKpa": 22, "fluxLmh": 18, "permeateTurbNtu": 0.12, "loggedAt": now.Add(-5 * time.Minute),
	})
	_, res, _ = doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": tr.ID, "reqNo": "REQ-CONC-01", "decisionType": DecisionResume,
	})
	var req MbrResumeReq
	_ = json.Unmarshal(res.Data, &req)

	// 并发核准复运审批单，仅成功一次
	var approveOK int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _, _ := doReq(t, rU4, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", req.ID), map[string]any{})
			if c == http.StatusOK {
				atomic.AddInt32(&approveOK, 1)
			}
		}()
	}
	wg.Wait()
	if approveOK != 1 {
		t.Fatalf("并发核准复运申请应仅成功 1 次，实际 %d 次", approveOK)
	}
}

// 6. PolishDemoData 幂等性（含软删除数据不冲突）
func TestPolishDemoDataIdempotent(t *testing.T) {
	db := openTestDB(t)
	seedBase(t, db)

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("首次 PolishDemoData 失败: %v", err)
	}
	countAll := func() (int64, int64, int64, int64) {
		var c1, c2, c3, c4 int64
		db.Unscoped().Model(&MbrTrain{}).Count(&c1)
		db.Unscoped().Model(&TmpFluxLog{}).Count(&c2)
		db.Unscoped().Model(&MbrCipOrder{}).Count(&c3)
		db.Unscoped().Model(&MbrResumeReq{}).Count(&c4)
		return c1, c2, c3, c4
	}
	a1, a2, a3, a4 := countAll()
	if a1 == 0 || a2 == 0 || a3 == 0 || a4 == 0 {
		t.Fatalf("PolishDemoData 应生成演示数据，实际 %d/%d/%d/%d", a1, a2, a3, a4)
	}

	// 软删除一条记录后再次执行 PolishDemoData，仍应幂等无唯一键冲突
	var firstTrain MbrTrain
	db.First(&firstTrain)
	if err := db.Delete(&firstTrain).Error; err != nil {
		t.Fatalf("软删除测试行失败: %v", err)
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("二次 PolishDemoData 失败: %v", err)
	}
	b1, b2, b3, b4 := countAll()
	if a1 != b1 || a2 != b2 || a3 != b3 || a4 != b4 {
		t.Fatalf("PolishDemoData 非幂等：首次 %d/%d/%d/%d，二次 %d/%d/%d/%d", a1, a2, a3, a4, b1, b2, b3, b4)
	}
}

// 7. T86 批次 B 红队审计回归单测：缺省 *float64 返 400、中文满字长放行与超长 400、DecisionScrap 锁后 CIP 门禁、双侧 uid==0 fail-closed
func TestAuditBatchBRegressions(t *testing.T) {
	db := openTestDB(t)
	p1, _, u1, u2, u3, _, _, _, _ := seedBase(t, db)
	rU1 := newTestRouter(db, &mw.Scope{UserID: u1.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU2 := newTestRouter(db, &mw.Scope{UserID: u2.ID, Role: "operator", PlantIDs: []uint{p1.ID}})
	rU3 := newTestRouter(db, &mw.Scope{UserID: u3.ID, Role: "operator", PlantIDs: []uint{p1.ID}})

	// 1) P1-B4：sameActor 双侧及单侧 uid == 0 严格 fail-closed
	if !sameActor(0, 0, "Alice", "Bob") || !sameActor(0, 0, "", "") {
		t.Fatal("sameActor(0, 0, ...) must fail-closed (return true)")
	}
	if !sameActor(u1.ID, 0, "Alice", "Bob") || !sameActor(0, u2.ID, "Alice", "Bob") {
		t.Fatal("sameActor with either uid == 0 must fail-closed (return true)")
	}
	if sameActor(u1.ID, u2.ID, "Alice", "Bob") {
		t.Fatal("distinct valid actors should return false")
	}

	// 2) P1-B1：中文满字长（64/128/255/500 rune）全部合法放行，超长（65/129/256/501 rune）及超长人员姓名全部 400 拦截
	code64 := strings.Repeat("膜", 64)
	name128 := strings.Repeat("列", 128)
	note255 := strings.Repeat("注", 255)
	reason500 := strings.Repeat("因", 500)

	c, res, raw := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p1.ID, "trainCode": code64, "trainName": name128,
		"membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35,
	})
	if c != http.StatusOK {
		t.Fatalf("64个汉字 trainCode 与 128个汉字 trainName 应合法放行，实际 %d %s", c, raw)
	}
	var trCN MbrTrain
	_ = json.Unmarshal(res.Data, &trCN)

	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"65汉字trainCode", map[string]any{"plantId": p1.ID, "trainCode": strings.Repeat("膜", 65), "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35}},
		{"129汉字trainName", map[string]any{"plantId": p1.ID, "trainCode": "TR-CN-OVER1", "trainName": strings.Repeat("列", 129), "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": 35}},
		{"超上限designFluxLmh", map[string]any{"plantId": p1.ID, "trainCode": "TR-CAP-1", "membraneType": MembranePvdfHollow, "designFluxLmh": maxFluxLmh + 1, "maxTmpKpa": 35}},
		{"超上限maxTmpKpa", map[string]any{"plantId": p1.ID, "trainCode": "TR-CAP-2", "membraneType": MembranePvdfHollow, "designFluxLmh": 20, "maxTmpKpa": maxTmpLimitKpa + 1}},
	} {
		if code, _, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", tc.body); code != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，实际 %d", tc.name, code)
		}
	}
	if err := CreateTrain(db, []uint{p1.ID}, &MbrTrain{
		PlantID: p1.ID, TrainCode: "TR-ACTOR-65", MembraneType: MembranePvdfHollow,
		DesignFluxLmh: 20, MaxTmpKpa: 35, Creator: strings.Repeat("人", 65), CreatorUserID: u1.ID,
	}); err == nil {
		t.Fatal("65汉字 Creator 应被拦截")
	}

	// 3) P0-B4：POST /logs 省略 permeateTurbNtu、POST /cips 省略 preFluxLmh 必须返回 400；显式传 0 及中文满字长放行
	if code, _, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": trCN.ID, "logNo": "LOG-NIL-TURB", "tmpKpa": 22, "fluxLmh": 18,
	}); code != http.StatusBadRequest {
		t.Fatalf("POST /logs 省略 permeateTurbNtu 应返回 400，实际 %d", code)
	}
	if code, _, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": trCN.ID, "cipNo": "CIP-NIL-PRE", "chemFormula": ChemNaClOCitric, "postFluxLmh": 18,
	}); code != http.StatusBadRequest {
		t.Fatalf("POST /cips 省略 preFluxLmh 应返回 400，实际 %d", code)
	}
	// 显式传 0 且 64 汉字单号 + 255 汉字备注放行；256 汉字备注返回 400
	if code, _, body := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": trCN.ID, "logNo": strings.Repeat("志", 64),
		"tmpKpa": 22, "fluxLmh": 18, "permeateTurbNtu": 0, "remark": note255,
	}); code != http.StatusOK {
		t.Fatalf("显式 0 浊度与 64/255 汉字监测单应放行，实际 %d %s", code, body)
	}
	if code, _, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": trCN.ID, "logNo": "LOG-REM-256",
		"tmpKpa": 22, "fluxLmh": 18, "permeateTurbNtu": 0, "remark": strings.Repeat("注", 256),
	}); code != http.StatusBadRequest {
		t.Fatalf("256 汉字备注应返回 400，实际 %d", code)
	}
	if code, _, body := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": trCN.ID, "cipNo": strings.Repeat("洗", 64),
		"chemFormula": ChemNaClOCitric, "preFluxLmh": 0, "postFluxLmh": 18,
	}); code != http.StatusOK {
		t.Fatalf("显式 0 洗前通量与 64 汉字 CIP 单号应放行，实际 %d %s", code, body)
	}

	// 4) P1-B3 + P2-B2：DecisionScrap 报废核准必须有晚于锁列基线的不可逆衰减 CIP（锁前历史不可逆 CIP 不得直接报废）
	now := time.Now().UTC()
	tBeforeLock := now.Add(-30 * time.Minute)
	tAtLock := now.Add(-20 * time.Minute)
	tAfterLock := now.Add(-10 * time.Minute)

	_, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/trains", map[string]any{
		"plantId": p1.ID, "trainCode": "TR-SCRAP-GATE", "membraneType": MembraneCeramicUf,
		"designFluxLmh": 25, "maxTmpKpa": 40, "minFluxRecoveryPct": 85,
	})
	var trScrap MbrTrain
	_ = json.Unmarshal(res.Data, &trScrap)

	// 先在锁列前 tBeforeLock 登记并核验一条历史不可逆衰减 CIP（15/25=60% < 85%）
	_, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": trScrap.ID, "cipNo": "CIP-OLD-IRR",
		"chemFormula": ChemOxalicAlkali, "preFluxLmh": 9, "postFluxLmh": 15, "cleanedAt": tBeforeLock,
	})
	var oldCip MbrCipOrder
	_ = json.Unmarshal(res.Data, &oldCip)
	if code, _, _ := doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", oldCip.ID), map[string]any{"verifyNote": note255}); code != http.StatusOK {
		t.Fatalf("核验历史 CIP 失败: %d", code)
	}

	// 在 tAtLock 触发 TMP 超限锁列
	if code, _, _ := doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/logs", map[string]any{
		"plantId": p1.ID, "trainId": trScrap.ID, "logNo": "LOG-GATE-LOCK",
		"tmpKpa": 45, "fluxLmh": 10, "permeateTurbNtu": 0.2, "loggedAt": tAtLock,
	}); code != http.StatusOK {
		t.Fatalf("触发锁列失败: %d", code)
	}

	// 提交 64 汉字单号 + 500 汉字理由的报废申请单（501 汉字理由先测 400）
	if code, _, _ := doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": trScrap.ID, "reqNo": "REQ-REASON-501",
		"decisionType": DecisionScrap, "reason": strings.Repeat("因", 501),
	}); code != http.StatusBadRequest {
		t.Fatalf("501 汉字 reason 应返回 400，实际 %d", code)
	}
	code, res, raw := doReq(t, rU2, http.MethodPost, "/api/biz/t86-mbr-maint/resumes", map[string]any{
		"plantId": p1.ID, "trainId": trScrap.ID, "reqNo": strings.Repeat("审", 64),
		"decisionType": DecisionScrap, "reason": reason500,
	})
	if code != http.StatusOK {
		t.Fatalf("64 汉字 reqNo 与 500 汉字 reason 应放行，实际 %d %s", code, raw)
	}
	var scrapReq MbrResumeReq
	_ = json.Unmarshal(res.Data, &scrapReq)

	// 未经锁后 CIP 清洗核验，仅有锁前 oldCip -> 必须拒绝核准报废（400）！
	if code, _, _ := doReq(t, rU3, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", scrapReq.ID), map[string]any{}); code != http.StatusBadRequest {
		t.Fatalf("未经锁后 CIP 清洗核验直接报废应被拦截返回 400，实际 %d", code)
	}

	// 补录锁后 tAfterLock 不可逆衰减 CIP 并核验，同时再补录一条 ID 更大但 cleanedAt 更早（锁前）的历史达标 CIP，
	// 验证 Order("id ASC") + 内存选最新 CleanedAt CIP 依然准确识别 tAfterLock 的不可逆衰减 CIP！
	_, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": trScrap.ID, "cipNo": "CIP-NEW-IRR",
		"chemFormula": ChemOxalicAlkali, "preFluxLmh": 8, "postFluxLmh": 14, "cleanedAt": tAfterLock,
	})
	var newIrrCip MbrCipOrder
	_ = json.Unmarshal(res.Data, &newIrrCip)
	if code, _, _ := doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", newIrrCip.ID), map[string]any{}); code != http.StatusOK {
		t.Fatalf("核验锁后不可逆 CIP 失败: %d", code)
	}
	_, res, _ = doReq(t, rU1, http.MethodPost, "/api/biz/t86-mbr-maint/cips", map[string]any{
		"plantId": p1.ID, "trainId": trScrap.ID, "cipNo": "CIP-BACKFILL-OLD-PASS",
		"chemFormula": ChemNaClOCitric, "preFluxLmh": 15, "postFluxLmh": 23, "cleanedAt": tBeforeLock.Add(-10 * time.Minute),
	})
	var backfilledOldPass MbrCipOrder
	_ = json.Unmarshal(res.Data, &backfilledOldPass)
	if code, _, _ := doReq(t, rU2, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/cips/%d/verify", backfilledOldPass.ID), map[string]any{}); code != http.StatusOK {
		t.Fatalf("核验补录旧 CIP 失败: %d", code)
	}

	// 若存量数据 LastLockerUserID 被置为 0，sameActor fail-closed 必须拒绝核准
	db.Model(&MbrTrain{}).Where("id = ?", trScrap.ID).Update("last_locker_user_id", 0)
	if code, _, _ := doReq(t, rU3, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", scrapReq.ID), map[string]any{}); code != http.StatusBadRequest {
		t.Fatalf("LastLockerUserID==0 时 sameActor fail-closed 应拒绝核准返回 400，实际 %d", code)
	}
	// 恢复真实 LastLockerUserID 后，第三方核准报废成功
	db.Model(&MbrTrain{}).Where("id = ?", trScrap.ID).Update("last_locker_user_id", u1.ID)
	if code, _, body := doReq(t, rU3, http.MethodPut, fmt.Sprintf("/api/biz/t86-mbr-maint/resumes/%d/approve", scrapReq.ID), map[string]any{"approveNote": note255}); code != http.StatusOK {
		t.Fatalf("具备锁后不可逆 CIP 后第三方核准报废应成功，实际 %d %s", code, body)
	}
}
