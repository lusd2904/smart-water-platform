package openplatform

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

// PolishDemoData 使用真实厂站，逐表补齐演示数据；已有业务记录不覆盖。
func PolishDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable("plants") {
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
	return db.Transaction(func(tx *gorm.DB) error {
		seed := func(model any, rows any) error {
			var n int64
			if err := tx.Model(model).Count(&n).Error; err != nil {
				return err
			}
			if n != 0 {
				return nil
			}
			return tx.Create(rows).Error
		}
		assets := []AssetRegister{}
		for i, name := range []string{"出厂水质监测数据", "泵站能耗运行数据", "管网漏损巡检数据", "应急供水调度数据"} {
			assets = append(assets, AssetRegister{PlantID: ids[i%len(ids)], Name: name, Source: "水务在线监测与运维台账", OwnershipBasis: "数据采集授权协议", CostVoucher: fmt.Sprintf("财务凭证-2026-%03d", i+1), CostReviewed: i < 2, Classification: "一般数据", SensitiveRiskReviewed: i < 2, Status: []string{"registered", "registered", "draft", "draft"}[i]})
		}
		if err := seed(&AssetRegister{}, &assets); err != nil {
			return err
		}
		var actual []AssetRegister
		if err := tx.Order("id").Limit(4).Find(&actual).Error; err != nil {
			return err
		}
		costs := []AssetCost{}
		products := []DataProduct{}
		for i := 0; i < 4; i++ {
			a := actual[i%len(actual)]
			costs = append(costs, AssetCost{PlantID: a.PlantID, AssetID: a.ID, VoucherNo: a.CostVoucher, Amount: float64(12000 + i*3500), Reviewed: i < 2, Memo: "监测采集与治理人工成本归集"})
			products = append(products, DataProduct{PlantID: a.PlantID, AssetID: a.ID, Name: []string{"水质趋势订阅", "能耗分析服务", "管网巡检报告", "应急调度指标"}[i], ContractNo: fmt.Sprintf("数据服务合同-2026-%03d", i+1), BillingMode: []string{"monthly", "usage", "annual", "monthly"}[i], Quota: 1000 * (i + 1), Status: []string{"published", "published", "draft", "draft"}[i]})
		}
		if err := seed(&AssetCost{}, &costs); err != nil {
			return err
		}
		if err := seed(&DataProduct{}, &products); err != nil {
			return err
		}
		consumers := []OpenConsumer{}
		for i, name := range []string{"市水务监管平台", "气象预警中心", "生态环境监测平台", "住房保障服务平台"} {
			_, hash, prefix, err := NewCredential()
			if err != nil {
				return err
			}
			consumers = append(consumers, OpenConsumer{Name: name, Industry: []string{"water", "weather", "environment", "housing"}[i], KeyHash: hash, KeyPrefix: prefix, IPAllowlist: "203.0.113.10", Quota: 10000, Used: i * 120, Status: []string{"active", "active", "disabled", "active"}[i]})
		}
		if err := seed(&OpenConsumer{}, &consumers); err != nil {
			return err
		}
		var apps []OpenConsumer
		if err := tx.Order("id").Limit(4).Find(&apps).Error; err != nil {
			return err
		}
		hooks := []OpenWebhook{}
		models := []AIModel{}
		nodes := []AIEdgeNode{}
		relations := []AIKGRelation{}
		for i := 0; i < 4; i++ {
			_, hash, _, err := NewCredential()
			if err != nil {
				return err
			}
			hooks = append(hooks, OpenWebhook{ConsumerID: apps[i%len(apps)].ID, TargetURL: fmt.Sprintf("https://example.com/water/events/%d", i+1), SecretHash: hash, Status: []string{"active", "active", "disabled", "active"}[i], DeadLetterState: []string{"ready", "dead", "replaying", "ready"}[i], LastError: []string{"", "接收端响应超时", "人工签审后等待重投", ""}[i]})
			models = append(models, AIModel{Name: []string{"水质异常识别", "泵站节能预测", "管网漏损诊断", "应急需求预测"}[i], Version: "第二版", PreviousVersion: "第一版", BenchmarkScore: float64(92 - i*4), SafetyScore: float64(98 - i), TrafficPercent: i * 10, Status: []string{"approved", "approved", "draft", "draft"}[i]})
			digest := HashSecret(fmt.Sprintf("水务算法包-%d", i))
			nodes = append(nodes, AIEdgeNode{PlantID: ids[i%len(ids)], Name: []string{"取水口视觉终端", "泵房巡检终端", "管网监测终端", "应急联动终端"}[i], HeartbeatAt: time.Now().Add(-time.Duration(i*i) * time.Minute), AlgorithmHash: digest, ExpectedHash: digest, UpgradeStatus: []string{"idle", "gray", "idle", "gray"}[i], GrayPercent: i * 10})
			relations = append(relations, AIKGRelation{PlantID: ids[i%len(ids)], FromNode: []string{"水质异常事件", "取水泵站", "供水中断风险", "应急供水资源"}[i], Relation: []string{"影响", "产生", "调用", "执行"}[i], ToNode: []string{"取水泵站", "供水中断风险", "应急供水资源", "应急供水预案"}[i], CriticalAction: i >= 2, HumanSigned: i == 3})
		}
		for _, entry := range []struct {
			model any
			rows  any
		}{{&OpenWebhook{}, &hooks}, {&AIModel{}, &models}, {&AIEdgeNode{}, &nodes}, {&AIKGRelation{}, &relations}} {
			if err := seed(entry.model, entry.rows); err != nil {
				return err
			}
		}
		return nil
	})
}
