package handler

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// PolishBizWorkDemoData adds the small, fixed set of business-workbench demo
// rows that makes each built-in account's initiated and completed ledgers
// useful. It is deliberately scoped to the account's organisation subtree and
// uses stable work-order codes so repeated startup/seed calls are idempotent.
func PolishBizWorkDemoData(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&model.User{}) || !db.Migrator().HasTable(&model.WorkOrder{}) {
		return nil
	}
	var userCount, orderCount int64
	if err := db.Model(&model.User{}).Count(&userCount).Error; err != nil {
		return err
	}
	if err := db.Model(&model.WorkOrder{}).Count(&orderCount).Error; err != nil {
		return err
	}
	if userCount == 0 || orderCount == 0 {
		return nil
	}
	if !db.Migrator().HasTable(&BizWoLog{}) {
		if err := db.AutoMigrate(&BizWoLog{}); err != nil {
			return err
		}
	}

	var users []model.User
	if err := db.Where("username IN ?", []string{"admin", "jituan", "quyu", "jinhu"}).Order("id").Find(&users).Error; err != nil {
		return err
	}
	if len(users) == 0 {
		return nil
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for _, user := range users {
			plants, err := bizPolishPlants(tx, user)
			if err != nil {
				return err
			}
			if len(plants) == 0 {
				continue
			}
			plant := plants[0]
			if err := bizPolishWorkOrder(tx, user, plant, false); err != nil {
				return err
			}
			if err := bizPolishWorkOrder(tx, user, plant, true); err != nil {
				return err
			}
		}
		return nil
	})
}

func bizPolishPlants(db *gorm.DB, user model.User) ([]model.Plant, error) {
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil, nil
	}
	var plants []model.Plant
	if db.Migrator().HasTable(&model.Org{}) {
		var org model.Org
		if err := db.First(&org, user.OrgID).Error; err == nil && strings.TrimSpace(org.Path) != "" {
			if err := db.Joins("JOIN orgs ON orgs.id = plants.org_id").Where("orgs.path LIKE ?", org.Path+"%").Order("plants.id").Find(&plants).Error; err != nil {
				return nil, err
			}
		}
	}
	if len(plants) == 0 {
		if err := db.Where("org_id = ?", user.OrgID).Order("id").Find(&plants).Error; err != nil {
			return nil, err
		}
	}
	if len(plants) > 0 {
		return plants, nil
	}
	return nil, nil
}

func bizPolishWorkOrder(db *gorm.DB, user model.User, plant model.Plant, done bool) error {
	suffix, status, title, content := "MINE", "processing", "演示工单：运行处置跟踪", "现场处置进行中，等待处理结果回填。"
	if done {
		suffix, status, title, content = "DONE", "done", "演示工单：专业处理闭环", "已清理格栅栅渣并恢复双泵运行；已调整二沉池回流比并复核出水氨氮达标。"
	}
	code := fmt.Sprintf("T3708-%s-%s", suffix, strings.ToUpper(user.Username))
	now := time.Now()
	created := now.Add(-2 * time.Hour)
	if !done {
		created = now.Add(-time.Hour)
	}
	var wo model.WorkOrder
	err := db.Where("code = ?", code).First(&wo).Error
	if err == gorm.ErrRecordNotFound {
		wo = model.WorkOrder{Code: code, PlantID: plant.ID, Type: "工艺调整", Title: title, Content: content, Priority: 2, Status: status, Assignee: user.Name, Creator: user.Name}
		wo.CreatedAt, wo.UpdatedAt = created, created
		if err := db.Create(&wo).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if !done {
		return nil
	}
	var log BizWoLog
	err = db.Where("work_order_id = ? AND actor_id = ? AND action = ?", wo.ID, user.ID, "approve").Order("id").First(&log).Error
	if err == gorm.ErrRecordNotFound {
		log = BizWoLog{WorkOrderID: wo.ID, PlantID: plant.ID, WoCode: code, WoTitle: title, Action: "approve", FromStatus: "review", ToStatus: "done", ActorID: user.ID, Actor: user.Name, Opinion: content}
		log.CreatedAt, log.UpdatedAt = created, created
		return db.Create(&log).Error
	}
	return err
}
