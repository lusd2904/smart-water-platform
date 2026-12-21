package supplydeep

import (
	"fmt"
	"gorm.io/gorm"
)

// EnsureSchema 只在领域包管理自身表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	return db.AutoMigrate(&RawWater{}, &Residual{}, &Burst{}, &DMA{}, &Dosing{}, &Takeover{})
}

// PolishDemoData 读取真实厂站，每表独立幂等，空库不写业务记录。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if e := EnsureSchema(db); e != nil {
		return e
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if e := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; e != nil {
		return e
	}
	if len(ids) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, kind := range []string{"raw", "residual", "burst", "dma", "dosing", "takeover"} {
			var sample any
			switch kind {
			case "raw":
				sample = &RawWater{}
			case "residual":
				sample = &Residual{}
			case "burst":
				sample = &Burst{}
			case "dma":
				sample = &DMA{}
			case "dosing":
				sample = &Dosing{}
			default:
				sample = &Takeover{}
			}
			var count int64
			if e := tx.Model(sample).Count(&count).Error; e != nil {
				return e
			}
			if count != 0 {
				continue
			}
			for i := 0; i < 4; i++ {
				p := ids[i%len(ids)]
				var row any
				switch kind {
				case "raw":
					row = &RawWater{PlantID: p, Name: []string{"长江咸潮联调", "水库备用供水", "地下水应急调度", "湖库常态联调"}[i], Demand: float64(80 + i*30), Sources: encode([]Source{{Name: "江心水源", Chloride: float64(160 + i*40), Ammonia: .2, Odor: 1, Quota: 200, Used: 30}, {Name: "清源水库", Chloride: 30, Ammonia: .1, Odor: 1, Quota: 100, Used: 20}})}
				case "residual":
					row = &Residual{PlantID: p, Site: []string{"东城医院末梢", "科教园区末梢", "滨江高层末梢", "南站支管末梢"}[i], Initial: .6, Decay: .08, Age: float64(5 + i*14), Dispatch: i > 1}
				case "burst":
					row = &Burst{PlantID: p, Area: []string{"滨河路片区", "北环路片区", "科教园片区", "新城片区"}[i], Topology: encode([]Link{{"水厂", "路口", "阀甲"}, {"路口", "支管", "阀乙"}, {"支管", "末梢", "阀丙"}}), Customers: encode([]Customer{{"末梢", "中心医院", "医院"}, {"支管", "实验学校", "学校"}, {"末梢", "滨江公寓", "高层"}}), Roots: encode([]string{"水厂"}), Closed: "[]", Broken: "支管", Reviewed: i%2 == 0}
				case "dma":
					r := &DMA{PlantID: p, Zone: fmt.Sprintf("东城第%d级独立计量区", i+1), Level: i + 1, Input: ptr(1200 + float64(i*100)), Billed: ptr(1050), NightFlow: ptr(28), NightUse: ptr(float64(7 + i)), Hours: ptr(6), Dispatch: i == 1}
					if i == 3 {
						r.NightUse = nil
					}
					row = r
				case "dosing":
					row = &Dosing{PlantID: p, Process: []string{"混凝加药", "加氯消毒", "滤池反冲洗", "混凝加药"}[i], Turbidity: float64(20 + i*30), Ammonia: .1, HeadLoss: 1, Approved: i%2 == 0}
				case "takeover":
					row = &Takeover{PlantID: p, Site: []string{"锦绣花园泵房", "市府家园泵房", "科教园泵房", "滨江公寓泵房"}[i], Drawing: true, Quality: i != 2, Equipment: true, Agreement: i%2 == 0, Cost: 1200000, Years: float64(i + 2), Life: 20, Fee: 15000, PropertyShare: .3, Transferred: i == 0}
				}
				if e := evaluate(row); e != nil {
					return e
				}
				if e := tx.Create(row).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
