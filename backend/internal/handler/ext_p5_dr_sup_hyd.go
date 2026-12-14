package handler

// T25 P5B: static demonstration catalogs only. Process values are calculated on read.
import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"log"
	"swplatform/internal/model"
)

const p5Caliber = "演示口径，非考核"
const p5Migration = "t25_p5_dr_sup_hyd_seed"

// P5Catalog contains identity/location/reference dates, never telemetry or process values.
type P5Catalog struct {
	ID            uint    `gorm:"primaryKey" json:"id"`
	PlantID       uint    `gorm:"index" json:"plantId"`
	SourceID      uint    `json:"sourceId"`
	Kind          string  `gorm:"size:32;index" json:"kind"`
	Code          string  `gorm:"size:64;uniqueIndex" json:"code"`
	Name          string  `gorm:"size:128" json:"name"`
	Category      string  `gorm:"size:48" json:"category"`
	ReferenceDate string  `gorm:"size:10" json:"referenceDate"`
	Lng           float64 `json:"lng"`
	Lat           float64 `json:"lat"`
}
type P5DrCatalog struct {
	P5Catalog `gorm:"embedded"`
}
type P5SupCatalog struct {
	P5Catalog `gorm:"embedded"`
}
type P5HydCatalog struct {
	P5Catalog `gorm:"embedded"`
}

func (P5DrCatalog) TableName() string  { return "p5_dr_catalogs" }
func (P5SupCatalog) TableName() string { return "p5_sup_catalogs" }
func (P5HydCatalog) TableName() string { return "p5_hyd_catalogs" }

var p5Topics = map[string][]string{
	"drainage": {"network", "pump", "household", "outfall", "flood"},
	"supply":   {"secondary", "quality", "overview", "source", "leak", "dispatch"},
	"hydro":    {"project", "flood", "reservoir"},
}
var p5Tables = map[string]string{"drainage": "p5_dr_catalogs", "supply": "p5_sup_catalogs", "hydro": "p5_hyd_catalogs"}

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if err := p5Migrate(h); err != nil {
			log.Printf("[p5b] migration: %v", err)
		}
		p5Register(h, a)
	})
}
func p5Register(h *H, a *gin.RouterGroup) {
	for domain, topics := range p5Topics {
		for _, topic := range topics {
			d, k := domain, topic
			a.GET("/p5/"+d+"/"+k, func(c *gin.Context) { h.p5Read(c, d, k) })
		}
	}
}
func p5Migrate(h *H) error {
	if err := h.DB.AutoMigrate(&P5DrCatalog{}, &P5SupCatalog{}, &P5HydCatalog{}, &SwMigration{}); err != nil {
		return err
	}
	_, err := h.migrateOnce(p5Migration, func(tx *gorm.DB) error {
		var plants []model.Plant
		// Six plants x three objects x fifteen kinds + at most sixty reservoir files = 330 rows maximum.
		if err := tx.Order("id").Limit(6).Find(&plants).Error; err != nil {
			return err
		}
		for _, domain := range []string{"drainage", "supply", "hydro"} {
			table := p5Tables[domain]
			var count int64
			if err := tx.Table(table).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				continue
			}
			kinds := p5Topics[domain]
			if domain == "hydro" {
				kinds = []string{"project", "allocation", "irrigation", "sediment"}
			}
			rows := []P5Catalog{}
			names := map[string]string{"network": "排水分区", "pump": "预制泵站", "household": "排水户", "outfall": "生态河段", "flood": "暴雨场次", "secondary": "二供泵房", "quality": "供水网格", "overview": "供水安全片区", "source": "净水工艺单元", "leak": "管泵健康分区", "dispatch": "重点用水单位", "project": "河湖管护事件", "allocation": "防汛物资调拨", "irrigation": "灌区渠系", "sediment": "泥沙航运断面"}
			for _, p := range plants {
				for _, kind := range kinds {
					for i := 0; i < 3; i++ {
						rows = append(rows, P5Catalog{PlantID: p.ID, Kind: kind, Code: fmt.Sprintf("P5-%s-%d-%s-%d", domain, p.ID, kind, i+1), Name: fmt.Sprintf("%s·%s%d", p.Name, names[kind], i+1), Category: []string{"东片", "中片", "西片"}[i], ReferenceDate: []string{"2026-06-18", "2026-07-22", "2026-08-09"}[i], Lng: 120.48 + float64(p.ID%9)*0.024 + float64(i)*0.012, Lat: 31.24 + float64(p.ID%7)*0.019 + float64(i)*0.009})
					}
				}
			}
			if domain == "hydro" && tx.Migrator().HasTable(&HydReservoir{}) {
				var reservoirs []HydReservoir
				if err := tx.Order("id").Limit(60).Find(&reservoirs).Error; err != nil {
					return err
				}
				for _, r := range reservoirs {
					rows = append(rows, P5Catalog{PlantID: r.PlantID, SourceID: r.ID, Kind: "reservoir", Code: fmt.Sprintf("P5-RES-%06d", r.ID), Name: r.Name, Category: r.Scale, ReferenceDate: "2026-01-01", Lng: r.Lng, Lat: r.Lat})
				}
			}
			if len(rows) > 0 {
				if err := tx.Table(table).Create(&rows).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	return err
}
