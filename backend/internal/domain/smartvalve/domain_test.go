package smartvalve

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
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	if err := EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func testRouter(db *gorm.DB, role string, plants []uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sw.scope", &mw.Scope{Role: role, PlantIDs: plants})
		c.Next()
	})
	Register(r.Group("/"), db)
	return r
}

func testRequest(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func seedAssets(t *testing.T, db *gorm.DB) (ValveAsset, ValveAsset, ValveAsset) {
	t.Helper()
	assets := []ValveAsset{
		{PlantID: 1, AssetCode: "阀门-001", AssetName: "北区调压阀", AssetType: "调流调压阀", DesignPressureMPa: 1, Status: "正常运行"},
		{PlantID: 1, AssetCode: "消火栓-001", AssetName: "南门消火栓", AssetType: "市政消火栓", DesignPressureMPa: 0.6, Status: "正常运行"},
		{PlantID: 1, AssetCode: "消火栓-002", AssetName: "东门消火栓", AssetType: "市政消火栓", DesignPressureMPa: 0.6, Status: "正常运行"},
	}
	if err := db.Create(&assets).Error; err != nil {
		t.Fatal(err)
	}
	return assets[0], assets[1], assets[2]
}

func Test水锤红警锁阀并派单及告警分级(t *testing.T) {
	db := testDB(t)
	db.AutoMigrate(&model.Plant{})
	db.Create(&model.Plant{Name: "一厂"})
	asset, _, _ := seedAssets(t, db)
	r := testRouter(db, "admin", nil)
	if w := testRequest(r, "POST", "/hammer-events", HammerEvent{PlantID: 1, AssetID: asset.ID, EventNo: "水锤-001", PeakPressureMPa: 1.4, DurationSec: 2, Operator: "操作甲"}); w.Code != 200 {
		t.Fatalf("红警登记失败：%d %s", w.Code, w.Body)
	}
	var saved HammerEvent
	db.First(&saved)
	if saved.AlertLevel != "水锤红警" {
		t.Fatalf("告警级别错误：%s", saved.AlertLevel)
	}
	var locked ValveAsset
	db.First(&locked, asset.ID)
	if locked.Status != "水锤保护锁定" {
		t.Fatalf("资产未锁定：%s", locked.Status)
	}
	var order ValveWorkOrder
	if err := db.Where("order_type = ?", "水锤检修").First(&order).Error; err != nil || order.Status != "待处置" {
		t.Fatalf("红警工单未生成：%v %+v", err, order)
	}
	if w := testRequest(r, "POST", "/hammer-events", HammerEvent{PlantID: 1, AssetID: asset.ID, EventNo: "水锤-002", PeakPressureMPa: 1.15, DurationSec: 0, Operator: "操作甲"}); w.Code != 200 {
		t.Fatalf("关注登记失败：%d %s", w.Code, w.Body)
	}
	var focus HammerEvent
	db.Where("event_no = ?", "水锤-002").First(&focus)
	if focus.AlertLevel != "关注" {
		t.Fatalf("关注级别错误：%s", focus.AlertLevel)
	}
}

func Test消火栓低压漏水盗水派单(t *testing.T) {
	db := testDB(t)
	db.AutoMigrate(&model.Plant{})
	db.Create(&model.Plant{Name: "一厂"})
	_, low, theft := seedAssets(t, db)
	other := ValveAsset{PlantID: 1, AssetCode: "消火栓-003", AssetName: "西门消火栓", AssetType: "市政消火栓", DesignPressureMPa: .6, Status: "正常运行"}
	db.Create(&other)
	r := testRouter(db, "admin", nil)
	cases := []struct {
		asset uint
		no    string
		p     float64
		leak  bool
		theft bool
		typ   string
	}{
		{low.ID, "巡检-低压", .1, false, false, "消火栓维保"},
		{other.ID, "巡检-漏水", .2, true, false, "消火栓维保"},
		{theft.ID, "巡检-盗水", .2, false, true, "防盗核查"},
	}
	for _, tc := range cases {
		if w := testRequest(r, "POST", "/hydrant-checks", HydrantCheck{PlantID: 1, AssetID: tc.asset, CheckNo: tc.no, StaticPressureMPa: tc.p, HasLeak: tc.leak, SuspectTheft: tc.theft, Inspector: "巡检甲"}); w.Code != 200 {
			t.Fatalf("巡检登记失败：%s %d", w.Body, w.Code)
		}
		var check HydrantCheck
		db.Where("check_no = ?", tc.no).First(&check)
		if check.Passed || check.FailReason == "" {
			t.Fatalf("不通过原因未写入：%+v", check)
		}
		var order ValveWorkOrder
		db.Where("trigger_ref_no = ?", tc.no).First(&order)
		if order.OrderType != tc.typ {
			t.Fatalf("工单类型错误：%+v", order)
		}
	}
	plain := ValveAsset{PlantID: 1, AssetCode: "阀门-002", AssetName: "调流阀", AssetType: "调流调压阀", DesignPressureMPa: 1, Status: "正常运行"}
	db.Create(&plain)
	if w := testRequest(r, "POST", "/hydrant-checks", HydrantCheck{PlantID: 1, AssetID: plain.ID, CheckNo: "巡检-阀门", StaticPressureMPa: .2, Inspector: "巡检甲"}); w.Code != 400 {
		t.Fatalf("非消火栓资产应被拒绝：%d", w.Code)
	}
}

func Test工单异人闭环与剩余待处置保护(t *testing.T) {
	db := testDB(t)
	asset, _, _ := seedAssets(t, db)
	orders := []ValveWorkOrder{{PlantID: 1, AssetID: asset.ID, OrderNo: "工单-001", OrderType: "水锤检修", Operator: "操作甲", Status: "待处置"}, {PlantID: 1, AssetID: asset.ID, OrderNo: "工单-002", OrderType: "消火栓维保", Operator: "操作乙", Status: "待处置"}}
	db.Create(&orders)
	db.Model(&asset).Update("status", "水锤保护锁定")
	if err := closeWorkOrder(db, orders[0].ID, "已核对压力", "操作乙"); err != nil {
		t.Fatal(err)
	}
	db.First(&asset, asset.ID)
	if asset.Status != "水锤保护锁定" {
		t.Fatalf("仍有待处置工单时不应解锁：%s", asset.Status)
	}
	if err := closeWorkOrder(db, orders[1].ID, "已完成维保", "验收丙"); err != nil {
		t.Fatal(err)
	}
	db.First(&asset, asset.ID)
	if asset.Status != "正常运行" {
		t.Fatalf("全部闭环后应恢复正常：%s", asset.Status)
	}
	if err := closeWorkOrder(db, orders[1].ID, "再次验收", "验收丁"); err == nil {
		t.Fatal("重复闭环应失败")
	}
}

func Test并发重复闭环与厂站权限(t *testing.T) {
	db := testDB(t)
	asset, _, _ := seedAssets(t, db)
	order := ValveWorkOrder{PlantID: 1, AssetID: asset.ID, OrderNo: "并发工单", OrderType: "水锤检修", Operator: "操作甲", Status: "待处置"}
	db.Create(&order)
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := closeWorkOrder(db, order.ID, "现场验收完成", "验收乙"); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("并发闭环应成功一次，实际%d", success)
	}
	db.AutoMigrate(&model.Plant{})
	db.Create(&[]model.Plant{{Name: "一厂"}, {Name: "二厂"}})
	r := testRouter(db, "operator", []uint{1})
	if w := testRequest(r, "GET", "/assets?plantId=2", nil); w.Code != 403 {
		t.Fatalf("越权查询应返回403：%d", w.Code)
	}
	if w := testRequest(r, "POST", "/hammer-events", HammerEvent{PlantID: 2, AssetID: asset.ID, EventNo: "越权", PeakPressureMPa: 2, Operator: "操作"}); w.Code != 403 {
		t.Fatalf("越权写入应返回403：%d", w.Code)
	}
}

func Test管理员与非管理员Nil厂站权限及样例幂等(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	db.AutoMigrate(&model.Plant{})
	db.Create(&model.Plant{Name: "清源供水厂"})
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var before int64
	db.Model(&ValveAsset{}).Count(&before)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Model(&ValveAsset{}).Count(&after)
	if before == 0 || before != after {
		t.Fatalf("样例资产未幂等：%d %d", before, after)
	}
	admin := testRouter(db, "ADMIN", nil)
	if w := testRequest(admin, "GET", "/assets", nil); w.Code != 200 {
		t.Fatalf("管理员nil厂站应在plants存在时可访问：%d", w.Code)
	}
	operator := testRouter(db, "operator", nil)
	if w := testRequest(operator, "GET", "/assets", nil); w.Code != 200 {
		t.Fatalf("非管理员nil厂站应安全返回空列表：%d", w.Code)
	}
	var rows []ValveAsset
	if err := db.Find(&rows).Error; err != nil || len(rows) == 0 {
		t.Fatal("厂站数据不应被权限查询改变")
	}
}
