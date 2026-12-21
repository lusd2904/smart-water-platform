package emergencycmd

import (
	"fmt"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	sqlDB.SetMaxOpenConns(1)
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func Test跨厂调拨库存并发门禁(t *testing.T) {
	db := testDB(t)
	item := WarehouseItem{PlantID: 1, ItemCode: "物资-一", ItemName: "泵车", Category: "移动泵车", Unit: "台", TotalQty: 3, AvailableQty: 3, Status: "可用"}
	if e := db.Create(&item).Error; e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, bad := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v := TransferOrder{PlantID: 1, ToPlantID: 2, ItemID: item.ID, TransferNo: fmt.Sprintf("调拨-%02d", i), Qty: 1, Dispatcher: "调度甲", Receiver: "接收乙"}
			e := CreateTransfer(db, &v)
			mu.Lock()
			defer mu.Unlock()
			if e == nil {
				ok++
			} else {
				bad++
			}
		}(i)
	}
	wg.Wait()
	if ok != 3 || bad != 5 {
		t.Fatalf("并发调拨结果不符：成功%d，失败%d", ok, bad)
	}
	var got WarehouseItem
	if e := db.First(&got, item.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.AvailableQty != 0 {
		t.Fatalf("剩余库存应为0，实际%d", got.AvailableQty)
	}
	var row TransferOrder
	if e := db.First(&row).Error; e != nil {
		t.Fatal(e)
	}
	ok, bad = 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := ReturnTransfer(db, row.ID, []uint{1, 2})
			mu.Lock()
			defer mu.Unlock()
			if e == nil {
				ok++
			} else {
				bad++
			}
		}()
	}
	wg.Wait()
	if ok != 1 || bad != 7 {
		t.Fatalf("并发归还结果不符：成功%d，失败%d", ok, bad)
	}
	if e := db.First(&got, item.ID).Error; e != nil {
		t.Fatal(e)
	}
	if got.AvailableQty != 1 {
		t.Fatalf("归还后库存应为1，实际%d", got.AvailableQty)
	}
}
func Test高等级事件与复盘归档门禁(t *testing.T) {
	if commandGate("II", "张三", " 张三 ") == nil {
		t.Fatal("报告人与总指挥相同时应拒绝")
	}
	if commandGate("II", "张三", "李四") != nil {
		t.Fatal("不同人员应允许")
	}
	db := testDB(t)
	row := AfterAction{Author: "甲", Reviewer: "甲", RootCause: "原因", Measures: "措施"}
	if archiveAfterAction(db, &row) == nil {
		t.Fatal("作者与复核人相同时应拒绝归档")
	}
}

func Test高等级事件结案复盘门禁(t *testing.T) {
	db := testDB(t)
	row := Incident{PlantID: 1, IncidentNo: "事件-结案门禁", Title: "防汛事件", Category: "防汛内涝", Level: "II", Reporter: "报告人", Commander: "指挥员", Status: "处置中"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := closeIncident(db, &row); err == nil {
		t.Fatal("缺少有效复盘归档时应阻止结案")
	}
	action := AfterAction{PlantID: 1, IncidentID: row.ID, Author: "作者甲", Reviewer: "复核乙", RootCause: "原因", Measures: "措施", Archived: true}
	if err := db.Create(&action).Error; err != nil {
		t.Fatal(err)
	}
	if err := closeIncident(db, &row); err != nil {
		t.Fatalf("有效复盘归档后应允许结案：%v", err)
	}
}
