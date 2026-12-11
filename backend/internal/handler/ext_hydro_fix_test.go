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
