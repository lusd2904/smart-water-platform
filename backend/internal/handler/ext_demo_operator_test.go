package handler

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"swplatform/internal/model"
)

func TestEnsureDemoOperatorIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:demo_operator?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}, &SwMigration{}); err != nil {
		t.Fatal(err)
	}
	org := model.Org{Path: "/1/2/"}
	db.Create(&org)
	role := model.Role{Code: "operator", Name: "运行班组"}
	db.Create(&role)
	source := model.User{Username: "jinhu", Name: "厂长", Password: "synthetic-hash-marker", OrgID: org.ID, RoleID: role.ID}
	db.Create(&source)
	h := &H{DB: db}
	for i := 0; i < 2; i++ {
		if _, err := h.migrateOnce("test_demo_operator", ensureDemoOperator); err != nil {
			t.Fatal(err)
		}
	}
	var users []model.User
	if err := db.Where("username = ?", "banzu").Find(&users).Error; err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 {
		t.Fatalf("banzu count=%d", len(users))
	}
	got := users[0]
	if got.Name != "金湖班组长" || got.RoleID != role.ID || got.OrgID != source.OrgID || got.Password != source.Password {
		t.Fatalf("unexpected demo operator: %+v", got)
	}
}
