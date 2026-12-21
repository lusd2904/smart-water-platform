package draincarbon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"strconv"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 2; i++ {
		if e = db.Create(&model.Plant{OrgID: uint(i), Name: "演示厂站"}).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func request(t *testing.T, r *gin.Engine, method, path string, body any) int {
	return requestAs(t, r, method, path, body, 11)
}
func requestAs(t *testing.T, r *gin.Engine, method, path string, body any, user uint) int {
	t.Helper()
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	q := httptest.NewRequest(method, path, bytes.NewReader(b))
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("X-Test-User", fmt.Sprint(user))
	r.ServeHTTP(w, q)
	return w.Code
}
func TestDrainCarbonHTTPAndDemo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	for _, m := range []any{&LIDRecord{}, &TraceCase{}, &MRVRecord{}, &CredentialLock{}} {
		var n int64
		if e := db.Model(m).Count(&n).Error; e != nil || n < 3 {
			t.Fatalf("演示数据不足：%T %d %v", m, n, e)
		}
	}
	var before, after int64
	db.Model(&LIDRecord{}).Count(&before)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	db.Model(&LIDRecord{}).Count(&after)
	if before != after {
		t.Fatal("演示数据未保持幂等")
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		user, _ := strconv.ParseUint(c.GetHeader("X-Test-User"), 10, 32)
		c.Set("sw.scope", &middleware.Scope{UserID: uint(user), PlantIDs: []uint{1}})
		c.Next()
	})
	Register(r.Group("/biz/t61-drain-carbon"), db)
	for _, path := range []string{"lid", "trace", "mrv"} {
		if s := request(t, r, "GET", "/biz/t61-drain-carbon/"+path, nil); s != 200 {
			t.Fatalf("GET %s: %d", path, s)
		}
		if s := request(t, r, "GET", "/biz/t61-drain-carbon/"+path+"?plantId=2", nil); s != 403 {
			t.Fatalf("厂站隔离失败：%s %d", path, s)
		}
	}
	lid := LIDRecord{PlantID: 1, Name: "测试花园", Kind: "雨水花园"}
	if s := request(t, r, "POST", "/biz/t61-drain-carbon/lid", lid); s != 200 {
		t.Fatalf("POST lid: %d", s)
	}
	db.Where("name = ?", lid.Name).First(&lid)
	lid.Status = "正常"
	if s := request(t, r, "PUT", "/biz/t61-drain-carbon/lid/"+itoa(lid.ID), lid); s != 200 {
		t.Fatalf("PUT lid: %d", s)
	}
	tr := TraceCase{PlantID: 1, Household: "测试排水户", Status: "AI初筛"}
	if s := request(t, r, "POST", "/biz/t61-drain-carbon/trace", tr); s != 200 {
		t.Fatalf("POST trace: %d", s)
	}
	db.Where("household = ?", tr.Household).First(&tr)
	tr.Status = "执法移交"
	if s := request(t, r, "PUT", "/biz/t61-drain-carbon/trace/"+itoa(tr.ID), tr); s != 400 {
		t.Fatalf("AI线索未复核仍可移交：%d", s)
	}
	tr.SampledAt = ptrTime(2026, 5, 1)
	tr.LabReport = "CMA-TEST"
	tr.ReviewerA = 0
	tr.ReviewerB = 0
	tr.Status = "已复核"
	if s := request(t, r, "PUT", "/biz/t61-drain-carbon/trace/"+itoa(tr.ID), tr); s != 200 {
		t.Fatalf("首签未登记：%d", s)
	}
	db.First(&tr, tr.ID)
	tr.Status = "已复核"
	if s := requestAs(t, r, "PUT", "/biz/t61-drain-carbon/trace/"+itoa(tr.ID), tr, 12); s != 200 {
		t.Fatalf("异人复核签名未登记：%d", s)
	}
	db.First(&tr, tr.ID)
	tr.Status = "执法移交"
	if s := request(t, r, "PUT", "/biz/t61-drain-carbon/trace/"+itoa(tr.ID), tr); s != 200 {
		t.Fatalf("双签记录未放行移交：%d", s)
	}
	a := MRVRecord{PlantID: 1, Period: "2026-06", Certificate: "唯一凭证", CertificateKind: "绿证", Credit: 1, Evidence: "凭证核验记录"}
	if s := request(t, r, "POST", "/biz/t61-drain-carbon/mrv", a); s != 200 {
		t.Fatalf("POST mrv: %d", s)
	}
	b := MRVRecord{PlantID: 1, Period: "2026-07", Certificate: "唯一凭证", CertificateKind: "绿证", Credit: 1, Evidence: "凭证核验记录"}
	if s := request(t, r, "POST", "/biz/t61-drain-carbon/mrv", b); s != 400 {
		t.Fatalf("重复凭证未拦截：%d", s)
	}
	var saved MRVRecord
	db.Where("period = ?", a.Period).First(&saved)
	saved.Locked = true
	db.Save(&saved)
	if s := request(t, r, "PUT", "/biz/t61-drain-carbon/mrv/"+itoa(saved.ID), saved); s != 400 {
		t.Fatalf("锁定MRV可修改：%d", s)
	}
	empty, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e := PolishDemoData(empty); e != nil {
		t.Fatal(e)
	}
	if empty.Migrator().HasTable("plants") {
		t.Fatal("空库不应创建厂站")
	}
	for _, m := range []any{&LIDRecord{}, &TraceCase{}, &MRVRecord{}, &CredentialLock{}} {
		if empty.Migrator().HasTable(m) {
			var n int64
			if e := empty.Model(m).Count(&n).Error; e == nil && n != 0 {
				t.Fatalf("无厂站库写入演示记录：%T", m)
			}
		}
	}
}
func itoa(n uint) string { return fmt.Sprint(n) }
