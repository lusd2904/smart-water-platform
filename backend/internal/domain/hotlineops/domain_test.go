package hotlineops

import (
	"errors"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/model"
	"sync"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open("file:hotlineops_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestTicketSLAByType(t *testing.T) {
	db := testDB(t)
	for i, kind := range []string{"爆管漏水", "水质异味", "水压异常", "账单咨询"} {
		r := HotlineTicket{PlantID: 1, TicketNo: "T-" + string(rune('A'+i)), Channel: "96xxx", IssueType: kind}
		if e := createTicket(db, &r); e != nil {
			t.Fatal(e)
		}
		if r.SlaHours != []int{4, 8, 12, 24}[i] || r.Status != "待派单" || r.DueAt == nil {
			t.Fatalf("%s SLA invalid: %+v", kind, r)
		}
	}
}
func TestDispatchFinishDoubleSignAndConcurrentGuard(t *testing.T) {
	db := testDB(t)
	tkt := HotlineTicket{PlantID: 1, TicketNo: "T-1", Channel: "12345", IssueType: "账单咨询"}
	if e := createTicket(db, &tkt); e != nil {
		t.Fatal(e)
	}
	d := TicketDispatch{PlantID: 1, TicketID: tkt.ID, DispatchNo: "D-1", TeamName: "一组", Dispatcher: "甲", DispatcherUserID: 1}
	if e := createDispatch(db, &d); e != nil {
		t.Fatal(e)
	}
	if e := finishDispatch(db, d.ID, []uint{1}, "甲", 1, ""); e == nil {
		t.Fatal("同人结单未拦截")
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := createDispatch(db, &TicketDispatch{PlantID: 1, TicketID: tkt.ID, DispatchNo: "D-X-" + time.Now().Format("150405.000000000"), TeamName: "二组", Dispatcher: "乙", DispatcherUserID: 2})
			if e == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 0 {
		t.Fatalf("重复活跃派单成功 %d 次", ok)
	}
	if e := finishDispatch(db, d.ID, []uint{1}, "乙", 2, "完成"); e != nil {
		t.Fatal(e)
	}
	var got HotlineTicket
	db.First(&got, tkt.ID)
	if got.Status != "已办结" || got.ResolvedAt == nil {
		t.Fatalf("工单未结办: %+v", got)
	}
}
func TestUnhappyCallbackReworkAndHappyReview(t *testing.T) {
	db := testDB(t)
	for _, s := range []string{"不满意", "满意"} {
		tkt := HotlineTicket{PlantID: 1, TicketNo: "T-" + s, Channel: "12345", IssueType: "爆管漏水", Status: "已办结"}
		now := time.Now()
		tkt.DueAt = &now
		tkt.ResolvedAt = &now
		if e := db.Create(&tkt).Error; e != nil {
			t.Fatal(e)
		}
		cb := CitizenCallback{PlantID: 1, TicketID: tkt.ID, CallbackNo: "CB-" + s, Satisfaction: s, Caller: "甲", CallerUserID: 11}
		if e := createCallback(db, &cb); e != nil {
			t.Fatal(e)
		}
		if s == "不满意" {
			var got HotlineTicket
			db.First(&got, tkt.ID)
			if got.Status != "处理中" || got.ResolvedAt != nil {
				t.Fatal("不满意未打回")
			}
			var n int64
			db.Model(&TicketDispatch{}).Where("ticket_id = ? AND escalated = ?", tkt.ID, true).Count(&n)
			if n != 1 {
				t.Fatal("未生成返工督办")
			}
		} else {
			if e := reviewCallback(db, cb.ID, []uint{1}, "甲", 11); e == nil {
				t.Fatal("同人复核未拦截")
			}
			if e := reviewCallback(db, cb.ID, []uint{1}, "乙", 12); e != nil {
				t.Fatal(e)
			}
			var got HotlineTicket
			db.First(&got, tkt.ID)
			if got.Status != "已归档" {
				t.Fatal("满意回访未归档工单")
			}
		}
	}
}
func TestSLAAggregationIgnoresForgedRates(t *testing.T) {
	db := testDB(t)
	m := time.Now().Format("2006-01")
	start, _, _ := periodBounds(m)
	due := start.Add(4 * time.Hour)
	done := start.Add(3 * time.Hour)
	late := start.Add(6 * time.Hour)
	for i, r := range []struct {
		no       string
		resolved *time.Time
	}{{"A", &done}, {"B", &late}} {
		x := HotlineTicket{Base: model.Base{CreatedAt: start.Add(time.Hour * time.Duration(i+1))}, PlantID: 1, TicketNo: r.no, Channel: "12345", IssueType: "爆管漏水", SlaHours: 4, DueAt: &due, ResolvedAt: r.resolved, Status: "已办结"}
		if e := db.Create(&x).Error; e != nil {
			t.Fatal(e)
		}
	}
	row := SlaEval{PlantID: 1, PeriodMonth: m, Calculator: "甲", CalculatorUserID: 1, OnTimeRatePct: 999, SatisfiedRatePct: 999, ReworkRatePct: 999}
	if e := createSlaEval(db, &row); e != nil {
		t.Fatal(e)
	}
	if row.OnTimeRatePct != 50 || row.SatisfiedRatePct != 0 || row.ReworkRatePct != 0 {
		t.Fatalf("聚合错误: %+v", row)
	}
}
func TestScopeNilAndDemoIdempotent(t *testing.T) {
	db := testDB(t)
	h := &Handler{DB: db}
	if _, e := h.query(nil, &HotlineTicket{}); e == nil {
		t.Fatal("nil scope 未拒绝")
	}
	if e := db.AutoMigrate(&model.Plant{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{OrgID: 1, Name: "一号厂", ShortName: "一号"})
	db.Create(&model.Plant{OrgID: 2, Name: "二号厂", ShortName: "二号"})
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	var n int64
	db.Model(&HotlineTicket{}).Count(&n)
	if n != 2 {
		t.Fatalf("幂等失败: %d", n)
	}
}
func TestFutureTimestampRejected(t *testing.T) {
	db := testDB(t)
	future := time.Now().Add(2 * time.Hour)
	e := createDispatch(db, &TicketDispatch{PlantID: 1, TicketID: 999, DispatchNo: "F", TeamName: "组", DispatchedAt: &future})
	var re requestError
	if !errors.As(e, &re) {
		t.Fatalf("未来时间未拒绝: %v", e)
	}
}
