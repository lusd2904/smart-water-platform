package handler

import (
	"testing"

	"swplatform/internal/model"
)

func TestPolishSupplyDemoDataIdempotentAndStrictScope(t *testing.T) {
	db := t29supTestDB(t)
	_ = db.Exec("DROP TABLE IF EXISTS iot_device; DROP TABLE IF EXISTS iot_bind; DROP TABLE IF EXISTS iot_point_latest;").Error
	if err := db.AutoMigrate(&model.Org{}, &IotDevice{}, &IotBind{}, &IotShadow{}, &supPointLatestRecord{}); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Base: model.Base{ID: 1}, Code: "GRP", Name: "苏水环境集团（演示）", Path: "/1/", Type: "group"},
		{Base: model.Base{ID: 2}, Code: "REG1", Name: "姑苏-相城区域", Path: "/1/2/", Type: "region"},
		{Base: model.Base{ID: 3}, Code: "REG2", Name: "园区-吴中区域", Path: "/1/3/", Type: "region"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	p1 := SupPlant{SupOrgRef: SupOrgRef{PlantID: 1, OrgPath: "/1/2/5/"}, Name: "平江水厂", Capacity: 19, OutTurb: 0.11, OutCl: 0.65, OutPH: 7.45, OutPress: 0.38}
	p2 := SupPlant{SupOrgRef: SupOrgRef{PlantID: 4, OrgPath: "/1/3/8/"}, Name: "金湖水厂", Capacity: 36, OutTurb: 0.10, OutCl: 0.68, OutPH: 7.42, OutPress: 0.40}
	if err := db.Create(&p1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&p2).Error; err != nil {
		t.Fatal(err)
	}
	d1 := SupDma{SupOrgRef: p1.SupOrgRef, Name: "姑苏一区DMA", SupPlant: p1.ID, Legit: 4500, Press: 0.29}
	d2 := SupDma{SupOrgRef: p2.SupOrgRef, Name: "园区示范DMA", SupPlant: p2.ID, Legit: 6800, Press: 0.31}
	if err := db.Create(&d1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&d2).Error; err != nil {
		t.Fatal(err)
	}
	q1 := SupQualityPoint{SupOrgRef: p1.SupOrgRef, Name: "平江出厂水质", Kind: "out", Cl: 0.66, Turb: 0.11, PH: 7.45}
	if err := db.Create(&q1).Error; err != nil {
		t.Fatal(err)
	}
	ph1 := SupPumphouse{SupOrgRef: p1.SupOrgRef, Name: "平江二供泵房", Status: "running"}
	if err := db.Create(&ph1).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 校准前必须严守 T29sup 缺测语义
	rAll := t29supRouter(db, []uint{1, 4})
	beforeOv := t29supGet(t, rAll, "/api/supply/overview")
	if beforeOv["kpi"].(map[string]any)["supplyY"] != nil {
		t.Fatalf("empty sup_daily_meters must keep supplyY nil: %+v", beforeOv["kpi"])
	}
	beforeLeak := t29supGet(t, rAll, "/api/supply/t25/leak/cjj92")
	if beforeLeak["summary"].(map[string]any)["supplyM3d"] != nil {
		t.Fatalf("empty sup_daily_meters must keep cjj92 nil: %+v", beforeLeak["summary"])
	}

	// 2. 执行幂等校准 2 次
	if err := PolishSupplyDemoData(db); err != nil {
		t.Fatal(err)
	}
	var count1, pt1 int64
	db.Model(&SupDailyMeter{}).Count(&count1)
	db.Table("iot_point_latest").Count(&pt1)
	if count1 != 60 {
		t.Fatalf("expected 60 daily meter rows (2 plants x 30 days), got %d", count1)
	}
	if err := PolishSupplyDemoData(db); err != nil {
		t.Fatal(err)
	}
	var count2, pt2 int64
	db.Model(&SupDailyMeter{}).Count(&count2)
	db.Table("iot_point_latest").Count(&pt2)
	if count1 != count2 || pt1 != pt2 {
		t.Fatalf("PolishSupplyDemoData must be idempotent: meters %d->%d points %d->%d", count1, count2, pt1, pt2)
	}

	// 3. 验证全范围接口数据闭合且准确
	ov := t29supGet(t, rAll, "/api/supply/overview")
	kpi := ov["kpi"].(map[string]any)
	if kpi["supplyY"] == nil || kpi["salesY"] == nil || kpi["nrw"] == nil || kpi["pressRate"] == nil || kpi["loadRate"] == nil || kpi["qualityRate"] == nil {
		t.Fatalf("expected populated supply overview KPIs: %+v", kpi)
	}
	if len(ov["trend"].([]any)) != 30 {
		t.Fatalf("expected 30 trend days, got %d", len(ov["trend"].([]any)))
	}
	if len(ov["byUnit"].([]any)) != 2 {
		t.Fatalf("expected 2 regions in byUnit, got %+v", ov["byUnit"])
	}

	t25 := t29supGet(t, rAll, "/api/supply/t25/overview")
	if t25["cjj92"].(map[string]any)["rblPct"] == nil || t25["energy"].(map[string]any)["totalUnit"] == nil {
		t.Fatalf("expected populated t25 overview cjj92 and energy: %+v", t25)
	}

	leak := t29supGet(t, rAll, "/api/supply/t25/leak/cjj92")
	sum := leak["summary"].(map[string]any)
	if sum["supplyM3d"] == nil || sum["realLossM3d"] == nil || sum["apparentLossM3d"] == nil || sum["rblPct"] == nil {
		t.Fatalf("expected populated cjj92 leak summary: %+v", sum)
	}

	// 4. 验证 PlantIDs 权限隔离
	rOnlyP1 := t29supRouter(db, []uint{1})
	ovP1 := t29supGet(t, rOnlyP1, "/api/supply/overview")
	if ovP1["kpi"].(map[string]any)["supplyY"].(float64) >= kpi["supplyY"].(float64) {
		t.Fatalf("PlantIDs isolation broken: p1=%v all=%v", ovP1["kpi"].(map[string]any)["supplyY"], kpi["supplyY"])
	}
	ovEmpty := t29supGet(t, t29supRouter(db, nil), "/api/supply/overview")
	if ovEmpty["kpi"].(map[string]any)["supplyY"] != nil {
		t.Fatalf("empty scope must return nil supplyY: %+v", ovEmpty["kpi"])
	}
}
