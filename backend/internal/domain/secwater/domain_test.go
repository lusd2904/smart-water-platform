package secwater

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secwater.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE plants (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO plants(id) VALUES (1),(2)").Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	return db
}

func router(db *gorm.DB, ids []uint, uid uint, name string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	role := "operator"
	if ids == nil {
		role = "admin"
	}
	r.Use(func(c *gin.Context) { c.Set("sw.scope", &mw.Scope{PlantIDs: ids, Role: role, UserID: uid}); c.Next() })
	Register(r.Group("/api/biz/t70-sec-water"), db)
	_ = name
	return r
}

func request(r *gin.Engine, method, path string, body any) (int, map[string]any) {
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/api/biz/t70-sec-water/"+path, &b)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func Test流程门禁与复检判定(t *testing.T) {
	db := testDB(t)
	r := router(db, nil, 1, "创建人")
	code, out := request(r, "POST", "tanks", map[string]any{"plantId": 1, "tankCode": "SW-01", "communityName": "清源社区", "pumpRoomName": "一号泵房", "volumeM3": 100})
	if code != 200 {
		t.Fatalf("新增水箱失败: %d %v", code, out)
	}
	var tank SecWaterTank
	if err := db.First(&tank).Error; err != nil {
		t.Fatal(err)
	}
	if tank.CycleDays != 180 || tank.Status != "正常" {
		t.Fatalf("默认周期或状态错误: %+v", tank)
	}
	past := time.Now().Add(-time.Hour)
	_ = db.Model(&tank).Updates(map[string]any{"next_due_at": past})
	if code, _ = request(r, "POST", "tanks/scan-overdue", nil); code != 200 {
		t.Fatalf("超期扫描失败: %d", code)
	}
	if err := db.First(&tank, tank.ID).Error; err != nil || tank.Status != "超期锁定" {
		t.Fatalf("超期未锁定: %+v %v", tank, err)
	}
	future := time.Now().Add(30 * 24 * time.Hour).Format(time.RFC3339)
	if code, _ = request(r, "POST", "wash-orders", map[string]any{"plantId": 1, "tankId": tank.ID, "orderNo": "WO-EXPIRED", "vendorName": "服务商", "hygieneLicenseNo": "证照", "workerName": "张三", "healthCertNo": "健康证", "healthCertExpiry": time.Now().Add(-time.Hour).Format(time.RFC3339), "creator": "伪造"}); code != 400 {
		t.Fatalf("过期健康证应拦截: %d", code)
	}
	code, _ = request(r, "POST", "wash-orders", map[string]any{"plantId": 1, "tankId": tank.ID, "orderNo": "WO-01", "vendorName": "服务商", "hygieneLicenseNo": "证照", "workerName": "张三", "healthCertNo": "健康证", "healthCertExpiry": future, "creator": "伪造"})
	if code != 200 {
		t.Fatalf("创建工单失败: %d", code)
	}
	var order WashOrder
	if err := db.First(&order).Error; err != nil {
		t.Fatal(err)
	}
	if order.CreatorUserID != 1 || order.Creator != "伪造" {
		t.Fatalf("认证创建人绑定错误: %+v", order)
	}
	code, _ = request(r, "POST", "quality-checks", map[string]any{"plantId": 1, "tankId": tank.ID, "orderId": order.ID, "residualChlorine": 0.01, "turbidityNtu": 2, "colonyCountCfu": 101, "labName": "实验室", "analyst": "分析员"})
	if code != 200 {
		t.Fatalf("不达标复检记录应允许留痕: %d", code)
	}
	if code, _ = request(r, "PUT", "wash-orders/"+strconv.FormatUint(uint64(order.ID), 10)+"/verify", map[string]any{"verifier": "伪造验收人"}); code != 400 {
		t.Fatalf("无合格复检不得验收: %d", code)
	}
	if code, _ = request(r, "POST", "quality-checks", map[string]any{"plantId": 1, "tankId": tank.ID, "orderId": order.ID, "residualChlorine": 0.2, "turbidityNtu": 0.5, "colonyCountCfu": 20, "labName": "实验室", "analyst": "分析员"}); code != 200 {
		t.Fatalf("合格复检失败: %d", code)
	}
	if code, _ = request(r, "PUT", "wash-orders/"+strconv.FormatUint(uint64(order.ID), 10)+"/verify", map[string]any{"verifier": "其他人"}); code != 400 {
		t.Fatalf("同用户伪造姓名自审应拦截: %d", code)
	}
	var check TankQualityCheck
	db.Where("order_id = ? AND passed = ?", order.ID, true).First(&check)
	r2 := router(db, []uint{1}, 3, "验收员")
	if code, _ = request(r2, "PUT", "wash-orders/"+strconv.FormatUint(uint64(order.ID), 10)+"/verify", map[string]any{"verifier": "验收员"}); code != 200 {
		t.Fatalf("合格复检验收失败: %d", code)
	}
	var sign TankPublicSign
	if err := db.Where("order_id = ?", order.ID).First(&sign).Error; err != nil || sign.Status != "已公示" {
		t.Fatalf("公示记录缺失: %+v %v", sign, err)
	}
}

func Test跨厂站与空范围403(t *testing.T) {
	db := testDB(t)
	if code, _ := request(router(db, []uint{1}, 2, ""), "POST", "tanks", map[string]any{"plantId": 2, "tankCode": "X", "communityName": "社区", "pumpRoomName": "泵房", "volumeM3": 1}); code != 403 {
		t.Fatalf("跨厂站写入应403: %d", code)
	}
	if code, _ := request(router(db, []uint{}, 2, ""), "GET", "tanks?plantId=1", nil); code != 403 {
		t.Fatalf("空范围查询应403: %d", code)
	}
}

func Test演示数据二次幂等(t *testing.T) {
	db := testDB(t)
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var before [4]int64
	for i, m := range []any{&SecWaterTank{}, &WashOrder{}, &TankQualityCheck{}, &TankPublicSign{}} {
		if err := db.Model(m).Count(&before[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	for i, m := range []any{&SecWaterTank{}, &WashOrder{}, &TankQualityCheck{}, &TankPublicSign{}} {
		var n int64
		_ = db.Model(m).Count(&n)
		if n != before[i] || n == 0 {
			t.Fatalf("第%d表非幂等: %d -> %d", i, before[i], n)
		}
	}
}

func Test并发验收只有一个成功(t *testing.T) {
	db := testDB(t)
	tank := SecWaterTank{PlantID: 1, TankCode: "RACE", CommunityName: "社区", PumpRoomName: "泵房", VolumeM3: 10, CycleDays: 180, Status: "清洗中"}
	if err := db.Create(&tank).Error; err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(90 * 24 * time.Hour)
	order := WashOrder{PlantID: 1, TankID: tank.ID, OrderNo: "RACE-01", VendorName: "服务商", HygieneLicenseNo: "证照", WorkerName: "工人", HealthCertNo: "健康证", HealthCertExpiry: &future, Creator: "创建人", CreatorUserID: 1, Status: "待复检"}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&TankQualityCheck{PlantID: 1, TankID: tank.ID, OrderID: order.ID, ResidualChlorine: .2, TurbidityNTU: .5, ColonyCountCFU: 20, Analyst: "分析人", AnalystUserID: 2, Passed: true, SampledAt: &future}).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for _, uid := range []uint{3, 4} {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			if err := verifyWashOrder(db, order.ID, "验收员"+strconv.Itoa(int(id)), httputilActor(id), time.Now(), []uint{1}); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(uid)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("并发验收成功数应为1: %d", success)
	}
}

func httputilActor(uid uint) httputil.Actor {
	return httputil.Actor{UserID: uid, Name: "验收员" + strconv.Itoa(int(uid))}
}
