package smartfleet

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func fleetDB(t *testing.T) *gorm.DB {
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
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}
func readyVehicle(db *gorm.DB, plant uint) Vehicle {
	now := time.Now()
	v := Vehicle{PlantID: plant, PlateNo: "测试抢修车", VehicleType: "工程抢修车", StdFuelPer100Km: 10, OdometerKm: 120, InspectionDue: now.AddDate(1, 0, 0), InsuranceDue: now.AddDate(1, 0, 0), Status: "待命"}
	_ = db.Create(&v).Error
	return v
}

func Test并发派单同车仅一单成功(t *testing.T) {
	db := fleetDB(t)
	v := readyVehicle(db, 7)
	var success atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d := Dispatch{PlantID: 7, VehicleID: v.ID, DispatchNo: string(rune('甲' + i)), Driver: "驾驶员", TaskTitle: "工程抢修", StartKm: 120}
			if dispatchVehicle(db, &d, time.Now()) == nil {
				success.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if got := success.Load(); got != 1 {
		t.Fatalf("同车并发派单成功数=%d，期望1", got)
	}
	var n int64
	db.Model(&Dispatch{}).Where("status = ?", "出车中").Count(&n)
	if n != 1 {
		t.Fatalf("出车中单据数=%d，期望1", n)
	}
}

func Test车辆硬门禁与油耗对账(t *testing.T) {
	db := fleetDB(t)
	v := readyVehicle(db, 7)
	d := Dispatch{PlantID: 7, VehicleID: v.ID, DispatchNo: "调度一号", Driver: "张师傅", TaskTitle: "抢修泵站", StartKm: 120}
	if err := dispatchVehicle(db, &d, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := dispatchVehicle(db, &Dispatch{PlantID: 7, VehicleID: v.ID, DispatchNo: "调度二号", Driver: "李师傅", TaskTitle: "重复派单", StartKm: 120}, time.Now()); err == nil {
		t.Fatal("车辆出车中仍允许重复派单")
	}
	if err := returnDispatch(db, d.ID, []uint{7}, 119, time.Now()); err == nil {
		t.Fatal("归队里程低于起始里程仍被接受")
	}
	if err := returnDispatch(db, d.ID, []uint{7}, 168, time.Now()); err != nil {
		t.Fatal(err)
	}
	var updated Vehicle
	if err := db.First(&updated, v.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.OdometerKm != 168 || updated.Status != "待命" {
		t.Fatalf("归队后车辆信息错误：%+v", updated)
	}
	fuel := FuelLog{PlantID: 7, VehicleID: v.ID, LogNo: "油单一号", MileageDeltaKm: 100, ActualLiters: 13, TheoryLiters: 999, DeviationPct: 0, Amount: 1, Status: "已结算", Recorder: "记录员", UnitPrice: 8}
	if err := createFuel(db, &fuel); err != nil {
		t.Fatal(err)
	}
	if fuel.TheoryLiters != 10 || fuel.DeviationPct != 30 || fuel.Amount != 104 || fuel.Status != "异常待核查" {
		t.Fatalf("服务端未重新核算油单：%+v", fuel)
	}
	if _, err := settleFuel(db, fuel.ID, []uint{7}, "记录员", "核查通过", time.Now()); err == nil {
		t.Fatal("同一人复核异常油单未被拦截")
	}
	if _, err := settleFuel(db, fuel.ID, []uint{7}, "复核员", "核对票据与里程", time.Now()); err != nil {
		t.Fatal(err)
	}
}

func Test重大故障锁车闭环与厂站隔离(t *testing.T) {
	db := fleetDB(t)
	v := readyVehicle(db, 7)
	fault := MaintRecord{PlantID: 7, VehicleID: v.ID, RecordNo: "故障单一号", MaintType: "重大故障", Description: "泵组故障", Cost: 50}
	if err := createMaint(db, &fault); err != nil {
		t.Fatal(err)
	}
	var locked Vehicle
	db.First(&locked, v.ID)
	if !locked.FaultLocked || locked.Status != "故障锁车" {
		t.Fatalf("重大故障未锁车：%+v", locked)
	}
	if err := dispatchVehicle(db, &Dispatch{PlantID: 7, VehicleID: v.ID, DispatchNo: "禁止派单", Driver: "驾驶员", TaskTitle: "作业", StartKm: 120}, time.Now()); err == nil {
		t.Fatal("重大故障车辆仍允许出车")
	}
	if err := closeMaint(db, fault.ID, []uint{8}, "验收员", time.Now()); err == nil {
		t.Fatal("越厂站闭环未被拦截")
	}
	if err := closeMaint(db, fault.ID, []uint{7}, "", time.Now()); err == nil {
		t.Fatal("缺少验收人仍可闭环")
	}
	if err := closeMaint(db, fault.ID, []uint{7}, "验收员", time.Now()); err != nil {
		t.Fatal(err)
	}
	db.First(&locked, v.ID)
	if locked.FaultLocked || locked.Status != "待命" {
		t.Fatalf("重大故障闭环后未解除锁车：%+v", locked)
	}
}
