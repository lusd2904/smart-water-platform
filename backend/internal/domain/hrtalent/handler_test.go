package hrtalent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	mw "swplatform/internal/middleware"
)

func talentDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sql.Close() })
	return db
}

func TestTalentHTTPGates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := talentDatabase(t)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{7}}); c.Next() })
	Register(r.Group("/biz/t62-hr-talent"), db, false)
	call := func(method, path string, body any, want int) map[string]any {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/biz/t62-hr-talent"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s 返回%d：%s", method, path, w.Code, w.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out["data"] == nil {
			return nil
		}
		return out["data"].(map[string]any)
	}
	call("POST", "/shifts", gin.H{"plantId": 7, "personName": "无证人员", "jobName": "高压配电", "isSpecial": true, "startAt": time.Now().Format(time.RFC3339), "endAt": time.Now().Add(8 * time.Hour).Format(time.RFC3339)}, 400)
	call("POST", "/certificates", gin.H{"plantId": 7, "personName": "李强", "certificateType": "电工", "certificateNo": "D001", "issuingAuthority": "省应急管理厅", "validUntil": time.Now().AddDate(1, 0, 0).Format(time.RFC3339)}, 200)
	shift := call("POST", "/shifts", gin.H{"plantId": 7, "personName": "李强", "jobName": "高压配电", "isSpecial": true, "startAt": time.Now().Add(-8 * time.Hour).Format(time.RFC3339), "endAt": time.Now().Format(time.RFC3339)}, 200)
	id := int(shift["id"].(float64))
	call("POST", "/shifts", gin.H{"plantId": 7, "personName": "李强", "jobName": "低压配电", "isSpecial": true, "startAt": time.Now().Add(-2 * time.Hour).Format(time.RFC3339), "endAt": time.Now().Add(10 * time.Hour).Format(time.RFC3339)}, 400)
	allowance := call("POST", "/allowances", gin.H{"plantId": 7, "workOrderNo": "工单001", "workerName": "李强", "quantity": 3.2, "unitPrice": 12.345, "preparer": "甲", "reviewer": "乙"}, 200)
	if allowance["amount"] != 39.5 {
		t.Fatalf("金额未按规则舍入：%v", allowance["amount"])
	}
	call("POST", "/allowances", gin.H{"plantId": 7, "workOrderNo": "工单002", "workerName": "李强", "quantity": 1, "unitPrice": 10, "preparer": "甲", "reviewer": "甲"}, 400)
	call("GET", "/shifts?plantId=9", nil, 403)
	call("PUT", fmt.Sprintf("/shifts/%d", id), gin.H{"plantId": 9, "personName": "李强", "jobName": "高压配电", "isSpecial": true, "startAt": time.Now().Format(time.RFC3339), "endAt": time.Now().Add(time.Hour).Format(time.RFC3339)}, 403)
}

func TestTalentSchemaAndPolishIdempotence(t *testing.T) {
	db := talentDatabase(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE plants (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO plants (id) VALUES (7),(8),(9)").Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&Certificate{}, &Shift{}, &SkillAssessment{}, &PieceworkAllowance{}} {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n != 3 && n != 4 {
			t.Fatalf("%T 记录数异常：%d", m, n)
		}
	}
}
