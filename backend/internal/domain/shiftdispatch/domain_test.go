package shiftdispatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:shiftdispatch_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestRedFlagBlocksHandoverUntilDifferentReviewerCloses(t *testing.T) {
	db := testDB(t)
	e := createEscalation(db, &DutyEscalation{PlantID: 1, EscalationNo: "ES-1", Level: "红牌", Reason: "未执行", Creator: "甲", CreatorUserID: 1})
	if e != nil {
		t.Fatal(e)
	}
	if e = createHandover(db, &ShiftHandover{PlantID: 1, HandoverNo: "HO-1", ShiftCode: "早班", HandoverBy: "甲", HandoverUserID: 1}); e == nil {
		t.Fatal("红牌应阻断交班创建")
	}
	var esc DutyEscalation
	db.First(&esc)
	if e = closeEscalation(db, esc.ID, []uint{1}, "乙", "现场已核实并完成整改", 2); e != nil {
		t.Fatal(e)
	}
	if e = createHandover(db, &ShiftHandover{PlantID: 1, HandoverNo: "HO-2", ShiftCode: "早班", HandoverBy: "甲", HandoverUserID: 1}); e != nil {
		t.Fatal(e)
	}
	var row ShiftHandover
	db.Where("handover_no = ?", "HO-2").First(&row)
	if e = receiveHandover(db, row.ID, []uint{1}, "乙", 2); e != nil {
		t.Fatal(e)
	}
}
func TestBulletinDeadlineAndTimestampValidation(t *testing.T) {
	db := testDB(t)
	old := time.Now().Add(-time.Hour - 2*time.Minute)
	row := EventBulletin{PlantID: 1, BulletinNo: "EB-1", Stage: "初报", Severity: "重大", OccurredAt: &old, Title: "污染事件"}
	if e := createBulletin(db, &row); e != nil {
		t.Fatal(e)
	}
	if !row.Overdue || row.ReportedAt == nil {
		t.Fatalf("迟报未自动计算：%+v", row)
	}
	future := time.Now().Add(2 * time.Hour)
	if e := createBulletin(db, &EventBulletin{PlantID: 1, BulletinNo: "EB-2", Stage: "初报", Severity: "重大", OccurredAt: &future, Title: "未来"}); e == nil {
		t.Fatal("未来发生时间应拒绝")
	}
}
func TestDirectiveStateMachineAndConcurrentAdvance(t *testing.T) {
	db := testDB(t)
	row := DispatchDirective{PlantID: 1, DirectiveNo: "DD-1", TargetUnit: "运行班", Content: "检查", Issuer: "甲", IssuerUserID: 10}
	if e := createDirective(db, &row); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if acceptDirective(db, row.ID, []uint{1}, "乙", 20) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("成功签收次数=%d", success)
	}
	if e := finishDirective(db, row.ID, []uint{1}, "甲", 99); e == nil {
		t.Fatal("下达人不得核销")
	}
	if e := finishDirective(db, row.ID, []uint{1}, "丙", 30); e != nil {
		t.Fatal(e)
	}
	if e := acceptDirective(db, row.ID, []uint{1}, "乙", 20); e == nil {
		t.Fatal("完成后不得回退")
	}
}
func TestScopeCrossPlantAndNilNonAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	db.Create(&ShiftHandover{PlantID: 2, HandoverNo: "HO-X"})
	for _, sc := range []*mw.Scope{{Role: "operator", PlantIDs: []uint{1}}, {Role: "operator", PlantIDs: nil}, nil} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/handovers?plantId=2", nil)
		if sc != nil {
			c.Set("sw.scope", sc)
		}
		h := Handler{DB: db}
		if _, e := h.query(c, &ShiftHandover{}); e == nil {
			t.Fatal("越权或空权限必须返回 403")
		} else {
			var re requestError
			if !errors.As(e, &re) || re.code != 403 {
				t.Fatalf("期望 403：%v", e)
			}
		}
	}
}
func TestDemoDataIdempotent(t *testing.T) {
	db := testDB(t)
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "水厂甲", ShortName: "甲"})
	db.Create(&model.Plant{OrgID: 2, Name: "水厂乙", ShortName: "乙"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&ShiftHandover{}, &EventBulletin{}, &DispatchDirective{}, &DutyEscalation{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		if n != 2 {
			t.Fatalf("%T records=%d", m, n)
		}
	}
}
func TestHTTPOverridesForgedBulletinReportedAt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := db.AutoMigrate(&model.User{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.User{Base: model.Base{ID: 531}, Username: "reporter", Name: "报告员"})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 531, Role: "operator", PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/api/biz/t75-shift-dispatch"), db)
	past := time.Now().Add(-2 * time.Hour)
	forged := time.Now().Add(-time.Minute)
	body, _ := json.Marshal(map[string]any{"plantId": 1, "bulletinNo": "HTTP-1", "stage": "初报", "severity": "重大", "occurredAt": past, "reportedAt": forged, "overdue": false, "title": "快报"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/biz/t75-shift-dispatch/bulletins", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("HTTP status %d: %s", rec.Code, rec.Body.String())
	}
	var got EventBulletin
	if e := db.Where("bulletin_no = ?", "HTTP-1").First(&got).Error; e != nil {
		t.Fatal(e)
	}
	if !got.Overdue || got.ReportedAt == nil || got.ReportedAt.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("reportedAt or overdue not server generated: %+v", got)
	}
}
