package hydromodel

import (
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestEngineGates(t *testing.T) {
	r := FuseThreeLines(ThreeLineInput{RadarCoverage: .3, RainGaugeOnline: .4, HydroQC: .5, Threshold: .6, RainMM: 20, RunoffCoefficient: .5})
	if r.Status != "degraded" || r.CanPublish {
		t.Fatalf("低覆盖应降级并拦截发布: %+v", r)
	}
	if err := ValidateTaxMeter(false, nil); err == nil {
		t.Fatal("缺表计应禁止核税")
	}
	if err := ValidateEvacuationBasis(false); err == nil {
		t.Fatal("未复核不得作为撤离依据")
	}
}
func TestSchemaAndDemoGuard(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:hydromodel-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = EnsureSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err = db.Model(&ThreeLineRun{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("seed rows=%d err=%v", n, err)
	}
	if err = db.Create(&WaterQuota{PlantID: 88, Name: "existing"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = PolishDemoData(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&WaterQuota{}).Where("plant_id = ?", 88).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("existing data changed unexpectedly: n=%d err=%v", n, err)
	}
}
