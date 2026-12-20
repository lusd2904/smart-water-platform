package handler

import (
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"swplatform/internal/auth"
	"swplatform/internal/model"

	"gorm.io/gorm"
)

const demoRoleDefaultPassword = "Sw@2026"

var demoRoleAccountsPolishMu sync.Mutex

type demoOrgTarget struct {
	id      uint
	orgType string
	strict  bool
}

type demoRoleAccountSpec struct {
	username    string
	defaultName string
	roleCode    string
	orgTarget   demoOrgTarget
}

// PolishDemoRoleAccounts 幂等对齐 5 个内置演示角色账号（admin, jituan, quyu, jinhu, banzu），
// 保持启用状态及有效的角色/组织绑定，不触碰任何非演示用户，也不在空库中造数。
// 安全策略：尚不存在的演示账号正常写入默认演示口令 "Sw@2026"；
// 已存在账号默认保留其非空口令，仅当口令为空或显式设置 SW_DEMO_RESET_PASSWORDS=true 时才重置。
func PolishDemoRoleAccounts(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	demoRoleAccountsPolishMu.Lock()
	defer demoRoleAccountsPolishMu.Unlock()

	migrator := db.Migrator()
	if !migrator.HasTable(&model.Org{}) || !migrator.HasTable(&model.Role{}) || !migrator.HasTable(&model.User{}) {
		return nil
	}

	var orgCount, roleCount int64
	if err := db.Model(&model.Org{}).Count(&orgCount).Error; err != nil {
		return err
	}
	if err := db.Model(&model.Role{}).Count(&roleCount).Error; err != nil {
		return err
	}
	if orgCount == 0 || roleCount == 0 {
		return nil
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var orgs []model.Org
		if err := tx.Order("id asc").Find(&orgs).Error; err != nil {
			return err
		}
		var roles []model.Role
		if err := tx.Order("id asc").Find(&roles).Error; err != nil {
			return err
		}
		if len(orgs) == 0 || len(roles) == 0 {
			return nil
		}

		orgByID := make(map[uint]model.Org, len(orgs))
		for _, o := range orgs {
			orgByID[o.ID] = o
		}
		roleByCode := make(map[string]model.Role, len(roles))
		for _, r := range roles {
			if _, exists := roleByCode[r.Code]; !exists {
				roleByCode[r.Code] = r
			}
		}

		groupOrg := resolveDemoGroupOrg(orgs)
		regionOrg := resolveDemoRegionOrg(orgs)
		jinhuOrg, err := resolveDemoJinhuOrg(tx, orgs, orgByID)
		if err != nil {
			return err
		}

		specs := []demoRoleAccountSpec{
			{username: "admin", defaultName: "系统管理员", roleCode: "admin", orgTarget: groupOrg},
			{username: "jituan", defaultName: "集团调度中心", roleCode: "group_mgr", orgTarget: groupOrg},
			{username: "quyu", defaultName: "园区-吴中区域经理", roleCode: "group_mgr", orgTarget: regionOrg},
			{username: "jinhu", defaultName: "金湖厂厂长", roleCode: "plant_mgr", orgTarget: jinhuOrg},
			{username: "banzu", defaultName: "金湖班组长", roleCode: "operator", orgTarget: jinhuOrg},
		}

		hasDisabled := tx.Migrator().HasColumn(&model.User{}, "disabled")
		for _, spec := range specs {
			if err := polishSingleDemoRoleAccount(tx, spec, roleByCode, orgByID, hasDisabled); err != nil {
				return err
			}
		}
		return nil
	})
}

func resolveDemoGroupOrg(orgs []model.Org) demoOrgTarget {
	for _, o := range orgs {
		if o.Code == "G-SZ" {
			return demoOrgTarget{id: o.ID, orgType: "group", strict: true}
		}
	}
	for _, o := range orgs {
		if o.Type == "group" {
			return demoOrgTarget{id: o.ID, orgType: "group", strict: false}
		}
	}
	for _, o := range orgs {
		if o.ParentID == 0 {
			return demoOrgTarget{id: o.ID, orgType: o.Type, strict: false}
		}
	}
	return demoOrgTarget{}
}

func resolveDemoRegionOrg(orgs []model.Org) demoOrgTarget {
	for _, o := range orgs {
		if o.Code == "R-YQ" {
			return demoOrgTarget{id: o.ID, orgType: "region", strict: true}
		}
	}
	for _, o := range orgs {
		if o.Type == "region" {
			return demoOrgTarget{id: o.ID, orgType: "region", strict: false}
		}
	}
	return demoOrgTarget{}
}

func resolveDemoJinhuOrg(tx *gorm.DB, orgs []model.Org, orgByID map[uint]model.Org) (demoOrgTarget, error) {
	for _, o := range orgs {
		if o.Code == "P-JH" {
			return demoOrgTarget{id: o.ID, orgType: "plant", strict: true}, nil
		}
	}
	for _, o := range orgs {
		if o.Type == "plant" && strings.Contains(o.Name, "金湖") {
			return demoOrgTarget{id: o.ID, orgType: "plant", strict: true}, nil
		}
	}
	if tx.Migrator().HasTable(&model.Plant{}) {
		var plant model.Plant
		err := tx.Where("name LIKE ? OR short_name LIKE ?", "%金湖%", "%金湖%").Order("id asc").First(&plant).Error
		if err == nil {
			if org, ok := orgByID[plant.OrgID]; ok {
				return demoOrgTarget{id: org.ID, orgType: "plant", strict: true}, nil
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return demoOrgTarget{}, err
		}
	}
	for _, o := range orgs {
		if o.Type == "plant" {
			return demoOrgTarget{id: o.ID, orgType: "plant", strict: false}, nil
		}
	}
	return demoOrgTarget{}, nil
}

func needsDemoOrgFix(currentOrgID uint, target demoOrgTarget, orgByID map[uint]model.Org) bool {
	if target.id == 0 {
		return false
	}
	if currentOrgID == 0 {
		return true
	}
	cur, ok := orgByID[currentOrgID]
	if !ok {
		return true
	}
	if target.strict {
		return currentOrgID != target.id
	}
	if target.orgType != "" && cur.Type != target.orgType {
		return true
	}
	return false
}

func polishSingleDemoRoleAccount(
	tx *gorm.DB,
	spec demoRoleAccountSpec,
	roleByCode map[string]model.Role,
	orgByID map[uint]model.Org,
	hasDisabled bool,
) error {
	targetRole := roleByCode[spec.roleCode]

	var user model.User
	err := tx.Where("username = ?", spec.username).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if targetRole.ID == 0 || spec.orgTarget.id == 0 {
			return nil
		}
		hashed := auth.Hash(demoRoleDefaultPassword)
		if hasDisabled {
			now := time.Now()
			return tx.Model(&model.User{}).Create(map[string]any{
				"username":   spec.username,
				"password":   hashed,
				"name":       spec.defaultName,
				"role_id":    targetRole.ID,
				"org_id":     spec.orgTarget.id,
				"disabled":   false,
				"created_at": now,
				"updated_at": now,
			}).Error
		}
		return tx.Create(&model.User{
			Username: spec.username,
			Password: hashed,
			Name:     spec.defaultName,
			RoleID:   targetRole.ID,
			OrgID:    spec.orgTarget.id,
		}).Error
	}
	if err != nil {
		return err
	}

	updates := map[string]any{}
	resetDemoPwd := strings.EqualFold(strings.TrimSpace(os.Getenv("SW_DEMO_RESET_PASSWORDS")), "true")
	if strings.TrimSpace(user.Password) == "" || (resetDemoPwd && !auth.Check(user.Password, demoRoleDefaultPassword)) {
		updates["password"] = auth.Hash(demoRoleDefaultPassword)
	}
	if targetRole.ID != 0 && user.RoleID != targetRole.ID {
		updates["role_id"] = targetRole.ID
	}
	if spec.orgTarget.id != 0 && needsDemoOrgFix(user.OrgID, spec.orgTarget, orgByID) {
		updates["org_id"] = spec.orgTarget.id
	}
	if strings.TrimSpace(user.Name) == "" && spec.defaultName != "" {
		updates["name"] = spec.defaultName
	}
	if hasDisabled {
		var state struct {
			Disabled *bool `gorm:"column:disabled"`
		}
		if err := tx.Model(&model.User{}).Select("disabled").Where("id = ?", user.ID).Take(&state).Error; err != nil {
			return err
		}
		if state.Disabled != nil && *state.Disabled {
			updates["disabled"] = false
		}
	}
	if len(updates) == 0 {
		return nil
	}
	return tx.Model(&model.User{}).Where("id = ?", user.ID).Updates(updates).Error
}
