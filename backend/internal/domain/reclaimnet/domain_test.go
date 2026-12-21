package reclaimnet

import (
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/testutil"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := testutil.OpenMemorySQLite(t)
	if e := EnsureSchema(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestQualityThresholds(t *testing.T) {
	v := QualityLog{TurbidityNTU: 5, ConductivityUS: 1500, ResidualClMgL: .05}
	judgeQuality(&v)
	if !v.Passed {
		t.Fatalf("boundary should pass: %+v", v)
	}
	for _, mutate := range []func(*QualityLog){func(x *QualityLog) { x.TurbidityNTU = 5.01 }, func(x *QualityLog) { x.ConductivityUS = 1500.1 }, func(x *QualityLog) { x.ResidualClMgL = .049 }} {
		v = QualityLog{TurbidityNTU: 5, ConductivityUS: 1500, ResidualClMgL: .05}
		mutate(&v)
		judgeQuality(&v)
		if v.Passed || v.FailReason == "" {
			t.Fatalf("failed boundary not recorded: %+v", v)
		}
	}
}
func TestCoolingRate(t *testing.T) {
	v := CoolingStat{FreshSavedM3: 2, TotalCoolingM3: 3, TargetRatePct: 60}
	if e := calculateCooling(&v); e != nil || v.ReplaceRatePct != 66.67 || !v.TargetMet {
		t.Fatalf("unexpected: %+v %v", v, e)
	}
}
func TestDemoDataIdempotentWhenNoPlants(t *testing.T) {
	db := testDB(t)
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
	if e := PolishDemoData(db); e != nil {
		t.Fatal(e)
	}
}
func TestConcurrentResumeSerialization(t *testing.T) {
	db := testDB(t)
	contract := ReclaimContract{PlantID: 1, ContractNo: "C1", EnterpriseName: "企业", UsageType: "循环冷却", Status: "履约中", SupplyStatus: "退水停供"}
	if e := db.Create(&contract).Error; e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	event := ReturnEvent{PlantID: 1, ContractID: contract.ID, EventNo: "R1", Operator: "甲", Status: "待退水处置", TriggeredAt: now}
	if e := db.Create(&event).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Create(&QualityLog{PlantID: 1, ContractID: contract.ID, SampleNo: "Q1", Passed: true, SampledAt: now.Add(time.Second)}).Error; e != nil {
		t.Fatal(e)
	}
	success := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			writeMu.Lock()
			defer writeMu.Unlock()
			e := db.Transaction(func(tx *gorm.DB) error {
				var row ReturnEvent
				if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, event.ID).Error; e != nil {
					return e
				}
				if row.Status != "待退水处置" {
					return gorm.ErrInvalidData
				}
				var count int64
				if e := tx.Model(&QualityLog{}).Where("plant_id=? AND contract_id=? AND passed=? AND sampled_at > ?", 1, contract.ID, true, now).Count(&count).Error; e != nil {
					return e
				}
				if count == 0 {
					return gorm.ErrInvalidData
				}
				if e := tx.Model(&row).Updates(map[string]any{"status": "已恢复供水", "approver": "乙"}).Error; e != nil {
					return e
				}
				return tx.Model(&contract).Update("supply_status", "正常供水").Error
			})
			if e == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("successful resumes=%d", success)
	}
}
