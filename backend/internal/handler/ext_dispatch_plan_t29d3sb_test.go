package handler

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func t29d3sbWriteReq(name string) t29d3PlanWriteReq {
	return t29d3PlanWriteReq{
		PlantID: 1, Name: name, PlanType: t29d3PlanPreLower, TargetType: "pump", TargetID: 11, TargetName: "平江一号提升泵站",
		Triggers:     []t29d3TriggerCond{{Metric: "rain6hMm", Op: "gte", Threshold: t29d3F64Ptr(10), Required: true}},
		TargetValues: t29d3TargetValues{TargetLevelM: t29d3F64Ptr(1.5)},
	}
}

func t29d3sbTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := t29d3TestDB(t)
	if err := db.AutoMigrate(&BizAuditLog{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func t29d3sbCreateEditSubmit(t *testing.T) (*gorm.DB, *H, uint, *gin.Engine, *gin.Engine, *gin.Engine) {
	t.Helper()
	db := t29d3sbTestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	a := t29d3NewRouter(h, "admin", 1, []uint{1})
	b := t29d3NewRouter(h, "admin", 2, []uint{1})
	c := t29d3NewRouter(h, "admin", 3, []uint{1})
	created := t29d3DoReq(a, http.MethodPost, "/api/biz/order/dispatch/plans", t29d3sbWriteReq("初始方案"))
	if created.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", created.Code, created.Body.String())
	}
	id := uint(t29d3DecodeData(t, created)["id"].(float64))
	path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(id)
	edited := t29d3DoReq(b, http.MethodPut, path, t29d3sbWriteReq("B 修改的方案"))
	if edited.Code != http.StatusOK {
		t.Fatalf("edit failed: %d %s", edited.Code, edited.Body.String())
	}
	var plan t29d3Plan
	if err := db.First(&plan, id).Error; err != nil {
		t.Fatal(err)
	}
	if plan.LastEditedByID != 2 || plan.LastEditedBy != "运行班组" {
		t.Fatalf("last editor not recorded atomically: id=%d name=%q", plan.LastEditedByID, plan.LastEditedBy)
	}
	submitted := t29d3DoReq(a, http.MethodPost, path+"/submit", nil)
	if submitted.Code != http.StatusOK {
		t.Fatalf("submit failed: %d %s", submitted.Code, submitted.Body.String())
	}
	return db, h, id, a, b, c
}

func TestT29d3sbLastEditorCannotApprove(t *testing.T) {
	_, _, id, _, b, c := t29d3sbCreateEditSubmit(t)
	path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(id) + "/approve"
	blocked := t29d3DoReq(b, http.MethodPost, path, map[string]any{"decision": "approve"})
	if blocked.Code != http.StatusForbidden || !strings.Contains(blocked.Body.String(), "不能审批本人最近编辑的方案") {
		t.Fatalf("last editor approval must return 403 with clear reason: %d %s", blocked.Code, blocked.Body.String())
	}
	approved := t29d3DoReq(c, http.MethodPost, path, map[string]any{"decision": "approve"})
	if approved.Code != http.StatusOK {
		t.Fatalf("independent approver should succeed: %d %s", approved.Code, approved.Body.String())
	}
}

func TestT29d3sbSubmitterAndLastEditorBothBlocked(t *testing.T) {
	_, _, id, a, b, c := t29d3sbCreateEditSubmit(t)
	path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(id) + "/approve"
	for _, tc := range []struct {
		name   string
		router *gin.Engine
		reason string
	}{
		{"submitter", a, "不能审批本人提交的方案"},
		{"last editor", b, "不能审批本人最近编辑的方案"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := t29d3DoReq(tc.router, http.MethodPost, path, map[string]any{"decision": "approve"})
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), tc.reason) {
				t.Fatalf("expected 403 containing %q, got %d %s", tc.reason, w.Code, w.Body.String())
			}
		})
	}
	approved := t29d3DoReq(c, http.MethodPost, path, map[string]any{"decision": "approve"})
	if approved.Code != http.StatusOK {
		t.Fatalf("independent approver should succeed: %d %s", approved.Code, approved.Body.String())
	}
}

func TestT29d3sbSubmitterAndCrossPlantGuardsRemain(t *testing.T) {
	db := t29d3sbTestDB(t)
	t29d3SeedFixture(t, db)
	plan := t29d3saPreparePlan(t, db, t29d3StatusPendingReview, 1, "")
	path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(plan.ID) + "/approve"
	self := t29d3DoReq(t29d3NewRouter(&H{DB: db}, "admin", 1, []uint{1}), http.MethodPost, path, map[string]any{"decision": "approve"})
	if self.Code != http.StatusForbidden || !strings.Contains(self.Body.String(), "不能审批本人提交的方案") {
		t.Fatalf("submitter self approval guard regressed: %d %s", self.Code, self.Body.String())
	}
	foreign := t29d3DoReq(t29d3NewRouter(&H{DB: db}, "admin", 3, []uint{2}), http.MethodPost, path, map[string]any{"decision": "approve"})
	if foreign.Code == http.StatusOK {
		t.Fatalf("cross-plant access must remain denied: %d %s", foreign.Code, foreign.Body.String())
	}
}

func TestT29d3sbCannotEditDuringApproval(t *testing.T) {
	db := t29d3sbTestDB(t)
	t29d3SeedFixture(t, db)
	h := &H{DB: db}
	a := t29d3NewRouter(h, "admin", 1, []uint{1})
	b := t29d3NewRouter(h, "admin", 2, []uint{1})
	created := t29d3DoReq(a, http.MethodPost, "/api/biz/order/dispatch/plans", t29d3sbWriteReq("待审批方案"))
	if created.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", created.Code, created.Body.String())
	}
	id := uint(t29d3DecodeData(t, created)["id"].(float64))
	path := "/api/biz/order/dispatch/plans/" + t29d3UintStr(id)
	submitted := t29d3DoReq(a, http.MethodPost, path+"/submit", nil)
	if submitted.Code != http.StatusOK {
		t.Fatalf("submit failed: %d %s", submitted.Code, submitted.Body.String())
	}
	edit := t29d3DoReq(b, http.MethodPut, path, t29d3sbWriteReq("审批期间修改"))
	if edit.Code != http.StatusBadRequest || !strings.Contains(edit.Body.String(), "仅草稿或已驳回状态") {
		t.Fatalf("approval phase must reject content edits: %d %s", edit.Code, edit.Body.String())
	}
}
