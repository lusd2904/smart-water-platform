package seed

import (
	"testing"

	"swplatform/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openSeedTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存 SQLite 失败: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Org{},
		&model.Plant{},
		&model.Role{},
		&model.User{},
		&model.NavItem{},
		&model.MetricDef{},
		&model.AIModel{},
	); err != nil {
		t.Fatalf("自动迁移基础表失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestSeedBaseAndIdempotency(t *testing.T) {
	db := openSeedTestDB(t)

	plantList, err := seedBase(db)
	if err != nil {
		t.Fatalf("首次执行阶段 1 种子失败: %v", err)
	}
	if len(plantList) != len(plants) {
		t.Fatalf("预期创建 %d 座厂站，实际 %d", len(plants), len(plantList))
	}

	wantNavCount := int64(len(navs))
	for _, nv := range navs {
		wantNavCount += int64(len(nv.children))
	}

	assertCounts := func(stage string) {
		t.Helper()
		checks := []struct {
			name  string
			model any
			want  int64
		}{
			{"组织", &model.Org{}, int64(1 + len(regions) + len(plants))},
			{"厂站", &model.Plant{}, int64(len(plants))},
			{"角色", &model.Role{}, 4},
			{"用户", &model.User{}, 4},
			{"导航", &model.NavItem{}, wantNavCount},
			{"指标定义", &model.MetricDef{}, int64(len(metrics))},
			{"AI模型", &model.AIModel{}, int64(len(aiModels))},
		}
		for _, ck := range checks {
			var got int64
			if err := db.Model(ck.model).Count(&got).Error; err != nil {
				t.Fatalf("%s统计%s失败: %v", stage, ck.name, err)
			}
			if got != ck.want {
				t.Fatalf("%s%s数量不符: 预期 %d，实际 %d", stage, ck.name, ck.want, got)
			}
		}
	}
	assertCounts("首次")

	// 验证组织路径与关键用户归属正确
	var jhOrg model.Org
	if err := db.Where("code = ?", "P-JH").First(&jhOrg).Error; err != nil {
		t.Fatalf("查询金湖厂组织失败: %v", err)
	}
	if jhOrg.Path == "" {
		t.Fatal("金湖厂组织路径不应为空")
	}
	var jhUser model.User
	if err := db.Where("username = ?", "jinhu").First(&jhUser).Error; err != nil {
		t.Fatalf("查询 jinhu 用户失败: %v", err)
	}
	if jhUser.OrgID != jhOrg.ID {
		t.Fatalf("jinhu 用户应归属金湖厂组织 %d，实际 %d", jhOrg.ID, jhUser.OrgID)
	}

	// 二次调用 seedBase 与 Run 均应幂等且零重复
	plantList2, err := seedBase(db)
	if err != nil {
		t.Fatalf("二次执行阶段 1 种子失败: %v", err)
	}
	if len(plantList2) != len(plants) {
		t.Fatalf("二次调用应返回既有 %d 座厂站，实际 %d", len(plants), len(plantList2))
	}
	if err := Run(db); err != nil {
		t.Fatalf("在已有组织数据时执行 Run 应幂等返回 nil，实际: %v", err)
	}
	assertCounts("二次")
}
