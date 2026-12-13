package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestHydFixDupReservoirNames(t *testing.T) {
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Org{}, &model.Plant{}, &HydReservoir{}, &SwMigration{}); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Code: "R1", Name: "甲区区域", Type: "region", Path: "/1/2/"},
		{Code: "P1", Name: "甲厂", Type: "plant", Path: "/1/2/5/"},
		{Code: "R2", Name: "乙区区域", Type: "region", Path: "/1/3/"},
		{Code: "P2", Name: "乙厂", Type: "plant", Path: "/1/3/8/"},
		{Code: "P3", Name: "丙厂", Type: "plant", Path: "/1/2/6/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{OrgID: orgs[1].ID, Name: "甲厂", ShortName: "甲厂", Capacity: 1},
		{OrgID: orgs[3].ID, Name: "乙厂", ShortName: "乙厂", Capacity: 1},
		{OrgID: orgs[4].ID, Name: "丙厂", ShortName: "丙厂", Capacity: 1},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	rows := []HydReservoir{
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: "/1/2/5/"}, Code: "SK-A", Name: "上山水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: "/1/3/8/"}, Code: "SK-B", Name: "上山水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: "/1/2/5/"}, Code: "SK-C", Name: "横山水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: "/1/3/8/"}, Code: "SK-D", Name: "横山水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: "/1/2/5/"}, Code: "SK-E", Name: "横山水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[2].ID, OrgPath: "/1/2/6/"}, Code: "SK-F", Name: "灵岩水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: "/1/3/8/"}, Code: "SK-G", Name: "灵岩水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[2].ID, OrgPath: "/1/2/6/"}, Code: "SK-H", Name: "七子山水库"},
	}
	// 横山在甲区有两条，后缀必须再区分厂站。上面 SK-C 与 SK-E 同区。
	rows[4].PlantID = plants[2].ID
	rows[4].OrgPath = "/1/2/6/"
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := hydFixDupReservoirNames(db); err != nil {
		t.Fatal(err)
	}
	var got []HydReservoir
	if err := db.Order("code").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	nameOf := map[string]string{}
	for _, r := range got {
		nameOf[r.Code] = r.Name
	}
	if nameOf["SK-A"] != "上山水库（甲区区域）" || nameOf["SK-B"] != "上山水库（乙区区域）" {
		t.Fatalf("上山改名不对 %v %v", nameOf["SK-A"], nameOf["SK-B"])
	}
	if nameOf["SK-A"] == nameOf["SK-B"] {
		t.Fatal("上山两组应不同名")
	}
	heng := []string{nameOf["SK-C"], nameOf["SK-D"], nameOf["SK-E"]}
	seen := map[string]bool{}
	for _, n := range heng {
		if !strings.HasPrefix(n, "横山水库（") || seen[n] {
			t.Fatalf("横山应各自加上不同区域后缀 %v", heng)
		}
		seen[n] = true
	}
	if nameOf["SK-C"] == nameOf["SK-E"] {
		t.Fatal("同区域的横山必须改成不同名")
	}
	if nameOf["SK-F"] != "灵岩水库" || nameOf["SK-G"] != "灵岩水库" || nameOf["SK-H"] != "七子山水库" {
		t.Fatalf("不应改动其他水库 %v", nameOf)
	}
	if err := hydFixDupReservoirNames(db); err != nil {
		t.Fatal(err)
	}
	var again []HydReservoir
	db.Order("code").Find(&again)
	for i := range again {
		if again[i].Name != got[i].Name {
			t.Fatalf("重复执行改了名 %s -> %s", got[i].Name, again[i].Name)
		}
	}
	h := &H{DB: db}
	ran, err := h.migrateOnce(hydDupNameMigKey, hydFixDupReservoirNames)
	if err != nil || !ran {
		t.Fatalf("迁移标记 ran=%v err=%v", ran, err)
	}
	ran, err = h.migrateOnce(hydDupNameMigKey, hydFixDupReservoirNames)
	if err != nil || ran {
		t.Fatalf("迁移键应只执行一次 ran=%v err=%v", ran, err)
	}
}

func TestHydFixDupSyncV2(t *testing.T) {
	dsn := "file:" + filepath.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "_")) + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&model.Org{}, &model.Plant{}, &HydReservoir{}, &HydGate{}, &HydStation{},
		&HydAppraisal{}, &HydSafetyPoint{}, &HydProject{}, &SwMigration{},
	); err != nil {
		t.Fatal(err)
	}
	orgs := []model.Org{
		{Code: "R1", Name: "姑苏-相城区域", Type: "region", Path: "/1/2/"},
		{Code: "P1", Name: "平江厂", Type: "plant", Path: "/1/2/5/"},
		{Code: "P2", Name: "阳澄厂", Type: "plant", Path: "/1/2/6/"},
		{Code: "R2", Name: "园区-吴中区域", Type: "region", Path: "/1/3/"},
		{Code: "P3", Name: "金湖厂", Type: "plant", Path: "/1/3/8/"},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatal(err)
	}
	plants := []model.Plant{
		{OrgID: orgs[1].ID, Name: "平江厂", ShortName: "平江厂", Capacity: 1},
		{OrgID: orgs[2].ID, Name: "阳澄厂", ShortName: "阳澄厂", Capacity: 1},
		{OrgID: orgs[4].ID, Name: "金湖厂", ShortName: "金湖厂", Capacity: 1},
	}
	if err := db.Create(&plants).Error; err != nil {
		t.Fatal(err)
	}
	res := []HydReservoir{
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: "/1/2/5/"}, Code: "SK-1", Name: "上山水库（姑苏-相城区域）"},
		{SupOrgRef: SupOrgRef{PlantID: plants[1].ID, OrgPath: "/1/2/6/"}, Code: "SK-2", Name: "灵岩水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[2].ID, OrgPath: "/1/3/8/"}, Code: "SK-3", Name: "灵岩水库"},
		{SupOrgRef: SupOrgRef{PlantID: plants[2].ID, OrgPath: "/1/3/8/"}, Code: "SK-4", Name: "七子山水库"},
	}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	gates := []HydGate{
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: "/1/2/5/"}, Code: "ZB-1", Name: "木渎节制闸", Kind: "节制闸"},
		{SupOrgRef: SupOrgRef{PlantID: plants[2].ID, OrgPath: "/1/3/8/"}, Code: "ZB-2", Name: "木渎节制闸", Kind: "节制闸"},
	}
	if err := db.Create(&gates).Error; err != nil {
		t.Fatal(err)
	}
	stas := []HydStation{
		{SupOrgRef: SupOrgRef{PlantID: plants[0].ID, OrgPath: "/1/2/5/"}, Code: "ST-1", Name: "木渎雨量站", Kind: "雨量站"},
		{SupOrgRef: SupOrgRef{PlantID: plants[2].ID, OrgPath: "/1/3/8/"}, Code: "ST-2", Name: "木渎雨量站", Kind: "雨量站"},
	}
	if err := db.Create(&stas).Error; err != nil {
		t.Fatal(err)
	}
	aps := []HydAppraisal{
		{SupOrgRef: res[0].SupOrgRef, ReservoirID: res[0].ID, Name: "上山水库", Class: 1, AppraisalYear: 2015, CycleYears: 6},
		{SupOrgRef: res[1].SupOrgRef, ReservoirID: res[1].ID, Name: "灵岩水库", Class: 1, AppraisalYear: 2018, CycleYears: 6},
		{SupOrgRef: res[2].SupOrgRef, ReservoirID: res[2].ID, Name: "灵岩水库", Class: 2, AppraisalYear: 2021, CycleYears: 6},
	}
	if err := db.Create(&aps).Error; err != nil {
		t.Fatal(err)
	}
	pts := []HydSafetyPoint{
		{SupOrgRef: res[0].SupOrgRef, Code: "SP-R1", Name: "上山水库坝体渗压", Kind: "渗压", ObjectKind: "水库", ObjectID: res[0].ID, ObjectName: "上山水库"},
		{SupOrgRef: res[1].SupOrgRef, Code: "SP-R2", Name: "灵岩水库坝体渗压", Kind: "渗压", ObjectKind: "水库", ObjectID: res[1].ID, ObjectName: "灵岩水库"},
		{SupOrgRef: gates[0].SupOrgRef, Code: "SP-G1", Name: "木渎节制闸闸基扬压力", Kind: "扬压力", ObjectKind: "水闸", ObjectID: gates[0].ID, ObjectName: "木渎节制闸"},
	}
	if err := db.Create(&pts).Error; err != nil {
		t.Fatal(err)
	}
	prjs := []HydProject{
		{SupOrgRef: res[1].SupOrgRef, Code: "PJ-1", Name: "灵岩水库", Kind: "水库"},
		{SupOrgRef: res[2].SupOrgRef, Code: "PJ-2", Name: "灵岩水库", Kind: "水库"},
		{SupOrgRef: gates[0].SupOrgRef, Code: "PJ-3", Name: "木渎节制闸", Kind: "水闸"},
		{SupOrgRef: gates[1].SupOrgRef, Code: "PJ-4", Name: "木渎节制闸", Kind: "水闸"},
	}
	if err := db.Create(&prjs).Error; err != nil {
		t.Fatal(err)
	}

	h := &H{DB: db}
	ran, err := h.migrateOnce(hydDupSyncV2MigKey, hydFixDupSyncV2)
	if err != nil || !ran {
		t.Fatalf("migrateOnce sync v2 failed ran=%v err=%v", ran, err)
	}

	var gotRes []HydReservoir
	db.Order("id").Find(&gotRes)
	if gotRes[0].Name != "上山水库（姑苏-相城区域）" || gotRes[1].Name != "灵岩水库（姑苏-相城区域）" || gotRes[2].Name != "灵岩水库（园区-吴中区域）" || gotRes[3].Name != "七子山水库" {
		t.Fatalf("水库名称异常: %+v", gotRes)
	}
	var gotGates []HydGate
	db.Order("id").Find(&gotGates)
	if gotGates[0].Name != "木渎节制闸（姑苏-相城）" || gotGates[1].Name != "木渎节制闸（园区-吴中）" {
		t.Fatalf("水闸名称异常: %+v", gotGates)
	}
	var gotStas []HydStation
	db.Order("id").Find(&gotStas)
	if gotStas[0].Name != "木渎雨量站（姑苏-相城）" || gotStas[1].Name != "木渎雨量站（园区-吴中）" {
		t.Fatalf("测站名称异常: %+v", gotStas)
	}
	var gotAps []HydAppraisal
	db.Order("id").Find(&gotAps)
	if gotAps[0].Name != "上山水库（姑苏-相城区域）" || gotAps[1].Name != "灵岩水库（姑苏-相城区域）" || gotAps[2].Name != "灵岩水库（园区-吴中区域）" {
		t.Fatalf("大坝鉴定同步异常: %+v", gotAps)
	}
	var gotPts []HydSafetyPoint
	db.Order("id").Find(&gotPts)
	if gotPts[0].ObjectName != "上山水库（姑苏-相城区域）" || gotPts[0].Name != "上山水库（姑苏-相城区域）坝体渗压" {
		t.Fatalf("安全测点 SP-R1 同步异常: %+v", gotPts[0])
	}
	if gotPts[1].ObjectName != "灵岩水库（姑苏-相城区域）" || gotPts[1].Name != "灵岩水库（姑苏-相城区域）坝体渗压" {
		t.Fatalf("安全测点 SP-R2 同步异常: %+v", gotPts[1])
	}
	if gotPts[2].ObjectName != "木渎节制闸（姑苏-相城）" || gotPts[2].Name != "木渎节制闸（姑苏-相城）闸基扬压力" {
		t.Fatalf("安全测点 SP-G1 同步异常: %+v", gotPts[2])
	}
	var gotPrjs []HydProject
	db.Order("id").Find(&gotPrjs)
	if gotPrjs[0].Name != "灵岩水库（姑苏-相城区域）" || gotPrjs[1].Name != "灵岩水库（园区-吴中区域）" ||
		gotPrjs[2].Name != "木渎节制闸（姑苏-相城）" || gotPrjs[3].Name != "木渎节制闸（园区-吴中）" {
		t.Fatalf("工程台账名称异常: %+v", gotPrjs)
	}

	// 幂等校验
	if err := hydFixDupSyncV2(db); err != nil {
		t.Fatal(err)
	}
	var againPts []HydSafetyPoint
	db.Order("id").Find(&againPts)
	for i := range againPts {
		if againPts[i].Name != gotPts[i].Name || againPts[i].ObjectName != gotPts[i].ObjectName {
			t.Fatalf("重复执行改名: %+v -> %+v", gotPts[i], againPts[i])
		}
	}
	ran, err = h.migrateOnce(hydDupSyncV2MigKey, hydFixDupSyncV2)
	if err != nil || ran {
		t.Fatalf("迁移键应只执行一次 ran=%v err=%v", ran, err)
	}
}
