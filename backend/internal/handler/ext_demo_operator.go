package handler

import (
	"log"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, _ *gin.RouterGroup) {
		h.registerDemoOperator()
	})
}

func (h *H) registerDemoOperator() {
	if !h.DemoSeedEnabled() {
		return
	}
	if _, err := h.migrateOnce("t25_opt_operator_user", ensureDemoOperator); err != nil {
		log.Printf("演示班组账号初始化失败: %v", err)
	}
	if _, err := h.migrateOnce("t25_opt_operator_bind", bindDemoOperatorRecords); err != nil {
		log.Printf("演示班组记录绑定失败: %v", err)
	}
}

func ensureDemoOperator(tx *gorm.DB) error {
	var role model.Role
	if err := tx.Where("code = ?", "operator").First(&role).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil
		}
		return err
	}
	var existing model.User
	if err := tx.Where("username = ?", "banzu").First(&existing).Error; err == nil {
		return nil
	} else if err != gorm.ErrRecordNotFound {
		return err
	}
	var source model.User
	err := tx.Where("username = ?", "jinhu").First(&source).Error
	orgID, password := source.OrgID, source.Password
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	if err == gorm.ErrRecordNotFound {
		var plant model.Plant
		if e := tx.Order("id").First(&plant).Error; e != nil {
			return nil
		}
		orgID = plant.OrgID
	}
	if orgID == 0 {
		return nil
	}
	return tx.Create(&model.User{Username: "banzu", Name: "金湖班组长", RoleID: role.ID, OrgID: orgID, Password: password}).Error
}

func bindDemoOperatorRecords(tx *gorm.DB) error {
	var op model.User
	if err := tx.Where("username = ?", "banzu").First(&op).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil
		}
		return err
	}
	var org model.Org
	if err := tx.First(&org, op.OrgID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil
		}
		return err
	}
	var pids []uint
	if err := tx.Model(&model.Plant{}).Joins("JOIN orgs ON orgs.id = plants.org_id").
		Where("orgs.path LIKE ?", org.Path+"%").Pluck("plants.id", &pids).Error; err != nil {
		return err
	}
	if len(pids) == 0 {
		return nil
	}
	if tx.Migrator().HasTable(&model.WorkOrder{}) {
		var count int64
		if err := tx.Model(&model.WorkOrder{}).Where("plant_id IN ? AND (creator = ? OR assignee = ?)", pids, op.Name, op.Name).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := tx.Model(&model.WorkOrder{}).Where("plant_id IN ? AND assignee = ?", pids, "周师傅").Update("assignee", op.Name).Error; err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable(&BizInspection{}) {
		var count int64
		if err := tx.Model(&BizInspection{}).Where("plant_id IN ? AND inspector_id = ?", pids, op.ID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := tx.Model(&BizInspection{}).Where("plant_id IN ? AND inspector_id = 0 AND inspector = ?", pids, "周师傅").
				Updates(map[string]any{"inspector_id": op.ID, "inspector": op.Name}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
