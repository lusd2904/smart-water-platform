package handler

import (
	"log"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	AddRoutes(func(h *H, _ *gin.RouterGroup) {
		if _, err := h.migrateOnce("t25_opt_operator_user", ensureDemoOperator); err != nil {
			log.Printf("演示班组账号初始化失败: %v", err)
		}
	})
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
