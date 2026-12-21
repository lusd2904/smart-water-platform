package supplymodel

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:supplymodel_"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
func TestHazenWilliamsAndOnlineGate(t *testing.T) {
	loss := HazenWilliamsHeadLoss(1000, 0.02, 400, 130)
	if loss <= 0 {
		t.Fatal("水头损失应为正")
	}
	m := HydModel{GISSnapshotVersion: "GIS-v1", CalibrationStatus: "qualified", CalibrationRMSE: 0.8, RMSELimit: 1}
	if !OnlineEligible(m) {
		t.Fatal("合格模型应可在线")
	}
	m.GISSnapshotVersion = ""
	if OnlineEligible(m) {
		t.Fatal("没有 GIS 快照不得在线")
	}
}
func TestCalculateHydraulicRMSE(t *testing.T) {
	obs1, obs2 := 30.0, 29.0
	nodes := []HydNode{{NodeCode: "A", IsSource: true, ObservedHeadM: &obs1}, {NodeCode: "B", ObservedHeadM: &obs2}}
	pipes := []HydPipe{{Base: model.Base{ID: 1}, UpstreamNode: "A", DownstreamNode: "B", LengthM: 100, DiameterMM: 400, FlowM3S: 0.01, Roughness: 130, Status: "open"}}
	r := CalculateHydraulic(HydModel{}, nodes, pipes, "calibration")
	if len(r.Pressures) != 2 || r.RMSE <= 0 {
		t.Fatalf("水力求解应仅以源节点作边界并算出非零 RMSE: %#v", r)
	}
}
func TestPolishDemoDataEmptyGuardAndIdempotent(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Plant{}); err != nil {
		t.Fatal(err)
	}
	p := model.Plant{Name: "演示厂站", BizType: "water_supply"}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n, runs, subs int64
	if err := db.Model(&HydModel{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&HydRun{}).Count(&runs).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&DQSubscription{}).Count(&subs).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 || runs != 1 || subs != 2 {
		t.Fatalf("演示数据未幂等或缺失: models=%d runs=%d subs=%d", n, runs, subs)
	}
}
func TestQueryPlantScopeForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); c.Next() })
	RegisterRoutes(r.Group("/"), db)
	for _, path := range []string{"/runs?plantId=2", "/overview?plantId=2", "/dq/samples?plantId=2", "/dq/subscriptions?plantId=2", "/dq/overview?plantId=2", "/runs?plantId=invalid"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		r.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("%s 应返回 403，得到 %d: %s", path, w.Code, w.Body.String())
		}
	}
}
func TestPublishBlockedReturnsChinese400(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * 24 * time.Hour)
	n := DQNetwork{PlantID: 1, NetworkCode: "N1", FlushCycleDays: 1, SampleCycleDays: 1, FlushCompleted: true, LastFlushAt: &old}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: []uint{1}}); c.Next() })
	RegisterRoutes(r.Group("/"), db)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/dq/networks/1/publish", nil)
	r.ServeHTTP(w, req)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "超期") {
		t.Fatalf("门禁响应异常: %d %s", w.Code, w.Body.String())
	}
}
