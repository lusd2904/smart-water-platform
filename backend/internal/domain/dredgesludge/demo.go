package dredgesludge

import (
	"gorm.io/gorm"
	"time"
)

// PolishDemoData 仅在各业务表为空时分别补充真实感记录，不覆盖现场数据。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var plants []uint
	if err := db.Table("plants").Order("id").Limit(3).Pluck("id", &plants).Error; err != nil {
		return err
	}
	if len(plants) == 0 {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		missing := func(v any) (bool, error) { var n int64; e := tx.Model(v).Count(&n).Error; return n == 0, e }
		projects := []DredgeProject{}
		for i := 0; i < 3; i++ {
			projects = append(projects, DredgeProject{PlantID: plants[i%len(plants)], ProjectNo: []string{"河道清淤工程一号", "湖湾底泥治理二期", "水库库尾生态清淤"}[i], WaterbodyName: []string{"东河城区段", "南湖湾区", "青源水库库尾"}[i], TargetVolM3: []float64{8200, 5400, 6100}[i], ActualVolM3: []float64{3650, 5400, 0}[i], Method: []string{"绞吸", "抓斗", "干挖"}[i], Status: []string{"清淤中", "已完工", "立项"}[i]})
		}
		if ok, e := missing(&DredgeProject{}); e != nil {
			return e
		} else if ok {
			if e = tx.Create(&projects).Error; e != nil {
				return e
			}
		}
		var ps []DredgeProject
		if e := tx.Order("id").Limit(3).Find(&ps).Error; e != nil {
			return e
		}
		if len(ps) == 0 {
			return nil
		}
		batches := []DewaterBatch{{PlantID: ps[0].PlantID, ProjectID: ps[0].ID, BatchNo: "清淤泥批次一号", InWetWeightT: 120, InMoisturePct: 82, OutMoisturePct: 58, Status: "达标待运", SampledAt: ptrTime(time.Now().Add(-48 * time.Hour))}, {PlantID: ps[0].PlantID, ProjectID: ps[0].ID, BatchNo: "清淤泥批次二号", InWetWeightT: 90, InMoisturePct: 80, OutMoisturePct: 64, Status: "返工脱水", SampledAt: ptrTime(time.Now().Add(-24 * time.Hour))}, {PlantID: ps[len(ps)-1].PlantID, ProjectID: ps[len(ps)-1].ID, BatchNo: "库尾淤泥批次三号", InWetWeightT: 150, InMoisturePct: 78, OutMoisturePct: 55, Status: "达标待运", SampledAt: ptrTime(time.Now().Add(-12 * time.Hour))}}
		for i := range batches {
			_ = prepareBatch(&batches[i])
		}
		if ok, e := missing(&DewaterBatch{}); e != nil {
			return e
		} else if ok {
			if e = tx.Create(&batches).Error; e != nil {
				return e
			}
		}
		var bs []DewaterBatch
		if e := tx.Order("id").Limit(3).Find(&bs).Error; e != nil {
			return e
		}
		if len(bs) == 0 {
			return nil
		}
		sites := []DisposalSite{{PlantID: bs[0].PlantID, SiteCode: "再生材料中心一号", SiteName: "滨河建材资源化中心", SiteType: "建材利用", TotalCapT: 300, UsedCapT: 28, Status: "开放"}, {PlantID: bs[0].PlantID, SiteCode: "绿化基质场二号", SiteName: "城南园林基质利用场", SiteType: "园林基质", TotalCapT: 220, UsedCapT: 0, Status: "开放"}, {PlantID: bs[len(bs)-1].PlantID, SiteCode: "合规填埋区三号", SiteName: "西郊合规填埋分区", SiteType: "合规填埋", TotalCapT: 500, UsedCapT: 0, Status: "开放"}}
		if ok, e := missing(&DisposalSite{}); e != nil {
			return e
		} else if ok {
			if e = tx.Create(&sites).Error; e != nil {
				return e
			}
		}
		var ss []DisposalSite
		if e := tx.Order("id").Limit(3).Find(&ss).Error; e != nil {
			return e
		}
		if len(ss) == 0 {
			return nil
		}
		now := time.Now().Add(-6 * time.Hour)
		manifests := []HaulManifest{{PlantID: bs[0].PlantID, BatchID: bs[0].ID, SiteID: ss[0].ID, ManifestNo: "运输联单一号", VehicleNo: "浙A·水运518", SendWeightT: 42, RecvWeightT: 39.2, DiffPct: 6.67, Operator: "陈建", Status: "待核销"}, {PlantID: bs[0].PlantID, BatchID: bs[0].ID, SiteID: ss[0].ID, ManifestNo: "运输联单二号", VehicleNo: "浙A·水运623", SendWeightT: 28, RecvWeightT: 28, Operator: "王海", Reviewer: "周敏", Status: "已核销", SettledAt: &now}, {PlantID: bs[len(bs)-1].PlantID, BatchID: bs[len(bs)-1].ID, SiteID: ss[len(ss)-1].ID, ManifestNo: "资源化运输联单三号", VehicleNo: "浙B·环运307", SendWeightT: 50, RecvWeightT: 49.4, Operator: "赵凯", Status: "待核销"}}
		if ok, e := missing(&HaulManifest{}); e != nil {
			return e
		} else if ok {
			if e = tx.Create(&manifests).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
func ptrTime(t time.Time) *time.Time { return &t }
