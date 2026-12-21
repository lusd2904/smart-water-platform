package occhealth

import (
	"bytes"
	"encoding/json"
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
	db, e := gorm.Open(sqlite.Open("file:occhealth_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Plant{}, &model.User{}); e != nil {
		t.Fatal(e)
	}
	return db
}
func addPlant(t *testing.T, db *gorm.DB) uint {
	t.Helper()
	p := model.Plant{Name: t.Name()}
	if e := db.Create(&p).Error; e != nil {
		t.Fatal(e)
	}
	return p.ID
}
func TestMonitorLocksAndFutureTimeRules(t *testing.T) {
	db := testDB(t)
	pid := addPlant(t, db)
	post := HazardPost{PlantID: pid, PostCode: "P1", PostName: "加氯岗", HazardFactor: "氯气", LimitVal: 1, Status: "正常受控"}
	if e := db.Create(&post).Error; e != nil {
		t.Fatal(e)
	}
	future := time.Now().Add(24 * time.Hour)
	bad := EnvMonitor{PlantID: pid, PostID: post.ID, MonitorNo: "M1", MeasuredVal: 2, SampledAt: &future, Monitor: "甲", MonitorUserID: 1}
	if e := createMonitor(db, []uint{pid}, &bad); e == nil {
		t.Fatal("引擎应拒绝未来采样时间")
	}
	var h Handler
	h.DB = db
	gin.SetMode(gin.TestMode)
	if e := db.Create(&model.User{Base: model.Base{ID: 2}, Username: "monitor", Name: "监测员"}).Error; e != nil {
		t.Fatal(e)
	}
	r := gin.New()
	r.POST("/monitors", func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{UserID: 2, Role: "user", PlantIDs: []uint{pid}})
		h.createMonitor(c)
	})
	body, _ := json.Marshal(EnvMonitor{PlantID: pid, PostID: post.ID, MonitorNo: "M2", MeasuredVal: 2, SampledAt: &future, Monitor: ""})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/monitors", bytes.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("客户端未来时间应被覆盖: %d %s", w.Code, w.Body.String())
	}
	var got EnvMonitor
	if e := db.Where("monitor_no = ?", "M2").First(&got).Error; e != nil {
		t.Fatal(e)
	}
	if got.Passed || got.SampledAt == nil || got.SampledAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("服务端结果/时间错误: %+v", got)
	}
	if e := db.First(&post, post.ID).Error; e != nil {
		t.Fatal(e)
	}
	if post.Status != "超标整改" || post.LastExceedAt == nil {
		t.Fatalf("超标未锁定岗位: %+v", post)
	}
}
func TestPostUnlockRequiresLaterRetestAndDifferentActor(t *testing.T) {
	db := testDB(t)
	pid := addPlant(t, db)
	badAt := time.Now().Add(-3 * time.Hour)
	p := HazardPost{PlantID: pid, PostCode: "P", Status: "超标整改", LastExceedAt: &badAt}
	db.Create(&p)
	bad := EnvMonitor{PlantID: pid, PostID: p.ID, Passed: false, SampledAt: &badAt, Monitor: "甲", MonitorUserID: 1}
	db.Create(&bad)
	early := EnvMonitor{PlantID: pid, PostID: p.ID, Passed: true, SampledAt: ptr(badAt.Add(-time.Minute)), Monitor: "乙", MonitorUserID: 2}
	db.Create(&early)
	if e := unlockPost(db, []uint{pid}, p.ID, 3, "丙"); e == nil {
		t.Fatal("早于超标记录的复测不可解锁")
	}
	late := EnvMonitor{PlantID: pid, PostID: p.ID, Passed: true, SampledAt: ptr(badAt.Add(time.Minute)), Monitor: "甲", MonitorUserID: 1}
	db.Create(&late)
	if e := unlockPost(db, []uint{pid}, p.ID, 1, "甲"); e == nil {
		t.Fatal("同一监测人不可审批")
	}
	if e := unlockPost(db, []uint{pid}, p.ID, 4, "丁"); e != nil {
		t.Fatal(e)
	}
}
func TestExamLockAndReviewUnlock(t *testing.T) {
	db := testDB(t)
	pid := addPlant(t, db)
	p := HazardPost{PlantID: pid, PostCode: "P"}
	db.Create(&p)
	at := time.Now().Add(-48 * time.Hour)
	locked := MedicalExam{PlantID: pid, PostID: p.ID, ExamNo: "E1", EmployeeName: "张三", EmployeeCode: "A1", ExamType: "在岗期间", Conclusion: "职业禁忌症", ExaminedAt: &at, Registrar: "甲", RegistrarUserID: 10}
	if e := createExam(db, []uint{pid}, &locked); e != nil {
		t.Fatal(e)
	}
	if locked.Qualification != "锁定调离" {
		t.Fatalf("禁忌症未锁定: %+v", locked)
	}
	re := MedicalExam{PlantID: pid, PostID: p.ID, ExamNo: "E2", EmployeeName: "张三", EmployeeCode: "A1", ExamType: "复查", Conclusion: "正常", Qualification: "允许上岗", ExaminedAt: ptr(at.Add(time.Hour)), Registrar: "乙", RegistrarUserID: 11}
	db.Create(&re)
	if e := unlockExam(db, []uint{pid}, locked.ID, 11, "乙"); e == nil {
		t.Fatal("复查登记人不能解禁")
	}
	if e := unlockExam(db, []uint{pid}, locked.ID, 12, "丙"); e != nil {
		t.Fatal(e)
	}
}
func TestPPEExpiryAndConcurrentIssue(t *testing.T) {
	db := testDB(t)
	pid := addPlant(t, db)
	expired := time.Now().Add(-time.Hour)
	p := PPEIssue{PlantID: pid, EquipmentCode: "EX", EquipmentName: "防毒面具", StockQty: 2, ExpiryDate: &expired}
	if e := replenishPPE(db, []uint{pid}, &p); e != nil {
		t.Fatal(e)
	}
	if p.Status != "已过期" {
		t.Fatal(p.Status)
	}
	log := PPEIssueLog{PlantID: pid, PPEIssueID: p.ID, Qty: 1, EmployeeName: "员工"}
	if e := issuePPE(db, []uint{pid}, &log); e == nil {
		t.Fatal("过期装备不可发放")
	}
	p2 := PPEIssue{PlantID: pid, EquipmentCode: "OK", EquipmentName: "检测仪", StockQty: 1}
	if e := replenishPPE(db, []uint{pid}, &p2); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := issuePPE(db, []uint{pid}, &PPEIssueLog{PlantID: pid, PPEIssueID: p2.ID, IssueNo: string(rune('a' + i)), EmployeeName: "员工", Qty: 1})
			if e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	var out PPEIssue
	db.First(&out, p2.ID)
	if ok != 1 || out.StockQty != 0 {
		t.Fatalf("并发超发: 成功%d 库存%d", ok, out.StockQty)
	}
	if e := replenishPPE(db, []uint{pid}, &PPEIssue{PlantID: pid, EquipmentCode: "EX2", EquipmentName: "装备", StockQty: 4, ExpiryDate: &expired}); e != nil {
		t.Fatal(e)
	}
}
func TestPlantScopeAndDemoIdempotence(t *testing.T) {
	db := testDB(t)
	pid := addPlant(t, db)
	p := HazardPost{PlantID: pid, PostCode: "P", PostName: "岗", HazardFactor: "粉尘", LimitVal: 1}
	db.Create(&p)
	if e := createMonitor(db, []uint{pid + 100}, &EnvMonitor{PlantID: pid, PostID: p.ID, MeasuredVal: 1}); e == nil {
		t.Fatal("跨厂站写入应拒绝")
	}
	var h Handler
	h.DB = db
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/posts", func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{Role: "user", PlantIDs: nil}); h.listPosts(c) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/posts", nil))
	if w.Code != 403 {
		t.Fatalf("空权限应拒绝: %d", w.Code)
	}
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := PolishDemoData(db); e != nil {
			t.Fatal(e)
		}
	}
	var n int64
	db.Model(&HazardPost{}).Where("post_code = ?", "HSE-CHL-01").Count(&n)
	if n != 1 {
		t.Fatalf("重复调用未幂等: %d", n)
	}
}
func ptr(t time.Time) *time.Time { return &t }
