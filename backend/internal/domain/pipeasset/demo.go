package pipeasset

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

// PolishDemoData 仅在存在厂站时逐表补充中文业务案例，已有记录不做覆盖。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return nil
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
	if err := EnsureSchema(db); err != nil {
		return err
	}
	today := time.Now().Format("2006-01-02")
	nextYear := time.Now().AddDate(1, 0, 0).Format("2006-01-02")
	return db.Transaction(func(tx *gorm.DB) error {
		if err := seedIfEmpty(tx, &Contract{}, ids, func(i int, p uint) any {
			return &Contract{PlantID: p, Code: fmt.Sprintf("框架协议-管材-%02d", i+1), Supplier: []string{"华东市政管材有限公司", "清源计量设备有限公司", "安阀水务制造有限公司", "江南管网材料有限公司"}[i], Category: []string{"球墨铸铁管", "智能水表", "阀门", "PE管材"}[i], CapWan: []float64{260, 180, 95, 220}[i], OrderedWan: []float64{96, 180, 22, 0}[i], StartDate: today, EndDate: nextYear}
		}); err != nil {
			return err
		}
		var contracts []Contract
		if err := tx.Order("id asc").Find(&contracts).Error; err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &PurchaseOrder{}, ids, func(i int, p uint) any {
			cid := uint(0)
			for _, c := range contracts {
				if c.PlantID == p {
					cid = c.ID
					break
				}
			}
			return &PurchaseOrder{PlantID: p, ContractID: cid, Code: fmt.Sprintf("年度订单-%02d", i+1), AmountWan: []float64{18, 24, 12, 36}[i]}
		}); err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &Acceptance{}, ids, func(i int, p uint) any {
			return &Acceptance{PlantID: p, Code: fmt.Sprintf("到货验收-%02d", i+1), Category: []string{"管材", "水表", "阀门", "净水药剂"}[i], Item: []string{"DN300球墨铸铁管", "远传水表", "止回阀", "聚合氯化铝"}[i], WaterRelated: i < 3, HygienePermit: []string{"卫水字2026-031", "卫水字2026-044", "卫水字2026-052", ""}[i], PermitExpiry: nextYear, QualityReport: fmt.Sprintf("质检报告-QC-%03d", i+1), Passed: true, Status: []string{"验收放行", "验收放行", "验收放行", "验收放行"}[i]}
		}); err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &TraceItem{}, ids, func(i int, p uint) any {
			return &TraceItem{PlantID: p, Code: fmt.Sprintf("物资码-苏水-%04d", i+1), Batch: []string{"批次-GX2601", "批次-SB2602", "批次-FM2603", "批次-GX2604"}[i], Supplier: []string{"华东市政管材有限公司", "清源计量设备有限公司", "安阀水务制造有限公司", "江南管网材料有限公司"}[i], QualityBatch: fmt.Sprintf("出厂检验-%03d", i+1), Project: []string{"东城供水改造工程", "南站智慧表務工程", "滨河管网提升工程", "科教园供水工程"}[i], Segment: []string{"东城路一标段", "南站片区二标段", "滨河路阀门段", "科教园主干管"}[i], Community: []string{"锦绣花园", "南站家园", "滨河新城", "科教园社区"}[i], RecallStatus: []string{"正常使用", "召回整改中", "正常使用", "正常使用"}[i]}
		}); err != nil {
			return err
		}
		if err := seedIfEmpty(tx, &Recall{}, ids, func(i int, p uint) any {
			return &Recall{PlantID: p, Batch: []string{"批次-SB2602", "批次-GX2604", "批次-FM2603", "批次-GX2601"}[i], Defect: []string{"表壳密封抽检发现偏差", "管材端口防护需补强", "阀门启闭力复核", "批次抽检确认合格"}[i], Status: []string{"整改更换中", "待供应商整改", "复检完成", "已关闭"}[i], LinkedCount: []int{12, 8, 5, 3}[i], ReplacedCount: []int{5, 0, 5, 3}[i]}
		}); err != nil {
			return err
		}
		return seedIfEmpty(tx, &Disposal{}, ids, func(i int, p uint) any {
			return &Disposal{PlantID: p, Assets: []string{"DN200旧铸铁管材共120米", "停用机械水表48只", "报废闸阀6台", "拆换旧管材及配件一批"}[i], Appraisal: []float64{2.8, 1.2, 0.85, 3.6}[i], Recycler: []string{"苏城再生资源有限公司", "恒信计量回收中心", "吴中金属循环有限公司", "江南绿色回收有限公司"}[i], Applicant: []string{"陈建国", "周敏", "孙伟", "赵宁"}[i], Approver: []string{"李明", "王芳", "钱林", "郑浩"}[i], Approved: i == 2, Status: []string{"待审批", "待审批", "成交核准", "待审批"}[i]}
		})
	})
}

func seedIfEmpty(tx *gorm.DB, model any, ids []uint, makeRow func(int, uint) any) error {
	var count int64
	if err := tx.Model(model).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	for i := 0; i < 4; i++ {
		if err := tx.Create(makeRow(i, ids[i%len(ids)])).Error; err != nil {
			return err
		}
	}
	return nil
}
