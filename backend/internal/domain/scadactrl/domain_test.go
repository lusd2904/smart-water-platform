package scadactrl

import (
	"fmt"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"sync"
	"testing"
	"time"
)

func Test并发执行仅成功一次并生成一条回执(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:并发执行-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ticket := ControlTicket{PlantID: 1, TicketNo: "操作票并发验证", DeviceTag: "泵-01", ActionType: "遥调设定", TargetValue: 0.5, InterlockRuleID: 1, Operator: "操作员", Guardian: "监护员", Reason: "并发验证", Status: "已复核"}
	if err = db.Create(&InterlockRule{PlantID: 1, RuleCode: "规则", DeviceTag: "泵-01", MetricName: "压力", MinLimit: 0, MaxLimit: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&ticket).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := execute(db, ticket.ID, "操作员", now)
			if e == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("成功次数应为1，实际为%d", success)
	}
	var count int64
	if err = db.Model(&CommandReceipt{}).Where("ticket_id = ?", ticket.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("回执数量应为1，实际为%d", count)
	}
}

func Test复核要求异人监护(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	ticket := ControlTicket{PlantID: 1, TicketNo: "操作票复核验证", DeviceTag: "设备-01", ActionType: "遥控分合", Operator: " 张三 ", Reason: "验证", Status: "待复核"}
	if err = db.Create(&ticket).Error; err != nil {
		t.Fatal(err)
	}
	if err = review(db, ticket.ID, "张三", time.Now()); err == nil {
		t.Fatal("同一人不得复核自己的操作票")
	}
	if err = review(db, ticket.ID, "李四", time.Now()); err != nil {
		t.Fatal(err)
	}
}
