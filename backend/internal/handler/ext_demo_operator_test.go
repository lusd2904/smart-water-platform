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

func TestBindDemoOperatorRecords(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:demo_operator_bind?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.Role{}, &model.User{}, &model.WorkOrder{}, &BizInspection{}, &SwMigration{}); err != nil {
		t.Fatal(err)
	}
	orgOwn := model.Org{Path: "/1/8/", Type: "plant"}
	orgOther := model.Org{Path: "/1/9/", Type: "plant"}
	db.Create(&orgOwn)
	db.Create(&orgOther)
	pOwn := model.Plant{Name: "金湖厂", OrgID: orgOwn.ID}
	pOther := model.Plant{Name: "他厂", OrgID: orgOther.ID}
	db.Create(&pOwn)
	db.Create(&pOther)
	role := model.Role{Code: "operator", Name: "运行班组"}
	db.Create(&role)
	op := model.User{Username: "banzu", Name: "金湖班组长", OrgID: orgOwn.ID, RoleID: role.ID, Password: "h"}
	db.Create(&op)

	woOwn := model.WorkOrder{PlantID: pOwn.ID, Code: "WO1", Assignee: "周师傅", Creator: "系统"}
	woOther := model.WorkOrder{PlantID: pOther.ID, Code: "WO2", Assignee: "周师傅", Creator: "系统"}
	insOwn := BizInspection{PlantID: pOwn.ID, InspectorID: 0, Inspector: "周师傅", Day: "2026-12-14"}
	insBound := BizInspection{PlantID: pOwn.ID, InspectorID: 99, Inspector: "周师傅", Day: "2026-12-14"}
	insOther := BizInspection{PlantID: pOther.ID, InspectorID: 0, Inspector: "周师傅", Day: "2026-12-14"}
	db.Create(&woOwn)
	db.Create(&woOther)
	db.Create(&insOwn)
	db.Create(&insBound)
	db.Create(&insOther)

	h := &H{DB: db}
	for i := 0; i < 2; i++ {
		if _, err := h.migrateOnce("test_bind_op", bindDemoOperatorRecords); err != nil {
			t.Fatal(err)
		}
	}

	var gotWoOwn, gotWoOther model.WorkOrder
	db.First(&gotWoOwn, woOwn.ID)
	db.First(&gotWoOther, woOther.ID)
	if gotWoOwn.Assignee != op.Name || gotWoOther.Assignee != "周师傅" {
		t.Fatalf("workorders mismatch own=%q other=%q", gotWoOwn.Assignee, gotWoOther.Assignee)
	}
	var gotInsOwn, gotInsBound, gotInsOther BizInspection
	db.First(&gotInsOwn, insOwn.ID)
	db.First(&gotInsBound, insBound.ID)
	db.First(&gotInsOther, insOther.ID)
	if gotInsOwn.InspectorID != op.ID || gotInsOwn.Inspector != op.Name {
		t.Fatalf("own inspection not bound: %+v", gotInsOwn)
	}
	if gotInsBound.InspectorID != 99 || gotInsOther.InspectorID != 0 {
		t.Fatalf("unrelated inspections modified: bound=%+v other=%+v", gotInsBound, gotInsOther)
	}
}

func TestDemoOperatorSkippedWhenDemoSeedDisabled(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:demo_operator_disabled?mode=memory&cache=shared"), &gorm.Config{})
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
	db.Create(&model.User{Username: "jinhu", Name: "厂长", Password: "synthetic-hash-marker", OrgID: org.ID, RoleID: role.ID})

	disabled := false
	h := &H{DB: db, DemoSeed: &disabled}
	h.registerDemoOperator()

	var userCnt, migCnt int64
	db.Model(&model.User{}).Where("username = ?", "banzu").Count(&userCnt)
	db.Model(&SwMigration{}).Where("`key` IN ?", []string{"t25_opt_operator_user", "t25_opt_operator_bind"}).Count(&migCnt)
	if userCnt != 0 {
		t.Fatalf("expected no banzu user when DemoSeed=false, got %d", userCnt)
	}
	if migCnt != 0 {
		t.Fatalf("expected no sw_migrations keys written when DemoSeed=false, got %d", migCnt)
	}
}
