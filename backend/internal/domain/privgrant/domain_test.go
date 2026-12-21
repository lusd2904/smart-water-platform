package privgrant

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
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

var testDBSeq atomic.Uint64

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), testDBSeq.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&model.Plant{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedPlantsAndUsers(t *testing.T, db *gorm.DB) {
	t.Helper()
	plants := []model.Plant{
		{Base: model.Base{ID: 1}, OrgID: 1, Name: "第一供水厂"},
		{Base: model.Base{ID: 2}, OrgID: 2, Name: "第二净水厂"},
	}
	for _, p := range plants {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	users := []model.User{
		{Base: model.Base{ID: 10}, Username: "empty_op", Name: "空范围用户"},
		{Base: model.Base{ID: 11}, Username: "alice", Name: "Alice"},
		{Base: model.Base{ID: 12}, Username: "bob", Name: "Bob"},
		{Base: model.Base{ID: 13}, Username: "carol", Name: "Carol"},
		{Base: model.Base{ID: 14}, Username: "dave", Name: "Dave"},
		{Base: model.Base{ID: 15}, Username: "erin", Name: "Erin"},
		{Base: model.Base{ID: 16}, Username: "alice_dup", Name: "  aLiCe  "},
		{Base: model.Base{ID: 17}, Username: "bob_dup", Name: "  BOB "},
		{Base: model.Base{ID: 18}, Username: "dave_dup", Name: " DAVE "},
	}
	for _, u := range users {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func newTestRouter(db *gorm.DB, sc *mw.Scope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/biz/t84-priv-grant", func(c *gin.Context) {
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		c.Next()
	})
	Register(g, db)
	return r
}

func doJSON(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func seedRole(t *testing.T, db *gorm.DB, plantID uint, code string, maxHours, maxConcurrent int) PrivRolePool {
	t.Helper()
	role := PrivRolePool{
		PlantID:       plantID,
		RoleCode:      code,
		RoleName:      "特权岗位-" + code,
		SysDomain:     DomainSCADA,
		MaxHours:      maxHours,
		MaxConcurrent: maxConcurrent,
		Creator:       "Alice",
		CreatorUserID: 11,
	}
	if err := CreateRole(db, []uint{plantID}, &role); err != nil {
		t.Fatal(err)
	}
	return role
}

func TestEmptyPlantIDsWrite403AndEmptyListJSON(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)

	// ApplyPlantScope 空范围必须强制 1 = 0
	_ = seedRole(t, db, 1, "ROLE-LEAK-01", 4, 2)
	var cnt int64
	if err := httputil.ApplyPlantScope(db.Model(&PrivRolePool{}), "plant_id", nil).Count(&cnt).Error; err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Fatalf("ApplyPlantScope(nil) leaked %d rows", cnt)
	}

	// 缺失 scope 读写一律 403
	rNil := newTestRouter(db, nil)
	for _, ep := range []string{"/roles", "/grants", "/alerts", "/unfreezes"} {
		if w := doJSON(t, rNil, http.MethodGet, "/api/biz/t84-priv-grant"+ep, nil); w.Code != http.StatusForbidden {
			t.Fatalf("nil scope GET %s got %d, want 403", ep, w.Code)
		}
	}
	if w := doJSON(t, rNil, http.MethodPut, "/api/biz/t84-priv-grant/grants/1/approve", nil); w.Code != http.StatusForbidden {
		t.Fatalf("nil scope PUT approve got %d, want 403", w.Code)
	}

	// 非 admin 空 PlantIDs：4 个列表均返回 200 且空切片 JSON 为 "list":[] 而非 null
	rEmpty := newTestRouter(db, &mw.Scope{UserID: 10, Role: "operator", PlantIDs: nil})
	for _, ep := range []string{"/roles", "/grants", "/alerts", "/unfreezes"} {
		w := doJSON(t, rEmpty, http.MethodGet, "/api/biz/t84-priv-grant"+ep, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty scope GET %s status=%d, body=%s", ep, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"list":[]`) {
			t.Fatalf("empty scope GET %s expected [] not null, body=%s", ep, w.Body.String())
		}
	}

	// 空 PlantIDs 执行所有 POST 与 PUT 写操作必须一律返回 403（即使 actor uid==0 也优先判 403）
	rEmptyNoUID := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{}})
	writeCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/biz/t84-priv-grant/roles", map[string]any{"plantId": 1, "roleCode": "R-NO", "sysDomain": DomainSCADA, "maxHours": 4, "maxConcurrent": 2}},
		{http.MethodPost, "/api/biz/t84-priv-grant/grants", map[string]any{"plantId": 1, "roleId": 1, "grantNo": "G-NO", "granteeName": "Bob", "granteeUid": 12, "durationHours": 2, "reason": "test"}},
		{http.MethodPut, "/api/biz/t84-priv-grant/grants/1/approve", nil},
		{http.MethodPut, "/api/biz/t84-priv-grant/grants/1/reject", nil},
		{http.MethodPut, "/api/biz/t84-priv-grant/grants/1/revoke", nil},
		{http.MethodPost, "/api/biz/t84-priv-grant/alerts", map[string]any{"plantId": 1, "roleId": 1, "alertNo": "A-NO", "severity": SeverityCritical, "cmdSummary": "rm -rf"}},
		{http.MethodPut, "/api/biz/t84-priv-grant/alerts/1/close", nil},
		{http.MethodPost, "/api/biz/t84-priv-grant/unfreezes", map[string]any{"plantId": 1, "roleId": 1, "reqNo": "U-NO", "auditReportNo": "RPT-1"}},
		{http.MethodPut, "/api/biz/t84-priv-grant/unfreezes/1/approve", nil},
		{http.MethodPut, "/api/biz/t84-priv-grant/unfreezes/1/reject", nil},
	}
	for _, tc := range writeCases {
		w := doJSON(t, rEmptyNoUID, tc.method, tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("empty scope %s %s status=%d, want 403, body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// 仅授权厂站 2 时，查询空表也必须返回 []，且查询厂站 1 返回 403
	rP2 := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{2}})
	if w := doJSON(t, rP2, http.MethodGet, "/api/biz/t84-priv-grant/roles?plantId=1", nil); w.Code != http.StatusForbidden {
		t.Fatalf("cross-plant GET status=%d, want 403", w.Code)
	}
	wP2 := doJSON(t, rP2, http.MethodGet, "/api/biz/t84-priv-grant/roles", nil)
	if wP2.Code != http.StatusOK || !strings.Contains(wP2.Body.String(), `"list":[]`) {
		t.Fatalf("plant 2 empty roles got status=%d body=%s", wP2.Code, wP2.Body.String())
	}
}

func TestValidationDTOForgingAndUnique409(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)
	rAlice := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1, 2}})

	// 1. max_hours 越界（0 或 25）与 max_concurrent < 1 均被拦截
	for _, bad := range []map[string]any{
		{"plantId": 1, "roleCode": "R-BAD-H0", "sysDomain": DomainSCADA, "maxHours": 0, "maxConcurrent": 2},
		{"plantId": 1, "roleCode": "R-BAD-H25", "sysDomain": DomainSCADA, "maxHours": 25, "maxConcurrent": 2},
		{"plantId": 1, "roleCode": "R-BAD-C0", "sysDomain": DomainSCADA, "maxHours": 4, "maxConcurrent": 0},
		{"plantId": 1, "roleCode": "R-BAD-DOM", "sysDomain": "非法域", "maxHours": 4, "maxConcurrent": 2},
	} {
		w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/roles", bad)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("bad role payload %+v got %d, want 400", bad, w.Code)
		}
	}

	// 2. DTO 防伪造：提交伪造 status / activeCount / lastLockId，服务端必须忽略并初始化为正常开放 / 0
	wRole := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/roles", map[string]any{
		"plantId": 1, "roleCode": "ROLE-P1-01", "roleName": "SCADA总控席位",
		"sysDomain": DomainSCADA, "maxHours": 6, "maxConcurrent": 2,
		"status": RoleStatusFrozen, "activeCount": 99, "lastLockId": 888,
	})
	if wRole.Code != http.StatusOK {
		t.Fatalf("create role failed: %d %s", wRole.Code, wRole.Body.String())
	}
	var roleResp struct {
		Data PrivRolePool `json:"data"`
	}
	if err := json.Unmarshal(wRole.Body.Bytes(), &roleResp); err != nil {
		t.Fatal(err)
	}
	role := roleResp.Data
	if role.Status != RoleStatusOpen || role.ActiveCount != 0 || role.LastLockID != 0 {
		t.Fatalf("DTO forged fields were accepted: %+v", role)
	}

	// 3. 重复 role_code 返回 409
	if wDup := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/roles", map[string]any{
		"plantId": 1, "roleCode": "ROLE-P1-01", "sysDomain": DomainSCADA, "maxHours": 6, "maxConcurrent": 2,
	}); wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate roleCode got %d, want 409", wDup.Code)
	}

	// 4. 超 role.MaxHours（7 > 6）、granteeUid == 0、跨厂站绑定均拦截
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/grants", map[string]any{
		"plantId": 1, "roleId": role.ID, "grantNo": "GRT-OVER-H",
		"granteeName": "Bob", "granteeUid": 12, "durationHours": 7, "reason": "超长提权",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("exceeding max_hours got %d, want 400", w.Code)
	}
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/grants", map[string]any{
		"plantId": 1, "roleId": role.ID, "grantNo": "GRT-UID0",
		"granteeName": "Bob", "granteeUid": 0, "durationHours": 2, "reason": "无UID",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("granteeUid==0 got %d, want 400", w.Code)
	}
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/grants", map[string]any{
		"plantId": 2, "roleId": role.ID, "grantNo": "GRT-CROSS-PLANT",
		"granteeName": "Bob", "granteeUid": 12, "durationHours": 2, "reason": "跨厂绑定",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("cross-plant role binding got %d, want 400", w.Code)
	}

	// 5. 正常创建提权单 + 重复 grant_no 返回 409
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/grants", map[string]any{
		"plantId": 1, "roleId": role.ID, "grantNo": "GRT-UNIQ-01",
		"granteeName": "Bob", "granteeUid": 12, "durationHours": 4, "reason": "联锁整定",
	}); w.Code != http.StatusOK {
		t.Fatalf("create grant failed: %d %s", w.Code, w.Body.String())
	}
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/grants", map[string]any{
		"plantId": 1, "roleId": role.ID, "grantNo": "GRT-UNIQ-01",
		"granteeName": "Bob", "granteeUid": 12, "durationHours": 4, "reason": "重复单号",
	}); w.Code != http.StatusConflict {
		t.Fatalf("duplicate grantNo got %d, want 409", w.Code)
	}

	// 6. 告警未来时间（> now + 1m）拒绝 + 重复 alert_no 返回 409
	future := time.Now().UTC().Add(5 * time.Minute)
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/alerts", map[string]any{
		"plantId": 1, "roleId": role.ID, "alertNo": "ALT-FUTURE",
		"severity": SeverityMinor, "cmdSummary": "未来告警", "detectedAt": future,
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("future detectedAt got %d, want 400", w.Code)
	}
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/alerts", map[string]any{
		"plantId": 1, "roleId": role.ID, "alertNo": "ALT-UNIQ-01",
		"severity": SeverityMinor, "cmdSummary": "一般违纪测试",
	}); w.Code != http.StatusOK {
		t.Fatalf("create minor alert failed: %d %s", w.Code, w.Body.String())
	}
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/alerts", map[string]any{
		"plantId": 1, "roleId": role.ID, "alertNo": "ALT-UNIQ-01",
		"severity": SeverityMinor, "cmdSummary": "重复告警号",
	}); w.Code != http.StatusConflict {
		t.Fatalf("duplicate alertNo got %d, want 409", w.Code)
	}
}

func TestConcurrent10GoroutinesApproveMaxConcurrent3AndRevoke(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)
	role := seedRole(t, db, 1, "ROLE-CONC-3", 8, 3)

	// 创建 10 条待审批提权申请（申请人 Alice(11)，被授权人 Bob(12)）
	grantIDs := make([]uint, 0, 10)
	for i := 1; i <= 10; i++ {
		g := PrivGrantReq{
			PlantID:       1,
			RoleID:        role.ID,
			GrantNo:       fmt.Sprintf("GRT-CONC-%02d", i),
			GranteeName:   "Bob",
			GranteeUID:    12,
			DurationHours: 4,
			Reason:        "并发抢批压力测试",
			Creator:       "Alice",
			CreatorUserID: 11,
		}
		if err := CreateGrant(db, []uint{1}, &g); err != nil {
			t.Fatal(err)
		}
		grantIDs = append(grantIDs, g.ID)
	}

	// 10 协程同时由第三人 Carol(13) 抢批，严格仅成功 3 次且 active_count == 3
	var okCount atomic.Int32
	var failCount atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, gid := range grantIDs {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			<-start
			_, err := ApproveGrant(db, id, []uint{1}, "Carol", 13, time.Now().UTC())
			if err == nil {
				okCount.Add(1)
			} else {
				failCount.Add(1)
			}
		}(gid)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 3 || failCount.Load() != 7 {
		t.Fatalf("concurrent approve got ok=%d fail=%d, want ok=3 fail=7", okCount.Load(), failCount.Load())
	}

	var refreshed PrivRolePool
	if err := db.First(&refreshed, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.ActiveCount != 3 {
		t.Fatalf("role active_count=%d, want 3", refreshed.ActiveCount)
	}

	var activeGrants []PrivGrantReq
	if err := db.Where("role_id = ? AND status = ?", role.ID, GrantStatusActive).Find(&activeGrants).Error; err != nil {
		t.Fatal(err)
	}
	if len(activeGrants) != 3 {
		t.Fatalf("active grants count=%d, want 3", len(activeGrants))
	}

	// 回收 1 个生效中席位（带 ?plantId=abc 验证写后回读不解析 URL query）
	rCarol := newTestRouter(db, &mw.Scope{UserID: 13, Role: "operator", PlantIDs: []uint{1}})
	wRevoke := doJSON(t, rCarol, http.MethodPut,
		fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/revoke?plantId=abc", activeGrants[0].ID), nil)
	if wRevoke.Code != http.StatusOK {
		t.Fatalf("revoke with ?plantId=abc failed: %d %s", wRevoke.Code, wRevoke.Body.String())
	}

	if err := db.First(&refreshed, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.ActiveCount != 2 {
		t.Fatalf("after revoke active_count=%d, want 2", refreshed.ActiveCount)
	}

	// 重复回收已回收记录应返回 409
	if wAgain := doJSON(t, rCarol, http.MethodPut,
		fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/revoke", activeGrants[0].ID), nil); wAgain.Code != http.StatusConflict {
		t.Fatalf("double revoke status=%d, want 409", wAgain.Code)
	}

	// 腾出 1 个席位后，剩余待审批申请中可以再核准 1 条（带 ?plantId=abc）
	var pending PrivGrantReq
	if err := db.Where("role_id = ? AND status = ?", role.ID, GrantStatusPending).First(&pending).Error; err != nil {
		t.Fatal(err)
	}
	wApprove := doJSON(t, rCarol, http.MethodPut,
		fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/approve?plantId=abc", pending.ID), nil)
	if wApprove.Code != http.StatusOK {
		t.Fatalf("approve after revoke with ?plantId=abc failed: %d %s", wApprove.Code, wApprove.Body.String())
	}
	if err := db.First(&refreshed, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.ActiveCount != 3 {
		t.Fatalf("after re-approve active_count=%d, want 3", refreshed.ActiveCount)
	}
}

func TestThreePartyDualSignAndTrimCaseInsensitiveAndUIDZero(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)
	role := seedRole(t, db, 1, "ROLE-3P-01", 8, 3)

	g := PrivGrantReq{
		PlantID:       1,
		RoleID:        role.ID,
		GrantNo:       "GRT-3P-01",
		GranteeName:   "Bob",
		GranteeUID:    12,
		DurationHours: 4,
		Reason:        "三方异人双签门禁校验",
		Creator:       "Alice",
		CreatorUserID: 11,
	}
	if err := CreateGrant(db, []uint{1}, &g); err != nil {
		t.Fatal(err)
	}

	// 1. uid == 0 必须被拒绝
	rUID0 := newTestRouter(db, &mw.Scope{UserID: 0, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rUID0, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/approve", g.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("uid==0 approve status=%d, want 400", w.Code)
	}
	if _, err := ApproveGrant(db, g.ID, []uint{1}, "Carol", 0, time.Now().UTC()); err == nil {
		t.Fatal("ApproveGrant accepted approverUID == 0")
	}

	// 2. 审批人与申请人同 UID (Alice=11) 拒绝
	rAlice := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rAlice, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/approve", g.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("creator self-approve status=%d, want 400", w.Code)
	}

	// 3. 审批人与申请人不同 UID 但姓名仅空格/大小写差异 ("  aLiCe  ", UID=16) 必须拒绝
	rAliceDup := newTestRouter(db, &mw.Scope{UserID: 16, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rAliceDup, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/approve", g.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("creator trim+fold approve status=%d, want 400", w.Code)
	}

	// 4. 审批人与被授权人同 UID (Bob=12) 或姓名空格/大小写差异 ("  BOB ", UID=17) 必须拒绝
	rBob := newTestRouter(db, &mw.Scope{UserID: 12, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rBob, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/approve", g.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("grantee self-approve status=%d, want 400", w.Code)
	}
	rBobDup := newTestRouter(db, &mw.Scope{UserID: 17, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rBobDup, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/approve", g.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("grantee trim+fold approve status=%d, want 400", w.Code)
	}

	// 5. 申请人自驳回（含 trim+fold）也必须拒绝；第三人 Carol(13) 驳回成功
	if w := doJSON(t, rAliceDup, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/reject", g.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("creator trim+fold reject status=%d, want 400", w.Code)
	}
	rCarol := newTestRouter(db, &mw.Scope{UserID: 13, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rCarol, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/grants/%d/reject?plantId=abc", g.ID), nil); w.Code != http.StatusOK {
		t.Fatalf("third-party reject failed: %d %s", w.Code, w.Body.String())
	}
	var rej PrivGrantReq
	if err := db.First(&rej, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if rej.Status != GrantStatusRejected {
		t.Fatalf("expected rejected status, got %s", rej.Status)
	}
}

func TestCriticalAlertMeltdownMonotonicLockAndUnfreezeDualSign(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)
	role := seedRole(t, db, 1, "ROLE-MELT-01", 8, 2)

	// 发放 1 条生效中提权单（active_count = 1）
	g := PrivGrantReq{
		PlantID:       1,
		RoleID:        role.ID,
		GrantNo:       "GRT-MELT-01",
		GranteeName:   "Bob",
		GranteeUID:    12,
		DurationHours: 4,
		Reason:        "数据库例行巡检",
		Creator:       "Alice",
		CreatorUserID: 11,
	}
	if err := CreateGrant(db, []uint{1}, &g); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveGrant(db, g.ID, []uint{1}, "Carol", 13, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 1. 上报高危越权告警（由 Dave(14) 触发），发现时间 T2
	now := time.Now().UTC().Truncate(time.Second)
	t2 := now.Add(-10 * time.Minute)
	alert1 := PrivAuditAlert{
		PlantID:        1,
		RoleID:         role.ID,
		GrantID:        g.ID,
		AlertNo:        "ALT-CRIT-01",
		Severity:       SeverityCritical,
		CmdSummary:     "越权执行 DROP DATABASE",
		DetectedAt:     &t2,
		Reporter:       "Dave",
		ReporterUserID: 14,
	}
	if err := CreateAlert(db, []uint{1}, &alert1, now); err != nil {
		t.Fatal(err)
	}

	// 校验告警持久落库、岗位熔断冻结、提权单违规吊销且席位归零、锁基线写入
	var roleAfter PrivRolePool
	if err := db.First(&roleAfter, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if roleAfter.Status != RoleStatusFrozen || roleAfter.ActiveCount != 0 ||
		roleAfter.LastLockID != alert1.ID || roleAfter.LastLockerUserID != 14 ||
		roleAfter.LastLockAt == nil || !roleAfter.LastLockAt.UTC().Equal(t2) {
		t.Fatalf("meltdown role state invalid: %+v", roleAfter)
	}
	var grantAfter PrivGrantReq
	if err := db.First(&grantAfter, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if grantAfter.Status != GrantStatusViolated || grantAfter.RevokerUserID != 14 {
		t.Fatalf("grant should be violated: %+v", grantAfter)
	}

	// 2. 单调锁基线防倒退：再补录一条更早发现时间 T1 < T2 的高危越权告警
	t1 := now.Add(-30 * time.Minute)
	alert2 := PrivAuditAlert{
		PlantID:        1,
		RoleID:         role.ID,
		GrantID:        0,
		AlertNo:        "ALT-CRIT-02",
		Severity:       SeverityCritical,
		CmdSummary:     "补录更早时段异常越权导出",
		DetectedAt:     &t1,
		Reporter:       "Dave",
		ReporterUserID: 14,
	}
	if err := CreateAlert(db, []uint{1}, &alert2, now); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&roleAfter, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if roleAfter.LastLockID != alert2.ID || roleAfter.LastLockAt == nil || !roleAfter.LastLockAt.UTC().Equal(t2) {
		t.Fatalf("monotonic lock baseline regressed: lockID=%d want=%d, lockAt=%v want=%v",
			roleAfter.LastLockID, alert2.ID, roleAfter.LastLockAt, t2)
	}

	// 3. 提交解封审批单（Alice(11) 提交），并验证重复待审批解封单拦截与唯一单号 409
	rAlice := newTestRouter(db, &mw.Scope{UserID: 11, Role: "operator", PlantIDs: []uint{1}})
	wUnf1 := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/unfreezes", map[string]any{
		"plantId": 1, "roleId": role.ID, "reqNo": "UNF-01", "auditReportNo": "RPT-2026-01",
	})
	if wUnf1.Code != http.StatusOK {
		t.Fatalf("create unfreeze failed: %d %s", wUnf1.Code, wUnf1.Body.String())
	}
	var unfResp struct {
		Data RoleUnfreezeReq `json:"data"`
	}
	if err := json.Unmarshal(wUnf1.Body.Bytes(), &unfResp); err != nil {
		t.Fatal(err)
	}
	unf := unfResp.Data

	// 同 role_id 已存在待审批解封单 -> 409 拦截
	if wDupPending := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/unfreezes", map[string]any{
		"plantId": 1, "roleId": role.ID, "reqNo": "UNF-02", "auditReportNo": "RPT-2026-02",
	}); wDupPending.Code != http.StatusConflict {
		t.Fatalf("duplicate pending unfreeze got %d, want 409", wDupPending.Code)
	}

	// 4. 未闭环告警阻断解封（即使第三人 Erin(15) 审批也必须返回 409）
	rErin := newTestRouter(db, &mw.Scope{UserID: 15, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rErin, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/unfreezes/%d/approve", unf.ID), nil); w.Code != http.StatusConflict {
		t.Fatalf("unclosed alerts should block unfreeze with 409, got %d %s", w.Code, w.Body.String())
	}

	// 5. 告警核销异人双签：上报人 Dave(14) 及其 trim+fold 同名 DaveDup(18) 均禁止核销
	rDave := newTestRouter(db, &mw.Scope{UserID: 14, Role: "operator", PlantIDs: []uint{1}})
	rDaveDup := newTestRouter(db, &mw.Scope{UserID: 18, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rDave, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/alerts/%d/close", alert1.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("reporter self-close alert got %d, want 400", w.Code)
	}
	if w := doJSON(t, rDaveDup, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/alerts/%d/close", alert1.ID), nil); w.Code != http.StatusBadRequest {
		t.Fatalf("reporter trim+fold close alert got %d, want 400", w.Code)
	}

	// Carol(13) 先核销 alert1（带 ?plantId=abc），此时仍有 alert2 未闭环 -> 解封仍被阻断
	rCarol := newTestRouter(db, &mw.Scope{UserID: 13, Role: "operator", PlantIDs: []uint{1}})
	if w := doJSON(t, rCarol, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/alerts/%d/close?plantId=abc", alert1.ID), nil); w.Code != http.StatusOK {
		t.Fatalf("close alert1 failed: %d %s", w.Code, w.Body.String())
	}
	if w := doJSON(t, rErin, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/unfreezes/%d/approve", unf.ID), nil); w.Code != http.StatusConflict {
		t.Fatalf("remaining open alert2 should still block unfreeze, got %d", w.Code)
	}

	// 核销 alert2 后全部告警闭环
	if w := doJSON(t, rCarol, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/alerts/%d/close?plantId=abc", alert2.ID), nil); w.Code != http.StatusOK {
		t.Fatalf("close alert2 failed: %d %s", w.Code, w.Body.String())
	}

	// 6. 解封三方异人双签：申请人 Alice(11)/AliceDup(16) 与熔断触发人 Dave(14)/DaveDup(18) 均被拒绝
	rAliceDup := newTestRouter(db, &mw.Scope{UserID: 16, Role: "operator", PlantIDs: []uint{1}})
	for name, router := range map[string]*gin.Engine{
		"creator":         rAlice,
		"creatorTrimFold": rAliceDup,
		"locker":          rDave,
		"lockerTrimFold":  rDaveDup,
	} {
		if w := doJSON(t, router, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/unfreezes/%d/approve", unf.ID), nil); w.Code != http.StatusBadRequest {
			t.Fatalf("unfreeze approve by %s got %d, want 400", name, w.Code)
		}
	}

	// 先测试驳回解封（Erin 驳回后角色仍冻结，可再次提交新解封单并核准）
	if w := doJSON(t, rErin, http.MethodPut, fmt.Sprintf("/api/biz/t84-priv-grant/unfreezes/%d/reject?plantId=abc", unf.ID), nil); w.Code != http.StatusOK {
		t.Fatalf("reject unfreeze failed: %d %s", w.Code, w.Body.String())
	}
	if err := db.First(&roleAfter, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if roleAfter.Status != RoleStatusFrozen {
		t.Fatalf("reject unfreeze should keep role frozen, got %s", roleAfter.Status)
	}

	// 重新提交解封单（复用原 reqNo 返回 409，换新单号成功）
	if w := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/unfreezes", map[string]any{
		"plantId": 1, "roleId": role.ID, "reqNo": "UNF-01", "auditReportNo": "RPT-2026-03",
	}); w.Code != http.StatusConflict {
		t.Fatalf("duplicate reqNo got %d, want 409", w.Code)
	}
	wUnf2 := doJSON(t, rAlice, http.MethodPost, "/api/biz/t84-priv-grant/unfreezes", map[string]any{
		"plantId": 1, "roleId": role.ID, "reqNo": "UNF-03", "auditReportNo": "RPT-2026-03",
	})
	if wUnf2.Code != http.StatusOK {
		t.Fatalf("re-create unfreeze failed: %d %s", wUnf2.Code, wUnf2.Body.String())
	}
	var unf2Resp struct {
		Data RoleUnfreezeReq `json:"data"`
	}
	if err := json.Unmarshal(wUnf2.Body.Bytes(), &unf2Resp); err != nil {
		t.Fatal(err)
	}

	// 第三方 Erin(15) 核准解封（带 ?plantId=abc），岗位恢复正常开放
	wApproveUnf := doJSON(t, rErin, http.MethodPut,
		fmt.Sprintf("/api/biz/t84-priv-grant/unfreezes/%d/approve?plantId=abc", unf2Resp.Data.ID), nil)
	if wApproveUnf.Code != http.StatusOK {
		t.Fatalf("approve unfreeze with ?plantId=abc failed: %d %s", wApproveUnf.Code, wApproveUnf.Body.String())
	}
	if err := db.First(&roleAfter, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if roleAfter.Status != RoleStatusOpen {
		t.Fatalf("after unfreeze approve role status=%s, want %s", roleAfter.Status, RoleStatusOpen)
	}
}

func TestPolishDemoDataIdempotent(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("first PolishDemoData failed: %v", err)
	}
	countAll := func() [4]int64 {
		var c [4]int64
		db.Model(&PrivRolePool{}).Count(&c[0])
		db.Model(&PrivGrantReq{}).Count(&c[1])
		db.Model(&PrivAuditAlert{}).Count(&c[2])
		db.Model(&RoleUnfreezeReq{}).Count(&c[3])
		return c
	}
	first := countAll()
	if first[0] != 4 || first[1] != 6 || first[2] != 2 || first[3] != 1 {
		t.Fatalf("unexpected initial demo counts: %+v", first)
	}

	if err := PolishDemoData(db); err != nil {
		t.Fatalf("second PolishDemoData failed: %v", err)
	}
	second := countAll()
	if first != second {
		t.Fatalf("PolishDemoData not idempotent: first=%+v second=%+v", first, second)
	}

	// 验证所有冻结岗位均已幂等补齐锁基线 ID
	var frozenRoles []PrivRolePool
	if err := db.Where("status = ?", RoleStatusFrozen).Find(&frozenRoles).Error; err != nil {
		t.Fatal(err)
	}
	for _, r := range frozenRoles {
		if r.LastLockID == 0 || r.LastLockAt == nil || r.LastLockerUserID == 0 {
			t.Fatalf("frozen demo role missing lock baseline: %+v", r)
		}
	}
}

func TestT84AuditUIDZeroFailClosedChineseLengthAndUnfreezeConcurrency(t *testing.T) {
	db := openTestDB(t)
	seedPlantsAndUsers(t, db)
	now := time.Now().UTC().Truncate(time.Second)

	// 1. sameActorStrict 双侧 uid == 0 fail-closed
	if !sameActorStrict(0, 11, "Alice", "Bob") || !sameActorStrict(11, 0, "Alice", "Bob") || !sameActorStrict(0, 0, "Alice", "Bob") {
		t.Fatal("sameActorStrict must fail-closed whenever either actorID or otherID is 0")
	}

	// 2. 中文满字长 VARCHAR(64)/VARCHAR(128) 放行与超长 400
	zh64 := strings.Repeat("岗", 64)
	zh65 := strings.Repeat("岗", 65)
	zh128 := strings.Repeat("名", 128)
	zh129 := strings.Repeat("名", 129)

	if err := CreateRole(db, []uint{1}, &PrivRolePool{
		PlantID: 1, RoleCode: zh65, RoleName: "岗位", SysDomain: DomainSCADA,
		MaxHours: 4, MaxConcurrent: 2, Creator: "Alice", CreatorUserID: 11,
	}); err == nil {
		t.Fatal("65-rune roleCode should fail")
	}
	if err := CreateRole(db, []uint{1}, &PrivRolePool{
		PlantID: 1, RoleCode: "ROLE-ZH-BAD-NAME", RoleName: zh129, SysDomain: DomainSCADA,
		MaxHours: 4, MaxConcurrent: 2, Creator: "Alice", CreatorUserID: 11,
	}); err == nil {
		t.Fatal("129-rune roleName should fail")
	}
	roleZh := PrivRolePool{
		PlantID: 1, RoleCode: zh64, RoleName: zh128, SysDomain: DomainSCADA,
		MaxHours: 6, MaxConcurrent: 2, Creator: "Alice", CreatorUserID: 11,
	}
	if err := CreateRole(db, []uint{1}, &roleZh); err != nil {
		t.Fatalf("64-rune roleCode + 128-rune roleName should succeed, got: %v", err)
	}

	if err := CreateGrant(db, []uint{1}, &PrivGrantReq{
		PlantID: 1, RoleID: roleZh.ID, GrantNo: zh65, GranteeName: "Bob", GranteeUID: 12,
		DurationHours: 2, Reason: "测试", Creator: "Alice", CreatorUserID: 11,
	}); err == nil {
		t.Fatal("65-rune grantNo should fail")
	}
	if err := CreateGrant(db, []uint{1}, &PrivGrantReq{
		PlantID: 1, RoleID: roleZh.ID, GrantNo: "GRT-ZH-BAD-GNAME", GranteeName: zh65, GranteeUID: 12,
		DurationHours: 2, Reason: "测试", Creator: "Alice", CreatorUserID: 11,
	}); err == nil {
		t.Fatal("65-rune granteeName should fail")
	}
	grantZh := PrivGrantReq{
		PlantID: 1, RoleID: roleZh.ID, GrantNo: strings.Repeat("权", 64),
		GranteeName: strings.Repeat("员", 64), GranteeUID: 12,
		DurationHours: 2, Reason: "中文满字符提权单", Creator: "Alice", CreatorUserID: 11,
	}
	if err := CreateGrant(db, []uint{1}, &grantZh); err != nil {
		t.Fatalf("64-rune grantNo + 64-rune granteeName should succeed, got: %v", err)
	}

	// 历史数据 creator_user_id == 0 或 grantee_uid == 0 时双签 fail-closed
	_ = db.Model(&PrivGrantReq{}).Where("id = ?", grantZh.ID).Update("creator_user_id", 0).Error
	if _, err := ApproveGrant(db, grantZh.ID, []uint{1}, "Carol", 13, now); err == nil {
		t.Fatal("ApproveGrant must fail-closed when grant.CreatorUserID == 0")
	}
	if _, err := RejectGrant(db, grantZh.ID, []uint{1}, "Carol", 13, now); err == nil {
		t.Fatal("RejectGrant must fail-closed when grant.CreatorUserID == 0")
	}
	_ = db.Model(&PrivGrantReq{}).Where("id = ?", grantZh.ID).Updates(map[string]any{
		"creator_user_id": 11,
		"grantee_uid":     0,
	}).Error
	if _, err := ApproveGrant(db, grantZh.ID, []uint{1}, "Carol", 13, now); err == nil {
		t.Fatal("ApproveGrant must fail-closed when grant.GranteeUID == 0")
	}
	_ = db.Model(&PrivGrantReq{}).Where("id = ?", grantZh.ID).Update("grantee_uid", 12).Error

	// 告警单满 64 汉字放行、65 汉字拒绝，且 reporter_user_id == 0 时核销 fail-closed
	if err := CreateAlert(db, []uint{1}, &PrivAuditAlert{
		PlantID: 1, RoleID: roleZh.ID, AlertNo: zh65, Severity: SeverityCritical,
		CmdSummary: "高危操作", Reporter: "Dave", ReporterUserID: 14,
	}, now); err == nil {
		t.Fatal("65-rune alertNo should fail")
	}
	alertZh := PrivAuditAlert{
		PlantID: 1, RoleID: roleZh.ID, AlertNo: strings.Repeat("警", 64), Severity: SeverityCritical,
		CmdSummary: "高危越权触发冻结", Reporter: "Dave", ReporterUserID: 14,
	}
	if err := CreateAlert(db, []uint{1}, &alertZh, now); err != nil {
		t.Fatalf("64-rune Chinese alertNo should succeed, got: %v", err)
	}
	_ = db.Model(&PrivAuditAlert{}).Where("id = ?", alertZh.ID).Update("reporter_user_id", 0).Error
	if _, err := CloseAlert(db, alertZh.ID, []uint{1}, "Carol", 13, now); err == nil {
		t.Fatal("CloseAlert must fail-closed when alert.ReporterUserID == 0")
	}
	_ = db.Model(&PrivAuditAlert{}).Where("id = ?", alertZh.ID).Update("reporter_user_id", 14).Error
	if _, err := CloseAlert(db, alertZh.ID, []uint{1}, "Carol", 13, now); err != nil {
		t.Fatal(err)
	}

	// 解封单满 64 汉字放行、65 汉字拒绝，且 10 协程并发提交解封单仅 1 笔成功
	if err := CreateUnfreeze(db, []uint{1}, &RoleUnfreezeReq{
		PlantID: 1, RoleID: roleZh.ID, ReqNo: zh65, AuditReportNo: "RPT-OK",
		Creator: "Alice", CreatorUserID: 11,
	}); err == nil {
		t.Fatal("65-rune unfreeze reqNo should fail")
	}
	if err := CreateUnfreeze(db, []uint{1}, &RoleUnfreezeReq{
		PlantID: 1, RoleID: roleZh.ID, ReqNo: "UNF-OK", AuditReportNo: zh65,
		Creator: "Alice", CreatorUserID: 11,
	}); err == nil {
		t.Fatal("65-rune auditReportNo should fail")
	}

	var unfWG sync.WaitGroup
	var unfOK atomic.Int32
	startUnf := make(chan struct{})
	for i := 0; i < 10; i++ {
		unfWG.Add(1)
		idx := i
		go func() {
			defer unfWG.Done()
			<-startUnf
			prefix := fmt.Sprintf("%02d", idx)
			req := RoleUnfreezeReq{
				PlantID:       1,
				RoleID:        roleZh.ID,
				ReqNo:         prefix + strings.Repeat("封", 62),
				AuditReportNo: strings.Repeat("审", 64),
				Creator:       "Alice",
				CreatorUserID: 11,
			}
			if err := CreateUnfreeze(db, []uint{1}, &req); err == nil {
				unfOK.Add(1)
			}
		}()
	}
	close(startUnf)
	unfWG.Wait()
	if unfOK.Load() != 1 {
		t.Fatalf("concurrent CreateUnfreeze expected 1 success, got %d", unfOK.Load())
	}

	var unfSaved RoleUnfreezeReq
	if err := db.Where("role_id = ? AND status = ?", roleZh.ID, UnfreezeStatusPending).First(&unfSaved).Error; err != nil {
		t.Fatal(err)
	}

	// 解封单 creator_user_id == 0 或冻结岗位 last_locker_user_id == 0（含 last_locker 为空）均必须 fail-closed 拦截
	_ = db.Model(&RoleUnfreezeReq{}).Where("id = ?", unfSaved.ID).Update("creator_user_id", 0).Error
	if _, err := ApproveUnfreeze(db, unfSaved.ID, []uint{1}, "Erin", 15, now); err == nil {
		t.Fatal("ApproveUnfreeze must fail-closed when req.CreatorUserID == 0")
	}
	if _, err := RejectUnfreeze(db, unfSaved.ID, []uint{1}, "Erin", 15, now); err == nil {
		t.Fatal("RejectUnfreeze must fail-closed when req.CreatorUserID == 0")
	}
	_ = db.Model(&RoleUnfreezeReq{}).Where("id = ?", unfSaved.ID).Update("creator_user_id", 11).Error

	_ = db.Model(&PrivRolePool{}).Where("id = ?", roleZh.ID).Updates(map[string]any{
		"last_locker_user_id": 0,
		"last_locker":         "",
	}).Error
	if _, err := ApproveUnfreeze(db, unfSaved.ID, []uint{1}, "Erin", 15, now); err == nil {
		t.Fatal("ApproveUnfreeze must fail-closed when role.LastLockerUserID == 0 even if LastLocker is empty")
	}
	_ = db.Model(&PrivRolePool{}).Where("id = ?", roleZh.ID).Updates(map[string]any{
		"last_locker_user_id": 14,
		"last_locker":         "Dave",
	}).Error

	// 3. 并发门禁：ApproveUnfreeze 与 CreateAlert 并发竞争时，绝不允许在存在未闭环告警的情况下使岗位处于正常开放
	for round := 0; round < 8; round++ {
		rRace := seedRole(t, db, 1, fmt.Sprintf("ROLE-UNF-RACE-%d", round), 6, 2)
		aInit := PrivAuditAlert{
			PlantID: 1, RoleID: rRace.ID, AlertNo: fmt.Sprintf("ALT-RACE-INIT-%d", round),
			Severity: SeverityCritical, CmdSummary: "初始越权熔断", Reporter: "Dave", ReporterUserID: 14,
		}
		if err := CreateAlert(db, []uint{1}, &aInit, now); err != nil {
			t.Fatal(err)
		}
		if _, err := CloseAlert(db, aInit.ID, []uint{1}, "Carol", 13, now); err != nil {
			t.Fatal(err)
		}
		uRace := RoleUnfreezeReq{
			PlantID: 1, RoleID: rRace.ID, ReqNo: fmt.Sprintf("UNF-RACE-%d", round),
			AuditReportNo: fmt.Sprintf("RPT-RACE-%d", round), Creator: "Alice", CreatorUserID: 11,
		}
		if err := CreateUnfreeze(db, []uint{1}, &uRace); err != nil {
			t.Fatal(err)
		}

		gate := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func(uID uint) {
			defer wg.Done()
			<-gate
			_, _ = ApproveUnfreeze(db, uID, []uint{1}, "Erin", 15, now)
		}(uRace.ID)
		go func(rd int, roleID uint) {
			defer wg.Done()
			<-gate
			aNew := PrivAuditAlert{
				PlantID: 1, RoleID: roleID, AlertNo: fmt.Sprintf("ALT-RACE-NEW-%d", rd),
				Severity: SeverityCritical, CmdSummary: "并发新增高危越权告警", Reporter: "Dave", ReporterUserID: 14,
			}
			_ = CreateAlert(db, []uint{1}, &aNew, now)
		}(round, rRace.ID)
		close(gate)
		wg.Wait()

		var finalRole PrivRolePool
		if err := db.First(&finalRole, rRace.ID).Error; err != nil {
			t.Fatal(err)
		}
		var openAlertCnt int64
		db.Model(&PrivAuditAlert{}).Where("role_id = ? AND status = ?", rRace.ID, AlertStatusOpen).Count(&openAlertCnt)
		if openAlertCnt > 0 && finalRole.Status == RoleStatusOpen {
			t.Fatalf("round %d: invariant violated! role is 正常开放 while %d open critical alert exists", round, openAlertCnt)
		}
	}

	// 4. 验证全部审批/核销/解封事务内首条无锁 meta 已移出事务外，且 pendingCnt / openAlerts 均携带 FOR UPDATE 当前读
	lockDB := openTestDB(t)
	seedPlantsAndUsers(t, lockDB)
	var mutatingInTx atomic.Bool
	_ = lockDB.Callback().Create().Before("gorm:create").Register("t84:pg_mark_create", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			mutatingInTx.Store(true)
		}
	})
	_ = lockDB.Callback().Update().Before("gorm:update").Register("t84:pg_mark_update", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx {
			mutatingInTx.Store(true)
		}
	})
	_ = lockDB.Callback().Query().Before("gorm:query").Register("t84:pg_check_for_update", func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); !inTx {
			return
		}
		if mutatingInTx.Load() {
			return // 仅最终写后 First(&updated) 回读无锁
		}
		c, ok := tx.Statement.Clauses["FOR"]
		if !ok {
			t.Errorf("unlocked SELECT/COUNT inside transaction before mutation on table %s", tx.Statement.Table)
			return
		}
		if lk, ok := c.Expression.(clause.Locking); !ok || lk.Strength != "UPDATE" {
			t.Errorf("expected FOR UPDATE inside transaction on table %s, got %+v", tx.Statement.Table, c.Expression)
		}
	})

	lRole := seedRole(t, lockDB, 1, "ROLE-AST-LOCK", 6, 2)
	lg1 := PrivGrantReq{
		PlantID: 1, RoleID: lRole.ID, GrantNo: "GRT-AST-1", GranteeName: "Bob", GranteeUID: 12,
		DurationHours: 2, Reason: "锁校验1", Creator: "Alice", CreatorUserID: 11,
	}
	mutatingInTx.Store(false)
	if err := CreateGrant(lockDB, []uint{1}, &lg1); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := ApproveGrant(lockDB, lg1.ID, []uint{1}, "Carol", 13, now); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := RevokeGrant(lockDB, lg1.ID, []uint{1}, "Carol", 13, now); err != nil {
		t.Fatal(err)
	}
	lg2 := PrivGrantReq{
		PlantID: 1, RoleID: lRole.ID, GrantNo: "GRT-AST-2", GranteeName: "Bob", GranteeUID: 12,
		DurationHours: 2, Reason: "锁校验2", Creator: "Alice", CreatorUserID: 11,
	}
	mutatingInTx.Store(false)
	if err := CreateGrant(lockDB, []uint{1}, &lg2); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := RejectGrant(lockDB, lg2.ID, []uint{1}, "Carol", 13, now); err != nil {
		t.Fatal(err)
	}
	lAlert := PrivAuditAlert{
		PlantID: 1, RoleID: lRole.ID, AlertNo: "ALT-AST-1", Severity: SeverityCritical,
		CmdSummary: "熔断锁校验", Reporter: "Dave", ReporterUserID: 14,
	}
	mutatingInTx.Store(false)
	if err := CreateAlert(lockDB, []uint{1}, &lAlert, now); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := CloseAlert(lockDB, lAlert.ID, []uint{1}, "Carol", 13, now); err != nil {
		t.Fatal(err)
	}
	lUnf1 := RoleUnfreezeReq{
		PlantID: 1, RoleID: lRole.ID, ReqNo: "UNF-AST-1", AuditReportNo: "RPT-AST-1",
		Creator: "Alice", CreatorUserID: 11,
	}
	mutatingInTx.Store(false)
	if err := CreateUnfreeze(lockDB, []uint{1}, &lUnf1); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := RejectUnfreeze(lockDB, lUnf1.ID, []uint{1}, "Erin", 15, now); err != nil {
		t.Fatal(err)
	}
	lUnf2 := RoleUnfreezeReq{
		PlantID: 1, RoleID: lRole.ID, ReqNo: "UNF-AST-2", AuditReportNo: "RPT-AST-2",
		Creator: "Alice", CreatorUserID: 11,
	}
	mutatingInTx.Store(false)
	if err := CreateUnfreeze(lockDB, []uint{1}, &lUnf2); err != nil {
		t.Fatal(err)
	}
	mutatingInTx.Store(false)
	if _, err := ApproveUnfreeze(lockDB, lUnf2.ID, []uint{1}, "Erin", 15, now); err != nil {
		t.Fatal(err)
	}
}
