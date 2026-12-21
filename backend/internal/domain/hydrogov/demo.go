package hydrogov

import "gorm.io/gorm"

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	if !db.Migrator().HasTable("plants") {
		return nil
	}
	var ids []uint
	if err := db.Raw("SELECT id FROM plants ORDER BY id LIMIT 4").Scan(&ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		var n int64
		if err := db.Model(&FourDisorder{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			rows := []FourDisorder{{PlantID: id, Code: "四乱-影像核查", Site: "河道岸线遥感疑似点", BeforeImage: "整改前无人机影像", Status: "待核查"}, {PlantID: id, Code: "四乱-复查销号", Site: "堤岸堆料点", BeforeImage: "整改前影像", AfterImage: "整改后影像", Checked: true, RecheckNote: "复查合格", Status: "已销号"}, {PlantID: id, Code: "四乱-整治中", Site: "河道施工点", Status: "整治中"}}
			for _, v := range rows {
				if err := db.Create(&v).Error; err != nil {
					return err
				}
			}
		}
		if err := db.Model(&CanalBalance{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			for _, v := range []CanalBalance{{PlantID: id, Code: "灌区-平衡正常", Period: "2026-06", MainFlow: 100, BranchFlow: 96, LateralFlow: 94, FarmFlow: 92, Topology: "总干渠→东支渠→一斗渠→新桥农渠", SavedWater: 8, Status: "可结算"}, {PlantID: id, Code: "灌区-误差告警", Period: "2026-06", MainFlow: 100, BranchFlow: 114, Status: "待校核"}, {PlantID: id, Code: "灌区-节水奖补", Period: "2026-05", MainFlow: 80, BranchFlow: 78, SavedWater: 12, RewardYuan: 4.2, Status: "待核发"}} {
				CalculateCanal(&v)
				if err := db.Create(&v).Error; err != nil {
					return err
				}
			}
		}
		if err := db.Model(&SoilProject{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			for _, v := range []SoilProject{{PlantID: id, Code: "水保-红线预警", Name: "东片区管线工程", PermitArea: 10, DisturbedArea: 12, Status: "超红线告警"}, {PlantID: id, Code: "水保-待验收", Name: "泵站改造工程", PermitArea: 5, DisturbedArea: 4, Status: "待验收"}, {PlantID: id, Code: "水保-已验收", Name: "灌渠修复工程", PermitArea: 8, DisturbedArea: 7, SpoilChecked: true, Acceptance: "弃渣场现场核验合格", Status: "已验收"}} {
				if err := db.Create(&v).Error; err != nil {
					return err
				}
			}
		}
		if err := db.Model(&EcoHealth{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			for _, v := range []EcoHealth{{PlantID: id, Period: "2026-06", Water: 80, Quality: 82, Biology: 75, Bankline: 78}, {PlantID: id, Period: "2026-05", Water: 48, Quality: 55, Biology: 50, Bankline: 53}, {PlantID: id, Period: "2026-04", Water: 72, Quality: 75, Biology: 69, Bankline: 70}} {
				CalculateEco(&v)
				if err := db.Create(&v).Error; err != nil {
					return err
				}
			}
		}
		if err := db.Model(&DispatchOrder{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			for _, v := range []DispatchOrder{{PlantID: id, PlanName: "汛期联合调度预案", Version: "2026.1", Issued: true, Frozen: true, Issuer: "张工", Reviewer: "李工", Receipt: "闸门按令开启", ReviewNote: "汛后偏差0.8%"}, {PlantID: id, PlanName: "生态补水调度令", Version: "2026.2", Issuer: "王工", Reviewer: "赵工"}, {PlantID: id, PlanName: "枯水期限取预案", Version: "2026.1", Issued: true, Frozen: true, Issuer: "周工", Reviewer: "陈工"}} {
				if err := db.Create(&v).Error; err != nil {
					return err
				}
			}
		}
		if err := db.Model(&VillageSubsidy{}).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			for _, v := range []VillageSubsidy{{PlantID: id, Village: "新桥村", OnlineRate: 98, AssetOwner: "村集体", AssetVerified: true, AmountYuan: 12000, Status: "可全额结算"}, {PlantID: id, Village: "长河村", OnlineRate: 87, AssetOwner: "村集体", AssetVerified: true, AmountYuan: 8000, Status: "待整改"}, {PlantID: id, Village: "青山村", OnlineRate: 96, AssetVerified: false, AmountYuan: 9000, Status: "待权属核验"}} {
				if err := db.Create(&v).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}
