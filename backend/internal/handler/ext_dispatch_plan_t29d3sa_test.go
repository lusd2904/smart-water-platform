package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func t29d3saPreparePlan(t *testing.T, db *gorm.DB, status string, submitterID uint, countersignDepts string) t29d3Plan {
	t.Helper()
	var plan t29d3Plan
	err := db.Where("plant_id = ? AND plan_type = ?", 1, t29d3PlanPreLower).First(&plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		plan = t29d3Plan{Code: "T29-D3SA-TEST", PlanKey: "T29-D3SA-TEST", Version: 1, PlantID: 1, Name: "职责分离测试方案", PlanType: t29d3PlanPreLower, TargetType: "pump", TargetID: 11, ApprovalStatus: status, Source: t29d3SrcSeed, IsDemo: true}
		if err := db.Create(&plan).Error; err != nil {
			t.Fatal(err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&plan).Updates(map[string]any{
		"approval_status":   status,
		"submitted_by_id":   submitterID,
		"countersign_depts": countersignDepts,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&plan, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	return plan
}

func t29d3saApproveRouter(t *testing.T, db *gorm.DB, h *H) *gin.Engine {
	t.Helper()
	if err := db.AutoMigrate(&BizAuditLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&BizRolePerm{RoleCode: "approver", Menus: "order", Buttons: t29d3BtnPlanApprove, DataScope: "subtree"}).Error; err != nil {
		t.Fatal(err)
	}
	return t29d3NewRouter(h, "approver", 2, []uint{1})
}

func TestT29d3saSubmitterCannotCountersignApproveOrActivate(t *testing.T) {
	cases := []struct {
		name, status, suffix string
		depts                string
		body                 any
	}{
		{"countersign", t29d3StatusCountersign, "/countersign", "调度中心", map[string]any{"department": "调度中心", "decision": "agree"}},
		{"approve", t29d3StatusPendingReview, "/approve", "", map[string]any{"decision": "approve"}},
		{"reject", t29d3StatusPendingReview, "/approve", "", map[string]any{"decision": "reject"}},
		{"activate", t29d3StatusApproved, "/activate", "", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := t29d3TestDB(t)
			t29d3SeedFixture(t, db)
			if err := db.AutoMigrate(&BizAuditLog{}); err != nil {
				t.Fatal(err)
			}
			plan := t29d3saPreparePlan(t, db, tc.status, 1, tc.depts)
			r := t29d3NewRouter(&H{DB: db}, "admin", 1, []uint{1})
			path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(plan.ID) + tc.suffix
			w := t29d3DoReq(r, http.MethodPost, path, tc.body)
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "无操作权限：不能审批本人提交的方案") {
				t.Fatalf("提交人 %s 应返回精确的 403 职责分离错误，实际 %d：%s", tc.name, w.Code, w.Body.String())
			}
			var audit BizAuditLog
			if err := db.Where("path = ? AND status = ?", path, http.StatusForbidden).First(&audit).Error; err != nil {
				t.Fatalf("被拒绝的 %s 请求应写入审计：%v", tc.name, err)
			}
		})
	}
}

func TestT29d3saMigrationAddsUnknownSubmitterColumn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "legacy.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec("CREATE TABLE dr_dispatch_plans (id INTEGER PRIMARY KEY, code TEXT, plan_key TEXT, version INTEGER, plant_id INTEGER, name TEXT, plan_type TEXT, approval_status TEXT, created_at DATETIME, updated_at DATETIME)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO dr_dispatch_plans (id, code, plan_key, version, plant_id, name, plan_type, approval_status) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", 1, "T29-D3SA-LEGACY", "T29-D3SA-LEGACY", 1, 1, "历史方案", t29d3PlanPreLower, t29d3StatusPendingReview).Error; err != nil {
		t.Fatal(err)
	}
	(&H{DB: db}).t29d3Migrate()
	if !db.Migrator().HasColumn(&t29d3Plan{}, "SubmittedByID") {
		t.Fatal("AutoMigrate should add submitted_by_id for existing plans")
	}
	var migrated t29d3Plan
	if err := db.First(&migrated, 1).Error; err != nil {
		t.Fatal(err)
	}
	if migrated.SubmittedByID != 0 {
		t.Fatalf("legacy submitted_by_id should default to unknown 0, got %d", migrated.SubmittedByID)
	}
}

func TestT29d3saAnotherApproverCanApproveAndSubmitterIDIsReturned(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3saApproveRouter(t, db, h)
	plan := t29d3saPreparePlan(t, db, t29d3StatusPendingReview, 1, "")
	path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(plan.ID) + "/approve"
	w := t29d3DoReq(r, http.MethodPost, path, map[string]any{"decision": "approve"})
	if w.Code != http.StatusOK {
		t.Fatalf("另一位持审批权限的用户应可审批，实际 %d：%s", w.Code, w.Body.String())
	}
	data := t29d3DecodeData(t, w)
	if data["approvalStatus"] != t29d3StatusApproved || data["submittedById"] != float64(1) {
		t.Fatalf("审批结果或提交人 ID 错误：%v", data)
	}
	var approval t29d3PlanApproval
	if err := db.Where("plan_id = ? AND action = ?", plan.ID, "approve").First(&approval).Error; err != nil {
		t.Fatal(err)
	}
	if approval.ActorID != 2 {
		t.Fatalf("审批记录应以用户 ID 标识另一位审批人 2，实际 %d", approval.ActorID)
	}

	listResp := t29d3DoReq(t29d3NewRouter(h, "admin", 1, []uint{1}), http.MethodGet, "/api/biz/order/dispatch/plans", nil)
	if listResp.Code != http.StatusOK {
		t.Fatalf("列表查询失败：%d %s", listResp.Code, listResp.Body.String())
	}
	var listData map[string]any
	if err := json.Unmarshal(listResp.Body.Bytes(), &listData); err != nil {
		t.Fatal(err)
	}
	rows := listData["data"].(map[string]any)["list"].([]any)
	found := false
	for _, row := range rows {
		item := row.(map[string]any)
		if item["id"] == float64(plan.ID) {
			found = item["submittedById"] == float64(1)
		}
	}
	if !found {
		t.Fatalf("列表必须返回方案 %d 的 submittedById=1", plan.ID)
	}
	detailResp := t29d3DoReq(t29d3NewRouter(h, "admin", 1, []uint{1}), http.MethodGet, "/api/biz/order/dispatch/plans/"+t29d3UintStr(plan.ID), nil)
	if detailResp.Code != http.StatusOK {
		t.Fatalf("详情查询失败：%d %s", detailResp.Code, detailResp.Body.String())
	}
	var detailData map[string]any
	if err := json.Unmarshal(detailResp.Body.Bytes(), &detailData); err != nil {
		t.Fatal(err)
	}
	if detailData["data"].(map[string]any)["plan"].(map[string]any)["submittedById"] != float64(1) {
		t.Fatalf("详情必须返回 submittedById=1：%s", detailResp.Body.String())
	}
}

func TestT29d3saUnknownLegacySubmitterAllowsApprovalWithAuditComment(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	r := t29d3saApproveRouter(t, db, h)
	plan := t29d3saPreparePlan(t, db, t29d3StatusPendingReview, 0, "")
	w := t29d3DoReq(r, http.MethodPost, "/api/biz/order/dispatch/plans/"+t29d3UintStr(plan.ID)+"/approve", map[string]any{"decision": "approve"})
	if w.Code != http.StatusOK {
		t.Fatalf("提交人未知的历史方案应允许审批，实际 %d：%s", w.Code, w.Body.String())
	}
	var approval t29d3PlanApproval
	if err := db.Where("plan_id = ? AND action = ?", plan.ID, "approve").First(&approval).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(approval.Comment, "提交人未知，未做职责分离校验") {
		t.Fatalf("历史方案审批记录应标注职责分离未校验，实际备注 %q", approval.Comment)
	}
}

func TestT29d3saTransactionGuardRejectsSelfApproval(t *testing.T) {
	db := t29d3TestDB(t)
	t29d3SeedFixture(t, db)
	plan := t29d3saPreparePlan(t, db, t29d3StatusPendingReview, 1, "")
	err := t29d3ChangePlanEvent(db, &plan, map[string]any{"approval_status": t29d3StatusApproved}, "approve", "", "approve", t29d3ActorInfo{id: 1, name: "admin", role: "admin"}, "审批通过")
	if !errors.Is(err, t29d3saErrSelfApproval) {
		t.Fatalf("事务内职责分离校验应拒绝提交人本人，实际错误=%v", err)
	}
	var after t29d3Plan
	if err := db.First(&after, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.ApprovalStatus != t29d3StatusPendingReview {
		t.Fatalf("事务内职责分离拒绝后状态不应改变，实际=%s", after.ApprovalStatus)
	}
}
