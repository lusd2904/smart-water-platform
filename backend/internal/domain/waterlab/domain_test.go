package waterlab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	return db
}
func seedPlants(t *testing.T, db *gorm.DB, ids ...uint) {
	t.Helper()
	for _, id := range ids {
		if err := db.Create(&model.Plant{Base: model.Base{ID: id}, OrgID: id + 100, Name: fmt.Sprintf("示范水厂%d", id)}).Error; err != nil {
			t.Fatal(err)
		}
	}
}
func router(db *gorm.DB, role string, ids []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &middleware.Scope{Role: role, PlantIDs: ids}); c.Next() })
	Register(r.Group("/biz/t63-source-protect"), db)
	return r
}
func request(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	return rec
}

func Test管理全厂站全流程与厂站筛选(t *testing.T) {
	db := testDB(t)
	seedPlants(t, db, 1, 2)
	zone := ProtectionZone{PlantID: 1, Name: "青源一级保护区", Level: "一级", IntakeStatus: "正常取水"}
	if err := db.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	r := router(db, "admin", nil)
	for _, path := range []string{"zones", "patrols", "pollutions", "samples"} {
		if got := request(r, "GET", "/biz/t63-source-protect/"+path+"?plantId=1", nil).Code; got != 200 {
			t.Fatalf("管理员查询%s失败，状态码%d", path, got)
		}
	}
	if got := request(r, "GET", "/biz/t63-source-protect/zones?plantId=2", nil).Code; got != 200 {
		t.Fatalf("管理员可筛选任意厂站，状态码%d", got)
	}
	if got := request(r, "POST", "/biz/t63-source-protect/patrols", map[string]any{"plantId": 1, "zoneId": zone.ID, "issueNo": "巡查-甲", "finding": "一级保护区违法施工", "violation": true}).Code; got != 200 {
		t.Fatalf("管理员新增巡查失败，状态码%d", got)
	}
	var patrol PatrolIssue
	if err := db.Order("id desc").First(&patrol).Error; err != nil {
		t.Fatal(err)
	}
	if got := request(r, "PUT", fmt.Sprintf("/biz/t63-source-protect/patrols/%d/close", patrol.ID), map[string]any{"enforceOrderNo": "执法-2026-01", "verifyConclusion": "现场复核已完成"}).Code; got != 200 {
		t.Fatalf("管理员销号失败，状态码%d", got)
	}
	incident := PollutionIncident{PlantID: 1, ZoneID: zone.ID, IncidentNo: "应急-甲", Pollutant: "浊度", MeasuredVal: 2, LimitVal: 1, FlowM3H: 100, Chemical: "活性炭", RiskLevel: "高", ReportedBy: "报告人甲", ExceedRatio: 999, SuggestedDoseKgH: 999, Status: "客户端伪造"}
	if err := createPollution(db, &incident); err != nil {
		t.Fatal(err)
	}
	if incident.ExceedRatio != 2 || incident.SuggestedDoseKgH != 2 || incident.Status != "处置中" {
		t.Fatalf("服务端未重算污染参数：%+v", incident)
	}
	for _, tester := range []string{"化验员甲", " 化验员乙 "} {
		sample := TraceSample{PlantID: 1, IncidentID: incident.ID, Tester: tester, MeasuredVal: .8, LimitVal: 1, Passed: false}
		if err := createSample(db, &sample); err != nil || !sample.Passed {
			t.Fatalf("合格复检未由服务端计算：%v", err)
		}
	}
	if got := request(r, "PUT", fmt.Sprintf("/biz/t63-source-protect/pollutions/%d/release", incident.ID), map[string]string{"releasedBy": "负责人乙"}).Code; got != 200 {
		t.Fatalf("管理员解封失败，状态码%d", got)
	}
	var updated ProtectionZone
	if err := db.First(&updated, zone.ID).Error; err != nil || updated.IntakeStatus != "正常取水" {
		t.Fatalf("解封后取水状态未恢复：%+v %v", updated, err)
	}
}

func Test受限厂站越权返回禁止(t *testing.T) {
	db := testDB(t)
	seedPlants(t, db, 1, 2)
	if err := db.Create(&ProtectionZone{PlantID: 2, Name: "南溪保护区", Level: "二级"}).Error; err != nil {
		t.Fatal(err)
	}
	r := router(db, "operator", []uint{1})
	if got := request(r, "GET", "/biz/t63-source-protect/zones?plantId=2", nil).Code; got != 403 {
		t.Fatalf("越权筛选应返回403，实际%d", got)
	}
	if got := request(r, "POST", "/biz/t63-source-protect/zones", map[string]any{"plantId": 2, "name": "越权保护区", "level": "一级"}).Code; got != 403 {
		t.Fatalf("越权新增应返回403，实际%d", got)
	}
}
func Test一级保护区违法销号门禁(t *testing.T) {
	db := testDB(t)
	seedPlants(t, db, 1)
	zone := ProtectionZone{PlantID: 1, Name: "一级保护区", Level: "一级"}
	if err := db.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	patrol := PatrolIssue{PlantID: 1, ZoneID: zone.ID, Violation: true, Status: "整改中"}
	if err := db.Create(&patrol).Error; err != nil {
		t.Fatal(err)
	}
	r := router(db, "admin", nil)
	if got := request(r, "PUT", fmt.Sprintf("/biz/t63-source-protect/patrols/%d/close", patrol.ID), map[string]string{}).Code; got != 400 {
		t.Fatalf("关键材料缺失应返回400，实际%d", got)
	}
}
func Test污染门禁忽略客户端字段并紧急停水(t *testing.T) {
	db := testDB(t)
	seedPlants(t, db, 7)
	zone := ProtectionZone{PlantID: 7, Name: "白鹭一级保护区", Level: "一级", IntakeStatus: "正常取水"}
	if err := db.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	row := PollutionIncident{PlantID: 7, ZoneID: zone.ID, MeasuredVal: 1.5, LimitVal: 1, FlowM3H: 100, Chemical: "高锰酸钾", RiskLevel: "高", ExceedRatio: 8, SuggestedDoseKgH: 999, Status: "已解封"}
	if err := createPollution(db, &row); err != nil {
		t.Fatal(err)
	}
	if row.ExceedRatio != 1.5 || row.SuggestedDoseKgH != .5 || row.Status != "处置中" {
		t.Fatalf("污染处置参数计算错误：%+v", row)
	}
	var got ProtectionZone
	if err := db.First(&got, zone.ID).Error; err != nil || got.IntakeStatus != "应急停水/切换备源" || got.ActiveIncidentID != row.ID {
		t.Fatalf("高风险事件未原子切换取水：%+v %v", got, err)
	}
}
func Test双人复检解封门禁与并发(t *testing.T) {
	db := testDB(t)
	seedPlants(t, db, 1)
	zone := ProtectionZone{PlantID: 1, Name: "饮用水保护区", Level: "二级", IntakeStatus: "应急停水/切换备源"}
	if err := db.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	incident := PollutionIncident{PlantID: 1, ZoneID: zone.ID, ReportedBy: "报告员", Status: "处置中"}
	if err := db.Create(&incident).Error; err != nil {
		t.Fatal(err)
	}
	first := TraceSample{PlantID: 1, IncidentID: incident.ID, Tester: "化验员甲", Passed: true}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := releasePollution(db, incident.ID, "报告员", []uint{1}); err == nil {
		t.Fatal("报告人不得自行解封")
	}
	if err := releasePollution(db, incident.ID, "负责人乙", []uint{1}); err == nil {
		t.Fatal("仅一名化验员时不得解封")
	}
	second := TraceSample{PlantID: 1, IncidentID: incident.ID, Tester: " 化验员甲 ", Passed: true}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	if err := releasePollution(db, incident.ID, "负责人乙", []uint{1}); err == nil {
		t.Fatal("同名化验员不得计为双人复检")
	}
	second.Tester = "化验员乙"
	if err := db.Save(&second).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if releasePollution(db, incident.ID, "负责人乙", []uint{1}) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("并发解封成功次数应为1，实际%d", ok)
	}
}
func Test演示数据无厂站不建表且独立幂等补齐(t *testing.T) {
	db := testDB(t)
	if err := db.Migrator().DropTable(&ProtectionZone{}, &PatrolIssue{}, &PollutionIncident{}, &TraceSample{}); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&ProtectionZone{}) {
		t.Fatal("无厂站时不应建立领域表")
	}
	for i := 0; i < 3; i++ {
		id := uint(i + 1)
		if err := db.Create(&model.Plant{OrgID: id + 100, Name: fmt.Sprintf("示范水厂%d", i+1)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		name  string
		model any
	}{{"保护区", &ProtectionZone{}}, {"巡查", &PatrolIssue{}}, {"污染事件", &PollutionIncident{}}, {"溯源样品", &TraceSample{}}} {
		var count int64
		if err := db.Model(item.model).Count(&count).Error; err != nil || count < 3 {
			t.Fatalf("%s记录不足3条：%d %v", item.name, count, err)
		}
	}
}
