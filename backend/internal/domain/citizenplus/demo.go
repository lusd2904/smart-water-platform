package citizenplus

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"time"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未就绪")
	}
	return db.AutoMigrate(&Subscription{}, &Outage{}, &Bill{}, &Payment{}, &HearingOpinion{}, &PointAccount{}, &Redemption{})
}

func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库未就绪")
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
	now := time.Now()
	seed := func(dst any, count func() (int64, error), rows any) error {
		n, err := count()
		if err != nil {
			return err
		}
		if n == 0 {
			return db.Create(rows).Error
		}
		return nil
	}
	if err := seed(&Subscription{}, func() (int64, error) { var n int64; err := db.Model(&Subscription{}).Count(&n).Error; return n, err }, []Subscription{{PlantID: ids[0], Channel: "短信", ContactMask: "138****8001", ContactHash: "demo-hash-sms-1", Topics: "停水,水质", Status: "已订阅"}, {PlantID: ids[0], Channel: "微信", ContactMask: "wx****a21", ContactHash: "demo-hash-wx-2", Topics: "水质", Status: "已订阅"}, {PlantID: ids[0], Channel: "邮件", ContactMask: "wa***@example.cn", ContactHash: "demo-hash-mail-3", Topics: "停水", Status: "已退订"}}); err != nil {
		return err
	}
	if err := seed(&Outage{}, func() (int64, error) { var n int64; err := db.Model(&Outage{}).Count(&n).Error; return n, err }, []Outage{{PlantID: ids[0], Title: "滨河片区管网改造停水", Longitude: 120.12, Latitude: 30.28, StartsAt: now.Add(24 * time.Hour).Format(time.RFC3339), EndsAt: now.Add(30 * time.Hour).Format(time.RFC3339), Areas: "滨河路、文苑社区", WaterPoints: "[\"滨河广场\"]", Status: "已发布"}, {PlantID: ids[0], Title: "东城水质冲洗公告", Longitude: 120.15, Latitude: 30.31, StartsAt: now.Add(-24 * time.Hour).Format(time.RFC3339), EndsAt: now.Add(-20 * time.Hour).Format(time.RFC3339), Areas: "东城街道", WaterPoints: "[\"东城服务站\"]", Status: "已结束"}, {PlantID: ids[0], Title: "南苑支线检修", Longitude: 120.2, Latitude: 30.3, StartsAt: now.Add(48 * time.Hour).Format(time.RFC3339), EndsAt: now.Add(52 * time.Hour).Format(time.RFC3339), Areas: "南苑社区", WaterPoints: "[]", Status: "草稿"}}); err != nil {
		return err
	}
	var bills []Bill
	for i := 0; i < 3; i++ {
		bills = append(bills, Bill{PlantID: ids[i%len(ids)], AccountNo: fmt.Sprintf("DEMO-T61-%02d", i+1), Period: "2026-12", PhoneMask: "139****0101", PhoneHash: digest(fmt.Sprintf("DEMO-T61-%02d:0101", i+1)), Amount: 32.6 + float64(i)*10, UsageM3: 12 + float64(i)*5, Status: []string{"已缴", "待缴", "待缴"}[i]})
	}
	if err := seed(&Bill{}, func() (int64, error) { var n int64; err := db.Model(&Bill{}).Count(&n).Error; return n, err }, bills); err != nil {
		return err
	}
	var stored []Bill
	if err := db.Order("id").Limit(3).Find(&stored).Error; err != nil {
		return err
	}
	if len(stored) < 3 {
		return nil
	}

	if err := seed(&Payment{}, func() (int64, error) { var n int64; err := db.Model(&Payment{}).Count(&n).Error; return n, err }, []Payment{{PlantID: ids[0], BillID: stored[0].ID, AccountNo: "DEMO-T61-01", Period: "2026-12", IdempotencyKey: "demo-pay-1", Channel: "微信", Amount: 32.6, Status: "成功"}, {PlantID: ids[0], BillID: stored[1].ID, AccountNo: "DEMO-T61-02", Period: "2026-12", IdempotencyKey: "demo-pay-2", Channel: "支付宝", Amount: 46.8, Status: "失败"}, {PlantID: ids[0], BillID: stored[2].ID, AccountNo: "DEMO-T61-03", Period: "2026-12", IdempotencyKey: "demo-pay-3", Channel: "微信", Amount: 61, Status: "支付中"}}); err != nil {
		return err
	}
	if err := seed(&HearingOpinion{}, func() (int64, error) { var n int64; err := db.Model(&HearingOpinion{}).Count(&n).Error; return n, err }, []HearingOpinion{{PlantID: ids[0], Hearing: "2027年度居民水价调整听证", NameMask: "张*", Opinion: "建议对低收入家庭设置阶梯优惠。", Reply: "已纳入听证纪要研究。", Status: "已答复"}, {PlantID: ids[0], Hearing: "2027年度居民水价调整听证", NameMask: "李*", Opinion: "建议完善线上缴费提醒。", Status: "待答复"}, {PlantID: ids[0], Hearing: "2027年度居民水价调整听证", NameMask: "王*", Opinion: "关注老旧小区供水稳定。", Status: "待答复"}}); err != nil {
		return err
	}
	if err := seed(&PointAccount{}, func() (int64, error) { var n int64; err := db.Model(&PointAccount{}).Count(&n).Error; return n, err }, []PointAccount{{PlantID: ids[0], AccountNo: "DEMO-T61-01", Balance: 120, SavedM3: 16.5}, {PlantID: ids[0], AccountNo: "DEMO-T61-02", Balance: 45, SavedM3: 8.2}, {PlantID: ids[0], AccountNo: "DEMO-T61-03", Balance: 0, SavedM3: 0}}); err != nil {
		return err
	}
	return seed(&Redemption{}, func() (int64, error) { var n int64; err := db.Model(&Redemption{}).Count(&n).Error; return n, err }, []Redemption{{PlantID: ids[0], AccountNo: "DEMO-T61-01", Points: 30, Item: "节水起泡器"}, {PlantID: ids[0], AccountNo: "DEMO-T61-02", Points: 20, Item: "水杯"}, {PlantID: ids[0], AccountNo: "DEMO-T61-01", Points: 15, Item: "积分抵扣券"}})
}
