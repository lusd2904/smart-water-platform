package handler

import (
	"encoding/json"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestT29N02TopologyScopedConnectedAndDeterministic(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:t29n02_test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	models := []any{&SupSource{}, &SupPlant{}, &SupDma{}, &SupPumphouse{}, &SupQualityPoint{}}
	models = append(models, supT25Models...)
	if err = db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	src := SupSource{SupOrgRef: SupOrgRef{PlantID: 1}, Name: "source", Lng: 120, Lat: 31}
	db.Create(&src)
	plant := SupPlant{SupOrgRef: SupOrgRef{PlantID: 1}, Name: "plant", SourceID: src.ID, Lng: 120.1, Lat: 31.1}
	db.Create(&plant)
	dma1 := SupDma{SupOrgRef: SupOrgRef{PlantID: 1}, Name: "dma1", SupPlant: plant.ID, Lng: 120.11, Lat: 31.11}
	dma2 := SupDma{SupOrgRef: SupOrgRef{PlantID: 1}, Name: "dma2", SupPlant: plant.ID, Lng: 120.12, Lat: 31.12}
	db.Create(&dma1)
	db.Create(&dma2)
	path1, _ := json.Marshal([][2]float64{{120.1, 31.1}, {120.11, 31.11}})
	path2, _ := json.Marshal([][2]float64{{120.11, 31.11}, {120.12, 31.12}})
	path3, _ := json.Marshal([][2]float64{{120.12, 31.12}, {120.11, 31.11}})
	path4, _ := json.Marshal([][2]float64{{120.12, 31.12}, {120.13, 31.13}})
	fixtures := []struct {
		from, to string
		dn       int
		trunk    bool
		path     string
	}{
		{plant.Name, dma1.Name, 800, true, string(path1)},
		{dma1.Name, dma2.Name, 600, true, string(path2)},
		{dma2.Name, dma1.Name, 600, true, string(path3)},
		{dma2.Name, "booster", 200, false, string(path4)},
	}
	for i, f := range fixtures {
		db.Create(&SupPipe{SupOrgRef: SupOrgRef{PlantID: 1}, Code: string(rune('a' + i)), Name: "segment", SupPlantID: plant.ID, DmaID: dma1.ID, PressZone: "中压区", Diameter: f.dn, IsTrunk: f.trunk, Material: "球墨铸铁", LengthM: 1000, FromNode: f.from, ToNode: f.to, PathJSON: f.path})
	}

	h := &H{DB: db}
	got := h.t29n02Build([]uint{1})
	first, _ := json.Marshal(got)
	again, _ := json.Marshal(h.t29n02Build([]uint{1}))
	if string(first) != string(again) {
		t.Fatal("topology generation is not deterministic")
	}
	pipes := got["pipes"].([]t29n02Pipe)
	if len(pipes) != 4 {
		t.Fatalf("expected a continuous trunk, ring and branch chain, got %d pipes", len(pipes))
	}
	if got["source"] != "derived_topology" || got["isDemo"] != true {
		t.Fatal("missing topology metadata")
	}
	top := got["topology"].(gin.H)
	if top["isolatedSegments"] != 0 || top["connected"] != true || top["ringCount"] != 1 || top["closedLoops"] != true {
		t.Fatalf("topology summary: %#v", top)
	}
	for _, p := range pipes {
		if p.Diameter < 100 || p.Diameter > 1400 {
			t.Fatalf("unreasonable DN%d", p.Diameter)
		}
	}
	scoped := h.t29n02Build([]uint{2})
	if len(scoped["pipes"].([]t29n02Pipe)) != 0 {
		t.Fatal("plant scope leaked data")
	}
}
