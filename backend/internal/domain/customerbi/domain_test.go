package customerbi

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"math"
	"sync"
	"testing"
	"time"
)

func TestCalculateSurcharge三档边界(t *testing.T) {
	cases := []struct {
		name                               string
		actual                             float64
		over, rate, one, two, three, total float64
	}{
		{"零超量", 100, 0, 0, 0, 0, 0, 0},
		{"超量百分之十", 110, 10, 10, 20, 0, 0, 20},
		{"超量百分之三十", 130, 30, 30, 40, 40, 0, 80},
		{"超量百分之六十", 160, 60, 60, 40, 80, 160, 280},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			over, rate, a, b, c, total, err := CalculateSurcharge(100, tc.actual, 4)
			if err != nil {
				t.Fatal(err)
			}
			got := []float64{over, rate, a, b, c, total}
			want := []float64{tc.over, tc.rate, tc.one, tc.two, tc.three, tc.total}
			for i := range got {
				if math.Abs(got[i]-want[i]) > 0.001 {
					t.Fatalf("第%d项结果为%v，期望%v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestSavingGate并发授牌只允许一次(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:customerbi-race?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	tested := time.Now().AddDate(-1, 0, 0)
	if err = db.Create(&BalanceTest{PlantID: 1, CustomerCode: "客户甲", CustomerName: "客户甲", AgencyName: "检测中心", CertNo: "资质甲", TestedAt: tested, ReuseRatePct: 90, LeakageRatePct: 1, Status: "已验收"}).Error; err != nil {
		t.Fatal(err)
	}
	row := SavingCert{PlantID: 1, CustomerCode: "客户甲", CustomerName: "客户甲", CertNo: "授牌甲", Grade: "市级", ValidUntil: time.Now().AddDate(2, 0, 0), Issuer: "节水办", Status: "申创中"}
	if err = db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	successes := 0
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var current SavingCert
			if db.First(&current, row.ID).Error != nil {
				return
			}
			if _, e := savingGate(db, &current, time.Now()); e != nil {
				return
			}
			now := time.Now()
			res := db.Model(&SavingCert{}).Where("id = ? AND status = ?", current.ID, "申创中").Updates(map[string]any{"status": "已授牌", "issued_at": now})
			if res.Error == nil && res.RowsAffected == 1 {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("成功授牌次数为%d，期望为1", successes)
	}
}
